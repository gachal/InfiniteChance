package canvastask

// 任务提交的服务面(98 号票 WP-B):把 JWT gin handler 里的提交、取消、
// 重试与模型目录核心抽成传输面无关的函数,供画布 HTTP 面与 Agent 面
// (internal/agentapi)共用。错误一律是 *apierr.Error —— 传输层各按自己的
// 形状落响应(gin 经 apierr.Respond,MCP 经 CallToolResult),状态码/
// code/文案与既有 JWT 端点逐字节相同。本文件不 import gin:凡与 HTTP
// 形状有关的校验(路径绑定、请求体绑定、node_id 非空、画布存在性)都
// 留在传输层。

import (
	"context"
	"errors"
	"fmt"
	"log"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/gachal/InfiniteChance/internal/apierr"
	"github.com/gachal/InfiniteChance/internal/asset"
	"github.com/gachal/InfiniteChance/internal/canvas"
	"github.com/gachal/InfiniteChance/internal/channel"
	"github.com/gachal/InfiniteChance/internal/character"
	"github.com/gachal/InfiniteChance/internal/pricing"
	"github.com/gachal/InfiniteChance/internal/voice"
)

// TaskScope 是任务的家:画布任务三者俱全;IP 设定图任务 CanvasID=0、
// IPID>0;自由任务(98 号票 Agent 面,无画布无 IP)三者皆零值/空串。
type TaskScope struct {
	CanvasID int64
	NodeID   string
	IPID     int64
}

// SubmitInput 是任务提交的服务面入参:与 JWT 面的 createInput 同一类型
// (别名导出,wire json 标签逐字未动)—— Agent 面构造同一形状,两个传输
// 面走同一校验核心。
type SubmitInput = createInput

// SheetInput 是 IP 设定图提交的服务面入参:与 iptask.go 的 ipTaskInput
// 同一类型(别名导出;prompt 由服务端拼装,wire 不收)。
type SheetInput = ipTaskInput

// 服务面专属入参的导出别名:Agent 面在包外构造 SubmitInput 时需要
// Voice/Tts/VideoRefs 的成员类型。字段与 json 标签与原类型逐字相同。
type (
	VoiceInput    = voiceIn
	TtsInput      = ttsIn
	VideoRefInput = videoRefIn
)

// requireGatewayErr 是 requireGateway 的错误返回形态:服务函数在网关未
// 配置时回同码 503,由两个传输面各自落响应(HTTP 面经 Respond 落成与原
// 助手相同的响应体)。
func (h *Handlers) requireGatewayErr() error {
	if h.Gateway != nil {
		return nil
	}
	return apierr.Unavailable("gateway_unconfigured",
		"画布服务未配置网关服务 key(CANVAS_SERVICE_KEY),暂时不能生成")
}

// storeError 是服务面的存储故障收尾:记下底层错误(不带 method/path ——
// 服务函数脱离 gin 后无从得知)并回 500,HTTP 面经 Respond 落成与
// failStore 相同的响应体。
func storeError(err error) error {
	log.Printf("canvastask: %v", err)
	return apierr.InternalErr("服务内部错误,请稍后再试")
}

// Submit 走完 Create 的全部校验与落行:六类 kind(image/video/voice/tts/
// music/sfx)的形状校验、媒体引用解引用、配价预检、id 铸造与任务行落库,
// 错误一律 *apierr.Error(状态码/code/文案与 JWT 面逐字节相同)。scope 不
// 要求画布存在或 node_id 非空 —— 那两道是传输层的 HTTP 形状校验,自由
// 作用域(TaskScope{} 零值)合法。payerKeyID 是提交方付费 key(98 号票
// 调用方付费):0 = 界面任务(服务级 key 池),>0 = agent 任务,随任务行
// 交给 worker 的凭据选择(WP-D 落列与 gatewayFor)。
func (h *Handlers) Submit(ctx context.Context, scope TaskScope, payerKeyID int64, in SubmitInput) (Task, error) {
	if err := h.requireGatewayErr(); err != nil {
		return Task{}, err
	}
	kind := strings.TrimSpace(in.Kind)
	if kind == "" {
		kind = KindImage
	}
	switch kind {
	case KindVoice:
		return h.submitVoiceTask(ctx, scope, payerKeyID, in)
	case KindTts:
		return h.submitTtsTask(ctx, scope, payerKeyID, in)
	case KindMusic:
		return h.submitMusicTask(ctx, scope, payerKeyID, in)
	case KindSfx:
		return h.submitSfxTask(ctx, scope, payerKeyID, in)
	case KindImage, KindVideo:
	default:
		return Task{}, apierr.BadRequest("kind 只支持 image(文生图)、video(图生视频)、voice(音色创建)、tts(台词合成)、music(配乐)或 sfx(音效)")
	}
	// 视频任务的专属入参(24 号票对话框范式):结构化参考 video_refs、
	// 显式比例 ratio、时长 seconds(缺省 = 自动,不传维持厂商缺省)。
	// 12 号票的单串 image_url 照常兼容(落 image_ref 列,worker 两种形
	// 态都认);video_refs 与 image_url 同时出现时以 video_refs 为准。
	// 无任何参考 = 文生视频,合法提交。
	var seconds int64
	var imageRef string
	var videoRefs []VideoRef
	var ratio string
	if kind == KindVideo {
		if in.Seconds != nil {
			if *in.Seconds < 1 || *in.Seconds > int64(pricing.MaxCallItems) {
				return Task{}, apierr.BadRequest("seconds 需在 1 到 " +
					strconv.FormatInt(int64(pricing.MaxCallItems), 10) + " 之间")
			}
			seconds = *in.Seconds
		}
		ratio = strings.TrimSpace(in.Ratio)
		if utf8.RuneCountInString(ratio) > maxRatioRunes {
			return Task{}, apierr.BadRequest("ratio 最多 32 个字符")
		}
		if len(in.VideoRefs) > 0 {
			if strings.TrimSpace(in.ImageURL) != "" {
				return Task{}, apierr.BadRequest("video_refs 与 image_url 不能同时提供(image_url 是 12 号票的单串旧形态)")
			}
			counts := make(map[string]int, len(maxVideoRefsByRole))
			referenceCount := 0
			for _, raw := range in.VideoRefs {
				resolved, err := h.resolveVideoRef(ctx, raw)
				if err != nil {
					return Task{}, mapVideoRefError(err)
				}
				// 角色数量上限在前端同款纪律拒收(超限整条不收);素材
				// 去重不在此做 —— 同一素材扮两种角色对上游也有语义。
				if counts[resolved.Role]+1 > maxVideoRefsByRole[resolved.Role] {
					return Task{}, apierr.BadRequest(errVideoRefTooMany.Error())
				}
				// 三类参考合计上限(42 号票):与网关 references 契约同值,
				// 首帧/尾帧走单串不占额度。
				if resolved.Role != RoleFirstFrame && resolved.Role != RoleLastFrame {
					referenceCount++
					if referenceCount > maxVideoRefsTotal {
						return Task{}, apierr.BadRequest(errVideoRefTotalTooMany.Error())
					}
				}
				counts[resolved.Role]++
				videoRefs = append(videoRefs, resolved)
			}
		} else {
			// 单串参考图(12 号票旧形态):参考图片的两种引用 —— 厂商能拉
			// 取的 http(s) 地址原样透传;素材内容寻址路径(14 号票起图片节
			// 点普遍持有素材引用)由服务端解出素材行的厂商地址。内联 data:
			// URI 在这里就拒掉,不落成注定失败的任务行。
			imageRef = strings.TrimSpace(in.ImageURL)
			if imageRef != "" {
				resolved, err := h.resolveImageRef(ctx, imageRef)
				if err != nil {
					return Task{}, mapImageRefError(err)
				}
				imageRef = resolved
				if utf8.RuneCountInString(imageRef) > maxImageRefRunes {
					return Task{}, apierr.BadRequest("image_url 最多 4096 个字符")
				}
			}
		}
	}
	// 图生图的专属入参(21 号票):参考图片列表。逐条走与视频同一个解引
	// 用(顺序保留),超限在落任务行之前就拒;video 任务上不读,与上面的
	// seconds/image_url 对图片任务的态度对称。
	var imageRefs []string
	if kind == KindImage && len(in.ImageURLs) > 0 {
		if len(in.ImageURLs) > maxImageRefs {
			return Task{}, apierr.BadRequest("image_urls 最多 " +
				strconv.Itoa(maxImageRefs) + " 条")
		}
		for _, raw := range in.ImageURLs {
			resolved, err := h.resolveImageRef(ctx, strings.TrimSpace(raw))
			if err != nil {
				return Task{}, mapImageRefError(err)
			}
			if utf8.RuneCountInString(resolved) > maxImageRefRunes {
				return Task{}, apierr.BadRequest("image_urls 每条最多 4096 个字符")
			}
			imageRefs = append(imageRefs, resolved)
		}
	}
	// 全景生图(81 号票):仅图片任务、仅 sceneTypePanorama 一个枚举值 ——
	// 其他值在落任务行之前 400,与网关 /v1 的校验同形(严格全等,不 trim,
	// 行上的值就是上送的值);视频任务不读该字段(与 background 的态度
	// 对称,全景是图片任务的专属开关)。校验先于 prompt:豁免以它为据。
	sceneType := ""
	if kind == KindImage && in.SceneType != "" {
		if in.SceneType != sceneTypePanorama {
			return Task{}, apierr.BadRequest("scene_type 仅支持 " + sceneTypePanorama)
		}
		sceneType = in.SceneType
	}
	prompt := strings.TrimSpace(in.Prompt)
	// prompt 必填豁免(81 号票全景节点):scene_type=sceneTypePanorama 的生图
	// 形态放行空 prompt —— 原生全景上游不吃提示词(打样实证,参考图即
	// 身份,全景任务行 prompt 恒空串);非全景形态照旧必填,普通生图零
	// 变化。上游真跑时对多余 prompt 不消费,非空 prompt 落行保真溯源。
	if prompt == "" && sceneType != sceneTypePanorama {
		return Task{}, apierr.BadRequest("prompt 不能为空")
	}
	if utf8.RuneCountInString(prompt) > maxPromptRunes {
		return Task{}, apierr.BadRequest("prompt 最多 8000 个字符")
	}
	model := strings.TrimSpace(in.Model)
	if model == "" {
		return Task{}, apierr.BadRequest("model 不能为空")
	}
	if utf8.RuneCountInString(model) > pricing.ModelNameRunes {
		return Task{}, apierr.BadRequest("model 名最多 200 个字符")
	}
	size := strings.TrimSpace(in.Size)
	if utf8.RuneCountInString(size) > pricing.MaxSizeRunes {
		return Task{}, apierr.BadRequest("size 最多 64 个字符")
	}
	// 透明背景(37 号票):仅图片任务、仅 transparent 一个枚举值 —— 其他
	// 值在落任务行之前 400,与网关 /v1 的校验同形(严格全等,不 trim,
	// 行上的值就是上送的值);视频透明显式 out of scope,视频任务不读
	// 该字段。
	background := ""
	if kind == KindImage && in.Background != "" {
		if in.Background != "transparent" {
			return Task{}, apierr.BadRequest("background 仅支持 transparent")
		}
		background = in.Background
	}

	// 提交前先看价:模型没有按相应轨道计价时,生成注定失败 —— 让用户
	// 立刻知道,而不是排队后才在节点上看到失败。生图走按次轨(07 号票),
	// 视频走按秒轨(08 号票),互不串道。
	price, err := h.Models.ByModel(ctx, model)
	if errors.Is(err, pricing.ErrNotFound) {
		return Task{}, apierr.New(http.StatusBadRequest, "model_not_priced",
			"模型 "+model+" 未配置计价,请先在管理端配置价格")
	}
	if err != nil {
		return Task{}, storeError(err)
	}
	switch kind {
	case KindImage:
		if price.Unit != pricing.UnitCall || price.Call == nil {
			return Task{}, apierr.New(http.StatusBadRequest, "model_not_priced",
				"模型 "+model+" 不是按次计价的生图模型")
		}
	case KindVideo:
		// 视频按模型所配轨道结算(25 号票):second 或 token 皆收,其余
		// 轨道照旧拒绝 —— 与网关 /v1/videos 的计价校验同款放宽。
		if (price.Unit != pricing.UnitSecond || price.Call == nil) &&
			(price.Unit != pricing.UnitToken || price.Token == nil) {
			return Task{}, apierr.New(http.StatusBadRequest, "model_not_priced",
				"模型 "+model+" 不是按秒或按 token 计价的视频模型")
		}
	}
	return h.persistTask(ctx, scope, payerKeyID, Task{
		Kind: kind, Prompt: prompt, Model: model, Size: size, Ratio: ratio,
		Background: background, SceneType: sceneType,
		Seconds: seconds, ImageRef: imageRef, VideoRefs: videoRefs, ImageRefs: imageRefs,
	})
}

// persistTask mints the task id, stamps the scope facts(画布/IP 归属与
// 节点绑定)与付费 key,落一行 queued 任务并带回 —— 六类 kind 共用的落行
// 尾步,worker owns everything after this。
func (h *Handlers) persistTask(ctx context.Context, scope TaskScope, payerKeyID int64, t Task) (Task, error) {
	id, err := NewID()
	if err != nil {
		return Task{}, storeError(err)
	}
	t.ID = id
	t.CanvasID = scope.CanvasID
	t.NodeID = scope.NodeID
	t.IPID = scope.IPID
	t.PayerKeyID = payerKeyID
	task, err := h.Tasks.Create(ctx, t)
	if err != nil {
		return Task{}, storeError(err)
	}
	return task, nil
}

// RetryTask 是 Retry 的核心:把一行失败任务送回队列。行保留 id 与节点绑
// 定,编辑器的重试按钮照旧轮询同一任务;Agent 面按 payer_key_id 收窄可见
// 面后同样调它(id 命名空间按 canvasID 收窄,自由/IP 任务传 0)。网关未
// 配置时同码 503 拒绝(提交同纪律 —— 不把注定跑不动的任务重新入队)。
// 调用方付费的任务(PayerKeyID≠0)只在凭据已登记时回队:Agent 面先登记
// 再调;界面的重试按钮手里没有明文 key,放它回队只会以「调用方 key
// 不可用」再失败一次,不如当场说清去哪重试。
func (h *Handlers) RetryTask(ctx context.Context, id string, canvasID int64) (Task, error) {
	if err := h.requireGatewayErr(); err != nil {
		return Task{}, err
	}
	current, err := h.Tasks.Get(ctx, id)
	switch {
	case errors.Is(err, ErrNotFound):
		return Task{}, apierr.NotFoundErr("任务不存在")
	case err != nil:
		return Task{}, storeError(err)
	}
	if current.PayerKeyID != 0 {
		if _, ok := h.Payers.Resolve(id); !ok {
			return Task{}, apierr.ForbiddenErr("agent_paid_task",
				"这个任务由 Agent 面的调用方 key 付费,画布界面不能重试:让 agent 在 Agent 面重试,或在界面上重新生成")
		}
	}
	task, err := h.Tasks.ResetForRetry(ctx, id, canvasID)
	switch {
	case err == nil:
		return task, nil
	case errors.Is(err, ErrNotFound):
		return Task{}, apierr.NotFoundErr("任务不存在")
	case errors.Is(err, ErrNotRetryable):
		return Task{}, apierr.ConflictErr("task_not_retryable", "只有失败的任务可以重试")
	default:
		return Task{}, storeError(err)
	}
}

// CancelTask 是 Cancel 的核心(12 号票):the gateway task is canceled
// first —— 尽力而为,网关对在途任务照常本地取消并全额退预扣 —— then the
// row closes guarded on queued/running. gw 走传入的网关(网关按 key 校验
// 任务归属,Agent 面必须传调用方凭据的克隆;nil 时跳过远端取消,只做本地
// 收尾)。A worker finishing in parallel simply loses the race and its
// outcome is discarded; a task that already reached a terminal state is
// returned untouched(取消不改写历史,与网关的取消契约同形). Canceling
// before the submit was accepted (remote handle still empty) is a local
// close only — the worker notices the lost race when it tries to attach the
// handle and cancels the gateway task itself.
func (h *Handlers) CancelTask(ctx context.Context, gw Gateway, task Task) (Task, error) {
	if Terminal(task.Status) {
		return task, nil
	}
	if task.Kind != KindVideo {
		// 同步生图没有可撤销的提交(10 号票定案):取消语义只属于视频。
		return Task{}, apierr.ConflictErr("task_not_cancelable", "只有进行中的视频任务可以取消")
	}
	if task.RemoteTaskID != "" && gw != nil {
		if err := gw.CancelVideo(ctx, task.RemoteTaskID); err != nil {
			// 网关侧取消失败不拦本地取消:预扣最迟由 worker 的轮询超时
			// 兜底取消;这里只留日志。
			log.Printf("canvastask: cancel remote %s for %s: %v", task.RemoteTaskID, task.ID, err)
		}
	}
	fresh, err := h.Tasks.Cancel(ctx, task.ID, task.CanvasID)
	switch {
	case err == nil:
		return fresh, nil
	case errors.Is(err, ErrNotFound):
		return Task{}, apierr.NotFoundErr("任务不存在")
	case errors.Is(err, ErrNotCancelable):
		// 载入与更新之间被 worker 收尾抢先:终态既成,如实回放(行已被删
		// 则 404,与拆分前 loadTask 的口径一致)。
		final, err := h.Tasks.Get(ctx, task.ID)
		switch {
		case errors.Is(err, ErrNotFound):
			return Task{}, apierr.NotFoundErr("任务不存在")
		case err != nil:
			return Task{}, storeError(err)
		}
		return final, nil
	default:
		return Task{}, storeError(err)
	}
}

// 图生视频/图生图参考图解析的失败形状,与 promptgen 的视频引用解析同形:
// 引用形状不对(400)、素材不存在(404)、素材没有可用的厂商地址(400)、
// 内联 data: URI(400,data URI 进不了网关媒体契约 —— 12 号票同款决策)。
// 文案对两种任务通用(21 号票起列表条目走同一条解析)。
var (
	errImageRefEmpty     = errors.New("缺少参考图片地址(image_url)")
	errImageRefTooLong   = errors.New("参考地址最多 4096 个字符")
	errImageRefMalformed = errors.New("参考图必须是 http(s) 地址或 /api/assets/{id}/content 内容寻址路径")
	errImageRefInline    = errors.New("内联 base64 参考图不受支持,请使用带 http(s) 地址的图片素材")
	errImageAssetMissing = errors.New("素材不存在或已被删除")
	errImageAssetNoURL   = errors.New("该素材没有可用的 http(s) 原始地址,无法作为参考图")

	// 视频参考(24 号票)的专属失败形状:角色/种类不符、单角色超限是客
	// 户端的结构错误;地址解析失败复用 image 侧同款哨兵。
	errVideoRefEmpty        = errors.New("video_refs 条目缺少 url")
	errVideoRefBadRole      = errors.New("video_refs 的 role 必须是 first_frame/last_frame/reference_image/reference_video/reference_audio 之一,且 kind 与角色相符")
	errVideoRefTooMany      = errors.New("video_refs 角色数量超限(首帧/尾帧/参考视频/参考音频各 1,参考图最多 9)")
	errVideoRefTotalTooMany = errors.New("video_refs 参考条目合计超限(参考图/参考视频/参考音频合计最多 9)")
	errVideoAssetKind       = errors.New("素材种类与参考角色不符(首帧/尾帧/参考图须为图片素材,参考视频须为视频素材,参考音频须为音频素材)")
)

// assetContentPrefix 是素材内容寻址路径的形状(10 号票定案):14 号票起
// 图片节点普遍持有这个形式的引用,编辑器原样上送,由服务端解出素材行的
// 厂商地址供网关与上游拉取。
const assetContentPrefix = "/api/assets/"

// resolveMediaURL maps one media reference to the address the vendor fetches
// —— 图生图参考图与视频参考(24 号票)共用的解引用:http(s) 原样透传
// (素材行 kind 答 "",id 答 0,无从查证);素材内容寻址路径经素材表按
// 18 号票顺序解出(自有存储公网地址优先、厂商原址约 24h 回落),并顺带
// 回答素材行的 kind 与 id 供角色校验与 47 号票的 touch;内联 data: URI
// (直带或落过素材行的)都拒 —— 12 号票「data URI 进不了网关媒体契约」。
// 空串由调用方各自拒(两种契约的空值语义不同),长度上限同样由调用方在
// 解出的地址上统一把关。touch 由调用方在各自校验全部通过后执行
// (47 号票「校验失败不 touch」);任务行存的是已解析地址,重试复用行内
// 地址不再二次解引用,不重复计。
func (h *Handlers) resolveMediaURL(ctx context.Context, ref string) (addr, assetKind string, assetID int64, err error) {
	if strings.HasPrefix(ref, "http://") || strings.HasPrefix(ref, "https://") {
		return ref, "", 0, nil
	}
	if strings.HasPrefix(ref, "data:") {
		return "", "", 0, errImageRefInline
	}
	rest, ok := strings.CutPrefix(ref, assetContentPrefix)
	if !ok || !strings.HasSuffix(rest, "/content") {
		return "", "", 0, errImageRefMalformed
	}
	rest = strings.TrimSuffix(rest, "/content")
	id, err := strconv.ParseInt(rest, 10, 64)
	if err != nil || id < 1 {
		return "", "", 0, errImageRefMalformed
	}
	if h.Assets == nil {
		return "", "", 0, errImageAssetMissing
	}
	a, err := h.Assets.Get(ctx, id)
	if errors.Is(err, asset.ErrNotFound) {
		return "", "", 0, errImageAssetMissing
	}
	if err != nil {
		return "", "", 0, err
	}
	if addr, ok := asset.PublicAddress(a, h.publicBaseURL(ctx)); ok {
		return addr, a.Kind, a.ID, nil
	}
	if !strings.HasPrefix(a.URL, "http://") && !strings.HasPrefix(a.URL, "https://") {
		return "", "", 0, errImageAssetNoURL
	}
	return a.URL, a.Kind, a.ID, nil
}

// 翻唱参考(audio_ref,78 号票)的失败形状:引用形状不对/超长/无地址/
// data: 内联是 400,素材不存在是 404,kind 不符是 400 —— 与参考图同族,
// 文案按「参考音频」落。
var (
	errAudioRefInline    = errors.New("内联 data: URI 不受支持,请使用带 http(s) 地址的音频素材或素材内容寻址路径")
	errAudioRefMalformed = errors.New("audio_ref 必须是 http(s) 地址或 /api/assets/{id}/content 内容寻址路径")
	errAudioRefTooLong   = errors.New("audio_ref 地址最多 4096 个字符")
	errAudioRefMissing   = errors.New("参考音频素材不存在或已被删除")
	errAudioRefKind      = errors.New("参考音频必须是音频素材(kind=audio)")
	errAudioRefNoURL     = errors.New("该素材没有可用的 http(s) 地址,无法作为参考音频")
)

// resolveAudioRef maps the cover form's reference onto the address the
// vendor fetches(78 号票):http(s) 原样透传(素材身份无从查证,声明面
// 由上游裁决);素材内容寻址路径经素材表按 18 号票顺序解出(自有存储
// 公网地址优先、厂商原址约 24h 回落)并要求 kind=audio,解出即 touch
// (47 号票「校验通过才算」);data: 拒(12 号票契约)。返回值恒为可落
// 任务行的已解析地址 —— 行自足,worker 重提复用行内地址不再二次解引用、
// 不重复计。
func (h *Handlers) resolveAudioRef(ctx context.Context, ref string) (string, error) {
	if strings.HasPrefix(ref, "data:") {
		return "", errAudioRefInline
	}
	addr, assetKind, assetID, err := h.resolveMediaURL(ctx, ref)
	if err != nil {
		// resolveMediaURL 的形状哨兵是参考图文案;翻唱入口按自己的词表
		// 重映射(判定相同、文案归位)。
		switch {
		case errors.Is(err, errImageRefMalformed):
			return "", errAudioRefMalformed
		case errors.Is(err, errImageRefInline):
			return "", errAudioRefInline
		case errors.Is(err, errImageAssetMissing):
			return "", errAudioRefMissing
		case errors.Is(err, errImageAssetNoURL):
			return "", errAudioRefNoURL
		default:
			return "", err
		}
	}
	if utf8.RuneCountInString(addr) > maxImageRefRunes {
		return "", errAudioRefTooLong
	}
	if assetKind != "" && assetKind != asset.KindAudio {
		return "", errAudioRefKind
	}
	if assetID > 0 {
		h.touchAsset(ctx, assetID)
	}
	return addr, nil
}

// mapAudioRefError maps resolveAudioRef's sentinels onto their wire errors
// (与 mapImageRefError 同族:形状/超长/无地址/内联/kind 不符 400,素材缺失
// 404,其余按存储故障收尾)。
func mapAudioRefError(err error) error {
	switch {
	case errors.Is(err, errAudioRefMissing):
		return apierr.NotFoundErr(err.Error())
	case errors.Is(err, errAudioRefInline),
		errors.Is(err, errAudioRefMalformed),
		errors.Is(err, errAudioRefTooLong),
		errors.Is(err, errAudioRefKind),
		errors.Is(err, errAudioRefNoURL):
		return apierr.BadRequest(err.Error())
	default:
		return storeError(err)
	}
}

// touchAsset 记录一次「素材被服务端解引用」(47 号票):排序信号而非一致性
// 事实,尽力而为 —— 失败只留日志,不拦生成;行已消失(并发删除)不算错。
func (h *Handlers) touchAsset(ctx context.Context, id int64) {
	if err := h.Assets.TouchLastUsed(ctx, id); err != nil && !errors.Is(err, asset.ErrNotFound) {
		log.Printf("canvastask: touch asset %d last_used: %v", id, err)
	}
}

// resolveImageRef maps the editor's reference image to the address the
// vendor fetches(图生视频单串/图生图列表共用):解引用与 kind 回答见
// resolveMediaURL,这里只多拒空串;解出素材行即 touch(47 号票)—— 调用
// 方随后的地址长度校验是请求形状检查,不是素材语义校验,不回滚 touch。
func (h *Handlers) resolveImageRef(ctx context.Context, ref string) (string, error) {
	if ref == "" {
		return "", errImageRefEmpty
	}
	addr, _, assetID, err := h.resolveMediaURL(ctx, ref)
	if err != nil {
		return "", err
	}
	if assetID > 0 {
		h.touchAsset(ctx, assetID)
	}
	return addr, nil
}

// mapImageRefError maps resolveImageRef's sentinels onto their wire errors
// (原 failImageRef 的错误返回形态:形状/超长/无地址/内联 400,素材缺失
// 404,其余按存储故障收尾)。
func mapImageRefError(err error) error {
	switch {
	case errors.Is(err, errImageAssetMissing):
		return apierr.NotFoundErr(err.Error())
	case errors.Is(err, errImageRefEmpty),
		errors.Is(err, errImageRefTooLong),
		errors.Is(err, errImageRefMalformed),
		errors.Is(err, errImageRefInline),
		errors.Is(err, errImageAssetNoURL):
		return apierr.BadRequest(err.Error())
	default:
		return storeError(err)
	}
}

// publicBaseURL reads the configured public base through the optional
// provider; nil or empty means "not configured".
func (h *Handlers) publicBaseURL(ctx context.Context) string {
	if h.PublicBaseURL == nil {
		return ""
	}
	return h.PublicBaseURL(ctx)
}

// resolveVideoRef maps one wire-form video reference (24 号票) onto the
// resolved row form: the role must be known and its declared kind must
// match; the address dereferences through resolveMediaURL, and a content-
// addressed asset must carry the kind the role demands —— 首帧给了视频素
// 材这类结构错误在落任务行之前就拒掉(http(s) 地址无从查证,声明 kind
// 已与角色对齐)。角色数量上限由调用方在组装列表时按 maxVideoRefsByRole
// 计数把关(这里只看单条形状)。全部校验通过才 touch(47 号票「校验失败
// 不 touch」—— kind 不符或地址超长的拒收不刷新最近使用)。
func (h *Handlers) resolveVideoRef(ctx context.Context, in VideoRefInput) (VideoRef, error) {
	url := strings.TrimSpace(in.URL)
	role := strings.TrimSpace(in.Role)
	kind := strings.TrimSpace(in.Kind)
	if url == "" {
		return VideoRef{}, errVideoRefEmpty
	}
	wantKind, ok := videoRefRoleKind[role]
	if !ok || kind != wantKind {
		return VideoRef{}, errVideoRefBadRole
	}
	addr, assetKind, assetID, err := h.resolveMediaURL(ctx, url)
	if err != nil {
		return VideoRef{}, err
	}
	if utf8.RuneCountInString(addr) > maxImageRefRunes {
		return VideoRef{}, errImageRefTooLong
	}
	if assetKind != "" && assetKind != wantKind {
		return VideoRef{}, errVideoAssetKind
	}
	if assetID > 0 {
		h.touchAsset(ctx, assetID)
	}
	return VideoRef{URL: addr, Kind: kind, Role: role}, nil
}

// mapVideoRefError maps resolveVideoRef's sentinels onto their wire errors;
// the shared address sentinels answer the same shapes as mapImageRefError.
func mapVideoRefError(err error) error {
	switch {
	case errors.Is(err, errVideoRefEmpty),
		errors.Is(err, errVideoRefBadRole),
		errors.Is(err, errVideoAssetKind):
		return apierr.BadRequest(err.Error())
	default:
		return mapImageRefError(err)
	}
}

// videoRefRoleKind 是角色 → 媒体种类的正典映射:首帧/尾帧/参考图必为
// 图片,参考视频/参考音频各归其位。kind 声明与角色不符直接拒 —— 一条
// 「首帧视频」是客户端的 bug,不是上游该裁的语义。
var videoRefRoleKind = map[string]string{
	RoleFirstFrame:   asset.KindImage,
	RoleLastFrame:    asset.KindImage,
	RoleReferenceImg: asset.KindImage,
	RoleReferenceVid: asset.KindVideo,
	RoleReferenceAud: asset.KindAudio,
}

// maxVideoRefImages 是视频任务参考图上限(42 号票:与图生图 maxImageRefs
// 解耦,对齐 Seedance 2.0 官方口径 9 张;2.5 支持更多但网关 references
// 契约上限 9,不跟。43 号票图生图亦放宽到 9,两常量今日同值,仍各自独立
// 演进。上游真实上限仍是验证点,超限 4xx 透出即可)。
const maxVideoRefImages = 9

// maxVideoRefsTotal 是三类参考(reference_*)合计上限,与网关 /v1/videos 的
// references 数组上限同值(internal/relay maxVideoReferences,25 号票契约);
// 首帧/尾帧走 image/last_image 单串,不计入。
const maxVideoRefsTotal = 9

// maxVideoRefsByRole 是每个角色的数量上限(24 号票自限,前端同款纪律;
// 42 号票参考图放宽见 maxVideoRefImages):首帧/尾帧各 1,参考图 9,
// 参考视频/参考音频各 1。
var maxVideoRefsByRole = map[string]int{
	RoleFirstFrame:   1,
	RoleLastFrame:    1,
	RoleReferenceImg: maxVideoRefImages,
	RoleReferenceVid: 1,
	RoleReferenceAud: 1,
}

// submitVoiceTask 校验并落一行 音色创建 task(57 号票):表单事实就地校验
// (失败在落行前,不让注定失败的任务进队列)、克隆样本就地解出 http(s)
// 地址、定制次轨配价预检 —— 之后 worker 接手(选渠道 → create → 轮询
// → 台账落行)。
func (h *Handlers) submitVoiceTask(ctx context.Context, scope TaskScope, payerKeyID int64, in SubmitInput) (Task, error) {
	spec := in.Voice
	if spec == nil {
		return Task{}, apierr.BadRequest("kind=voice 需要提供 voice 表单 {mode, name, target_model, preview_text}")
	}
	mode := strings.TrimSpace(spec.Mode)
	if mode != voice.SourceModeDesign && mode != voice.SourceModeClone {
		return Task{}, apierr.BadRequest("mode 必须是 design(描述设计)或 clone(样本克隆)")
	}
	name := strings.TrimSpace(spec.Name)
	if name == "" {
		return Task{}, apierr.BadRequest("name 不能为空")
	}
	if utf8.RuneCountInString(name) > maxVoiceNameRunes {
		return Task{}, apierr.BadRequest("name 最多 255 个字符")
	}
	targetModel := strings.TrimSpace(spec.TargetModel)
	if targetModel == "" {
		return Task{}, apierr.BadRequest("target_model 不能为空")
	}
	if utf8.RuneCountInString(targetModel) > pricing.ModelNameRunes {
		return Task{}, apierr.BadRequest("target_model 最多 200 个字符")
	}
	voicePrompt := strings.TrimSpace(spec.VoicePrompt)
	previewText := strings.TrimSpace(spec.PreviewText)
	if mode == voice.SourceModeDesign {
		if voicePrompt == "" {
			return Task{}, apierr.BadRequest("design 模式需要提供 voice_prompt(音色描述)")
		}
		if utf8.RuneCountInString(voicePrompt) > maxVoicePromptRunes {
			return Task{}, apierr.BadRequest("voice_prompt 最多 500 个字符")
		}
	}
	if n := utf8.RuneCountInString(previewText); n < minPreviewTextRunes || n > maxPreviewTextRunes {
		return Task{}, apierr.BadRequest(fmt.Sprintf("preview_text 需在 %d 到 %d 个字符之间", minPreviewTextRunes, maxPreviewTextRunes))
	}

	out := VoiceSpec{
		Mode:        mode,
		Name:        name,
		TargetModel: targetModel,
		VoicePrompt: voicePrompt,
		PreviewText: previewText,
	}
	if mode == voice.SourceModeClone {
		addr, err := h.resolveAudioSample(ctx, spec.SampleAssetID)
		if err != nil {
			return Task{}, mapAudioSampleError(err)
		}
		out.SampleAssetID = spec.SampleAssetID
		out.AudioURL = addr
	}

	// 提交前先看价:音色定制走 voice-enrollment 的按次轨(56 号票),
	// 未配价或轨道不符的提交注定失败,当场拒绝。
	price, err := h.Models.ByModel(ctx, enrollmentModel)
	if errors.Is(err, pricing.ErrNotFound) {
		return Task{}, apierr.New(http.StatusBadRequest, "model_not_priced",
			"音色定制模型 voice-enrollment 未配置计价,请先在管理端配置价格")
	}
	if err != nil {
		return Task{}, storeError(err)
	}
	if price.Unit != pricing.UnitCall || price.Call == nil {
		return Task{}, apierr.New(http.StatusBadRequest, "model_not_priced",
			"模型 voice-enrollment 不是按次计价的音色定制模型")
	}

	return h.persistTask(ctx, scope, payerKeyID, Task{
		Kind: KindVoice, Prompt: previewText, Model: targetModel, VoiceSpec: out,
	})
}

// submitTtsTask 校验并落一行 台词合成 task(57 号票):运行时读台账行取
// 钉定渠道与上游句柄,这里只校验台账行当前可用、文本长度与字符轨配价 ——
// 台词落任务行 prompt 列(原文计费口径与网关一致,不 trim)。
func (h *Handlers) submitTtsTask(ctx context.Context, scope TaskScope, payerKeyID int64, in SubmitInput) (Task, error) {
	spec := in.Tts
	if spec == nil || spec.VoiceLedgerID < 1 {
		return Task{}, apierr.BadRequest("kind=tts 需要提供 tts 表单 {voice_ledger_id, text}")
	}
	if h.Voices == nil {
		return Task{}, storeError(errors.New("tts submit without a voices store (装配缺口)"))
	}
	ledger, err := h.Voices.Get(ctx, spec.VoiceLedgerID)
	if errors.Is(err, voice.ErrVoiceNotFound) {
		return Task{}, apierr.BadRequest("音色不存在或已被删除")
	}
	if err != nil {
		return Task{}, storeError(err)
	}
	if ledger.Status != voice.StatusOK {
		return Task{}, apierr.BadRequest("音色「" + ledger.Name + "」当前状态 " + ledger.Status + ",尚不可合成台词")
	}
	if n := utf8.RuneCountInString(spec.Text); n < 1 {
		return Task{}, apierr.BadRequest("text 不能为空")
	} else if n > maxSpeechTextRunes {
		return Task{}, apierr.BadRequest(fmt.Sprintf("text 最多 %d 个字符", maxSpeechTextRunes))
	}
	instruction := strings.TrimSpace(spec.Instruction)
	if utf8.RuneCountInString(instruction) > maxInstructionRunes {
		return Task{}, apierr.BadRequest(fmt.Sprintf("instruction 最多 %d 个字符", maxInstructionRunes))
	}

	price, err := h.Models.ByModel(ctx, ledger.TargetModel)
	if errors.Is(err, pricing.ErrNotFound) {
		return Task{}, apierr.New(http.StatusBadRequest, "model_not_priced",
			"模型 "+ledger.TargetModel+" 未配置计价,请先在管理端配置价格")
	}
	if err != nil {
		return Task{}, storeError(err)
	}
	if price.Unit != pricing.UnitCharacter || price.Character == nil {
		return Task{}, apierr.New(http.StatusBadRequest, "model_not_priced",
			"模型 "+ledger.TargetModel+" 不是按字符计价的台词合成模型")
	}

	return h.persistTask(ctx, scope, payerKeyID, Task{
		Kind: KindTts, Prompt: spec.Text, Model: ledger.TargetModel,
		VoiceSpec: VoiceSpec{LedgerID: spec.VoiceLedgerID, Instruction: instruction},
	})
}

// resolveAudioSample maps the clone form's sample asset id onto the address
// the vendor fetches (57 号票):素材行 kind 必须是 audio,解析顺序与参考图
// 同一条(18 号票:自有存储公网地址优先、厂商原址约 24h 回落),data:
// URI 与无地址行拒绝 —— 与「data URI 进不了网关媒体契约」同款纪律。解出
// 即 touch(47 号票「校验通过才算」)。
func (h *Handlers) resolveAudioSample(ctx context.Context, assetID int64) (string, error) {
	if assetID < 1 {
		return "", errAudioSampleMissing
	}
	if h.Assets == nil {
		return "", errAudioSampleAssetMissing
	}
	a, err := h.Assets.Get(ctx, assetID)
	if errors.Is(err, asset.ErrNotFound) {
		return "", errAudioSampleAssetMissing
	}
	if err != nil {
		return "", err
	}
	if a.Kind != asset.KindAudio {
		return "", errAudioSampleKind
	}
	if addr, ok := asset.PublicAddress(a, h.publicBaseURL(ctx)); ok {
		h.touchAsset(ctx, assetID)
		return addr, nil
	}
	if strings.HasPrefix(a.URL, "http://") || strings.HasPrefix(a.URL, "https://") {
		if utf8.RuneCountInString(a.URL) > maxImageRefRunes {
			return "", errAudioSampleTooLong
		}
		h.touchAsset(ctx, assetID)
		return a.URL, nil
	}
	return "", errAudioSampleNoURL
}

// 克隆样本解析的失败形状(与参考图同族):400 形状错/类型不符/无地址,
// 404 素材不存在。
var (
	errAudioSampleEmpty        = errors.New("clone 模式需要提供声音样本素材(sample_asset_id)")
	errAudioSampleAssetMissing = errors.New("声音样本素材不存在或已被删除")
	errAudioSampleKind         = errors.New("声音样本必须是音频素材(kind=audio)")
	errAudioSampleNoURL        = errors.New("该素材没有可用的 http(s) 地址,无法作为声音样本")
	errAudioSampleTooLong      = errors.New("样本地址最多 4096 个字符")
	errAudioSampleMissing      = errAudioSampleEmpty
)

// mapAudioSampleError maps resolveAudioSample's sentinels onto their wire
// errors.
func mapAudioSampleError(err error) error {
	switch {
	case errors.Is(err, errAudioSampleAssetMissing):
		return apierr.NotFoundErr(err.Error())
	case errors.Is(err, errAudioSampleEmpty),
		errors.Is(err, errAudioSampleKind),
		errors.Is(err, errAudioSampleNoURL),
		errors.Is(err, errAudioSampleTooLong):
		return apierr.BadRequest(err.Error())
	default:
		return storeError(err)
	}
}

// maxMusicPromptRunes 是配乐风格描述的上限(60 号票,与 relay/mps.go 的
// mpsMaxPromptRunes 同源 —— MPS Prompt 厂商上限 2000 字);超限在落任务
// 行之前就拒,不让注定失败的任务进队列。
const maxMusicPromptRunes = 2000

// maxMusicLyricsRunes 是歌词上限(62 号票,与 relay/music.go 的
// maxMusicLyricsRunes 同源);改一边要同步另一边。
const maxMusicLyricsRunes = 3500

// submitMusicTask 校验并落一行 配乐/歌曲/翻唱 task(60/62/78 号票):
// prompt 是风格描述(1–2000 字,对齐 MPS Prompt 上限)、model 须按次配价
// (预检照 submitVoiceTask 先例 —— 注定失败的提交在落行前拒绝);62 号票
// 追加歌曲事实:instrumental(缺省 true)与 lyrics(≤3500),纯音乐显式
// 携带歌词 400(与网关 /v1/audio/music 同款互斥校验);78 号票追加翻唱
// 参考 audio_ref(可选单串,非空即服务端解引用 —— 素材内容寻址要求素材
// 行 kind=audio 并解出厂商可达地址落行,http(s) 直通,data: 拒;解引用
// 成功 touch last_used,47 号票「服务端解引用即算」),行内落已解析地址
// 保持「提交时解析、行自足」纪律(24 号票 video_refs 先例),素材 id 不
// 进任务行(音频节点 data 持有 ref_asset_id 供显示与溯源);music-models
// 目录命中由前端下拉与网关调度两端裁(canvas 不持有渠道维度,与
// voice/tts 同款)。产物是 kind=audio 素材行,事实落任务行的
// prompt/model/lyrics/instrumental/audio_ref 列(kind 仍为 music,cover
// 由前端 source:'cover' 与 audio_ref 列区分)。
func (h *Handlers) submitMusicTask(ctx context.Context, scope TaskScope, payerKeyID int64, in SubmitInput) (Task, error) {
	prompt := strings.TrimSpace(in.Prompt)
	// prompt 必填豁免(79 号票「风格 prompt 选填」的画布面落地):同曲换
	// 词形状(audio_ref 非空 + 歌词非空)放行空 prompt —— 参考曲与新词已
	// 是身份描述,风格选填;2000 上限恒适用。cover 表单 prompt 必填,实际
	// 不产生 promptless cover 行;普通歌曲行照旧必填。行级语义由公开名区
	// 分,选非 mureka 名由网关 400 兜底(canvas 不持渠道维度,78 号票
	// 「不按模型特判」纪律;网关侧 prepareMusic 同源豁免按候选渠道分型)。
	relyric := strings.TrimSpace(in.AudioRef) != "" && strings.TrimSpace(in.Lyrics) != ""
	if n := utf8.RuneCountInString(prompt); n < 1 && !relyric {
		return Task{}, apierr.BadRequest("prompt 不能为空")
	} else if n > maxMusicPromptRunes {
		return Task{}, apierr.BadRequest(fmt.Sprintf("prompt 最多 %d 个字符", maxMusicPromptRunes))
	}
	instrumental := true
	if in.Instrumental != nil {
		instrumental = *in.Instrumental
	}
	if n := utf8.RuneCountInString(in.Lyrics); n > maxMusicLyricsRunes {
		return Task{}, apierr.BadRequest(fmt.Sprintf("lyrics 最多 %d 个字符", maxMusicLyricsRunes))
	}
	if instrumental && strings.TrimSpace(in.Lyrics) != "" {
		return Task{}, apierr.BadRequest("纯音乐(instrumental=true)不能携带歌词;请关闭人声开关或清空歌词")
	}
	// 78 号票翻唱参考:可选,非空即服务端解引用后落行(空 = 普通音乐/
	// 歌曲任务,提交形状与 62 号票逐字段一致)。解析失败按请求形状 400/
	// 404 拒收,不落注定失败的任务行。
	audioRef := ""
	if ref := strings.TrimSpace(in.AudioRef); ref != "" {
		addr, err := h.resolveAudioRef(ctx, ref)
		if err != nil {
			return Task{}, mapAudioRefError(err)
		}
		audioRef = addr
	}
	model := strings.TrimSpace(in.Model)
	if model == "" {
		return Task{}, apierr.BadRequest("model 不能为空")
	}
	if utf8.RuneCountInString(model) > pricing.ModelNameRunes {
		return Task{}, apierr.BadRequest("model 名最多 200 个字符")
	}

	// 提交前先看价:配乐按次轨(一任务一首),未配价或轨道不符的提交
	// 注定失败,当场拒绝。
	price, err := h.Models.ByModel(ctx, model)
	if errors.Is(err, pricing.ErrNotFound) {
		return Task{}, apierr.New(http.StatusBadRequest, "model_not_priced",
			"模型 "+model+" 未配置计价,请先在管理端配置价格")
	}
	if err != nil {
		return Task{}, storeError(err)
	}
	if price.Unit != pricing.UnitCall || price.Call == nil {
		return Task{}, apierr.New(http.StatusBadRequest, "model_not_priced",
			"模型 "+model+" 不是按次计价的配乐模型")
	}

	// 80 号票旋律保持强度:可选闭域 [0,1],携带越界当场 400(不落注定
	// 失败的任务行;负数、>1、NaN/Inf 都拒 —— 与网关 prepareMusic 同源
	// 口径);nil = 未携带落 NULL,走上游缺省。
	if in.CoverStrength != nil && coverStrengthOutOfRange(*in.CoverStrength) {
		return Task{}, apierr.BadRequest("cover_strength 需在 0 到 1 之间")
	}
	return h.persistTask(ctx, scope, payerKeyID, Task{
		Kind: KindMusic, Prompt: prompt, Model: model,
		Lyrics: in.Lyrics, Instrumental: instrumental, AudioRef: audioRef,
		CoverStrength: in.CoverStrength,
	})
}

// maxSfxTextRunes 是音效描述的上限(61 号票,与 relay/sfx.go 的
// maxSfxTextRunes 同源 —— 对齐配乐 prompt 先例取 2000);改一边要同步另一边。
const maxSfxTextRunes = 2000

// sfx 秒数域(61 号票):网关统一 1–30 预校验(Kling 模型域 [3,10] 交上游裁)。
const (
	sfxMinSeconds = int64(1)
	sfxMaxSeconds = int64(30)
)

// submitSfxTask 校验并落一行 音效 task(61 号票):prompt 是音效描述
// (1–2000 字,trim 后计),seconds 复用 video 的既有列(不加列,1–30),
// model 须按秒配价(预检照 submitMusicTask 先例 —— 注定失败的提交在落行
// 前拒绝);sfx-models 目录命中由前端下拉与网关调度两端裁。产物是
// kind=audio 素材行,事实落任务行的 prompt/model/seconds 列。
func (h *Handlers) submitSfxTask(ctx context.Context, scope TaskScope, payerKeyID int64, in SubmitInput) (Task, error) {
	text := strings.TrimSpace(in.Prompt)
	if n := utf8.RuneCountInString(text); n < 1 {
		return Task{}, apierr.BadRequest("描述不能为空")
	} else if n > maxSfxTextRunes {
		return Task{}, apierr.BadRequest(fmt.Sprintf("描述最多 %d 个字符", maxSfxTextRunes))
	}
	if in.Seconds == nil || *in.Seconds < sfxMinSeconds || *in.Seconds > sfxMaxSeconds {
		return Task{}, apierr.BadRequest(fmt.Sprintf("seconds 需在 %d 到 %d 之间", sfxMinSeconds, sfxMaxSeconds))
	}
	model := strings.TrimSpace(in.Model)
	if model == "" {
		return Task{}, apierr.BadRequest("model 不能为空")
	}
	if utf8.RuneCountInString(model) > pricing.ModelNameRunes {
		return Task{}, apierr.BadRequest("model 名最多 200 个字符")
	}

	// 提交前先看价:音效按秒轨(单价 × seconds 预扣,网关实结定格),
	// 未配价或轨道不符的提交注定失败,当场拒绝。
	price, err := h.Models.ByModel(ctx, model)
	if errors.Is(err, pricing.ErrNotFound) {
		return Task{}, apierr.New(http.StatusBadRequest, "model_not_priced",
			"模型 "+model+" 未配置计价,请先在管理端配置价格")
	}
	if err != nil {
		return Task{}, storeError(err)
	}
	if price.Unit != pricing.UnitSecond || price.Call == nil {
		return Task{}, apierr.New(http.StatusBadRequest, "model_not_priced",
			"模型 "+model+" 不是按秒计价的音效模型")
	}

	return h.persistTask(ctx, scope, payerKeyID, Task{
		Kind: KindSfx, Prompt: text, Model: model, Seconds: *in.Seconds,
	})
}

// coverStrengthOutOfRange reports whether one client-supplied cover_strength
// is outside the closed [0,1] domain(80 号票:负数、>1、NaN/Inf 都拒;
// 与 relay 侧同名 helper 同一判定,两边各自包内私有 —— 改一边要同步另一
// 边,与 maxMusicLyricsRunes 同一条「两端同源」纪律)。
func coverStrengthOutOfRange(v float64) bool {
	return math.IsNaN(v) || math.IsInf(v, 0) || v < 0 || v > 1
}

// SubmitSheet 走完 IPCreate 的全部校验与落行:IP 存在性、角色归属、变体
// 隶属、类型枚举、模型/尺寸/背景形状、参考图解引用与按次轨配价预检,
// 然后 by BuildSheetPrompt 拼装 prompt 落行(70 号票定案,拼装落任务行可
// 审计)。任务行 canvas_id=0、node_id 空、ip_id 携归属;错误一律
// *apierr.Error。payerKeyID 语义与 Submit 同(98 号票调用方付费)。
func (h *Handlers) SubmitSheet(ctx context.Context, ipID int64, payerKeyID int64, in SheetInput) (Task, error) {
	// 单次 GetIP 回答存在性(ErrIPNotFound → 404)并把行带回 —— prompt
	// 的风格段复用同一行。
	ip, err := h.IPs.GetIP(ctx, ipID)
	if errors.Is(err, canvas.ErrIPNotFound) {
		return Task{}, apierr.NotFoundErr("IP 企划不存在")
	}
	if err != nil {
		return Task{}, storeError(err)
	}
	if err := h.requireGatewayErr(); err != nil {
		return Task{}, err
	}
	if in.CharacterID < 1 {
		return Task{}, apierr.BadRequest("character_id 必须是正整数")
	}
	if in.VariantID < 1 {
		return Task{}, apierr.BadRequest("variant_id 必须是正整数")
	}
	// 角色必须存在且严格属于本 IP(52 号票消费面同款校验;跨 IP 即按
	// 不存在答 404,不泄露其他 IP 的目录)。
	ch, err := h.Characters.GetCharacter(ctx, in.CharacterID)
	if errors.Is(err, character.ErrCharacterNotFound) || (err == nil && ch.IPID != ipID) {
		return Task{}, apierr.NotFoundErr("角色不存在或不属于本 IP")
	}
	if err != nil {
		return Task{}, storeError(err)
	}
	variantName, variantNote, variantPalette, ok := variantFacts(ch, in.VariantID)
	if !ok {
		return Task{}, apierr.BadRequest("变体不属于该角色")
	}
	sheetType := strings.TrimSpace(in.SheetType)
	if sheetType == "" {
		// 缺省 = 默认档三视图(前端下拉同默认)。
		sheetType = SheetTypes[0]
	}
	if !validSheetType(sheetType) {
		return Task{}, apierr.BadRequest("sheet_type 必须是三视图、多视图、表情集、色板、光照色板或姿态之一")
	}
	model := strings.TrimSpace(in.Model)
	if model == "" {
		return Task{}, apierr.BadRequest("model 不能为空")
	}
	if utf8.RuneCountInString(model) > pricing.ModelNameRunes {
		return Task{}, apierr.BadRequest("model 名最多 200 个字符")
	}
	size := strings.TrimSpace(in.Size)
	if utf8.RuneCountInString(size) > pricing.MaxSizeRunes {
		return Task{}, apierr.BadRequest("size 最多 64 个字符")
	}
	// 透明背景与画布 image 任务同款校验(37 号票):仅 transparent 一个
	// 枚举值,严格全等不 trim。
	background := ""
	if in.Background != "" {
		if in.Background != "transparent" {
			return Task{}, apierr.BadRequest("background 仅支持 transparent")
		}
		background = in.Background
	}
	// 参考图(70 号票 B3:变体已存设定图默认带最近一张,可手动移除):
	// 与画布图生图同一条解引用(data: URI 拒、逐条解析、超限拒)。
	var imageRefs []string
	if len(in.ImageURLs) > 0 {
		if len(in.ImageURLs) > ipCreateMaxImageRefs {
			return Task{}, apierr.BadRequest("image_urls 最多 " + strconv.Itoa(ipCreateMaxImageRefs) + " 条")
		}
		for _, raw := range in.ImageURLs {
			resolved, err := h.resolveImageRef(ctx, strings.TrimSpace(raw))
			if err != nil {
				return Task{}, mapImageRefError(err)
			}
			if utf8.RuneCountInString(resolved) > maxImageRefRunes {
				return Task{}, apierr.BadRequest("image_urls 每条最多 4096 个字符")
			}
			imageRefs = append(imageRefs, resolved)
		}
	}
	// 提交前先看价:生图按次轨,未配价/轨道不符的提交注定失败,当场拒绝
	// (画布 image 任务同款)。
	price, err := h.Models.ByModel(ctx, model)
	if errors.Is(err, pricing.ErrNotFound) {
		return Task{}, apierr.New(http.StatusBadRequest, "model_not_priced",
			"模型 "+model+" 未配置计价,请先在管理端配置价格")
	}
	if err != nil {
		return Task{}, storeError(err)
	}
	if price.Unit != pricing.UnitCall || price.Call == nil {
		return Task{}, apierr.New(http.StatusBadRequest, "model_not_priced",
			"模型 "+model+" 不是按次计价的生图模型")
	}

	// IP 画面风格(69 号票)拼段:入口单次 GetIP 已把行带回,这里只取
	// Style —— 风格是增益不是前置,未配/为空即无风格段,不拦生成。
	style := ip.Style
	prompt := BuildSheetPrompt(sheetType, SheetFacts{
		Name:        ch.Name,
		Alias:       ch.Alias,
		Description: ch.Description,
		Detail:      ch.Detail,
		VariantName: variantName,
		VariantNote: variantNote,
		Palette:     variantPalette,
	}, style)

	return h.persistTask(ctx, TaskScope{IPID: ipID}, payerKeyID, Task{
		Kind: KindImage, Prompt: prompt, Model: model, Size: size,
		Background: background, ImageRefs: imageRefs,
	})
}

// ModelCatalog 是模型目录的服务面形状(wire 与旧 gin.H{"models","prices"}
// 逐字节同构):Models 是排序后的公开模型名,Prices 是轨道投影的带价摘要
// (38 号票)。两字段恒非 nil(空目录 = 空切片/空映射),JSON 序列化与旧
// 响应体一致 —— 两个传输面共用。与 promptgen.ModelCatalog 同形而各自
// 定义(两包互不依赖,98 号票 WP-B/WP-E 各抽各的);改字段两边同改。
type ModelCatalog struct {
	Models []string                        `json:"models"`
	Prices map[string]pricing.PriceSummary `json:"prices"`
}

// ImageCatalog answers the call-track models a text-to-image submit may use
// (10 号票),capability 收窄图片/全景两档(88 号票;未知值由传输层在入口
// 拒 —— HTTP 面的 ?capability 只此一档)。
func (h *ModelHandlers) ImageCatalog(ctx context.Context, capability pricing.Capability) (ModelCatalog, error) {
	// 渠道维度:全景模型同样走 images 渠道。
	return h.trackCatalog(ctx, pricing.UnitCall, capability, channel.CapImages)
}

// VideoCatalog answers the second-track models an image-to-video submit may
// use(12 号票):second 轨全部 + 带折算表的 token 轨(25 号票视频 token
// 价;聊天 token 价整表为空,TokenPrice.HasVideoRates 判别不歧义)。
func (h *ModelHandlers) VideoCatalog(ctx context.Context) (ModelCatalog, error) {
	prices, err := h.Prices.List(ctx)
	if err != nil {
		log.Printf("canvastask: list prices: %v", err)
		return ModelCatalog{}, apierr.InternalErr("服务内部错误,请稍后再试")
	}
	capable, err := h.capableChannels(ctx, channel.CapVideos)
	if err != nil {
		log.Printf("canvastask: list channels: %v", err)
		return ModelCatalog{}, apierr.InternalErr("服务内部错误,请稍后再试")
	}
	catalog := ModelCatalog{
		Models: make([]string, 0, len(prices)),
		Prices: make(map[string]pricing.PriceSummary, len(prices)),
	}
	for _, p := range prices {
		trackMatch := false
		switch {
		case p.Unit == pricing.UnitSecond && p.Call != nil:
			trackMatch = true
		case p.Unit == pricing.UnitToken && p.Token != nil && p.Token.HasVideoRates():
			trackMatch = true
		}
		if !trackMatch {
			continue
		}
		catalog.Prices[p.PublicModel] = p.Summary() // 38 号票:目录随行带价,前端做预估
		// 88 号票:prices 维持轨道投影不按能力/渠道收窄,只收窄 models。
		if !p.HasCapability(pricing.CapVideos) || !capable[p.PublicModel] {
			continue
		}
		catalog.Models = append(catalog.Models, p.PublicModel)
	}
	sort.Strings(catalog.Models)
	return catalog, nil
}

// trackCatalog answers the public model names on one item track that declare
// the requested model capability and are servable by an enabled channel with
// the requested channel capability (88 号票三重交集;旧语义是「计价表按轨道
// 的纯投影」,渠道侧只在网关调度兜底 —— 混列病根,已推翻)。prices 映射
// 随行带人类人民币单价与系数(38 号票),维持该端点的轨道投影、不按能力
// /渠道收窄(旁路消费者 enrollmentPrice = imagePrices['voice-enrollment']
// 等依赖它),只收窄 models 名单、形状不变。(原 listTrack 的服务函数形态。)
func (h *ModelHandlers) trackCatalog(ctx context.Context, unit pricing.Unit, capability pricing.Capability, channelCap channel.Capability) (ModelCatalog, error) {
	prices, err := h.Prices.List(ctx)
	if err != nil {
		log.Printf("canvastask: list prices: %v", err)
		return ModelCatalog{}, apierr.InternalErr("服务内部错误,请稍后再试")
	}
	capable, err := h.capableChannels(ctx, channelCap)
	if err != nil {
		log.Printf("canvastask: list channels: %v", err)
		return ModelCatalog{}, apierr.InternalErr("服务内部错误,请稍后再试")
	}
	catalog := ModelCatalog{
		Models: make([]string, 0, len(prices)),
		Prices: make(map[string]pricing.PriceSummary, len(prices)),
	}
	for _, p := range prices {
		if p.Unit != unit || p.Call == nil {
			continue
		}
		catalog.Prices[p.PublicModel] = p.Summary() // 轨道投影,不按能力/渠道收窄
		if !p.HasCapability(capability) {
			continue
		}
		if !capable[p.PublicModel] {
			continue
		}
		catalog.Models = append(catalog.Models, p.PublicModel)
	}
	sort.Strings(catalog.Models)
	return catalog, nil
}

// capableChannels unions the model_map of enabled channels carrying the
// requested channel capability. 缺一行都是装配缺口:Channels 为 nil 以 500
// 暴露(生产装配恒非 nil)。与 promptgen.ModelHandlers.capableChannels
// 同构(那边只取聊天能力);两包互不依赖,各自一份,改口径两边同改。
func (h *ModelHandlers) capableChannels(ctx context.Context, need channel.Capability) (map[string]bool, error) {
	if h.Channels == nil {
		return nil, errors.New("canvastask: model catalog has no channel store wired")
	}
	channels, err := h.Channels.List(ctx)
	if err != nil {
		return nil, err
	}
	capable := make(map[string]bool, len(channels))
	for _, ch := range channels {
		if !ch.Enabled || !ch.HasCapability(need) {
			continue
		}
		for public := range ch.ModelMap {
			capable[public] = true
		}
	}
	return capable, nil
}
