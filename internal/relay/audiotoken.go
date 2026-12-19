// 台词合成的 token 轨(99 号票):按 Token 计费的合成模型(千问 qwen-audio-
// 3.1-tts-flash,输入 ¥1.5 / 输出 ¥12 每百万)按上游 usage 实结。蓝本是 25
// 号票的视频 token 轨 —— 提交按保守上界预扣,成功后按厂商实报 input/output
// tokens 多退少补;厂商未报 usage 回退按预扣定格并留痕(预扣是上界,定格
// 即不低估)。字符轨的计费量在 audiochars.go,这里只管两条轨道共用的请求
// 事实、快照形状与上游 usage 的解析。
package relay

import (
	"encoding/json"
	"net/http"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"

	"github.com/gachal/InfiniteChance/internal/pricing"
	"github.com/gachal/InfiniteChance/internal/usage"
)

// speechEstTokensPerRune 是 token 轨预扣估算的折算率(上界)。Token↔音频的
// 官方折算率未公布,只有两个官方样例(中文:输入 ≈ 1 token/字、输出 ≈ 2.5–
// 2.7 token/字);取约 2 倍余量给慢速、停顿与语气标签 —— 估高只影响预扣
// (结算多退),不影响账。真 key 实测后校准。
const (
	speechEstInputTokensPerRune  = 2 // 基数 = text + instruction
	speechEstOutputTokensPerRune = 6 // 基数 = text(指令不发声)
)

// speechUsageMissingNote 是上游未报 usage 时,token 轨成功行与快照里的留痕
// (与视频 token 轨同一句)。
const speechUsageMissingNote = "usage missing, billed estimate"

// estimateSpeechTokens is the token track's submit-time guess: a conservative
// upper bound per rune(见 speechEstTokensPerRune),so the pre-deduction never
// underestimates ordinary speech.
func estimateSpeechTokens(text, instruction string) (input, output int64) {
	spoken := int64(utf8.RuneCountInString(text))
	input = speechEstInputTokensPerRune * (spoken + int64(utf8.RuneCountInString(instruction)))
	output = speechEstOutputTokensPerRune * spoken
	return input, output
}

// speechSnapshot is the price snapshot of one 台词合成 usage row. The
// character track stores pricing.CharacterSnapshot's {unit, character,
// request{chars}}; the token track stores {unit, token, request{chars,
// est_input_tokens, est_output_tokens}}. Success rows of both tracks add a
// settle section with the vendor-reported numbers and any billing note, so an
// audit recomputes the charge from the usage row alone.
type speechSnapshot struct {
	Unit      pricing.Unit            `json:"unit"`
	Token     *pricing.TokenPrice     `json:"token,omitempty"`
	Character *pricing.CharacterPrice `json:"character,omitempty"`
	Request   *speechSnapRequest      `json:"request,omitempty"`
	Settle    *speechSnapSettle       `json:"settle,omitempty"`
}

// speechSnapRequest carries the request facts the charge derives from.
type speechSnapRequest struct {
	Chars           int64 `json:"chars"`
	EstInputTokens  int64 `json:"est_input_tokens,omitempty"`
	EstOutputTokens int64 `json:"est_output_tokens,omitempty"`
}

// speechSnapSettle carries the settle facts: 上游实报的 token 与字符数(0 =
// 未报),以及账务注记(如 usage 缺失回退)。
type speechSnapSettle struct {
	InputTokens   int64  `json:"input_tokens,omitempty"`
	OutputTokens  int64  `json:"output_tokens,omitempty"`
	UpstreamChars int64  `json:"upstream_chars,omitempty"`
	Note          string `json:"note,omitempty"`
}

// speechTokenSnapshot renders the token-track submit-time snapshot.
func speechTokenSnapshot(price pricing.Price, chars, estInput, estOutput int64) ([]byte, error) {
	return json.Marshal(speechSnapshot{Unit: price.Unit, Token: price.Token,
		Request: &speechSnapRequest{Chars: chars, EstInputTokens: estInput, EstOutputTokens: estOutput}})
}

// speechSettleSnapshot re-renders a submit-time snapshot(either track)with
// the settle facts. A snapshot that does not parse yields nil — the usage row
// then keeps the submit-time bytes,账面事实不丢。
func speechSettleSnapshot(submit []byte, settle speechSnapSettle) []byte {
	var snap speechSnapshot
	if err := json.Unmarshal(submit, &snap); err != nil {
		return nil
	}
	snap.Settle = &settle
	out, err := json.Marshal(snap)
	if err != nil {
		return nil
	}
	return out
}

// speechUsage is the vendor-reported usage of one synthesis, carried through
// the adaptor's normalized body. ok is false when the body carries no usage
// object.
type speechUsage struct {
	Characters   int64
	InputTokens  int64
	OutputTokens int64
}

// parseSpeechUsage reads the usage object out of a normalized speech body.
func parseSpeechUsage(body []byte) (u speechUsage, ok bool) {
	var r struct {
		Usage *struct {
			Characters   int64 `json:"characters"`
			InputTokens  int64 `json:"input_tokens"`
			OutputTokens int64 `json:"output_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(body, &r); err != nil || r.Usage == nil {
		return speechUsage{}, false
	}
	return speechUsage{Characters: r.Usage.Characters, InputTokens: r.Usage.InputTokens, OutputTokens: r.Usage.OutputTokens}, true
}

// reported reports whether the vendor reported a usable token count.
func (u speechUsage) reported() bool {
	return u.InputTokens+u.OutputTokens > 0
}

// deliverSpeech closes out one delivered synthesis and answers the client.
// The token track settles on the vendor-reported input/output tokens(多退少
// 补);上游未报 usage 回退按预扣定格并留痕,量列只记实报(缺报记 0,不虚
// 记)。The character track holds its 预扣即实结 charge — 上游实报的字符数与
// token 数只进快照对账,不改账。响应 usage 带 chars(服务端口径)与上游实报
// 的 token 字段(有则带)。
func deliverSpeech(c *gin.Context, run *failoverRunner, at attempt, p *prepared, chars int64, upstream *UpstreamResponse) {
	audioURL, _ := parseSpeechAudioURL(upstream.Body)
	reported, hasUsage := parseSpeechUsage(upstream.Body)
	tokenTrack := p.price.Unit == pricing.UnitToken

	settle := speechSnapSettle{UpstreamChars: reported.Characters}
	actual := p.reserved
	var in, out int64
	if tokenTrack {
		if hasUsage && reported.reported() {
			in, out = reported.InputTokens, reported.OutputTokens
			settle.InputTokens, settle.OutputTokens = in, out
			actual = p.price.Token.ChargeMicros(in, out)
		} else {
			settle.Note = speechUsageMissingNote
		}
	}
	snapshot := speechSettleSnapshot(p.snapshot, settle)
	run.settle(at, actual, time.Since(p.started).Milliseconds(), func(l *usage.Log) {
		if tokenTrack {
			l.PromptTokens, l.CompletionTokens = in, out
			l.UpstreamError = settle.Note
		} else {
			l.CompletionTokens = chars
		}
		if snapshot != nil {
			l.PriceSnapshot = snapshot
		}
	})

	usageOut := gin.H{"chars": chars}
	if hasUsage && reported.reported() {
		usageOut["input_tokens"], usageOut["output_tokens"] = reported.InputTokens, reported.OutputTokens
	}
	c.JSON(http.StatusOK, gin.H{"audio": gin.H{"url": audioURL}, "usage": usageOut})
}
