package agentapi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/gachal/InfiniteChance/internal/apikey"
	"github.com/gachal/InfiniteChance/internal/pricing"
)

// newTransportServer 把两个传输都挂上(同一套装配),传输层测试共用。
func newTransportServer(t *testing.T, env *testEnv) *httptest.Server {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	RegisterREST(r, env.svc)
	MountMCP(r, env.svc)
	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)
	return srv
}

type restResp struct {
	Status int
	Body   string
}

// call 发一次 HTTP:token 为空即不带 Authorization。
func call(t *testing.T, srv *httptest.Server, method, path, token, body string, header map[string]string) restResp {
	t.Helper()
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, srv.URL+path, rd)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for k, v := range header {
		req.Header.Set(k, v)
	}
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return restResp{Status: resp.StatusCode, Body: string(raw)}
}

// errBody 断言响应是统一错误体且 code 相符,返回它以便继续看 message。
func errBody(t *testing.T, got restResp, status int, code string) string {
	t.Helper()
	if got.Status != status {
		t.Fatalf("status = %d %s, want %d %s", got.Status, got.Body, status, code)
	}
	var body struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(got.Body), &body); err != nil || body.Error.Code != code || body.Error.Message == "" {
		t.Fatalf("错误体 = %s, want code %s", got.Body, code)
	}
	return body.Error.Message
}

func secondKey(t *testing.T, env *testEnv, agent bool) Caller {
	t.Helper()
	full, err := apikey.Generate()
	if err != nil {
		t.Fatal(err)
	}
	k, err := env.keys.Create(context.Background(), apikey.Key{Name: "k2", Prefix: apikey.PrefixOf(full),
		KeyHash: apikey.Hash(full), AgentEnabled: agent})
	if err != nil {
		t.Fatal(err)
	}
	return Caller{Key: k, Secret: full}
}

// 两个传输同一个鉴权闸:没带 / 带错 / 未开通 agent 作用域,分别在到达任何
// 能力之前被拒。
func TestTransportAuthGate(t *testing.T) {
	env := newTestEnv(t)
	srv := newTransportServer(t, env)
	plain := secondKey(t, env, false)

	// 每个传输各取一个可 POST 的路径(对只有 GET 的路径发 POST,gin 在组
	// 中间件之前就回 404)。
	for _, path := range []string{RESTBasePath + "/tasks", MCPPath} {
		for _, tc := range []struct {
			name   string
			token  string
			status int
			code   string
		}{
			{"没带 key", "", http.StatusUnauthorized, "missing_api_key"},
			{"key 不对", "sk-nope", http.StatusUnauthorized, "invalid_api_key"},
			{"未开通 agent 面", plain.Secret, http.StatusForbidden, CodeAgentScopeRequired},
		} {
			got := call(t, srv, http.MethodPost, path, tc.token, `{}`, nil)
			errBody(t, got, tc.status, tc.code)
		}
	}
	errBody(t, call(t, srv, http.MethodGet, RESTBasePath+"/capabilities", "", "", nil), http.StatusUnauthorized, "missing_api_key")
	got := call(t, srv, http.MethodGet, RESTBasePath+"/capabilities", env.caller.Secret, "", nil)
	if got.Status != http.StatusOK {
		t.Fatalf("开通了的 key 应放行:%d %s", got.Status, got.Body)
	}
}

func TestRESTDiscoveryEndpoints(t *testing.T) {
	env := newTestEnv(t)
	seedCatalogs(t, env)
	srv := newTransportServer(t, env)
	ctx := context.Background()
	if _, err := env.canvases.Create(ctx, 7, "c", []byte(`{"nodes":[{"id":"n1","type":"image","position":{"x":0,"y":0},"data":{"url":""}}],"edges":[]}`), "story"); err != nil {
		t.Fatal(err)
	}
	ok := func(method, path string) json.RawMessage {
		got := call(t, srv, method, RESTBasePath+path, env.caller.Secret, "", nil)
		if got.Status != http.StatusOK {
			t.Fatalf("GET %s = %d %s", path, got.Status, got.Body)
		}
		return json.RawMessage(got.Body)
	}

	if raw := ok(http.MethodGet, "/capabilities"); !strings.Contains(string(raw), `"wait_seconds_max":300`) ||
		!strings.Contains(string(raw), `"img-model"`) {
		t.Fatalf("capabilities = %.200s", raw)
	}
	if raw := ok(http.MethodGet, "/canvases"); !strings.HasPrefix(string(raw), `[{"id":1,"name":"c"`) {
		t.Fatalf("canvases = %s", raw)
	}
	if raw := ok(http.MethodGet, "/canvases/1"); !strings.Contains(string(raw), `"node_count":1`) {
		t.Fatalf("canvas overview = %s", raw)
	}
	errBody(t, call(t, srv, http.MethodGet, RESTBasePath+"/canvases/abc", env.caller.Secret, "", nil), http.StatusBadRequest, "invalid_request")
	errBody(t, call(t, srv, http.MethodGet, RESTBasePath+"/canvases/9", env.caller.Secret, "", nil), http.StatusNotFound, "not_found")
	if raw := ok(http.MethodGet, "/ips"); string(raw) != "[]" {
		t.Fatalf("ips = %s", raw)
	}
	errBody(t, call(t, srv, http.MethodGet, RESTBasePath+"/ips?ip_id=x", env.caller.Secret, "", nil), http.StatusBadRequest, "invalid_request")
	if raw := ok(http.MethodGet, "/voices"); string(raw) != "[]" {
		t.Fatalf("voices = %s", raw)
	}
	if raw := ok(http.MethodGet, "/assets?limit=999&offset=5"); string(raw) != "[]" {
		t.Fatalf("assets = %s", raw)
	}
	errBody(t, call(t, srv, http.MethodGet, RESTBasePath+"/assets?kind=pdf", env.caller.Secret, "", nil), http.StatusBadRequest, "invalid_request")
	errBody(t, call(t, srv, http.MethodGet, RESTBasePath+"/assets?limit=0", env.caller.Secret, "", nil), http.StatusBadRequest, "invalid_request")
}

// POST /tasks 扁平请求体:kind 分派到对应能力;该 kind 用不到的字段当场拒
// (静默被丢比报错坑);任务动作与列表端点的形状。
func TestRESTTaskLifecycle(t *testing.T) {
	env := newTestEnv(t)
	seedCatalogs(t, env)
	srv := newTransportServer(t, env)
	post := func(path, body string) restResp {
		return call(t, srv, http.MethodPost, RESTBasePath+path, env.caller.Secret, body, nil)
	}

	got := post("/tasks", `{"kind":"image","prompt":"a cat","model":"img-model"}`)
	if got.Status != http.StatusOK || !strings.HasPrefix(got.Body, `{"task_id":"ct_`) ||
		!strings.Contains(got.Body, `"status":"queued"`) || strings.Contains(got.Body, env.caller.Secret) {
		t.Fatalf("POST /tasks = %d %s", got.Status, got.Body)
	}
	var created TaskView
	if err := json.Unmarshal([]byte(got.Body), &created); err != nil {
		t.Fatal(err)
	}

	if msg := errBody(t, post("/tasks", `{"kind":"video","prompt":"p","model":"vid-model","image_refs":["https://x/a.jpg"]}`),
		http.StatusBadRequest, "invalid_request"); !strings.Contains(msg, "image_refs") {
		t.Fatalf("应点名不认识的字段:%s", msg)
	}
	errBody(t, post("/tasks", `{"prompt":"a cat"}`), http.StatusBadRequest, "invalid_request")
	errBody(t, post("/tasks", `{"kind":"pdf"}`), http.StatusBadRequest, "invalid_request")
	errBody(t, post("/tasks", `[1,2]`), http.StatusBadRequest, "invalid_request")
	errBody(t, post("/tasks", ``), http.StatusBadRequest, "invalid_request")
	errBody(t, post("/tasks", `{"kind":"image","prompt":5,"model":"img-model"}`), http.StatusBadRequest, "invalid_request")

	// 八类 kind 都能分派到各自的能力(以各自的入参裁决为准)。
	if _, err := env.prices.Upsert(context.Background(), pricing.Price{PublicModel: "sfx-model",
		Unit: pricing.UnitSecond, Call: &pricing.CallPrice{CNYPerCallMicros: 1_000}}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ kind, body, want string }{
		{"panorama", `{"kind":"panorama","image_ref":"https://x/p.jpg","model":"pano-model"}`, `"kind":"image"`},
		{"video", `{"kind":"video","prompt":"p","model":"vid-model"}`, `"kind":"video"`},
		{"sfx", `{"kind":"sfx","text":"boom","model":"sfx-model","seconds":3}`, `"kind":"sfx"`},
		{"music", `{"kind":"music","prompt":""}`, `"message":"prompt 不能为空"`},
		{"speech", `{"kind":"speech","model":"m","voice_ledger_id":1,"text":"hi"}`, `"message":"音色不存在或已被删除"`},
		{"voice", `{"kind":"voice","mode":"weird","name":"n","target_model":"t","preview_text":"p"}`, `"message":"mode 必须是 design(描述设计)或 clone(样本克隆)"`},
	} {
		got := post("/tasks", tc.body)
		if !strings.Contains(got.Body, tc.want) {
			t.Errorf("kind=%s → %d %s, want 含 %s", tc.kind, got.Status, got.Body, tc.want)
		}
	}
	errBody(t, post("/tasks", `{"kind":"character_sheets","character_id":77,"variant_id":1,"model":"img-model"}`),
		http.StatusNotFound, "not_found")

	// 读 / 等待 / 动作 / 列表。
	got = call(t, srv, http.MethodGet, RESTBasePath+"/tasks/"+created.ID, env.caller.Secret, "", nil)
	if got.Status != http.StatusOK || !strings.Contains(got.Body, `"task_id":"`+created.ID+`"`) {
		t.Fatalf("GET /tasks/:id = %d %s", got.Status, got.Body)
	}
	errBody(t, call(t, srv, http.MethodGet, RESTBasePath+"/tasks/"+created.ID+"?wait_seconds=400", env.caller.Secret, "", nil),
		http.StatusBadRequest, "invalid_request")
	errBody(t, post("/tasks/"+created.ID+"/cancel", ""), http.StatusConflict, "task_not_cancelable")
	errBody(t, post("/tasks/"+created.ID+"/retry", ""), http.StatusConflict, "task_not_retryable")
	errBody(t, post("/tasks/ct_missing/cancel", ""), http.StatusNotFound, "not_found")

	got = call(t, srv, http.MethodGet, RESTBasePath+"/tasks", env.caller.Secret, "", nil)
	if got.Status != http.StatusOK || !strings.HasPrefix(got.Body, `[{"task_id":"`) {
		t.Fatalf("GET /tasks = %d %s", got.Status, got.Body)
	}
	errBody(t, call(t, srv, http.MethodGet, RESTBasePath+"/tasks?status=weird", env.caller.Secret, "", nil),
		http.StatusBadRequest, "invalid_request")
	// 归属在传输层同样生效:另一把 key 读不到这个任务。
	errBody(t, call(t, srv, http.MethodGet, RESTBasePath+"/tasks/"+created.ID, secondKey(t, env, true).Secret, "", nil),
		http.StatusNotFound, "not_found")
}

// 提示词类端点:请求体严格解析,成功回 {text} / {text, character_section},
// 上游失败原样透出。
func TestRESTPromptEndpoints(t *testing.T) {
	env := newTestEnv(t)
	seedCatalogs(t, env)
	srv := newTransportServer(t, env)
	env.gw.set(http.MethodPost, "/v1/chat/completions", http.StatusOK,
		`{"choices":[{"message":{"content":"a prompt"}}],"usage":{"prompt_tokens":3,"completion_tokens":4}}`)

	got := call(t, srv, http.MethodPost, RESTBasePath+"/prompt/generate", env.caller.Secret,
		`{"topic":"a cat","model":"chat-model","surprise":1}`, nil)
	errBody(t, got, http.StatusBadRequest, "invalid_request")

	got = call(t, srv, http.MethodPost, RESTBasePath+"/prompt/generate", env.caller.Secret,
		`{"topic":"a cat","model":"chat-model"}`, nil)
	if got.Status != http.StatusOK || !strings.Contains(got.Body, `"text":"a prompt"`) ||
		!strings.Contains(got.Body, `"character_section":""`) {
		t.Fatalf("POST /prompt/generate = %d %s", got.Status, got.Body)
	}
	hits := env.gw.recorded()
	if len(hits) != 1 || hits[0].Auth != "Bearer "+env.caller.Secret || !strings.HasPrefix(hits[0].Source, "agent="+itoa(env.caller.Key.ID)) {
		t.Fatalf("提示词生成应以调用方 key 打网关并带 agent 来源标记:%+v", hits)
	}

	env.gw.set(http.MethodPost, "/v1/chat/completions", http.StatusTooManyRequests, `{"error":{"code":"insufficient_quota","message":"额度不足"}}`)
	// 上游拒绝落 502 upstream_error,原话带在 message 里(与提示词工具的既定口径同)。
	if msg := errBody(t, call(t, srv, http.MethodPost, RESTBasePath+"/lyrics/translate", env.caller.Secret,
		`{"text":"la la","model":"chat-model"}`, nil), http.StatusBadGateway, "upstream_error"); !strings.Contains(msg, "额度不足") {
		t.Fatalf("应带上游原话:%s", msg)
	}
	for _, path := range []string{"/prompt/reverse", "/media/analyze", "/lyrics/translate"} {
		errBody(t, call(t, srv, http.MethodPost, RESTBasePath+path, env.caller.Secret, ``, nil), http.StatusBadRequest, "invalid_request")
	}
}

// 严格解析认得内嵌结构体提升上来的键(Common / TextScope),也认得 kind 分派键。
func TestStrictJSONKnowsPromotedFields(t *testing.T) {
	if known := jsonFields(reflect.TypeOf(VideoInput{})); !known["prompt"] || !known["refs"] || !known["canvas_id"] ||
		!known["wait_seconds"] || !known["position"] || known["kind"] || known["Kind"] {
		t.Fatalf("VideoInput 的顶层键 = %v", known)
	}
	if known := jsonFields(reflect.TypeOf(GeneratePromptInput{})); !known["topic"] || !known["history"] || !known["ip_id"] || !known["node_id"] {
		t.Fatalf("GeneratePromptInput 的顶层键 = %v", known)
	}
	var in VideoInput
	for _, raw := range []string{``, `null`, `[]`, `{`, `{"refs":"x"}`, `{"canvas_id":"1"}`} {
		if err := strictJSON([]byte(raw), &in); err == nil {
			t.Errorf("strictJSON(%s) 应拒", raw)
		}
	}
	if err := strictJSON([]byte(`{"prompt":"p","model":"m","canvas_id":3,"refs":[{"url":"https://x","kind":"image","role":"first_frame"}]}`), &in); err != nil {
		t.Fatalf("合法请求体被拒:%v", err)
	}
	if in.CanvasID == nil || *in.CanvasID != 3 || len(in.Refs) != 1 {
		t.Fatalf("解析结果 = %+v", in)
	}
}
