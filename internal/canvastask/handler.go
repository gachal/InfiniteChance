package canvastask

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"

	"github.com/gachal/InfiniteChance/internal/apierr"
	"github.com/gachal/InfiniteChance/internal/asset"
	"github.com/gachal/InfiniteChance/internal/canvas"
	"github.com/gachal/InfiniteChance/internal/pricing"
)

// 输入上限与既有约定对齐:node_id 与画布名同宽(列都是 VARCHAR(128)),
// model 走 pricing 的公开模型名上限,size 走 call 轨的尺寸上限,prompt 的
// 8k 字符是宽上限 —— 真正的厂商限制在网关转发时自然暴露,任务行会留下
// 原因。image_url 对齐网关视频契约对参考图地址的上限(relay 的
// maxImageURLRunes),超长在落任务行之前就拒掉。视频秒数的界与网关一致
// (1..pricing.MaxCallItems)。
const (
	maxNodeIDRunes   = 128
	maxPromptRunes   = 8000
	listLimit        = 200
	maxImageRefRunes = 4096
	// maxImageRefs 是一次图生图提交的参考图上限(21 号票定 4,43 号票放
	// 宽到 9):对齐 VOD adaptor 的厂商侧参考图配额(relay 的
	// vodMaxImageRefs = 9),与视频参考图同值;openai 型上游无数量自限
	// (gpt-image 官方口径更宽),超限 4xx 透出即可。字节面的真守卫在
	// worker(client.go 单张 8MiB、合计 24MiB)与网关 32MiB 请求体上限,
	// 与数量无关。前端同款常量拦在入口。
	maxImageRefs = 9
	// maxRatioRunes 对齐网关生图 ratio 的短串形状(22 号票):值不校验枚举,
	// 交上游裁 —— 档位串("16:9" 等)远小于此,只拦异常长串。
	maxRatioRunes = 32

	// 音色闭环的契约上限(57 号票,与 internal/relay/audio.go 同源):名称
	// 对齐台账列宽、音色描述与演绎指令对齐 56 号票 voice_prompt 上限、试听
	// 文本 15–200 字、台词 ≤600 字符。真正的厂商裁决在上游,超限 4xx 透出。
	maxVoiceNameRunes   = 255
	maxVoicePromptRunes = 500
	minPreviewTextRunes = 15
	maxPreviewTextRunes = 200
	maxSpeechTextRunes  = 600
	maxInstructionRunes = 500

	// sceneTypePanorama 是 scene_type 契约当前唯一收的枚举值(81 号票全景
	// 生图),与网关 /v1(internal/relay/images.go 同名常量)校验同形(严格
	// 全等不 trim)。两包各持一份**不互引**—— 为一个字面串造 relay←canvastask
	// 包依赖不值;改值时两边同步(那边注释反向指回这里)。
	sceneTypePanorama = "3d_panorama"
)

// CanvasGetter is the slice of the canvas store the handlers need: a task
// may only be created on an existing canvas.
type CanvasGetter interface {
	Get(ctx context.Context, id int64) (canvas.Canvas, error)
}

// AssetGetter is the slice of the asset store the handlers need: a video
// reference in the content-addressed form resolves through it to the
// vendor address the asset row holds (14 号票起节点普遍持有素材引用);
// TouchLastUsed 是 47 号票「解引用即算」的写入点,同一切片内顺带暴露.
type AssetGetter interface {
	Get(ctx context.Context, id int64) (asset.Asset, error)
	TouchLastUsed(ctx context.Context, id int64) error
}

// ModelPricer is the slice of the pricing store the handlers need: the
// submit-time price check and the image/video model catalogs.
type ModelPricer interface {
	List(ctx context.Context) ([]pricing.Price, error)
	ByModel(ctx context.Context, publicModel string) (pricing.Price, error)
}

// Handlers serves the creator canvas-task endpoints. canvas/server mounts
// them on the authed /canvases group — every route requires a gateway-issued
// session. A nil Gateway means canvas/server runs without a service key:
// submits are refused up front instead of queueing tasks that can never run.
// 本文件只留 HTTP 形状(绑定/存在性/应答);提交、取消、重试与目录的
// 业务核心在 submit.go(98 号票 WP-B),由 JWT 面与 Agent 面共用。
type Handlers struct {
	Tasks    Store
	Canvases CanvasGetter
	Models   ModelPricer
	Assets   AssetGetter
	Gateway  Gateway
	// IPs 裁决无画布任务(70 号票 /ips/:id/tasks 端点族)的 IP 存在性并
	// 提供画面风格段;Characters 校验角色归属与变体隶属 —— 只被 IP 端点
	// 族消费,画布路由面不读。wiring 生产装配恒非 nil。
	IPs        canvas.IPStore
	Characters CharacterGetter
	// Voices 裁决台词合成的台账行存在性与可用性(57 号票);nil 时
	// kind=tts 提交以 500 暴露装配缺口(生产装配恒非 nil)。
	Voices VoiceLedger
	// PublicBaseURL answers the configured public base address of the
	// object storage for the reference-image resolution (18 号票解析顺序:
	// 自有公网地址优先、厂商原址回落)。19 号票落地 settings 前没有配置
	// 来源,留 nil = 未配置,解析行为与升级前一致。
	PublicBaseURL func(ctx context.Context) string
	// Payers 是调用方付费任务的明文 key 登记表(98 号票),只被 RetryTask
	// 读:付费任务回队前凭据必须已登记(Agent 面先登记再调)。nil = 没有
	// 登记表,付费任务一律不可重试。
	Payers *Payers
}

// RegisterRoutes mounts (relative to the group, which the binary mounts at
// /canvases behind the JWT middleware, alongside the canvas CRUD routes):
//
//	POST /:id/tasks             — submit a generation {node_id, prompt, model, …}
//	GET  /:id/tasks             — the canvas's recent tasks (reconnect & reconcile)
//	GET  /:id/tasks/:tid        — one task (editor polling)
//	POST /:id/tasks/:tid/retry  — requeue a failed task (原地重试)
//	POST /:id/tasks/:tid/cancel — withdraw an active video task (12 号票)
func RegisterRoutes(group *gin.RouterGroup, h *Handlers) {
	group.POST("/:id/tasks", h.Create)
	group.GET("/:id/tasks", h.List)
	group.GET("/:id/tasks/:tid", h.Get)
	group.POST("/:id/tasks/:tid/retry", h.Retry)
	group.POST("/:id/tasks/:tid/cancel", h.Cancel)
}

// taskJSON is the wire form of a task. image_url / video_url let the editor
// render the result without a second round-trip to the asset; asset_id keeps
// the library reference (14 号票的跨画布复用按它走). seconds belongs to
// video tasks; the reference image stays server-side (它可能是超长的 data:
// URI,不该随每次轮询漂在任务列表里 —— 编辑器自己持有它,在图片节点上).
type taskJSON struct {
	ID         string `json:"id"`
	CanvasID   int64  `json:"canvas_id"`
	NodeID     string `json:"node_id"`
	IPID       int64  `json:"ip_id"`
	Kind       string `json:"kind"`
	Prompt     string `json:"prompt"`
	Model      string `json:"model"`
	Size       string `json:"size"`
	Ratio      string `json:"ratio"`
	Background string `json:"background"`
	// SceneType 是 81 号票的全景开关回显:"3d_panorama" = 全景生图任务
	// (生成记录面板据此出「全景」徽章);空串 = 普通生图,其余 kind 恒空。
	SceneType string `json:"scene_type"`
	Seconds   int64  `json:"seconds"`
	// Lyrics/Instrumental 是 music 任务的物种事实(62 号票歌曲):歌词原文
	// 与纯音乐开关,前端 composer 据此回填音频节点的 lyrics 与 source:'song';
	// 其余 kind 恒为 空串/true(列缺省,无语义)。
	Lyrics       string `json:"lyrics"`
	Instrumental bool   `json:"instrumental"`
	// CoverStrength 是 80 号票的旋律保持强度:UI 回填同形(创作事实 +
	// 产物回填配对);nil = 未携带,JSON 缺省 omitempty。
	CoverStrength *float64 `json:"cover_strength,omitempty"`
	Status        Status   `json:"status"`
	Attempts      int64    `json:"attempts"`
	Error         string   `json:"error"`
	AssetID       int64    `json:"asset_id"`
	ImageURL      string   `json:"image_url"`
	VideoURL      string   `json:"video_url"`
	// Chars 是台词合成(kind=tts)的服务端计费字符数,其余 kind 恒 0
	// (评审 F2:编辑器回填音频节点的元数据配对)。
	Chars int64 `json:"chars"`
	// InputTokens/OutputTokens 是 token 轨台词合成(99 号票)的上游实报
	// 用量;其余 kind 与字符轨合成恒省略。
	InputTokens  int64     `json:"input_tokens,omitempty"`
	OutputTokens int64     `json:"output_tokens,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

func toTaskJSON(t Task) taskJSON {
	return taskJSON{
		ID: t.ID, CanvasID: t.CanvasID, NodeID: t.NodeID, IPID: t.IPID, Kind: t.Kind,
		Prompt: t.Prompt, Model: t.Model, Size: t.Size, Ratio: t.Ratio,
		Background: t.Background, SceneType: t.SceneType, Seconds: t.Seconds,
		Lyrics: t.Lyrics, Instrumental: t.Instrumental, CoverStrength: t.CoverStrength,
		Status: t.Status, Attempts: t.Attempts, Error: t.Error, AssetID: t.AssetID,
		ImageURL: t.ImageURL, VideoURL: t.VideoURL, Chars: t.VoiceSpec.Chars,
		InputTokens: t.VoiceSpec.InputTokens, OutputTokens: t.VoiceSpec.OutputTokens,
		CreatedAt: t.CreatedAt, UpdatedAt: t.UpdatedAt,
	}
}

// createInput 是任务提交的 wire 形状(98 号票起以 SubmitInput 别名导出给
// 服务调用方与 Agent 面,json 标签逐字未动)。
type createInput struct {
	NodeID        string       `json:"node_id"`
	Kind          string       `json:"kind"`
	Prompt        string       `json:"prompt"`
	Model         string       `json:"model"`
	Size          string       `json:"size"`
	Ratio         string       `json:"ratio"`
	Background    string       `json:"background"`
	SceneType     string       `json:"scene_type"`
	Seconds       *int64       `json:"seconds"`
	Lyrics        string       `json:"lyrics"`
	Instrumental  *bool        `json:"instrumental"`
	AudioRef      string       `json:"audio_ref"`
	CoverStrength *float64     `json:"cover_strength"`
	ImageURL      string       `json:"image_url"`
	ImageURLs     []string     `json:"image_urls"`
	VideoRefs     []videoRefIn `json:"video_refs"`
	Voice         *voiceIn     `json:"voice"`
	Tts           *ttsIn       `json:"tts"`
}

// voiceIn is the kind=voice 提交的专属入参 (57 号票):创建表单的内联事实
// (mode/name/target_model + design/clone 各自入参),落 voice_spec JSON
// 列;克隆样本按素材行 id 引用,handler 就地解出 http(s) 地址(24 号票
// 「提交时解析、行自足」先例)。(98 号票起以 VoiceInput 别名导出。)
type voiceIn struct {
	Mode          string `json:"mode"`
	Name          string `json:"name"`
	TargetModel   string `json:"target_model"`
	VoicePrompt   string `json:"voice_prompt"`
	PreviewText   string `json:"preview_text"`
	SampleAssetID int64  `json:"sample_asset_id"`
}

// ttsIn is the kind=tts 提交的专属入参:voice_ledger_id 指向 voices 台账
// 行(text/instruction 是台词与可选演绎指令;台词本身落任务行 prompt 列)。
// (98 号票起以 TtsInput 别名导出。)
type ttsIn struct {
	VoiceLedgerID int64  `json:"voice_ledger_id"`
	Text          string `json:"text"`
	Instruction   string `json:"instruction"`
}

// videoRefIn is one wire-form video reference (24 号票):{url, kind, role}。
// url 接受厂商 http(s) 地址或素材内容寻址路径;kind/role 的合法组合与
// 数量上限见 videoRefRoleKind / maxVideoRefsByRole。(98 号票起以
// VideoRefInput 别名导出。)
type videoRefIn struct {
	URL  string `json:"url"`
	Kind string `json:"kind"`
	Role string `json:"role"`
}

// Create accepts one generation for the canvas. The task row lands queued —
// the worker owns everything after this point, so the submit returns as soon
// as the row is durable and the browser may vanish freely. 校验与落行在
// Submit(submit.go):这里只管 HTTP 形状 —— 路径绑定、画布存在性、网关
// 装配、请求体绑定与 node_id 的非空/宽度(HTTP 形状校验,自由任务不经
// 本面所以照旧拒)。
func (h *Handlers) Create(c *gin.Context) {
	canvasID, ok := bindID(c)
	if !ok {
		return
	}
	if _, err := h.Canvases.Get(c.Request.Context(), canvasID); err != nil {
		h.failCanvas(c, err)
		return
	}
	if !h.requireGateway(c) {
		return
	}

	var in SubmitInput
	if err := c.ShouldBindJSON(&in); err != nil {
		apierr.InvalidRequest(c, "请求体必须是 {node_id, prompt, model} JSON")
		return
	}
	nodeID := strings.TrimSpace(in.NodeID)
	if nodeID == "" {
		apierr.InvalidRequest(c, "node_id 不能为空")
		return
	}
	if utf8.RuneCountInString(nodeID) > maxNodeIDRunes {
		apierr.InvalidRequest(c, "node_id 最多 128 个字符")
		return
	}
	task, err := h.Submit(c.Request.Context(), TaskScope{CanvasID: canvasID, NodeID: nodeID}, 0, in)
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"task": toTaskJSON(task)})
}

// List answers the canvas's recent tasks, newest first. The editor calls it
// once on load (reconcile task-bound nodes back into the graph) and on every
// poll tick while tasks are in flight.
func (h *Handlers) List(c *gin.Context) {
	canvasID, ok := bindID(c)
	if !ok {
		return
	}
	tasks, err := h.Tasks.ListByCanvas(c.Request.Context(), canvasID, listLimit)
	if err != nil {
		h.failStore(c, err)
		return
	}
	out := make([]taskJSON, 0, len(tasks))
	for _, t := range tasks {
		out = append(out, toTaskJSON(t))
	}
	c.JSON(http.StatusOK, gin.H{"tasks": out})
}

// Get answers one task. A task from another canvas answers 404 like a
// missing one — the id namespace is scoped by canvas.
func (h *Handlers) Get(c *gin.Context) {
	canvasID, ok := bindID(c)
	if !ok {
		return
	}
	task, ok := h.loadTask(c, canvasID)
	if !ok {
		return
	}
	c.JSON(http.StatusOK, gin.H{"task": toTaskJSON(task)})
}

// Retry sends one failed task back to the queue. The row keeps its id and
// node binding, so the editor's retry button just re-polls the same task.
// 核心在 RetryTask(submit.go):这里只管路径绑定、网关装配与应答。
func (h *Handlers) Retry(c *gin.Context) {
	canvasID, ok := bindID(c)
	if !ok {
		return
	}
	if !h.requireGateway(c) {
		return
	}
	taskID := strings.TrimSpace(c.Param("tid"))
	task, err := h.RetryTask(c.Request.Context(), taskID, canvasID)
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"task": toTaskJSON(task)})
}

// Cancel withdraws one active video task (12 号票)。核心在 CancelTask
// (submit.go,网关取消走传入的 gw):这里只管路径绑定、任务加载(404 按
// 画布收窄)与应答 —— 终态任务原样回放 200,与核心的约定一致。
func (h *Handlers) Cancel(c *gin.Context) {
	canvasID, ok := bindID(c)
	if !ok {
		return
	}
	if !h.requireGateway(c) {
		return
	}
	task, ok := h.loadTask(c, canvasID)
	if !ok {
		return
	}
	fresh, err := h.CancelTask(c.Request.Context(), h.Gateway, task)
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"task": toTaskJSON(fresh)})
}

// requireGateway guards mutations that would queue unworkable work when no
// service key is configured。(拒绝形状单一来源于 requireGatewayErr,与
// 服务面的 Submit/SubmitSheet/RetryTask 同码同文案。)
func (h *Handlers) requireGateway(c *gin.Context) bool {
	if err := h.requireGatewayErr(); err != nil {
		apierr.Respond(c, err)
		return false
	}
	return true
}

// loadTask fetches a task id from the path and verifies it belongs to the
// canvas in the path.
func (h *Handlers) loadTask(c *gin.Context, canvasID int64) (Task, bool) {
	taskID := strings.TrimSpace(c.Param("tid"))
	task, err := h.Tasks.Get(c.Request.Context(), taskID)
	if errors.Is(err, ErrNotFound) {
		apierr.NotFound(c, "任务不存在")
		return Task{}, false
	}
	if err != nil {
		h.failStore(c, err)
		return Task{}, false
	}
	if task.CanvasID != canvasID {
		apierr.NotFound(c, "任务不存在")
		return Task{}, false
	}
	return task, true
}

// bindID parses the :id path segment; nonsense ids answer 400 so a broken
// client sees its own bug instead of a misleading 404.
func bindID(c *gin.Context) (int64, bool) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id < 1 {
		apierr.InvalidRequest(c, "画布 id 必须是正整数")
		return 0, false
	}
	return id, true
}

func (h *Handlers) failCanvas(c *gin.Context, err error) {
	if errors.Is(err, canvas.ErrNotFound) {
		apierr.NotFound(c, "画布不存在")
		return
	}
	log.Printf("canvastask: %s %s: %v", c.Request.Method, c.Request.URL.Path, err)
	apierr.Internal(c, "服务内部错误,请稍后再试")
}

func (h *Handlers) failStore(c *gin.Context, err error) {
	log.Printf("canvastask: %s %s: %v", c.Request.Method, c.Request.URL.Path, err)
	apierr.Internal(c, "服务内部错误,请稍后再试")
}

// ModelHandlers serves the editor's model catalogs: the call-track models a
// text-to-image submit may use (10 号票) and the second-track models an
// image-to-video submit may use (12 号票). 88 号票起目录口径 = 渠道能力 ∩
// 计价轨道 ∩ 模型能力 三重交集。目录核心在 ImageCatalog / VideoCatalog
// (submit.go),这里只留传输面。
type ModelHandlers struct {
	Prices ModelPricer
	// Channels 是渠道目录的只读依赖(88 号票):目录只列「启用且具备目标
	// 渠道能力、model_map 含该模型」的渠道可服务的模型。复用 worker.go 的
	// ChannelLister 接口(同一形状)。nil = 装配缺口,目录以 500 暴露
	// (生产装配恒非 nil,Voices 同款纪律)。
	Channels ChannelLister
}

// RegisterModelRoutes mounts (relative to the group, mounted at
// /image-models behind the JWT middleware):
//
//	GET / — list image-capable public model names; the optional
//	        ?capability=panorama switches to the panorama profile (88 号票,
//	        未知值 400;参数只此一档 —— call 轨下图片/全景是仅有的两个
//	        兄弟域)
func RegisterModelRoutes(group *gin.RouterGroup, h *ModelHandlers) {
	group.GET("", h.List)
}

// RegisterVideoModelRoutes mounts (relative to the group, mounted at
// /video-models behind the JWT middleware):
//
//	GET / — list video-capable public model names
func RegisterVideoModelRoutes(group *gin.RouterGroup, h *ModelHandlers) {
	group.GET("", h.ListVideos)
}

// List answers the image catalog:capability 档位在入口裁决(未知值 400),
// 目录组装交给 ImageCatalog。
func (h *ModelHandlers) List(c *gin.Context) {
	capability := pricing.CapImages
	switch v := c.Query("capability"); v {
	case "":
		// 缺省档 = images。
	case string(pricing.CapPanorama):
		capability = pricing.CapPanorama
	default:
		apierr.InvalidRequest(c, fmt.Sprintf("未知 capability %q,仅支持 panorama(缺省档为 images)", v))
		return
	}
	catalog, err := h.ImageCatalog(c.Request.Context(), capability)
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	c.JSON(http.StatusOK, catalog)
}

// ListVideos answers the video catalog(组装交给 VideoCatalog;ModelCatalog
// 的 JSON 序列化与旧 gin.H{"models","prices"} 逐字节相同)。
func (h *ModelHandlers) ListVideos(c *gin.Context) {
	catalog, err := h.VideoCatalog(c.Request.Context())
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	c.JSON(http.StatusOK, catalog)
}

// RegisterAudioModelRoutes mounts (relative to the group, mounted at
// /audio-models behind the JWT middleware):
//
//	GET / — 字符轨配价且 audio 能力渠道可服务的合成模型(带价,57 号票)
func RegisterAudioModelRoutes(group *gin.RouterGroup, h *Handlers) {
	group.GET("", h.ListAudioModels)
}

// ListAudioModels proxies the gateway's /v1/audio/models with the service
// key —— 「过滤 audio 能力渠道」的维度在渠道表,归网关管;canvas 只做
// 带服务级 key 的代理。网关未配置时 503 gateway_unconfigured(提交同款)。
func (h *Handlers) ListAudioModels(c *gin.Context) {
	if !h.requireGateway(c) {
		return
	}
	catalog, err := h.Gateway.ListAudioModels(c.Request.Context())
	if err != nil {
		log.Printf("canvastask: list audio models: %v", err)
		apierr.Write(c, http.StatusBadGateway, "upstream_error",
			"获取音频模型目录失败:"+err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"models": catalog.Models, "prices": catalog.Prices})
}

// RegisterMusicModelRoutes mounts (relative to the group, mounted at
// /music-models behind the JWT middleware):
//
//	GET / — 按次配价且 music 能力渠道可服务的配乐模型(带价,60 号票)
func RegisterMusicModelRoutes(group *gin.RouterGroup, h *Handlers) {
	group.GET("", h.ListMusicModels)
}

// ListMusicModels proxies the gateway's /v1/audio/music-models with the
// service key —— 「过滤 music 能力渠道」的维度在渠道表,归网关管;canvas
// 只做带服务级 key 的代理。网关未配置时 503 gateway_unconfigured。
func (h *Handlers) ListMusicModels(c *gin.Context) {
	if !h.requireGateway(c) {
		return
	}
	catalog, err := h.Gateway.ListMusicModels(c.Request.Context())
	if err != nil {
		log.Printf("canvastask: list music models: %v", err)
		apierr.Write(c, http.StatusBadGateway, "upstream_error",
			"获取配乐模型目录失败:"+err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"models": catalog.Models, "prices": catalog.Prices})
}

// RegisterSfxModelRoutes mounts (relative to the group, mounted at
// /sfx-models behind the JWT middleware):
//
//	GET / — 按秒配价且 sfx 能力渠道可服务的音效模型(带价,61 号票)
func RegisterSfxModelRoutes(group *gin.RouterGroup, h *Handlers) {
	group.GET("", h.ListSfxModels)
}

// ListSfxModels proxies the gateway's /v1/audio/sfx-models with the service
// key —— 「过滤 sfx 能力渠道」的维度在渠道表,归网关管;canvas 只做带
// 服务级 key 的代理。网关未配置时 503 gateway_unconfigured。
func (h *Handlers) ListSfxModels(c *gin.Context) {
	if !h.requireGateway(c) {
		return
	}
	catalog, err := h.Gateway.ListSfxModels(c.Request.Context())
	if err != nil {
		log.Printf("canvastask: list sfx models: %v", err)
		apierr.Write(c, http.StatusBadGateway, "upstream_error",
			"获取音效模型目录失败:"+err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"models": catalog.Models, "prices": catalog.Prices})
}
