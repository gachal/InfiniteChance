package agentapi

import (
	"context"
	"errors"
	"fmt"
	"log"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gachal/InfiniteChance/internal/apierr"
	"github.com/gachal/InfiniteChance/internal/canvas"
	"github.com/gachal/InfiniteChance/internal/canvastask"
	"github.com/gachal/InfiniteChance/internal/character"
)

// TaskView 是一个任务在 Agent 面上的样子:状态、产物引用与失败原因都齐 ——
// 调用方不必再查别的接口就知道下一步做什么。
type TaskView struct {
	ID            string            `json:"task_id"`
	Kind          string            `json:"kind"`
	Status        canvastask.Status `json:"status"`
	Model         string            `json:"model"`
	Prompt        string            `json:"prompt"`
	CanvasID      int64             `json:"canvas_id"`
	NodeID        string            `json:"node_id"`
	IPID          int64             `json:"ip_id"`
	Seconds       int64             `json:"seconds"`
	Lyrics        string            `json:"lyrics,omitempty"`
	Instrumental  bool              `json:"instrumental"`
	CoverStrength *float64          `json:"cover_strength,omitempty"`
	SceneType     string            `json:"scene_type,omitempty"`
	Attempts      int64             `json:"attempts"`
	Error         string            `json:"error,omitempty"`
	// Asset 是产物引用:成功后非空,Ref 可回填任何参考输入,URL 可直接取用。
	Asset *AssetView `json:"asset,omitempty"`
	// VoiceLedgerID 是音色创建任务的产物:台账行 id,generate_speech 用它。
	VoiceLedgerID int64     `json:"voice_ledger_id,omitempty"`
	RemoteTaskID  string    `json:"remote_task_id,omitempty"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

func (s *Service) view(ctx context.Context, t canvastask.Task) TaskView {
	v := TaskView{
		ID: t.ID, Kind: t.Kind, Status: t.Status, Model: t.Model, Prompt: t.Prompt,
		CanvasID: t.CanvasID, NodeID: t.NodeID, IPID: t.IPID, Seconds: t.Seconds,
		Lyrics: t.Lyrics, Instrumental: t.Instrumental, CoverStrength: t.CoverStrength,
		SceneType: t.SceneType, Attempts: t.Attempts, Error: t.Error,
		VoiceLedgerID: t.VoiceSpec.LedgerID, RemoteTaskID: t.RemoteTaskID,
		CreatedAt: t.CreatedAt, UpdatedAt: t.UpdatedAt,
	}
	if t.AssetID > 0 && s.deps.Assets != nil {
		if a, err := s.deps.Assets.Get(ctx, t.AssetID); err == nil {
			av := s.assetView(ctx, a)
			v.Asset = &av
		}
	}
	return v
}

// waitOf 把 wait_seconds 换成时长;越界在入口就拒。
func waitOf(seconds *int) (time.Duration, error) {
	if seconds == nil {
		return 0, nil
	}
	if *seconds < 0 || *seconds > maxWait {
		return 0, apierr.BadRequest(fmt.Sprintf("wait_seconds 需在 0 到 %d 之间", maxWait))
	}
	return time.Duration(*seconds) * time.Second, nil
}

func ipIDOf(v *int64) int64 {
	if v == nil {
		return 0
	}
	return *v
}

// assetIDOfRef 从素材内容寻址路径里取素材 id;不是这个形状答 0。
func assetIDOfRef(ref string) int64 {
	rest, ok := strings.CutPrefix(strings.TrimSpace(ref), "/api/assets/")
	if !ok {
		return 0
	}
	id, err := strconv.ParseInt(strings.TrimSuffix(rest, "/content"), 10, 64)
	if err != nil || id < 1 {
		return 0
	}
	return id
}

// ownedTask 取一个属于调用方的任务。别人(另一把 key、或界面)的任务与不存在
// 的任务同答 404 —— Agent 面不泄露任务 id 的存在性。
func (s *Service) ownedTask(ctx context.Context, caller Caller, taskID string) (canvastask.Task, error) {
	if s.deps.Tasks == nil {
		return canvastask.Task{}, failStore("load task", errors.New("task store not wired"))
	}
	taskID = strings.TrimSpace(taskID)
	task, err := s.deps.Tasks.Get(ctx, taskID)
	switch {
	case errors.Is(err, canvastask.ErrNotFound):
		return canvastask.Task{}, apierr.NotFoundErr("任务不存在")
	case err != nil:
		return canvastask.Task{}, failStore("load task", err)
	}
	if task.PayerKeyID != caller.Key.ID {
		return canvastask.Task{}, apierr.NotFoundErr("任务不存在")
	}
	return task, nil
}

// 节点 data 的形状镜像前端约定 —— 改字段须两侧同改,否则前端对账时回填
// 不上:图片 / 视频 = composer.ts resultNodeData({url:”, note:”, prompt,
// model});全景 = graph.ts initialData 的 ref_asset_id + 模型;音频 = 各提交
// 路径的 asset_id:0 + source + 元数据。结果(url / asset_id)由前端按
// task.node_id 对账时回填,服务端不写。
func imageNodeData(prompt, model string) map[string]any {
	return map[string]any{"url": "", "note": "", "prompt": prompt, "model": model}
}

func panoramaNodeData(in PanoramaInput) map[string]any {
	return map[string]any{"ref_asset_id": assetIDOfRef(in.ImageRef), "url": "", "model": in.Model}
}

// musicNodeData 把创作意图物化进节点(与 composer 提交时同款):source 标
// 记四种创作态之一,歌词 / 参考音频 / 强度随入参携带。
func musicNodeData(in MusicInput) map[string]any {
	source := musicSource(in)
	data := map[string]any{"asset_id": 0, "source": source, "prompt": in.Prompt, "model": in.Model}
	if in.Lyrics != "" {
		data["lyrics"] = in.Lyrics
	}
	if in.AudioRef != "" {
		data["ref_asset_id"] = assetIDOfRef(in.AudioRef)
	}
	if in.CoverStrength != nil {
		data["strength"] = *in.CoverStrength
	}
	return data
}

func sfxNodeData(in SfxInput) map[string]any {
	return map[string]any{"asset_id": 0, "source": "sfx", "prompt": in.Text, "model": in.Model, "seconds": in.Seconds}
}

func ttsNodeData(in SpeechInput) map[string]any {
	return map[string]any{"asset_id": 0, "source": "tts", "text": in.Text, "model": in.Model}
}

// styledPrompt 按 inject_ip_style 决定要不要在 prompt 前加 IP 的画面风格段
// (与角色设定图拼装同形:风格段单独一行在前)。已经是这段了就不重复加。
func (s *Service) styledPrompt(ctx context.Context, prompt string, canvasID, ipID int64, on *bool) (string, error) {
	if on == nil || !*on {
		return prompt, nil
	}
	if canvasID > 0 {
		cv, err := s.deps.Canvases.Get(ctx, canvasID)
		if errors.Is(err, canvas.ErrNotFound) {
			return "", notFoundCanvas()
		}
		if err != nil {
			return "", failStore("load canvas", err)
		}
		ipID = cv.IPID
	}
	if ipID <= 0 {
		return "", apierr.BadRequest("inject_ip_style 需要能确定 IP 企划:落画布时取画布所属 IP,否则请给 ip_id")
	}
	ip, err := s.deps.IPs.GetIP(ctx, ipID)
	if errors.Is(err, canvas.ErrIPNotFound) {
		return "", notFoundIP()
	}
	if err != nil {
		return "", failStore("load ip", err)
	}
	seg := canvas.StyleSegment(ip.Style)
	if seg == "" || strings.Contains(prompt, seg) {
		return prompt, nil
	}
	return seg + "\n" + prompt, nil
}

// submit 是生成类工具的共同流程。顺序是刻意的:**先校验并落任务行,再追加
// 节点** —— canvastask.Submit 把全部校验(模型计价、参考图解引用、各 kind 的
// 入参检查)与落行做在一起,校验不过图一个字节都不动;反过来先追加节点,
// 一次非法请求也会抬两回画布版本号,把开着的编辑器逼进冲突横幅。
//
//	校验 + 落行 → 登记调用方 key → 新建节点(失败则撤销任务)→ 可选等待
func (s *Service) submit(ctx context.Context, caller Caller, in canvastask.SubmitInput,
	scope canvastask.TaskScope, nodeType string, nodeData func() map[string]any,
	pos *Position, wait time.Duration,
) (TaskView, error) {
	if err := s.requireGateway(); err != nil {
		return TaskView{}, err
	}
	if s.deps.TasksAPI == nil || s.deps.Canvases == nil {
		return TaskView{}, failStore("submit", errors.New("task host not wired"))
	}
	createNode := scope.CanvasID > 0 && scope.NodeID == ""
	switch {
	case createNode && nodeType == "":
		return TaskView{}, failStore("submit", errors.New("canvas-bound task without a landing node type"))
	case scope.CanvasID > 0 && !createNode:
		ok, err := NodeExists(ctx, s.deps.Canvases, scope.CanvasID, scope.NodeID)
		if err != nil {
			return TaskView{}, err
		}
		if !ok {
			return TaskView{}, apierr.NotFoundErr("画布里没有这个节点")
		}
	case createNode:
		// 画布存在性也在落行之前裁:不为一张不存在的画布落行再撤。节点
		// id 先铸 —— 任务行的 node_id 与稍后追加的节点是同一个。
		if err := canvasExists(ctx, s.deps.Canvases, scope.CanvasID); err != nil {
			return TaskView{}, err
		}
		scope.NodeID = newLandingNodeID(nodeType, time.Now())
	}

	task, err := s.deps.TasksAPI.Submit(ctx, scope, caller.Key.ID, in)
	if err != nil {
		return TaskView{}, err
	}
	s.deps.Payers.Bind(task.ID, caller.Secret)
	if createNode {
		if aerr := AppendNodeWithID(ctx, s.deps.Canvases, scope.CanvasID, task.NodeID, nodeType, nodeData(), pos); aerr != nil {
			s.abandon(ctx, caller, task)
			return TaskView{}, aerr
		}
	}
	return s.waitTask(ctx, task, wait)
}

// abandon 撤销一个刚落行却没能落到画布上的任务 —— 别在队列里留一个没有
// 节点的任务。行刚建、worker 多半还没认领,直接关成 canceled;万一已被认领
// (同步生图的上游调用可能已在途,那一次费用退不回来),worker 的收尾会输掉
// 状态守卫、结果作废;视频任务若已挂上远端句柄,先经调用方 key 取消网关
// 任务释放预扣(网关按 key 校验归属)。走存储层而不是 CancelTask:JWT 面
// 只对视频开放取消(同步生图没有可撤销的提交),而补偿要的只是收尾。
func (s *Service) abandon(ctx context.Context, caller Caller, task canvastask.Task) {
	fresh, err := s.deps.Tasks.Get(ctx, task.ID)
	if err != nil {
		fresh = task
	}
	if fresh.Kind == canvastask.KindVideo && fresh.RemoteTaskID != "" && s.deps.TasksAPI != nil {
		_, _ = s.deps.TasksAPI.CancelTask(ctx, s.callerGateway(caller), fresh)
	}
	if _, err := s.deps.Tasks.Cancel(ctx, task.ID, task.CanvasID); err != nil && !errors.Is(err, canvastask.ErrNotCancelable) {
		log.Printf("agentapi: abandon task %s after a failed landing: %v", task.ID, err)
	}
	s.deps.Payers.Release(task.ID)
}

// callerGateway 是带调用方 key 的画布任务网关 client(取消、查询都要它:
// 网关按 key 校验任务归属)。
func (s *Service) callerGateway(caller Caller) canvastask.Gateway {
	return canvastask.NewClient(s.deps.GatewayBaseURL, caller.Secret)
}

// waitTask 在 wait 之内等任务到终态;到点、调用方断开或已是终态都如实回
// 当前状态 —— 等待是便利,不是承诺。
func (s *Service) waitTask(ctx context.Context, task canvastask.Task, wait time.Duration) (TaskView, error) {
	if wait <= 0 || canvastask.Terminal(task.Status) {
		return s.view(ctx, task), nil
	}
	deadline := time.NewTimer(wait)
	defer deadline.Stop()
	tick := time.NewTicker(s.pollEvery)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return s.view(ctx, task), nil
		case <-deadline.C:
			return s.view(ctx, task), nil
		case <-tick.C:
			fresh, err := s.deps.Tasks.Get(ctx, task.ID)
			if err != nil {
				continue // 暂态读失败不动摇等待
			}
			task = fresh
			if canvastask.Terminal(task.Status) {
				return s.view(ctx, task), nil
			}
		}
	}
}

// prepare 把公共参数换算成三样东西:任务作用域、风格注入用的 IP(canvas_id
// 与 ip_id 二者只会有一个生效)、等待时长。node_id 脱离 canvas_id 没有意义,
// 在这里就拒。
func prepare(com Common) (scope canvastask.TaskScope, ipID int64, wait time.Duration, err error) {
	wait, err = waitOf(com.WaitSeconds)
	if err != nil {
		return scope, 0, 0, err
	}
	nodeID := strings.TrimSpace(com.NodeID)
	if com.CanvasID != nil && *com.CanvasID < 0 {
		return scope, 0, 0, apierr.BadRequest("canvas_id 需是正整数")
	}
	if com.CanvasID == nil || *com.CanvasID == 0 {
		if nodeID != "" {
			return scope, 0, 0, apierr.BadRequest("node_id 须与 canvas_id 同给")
		}
		if com.IPID != nil && *com.IPID < 0 {
			return scope, 0, 0, apierr.BadRequest("ip_id 需是正整数")
		}
		return canvastask.TaskScope{IPID: ipIDOf(com.IPID)}, ipIDOf(com.IPID), wait, nil
	}
	return canvastask.TaskScope{CanvasID: *com.CanvasID, NodeID: nodeID}, 0, wait, nil
}

// GenerateImage 提交文生图 / 图生图任务。
func (s *Service) GenerateImage(ctx context.Context, caller Caller, in ImageInput) (TaskView, error) {
	scope, ipID, wait, err := prepare(in.Common)
	if err != nil {
		return TaskView{}, err
	}
	prompt, err := s.styledPrompt(ctx, in.Prompt, scope.CanvasID, ipID, in.InjectIPStyle)
	if err != nil {
		return TaskView{}, err
	}
	return s.submit(ctx, caller, canvastask.SubmitInput{Kind: canvastask.KindImage, Prompt: prompt,
		Model: in.Model, Size: in.Size, Background: in.Background, ImageURLs: in.ImageRefs},
		scope, "image", func() map[string]any { return imageNodeData(prompt, in.Model) }, in.Position, wait)
}

// GeneratePanorama 提交全景生图任务(源图恰好一张)。
func (s *Service) GeneratePanorama(ctx context.Context, caller Caller, in PanoramaInput) (TaskView, error) {
	scope, ipID, wait, err := prepare(in.Common)
	if err != nil {
		return TaskView{}, err
	}
	prompt, err := s.styledPrompt(ctx, in.Prompt, scope.CanvasID, ipID, in.InjectIPStyle)
	if err != nil {
		return TaskView{}, err
	}
	return s.submit(ctx, caller, canvastask.SubmitInput{Kind: canvastask.KindImage, Prompt: prompt,
		Model: in.Model, ImageURLs: []string{in.ImageRef}, SceneType: "3d_panorama"},
		scope, "panorama", func() map[string]any { return panoramaNodeData(in) }, in.Position, wait)
}

// GenerateVideo 提交视频任务(文生 / 图生 / 多模态参考)。
func (s *Service) GenerateVideo(ctx context.Context, caller Caller, in VideoInput) (TaskView, error) {
	scope, ipID, wait, err := prepare(in.Common)
	if err != nil {
		return TaskView{}, err
	}
	prompt, err := s.styledPrompt(ctx, in.Prompt, scope.CanvasID, ipID, in.InjectIPStyle)
	if err != nil {
		return TaskView{}, err
	}
	return s.submit(ctx, caller, canvastask.SubmitInput{Kind: canvastask.KindVideo, Prompt: prompt,
		Model: in.Model, Size: in.Size, Ratio: in.Ratio, Seconds: in.Seconds,
		VideoRefs: VideoRefInputs(in.Refs)},
		scope, "video", func() map[string]any { return imageNodeData(prompt, in.Model) }, in.Position, wait)
}

// musicSource 判别音频节点的 source(与 composer 的四种创作态同口径)。判据
// 取 canvastask 提交裁决的同一份:参考音频 + 歌词 = 同曲换词(风格 prompt
// 选填);只给参考音频 = 翻唱;带歌词且开了人声 = 歌曲;其余 = 配乐。
// cover_strength 是同曲换词在部分模型上的旋钮,不参与判别。
func musicSource(in MusicInput) string {
	hasLyrics := strings.TrimSpace(in.Lyrics) != ""
	switch {
	case in.AudioRef != "" && hasLyrics:
		return "relyric"
	case in.AudioRef != "":
		return "cover"
	case hasLyrics && in.Instrumental != nil && !*in.Instrumental:
		return "song"
	default:
		return "music"
	}
}

// rejectStyleInjection 拦下音频三类的 inject_ip_style:画面风格段对声音没有
// 意义,静默忽略会让 agent 以为注入过了。
func rejectStyleInjection(on *bool) error {
	if on != nil && *on {
		return apierr.BadRequest("inject_ip_style 只对图片 / 全景 / 视频生效,音频任务不支持")
	}
	return nil
}

// speechModel 定下台词合成实际使用的 model:恒是音色登记的目标模型
// (canvastask 落行即如此),入参里的 model 只是调用方的声明 —— 与事实不一致
// 就当场拒,别让 agent 以为换了模型、却按另一个模型计费。音色本身查不到时
// 原样放行,交给 Submit 按它的口径报「音色不存在或已被删除」。
func (s *Service) speechModel(ctx context.Context, in SpeechInput) (string, error) {
	ledger, err := s.deps.Voices.Get(ctx, in.VoiceLedgerID)
	if err != nil || ledger.TargetModel == "" {
		return strings.TrimSpace(in.Model), nil
	}
	if model := strings.TrimSpace(in.Model); model != "" && model != ledger.TargetModel {
		return "", apierr.BadRequest("台词合成用的是音色登记的目标模型 " + ledger.TargetModel +
			":model 请省略,或与之一致")
	}
	return ledger.TargetModel, nil
}

// GenerateMusic 提交配乐 / 歌曲 / 翻唱 / 同曲换词任务。
func (s *Service) GenerateMusic(ctx context.Context, caller Caller, in MusicInput) (TaskView, error) {
	scope, _, wait, err := prepare(in.Common)
	if err != nil {
		return TaskView{}, err
	}
	if err := rejectStyleInjection(in.InjectIPStyle); err != nil {
		return TaskView{}, err
	}
	return s.submit(ctx, caller, canvastask.SubmitInput{Kind: canvastask.KindMusic, Prompt: in.Prompt,
		Model: in.Model, Instrumental: in.Instrumental, Lyrics: in.Lyrics, AudioRef: in.AudioRef,
		CoverStrength: in.CoverStrength},
		scope, "audio", func() map[string]any { return musicNodeData(in) }, in.Position, wait)
}

// GenerateSfx 提交音效任务。
func (s *Service) GenerateSfx(ctx context.Context, caller Caller, in SfxInput) (TaskView, error) {
	scope, _, wait, err := prepare(in.Common)
	if err != nil {
		return TaskView{}, err
	}
	if err := rejectStyleInjection(in.InjectIPStyle); err != nil {
		return TaskView{}, err
	}
	seconds := in.Seconds
	return s.submit(ctx, caller, canvastask.SubmitInput{Kind: canvastask.KindSfx, Prompt: in.Text,
		Model: in.Model, Seconds: &seconds},
		scope, "audio", func() map[string]any { return sfxNodeData(in) }, in.Position, wait)
}

// GenerateSpeech 提交台词合成任务。
func (s *Service) GenerateSpeech(ctx context.Context, caller Caller, in SpeechInput) (TaskView, error) {
	scope, _, wait, err := prepare(in.Common)
	if err != nil {
		return TaskView{}, err
	}
	if err := rejectStyleInjection(in.InjectIPStyle); err != nil {
		return TaskView{}, err
	}
	model, err := s.speechModel(ctx, in)
	if err != nil {
		return TaskView{}, err
	}
	in.Model = model // 节点 data 与任务行写同一个事实:实际合成用的模型
	return s.submit(ctx, caller, canvastask.SubmitInput{Kind: canvastask.KindTts, Prompt: in.Text,
		Model: in.Model, Tts: &canvastask.TtsInput{VoiceLedgerID: in.VoiceLedgerID, Text: in.Text, Instruction: in.Instruction}},
		scope, "audio", func() map[string]any { return ttsNodeData(in) }, in.Position, wait)
}

// CreateVoice 提交音色创建任务(design / clone)。不落画布:音色节点的台账
// 绑定逻辑在画布前端,这里只把台账 id 交给调用方。
func (s *Service) CreateVoice(ctx context.Context, caller Caller, in VoiceForm) (TaskView, error) {
	wait, err := waitOf(in.WaitSeconds)
	if err != nil {
		return TaskView{}, err
	}
	sampleID := int64(0)
	if in.SampleRef != "" {
		if sampleID = assetIDOfRef(in.SampleRef); sampleID == 0 {
			return TaskView{}, apierr.BadRequest("sample_ref 须是素材的内容寻址路径(asset.ref)")
		}
	}
	return s.submit(ctx, caller, canvastask.SubmitInput{Kind: canvastask.KindVoice, Prompt: in.PreviewText,
		Model: in.TargetModel, Voice: &canvastask.VoiceInput{Mode: in.Mode, Name: in.Name,
			TargetModel: in.TargetModel, VoicePrompt: in.VoicePrompt, PreviewText: in.PreviewText,
			SampleAssetID: sampleID}},
		canvastask.TaskScope{}, "", nil, nil, wait)
}

// GenerateCharacterSheets 成套生成角色设定图:每个类型一张,串行提交,prompt
// 由服务端按类型模板 + 角色事实 + IP 风格段拼装(与画布抽屉同一条链)。
// 产物归 IP 库(不落画布)。wait 是整批共享的等待预算。类型先在这里裁
// 一遍(去重、查枚举),让「逐张提交」这一步基本只剩落行 —— 中途失败的
// 话已提交的那几张照常跑,错误照带回,调用方用 list_tasks 能找回它们。
func (s *Service) GenerateCharacterSheets(ctx context.Context, caller Caller, in CharacterSheetsInput) ([]TaskView, error) {
	wait, err := waitOf(in.WaitSeconds)
	if err != nil {
		return nil, err
	}
	if err := s.requireGateway(); err != nil {
		return nil, err
	}
	if s.deps.Characters == nil || s.deps.TasksAPI == nil {
		return nil, failStore("sheets", errors.New("sheet host not wired"))
	}
	ch, err := s.deps.Characters.GetCharacter(ctx, in.CharacterID)
	if errors.Is(err, character.ErrCharacterNotFound) {
		return nil, apierr.NotFoundErr("角色不存在")
	}
	if err != nil {
		return nil, failStore("load character", err)
	}
	var types []string
	for _, raw := range in.SheetTypes {
		sheetType := strings.TrimSpace(raw)
		if !slices.Contains(canvastask.SheetTypes, sheetType) {
			return nil, apierr.BadRequest("sheet_types 只支持 " + strings.Join(canvastask.SheetTypes, "、"))
		}
		if !slices.Contains(types, sheetType) { // 同一类型只出一张
			types = append(types, sheetType)
		}
	}
	if len(types) == 0 {
		types = []string{canvastask.SheetTypes[0]}
	}
	views := make([]TaskView, 0, len(types))
	for _, sheetType := range types {
		task, err := s.deps.TasksAPI.SubmitSheet(ctx, ch.IPID, caller.Key.ID, canvastask.SheetInput{
			CharacterID: in.CharacterID, VariantID: in.VariantID, SheetType: sheetType,
			Model: in.Model, Size: in.Size, Background: in.Background, ImageURLs: in.ImageRefs})
		if err != nil {
			if len(views) > 0 {
				return views, err
			}
			return nil, err
		}
		s.deps.Payers.Bind(task.ID, caller.Secret)
		views = append(views, s.view(ctx, task))
	}
	if wait > 0 {
		deadline := time.Now().Add(wait)
		for i, v := range views {
			left := time.Until(deadline)
			if left <= 0 {
				break
			}
			t, err := s.deps.Tasks.Get(ctx, v.ID)
			if err != nil {
				continue
			}
			views[i], _ = s.waitTask(ctx, t, left)
		}
	}
	return views, nil
}

// GetTask 读调用方自己的一个任务,可选在 wait 之内等它到终态。
func (s *Service) GetTask(ctx context.Context, caller Caller, taskID string, wait time.Duration) (TaskView, error) {
	task, err := s.ownedTask(ctx, caller, taskID)
	if err != nil {
		return TaskView{}, err
	}
	return s.waitTask(ctx, task, wait)
}

// ListTasks 列调用方自己的任务(新到旧),可按状态过滤 —— 过滤下推进存储
// 查询:先按 limit 截断再筛,窗口外的行就永远查不到了(status 合法性由
// 两个传输层先裁)。
func (s *Service) ListTasks(ctx context.Context, caller Caller, status string, limit int) ([]TaskView, error) {
	if limit <= 0 {
		limit = 50
	}
	if limit > assetListMax {
		limit = assetListMax
	}
	tasks, err := s.deps.Tasks.ListByPayer(ctx, caller.Key.ID, canvastask.Status(strings.TrimSpace(status)), limit)
	if err != nil {
		return nil, failStore("list tasks", err)
	}
	out := make([]TaskView, 0, len(tasks))
	for _, t := range tasks {
		out = append(out, s.view(ctx, t))
	}
	return out, nil
}

// CancelTask 取消调用方自己的一个进行中任务(只有视频任务可取消,其余与
// 画布端点同码 409)。
func (s *Service) CancelTask(ctx context.Context, caller Caller, taskID string) (TaskView, error) {
	if err := s.requireGateway(); err != nil {
		return TaskView{}, err
	}
	task, err := s.ownedTask(ctx, caller, taskID)
	if err != nil {
		return TaskView{}, err
	}
	fresh, err := s.deps.TasksAPI.CancelTask(ctx, s.callerGateway(caller), task)
	if err != nil {
		return TaskView{}, err
	}
	s.deps.Payers.Release(task.ID)
	return s.view(ctx, fresh), nil
}

// RetryTask 把调用方自己的一个失败任务原地重试:任务 id 不变,调用方这把
// key 重新登记为付费方(worker 认领时取用)。
func (s *Service) RetryTask(ctx context.Context, caller Caller, taskID string) (TaskView, error) {
	if err := s.requireGateway(); err != nil {
		return TaskView{}, err
	}
	task, err := s.ownedTask(ctx, caller, taskID)
	if err != nil {
		return TaskView{}, err
	}
	if task.Status != canvastask.StatusFailed {
		return TaskView{}, apierr.ConflictErr("task_not_retryable", "只有失败的任务可以重试")
	}
	// 先登记再回队:worker 认领在 1s 级,登记必须早于行变成 queued。
	s.deps.Payers.Bind(task.ID, caller.Secret)
	fresh, err := s.deps.TasksAPI.RetryTask(ctx, task.ID, task.CanvasID)
	if err != nil {
		s.deps.Payers.Release(task.ID)
		return TaskView{}, err
	}
	return s.view(ctx, fresh), nil
}
