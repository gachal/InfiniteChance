// Package pricing implements the gateway's dual-track model pricing: chat
// models bill by token with an upstream-cost multiplier (ratio track), image
// and video models bill per generated item in CNY with a size coefficient
// (item track). All amounts are integer micro-CNY like the quota ledger, so
// billing arithmetic never touches floats; the admin API converts at the edge.
package pricing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/big"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gachal/InfiniteChance/internal/apikey"
)

// Unit names a billing track. TokenTrack bills chat usage by token counts
// times a ratio; the item track bills per generated unit in CNY with a
// size coefficient — UnitCall for images (07 号票), UnitSecond for video
// (08 号票:单价按秒,系数按分辨率). Both share CallPrice arithmetic; the
// unit only decides which requests may use the row and what usage rows log.
// UnitCharacter bills TTS by input characters (56 号票:单价按万字符,
// 服务端自算字符数,预扣即实结);按 Token 计费的 TTS(99 号票)走 UnitToken,
// 按上游 usage 多退少补。
type Unit string

const (
	UnitToken     Unit = "token"
	UnitCall      Unit = "call"
	UnitSecond    Unit = "second"
	UnitCharacter Unit = "character"
)

// ErrNotFound reports a public model with no price row.
var ErrNotFound = errors.New("pricing: not found")

const (
	// ModelNameRunes matches the channel package's model-name bound so a
	// mapping key can always be priced.
	ModelNameRunes = 200
	// MaxCNYPerMTokens bounds a per-million-token price at $10,000 — a
	// typo shield, not a business rule.
	MaxCNYPerMTokens = 10_000
	// MaxRatio bounds the multiplier at ×1000 for the same reason.
	MaxRatio = 1_000
	// MaxCNYPerCall bounds a per-item (per image) price at $1,000.
	MaxCNYPerCall = 1_000
	// MaxFactor bounds a size coefficient at ×1000.
	MaxFactor = 1_000
	// MaxSizeRunes bounds a size key (e.g. "1024x1024").
	MaxSizeRunes = 64
	// MaxCallItems bounds how many items one request may bill for — the
	// relay enforces it on the client's n, here it shields the arithmetic.
	MaxCallItems = 100
	// MaxCNYPer10KChars bounds a per-10k-chars TTS price at ¥1000 (56 号票)
	// — a typo shield, not a business rule.
	MaxCNYPer10KChars = 1_000
	// MaxTokensPerSecond bounds one per-second token conversion rate in the
	// video token track's estimate table (25 号票) — a typo shield, not a
	// business rule. 100k tokens/s is orders above any vendor's published
	// conversion.
	MaxTokensPerSecond = 100_000
)

// ChargeMicros' division denominators: prices are per million tokens and
// ratios/factors are in micro-units, so (tokens × micros-per-M × ratio-micros)
// divides by 1e6 × 1e6 to land on micro-CNY; per-item prices multiply by
// factor-micros and divide by 1e6.
const (
	mtokensDenom = 1_000_000
	ratioDenom   = 1_000_000
	factorDenom  = 1_000_000
	// charsDenom divides the character track: prices are per 10k chars, so
	// (chars × micros-per-10k) / 10000 lands on micro-CNY.
	charsDenom = 10_000
)

// TokenPrice is the token-track price of one public model. Costs are the
// upstream's micro-CNY per million tokens; the key is charged
// upstream cost × ratio (RatioMicros = 1e6 means ×1.0, at cost).
//
// 视频模型也可配 token 轨(25 号票):实际消耗体现在 output tokens(厂商
// 实报 completion_tokens)。提交时的预扣按估算表折算 —— 键 = size 档位串
// (如 "720p"),值 = 该档每秒 token 数(取值按火山公布的折算填,如
// 720p ≈ 1248×704×25/1024 ≈ 21,465);size 未传或档位未配落
// DefaultTokensPerSecond 兜底。聊天 token 价两者皆空,估算为 0。
type TokenPrice struct {
	InputMicrosPerMTokens  int64              `json:"input_micros_per_mtokens"`
	OutputMicrosPerMTokens int64              `json:"output_micros_per_mtokens"`
	RatioMicros            int64              `json:"ratio_micros"`
	SizeTokensPerSecond    map[string]float64 `json:"size_tokens_per_second,omitempty"` // size 档位 → 每秒 token 数(视频轨预扣估算)
	DefaultTokensPerSecond float64            `json:"default_tokens_per_second,omitempty"`
}

// HasVideoRates reports whether this token price carries the video
// conversion table — the discriminator between a chat token row (whole
// table empty) and a video token row (25 号票). Editor catalogs use it to
// route token-track models to the right directory.
func (t TokenPrice) HasVideoRates() bool {
	return len(t.SizeTokensPerSecond) > 0 || t.DefaultTokensPerSecond > 0
}

// EstimateVideoTokens produces the video token track's submit-time guess:
// the per-second conversion rate for the requested size (default scalar
// when the size is absent or unconfigured) times the seconds, rounded up —
// the pre-deduction never underestimates. A price with no conversion table
// at all (every chat token row) estimates 0.
func (t TokenPrice) EstimateVideoTokens(size string, seconds int64) int64 {
	if seconds < 1 {
		return 0
	}
	rate := t.DefaultTokensPerSecond
	if r, ok := t.SizeTokensPerSecond[size]; ok && r > 0 {
		rate = r
	}
	if rate <= 0 {
		return 0
	}
	return int64(math.Ceil(rate * float64(seconds)))
}

// CallPrice is the call-track price of one public model: a CNY unit price
// per generated item (一张图一次), multiplied by a per-size coefficient.
// Sizes without a configured entry bill at exactly ×1.0, so a coefficient
// table only needs the non-default sizes.
type CallPrice struct {
	CNYPerCallMicros int64            `json:"cny_per_call_micros"`
	SizeFactorMicros map[string]int64 `json:"size_factor_micros,omitempty"` // 尺寸 → 系数(1e6 = ×1.0)
}

// FactorMicros returns the size's coefficient in micro-units (1e6 = ×1.0),
// defaulting to exactly ×1.0 for unconfigured sizes.
func (c CallPrice) FactorMicros(size string) int64 {
	if f, ok := c.SizeFactorMicros[size]; ok && f >= 0 {
		return f
	}
	return factorDenom
}

// ChargeMicros computes what n items of this size cost the key: per item
// ⌈unit price × size factor⌉ rounded up to whole micros, times n, so billed
// amounts never drift below true cost. n below 1 (or a free model) yields 0.
// The multiply runs in big.Int — unit price × factor × n can overflow int64
// at legitimate upper bounds.
func (c CallPrice) ChargeMicros(size string, n int64) int64 {
	if n < 1 {
		return 0
	}
	perItem := new(big.Int).Mul(big.NewInt(c.CNYPerCallMicros), big.NewInt(c.FactorMicros(size)))
	q, rem := new(big.Int).QuoRem(perItem, big.NewInt(factorDenom), new(big.Int))
	if rem.Sign() > 0 {
		q.Add(q, big.NewInt(1))
	}
	q.Mul(q, big.NewInt(n))
	if !q.IsInt64() {
		return math.MaxInt64
	}
	return q.Int64()
}

// CharacterPrice is the character-track price of one public model (56 号票,
// TTS): a CNY unit price per 10k input characters. The billed character
// count is computed server-side from the request text — CJK 汉字与全角计 2、
// 其余 rune 计 1 —— the client's own counts are never trusted.
type CharacterPrice struct {
	CNYPer10KCharsMicros int64 `json:"cny_per_10k_chars_micros"` // 微人民币/万字符
}

// ChargeMicros computes what chars billable characters cost the key:
// ⌈chars × unit price / 10000⌉ rounded up to whole micros, so the smallest
// fragment of a character still lands on a whole micro and billed amounts
// never drift below true cost. chars below 1 (or a free model) yield 0. The
// multiply runs in big.Int — chars × per-10k price can overflow int64 at
// legitimate upper bounds.
func (p CharacterPrice) ChargeMicros(chars int64) int64 {
	if chars < 1 {
		return 0
	}
	num := new(big.Int).Mul(big.NewInt(chars), big.NewInt(p.CNYPer10KCharsMicros))
	q, rem := new(big.Int).QuoRem(num, big.NewInt(charsDenom), new(big.Int))
	if rem.Sign() > 0 {
		q.Add(q, big.NewInt(1))
	}
	if !q.IsInt64() {
		return math.MaxInt64
	}
	return q.Int64()
}

// Capability is a model-level capability (88 号票): the price row doubles as
// the model's registry row, so capability is an objective property of the
// public model itself, independent of which channel it hangs on. The first
// six values share the channel capability words (channel capability bits stay
// the /v1 scheduling coarse filter, untouched); the seventh, panorama, is
// model-layer only — panorama models go through images channels with
// scene_type=3d_panorama but list only in the panorama node dropdown, never
// in the plain image dropdown.
type Capability string

const (
	CapChat     Capability = "chat"
	CapImages   Capability = "images"
	CapVideos   Capability = "videos"
	CapAudio    Capability = "audio"
	CapMusic    Capability = "music"
	CapSfx      Capability = "sfx"
	CapPanorama Capability = "panorama" // 模型层独有,渠道能力位没有此值
)

// SupportedCapabilities lists what a price row may declare.
var SupportedCapabilities = []Capability{CapChat, CapImages, CapVideos, CapAudio, CapMusic, CapSfx, CapPanorama}

// capabilitiesForUnit is the per-track allowed set (Q7a): non-empty
// capabilities must be a subset of the row's track set. It constrains which
// capabilities are legal *on a track*, not which track a capability belongs
// to — 台词合成(audio)既可按字符计费(56 号票,字符轨)也可按 Token 计费
// (99 号票,token 轨),所以 audio 同时落在两个集合里,集合之间在它上面重叠。
// Cross-track multi-capability models still cannot exist under
// one-model-one-row billing, so anything the validation catches is a config
// slip.
func capabilitiesForUnit(u Unit) []Capability {
	switch u {
	case UnitToken:
		return []Capability{CapChat, CapVideos, CapAudio}
	case UnitCharacter:
		return []Capability{CapAudio}
	case UnitCall:
		return []Capability{CapImages, CapMusic, CapPanorama}
	case UnitSecond:
		return []Capability{CapVideos, CapSfx}
	}
	return nil
}

// Price is one public model's price row: the track discriminator plus
// exactly one track payload.
type Price struct {
	PublicModel string
	Unit        Unit
	// Capabilities 是模型能力声明(88 号票):空 = 合法状态,模型不出现在
	// 任何目录下拉(显式开启原则);非空时 Normalize 校验为轨道允许集子集。
	Capabilities []string
	Token        *TokenPrice     // Unit == UnitToken 时非 nil
	Call         *CallPrice      // Unit == UnitCall/UnitSecond 时非 nil
	Character    *CharacterPrice // Unit == UnitCharacter 时非 nil(56 号票)
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// HasCapability reports whether the price row declares c. Empty capabilities
// declare nothing — the model shows up in no catalog dropdown until an
// admin opts it in.
func (p Price) HasCapability(c Capability) bool {
	return slices.Contains(p.Capabilities, string(c))
}

// SpeechTrack reports whether the row can bill 台词合成: the character track
// (56 号票,预扣即实结)or the token track(99 号票,按上游 usage 实结). The
// gateway's speech handler and audio catalog and the canvas submit pre-check
// all read it, so the three cannot drift apart.
func (p Price) SpeechTrack() bool {
	return p.Unit == UnitCharacter && p.Character != nil ||
		p.Unit == UnitToken && p.Token != nil
}

// ChargeMicros computes what a request costs the key: ceil of upstream cost
// times ratio, rounded up to whole micros so billed amounts never drift
// below true cost. Zero token counts or a free model yield 0. The multiply
// runs in big.Int — micros-per-M × ratio × token counts can overflow int64
// at legitimate upper bounds.
func (t TokenPrice) ChargeMicros(promptTokens, completionTokens int64) int64 {
	if promptTokens < 0 {
		promptTokens = 0
	}
	if completionTokens < 0 {
		completionTokens = 0
	}
	num := new(big.Int).Mul(big.NewInt(promptTokens), big.NewInt(t.InputMicrosPerMTokens))
	num.Add(num, new(big.Int).Mul(big.NewInt(completionTokens), big.NewInt(t.OutputMicrosPerMTokens)))
	num.Mul(num, big.NewInt(t.RatioMicros))

	den := new(big.Int).Mul(big.NewInt(mtokensDenom), big.NewInt(ratioDenom))
	q, rem := new(big.Int).QuoRem(num, den, new(big.Int))
	if rem.Sign() > 0 {
		q.Add(q, big.NewInt(1))
	}
	if !q.IsInt64() {
		return math.MaxInt64
	}
	return q.Int64()
}

// Snapshot renders the price as it applied to one request, for the usage
// log's 倍率快照: audits must be able to recompute the charge even after the
// price row changes later. The call track should prefer CallSnapshot, which
// also records the request facts the charge derives from.
func (p Price) Snapshot() (json.RawMessage, error) {
	s := struct {
		Unit      Unit            `json:"unit"`
		Token     *TokenPrice     `json:"token,omitempty"`
		Call      *CallPrice      `json:"call,omitempty"`
		Character *CharacterPrice `json:"character,omitempty"`
	}{Unit: p.Unit}
	switch p.Unit {
	case UnitToken:
		s.Token = p.Token
	case UnitCall:
		s.Call = p.Call
	case UnitCharacter:
		s.Character = p.Character
	}
	return json.Marshal(s)
}

// CallSnapshot renders the item-track price plus the request facts the
// charge derives from — the requested size and the billed item count n
// (张 for images, 秒 for video). Unlike the token track (usage comes from
// the vendor's report), an item-track charge cannot be recomputed from the
// row alone without them.
func (p Price) CallSnapshot(size string, n int64) (json.RawMessage, error) {
	if p.Unit != UnitCall && p.Unit != UnitSecond {
		return nil, fmt.Errorf("pricing: call snapshot of a %s-track price", p.Unit)
	}
	s := struct {
		Unit    Unit       `json:"unit"`
		Call    *CallPrice `json:"call,omitempty"`
		Request struct {
			Size string `json:"size"`
			N    int64  `json:"n"`
		} `json:"request"`
	}{Unit: p.Unit, Call: p.Call}
	s.Request.Size = size
	s.Request.N = n
	return json.Marshal(s)
}

// CharacterSnapshot renders the character-track price plus the request fact
// the charge derives from — the server-side billable character count (56
// 号票). The charge is exact at request time (预扣即实结), the snapshot is
// what lets an audit recompute it from the usage row alone.
func (p Price) CharacterSnapshot(chars int64) (json.RawMessage, error) {
	if p.Unit != UnitCharacter {
		return nil, fmt.Errorf("pricing: character snapshot of a %s-track price", p.Unit)
	}
	s := struct {
		Unit      Unit            `json:"unit"`
		Character *CharacterPrice `json:"character,omitempty"`
		Request   struct {
			Chars int64 `json:"chars"`
		} `json:"request"`
	}{Unit: p.Unit, Character: p.Character}
	s.Request.Chars = chars
	return json.Marshal(s)
}

// Normalize validates and canonicalizes a Price. It enforces the dual-track
// invariant: the unit decides the payload, exactly one of the two may be
// present.
func (p Price) Normalize() (Price, error) {
	p.PublicModel = strings.TrimSpace(p.PublicModel)
	if p.PublicModel == "" {
		return p, fmt.Errorf("公开模型名不能为空")
	}
	if utf8.RuneCountInString(p.PublicModel) > ModelNameRunes {
		return p, fmt.Errorf("公开模型名最多 %d 个字符", ModelNameRunes)
	}
	switch p.Unit {
	case UnitToken:
		if p.Token == nil {
			return p, fmt.Errorf("token 计价需要输入/输出单价与倍率")
		}
		if p.Call != nil {
			return p, fmt.Errorf("token 计价不能带按次价格")
		}
		if p.Character != nil {
			return p, fmt.Errorf("token 计价不能带字符价格")
		}
		t := *p.Token
		if err := validatePerMTokens("输入单价", t.InputMicrosPerMTokens); err != nil {
			return p, err
		}
		if err := validatePerMTokens("输出单价", t.OutputMicrosPerMTokens); err != nil {
			return p, err
		}
		if t.RatioMicros < 0 || t.RatioMicros > MaxRatio*ratioDenom {
			return p, fmt.Errorf("倍率需在 0 到 %g 之间", float64(MaxRatio))
		}
		// 视频轨的预扣估算表(25 号票):聊天 token 价可整表留空。
		if len(t.SizeTokensPerSecond) > maxFactorEntries {
			return p, fmt.Errorf("秒折算表最多 %d 条", maxFactorEntries)
		}
		rates := make(map[string]float64, len(t.SizeTokensPerSecond))
		for size, r := range t.SizeTokensPerSecond {
			size = strings.TrimSpace(size)
			if size == "" {
				return p, fmt.Errorf("秒折算表的档位名不能为空")
			}
			if utf8.RuneCountInString(size) > MaxSizeRunes {
				return p, fmt.Errorf("档位名最多 %d 个字符", MaxSizeRunes)
			}
			if r < 0 || r > MaxTokensPerSecond {
				return p, fmt.Errorf("秒折算率需在 0 到 %d 之间", MaxTokensPerSecond)
			}
			if r > 0 {
				rates[size] = r // 0 折算与未配同义,折叠掉,空表不落库
			}
		}
		t.SizeTokensPerSecond = rates
		if t.DefaultTokensPerSecond < 0 || t.DefaultTokensPerSecond > MaxTokensPerSecond {
			return p, fmt.Errorf("缺省折算率需在 0 到 %d 之间", MaxTokensPerSecond)
		}
		p.Token = &t
	case UnitCall, UnitSecond:
		if p.Call == nil {
			return p, fmt.Errorf("%s计价需要 人民币单价", unitLabel(p.Unit))
		}
		if p.Token != nil {
			return p, fmt.Errorf("%s计价不能带 token 价格", unitLabel(p.Unit))
		}
		if p.Character != nil {
			return p, fmt.Errorf("%s计价不能带字符价格", unitLabel(p.Unit))
		}
		c := *p.Call
		if c.CNYPerCallMicros < 0 || c.CNYPerCallMicros > MaxCNYPerCall*apikey.MicrosPerCNY {
			return p, fmt.Errorf("%s单价需在 0 到 %d 元之间", unitLabel(p.Unit), MaxCNYPerCall)
		}
		if len(c.SizeFactorMicros) > maxFactorEntries {
			return p, fmt.Errorf("尺寸系数最多 %d 条", maxFactorEntries)
		}
		factors := make(map[string]int64, len(c.SizeFactorMicros))
		for size, f := range c.SizeFactorMicros {
			size = strings.TrimSpace(size)
			if size == "" {
				return p, fmt.Errorf("尺寸系数的尺寸名不能为空")
			}
			if utf8.RuneCountInString(size) > MaxSizeRunes {
				return p, fmt.Errorf("尺寸名最多 %d 个字符", MaxSizeRunes)
			}
			if f < 0 || f > MaxFactor*factorDenom {
				return p, fmt.Errorf("尺寸系数需在 0 到 %g 之间", float64(MaxFactor))
			}
			factors[size] = f
		}
		c.SizeFactorMicros = factors
		p.Call = &c
	case UnitCharacter:
		if p.Character == nil {
			return p, fmt.Errorf("字符计价需要 人民币单价")
		}
		if p.Token != nil || p.Call != nil {
			return p, fmt.Errorf("字符计价不能带 token/按次价格")
		}
		c := *p.Character
		if c.CNYPer10KCharsMicros < 0 || c.CNYPer10KCharsMicros > MaxCNYPer10KChars*apikey.MicrosPerCNY {
			return p, fmt.Errorf("字符单价需在 0 到 %d 元/万字符之间", MaxCNYPer10KChars)
		}
		p.Character = &c
	default:
		return p, fmt.Errorf("未知计价单位:%s", p.Unit)
	}
	// 88 号票:能力声明校验放在轨道校验之后 —— 未知单位先被轨道分支拒绝,
	// 能力校验只对合法轨道生效。空合法,非空必须 ⊆ 轨道允许集。
	caps, err := normalizeCapabilities(p.Capabilities, p.Unit)
	if err != nil {
		return p, err
	}
	p.Capabilities = caps
	return p, nil
}

// normalizeCapabilities validates and canonicalizes a capability declaration
// (88 号票): trim, per-value check against the track's allowed set, dedupe
// keeping first occurrence. Empty stays empty — that is the legal "list in no
// dropdown" state, not an error.
func normalizeCapabilities(raw []string, u Unit) ([]string, error) {
	allowed := capabilitiesForUnit(u)
	caps := make([]string, 0, len(raw))
	seen := make(map[string]bool, len(raw))
	for _, c := range raw {
		c = strings.TrimSpace(c)
		if c == "" {
			return nil, fmt.Errorf("能力值不能为空")
		}
		if !slices.Contains(allowed, Capability(c)) {
			allowedStr := make([]string, 0, len(allowed))
			for _, a := range allowed {
				allowedStr = append(allowedStr, string(a))
			}
			return nil, fmt.Errorf("能力 %q 不在 %s 轨允许集内(允许:%s)", c, u, strings.Join(allowedStr, ", "))
		}
		if seen[c] {
			continue
		}
		seen[c] = true
		caps = append(caps, c)
	}
	return caps, nil
}

// maxFactorEntries bounds the size-coefficient table like the channel
// package bounds model maps.
const maxFactorEntries = 100

// unitLabel names a unit in admin-facing validation messages.
func unitLabel(u Unit) string {
	switch u {
	case UnitSecond:
		return "按秒"
	case UnitCharacter:
		return "按字符"
	default:
		return "按次"
	}
}

func validatePerMTokens(label string, micros int64) error {
	if micros < 0 || micros > MaxCNYPerMTokens*mtokensDenom {
		return fmt.Errorf("%s需在 0 到 %d 元/百万 token 之间", label, MaxCNYPerMTokens)
	}
	return nil
}

// Store persists public-model prices. The MySQL implementation backs the
// gateway; returned rows always carry timestamps.
type Store interface {
	List(ctx context.Context) ([]Price, error)
	// ByModel returns the price for a public model or ErrNotFound.
	ByModel(ctx context.Context, publicModel string) (Price, error)
	// Upsert creates or replaces the row for Price.PublicModel.
	Upsert(ctx context.Context, p Price) (Price, error)
	// Delete removes the row or reports ErrNotFound.
	Delete(ctx context.Context, publicModel string) error
}
