package relay

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"mime/multipart"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/gachal/InfiniteChance/internal/apierr"
	"github.com/gachal/InfiniteChance/internal/apikey"
	"github.com/gachal/InfiniteChance/internal/channel"
	"github.com/gachal/InfiniteChance/internal/pricing"
	"github.com/gachal/InfiniteChance/internal/usage"
)

// Relay-surface error codes. Every rejection is an OpenAI error object so
// SDK clients branch on code the same way they do for vendor errors; the
// relay face speaks English like the vendor APIs.
const (
	CodeInvalidRequest         = "invalid_request"
	CodeMissingModel           = "missing_model"
	CodeMissingMessages        = "missing_messages"
	CodeModelNotFound          = "model_not_found"
	CodeModelNotPriced         = "model_not_priced"
	CodeModelUnavailable       = "model_unavailable"
	CodeInsufficientQuota      = "insufficient_quota"
	CodeUpstreamError          = "upstream_error"
	CodeTaskNotFound           = "task_not_found"           // 08 号票:未知或他人的任务 id
	CodeChannelNotFound        = "channel_not_found"        // 56 号票:钉渠道的 channel_id 无此行
	CodeAudioInlineUnsupported = "audio_inline_unsupported" // 56 号票:克隆声音样本拒绝 data: 内联(12 号票契约家族)
	TypeInvalidRequestError    = "invalid_request_error"
	TypeInsufficientQuota      = "insufficient_quota"
	TypeServerError            = "server_error"
)

// chatRequest is the slice of the OpenAI chat-completions body the gateway
// itself needs. Everything else rides through untouched.
type chatRequest struct {
	Model               string            `json:"model"`
	Stream              bool              `json:"stream"`
	MaxTokens           *int64            `json:"max_tokens"`
	MaxCompletionTokens *int64            `json:"max_completion_tokens"`
	Messages            []json.RawMessage `json:"messages"`
}

const (
	// defaultCompletionEstimate stands in for max_tokens when the client
	// omits both token caps; the settle true-ups after completion, so the
	// estimate only has to catch gross overspend.
	defaultCompletionEstimate = int64(1024)
	// maxEstimateTokens caps either side of the estimate so a bogus
	// max_tokens cannot overflow the arithmetic.
	maxEstimateTokens = int64(10_000_000)
	// bytesPerToken is a blended EN/CJK heuristic (~3 UTF-8 bytes/token)
	// for estimating prompt tokens without shipping a tokenizer.
	bytesPerToken = 3
)

// prepared is the outcome of the request prefix both paths share: body
// validated, candidates scheduled, price checked, estimate pre-deduction
// taken. raw is the client body verbatim (public model name) — each channel
// attempt rewrites the model field to its own upstream name. call 非 nil
// 标记生图请求(call 轨):请求事实与按渠道重建所需的原材料都在里面;
// video 非 nil 标记视频任务(second 轨):请求事实供计费与快照使用;
// sfx 非 nil 标记音效请求(61 号票 second 轨):计费秒数供实结与 usage 回显。
type prepared struct {
	publicModel string
	req         chatRequest // 聊天轨的已解析字段;生图/视频请求不填
	raw         []byte
	call        *imagesPrep
	video       *videoPrep
	sfx         *sfxPrep
	key         apikey.Key
	price       pricing.Price
	reserved    int64
	snapshot    []byte
	started     time.Time         // 第一个上游尝试的起点;成败行的耗时都是请求总耗时
	candidates  []channel.Channel // 加权排序后的换道候选,首选在前
	source      string            // X-InfiniteChance-Source 原值(10 号票),空 = 直连
}

// videoPrep carries one video task's second-track billing facts: the
// resolution size (factor key) and the billed seconds.
type videoPrep struct {
	size    string
	seconds int64
}

// sfxPrep carries one sfx request's second-track billing fact (61 号票):
// the billed seconds —— 实结 = 预扣定格,响应 usage.seconds 回显同一值。
type sfxPrep struct {
	seconds int64
}

// imagesPrep carries one images request's call-track facts: the billing
// inputs (size, n) and, for /images/edits, the parsed multipart form each
// channel attempt rebuilds with its own upstream model name.
type imagesPrep struct {
	size string
	n    int64
	form *multipart.Form // edits 的原始表单;generations 为 nil
}

// attempt binds one channel candidacy of a prepared request: the channel
// plus the upstream request derived from it.
type attempt struct {
	ch            channel.Channel
	upstreamModel string
	payload       []byte
	contentType   string // "application/json" 或 multipart boundary
}

// attemptFor derives one channel's upstream request from the prepared body.
// Edits rebuild the multipart form per channel (各渠道上游名不同);JSON
// bodies (chat 与 generations)只换 model 字段。prepare 已证明两者可重写;
// 这里的错误只可能是 bug —— 调用方按内部故障处理并退款。
func (p *prepared) attemptFor(ch channel.Channel) (attempt, error) {
	upstreamModel := ch.ModelMap[p.publicModel]
	if p.call != nil && p.call.form != nil {
		payload, contentType, err := rebuildMultipart(p.call.form, upstreamModel)
		if err != nil {
			return attempt{}, err
		}
		return attempt{ch: ch, upstreamModel: upstreamModel, payload: payload, contentType: contentType}, nil
	}
	payload, err := rewriteModel(p.raw, upstreamModel)
	if err != nil {
		return attempt{}, err
	}
	return attempt{ch: ch, upstreamModel: upstreamModel, payload: payload, contentType: "application/json"}, nil
}

// failure seeds the failure bundle with the pre-deduction the failure path
// must refund; the request identity stays on prepared.
func (p *prepared) failure() upstreamFailure {
	return upstreamFailure{reserved: p.reserved}
}

// logEntry seeds a usage-log row with the request identity and the attempt's
// channel; callers fill in the outcome (duration, status, tokens, charge,
// error summary).
func (p *prepared) logEntry(at attempt) usage.Log {
	return usage.Log{
		KeyID: p.key.ID, ChannelID: at.ch.ID, ChannelName: at.ch.Name,
		PublicModel: p.publicModel, UpstreamModel: at.upstreamModel,
		Unit: string(p.price.Unit), PriceSnapshot: p.snapshot,
		Source: p.source,
	}
}

// sourceHeader is the request header canvas/server marks its gateway calls
// with (10 号票:画布来源标记)。Its value lands verbatim in the usage log's
// source column, so canvas-origin spend is auditable apart from direct
// key traffic; any /v1 caller may set it, it is an audit annotation only.
const sourceHeader = "X-InfiniteChance-Source"

// maxSourceRunes matches the source column's width — longer marks are
// truncated rather than rejected: a bad mark must not fail a good request.
const maxSourceRunes = 255

// SourceFrom extracts and sanitizes the origin mark: control characters
// stripped, whitespace trimmed, capped at the column width.
func SourceFrom(c *gin.Context) string {
	v := strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, c.GetHeader(sourceHeader))
	v = strings.TrimSpace(v)
	if runes := []rune(v); len(runes) > maxSourceRunes {
		v = string(runes[:maxSourceRunes])
	}
	return v
}

// settle closes out a delivered request: settles the ledger to the actual
// charge (多退少补:delta = 预扣 − 实际,正数退回、负数补扣;零差额不动账)
// and records the row. fill stamps the billed quantity into the trail and
// may pre-set a note on UpstreamError (如 token 轨的 usage 缺失注记). The
// runner's retried trail — attempts failover abandoned before this one
// succeeded — goes into the row's upstream_error column ahead of that note:
// a success row with a non-empty column reads as "survived upstream errors",
// which is exactly what the audit trail wants to show.
func (r *failoverRunner) settle(at attempt, actual, durationMS int64, fill func(*usage.Log)) {
	p := r.p
	entry := p.logEntry(at)
	if fill != nil {
		fill(&entry)
	}
	entry.DurationMS = durationMS
	entry.Status = usage.StatusSuccess
	entry.ChargeMicros = actual
	entry.UpstreamError = upstreamErrorSummary(r.retried, strings.TrimSpace(entry.UpstreamError))
	r.h.adjustBalance(r.billing, p.key.ID, p.reserved-actual, apikey.ReasonSettle)
	r.h.recordUsage(r.billing, entry)
}

// settleSuccess settles the token track against the vendor's reported usage.
func (r *failoverRunner) settleSuccess(at attempt, used Usage, durationMS int64) {
	actual := r.p.price.Token.ChargeMicros(used.PromptTokens, used.CompletionTokens)
	r.settle(at, actual, durationMS, func(l *usage.Log) {
		l.PromptTokens = used.PromptTokens
		l.CompletionTokens = used.CompletionTokens
	})
}

// settleImages settles the call track against the images actually delivered:
// 按实收张数计费,少交的自动退回(多退少补的按次形状)。
func (r *failoverRunner) settleImages(at attempt, images, durationMS int64) {
	actual := r.p.price.Call.ChargeMicros(r.p.call.size, images)
	r.settle(at, actual, durationMS, nil)
}

// ChatCompletions relays one chat request — buffered or streamed — through
// validate → schedule candidates → price → reserve → try channels in order
// → settle-or-refund, with a usage-log row for every request that reached
// at least one upstream call. A temporary upstream failure (06 号票) moves
// the request to the next candidate while the reserve stays put; only the
// attempt that decides the outcome bills or refunds.
func (h *Handlers) ChatCompletions(c *gin.Context) {
	key, _ := apikey.KeyFrom(c)

	p := h.prepareChat(c, key)
	if p == nil {
		return
	}
	if p.req.Stream {
		h.streamChat(c, p)
		return
	}

	ctx := c.Request.Context()
	// 账务与留痕使用脱离请求的 context:客户端在转发中途断开时,请求
	// context 随之取消,但已预扣的钱必须退、失败 trail 必须落库。
	billing := context.WithoutCancel(ctx)
	p.started = time.Now()
	run := &failoverRunner{h: h, c: c, billing: billing, p: p, breaker: h.Breaker}

	for i, cand := range p.candidates {
		if !run.breaker.TryAcquire(cand.ID, time.Now()) {
			continue // 熔断中的渠道不占用尝试
		}
		at, err := p.attemptFor(cand)
		if err != nil {
			run.abortInternal(cand.ID, err)
			return
		}

		upstream, err := h.adaptorFor(at.ch).ChatCompletions(ctx, at.ch, at.payload)
		if err == nil && upstream.OK {
			clientBody, used, nerr := h.adaptorFor(at.ch).Normalize(p.req.Model, upstream.Body)
			if nerr == nil {
				// 命中:结算多退少补,按实际用量落成功留痕。
				run.breaker.RecordSuccess(at.ch.ID)
				run.settleSuccess(at, used, time.Since(p.started).Milliseconds())
				c.Data(http.StatusOK, "application/json; charset=utf-8", clientBody)
				return
			}
			// 2xx 但响应体不可用:与上游失败同路 —— 可换道重试。
			f := p.failure()
			f.normalizeErr = nerr
			if !run.failed(at, f, i < len(p.candidates)-1) {
				return
			}
			continue
		}

		f := p.failure()
		if err != nil {
			f.transportErr = err
		} else {
			f.upstream = upstream
		}
		if !run.failed(at, f, i < len(p.candidates)-1) {
			return
		}
	}
	run.exhausted()
}

// prepareChat reads and validates the client body, schedules the candidate
// channels, checks the price and takes the estimate pre-deduction — the
// shared prefix of both paths. On any rejection the client has already been
// answered an OpenAI error object and the result is nil.
func (h *Handlers) prepareChat(c *gin.Context, key apikey.Key) *prepared {
	ctx := c.Request.Context()

	raw, err := c.GetRawData()
	if err != nil {
		refuseBody(c, err)
		return nil
	}
	var req chatRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		apierr.OpenAI(c, http.StatusBadRequest, CodeInvalidRequest, TypeInvalidRequestError, "The request body is not a valid JSON object.")
		return nil
	}
	if req.Model == "" {
		apierr.OpenAI(c, http.StatusBadRequest, CodeMissingModel, TypeInvalidRequestError, "You must provide a 'model' parameter.")
		return nil
	}
	if len(req.Messages) == 0 {
		apierr.OpenAI(c, http.StatusBadRequest, CodeMissingMessages, TypeInvalidRequestError, "'messages' must be a non-empty array.")
		return nil
	}

	channels, err := h.listChannels(ctx)
	if err != nil {
		h.failInternal(c, err)
		return nil
	}
	candidates := weightedOrder(eligibleChannels(channels, req.Model, channel.CapChat), h.randIntn)
	if len(candidates) == 0 {
		apierr.OpenAI(c, http.StatusNotFound, CodeModelNotFound, TypeInvalidRequestError,
			"The model '"+req.Model+"' does not exist or no enabled channel serves it.")
		return nil
	}
	price, err := h.priceFor(ctx, req.Model)
	if errors.Is(err, pricing.ErrNotFound) {
		apierr.OpenAI(c, http.StatusBadRequest, CodeModelNotPriced, TypeInvalidRequestError,
			"The model '"+req.Model+"' has no price configured; ask the administrator to add one.")
		return nil
	}
	if err != nil {
		h.failInternal(c, err)
		return nil
	}
	if price.Unit != pricing.UnitToken || price.Token == nil {
		apierr.OpenAI(c, http.StatusBadRequest, CodeModelNotPriced, TypeInvalidRequestError,
			"The model '"+req.Model+"' is not priced for token billing.")
		return nil
	}

	// 先对首个候选重写一次模型名,证明 body 是可重写的 JSON 对象;
	// 逐渠道的真正重写在 attemptFor 里做(各渠道上游名不同)。
	if _, err := rewriteModel(raw, candidates[0].ModelMap[req.Model]); err != nil {
		apierr.OpenAI(c, http.StatusBadRequest, CodeInvalidRequest, TypeInvalidRequestError, "The request body is not a valid JSON object.")
		return nil
	}

	// 估算预扣。免费模型(单价 0)估算为 0,跳过预扣与后续账务。
	promptEst, completionEst := estimateTokens(req, len(raw))
	reserved := price.Token.ChargeMicros(promptEst, completionEst)
	if reserved > 0 {
		if _, err := h.Keys.Reserve(ctx, key.ID, reserved, apikey.ReasonEstimate); err != nil {
			h.reserveFailed(c, key, err)
			return nil
		}
	}

	return &prepared{
		publicModel: req.Model,
		req:         req, key: key, price: price, raw: raw,
		reserved: reserved, snapshot: priceSnapshot(price),
		candidates: candidates,
		source:     SourceFrom(c),
	}
}

// streamChat relays one streaming chat request: after the shared prepare,
// candidates are tried in scheduling order — but only failures before a
// stream opens (transport error, non-2xx rejection) can move to the next
// channel, because an open stream has already committed the response head.
// From the open stream on, the upstream SSE body is pumped to the client
// frame by frame, no reassembly; the pump loop exits on upstream EOF,
// upstream failure or a client disconnect (the request context cancels the
// upstream call, and a failed write means the client is gone) — the books
// close out either way on a context detached from the request.
func (h *Handlers) streamChat(c *gin.Context, p *prepared) {
	ctx := c.Request.Context()
	billing := context.WithoutCancel(ctx)
	p.started = time.Now()
	run := &failoverRunner{h: h, c: c, billing: billing, p: p, breaker: h.Breaker}

	for i, cand := range p.candidates {
		if !run.breaker.TryAcquire(cand.ID, time.Now()) {
			continue // 熔断中的渠道不占用尝试
		}
		at, err := p.attemptFor(cand)
		if err != nil {
			run.abortInternal(cand.ID, err)
			return
		}

		stream, err := h.adaptorFor(at.ch).ChatCompletionsStream(ctx, at.ch, p.req.Model, at.payload)
		if err == nil && stream.OK {
			// 流已开:响应头随之发出,此后不再换道;熔断的成败记账延到
			// 流收尾(pumpStream)—— 打开流本身不算交付。
			run.pumpStream(at, stream)
			return
		}

		f := p.failure()
		if err != nil {
			f.transportErr = err
		} else {
			// 上游在流开始前就拒绝:读干错误体,按非流式失败同路处理。
			f.upstream = &UpstreamResponse{Status: stream.Status, Body: stream.Body}
			stream.Close()
		}
		if !run.failed(at, f, i < len(p.candidates)-1) {
			return
		}
	}
	run.exhausted()
}

// pumpStream relays one open upstream SSE stream to the client frame by
// frame, no reassembly (05 号票语义原样):每帧 data 负载语义保真,用量
// 专用块只入账不转发(除非客户端自己点了 include_usage)。账务在脱离
// 请求的 context 上收尾:拿到用量照常结算;流被中断或上游始终未报用量
// 则全额退款并留痕。熔断记账同样在流收尾时一次结清 —— 打开流本身不记
// 成功,否则一个只会开流就断的渠道永远攒不起连续失败:完整交付或已报
// 用量记成功;上游中途失败且尚无可计用量记一次失败;客户端主动断开不
// 记渠道的账。
func (r *failoverRunner) pumpStream(at attempt, stream *UpstreamStream) {
	h, p := r.h, r.p
	defer stream.Close()

	w := r.c.Writer
	header := w.Header()
	header.Set("Content-Type", "text/event-stream; charset=utf-8")
	header.Set("Cache-Control", "no-cache")
	header.Set("X-Accel-Buffering", "no") // 提醒反向代理别攒缓冲
	w.WriteHeader(http.StatusOK)
	flusher, _ := w.(http.Flusher)

	var reported *Usage
	var streamErr error
	clientGone := false
	for {
		frame, u, err := stream.Next()
		if u != nil {
			reported = u
		}
		if err != nil {
			if !errors.Is(err, io.EOF) {
				streamErr = err
			}
			break
		}
		if frame == nil {
			continue
		}
		if _, werr := w.Write(frame); werr != nil {
			clientGone = true
			break
		}
		if flusher != nil {
			flusher.Flush()
		}
	}
	durationMS := time.Since(p.started).Milliseconds()

	// finishEntry records an unbilled outcome: refund the whole reserve and
	// trail with the given status and error summary.
	finishEntry := func(status, summary string) {
		entry := p.logEntry(at)
		entry.DurationMS = durationMS
		entry.Status = status
		entry.UpstreamError = upstreamErrorSummary(r.retried, summary)
		h.adjustBalance(r.billing, p.key.ID, p.reserved, apikey.ReasonRefund)
		h.recordUsage(r.billing, entry)
	}
	switch {
	case reported != nil:
		// 实际用量已报:照常按实结算。用量块在流尾,拿到它即视同服务已
		// 交付 —— 之后才发生的断开或上游故障不改账,报了多少结多少。
		r.breaker.RecordSuccess(at.ch.ID)
		r.settleSuccess(at, *reported, durationMS)
	case streamErr == nil && !clientGone:
		// 流完整走完却没有可计用量(上游不守 include_usage 约定):
		// 少记不虚记 —— 全额退款,成功流零扣费留痕;渠道交付完整,记成功。
		r.breaker.RecordSuccess(at.ch.ID)
		finishEntry(usage.StatusSuccess, "")
	default:
		// 流被中断:客户端断开(写失败或请求取消)或上游故障。
		// 用量未知 → 全额退款 + 失败留痕,摘要列区分原因。熔断账:上游
		// 故障记一次失败;客户端主动断开不是渠道的错,放回探测位。
		finishEntry(usage.StatusUpstreamError, streamAbortSummary(clientGone, streamErr))
		if streamErr != nil && !errors.Is(streamErr, context.Canceled) {
			r.breaker.RecordFailure(at.ch.ID, time.Now())
		} else {
			r.breaker.Release(at.ch.ID)
		}
	}
}

// streamAbortSummary explains why a stream ended without a reportable
// completion, for the usage log's error column.
func streamAbortSummary(clientGone bool, streamErr error) string {
	switch {
	case clientGone:
		return "client disconnected mid-stream"
	case errors.Is(streamErr, context.Canceled):
		return "client disconnected mid-stream: " + truncate(streamErr.Error(), 512)
	default:
		return "upstream stream failed: " + truncate(streamErr.Error(), 512)
	}
}

// failoverRunner carries one request's failover state across channel
// attempts: the breaker gate, the summaries of attempts abandoned along the
// way, the last real failure (the close-out when every remaining candidate
// turns out to be circuit-open), and the shared failure close-outs.
type failoverRunner struct {
	h           *Handlers
	c           *gin.Context
	billing     context.Context
	p           *prepared
	breaker     *channel.Breaker
	retried     []string         // 已换道放弃的尝试摘要:"'渠道名': 失败摘要"
	lastAttempt attempt          // 与 lastFailure 同置:最后一次真实失败
	lastFailure *upstreamFailure // nil = 尚未真正拨过任何上游
}

// failed resolves one failed upstream attempt: it records the breaker
// outcome and reports whether the request may move on to the next
// candidate. When it reports false the books are closed and the client has
// been answered. more tells it whether any candidate is left to try.
func (r *failoverRunner) failed(at attempt, f upstreamFailure, more bool) bool {
	f.durationMS = time.Since(r.p.started).Milliseconds()
	retryable := f.retryable()
	if retryable {
		r.breaker.RecordFailure(at.ch.ID, time.Now())
	} else {
		// 客户端或请求侧的问题(请求体被上游拒绝、厂商密钥失效、客户端
		// 主动断开):不记渠道的账,放回探测位。
		r.breaker.Release(at.ch.ID)
	}
	if retryable && r.c.Request.Context().Err() == nil && more {
		r.retried = append(r.retried, "'"+at.ch.Name+"': "+f.summary(r.h.adaptorFor(at.ch)))
		r.lastAttempt, r.lastFailure = at, &f
		return true
	}
	r.failUpstream(at, f)
	return false
}

// requestRefused closes out a request-shaped refusal detected at the
// adaptor seam(78 号票定案 6:audio_ref 打到无参考通路的渠道族):不换道
// (请求就此终局,哪怕后面还有候选)、不记熔断账(渠道放回探测位)、
// 预扣原封退回、不留用量行(model_not_priced 等预拨号拒绝同构);客户端
// 拿 400 invalid_request_error,错误文案由 sentinel 携带。
func (r *failoverRunner) requestRefused(at attempt, reason error) {
	r.breaker.Release(at.ch.ID)
	r.h.adjustBalance(r.billing, r.p.key.ID, r.p.reserved, apikey.ReasonRefund)
	apierr.OpenAI(r.c, http.StatusBadRequest, CodeInvalidRequest, TypeInvalidRequestError, reason.Error())
}

// exhausted closes out a request that ran out of candidates. Two shapes:
// some upstream was really dialed and only the remaining candidates turned
// out to be circuit-open — then the last real failure is the deciding
// outcome and gets the ordinary failure close-out (refund, trail, and the
// client hears the true cause); nothing was dialed at all (pure all-open) —
// the reserve is refunded whole, no usage row is written, and the client
// learns the model exists but is momentarily unservable.
func (r *failoverRunner) exhausted() {
	if r.lastFailure != nil {
		// 被存根的尝试已计入 retried 尾部;它现在就是终局,从换道史里
		// 取回,免得同一失败在摘要里出现两遍。
		f := *r.lastFailure
		r.retried = r.retried[:len(r.retried)-1]
		r.failUpstream(r.lastAttempt, f)
		return
	}
	r.h.adjustBalance(r.billing, r.p.key.ID, r.p.reserved, apikey.ReasonRefund)
	apierr.OpenAI(r.c, http.StatusServiceUnavailable, CodeModelUnavailable, TypeServerError,
		"The model '"+r.p.publicModel+"' is temporarily unavailable: every channel serving it is circuit-open. Retry shortly.")
}

// abortInternal closes out an impossible attempt-derivation failure: the
// breaker slot goes back untouched, the reserve is refunded so the account
// cannot leak, and the request answers 500. prepareChat's rewrite proof
// makes this unreachable in practice.
func (r *failoverRunner) abortInternal(channelID int64, err error) {
	r.breaker.Release(channelID)
	r.h.adjustBalance(r.billing, r.p.key.ID, r.p.reserved, apikey.ReasonRefund)
	r.h.failInternal(r.c, err)
}

// adjustBalance applies a signed ledger delta on a context detached from the
// request: by then the response may already be gone, so a failed adjustment
// can only scream into the log. Zero deltas change nothing by Store contract.
func (h *Handlers) adjustBalance(billing context.Context, keyID, delta int64, reason string) {
	if delta == 0 {
		return
	}
	if _, err := h.Keys.Adjust(billing, keyID, delta, reason); err != nil {
		log.Printf("relay: adjust key %d delta %d (%s): %v", keyID, delta, reason, err)
	}
}

// upstreamFailure collects the failure details for whichever of the three
// failure shapes aborted the upstream call: transport error, non-2xx
// status, or an unusable 2xx body. The request identity stays on prepared.
type upstreamFailure struct {
	reserved     int64
	durationMS   int64
	upstream     *UpstreamResponse
	transportErr error
	normalizeErr error
}

// retryable reports whether another channel could plausibly answer what
// this one failed at: transport errors (unless the client itself canceled),
// rate limits, server-side upstream failures, and an unparseable 2xx body.
// A client-caused upstream 4xx — a bad request, a dead vendor key, an
// unknown upstream model — is answered as-is: the request, not the channel,
// is the problem, and hammering every other channel with it helps nobody.
func (f upstreamFailure) retryable() bool {
	switch {
	case f.transportErr != nil:
		return !errors.Is(f.transportErr, context.Canceled)
	case f.normalizeErr != nil:
		return true
	default:
		return f.upstream.Status == http.StatusTooManyRequests || f.upstream.Status >= 500
	}
}

// summary renders the failure for the usage log and the client error: the
// transport message, the normalize message, or the vendor's own error text.
func (f upstreamFailure) summary(a Adaptor) string {
	switch {
	case f.transportErr != nil:
		return f.transportErr.Error()
	case f.normalizeErr != nil:
		return f.normalizeErr.Error()
	default:
		return a.ErrorSummary(f.upstream.Body)
	}
}

// status maps the failure to the client-facing HTTP status: a non-2xx
// upstream answer passes its status through, everything else becomes 502.
func (f upstreamFailure) status() int {
	if f.upstream != nil && f.transportErr == nil && f.normalizeErr == nil {
		return f.upstream.Status
	}
	return http.StatusBadGateway
}

// upstreamErrorSummary renders the request's upstream-error history for the
// usage log: attempts failover abandoned first, then the deciding outcome's
// own summary. Without retries it is the plain summary, unchanged from the
// single-channel shape.
func upstreamErrorSummary(retried []string, final string) string {
	if len(retried) == 0 {
		return final
	}
	return strings.Join(append(append([]string(nil), retried...), final), "; ")
}

// failUpstream refunds the whole reserve, leaves the failure trail in the
// usage log, and answers the client an OpenAI-shaped error carrying only
// the deciding attempt's summary — the retried-away attempts belong to the
// audit trail, not to the client (换道对客户端无感). billing is a context
// detached from the request — the caller may already be gone by the time
// the upstream failed.
func (r *failoverRunner) failUpstream(at attempt, f upstreamFailure) {
	h, p := r.h, r.p
	// 钱已预扣必须退回;退不回(行消失)是严重账务事故,记日志报警。
	h.adjustBalance(r.billing, p.key.ID, f.reserved, apikey.ReasonRefund)

	summary := f.summary(h.adaptorFor(at.ch))
	entry := p.logEntry(at)
	entry.DurationMS = f.durationMS
	entry.Status = usage.StatusUpstreamError
	entry.ChargeMicros = 0
	entry.UpstreamError = upstreamErrorSummary(r.retried, summary)
	h.recordUsage(r.billing, entry)

	apierr.OpenAI(r.c, f.status(), CodeUpstreamError, CodeUpstreamError, "Upstream request failed: "+summary)
}

// reserveFailed maps a failed pre-deduction to the relay error surface: the
// OpenAI-shaped 429 for an empty balance, the unified 401s for a key that
// died between the middleware and billing, 500 otherwise.
func (h *Handlers) reserveFailed(c *gin.Context, key apikey.Key, err error) {
	switch {
	case errors.Is(err, apikey.ErrInsufficientQuota):
		apierr.OpenAI(c, http.StatusTooManyRequests, CodeInsufficientQuota, TypeInsufficientQuota,
			"Insufficient quota: the estimated cost of this request exceeds the remaining balance. Top up the key and retry.")
	case errors.Is(err, apikey.ErrKeyNotFound):
		apierr.OpenAI(c, http.StatusUnauthorized, apikey.CodeInvalidAPIKey, TypeInvalidRequestError, "Incorrect API key provided.")
	case errors.Is(err, apikey.ErrKeyNotActive):
		code := apikey.CodeKeyRevoked
		if key.Status(time.Now()) == apikey.StatusExpired {
			code = apikey.CodeKeyExpired
		}
		apierr.OpenAI(c, http.StatusUnauthorized, code, TypeInvalidRequestError, "This API key is no longer active.")
	default:
		h.failInternal(c, err)
	}
}

// rewriteModel returns the JSON object body with only the model field
// replaced — request direction public→upstream name, response direction
// back. Other fields survive as raw JSON; re-marshalling may reorder keys
// but never alters values (高级字段透传).
func rewriteModel(body []byte, model string) ([]byte, error) {
	return rewriteJSONStringField(body, "model", model)
}

// rewriteJSONStringField replaces one string field of a JSON object body,
// leaving other fields as raw JSON (rewriteModel 的单字段泛形;78 号票
// audio_ref 的内容寻址改写走同一手法 —— 只换值,其余高级字段保形透传).
func rewriteJSONStringField(body []byte, field, value string) ([]byte, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(body, &fields); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	fields[field] = raw
	return json.Marshal(fields)
}

// estimateTokens produces the pre-deduction's token guess: prompt tokens
// from body size (bytesPerToken heuristic) plus the completion budget
// (max_completion_tokens, else max_tokens, else the default).
func estimateTokens(req chatRequest, bodyBytes int) (prompt, completion int64) {
	prompt = clampEstimate(int64(bodyBytes) / bytesPerToken)
	completion = defaultCompletionEstimate
	switch {
	case req.MaxCompletionTokens != nil:
		completion = *req.MaxCompletionTokens
	case req.MaxTokens != nil:
		completion = *req.MaxTokens
	}
	return prompt, clampEstimate(completion)
}

func clampEstimate(tokens int64) int64 {
	if tokens < 0 {
		return 0
	}
	if tokens > maxEstimateTokens {
		return maxEstimateTokens
	}
	return tokens
}

// priceSnapshot renders the price in force for this request. Snapshot only
// errors on the call track, which the token-track guard above already
// rejects — a nil here would break the audit trail, so it screams in the log.
func priceSnapshot(price pricing.Price) []byte {
	snapshot, err := price.Snapshot()
	if err != nil {
		log.Printf("relay: price snapshot for %s: %v", price.PublicModel, err)
		return nil
	}
	return snapshot
}

func (h *Handlers) recordUsage(ctx context.Context, entry usage.Log) {
	if _, err := h.Usage.Insert(ctx, entry); err != nil {
		// 用量日志是审计唯一依据,写失败必须留下服务端痕迹。
		log.Printf("relay: record usage %+v: %v", entry, err)
	}
}

func (h *Handlers) failInternal(c *gin.Context, err error) {
	log.Printf("relay: %s %s: %v", c.Request.Method, c.Request.URL.Path, err)
	apierr.OpenAI(c, http.StatusInternalServerError, "internal_error", TypeServerError, "The gateway hit an internal error.")
}
