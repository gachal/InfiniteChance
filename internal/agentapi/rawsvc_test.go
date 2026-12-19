package agentapi

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

func TestRawChatForcesNonStreamAndCarriesCallerKey(t *testing.T) {
	env := newTestEnv(t)
	env.gw.set(http.MethodPost, "/v1/chat/completions", 200, `{"id":"chatcmpl-9","choices":[]}`)
	ctx := context.Background()

	got, err := env.svc.RawChat(ctx, env.caller, RawChatInput{Body: map[string]any{
		"model": "chat-model", "messages": []any{map[string]any{"role": "user", "content": "你好"}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != http.StatusOK || string(got.Body) != `{"id":"chatcmpl-9","choices":[]}` {
		t.Fatalf("RawResult = %+v", got)
	}
	h := env.gw.recorded()[0]
	if h.Path != "/v1/chat/completions" || h.Auth != "Bearer "+env.caller.Secret ||
		h.Source != "agent="+itoa(env.caller.Key.ID)+" via=raw" {
		t.Fatalf("hit = %+v", h)
	}
	if !strings.Contains(h.Body, `"stream":false`) || !strings.Contains(h.Body, "你好") {
		t.Fatalf("body = %s", h.Body)
	}

	_, err = env.svc.RawChat(ctx, env.caller, RawChatInput{Body: map[string]any{"stream": true}})
	wantErr(t, err, http.StatusBadRequest, "invalid_request")
	_, err = env.svc.RawChat(ctx, env.caller, RawChatInput{})
	wantErr(t, err, http.StatusBadRequest, "invalid_request")
	_, err = env.svc.RawImages(ctx, env.caller, RawImagesInput{})
	wantErr(t, err, http.StatusBadRequest, "invalid_request")
}

func TestRawVideosAndAudioRouteToGatewayEndpoints(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()

	if _, err := env.svc.RawVideos(ctx, env.caller, RawVideosInput{Action: "submit",
		Body: map[string]any{"model": "vid-model", "prompt": "p"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := env.svc.RawVideos(ctx, env.caller, RawVideosInput{Action: "get", TaskID: "vt_abc123"}); err != nil {
		t.Fatal(err)
	}
	if _, err := env.svc.RawVideos(ctx, env.caller, RawVideosInput{Action: "cancel", TaskID: "vt_abc123"}); err != nil {
		t.Fatal(err)
	}
	audio := []RawAudioInput{
		{Action: "speech", Body: map[string]any{"model": "speech-model", "text": "你好"}},
		{Action: "sfx", Body: map[string]any{"model": "sfx-model", "text": "雨声"}},
		{Action: "music_submit", Body: map[string]any{"model": "music-model", "prompt": "紧张"}},
		{Action: "music_get", ID: "mt_xyz"},
		{Action: "voice_create", Body: map[string]any{"channel_id": 1}},
		{Action: "voice_get", ID: "voice-1", Body: map[string]any{"channel_id": 1}},
		{Action: "voice_delete", ID: "voice-1", Body: map[string]any{"channel_id": 1}},
	}
	for _, in := range audio {
		if _, err := env.svc.RawAudio(ctx, env.caller, in); err != nil {
			t.Fatalf("%s: %v", in.Action, err)
		}
	}
	hits := env.gw.recorded()
	want := [][2]string{
		{"POST", "/v1/videos/generations"}, {"GET", "/v1/videos/tasks/vt_abc123"},
		{"POST", "/v1/videos/tasks/vt_abc123/cancel"},
		{"POST", "/v1/audio/speech"}, {"POST", "/v1/audio/sfx"}, {"POST", "/v1/audio/music"},
		{"GET", "/v1/audio/music/tasks/mt_xyz"}, {"POST", "/v1/audio/voices"},
		{"POST", "/v1/audio/voices/voice-1/query"}, {"DELETE", "/v1/audio/voices/voice-1"},
	}
	if len(hits) != len(want) {
		t.Fatalf("hits = %d, want %d", len(hits), len(want))
	}
	for i, w := range want {
		if hits[i].Method != w[0] || hits[i].Path != w[1] || hits[i].Auth != "Bearer "+env.caller.Secret {
			t.Fatalf("hit %d = %+v, want %v", i, hits[i], w)
		}
	}
	// 空应答包成 {}(204 一类的端点调用方不必判空)。
	if got, _ := env.svc.RawVideos(ctx, env.caller, RawVideosInput{Action: "get", TaskID: "vt_abc123"}); string(got.Body) != "{}" {
		t.Fatalf("空应答应包成 {}: %s", got.Body)
	}
}

func TestRawRejectsBadActionsAndIDs(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	_, err := env.svc.RawVideos(ctx, env.caller, RawVideosInput{Action: "nope"})
	wantErr(t, err, http.StatusBadRequest, "invalid_request")
	// id 进路径:目录穿越与分隔符一律拒。
	for _, bad := range []string{"", "../admin", "a/b", "vt x", "x;y"} {
		_, err := env.svc.RawVideos(ctx, env.caller, RawVideosInput{Action: "get", TaskID: bad})
		wantErr(t, err, http.StatusBadRequest, "invalid_request")
	}
	_, err = env.svc.RawVideos(ctx, env.caller, RawVideosInput{Action: "submit"})
	wantErr(t, err, http.StatusBadRequest, "invalid_request")
	_, err = env.svc.RawAudio(ctx, env.caller, RawAudioInput{Action: "explode"})
	wantErr(t, err, http.StatusBadRequest, "invalid_request")
	if len(env.gw.recorded()) != 0 {
		t.Fatal("被拒的请求不该打到网关")
	}
}

func TestRawReturnsGatewayErrorsVerbatim(t *testing.T) {
	env := newTestEnv(t)
	body := `{"error":{"message":"rate limited","type":"rate_limit","code":"rate_limit_exceeded"}}`
	env.gw.set(http.MethodPost, "/v1/images/generations", http.StatusTooManyRequests, body)
	got, err := env.svc.RawImages(context.Background(), env.caller, RawImagesInput{Body: map[string]any{"model": "img-model"}})
	if err != nil {
		t.Fatal(err)
	}
	// 网关的 4xx 是正常结果(status 如实带回),不作为错误上抛。
	if got.Status != http.StatusTooManyRequests || string(got.Body) != body {
		t.Fatalf("RawResult = %+v", got)
	}
}

func TestRawRefusesWithoutGateway(t *testing.T) {
	env := newTestEnv(t)
	bare := NewService(Deps{})
	_, err := bare.RawChat(context.Background(), env.caller, RawChatInput{Body: map[string]any{}})
	wantErr(t, err, http.StatusServiceUnavailable, "gateway_unconfigured")
}
