package relay_test

// 56 号票(网关 TTS 与音色定制面)的端到端测试:fake 百炼 TTS 上游**严格镜像
// 官方 schema**(Qwen-Audio-TTS HTTP API / 音色设计 API 参考 / 音色复刻
// HTTP API 参考,2026-12-19 逐字段核对)—— 定制端点按 input.action 分派
// create/query/delete_voice,合成端点参数全在 input 下;官方没定义的形状
// (扁平 action/mode、合成体顶层 parameters)回 400 InvalidParameter,应答按
// 厂商原形(创建不回 status、复刻详情不回 voice_id、usage 带 token 字段)。
// 验证四端点路由、钉单渠道不换道、校验链、账务时序(99 号票起台词合成
// 分字符轨与 token 轨)、query/delete 不计费不落用量行。共享 relay_test.go
// 的 MySQL 环境。

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"

	"github.com/gachal/InfiniteChance/internal/apikey"
	"github.com/gachal/InfiniteChance/internal/channel"
	"github.com/gachal/InfiniteChance/internal/pricing"
	"github.com/gachal/InfiniteChance/internal/usage"
)

const (
	testVoiceID  = "qwen-audio-3.1-tts-plus-vd-zn56-1234"
	testTTSModel = "qwen-audio-3.1-tts-plus"
	testTTSFlash = "qwen-audio-3.1-tts-flash"

	// noUsage 让假上游的合成应答不带 usage 对象(token 轨回退用例)。
	noUsage = "-"
)

// dashScopeInput is the vendor's input object across the two audio
// endpoints: customization reads action/target_model/prefix/…, Speech
// Synthesizer reads text/voice/format/sample_rate.
type dashScopeInput struct {
	Action        string   `json:"action"`
	TargetModel   string   `json:"target_model"`
	VoicePrompt   string   `json:"voice_prompt"`
	Audio         string   `json:"audio"`
	PreviewText   string   `json:"preview_text"`
	Prefix        string   `json:"prefix"`
	VoiceID       string   `json:"voice_id"`
	LanguageHints []string `json:"language_hints"`
	Text          string   `json:"text"`
	Voice         string   `json:"voice"`
	Instruction   string   `json:"instruction"`
	Format        string   `json:"format"`
	SampleRate    int64    `json:"sample_rate"`
}

// dashScopeBody is one whole request body: only model / input / parameters
// are defined by the official schema on these two endpoints.
type dashScopeBody struct {
	Model      string          `json:"model"`
	Input      *dashScopeInput `json:"input"`
	Parameters map[string]any  `json:"parameters"`
}

// fakeDashScopeTTS 是百炼音色定制/台词合成的同步面替身。请求头(Bearer、
// X-DashScope-Async 缺席)与最近请求体被留存供翻译断言;script 控制失败与
// 应答覆盖。
type fakeDashScopeTTS struct {
	server *httptest.Server
	mu     sync.Mutex

	voiceStatus string // query_voice 回的 status
	voiceBody   string // create 应答整体覆盖(空 = 按请求形状回官方原形)
	speechBody  string // speech 应答整体覆盖(空 = 正常 audio.url + usage)
	speechURL   string
	speechUsage string // usage 对象原文;noUsage = 不带 usage
	status      int    // 非 0 = 该状态码统一应答(错误体 code/message)
	errCode     string
	errMsg      string

	calls      int
	lastMethod string
	lastPath   string
	lastAuth   string
	lastAsync  string
	lastBody   []byte
}

func newFakeDashScopeTTS(t *testing.T) *fakeDashScopeTTS {
	t.Helper()
	v := &fakeDashScopeTTS{
		voiceStatus: "DEPLOYING",
		speechURL:   "https://oss-cn-beijing.aliyuncs.com/tts/out.wav",
		speechUsage: `{"input_tokens":11,"output_tokens":30,"total_tokens":41,"characters":21}`,
	}
	v.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		v.mu.Lock()
		defer v.mu.Unlock()
		raw, _ := io.ReadAll(r.Body)
		v.calls++
		v.lastMethod, v.lastPath = r.Method, r.URL.Path
		v.lastAuth = r.Header.Get("Authorization")
		v.lastAsync = r.Header.Get("X-DashScope-Async")
		v.lastBody = raw

		w.Header().Set("Content-Type", "application/json")
		if v.status != 0 {
			w.WriteHeader(v.status)
			fmt.Fprintf(w, `{"request_id":"rq-0","code":%q,"message":%q}`, v.errCode, v.errMsg)
			return
		}
		var body dashScopeBody
		_ = json.Unmarshal(raw, &body)

		invalid := func(msg string) {
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprintf(w, `{"request_id":"rq-0","code":"InvalidParameter","message":%q}`, msg)
		}
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if body.Input == nil {
			// 扁平体(56 号票首版形状)在这里落网:官方 schema 的业务字段全在
			// input 下,缺了它两个端点都是非法请求。
			invalid("input is required")
			return
		}
		if body.Model != "voice-enrollment" && r.URL.Path == "/api/v1/services/audio/tts/customization" {
			invalid("model must be voice-enrollment")
			return
		}
		in := body.Input
		switch r.URL.Path {
		case "/api/v1/services/audio/tts/customization":
			switch in.Action {
			case "create_voice":
				if in.TargetModel == "" || in.Prefix == "" || utf8.RuneCountInString(in.Prefix) > 10 {
					invalid("target_model and prefix are required (prefix <= 10 alphanumerics)")
					return
				}
				if in.VoicePrompt != "" { // 音色设计
					n := utf8.RuneCountInString(in.PreviewText)
					if n < 15 || n > 200 {
						invalid("preview_text must be 15-200 characters in voice design")
						return
					}
					if in.Audio != "" {
						invalid("voice design carries no audio")
						return
					}
				} else if in.Audio != "" { // 音色复刻
					if in.PreviewText != "" {
						invalid("voice clone carries no preview_text")
						return
					}
				} else {
					invalid("voice_prompt (design) or audio (clone) is required")
					return
				}
				if body.Parameters != nil && in.VoicePrompt == "" {
					invalid("clone carries no parameters")
					return
				}
				if in.VoicePrompt == "" {
					w.Write([]byte(orDefault(v.voiceBody,
						`{"request_id":"rq-1","output":{"voice_id":"`+testVoiceID+`"},"usage":{"count":1}}`)))
					return
				}
				w.Write([]byte(orDefault(v.voiceBody,
					`{"request_id":"rq-1","output":{"preview_audio":{"data":"QUFB","sample_rate":24000,"response_format":"wav"},`+
						`"target_model":"`+testTTSModel+`","voice_id":"`+testVoiceID+`"},"usage":{"count":1}}`)))
			case "query_voice":
				if in.VoiceID == "" {
					invalid("voice_id is required")
					return
				}
				// 复刻 API 的详情应答:不带 voice_id。
				fmt.Fprintf(w, `{"request_id":"rq-2","output":{"gmt_create":"2026-12-19 15:00:00","resource_link":"https://example.com/sample.wav",`+
					`"target_model":"%s","gmt_modified":"2026-12-19 15:00:00","status":%q},"usage":{"count":1}}`, testTTSModel, v.voiceStatus)
			case "delete_voice":
				if in.VoiceID == "" {
					invalid("voice_id is required")
					return
				}
				w.Write([]byte(`{"request_id":"rq-3","output":{},"usage":{"count":1}}`))
			default:
				invalid("unsupported action")
			}
		case "/api/v1/services/audio/tts/SpeechSynthesizer":
			if in.Text == "" || in.Voice == "" {
				invalid("text and voice are required")
				return
			}
			if body.Parameters != nil {
				// 官方合成端点没有顶层 parameters 段(56 号票首版把格式/
				// 采样率放在这里)。
				invalid("unknown parameter: parameters")
				return
			}
			if v.speechBody != "" {
				w.Write([]byte(v.speechBody))
				return
			}
			usage := ""
			if v.speechUsage != noUsage {
				usage = `,"usage":` + v.speechUsage
			}
			fmt.Fprintf(w, `{"request_id":"rq-4","output":{"audio":{"data":"","id":"audio_rv4","expires_at":1767000000,`+
				`"url":"%s"},"finish_reason":"stop"}%s}`, v.speechURL, usage)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(v.server.Close)
	return v
}

func orDefault(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

func (v *fakeDashScopeTTS) callCount() int {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.calls
}

func (v *fakeDashScopeTTS) last() (method, path, auth, async string, body []byte) {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.lastMethod, v.lastPath, v.lastAuth, v.lastAsync, v.lastBody
}

// script puts the vendor into a failure or success state.
func (v *fakeDashScopeTTS) script(status int, errCode, errMsg string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.status, v.errCode, v.errMsg = status, errCode, errMsg
}

// seedAudioChannel inserts one enabled dashscope channel with the audio
// capability and the TTS model mappings(定制键 + 字符轨 plus + token 轨 flash)。
func (e *relayEnv) seedAudioChannel(t *testing.T, name, baseURL string) channel.Channel {
	t.Helper()
	ch, err := e.stores.channels.Create(context.Background(), channel.Channel{
		Name: name, Type: channel.TypeDashScope, BaseURL: baseURL,
		APIKey: "sk-bailian-secret",
		ModelMap: map[string]string{
			"voice-enrollment": "voice-enrollment",
			testTTSModel:       testTTSModel,
			testTTSFlash:       testTTSFlash,
		},
		Capabilities: []channel.Capability{channel.CapAudio}, Enabled: true,
	})
	if err != nil {
		t.Fatalf("seed audio channel: %v", err)
	}
	return ch
}

// seedEnrollmentPrice writes the enrollment call-track price: 0.01 元/次.
func (e *relayEnv) seedEnrollmentPrice(t *testing.T) {
	t.Helper()
	if _, err := e.stores.prices.Upsert(context.Background(), pricing.Price{
		PublicModel: "voice-enrollment", Unit: pricing.UnitCall,
		Call: &pricing.CallPrice{CNYPerCallMicros: 10_000},
	}); err != nil {
		t.Fatalf("seed enrollment price: %v", err)
	}
}

// seedSpeechPrice writes the character-track price: 1.4 元/万字符.
func (e *relayEnv) seedSpeechPrice(t *testing.T) {
	t.Helper()
	if _, err := e.stores.prices.Upsert(context.Background(), pricing.Price{
		PublicModel: testTTSModel, Unit: pricing.UnitCharacter, Capabilities: []string{"audio"},
		Character: &pricing.CharacterPrice{CNYPer10KCharsMicros: 1_400_000},
	}); err != nil {
		t.Fatalf("seed speech price: %v", err)
	}
}

// seedFlashTokenPrice writes the token-track price of 99 号票:输入 1.5 /
// 输出 12 元每百万 Token(千问AI平台北京价),倍率 ×1。
func (e *relayEnv) seedFlashTokenPrice(t *testing.T) {
	t.Helper()
	if _, err := e.stores.prices.Upsert(context.Background(), pricing.Price{
		PublicModel: testTTSFlash, Unit: pricing.UnitToken, Capabilities: []string{"audio"},
		Token: &pricing.TokenPrice{InputMicrosPerMTokens: 1_500_000, OutputMicrosPerMTokens: 12_000_000, RatioMicros: 1_000_000},
	}); err != nil {
		t.Fatalf("seed flash token price: %v", err)
	}
}

func (e *relayEnv) postPath(t *testing.T, fullKey, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+fullKey)
	w := httptest.NewRecorder()
	e.engine.ServeHTTP(w, req)
	return w
}

func (e *relayEnv) deletePath(t *testing.T, fullKey, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodDelete, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+fullKey)
	w := httptest.NewRecorder()
	e.engine.ServeHTTP(w, req)
	return w
}

const designBody = `{"model":"voice-enrollment","target_model":"` + testTTSModel + `","mode":"design","channel_id":%d,` +
	`"voice_prompt":"低沉磁性青年男声","preview_text":"这一段台词用来试听音色的效果如何。","prefix":"zn56"}`

// TestRelayVoiceDesignCreateEndToEnd pins the create face: 校验通过 → 钉
// 渠道 → 次轨预扣 0.01 元 → 上游 create_voice(官方嵌套形状:input.action/
// target_model/voice_prompt/preview_text/prefix + 顶层 parameters,无 mode、
// 无 X-DashScope-Async 头)→ 应答归一出 status/format → 实结零差额落成功行。
func TestRelayVoiceDesignCreateEndToEnd(t *testing.T) {
	env := newRelayEnv(t, nil)
	vendor := newFakeDashScopeTTS(t)
	ch := env.seedAudioChannel(t, "bailian-audio", vendor.server.URL)
	key, full := env.seedKey(t, 5_000_000)
	env.seedEnrollmentPrice(t)

	w := env.postPath(t, full, "/v1/audio/voices", fmt.Sprintf(designBody, ch.ID))
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d body %s, want 200", w.Code, w.Body.String())
	}
	var got struct {
		VoiceID      string `json:"voice_id"`
		TargetModel  string `json:"target_model"`
		Status       string `json:"status"`
		PreviewAudio *struct {
			Data           string `json:"data"`
			SampleRate     int64  `json:"sample_rate"`
			Format         string `json:"format"`
			ResponseFormat string `json:"response_format"`
		} `json:"preview_audio"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatalf("response not JSON: %v (%s)", err, w.Body.String())
	}
	// 厂商创建应答不回 status:网关契约补 DEPLOYING;preview_audio 的
	// response_format 归一成网关名 format。
	if got.VoiceID != testVoiceID || got.TargetModel != testTTSModel || got.Status != "DEPLOYING" {
		t.Errorf("create response = %+v, want the normalized voice object", got)
	}
	if got.PreviewAudio == nil || got.PreviewAudio.SampleRate != 24000 || got.PreviewAudio.Format != "wav" {
		t.Errorf("preview_audio = %+v, want the base64 preview carried with format wav", got.PreviewAudio)
	}

	method, path, auth, async, body := vendor.last()
	if method != http.MethodPost || path != "/api/v1/services/audio/tts/customization" {
		t.Fatalf("upstream saw %s %s, want POST the customization path", method, path)
	}
	if async != "" {
		t.Errorf("X-DashScope-Async = %q, want absent on the sync audio face", async)
	}
	if auth != "Bearer sk-bailian-secret" {
		t.Errorf("auth = %q, want the channel's Bearer key", auth)
	}
	var sent struct {
		Model string `json:"model"`
		Input struct {
			Action        string   `json:"action"`
			TargetModel   string   `json:"target_model"`
			VoicePrompt   string   `json:"voice_prompt"`
			PreviewText   string   `json:"preview_text"`
			Prefix        string   `json:"prefix"`
			LanguageHints []string `json:"language_hints"`
		} `json:"input"`
		Parameters struct {
			SampleRate     int64  `json:"sample_rate"`
			ResponseFormat string `json:"response_format"`
		} `json:"parameters"`
		// 官方 schema 没有的顶层字段:一个都不该出现。
		Action     *string `json:"action"`
		Mode       *string `json:"mode"`
		ChannelID  *int64  `json:"channel_id"`
		PreviewRaw *string `json:"preview_text"`
	}
	if err := json.Unmarshal(body, &sent); err != nil {
		t.Fatalf("upstream body not JSON: %v (%s)", err, body)
	}
	if sent.Model != "voice-enrollment" || sent.Input.Action != "create_voice" ||
		sent.Input.TargetModel != testTTSModel || sent.Input.VoicePrompt != "低沉磁性青年男声" || sent.Input.Prefix != "zn56" {
		t.Errorf("upstream body = %s, want the nested create_voice translation", body)
	}
	if n := utf8.RuneCountInString(sent.Input.PreviewText); n < 15 || n > 200 {
		t.Errorf("input.preview_text = %q (%d runes), want the 15-200 preview text forwarded", sent.Input.PreviewText, n)
	}
	if len(sent.Input.LanguageHints) != 1 || sent.Input.LanguageHints[0] != "zh" {
		t.Errorf("input.language_hints = %v, want [zh]", sent.Input.LanguageHints)
	}
	if sent.Parameters.SampleRate != 24000 || sent.Parameters.ResponseFormat != "wav" {
		t.Errorf("parameters = %+v, want the WAV 24kHz preview audio config", sent.Parameters)
	}
	if sent.Action != nil || sent.Mode != nil || sent.ChannelID != nil || sent.PreviewRaw != nil {
		t.Errorf("upstream body = %s, want no top-level action/mode/preview_text and no channel_id", body)
	}

	// 账务:预扣 0.01 元即实结(零差额无 settle 流水),落 call 轨成功行。
	if balance := env.balanceOf(t, key.ID); balance != 5_000_000-10_000 {
		t.Errorf("balance = %d, want the 0.01 yuan enrollment charge held", balance)
	}
	entries := env.quotaLog(t, key.ID)
	if len(entries) != 2 || entries[0].Reason != "estimate" || entries[1].Reason != "initial" {
		t.Fatalf("ledger = %+v, want initial + estimate only", entries)
	}
	rows := env.usageRows(t)
	if len(rows) != 1 {
		t.Fatalf("usage rows = %d, want 1", len(rows))
	}
	if row := rows[0]; row.Unit != "call" || row.Status != usage.StatusSuccess || row.ChargeMicros != 10_000 ||
		row.ChannelID != ch.ID {
		t.Errorf("usage row = %+v, want a call-track success row on the pinned channel", row)
	}
}

// TestRelayVoiceCreateAutoPrefix:「prefix 缺省自动生成」—— 不传 prefix
// 时上游体 input 里带一个 ≤10 位字母数字的缺省值。
func TestRelayVoiceCreateAutoPrefix(t *testing.T) {
	env := newRelayEnv(t, nil)
	vendor := newFakeDashScopeTTS(t)
	ch := env.seedAudioChannel(t, "bailian-audio", vendor.server.URL)
	_, full := env.seedKey(t, 5_000_000)
	env.seedEnrollmentPrice(t)

	body := fmt.Sprintf(`{"model":"voice-enrollment","target_model":"%s","mode":"clone","channel_id":%d,`+
		`"audio":"https://example.com/sample.wav","preview_text":"这一段台词用来试听音色的效果如何。"}`, testTTSModel, ch.ID)
	w := env.postPath(t, full, "/v1/audio/voices", body)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d body %s, want 200", w.Code, w.Body.String())
	}
	_, _, _, _, up := vendor.last()
	var sent dashScopeBody
	if err := json.Unmarshal(up, &sent); err != nil {
		t.Fatalf("upstream body not JSON: %v", err)
	}
	if sent.Input == nil {
		t.Fatalf("upstream body = %s, want a nested input object", up)
	}
	if n := len([]rune(sent.Input.Prefix)); n < 1 || n > 10 || strings.TrimSpace(sent.Input.Prefix) == "" {
		t.Errorf("auto prefix = %q, want 1..10 alphanumerics", sent.Input.Prefix)
	}
	for _, r := range sent.Input.Prefix {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9') {
			t.Errorf("auto prefix %q carries a non-alphanumeric rune", sent.Input.Prefix)
		}
	}
}

// TestRelayVoiceCloneCreateEndToEnd pins the clone face against the official
// 复刻 schema:上游体 input 只有 action/target_model/prefix/audio —— 调用方
// 传了 preview_text 也不转发(复刻 schema 无此字段),不带 voice_prompt 与
// 顶层 parameters;厂商创建应答只有 voice_id,网关归一补 status=DEPLOYING 与
// target_model。preview_text 省略同样放行(复刻模式下它是可选项)。
func TestRelayVoiceCloneCreateEndToEnd(t *testing.T) {
	env := newRelayEnv(t, nil)
	vendor := newFakeDashScopeTTS(t)
	ch := env.seedAudioChannel(t, "bailian-audio", vendor.server.URL)
	key, full := env.seedKey(t, 5_000_000)
	env.seedEnrollmentPrice(t)

	clone := func(extra string) string {
		return fmt.Sprintf(`{"model":"voice-enrollment","target_model":"%s","mode":"clone","channel_id":%d,`+
			`"audio":"https://example.com/sample.wav","prefix":"zn99"%s}`, testTTSModel, ch.ID, extra)
	}
	for _, tc := range []struct {
		name  string
		extra string
	}{
		{"with a stray preview_text", `,"preview_text":"这一段台词用来试听音色的效果如何。"`},
		{"without preview_text", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := env.postPath(t, full, "/v1/audio/voices", clone(tc.extra))
			if w.Code != http.StatusOK {
				t.Fatalf("status = %d body %s, want 200", w.Code, w.Body.String())
			}
			var got struct {
				VoiceID      string          `json:"voice_id"`
				TargetModel  string          `json:"target_model"`
				Status       string          `json:"status"`
				PreviewAudio json.RawMessage `json:"preview_audio"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
				t.Fatalf("response not JSON: %v (%s)", err, w.Body.String())
			}
			if got.VoiceID != testVoiceID || got.TargetModel != testTTSModel || got.Status != "DEPLOYING" {
				t.Errorf("clone response = %s, want voice_id + backfilled target_model + status DEPLOYING", w.Body.String())
			}
			if got.PreviewAudio != nil {
				t.Errorf("clone response = %s, want no preview_audio (复刻创建不产预览音频)", w.Body.String())
			}
			_, _, _, _, up := vendor.last()
			var sent dashScopeBody
			if err := json.Unmarshal(up, &sent); err != nil || sent.Input == nil {
				t.Fatalf("upstream body not JSON: %v (%s)", err, up)
			}
			in := sent.Input
			if in.Action != "create_voice" || in.TargetModel != testTTSModel || in.Prefix != "zn99" ||
				in.Audio != "https://example.com/sample.wav" {
				t.Errorf("upstream input = %+v, want the clone create_voice translation", in)
			}
			if in.PreviewText != "" || in.VoicePrompt != "" || in.LanguageHints != nil || sent.Parameters != nil {
				t.Errorf("upstream body = %s, want clone without preview_text/voice_prompt/language_hints/parameters", up)
			}
		})
	}

	// 两次创建各收一次 enrollment 费(预扣即实结)。
	if balance := env.balanceOf(t, key.ID); balance != 5_000_000-2*10_000 {
		t.Errorf("balance = %d, want two enrollment charges held", balance)
	}
}

// TestRelayVoiceValidation walks the 校验链:每个拒绝都在拨上游之前发生,
// 各给明确 OpenAI error code。
func TestRelayVoiceValidation(t *testing.T) {
	env := newRelayEnv(t, nil)
	vendor := newFakeDashScopeTTS(t)
	ch := env.seedAudioChannel(t, "bailian-audio", vendor.server.URL)
	disabled, err := env.stores.channels.Create(context.Background(), channel.Channel{
		Name: "off", Type: channel.TypeDashScope, BaseURL: vendor.server.URL,
		APIKey: "k", ModelMap: map[string]string{"voice-enrollment": "voice-enrollment"},
		Capabilities: []channel.Capability{channel.CapAudio}, Enabled: false,
	})
	if err != nil {
		t.Fatalf("seed disabled channel: %v", err)
	}
	chatOnly, err := env.stores.channels.Create(context.Background(), channel.Channel{
		Name: "chat-only", Type: channel.TypeDashScope, BaseURL: vendor.server.URL,
		APIKey: "k", ModelMap: map[string]string{"voice-enrollment": "voice-enrollment"},
		Capabilities: nil, Enabled: true, // nil = 历史行,仅 chat
	})
	if err != nil {
		t.Fatalf("seed chat-only channel: %v", err)
	}
	_, full := env.seedKey(t, 5_000_000)
	env.seedEnrollmentPrice(t)

	for _, tc := range []struct {
		name       string
		body       string
		wantStatus int
		wantCode   string
	}{
		{"missing model", `{"mode":"design","channel_id":1,"voice_prompt":"x","preview_text":"这一段台词用来试听音色的效果如何。"}`, 400, "missing_model"},
		{"missing channel_id", `{"model":"voice-enrollment","mode":"design","voice_prompt":"低沉磁性男声","preview_text":"这一段台词用来试听音色的效果如何。"}`, 400, "invalid_request"},
		{"unknown channel", `{"model":"voice-enrollment","target_model":"` + testTTSModel + `","mode":"design","channel_id":9999,"voice_prompt":"低沉磁性男声","preview_text":"这一段台词用来试听音色的效果如何。"}`, 404, "channel_not_found"},
		{"disabled channel", fmt.Sprintf(`{"model":"voice-enrollment","target_model":"%s","mode":"design","channel_id":%d,"voice_prompt":"低沉磁性男声","preview_text":"这一段台词用来试听音色的效果如何。"}`, testTTSModel, disabled.ID), 503, "model_unavailable"},
		{"channel without audio capability", fmt.Sprintf(`{"model":"voice-enrollment","target_model":"%s","mode":"design","channel_id":%d,"voice_prompt":"低沉磁性男声","preview_text":"这一段台词用来试听音色的效果如何。"}`, testTTSModel, chatOnly.ID), 400, "invalid_request"},
		{"model not mapped on channel", fmt.Sprintf(`{"model":"other-tts","target_model":"%s","mode":"design","channel_id":%d,"voice_prompt":"低沉磁性男声","preview_text":"这一段台词用来试听音色的效果如何。"}`, testTTSModel, ch.ID), 404, "model_not_found"},
		{"bad mode", fmt.Sprintf(`{"model":"voice-enrollment","mode":"speak","channel_id":%d,"voice_prompt":"低沉磁性男声","preview_text":"这一段台词用来试听音色的效果如何。"}`, ch.ID), 400, "invalid_request"},
		{"design without voice_prompt", fmt.Sprintf(`{"model":"voice-enrollment","mode":"design","channel_id":%d,"preview_text":"这一段台词用来试听音色的效果如何。"}`, ch.ID), 400, "invalid_request"},
		{"design with a clone audio", fmt.Sprintf(`{"model":"voice-enrollment","mode":"design","channel_id":%d,"voice_prompt":"低沉磁性男声","audio":"https://example.com/s.wav","preview_text":"这一段台词用来试听音色的效果如何。"}`, ch.ID), 400, "invalid_request"},
		{"design without preview_text", fmt.Sprintf(`{"model":"voice-enrollment","target_model":"%s","mode":"design","channel_id":%d,"voice_prompt":"低沉磁性男声"}`, testTTSModel, ch.ID), 400, "invalid_request"},
		{"clone without audio", fmt.Sprintf(`{"model":"voice-enrollment","mode":"clone","channel_id":%d,"preview_text":"这一段台词用来试听音色的效果如何。"}`, ch.ID), 400, "invalid_request"},
		{"clone with inline data uri", fmt.Sprintf(`{"model":"voice-enrollment","target_model":"%s","mode":"clone","channel_id":%d,"audio":"data:audio/wav;base64,AAAA","preview_text":"这一段台词用来试听音色的效果如何。"}`, testTTSModel, ch.ID), 400, "audio_inline_unsupported"},
		{"clone with non-http url", fmt.Sprintf(`{"model":"voice-enrollment","mode":"clone","channel_id":%d,"audio":"ftp://example.com/s.wav","preview_text":"这一段台词用来试听音色的效果如何。"}`, ch.ID), 400, "invalid_request"},
		{"preview_text too short", fmt.Sprintf(`{"model":"voice-enrollment","mode":"design","channel_id":%d,"voice_prompt":"低沉磁性男声","preview_text":"太短了"}`, ch.ID), 400, "invalid_request"},
		{"preview_text too long", fmt.Sprintf(`{"model":"voice-enrollment","mode":"design","channel_id":%d,"voice_prompt":"低沉磁性男声","preview_text":"%s"}`, ch.ID, strings.Repeat("长", 201)), 400, "invalid_request"},
		{"voice_prompt over 500", fmt.Sprintf(`{"model":"voice-enrollment","mode":"design","channel_id":%d,"voice_prompt":"%s","preview_text":"这一段台词用来试听音色的效果如何。"}`, ch.ID, strings.Repeat("描", 501)), 400, "invalid_request"},
		{"prefix too long", fmt.Sprintf(`{"model":"voice-enrollment","mode":"design","channel_id":%d,"voice_prompt":"低沉磁性男声","preview_text":"这一段台词用来试听音色的效果如何。","prefix":"%s"}`, ch.ID, strings.Repeat("a", 11)), 400, "invalid_request"},
		{"prefix non-alphanumeric", fmt.Sprintf(`{"model":"voice-enrollment","mode":"design","channel_id":%d,"voice_prompt":"低沉磁性男声","preview_text":"这一段台词用来试听音色的效果如何。","prefix":"zn-56"}`, ch.ID), 400, "invalid_request"},
		{"unpriced enrollment", `{"model":"voice-enrollment","target_model":"` + testTTSModel + `","mode":"design","channel_id":9999,"voice_prompt":"低沉磁性男声","preview_text":"这一段台词用来试听音色的效果如何。"}`, 404, "channel_not_found"},
		{"not json", `{invalid`, 400, "invalid_request"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := env.postPath(t, full, "/v1/audio/voices", tc.body)
			if w.Code != tc.wantStatus {
				t.Fatalf("status = %d body %s, want %d", w.Code, w.Body.String(), tc.wantStatus)
			}
			eb := decodeOpenAIError(t, w.Body.Bytes())
			if eb.Error.Code != tc.wantCode || eb.Error.Param != nil {
				t.Errorf("error object = %+v, want code %s", eb.Error, tc.wantCode)
			}
		})
	}

	// 未配价的 enrollment(渠道映射了但没有价格行)同样 model_not_priced。
	unpriced, err := env.stores.channels.Create(context.Background(), channel.Channel{
		Name: "unpriced", Type: channel.TypeDashScope, BaseURL: vendor.server.URL,
		APIKey: "k", ModelMap: map[string]string{"no-price-voice": "voice-enrollment"},
		Capabilities: []channel.Capability{channel.CapAudio}, Enabled: true,
	})
	if err != nil {
		t.Fatalf("seed unpriced channel: %v", err)
	}
	w := env.postPath(t, full, "/v1/audio/voices", fmt.Sprintf(`{"model":"no-price-voice","target_model":"%s","mode":"design","channel_id":%d,"voice_prompt":"低沉磁性男声","preview_text":"这一段台词用来试听音色的效果如何。"}`, testTTSModel, unpriced.ID))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("unpriced status = %d body %s, want 400", w.Code, w.Body.String())
	}
	if eb := decodeOpenAIError(t, w.Body.Bytes()); eb.Error.Code != "model_not_priced" {
		t.Errorf("unpriced code = %q, want model_not_priced", eb.Error.Code)
	}

	// 轨道不匹配:enrollment 配成字符轨 → model_not_priced。
	if _, err := env.stores.prices.Upsert(context.Background(), pricing.Price{
		PublicModel: "char-priced-voice", Unit: pricing.UnitCharacter,
		Character: &pricing.CharacterPrice{CNYPer10KCharsMicros: 1_400_000},
	}); err != nil {
		t.Fatalf("seed character price: %v", err)
	}
	charCh, err := env.stores.channels.Create(context.Background(), channel.Channel{
		Name: "char-priced", Type: channel.TypeDashScope, BaseURL: vendor.server.URL,
		APIKey: "k", ModelMap: map[string]string{"char-priced-voice": "voice-enrollment"},
		Capabilities: []channel.Capability{channel.CapAudio}, Enabled: true,
	})
	if err != nil {
		t.Fatalf("seed char-priced channel: %v", err)
	}
	w = env.postPath(t, full, "/v1/audio/voices", fmt.Sprintf(`{"model":"char-priced-voice","target_model":"%s","mode":"design","channel_id":%d,"voice_prompt":"低沉磁性男声","preview_text":"这一段台词用来试听音色的效果如何。"}`, testTTSModel, charCh.ID))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("wrong-track status = %d body %s, want 400", w.Code, w.Body.String())
	}
	if eb := decodeOpenAIError(t, w.Body.Bytes()); eb.Error.Code != "model_not_priced" {
		t.Errorf("wrong-track code = %q, want model_not_priced", eb.Error.Code)
	}

	// 全部拒绝:上游零调用,余额与用量零痕迹。
	if vendor.callCount() != 0 {
		t.Errorf("upstream called %d times, want 0", vendor.callCount())
	}
}

// TestRelayVoiceUpstreamFailureRefundsAndBreaks:钉单渠道不换道 —— 上游
// 临时失败记熔断账并直接失败(预扣原退 + upstream_error 留痕透传);连续
// 失败达阈值后电路打开,后续请求 503 且不再拨上游。
func TestRelayVoiceUpstreamFailureRefundsAndBreaks(t *testing.T) {
	env := newRelayEnv(t, nil)
	vendor := newFakeDashScopeTTS(t)
	vendor.script(http.StatusInternalServerError, "InternalError", "upstream exploded")
	ch := env.seedAudioChannel(t, "bailian-audio", vendor.server.URL)
	key, full := env.seedKey(t, 5_000_000)
	env.seedEnrollmentPrice(t)

	for i := 0; i < 3; i++ {
		w := env.postPath(t, full, "/v1/audio/voices", fmt.Sprintf(designBody, ch.ID))
		if w.Code != http.StatusInternalServerError {
			t.Fatalf("attempt %d status = %d body %s, want upstream 500 passthrough", i, w.Code, w.Body.String())
		}
		eb := decodeOpenAIError(t, w.Body.Bytes())
		if eb.Error.Code != "upstream_error" || !strings.Contains(eb.Error.Message, "upstream exploded") {
			t.Errorf("attempt %d error = %+v, want upstream_error carrying the vendor message", i, eb.Error)
		}
	}
	if balance := env.balanceOf(t, key.ID); balance != 5_000_000 {
		t.Errorf("balance = %d, want fully refunded after 3 failures", balance)
	}
	rows := env.usageRows(t)
	if len(rows) != 3 {
		t.Fatalf("usage rows = %d, want one per failed attempt", len(rows))
	}
	for _, row := range rows {
		if row.Status != usage.StatusUpstreamError || row.ChargeMicros != 0 ||
			!strings.Contains(row.UpstreamError, "upstream exploded") {
			t.Errorf("failure trail = %+v, want upstream_error with vendor summary and zero charge", row)
		}
	}

	// 阈值(3)已到:第 4 笔 503 拒之门外,不拨上游、不动账、不落行。
	w := env.postPath(t, full, "/v1/audio/voices", fmt.Sprintf(designBody, ch.ID))
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("circuit-open status = %d body %s, want 503", w.Code, w.Body.String())
	}
	if eb := decodeOpenAIError(t, w.Body.Bytes()); eb.Error.Code != "model_unavailable" {
		t.Errorf("circuit-open code = %q, want model_unavailable", eb.Error.Code)
	}
	if vendor.callCount() != 3 {
		t.Errorf("upstream calls = %d, want exactly 3 (the 4th never dials)", vendor.callCount())
	}
	if rows2 := env.usageRows(t); len(rows2) != 3 {
		t.Errorf("usage rows = %d, want still 3", len(rows2))
	}
	if entries := env.quotaLog(t, key.ID); len(entries) != 7 { // initial + 3×(estimate + refund)
		t.Errorf("ledger = %d entries, want initial + 3×(estimate, refund)", len(entries))
	}
}

// TestRelayVoiceUpstream4xxPassesThroughWithoutBreaker:上游 4xx 是请求侧
// 问题 —— 透传状态与摘要、退款留痕,不记熔断账(下一笔照常拨上游)。
func TestRelayVoiceUpstream4xxPassesThroughWithoutBreaker(t *testing.T) {
	env := newRelayEnv(t, nil)
	vendor := newFakeDashScopeTTS(t)
	vendor.script(http.StatusBadRequest, "InvalidParameter", "sensitive description rejected")
	ch := env.seedAudioChannel(t, "bailian-audio", vendor.server.URL)
	key, full := env.seedKey(t, 5_000_000)
	env.seedEnrollmentPrice(t)

	w := env.postPath(t, full, "/v1/audio/voices", fmt.Sprintf(designBody, ch.ID))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d body %s, want upstream 400 passthrough", w.Code, w.Body.String())
	}
	eb := decodeOpenAIError(t, w.Body.Bytes())
	if eb.Error.Code != "upstream_error" || !strings.Contains(eb.Error.Message, "sensitive description rejected") {
		t.Errorf("error = %+v, want upstream_error with the vendor message", eb.Error)
	}
	if balance := env.balanceOf(t, key.ID); balance != 5_000_000 {
		t.Errorf("balance = %d, want fully refunded", balance)
	}

	// 不记熔断账:厂商恢复后下一笔照常拨通。
	vendor.script(0, "", "")
	w = env.postPath(t, full, "/v1/audio/voices", fmt.Sprintf(designBody, ch.ID))
	if w.Code != http.StatusOK {
		t.Fatalf("status after recovery = %d body %s, want 200 (4xx never opened the circuit)", w.Code, w.Body.String())
	}
	if balance := env.balanceOf(t, key.ID); balance != 5_000_000-10_000 {
		t.Errorf("balance = %d, want one settled enrollment charge", balance)
	}
}

// TestRelaySpeechEndToEnd pins the speech face on the character track:
// 字符数服务端自算 (text+instruction,汉字与全角计 2)、预扣即实结、usage 行
// 量列存字符数、快照带 request.chars 与单价;上游体是官方 input 单段形状
// (format/sample_rate/language_hints 都在 input 下,无顶层 parameters);上游
// usage 随行透传(对账用,不改账)。
func TestRelaySpeechEndToEnd(t *testing.T) {
	env := newRelayEnv(t, nil)
	vendor := newFakeDashScopeTTS(t)
	ch := env.seedAudioChannel(t, "bailian-audio", vendor.server.URL)
	key, full := env.seedKey(t, 5_000_000)
	env.seedSpeechPrice(t)

	// text「你好,世界」= 4 汉字×2 + 全角逗×2 = 10;instruction「带笑意」
	// = 3×2 = 6;合计 16 字符 → ⌈16 × 1.4 元 / 10000⌉ = 2240 micros。
	body := fmt.Sprintf(`{"model":%q,"voice":%q,"text":"你好\uFF0C世界","instruction":"带笑意","channel_id":%d}`,
		testTTSModel, testVoiceID, ch.ID)
	w := env.postPath(t, full, "/v1/audio/speech", body)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d body %s, want 200", w.Code, w.Body.String())
	}
	var got struct {
		Audio struct {
			URL string `json:"url"`
		} `json:"audio"`
		Usage struct {
			Chars        int64 `json:"chars"`
			InputTokens  int64 `json:"input_tokens"`
			OutputTokens int64 `json:"output_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatalf("response not JSON: %v (%s)", err, w.Body.String())
	}
	// chars 是服务端计费口径;token 字段是上游原样回报(plus 也回)。
	if got.Audio.URL == "" || got.Usage.Chars != 16 || got.Usage.InputTokens != 11 || got.Usage.OutputTokens != 30 {
		t.Fatalf("response = %s, want {audio:{url}, usage:{chars:16, input_tokens:11, output_tokens:30}}", w.Body.String())
	}

	method, path, auth, async, up := vendor.last()
	if method != http.MethodPost || path != "/api/v1/services/audio/tts/SpeechSynthesizer" {
		t.Fatalf("upstream saw %s %s, want POST the SpeechSynthesizer path", method, path)
	}
	if async != "" {
		t.Errorf("X-DashScope-Async = %q, want absent (同步面)", async)
	}
	if auth != "Bearer sk-bailian-secret" {
		t.Errorf("auth = %q, want the channel's Bearer key", auth)
	}
	var sent struct {
		Model string `json:"model"`
		Input struct {
			Text          string   `json:"text"`
			Voice         string   `json:"voice"`
			Instruction   string   `json:"instruction"`
			LanguageHints []string `json:"language_hints"`
			Format        string   `json:"format"`
			SampleRate    int64    `json:"sample_rate"`
		} `json:"input"`
		Parameters json.RawMessage `json:"parameters"`
		ChannelID  *int64          `json:"channel_id"`
	}
	if err := json.Unmarshal(up, &sent); err != nil {
		t.Fatalf("upstream body not JSON: %v (%s)", err, up)
	}
	if sent.Model != testTTSModel || sent.Input.Text != "你好\uFF0C世界" || sent.Input.Voice != testVoiceID ||
		sent.Input.Instruction != "带笑意" {
		t.Errorf("upstream body = %s, want the input translation", up)
	}
	if len(sent.Input.LanguageHints) != 1 || sent.Input.LanguageHints[0] != "zh" {
		t.Errorf("input.language_hints = %v, want [zh]", sent.Input.LanguageHints)
	}
	if sent.Input.Format != "wav" || sent.Input.SampleRate != 24000 {
		t.Errorf("input.format/sample_rate = %q/%d, want wav/24000 (官方:参数在 input 下)", sent.Input.Format, sent.Input.SampleRate)
	}
	if len(sent.Parameters) != 0 {
		t.Errorf("upstream body = %s, want no top-level parameters (官方合成端点没有这一段)", up)
	}
	if sent.ChannelID != nil {
		t.Errorf("upstream body = %s, want channel_id stripped", up)
	}

	// 账务:预扣即实结(2240 micros,零差额无 settle 流水)—— 字符轨的收费
	// 不看上游 usage(口径放宽另票),上游实报的 characters 只进快照对账。
	if balance := env.balanceOf(t, key.ID); balance != 5_000_000-2240 {
		t.Errorf("balance = %d, want 2240 micros charged (16 chars at 1.4/万)", balance)
	}
	entries := env.quotaLog(t, key.ID)
	if len(entries) != 2 || entries[0].Reason != "estimate" || entries[1].Reason != "initial" {
		t.Fatalf("ledger = %+v, want initial + estimate only", entries)
	}
	rows := env.usageRows(t)
	if len(rows) != 1 {
		t.Fatalf("usage rows = %d, want 1", len(rows))
	}
	row := rows[0]
	if row.Unit != "character" || row.CompletionTokens != 16 || row.ChargeMicros != 2240 ||
		row.Status != usage.StatusSuccess || row.ChannelID != ch.ID {
		t.Errorf("usage row = %+v, want a character-track success row with 16 billed chars", row)
	}
	var snapshot struct {
		Unit      string `json:"unit"`
		Character *struct {
			CNYPer10KCharsMicros int64 `json:"cny_per_10k_chars_micros"`
		} `json:"character"`
		Request struct {
			Chars int64 `json:"chars"`
		} `json:"request"`
		Settle *struct {
			UpstreamChars int64  `json:"upstream_chars"`
			Note          string `json:"note"`
		} `json:"settle"`
	}
	if err := json.Unmarshal(row.PriceSnapshot, &snapshot); err != nil {
		t.Fatalf("snapshot not JSON: %v (%s)", err, row.PriceSnapshot)
	}
	if snapshot.Unit != "character" || snapshot.Request.Chars != 16 ||
		snapshot.Character == nil || snapshot.Character.CNYPer10KCharsMicros != 1_400_000 {
		t.Errorf("snapshot = %s, want the character snapshot with request.chars 16", row.PriceSnapshot)
	}
	// 上游实报值原样入快照(假上游按官方样例回 21),只记不扣。
	if snapshot.Settle == nil || snapshot.Settle.UpstreamChars != 21 || snapshot.Settle.Note != "" {
		t.Errorf("snapshot.settle = %+v, want upstream_chars 21 recorded for reconciliation", snapshot.Settle)
	}
}

// flashSpeak builds one flash synthesis body:「你好」两个汉字、无指令 ——
// token 轨预扣估算 = 输入 2×2 = 4 token × 1.5 元/百万 + 输出 2×6 = 12 token
// × 12 元/百万 = 6 + 144 = 150 micros(99 号票)。
func flashSpeak(channelID int64) string {
	return fmt.Sprintf(`{"model":%q,"voice":"longanhuan_v3.1","text":"你好","channel_id":%d}`, testTTSFlash, channelID)
}

const flashReserve = 150

// setUsage scripts the vendor's usage object(原文;noUsage = 不带)。
func (v *fakeDashScopeTTS) setUsage(raw string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.speechUsage = raw
}

// speechUsageRow decodes the usage object of one speech response.
func speechUsageRow(t *testing.T, body []byte) (audioURL string, usage map[string]any) {
	t.Helper()
	var got struct {
		Audio *struct {
			URL string `json:"url"`
		} `json:"audio"`
		Usage map[string]any `json:"usage"`
	}
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatalf("response not JSON: %v (%s)", err, body)
	}
	if got.Audio != nil {
		audioURL = got.Audio.URL
	}
	return audioURL, got.Usage
}

// ledgerCounts tallies the quota log by reason.
func ledgerCounts(entries []apikey.QuotaEntry) map[string]int {
	counts := map[string]int{}
	for _, e := range entries {
		counts[e.Reason]++
	}
	return counts
}

// speechSnapView is a speech usage row's snapshot as the tests read it:
// 单价、请求事实(字符数与 token 轨估算)与结算事实(上游实报与注记)。
type speechSnapView struct {
	Unit  string `json:"unit"`
	Token *struct {
		InputMicrosPerMTokens  int64 `json:"input_micros_per_mtokens"`
		OutputMicrosPerMTokens int64 `json:"output_micros_per_mtokens"`
	} `json:"token"`
	Request *struct {
		Chars           int64 `json:"chars"`
		EstInputTokens  int64 `json:"est_input_tokens"`
		EstOutputTokens int64 `json:"est_output_tokens"`
	} `json:"request"`
	Settle *struct {
		InputTokens   int64  `json:"input_tokens"`
		OutputTokens  int64  `json:"output_tokens"`
		UpstreamChars int64  `json:"upstream_chars"`
		Note          string `json:"note"`
	} `json:"settle"`
}

func decodeSpeechSnapshot(t *testing.T, raw []byte) speechSnapView {
	t.Helper()
	var snap speechSnapView
	if err := json.Unmarshal(raw, &snap); err != nil {
		t.Fatalf("snapshot not JSON: %v (%s)", err, raw)
	}
	return snap
}

// TestRelaySpeechTokenTrackSettlesOnUsage pins the token track(99 号票):
// 预扣保守上界 150 micros → 上游实报 input 2 / output 6 → 实结
// 2×1.5 + 6×12 = 75 micros,差额退回(settle 流水);量列落实报 token,快照
// 带估算与实报两段,响应 usage 带 token 字段。
func TestRelaySpeechTokenTrackSettlesOnUsage(t *testing.T) {
	env := newRelayEnv(t, nil)
	vendor := newFakeDashScopeTTS(t)
	vendor.setUsage(`{"input_tokens":2,"output_tokens":6,"total_tokens":8,"characters":4}`)
	ch := env.seedAudioChannel(t, "bailian-audio", vendor.server.URL)
	key, full := env.seedKey(t, 5_000_000)
	env.seedFlashTokenPrice(t)

	w := env.postPath(t, full, "/v1/audio/speech", flashSpeak(ch.ID))
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d body %s, want 200", w.Code, w.Body.String())
	}
	audioURL, respUsage := speechUsageRow(t, w.Body.Bytes())
	if audioURL == "" || respUsage["chars"] != float64(4) || respUsage["input_tokens"] != float64(2) || respUsage["output_tokens"] != float64(6) {
		t.Fatalf("response = %s, want {audio:{url}, usage:{chars:4, input_tokens:2, output_tokens:6}}", w.Body.String())
	}
	// 上游体同样是官方 input 单段形状(token 轨不改请求,只改结算)。
	_, _, _, _, up := vendor.last()
	var sent dashScopeBody
	if err := json.Unmarshal(up, &sent); err != nil || sent.Input == nil || sent.Input.Format != "wav" ||
		sent.Input.SampleRate != 24000 || sent.Model != testTTSFlash {
		t.Fatalf("upstream body = %s, want the flash SpeechSynthesizer translation", up)
	}

	if balance := env.balanceOf(t, key.ID); balance != 5_000_000-75 {
		t.Errorf("balance = %d, want 75 micros charged on the vendor's tokens (预扣 150 退回 75)", balance)
	}
	counts := ledgerCounts(env.quotaLog(t, key.ID))
	if counts["initial"] != 1 || counts["estimate"] != 1 || counts["settle"] != 1 {
		t.Errorf("ledger = %v, want initial + estimate + one settle refund", counts)
	}
	rows := env.usageRows(t)
	if len(rows) != 1 {
		t.Fatalf("usage rows = %d, want 1", len(rows))
	}
	row := rows[0]
	if row.Unit != "token" || row.PromptTokens != 2 || row.CompletionTokens != 6 || row.ChargeMicros != 75 ||
		row.Status != usage.StatusSuccess || row.UpstreamError != "" || row.ChannelID != ch.ID {
		t.Errorf("usage row = %+v, want a token-track success row billed on the reported tokens", row)
	}
	snap := decodeSpeechSnapshot(t, row.PriceSnapshot)
	if snap.Unit != "token" || snap.Token == nil || snap.Token.InputMicrosPerMTokens != 1_500_000 || snap.Token.OutputMicrosPerMTokens != 12_000_000 {
		t.Errorf("snapshot = %s, want the token price in force", row.PriceSnapshot)
	}
	if snap.Request == nil || snap.Request.Chars != 4 || snap.Request.EstInputTokens != 4 || snap.Request.EstOutputTokens != 12 {
		t.Errorf("snapshot.request = %+v, want chars 4 / est input 4 / est output 12", snap.Request)
	}
	if snap.Settle == nil || snap.Settle.InputTokens != 2 || snap.Settle.OutputTokens != 6 || snap.Settle.UpstreamChars != 4 || snap.Settle.Note != "" {
		t.Errorf("snapshot.settle = %+v, want the vendor-reported 2/6 tokens and 4 chars", snap.Settle)
	}
}

// TestRelaySpeechTokenTrackChargesBeyondReserve:上游实报超出估算(慢速、
// 停顿标签把音频拉长)→ 实结 10×1.5 + 30×12 = 375 micros,超出预扣的 225
// 补扣(多退少补的「补」半边)。
func TestRelaySpeechTokenTrackChargesBeyondReserve(t *testing.T) {
	env := newRelayEnv(t, nil)
	vendor := newFakeDashScopeTTS(t)
	vendor.setUsage(`{"input_tokens":10,"output_tokens":30,"total_tokens":40}`)
	ch := env.seedAudioChannel(t, "bailian-audio", vendor.server.URL)
	key, full := env.seedKey(t, 5_000_000)
	env.seedFlashTokenPrice(t)

	w := env.postPath(t, full, "/v1/audio/speech", flashSpeak(ch.ID))
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d body %s, want 200", w.Code, w.Body.String())
	}
	if balance := env.balanceOf(t, key.ID); balance != 5_000_000-375 {
		t.Errorf("balance = %d, want 375 micros charged (the estimate under-shot and settle topped up)", balance)
	}
	rows := env.usageRows(t)
	if len(rows) != 1 || rows[0].ChargeMicros != 375 || rows[0].PromptTokens != 10 || rows[0].CompletionTokens != 30 {
		t.Errorf("usage row = %+v, want the topped-up charge on the reported tokens", rows)
	}
}

// TestRelaySpeechTokenTrackUsageMissing:上游未报 usage → 按预扣定格 150
// micros(零差额无 settle 流水),量列记 0 不虚记,快照与行留痕 usage
// missing, billed estimate;响应 usage 不带 token 字段。
func TestRelaySpeechTokenTrackUsageMissing(t *testing.T) {
	env := newRelayEnv(t, nil)
	vendor := newFakeDashScopeTTS(t)
	vendor.setUsage(noUsage)
	ch := env.seedAudioChannel(t, "bailian-audio", vendor.server.URL)
	key, full := env.seedKey(t, 5_000_000)
	env.seedFlashTokenPrice(t)

	w := env.postPath(t, full, "/v1/audio/speech", flashSpeak(ch.ID))
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d body %s, want 200", w.Code, w.Body.String())
	}
	_, resp := speechUsageRow(t, w.Body.Bytes())
	if resp["chars"] != float64(4) {
		t.Errorf("response usage = %v, want chars 4", resp)
	}
	if _, has := resp["input_tokens"]; has {
		t.Errorf("response usage = %v, want no token fields when the vendor reported none", resp)
	}
	if balance := env.balanceOf(t, key.ID); balance != 5_000_000-flashReserve {
		t.Errorf("balance = %d, want the reserve held as billed (usage missing, billed estimate)", balance)
	}
	counts := ledgerCounts(env.quotaLog(t, key.ID))
	if counts["settle"] != 0 || counts["estimate"] != 1 {
		t.Errorf("ledger = %v, want estimate only (零差额不动账)", counts)
	}
	rows := env.usageRows(t)
	if len(rows) != 1 {
		t.Fatalf("usage rows = %d, want 1", len(rows))
	}
	row := rows[0]
	if row.ChargeMicros != flashReserve || row.PromptTokens != 0 || row.CompletionTokens != 0 ||
		row.Status != usage.StatusSuccess || row.UpstreamError != "usage missing, billed estimate" {
		t.Errorf("usage row = %+v, want the reserve billed with zero reported tokens and the missing-usage note", row)
	}
	snap := decodeSpeechSnapshot(t, row.PriceSnapshot)
	if snap.Settle == nil || snap.Settle.Note != "usage missing, billed estimate" || snap.Settle.InputTokens != 0 {
		t.Errorf("snapshot.settle = %+v, want the usage-missing fallback recorded", snap.Settle)
	}
}

// TestRelaySpeechTokenTrackFailureRefunds:上游 5xx 全额退回 token 轨预扣
// 150 并留痕;合成模型配在次轨上照旧 model_not_priced。
func TestRelaySpeechTokenTrackFailureRefunds(t *testing.T) {
	env := newRelayEnv(t, nil)
	vendor := newFakeDashScopeTTS(t)
	vendor.script(http.StatusServiceUnavailable, "Throttling", "too many requests")
	ch := env.seedAudioChannel(t, "bailian-audio", vendor.server.URL)
	key, full := env.seedKey(t, 5_000_000)
	env.seedFlashTokenPrice(t)

	w := env.postPath(t, full, "/v1/audio/speech", flashSpeak(ch.ID))
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d body %s, want upstream 503 passthrough", w.Code, w.Body.String())
	}
	if balance := env.balanceOf(t, key.ID); balance != 5_000_000 {
		t.Errorf("balance = %d, want the token-track reserve fully refunded", balance)
	}
	rows := env.usageRows(t)
	if len(rows) != 1 || rows[0].Status != usage.StatusUpstreamError || rows[0].ChargeMicros != 0 || rows[0].Unit != "token" {
		t.Errorf("usage rows = %+v, want one refunded token-track upstream_error row", rows)
	}

	// 轨道不匹配:合成模型配成次轨 → model_not_priced(两条合成轨道之外)。
	if _, err := env.stores.prices.Upsert(context.Background(), pricing.Price{
		PublicModel: "call-tts", Unit: pricing.UnitCall,
		Call: &pricing.CallPrice{CNYPerCallMicros: 10_000},
	}); err != nil {
		t.Fatalf("seed call price: %v", err)
	}
	callCh, err := env.stores.channels.Create(context.Background(), channel.Channel{
		Name: "call-track", Type: channel.TypeDashScope, BaseURL: vendor.server.URL,
		APIKey: "k", ModelMap: map[string]string{"call-tts": "call-tts"},
		Capabilities: []channel.Capability{channel.CapAudio}, Enabled: true,
	})
	if err != nil {
		t.Fatalf("seed call-track channel: %v", err)
	}
	w = env.postPath(t, full, "/v1/audio/speech",
		fmt.Sprintf(`{"model":"call-tts","voice":"v","text":"你好","channel_id":%d}`, callCh.ID))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("wrong-track status = %d body %s, want 400", w.Code, w.Body.String())
	}
	if eb := decodeOpenAIError(t, w.Body.Bytes()); eb.Error.Code != "model_not_priced" {
		t.Errorf("wrong-track code = %q, want model_not_priced", eb.Error.Code)
	}
}

// TestRelaySpeechValidation:长度上限与校验在拨上游与计费之前发生。
func TestRelaySpeechValidation(t *testing.T) {
	env := newRelayEnv(t, nil)
	vendor := newFakeDashScopeTTS(t)
	ch := env.seedAudioChannel(t, "bailian-audio", vendor.server.URL)
	_, full := env.seedKey(t, 5_000_000)
	env.seedSpeechPrice(t)

	for _, tc := range []struct {
		name       string
		body       string
		wantStatus int
		wantCode   string
	}{
		{"missing model", `{"voice":"v","text":"你好","channel_id":1}`, 400, "missing_model"},
		{"missing voice", fmt.Sprintf(`{"model":%q,"text":"你好","channel_id":%d}`, testTTSModel, ch.ID), 400, "invalid_request"},
		{"missing channel_id", fmt.Sprintf(`{"model":%q,"voice":"v","text":"你好"}`, testTTSModel), 400, "invalid_request"},
		{"empty text", fmt.Sprintf(`{"model":%q,"voice":"v","text":"","channel_id":%d}`, testTTSModel, ch.ID), 400, "invalid_request"},
		{"text over 600", fmt.Sprintf(`{"model":%q,"voice":"v","text":"%s","channel_id":%d}`, testTTSModel, strings.Repeat("长", 601), ch.ID), 400, "invalid_request"},
		{"unknown channel", fmt.Sprintf(`{"model":%q,"voice":"v","text":"你好","channel_id":9999}`, testTTSModel), 404, "channel_not_found"},
		{"model not mapped", fmt.Sprintf(`{"model":"no-such-tts","voice":"v","text":"你好","channel_id":%d}`, ch.ID), 404, "model_not_found"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := env.postPath(t, full, "/v1/audio/speech", tc.body)
			if w.Code != tc.wantStatus {
				t.Fatalf("status = %d body %s, want %d", w.Code, w.Body.String(), tc.wantStatus)
			}
			eb := decodeOpenAIError(t, w.Body.Bytes())
			if eb.Error.Code != tc.wantCode {
				t.Errorf("code = %q, want %s", eb.Error.Code, tc.wantCode)
			}
		})
	}

	// 恰好 600 字可以过(边界):不真拨也没关系,这里厂商开着。
	w := env.postPath(t, full, "/v1/audio/speech",
		fmt.Sprintf(`{"model":%q,"voice":"v","text":"%s","channel_id":%d}`, testTTSModel, strings.Repeat("长", 600), ch.ID))
	if w.Code != http.StatusOK {
		t.Fatalf("boundary-600 status = %d body %s, want 200", w.Code, w.Body.String())
	}
	if vendor.callCount() != 1 {
		t.Errorf("upstream calls = %d, want 1", vendor.callCount())
	}
}

// TestRelaySpeechFailureRefunds:上游 5xx 与「2xx 但没有产物地址」都全额
// 退款并留痕(预扣即实结的失败半边)。
func TestRelaySpeechFailureRefunds(t *testing.T) {
	env := newRelayEnv(t, nil)
	vendor := newFakeDashScopeTTS(t)
	vendor.script(http.StatusServiceUnavailable, "Throttling", "too many requests")
	ch := env.seedAudioChannel(t, "bailian-audio", vendor.server.URL)
	key, full := env.seedKey(t, 5_000_000)
	env.seedSpeechPrice(t)

	speak := func() string {
		return fmt.Sprintf(`{"model":%q,"voice":"v","text":"你好","channel_id":%d}`, testTTSModel, ch.ID)
	}
	w := env.postPath(t, full, "/v1/audio/speech", speak())
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d body %s, want upstream 503 passthrough", w.Code, w.Body.String())
	}
	eb := decodeOpenAIError(t, w.Body.Bytes())
	if eb.Error.Code != "upstream_error" || !strings.Contains(eb.Error.Message, "too many requests") {
		t.Errorf("error = %+v, want upstream_error with the vendor message", eb.Error)
	}
	if balance := env.balanceOf(t, key.ID); balance != 5_000_000 {
		t.Errorf("balance = %d, want fully refunded", balance)
	}
	if rows := env.usageRows(t); len(rows) != 1 || rows[0].Status != usage.StatusUpstreamError {
		t.Fatalf("usage rows = %+v, want one upstream_error row", rows)
	}

	// 2xx 却没有 audio.url:上游坏形状,同路失败退款。
	vendor.script(0, "", "")
	vendor.mu.Lock()
	vendor.speechBody = `{"request_id":"rq-4","output":{}}`
	vendor.mu.Unlock()
	w = env.postPath(t, full, "/v1/audio/speech", speak())
	if w.Code != http.StatusBadGateway {
		t.Fatalf("no-audio status = %d body %s, want 502", w.Code, w.Body.String())
	}
	if balance := env.balanceOf(t, key.ID); balance != 5_000_000 {
		t.Errorf("balance = %d, want fully refunded after the undeliverable 2xx", balance)
	}
	if rows := env.usageRows(t); len(rows) != 2 {
		t.Fatalf("usage rows = %d, want 2", len(rows))
	}
}

// TestRelayVoiceQueryAndDeleteNoBilling:管理动作 —— 不计费、不落用量行;
// 上游看到 query_voice / delete_voice 的嵌套 action 体(官方 {model,
// input{action, voice_id}});复刻 API 的详情应答不带 voice_id,网关按路径
// 回填。
func TestRelayVoiceQueryAndDeleteNoBilling(t *testing.T) {
	env := newRelayEnv(t, nil)
	vendor := newFakeDashScopeTTS(t)
	vendor.voiceStatus = "OK"
	ch := env.seedAudioChannel(t, "bailian-audio", vendor.server.URL)
	key, full := env.seedKey(t, 5_000_000)
	env.seedEnrollmentPrice(t) // 配价也不该被计

	w := env.postPath(t, full, "/v1/audio/voices/"+testVoiceID+"/query", fmt.Sprintf(`{"channel_id":%d}`, ch.ID))
	if w.Code != http.StatusOK {
		t.Fatalf("query status = %d body %s, want 200", w.Code, w.Body.String())
	}
	var got struct {
		VoiceID     string `json:"voice_id"`
		Status      string `json:"status"`
		TargetModel string `json:"target_model"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatalf("query response not JSON: %v (%s)", err, w.Body.String())
	}
	if got.VoiceID != testVoiceID || got.Status != "OK" || got.TargetModel != testTTSModel {
		t.Errorf("query response = %+v, want voice_id backfilled + the vendor's status/target_model", got)
	}
	_, _, _, _, body := vendor.last()
	var query dashScopeBody
	if err := json.Unmarshal(body, &query); err != nil || query.Input == nil ||
		query.Input.Action != "query_voice" || query.Input.VoiceID != testVoiceID || query.Model != "voice-enrollment" {
		t.Fatalf("query body = %s (%v), want {model, input{action:query_voice, voice_id}}", body, err)
	}

	w = env.deletePath(t, full, "/v1/audio/voices/"+testVoiceID, fmt.Sprintf(`{"channel_id":%d}`, ch.ID))
	if w.Code != http.StatusNoContent {
		t.Fatalf("delete status = %d body %s, want 204", w.Code, w.Body.String())
	}
	_, _, _, _, body = vendor.last()
	var sent dashScopeBody
	if err := json.Unmarshal(body, &sent); err != nil || sent.Input == nil ||
		sent.Input.Action != "delete_voice" || sent.Input.VoiceID != testVoiceID {
		t.Fatalf("delete body = %s (%v), want input{action:delete_voice, voice_id}", body, err)
	}

	if rows := env.usageRows(t); len(rows) != 0 {
		t.Errorf("usage rows = %d, want 0 (管理动作不落行)", len(rows))
	}
	if entries := env.quotaLog(t, key.ID); len(entries) != 1 {
		t.Errorf("ledger = %d entries, want initial only", len(entries))
	}
}

// audioCatalogView is the /v1/audio/models response as tests read it.
type audioCatalogView struct {
	Models []string                        `json:"models"`
	Prices map[string]pricing.PriceSummary `json:"prices"`
}

// TestRelayAudioModelsCatalog pins GET /v1/audio/models (57 号票):启用 +
// audio 能力渠道的映射并集 ∩ 能计台词合成费的配价(99 号票起 = 字符轨 ∪
// token 轨)—— enrollment(次轨)、图片模型与聊天 token 行不进目录,停用渠道
// 的映射不进目录,价格随行带 PriceSummary。
func TestRelayAudioModelsCatalog(t *testing.T) {
	env := newRelayEnv(t, nil)
	env.seedAudioChannel(t, "bailian-audio", "https://audio.example")
	env.seedSpeechPrice(t)     // testTTSModel 字符轨
	env.seedFlashTokenPrice(t) // testTTSFlash token 轨(99 号票)
	env.seedEnrollmentPrice(t) // voice-enrollment 次轨 → 不进合成目录
	// 图片模型:在 audio 渠道映射之外,不进目录。
	if _, err := env.stores.prices.Upsert(context.Background(), pricing.Price{
		PublicModel: "img-m", Unit: pricing.UnitCall,
		Call: &pricing.CallPrice{CNYPerCallMicros: 10_000},
	}); err != nil {
		t.Fatalf("seed image price: %v", err)
	}
	// 聊天 token 行:同在 token 轨但没声明 audio 能力 → 不进目录(audio 是
	// token 轨的合法能力,但目录仍按能力收窄)。
	if _, err := env.stores.prices.Upsert(context.Background(), pricing.Price{
		PublicModel: "chat-m", Unit: pricing.UnitToken, Capabilities: []string{"chat"},
		Token: &pricing.TokenPrice{InputMicrosPerMTokens: 1, OutputMicrosPerMTokens: 2, RatioMicros: 1_000_000},
	}); err != nil {
		t.Fatalf("seed chat price: %v", err)
	}
	// 停用的 audio 渠道:映射不进目录。
	if _, err := env.stores.channels.Create(context.Background(), channel.Channel{
		Name: "disabled-audio", Type: channel.TypeDashScope,
		ModelMap:     map[string]string{"off-model": "off-model"},
		Capabilities: []channel.Capability{channel.CapAudio}, Enabled: false,
	}); err != nil {
		t.Fatalf("seed disabled channel: %v", err)
	}

	_, fullKey := env.seedKey(t, 1_000_000)
	get := func() audioCatalogView {
		req := httptest.NewRequest(http.MethodGet, "/v1/audio/models", nil)
		req.Header.Set("Authorization", "Bearer "+fullKey)
		w := httptest.NewRecorder()
		env.engine.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("status = %d body %s, want 200", w.Code, w.Body.String())
		}
		var resp audioCatalogView
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
			t.Fatalf("body not JSON: %v", err)
		}
		return resp
	}

	resp := get()
	want := []string{testTTSFlash, testTTSModel} // 字典序:flash < plus
	if strings.Join(resp.Models, ",") != strings.Join(want, ",") {
		t.Fatalf("models = %v, want %v (两条合成轨道都在,次轨/图片/聊天不进)", resp.Models, want)
	}
	plus, ok := resp.Prices[testTTSModel]
	if !ok || plus.Unit != string(pricing.UnitCharacter) || plus.CNYPer10KChars == 0 || plus.InputCNYPerMTokens != 0 {
		t.Fatalf("plus price summary = %+v, want character-track with cny_per_10k_chars only", plus)
	}
	flash, ok := resp.Prices[testTTSFlash]
	if !ok || flash.Unit != string(pricing.UnitToken) || flash.InputCNYPerMTokens != 1.5 || flash.OutputCNYPerMTokens != 12 ||
		flash.CNYPer10KChars != 0 {
		t.Fatalf("flash price summary = %+v, want token-track 1.5/12 per million and no character price", flash)
	}
	for _, m := range resp.Models {
		if m == "voice-enrollment" || m == "img-m" || m == "chat-m" {
			t.Errorf("models = %v, want %s kept out", resp.Models, m)
		}
	}
	// 88 号票不变量:prices 摘要是纯轨道投影,不按能力/渠道收窄 —— 聊天
	// token 行不在 models 里,但摘要照带。
	if _, ok := resp.Prices["chat-m"]; !ok {
		t.Errorf("prices = %v, want chat-m summary kept (track projection, not narrowed)", resp.Prices)
	}

	// 88 号票不变量:无能力声明的字符轨行不进 models,但 prices 摘要
	// 维持该端点的轨道投影、不按能力收窄。
	if _, err := env.stores.prices.Upsert(context.Background(), pricing.Price{
		PublicModel: "bare-tts", Unit: pricing.UnitCharacter,
		Character: &pricing.CharacterPrice{CNYPer10KCharsMicros: 900_000},
	}); err != nil {
		t.Fatalf("seed bare character price: %v", err)
	}
	resp = get()
	for _, m := range resp.Models {
		if m == "bare-tts" {
			t.Errorf("capability-less model listed: bare-tts must stay out of models")
		}
	}
	if _, ok := resp.Prices["bare-tts"]; !ok {
		t.Errorf("prices = %v, want bare-tts summary kept (track projection, not narrowed)", resp.Prices)
	}
}
