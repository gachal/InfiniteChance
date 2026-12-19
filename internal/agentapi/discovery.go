package agentapi

import (
	"context"
	"errors"
	"time"

	"github.com/gachal/InfiniteChance/internal/asset"
	"github.com/gachal/InfiniteChance/internal/canvas"
	"github.com/gachal/InfiniteChance/internal/canvastask"
	"github.com/gachal/InfiniteChance/internal/pricing"
	"github.com/gachal/InfiniteChance/internal/promptgen"

	"github.com/gachal/InfiniteChance/internal/assistant"
)

// ModelGroup 是一类模型的目录:模型名 + 随行单价(人类人民币,与前端预估同源)。
type ModelGroup struct {
	Models []string                        `json:"models"`
	Prices map[string]pricing.PriceSummary `json:"prices"`
}

func emptyGroup() ModelGroup {
	return ModelGroup{Models: []string{}, Prices: map[string]pricing.PriceSummary{}}
}

// Limits 是 Agent 面各入参的上限。与 internal/canvastask 的校验常量同值;
// 那里有几个未导出,这里照抄一份 —— 改动须两侧同改(Submit 仍是裁决方,
// 这里的数字只用于告诉调用方边界)。
type Limits struct {
	ImageRefs        int `json:"image_refs_max"`
	VideoRefs        int `json:"video_refs_max"`
	PromptRunes      int `json:"prompt_max_runes"`
	MusicPromptRunes int `json:"music_prompt_max_runes"`
	LyricsRunes      int `json:"lyrics_max_runes"`
	SpeechTextRunes  int `json:"speech_text_max_runes"`
	VideoSecondsMax  int `json:"video_seconds_max"`
	SfxSecondsMin    int `json:"sfx_seconds_min"`
	SfxSecondsMax    int `json:"sfx_seconds_max"`
	WaitSecondsMax   int `json:"wait_seconds_max"`
}

// maxWait 是 wait_seconds 的上限:再长就该让调用方自己轮询了。
const maxWait = 300

var agentLimits = Limits{
	ImageRefs:        9,
	VideoRefs:        9,
	PromptRunes:      8000,
	MusicPromptRunes: 2000,
	LyricsRunes:      3500,
	SpeechTextRunes:  600,
	VideoSecondsMax:  100,
	SfxSecondsMin:    1,
	SfxSecondsMax:    30,
	WaitSecondsMax:   maxWait,
}

// Capabilities 是 list_capabilities 的应答:一次给出每类生成的可用模型、
// 单价、入参上限与使用要点 —— agent 开工前调它一次,不必逐个探目录。
type Capabilities struct {
	Image    canvastask.ModelCatalog `json:"image"`
	Panorama canvastask.ModelCatalog `json:"panorama"`
	Video    canvastask.ModelCatalog `json:"video"`
	Music    ModelGroup              `json:"music"`
	Sfx      ModelGroup              `json:"sfx"`
	// Speech 与 Voice 同出网关的 audio 目录:Speech 是台词合成可用的合成
	// 模型,Voice 是音色定制可选的 target_model。
	Speech     ModelGroup                 `json:"speech"`
	Voice      ModelGroup                 `json:"voice"`
	Prompt     promptgen.ModelCatalog     `json:"prompt"`
	Templates  []promptgen.TemplateOption `json:"templates"`
	SheetTypes []string                   `json:"sheet_types"`
	Limits     Limits                     `json:"limits"`
	Notes      []string                   `json:"notes"`
}

// agentNotes 是给 agent 的使用要点,随 capabilities 一起下发。
var agentNotes = []string{
	"生成类调用都返回任务:status 为 queued / running 时用 get_task(task_id, wait_seconds) 等待;视频与音乐通常是分钟级",
	"只有视频任务可以取消(cancel_task);失败的任务可以 retry_task 原地重试",
	"参考输入(image_refs / image_ref / refs[].url / audio_ref / sample_ref)收 http(s) 地址或素材的 asset.ref",
	"传 canvas_id 可把产物落成画布节点(不给 node_id 则由服务端新建节点);不传只进素材库",
	"所有生成费用记在调用方 key 的额度上;预扣、结算、退款与网关 /v1 同一套流水",
	"生图是同步调用(通常十几秒),视频与音乐是分钟级异步任务;wait_seconds 只是便利,到点没完就带 task_id 回来,任务照常跑",
	"画布服务重启会中断在途的异步任务(调用方凭据只存在进程内存里):任务转 failed 并带 remote_task_id,重新提交即可",
	"inject_ip_style=true 时在 prompt 前加上所属 IP 的画面风格段",
	"size / ratio / seconds 原样上送模型:取值以各模型厂商口径为准,不传走厂商缺省",
}

// Capabilities 汇总全部目录。网关代理的三个目录(audio / music / sfx)取不到
// 时降级为空目录并在 Notes 里说明 —— 本地算得出的部分照常返回,不让一次
// 网关抖动把整个能力清单拖垮。
func (s *Service) Capabilities(ctx context.Context) (Capabilities, error) {
	caps := Capabilities{
		Music:      emptyGroup(),
		Sfx:        emptyGroup(),
		Speech:     emptyGroup(),
		Voice:      emptyGroup(),
		Templates:  []promptgen.TemplateOption{},
		SheetTypes: append([]string{}, canvastask.SheetTypes...),
		Limits:     agentLimits,
		Notes:      append([]string{}, agentNotes...),
	}
	if s.deps.TaskCatalogs == nil || s.deps.PromptCatalog == nil || s.deps.Templates == nil {
		return Capabilities{}, failStore("capabilities", errors.New("catalog hosts not wired"))
	}
	var err error
	if caps.Image, err = s.deps.TaskCatalogs.ImageCatalog(ctx, pricing.CapImages); err != nil {
		return Capabilities{}, failStore("image catalog", err)
	}
	if caps.Panorama, err = s.deps.TaskCatalogs.ImageCatalog(ctx, pricing.CapPanorama); err != nil {
		return Capabilities{}, failStore("panorama catalog", err)
	}
	if caps.Video, err = s.deps.TaskCatalogs.VideoCatalog(ctx); err != nil {
		return Capabilities{}, failStore("video catalog", err)
	}
	if caps.Prompt, err = s.deps.PromptCatalog.PromptCatalog(ctx); err != nil {
		return Capabilities{}, failStore("prompt catalog", err)
	}
	if caps.Templates, err = s.deps.Templates.TemplateCatalog(ctx); err != nil {
		return Capabilities{}, failStore("template catalog", err)
	}
	if s.deps.Gateway != nil {
		if audio, aerr := s.deps.Gateway.ListAudioModels(ctx); aerr == nil {
			caps.Speech, caps.Voice = groupOf(audio.Models, audio.Prices), groupOf(audio.Models, audio.Prices)
		}
		if music, merr := s.deps.Gateway.ListMusicModels(ctx); merr == nil {
			caps.Music = groupOf(music.Models, music.Prices)
		}
		if sfx, serr := s.deps.Gateway.ListSfxModels(ctx); serr == nil {
			caps.Sfx = groupOf(sfx.Models, sfx.Prices)
		}
	}
	if len(caps.Speech.Models) == 0 && len(caps.Music.Models) == 0 && len(caps.Sfx.Models) == 0 {
		caps.Notes = append(caps.Notes, "音频类目录(台词合成 / 音色 / 配乐 / 音效)暂时取不到:网关未配置或不可达,这几类生成此刻不可用")
	}
	return caps, nil
}

func groupOf(models []string, prices map[string]pricing.PriceSummary) ModelGroup {
	g := emptyGroup()
	if len(models) > 0 {
		g.Models = append([]string{}, models...)
	}
	if len(prices) > 0 {
		g.Prices = prices
	}
	return g
}

// CanvasSummary 是 list_canvases 的一行:够 agent 挑画布、判断归属与规模。
type CanvasSummary struct {
	ID        int64     `json:"id"`
	Name      string    `json:"name"`
	IPID      int64     `json:"ip_id"`
	IPName    string    `json:"ip_name"`
	Type      string    `json:"type"`
	Version   int64     `json:"version"`
	UpdatedAt time.Time `json:"updated_at"`
}

// ListCanvases 列出全部画布(新到旧)—— 落画布前先用它挑 canvas_id。列表
// 刻意不带图与节点数(画布列表是轻查询,不加载图 JSON):要看画布里有什么
// 用 ReadCanvas。
func (s *Service) ListCanvases(ctx context.Context) ([]CanvasSummary, error) {
	if s.deps.Canvases == nil {
		return nil, failStore("list canvases", errors.New("canvas store not wired"))
	}
	list, err := s.deps.Canvases.List(ctx, 0)
	if err != nil {
		return nil, failStore("list canvases", err)
	}
	out := make([]CanvasSummary, 0, len(list))
	for _, cv := range list {
		out = append(out, CanvasSummary{
			ID: cv.ID, Name: cv.Name, IPID: cv.IPID, IPName: cv.IPName, Type: cv.Type,
			Version: cv.Version, UpdatedAt: cv.UpdatedAt,
		})
	}
	return out, nil
}

// ReadCanvas 读取一张画布的结构(节点清单 + 连线),与画布助手的 read_canvas
// 同一份解析(摘要截断、节点数上限都在那里)。
func (s *Service) ReadCanvas(ctx context.Context, canvasID int64) (assistant.CanvasOverview, error) {
	if s.deps.Canvases == nil {
		return assistant.CanvasOverview{}, failStore("read canvas", errors.New("canvas store not wired"))
	}
	ov, err := assistant.ReadCanvas(ctx, s.deps.Canvases, canvasID)
	switch {
	case err == nil:
		return ov, nil
	case errors.Is(err, canvas.ErrNotFound):
		return assistant.CanvasOverview{}, notFoundCanvas()
	default:
		return assistant.CanvasOverview{}, failStore("read canvas", err)
	}
}

// IPAssets 是一个 IP 企划在 Agent 面上的全貌:风格段 + 角色(带造型变体,
// 设定图生成要靠 variant_id)+ 场景 + 道具。
type IPAssets struct {
	ID          int64         `json:"id"`
	Name        string        `json:"name"`
	Description string        `json:"description"`
	Style       string        `json:"style"`
	Characters  []IPCharacter `json:"characters"`
	Scenes      []IPEntity    `json:"scenes"`
	Props       []IPEntity    `json:"props"`
}

type IPCharacter struct {
	ID          int64       `json:"id"`
	Name        string      `json:"name"`
	Alias       string      `json:"alias"`
	Description string      `json:"description"`
	Detail      string      `json:"detail"`
	Variants    []IPVariant `json:"variants"`
}

// IPVariant 是一个造型变体:generate_character_sheets 用 variant_id 指定它。
type IPVariant struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	Note    string `json:"note"`
	Palette string `json:"palette"`
}

// IPEntity 是场景 / 道具行(字段与角色行同形,只是没有变体)。
type IPEntity = IPCharacter

// ListIPAssets 列出 IP 资产库。ipID > 0 只取那一个(不存在 404);0 取全部。
func (s *Service) ListIPAssets(ctx context.Context, ipID int64) ([]IPAssets, error) {
	if s.deps.IPs == nil || s.deps.Characters == nil || s.deps.Scenes == nil || s.deps.Props == nil {
		return nil, failStore("list ip assets", errors.New("ip stores not wired"))
	}
	ips, err := s.deps.IPs.ListIPs(ctx)
	if err != nil {
		return nil, failStore("list ips", err)
	}
	out := make([]IPAssets, 0, len(ips))
	found := false
	for _, ip := range ips {
		if ipID > 0 && ip.ID != ipID {
			continue
		}
		found = true
		row := IPAssets{ID: ip.ID, Name: ip.Name, Description: ip.Description, Style: ip.Style,
			Characters: []IPCharacter{}, Scenes: []IPEntity{}, Props: []IPEntity{}}
		chars, err := s.deps.Characters.ListCharacters(ctx, ip.ID)
		if err != nil {
			return nil, failStore("list characters", err)
		}
		for _, ch := range chars {
			c := IPCharacter{ID: ch.ID, Name: ch.Name, Alias: ch.Alias, Description: ch.Description,
				Detail: ch.Detail, Variants: []IPVariant{}}
			for _, v := range ch.Variants {
				c.Variants = append(c.Variants, IPVariant{ID: v.ID, Name: v.Name, Note: v.Note, Palette: v.Palette})
			}
			row.Characters = append(row.Characters, c)
		}
		scenes, err := s.deps.Scenes.ListScenes(ctx, ip.ID)
		if err != nil {
			return nil, failStore("list scenes", err)
		}
		for _, sc := range scenes {
			row.Scenes = append(row.Scenes, IPEntity{ID: sc.ID, Name: sc.Name, Alias: sc.Alias,
				Description: sc.Description, Detail: sc.Detail})
		}
		props, err := s.deps.Props.ListProps(ctx, ip.ID)
		if err != nil {
			return nil, failStore("list props", err)
		}
		for _, p := range props {
			row.Props = append(row.Props, IPEntity{ID: p.ID, Name: p.Name, Alias: p.Alias,
				Description: p.Description, Detail: p.Detail})
		}
		out = append(out, row)
	}
	if ipID > 0 && !found {
		return nil, notFoundIP()
	}
	return out, nil
}

// VoiceView 是一行音色台账:generate_speech 用 ID 作 voice_ledger_id。只有
// status 为 OK 的音色能拿来合成。
type VoiceView struct {
	ID          int64      `json:"id"`
	Name        string     `json:"name"`
	Mode        string     `json:"mode"`
	Status      string     `json:"status"`
	TargetModel string     `json:"target_model"`
	Prompt      string     `json:"voice_prompt,omitempty"`
	Preview     *AssetView `json:"preview,omitempty"`
}

// ListVoices 列出音色台账(新到旧)。
func (s *Service) ListVoices(ctx context.Context) ([]VoiceView, error) {
	if s.deps.Voices == nil {
		return nil, failStore("list voices", errors.New("voice store not wired"))
	}
	voices, err := s.deps.Voices.List(ctx)
	if err != nil {
		return nil, failStore("list voices", err)
	}
	out := make([]VoiceView, 0, len(voices))
	for _, v := range voices {
		row := VoiceView{ID: v.ID, Name: v.Name, Mode: v.SourceMode, Status: v.Status,
			TargetModel: v.TargetModel, Prompt: v.SourcePrompt}
		if v.PreviewAssetID > 0 && s.deps.Assets != nil {
			if a, err := s.deps.Assets.Get(ctx, v.PreviewAssetID); err == nil {
				preview := s.assetView(ctx, a)
				row.Preview = &preview
			}
		}
		out = append(out, row)
	}
	return out, nil
}

// AssetFilter 是素材库列表的过滤:零值不过滤;Limit 缺省 50、至多 200。
type AssetFilter struct {
	Kind     string
	CanvasID int64
	Limit    int
	Offset   int
}

const (
	assetListDefault = 50
	assetListMax     = 200
)

// AssetRow 是素材库里的一行:引用三件套之外带出处(画布 / IP / 模型 / 提示词)。
type AssetRow struct {
	AssetView
	CanvasID   int64     `json:"canvas_id"`
	CanvasName string    `json:"canvas_name"`
	IPID       int64     `json:"ip_id"`
	Model      string    `json:"model"`
	Prompt     string    `json:"prompt"`
	CreatedAt  time.Time `json:"created_at"`
}

// ListAssets 列素材库(新到旧):agent 自己生成的自由任务产物也在其中
// (canvas_id = 0 且 ip_id = 0)。
func (s *Service) ListAssets(ctx context.Context, f AssetFilter) ([]AssetRow, error) {
	if s.deps.Assets == nil {
		return nil, failStore("list assets", errors.New("asset store not wired"))
	}
	limit := f.Limit
	if limit <= 0 {
		limit = assetListDefault
	}
	if limit > assetListMax {
		limit = assetListMax
	}
	rows, err := s.deps.Assets.List(ctx, asset.Filter{Kind: f.Kind, CanvasID: f.CanvasID,
		Limit: limit, Offset: f.Offset})
	if err != nil {
		return nil, failStore("list assets", err)
	}
	out := make([]AssetRow, 0, len(rows))
	for _, r := range rows {
		out = append(out, AssetRow{
			AssetView: s.assetView(ctx, r.Asset), CanvasID: r.CanvasID, CanvasName: r.CanvasName,
			IPID: r.IPID, Model: r.Model, Prompt: r.Prompt, CreatedAt: r.CreatedAt,
		})
	}
	return out, nil
}
