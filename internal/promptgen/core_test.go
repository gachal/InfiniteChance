package promptgen_test

// 98 号票 WP-E:提示词四件套核心函数(脱离 gin 与固定服务级 key)的服务面
// 测试。JWT 面的完整行为矩阵由 handler_test.go / agentstream_test.go 经
// HTTP 全量覆盖且零改动,这里只钉 Agent 面要消费的新契约:无画布自由作用
// 域不查画布、角色归属按 scope.IPID 校验(IPID=0 时 character_ids 必空)、
// 网关失败映射为 *apierr.Error(与 JWT 面同码)、gw 为 nil 的装配态拒绝、
// 两个目录的计算结果与 gin 应答逐字节一致。

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/gachal/InfiniteChance/internal/apierr"
	"github.com/gachal/InfiniteChance/internal/asset"
	"github.com/gachal/InfiniteChance/internal/canvas"
	"github.com/gachal/InfiniteChance/internal/character"
	"github.com/gachal/InfiniteChance/internal/pricing"
	"github.com/gachal/InfiniteChance/internal/promptgen"
	"github.com/gachal/InfiniteChance/internal/prompttemplate"
)

// countingCanvases 数画布读取次数:自由作用域(Scope.CanvasID=0)不得触碰
// 画布目录 —— 98 号票「无画布作用域不查画布」的断言面。
type countingCanvases struct {
	gets int
}

func (f *countingCanvases) Get(_ context.Context, id int64) (canvas.Canvas, error) {
	f.gets++
	return canvas.Canvas{ID: id, IPID: 3}, nil
}

// newCoreEnv 组装直调核心函数的 Handlers:桩与 handler_test.go 同批(角色
// 11 属 IP 3、角色 13 属 IP 9;chat-m 为 token 轨、img-m 为调用轨)。
func newCoreEnv(t *testing.T, canvases promptgen.CanvasGetter, gw promptgen.Gateway) *promptgen.Handlers {
	t.Helper()
	return &promptgen.Handlers{
		Templates: fakeTemplates{byID: map[int64]prompttemplate.Template{
			1: {ID: 1, Name: "文生图-中文", Template: "请为主题「{topic}」写一段英文文生图提示词,只输出提示词本身。", Target: prompttemplate.TargetImage, Enabled: true},
			2: {ID: 2, Name: "已停用模板", Template: "{topic}", Enabled: false},
		}},
		Canvases: canvases,
		Assets:   &fakeAssets{byID: map[int64]asset.Asset{}},
		Characters: fakeCharacters{byID: map[int64]character.Character{
			11: {ID: 11, IPID: 3, Name: "林小满", Alias: "小满", Description: "16 岁的机械师学徒", Detail: "银色短发,工装裤,左手是机械义肢。"},
			13: {ID: 13, IPID: 9, Name: "别家角色", Alias: "跨 IP", Description: "属于其他 IP", Detail: "不应可注入。"},
		}},
		Models: fakePrices{byModel: map[string]pricing.Price{
			"chat-m": {PublicModel: "chat-m", Unit: pricing.UnitToken, Token: &pricing.TokenPrice{}},
			"img-m":  {PublicModel: "img-m", Unit: pricing.UnitCall, Call: &pricing.CallPrice{}},
		}},
		Gateway: gw,
	}
}

// assertAPIErr 断言 err 是带期望状态码与机器码的 *apierr.Error,返回它供
// 调用方继续核对文案。
func assertAPIErr(t *testing.T, err error, wantStatus int, wantCode string) *apierr.Error {
	t.Helper()
	if err == nil {
		t.Fatalf("err = nil, want %d %s", wantStatus, wantCode)
	}
	var e *apierr.Error
	if !errors.As(err, &e) {
		t.Fatalf("err = %v (%T), want *apierr.Error", err, err)
	}
	if e.Status != wantStatus || e.Code != wantCode {
		t.Fatalf("apierr = %d/%s, want %d/%s (message %q)", e.Status, e.Code, wantStatus, wantCode, e.Message)
	}
	return e
}

// TestGenerateTextAcceptsFreeScopeWithoutCanvasLookup 验证无画布自由作用域
// (98 号票 Agent 面的自由调用):不查画布、来源标记带 canvas=0、节点绑定
// 走 scope.NodeID。
func TestGenerateTextAcceptsFreeScopeWithoutCanvasLookup(t *testing.T) {
	canvases := &countingCanvases{}
	gw := &stubGateway{content: "a neon cyberpunk city at dusk"}
	h := newCoreEnv(t, canvases, gw)

	res, err := h.GenerateText(context.Background(), gw,
		promptgen.Scope{NodeID: "prompt-1"},
		promptgen.GenerateInput{Topic: "赛博朋克城市", Model: "chat-m"})
	if err != nil {
		t.Fatalf("GenerateText: %v", err)
	}
	if res.Text != "a neon cyberpunk city at dusk" {
		t.Errorf("text = %q", res.Text)
	}
	if res.CharacterSection != "" {
		t.Errorf("character_section = %q, want empty without injection", res.CharacterSection)
	}
	if canvases.gets != 0 {
		t.Errorf("canvas gets = %d, want 0 (自由作用域不查画布)", canvases.gets)
	}
	if len(gw.requests) != 1 {
		t.Fatalf("gateway calls = %d, want 1", len(gw.requests))
	}
	if got, want := gw.requests[0].Source, "canvas=0 node=prompt-1 gen=prompt"; got != want {
		t.Errorf("source = %q, want %q", got, want)
	}
}

// TestGenerateTextValidatesCharactersByScopeIPID 验证角色归属校验的基准是
// scope.IPID 而不是画布行:无画布作用域照样注入(IPID=3)、跨 IP 400、
// IPID=0 时任何 character_ids 都注入不了(角色必属某个 IP,校验映射与
// JWT 面逐字相同 —— 404/400 同码)。
func TestGenerateTextValidatesCharactersByScopeIPID(t *testing.T) {
	frozen := "【角色设定】\n名字:林小满\n别名:小满\n简介:16 岁的机械师学徒\n设定:\n银色短发,工装裤,左手是机械义肢。"

	t.Run("characters resolve against scope.IPID", func(t *testing.T) {
		gw := &stubGateway{content: "ok"}
		h := newCoreEnv(t, &countingCanvases{}, gw)
		res, err := h.GenerateText(context.Background(), gw,
			promptgen.Scope{IPID: 3},
			promptgen.GenerateInput{Topic: "任意", Model: "chat-m", CharacterIDs: []int64{11}})
		if err != nil {
			t.Fatalf("GenerateText: %v", err)
		}
		if res.CharacterSection != frozen {
			t.Errorf("character_section = %q, want the rendered section", res.CharacterSection)
		}
		if !strings.HasSuffix(gw.requests[0].Conversation[0].Content, frozen) {
			t.Errorf("instruction = %q, want the section riding on the first message", gw.requests[0].Conversation[0].Content)
		}
	})

	t.Run("character from another ip answers 400", func(t *testing.T) {
		gw := &stubGateway{content: "ok"}
		h := newCoreEnv(t, &countingCanvases{}, gw)
		_, err := h.GenerateText(context.Background(), gw,
			promptgen.Scope{IPID: 3},
			promptgen.GenerateInput{Topic: "任意", Model: "chat-m", CharacterIDs: []int64{13}})
		assertAPIErr(t, err, http.StatusBadRequest, "character_ip_mismatch")
	})

	t.Run("unknown character with IPID=0 answers 404", func(t *testing.T) {
		gw := &stubGateway{content: "ok"}
		h := newCoreEnv(t, &countingCanvases{}, gw)
		_, err := h.GenerateText(context.Background(), gw,
			promptgen.Scope{},
			promptgen.GenerateInput{Topic: "任意", Model: "chat-m", CharacterIDs: []int64{99}})
		assertAPIErr(t, err, http.StatusNotFound, "character_not_found")
	})

	t.Run("IPID=0 with characters answers mismatch", func(t *testing.T) {
		gw := &stubGateway{content: "ok"}
		h := newCoreEnv(t, &countingCanvases{}, gw)
		_, err := h.GenerateText(context.Background(), gw,
			promptgen.Scope{},
			promptgen.GenerateInput{Topic: "任意", Model: "chat-m", CharacterIDs: []int64{11}})
		assertAPIErr(t, err, http.StatusBadRequest, "character_ip_mismatch")
	})
}

// TestCoreFunctionsPreserveValidationParity 验证核心函数的校验矩阵与 JWT 面
// 同码同文案(节点绑定、计价裁决、技能裁决)。
func TestCoreFunctionsPreserveValidationParity(t *testing.T) {
	cases := []struct {
		name       string
		scope      promptgen.Scope
		in         promptgen.GenerateInput
		wantStatus int
		wantCode   string
	}{
		{"blank topic", promptgen.Scope{}, promptgen.GenerateInput{Topic: "  ", Model: "chat-m"}, http.StatusBadRequest, "invalid_request"},
		{"unpriced model", promptgen.Scope{}, promptgen.GenerateInput{Topic: "任意", Model: "nope"}, http.StatusBadRequest, "model_not_priced"},
		{"call-track model", promptgen.Scope{}, promptgen.GenerateInput{Topic: "任意", Model: "img-m"}, http.StatusBadRequest, "model_not_priced"},
		{"oversized node id", promptgen.Scope{NodeID: strings.Repeat("x", 200)}, promptgen.GenerateInput{Topic: "任意", Model: "chat-m"}, http.StatusBadRequest, "invalid_request"},
		{"negative template id", promptgen.Scope{}, promptgen.GenerateInput{Topic: "任意", Model: "chat-m", TemplateID: -1}, http.StatusBadRequest, "invalid_request"},
		{"unknown template", promptgen.Scope{}, promptgen.GenerateInput{Topic: "任意", Model: "chat-m", TemplateID: 42}, http.StatusNotFound, "not_found"},
		{"disabled template", promptgen.Scope{}, promptgen.GenerateInput{Topic: "任意", Model: "chat-m", TemplateID: 2}, http.StatusBadRequest, "template_disabled"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gw := &stubGateway{content: "ok"}
			h := newCoreEnv(t, &countingCanvases{}, gw)
			_, err := h.GenerateText(context.Background(), gw, tc.scope, tc.in)
			assertAPIErr(t, err, tc.wantStatus, tc.wantCode)
			if len(gw.requests) != 0 {
				t.Errorf("gateway calls = %d, want 0 (校验不过不发起调用)", len(gw.requests))
			}
		})
	}
}

// TestCoreFunctionsMapGatewayFailureToUpstreamError 验证四个核心函数对网关
// 失败的映射与 JWT 面一致:502 upstream_error,文案即网关返回的原因。
func TestCoreFunctionsMapGatewayFailureToUpstreamError(t *testing.T) {
	cases := []struct {
		name string
		call func(h *promptgen.Handlers, gw promptgen.Gateway) error
	}{
		{"generate", func(h *promptgen.Handlers, gw promptgen.Gateway) error {
			_, err := h.GenerateText(context.Background(), gw, promptgen.Scope{},
				promptgen.GenerateInput{Topic: "任意", Model: "chat-m"})
			return err
		}},
		{"reverse", func(h *promptgen.Handlers, gw promptgen.Gateway) error {
			_, err := h.ReverseText(context.Background(), gw, promptgen.Scope{},
				promptgen.ReverseInput{VideoURL: "https://vendor.example.com/clip.mp4", Model: "chat-m"})
			return err
		}},
		{"analyze", func(h *promptgen.Handlers, gw promptgen.Gateway) error {
			_, err := h.AnalyzeText(context.Background(), gw, promptgen.Scope{},
				promptgen.AnalyzeInput{MediaURL: "https://vendor.example.com/clip.mp4", MediaKind: "video", Model: "chat-m"})
			return err
		}},
		{"translate", func(h *promptgen.Handlers, gw promptgen.Gateway) error {
			_, err := h.TranslateText(context.Background(), gw, promptgen.Scope{},
				promptgen.TranslateInput{Text: "Night falls", Model: "chat-m"})
			return err
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gw := &stubGateway{err: errors.New("gateway 402: 余额不足")}
			h := newCoreEnv(t, &countingCanvases{}, gw)
			err := tc.call(h, gw)
			e := assertAPIErr(t, err, http.StatusBadGateway, "upstream_error")
			if !strings.Contains(e.Message, "余额不足") {
				t.Errorf("message = %q, want the gateway reason carried", e.Message)
			}
		})
	}
}

// TestCoreFunctionsRefuseNilGateway 验证 gw 为 nil 的装配态拒绝与 JWT 面的
// requireGateway 同码同文案(503 gateway_unconfigured)。
func TestCoreFunctionsRefuseNilGateway(t *testing.T) {
	h := newCoreEnv(t, &countingCanvases{}, nil)
	_, err := h.GenerateText(context.Background(), nil, promptgen.Scope{},
		promptgen.GenerateInput{Topic: "任意", Model: "chat-m"})
	e := assertAPIErr(t, err, http.StatusServiceUnavailable, "gateway_unconfigured")
	if e.Message != "画布服务未配置网关服务 key(CANVAS_SERVICE_KEY),暂时不能生成" {
		t.Errorf("message = %q, want the requireGateway wording", e.Message)
	}
}

// TestTranslateTextRunsOnFreeScope 验证翻译走自由作用域:来源标记不带节点
// 分量(与 JWT 面同形,仅 canvas=0)。
func TestTranslateTextRunsOnFreeScope(t *testing.T) {
	gw := &stubGateway{content: "夜色缓落在林荫道"}
	h := newCoreEnv(t, &countingCanvases{}, gw)

	text, err := h.TranslateText(context.Background(), gw, promptgen.Scope{},
		promptgen.TranslateInput{Text: "Night falls slowly on the avenue", Model: "chat-m"})
	if err != nil {
		t.Fatalf("TranslateText: %v", err)
	}
	if text != "夜色缓落在林荫道" {
		t.Errorf("text = %q", text)
	}
	if got, want := gw.requests[0].Source, "canvas=0 gen=lyrics-translate"; got != want {
		t.Errorf("source = %q, want %q", got, want)
	}
}

// TestReverseAndAnalyzeMarkFreeScopeSources 验证反推/分析的自由作用域调用:
// 媒体地址透传、来源标记带 canvas=0 与节点分量。
func TestReverseAndAnalyzeMarkFreeScopeSources(t *testing.T) {
	t.Run("reverse", func(t *testing.T) {
		gw := &stubGateway{content: "a neon cyberpunk city at dusk"}
		h := newCoreEnv(t, &countingCanvases{}, gw)
		text, err := h.ReverseText(context.Background(), gw, promptgen.Scope{NodeID: "v-1"},
			promptgen.ReverseInput{VideoURL: "https://vendor.example.com/clip.mp4", Model: "chat-m"})
		if err != nil {
			t.Fatalf("ReverseText: %v", err)
		}
		if text != "a neon cyberpunk city at dusk" {
			t.Errorf("text = %q", text)
		}
		req := gw.requests[0]
		if req.VideoURL != "https://vendor.example.com/clip.mp4" {
			t.Errorf("video url = %q, want the passed address", req.VideoURL)
		}
		if got, want := req.Source, "canvas=0 node=v-1 gen=video-prompt"; got != want {
			t.Errorf("source = %q, want %q", got, want)
		}
	})

	t.Run("analyze image", func(t *testing.T) {
		gw := &stubGateway{content: "报告"}
		h := newCoreEnv(t, &countingCanvases{}, gw)
		text, err := h.AnalyzeText(context.Background(), gw, promptgen.Scope{NodeID: "a-1"},
			promptgen.AnalyzeInput{MediaURL: "https://vendor.example.com/pic.png", MediaKind: "image", Model: "chat-m"})
		if err != nil {
			t.Fatalf("AnalyzeText: %v", err)
		}
		if text != "报告" {
			t.Errorf("text = %q", text)
		}
		req := gw.requests[0]
		if req.ImageURL != "https://vendor.example.com/pic.png" || req.VideoURL != "" {
			t.Errorf("media urls = %q/%q, want the image riding as image_url", req.ImageURL, req.VideoURL)
		}
		if got, want := req.Source, "canvas=0 node=a-1 gen=analyze"; got != want {
			t.Errorf("source = %q, want %q", got, want)
		}
	})
}

// TestPromptCatalogJSONMatchesHandlerOutput 验证目录计算与 JWT 面应答逐字节
// 一致:gin 包装层只是把 PromptCatalog 的结果序列化。
func TestPromptCatalogJSONMatchesHandlerOutput(t *testing.T) {
	gin.SetMode(gin.TestMode)
	prices := fakePrices{byModel: map[string]pricing.Price{
		"chat-b":     {PublicModel: "chat-b", Unit: pricing.UnitToken, Capabilities: []string{"chat"}, Token: &pricing.TokenPrice{}},
		"chat-a":     {PublicModel: "chat-a", Unit: pricing.UnitToken, Capabilities: []string{"chat"}, Token: &pricing.TokenPrice{}},
		"bare-token": {PublicModel: "bare-token", Unit: pricing.UnitToken, Token: &pricing.TokenPrice{}},
		"img-m":      {PublicModel: "img-m", Unit: pricing.UnitCall, Call: &pricing.CallPrice{}},
	}}
	engine := gin.New()
	promptgen.RegisterModelRoutes(engine.Group("/prompt-models"),
		&promptgen.ModelHandlers{Prices: prices, Channels: fakeChannels{}})
	server := httptest.NewServer(engine)
	t.Cleanup(server.Close)

	res, err := http.Get(server.URL + "/prompt-models")
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	if res.StatusCode != http.StatusOK {
		t.Fatalf("status = %d body %s", res.StatusCode, body)
	}

	h := &promptgen.ModelHandlers{Prices: prices, Channels: fakeChannels{}}
	catalog, err := h.PromptCatalog(context.Background())
	if err != nil {
		t.Fatalf("PromptCatalog: %v", err)
	}
	raw, err := json.Marshal(catalog)
	if err != nil {
		t.Fatalf("marshal catalog: %v", err)
	}
	if string(raw) != string(body) {
		t.Errorf("catalog json = %s, want the handler body %s", raw, body)
	}
}

// TestTemplateCatalogJSONMatchesHandlerOutput 验证技能目录同款逐字节一致,
// 含空目录保持 [] 而非 null(非 nil 空切片纪律)。
func TestTemplateCatalogJSONMatchesHandlerOutput(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cases := []struct {
		name      string
		templates fakeTemplates
	}{
		{"non-empty", fakeTemplates{byID: map[int64]prompttemplate.Template{
			1: {ID: 1, Name: "文生图-中文", Description: "按主题写英文生图提示词", Template: "{topic}", Target: prompttemplate.TargetImage, Enabled: true},
			2: {ID: 2, Name: "已停用", Template: "{topic}", Enabled: false},
		}}},
		{"empty", fakeTemplates{byID: map[int64]prompttemplate.Template{}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			engine := gin.New()
			promptgen.RegisterCatalogRoutes(engine.Group("/prompt-templates"),
				&promptgen.CatalogHandlers{Templates: tc.templates})
			server := httptest.NewServer(engine)
			t.Cleanup(server.Close)

			res, err := http.Get(server.URL + "/prompt-templates")
			if err != nil {
				t.Fatalf("GET: %v", err)
			}
			defer res.Body.Close()
			body, err := io.ReadAll(res.Body)
			if err != nil {
				t.Fatalf("read body: %v", err)
			}

			h := &promptgen.CatalogHandlers{Templates: tc.templates}
			options, err := h.TemplateCatalog(context.Background())
			if err != nil {
				t.Fatalf("TemplateCatalog: %v", err)
			}
			raw, err := json.Marshal(options)
			if err != nil {
				t.Fatalf("marshal options: %v", err)
			}
			if want := `{"templates":` + string(raw) + `}`; string(body) != want {
				t.Errorf("handler body = %s, want %s", body, want)
			}
			if options == nil {
				t.Errorf("options = nil, want a non-nil slice (空目录序列化为 [])")
			}
		})
	}
}

// TestTemplateCatalogStoreFaultIsInternal 验证目录的 store 故障按 500 回答
// (与 JWT 面的 List 同文案)。
func TestTemplateCatalogStoreFaultIsInternal(t *testing.T) {
	h := &promptgen.CatalogHandlers{Templates: failingTemplates{}}
	_, err := h.TemplateCatalog(context.Background())
	assertAPIErr(t, err, http.StatusInternalServerError, "internal_error")
}

// failingTemplates 是 store 故障桩(ListEnabled 恒失败)。
type failingTemplates struct{}

func (failingTemplates) Get(_ context.Context, _ int64) (prompttemplate.Template, error) {
	return prompttemplate.Template{}, errors.New("db down")
}

func (failingTemplates) ListEnabled(_ context.Context) ([]prompttemplate.Template, error) {
	return nil, errors.New("db down")
}
