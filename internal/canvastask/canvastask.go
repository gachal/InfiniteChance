// Package canvastask is the canvas side of generation orchestration
// (10 号票): one durable row per canvas generation, driven by the
// canvas/server worker — the browser can close mid-generation and the task
// keeps running server-side; reopening finds the task (and its asset) by
// canvas. A task is bound to the canvas node that displays its result
// (node_id is the editor's client-side node id), so the graph JSON never has
// to be edited server-side. Failures stay on the node and are retried in
// place; every retry re-enters the queue as a fresh attempt.
package canvastask

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"github.com/gachal/InfiniteChance/internal/asset"
	"github.com/gachal/InfiniteChance/internal/voice"
)

// ErrNotFound reports a task id that has no row.
var ErrNotFound = errors.New("canvastask: not found")

// ErrNotRetryable reports a retry against a task that is not failed —
// only failed tasks may be sent back to the queue.
var ErrNotRetryable = errors.New("canvastask: not retryable")

// ErrNotCancelable reports a cancel against a task that is no longer in
// flight — only queued/running tasks can be withdrawn.
var ErrNotCancelable = errors.New("canvastask: not cancelable")

// Task states. The image flow is two-phase (queued → running → terminal):
// queued = accepted, waiting for a worker; running = a worker holds it and
// the gateway call is in flight; succeeded/failed are final until a failed
// task is retried back into the queue. Cancellation is not part of the
// image contract — the synchronous image call cannot be revoked once
// submitted. 12 号票的图生视频走网关的异步契约,canceled 因此进状态机:
// 用户撤回在途任务,行就地关闭,网关侧预扣原路退回。
const (
	StatusQueued    Status = "queued"
	StatusRunning   Status = "running"
	StatusSucceeded Status = "succeeded"
	StatusFailed    Status = "failed"
	StatusCanceled  Status = "canceled"
)

// Status is one canvas task's lifecycle state.
type Status string

// Terminal reports whether s closes the task: succeeded / failed / canceled.
func Terminal(s Status) bool {
	return s != StatusQueued && s != StatusRunning
}

// Task kinds. 10 号票落了文生图;12 号票的图生视频沿用同一张表与状态机;
// 57 号票的音色闭环追加 voice(音色创建)与 tts(台词合成)—— 同步秒级
// 到分钟级的短任务,无 canceled 态(不可撤销,取消语义只属于视频);
// 60 号票追加 music(配乐)—— 走网关的异步两面(MPS 上游,分钟级),
// 产物是 kind=audio 素材行,同样无取消面(网关不做取消端点,前端不出
// 取消按钮);61 号票追加 sfx(音效)—— 网关的同步单面(VOD Kling sfx,
// adaptor 内等待,秒级到分钟级),产物同为 kind=audio 素材行,无取消面。
const (
	KindImage = "image"
	KindVideo = "video"
	KindVoice = "voice"
	KindTts   = "tts"
	KindMusic = "music"
	KindSfx   = "sfx"
)

// 视频参考的角色集(24 号票,对齐即梦「全能参考」):首帧/尾帧/参考图是
// 图片,参考视频/参考音频各自一种媒体。角色决定网关侧的落位 —— worker
// 翻译 first_frame → image、last_frame → last_image,其余按 kind 进
// references(25 号票契约)。
const (
	RoleFirstFrame   = "first_frame"
	RoleLastFrame    = "last_frame"
	RoleReferenceImg = "reference_image"
	RoleReferenceVid = "reference_video"
	RoleReferenceAud = "reference_audio"
)

// VideoRef is one structured video reference (24 号票):the address the
// vendor fetches (resolved at submit time), the media kind it carries, and
// the role it plays in the generation. Roles map onto kinds one way —
// first_frame/last_frame/reference_image carry images, reference_video
// videos, reference_audio audio — enforced on both the wire input and the
// asset rows referenced through it.
type VideoRef struct {
	URL  string `json:"url"`
	Kind string `json:"kind"`
	Role string `json:"role"`
}

// VoiceSpec carries the 57 号票两 kind 的专属事实,随任务行落 JSON 列
// (VideoRefs 的 encode/decode 同款纪律)。上半是音色创建(kind=voice)
// 的表单事实:mode/name/target_model 与 design/clone 的各自入参,提交时
// 由 handler 校验;AudioURL 是提交时就地解出的克隆样本 http(s) 地址
// (24 号票「提交时解析、行自足」先例 —— 素材行的厂商地址约 24h 过期,
// 重试跨窗的语义与视频参考一致)。
//
// 下半是 worker 的运行时句柄区:ChannelID 是钉定渠道(worker 自动选渠道
// 后落行,重试/query 复用同一渠道 —— 音色绑定渠道的工作空间,换渠道=
// 另一个音色);RemoteVoiceID 是上游 voice_id 句柄,一收到就落行
// (AttachRemoteVoice,视频 remote 纪律同款);LedgerID/Instruction 是
// 台词合成(kind=tts)的台账行引用与可选演绎指令 —— 台词本身落在任务行
// 的 prompt 列,不在这里重复。
type VoiceSpec struct {
	Mode          string `json:"mode,omitempty"`
	Name          string `json:"name,omitempty"`
	TargetModel   string `json:"target_model,omitempty"`
	VoicePrompt   string `json:"voice_prompt,omitempty"`
	PreviewText   string `json:"preview_text,omitempty"`
	SampleAssetID int64  `json:"sample_asset_id,omitempty"`

	AudioURL      string `json:"audio_url,omitempty"`
	ChannelID     int64  `json:"channel_id,omitempty"`
	RemoteVoiceID string `json:"remote_voice_id,omitempty"`

	LedgerID    int64  `json:"ledger_id,omitempty"`
	Instruction string `json:"instruction,omitempty"`
	// Chars 是台词合成的服务端计费字符数(网关 usage.chars,56 号票对账
	// 口径):任务成功时随终态落行,任务列表带出给编辑器回填音频节点的
	// 元数据(27 号票产物-元数据配对家族;评审 F2)。
	Chars int64 `json:"chars,omitempty"`
	// InputTokens/OutputTokens 是上游实报的合成 token 用量(99 号票):仅
	// 厂商回报时非零,token 轨模型的计费量;存行对账,前端不消费。
	InputTokens  int64 `json:"input_tokens,omitempty"`
	OutputTokens int64 `json:"output_tokens,omitempty"`
}

// TtsUsage is one 台词合成 call's gateway usage(对账用,存行不作准):
// Chars 恒在 —— 字符轨的计费量、token 轨的参考量;InputTokens/OutputTokens
// 是上游实报,厂商未报时为零。
type TtsUsage struct {
	Chars        int64 `json:"chars"`
	InputTokens  int64 `json:"input_tokens,omitempty"`
	OutputTokens int64 `json:"output_tokens,omitempty"`
}

// encodeVoiceSpec serializes the spec for its column; a zero spec lands as
// NULL. Marshaling cannot fail, so the error branch exists only to keep the
// signature honest.
func encodeVoiceSpec(s VoiceSpec) any {
	if s == (VoiceSpec{}) {
		return nil
	}
	b, err := json.Marshal(s)
	if err != nil {
		return nil
	}
	return string(b)
}

// decodeVoiceSpec parses the column back; anything unreadable reads as the
// zero spec — a corrupt column must not take the worker down.
func decodeVoiceSpec(s string) VoiceSpec {
	if s == "" {
		return VoiceSpec{}
	}
	var spec VoiceSpec
	if err := json.Unmarshal([]byte(s), &spec); err != nil {
		return VoiceSpec{}
	}
	return spec
}

// idPrefix marks canvas-server-issued task ids; idBytes double to 32 hex
// chars, keeping the full id at 35 — same shape as the gateway's vt_ ids.
const (
	idPrefix = "ct_"
	idBytes  = 16
)

// NewID mints one public task id: ct_ + 32 hex chars from crypto/rand.
func NewID() (string, error) {
	buf := make([]byte, idBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return idPrefix + hex.EncodeToString(buf), nil
}

// Task is one canvas generation job. NodeID binds it to the editor node that
// renders the outcome; Attempts counts gateway submissions (a retried task
// keeps its row and grows the count, so audit can see repeats). Video tasks
// (12 号票) additionally carry the reference image, the clip length, the
// gateway task handle once the submit was accepted, and the delivered video
// address; the image product column stays image-only. Image tasks with
// references (21 号票的图生图) carry the resolved vendor addresses in
// ImageRefs — resolved at submit time so the row is self-sufficient across
// retries and restarts. Video tasks with structured references (24 号票)
// carry them in VideoRefs the same way — resolved, kind-checked, capped;
// ImageRef remains the single-string legacy shape old rows keep, and Seconds
// 0 means "auto" (omit seconds on the wire, vendor default applies).
// IPID 是无画布任务(70 号票,ADR 0007)的 IP 归属——canvas_id=0 时素材
// 行归属与转存键都读它;画布任务恒 0(归属照旧查画布,存量行不回填)。
// Ratio/Size carry the aspect-ratio and resolution tier strings verbatim.
// Background (37 号票) is the image task's transparency request — 空串 =
// 不传,非空只可能是 "transparent"(createInput 已校验),worker 非空即
// 上送网关;视频任务不读它(视频透明显式 out of scope)。
// SceneType (81 号票) 是图片任务的全景开关 — 空串 = 普通生图,非空只可能
// 是 "3d_panorama"(createInput 已校验,该形态放行空 prompt —— 原生全景
// 上游不吃提示词,打样实证);worker 非空即随生成调用上送网关。
// Lyrics/Instrumental (62 号票) 是 music 任务的物种事实:歌词原文与纯音乐
// 开关(instrumental=false = 人声歌曲)。列缺省 1(纯音乐)—— 60 号票
// 存量行与老客户端提交的既有语义零迁移;worker 重提/恢复路径必须原样重提
// 这对事实,否则失败重试会把人声歌曲重提成纯音乐(instrumental 列补全的
// 存在理由,集成方对票面的补全)。AudioRef (78 号票) 是翻唱的参考音频
// ——提交时已解析的厂商可达地址(素材内容寻址就地解引用,行自足,重试
// 不再二次解引用;参考素材 id 不进任务行,音频节点 data 持有 ref_asset_id
// 供显示与溯源)。
type Task struct {
	ID        string
	CanvasID  int64
	NodeID    string
	IPID      int64 // 无画布任务的 IP 归属(70 号票);画布任务恒 0
	// PayerKeyID 是提交方付费 key 的 id(98 号票 Agent 面):0 = 界面任务,
	// 走服务级 key 池;>0 = agent 任务,worker 经 gatewayFor 按调用方凭据发
	// 上游调用(预扣/结算/退款记调用方额度)。提交时由 Submit/SubmitSheet
	// 盖章,随 payer_key_id 列落库 —— 但明文 key 只活在进程内登记表
	// (canvastask.Payers):不落盘、不进日志,服务重启即失,在途 agent
	// 任务由 worker 按「调用方 key 不可用」失败收尾(裁量与注记第一条)。
	PayerKeyID int64
	Kind       string
	Prompt       string
	Model        string
	Size         string
	Ratio        string     // video: 显式宽高比串(如 16:9);空 = 不传
	Background   string     // image: "transparent" = 透明背景;空 = 不传
	SceneType    string     // image: "3d_panorama" = 全景生图(81 号票);空 = 普通生图
	Seconds      int64      // video: 期望时长(秒);0 = 自动(不传,厂商缺省);sfx: 音效时长(1–30,61 号票复用 video 的列);image/music/tts 恒 0
	Lyrics       string     // music: 歌词原文(62 号票歌曲);空 = 未携带(纯音乐或模型自动写词)
	Instrumental bool       // music: true = 纯音乐(缺省,60 号票);false = 人声歌曲(62 号票);其余 kind 不读
	AudioRef     string     // music: 翻唱参考的已解析地址(78 号票);空 = 普通音乐/歌曲任务
	CoverStrength *float64  // music: 旋律保持强度(80 号票,闭域 [0,1],越高越贴原曲旋律);nil = 未携带走上游缺省,worker 重提原样携带
	ImageRef     string     // video: 图生视频的单串参考图(12 号票旧形态)
	VideoRefs    []VideoRef // video: 结构化多模态参考(24 号票,已解析);空 = 文生视频
	ImageRefs    []string   // image: 图生图的参考图片地址(已解析,21 号票);空 = 文生图
	VoiceSpec    VoiceSpec  // voice/tts:音色闭环事实与运行时句柄(57 号票);零值 = 其他 kind
	Status       Status
	Attempts     int64
	Error        string // failed 的原因摘要;重试入队时清空
	AssetID      int64  // succeeded 时产物素材
	ImageURL     string // image 任务成功时的产物地址(与素材行同值)
	VideoURL     string // video 任务成功时的产物地址(与素材行同值)
	RemoteTaskID string // 网关侧任务 id(vt_…),提交受理后回填
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// encodeVideoRefs serializes the structured reference list for its column;
// an empty list lands as NULL. Marshaling cannot fail, so the error branch
// exists only to keep the signature honest.
func encodeVideoRefs(refs []VideoRef) any {
	if len(refs) == 0 {
		return nil
	}
	b, err := json.Marshal(refs)
	if err != nil {
		return nil
	}
	return string(b)
}

// decodeVideoRefs parses the column back; anything unreadable reads as no
// references (文生视频) — a corrupt column must not take the worker down.
func decodeVideoRefs(s string) []VideoRef {
	if s == "" {
		return nil
	}
	var refs []VideoRef
	if err := json.Unmarshal([]byte(s), &refs); err != nil {
		return nil
	}
	return refs
}

// encodeImageRefs serializes the reference list for its TEXT column; an
// empty list lands as NULL. Marshaling []string cannot fail, so the error
// branch exists only to keep the signature honest.
func encodeImageRefs(refs []string) any {
	if len(refs) == 0 {
		return nil
	}
	b, err := json.Marshal(refs)
	if err != nil {
		return nil
	}
	return string(b)
}

// decodeImageRefs parses the column back; anything unreadable reads as no
// references (文生图) — a corrupt column must not take the worker down.
func decodeImageRefs(s string) []string {
	if s == "" {
		return nil
	}
	var refs []string
	if err := json.Unmarshal([]byte(s), &refs); err != nil {
		return nil
	}
	return refs
}

// Store persists canvas tasks and drives the state machine. Every
// transition is a conditional UPDATE whose WHERE clause picks the winner:
// two workers can never claim one task, and a finalize can never land after
// a retry resurrected the row.
type Store interface {
	// Create stores a new task (id and facts already set, status queued)
	// and returns it with timestamps from the database.
	Create(ctx context.Context, t Task) (Task, error)
	// Get returns the task or ErrNotFound.
	Get(ctx context.Context, id string) (Task, error)
	// ListByCanvas returns the canvas's tasks, newest first, capped at limit.
	ListByCanvas(ctx context.Context, canvasID int64, limit int) ([]Task, error)
	// ListByIP returns the IP's canvas-free tasks (70 号票无画布任务),
	// newest first, capped at limit —— 抽屉对话框轮询与兜底枚举的读路径。
	ListByIP(ctx context.Context, ipID int64, limit int) ([]Task, error)
	// ListByPayer returns the tasks paid by one API key (98 号票 Agent 面):
	// newest first, capped at limit —— Agent 面的任务读/列表按 payer_key_id
	// 等于调用方收窄(界面任务不经此面)。status 非空时只回该状态的行,过滤
	// 发生在 LIMIT 之前(先截断再筛会让窗口外的行永远查不到)。keyID <= 0
	// (界面任务没有付费 key 维度)恒回空切片、不发查询。无专用索引:表小,
	// 付费 key 维度走全表筛(98 号票裁量;量级上来再补索引)。
	ListByPayer(ctx context.Context, keyID int64, status Status, limit int) ([]Task, error)
	// Claim atomically moves one queued task (FIFO) to running and bumps its
	// attempt counter; ErrNotFound when the queue is empty.
	Claim(ctx context.Context) (Task, error)
	// RequeueRunning returns running tasks to the queue — startup recovery
	// for tasks orphaned by a server restart — and reports how many moved.
	RequeueRunning(ctx context.Context) (int64, error)
	// FinalizeSuccess inserts the asset and closes the task succeeded in one
	// transaction: 产物入素材库与任务终态原子,要么都发生要么都不。Expects
	// status running; a lost race returns the current row with ok=false and
	// the caller must not treat the outcome as recorded. The delivered URL
	// lands in image_url.
	FinalizeSuccess(ctx context.Context, id string, a asset.Asset) (Task, bool, error)
	// FinalizeVideoSuccess is the video twin of FinalizeSuccess: same
	// transaction shape, the delivered URL lands in video_url and the asset
	// carries kind video.
	FinalizeVideoSuccess(ctx context.Context, id string, a asset.Asset) (Task, bool, error)
	// FinalizeFailure closes the task failed with a reason. Guarded on
	// running, same winner semantics as FinalizeSuccess.
	FinalizeFailure(ctx context.Context, id, errMsg string) (Task, bool, error)
	// FinalizeCanceled closes the task canceled (the user withdrew it, or a
	// poll observed the gateway task canceled). Guarded on running, same
	// winner semantics as the other finalizers.
	FinalizeCanceled(ctx context.Context, id string) (Task, bool, error)
	// Cancel closes one active (queued/running) task of the given canvas as
	// canceled: ErrNotRetryable-style, ErrNotCancelable when the row exists
	// but already reached a terminal state, ErrNotFound when there is no row.
	Cancel(ctx context.Context, id string, canvasID int64) (Task, error)
	// AttachRemote records the gateway task handle on a running video task,
	// after the submit was accepted and before polling starts. ok=false
	// reports the row already left running — the user canceled while the
	// submit was in flight — and the caller must cancel the just-created
	// gateway task (releasing the quota hold) and stop.
	AttachRemote(ctx context.Context, id, remoteTaskID string) (Task, bool, error)
	// AttachVoiceChannel pins the auto-chosen channel in voice_spec on a
	// running voice task (57 号票):渠道选择先落行再创建,重启恢复/重试
	// 复用同一渠道。ok=false 与 AttachRemote 同语义(行已不在 running)。
	AttachVoiceChannel(ctx context.Context, id string, channelID int64) (Task, bool, error)
	// AttachRemoteVoice records (or, with an empty id, clears) the upstream
	// voice handle in voice_spec on a running voice task — 视频远程句柄
	// 纪律的同款:一收到就落行,重启恢复与重试先 query 校验再续跑。
	AttachRemoteVoice(ctx context.Context, id, remoteVoiceID string) (Task, bool, error)
	// FinalizeVoiceSuccess inserts the preview asset (nil = 无试听,崩溃
	// 恢复路径)、the voices ledger row and the task's terminal state in one
	// transaction (57 号票)。Guarded on running, same winner semantics as
	// FinalizeSuccess —— 输家的 voices 行与素材行一并回滚。
	FinalizeVoiceSuccess(ctx context.Context, id string, in voice.CreateInput, preview *asset.Asset) (Task, bool, error)
	// FinalizeTtsSuccess inserts the audio asset and closes the task
	// succeeded in one transaction;产物地址只落素材行(任务行不设音频
	// URL 列,回填音频节点由前端按 asset_id 拼内容寻址路径)。usage 是网关
	// 回报的台词合成用量,随终态并入 voice_spec(评审 F2:任务列表带出,
	// 编辑器回填音频节点元数据)。
	FinalizeTtsSuccess(ctx context.Context, id string, a asset.Asset, usage TtsUsage) (Task, bool, error)
	// FinalizeMusicSuccess is the music twin of FinalizeTtsSuccess (60 号
	// 票):kind=audio 素材行与任务终态同事务,voice_spec 一列不动(配乐
	// 的事实都在任务行的 prompt/model 列,前端按 source 判别回填)。
	FinalizeMusicSuccess(ctx context.Context, id string, a asset.Asset) (Task, bool, error)
	// ResetForRetry returns one failed task of the given canvas to the queue,
	// clearing the failure fields; ErrNotRetryable when the row exists but is
	// not failed, ErrNotFound when there is no row.
	ResetForRetry(ctx context.Context, id string, canvasID int64) (Task, error)
}
