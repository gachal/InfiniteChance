package promptgen

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/gin-gonic/gin"

	"github.com/gachal/InfiniteChance/internal/apierr"
	"github.com/gachal/InfiniteChance/internal/asset"
	"github.com/gachal/InfiniteChance/internal/canvas"
	"github.com/gachal/InfiniteChance/internal/channel"
	"github.com/gachal/InfiniteChance/internal/character"
	"github.com/gachal/InfiniteChance/internal/pricing"
	"github.com/gachal/InfiniteChance/internal/prompttemplate"
)

// 输入上限与既有约定对齐:node_id 与节点 id 列约定同宽(VARCHAR(128)),
// model 走 pricing 的公开模型名上限,topic 是用户手输的一段话,
// media_url 对齐 canvastask 参考图地址的上限(厂商可拉取的 http(s) 地址
// 或素材内容寻址路径)。
const (
	maxNodeIDRunes   = 128
	maxTopicRunes    = 4000
	maxMediaRefRunes = 4096
)

// 单条消息的媒体附件上限(32 号票,混合允许):图片对齐 21 号票图生图
// image_urls ≤4,视频对齐 24 号票参考视频 ≤1(聊天轨视频分节计价贵,
// 1 条封顶是成本护栏);保守自限,上游不认时 4xx 原样透出。
const (
	maxMediaImagesPerMessage = 4
	maxMediaVideosPerMessage = 1
)

// maxCharacterSectionRunes 是回传固化设定段的长度上限(52 号票历史固化):
// 固化段只会是本服务自己渲染的文本,上界 = 单请求 20 个角色 × 满额字段
// (名字/别名 255 + 简介 1024 + 设定 20000 + 段框架)的渲染结果,再留
// 余量取整 —— 合法回传永不触顶,超限即客户端异常,按明显失控整单拒绝。
const maxCharacterSectionRunes = 500000

// missingAssetSessionHint 拼在素材缺失错误后的行动指引(32 号票):历史
// 媒体全量重发,历史里引用的素材被删后每一轮都会撞同一个 404,指路开新
// 会话而不是静默降级。
const missingAssetSessionHint = ";若引用的素材已被删除,请开新会话后重试"

// TemplateSource is the slice of the template store the handlers need: the
// action fetches the chosen template per request, so admin edits take effect
// immediately (no cache — 11 号票的「即时反映」).
type TemplateSource interface {
	Get(ctx context.Context, id int64) (prompttemplate.Template, error)
	ListEnabled(ctx context.Context) ([]prompttemplate.Template, error)
}

// CanvasGetter is the slice of the canvas store the handlers need: a
// generation belongs to an existing canvas.
type CanvasGetter interface {
	Get(ctx context.Context, id int64) (canvas.Canvas, error)
}

// CharacterSource is the slice of the character store the handlers need
// (52 号票设定文本注入):会话首轮按 character_ids 逐个取角色最新数据,
// 校验存在性与 IP 归属后渲染设定段;后续轮次回传固化段(历史固化),
// 不再走本接口。只取角色级字段,不碰变体/设定图。
type CharacterSource interface {
	GetCharacter(ctx context.Context, id int64) (character.Character, error)
}

// IPGetter is the slice of the IP store the Agent stream needs(69 号票):
// 每次带工具的会话按请求读画布所属 IP 的画面风格注入导演系统提示词(目录
// 按请求读表先例,无缓存 —— IP 编辑改风格、set_style 落库后下一请求即见)。
type IPGetter interface {
	GetIP(ctx context.Context, id int64) (canvas.IP, error)
}

// AssetGetter is the slice of the asset store the handlers need: a video
// reference in the content-addressed form resolves through it to the
// address the asset row holds.
type AssetGetter interface {
	Get(ctx context.Context, id int64) (asset.Asset, error)
	TouchLastUsed(ctx context.Context, id int64) error
}

// ModelPricer is the slice of the pricing store the handlers need: the
// submit-time price check and the chat-model catalog.
type ModelPricer interface {
	List(ctx context.Context) ([]pricing.Price, error)
	ByModel(ctx context.Context, publicModel string) (pricing.Price, error)
}

// Gateway is the slice of the gateway client the handlers need; tests
// substitute fakes. StreamChat backs the 31 号票 streaming variant of the
// prompt generation (same conversation, stream=true on the relay);
// StreamChatTurn backs the 63 号票 Agent tool loop (tool_calls delta 聚合).
type Gateway interface {
	GenerateChat(ctx context.Context, req ChatRequest) (ChatResult, error)
	StreamChat(ctx context.Context, req ChatRequest, onDelta func(string)) error
	StreamChatTurn(ctx context.Context, req ChatRequest, onDelta func(string)) (StreamTurn, error)
}

// Handlers serves the creator prompt-generation endpoints. canvas/server
// mounts them on the authed /canvases group. A nil Gateway means
// canvas/server runs without a service key: generations are refused up
// front instead of failing after the user waits.
type Handlers struct {
	Templates TemplateSource
	Canvases  CanvasGetter
	Assets    AssetGetter
	// Characters 承载角色设定注入(52 号票):nil 时带 character_ids 的
	// 请求按装配缺口回答 500,不带则不受影响(反推/分析不注入)。
	Characters CharacterSource
	// IPs 承载画面风格注入(69 号票):带工具的 Agent 会话按请求读画布
	// 所属 IP 的 style 拼进导演系统提示词末尾;nil = 不注入(装配宽容
	// 路径,生产装配恒非 nil)。
	IPs     IPGetter
	Models  ModelPricer
	Gateway Gateway
	// AgentTools 是 Agent 工具循环可调用的领域工具(63 号票):nil 等价
	// 空注册表——请求不带 tools 字段,端点退化为普通流式会话 + done 帧。
	// 66 号票在此装配六个领域工具。
	AgentTools *AgentToolRegistry
	// PublicBaseURL answers the configured public base address of the
	// object storage for LLM-reachable media resolution (18 号票解析顺序:
	// 自有公网地址优先、厂商原址回落)。19 号票落地 settings 前没有配置
	// 来源,留 nil = 未配置,解析行为与升级前一致。
	PublicBaseURL func(ctx context.Context) string
}

// RegisterRoutes mounts (relative to the group, which the binary mounts at
// /canvases behind the JWT middleware, alongside the canvas CRUD routes):
//
//	POST /:id/generate-prompt        — {node_id?, template_id?, topic, model, history?} → text
//	POST /:id/generate-prompt/stream — 同请求体,SSE 增量返回(31 号票)
//	POST /:id/agent/stream           — 同请求体,Agent 工具循环 SSE(63 号票)
//	POST /:id/reverse-prompt         — {node_id?, video_url, model} → text
//	POST /:id/analyze                — {node_id?, media_url, media_kind, model} → text
//	POST /:id/translate-lyrics       — {text, model} → text(78 号票翻唱歌词英→中)
func RegisterRoutes(group *gin.RouterGroup, h *Handlers) {
	group.POST("/:id/generate-prompt", h.Generate)
	group.POST("/:id/generate-prompt/stream", h.GenerateStream)
	group.POST("/:id/agent/stream", h.AgentStream)
	group.POST("/:id/reverse-prompt", h.Reverse)
	group.POST("/:id/analyze", h.Analyze)
	group.POST("/:id/translate-lyrics", h.TranslateLyrics)
}

// generateInput 的导出形(GenerateInput)与 reverseInput / analyzeInput /
// translateLyricsInput(ReverseInput / AnalyzeInput / TranslateInput)在
// core.go —— 98 号票 WP-E 把四个动作的核心抽成可被 Agent 面直调的服务
// 函数,gin 层只负责绑定路径 id、装载作用域与序列化应答。

// chatMediaIn is one media attachment on a conversation turn (32 号票):
// ref 是素材内容寻址路径或厂商 http(s) 地址,kind 声明 image|video。
type chatMediaIn struct {
	Ref  string `json:"ref"`
	Kind string `json:"kind"`
}

// chatTurnIn is one history turn of the Agent node's multi-round conversation
// (29 号票):role+content,user/assistant 交替,由编辑器随节点 data 持久化;
// 32 号票起 user 轮可带 media(assistant 恒纯文本),resolved 是服务端解出
// 的 LLM 可达地址(不参与 JSON)。
type chatTurnIn struct {
	Role     string        `json:"role"`
	Content  string        `json:"content"`
	Media    []chatMediaIn `json:"media"`
	resolved []MediaPart
}

// agentHistoryMaxMessages 是服务端收下的历史消息条数上限:与前端「20 轮
// 上限、超出截断最旧」的纪律同宽(一轮 = 一条 user + 一条 assistant),
// 超限整单拒绝 —— 历史裁剪是编辑器的职责,服务端只挡明显失控的请求。
const agentHistoryMaxMessages = 40

// maxCharacterIDsPerRequest 是单次注入的角色数上限(52 号票):设定注入
// 直接放大首条指令的 token 开销,20 个角色对单管理员形态已是失控量级,
// 超限整单拒绝 —— 与历史条数上限同一护栏哲学。
const maxCharacterIDsPerRequest = 20

// builtinPromptInstruction 是未选技能时的通用「提示词书写」首条指令(29
// 号票,反推/分析固定指令先例):与技能同形带 {topic} 占位,渲染后作会话
// 首条 user 消息。多轮里它钉住首轮主题,后续输入作为追加的 user 消息表达
// 修改意见。
const builtinPromptInstruction = "你是提示词工程师。本次对话的主题是「{topic}」:请据此写一段可直接用于 AI 生图或生视频模型的提示词," +
	"覆盖主体与场景、构图与镜头、光影与色调、风格质感;" +
	"主题之后的输入都是对当前提示词的修改意见,请在已有提示词的基础上按意见改写,保持前后连贯。" +
	"只输出提示词本身,不要任何解释、前缀或分点,用一段连贯的文字完成。"

// normalizeHistory validates the conversation history: 每轮 role 必须是
// user|assistant、内容非空且与 topic 同宽,总轮数不超上限;32 号票起 user
// 轮可带媒体附件(assistant 恒纯文本),逐条过媒体形状校验。
func normalizeHistory(raw []chatTurnIn) ([]chatTurnIn, error) {
	turns := make([]chatTurnIn, 0, len(raw))
	for _, t := range raw {
		role := strings.TrimSpace(t.Role)
		content := strings.TrimSpace(t.Content)
		if role != "user" && role != "assistant" {
			return nil, fmt.Errorf("history 的 role 必须是 user 或 assistant")
		}
		if content == "" {
			return nil, fmt.Errorf("history 的 content 不能为空")
		}
		if utf8.RuneCountInString(content) > maxTopicRunes {
			return nil, fmt.Errorf("history 单条内容最多 %d 个字符", maxTopicRunes)
		}
		media, err := normalizeTurnMedia(t.Media)
		if err != nil {
			return nil, err
		}
		if role == "assistant" && len(media) > 0 {
			return nil, fmt.Errorf("history 的 assistant 轮不能携带媒体,media 只允许挂在 user 轮")
		}
		turns = append(turns, chatTurnIn{Role: role, Content: content, Media: media})
	}
	if len(turns) > agentHistoryMaxMessages {
		return nil, fmt.Errorf("history 最多 %d 条(20 轮),请在编辑器里开新会话", agentHistoryMaxMessages)
	}
	return turns, nil
}

// normalizeTurnMedia validates one message's media attachments (32 号票):
// kind ∈ image|video、ref 非空且与媒体地址同宽,单条消息 ≤4 图 + ≤1 视频
// (图片对齐 21 号票 image_urls、视频对齐 24 号票参考视频;混合允许,
// 超限整单拒绝 —— 前端同款纪律,服务端只挡明显失控的请求)。
func normalizeTurnMedia(raw []chatMediaIn) ([]chatMediaIn, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	media := make([]chatMediaIn, 0, len(raw))
	images, videos := 0, 0
	for _, m := range raw {
		kind := strings.TrimSpace(m.Kind)
		if kind != MediaKindImage && kind != MediaKindVideo {
			return nil, fmt.Errorf("媒体的 kind 必须是 image 或 video")
		}
		ref := strings.TrimSpace(m.Ref)
		if ref == "" {
			return nil, fmt.Errorf("媒体的 ref 不能为空")
		}
		if utf8.RuneCountInString(ref) > maxMediaRefRunes {
			return nil, fmt.Errorf("媒体的 ref 最多 %d 个字符", maxMediaRefRunes)
		}
		if kind == MediaKindImage {
			images++
		} else {
			videos++
		}
		media = append(media, chatMediaIn{Ref: ref, Kind: kind})
	}
	if images > maxMediaImagesPerMessage {
		return nil, fmt.Errorf("单条消息最多 %d 张图片", maxMediaImagesPerMessage)
	}
	if videos > maxMediaVideosPerMessage {
		return nil, fmt.Errorf("单条消息最多 %d 个视频", maxMediaVideosPerMessage)
	}
	return media, nil
}

// conversationMessages renders the final chat messages (29 号票验证点的
// 形状,32 号票多模态化):首条指令(技能渲染文本,技能可选)+ 历史 +
// 本轮输入。首轮主题取历史里最早一条 user 消息 —— 会话中指令钉住首轮
// 主题,本轮输入只作为最后一条 user 消息表达修改意见。带媒体的 user 轮
// content 走分节数组(媒体在前、该轮文本在后,17 号票形状),无媒体轮
// 恒纯文本,指令首条恒纯文本 —— 首轮(无历史)带媒体时媒体随指令分节,
// 否则媒体无处可挂。历史媒体全量重发:每轮请求解出会话出现过的全部媒体。
// characterSection 非空时(52 号票)拼在渲染后的技能文本之后、仍属首条
// 指令 —— 角色设定段对模型是背景资料,永远先于任何一轮用户输入。
func conversationMessages(instructionText string, characterSection string, history []chatTurnIn, topic string, currentMedia []MediaPart) []ChatMessage {
	firstTopic := topic
	for _, t := range history {
		if t.Role == "user" {
			firstTopic = t.Content
			break
		}
	}
	instruction := strings.ReplaceAll(instructionText, prompttemplate.TopicPlaceholder, firstTopic)
	if characterSection != "" {
		instruction += "\n\n" + characterSection
	}
	msgs := make([]ChatMessage, 0, len(history)+2)
	if len(history) == 0 {
		if len(currentMedia) > 0 {
			return []ChatMessage{{Role: "user", Parts: MediaTextParts(currentMedia, instruction)}}
		}
		return []ChatMessage{{Role: "user", Content: instruction}}
	}
	msgs = append(msgs, ChatMessage{Role: "user", Content: instruction})
	for _, t := range history {
		if len(t.resolved) > 0 {
			msgs = append(msgs, ChatMessage{Role: t.Role, Parts: MediaTextParts(t.resolved, t.Content)})
			continue
		}
		msgs = append(msgs, ChatMessage{Role: t.Role, Content: t.Content})
	}
	if len(currentMedia) > 0 {
		msgs = append(msgs, ChatMessage{Role: "user", Parts: MediaTextParts(currentMedia, topic)})
	} else {
		msgs = append(msgs, ChatMessage{Role: "user", Content: topic})
	}
	return msgs
}

// generatePrep 与 prepareGenerate(校验前置)在 core.go —— 三个生成端点
// (同步/流式/Agent 工具循环)共用同一套 ctx 版前置,gin 层装载作用域后
// 调它,校验失败经 apierr.Respond 落成与既有形状逐字相同的 JSON 错误。

// characterSectionHeader 是每个角色的设定段首行标记(52 号票票面形状)。
const characterSectionHeader = "【角色设定】"

// characterSection renders one character's 设定段(52 号票票面固定形状):
// 只带角色级字段(name/alias/description/detail),变体名与服装描述不注入
// —— 视觉一致性走 51 号票的图像锚,不靠文本描述钉住。空可选字段照常出
// 行(名字恒有值,字段缺失如实留白,不替用户编内容)。
func characterSection(ch character.Character) string {
	var b strings.Builder
	b.WriteString(characterSectionHeader + "\n")
	b.WriteString("名字:" + ch.Name + "\n")
	b.WriteString("别名:" + ch.Alias + "\n")
	b.WriteString("简介:" + ch.Description + "\n")
	b.WriteString("设定:\n")
	b.WriteString(ch.Detail)
	return b.String()
}

// resolveCharacterSection 在 core.go(98 号票 WP-E 抽出的 ctx 版,归属基准
// 改按 scope.IPID,自由作用域 IPID=0 时 character_ids 必空)。

// Generate renders the chosen template with the topic and relays it through
// the gateway chat surface. The text comes back to the editor synchronously:
// prompt generation is an ordinary chat call, not a task — nothing queues,
// nothing polls, and the node write happens client-side via autosave. 核心
// 在 GenerateText(core.go),这里只剩绑定与应答。
func (h *Handlers) Generate(c *gin.Context) {
	scope, ok := h.canvasScope(c)
	if !ok {
		return
	}
	var in GenerateInput
	if err := c.ShouldBindJSON(&in); err != nil {
		apierr.InvalidRequest(c, "请求体必须是 {template_id?, topic, model} JSON")
		return
	}
	scope.NodeID = in.NodeID
	result, err := h.GenerateText(c.Request.Context(), h.Gateway, scope, in)
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	// 响应随行带回本轮实际注入的设定段(52 号票历史固化):首轮注入时
	// 编辑器把它持久进节点 data,后续轮次原样回传 —— 渲染只在服务端,
	// 客户端只搬运。未注入时为空串。
	c.JSON(http.StatusOK, gin.H{"text": result.Text, "character_section": result.CharacterSection})
}

// sseDataFrame 是一帧 SSE data 事件的前缀;载荷恒为 JSON(换行已转义),
// 单帧即合法事件。
var sseDataFrame = []byte("data: ")

// GenerateStream relays the same conversation as Generate but as server-sent
// events (31 号票):deltas reach the editor while the model is still writing.
// 帧形状 —— data: {"character_section":"…"} 本轮注入的设定段(52 号票历史
// 固化,仅注入时出现在流首)、data: {"delta":"…"} 增量、data:
// {"error":{code,message}} 流中失败、data: [DONE] 成功收尾。
// X-Accel-Buffering: no 让 nginx 按请求关 proxy_buffering(gzip_types 不含
// text/event-stream,无压缩缓冲),部署反代与 dev 代理都无需另配。失败语义:
// 已下发的增量不回收 —— 编辑器保留部分文本,不追加历史不投递;网关已按
// 聊天轨完成记账/退款。
func (h *Handlers) GenerateStream(c *gin.Context) {
	scope, ok := h.canvasScope(c)
	if !ok {
		return
	}
	var in GenerateInput
	if err := c.ShouldBindJSON(&in); err != nil {
		apierr.InvalidRequest(c, "请求体必须是 {template_id?, topic, model} JSON")
		return
	}
	scope.NodeID = in.NodeID
	prep, err := h.prepareGenerate(c.Request.Context(), h.Gateway, scope, in)
	if err != nil {
		apierr.Respond(c, err)
		return
	}

	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	c.Header("Connection", "keep-alive")
	c.Header("X-Accel-Buffering", "no")
	c.Status(http.StatusOK)

	writeEvent := func(payload []byte) {
		out := make([]byte, 0, len(sseDataFrame)+len(payload)+2)
		out = append(out, sseDataFrame...)
		out = append(out, payload...)
		out = append(out, '\n', '\n')
		_, _ = c.Writer.Write(out)
		c.Writer.Flush()
	}

	// 设定段随流带回(52 号票历史固化):与同步响应同形 —— 注入时编辑器
	// 据此把设定文本持久进节点 data,后续轮次原样回传。增量之前先发,旧
	// 客户端不认识的帧按既定纪律跳过不打断。
	if prep.characterSection != "" {
		if body, mErr := json.Marshal(gin.H{"character_section": prep.characterSection}); mErr == nil {
			writeEvent(body)
		}
	}

	err = h.Gateway.StreamChat(c.Request.Context(), ChatRequest{
		Model:        prep.model,
		Conversation: conversationMessages(prep.instructionText, prep.characterSection, prep.history, prep.topic, prep.currentMedia),
		Source:       canvasSource(prep.canvasID, prep.nodeID, "prompt"),
	}, func(delta string) {
		body, mErr := json.Marshal(gin.H{"delta": delta})
		if mErr != nil {
			return
		}
		writeEvent(body)
	})
	if err != nil {
		log.Printf("promptgen: %s %s: gateway stream: %v", c.Request.Method, c.Request.URL.Path, err)
		if body, mErr := json.Marshal(gin.H{
			"error": gin.H{"code": "upstream_error", "message": err.Error()},
		}); mErr == nil {
			writeEvent(body)
		}
		return
	}
	writeEvent(sseDoneMarker)
}

// chatModelPriced 在 core.go(98 号票 WP-E 抽出的 ctx 版)。

// reverseInstruction is the fixed analysis brief for video-to-prompt (13 号
// 票). 与 generate-prompt 不同,这里没有模板依赖 —— 反推的诉求恒定:把
// 画面与运动写成一段可复用的提示词。输出语言跟随指令(中文)。
const reverseInstruction = "请分析这段视频,反推出一段可直接用于生成同样效果的提示词,供文生图或图生视频模型使用。" +
	"提示词需要覆盖画面与运动:画面包括主体与场景、构图与镜头、光影与色调、风格质感;" +
	"运动包括主体的动作与变化、镜头的推拉摇移与节奏。" +
	"只输出提示词本身,不要任何解释、前缀或分点,用一段连贯的文字完成。"

// Reverse analyses an existing video and answers a prompt that describes it:
// the video rides to a vision-capable chat model as a video_url content part
// through the gateway's chat surface — 同步聊天调用而非画布任务,用量按
// token 计费入网关用量日志(来源标记区分反推)。文本回到编辑器,由它落为
// 新的提示词节点衔接后续生图/生视频动作。核心在 ReverseText(core.go)。
func (h *Handlers) Reverse(c *gin.Context) {
	scope, ok := h.canvasScope(c)
	if !ok {
		return
	}
	var in ReverseInput
	if err := c.ShouldBindJSON(&in); err != nil {
		apierr.InvalidRequest(c, "请求体必须是 {video_url, model} JSON")
		return
	}
	scope.NodeID = in.NodeID
	text, err := h.ReverseText(c.Request.Context(), h.Gateway, scope, in)
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"text": text})
}

// analyzeInstruction is the fixed analysis brief (17 号票,固定常量同
// reverseInstruction 先例,无模板依赖 —— 可配置的分析模板需要多占位符
// 的模板系统,超出 MVP):视频输出结构化分镜 markdown(分镜表 + 整体
// 风格概述),图片输出同一套观察维度的画面理解。输出语言跟随指令(中文)。
const analyzeInstruction = "请分析这段媒体,输出结构化的中文 markdown 分析报告。" +
	"若输入是视频:先给分镜表(markdown 表格,列为「序号|时间码|画面内容|镜头运动|转场|声音台词」,逐镜头一行)," +
	"再给整体风格概述(画面基调、色调光影、节奏与叙事手法)。" +
	"若输入是图片:按画面内容、构图与镜头、光影色调、风格质感四节描述。" +
	"只输出分析报告本身,不要任何解释、前缀或结语。"

// Analyze understands an existing video or image and answers a structured
// markdown report (storyboard table for video): the media rides to a vision
// chat model as a video_url / image_url content part through the gateway's
// chat surface — 同步聊天调用而非画布任务(11/13 号票先例),用量按
// token 计费入网关用量日志(来源标记 gen=analyze)。文本回到编辑器,由
// 它写入分析节点(先落图后调用,编辑器负责)。核心在 AnalyzeText(core.go)。
func (h *Handlers) Analyze(c *gin.Context) {
	scope, ok := h.canvasScope(c)
	if !ok {
		return
	}
	var in AnalyzeInput
	if err := c.ShouldBindJSON(&in); err != nil {
		apierr.InvalidRequest(c, "请求体必须是 {media_url, media_kind, model} JSON")
		return
	}
	scope.NodeID = in.NodeID
	text, err := h.AnalyzeText(c.Request.Context(), h.Gateway, scope, in)
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"text": text})
}

// maxTranslateLyricsRunes 是翻译歌词的上限(78 号票,与 canvastask 的
// maxMusicLyricsRunes 同源 —— 翻译的输入就是 music 歌词框的内容,同宽才
// 不会出现表单能装、端点拒收的缝)。
const maxTranslateLyricsRunes = 3500

// translateLyricsInstruction is the fixed translation brief (78 号票,17 号
// 票分析指令先例,固定常量无模板依赖 —— 可配置的翻译模板同样需要模板
// 系统):翻成中文、逐行对齐原词、音节数尽量贴近以保可唱性、保留
// [Verse]/[Chorus] 等结构标记。输出语言恒中文(78 号票:翻译方向固定)。
const translateLyricsInstruction = "请把下面的歌词翻译成中文,供歌曲翻唱(以原曲为参考音频重新演唱)使用。" +
	"要求:逐行对齐原词,每行译文的音节数尽量贴近原文行,保证配上原曲旋律仍然可唱;" +
	"保留 [Verse]、[Chorus]、[Bridge] 等结构标记与空行,不增删行;" +
	"只输出翻译结果本身,不要任何解释、前缀或结语。"

// TranslateLyrics translates the lyrics into Chinese for a cover(78 号票
// 一键翻译):同步聊天调用而非画布任务 —— 与「生成提示词」同族,token
// 轨计费,来源标记 gen=lyrics-translate;不进 canvas_tasks、不进生成记录
// 面板。译文回到编辑器由它回填歌词框(替换原内容,人工可再改),发送仍
// 走人工确认 —— 翻译是草稿辅助,不是自动改词链(确认式,不静默改词)。
func (h *Handlers) TranslateLyrics(c *gin.Context) {
	scope, ok := h.canvasScope(c)
	if !ok {
		return
	}
	var in TranslateInput
	if err := c.ShouldBindJSON(&in); err != nil {
		apierr.InvalidRequest(c, "请求体必须是 {text, model} JSON")
		return
	}
	text, err := h.TranslateText(c.Request.Context(), h.Gateway, scope, in)
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"text": text})
}

// 媒体引用解析的失败形状:引用形状不对(400)、素材不存在(404)、素材
// 种类与请求不符(400)、内联 data: URI 媒体(400,12 号票同款决策:
// data URI 进不了网关媒体契约 —— 无论是直接携带还是素材落库的 b64 产物,
// 边界处同码同因地拒绝,不留给网关预扣或上游拒收去炸难懂的错)。哨兵只
// 标原因;用户可见的文案与错误码按端点补齐(field 名反推是 video_url、
// 分析是 media_url;内联拒绝码 13 号票定 video_inline_unsupported、
// 17 号票定 media_inline_unsupported),resolveMedia 保持纯解析。
var (
	errMediaRefMalformed = errors.New("media reference must be an http(s) URL or a /api/assets/{id}/content path")
	errMediaAssetMissing = errors.New("asset does not exist or has been deleted")
	errMediaAssetKind    = errors.New("asset kind does not match the requested media kind, or holds no usable address")
	errMediaAssetInline  = errors.New("asset holds an inline base64 payload and cannot ride as multimodal input")
)

// assetContentPrefix 是素材内容寻址路径的形状(10 号票定案):节点在厂商
// 回 b64 时持有的正是这个形式,编辑器原样上送,由服务端解出真实地址。
const assetContentPrefix = "/api/assets/"

// resolveMedia maps the editor's media reference to the address the vendor
// fetches; kind selects which asset kind a content-addressed reference must
// be. An http(s) URL passes through untouched; a content-addressed asset
// resolves through the store with 18 号票的顺序:自有存储公网地址(object_key
// 拼 public_base_url,永久)优先,厂商原址(约 24h 过期)回落;an inline
// data: URI — carried directly or stored in the asset row — is refused
// (12 号票对参考图的同款决策),与其让几 MB 的请求体在网关预扣/上游拒收处
// 炸难懂的错,不如在解析时就说明原因。素材行解析成功即 touch last_used_at
// (47 号票「解引用即算」,Agent 媒体附件/反推/分析共用此入口)。
func (h *Handlers) resolveMedia(ctx context.Context, ref string, kind string) (string, error) {
	if strings.HasPrefix(ref, "http://") || strings.HasPrefix(ref, "https://") {
		return ref, nil
	}
	if strings.HasPrefix(ref, "data:") {
		return "", errMediaAssetInline
	}
	rest, ok := strings.CutPrefix(ref, assetContentPrefix)
	if !ok {
		return "", errMediaRefMalformed
	}
	idPart, suffix, found := strings.Cut(rest, "/")
	id, err := strconv.ParseInt(idPart, 10, 64)
	if err != nil || id < 1 || !found || suffix != "content" {
		return "", errMediaRefMalformed
	}
	a, err := h.Assets.Get(ctx, id)
	if errors.Is(err, asset.ErrNotFound) {
		return "", errMediaAssetMissing
	}
	if err != nil {
		return "", err
	}
	if a.Kind != kind {
		return "", errMediaAssetKind
	}
	if addr, ok := asset.PublicAddress(a, h.publicBaseURL(ctx)); ok {
		h.touchAsset(ctx, a.ID)
		return addr, nil
	}
	if a.URL == "" {
		// 上传素材(url 为空)在未配公网地址时解析不出 — 「还没有可用
		// 的产物地址」如实相告,19 号票配置后即通。
		return "", errMediaAssetKind
	}
	if !strings.HasPrefix(a.URL, "http://") && !strings.HasPrefix(a.URL, "https://") {
		return "", errMediaAssetInline
	}
	h.touchAsset(ctx, a.ID)
	return a.URL, nil
}

// touchAsset 记录一次「素材被服务端解引用」(47 号票):排序信号而非一致性
// 事实,尽力而为 —— 失败只留日志,不拦消息发送;行已消失(并发删除)不算错。
func (h *Handlers) touchAsset(ctx context.Context, id int64) {
	if err := h.Assets.TouchLastUsed(ctx, id); err != nil && !errors.Is(err, asset.ErrNotFound) {
		log.Printf("promptgen: touch asset %d last_used: %v", id, err)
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

// resolveMediaRefs 与 failMediaRef 在 core.go(98 号票 WP-E 抽出的 ctx 版,
// 失败映射成 *apierr.Error 由传输层落成响应)。

// canvasSource renders the canvas origin mark the gateway's usage log groups
// canvas spend by (10 号票的 source 列约定):synchronous actions carry no
// task id — the node binding and the action live in the mark. The prompt
// generation signs gen=prompt, the video reverse gen=video-prompt.
func canvasSource(canvasID int64, nodeID, action string) string {
	if nodeID == "" {
		return fmt.Sprintf("canvas=%d gen=%s", canvasID, action)
	}
	return fmt.Sprintf("canvas=%d node=%s gen=%s", canvasID, nodeID, action)
}

// requireGateway guards generations that cannot possibly run when no
// service key is configured.
func (h *Handlers) requireGateway(c *gin.Context) bool {
	if h.Gateway != nil {
		return true
	}
	apierr.Write(c, http.StatusServiceUnavailable, "gateway_unconfigured",
		"画布服务未配置网关服务 key(CANVAS_SERVICE_KEY),暂时不能生成")
	return false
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

// canvasScope 装载 JWT 面提示词端点的公共前置(与既有校验序逐字同序):
// 路径画布 id 必须是正整数、画布必须存在(取 IPID 作角色归属校验基准)、
// 网关必须已装配。任一步失败已按既有形状应答,ok=false。Agent 面的自由
// 作用域(CanvasID=0)不经此处 —— 它直接构造 Scope 调核心函数,不查画布
// (98 号票)。
func (h *Handlers) canvasScope(c *gin.Context) (Scope, bool) {
	canvasID, ok := bindID(c)
	if !ok {
		return Scope{}, false
	}
	cv, err := h.Canvases.Get(c.Request.Context(), canvasID)
	if err != nil {
		h.failCanvas(c, err)
		return Scope{}, false
	}
	if !h.requireGateway(c) {
		return Scope{}, false
	}
	return Scope{CanvasID: canvasID, IPID: cv.IPID}, true
}

func (h *Handlers) failCanvas(c *gin.Context, err error) {
	if errors.Is(err, canvas.ErrNotFound) {
		apierr.NotFound(c, "画布不存在")
		return
	}
	log.Printf("promptgen: %s %s: %v", c.Request.Method, c.Request.URL.Path, err)
	apierr.Internal(c, "服务内部错误,请稍后再试")
}

func (h *Handlers) failStore(c *gin.Context, err error) {
	log.Printf("promptgen: %s %s: %v", c.Request.Method, c.Request.URL.Path, err)
	apierr.Internal(c, "服务内部错误,请稍后再试")
}

// CatalogHandlers serves the editor's skill catalog (29 号票 UI 改名,路径
// 不动): enabled templates only, read from the store per request so admin
// edits land immediately.
type CatalogHandlers struct {
	Templates TemplateSource
}

// RegisterCatalogRoutes mounts (relative to the group, mounted at
// /prompt-templates behind the JWT middleware):
//
//	GET / — enabled skills as {id, name, description, target} options
func RegisterCatalogRoutes(group *gin.RouterGroup, h *CatalogHandlers) {
	group.GET("", h.List)
}

// List 序列化 TemplateCatalog 的计算结果(core.go);gin 包装层只应答。
func (h *CatalogHandlers) List(c *gin.Context) {
	options, err := h.TemplateCatalog(c.Request.Context())
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"templates": options})
}

// ModelHandlers serves the chat-model catalog for the editor's generate UI:
// the public models priced on the token track — exactly what a prompt
// generation may use. 88 号票起目录口径 = 渠道能力 ∩ 计价轨道 ∩ 模型能力
// 三重交集。
type ModelHandlers struct {
	Prices ModelPricer
	// Channels 是渠道目录的只读依赖(88 号票):目录只列「启用且具备 chat
	// 渠道能力、model_map 含该模型」的渠道可服务的模型。nil = 装配缺口,
	// 目录以 500 暴露(生产装配恒非 nil)。
	Channels ChannelLister
}

// ChannelLister is the slice of the channel store the catalog needs. 内存
// 过滤启用渠道是既有惯例(relay 同款),不新加 SQL 查询。
type ChannelLister interface {
	List(ctx context.Context) ([]channel.Channel, error)
}

// RegisterModelRoutes mounts (relative to the group, mounted at
// /prompt-models behind the JWT middleware):
//
//	GET / — token-track public model names
func RegisterModelRoutes(group *gin.RouterGroup, h *ModelHandlers) {
	group.GET("", h.List)
}

// List 序列化 PromptCatalog 的计算结果(core.go);gin 包装层只应答。
func (h *ModelHandlers) List(c *gin.Context) {
	catalog, err := h.PromptCatalog(c.Request.Context())
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	c.JSON(http.StatusOK, catalog)
}
