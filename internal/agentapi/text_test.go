package agentapi

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/gachal/InfiniteChance/internal/character"
	"github.com/gachal/InfiniteChance/internal/promptgen"
)

const chatOK = `{"id":"chatcmpl-1","object":"chat.completion","choices":[{"index":0,` +
	`"message":{"role":"assistant","content":"提示词结果"},"finish_reason":"stop"}],` +
	`"usage":{"prompt_tokens":10,"completion_tokens":5,"total_tokens":15}}`

func TestGeneratePromptCallsTheGatewayAsTheCaller(t *testing.T) {
	env := newTestEnv(t)
	seedCatalogs(t, env)
	env.gw.set(http.MethodPost, "/v1/chat/completions", 200, chatOK)
	ctx := context.Background()

	got, err := env.svc.GeneratePrompt(ctx, env.caller, TextScope{},
		promptgen.GenerateInput{Topic: "雨夜的城门", Model: "chat-model"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Text != "提示词结果" {
		t.Fatalf("text = %q", got.Text)
	}
	hits := env.gw.recorded()
	if len(hits) != 1 {
		t.Fatalf("hits = %+v", hits)
	}
	h := hits[0]
	if h.Auth != "Bearer "+env.caller.Secret {
		t.Fatalf("聊天应带调用方 key: %q", h.Auth)
	}
	wantSource := "agent=" + itoa(env.caller.Key.ID) + " canvas=0 gen=prompt via=agent"
	if h.Source != wantSource {
		t.Fatalf("source = %q, want %q", h.Source, wantSource)
	}
	if !strings.Contains(h.Body, "雨夜的城门") || !strings.Contains(h.Body, `"model":"chat-model"`) {
		t.Fatalf("请求体 = %s", h.Body)
	}
	// 明文 key 不得出现在任何应答里。
	if strings.Contains(mustJSON(t, got), env.caller.Secret) {
		t.Fatal("应答回显了明文 key")
	}
}

func TestTextToolsRespectScopeAndCharacterOwnership(t *testing.T) {
	env := newTestEnv(t)
	seedCatalogs(t, env)
	env.gw.set(http.MethodPost, "/v1/chat/completions", 200, chatOK)
	ctx := context.Background()
	ip, err := env.ips.CreateIP(ctx, "山海", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	ch, err := env.characters.CreateCharacter(ctx, ip.ID, character.CharacterInput{Name: "阿青", Detail: "黑发"})
	if err != nil {
		t.Fatal(err)
	}
	cv, err := env.canvases.Create(ctx, ip.ID, "第一集", []byte(`{}`), "story")
	if err != nil {
		t.Fatal(err)
	}

	// 画布作用域:IP 归属读画布,角色注入成立。
	got, err := env.svc.GeneratePrompt(ctx, env.caller, TextScope{CanvasID: cv.ID},
		promptgen.GenerateInput{Topic: "t", Model: "chat-model", CharacterIDs: []int64{ch.ID}})
	if err != nil {
		t.Fatalf("画布作用域 + 角色注入: %v", err)
	}
	if !strings.Contains(got.CharacterSection, "【角色设定】") || !strings.Contains(got.CharacterSection, "阿青") {
		t.Fatalf("character_section = %q", got.CharacterSection)
	}
	if !strings.Contains(env.gw.recorded()[0].Body, "阿青") {
		t.Fatal("角色设定段应随请求发给网关")
	}
	// 无画布作用域 + 显式 ip_id 同样成立。
	if _, err := env.svc.GeneratePrompt(ctx, env.caller, TextScope{IPID: ip.ID},
		promptgen.GenerateInput{Topic: "t", Model: "chat-model", CharacterIDs: []int64{ch.ID}}); err != nil {
		t.Fatalf("ip_id 作用域 + 角色注入: %v", err)
	}
	// 无画布作用域 + ip_id=0:角色归属对不上 → 与 JWT 面同一个 400;角色
	// 本身不存在才是 404。
	_, err = env.svc.GeneratePrompt(ctx, env.caller, TextScope{},
		promptgen.GenerateInput{Topic: "t", Model: "chat-model", CharacterIDs: []int64{ch.ID}})
	wantErr(t, err, http.StatusBadRequest, "character_ip_mismatch")
	_, err = env.svc.GeneratePrompt(ctx, env.caller, TextScope{},
		promptgen.GenerateInput{Topic: "t", Model: "chat-model", CharacterIDs: []int64{999}})
	wantErr(t, err, http.StatusNotFound, "character_not_found")
	// 不存在的画布 → 404 not_found。
	_, err = env.svc.GeneratePrompt(ctx, env.caller, TextScope{CanvasID: 999},
		promptgen.GenerateInput{Topic: "t", Model: "chat-model"})
	wantErr(t, err, http.StatusNotFound, "not_found")
}

func TestTextToolsPassGatewayFailuresThrough(t *testing.T) {
	env := newTestEnv(t)
	seedCatalogs(t, env)
	env.gw.set(http.MethodPost, "/v1/chat/completions", http.StatusTooManyRequests,
		`{"error":{"message":"额度不足","type":"insufficient_quota","code":"insufficient_quota"}}`)
	ctx := context.Background()

	_, err := env.svc.ReversePrompt(ctx, env.caller, TextScope{},
		promptgen.ReverseInput{VideoURL: "https://vendor/v.mp4", Model: "chat-model"})
	wantErr(t, err, http.StatusBadGateway, "upstream_error")

	// 入参校验仍是 JWT 面那一条链:data: URI 进不了网关媒体契约。
	env.gw.set(http.MethodPost, "/v1/chat/completions", 200, chatOK)
	_, err = env.svc.AnalyzeMedia(ctx, env.caller, TextScope{},
		promptgen.AnalyzeInput{MediaURL: "data:image/png;base64,AAAA", MediaKind: "image", Model: "chat-model"})
	wantErr(t, err, http.StatusBadRequest, "media_inline_unsupported")
	_, err = env.svc.TranslateLyrics(ctx, env.caller, promptgen.TranslateInput{Text: "  ", Model: "chat-model"})
	wantErr(t, err, http.StatusBadRequest, "invalid_request")

	got, err := env.svc.TranslateLyrics(ctx, env.caller, promptgen.TranslateInput{Text: "hello", Model: "chat-model"})
	if err != nil || got != "提示词结果" {
		t.Fatalf("TranslateLyrics = %q %v", got, err)
	}
	if src := env.gw.recorded()[1].Source; !strings.HasPrefix(src, "agent=") {
		t.Fatalf("source = %q", src)
	}
}

func TestTextToolsRefuseWithoutGateway(t *testing.T) {
	env := newTestEnv(t)
	seedCatalogs(t, env)
	bare := NewService(Deps{PromptAPI: env.svc.deps.PromptAPI, Canvases: env.canvases})
	_, err := bare.GeneratePrompt(context.Background(), env.caller, TextScope{},
		promptgen.GenerateInput{Topic: "t", Model: "chat-model"})
	wantErr(t, err, http.StatusServiceUnavailable, "gateway_unconfigured")
	_, err = bare.ReversePrompt(context.Background(), env.caller, TextScope{},
		promptgen.ReverseInput{VideoURL: "https://vendor/v.mp4", Model: "chat-model"})
	wantErr(t, err, http.StatusServiceUnavailable, "gateway_unconfigured")
}
