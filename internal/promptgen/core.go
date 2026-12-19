package promptgen

// 98 号票 WP-E:提示词四件套(生成/反推/分析/翻译)与两个目录的核心函数。
// 校验、媒体解引用、计价裁决、来源标记全部在这里完成,错误一律是
// *apierr.Error(状态码/code/文案与 JWT 面今天的 HTTP 响应逐字一致),由
// 调用方自带的网关 client(gw)发起上游调用 —— JWT 面传服务级 key 的
// client,98 号票 Agent 面传调用方 key 的 client,互不耦合 gin.Context。
//
// 作用域:CanvasID=0 合法 = 无画布作用域(Agent 面的自由调用),核心函数
// 不查画布;角色归属校验按 scope.IPID 为基准,IPID=0 时任何 character_ids
// 都注入不了(角色必属某个 IP,校验映射与 JWT 面同码:404/400)。
// 节点绑定统一走 scope.NodeID(HTTP 层把请求体的 node_id 抄入;来源标记
// 与用量归因用它),入参结构体里的 node_id 字段只是 wire 形状的保留。

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/gachal/InfiniteChance/internal/apierr"
	"github.com/gachal/InfiniteChance/internal/asset"
	"github.com/gachal/InfiniteChance/internal/channel"
	"github.com/gachal/InfiniteChance/internal/character"
	"github.com/gachal/InfiniteChance/internal/pricing"
	"github.com/gachal/InfiniteChance/internal/prompttemplate"
)

// Scope 是提示词类调用的作用域:CanvasID=0 合法 = 无画布作用域(98 号票
// Agent 面的自由调用),此时不查画布,角色归属校验按 IPID(0 时
// character_ids 必须为空)。NodeID 是节点绑定(来源标记与用量归因;
// 可空),HTTP 层从请求体的 node_id 抄入。
type Scope struct {
	CanvasID int64
	IPID     int64
	NodeID   string
}

// GenerateInput 是「生成提示词」的入参(原 generateInput 的导出形,json
// 标签与 JWT 面逐字相同)。NodeID 只作 wire 形状保留,节点绑定走
// scope.NodeID。
type GenerateInput struct {
	NodeID string `json:"node_id"`
	// TemplateID 可选(29 号票技能改为可选):0/缺省 = 未选技能,用内置
	// 通用「提示词书写」指令作首条;> 0 按技能目录裁决存在与启用。
	TemplateID int64        `json:"template_id"`
	Topic      string       `json:"topic"`
	Model      string       `json:"model"`
	History    []chatTurnIn `json:"history"`
	// Media 是本轮输入携带的媒体附件(32 号票):素材内容寻址路径或厂商
	// http(s) 地址,服务端解出 LLM 可达地址;历史轮的媒体随各轮自带。
	Media []chatMediaIn `json:"media"`
	// CharacterIDs 是本轮注入的角色(52 号票,可选):按选择序逐个取最新
	// 角色数据渲染「【角色设定】」段拼进首条指令;空/缺省 = 不注入。
	// 历史固化(52 号票)后它只在会话首轮(或注入配置变更后的首轮)上送
	// —— 后续轮次改带 CharacterSection 回传已固化文本。
	CharacterIDs []int64 `json:"character_ids"`
	// CharacterSection 是已固化的「【角色设定】」段(52 号票历史固化,
	// 可选):客户端把首轮响应带回的设定段随节点 data 持久,后续轮次原样
	// 回传,服务端逐字复用、不再访问角色目录 —— 会话中途角色改名/改设定
	// 乃至删除都不影响已发生对话;空 = 按 CharacterIDs 取最新数据渲染
	// (新会话/注入配置变更后的首轮)。非空时优先于 CharacterIDs。
	CharacterSection string `json:"character_section"`
}

// ReverseInput 是「视频反推提示词」的入参(原 reverseInput 的导出形,json
// 标签与 JWT 面逐字相同)。VideoURL 是视频节点持有的地址:厂商 http(s)
// 地址原样透传,或素材内容寻址路径(厂商回 b64 时节点落的地址)由服务端
// 解出素材行的地址。
type ReverseInput struct {
	NodeID   string `json:"node_id"`
	VideoURL string `json:"video_url"`
	Model    string `json:"model"`
}

// AnalyzeInput 是「媒体分析」的入参(原 analyzeInput 的导出形,json 标签
// 与 JWT 面逐字相同):media_url 与反推同一套引用规则;media_kind 声明输入
// 种类,决定多模态分节的形状(video_url / image_url)与内容寻址素材的
// 种类校验。
type AnalyzeInput struct {
	NodeID    string `json:"node_id"`
	MediaURL  string `json:"media_url"`
	MediaKind string `json:"media_kind"`
	Model     string `json:"model"`
}

// TranslateInput 是「歌词翻译」的入参(原 translateLyricsInput 的导出形,
// json 标签与 JWT 面逐字相同):text 是原歌词(1–3500 runes),model 是
// token 轨聊天模型。
type TranslateInput struct {
	Text  string `json:"text"`
	Model string `json:"model"`
}

// GenerateResult 是「生成提示词」的应答:text 是模型输出;character_section
// 是本轮实际注入的设定段(52 号票历史固化,客户端持久进节点 data 后续轮次
// 原样回传),未注入时为空串。
type GenerateResult struct {
	Text             string `json:"text"`
	CharacterSection string `json:"character_section"`
}

// errGatewayUnconfigured 是装配态拒绝(gw 未配置):与 JWT 面的
// requireGateway 同码同文案。
func errGatewayUnconfigured() *apierr.Error {
	return apierr.Unavailable("gateway_unconfigured",
		"画布服务未配置网关服务 key(CANVAS_SERVICE_KEY),暂时不能生成")
}

// failCoreStore 记录 store 层故障并回答 500(与 JWT 面的 failStore 同文案;
// 核心函数没有 method/path 可带,日志前缀换成动作名)。
func failCoreStore(action string, err error) *apierr.Error {
	log.Printf("promptgen: %s: %v", action, err)
	return apierr.InternalErr("服务内部错误,请稍后再试")
}

// generatePrep 是 Generate 与 GenerateStream 共用的前置产物(31 号票):
// 流式与同步的校验完全同套 —— 校验不过回答错误,流不能开始。
type generatePrep struct {
	canvasID int64
	// ipID 是画布归属的 IP(50 号票,画布必归属):Agent 工具循环以它
	// 给工具划作用域(66 号票,库表类工具严格限本 IP)。
	ipID            int64
	nodeID          string
	instructionText string
	// usedBuiltin 记录首条指令是否为内置缺省(未选技能):Agent 循环据此
	// 换用 agent 专用缺省指令(66 号票,导演人设已由 system 提示词承载,
	// 不再借用「提示词工程师」人设);技能注入不受影响。
	usedBuiltin bool
	// characterSection 是本轮注入的「【角色设定】」段(52 号票):已过
	// 存在性与 IP 归属校验,空 = 未注入。
	characterSection string
	history          []chatTurnIn
	// currentMedia 是本轮输入的媒体(32 号票):已解出 LLM 可达地址。
	currentMedia []MediaPart
	topic        string
	model        string
}

// prepareGenerate runs the whole validation prologue the two prompt
// generation endpoints share: gateway configured, body and history
// well-formed, skill (optional) present and enabled, model priced. 画布的
// 存在性与 IPID 由调用方先行装载进 scope(HTTP 面查库,Agent 面的自由
// 作用域免查)。Every failure is a *apierr.Error for the transport to
// answer before any stream starts.
func (h *Handlers) prepareGenerate(ctx context.Context, gw Gateway, scope Scope, in GenerateInput) (generatePrep, error) {
	if gw == nil {
		return generatePrep{}, errGatewayUnconfigured()
	}
	nodeID := strings.TrimSpace(scope.NodeID)
	if utf8.RuneCountInString(nodeID) > maxNodeIDRunes {
		return generatePrep{}, apierr.BadRequest("node_id 最多 128 个字符")
	}
	if in.TemplateID < 0 {
		return generatePrep{}, apierr.BadRequest("template_id 必须是非负整数,0 表示不选技能")
	}
	topic := strings.TrimSpace(in.Topic)
	if topic == "" {
		return generatePrep{}, apierr.BadRequest("topic 不能为空")
	}
	if utf8.RuneCountInString(topic) > maxTopicRunes {
		return generatePrep{}, apierr.BadRequest("topic 最多 4000 个字符")
	}
	model := strings.TrimSpace(in.Model)
	if model == "" {
		return generatePrep{}, apierr.BadRequest("model 不能为空")
	}
	if utf8.RuneCountInString(model) > pricing.ModelNameRunes {
		return generatePrep{}, apierr.BadRequest("model 名最多 200 个字符")
	}
	history, err := normalizeHistory(in.History)
	if err != nil {
		return generatePrep{}, apierr.BadRequest(err.Error())
	}
	// 本轮输入的媒体附件(32 号票):与历史轮同套形状校验 —— media 只
	// 挂 user 轮的规则对本轮天然成立,assistant 轮的拒绝只在 history 里。
	currentTurnMedia, err := normalizeTurnMedia(in.Media)
	if err != nil {
		return generatePrep{}, apierr.BadRequest(err.Error())
	}

	// 角色设定注入(52 号票 + 历史固化):固化段非空时逐字使用 —— 它是
	// 本会话已发送轮次的设定文本(历史事实),角色后改不影响已发生对话,
	// 不再访问角色目录(角色已删照常回放);空 = 按 character_ids 取最新
	// 角色数据渲染(新会话/注入配置变更后的首轮)。两者同给时固化段优先。
	characterSection := strings.TrimSpace(in.CharacterSection)
	if utf8.RuneCountInString(characterSection) > maxCharacterSectionRunes {
		return generatePrep{}, apierr.BadRequest(fmt.Sprintf("character_section 最多 %d 个字符", maxCharacterSectionRunes))
	}
	if characterSection == "" {
		characterSection, err = h.resolveCharacterSection(ctx, scope.IPID, in.CharacterIDs)
		if err != nil {
			return generatePrep{}, err
		}
	}

	// 32 号票:history 与本轮的媒体逐条解引用(http(s) 直传 / 内容寻址
	// 解出素材真实地址并校验 kind / data: URI 拒绝,17 号票同套)。历史
	// 媒体全量重发,任何一条解不出 LLM 可达地址都整单拒绝 —— 流前校验,
	// 流不开始;历史素材被删时文案指路开新会话。
	for i := range history {
		resolved, err := h.resolveMediaRefs(ctx, history[i].Media, "history 里的媒体引用")
		if err != nil {
			return generatePrep{}, err
		}
		history[i].resolved = resolved
	}
	currentMedia, err := h.resolveMediaRefs(ctx, currentTurnMedia, "media")
	if err != nil {
		return generatePrep{}, err
	}

	// 技能可选(29 号票):未选技能时首条指令用内置通用「提示词书写」,
	// 不查模板目录 —— 会话没有技能依赖,换技能才开新会话是编辑器语义。
	instructionText := builtinPromptInstruction
	if in.TemplateID > 0 {
		tpl, err := h.Templates.Get(ctx, in.TemplateID)
		if errors.Is(err, prompttemplate.ErrNotFound) {
			return generatePrep{}, apierr.NotFoundErr("技能不存在或已被删除")
		}
		if err != nil {
			return generatePrep{}, failCoreStore("generate", err)
		}
		if !tpl.Enabled {
			return generatePrep{}, apierr.New(http.StatusBadRequest, "template_disabled", "技能已停用")
		}
		instructionText = tpl.Template
	}

	// 发起前先看价:模型没有按 token 计价时,聊天注定被网关拒绝 ——
	// 让用户立刻知道,而不是干等一次注定失败的上游调用。
	if err := h.chatModelPriced(ctx, model); err != nil {
		return generatePrep{}, err
	}
	return generatePrep{
		canvasID:         scope.CanvasID,
		ipID:             scope.IPID,
		nodeID:           nodeID,
		instructionText:  instructionText,
		usedBuiltin:      in.TemplateID == 0,
		characterSection: characterSection,
		history:          history,
		currentMedia:     currentMedia,
		topic:            topic,
		model:            model,
	}, nil
}

// GenerateText renders the chosen template with the topic and relays it
// through the given gateway chat surface (98 号票:gw 由调用方自带 —— JWT 面
// 传服务级 key 的 client,Agent 面传调用方 key 的 client)。scope.CanvasID
// 为 0 时是不落画布的自由调用,来源标记仍如实带 canvas=0。网关失败与 JWT
// 面同映射:502 upstream_error,文案即网关返回的原因(额度不足、模型不可
// 用等都是用户可行动的信息;网关已按聊天轨完成记账/退款)。
func (h *Handlers) GenerateText(ctx context.Context, gw Gateway, scope Scope, in GenerateInput) (GenerateResult, error) {
	prep, err := h.prepareGenerate(ctx, gw, scope, in)
	if err != nil {
		return GenerateResult{}, err
	}

	result, err := gw.GenerateChat(ctx, ChatRequest{
		Model:        prep.model,
		Conversation: conversationMessages(prep.instructionText, prep.characterSection, prep.history, prep.topic, prep.currentMedia),
		Source:       canvasSource(prep.canvasID, prep.nodeID, "prompt"),
	})
	if err != nil {
		log.Printf("promptgen: generate: gateway: %v", err)
		return GenerateResult{}, apierr.New(http.StatusBadGateway, "upstream_error", err.Error())
	}
	// 设定段随响应带回(52 号票历史固化):首轮注入时客户端把它持久进
	// 节点 data,后续轮次原样回传 —— 渲染只在服务端,客户端只搬运。
	return GenerateResult{Text: result.Content, CharacterSection: prep.characterSection}, nil
}

// ReverseText analyses an existing video and answers a prompt that describes
// it: the video rides to a vision-capable chat model as a video_url content
// part through the given gateway chat surface(98 号票同 GenerateText 的
// gw/scope 约定)。
func (h *Handlers) ReverseText(ctx context.Context, gw Gateway, scope Scope, in ReverseInput) (string, error) {
	if gw == nil {
		return "", errGatewayUnconfigured()
	}
	nodeID := strings.TrimSpace(scope.NodeID)
	if utf8.RuneCountInString(nodeID) > maxNodeIDRunes {
		return "", apierr.BadRequest("node_id 最多 128 个字符")
	}
	videoRef := strings.TrimSpace(in.VideoURL)
	if videoRef == "" {
		return "", apierr.BadRequest("video_url 不能为空")
	}
	if utf8.RuneCountInString(videoRef) > maxMediaRefRunes {
		return "", apierr.BadRequest("video_url 最多 4096 个字符")
	}
	model := strings.TrimSpace(in.Model)
	if model == "" {
		return "", apierr.BadRequest("model 不能为空")
	}
	if utf8.RuneCountInString(model) > pricing.ModelNameRunes {
		return "", apierr.BadRequest("model 名最多 200 个字符")
	}
	if err := h.chatModelPriced(ctx, model); err != nil {
		return "", err
	}

	videoURL, err := h.resolveMedia(ctx, videoRef, asset.KindVideo)
	if err != nil {
		return "", h.failMediaRef(err, "video_url", "video_inline_unsupported", asset.KindVideo, "")
	}

	result, err := gw.GenerateChat(ctx, ChatRequest{
		Model:    model,
		Content:  reverseInstruction,
		VideoURL: videoURL,
		Source:   canvasSource(scope.CanvasID, nodeID, "video-prompt"),
	})
	if err != nil {
		log.Printf("promptgen: video-prompt: gateway: %v", err)
		return "", apierr.New(http.StatusBadGateway, "upstream_error", err.Error())
	}
	return result.Content, nil
}

// AnalyzeText understands an existing video or image and answers a structured
// markdown report (storyboard table for video): the media rides to a vision
// chat model as a video_url / image_url content part(98 号票同 GenerateText
// 的 gw/scope 约定)。
func (h *Handlers) AnalyzeText(ctx context.Context, gw Gateway, scope Scope, in AnalyzeInput) (string, error) {
	if gw == nil {
		return "", errGatewayUnconfigured()
	}
	nodeID := strings.TrimSpace(scope.NodeID)
	if utf8.RuneCountInString(nodeID) > maxNodeIDRunes {
		return "", apierr.BadRequest("node_id 最多 128 个字符")
	}
	mediaRef := strings.TrimSpace(in.MediaURL)
	if mediaRef == "" {
		return "", apierr.BadRequest("media_url 不能为空")
	}
	if utf8.RuneCountInString(mediaRef) > maxMediaRefRunes {
		return "", apierr.BadRequest("media_url 最多 4096 个字符")
	}
	var kind string
	switch in.MediaKind {
	case "video":
		kind = asset.KindVideo
	case "image":
		kind = asset.KindImage
	default:
		return "", apierr.BadRequest("media_kind 必须是 video 或 image")
	}
	model := strings.TrimSpace(in.Model)
	if model == "" {
		return "", apierr.BadRequest("model 不能为空")
	}
	if utf8.RuneCountInString(model) > pricing.ModelNameRunes {
		return "", apierr.BadRequest("model 名最多 200 个字符")
	}
	if err := h.chatModelPriced(ctx, model); err != nil {
		return "", err
	}

	mediaURL, err := h.resolveMedia(ctx, mediaRef, kind)
	if err != nil {
		return "", h.failMediaRef(err, "media_url", "media_inline_unsupported", kind, "")
	}

	req := ChatRequest{
		Model:   model,
		Content: analyzeInstruction,
		Source:  canvasSource(scope.CanvasID, nodeID, "analyze"),
	}
	if kind == asset.KindVideo {
		req.VideoURL = mediaURL
	} else {
		req.ImageURL = mediaURL
	}
	result, err := gw.GenerateChat(ctx, req)
	if err != nil {
		log.Printf("promptgen: analyze: gateway: %v", err)
		return "", apierr.New(http.StatusBadGateway, "upstream_error", err.Error())
	}
	return result.Content, nil
}

// TranslateText translates the lyrics into Chinese for a cover(78 号票
// 一键翻译的核心;98 号票同 GenerateText 的 gw/scope 约定)。来源标记恒不带
// 节点分量(scope.NodeID 不参与)—— 翻译是表单动作,不绑节点。
func (h *Handlers) TranslateText(ctx context.Context, gw Gateway, scope Scope, in TranslateInput) (string, error) {
	if gw == nil {
		return "", errGatewayUnconfigured()
	}
	text := strings.TrimSpace(in.Text)
	if text == "" {
		return "", apierr.BadRequest("text 不能为空")
	}
	if n := utf8.RuneCountInString(text); n > maxTranslateLyricsRunes {
		return "", apierr.BadRequest(fmt.Sprintf("text 最多 %d 个字符", maxTranslateLyricsRunes))
	}
	model := strings.TrimSpace(in.Model)
	if model == "" {
		return "", apierr.BadRequest("model 不能为空")
	}
	if utf8.RuneCountInString(model) > pricing.ModelNameRunes {
		return "", apierr.BadRequest("model 名最多 200 个字符")
	}
	if err := h.chatModelPriced(ctx, model); err != nil {
		return "", err
	}

	result, err := gw.GenerateChat(ctx, ChatRequest{
		Model:   model,
		Content: translateLyricsInstruction + "\n\n" + text,
		Source:  canvasSource(scope.CanvasID, "", "lyrics-translate"),
	})
	if err != nil {
		log.Printf("promptgen: lyrics-translate: gateway: %v", err)
		return "", apierr.New(http.StatusBadGateway, "upstream_error", err.Error())
	}
	return result.Content, nil
}

// resolveCharacterSection validates the request's character_ids and renders
// them into the injected section (52 号票):逐个校验存在(404
// character_not_found)与 IP 归属(character.ip_id == canvasIPID,400
// character_ip_mismatch),按请求序各渲染一段、段间空行分隔 —— 选择序即
// 注入序。任何一条不过都整单拒绝(流前校验,31 号票纪律)。canvasIPID 由
// 调用方按 scope.IPID 传入;0 时任何 character_ids 都注入不了(角色必属
// 某个 IP)。
func (h *Handlers) resolveCharacterSection(ctx context.Context, canvasIPID int64, ids []int64) (string, error) {
	if len(ids) == 0 {
		return "", nil
	}
	if len(ids) > maxCharacterIDsPerRequest {
		return "", apierr.BadRequest(fmt.Sprintf("character_ids 最多 %d 个角色", maxCharacterIDsPerRequest))
	}
	if h.Characters == nil {
		return "", failCoreStore("character-section", errors.New("promptgen: character store not wired"))
	}
	sections := make([]string, 0, len(ids))
	for _, id := range ids {
		if id < 1 {
			return "", apierr.BadRequest("character_ids 里的角色 id 必须是正整数")
		}
		ch, err := h.Characters.GetCharacter(ctx, id)
		if errors.Is(err, character.ErrCharacterNotFound) {
			return "", apierr.New(http.StatusNotFound, "character_not_found", "角色不存在或已被删除")
		}
		if err != nil {
			return "", failCoreStore("character-section", err)
		}
		if ch.IPID != canvasIPID {
			return "", apierr.New(http.StatusBadRequest, "character_ip_mismatch", "角色不属于该画布所在的 IP 企划")
		}
		sections = append(sections, characterSection(ch))
	}
	return strings.Join(sections, "\n\n"), nil
}

// chatModelPriced guards both chat-driven actions: a model without a token
// price is refused before the call (未配置价格的模型一律拒绝,不做静默兜底).
// nil = 已配价可调用;非 nil 是可直接回传的 *apierr.Error。
func (h *Handlers) chatModelPriced(ctx context.Context, model string) error {
	price, err := h.Models.ByModel(ctx, model)
	if errors.Is(err, pricing.ErrNotFound) {
		return apierr.New(http.StatusBadRequest, "model_not_priced",
			"模型 "+model+" 未配置 token 计价,请先在管理端配置价格")
	}
	if err != nil {
		return failCoreStore("model-price", err)
	}
	if price.Unit != pricing.UnitToken || price.Token == nil {
		return apierr.New(http.StatusBadRequest, "model_not_priced",
			"模型 "+model+" 不是 token 计价的聊天模型")
	}
	return nil
}

// resolveMediaRefs resolves one message's media attachments to the
// LLM-reachable addresses the gateway relays (32 号票,17 号票同套引用
// 规则):http(s) 直传、内容寻址解出素材真实地址并校验 kind、data: URI
// 拒绝。任何一条失败都映射成 *apierr.Error 整单拒绝(流前校验)。
func (h *Handlers) resolveMediaRefs(ctx context.Context, media []chatMediaIn, fieldLabel string) ([]MediaPart, error) {
	if len(media) == 0 {
		return nil, nil
	}
	parts := make([]MediaPart, 0, len(media))
	for _, m := range media {
		kind := asset.KindImage
		if m.Kind == MediaKindVideo {
			kind = asset.KindVideo
		}
		url, err := h.resolveMedia(ctx, m.Ref, kind)
		if err != nil {
			return nil, h.failMediaRef(err, fieldLabel, "media_inline_unsupported", kind, missingAssetSessionHint)
		}
		parts = append(parts, MediaPart{Kind: m.Kind, URL: url})
	}
	return parts, nil
}

// failMediaRef maps a reference-resolution failure onto the returnable error
// surface; store faults (non-sentinel) stay internal. fieldLabel names the
// request field the reference arrived on, inlineCode is the endpoint's
// inline-refusal code, want carries the requested asset kind (决定种类
// 不符的错误码与文案:反推与分析视频用 asset_not_video,分析图片用
// asset_not_image),missingHint 拼在素材缺失文案后(生成端点指路开新
// 会话,反推/分析无此语义传空)。
func (h *Handlers) failMediaRef(err error, fieldLabel, inlineCode string, want string, missingHint string) *apierr.Error {
	switch {
	case errors.Is(err, errMediaRefMalformed):
		return apierr.New(http.StatusBadRequest, "invalid_request",
			fieldLabel+" 必须是 http(s) 地址或 /api/assets/{id}/content 内容寻址路径")
	case errors.Is(err, errMediaAssetKind):
		code := "asset_not_video"
		label := "视频"
		if want == asset.KindImage {
			code = "asset_not_image"
			label = "图片"
		}
		return apierr.New(http.StatusBadRequest, code,
			fmt.Sprintf("素材不是%s,或还没有可用的产物地址", label))
	case errors.Is(err, errMediaAssetInline):
		return apierr.New(http.StatusBadRequest, inlineCode,
			"该媒体是内联 base64 产物,无法作为多模态输入;请使用带 http(s) 地址的媒体")
	case errors.Is(err, errMediaAssetMissing):
		return apierr.New(http.StatusNotFound, "asset_not_found", "素材不存在或已被删除"+missingHint)
	default:
		return failCoreStore("media-ref", err)
	}
}

// ModelCatalog 是聊天模型目录的计算结果(98 号票 WP-E):models 是可进
// 「生成提示词」的公开模型名(排序后),prices 是 38 号票的随行带价。与
// canvastask.ModelCatalog 同形而各自定义(两包互不依赖);改字段两边同改。
type ModelCatalog struct {
	Models []string                        `json:"models"`
	Prices map[string]pricing.PriceSummary `json:"prices"`
}

// PromptCatalog computes the chat-model catalog for the generate UI: the
// public models priced on the token track — exactly what a prompt generation
// may use. 88 号票起目录口径 = 渠道能力 ∩ 计价轨道 ∩ 模型能力三重交集。
// slices/maps 恒非 nil(空目录序列化为 []/{},与 JWT 面逐字节一致)。
func (h *ModelHandlers) PromptCatalog(ctx context.Context) (ModelCatalog, error) {
	prices, err := h.Prices.List(ctx)
	if err != nil {
		log.Printf("promptgen: list prices: %v", err)
		return ModelCatalog{}, apierr.InternalErr("服务内部错误,请稍后再试")
	}
	capable, err := h.capableChannels(ctx)
	if err != nil {
		log.Printf("promptgen: list channels: %v", err)
		return ModelCatalog{}, apierr.InternalErr("服务内部错误,请稍后再试")
	}
	models := make([]string, 0, len(prices))
	summaries := make(map[string]pricing.PriceSummary, len(prices))
	for _, p := range prices {
		// 带折算表的是视频 token 价(25 号票),不进聊天目录。
		if p.Unit != pricing.UnitToken || p.Token == nil || p.Token.HasVideoRates() {
			continue
		}
		summaries[p.PublicModel] = p.Summary() // 38 号票:目录随行带价
		// 88 号票:prices 维持轨道投影不按能力/渠道收窄,只收窄 models。
		if !p.HasCapability(pricing.CapChat) || !capable[p.PublicModel] {
			continue
		}
		models = append(models, p.PublicModel)
	}
	sort.Strings(models)
	return ModelCatalog{Models: models, Prices: summaries}, nil
}

// capableChannels unions the model_map of enabled channels carrying the chat
// capability. Channels 为 nil = 装配缺口,报错由调用方以 500 暴露。与
// canvastask.ModelHandlers.capableChannels 同构(那边按能力位参数化);两包
// 互不依赖,各自一份,改口径两边同改。
func (h *ModelHandlers) capableChannels(ctx context.Context) (map[string]bool, error) {
	if h.Channels == nil {
		return nil, errors.New("promptgen: prompt-model catalog has no channel store wired")
	}
	channels, err := h.Channels.List(ctx)
	if err != nil {
		return nil, err
	}
	capable := make(map[string]bool, len(channels))
	for _, ch := range channels {
		if !ch.Enabled || !ch.HasCapability(channel.CapChat) {
			continue
		}
		for public := range ch.ModelMap {
			capable[public] = true
		}
	}
	return capable, nil
}

// TemplateOption 是技能目录项(原 templateOptionJSON 的导出形,json 标签
// 与 JWT 面逐字相同)。
type TemplateOption struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Target      string `json:"target"`
}

// TemplateCatalog lists the enabled skills (29 号票 UI 改名): read from the
// store per request so admin edits land immediately. 恒非 nil(空目录序列化
// 为 [],与 JWT 面逐字节一致)。
func (h *CatalogHandlers) TemplateCatalog(ctx context.Context) ([]TemplateOption, error) {
	templates, err := h.Templates.ListEnabled(ctx)
	if err != nil {
		log.Printf("promptgen: list templates: %v", err)
		return nil, apierr.InternalErr("服务内部错误,请稍后再试")
	}
	options := make([]TemplateOption, 0, len(templates))
	for _, t := range templates {
		options = append(options, TemplateOption{
			ID: t.ID, Name: t.Name, Description: t.Description, Target: t.Target,
		})
	}
	return options, nil
}
