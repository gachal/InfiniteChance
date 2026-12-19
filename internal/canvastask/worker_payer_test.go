package canvastask_test

// 98 号票调用方付费与自由任务的 worker 全链测试(SQLite,永不 skip):
// agent 任务整段生命周期带调用方 key(Bearer 换人,默认绑定走 *Client 克隆)、
// 来源标记三态(画布 +via=agent / IP 设定图 +via=agent / 自由任务 agent=<keyID>)、
// 重启后登记丢失按可行动原因失败收尾(两种文案)、自由任务产物落 agent/ 前缀
// (IP 设定图照旧 ips/)、任务终态即释放登记表条目。界面任务的行为逐字节
// 不变由既有 worker 测试兜底,这里只在 auth 断言面加一道 UI 孪生对照。

import (
	"context"
	"errors"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gachal/InfiniteChance/internal/canvastask"
	"github.com/gachal/InfiniteChance/internal/objectstore"
)

// capturedCall 是网关侧观察到的一次调用:鉴权头与来源标记配对记录。
type capturedCall struct {
	Authorization string
	Source        string
}

// sourceCaptureServer 回 OpenAI 形状的生图应答,并把每次请求的
// Authorization 与 X-InfiniteChance-Source 记下来(并发安全)。
func sourceCaptureServer(t *testing.T) (*httptest.Server, func() []capturedCall) {
	t.Helper()
	var mu sync.Mutex
	var calls []capturedCall
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		calls = append(calls, capturedCall{
			Authorization: r.Header.Get("Authorization"),
			Source:        r.Header.Get("X-InfiniteChance-Source"),
		})
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"created":1,"data":[{"url":"https://vendor.example/x.png"}]}`))
	}))
	t.Cleanup(srv.Close)
	return srv, func() []capturedCall {
		mu.Lock()
		defer mu.Unlock()
		return append([]capturedCall(nil), calls...)
	}
}

// newSQLitePayerWorker 是付费链路测试的通用装配:快轮询、静默日志,可选
// 追加项由调用方给(WithPayers/WithPayerGateway/WithStorage 均在此之上)。
// store 收接口:个别用例要在真 store 外包一层装饰器。
func newSQLitePayerWorker(store canvastask.Store, gateway canvastask.Gateway, opts ...canvastask.WorkerOption) *canvastask.Worker {
	base := []canvastask.WorkerOption{
		canvastask.WithPollInterval(20 * time.Millisecond),
		canvastask.WithTaskTimeout(3 * time.Second),
		canvastask.WithMusicPollInterval(10 * time.Millisecond),
		canvastask.WithMusicTaskTimeout(2 * time.Second),
		canvastask.WithConcurrency(2),
		canvastask.WithLogger(log.New(&strings.Builder{}, "", 0)),
	}
	return canvastask.NewWorker(store, gateway, append(base, opts...)...)
}

// seedPayerImageTask 落一行付费维度任意的 queued 图片任务。
func seedPayerImageTask(t *testing.T, store *canvastask.SQLiteStore, canvasID, ipID, payer int64, node string) canvastask.Task {
	t.Helper()
	id, err := canvastask.NewID()
	if err != nil {
		t.Fatal(err)
	}
	task, err := store.Create(context.Background(), canvastask.Task{
		ID: id, CanvasID: canvasID, NodeID: node, IPID: ipID, PayerKeyID: payer,
		Kind: canvastask.KindImage, Prompt: "p", Model: "img-m",
	})
	if err != nil {
		t.Fatalf("seed payer image task: %v", err)
	}
	return task
}

// TestWorkerPayerTaskCallsGatewayAsCaller 覆盖调用方付费的凭据选择:agent
// 画布任务的上游调用带调用方 key(默认绑定 = 服务级 *Client 的 WithKey 克隆),
// 界面孪生任务照旧服务级 key;来源标记 agent 任务加 via=agent、界面任务
// 逐字节不变。
func TestWorkerPayerTaskCallsGatewayAsCaller(t *testing.T) {
	store, _, _ := newSQLiteVoiceWorld(t)
	srv, seen := sourceCaptureServer(t)
	service := canvastask.NewClient(srv.URL, "sk-service")

	payers := canvastask.NewPayers()
	agent := seedPayerImageTask(t, store, 12, 0, 7, "image-1")
	payers.Bind(agent.ID, "sk-caller")
	ui := seedPayerImageTask(t, store, 7, 0, 0, "image-ui")

	runSQLiteWorker(t, newSQLitePayerWorker(store, service, canvastask.WithPayers(payers)))

	if done := awaitSQLiteTask(t, store, agent.ID); done.Status != canvastask.StatusSucceeded {
		t.Fatalf("agent task = %s (%s), want succeeded", done.Status, done.Error)
	}
	if done := awaitSQLiteTask(t, store, ui.ID); done.Status != canvastask.StatusSucceeded {
		t.Fatalf("ui task = %s (%s), want succeeded", done.Status, done.Error)
	}

	calls := seen()
	if len(calls) != 2 {
		t.Fatalf("gateway calls = %d, want 2", len(calls))
	}
	bySource := map[string]capturedCall{}
	for _, c := range calls {
		bySource[c.Source] = c
	}
	agentCall, ok := bySource["canvas=12 task="+agent.ID+" node=image-1 via=agent"]
	if !ok {
		t.Fatalf("agent source mark missing: %v", sourcesOf(calls))
	}
	if agentCall.Authorization != "Bearer sk-caller" {
		t.Errorf("agent call authorization = %q, want Bearer sk-caller(调用方 key 付费)", agentCall.Authorization)
	}
	uiCall, ok := bySource["canvas=7 task="+ui.ID+" node=image-ui"]
	if !ok {
		t.Fatalf("ui source mark missing: %v", sourcesOf(calls))
	}
	if uiCall.Authorization != "Bearer sk-service" {
		t.Errorf("ui call authorization = %q, want Bearer sk-service(界面任务照旧)", uiCall.Authorization)
	}
}

func sourcesOf(calls []capturedCall) []string {
	out := make([]string, 0, len(calls))
	for _, c := range calls {
		out = append(out, c.Source)
	}
	return out
}

// TestWorkerAgentSourceMarksThreeForms 覆盖 98 号票来源标记三态的 agent 变体
// 与界面不变式:画布任务 +via=agent、IP 设定图 +via=agent、自由任务
// agent=<payerKeyID>(runner 里带 kind 的照带);界面任务形状不动。
func TestWorkerAgentSourceMarksThreeForms(t *testing.T) {
	store, _, _ := newSQLiteVoiceWorld(t)
	gw := &stubGateway{
		fn: func(_ context.Context, req canvastask.ImageRequest) (canvastask.ImageResult, error) {
			return canvastask.ImageResult{URL: "https://img.example/x.png"}, nil
		},
		sfxFn: func(_ context.Context, _ canvastask.SfxRequest) (canvastask.SfxResult, error) {
			return canvastask.SfxResult{AudioURL: "https://cos.example/sfx.wav"}, nil
		},
		musicSubmitFn: func(_ context.Context, _ canvastask.MusicRequest) (canvastask.MusicSubmitResult, error) {
			return canvastask.MusicSubmitResult{TaskID: "mt_marks"}, nil
		},
		musicPollFn: func(int) (canvastask.MusicPoll, error) {
			return canvastask.MusicPoll{Status: "succeeded", AudioURL: "https://cos.example/bgm.mp3"}, nil
		},
	}
	payers := canvastask.NewPayers()
	seed := func(canvasID, ipID, payer int64, node, kind string, f func(*canvastask.Task)) canvastask.Task {
		t.Helper()
		id, err := canvastask.NewID()
		if err != nil {
			t.Fatal(err)
		}
		task := canvastask.Task{ID: id, CanvasID: canvasID, NodeID: node, IPID: ipID,
			PayerKeyID: payer, Kind: kind, Prompt: "p", Model: "m"}
		if f != nil {
			f(&task)
		}
		out, err := store.Create(context.Background(), task)
		if err != nil {
			t.Fatalf("seed %s task: %v", kind, err)
		}
		if payer != 0 {
			payers.Bind(out.ID, "sk-caller")
		}
		return out
	}
	agentCanvas := seed(12, 0, 7, "image-1", canvastask.KindImage, nil)
	agentIP := seed(0, 9, 7, "", canvastask.KindImage, nil)
	uiCanvas := seed(7, 0, 0, "image-ui", canvastask.KindImage, nil)
	agentSfx := seed(12, 0, 7, "aud-1", canvastask.KindSfx, func(t *canvastask.Task) { t.Seconds = 3 })
	agentMusic := seed(0, 0, 7, "", canvastask.KindMusic, nil)

	// WithPayerGateway 注入测试替身:付费任务经它拿到带 key 的网关(这里
	// 两种凭据同一替身,断言面在来源标记)。
	runSQLiteWorker(t, newSQLitePayerWorker(store, gw,
		canvastask.WithPayers(payers),
		canvastask.WithPayerGateway(func(string) canvastask.Gateway { return gw }),
	))

	for _, task := range []canvastask.Task{agentCanvas, agentIP, uiCanvas, agentSfx, agentMusic} {
		if done := awaitSQLiteTask(t, store, task.ID); done.Status != canvastask.StatusSucceeded {
			t.Fatalf("task %s(%s) = %s (%s), want succeeded", task.ID, task.Kind, done.Status, done.Error)
		}
	}

	want := map[string]string{
		"agentCanvas": "canvas=12 task=" + agentCanvas.ID + " node=image-1 via=agent",
		"agentIP":     "ip=9 task=" + agentIP.ID + " gen=asset via=agent",
		"uiCanvas":    "canvas=7 task=" + uiCanvas.ID + " node=image-ui",
		"agentSfx":    "canvas=12 task=" + agentSfx.ID + " node=aud-1 kind=sfx via=agent",
		"agentMusic":  "agent=7 task=" + agentMusic.ID + " kind=music via=agent",
	}
	find := func(list []string, mark string) bool {
		for _, s := range list {
			if s == mark {
				return true
			}
		}
		return false
	}
	imageSources := make([]string, 0, 3)
	for _, req := range gw.seen() {
		imageSources = append(imageSources, req.Source)
	}
	for _, name := range []string{"agentCanvas", "agentIP", "uiCanvas"} {
		if !find(imageSources, want[name]) {
			t.Errorf("%s 生图来源 = %v, want %q", name, imageSources, want[name])
		}
	}
	sfxSources := make([]string, 0, 1)
	for _, req := range gw.sfxCalls {
		sfxSources = append(sfxSources, req.Source)
	}
	if !find(sfxSources, want["agentSfx"]) {
		t.Errorf("agentSfx 音效来源 = %v, want %q", sfxSources, want["agentSfx"])
	}
	musicSources := make([]string, 0, 1)
	for _, req := range gw.musicSubmits {
		musicSources = append(musicSources, req.Source)
	}
	if !find(musicSources, want["agentMusic"]) {
		t.Errorf("agentMusic 配乐来源 = %v, want %q", musicSources, want["agentMusic"])
	}
}

// TestWorkerFreeAgentTasksArchiveUnderAgentPrefix 覆盖五分归档的第三支:
// 自由任务(无画布无 IP)产物落 agent/{taskID}/;IP 设定图任务照旧 ips/;
// 音频自由任务(配乐)同落 agent/(archiveAudio 的第三分支)。
func TestWorkerFreeAgentTasksArchiveUnderAgentPrefix(t *testing.T) {
	store, _, _ := newSQLiteVoiceWorld(t)
	st, err := objectstore.NewFileSystem(t.TempDir())
	if err != nil {
		t.Fatalf("objectstore: %v", err)
	}
	media := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, ".mp3") {
			w.Header().Set("Content-Type", "audio/mpeg")
			_, _ = w.Write([]byte("mp3-bytes"))
			return
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write([]byte("png-bytes"))
	}))
	defer media.Close()

	gw := &stubGateway{
		fn: func(_ context.Context, _ canvastask.ImageRequest) (canvastask.ImageResult, error) {
			return canvastask.ImageResult{URL: media.URL + "/img.png"}, nil
		},
		musicSubmitFn: func(_ context.Context, _ canvastask.MusicRequest) (canvastask.MusicSubmitResult, error) {
			return canvastask.MusicSubmitResult{TaskID: "mt_agent_archive"}, nil
		},
		musicPollFn: func(int) (canvastask.MusicPoll, error) {
			return canvastask.MusicPoll{Status: "succeeded", AudioURL: media.URL + "/a.mp3"}, nil
		},
	}
	payers := canvastask.NewPayers()
	freeImage := seedPayerImageTask(t, store, 0, 0, 7, "")
	payers.Bind(freeImage.ID, "sk-caller")
	sheetImage := seedPayerImageTask(t, store, 0, 9, 7, "")
	payers.Bind(sheetImage.ID, "sk-caller")
	musicID, err := canvastask.NewID()
	if err != nil {
		t.Fatal(err)
	}
	music, err := store.Create(context.Background(), canvastask.Task{
		ID: musicID, PayerKeyID: 7, Kind: canvastask.KindMusic,
		Prompt: "bgm", Model: "bgm-m",
	})
	if err != nil {
		t.Fatalf("seed free music: %v", err)
	}
	payers.Bind(music.ID, "sk-caller")

	runSQLiteWorker(t, newSQLitePayerWorker(store, gw,
		canvastask.WithPayers(payers),
		canvastask.WithPayerGateway(func(string) canvastask.Gateway { return gw }),
		canvastask.WithStorage(st),
	))

	for _, task := range []canvastask.Task{freeImage, sheetImage, music} {
		if done := awaitSQLiteTask(t, store, task.ID); done.Status != canvastask.StatusSucceeded {
			t.Fatalf("task %s = %s (%s), want succeeded", task.ID, done.Status, done.Error)
		}
	}

	for _, tc := range []struct {
		taskID string
		want   string
	}{
		{freeImage.ID, "agent/" + freeImage.ID + "/image.png"},
		{sheetImage.ID, "ips/9/" + sheetImage.ID + "/image.png"},
		{music.ID, "agent/" + music.ID + "/audio.mp3"},
	} {
		done, err := store.Get(context.Background(), tc.taskID)
		if err != nil || done.AssetID == 0 {
			t.Fatalf("task %s = %+v err %v, want succeeded with asset", tc.taskID, done, err)
		}
		got, err := store.Assets.Get(context.Background(), done.AssetID)
		if err != nil {
			t.Fatalf("asset get(%s): %v", tc.taskID, err)
		}
		if got.ObjectKey != tc.want {
			t.Errorf("object key = %q, want %q", got.ObjectKey, tc.want)
		}
		if _, err := os.ReadFile(filepath.Join(st.Root, filepath.FromSlash(tc.want))); err != nil {
			t.Errorf("stored object %s: %v", tc.want, err)
		}
	}
}

// TestWorkerPayerTaskFailsWhenBindingMissing 覆盖重启后登记丢失的收尾:
// PayerKeyID≠0 而登记表无凭据(空登记表 = 服务重启后的世界)时任务按失败
// 收尾,原因按有无远端句柄取两种既定文案之一(可行动、绝不含 key);
// 网关一次都不该被调 —— 没有凭据的调用注定记错账。
func TestWorkerPayerTaskFailsWhenBindingMissing(t *testing.T) {
	store, _, _ := newSQLiteVoiceWorld(t)
	gw := &stubGateway{
		fn: func(_ context.Context, _ canvastask.ImageRequest) (canvastask.ImageResult, error) {
			return canvastask.ImageResult{URL: "https://img.example/should-not-happen.png"}, nil
		},
	}

	// 带远端句柄的变体先就位句柄(Claim → AttachRemote → RequeueRunning,
	// worker_music_sqlite_test.go 同范式);无远端句柄的变体后落行 ——
	// Claim 是 FIFO,顺序反了认领的会是图片任务。
	videoID, err := canvastask.NewID()
	if err != nil {
		t.Fatal(err)
	}
	video, err := store.Create(context.Background(), canvastask.Task{
		ID: videoID, CanvasID: 0, Kind: canvastask.KindVideo, Prompt: "p", Model: "vid-m",
		PayerKeyID: 7, Status: canvastask.StatusQueued,
	})
	if err != nil {
		t.Fatalf("seed video: %v", err)
	}
	if _, err := store.Claim(context.Background()); err != nil {
		t.Fatalf("claim: %v", err)
	}
	if _, ok, err := store.AttachRemote(context.Background(), video.ID, "vt_orphan"); err != nil || !ok {
		t.Fatalf("attach remote = ok %v err %v, want attached", ok, err)
	}
	if n, err := store.RequeueRunning(context.Background()); err != nil || n != 1 {
		t.Fatalf("requeue = %d err %v, want the task back in queue", n, err)
	}

	// 无远端句柄的变体。
	plain := seedPayerImageTask(t, store, 0, 0, 7, "")

	// 空登记表(重启后):没有任何 Bind,也没有 WithPayerGateway —— 与
	// 生产装配只装 Payers、重启后内存为空的世界同形。
	runSQLiteWorker(t, newSQLitePayerWorker(store, gw, canvastask.WithPayers(canvastask.NewPayers())))

	plainDone := awaitSQLiteTask(t, store, plain.ID)
	if plainDone.Status != canvastask.StatusFailed {
		t.Fatalf("plain task = %s (%s), want failed", plainDone.Status, plainDone.Error)
	}
	if want := "Agent 面调用方 key 不可用(服务重启后内存登记丢失),任务中断,请重试"; plainDone.Error != want {
		t.Errorf("plain reason = %q, want %q", plainDone.Error, want)
	}

	videoDone := awaitSQLiteTask(t, store, video.ID)
	if videoDone.Status != canvastask.StatusFailed {
		t.Fatalf("video task = %s (%s), want failed", videoDone.Status, videoDone.Error)
	}
	if want := "Agent 面调用方 key 不可用(服务重启后内存登记丢失),任务中断;网关任务 vt_orphan 的预扣可由调用方用同一把 key 查询或取消以结算,然后重试"; videoDone.Error != want {
		t.Errorf("video reason = %q, want %q", videoDone.Error, want)
	}

	// 网关一次都不该被调:提交、轮询、取消全静默。
	if reqs := gw.seen(); len(reqs) != 0 {
		t.Errorf("generations calls = %d, want 0", len(reqs))
	}
	if cancels := gw.seenVideoCancels(); len(cancels) != 0 {
		t.Errorf("video cancels = %v, want 0(凭据缺失,取消也记错账)", cancels)
	}
	if subs := gw.seenVideoSubmits(); len(subs) != 0 {
		t.Errorf("video submits = %d, want 0", len(subs))
	}
}

// TestWorkerReleasesPayerBindingAtTerminalState 覆盖登记表的释放纪律:任务
// 离开 runner(成功或失败,任意终态)后登记条目必须消失 —— 明文 key 不在
// 内存里多活一拍(payerTTL 只是兜底,不是常态)。
func TestWorkerReleasesPayerBindingAtTerminalState(t *testing.T) {
	store, _, _ := newSQLiteVoiceWorld(t)
	var calls atomic.Int32
	gw := &stubGateway{fn: func(_ context.Context, _ canvastask.ImageRequest) (canvastask.ImageResult, error) {
		if calls.Add(1) == 1 {
			return canvastask.ImageResult{URL: "https://img.example/ok.png"}, nil
		}
		return canvastask.ImageResult{}, errors.New("vendor exploded")
	}}
	payers := canvastask.NewPayers()
	okTask := seedPayerImageTask(t, store, 12, 0, 7, "image-1")
	payers.Bind(okTask.ID, "sk-caller")
	badTask := seedPayerImageTask(t, store, 12, 0, 7, "image-2")
	payers.Bind(badTask.ID, "sk-caller")

	runSQLiteWorker(t, newSQLitePayerWorker(store, gw,
		canvastask.WithPayers(payers),
		canvastask.WithPayerGateway(func(string) canvastask.Gateway { return gw }),
	))

	if done := awaitSQLiteTask(t, store, okTask.ID); done.Status != canvastask.StatusSucceeded {
		t.Fatalf("ok task = %s (%s), want succeeded", done.Status, done.Error)
	}
	if done := awaitSQLiteTask(t, store, badTask.ID); done.Status != canvastask.StatusFailed {
		t.Fatalf("bad task = %s (%s), want failed", done.Status, done.Error)
	}

	// 终态之后登记必须清空(轮询等一拍:释放紧跟 runOne 返回)。
	deadline := time.Now().Add(2 * time.Second)
	for payers.Len() != 0 {
		if time.Now().After(deadline) {
			t.Fatalf("payers.Len() = %d, want 0 after both tasks reached terminal states", payers.Len())
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// retryRacingStore 在「失败刚落行」的那一刻模拟 agent 的原地重试:行一变成
// failed,调用方立刻重新登记(新一代)。
type retryRacingStore struct {
	canvastask.Store
	payers *canvastask.Payers
	key    string
}

func (s *retryRacingStore) FinalizeFailure(ctx context.Context, id, reason string) (canvastask.Task, bool, error) {
	task, won, err := s.Store.FinalizeFailure(ctx, id, reason)
	s.payers.Bind(id, s.key)
	return task, won, err
}

// TestWorkerLateReleaseKeepsRetriedBinding 钉住释放与重试的先后:行先于旧
// 协程的释放变成 failed,其间被重新登记的凭据(哪怕还是同一把 key)不能被
// 旧协程按 taskID 裸删 —— 否则重试的任务认领时拿不到凭据,再失败一轮。
func TestWorkerLateReleaseKeepsRetriedBinding(t *testing.T) {
	store, _, _ := newSQLiteVoiceWorld(t)
	gw := &stubGateway{fn: func(context.Context, canvastask.ImageRequest) (canvastask.ImageResult, error) {
		return canvastask.ImageResult{}, errors.New("vendor exploded")
	}}
	payers := canvastask.NewPayers()
	task := seedPayerImageTask(t, store, 12, 0, 7, "image-1")
	payers.Bind(task.ID, "sk-caller")

	runSQLiteWorker(t, newSQLitePayerWorker(&retryRacingStore{Store: store, payers: payers, key: "sk-caller"},
		gw,
		canvastask.WithPayers(payers),
		canvastask.WithPayerGateway(func(string) canvastask.Gateway { return gw }),
	))

	if done := awaitSQLiteTask(t, store, task.ID); done.Status != canvastask.StatusFailed {
		t.Fatalf("task = %s (%s), want failed", done.Status, done.Error)
	}
	// 旧协程的释放紧跟 runOne 返回:等它落定,新一代登记必须还在。
	time.Sleep(100 * time.Millisecond)
	if key, ok := payers.Resolve(task.ID); !ok || key != "sk-caller" {
		t.Fatalf("重试重新登记的凭据被旧协程的释放删掉了:ok=%v key=%q", ok, key)
	}
}
