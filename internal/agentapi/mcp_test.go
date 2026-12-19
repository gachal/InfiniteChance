package agentapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/gachal/InfiniteChance/internal/canvastask"
)

// agentTools 是 Agent 面对外的全部工具名(与文档的工具表同源:增删工具须
// 两侧同改)。
var agentTools = []string{
	"list_capabilities", "list_canvases", "read_canvas", "list_ip_assets", "list_voices", "list_assets",
	"generate_image", "generate_panorama", "generate_video", "generate_music", "generate_sfx",
	"generate_speech", "create_voice", "generate_character_sheets",
	"generate_prompt", "reverse_prompt", "analyze_media", "translate_lyrics",
	"get_task", "list_tasks", "cancel_task", "retry_task",
	"raw_chat", "raw_images", "raw_videos", "raw_audio",
}

// bearerTransport 给测试用的 SDK 客户端带上 Authorization。
type bearerTransport struct {
	token string
	base  http.RoundTripper
}

func (b bearerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	clone := r.Clone(r.Context())
	clone.Header.Set("Authorization", "Bearer "+b.token)
	return b.base.RoundTrip(clone)
}

// mcpSession 用 SDK 的真实 Streamable HTTP 客户端连上测试服务器 —— 走的是
// 外部 agent 会走的同一条路:鉴权包装 → 无状态会话 → 工具处理器。
func mcpSession(t *testing.T, srv *httptest.Server, token string) *mcp.ClientSession {
	t.Helper()
	client := mcp.NewClient(&mcp.Implementation{Name: "agentapi-test", Version: "0"}, nil)
	session, err := client.Connect(context.Background(), &mcp.StreamableClientTransport{
		Endpoint:             srv.URL + MCPPath,
		HTTPClient:           &http.Client{Transport: bearerTransport{token: token, base: http.DefaultTransport}},
		DisableStandaloneSSE: true,
		MaxRetries:           0,
	}, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return session
}

type toolOut struct {
	structured json.RawMessage
	text       string
	isError    bool
}

// callTool 调一个工具;structuredContent 重新编回 JSON(客户端那边数字是
// json.Number),text 是全部文本内容拼接。
func callTool(t *testing.T, session *mcp.ClientSession, name string, args map[string]any) toolOut {
	t.Helper()
	res, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("call %s: %v", name, err)
	}
	var text strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			text.WriteString(tc.Text)
		}
	}
	raw, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	return toolOut{structured: raw, text: text.String(), isError: res.IsError}
}

// 工具失败时文本是与 REST 同形的错误体;返回它。
func toolErr(t *testing.T, out toolOut, code string) string {
	t.Helper()
	if !out.isError {
		t.Fatalf("应 isError,得到 %s %s", out.structured, out.text)
	}
	var body struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(out.text), &body); err != nil || body.Error.Code != code || body.Error.Message == "" {
		t.Fatalf("错误文本 = %q, want code %s", out.text, code)
	}
	return body.Error.Message
}

func toolNames(t *testing.T, tools []*mcp.Tool) []string {
	t.Helper()
	names := make([]string, 0, len(tools))
	for _, tool := range tools {
		names = append(names, tool.Name)
	}
	sort.Strings(names)
	return names
}

// initialize 下发使用说明;tools/list 恰是 26 个工具,inputSchema 由入参
// 结构体推导(必填 = json 标签不带 omitempty,说明 = jsonschema 标签)。
func TestMCPInitializeAndToolList(t *testing.T) {
	env := newTestEnv(t)
	srv := newTransportServer(t, env)
	session := mcpSession(t, srv, env.caller.Secret)

	if init := session.InitializeResult(); init == nil || !strings.Contains(init.Instructions, "list_capabilities") {
		t.Fatalf("initialize 应下发 Instructions:%+v", init)
	}
	list, err := session.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var want []string
	want = append(want, agentTools...)
	sort.Strings(want)
	if got := toolNames(t, list.Tools); !slices.Equal(got, want) {
		t.Fatalf("工具表 = %v, want %v", got, want)
	}
	byName := map[string]*mcp.Tool{}
	for _, tool := range list.Tools {
		byName[tool.Name] = tool
		if tool.Description == "" {
			t.Errorf("工具 %s 缺说明", tool.Name)
		}
	}
	schemaOf := func(name string) map[string]any {
		raw, _ := json.Marshal(byName[name].InputSchema)
		var m map[string]any
		if err := json.Unmarshal(raw, &m); err != nil || m["type"] != "object" {
			t.Fatalf("%s 的 inputSchema 不是对象:%s", name, raw)
		}
		return m
	}
	image := schemaOf("generate_image")
	if req, _ := image["required"].([]any); len(req) != 2 || !slices.Contains(req, "prompt") || !slices.Contains(req, "model") {
		t.Fatalf("generate_image 必填应恰为 prompt / model:%v", req)
	}
	props, _ := image["properties"].(map[string]any)
	for _, optional := range []string{"canvas_id", "node_id", "position", "inject_ip_style", "ip_id", "wait_seconds", "image_refs", "size", "background"} {
		p, ok := props[optional].(map[string]any)
		if !ok || p["description"] == "" {
			t.Errorf("generate_image.%s 应是带说明的可选参数:%v", optional, props[optional])
		}
	}
	if p := props["prompt"].(map[string]any); !strings.Contains(p["description"].(string), "8000") {
		t.Errorf("prompt 的说明应写明上限:%v", p)
	}
	// 分派键 kind 不是工具参数(工具一类一个);视频参考是结构化的 refs。
	if _, ok := schemaOf("generate_video")["properties"].(map[string]any)["kind"]; ok {
		t.Error("generate_video 不该有 kind 参数")
	}
	var raws []string
	for name, tool := range byName {
		if tool.OutputSchema != nil {
			raws = append(raws, name)
		}
	}
	// Out 取 any:不出 outputSchema(结果形状随能力而异,说明在工具描述里)。
	if len(raws) != 0 {
		t.Errorf("不应带 outputSchema 的工具却带了:%v", raws)
	}
}

func TestMCPCallTools(t *testing.T) {
	env := newTestEnv(t)
	seedCatalogs(t, env)
	srv := newTransportServer(t, env)
	session := mcpSession(t, srv, env.caller.Secret)

	// 发现类:成功回 structuredContent(列表包成对象)。
	out := callTool(t, session, "list_capabilities", map[string]any{})
	if out.isError || !strings.Contains(string(out.structured), `"wait_seconds_max":300`) {
		t.Fatalf("list_capabilities = isError %v %s", out.isError, out.structured)
	}
	if out := callTool(t, session, "list_canvases", map[string]any{}); out.isError || string(out.structured) != `{"canvases":[]}` {
		t.Fatalf("list_canvases = %s", out.structured)
	}
	if out := callTool(t, session, "read_canvas", map[string]any{"canvas_id": 9}); !out.isError {
		t.Fatal("不存在的画布应 isError")
	} else {
		toolErr(t, out, "not_found")
	}

	// 业务错误:文本是 {"error":{code,message}},agent 能按 code 分支。
	msg := toolErr(t, callTool(t, session, "generate_image", map[string]any{"prompt": "a cat", "model": "not-priced"}), "model_not_priced")
	if !strings.Contains(msg, "not-priced") {
		t.Errorf("错误文案应点出模型名:%s", msg)
	}
	toolErr(t, callTool(t, session, "get_task", map[string]any{"task_id": "ct_missing"}), "not_found")
	toolErr(t, callTool(t, session, "get_task", map[string]any{"task_id": "ct_x", "wait_seconds": 999}), "invalid_request")
	toolErr(t, callTool(t, session, "list_tasks", map[string]any{"status": "weird"}), "invalid_request")
	// 不存在的工具是协议层错误(SDK 回 JSON-RPC error)。
	if _, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "no_such_tool"}); err == nil {
		t.Error("不存在的工具应报协议错误")
	}

	// 入参校验在进处理器之前由 SDK 按 schema 做:缺必填、类型不对都进不来。
	for _, bad := range []struct {
		name string
		args map[string]any
	}{
		{"generate_image", map[string]any{"model": "img-model"}},               // 缺必填 prompt
		{"generate_sfx", map[string]any{"text": "boom", "model": "sfx-model"}}, // 缺必填 seconds
		{"get_task", map[string]any{}},                                         // 缺必填 task_id
		{"generate_image", map[string]any{"prompt": 5, "model": "img-model"}},  // 类型不对
	} {
		if out := callTool(t, session, bad.name, bad.args); !out.isError {
			t.Errorf("%s %v 应被入参校验拒", bad.name, bad.args)
		}
	}

	// 生成 → 等待 → 列表。
	out = callTool(t, session, "generate_image", map[string]any{"prompt": "a cat", "model": "img-model"})
	if out.isError || !strings.Contains(string(out.structured), `"status":"queued"`) || !strings.Contains(string(out.structured), `"task_id":"ct_`) {
		t.Fatalf("generate_image = isError %v %s", out.isError, out.structured)
	}
	if strings.Contains(out.text, env.caller.Secret) {
		t.Fatal("工具结果不得携带明文 key")
	}
	var view TaskView
	if err := json.Unmarshal(out.structured, &view); err != nil {
		t.Fatal(err)
	}
	if again := callTool(t, session, "get_task", map[string]any{"task_id": view.ID}); again.isError || !strings.Contains(string(again.structured), `"task_id":"`+view.ID+`"`) {
		t.Fatalf("get_task = isError %v %s", again.isError, again.structured)
	}
	if out := callTool(t, session, "list_tasks", map[string]any{}); out.isError || !strings.Contains(string(out.structured), `"tasks":[{`) {
		t.Fatalf("list_tasks = isError %v %s", out.isError, out.structured)
	}
	toolErr(t, callTool(t, session, "cancel_task", map[string]any{"task_id": view.ID}), "task_not_cancelable")

	// 原始透传:调用方 key 与 agent 来源标记带到网关。
	env.gw.set(http.MethodPost, "/v1/chat/completions", http.StatusOK, `{"choices":[{"message":{"content":"hi"}}]}`)
	out = callTool(t, session, "raw_chat", map[string]any{"body": map[string]any{
		"model": "chat-model", "messages": []any{map[string]any{"role": "user", "content": "hello"}}}})
	if out.isError || !strings.Contains(string(out.structured), `"status":200`) || !strings.Contains(string(out.structured), `"content":"hi"`) {
		t.Fatalf("raw_chat = isError %v %s", out.isError, out.structured)
	}
	// list_capabilities 之前已用服务级 key 取过三个音频目录;只看聊天这一次。
	var chats []gwHit
	for _, hit := range env.gw.recorded() {
		if hit.Path == "/v1/chat/completions" {
			chats = append(chats, hit)
		}
	}
	if len(chats) != 1 || chats[0].Auth != "Bearer "+env.caller.Secret ||
		chats[0].Source != "agent="+itoa(env.caller.Key.ID)+" via=raw" {
		t.Fatalf("网关应收到调用方 key 与 agent 来源标记:%+v", chats)
	}

	// 同步文本类:structuredContent 是 {text},正文另给一份不带 JSON 转义的文本。
	env.gw.set(http.MethodPost, "/v1/chat/completions", http.StatusOK,
		`{"choices":[{"message":{"content":"啦啦啦\n第二行"}}]}`)
	out = callTool(t, session, "translate_lyrics", map[string]any{"text": "la la", "model": "chat-model"})
	if out.isError || string(out.structured) != `{"text":"啦啦啦\n第二行"}` || out.text != "啦啦啦\n第二行" {
		t.Fatalf("translate_lyrics = isError %v structured %s text %q", out.isError, out.structured, out.text)
	}
}

// 传输层硬性要求(协议规定、SDK 校验)与无状态形态:每 POST 自成会话、不回
// Mcp-Session-Id、应答是 JSON、GET 回 405。外部 agent 用裸 JSON-RPC 接入
// 时踩的就是这几条。
func TestMCPTransportRequirements(t *testing.T) {
	env := newTestEnv(t)
	srv := newTransportServer(t, env)
	post := func(body string, token string, header map[string]string) restResp {
		return call(t, srv, http.MethodPost, MCPPath, token, body, header)
	}
	rpc := func(method string) string {
		return `{"jsonrpc":"2.0","id":1,"method":"` + method + `","params":{` +
			`"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"curl","version":"0"}}}`
	}
	plain := map[string]string{"Accept": "application/json, text/event-stream"}
	withVersion := map[string]string{"Accept": "application/json, text/event-stream", "MCP-Protocol-Version": "2025-06-18"}

	errBody(t, post(rpc("initialize"), "", plain), http.StatusUnauthorized, "missing_api_key")
	// 鉴权在 SDK 之前:Accept 不合规 + 没鉴权,先报鉴权。
	errBody(t, post(rpc("initialize"), "", map[string]string{"Accept": "text/plain"}), http.StatusUnauthorized, "missing_api_key")
	if got := post(rpc("initialize"), env.caller.Secret, map[string]string{"Accept": "application/json"}); got.Status != http.StatusBadRequest {
		t.Fatalf("Accept 缺 text/event-stream 应 400:%d %s", got.Status, got.Body)
	}
	if got := post(rpc("initialize"), env.caller.Secret, map[string]string{
		"Accept": "application/json, text/event-stream", "Content-Type": "text/plain"}); got.Status != http.StatusUnsupportedMediaType {
		t.Fatalf("Content-Type 不对应 415:%d %s", got.Status, got.Body)
	}

	got := post(rpc("initialize"), env.caller.Secret, plain)
	var init struct {
		Result struct {
			ServerInfo      mcp.Implementation `json:"serverInfo"`
			ProtocolVersion string             `json:"protocolVersion"`
			Instructions    string             `json:"instructions"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(got.Body), &init); err != nil || got.Status != http.StatusOK ||
		init.Result.ServerInfo.Name != mcpServerName || init.Result.Instructions == "" {
		t.Fatalf("initialize = %d %s (%v)", got.Status, got.Body, err)
	}

	got = post(`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`, env.caller.Secret, withVersion)
	var listed struct {
		Result struct {
			Tools []struct {
				Name string `json:"name"`
			} `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(got.Body), &listed); err != nil || len(listed.Result.Tools) != len(agentTools) {
		t.Fatalf("tools/list = %d %s (%v)", got.Status, got.Body, err)
	}

	got = call(t, srv, http.MethodGet, MCPPath, env.caller.Secret, "", map[string]string{"Accept": "application/json, text/event-stream"})
	if got.Status != http.StatusMethodNotAllowed {
		t.Fatalf("无状态形态下 GET 应回 405:%d %s", got.Status, got.Body)
	}
}

// 等待途中调用方断开:服务端的等待应随之收尾(不是等满 wait_seconds),任务
// 本身照常在跑。用裸 HTTP 取消请求来观察服务端处理器是否返回。
func TestMCPWaitEndsWhenClientDisconnects(t *testing.T) {
	env := newTestEnv(t)
	seedCatalogs(t, env)
	ctx := context.Background()
	view, err := env.svc.GenerateImage(ctx, env.caller, ImageInput{Prompt: "a cat", Model: "img-model"})
	if err != nil {
		t.Fatal(err)
	}
	inner := env.svc.MCPHandler()
	served := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		inner.ServeHTTP(w, r)
		close(served) // 本测试只发这一个请求
	}))
	defer srv.Close()

	reqCtx, cancel := context.WithCancel(ctx)
	body := `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"get_task","arguments":` +
		`{"task_id":"` + view.ID + `","wait_seconds":60}}}`
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, srv.URL+MCPPath, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("Authorization", "Bearer "+env.caller.Secret)
	req.Header.Set("MCP-Protocol-Version", "2025-06-18")
	go func() {
		time.Sleep(150 * time.Millisecond)
		cancel()
	}()
	resp, err := http.DefaultClient.Do(req)
	if err == nil {
		resp.Body.Close()
		t.Fatal("请求被取消后客户端不应拿到应答")
	}
	select {
	case <-served:
	case <-time.After(3 * time.Second):
		t.Fatal("调用方已断开,服务端仍在等")
	}
	if task := storeStatus(t, env, view.ID); task.Status != canvastask.StatusQueued {
		t.Fatalf("任务不应受等待中断影响:%q", task.Status)
	}
}
