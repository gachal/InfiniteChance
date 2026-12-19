package agentapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/gachal/InfiniteChance/internal/apierr"
	"github.com/gachal/InfiniteChance/internal/apikey"
	"github.com/gachal/InfiniteChance/internal/canvas"
	"github.com/gachal/InfiniteChance/internal/canvastask"
	"github.com/gachal/InfiniteChance/internal/character"
	"github.com/gachal/InfiniteChance/internal/pricing"
	"github.com/gachal/InfiniteChance/internal/voice"
)

func idOf(v int64) *int64        { return &v }
func intOf(v int) *int           { return &v }
func boolOf(v bool) *bool        { return &v }
func floatOf(v float64) *float64 { return &v }

// oneNodeGraph 是一张带单个图片节点的图(既有节点与连线各一)。
const oneNodeGraph = `{"nodes":[{"id":"n1","type":"image","position":{"x":100,"y":200},` +
	`"data":{"url":"","note":"","prompt":"old","model":"m"}}],"edges":[{"id":"e1","source":"n1","target":"n1"}]}`

func landedNodes(t *testing.T, s canvas.Store, id int64) []landedNode {
	t.Helper()
	shape := loadShape(t, s, id)
	nodes := make([]landedNode, 0, len(shape.Nodes))
	for _, raw := range shape.Nodes {
		var n landedNode
		if err := json.Unmarshal(raw, &n); err != nil {
			t.Fatalf("node %s: %v", raw, err)
		}
		nodes = append(nodes, n)
	}
	return nodes
}

func storeStatus(t *testing.T, env *testEnv, id string) canvastask.Task {
	t.Helper()
	task, err := env.tasks.Get(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return task
}

// 不落画布的生成 = 自由任务:三者皆零值,任务行记调用方为付费方,明文 key
// 登记进登记表(worker 取用);提交本身不碰网关。
func TestGenerateImageFreeTaskBindsCallerKey(t *testing.T) {
	env := newTestEnv(t)
	seedCatalogs(t, env)
	ctx := context.Background()

	v, err := env.svc.GenerateImage(ctx, env.caller, ImageInput{Prompt: "  一只猫  ", Model: "img-model"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(v.ID, "ct_") || v.Kind != "image" || v.Status != canvastask.StatusQueued {
		t.Fatalf("view = %+v", v)
	}
	if v.CanvasID != 0 || v.NodeID != "" || v.IPID != 0 || v.Asset != nil || v.Prompt != "一只猫" {
		t.Fatalf("自由任务的作用域应全零、无产物: %+v", v)
	}
	row := storeStatus(t, env, v.ID)
	if row.PayerKeyID != env.caller.Key.ID {
		t.Fatalf("payer_key_id = %d, want %d", row.PayerKeyID, env.caller.Key.ID)
	}
	if key, ok := env.payers.Resolve(v.ID); !ok || key != env.caller.Secret {
		t.Fatalf("登记表应能取回调用方明文 key(ok=%v)", ok)
	}
	if raw := mustJSON(t, v); strings.Contains(raw, env.caller.Secret) {
		t.Fatal("任务视图不得携带明文 key")
	}
	if hits := env.gw.recorded(); len(hits) != 0 {
		t.Fatalf("提交不应触碰网关:%+v", hits)
	}
}

// 落画布:任务行的 node_id 就是新节点的 id;新节点落在图最右一列再往右、
// 按节点数向下级联;既有节点与连线一个字节不动;显式坐标照用。
func TestGenerateLandsNodeOnCanvas(t *testing.T) {
	env := newTestEnv(t)
	seedCatalogs(t, env)
	ctx := context.Background()
	before := mustCanvas(t, env.canvases, oneNodeGraph)

	v, err := env.svc.GenerateImage(ctx, env.caller, ImageInput{Prompt: "a cat", Model: "img-model", Common: Common{CanvasID: idOf(before.ID)}})
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^image-\d+-[0-9a-f]{8}$`).MatchString(v.NodeID) || v.CanvasID != before.ID {
		t.Fatalf("落画布任务的节点绑定 = %q(canvas %d)", v.NodeID, v.CanvasID)
	}
	if storeStatus(t, env, v.ID).NodeID != v.NodeID {
		t.Fatal("任务行的 node_id 应与视图一致")
	}
	after, err := env.canvases.Get(ctx, before.ID)
	if err != nil {
		t.Fatal(err)
	}
	if after.Version != before.Version+1 {
		t.Fatalf("追加一个节点应恰抬一次版本:%d → %d", before.Version, after.Version)
	}
	nodes := landedNodes(t, env.canvases, before.ID)
	if len(nodes) != 2 {
		t.Fatalf("节点数 = %d, want 2", len(nodes))
	}
	if old := nodes[0]; old.ID != "n1" || old.Data["prompt"] != "old" || old.Position.X != 100 || old.Position.Y != 200 {
		t.Fatalf("既有节点被改写:%+v", old)
	}
	fresh := nodes[1]
	if fresh.ID != v.NodeID || fresh.Type != "image" {
		t.Fatalf("新节点 = %+v", fresh)
	}
	if fresh.Position.X != 420 || fresh.Position.Y != 120 {
		t.Fatalf("缺省落点 = %+v, want {420 120}(最右 100 + 320,第 2 个节点下移 120)", fresh.Position)
	}
	if raw, _ := json.Marshal(fresh.Data); string(raw) != `{"model":"img-model","note":"","prompt":"a cat","url":""}` {
		t.Fatalf("节点 data 应与前端 resultNodeData 同形:%s", raw)
	}
	if shape := loadShape(t, env.canvases, before.ID); len(shape.Edges) != 1 {
		t.Fatalf("连线被动了:%+v", shape.Edges)
	}

	v2, err := env.svc.GenerateImage(ctx, env.caller, ImageInput{Prompt: "a dog", Model: "img-model", Common: Common{CanvasID: idOf(before.ID), Position: &Position{X: -50.5, Y: 900}}})
	if err != nil {
		t.Fatal(err)
	}
	last := landedNodes(t, env.canvases, before.ID)[2]
	if last.ID != v2.NodeID || last.Position.X != -50.5 || last.Position.Y != 900 {
		t.Fatalf("显式坐标未被采用:%+v", last)
	}
}

// 绑定已有节点不动图;节点不在图里 / 画布不存在 / node_id 脱离 canvas_id
// 都在落任务行之前拒。
func TestGenerateBindExistingNodeAndRejectUnknown(t *testing.T) {
	env := newTestEnv(t)
	seedCatalogs(t, env)
	ctx := context.Background()
	cv := mustCanvas(t, env.canvases, oneNodeGraph)

	v, err := env.svc.GenerateImage(ctx, env.caller, ImageInput{Prompt: "a cat", Model: "img-model", Common: Common{CanvasID: idOf(cv.ID), NodeID: "n1"}})
	if err != nil {
		t.Fatal(err)
	}
	same, _ := env.canvases.Get(ctx, cv.ID)
	if v.NodeID != "n1" || same.Version != cv.Version {
		t.Fatalf("绑定已有节点不应改图:node=%q version %d → %d", v.NodeID, cv.Version, same.Version)
	}

	_, err = env.svc.GenerateImage(ctx, env.caller, ImageInput{Prompt: "a cat", Model: "img-model", Common: Common{CanvasID: idOf(cv.ID), NodeID: "nope"}})
	wantErr(t, err, http.StatusNotFound, "not_found")
	_, err = env.svc.GenerateImage(ctx, env.caller, ImageInput{Prompt: "a cat", Model: "img-model", Common: Common{NodeID: "n1"}})
	wantErr(t, err, http.StatusBadRequest, "invalid_request")
	_, err = env.svc.GenerateImage(ctx, env.caller, ImageInput{Prompt: "a cat", Model: "img-model", Common: Common{CanvasID: idOf(9999)}})
	wantErr(t, err, http.StatusNotFound, "not_found")

	list, err := env.tasks.ListByPayer(ctx, env.caller.Key.ID, "", 10)
	if err != nil || len(list) != 1 {
		t.Fatalf("被拒的请求不应落任务行:list = %d %v", len(list), err)
	}
}

// 非法请求(未配价 / 空 prompt)不抬画布版本号、不留任务行、不登记 key ——
// 开着的编辑器不会因为一次 agent 的手滑被逼进冲突横幅。
func TestInvalidSubmitLeavesCanvasUntouched(t *testing.T) {
	env := newTestEnv(t)
	seedCatalogs(t, env)
	ctx := context.Background()
	cv := mustCanvas(t, env.canvases, oneNodeGraph)

	_, err := env.svc.GenerateImage(ctx, env.caller, ImageInput{Prompt: "a cat", Model: "not-priced", Common: Common{CanvasID: idOf(cv.ID)}})
	wantErr(t, err, http.StatusBadRequest, "model_not_priced")
	_, err = env.svc.GenerateImage(ctx, env.caller, ImageInput{Prompt: "   ", Model: "img-model", Common: Common{CanvasID: idOf(cv.ID)}})
	wantErr(t, err, http.StatusBadRequest, "invalid_request")

	after, _ := env.canvases.Get(ctx, cv.ID)
	if after.Version != cv.Version || len(landedNodes(t, env.canvases, cv.ID)) != 1 {
		t.Fatalf("被拒的请求改动了画布:version %d → %d", cv.Version, after.Version)
	}
	if env.payers.Len() != 0 {
		t.Fatal("被拒的请求不应登记 key")
	}
}

// failingSaveStore 让每一次保存都失败,用来触发落画布失败后的补偿。
type failingSaveStore struct{ canvas.Store }

func (f *failingSaveStore) SaveGraph(context.Context, int64, []byte, int64) (canvas.Canvas, error) {
	return canvas.Canvas{}, errors.New("disk on fire")
}

// 落画布失败:任务不留在队列里(关成 canceled)、调用方 key 当场释放。
func TestLandingFailureAbandonsTask(t *testing.T) {
	env := newTestEnv(t)
	seedCatalogs(t, env)
	ctx := context.Background()
	cv := mustCanvas(t, env.canvases, oneNodeGraph)
	env.svc.deps.Canvases = &failingSaveStore{env.canvases}

	_, err := env.svc.GenerateImage(ctx, env.caller, ImageInput{Prompt: "a cat", Model: "img-model", Common: Common{CanvasID: idOf(cv.ID)}})
	wantErr(t, err, http.StatusInternalServerError, "internal_error")

	list, err := env.tasks.ListByPayer(ctx, env.caller.Key.ID, "", 10)
	if err != nil || len(list) != 1 {
		t.Fatalf("应恰有一行任务(被撤销的那行):%d %v", len(list), err)
	}
	if list[0].Status != canvastask.StatusCanceled {
		t.Fatalf("落画布失败的任务应关成 canceled,得到 %q", list[0].Status)
	}
	if env.payers.Len() != 0 {
		t.Fatal("撤销后调用方 key 应释放")
	}
}

func TestGetTaskWaitsForTerminalAndChecksOwnership(t *testing.T) {
	env := newTestEnv(t)
	seedCatalogs(t, env)
	ctx := context.Background()
	v, err := env.svc.GenerateImage(ctx, env.caller, ImageInput{Prompt: "a cat", Model: "img-model"})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := env.svc.GetTask(ctx, env.caller, v.ID, 0); err != nil || got.Status != canvastask.StatusQueued {
		t.Fatalf("GetTask(0) = %+v %v, want queued", got, err)
	}

	// 等待:30ms 后别人把任务关掉,等待应在终态上醒来。
	go func() {
		time.Sleep(30 * time.Millisecond)
		_, _ = env.tasks.Cancel(context.Background(), v.ID, 0)
	}()
	got, err := env.svc.GetTask(ctx, env.caller, v.ID, 2*time.Second)
	if err != nil || got.Status != canvastask.StatusCanceled {
		t.Fatalf("GetTask(wait) = %+v %v, want canceled", got, err)
	}

	// 到点没完:如实回当前状态,不报错。
	v2, err := env.svc.GenerateImage(ctx, env.caller, ImageInput{Prompt: "a dog", Model: "img-model"})
	if err != nil {
		t.Fatal(err)
	}
	if short, err := env.svc.GetTask(ctx, env.caller, v2.ID, 20*time.Millisecond); err != nil || short.Status != canvastask.StatusQueued {
		t.Fatalf("等待到点应回 queued:%+v %v", short, err)
	}

	// 归属:另一把 key 看别人的任务与看不存在的东西同答 404。
	full, err := apikey.Generate()
	if err != nil {
		t.Fatal(err)
	}
	k2, err := env.keys.Create(ctx, apikey.Key{Name: "other", Prefix: apikey.PrefixOf(full),
		KeyHash: apikey.Hash(full), AgentEnabled: true})
	if err != nil {
		t.Fatal(err)
	}
	_, err = env.svc.GetTask(ctx, Caller{Key: k2, Secret: full}, v.ID, 0)
	wantErr(t, err, http.StatusNotFound, "not_found")
	_, err = env.svc.GetTask(ctx, env.caller, "ct_missing", 0)
	wantErr(t, err, http.StatusNotFound, "not_found")

	// wait_seconds 越界在入口就拒,不落任务。
	_, err = env.svc.GenerateImage(ctx, env.caller, ImageInput{Prompt: "a cat", Model: "img-model", Common: Common{WaitSeconds: intOf(301)}})
	wantErr(t, err, http.StatusBadRequest, "invalid_request")
}

// 取消带调用方 key 打网关(网关按 key 校验归属)并释放登记;非视频任务不可
// 取消;只有失败的任务能重试,重试把调用方 key 重新登记;列表只列调用方
// 自己的任务。
func TestCancelRetryAndListTasks(t *testing.T) {
	env := newTestEnv(t)
	seedCatalogs(t, env)
	ctx := context.Background()

	videoID, err := canvastask.NewID()
	if err != nil {
		t.Fatal(err)
	}
	video, err := env.tasks.Create(ctx, canvastask.Task{ID: videoID, Kind: canvastask.KindVideo,
		Prompt: "p", Model: "vid-model", PayerKeyID: env.caller.Key.ID, Status: canvastask.StatusQueued})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := env.tasks.Claim(ctx); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := env.tasks.AttachRemote(ctx, video.ID, "vt_remote"); err != nil || !ok {
		t.Fatalf("attach remote: ok=%v err=%v", ok, err)
	}
	env.payers.Bind(video.ID, env.caller.Secret)
	env.gw.set(http.MethodPost, "/v1/videos/tasks/vt_remote/cancel", http.StatusOK, `{"id":"vt_remote","status":"canceled"}`)

	got, err := env.svc.CancelTask(ctx, env.caller, video.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != canvastask.StatusCanceled {
		t.Fatalf("取消后状态 = %q", got.Status)
	}
	hits := env.gw.recorded()
	if len(hits) != 1 || hits[0].Auth != "Bearer "+env.caller.Secret {
		t.Fatalf("网关取消应带调用方 key:%+v", hits)
	}
	if env.payers.Len() != 0 {
		t.Fatal("终态后应释放登记")
	}

	img, err := env.svc.GenerateImage(ctx, env.caller, ImageInput{Prompt: "a cat", Model: "img-model"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = env.svc.CancelTask(ctx, env.caller, img.ID)
	wantErr(t, err, http.StatusConflict, "task_not_cancelable")
	_, err = env.svc.RetryTask(ctx, env.caller, img.ID)
	wantErr(t, err, http.StatusConflict, "task_not_retryable")

	// 把图片任务跑失败再重试。
	if _, err := env.tasks.Claim(ctx); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := env.tasks.FinalizeFailure(ctx, img.ID, "boom"); err != nil || !ok {
		t.Fatalf("finalize failure: ok=%v err=%v", ok, err)
	}
	env.payers.Release(img.ID)
	retried, err := env.svc.RetryTask(ctx, env.caller, img.ID)
	if err != nil {
		t.Fatal(err)
	}
	if retried.Status != canvastask.StatusQueued || retried.Error != "" || retried.ID != img.ID {
		t.Fatalf("重试应原地回队并清空失败原因:%+v", retried)
	}
	if key, ok := env.payers.Resolve(img.ID); !ok || key != env.caller.Secret {
		t.Fatal("重试应把调用方 key 重新登记")
	}

	// 别的付费方的任务不入列。
	if _, err := env.tasks.Create(ctx, canvastask.Task{Kind: canvastask.KindImage, Prompt: "x",
		Model: "img-model", PayerKeyID: 999, Status: canvastask.StatusQueued}); err != nil {
		t.Fatal(err)
	}
	all, err := env.svc.ListTasks(ctx, env.caller, "", 10)
	if err != nil || len(all) != 2 || all[0].ID != img.ID || all[1].ID != video.ID {
		t.Fatalf("ListTasks 应只列调用方的任务、新到旧:%+v %v", all, err)
	}
	if canceled, err := env.svc.ListTasks(ctx, env.caller, "canceled", 10); err != nil || len(canceled) != 1 || canceled[0].ID != video.ID {
		t.Fatalf("按状态过滤:%+v %v", canceled, err)
	}
	// 状态过滤在 limit 之前:被取消的那条比 img 旧,limit=1 仍要取得到它
	// (先截断再筛会回空)。
	if canceled, err := env.svc.ListTasks(ctx, env.caller, "canceled", 1); err != nil || len(canceled) != 1 || canceled[0].ID != video.ID {
		t.Fatalf("按状态过滤应先于 limit:%+v %v", canceled, err)
	}
}

// 成套设定图:每个类型一个任务(重复类型只出一张,缺省三视图),产物归 IP
// 库(canvas_id = 0、ip_id = 企划),prompt 由服务端拼装含 IP 风格段。
func TestCharacterSheetsPerType(t *testing.T) {
	env := newTestEnv(t)
	seedCatalogs(t, env)
	ctx := context.Background()
	ip, err := env.ips.CreateIP(ctx, "山海", "一个世界", 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := env.ips.UpdateIP(ctx, ip.ID, &canvas.IPUpdate{Style: strPtr("水墨画风")}); err != nil {
		t.Fatal(err)
	}
	ch, err := env.characters.CreateCharacter(ctx, ip.ID, character.CharacterInput{Name: "阿青", Description: "主角"})
	if err != nil {
		t.Fatal(err)
	}
	in := CharacterSheetsInput{CharacterID: ch.ID, VariantID: ch.Variants[0].ID, Model: "img-model"}

	tasks, err := env.svc.GenerateCharacterSheets(ctx, env.caller, withSheetTypes(in, "三视图", "色板", "三视图"))
	if err != nil {
		t.Fatal(err)
	}
	if len(tasks) != 2 {
		t.Fatalf("重复类型只出一张:len = %d", len(tasks))
	}
	for _, v := range tasks {
		row := storeStatus(t, env, v.ID)
		if row.CanvasID != 0 || row.IPID != ip.ID || row.Kind != canvastask.KindImage || row.PayerKeyID != env.caller.Key.ID {
			t.Fatalf("设定图任务应归 IP 库并记调用方:%+v", row)
		}
		if !strings.Contains(row.Prompt, "水墨画风") || !strings.Contains(row.Prompt, "阿青") {
			t.Fatalf("prompt 应由服务端按角色事实 + IP 风格拼装:%q", row.Prompt)
		}
		if _, ok := env.payers.Resolve(v.ID); !ok {
			t.Fatal("每个任务都应登记调用方 key")
		}
	}
	if defaults, err := env.svc.GenerateCharacterSheets(ctx, env.caller, in); err != nil || len(defaults) != 1 {
		t.Fatalf("缺省只出三视图:%+v %v", defaults, err)
	}

	_, err = env.svc.GenerateCharacterSheets(ctx, env.caller, withSheetTypes(in, "随便"))
	wantErr(t, err, http.StatusBadRequest, "invalid_request")
	unknown := in
	unknown.CharacterID = 424242
	_, err = env.svc.GenerateCharacterSheets(ctx, env.caller, unknown)
	wantErr(t, err, http.StatusNotFound, "not_found")
}

func withSheetTypes(in CharacterSheetsInput, types ...string) CharacterSheetsInput {
	in.SheetTypes = types
	return in
}

// inject_ip_style:不落画布时按 ip_id 取 IP;落画布时取画布所属 IP;两者都
// 定不了 IP 即拒。已带风格段的 prompt 不重复加。
func TestStyledPromptInjectsIPStyle(t *testing.T) {
	env := newTestEnv(t)
	seedCatalogs(t, env)
	ctx := context.Background()
	ip, err := env.ips.CreateIP(ctx, "山海", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := env.ips.UpdateIP(ctx, ip.ID, &canvas.IPUpdate{Style: strPtr("水墨画风")}); err != nil {
		t.Fatal(err)
	}
	seg := canvas.StyleSegment("水墨画风")

	v, err := env.svc.GenerateImage(ctx, env.caller, ImageInput{Prompt: "a cat", Model: "img-model", Common: Common{IPID: idOf(ip.ID), InjectIPStyle: boolOf(true)}})
	if err != nil {
		t.Fatal(err)
	}
	want := seg + "\na cat"
	if got := storeStatus(t, env, v.ID).Prompt; got != want {
		t.Fatalf("prompt = %q, want %q", got, want)
	}
	again, err := env.svc.GenerateImage(ctx, env.caller, ImageInput{Prompt: want, Model: "img-model", Common: Common{IPID: idOf(ip.ID), InjectIPStyle: boolOf(true)}})
	if err != nil {
		t.Fatal(err)
	}
	if storeStatus(t, env, again.ID).Prompt != want {
		t.Fatal("已带风格段不应重复加")
	}

	cv, err := env.canvases.Create(ctx, ip.ID, "c", []byte(`{"nodes":[],"edges":[]}`), "story")
	if err != nil {
		t.Fatal(err)
	}
	onCanvas, err := env.svc.GenerateImage(ctx, env.caller, ImageInput{Prompt: "a dog", Model: "img-model", Common: Common{CanvasID: idOf(cv.ID), InjectIPStyle: boolOf(true)}})
	if err != nil {
		t.Fatal(err)
	}
	if storeStatus(t, env, onCanvas.ID).Prompt != seg+"\na dog" {
		t.Fatal("落画布时应取画布所属 IP 的风格段")
	}

	_, err = env.svc.GenerateImage(ctx, env.caller, ImageInput{Prompt: "a cat", Model: "img-model", Common: Common{InjectIPStyle: boolOf(true)}})
	wantErr(t, err, http.StatusBadRequest, "invalid_request")
	off, err := env.svc.GenerateImage(ctx, env.caller, ImageInput{Prompt: "a cat", Model: "img-model", Common: Common{IPID: idOf(ip.ID), InjectIPStyle: boolOf(false)}})
	if err != nil || storeStatus(t, env, off.ID).Prompt != "a cat" {
		t.Fatalf("inject_ip_style=false 不应改 prompt:%v", err)
	}
}

// 节点 data 的形状是前端对账(composer.ts 的 mediaSyncPatch / audioSyncPatch、
// panorama.ts 的 panoramaSyncPatch)的输入,字面量钉住;两侧改须同改。
func TestNodeDataShapes(t *testing.T) {
	cases := []struct {
		name string
		in   MusicInput
		want string
	}{
		{"配乐", MusicInput{Prompt: "p", Model: "m"}, `{"asset_id":0,"model":"m","prompt":"p","source":"music"}`},
		{"歌曲", MusicInput{Prompt: "p", Model: "m", Instrumental: boolOf(false), Lyrics: "la"}, `{"asset_id":0,"lyrics":"la","model":"m","prompt":"p","source":"song"}`},
		{"翻唱", MusicInput{Model: "m", AudioRef: "/api/assets/7/content"}, `{"asset_id":0,"model":"m","prompt":"","ref_asset_id":7,"source":"cover"}`},
		// 判据与 canvastask 提交裁决同一份:参考音频 + 歌词即同曲换词,风格
		// prompt 与 cover_strength 都选填;strength 只是旋钮,不参与判别。
		{"同曲换词", MusicInput{Model: "m", Lyrics: "la", AudioRef: "https://x/a.mp3"}, `{"asset_id":0,"lyrics":"la","model":"m","prompt":"","ref_asset_id":0,"source":"relyric"}`},
		{"同曲换词带强度", MusicInput{Prompt: "p", Model: "m", Lyrics: "la", AudioRef: "/api/assets/7/content", CoverStrength: floatOf(0.6)}, `{"asset_id":0,"lyrics":"la","model":"m","prompt":"p","ref_asset_id":7,"source":"relyric","strength":0.6}`},
	}
	for _, c := range cases {
		if raw := mustJSON(t, musicNodeData(c.in)); raw != c.want {
			t.Errorf("%s = %s, want %s", c.name, raw, c.want)
		}
	}
	if raw := mustJSON(t, sfxNodeData(SfxInput{Text: "boom", Model: "m", Seconds: 5})); raw != `{"asset_id":0,"model":"m","prompt":"boom","seconds":5,"source":"sfx"}` {
		t.Errorf("sfx node = %s", raw)
	}
	if raw := mustJSON(t, ttsNodeData(SpeechInput{Text: "hi", Model: "m"})); raw != `{"asset_id":0,"model":"m","source":"tts","text":"hi"}` {
		t.Errorf("tts node = %s", raw)
	}
	if raw := mustJSON(t, panoramaNodeData(PanoramaInput{ImageRef: "/api/assets/9/content", Model: "pm"})); raw != `{"model":"pm","ref_asset_id":9,"url":""}` {
		t.Errorf("panorama node = %s", raw)
	}
}

// 音频三类不吃画面风格段:inject_ip_style=true 当场拒(静默忽略会让 agent
// 以为注入过了),且不落任务行;false 照常放行,走到提交自己的裁决。
func TestAudioKindsRejectStyleInjection(t *testing.T) {
	env := newTestEnv(t)
	seedCatalogs(t, env)
	ctx := context.Background()
	kinds := []struct {
		name string
		call func(Common) (TaskView, error)
	}{
		{"music", func(com Common) (TaskView, error) {
			return env.svc.GenerateMusic(ctx, env.caller, MusicInput{Prompt: "p", Model: "music-model", Common: com})
		}},
		{"sfx", func(com Common) (TaskView, error) {
			return env.svc.GenerateSfx(ctx, env.caller, SfxInput{Text: "boom", Model: "sfx-model", Seconds: 3, Common: com})
		}},
		{"speech", func(com Common) (TaskView, error) {
			return env.svc.GenerateSpeech(ctx, env.caller, SpeechInput{Text: "hi", VoiceLedgerID: 1, Common: com})
		}},
	}
	for _, k := range kinds {
		_, err := k.call(Common{InjectIPStyle: boolOf(true)})
		var e *apierr.Error
		if !errors.As(err, &e) || e.Status != http.StatusBadRequest || !strings.Contains(e.Message, "inject_ip_style") {
			t.Errorf("%s + inject_ip_style=true: err = %v, want 400 点名 inject_ip_style", k.name, err)
		}
		if _, err := k.call(Common{InjectIPStyle: boolOf(false)}); err != nil && strings.Contains(err.Error(), "inject_ip_style") {
			t.Errorf("%s + inject_ip_style=false 不该被风格检查拦下: %v", k.name, err)
		}
	}
	if list, _ := env.tasks.ListByPayer(ctx, env.caller.Key.ID, "", 10); len(list) != 0 {
		t.Fatalf("被拒的请求不应落任务行:%d", len(list))
	}
}

// 台词合成的 model 只是声明:合成恒用音色登记的目标模型。声明与事实不一致
// 当场拒(否则 agent 以为换了模型、却按另一个模型计费);省略时任务行写
// 实际用的那个;音色不存在时交给 Submit 按它的口径报错。
func TestSpeechModelFollowsVoiceTarget(t *testing.T) {
	env := newTestEnv(t)
	seedCatalogs(t, env)
	ctx := context.Background()
	if _, err := env.prices.Upsert(ctx, pricing.Price{PublicModel: "speech-model", Unit: pricing.UnitCharacter,
		Character: &pricing.CharacterPrice{CNYPer10KCharsMicros: 1_000}}); err != nil {
		t.Fatal(err)
	}
	ledger, err := env.voices.Create(ctx, voice.CreateInput{VoiceID: "v1", ChannelID: 3, TargetModel: "speech-model",
		Name: "旁白", SourceMode: "design", Status: "OK"})
	if err != nil {
		t.Fatal(err)
	}

	_, err = env.svc.GenerateSpeech(ctx, env.caller, SpeechInput{Text: "hi", Model: "other-model", VoiceLedgerID: ledger.ID})
	var e *apierr.Error
	if !errors.As(err, &e) || e.Status != http.StatusBadRequest || !strings.Contains(e.Message, "speech-model") {
		t.Fatalf("model 与音色目标模型不一致应拒并点名目标模型: %v", err)
	}
	got, err := env.svc.GenerateSpeech(ctx, env.caller, SpeechInput{Text: "hi", VoiceLedgerID: ledger.ID})
	if err != nil {
		t.Fatal(err)
	}
	if task := storeStatus(t, env, got.ID); task.Model != "speech-model" {
		t.Fatalf("省略 model 时任务行应写音色的目标模型,得到 %q", task.Model)
	}
	_, err = env.svc.GenerateSpeech(ctx, env.caller, SpeechInput{Text: "hi", Model: "speech-model", VoiceLedgerID: 9999})
	if !errors.As(err, &e) || !strings.Contains(e.Message, "音色不存在") {
		t.Fatalf("音色不存在应照旧由 Submit 报出: %v", err)
	}
}

// 99 号票:按 Token 计费的台词合成模型(token 轨)与字符轨同样能提交 ——
// 画布提交预检认的是「能给台词合成计费的轨道」,不是字符轨本身;次轨照拒。
func TestSpeechAcceptsTokenTrackModel(t *testing.T) {
	env := newTestEnv(t)
	seedCatalogs(t, env)
	ctx := context.Background()
	if _, err := env.prices.Upsert(ctx, pricing.Price{PublicModel: "speech-flash", Unit: pricing.UnitToken,
		Capabilities: []string{"audio"},
		Token:        &pricing.TokenPrice{InputMicrosPerMTokens: 1_500_000, OutputMicrosPerMTokens: 12_000_000, RatioMicros: 1_000_000}}); err != nil {
		t.Fatal(err)
	}
	ledger, err := env.voices.Create(ctx, voice.CreateInput{VoiceID: "v2", ChannelID: 3, TargetModel: "speech-flash",
		Name: "旁白甲", SourceMode: "design", Status: "OK"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := env.svc.GenerateSpeech(ctx, env.caller, SpeechInput{Text: "hi", VoiceLedgerID: ledger.ID})
	if err != nil {
		t.Fatalf("token 轨台词合成模型应可提交: %v", err)
	}
	if task := storeStatus(t, env, got.ID); task.Model != "speech-flash" {
		t.Fatalf("任务行 model = %q, want speech-flash", task.Model)
	}

	// 次轨的「合成模型」照旧拒:两条合成轨道之外。
	if _, err := env.prices.Upsert(ctx, pricing.Price{PublicModel: "speech-call", Unit: pricing.UnitCall,
		Call: &pricing.CallPrice{CNYPerCallMicros: 1_000}}); err != nil {
		t.Fatal(err)
	}
	callLedger, err := env.voices.Create(ctx, voice.CreateInput{VoiceID: "v3", ChannelID: 3, TargetModel: "speech-call",
		Name: "旁白乙", SourceMode: "design", Status: "OK"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = env.svc.GenerateSpeech(ctx, env.caller, SpeechInput{Text: "hi", VoiceLedgerID: callLedger.ID})
	wantErr(t, err, http.StatusBadRequest, "model_not_priced")
}

// 公共参数的形状裁决:越界与自相矛盾的组合在落任何行之前拒。
func TestPrepareRejectsBadCommonParams(t *testing.T) {
	env := newTestEnv(t)
	seedCatalogs(t, env)
	ctx := context.Background()
	cases := []struct {
		name string
		com  Common
	}{
		{"node_id 脱离 canvas_id", Common{NodeID: "n1"}},
		{"canvas_id 为负", Common{CanvasID: idOf(-1)}},
		{"ip_id 为负", Common{IPID: idOf(-3)}},
		{"wait_seconds 越界", Common{WaitSeconds: intOf(301)}},
	}
	for _, c := range cases {
		in := ImageInput{Prompt: "a cat", Model: "img-model", Common: c.com}
		_, err := env.svc.GenerateImage(ctx, env.caller, in)
		wantErr(t, err, http.StatusBadRequest, "invalid_request")
	}
	// 音色的样本必须是素材引用(data: URI 进不了媒体契约)。
	_, err := env.svc.CreateVoice(ctx, env.caller, VoiceForm{Mode: "clone", Name: "n", TargetModel: "t",
		PreviewText: " fifteen chars at least ", SampleRef: "https://x/sample.mp3"})
	wantErr(t, err, http.StatusBadRequest, "invalid_request")
	if list, _ := env.tasks.ListByPayer(ctx, env.caller.Key.ID, "", 10); len(list) != 0 {
		t.Fatalf("被拒的请求不应落任务行:%d", len(list))
	}
}

// 网关未配置:一切要跑生成的入口同码 503(任务提交了也没人跑)。
func TestSubmitRefusesWithoutGateway(t *testing.T) {
	env := newTestEnv(t)
	seedCatalogs(t, env)
	env.svc.deps.Gateway = nil
	_, err := env.svc.GenerateImage(context.Background(), env.caller, ImageInput{Prompt: "a cat", Model: "img-model"})
	wantErr(t, err, http.StatusServiceUnavailable, "gateway_unconfigured")
	// 只读目录不受影响。
	if _, err := env.svc.Capabilities(context.Background()); err != nil {
		t.Fatalf("目录不依赖服务级网关 client:%v", err)
	}
}
