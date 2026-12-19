package canvastask_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/gachal/InfiniteChance/internal/asset"
	"github.com/gachal/InfiniteChance/internal/canvas"
	"github.com/gachal/InfiniteChance/internal/canvastask"
	"github.com/gachal/InfiniteChance/internal/channel"
	"github.com/gachal/InfiniteChance/internal/pricing"
	"github.com/gachal/InfiniteChance/internal/voice"
)

// fakeTasks is the in-memory Store double; handler tests run at the HTTP
// seam without MySQL (状态机的并发语义由 MySQL store 测试覆盖,这里只求
// 忠实反映状态与绑定).
type fakeTasks struct {
	tasks map[string]canvastask.Task
}

func newFakeTasks() *fakeTasks {
	return &fakeTasks{tasks: map[string]canvastask.Task{}}
}

// all answers every task in insertion-insensitive order for assertions.
func (f *fakeTasks) all() []canvastask.Task {
	out := make([]canvastask.Task, 0, len(f.tasks))
	for _, t := range f.tasks {
		out = append(out, t)
	}
	return out
}

func (f *fakeTasks) Create(_ context.Context, t canvastask.Task) (canvastask.Task, error) {
	if t.Status == "" {
		t.Status = canvastask.StatusQueued
	}
	now := time.Date(2026, 9, 3, 12, 0, 0, 0, time.UTC)
	t.CreatedAt, t.UpdatedAt = now, now
	f.tasks[t.ID] = t
	return t, nil
}

func (f *fakeTasks) Get(_ context.Context, id string) (canvastask.Task, error) {
	t, ok := f.tasks[id]
	if !ok {
		return canvastask.Task{}, canvastask.ErrNotFound
	}
	return t, nil
}

func (f *fakeTasks) ListByCanvas(_ context.Context, canvasID int64, limit int) ([]canvastask.Task, error) {
	var out []canvastask.Task
	for _, t := range f.tasks {
		if t.CanvasID == canvasID {
			out = append(out, t)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (f *fakeTasks) ListByIP(_ context.Context, ipID int64, limit int) ([]canvastask.Task, error) {
	var out []canvastask.Task
	for _, t := range f.tasks {
		if t.IPID == ipID && t.CanvasID == 0 {
			out = append(out, t)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// ListByPayer 按 98 号票调用方付费的口径收窄:只回 payer_key_id 相等的任务
// (界面任务不经 Agent 面),status 非空时只回该状态;keyID <= 0 恒回空切片
// (fake 与真 store 同纪律)。
func (f *fakeTasks) ListByPayer(_ context.Context, keyID int64, status canvastask.Status, limit int) ([]canvastask.Task, error) {
	if keyID <= 0 {
		return []canvastask.Task{}, nil
	}
	var out []canvastask.Task
	for _, t := range f.tasks {
		if t.PayerKeyID == keyID && (status == "" || t.Status == status) {
			out = append(out, t)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (f *fakeTasks) Claim(context.Context) (canvastask.Task, error) {
	return canvastask.Task{}, canvastask.ErrNotFound
}

func (f *fakeTasks) RequeueRunning(context.Context) (int64, error) { return 0, nil }

func (f *fakeTasks) FinalizeSuccess(_ context.Context, id string, _ asset.Asset) (canvastask.Task, bool, error) {
	t, err := f.Get(context.Background(), id)
	if err != nil {
		return canvastask.Task{}, false, err
	}
	return t, t.Status == canvastask.StatusRunning, nil
}

func (f *fakeTasks) FinalizeFailure(_ context.Context, id, errMsg string) (canvastask.Task, bool, error) {
	t, err := f.Get(context.Background(), id)
	if err != nil {
		return canvastask.Task{}, false, err
	}
	if t.Status != canvastask.StatusRunning {
		return t, false, nil
	}
	t.Status = canvastask.StatusFailed
	t.Error = errMsg
	f.tasks[t.ID] = t
	return t, true, nil
}

func (f *fakeTasks) ResetForRetry(_ context.Context, id string, canvasID int64) (canvastask.Task, error) {
	t, err := f.Get(context.Background(), id)
	if err != nil {
		return canvastask.Task{}, err
	}
	if t.Status != canvastask.StatusFailed || t.CanvasID != canvasID {
		return canvastask.Task{}, canvastask.ErrNotRetryable
	}
	t.Status = canvastask.StatusQueued
	t.Error = ""
	f.tasks[t.ID] = t
	return t, nil
}

func (f *fakeTasks) FinalizeVideoSuccess(_ context.Context, id string, _ asset.Asset) (canvastask.Task, bool, error) {
	t, err := f.Get(context.Background(), id)
	if err != nil {
		return canvastask.Task{}, false, err
	}
	return t, t.Status == canvastask.StatusRunning, nil
}

func (f *fakeTasks) FinalizeMusicSuccess(_ context.Context, id string, _ asset.Asset) (canvastask.Task, bool, error) {
	t, err := f.Get(context.Background(), id)
	if err != nil {
		return canvastask.Task{}, false, err
	}
	return t, t.Status == canvastask.StatusRunning, nil
}

func (f *fakeTasks) FinalizeCanceled(_ context.Context, id string) (canvastask.Task, bool, error) {
	t, err := f.Get(context.Background(), id)
	if err != nil {
		return canvastask.Task{}, false, err
	}
	if t.Status != canvastask.StatusRunning {
		return t, false, nil
	}
	t.Status = canvastask.StatusCanceled
	f.tasks[t.ID] = t
	return t, true, nil
}

func (f *fakeTasks) Cancel(_ context.Context, id string, canvasID int64) (canvastask.Task, error) {
	t, err := f.Get(context.Background(), id)
	if err != nil {
		return canvastask.Task{}, err
	}
	if t.CanvasID != canvasID || (t.Status != canvastask.StatusQueued && t.Status != canvastask.StatusRunning) {
		return canvastask.Task{}, canvastask.ErrNotCancelable
	}
	t.Status = canvastask.StatusCanceled
	f.tasks[t.ID] = t
	return t, nil
}

func (f *fakeTasks) AttachVoiceChannel(_ context.Context, _ string, _ int64) (canvastask.Task, bool, error) {
	return canvastask.Task{}, false, nil
}

func (f *fakeTasks) AttachRemoteVoice(_ context.Context, _ string, _ string) (canvastask.Task, bool, error) {
	return canvastask.Task{}, false, nil
}

func (f *fakeTasks) FinalizeVoiceSuccess(_ context.Context, _ string, _ voice.CreateInput, _ *asset.Asset) (canvastask.Task, bool, error) {
	return canvastask.Task{}, false, nil
}

func (f *fakeTasks) FinalizeTtsSuccess(ctx context.Context, id string, a asset.Asset, usage canvastask.TtsUsage) (canvastask.Task, bool, error) {
	return f.FinalizeSuccess(ctx, id, a)
}

func (f *fakeTasks) AttachRemote(_ context.Context, id, remoteTaskID string) (canvastask.Task, bool, error) {
	t, err := f.Get(context.Background(), id)
	if err != nil {
		return canvastask.Task{}, false, err
	}
	if t.Status != canvastask.StatusRunning {
		return t, false, nil
	}
	t.RemoteTaskID = remoteTaskID
	f.tasks[t.ID] = t
	return t, true, nil
}

// fakeCanvases answers Get like a two-canvas world.
type fakeCanvases struct{}

func (fakeCanvases) Get(_ context.Context, id int64) (canvas.Canvas, error) {
	if id == 7 {
		return canvas.Canvas{ID: 7, Name: "主画布"}, nil
	}
	return canvas.Canvas{}, canvas.ErrNotFound
}

// fakeAssets answers Get like a library holding one image asset whose
// vendor URL is alive and one stuck with a data: URI (厂商回 b64 的历史行).
type fakeAssets struct {
	// override 按素材 id 覆盖默认行:18 号票的解析顺序测试用它注入
	// 上传素材(url 为空、只有自有字节)等形状。
	override map[int64]asset.Asset
	// touched 记录 TouchLastUsed 的调用序(47 号票「解引用即算」断言面)。
	touched []int64
}

func (f fakeAssets) Get(_ context.Context, id int64) (asset.Asset, error) {
	if a, ok := f.override[id]; ok {
		return a, nil
	}
	switch id {
	case 5:
		return asset.Asset{ID: 5, Kind: asset.KindImage, URL: "https://img.example/ref.png",
			ObjectKey: "canvases/7/ct_ref/image.png"}, nil
	case 6:
		return asset.Asset{ID: 6, Kind: asset.KindImage, URL: "data:image/png;base64,AAAA"}, nil
	default:
		return asset.Asset{}, asset.ErrNotFound
	}
}

func (f *fakeAssets) TouchLastUsed(_ context.Context, id int64) error {
	f.touched = append(f.touched, id)
	return nil
}

// 48 号票接口加宽的桩:handler/worker 测试不查复用、不删行,恒空即可。
func (f fakeAssets) FindOldestByHash(context.Context, string) (asset.Asset, error) {
	return asset.Asset{}, asset.ErrNotFound
}

func (f fakeAssets) CountOthersOnObjectKey(context.Context, string, int64) (int, error) {
	return 0, nil
}

// fakePrices answers ByModel for one call-track and one token-track model.
type fakePrices struct{}

func (fakePrices) ByModel(_ context.Context, model string) (pricing.Price, error) {
	switch model {
	case "img-m":
		return pricing.Price{PublicModel: model, Unit: pricing.UnitCall,
			Call: &pricing.CallPrice{CNYPerCallMicros: 40_000}}, nil
	case "bgm-m":
		// 60 号票:配乐按次轨(一任务一首)。
		return pricing.Price{PublicModel: model, Unit: pricing.UnitCall,
			Call: &pricing.CallPrice{CNYPerCallMicros: 200_000}}, nil
	case "vid-m":
		return pricing.Price{PublicModel: model, Unit: pricing.UnitSecond,
			Call: &pricing.CallPrice{CNYPerCallMicros: 5_000}}, nil
	case "chat-m":
		return pricing.Price{PublicModel: model, Unit: pricing.UnitToken,
			Token: &pricing.TokenPrice{}}, nil
	case "sd-m":
		return pricing.Price{PublicModel: model, Unit: pricing.UnitToken,
			Token: &pricing.TokenPrice{OutputMicrosPerMTokens: 280_000,
				DefaultTokensPerSecond: 21_465}}, nil
	default:
		return pricing.Price{}, pricing.ErrNotFound
	}
}

func (fakePrices) List(_ context.Context) ([]pricing.Price, error) {
	return []pricing.Price{
		{PublicModel: "chat-m", Unit: pricing.UnitToken, Capabilities: []string{"chat"}, Token: &pricing.TokenPrice{}},
		{PublicModel: "sd-m", Unit: pricing.UnitToken, Capabilities: []string{"videos"}, Token: &pricing.TokenPrice{DefaultTokensPerSecond: 21_465}},
		{PublicModel: "zeta-img", Unit: pricing.UnitCall, Capabilities: []string{"images"}, Call: &pricing.CallPrice{}},
		{PublicModel: "alpha-img", Unit: pricing.UnitCall, Capabilities: []string{"images"}, Call: &pricing.CallPrice{
			CNYPerCallMicros: 350_000, // ¥0.35/张(38 号票目录带价断言用)
			SizeFactorMicros: map[string]int64{"1024x1024": 1_000_000, "2048x2048": 2_000_000},
		}},
		{PublicModel: "vid-m", Unit: pricing.UnitSecond, Capabilities: []string{"videos"}, Call: &pricing.CallPrice{}},
		{PublicModel: "zed-vid", Unit: pricing.UnitSecond, Capabilities: []string{"videos"}, Call: &pricing.CallPrice{}},
		// 88 号票:全景档(只进 ?capability=panorama,不进缺省 images 档)。
		{PublicModel: "pano-m", Unit: pricing.UnitCall, Capabilities: []string{"panorama"}, Call: &pricing.CallPrice{CNYPerCallMicros: 50_000}},
		// 无能力声明 = 不出现在任何下拉,但 prices 轨道投影保留(不变量)。
		{PublicModel: "bare-call-m", Unit: pricing.UnitCall, Call: &pricing.CallPrice{CNYPerCallMicros: 10_000}},
		// music 能力的按次行(混列病根样本):不进图片下拉,prices 保留。
		{PublicModel: "enroll-m", Unit: pricing.UnitCall, Capabilities: []string{"music"}, Call: &pricing.CallPrice{CNYPerCallMicros: 20_000}},
	}, nil
}

// fakeChannels 是目录端点的渠道只读桩(88 号票):缺省一条启用渠道、
// 能力位齐全,model_map 覆盖 fakePrices 里会进目录的模型 —— 既有目录
// 断言的渠道交集恒真;渠道过滤的行为用例另起测试换桩。bare-call-m 与
// enroll-m 故意不在映射里:它们靠能力位/轨道先被排除,钉 prices 投影
// 与渠道无关。
type fakeChannels struct{ chans []channel.Channel }

func (f fakeChannels) List(context.Context) ([]channel.Channel, error) {
	if len(f.chans) > 0 {
		return f.chans, nil
	}
	return []channel.Channel{{
		Name: "all-chan", Type: channel.TypeOpenAI, Enabled: true,
		Capabilities: []channel.Capability{
			channel.CapChat, channel.CapImages, channel.CapVideos,
			channel.CapAudio, channel.CapMusic, channel.CapSfx,
		},
		ModelMap: map[string]string{
			"chat-m": "up", "sd-m": "up", "zeta-img": "up", "alpha-img": "up",
			"vid-m": "up", "zed-vid": "up", "pano-m": "up",
		},
	}}, nil
}

// handlerEnv wires the /canvases and model-catalog routes the way the binary
// does (minus JWT), with the given stores and gateway.
type handlerEnv struct {
	engine  *gin.Engine
	tasks   *fakeTasks
	assets  *fakeAssets
	gateway *okGateway
}

func newHandlerEnv(gateway *okGateway) *handlerEnv {
	return newHandlerEnvWith(gateway, &fakeAssets{}, "")
}

// newHandlerEnvWith additionally injects the asset double and the object
// storage's public base URL (18 号票解析顺序;空串 = 未配置,现状行为)。
func newHandlerEnvWith(gateway *okGateway, assets *fakeAssets, publicBase string) *handlerEnv {
	gin.SetMode(gin.TestMode)
	tasks := newFakeTasks()
	r := gin.New()
	var gw canvastask.Gateway
	if gateway != nil {
		gw = gateway
	}
	var publicBaseURL func(context.Context) string
	if publicBase != "" {
		base := publicBase
		publicBaseURL = func(context.Context) string { return base }
	}
	group := r.Group("/canvases")
	canvastask.RegisterRoutes(group, &canvastask.Handlers{
		Tasks: tasks, Canvases: fakeCanvases{}, Models: fakePrices{}, Assets: assets, Gateway: gw,
		PublicBaseURL: publicBaseURL,
	})
	canvastask.RegisterModelRoutes(r.Group("/image-models"),
		&canvastask.ModelHandlers{Prices: fakePrices{}, Channels: fakeChannels{}})
	canvastask.RegisterVideoModelRoutes(r.Group("/video-models"),
		&canvastask.ModelHandlers{Prices: fakePrices{}, Channels: fakeChannels{}})
	return &handlerEnv{engine: r, tasks: tasks, assets: assets, gateway: gateway}
}

func (e *handlerEnv) do(t *testing.T, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	e.engine.ServeHTTP(w, req)
	return w
}

func (e *handlerEnv) postTask(t *testing.T, body string) *httptest.ResponseRecorder {
	t.Helper()
	return e.do(t, http.MethodPost, "/canvases/7/tasks", body)
}

// okGateway answers every generation with the same delivered image and
// records video-cancel calls so tests can assert the gateway task was
// canceled alongside the row.
type okGateway struct {
	url     string
	cancels []string
}

func (g *okGateway) GenerateImage(context.Context, canvastask.ImageRequest) (canvastask.ImageResult, error) {
	return canvastask.ImageResult{URL: g.url}, nil
}

func (g *okGateway) EditImage(context.Context, canvastask.EditRequest) (canvastask.ImageResult, error) {
	return canvastask.ImageResult{URL: g.url}, nil
}

func (g *okGateway) SubmitVideo(context.Context, canvastask.VideoRequest) (canvastask.VideoSubmitResult, error) {
	return canvastask.VideoSubmitResult{TaskID: "vt_handler_ok"}, nil
}

func (g *okGateway) PollVideo(context.Context, string) (canvastask.VideoPoll, error) {
	return canvastask.VideoPoll{Status: "running"}, nil
}

func (g *okGateway) CancelVideo(_ context.Context, taskID string) error {
	g.cancels = append(g.cancels, taskID)
	return nil
}

func (g *okGateway) CreateVoice(context.Context, canvastask.VoiceCreateRequest) (canvastask.VoiceCreateResult, error) {
	return canvastask.VoiceCreateResult{VoiceID: "vd_handler_ok", Status: "DEPLOYING"}, nil
}

func (g *okGateway) QueryVoice(context.Context, int64, string, string) (string, error) {
	return "DEPLOYING", nil
}

func (g *okGateway) DeleteVoice(context.Context, int64, string, string) error { return nil }

func (g *okGateway) SynthesizeSpeech(context.Context, canvastask.SpeechRequest) (canvastask.SpeechResult, error) {
	return canvastask.SpeechResult{AudioURL: g.url, Usage: canvastask.TtsUsage{Chars: 6}}, nil
}

func (g *okGateway) ListAudioModels(context.Context) (canvastask.AudioModelCatalog, error) {
	return canvastask.AudioModelCatalog{Models: []string{}, Prices: map[string]pricing.PriceSummary{}}, nil
}

func (g *okGateway) SubmitMusic(context.Context, canvastask.MusicRequest) (canvastask.MusicSubmitResult, error) {
	return canvastask.MusicSubmitResult{TaskID: "mt_handler_ok"}, nil
}

func (g *okGateway) PollMusic(context.Context, string) (canvastask.MusicPoll, error) {
	return canvastask.MusicPoll{Status: "running"}, nil
}

func (g *okGateway) ListMusicModels(context.Context) (canvastask.MusicModelCatalog, error) {
	return canvastask.MusicModelCatalog{Models: []string{}, Prices: map[string]pricing.PriceSummary{}}, nil
}

func (g *okGateway) CreateSfx(_ context.Context, req canvastask.SfxRequest) (canvastask.SfxResult, error) {
	return canvastask.SfxResult{AudioURL: g.url, Seconds: req.Seconds}, nil
}

func (g *okGateway) ListSfxModels(context.Context) (canvastask.SfxModelCatalog, error) {
	return canvastask.SfxModelCatalog{Models: []string{}, Prices: map[string]pricing.PriceSummary{}}, nil
}

func TestHandlerCreateTaskQueuesWork(t *testing.T) {
	env := newHandlerEnv(&okGateway{url: "https://img.example/ok.png"})

	w := env.postTask(t, `{"node_id":"image-1-1","prompt":"一只在月光下奔跑的猫","model":"img-m","size":"1024x1024"}`)
	if w.Code != http.StatusCreated {
		t.Fatalf("status = %d body %s, want 201", w.Code, w.Body.String())
	}
	var resp struct {
		Task struct {
			ID       string `json:"id"`
			CanvasID int64  `json:"canvas_id"`
			NodeID   string `json:"node_id"`
			Kind     string `json:"kind"`
			Status   string `json:"status"`
			Prompt   string `json:"prompt"`
			Model    string `json:"model"`
			Attempts int64  `json:"attempts"`
			ImageURL string `json:"image_url"`
		} `json:"task"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("response not JSON: %v", err)
	}
	task := resp.Task
	if !strings.HasPrefix(task.ID, "ct_") || task.CanvasID != 7 || task.NodeID != "image-1-1" ||
		task.Kind != "image" || task.Status != "queued" || task.Attempts != 0 || task.ImageURL != "" {
		t.Fatalf("task = %+v, want a queued ct_ task bound to the node", task)
	}
	if _, ok := env.tasks.tasks[task.ID]; !ok {
		t.Errorf("task %s not stored", task.ID)
	}
}

func TestHandlerCreateTaskValidations(t *testing.T) {
	env := newHandlerEnv(&okGateway{url: "https://img.example/ok.png"})

	cases := []struct {
		name string
		code int
		body string
		path string
	}{
		{"未知画布", http.StatusNotFound, `{"node_id":"n","prompt":"p","model":"img-m"}`, "/canvases/99/tasks"},
		{"缺 node_id", http.StatusBadRequest, `{"prompt":"p","model":"img-m"}`, "/canvases/7/tasks"},
		{"未知 kind", http.StatusBadRequest, `{"node_id":"n","prompt":"p","model":"img-m","kind":"audio"}`, "/canvases/7/tasks"},
		{"video 参考图非 http", http.StatusBadRequest, `{"node_id":"n","prompt":"p","model":"vid-m","kind":"video","image_url":"data:image/png;base64,AAAA"}`, "/canvases/7/tasks"},
		{"video 秒数越界", http.StatusBadRequest, `{"node_id":"n","prompt":"p","model":"vid-m","kind":"video","image_url":"https://img.example/a.png","seconds":101}`, "/canvases/7/tasks"},
		{"video 秒数为零", http.StatusBadRequest, `{"node_id":"n","prompt":"p","model":"vid-m","kind":"video","image_url":"https://img.example/a.png","seconds":0}`, "/canvases/7/tasks"},
		{"video 模型非按秒轨", http.StatusBadRequest, `{"node_id":"n","prompt":"p","model":"img-m","kind":"video","image_url":"https://img.example/a.png"}`, "/canvases/7/tasks"},
		{"空 prompt", http.StatusBadRequest, `{"node_id":"n","prompt":"  ","model":"img-m"}`, "/canvases/7/tasks"},
		{"缺 model", http.StatusBadRequest, `{"node_id":"n","prompt":"p"}`, "/canvases/7/tasks"},
		{"模型未配价", http.StatusBadRequest, `{"node_id":"n","prompt":"p","model":"nope"}`, "/canvases/7/tasks"},
		{"生图模型非按次轨", http.StatusBadRequest, `{"node_id":"n","prompt":"p","model":"chat-m"}`, "/canvases/7/tasks"},
		{"坏画布 id", http.StatusBadRequest, `{}`, "/canvases/zero/tasks"},
	}
	for _, tc := range cases {
		w := env.do(t, http.MethodPost, tc.path, tc.body)
		if w.Code != tc.code {
			t.Errorf("%s: status = %d body %s, want %d", tc.name, w.Code, w.Body.String(), tc.code)
		}
	}

	// model_not_priced 的机器码要稳定,前端按它提示。
	w := env.do(t, http.MethodPost, "/canvases/7/tasks", `{"node_id":"n","prompt":"p","model":"nope"}`)
	if !strings.Contains(w.Body.String(), "model_not_priced") {
		t.Errorf("body = %s, want the model_not_priced code", w.Body.String())
	}
}

// 60 号票配乐提交:kind=music 落 queued 任务(prompt/model 进任务行,
// 产物素材与元数据回填由 worker/前端对账);按次轨预检 —— 未配价与轨道
// 错位的提交当场 400,不让注定失败的任务进队列。
func TestHandlerCreateMusicTask(t *testing.T) {
	env := newHandlerEnv(&okGateway{url: "https://audio.example/ok.mp3"})

	w := env.postTask(t, `{"node_id":"audio-1","kind":"music","prompt":"轻快的电子爵士","model":"bgm-m"}`)
	if w.Code != http.StatusCreated {
		t.Fatalf("status = %d body %s, want 201", w.Code, w.Body.String())
	}
	var resp struct {
		Task struct {
			ID     string `json:"id"`
			Kind   string `json:"kind"`
			Status string `json:"status"`
			Prompt string `json:"prompt"`
			Model  string `json:"model"`
		} `json:"task"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("response not JSON: %v", err)
	}
	task := resp.Task
	if !strings.HasPrefix(task.ID, "ct_") || task.Kind != "music" || task.Status != "queued" ||
		task.Prompt != "轻快的电子爵士" || task.Model != "bgm-m" {
		t.Fatalf("task = %+v, want a queued music task with the form facts", task)
	}
	if _, ok := env.tasks.tasks[task.ID]; !ok {
		t.Errorf("task %s not stored", task.ID)
	}

	cases := []struct {
		name string
		code int
		body string
	}{
		{"未配价", http.StatusBadRequest, `{"node_id":"n","kind":"music","prompt":"p","model":"nope"}`},
		{"轨道错位", http.StatusBadRequest, `{"node_id":"n","kind":"music","prompt":"p","model":"vid-m"}`},
		{"空描述", http.StatusBadRequest, `{"node_id":"n","kind":"music","prompt":"   ","model":"bgm-m"}`},
		{"超长描述", http.StatusBadRequest, `{"node_id":"n","kind":"music","prompt":"` + strings.Repeat("雨", 2001) + `","model":"bgm-m"}`},
	}
	for _, tc := range cases {
		if w := env.postTask(t, tc.body); w.Code != tc.code {
			t.Errorf("%s: status = %d body %s, want %d", tc.name, w.Code, w.Body.String(), tc.code)
		}
	}
}

// 62 号票歌曲提交:kind=music 收 instrumental(缺省 true)与 lyrics
// (≤3500);人声歌曲(instrumental=false)可携带歌词落任务行,纯音乐显式
// 携带歌词 400(与网关 /v1/audio/music 同款互斥校验,不让注定被网关拒的
// 任务进队列)。
func TestHandlerCreateMusicTaskSongGuards(t *testing.T) {
	env := newHandlerEnv(&okGateway{url: "https://audio.example/ok.mp3"})

	// 人声歌曲:201,任务行带歌词与 instrumental:false。
	w := env.postTask(t, `{"node_id":"audio-1","kind":"music","prompt":"city night run","model":"bgm-m","instrumental":false,"lyrics":"夜色慢慢降落"}`)
	if w.Code != http.StatusCreated {
		t.Fatalf("song status = %d body %s, want 201", w.Code, w.Body.String())
	}
	var resp struct {
		Task struct {
			ID           string `json:"id"`
			Lyrics       string `json:"lyrics"`
			Instrumental bool   `json:"instrumental"`
		} `json:"task"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("response not JSON: %v", err)
	}
	if resp.Task.Lyrics != "夜色慢慢降落" || resp.Task.Instrumental {
		t.Fatalf("task = %+v, want lyrics recorded and instrumental=false", resp.Task)
	}
	stored, ok := env.tasks.tasks[resp.Task.ID]
	if !ok || stored.Lyrics != "夜色慢慢降落" || stored.Instrumental {
		t.Fatalf("stored = %+v ok=%v, want the song facts on the row", stored, ok)
	}

	// 纯音乐缺省:instrumental 不传 = true(60 号票行为不变)。
	w = env.postTask(t, `{"node_id":"audio-2","kind":"music","prompt":"纯音乐","model":"bgm-m"}`)
	if w.Code != http.StatusCreated {
		t.Fatalf("default status = %d body %s, want 201", w.Code, w.Body.String())
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("response not JSON: %v", err)
	}
	if !resp.Task.Instrumental || resp.Task.Lyrics != "" {
		t.Fatalf("default task = %+v, want instrumental=true without lyrics", resp.Task)
	}

	cases := []struct {
		name string
		code int
		body string
	}{
		{"纯音乐携带歌词", http.StatusBadRequest, `{"node_id":"n","kind":"music","prompt":"p","model":"bgm-m","instrumental":true,"lyrics":"多余的歌"}`},
		{"歌词超长", http.StatusBadRequest, `{"node_id":"n","kind":"music","prompt":"p","model":"bgm-m","instrumental":false,"lyrics":"` + strings.Repeat("雨", 3501) + `"}`},
	}
	for _, tc := range cases {
		if w := env.postTask(t, tc.body); w.Code != tc.code {
			t.Errorf("%s: status = %d body %s, want %d", tc.name, w.Code, w.Body.String(), tc.code)
		}
	}
}

// 78 号票翻唱提交:kind=music 收可选 audio_ref —— 素材内容寻址要求素材行
// kind=audio 并解出厂商可达地址落行(「提交时解析、行自足」,素材 id 不进
// 任务行),http(s) 直通(素材身份无从查证,不 touch),data: 拒;解引用
// 成功 touch last_used(47 号票「服务端解引用即算」)。kind 仍为 music,
// 翻唱由前端 source:'cover' 与任务行 audio_ref 列区分。
func TestHandlerCreateMusicTaskCoverAudioRef(t *testing.T) {
	assets := &fakeAssets{override: map[int64]asset.Asset{
		8:  {ID: 8, Kind: asset.KindAudio, ObjectKey: "uploads/20261104/abc.mp3"},
		9:  {ID: 9, Kind: asset.KindVideo, URL: "https://vendor.example/clip.mp4"},
		10: {ID: 10, Kind: asset.KindAudio, URL: "data:audio/mpeg;base64,AAAA"},
	}}
	env := newHandlerEnvWith(&okGateway{url: "https://audio.example/ok.mp3"}, assets, "https://cdn.example")

	// 内容寻址:解出自有存储公网地址落行(18 号票顺序),解出即 touch。
	w := env.postTask(t, `{"node_id":"audio-cover","kind":"music","prompt":"city pop cover","model":"bgm-m","instrumental":false,"audio_ref":"/api/assets/8/content"}`)
	if w.Code != http.StatusCreated {
		t.Fatalf("content-path status = %d body %s, want 201", w.Code, w.Body.String())
	}
	var resp struct {
		Task struct {
			ID string `json:"id"`
		} `json:"task"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("response not JSON: %v", err)
	}
	stored, ok := env.tasks.tasks[resp.Task.ID]
	if !ok {
		t.Fatalf("task %s not stored", resp.Task.ID)
	}
	if stored.AudioRef != "https://cdn.example/uploads/20261104/abc.mp3" {
		t.Fatalf("audio_ref = %q, want the resolved public address on the row", stored.AudioRef)
	}
	if !containsID(assets.touched, 8) {
		t.Errorf("touched = %v, want 8 (解引用即算)", assets.touched)
	}

	// http(s) 直通:原样落行,素材身份无从查证、不 touch。
	before := len(assets.touched)
	w = env.postTask(t, `{"node_id":"audio-cover2","kind":"music","prompt":"cover","model":"bgm-m","instrumental":false,"audio_ref":"https://vendor.example/original.mp3"}`)
	if w.Code != http.StatusCreated {
		t.Fatalf("http(s) status = %d body %s, want 201", w.Code, w.Body.String())
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("response not JSON: %v", err)
	}
	if stored, ok := env.tasks.tasks[resp.Task.ID]; !ok || stored.AudioRef != "https://vendor.example/original.mp3" {
		t.Fatalf("stored = %+v ok=%v, want the verbatim http(s) address", stored, ok)
	}
	if len(assets.touched) != before {
		t.Errorf("touched grew to %v, want no touch for a bare http(s) ref", assets.touched)
	}

	// 形状守卫:data: 拒、素材缺失 404、种类不符 400、形状不对 400 ——
	// 全部不落任务行。
	guards := []struct {
		name string
		code int
		ref  string
	}{
		{"data: 内联", http.StatusBadRequest, "data:audio/mpeg;base64,AAAA"},
		{"素材缺失", http.StatusNotFound, "/api/assets/999999/content"},
		{"种类不符", http.StatusBadRequest, "/api/assets/9/content"},
		{"形状不对", http.StatusBadRequest, "/uploads/loose-file.mp3"},
		{"b64 素材行", http.StatusBadRequest, "/api/assets/10/content"},
	}
	for _, tc := range guards {
		body := `{"node_id":"n","kind":"music","prompt":"p","model":"bgm-m","audio_ref":"` + tc.ref + `"}`
		if w := env.postTask(t, body); w.Code != tc.code {
			t.Errorf("%s: status = %d body %s, want %d", tc.name, w.Code, w.Body.String(), tc.code)
		}
	}
	for _, task := range env.tasks.all() {
		if task.AudioRef != "" && !strings.HasPrefix(task.AudioRef, "https://") {
			t.Errorf("task %s audio_ref = %q, want only resolved rows", task.ID, task.AudioRef)
		}
	}

	// 缺省不传:audio_ref 空串落行(普通音乐/歌曲任务形状不变)。
	w = env.postTask(t, `{"node_id":"audio-bgm","kind":"music","prompt":"纯音乐","model":"bgm-m"}`)
	if w.Code != http.StatusCreated {
		t.Fatalf("plain status = %d body %s, want 201", w.Code, w.Body.String())
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("response not JSON: %v", err)
	}
	if stored, ok := env.tasks.tasks[resp.Task.ID]; !ok || stored.AudioRef != "" {
		t.Fatalf("plain stored = %+v ok=%v, want empty audio_ref", stored, ok)
	}
}

func containsID(ids []int64, want int64) bool {
	for _, id := range ids {
		if id == want {
			return true
		}
	}
	return false
}

// 61 号票音效提交:kind=sfx 落 queued 任务(描述进 prompt 列、seconds 复用
// video 的既有列,不加列);按秒轨预检 —— 未配价与轨道错位(call/character)
// 的提交当场 400,不让注定失败的任务进队列。seconds 域 1–30 与网关同源。
func TestHandlerCreateSfxTask(t *testing.T) {
	env := newHandlerEnv(&okGateway{url: "https://audio.example/ok.mp3"})

	w := env.postTask(t, `{"node_id":"audio-1","kind":"sfx","prompt":"雷声轰鸣,由远及近","model":"vid-m","seconds":5}`)
	if w.Code != http.StatusCreated {
		t.Fatalf("status = %d body %s, want 201", w.Code, w.Body.String())
	}
	var resp struct {
		Task struct {
			ID      string `json:"id"`
			Kind    string `json:"kind"`
			Status  string `json:"status"`
			Prompt  string `json:"prompt"`
			Model   string `json:"model"`
			Seconds int64  `json:"seconds"`
		} `json:"task"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("response not JSON: %v", err)
	}
	task := resp.Task
	if !strings.HasPrefix(task.ID, "ct_") || task.Kind != "sfx" || task.Status != "queued" ||
		task.Prompt != "雷声轰鸣,由远及近" || task.Model != "vid-m" || task.Seconds != 5 {
		t.Fatalf("task = %+v, want a queued sfx task with the form facts", task)
	}
	stored, ok := env.tasks.tasks[task.ID]
	if !ok || stored.Seconds != 5 || stored.Kind != canvastask.KindSfx {
		t.Fatalf("stored = %+v ok=%v, want seconds preserved on the row", stored, ok)
	}

	cases := []struct {
		name string
		code int
		body string
	}{
		{"未配价", http.StatusBadRequest, `{"node_id":"n","kind":"sfx","prompt":"p","model":"nope","seconds":5}`},
		{"轨道错位(call)", http.StatusBadRequest, `{"node_id":"n","kind":"sfx","prompt":"p","model":"img-m","seconds":5}`},
		{"轨道错位(token)", http.StatusBadRequest, `{"node_id":"n","kind":"sfx","prompt":"p","model":"sd-m","seconds":5}`},
		{"空描述", http.StatusBadRequest, `{"node_id":"n","kind":"sfx","prompt":"   ","model":"vid-m","seconds":5}`},
		{"超长描述", http.StatusBadRequest, `{"node_id":"n","kind":"sfx","prompt":"` + strings.Repeat("雷", 2001) + `","model":"vid-m","seconds":5}`},
		{"seconds=0", http.StatusBadRequest, `{"node_id":"n","kind":"sfx","prompt":"p","model":"vid-m","seconds":0}`},
		{"seconds=31", http.StatusBadRequest, `{"node_id":"n","kind":"sfx","prompt":"p","model":"vid-m","seconds":31}`},
		{"缺 seconds", http.StatusBadRequest, `{"node_id":"n","kind":"sfx","prompt":"p","model":"vid-m"}`},
	}
	for _, tc := range cases {
		if w := env.postTask(t, tc.body); w.Code != tc.code {
			t.Errorf("%s: status = %d body %s, want %d", tc.name, w.Code, w.Body.String(), tc.code)
		}
	}
}

func TestHandlerCreateWithoutGatewayAnswers503(t *testing.T) {
	env := newHandlerEnv(nil)
	w := env.postTask(t, `{"node_id":"n","prompt":"p","model":"img-m"}`)
	if w.Code != http.StatusServiceUnavailable || !strings.Contains(w.Body.String(), "gateway_unconfigured") {
		t.Fatalf("status = %d body %s, want 503 gateway_unconfigured", w.Code, w.Body.String())
	}
}

func TestHandlerListAndGetTasks(t *testing.T) {
	env := newHandlerEnv(&okGateway{url: "https://img.example/ok.png"})
	if w := env.postTask(t, `{"node_id":"image-1-1","prompt":"p1","model":"img-m"}`); w.Code != http.StatusCreated {
		t.Fatalf("seed 1 = %d, want 201", w.Code)
	}
	if w := env.postTask(t, `{"node_id":"image-1-2","prompt":"p2","model":"img-m"}`); w.Code != http.StatusCreated {
		t.Fatalf("seed 2 = %d, want 201", w.Code)
	}
	ids := make([]string, 0, 2)
	for id := range env.tasks.tasks {
		ids = append(ids, id)
	}

	w := env.do(t, http.MethodGet, "/canvases/7/tasks", "")
	if w.Code != http.StatusOK {
		t.Fatalf("list status = %d, want 200", w.Code)
	}
	var list struct {
		Tasks []struct {
			ID     string `json:"id"`
			Status string `json:"status"`
		} `json:"tasks"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil {
		t.Fatalf("list not JSON: %v", err)
	}
	if len(list.Tasks) != 2 {
		t.Fatalf("tasks = %d, want 2", len(list.Tasks))
	}

	w = env.do(t, http.MethodGet, "/canvases/7/tasks/"+ids[0], "")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), ids[0]) {
		t.Fatalf("get = %d %s, want the task echoed", w.Code, w.Body.String())
	}
	// 别的画布的任务按不存在回答。
	w = env.do(t, http.MethodGet, "/canvases/8/tasks/"+ids[0], "")
	if w.Code != http.StatusNotFound {
		t.Errorf("cross-canvas get = %d, want 404", w.Code)
	}
	w = env.do(t, http.MethodGet, "/canvases/7/tasks/ct_missing", "")
	if w.Code != http.StatusNotFound {
		t.Errorf("missing get = %d, want 404", w.Code)
	}
}

func TestHandlerRetryRequeuesFailedTask(t *testing.T) {
	env := newHandlerEnv(&okGateway{url: "https://img.example/ok.png"})
	w := env.postTask(t, `{"node_id":"image-1-1","prompt":"p","model":"img-m"}`)
	var created struct {
		Task struct {
			ID string `json:"id"`
		} `json:"task"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &created); err != nil {
		t.Fatalf("create not JSON: %v", err)
	}
	id := created.Task.ID

	// 排队中的任务不可重试。
	if r := env.do(t, http.MethodPost, "/canvases/7/tasks/"+id+"/retry", ""); r.Code != http.StatusConflict {
		t.Fatalf("queued retry = %d, want 409", r.Code)
	}
	// 失败后可原地重试:回 200 且状态回 queued。
	failed := env.tasks.tasks[id]
	failed.Status = canvastask.StatusFailed
	failed.Error = "boom"
	env.tasks.tasks[id] = failed
	r := env.do(t, http.MethodPost, "/canvases/7/tasks/"+id+"/retry", "")
	if r.Code != http.StatusOK {
		t.Fatalf("failed retry = %d body %s, want 200", r.Code, r.Body.String())
	}
	if got := env.tasks.tasks[id]; got.Status != canvastask.StatusQueued || got.Error != "" {
		t.Errorf("task after retry = %+v, want queued with cleared failure", got)
	}
	// 未知任务 404。
	if r := env.do(t, http.MethodPost, "/canvases/7/tasks/ct_missing/retry", ""); r.Code != http.StatusNotFound {
		t.Errorf("missing retry = %d, want 404", r.Code)
	}
}

func TestHandlerRetryWithoutGatewayAnswers503(t *testing.T) {
	env := newHandlerEnv(nil)
	if r := env.do(t, http.MethodPost, "/canvases/7/tasks/ct_x/retry", ""); r.Code != http.StatusServiceUnavailable {
		t.Errorf("retry without gateway = %d, want 503", r.Code)
	}
}

func TestHandlerImageModelsListsCallTrackOnly(t *testing.T) {
	env := newHandlerEnv(&okGateway{url: "x"})
	w := env.do(t, http.MethodGet, "/image-models", "")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	var resp struct {
		Models []string `json:"models"`
		Prices map[string]struct {
			Unit        string             `json:"unit"`
			CNYPerCall  float64            `json:"cny_per_call"`
			SizeFactors map[string]float64 `json:"size_factors"`
		} `json:"prices"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("not JSON: %v", err)
	}
	if len(resp.Models) != 2 || resp.Models[0] != "alpha-img" || resp.Models[1] != "zeta-img" {
		t.Errorf("models = %v, want the two images-capable call-track models sorted", resp.Models)
	}
	// 38 号票:目录随行带 prices 摘要(人类元单位与系数)。88 号票不变量:
	// prices 维持该端点轨道投影、不按能力/渠道收窄 —— 全部 5 个 call 行
	// (含 pano-m/bare-call-m/enroll-m)都在,只收窄 models 名单。
	if len(resp.Prices) != 5 {
		t.Fatalf("prices = %v, want the full call-track projection (5 rows)", resp.Prices)
	}
	if _, ok := resp.Prices["enroll-m"]; !ok {
		t.Errorf("prices missing enroll-m: track projection must not be narrowed by capability")
	}
	if p := resp.Prices["alpha-img"]; p.Unit != "call" || p.CNYPerCall <= 0 || len(p.SizeFactors) == 0 {
		t.Errorf("alpha-img summary = %+v, want call track with CNY unit price and factors", p)
	}
}

func TestHandlerCreateVideoTaskQueuesWork(t *testing.T) {
	env := newHandlerEnv(&okGateway{url: "https://img.example/ok.png"})

	body := `{"node_id":"video-1-1","kind":"video","prompt":"镜头缓缓推进","model":"vid-m","image_url":"https://img.example/cat.png"}`
	w := env.postTask(t, body)
	if w.Code != http.StatusCreated {
		t.Fatalf("status = %d body %s, want 201", w.Code, w.Body.String())
	}
	var resp struct {
		Task struct {
			ID      string `json:"id"`
			Kind    string `json:"kind"`
			Status  string `json:"status"`
			Seconds int64  `json:"seconds"`
		} `json:"task"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("response not JSON: %v", err)
	}
	task := resp.Task
	if !strings.HasPrefix(task.ID, "ct_") || task.Kind != "video" ||
		task.Status != "queued" || task.Seconds != 0 {
		t.Fatalf("task = %+v, want a queued video task with auto seconds (0)", task)
	}
	// 参考图与秒数落库(worker 提交网关时要用);参考图不进任务 JSON。
	stored := env.tasks.tasks[task.ID]
	if stored.ImageRef != "https://img.example/cat.png" || stored.Seconds != 0 {
		t.Errorf("stored = %+v, want the reference image on the row and seconds 0 (auto)", stored)
	}

	// 显式秒数生效。
	w = env.postTask(t, `{"node_id":"video-1-2","kind":"video","prompt":"p","model":"vid-m","image_url":"https://img.example/a.png","seconds":10}`)
	if w.Code != http.StatusCreated {
		t.Fatalf("explicit seconds status = %d body %s, want 201", w.Code, w.Body.String())
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("response not JSON: %v", err)
	}
	if resp.Task.Seconds != 10 {
		t.Errorf("seconds = %d, want 10", resp.Task.Seconds)
	}
}

// TestHandlerCreateVideoTaskRefs 覆盖 24 号票的结构化参考:文生视频(无参考
// 合法)、http(s) 透传、素材解引用与 kind 校验、角色数量上限、ratio/size
// 直传;单串 image_url 旧形态照常兼容。
func TestHandlerCreateVideoTaskRefs(t *testing.T) {
	assets := fakeAssets{override: map[int64]asset.Asset{
		8: {ID: 8, Kind: asset.KindVideo, URL: "https://img.example/clip.mp4"},
		9: {ID: 9, Kind: asset.KindAudio, URL: "https://img.example/voice.mp3",
			ObjectKey: "uploads/20260930/a.mp3"},
	}}
	env := newHandlerEnvWith(&okGateway{url: "x"}, &assets, "")

	post := func(body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/canvases/7/tasks", strings.NewReader(body))
		env.engine.ServeHTTP(w, req)
		return w
	}

	// 文生视频:无任何参考、无 seconds,合法入队。
	w := post(`{"node_id":"video-9-1","kind":"video","prompt":"p","model":"vid-m","ratio":"16:9","size":"720p"}`)
	if w.Code != http.StatusCreated {
		t.Fatalf("text-to-video status = %d body %s, want 201", w.Code, w.Body.String())
	}
	var resp struct {
		Task struct {
			ID     string `json:"id"`
			Ratio  string `json:"ratio"`
			Size   string `json:"size"`
			Second int64  `json:"seconds"`
		} `json:"task"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("response not JSON: %v", err)
	}
	stored := env.tasks.tasks[resp.Task.ID]
	if len(stored.VideoRefs) != 0 || stored.ImageRef != "" ||
		stored.Ratio != "16:9" || stored.Size != "720p" || stored.Seconds != 0 {
		t.Errorf("text-to-video stored = %+v, want no refs, ratio/size verbatim, seconds 0", stored)
	}
	if resp.Task.Ratio != "16:9" {
		t.Errorf("ratio echo = %q, want verbatim", resp.Task.Ratio)
	}

	// 结构化参考:http(s) 原样透传,素材内容寻址解出真实地址并校验 kind。
	w = post(`{"node_id":"video-9-2","kind":"video","prompt":"p","model":"vid-m","seconds":5,"video_refs":[` +
		`{"url":"https://img.example/first.png","kind":"image","role":"first_frame"},` +
		`{"url":"/api/assets/5/content","kind":"image","role":"last_frame"},` +
		`{"url":"/api/assets/8/content","kind":"video","role":"reference_video"},` +
		`{"url":"https://img.example/extra.png","kind":"image","role":"reference_image"}]}`)
	if w.Code != http.StatusCreated {
		t.Fatalf("structured refs status = %d body %s, want 201", w.Code, w.Body.String())
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("response not JSON: %v", err)
	}
	stored = env.tasks.tasks[resp.Task.ID]
	if len(stored.VideoRefs) != 4 {
		t.Fatalf("stored refs = %+v, want 4", stored.VideoRefs)
	}
	// 顺序保留:第 2 条解析到素材 5 的厂商地址,第 3 条到视频素材 8。
	if stored.VideoRefs[0].URL != "https://img.example/first.png" ||
		stored.VideoRefs[1].URL != "https://img.example/ref.png" ||
		stored.VideoRefs[2].URL != "https://img.example/clip.mp4" ||
		stored.VideoRefs[3].URL != "https://img.example/extra.png" {
		t.Errorf("resolved refs = %+v, want asset rows dereferenced in order", stored.VideoRefs)
	}

	// 角色与 kind 不符:首帧给了视频 kind。
	w = post(`{"node_id":"x","kind":"video","prompt":"p","model":"vid-m","video_refs":[{"url":"https://a/b.mp4","kind":"video","role":"first_frame"}]}`)
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "role") {
		t.Errorf("role/kind mismatch = %d %s, want 400 naming the role", w.Code, w.Body.String())
	}
	// 素材 kind 与角色不符:图片素材当参考视频。
	w = post(`{"node_id":"x","kind":"video","prompt":"p","model":"vid-m","video_refs":[{"url":"/api/assets/5/content","kind":"video","role":"reference_video"}]}`)
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "种类") {
		t.Errorf("asset kind mismatch = %d %s, want 400 naming the kind", w.Code, w.Body.String())
	}
	// 素材不存在:404。
	w = post(`{"node_id":"x","kind":"video","prompt":"p","model":"vid-m","video_refs":[{"url":"/api/assets/404/content","kind":"image","role":"first_frame"}]}`)
	if w.Code != http.StatusNotFound {
		t.Errorf("missing asset = %d, want 404", w.Code)
	}
	// 双首帧:超限拒收。
	w = post(`{"node_id":"x","kind":"video","prompt":"p","model":"vid-m","video_refs":[` +
		`{"url":"https://a/1.png","kind":"image","role":"first_frame"},` +
		`{"url":"https://a/2.png","kind":"image","role":"first_frame"}]}`)
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "超限") {
		t.Errorf("double first frame = %d %s, want 400 cap rejection", w.Code, w.Body.String())
	}
	// 第十张参考图:超限拒收(42 号票参考图上限 4→9)。
	tooMany := `{"node_id":"x","kind":"video","prompt":"p","model":"vid-m","video_refs":[`
	for i := 0; i < 10; i++ {
		if i > 0 {
			tooMany += ","
		}
		tooMany += fmt.Sprintf(`{"url":"https://a/%d.png","kind":"image","role":"reference_image"}`, i)
	}
	tooMany += `]}`
	w = post(tooMany)
	if w.Code != http.StatusBadRequest {
		t.Errorf("ten reference images = %d, want 400", w.Code)
	}
	// 参考条目合计超限(42 号票):8 图 + 1 视频 + 1 音频 = 10 条,合计上限
	// 9 拒收;各角色自身都未超限。
	total := `{"node_id":"x","kind":"video","prompt":"p","model":"vid-m","video_refs":[`
	for i := 0; i < 8; i++ {
		if i > 0 {
			total += ","
		}
		total += fmt.Sprintf(`{"url":"https://a/%d.png","kind":"image","role":"reference_image"}`, i)
	}
	total += `,{"url":"https://a/clip.mp4","kind":"video","role":"reference_video"}` +
		`,{"url":"https://a/vox.m4a","kind":"audio","role":"reference_audio"}]}`
	w = post(total)
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "合计") {
		t.Errorf("ten reference entries = %d %s, want 400 total cap rejection", w.Code, w.Body.String())
	}
	// 首帧不占参考合计额度(42 号票):9 图 + 1 首帧合法落库。
	withFirst := `{"node_id":"x","kind":"video","prompt":"p","model":"vid-m","video_refs":[` +
		`{"url":"https://a/first.png","kind":"image","role":"first_frame"},`
	for i := 0; i < 9; i++ {
		if i > 0 {
			withFirst += ","
		}
		withFirst += fmt.Sprintf(`{"url":"https://a/%d.png","kind":"image","role":"reference_image"}`, i)
	}
	withFirst += `]}`
	w = post(withFirst)
	if w.Code != http.StatusCreated {
		t.Errorf("first frame + nine refs = %d, want created", w.Code)
	}
	// data: URI 进不了参考契约。
	w = post(`{"node_id":"x","kind":"video","prompt":"p","model":"vid-m","video_refs":[{"url":"data:image/png;base64,AAAA","kind":"image","role":"first_frame"}]}`)
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "内联") {
		t.Errorf("inline ref = %d %s, want 400 inline rejection", w.Code, w.Body.String())
	}
	// video_refs 与 image_url 同送:显式 400(两种形态混用是客户端 bug)。
	w = post(`{"node_id":"x","kind":"video","prompt":"p","model":"vid-m","image_url":"https://a/1.png","video_refs":[{"url":"https://a/2.png","kind":"image","role":"first_frame"}]}`)
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "不能同时") {
		t.Errorf("both ref forms = %d %s, want 400", w.Code, w.Body.String())
	}
	// ratio 超长。
	w = post(`{"node_id":"x","kind":"video","prompt":"p","model":"vid-m","ratio":"` + strings.Repeat("1", 33) + `"}`)
	if w.Code != http.StatusBadRequest {
		t.Errorf("long ratio = %d, want 400", w.Code)
	}
}

// TestHandlerCreateImageTaskBackground 覆盖 37 号票的透明背景入参:图片
// 任务收 background=transparent 落行并回显;其他枚举值 400(与网关 /v1
// 的校验同形);视频任务上该字段不读(视频透明显式 out of scope)。
func TestHandlerCreateImageTaskBackground(t *testing.T) {
	env := newHandlerEnv(&okGateway{url: "x"})

	// transparent 落行 + 回显。
	w := env.postTask(t, `{"node_id":"image-1-1","kind":"image","prompt":"p","model":"img-m","background":"transparent"}`)
	if w.Code != http.StatusCreated {
		t.Fatalf("transparent status = %d body %s, want 201", w.Code, w.Body.String())
	}
	var resp struct {
		Task struct {
			ID         string `json:"id"`
			Background string `json:"background"`
		} `json:"task"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("response not JSON: %v", err)
	}
	stored := env.tasks.tasks[resp.Task.ID]
	if stored.Background != "transparent" {
		t.Errorf("stored background = %q, want transparent", stored.Background)
	}
	if resp.Task.Background != "transparent" {
		t.Errorf("echo background = %q, want transparent", resp.Task.Background)
	}

	// 缺省不传:落空串。
	w = env.postTask(t, `{"node_id":"image-1-2","kind":"image","prompt":"p","model":"img-m"}`)
	if w.Code != http.StatusCreated {
		t.Fatalf("default status = %d, want 201", w.Code)
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("response not JSON: %v", err)
	}
	if env.tasks.tasks[resp.Task.ID].Background != "" {
		t.Errorf("default background = %q, want empty", env.tasks.tasks[resp.Task.ID].Background)
	}

	// 其他枚举值 400。
	w = env.postTask(t, `{"node_id":"x","kind":"image","prompt":"p","model":"img-m","background":"opaque"}`)
	if w.Code != http.StatusBadRequest {
		t.Errorf("opaque = %d %s, want 400", w.Code, w.Body.String())
	}

	// 视频任务不读 background:提交合法,字段落空。
	w = env.postTask(t, `{"node_id":"video-1-1","kind":"video","prompt":"p","model":"vid-m","background":"transparent"}`)
	if w.Code != http.StatusCreated {
		t.Fatalf("video with background status = %d body %s, want 201 (field ignored)", w.Code, w.Body.String())
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("response not JSON: %v", err)
	}
	if env.tasks.tasks[resp.Task.ID].Background != "" {
		t.Errorf("video background = %q, want empty (video transparency is out of scope)",
			env.tasks.tasks[resp.Task.ID].Background)
	}
}

// 任务收 scene_type=3d_panorama 落行并回显;该形态放行空 prompt(81 号
// 票:原生全景上游不吃提示词,参考图即身份);其他枚举值 400;普通生图
// (缺省不传)prompt 照旧必填、字段落空;视频任务上该字段不读(与
// background 的态度对称)。
func TestHandlerCreateImageTaskSceneType(t *testing.T) {
	env := newHandlerEnv(&okGateway{url: "x"})

	// 3d_panorama + 空 prompt + 参考图:落行 + 回显(prompt 豁免)。
	w := env.postTask(t, `{"node_id":"pano-1","kind":"image","prompt":"","model":"img-m","scene_type":"3d_panorama","image_urls":["https://img.example/scene.png"]}`)
	if w.Code != http.StatusCreated {
		t.Fatalf("panorama status = %d body %s, want 201", w.Code, w.Body.String())
	}
	var resp struct {
		Task struct {
			ID        string `json:"id"`
			Prompt    string `json:"prompt"`
			SceneType string `json:"scene_type"`
		} `json:"task"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("response not JSON: %v", err)
	}
	stored := env.tasks.tasks[resp.Task.ID]
	if stored.SceneType != "3d_panorama" {
		t.Errorf("stored scene_type = %q, want 3d_panorama", stored.SceneType)
	}
	if resp.Task.SceneType != "3d_panorama" {
		t.Errorf("echo scene_type = %q, want 3d_panorama", resp.Task.SceneType)
	}
	if stored.Prompt != "" {
		t.Errorf("stored prompt = %q, want empty(全景任务行 prompt 恒空)", stored.Prompt)
	}

	// 缺省不传:prompt 照旧必填(普通生图形态零变化),scene_type 落空。
	w = env.postTask(t, `{"node_id":"img-1","kind":"image","prompt":"","model":"img-m"}`)
	if w.Code != http.StatusBadRequest {
		t.Errorf("default empty prompt = %d %s, want 400 (prompt exemption is scene_type-scoped)", w.Code, w.Body.String())
	}
	w = env.postTask(t, `{"node_id":"img-2","kind":"image","prompt":"p","model":"img-m"}`)
	if w.Code != http.StatusCreated {
		t.Fatalf("default status = %d, want 201", w.Code)
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("response not JSON: %v", err)
	}
	if env.tasks.tasks[resp.Task.ID].SceneType != "" {
		t.Errorf("default scene_type = %q, want empty", env.tasks.tasks[resp.Task.ID].SceneType)
	}

	// 其他枚举值 400(含带空白变体,严格全等)。
	w = env.postTask(t, `{"node_id":"x","kind":"image","prompt":"p","model":"img-m","scene_type":"panorama"}`)
	if w.Code != http.StatusBadRequest {
		t.Errorf("unknown scene_type = %d %s, want 400", w.Code, w.Body.String())
	}
	w = env.postTask(t, `{"node_id":"x","kind":"image","prompt":"p","model":"img-m","scene_type":" 3d_panorama "}`)
	if w.Code != http.StatusBadRequest {
		t.Errorf("padded scene_type = %d %s, want 400", w.Code, w.Body.String())
	}

	// 视频任务不读 scene_type:提交合法,字段落空。
	w = env.postTask(t, `{"node_id":"video-1","kind":"video","prompt":"p","model":"vid-m","scene_type":"3d_panorama"}`)
	if w.Code != http.StatusCreated {
		t.Fatalf("video with scene_type status = %d body %s, want 201 (field ignored)", w.Code, w.Body.String())
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("response not JSON: %v", err)
	}
	if env.tasks.tasks[resp.Task.ID].SceneType != "" {
		t.Errorf("video scene_type = %q, want empty (panorama is image-only)",
			env.tasks.tasks[resp.Task.ID].SceneType)
	}
}

func TestHandlerCancelClosesActiveVideoTask(t *testing.T) {
	env := newHandlerEnv(&okGateway{url: "x"})
	w := env.postTask(t, `{"node_id":"video-1-1","kind":"video","prompt":"p","model":"vid-m","image_url":"https://img.example/a.png"}`)
	var created struct {
		Task struct {
			ID string `json:"id"`
		} `json:"task"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &created); err != nil {
		t.Fatalf("create not JSON: %v", err)
	}
	id := created.Task.ID

	// 任务在途(网关句柄已回填)时取消:行关闭 + 网关任务同步取消。
	running := env.tasks.tasks[id]
	running.Status = canvastask.StatusRunning
	running.RemoteTaskID = "vt_remote_1"
	env.tasks.tasks[id] = running

	r := env.do(t, http.MethodPost, "/canvases/7/tasks/"+id+"/cancel", "")
	if r.Code != http.StatusOK {
		t.Fatalf("cancel status = %d body %s, want 200", r.Code, r.Body.String())
	}
	if got := env.tasks.tasks[id]; got.Status != canvastask.StatusCanceled {
		t.Errorf("task after cancel = %+v, want canceled", got)
	}
	if len(env.gateway.cancels) != 1 || env.gateway.cancels[0] != "vt_remote_1" {
		t.Errorf("gateway cancels = %v, want exactly the remote handle canceled", env.gateway.cancels)
	}

	// 终态不可取消,但如实回放现况(与网关取消契约同形)。
	r = env.do(t, http.MethodPost, "/canvases/7/tasks/"+id+"/cancel", "")
	if r.Code != http.StatusOK || !strings.Contains(r.Body.String(), "canceled") {
		t.Errorf("terminal cancel = %d %s, want the stored row echoed", r.Code, r.Body.String())
	}
	if len(env.gateway.cancels) != 1 {
		t.Errorf("gateway cancels = %v, want the terminal task left alone", env.gateway.cancels)
	}

	// 未知任务 404;别的画布的任务同样 404。
	if r := env.do(t, http.MethodPost, "/canvases/7/tasks/ct_missing/cancel", ""); r.Code != http.StatusNotFound {
		t.Errorf("missing cancel = %d, want 404", r.Code)
	}
}

func TestHandlerCancelQueuedTaskSkipsGatewayCancel(t *testing.T) {
	env := newHandlerEnv(&okGateway{url: "x"})
	w := env.postTask(t, `{"node_id":"video-1-1","kind":"video","prompt":"p","model":"vid-m","image_url":"https://img.example/a.png"}`)
	var created struct {
		Task struct {
			ID string `json:"id"`
		} `json:"task"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &created); err != nil {
		t.Fatalf("create not JSON: %v", err)
	}
	// 还在排队、远端句柄为空:取消只关行,网关侧无账可平。
	r := env.do(t, http.MethodPost, "/canvases/7/tasks/"+created.Task.ID+"/cancel", "")
	if r.Code != http.StatusOK {
		t.Fatalf("queued cancel = %d body %s, want 200", r.Code, r.Body.String())
	}
	if got := env.tasks.tasks[created.Task.ID]; got.Status != canvastask.StatusCanceled {
		t.Errorf("task after cancel = %+v, want canceled", got)
	}
	if len(env.gateway.cancels) != 0 {
		t.Errorf("gateway cancels = %v, want none before the submit was accepted", env.gateway.cancels)
	}
}

func TestHandlerVideoModelsListsSecondAndVideoTokenTracks(t *testing.T) {
	env := newHandlerEnv(&okGateway{url: "x"})
	w := env.do(t, http.MethodGet, "/video-models", "")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	var resp struct {
		Models []string `json:"models"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("not JSON: %v", err)
	}
	// second 轨全部 + 带折算表的 token 轨(25 号票);聊天 token 价(chat-m)
	// 不进视频目录。
	if len(resp.Models) != 3 || resp.Models[0] != "sd-m" || resp.Models[1] != "vid-m" || resp.Models[2] != "zed-vid" {
		t.Errorf("models = %v, want [sd-m vid-m zed-vid]", resp.Models)
	}
}

// TestHandlerVideoSubmitAcceptsTokenTrackModel:25 号票后画布视频任务对
// token 轨计价的视频模型照常受理(网关双轨皆收,画布侧同款放宽)。
func TestHandlerVideoSubmitAcceptsTokenTrackModel(t *testing.T) {
	env := newHandlerEnv(&okGateway{url: "x"})
	w := env.postTask(t, `{"node_id":"video-9-1","kind":"video","prompt":"p","model":"sd-m","seconds":5,"size":"720p"}`)
	if w.Code != http.StatusCreated {
		t.Fatalf("submit = %d body %s, want 201 (token-track video model accepted)", w.Code, w.Body.String())
	}
}

func TestHandlerCancelRejectsImageTasks(t *testing.T) {
	env := newHandlerEnv(&okGateway{url: "x"})
	w := env.postTask(t, `{"node_id":"image-1-1","prompt":"p","model":"img-m"}`)
	var created struct {
		Task struct {
			ID string `json:"id"`
		} `json:"task"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &created); err != nil {
		t.Fatalf("create not JSON: %v", err)
	}

	// 同步生图没有可撤销的提交:取消语义只属于视频任务。
	r := env.do(t, http.MethodPost, "/canvases/7/tasks/"+created.Task.ID+"/cancel", "")
	if r.Code != http.StatusConflict || !strings.Contains(r.Body.String(), "task_not_cancelable") {
		t.Fatalf("image cancel = %d %s, want 409 task_not_cancelable", r.Code, r.Body.String())
	}
	if got := env.tasks.tasks[created.Task.ID]; got.Status != canvastask.StatusQueued {
		t.Errorf("task after cancel attempt = %+v, want the queued state to stand", got)
	}
	if len(env.gateway.cancels) != 0 {
		t.Errorf("gateway cancels = %v, want none for an image task", env.gateway.cancels)
	}
}

func TestHandlerVideoTaskResolvesAssetReference(t *testing.T) {
	env := newHandlerEnv(&okGateway{url: "https://img.example/ok.png"})

	// 内容寻址引用:任务行落的是素材行的厂商地址,网关才拉得到。
	w := env.postTask(t, `{"node_id":"n","prompt":"p","model":"vid-m","kind":"video","image_url":"/api/assets/5/content"}`)
	if w.Code != http.StatusCreated {
		t.Fatalf("status = %d body %s, want 201", w.Code, w.Body.String())
	}
	var resp struct {
		Task struct {
			ID string `json:"id"`
		} `json:"task"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("response not JSON: %v", err)
	}
	stored := env.tasks.tasks[resp.Task.ID]
	if stored.ImageRef != "https://img.example/ref.png" {
		t.Errorf("image_ref = %q, want the asset's vendor URL", stored.ImageRef)
	}

	// 厂商 http(s) 地址原样透传,行为不变。
	w = env.postTask(t, `{"node_id":"n","prompt":"p","model":"vid-m","kind":"video","image_url":"https://img.example/direct.png"}`)
	if w.Code != http.StatusCreated {
		t.Fatalf("direct URL status = %d, want 201", w.Code)
	}
}

// 47 号票「解引用即算」:素材行的成功解析 touch last_used_at,http(s) 直传
// (无素材行)与解析失败(404)不计。
func TestHandlerTaskReferenceTouchesAsset(t *testing.T) {
	env := newHandlerEnv(&okGateway{url: "https://img.example/ok.png"})

	// 单串参考图(12 号票旧形态)解引用 → touch 素材 5。
	if w := env.postTask(t, `{"node_id":"n","prompt":"p","model":"vid-m","kind":"video","image_url":"/api/assets/5/content"}`); w.Code != http.StatusCreated {
		t.Fatalf("image_url submit = %d body %s, want 201", w.Code, w.Body.String())
	}
	if got := env.assets.touched; len(got) != 1 || got[0] != 5 {
		t.Fatalf("touched = %v, want [5]", got)
	}

	// video_refs 多参考逐条 touch;http(s) 直传与 data URI 拒收不计。
	if w := env.postTask(t, `{"node_id":"n","prompt":"p","model":"vid-m","kind":"video","video_refs":[
		{"url":"/api/assets/5/content","kind":"image","role":"reference_image"},
		{"url":"https://img.example/direct.png","kind":"image","role":"first_frame"}]}`); w.Code != http.StatusCreated {
		t.Fatalf("video_refs submit = %d body %s, want 201", w.Code, w.Body.String())
	}
	if got := env.assets.touched; len(got) != 2 || got[1] != 5 {
		t.Fatalf("touched after video_refs = %v, want a second [5] (direct URL untouched)", got)
	}

	// 素材不存在:400/404 拒收,不 touch。
	if w := env.postTask(t, `{"node_id":"n","prompt":"p","model":"vid-m","kind":"video","image_url":"/api/assets/99/content"}`); w.Code != http.StatusNotFound {
		t.Fatalf("missing asset submit = %d, want 404", w.Code)
	}
	if got := len(env.assets.touched); got != 2 {
		t.Fatalf("touched after failed submit = %d entries, want unchanged", got)
	}

	// 角色与素材种类不符(47 号票「校验失败不 touch」):拒收不刷新最近使用。
	if w := env.postTask(t, `{"node_id":"n","prompt":"p","model":"vid-m","kind":"video","video_refs":[
		{"url":"/api/assets/5/content","kind":"video","role":"reference_video"}]}`); w.Code != http.StatusBadRequest {
		t.Fatalf("kind-mismatch submit = %d body %s, want 400", w.Code, w.Body.String())
	}
	if got := len(env.assets.touched); got != 2 {
		t.Fatalf("touched after kind-mismatch = %d entries, want unchanged", got)
	}
}

func TestHandlerVideoTaskReferenceValidations(t *testing.T) {
	env := newHandlerEnv(&okGateway{url: "https://img.example/ok.png"})

	cases := []struct {
		name string
		code int
		url  string
	}{
		{"素材已被删除", http.StatusNotFound, "/api/assets/99/content"},
		{"坏引用形状", http.StatusBadRequest, "/assets/5"},
		{"非数字素材 id", http.StatusBadRequest, "/api/assets/abc/content"},
		{"内联 data URI", http.StatusBadRequest, "data:image/png;base64,AAAA"},
		{"素材落的是 data URI", http.StatusBadRequest, "/api/assets/6/content"},
	}
	for _, tc := range cases {
		body := `{"node_id":"n","prompt":"p","model":"vid-m","kind":"video","image_url":"` + tc.url + `"}`
		w := env.postTask(t, body)
		if w.Code != tc.code {
			t.Errorf("%s: status = %d body %s, want %d", tc.name, w.Code, w.Body.String(), tc.code)
		}
	}
}

// ---- 18 号票:参考图解析顺序(自有公网地址优先、厂商原址回落)----

func TestHandlerVideoTaskReferencePrefersPublicAddress(t *testing.T) {
	env := newHandlerEnvWith(&okGateway{url: "https://img.example/ok.png"},
		&fakeAssets{}, "https://assets.example.org")

	w := env.postTask(t, `{"node_id":"n","prompt":"p","model":"vid-m","kind":"video","image_url":"/api/assets/5/content"}`)
	if w.Code != http.StatusCreated {
		t.Fatalf("status = %d body %s, want 201", w.Code, w.Body.String())
	}
	var resp struct {
		Task struct {
			ID string `json:"id"`
		} `json:"task"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("response not JSON: %v", err)
	}
	stored := env.tasks.tasks[resp.Task.ID]
	if stored.ImageRef != "https://assets.example.org/canvases/7/ct_ref/image.png" {
		t.Errorf("image_ref = %q, want the public storage address over the vendor URL", stored.ImageRef)
	}
}

// 上传素材(url 为空)在公网基址配置后可作参考图;未配置时按现有错误
// 形状拒绝 —— 上传素材没有厂商原址可回落。
func TestHandlerVideoTaskUploadedAssetAsReference(t *testing.T) {
	uploaded := map[int64]asset.Asset{
		9: {ID: 9, Kind: asset.KindImage, URL: "",
			ObjectKey: "uploads/20260911/2c1f1d3b-8e4c-4d2f-9a5b-1e7d9f0a6b82.png"},
	}

	env := newHandlerEnvWith(&okGateway{url: "https://img.example/ok.png"},
		&fakeAssets{override: uploaded}, "https://assets.example.org")
	w := env.postTask(t, `{"node_id":"n","prompt":"p","model":"vid-m","kind":"video","image_url":"/api/assets/9/content"}`)
	if w.Code != http.StatusCreated {
		t.Fatalf("status = %d body %s, want 201", w.Code, w.Body.String())
	}

	env = newHandlerEnvWith(&okGateway{url: "https://img.example/ok.png"},
		&fakeAssets{override: uploaded}, "")
	w = env.postTask(t, `{"node_id":"n","prompt":"p","model":"vid-m","kind":"video","image_url":"/api/assets/9/content"}`)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d body %s, want 400 without a public base", w.Code, w.Body.String())
	}
}

// ---- 21 号票:图生图任务(image_urls 参考图列表)----

func TestHandlerCreateImageTaskWithReferences(t *testing.T) {
	env := newHandlerEnvWith(&okGateway{url: "https://img.example/ok.png"},
		&fakeAssets{}, "https://assets.example.org")

	// 内容寻址引用解出公网地址、厂商地址原样透传,顺序保留。
	w := env.postTask(t, `{"node_id":"image-2-1","prompt":"把背景换成雪原","model":"img-m",
		"image_urls":["/api/assets/5/content","https://img.example/direct.png"]}`)
	if w.Code != http.StatusCreated {
		t.Fatalf("status = %d body %s, want 201", w.Code, w.Body.String())
	}
	var resp struct {
		Task struct {
			ID string `json:"id"`
		} `json:"task"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("response not JSON: %v", err)
	}
	stored := env.tasks.tasks[resp.Task.ID]
	if len(stored.ImageRefs) != 2 {
		t.Fatalf("image_refs = %v, want 2 resolved entries", stored.ImageRefs)
	}
	if stored.ImageRefs[0] != "https://assets.example.org/canvases/7/ct_ref/image.png" {
		t.Errorf("image_refs[0] = %q, want the asset's public address", stored.ImageRefs[0])
	}
	if stored.ImageRefs[1] != "https://img.example/direct.png" {
		t.Errorf("image_refs[1] = %q, want the direct URL untouched", stored.ImageRefs[1])
	}

	// 不带 image_urls 的提交落空列表 = 文生图,行为不变。
	w = env.postTask(t, `{"node_id":"image-2-2","prompt":"p","model":"img-m"}`)
	if w.Code != http.StatusCreated {
		t.Fatalf("plain submit status = %d, want 201", w.Code)
	}
	var plain struct {
		Task struct {
			ID string `json:"id"`
		} `json:"task"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &plain); err != nil {
		t.Fatalf("response not JSON: %v", err)
	}
	if refs := env.tasks.tasks[plain.Task.ID].ImageRefs; len(refs) != 0 {
		t.Errorf("plain task image_refs = %v, want empty", refs)
	}
}

func TestHandlerImageTaskReferenceValidations(t *testing.T) {
	env := newHandlerEnvWith(&okGateway{url: "https://img.example/ok.png"},
		&fakeAssets{}, "https://assets.example.org")

	cases := []struct {
		name string
		code int
		urls string
	}{
		{"素材已被删除", http.StatusNotFound, `["/api/assets/99/content"]`},
		{"坏引用形状", http.StatusBadRequest, `["/assets/5"]`},
		{"内联 data URI", http.StatusBadRequest, `["data:image/png;base64,AAAA"]`},
		{"列表混入坏条目整体拒绝", http.StatusBadRequest, `["https://img.example/ok.png","/assets/5"]`},
		{"超过九条", http.StatusBadRequest, `["https://a.example/1.png","https://a.example/2.png","https://a.example/3.png","https://a.example/4.png","https://a.example/5.png","https://a.example/6.png","https://a.example/7.png","https://a.example/8.png","https://a.example/9.png","https://a.example/10.png"]`},
	}
	for _, tc := range cases {
		body := `{"node_id":"n","prompt":"p","model":"img-m","image_urls":` + tc.urls + `}`
		w := env.postTask(t, body)
		if w.Code != tc.code {
			t.Errorf("%s: status = %d body %s, want %d", tc.name, w.Code, w.Body.String(), tc.code)
		}
	}

	// video 任务不读 image_urls(与 seconds/image_url 对图片任务的态度对称):
	// 带了也不报错、不落参考图;视频自己的参考图仍走 image_url。
	w := env.postTask(t, `{"node_id":"n","prompt":"p","model":"vid-m","kind":"video",
		"image_url":"/api/assets/5/content","image_urls":["/assets/5"]}`)
	if w.Code != http.StatusCreated {
		t.Fatalf("video with image_urls status = %d body %s, want 201 (field unread)", w.Code, w.Body.String())
	}
	var vresp struct {
		Task struct {
			ID string `json:"id"`
		} `json:"task"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &vresp); err != nil {
		t.Fatalf("response not JSON: %v", err)
	}
	vtask := env.tasks.tasks[vresp.Task.ID]
	if vtask.ImageRef != "https://assets.example.org/canvases/7/ct_ref/image.png" || len(vtask.ImageRefs) != 0 {
		t.Errorf("video task refs = (%q, %v), want image_url resolved and image_urls unread", vtask.ImageRef, vtask.ImageRefs)
	}
}

// 空列表 = 文生图;列表里的空串条目按坏引用拒绝,不落成注定失败的任务行。
func TestHandlerImageTaskEmptyReferenceList(t *testing.T) {
	env := newHandlerEnv(&okGateway{url: "https://img.example/ok.png"})

	w := env.postTask(t, `{"node_id":"n","prompt":"p","model":"img-m","image_urls":[]}`)
	if w.Code != http.StatusCreated {
		t.Fatalf("empty list status = %d, want 201", w.Code)
	}
	w = env.postTask(t, `{"node_id":"n","prompt":"p","model":"img-m","image_urls":["   "]}`)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("blank entry status = %d body %s, want 400", w.Code, w.Body.String())
	}
}

// 79 号票同曲换词提交:relyric 形状(audio_ref 非空 + 歌词非空)放行空
// prompt —— 风格 prompt 选填,词与参考曲已是身份描述;2000 上限恒适用;
// 非 relyric 形状(普通歌曲/纯翻唱参考)prompt 仍必填。行级语义由公开名
// 区分、网关侧兜底(canvas 不持渠道维度,78 号票「不按模型特判」纪律),
// 这里只按形状豁免。
func TestHandlerCreateMusicTaskRelyricPromptExempt(t *testing.T) {
	env := newHandlerEnv(&okGateway{url: "https://audio.example/ok.mp3"})

	// promptless + relyric 形状 = 201,行内落 audio_ref 与歌词、空 prompt。
	w := env.postTask(t, `{"node_id":"audio-relyric","kind":"music","model":"bgm-m","instrumental":false,"lyrics":"夜色慢慢降落","audio_ref":"https://vendor.example/original.mp3"}`)
	if w.Code != http.StatusCreated {
		t.Fatalf("promptless relyric status = %d body %s, want 201", w.Code, w.Body.String())
	}
	var resp struct {
		Task struct {
			ID string `json:"id"`
		} `json:"task"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("response not JSON: %v", err)
	}
	stored, ok := env.tasks.tasks[resp.Task.ID]
	if !ok {
		t.Fatalf("task %s not stored", resp.Task.ID)
	}
	if stored.Prompt != "" || stored.Lyrics != "夜色慢慢降落" ||
		stored.AudioRef != "https://vendor.example/original.mp3" || stored.Instrumental {
		t.Fatalf("stored = %+v, want empty prompt with relyric facts", stored)
	}

	// 2000 上限恒适用:超长 prompt 在 exempt 形状里照样 400。
	long := strings.Repeat("雾", 2001)
	if w := env.postTask(t, `{"node_id":"n","kind":"music","prompt":"`+long+`","model":"bgm-m","instrumental":false,"lyrics":"x","audio_ref":"https://vendor.example/original.mp3"}`); w.Code != http.StatusBadRequest {
		t.Errorf("overlong prompt status = %d body %s, want 400", w.Code, w.Body.String())
	}

	// 非 relyric 形状 prompt 仍必填:只有歌词(普通歌曲)、只有参考(翻唱
	// 表单 prompt 必填,实际不产生 promptless cover 行)都照旧 400。
	guards := []struct {
		name string
		body string
	}{
		{"只有歌词", `{"node_id":"n","kind":"music","model":"bgm-m","instrumental":false,"lyrics":"x"}`},
		{"只有参考", `{"node_id":"n","kind":"music","model":"bgm-m","instrumental":false,"audio_ref":"https://vendor.example/original.mp3"}`},
	}
	for _, tc := range guards {
		if w := env.postTask(t, tc.body); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "prompt") {
			t.Errorf("%s: status = %d body %s, want 400 missing-prompt", tc.name, w.Code, w.Body.String())
		}
	}
}

// 80 号票旋律保持强度提交:kind=music 收可选 cover_strength(闭域 [0,1])
// —— 越界 400 不落行;合法值随行落列并进任务 JSON(UI 回填同形,80 号票
// 定案 8 的配对扩展);缺省不传落 nil(走上游缺省)。relyric 形状上
// cover_strength 与空 prompt 的豁免互不干扰。
func TestHandlerCreateMusicTaskCoverStrength(t *testing.T) {
	env := newHandlerEnv(&okGateway{url: "https://audio.example/ok.mp3"})

	// 合法值落列并回显。
	w := env.postTask(t, `{"node_id":"audio-relyric","kind":"music","model":"bgm-m","instrumental":false,"lyrics":"夜色慢慢降落","audio_ref":"https://vendor.example/original.mp3","cover_strength":0.55}`)
	if w.Code != http.StatusCreated {
		t.Fatalf("submit status = %d body %s, want 201", w.Code, w.Body.String())
	}
	var resp struct {
		Task struct {
			ID            string   `json:"id"`
			CoverStrength *float64 `json:"cover_strength"`
		} `json:"task"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("response not JSON: %v", err)
	}
	stored, ok := env.tasks.tasks[resp.Task.ID]
	if !ok {
		t.Fatalf("task %s not stored", resp.Task.ID)
	}
	if stored.CoverStrength == nil || *stored.CoverStrength != 0.55 {
		t.Fatalf("stored cover_strength = %v, want 0.55 on the row", stored.CoverStrength)
	}
	if resp.Task.CoverStrength == nil || *resp.Task.CoverStrength != 0.55 {
		t.Fatalf("response cover_strength = %v, want 0.55 echoed for the UI 回填", resp.Task.CoverStrength)
	}

	// 越界(负数 / 大于 1)400 且不落行。
	guards := []struct {
		name  string
		value string
	}{
		{"负数", "-0.1"},
		{"大于 1", "1.1"},
	}
	for _, tc := range guards {
		body := `{"node_id":"n","kind":"music","model":"bgm-m","prompt":"p","cover_strength":` + tc.value + `}`
		if w := env.postTask(t, body); w.Code != http.StatusBadRequest {
			t.Errorf("%s: status = %d body %s, want 400", tc.name, w.Code, w.Body.String())
		}
	}
	if len(env.tasks.all()) != 1 {
		t.Errorf("tasks = %d, want only the valid row (rejected submits land nothing)", len(env.tasks.all()))
	}

	// 缺省不传落 nil(普通音乐/歌曲任务形状不变)。
	w = env.postTask(t, `{"node_id":"audio-bgm","kind":"music","prompt":"纯音乐","model":"bgm-m"}`)
	if w.Code != http.StatusCreated {
		t.Fatalf("plain status = %d body %s, want 201", w.Code, w.Body.String())
	}
	var plainResp struct {
		Task struct {
			ID            string   `json:"id"`
			CoverStrength *float64 `json:"cover_strength"`
		} `json:"task"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &plainResp); err != nil {
		t.Fatalf("response not JSON: %v", err)
	}
	if stored, ok := env.tasks.tasks[plainResp.Task.ID]; !ok || stored.CoverStrength != nil {
		t.Fatalf("plain stored = %+v ok=%v, want nil cover_strength", stored, ok)
	}
}

// ---- 88 号票:目录端点三重交集(渠道能力 ∩ 计价轨道 ∩ 模型能力)----

// ?capability=panorama 全景档:call 轨 ∩ panorama 能力;缺省档不混入全景。
func TestHandlerImageModelsPanoramaCapabilityParam(t *testing.T) {
	env := newHandlerEnv(&okGateway{url: "x"})
	w := env.do(t, http.MethodGet, "/image-models?capability=panorama", "")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d body %s, want 200", w.Code, w.Body.String())
	}
	var resp struct {
		Models []string `json:"models"`
		Prices map[string]struct {
			Unit string `json:"unit"`
		} `json:"prices"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("not JSON: %v", err)
	}
	if len(resp.Models) != 1 || resp.Models[0] != "pano-m" {
		t.Fatalf("models = %v, want [pano-m] only", resp.Models)
	}
	// prices 维持轨道投影:全景档的 prices 也不收窄(5 个 call 行)。
	if len(resp.Prices) != 5 {
		t.Fatalf("prices = %v, want the full call-track projection (5 rows)", resp.Prices)
	}
	if _, ok := resp.Prices["alpha-img"]; !ok {
		t.Errorf("prices missing alpha-img: projection must not be narrowed by capability param")
	}
}

// 未知 capability 值 400(参数只此一档:缺省 images、显式 panorama)。
func TestHandlerImageModelsRejectsUnknownCapability(t *testing.T) {
	env := newHandlerEnv(&okGateway{url: "x"})
	for _, q := range []string{"?capability=bogus", "?capability=images", "?capability=chat"} {
		w := env.do(t, http.MethodGet, "/image-models"+q, "")
		if w.Code != http.StatusBadRequest {
			t.Errorf("GET %s = %d body %s, want 400", q, w.Code, w.Body.String())
		}
	}
}

// 渠道交集:images 能力行若不被任何启用 + images 能力渠道映射,不进名单;
// prices 轨道投影不受渠道影响;停用渠道的映射不进名单。
func TestHandlerImageModelsChannelIntersection(t *testing.T) {
	// 换桩:只留一条仅 chat 能力的启用渠道(映射所有模型)+ 一条停用的
	// images 渠道。
	r := gin.New()
	canvastask.RegisterModelRoutes(r.Group("/image-models"),
		&canvastask.ModelHandlers{Prices: fakePrices{}, Channels: fakeChannels{chans: []channel.Channel{
			{
				Name: "chat-only", Type: channel.TypeOpenAI, Enabled: true,
				Capabilities: []channel.Capability{channel.CapChat},
				ModelMap: map[string]string{
					"alpha-img": "up", "zeta-img": "up", "pano-m": "up",
					"vid-m": "up", "zed-vid": "up", "sd-m": "up", "chat-m": "up",
				},
			},
			{
				Name: "off-img", Type: channel.TypeOpenAI, Enabled: false,
				Capabilities: []channel.Capability{channel.CapImages},
				ModelMap:     map[string]string{"alpha-img": "up", "zeta-img": "up"},
			},
		}}})
	req := httptest.NewRequest(http.MethodGet, "/image-models", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d body %s, want 200", w.Code, w.Body.String())
	}
	var resp struct {
		Models []string `json:"models"`
		Prices map[string]struct {
			Unit string `json:"unit"`
		} `json:"prices"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("not JSON: %v", err)
	}
	if len(resp.Models) != 0 {
		t.Fatalf("models = %v, want empty (no images-capable enabled channel)", resp.Models)
	}
	// prices 是轨道投影,渠道交集不收窄它(5 个 call 行仍在)。
	if len(resp.Prices) != 5 {
		t.Fatalf("prices = %v, want the full call-track projection (5 rows)", resp.Prices)
	}
}

// 视频目录的能力位:无 videos 声明的 second/token 行不进名单,prices 投影
// 保留全部视频轨行(second 两行 + 视频折算 token 一行)。
func TestHandlerVideoModelsCapabilityIntersection(t *testing.T) {
	env := newHandlerEnv(&okGateway{url: "x"})
	w := env.do(t, http.MethodGet, "/video-models", "")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d body %s, want 200", w.Code, w.Body.String())
	}
	var resp struct {
		Models []string `json:"models"`
		Prices map[string]struct {
			Unit string `json:"unit"`
		} `json:"prices"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("not JSON: %v", err)
	}
	if len(resp.Models) != 3 || resp.Models[0] != "sd-m" || resp.Models[1] != "vid-m" || resp.Models[2] != "zed-vid" {
		t.Fatalf("models = %v, want [sd-m vid-m zed-vid]", resp.Models)
	}
	if len(resp.Prices) != 3 {
		t.Fatalf("prices = %v, want full video-track projection (sd-m/vid-m/zed-vid)", resp.Prices)
	}
}
