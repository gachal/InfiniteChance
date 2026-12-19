package canvastask_test

// 提交服务面(98 号票 WP-B)的行为钉子:Submit / SubmitSheet / CancelTask /
// RetryTask 与模型目录抽成传输面无关函数后,断言 —— 复用 handler_test.go 与
// iptask_handler_test.go 的 fake 世界(fakeTasks/fakePrices/fakeAssets/
// fakeIPStore/fakeCharacters/okGateway/newHandlerEnv);错误一律可断言到
// *apierr.Error 且状态码/code/文案与 JWT 面逐字相同;目录的 JSON 序列化与
// 旧 gin.H 响应体逐字节相同。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/gachal/InfiniteChance/internal/apierr"
	"github.com/gachal/InfiniteChance/internal/canvastask"
	"github.com/gachal/InfiniteChance/internal/character"
	"github.com/gachal/InfiniteChance/internal/pricing"
)

// newSubmitEnv builds a Handlers for the service seam(无 gin):同一批 fake
// store,网关可空(nil = 网关未配置的装配态)。
func newSubmitEnv(gateway *okGateway) (*canvastask.Handlers, *fakeTasks) {
	tasks := newFakeTasks()
	var gw canvastask.Gateway
	if gateway != nil {
		gw = gateway
	}
	h := &canvastask.Handlers{
		Tasks: tasks, Canvases: fakeCanvases{}, Models: fakePrices{},
		Assets: &fakeAssets{}, Gateway: gw,
		IPs: fakeIPStore{},
		Characters: fakeCharacters{byID: map[int64]character.Character{
			11: {ID: 11, IPID: 3, Name: "林小满", Variants: []character.Variant{
				{ID: 21, CharacterID: 11, Name: "冬季制服", Note: "深蓝色大衣", Palette: "发色:#1A2E;肤色:#FFE0D0"},
			}},
			12: {ID: 12, IPID: 9, Name: "别的企划的角色", Variants: []character.Variant{
				{ID: 22, CharacterID: 12, Name: "默认"},
			}},
		}},
	}
	return h, tasks
}

// wantAPIErr asserts the transport-neutral error shape:服务函数的错误一律可
// 断言到 *apierr.Error,状态码/code/文案与 JWT 面的响应体逐字相同。
func wantAPIErr(t *testing.T, err error, status int, code, message string) {
	t.Helper()
	var e *apierr.Error
	if !errors.As(err, &e) {
		t.Fatalf("期望 *apierr.Error,得到 %T:%v", err, err)
	}
	if e.Status != status || e.Code != code || e.Message != message {
		t.Fatalf("错误形状不符:got (%d %s %q),want (%d %s %q)",
			e.Status, e.Code, e.Message, status, code, message)
	}
}

func boolPtr(b bool) *bool { return &b }

func TestSubmitAcceptsFreeScopeAndLandsPayer(t *testing.T) {
	h, tasks := newSubmitEnv(&okGateway{url: "https://img.example/ok.png"})
	ctx := context.Background()

	// 自由作用域(Agent 面,无画布无 IP):三者皆零值,合法提交。
	task, err := h.Submit(ctx, canvastask.TaskScope{}, 42,
		canvastask.SubmitInput{Kind: "image", Prompt: "一只在月光下奔跑的猫", Model: "img-m"})
	if err != nil {
		t.Fatalf("自由作用域提交被拒:%v", err)
	}
	if task.Status != canvastask.StatusQueued {
		t.Fatalf("status = %q, want queued", task.Status)
	}
	if task.CanvasID != 0 || task.NodeID != "" || task.IPID != 0 {
		t.Fatalf("自由作用域落了归属事实:canvas=%d node=%q ip=%d", task.CanvasID, task.NodeID, task.IPID)
	}
	if task.PayerKeyID != 42 {
		t.Fatalf("payer_key_id = %d, want 42", task.PayerKeyID)
	}
	if !strings.HasPrefix(task.ID, "ct_") {
		t.Fatalf("task id 形状不对:%q", task.ID)
	}
	if _, ok := tasks.tasks[task.ID]; !ok {
		t.Fatalf("任务行没有落库:%s", task.ID)
	}

	// 画布作用域:归属与节点绑定落行(worker 靠它们收尾与回显)。
	task, err = h.Submit(ctx, canvastask.TaskScope{CanvasID: 7, NodeID: "image-1-1"}, 0,
		canvastask.SubmitInput{Kind: "image", Prompt: "白天的猫", Model: "img-m"})
	if err != nil {
		t.Fatalf("画布作用域提交被拒:%v", err)
	}
	if task.CanvasID != 7 || task.NodeID != "image-1-1" || task.IPID != 0 || task.PayerKeyID != 0 {
		t.Fatalf("画布作用域落行不符:canvas=%d node=%q ip=%d payer=%d",
			task.CanvasID, task.NodeID, task.IPID, task.PayerKeyID)
	}
}

func TestSubmitResolvesImageRefsInService(t *testing.T) {
	assets := &fakeAssets{}
	tasks := newFakeTasks()
	h := &canvastask.Handlers{
		Tasks: tasks, Canvases: fakeCanvases{}, Models: fakePrices{},
		Assets: assets, Gateway: &okGateway{},
	}
	task, err := h.Submit(context.Background(), canvastask.TaskScope{}, 7,
		canvastask.SubmitInput{Kind: "image", Prompt: "同一只猫的另一种画风", Model: "img-m",
			ImageURLs: []string{"/api/assets/5/content"}})
	if err != nil {
		t.Fatalf("参考图提交被拒:%v", err)
	}
	if len(task.ImageRefs) != 1 || task.ImageRefs[0] != "https://img.example/ref.png" {
		t.Fatalf("参考图没有解引用:%v", task.ImageRefs)
	}
	if len(assets.touched) != 1 || assets.touched[0] != 5 {
		t.Fatalf("解引用没有 touch 素材:%v", assets.touched)
	}
}

func TestSubmitValidationErrors(t *testing.T) {
	h, _ := newSubmitEnv(&okGateway{})
	ctx := context.Background()
	secondsTooSmall := int64(0)
	instrumental := true

	cases := []struct {
		name   string
		scope  canvastask.TaskScope
		in     canvastask.SubmitInput
		status int
		code   string
		msg    string
	}{
		{"空 prompt", canvastask.TaskScope{CanvasID: 7, NodeID: "n"},
			canvastask.SubmitInput{Kind: "image", Prompt: " ", Model: "img-m"},
			http.StatusBadRequest, "invalid_request", "prompt 不能为空"},
		{"未知 kind", canvastask.TaskScope{CanvasID: 7, NodeID: "n"},
			canvastask.SubmitInput{Kind: "panorama", Prompt: "x", Model: "img-m"},
			http.StatusBadRequest, "invalid_request",
			"kind 只支持 image(文生图)、video(图生视频)、voice(音色创建)、tts(台词合成)、music(配乐)或 sfx(音效)"},
		{"模型未配价", canvastask.TaskScope{},
			canvastask.SubmitInput{Kind: "image", Prompt: "x", Model: "nope"},
			http.StatusBadRequest, "model_not_priced", "模型 nope 未配置计价,请先在管理端配置价格"},
		{"视频秒数越界", canvastask.TaskScope{CanvasID: 7, NodeID: "n"},
			canvastask.SubmitInput{Kind: "video", Prompt: "x", Model: "vid-m", Seconds: &secondsTooSmall},
			http.StatusBadRequest, "invalid_request",
			fmt.Sprintf("seconds 需在 1 到 %d 之间", pricing.MaxCallItems)},
		{"纯音乐带歌词", canvastask.TaskScope{},
			canvastask.SubmitInput{Kind: "music", Prompt: "轻快的电子乐", Model: "bgm-m",
				Instrumental: &instrumental, Lyrics: "副歌歌词"},
			http.StatusBadRequest, "invalid_request",
			"纯音乐(instrumental=true)不能携带歌词;请关闭人声开关或清空歌词"},
		{"tts 缺表单", canvastask.TaskScope{CanvasID: 7, NodeID: "n"},
			canvastask.SubmitInput{Kind: "tts"},
			http.StatusBadRequest, "invalid_request",
			"kind=tts 需要提供 tts 表单 {voice_ledger_id, text}"},
		{"音色定制未配价", canvastask.TaskScope{},
			canvastask.SubmitInput{Kind: "voice", Voice: &canvastask.VoiceInput{
				Mode: "design", Name: "小满", TargetModel: "img-m",
				VoicePrompt: "温柔的年轻女声,音色干净",
				PreviewText: "这是一段用于试听的台词文本,长度超过十五字"}},
			http.StatusBadRequest, "model_not_priced",
			"音色定制模型 voice-enrollment 未配置计价,请先在管理端配置价格"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := h.Submit(ctx, tc.scope, 0, tc.in)
			wantAPIErr(t, err, tc.status, tc.code, tc.msg)
		})
	}
}

func TestSubmitMusicAndSfxViaService(t *testing.T) {
	h, _ := newSubmitEnv(&okGateway{url: "https://audio.example/ok.mp3"})
	ctx := context.Background()

	song, err := h.Submit(ctx, canvastask.TaskScope{CanvasID: 7, NodeID: "audio-1"}, 3,
		canvastask.SubmitInput{Kind: "music", Prompt: "轻快的电子乐", Model: "bgm-m",
			Lyrics: "夜色中的城市", Instrumental: boolPtr(false)})
	if err != nil {
		t.Fatalf("歌曲提交被拒:%v", err)
	}
	if song.Lyrics != "夜色中的城市" || song.Instrumental {
		t.Fatalf("歌曲事实落行不符:lyrics=%q instrumental=%v", song.Lyrics, song.Instrumental)
	}
	if song.PayerKeyID != 3 {
		t.Fatalf("payer_key_id = %d, want 3", song.PayerKeyID)
	}

	seconds := int64(5)
	sfx, err := h.Submit(ctx, canvastask.TaskScope{}, 4,
		canvastask.SubmitInput{Kind: "sfx", Prompt: "雨声", Model: "vid-m", Seconds: &seconds})
	if err != nil {
		t.Fatalf("音效提交被拒:%v", err)
	}
	if sfx.Seconds != 5 || sfx.PayerKeyID != 4 {
		t.Fatalf("音效落行不符:seconds=%d payer=%d", sfx.Seconds, sfx.PayerKeyID)
	}
}

func TestSubmitWithoutGatewayAnswersUnavailable(t *testing.T) {
	h, tasks := newSubmitEnv(nil)
	_, err := h.Submit(context.Background(), canvastask.TaskScope{}, 42,
		canvastask.SubmitInput{Kind: "image", Prompt: "x", Model: "img-m"})
	wantAPIErr(t, err, http.StatusServiceUnavailable, "gateway_unconfigured",
		"画布服务未配置网关服务 key(CANVAS_SERVICE_KEY),暂时不能生成")
	if len(tasks.all()) != 0 {
		t.Fatalf("网关未配置时任务不应落库")
	}
}

func TestSubmitSheetSetsIPAndPayer(t *testing.T) {
	h, tasks := newSubmitEnv(&okGateway{url: "https://img.example/ok.png"})

	task, err := h.SubmitSheet(context.Background(), 3, 9, canvastask.SheetInput{
		CharacterID: 11, VariantID: 21, Model: "img-m",
	})
	if err != nil {
		t.Fatalf("设定图提交被拒:%v", err)
	}
	if task.IPID != 3 || task.CanvasID != 0 || task.NodeID != "" {
		t.Fatalf("设定图作用域落行不符:canvas=%d node=%q ip=%d", task.CanvasID, task.NodeID, task.IPID)
	}
	if task.PayerKeyID != 9 {
		t.Fatalf("payer_key_id = %d, want 9", task.PayerKeyID)
	}
	if task.Kind != canvastask.KindImage {
		t.Fatalf("kind = %q, want image", task.Kind)
	}
	// 拼装 prompt 落行可审计:类型模板 + 角色四件套 + 变体事实 + IP 风格段。
	for _, want := range []string{
		"角色设定图·三视图", "角色:林小满", "造型:冬季制服", "服装:深蓝色大衣",
		"配色:发色:#1A2E;肤色:#FFE0D0", "水彩淡彩",
	} {
		if !strings.Contains(task.Prompt, want) {
			t.Fatalf("prompt 缺片段 %q:%s", want, task.Prompt)
		}
	}
	if len(tasks.all()) != 1 {
		t.Fatalf("任务行没有落库")
	}
}

func TestSubmitSheetErrors(t *testing.T) {
	h, _ := newSubmitEnv(&okGateway{})
	ctx := context.Background()

	t.Run("IP 不存在", func(t *testing.T) {
		_, err := h.SubmitSheet(ctx, 99, 0, canvastask.SheetInput{CharacterID: 11, VariantID: 21, Model: "img-m"})
		wantAPIErr(t, err, http.StatusNotFound, "not_found", "IP 企划不存在")
	})
	t.Run("角色不属于本 IP", func(t *testing.T) {
		_, err := h.SubmitSheet(ctx, 3, 0, canvastask.SheetInput{CharacterID: 12, VariantID: 22, Model: "img-m"})
		wantAPIErr(t, err, http.StatusNotFound, "not_found", "角色不存在或不属于本 IP")
	})
	t.Run("变体不属于该角色", func(t *testing.T) {
		_, err := h.SubmitSheet(ctx, 3, 0, canvastask.SheetInput{CharacterID: 11, VariantID: 99, Model: "img-m"})
		wantAPIErr(t, err, http.StatusBadRequest, "invalid_request", "变体不属于该角色")
	})
	t.Run("模型未配价", func(t *testing.T) {
		_, err := h.SubmitSheet(ctx, 3, 0, canvastask.SheetInput{CharacterID: 11, VariantID: 21, Model: "nope"})
		wantAPIErr(t, err, http.StatusBadRequest, "model_not_priced", "模型 nope 未配置计价,请先在管理端配置价格")
	})
	t.Run("网关未配置", func(t *testing.T) {
		bare, _ := newSubmitEnv(nil)
		_, err := bare.SubmitSheet(ctx, 3, 0, canvastask.SheetInput{CharacterID: 11, VariantID: 21, Model: "img-m"})
		wantAPIErr(t, err, http.StatusServiceUnavailable, "gateway_unconfigured",
			"画布服务未配置网关服务 key(CANVAS_SERVICE_KEY),暂时不能生成")
	})
}

func TestCancelTaskClosesVideoAndCancelsRemote(t *testing.T) {
	h, tasks := newSubmitEnv(&okGateway{})
	gw := &okGateway{}
	seed := canvastask.Task{ID: "ct_v1", CanvasID: 7, Kind: canvastask.KindVideo,
		Status: canvastask.StatusRunning, RemoteTaskID: "vt_remote_1"}
	tasks.tasks[seed.ID] = seed

	task, err := h.CancelTask(context.Background(), gw, seed)
	if err != nil {
		t.Fatalf("取消被拒:%v", err)
	}
	if task.Status != canvastask.StatusCanceled {
		t.Fatalf("status = %q, want canceled", task.Status)
	}
	if len(gw.cancels) != 1 || gw.cancels[0] != "vt_remote_1" {
		t.Fatalf("网关取消调用不符:%v", gw.cancels)
	}
}

func TestCancelTaskTerminalReturnsAsIs(t *testing.T) {
	h, tasks := newSubmitEnv(&okGateway{})
	gw := &okGateway{}
	seed := canvastask.Task{ID: "ct_v2", CanvasID: 7, Kind: canvastask.KindVideo,
		Status: canvastask.StatusSucceeded, RemoteTaskID: "vt_done"}
	tasks.tasks[seed.ID] = seed

	task, err := h.CancelTask(context.Background(), gw, seed)
	if err != nil {
		t.Fatalf("终态任务取消不应报错:%v", err)
	}
	if task.Status != canvastask.StatusSucceeded {
		t.Fatalf("终态被改写:%q", task.Status)
	}
	if len(gw.cancels) != 0 {
		t.Fatalf("终态任务不应触网关取消:%v", gw.cancels)
	}
}

func TestCancelTaskRejectsNonVideo(t *testing.T) {
	h, tasks := newSubmitEnv(&okGateway{})
	seed := canvastask.Task{ID: "ct_i1", CanvasID: 7, Kind: canvastask.KindImage,
		Status: canvastask.StatusQueued}
	tasks.tasks[seed.ID] = seed

	_, err := h.CancelTask(context.Background(), &okGateway{}, seed)
	wantAPIErr(t, err, http.StatusConflict, "task_not_cancelable", "只有进行中的视频任务可以取消")
}

func TestCancelTaskRaceReplaysTerminalRow(t *testing.T) {
	// 行在载入与取消之间被 worker 收尾(ErrNotCancelable):如实回放终态,
	// 远端取消仍尽力而为。
	h, tasks := newSubmitEnv(&okGateway{})
	gw := &okGateway{}
	seed := canvastask.Task{ID: "ct_v3", CanvasID: 7, Kind: canvastask.KindVideo,
		Status: canvastask.StatusFailed, RemoteTaskID: "vt_lost"}
	tasks.tasks[seed.ID] = seed
	stale := seed
	stale.Status = canvastask.StatusRunning // 载入时刻的旧快照

	task, err := h.CancelTask(context.Background(), gw, stale)
	if err != nil {
		t.Fatalf("竞态回放不应报错:%v", err)
	}
	if task.Status != canvastask.StatusFailed {
		t.Fatalf("应回放存储里的终态,得到 %q", task.Status)
	}
	if len(gw.cancels) != 1 {
		t.Fatalf("远端取消仍应尽力而为:%v", gw.cancels)
	}
}

func TestCancelTaskMissingRowAnswersNotFound(t *testing.T) {
	h, _ := newSubmitEnv(&okGateway{})
	ghost := canvastask.Task{ID: "ct_none", CanvasID: 7, Kind: canvastask.KindVideo,
		Status: canvastask.StatusRunning}
	_, err := h.CancelTask(context.Background(), &okGateway{}, ghost)
	wantAPIErr(t, err, http.StatusNotFound, "not_found", "任务不存在")
}

func TestRetryTaskRequeuesFailed(t *testing.T) {
	h, tasks := newSubmitEnv(&okGateway{})
	seed := canvastask.Task{ID: "ct_f1", CanvasID: 7, Kind: canvastask.KindImage,
		Status: canvastask.StatusFailed, Error: "上游超时"}
	tasks.tasks[seed.ID] = seed

	task, err := h.RetryTask(context.Background(), "ct_f1", 7)
	if err != nil {
		t.Fatalf("重试被拒:%v", err)
	}
	if task.Status != canvastask.StatusQueued || task.Error != "" {
		t.Fatalf("重试后应回队列并清错误:%q/%q", task.Status, task.Error)
	}
}

func TestRetryTaskErrors(t *testing.T) {
	h, tasks := newSubmitEnv(&okGateway{})
	ctx := context.Background()
	seed := canvastask.Task{ID: "ct_q1", CanvasID: 7, Kind: canvastask.KindImage,
		Status: canvastask.StatusQueued}
	tasks.tasks[seed.ID] = seed

	t.Run("任务不存在", func(t *testing.T) {
		_, err := h.RetryTask(ctx, "ct_none", 7)
		wantAPIErr(t, err, http.StatusNotFound, "not_found", "任务不存在")
	})
	t.Run("未失败不可重试", func(t *testing.T) {
		_, err := h.RetryTask(ctx, "ct_q1", 7)
		wantAPIErr(t, err, http.StatusConflict, "task_not_retryable", "只有失败的任务可以重试")
	})
	t.Run("画布不匹配", func(t *testing.T) {
		// id 命名空间按画布收窄:别画布的重试按不可重试拒绝。
		_, err := h.RetryTask(ctx, "ct_q1", 8)
		wantAPIErr(t, err, http.StatusConflict, "task_not_retryable", "只有失败的任务可以重试")
	})
	t.Run("网关未配置", func(t *testing.T) {
		bare, _ := newSubmitEnv(nil)
		_, err := bare.RetryTask(ctx, "ct_q1", 7)
		wantAPIErr(t, err, http.StatusServiceUnavailable, "gateway_unconfigured",
			"画布服务未配置网关服务 key(CANVAS_SERVICE_KEY),暂时不能生成")
	})
}

// 调用方付费的任务(98 号票)只在凭据已登记时回队:界面的重试按钮手里
// 没有明文 key,放了也只会以「调用方 key 不可用」再失败一次 —— 当场拒绝
// 并说清去哪重试;Agent 面先登记再调,照旧回队。
func TestRetryTaskRefusesUnregisteredPaidTask(t *testing.T) {
	h, tasks := newSubmitEnv(&okGateway{})
	payers := canvastask.NewPayers()
	h.Payers = payers
	seed := canvastask.Task{ID: "ct_p1", CanvasID: 7, Kind: canvastask.KindVideo,
		Status: canvastask.StatusFailed, Error: "上游失败", PayerKeyID: 9}
	tasks.tasks[seed.ID] = seed

	_, err := h.RetryTask(context.Background(), "ct_p1", 7)
	wantAPIErr(t, err, http.StatusForbidden, "agent_paid_task",
		"这个任务由 Agent 面的调用方 key 付费,画布界面不能重试:让 agent 在 Agent 面重试,或在界面上重新生成")
	if got := tasks.tasks[seed.ID]; got.Status != canvastask.StatusFailed {
		t.Fatalf("被拒的任务不该回队:%q", got.Status)
	}

	payers.Bind("ct_p1", "sk-caller")
	task, err := h.RetryTask(context.Background(), "ct_p1", 7)
	if err != nil {
		t.Fatalf("已登记的付费任务应回队:%v", err)
	}
	if task.Status != canvastask.StatusQueued {
		t.Fatalf("重试后应回队列,得到 %q", task.Status)
	}
}

func TestCatalogsSerializeLikeWireResponses(t *testing.T) {
	env := newHandlerEnv(&okGateway{})
	mh := &canvastask.ModelHandlers{Prices: fakePrices{}, Channels: fakeChannels{}}
	ctx := context.Background()

	cases := []struct {
		name string
		path string
		call func() (canvastask.ModelCatalog, error)
	}{
		{"images 缺省档", "/image-models", func() (canvastask.ModelCatalog, error) {
			return mh.ImageCatalog(ctx, pricing.CapImages)
		}},
		{"panorama 档", "/image-models?capability=panorama", func() (canvastask.ModelCatalog, error) {
			return mh.ImageCatalog(ctx, pricing.CapPanorama)
		}},
		{"videos", "/video-models", func() (canvastask.ModelCatalog, error) {
			return mh.VideoCatalog(ctx)
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := env.do(t, http.MethodGet, tc.path, "")
			if w.Code != http.StatusOK {
				t.Fatalf("wire 响应 %d:%s", w.Code, w.Body.String())
			}
			catalog, err := tc.call()
			if err != nil {
				t.Fatalf("目录服务被拒:%v", err)
			}
			// 两字段恒非 nil(空目录 = 空切片/空映射),与旧 gin.H 同形。
			if catalog.Models == nil || catalog.Prices == nil {
				t.Fatalf("目录字段不得为 nil:models=%v prices=%v", catalog.Models, catalog.Prices)
			}
			b, err := json.Marshal(catalog)
			if err != nil {
				t.Fatalf("序列化失败:%v", err)
			}
			if string(b) != w.Body.String() {
				t.Fatalf("目录 JSON 与 wire 响应不一致:\nservice: %s\nwire:    %s", b, w.Body.String())
			}
		})
	}
}
