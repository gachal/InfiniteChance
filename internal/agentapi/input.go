package agentapi

import (
	"encoding/json"

	"github.com/gachal/InfiniteChance/internal/canvastask"
	"github.com/gachal/InfiniteChance/internal/promptgen"
)

// 本文件是 Agent 面入参的单一来源:每个能力一份结构体,json 标签是 REST 与
// MCP 共用的 wire 形状,jsonschema 标签是给模型看的字段说明(MCP 的
// inputSchema 由 SDK 从类型推导)。json 标签不带 omitempty 的即必填;枚举
// 取值写在说明里,裁决仍在服务端(Submit / promptgen 核心函数)。

// Common 是生成类工具的公共参数:落画布、风格注入与等待。
type Common struct {
	CanvasID      *int64    `json:"canvas_id,omitempty" jsonschema:"把产物落成这张画布的节点(先 list_canvases 挑一个);不传 = 不落画布,产物只进素材库。与 ip_id 同给时以 canvas_id 为准(IP 取画布所属)"`
	NodeID        string    `json:"node_id,omitempty" jsonschema:"绑定到画布里已有的这个节点(须与 canvas_id 同给,用 read_canvas 查节点 id);不传则由服务端新建节点"`
	Position      *Position `json:"position,omitempty" jsonschema:"新建节点的画布坐标 {x, y};不传落在图最右一列"`
	InjectIPStyle *bool     `json:"inject_ip_style,omitempty" jsonschema:"true = 在 prompt 前加上所属 IP 的画面风格段(画布任务取画布所属 IP;不落画布时配 ip_id)。只对图片 / 全景 / 视频生效,音频任务给了会报错"`
	IPID          *int64    `json:"ip_id,omitempty" jsonschema:"不落画布时产物归这个 IP 企划(用 list_ip_assets 查 id);图片 / 视频 / 全景同时是风格注入的 IP"`
	WaitSeconds   *int      `json:"wait_seconds,omitempty" jsonschema:"最多等多少秒让任务跑到终态(0–300);缺省 0 = 立即返回 task_id,之后用 get_task 等待。MCP 客户端有超时,建议不超过 60"`
}

// ImageInput 是文生图 / 图生图。image_refs 给了即图生图(edits)。
type ImageInput struct {
	Prompt     string   `json:"prompt" jsonschema:"画面描述(至多 8000 字)"`
	Model      string   `json:"model" jsonschema:"生图模型名(取自 list_capabilities 的 image.models)"`
	Size       string   `json:"size,omitempty" jsonschema:"分辨率,如 2048x2048;不传走厂商缺省"`
	Background string   `json:"background,omitempty" jsonschema:"transparent = 透明背景;其余不传"`
	ImageRefs  []string `json:"image_refs,omitempty" jsonschema:"参考图(至多 9 张):http(s) 地址或素材的 asset.ref"`
	Common
}

// PanoramaInput 是全景生图:拿一张图生成 360° 全景图。
type PanoramaInput struct {
	ImageRef string `json:"image_ref" jsonschema:"全景的源图(恰好 1 张):http(s) 地址或素材的 asset.ref"`
	Model    string `json:"model" jsonschema:"全景模型名(取自 list_capabilities 的 panorama.models)"`
	Prompt   string `json:"prompt,omitempty" jsonschema:"可留空:原生全景上游不吃提示词,非空只作溯源"`
	Common
}

// VideoRef 是视频任务的一条结构化参考。
type VideoRef struct {
	URL  string `json:"url" jsonschema:"http(s) 地址或素材的 asset.ref"`
	Kind string `json:"kind" jsonschema:"image / video / audio,须与 role 相符"`
	Role string `json:"role" jsonschema:"first_frame(首帧,至多 1)/ last_frame(尾帧,至多 1)/ reference_image(参考图,至多 9)/ reference_video(至多 1)/ reference_audio(至多 1);三类 reference 合计至多 9"`
}

// VideoInput 是文生视频 / 图生视频 / 多模态参考生视频。
type VideoInput struct {
	Prompt  string     `json:"prompt" jsonschema:"画面与运动描述(至多 8000 字)"`
	Model   string     `json:"model" jsonschema:"视频模型名(取自 list_capabilities 的 video.models)"`
	Size    string     `json:"size,omitempty" jsonschema:"分辨率档,如 1080p;不传走厂商缺省"`
	Ratio   string     `json:"ratio,omitempty" jsonschema:"宽高比,如 16:9、9:16;不传走厂商缺省"`
	Seconds *int64     `json:"seconds,omitempty" jsonschema:"时长秒数(1–100);不传 = 自动"`
	Refs    []VideoRef `json:"refs,omitempty" jsonschema:"结构化参考;不传 = 文生视频"`
	Common
}

// MusicInput 覆盖配乐 / 歌曲 / 翻唱 / 同曲换词四种形态,由字段判别(与提交
// 裁决同一口径):audio_ref + lyrics 是同曲换词(此时 prompt 可留空);只给
// audio_ref 是翻唱;lyrics + instrumental=false 是歌曲;其余是配乐。
// cover_strength 是同曲换词的旋钮,不参与判别。
type MusicInput struct {
	Prompt        string   `json:"prompt,omitempty" jsonschema:"音乐描述(至多 2000 字);除同曲换词(audio_ref + lyrics 都给)外必填"`
	Model         string   `json:"model" jsonschema:"配乐模型名(取自 list_capabilities 的 music.models)"`
	Instrumental  *bool    `json:"instrumental,omitempty" jsonschema:"true = 纯音乐(缺省);false = 带人声歌曲"`
	Lyrics        string   `json:"lyrics,omitempty" jsonschema:"歌词(至多 3500 字);instrumental=true 时不能给"`
	AudioRef      string   `json:"audio_ref,omitempty" jsonschema:"翻唱 / 同曲换词的参考音频:http(s) 地址或素材的 asset.ref"`
	CoverStrength *float64 `json:"cover_strength,omitempty" jsonschema:"同曲换词的旋律保持强度 0–1(越高越贴原曲);只对支持的同曲换词模型生效"`
	Common
}

// SfxInput 是音效生成。
type SfxInput struct {
	Text    string `json:"text" jsonschema:"音效描述(至多 2000 字)"`
	Model   string `json:"model" jsonschema:"音效模型名(取自 list_capabilities 的 sfx.models)"`
	Seconds int64  `json:"seconds" jsonschema:"时长秒数(1–30)"`
	Common
}

// SpeechInput 是台词合成:用一柄已就绪的音色把文字读出来。
type SpeechInput struct {
	Text          string `json:"text" jsonschema:"要合成的台词(至多 600 字)"`
	Model         string `json:"model,omitempty" jsonschema:"可省略:合成恒用音色登记的目标模型;给了则须与之一致,否则报错"`
	VoiceLedgerID int64  `json:"voice_ledger_id" jsonschema:"音色台账 id(用 list_voices 查,status 为 OK 的才可用)"`
	Instruction   string `json:"instruction,omitempty" jsonschema:"可选的演绎指令(至多 500 字)"`
	Common
}

// VoiceForm 是 create_voice 的入参:design 用文字描述设计音色,clone 用一段
// 音频样本克隆。不落画布 —— 音色节点的台账绑定逻辑在画布前端,这里只返回
// 台账 id。
type VoiceForm struct {
	Mode        string `json:"mode" jsonschema:"design(描述设计)或 clone(样本克隆)"`
	Name        string `json:"name" jsonschema:"音色名称(至多 255 字)"`
	TargetModel string `json:"target_model" jsonschema:"用来合成台词的模型名(取自 list_capabilities 的 voice.models)"`
	VoicePrompt string `json:"voice_prompt,omitempty" jsonschema:"design 必给:音色描述(至多 500 字)"`
	PreviewText string `json:"preview_text" jsonschema:"试听文本(15–200 字)"`
	SampleRef   string `json:"sample_ref,omitempty" jsonschema:"clone 必给:样本音频,须是素材的 asset.ref"`
	WaitSeconds *int   `json:"wait_seconds,omitempty" jsonschema:"最多等多少秒(0–300);缺省 0 = 立即返回"`
}

// CharacterSheetsInput 是角色设定图生成(成套):每个 sheet_type 一张,串行
// 提交,prompt 由服务端按类型模板 + 角色事实 + IP 风格段拼装。
type CharacterSheetsInput struct {
	CharacterID int64    `json:"character_id" jsonschema:"角色 id(用 list_ip_assets 查)"`
	VariantID   int64    `json:"variant_id" jsonschema:"造型变体 id"`
	SheetTypes  []string `json:"sheet_types,omitempty" jsonschema:"设定图类型,可多选:三视图 / 多视图 / 表情集 / 色板 / 光照色板 / 姿态;不传 = 三视图"`
	Model       string   `json:"model" jsonschema:"生图模型名(取自 list_capabilities 的 image.models)"`
	Size        string   `json:"size,omitempty" jsonschema:"分辨率;不传走厂商缺省"`
	Background  string   `json:"background,omitempty" jsonschema:"transparent = 透明背景"`
	ImageRefs   []string `json:"image_refs,omitempty" jsonschema:"参考图(至多 9 张),如该角色已有的设定图"`
	WaitSeconds *int     `json:"wait_seconds,omitempty" jsonschema:"最多等多少秒(0–300);缺省 0 = 立即返回"`
}

// ChatMedia 是提示词生成的一条媒体附件(图或视频)。
type ChatMedia struct {
	Ref  string `json:"ref" jsonschema:"http(s) 地址或素材的 asset.ref"`
	Kind string `json:"kind" jsonschema:"image 或 video"`
}

// ChatTurn 是提示词生成的一轮历史。
type ChatTurn struct {
	Role    string      `json:"role" jsonschema:"user 或 assistant"`
	Content string      `json:"content"`
	Media   []ChatMedia `json:"media,omitempty" jsonschema:"该轮的媒体附件(只应出现在 user 轮)"`
}

// GeneratePromptInput 按技能模板生成提示词(与画布 Agent 节点同一条链)。
type GeneratePromptInput struct {
	Topic            string      `json:"topic" jsonschema:"这一轮要写什么(至多 4000 字)"`
	Model            string      `json:"model" jsonschema:"提示词模型名(取自 list_capabilities 的 prompt.models)"`
	TemplateID       *int64      `json:"template_id,omitempty" jsonschema:"技能 id(取自 list_capabilities 的 templates);不传用内置通用提示词写法"`
	History          []ChatTurn  `json:"history,omitempty" jsonschema:"之前的对话轮(至多 40 条)"`
	Media            []ChatMedia `json:"media,omitempty" jsonschema:"这一轮附带的图片 / 视频(至多 4 图 + 1 视频)"`
	CharacterIDs     []int64     `json:"character_ids,omitempty" jsonschema:"要注入设定的角色 id(须属于 canvas_id 所在或 ip_id 指定的 IP)"`
	CharacterSection string      `json:"character_section,omitempty" jsonschema:"续写会话时原样回传上一轮返回的 character_section"`
	NodeID           string      `json:"node_id,omitempty" jsonschema:"关联的画布节点 id(只进来源标记)"`
	TextScope
}

// core 把 wire 入参转成 promptgen 的入参:按 JSON 形状转一次,两侧标签一致
// 即同形,Agent 面不复制一份校验。
func (in GeneratePromptInput) core() (promptgen.GenerateInput, error) {
	raw, err := json.Marshal(in)
	if err != nil {
		return promptgen.GenerateInput{}, err
	}
	var out promptgen.GenerateInput
	if err := json.Unmarshal(raw, &out); err != nil {
		return promptgen.GenerateInput{}, err
	}
	return out, nil
}

// ReversePromptInput 从视频反推提示词。
type ReversePromptInput struct {
	VideoURL string `json:"video_url" jsonschema:"要反推的视频:http(s) 地址或素材的 asset.ref"`
	Model    string `json:"model" jsonschema:"提示词模型名(取自 list_capabilities 的 prompt.models)"`
	TextScope
}

func (in ReversePromptInput) core() promptgen.ReverseInput {
	return promptgen.ReverseInput{VideoURL: in.VideoURL, Model: in.Model}
}

// AnalyzeMediaInput 分析图片或视频。
type AnalyzeMediaInput struct {
	MediaURL  string `json:"media_url" jsonschema:"要分析的媒体:http(s) 地址或素材的 asset.ref"`
	MediaKind string `json:"media_kind" jsonschema:"image 或 video"`
	Model     string `json:"model" jsonschema:"提示词模型名(取自 list_capabilities 的 prompt.models)"`
	TextScope
}

func (in AnalyzeMediaInput) core() promptgen.AnalyzeInput {
	return promptgen.AnalyzeInput{MediaURL: in.MediaURL, MediaKind: in.MediaKind, Model: in.Model}
}

// TranslateInput 把外文歌词译成中文。
type TranslateInput struct {
	Text  string `json:"text" jsonschema:"外文歌词(至多 3500 字)"`
	Model string `json:"model" jsonschema:"提示词模型名(取自 list_capabilities 的 prompt.models)"`
}

func (in TranslateInput) core() promptgen.TranslateInput {
	return promptgen.TranslateInput{Text: in.Text, Model: in.Model}
}

// TaskIDInput 是 get_task / cancel_task / retry_task 的入参。
type TaskIDInput struct {
	TaskID string `json:"task_id" jsonschema:"任务 id(ct_…)"`
	// WaitSeconds 只对 get_task 有意义:最多等多少秒让任务跑到终态(0–300)。
	WaitSeconds *int `json:"wait_seconds,omitempty" jsonschema:"只用于 get_task:最多等多少秒(0–300);缺省 0 = 立即返回当前状态"`
}

// TaskRefInput 是 cancel_task / retry_task 的入参。
type TaskRefInput struct {
	TaskID string `json:"task_id" jsonschema:"任务 id(ct_…)"`
}

// ListTasksInput 是 list_tasks 的入参。
type ListTasksInput struct {
	Status string `json:"status,omitempty" jsonschema:"只看这个状态:queued / running / succeeded / failed / canceled"`
	Limit  *int   `json:"limit,omitempty" jsonschema:"至多取几条(缺省 50,至多 200)"`
}

// ListIPAssetsInput / ListAssetsInput / ReadCanvasInput 是读取类工具的入参。
type ListIPAssetsInput struct {
	IPID *int64 `json:"ip_id,omitempty" jsonschema:"只取这个 IP 企划;不传 = 全部"`
}

type ListAssetsInput struct {
	Kind     string `json:"kind,omitempty" jsonschema:"image / video / audio"`
	CanvasID *int64 `json:"canvas_id,omitempty" jsonschema:"只取这张画布的素材;不传 = 全部(含不落画布的自由任务产物,它们 canvas_id 为 0)"`
	Limit    *int   `json:"limit,omitempty" jsonschema:"至多取几条(缺省 50,至多 200)"`
	Offset   *int   `json:"offset,omitempty" jsonschema:"跳过前几条,配合 limit 翻页"`
}

type ReadCanvasInput struct {
	CanvasID int64 `json:"canvas_id" jsonschema:"画布 id"`
}

// VideoRefInputs 把 Agent 面的参考转成 canvastask 的 wire 形状。
func VideoRefInputs(refs []VideoRef) []canvastask.VideoRefInput {
	if len(refs) == 0 {
		return nil
	}
	out := make([]canvastask.VideoRefInput, 0, len(refs))
	for _, r := range refs {
		out = append(out, canvastask.VideoRefInput{URL: r.URL, Kind: r.Kind, Role: r.Role})
	}
	return out
}
