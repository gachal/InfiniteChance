package canvastask

import (
	"context"
	"database/sql"
	"errors"

	"github.com/gachal/InfiniteChance/internal/asset"
	"github.com/gachal/InfiniteChance/internal/voice"
)

// MySQLStore backs Store with the canvas_tasks table; FinalizeSuccess shares
// the asset insert through the same transaction.
type MySQLStore struct {
	DB     *sql.DB
	Assets *asset.MySQLStore
}

func NewMySQLStore(db *sql.DB, assets *asset.MySQLStore) *MySQLStore {
	return &MySQLStore{DB: db, Assets: assets}
}

const schema = `
CREATE TABLE IF NOT EXISTS canvas_tasks (
	id             VARCHAR(64)  NOT NULL PRIMARY KEY,
	canvas_id      BIGINT UNSIGNED NOT NULL,
	node_id        VARCHAR(128) NOT NULL,
	ip_id          BIGINT UNSIGNED NOT NULL DEFAULT 0,
	payer_key_id   BIGINT UNSIGNED NOT NULL DEFAULT 0,
	kind           VARCHAR(16)  NOT NULL,
	prompt         TEXT         NOT NULL,
	model          VARCHAR(200) NOT NULL,
	size           VARCHAR(64)  NOT NULL DEFAULT '',
	seconds        BIGINT       NOT NULL DEFAULT 0,
	lyrics         MEDIUMTEXT   NULL,
	instrumental   TINYINT      NOT NULL DEFAULT 1,
	audio_ref      MEDIUMTEXT   NULL,
	cover_strength FLOAT        NULL,
	image_ref      MEDIUMTEXT   NULL,
	image_refs     MEDIUMTEXT   NULL,
	video_refs     MEDIUMTEXT   NULL,
	ratio          VARCHAR(32)  NOT NULL DEFAULT '',
	background     VARCHAR(32)  NOT NULL DEFAULT '',
	scene_type     VARCHAR(32)  NOT NULL DEFAULT '',
	status         VARCHAR(16)  NOT NULL,
	attempts       BIGINT       NOT NULL DEFAULT 0,
	error          TEXT         NULL,
	asset_id       BIGINT UNSIGNED NULL,
	image_url      MEDIUMTEXT   NULL,
	video_url      MEDIUMTEXT   NULL,
	remote_task_id VARCHAR(64)  NOT NULL DEFAULT '',
	voice_spec     MEDIUMTEXT   NULL,
	created_at     TIMESTAMP(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
	updated_at     TIMESTAMP(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6)
	           ON UPDATE CURRENT_TIMESTAMP(6),
	KEY idx_canvas_tasks_canvas (canvas_id, created_at),
	KEY idx_canvas_tasks_status (status, created_at)
) ENGINE = InnoDB DEFAULT CHARSET = utf8mb4`

// migrations widens tables created by earlier tickets in place (12 号票的
// 图生视频列):CREATE TABLE IF NOT EXISTS never widens an existing table,
// an already-deployed canvas DB must upgrade without a rebuild. Idempotent.
// 62 号票的歌词/纯音乐开关两列:instrumental 缺省 1(纯音乐)让 60 号票
// 存量行零迁移即保语义。
var migrations = []struct{ column, ddl string }{
	{"seconds", "ALTER TABLE canvas_tasks ADD COLUMN seconds BIGINT NOT NULL DEFAULT 0"},
	{"image_ref", "ALTER TABLE canvas_tasks ADD COLUMN image_ref MEDIUMTEXT NULL"},
	{"image_refs", "ALTER TABLE canvas_tasks ADD COLUMN image_refs MEDIUMTEXT NULL"},
	{"video_refs", "ALTER TABLE canvas_tasks ADD COLUMN video_refs MEDIUMTEXT NULL"},
	{"ratio", "ALTER TABLE canvas_tasks ADD COLUMN ratio VARCHAR(32) NOT NULL DEFAULT ''"},
	{"background", "ALTER TABLE canvas_tasks ADD COLUMN background VARCHAR(32) NOT NULL DEFAULT ''"},
	// 81 号票的全景开关:空串 = 普通生图,存量行零迁移。
	{"scene_type", "ALTER TABLE canvas_tasks ADD COLUMN scene_type VARCHAR(32) NOT NULL DEFAULT ''"},
	{"video_url", "ALTER TABLE canvas_tasks ADD COLUMN video_url MEDIUMTEXT NULL"},
	{"remote_task_id", "ALTER TABLE canvas_tasks ADD COLUMN remote_task_id VARCHAR(64) NOT NULL DEFAULT ''"},
	{"voice_spec", "ALTER TABLE canvas_tasks ADD COLUMN voice_spec MEDIUMTEXT NULL"},
	{"lyrics", "ALTER TABLE canvas_tasks ADD COLUMN lyrics MEDIUMTEXT NULL"},
	{"instrumental", "ALTER TABLE canvas_tasks ADD COLUMN instrumental TINYINT NOT NULL DEFAULT 1"},
	// 70 号票的无画布任务:ip_id 缺省 0 = 画布任务,存量行不回填(归属
	// 照旧查画布),只有 canvas_id=0 的任务行消费本列。
	{"ip_id", "ALTER TABLE canvas_tasks ADD COLUMN ip_id BIGINT UNSIGNED NOT NULL DEFAULT 0"},
	// 98 号票的调用方付费:payer_key_id 缺省 0 = 界面任务(服务级 key 池),
	// 存量行零迁移即保语义;>0 = agent 任务,worker 按调用方凭据发上游调用,
	// 预扣/结算/退款记调用方额度。明文 key 不落库(API key 只存哈希),列只
	// 记 key id 供审计与 Agent 面按调用方收窄任务读。
	{"payer_key_id", "ALTER TABLE canvas_tasks ADD COLUMN payer_key_id BIGINT UNSIGNED NOT NULL DEFAULT 0"},
	// 78 号票的翻唱参考:NULL = 普通音乐/歌曲任务,存量行零迁移。
	{"audio_ref", "ALTER TABLE canvas_tasks ADD COLUMN audio_ref MEDIUMTEXT NULL"},
	// 80 号票的旋律保持强度:NULL = 未携带走上游缺省,存量行零迁移
	// (79 号票「零 schema」被 UI 参数打破 —— 数值参数必须随行持久化,
	// 否则 worker 重提丢参数)。
	{"cover_strength", "ALTER TABLE canvas_tasks ADD COLUMN cover_strength FLOAT NULL"},
}

// EnsureSchema creates the canvas_tasks table when missing and widens an
// existing one in place. It runs at canvas-server startup and is idempotent.
// The status index is the worker's queue scan; the canvas index serves the
// per-canvas task list.
func (s *MySQLStore) EnsureSchema(ctx context.Context) error {
	if _, err := s.DB.ExecContext(ctx, schema); err != nil {
		return err
	}
	for _, m := range migrations {
		var count int
		if err := s.DB.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM information_schema.COLUMNS
			 WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'canvas_tasks' AND COLUMN_NAME = ?`,
			m.column).Scan(&count); err != nil {
			return err
		}
		if count > 0 {
			continue
		}
		if _, err := s.DB.ExecContext(ctx, m.ddl); err != nil {
			return err
		}
	}
	return nil
}

const taskColumns = `id, canvas_id, node_id, ip_id, payer_key_id, kind, prompt, model, size, ratio, background, scene_type, seconds,
		lyrics, instrumental, audio_ref, cover_strength, image_ref, image_refs, video_refs, status, attempts, error, asset_id, image_url, video_url,
		remote_task_id, voice_spec, created_at, updated_at`

func (s *MySQLStore) Create(ctx context.Context, t Task) (Task, error) {
	if t.Status == "" {
		t.Status = StatusQueued
	}
	_, err := s.DB.ExecContext(ctx,
		`INSERT INTO canvas_tasks (id, canvas_id, node_id, ip_id, payer_key_id, kind, prompt, model, size, ratio, background, scene_type, seconds, lyrics, instrumental, audio_ref, cover_strength, image_ref, image_refs, video_refs, voice_spec, status)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		t.ID, t.CanvasID, t.NodeID, t.IPID, t.PayerKeyID, t.Kind, t.Prompt, t.Model, t.Size, t.Ratio, t.Background, t.SceneType,
		t.Seconds, t.Lyrics, t.Instrumental, t.AudioRef, coverStrengthOrNull(t.CoverStrength), t.ImageRef, encodeImageRefs(t.ImageRefs), encodeVideoRefs(t.VideoRefs),
		encodeVoiceSpec(t.VoiceSpec), t.Status)
	if err != nil {
		return Task{}, err
	}
	return s.Get(ctx, t.ID)
}

func (s *MySQLStore) Get(ctx context.Context, id string) (Task, error) {
	t, err := scanTask(s.DB.QueryRowContext(ctx,
		`SELECT `+taskColumns+` FROM canvas_tasks WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Task{}, ErrNotFound
	}
	return t, err
}

func (s *MySQLStore) ListByCanvas(ctx context.Context, canvasID int64, limit int) ([]Task, error) {
	rows, err := s.DB.QueryContext(ctx,
		`SELECT `+taskColumns+` FROM canvas_tasks WHERE canvas_id = ?
		 ORDER BY created_at DESC, id DESC LIMIT ?`,
		canvasID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Task
	for rows.Next() {
		t, err := scanTask(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// ListByPayer answers one API key's paid tasks (98 号票 Agent 面), newest
// first —— Agent 面的任务读/列表按 payer_key_id 等于调用方收窄(界面任务
// 不经此面);status 非空时只回该状态的行(过滤在 LIMIT 之前);keyID <= 0
// (界面任务没有付费 key 维度)恒回空切片、不发查询。无专用索引:表小,
// 付费 key 维度走全表筛(98 号票裁量;量级上来再补)。
func (s *MySQLStore) ListByPayer(ctx context.Context, keyID int64, status Status, limit int) ([]Task, error) {
	if keyID <= 0 {
		return []Task{}, nil
	}
	rows, err := s.DB.QueryContext(ctx,
		`SELECT `+taskColumns+` FROM canvas_tasks WHERE payer_key_id = ? AND (? = '' OR status = ?)
		 ORDER BY created_at DESC, id DESC LIMIT ?`,
		keyID, status, status, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Task
	for rows.Next() {
		t, err := scanTask(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// ListByIP answers the IP's canvas-free tasks (70 号票), newest first.
func (s *MySQLStore) ListByIP(ctx context.Context, ipID int64, limit int) ([]Task, error) {
	rows, err := s.DB.QueryContext(ctx,
		`SELECT `+taskColumns+` FROM canvas_tasks WHERE ip_id = ? AND canvas_id = 0
		 ORDER BY created_at DESC, id DESC LIMIT ?`,
		ipID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Task
	for rows.Next() {
		t, err := scanTask(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// claimAttempts bounds one Claim call's races: the pick is a plain SELECT,
// so two workers can eye the same row; the conditional UPDATE picks the
// winner, and the loser simply retries on the next-oldest queued row. A
// losing streak this long means heavy contention — better to come back on
// the next poll tick than to spin.
const claimAttempts = 8

// Claim hands one queued task to this worker: FIFO pick, state transition
// and attempt bump land as one conditional UPDATE, so racing workers each
// take a different row and no task is ever claimed twice.
func (s *MySQLStore) Claim(ctx context.Context) (Task, error) {
	for i := 0; i < claimAttempts; i++ {
		var id string
		err := s.DB.QueryRowContext(ctx,
			`SELECT id FROM canvas_tasks WHERE status = ? ORDER BY created_at, id LIMIT 1`,
			StatusQueued).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			return Task{}, ErrNotFound // 队列为空
		}
		if err != nil {
			return Task{}, err
		}
		res, err := s.DB.ExecContext(ctx,
			`UPDATE canvas_tasks SET status = ?, attempts = attempts + 1
			 WHERE id = ? AND status = ?`,
			StatusRunning, id, StatusQueued)
		if err != nil {
			return Task{}, err
		}
		if n, err := res.RowsAffected(); err == nil && n == 1 {
			return s.Get(ctx, id)
		}
	}
	return Task{}, ErrNotFound
}

// RequeueRunning returns every running task to the queue. It runs once at
// boot: a running row can only be orphaned by a process death mid-call, and
// the safe recovery is to run the generation again (the previous attempt's
// outcome died with the process; the gateway closed out its own books).
func (s *MySQLStore) RequeueRunning(ctx context.Context) (int64, error) {
	res, err := s.DB.ExecContext(ctx,
		`UPDATE canvas_tasks SET status = ? WHERE status = ?`, StatusQueued, StatusRunning)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// FinalizeSuccess makes the image artifact and the terminal state land
// together: one transaction inserts the asset row and moves the task to
// succeeded with that asset's id. The task guard is inside the UPDATE, so a
// retry that resurrected the row between claim and finalize wins over this
// close-out.
func (s *MySQLStore) FinalizeSuccess(ctx context.Context, id string, a asset.Asset) (Task, bool, error) {
	return s.finalizeSuccess(ctx, id, a,
		`UPDATE canvas_tasks SET status = ?, asset_id = ?, image_url = ?
		 WHERE id = ? AND status = ?`)
}

// FinalizeVideoSuccess is the video twin: same transaction, the delivered
// address lands in video_url and the asset row carries kind video.
func (s *MySQLStore) FinalizeVideoSuccess(ctx context.Context, id string, a asset.Asset) (Task, bool, error) {
	return s.finalizeSuccess(ctx, id, a,
		`UPDATE canvas_tasks SET status = ?, asset_id = ?, video_url = ?
		 WHERE id = ? AND status = ?`)
}

func (s *MySQLStore) finalizeSuccess(ctx context.Context, id string, a asset.Asset, update string) (Task, bool, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Task{}, false, err
	}
	defer tx.Rollback()

	res, err := tx.ExecContext(ctx,
		`INSERT INTO assets (kind, canvas_id, task_id, model, prompt, url, object_key, content_type, size_bytes, ip_id)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		a.Kind, a.CanvasID, a.TaskID, a.Model, a.Prompt, a.URL,
		a.ObjectKey, a.ContentType, a.SizeBytes, a.IPID)
	if err != nil {
		return Task{}, false, err
	}
	assetID, err := res.LastInsertId()
	if err != nil {
		return Task{}, false, err
	}

	res, err = tx.ExecContext(ctx, update, StatusSucceeded, assetID, a.URL, id, StatusRunning)
	if err != nil {
		return Task{}, false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return Task{}, false, err
	}
	if n == 0 {
		// 终态被别人(重试复活)改走:素材一行不落,原样回滚。
		t, err := s.Get(ctx, id)
		return t, false, err
	}
	if err := tx.Commit(); err != nil {
		return Task{}, false, err
	}
	t, err := s.Get(ctx, id)
	return t, true, err
}

// FinalizeFailure closes the task failed with a reason; the guard rides in
// the UPDATE like every other transition.
func (s *MySQLStore) FinalizeFailure(ctx context.Context, id, errMsg string) (Task, bool, error) {
	res, err := s.DB.ExecContext(ctx,
		`UPDATE canvas_tasks SET status = ?, error = ? WHERE id = ? AND status = ?`,
		StatusFailed, errMsg, id, StatusRunning)
	if err != nil {
		return Task{}, false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return Task{}, false, err
	}
	if n == 0 {
		t, err := s.Get(ctx, id)
		return t, false, err
	}
	t, err := s.Get(ctx, id)
	return t, true, err
}

// FinalizeCanceled closes a running task canceled — the worker's answer to a
// poll that observed the gateway task canceled (the HTTP handler usually got
// there first; the guard makes the loser a no-op).
func (s *MySQLStore) FinalizeCanceled(ctx context.Context, id string) (Task, bool, error) {
	res, err := s.DB.ExecContext(ctx,
		`UPDATE canvas_tasks SET status = ? WHERE id = ? AND status = ?`,
		StatusCanceled, id, StatusRunning)
	if err != nil {
		return Task{}, false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return Task{}, false, err
	}
	if n == 0 {
		t, err := s.Get(ctx, id)
		return t, false, err
	}
	t, err := s.Get(ctx, id)
	return t, true, err
}

// Cancel closes one active task of the canvas as canceled (12 号票):guarded
// on queued/running so a worker finishing in parallel decides the winner —
// exactly one of cancel and finalize lands. The caller cancels the gateway
// task separately (the handler, before flipping this row).
func (s *MySQLStore) Cancel(ctx context.Context, id string, canvasID int64) (Task, error) {
	res, err := s.DB.ExecContext(ctx,
		`UPDATE canvas_tasks SET status = ?
		 WHERE id = ? AND canvas_id = ? AND status IN (?, ?)`,
		StatusCanceled, id, canvasID, StatusQueued, StatusRunning)
	if err != nil {
		return Task{}, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return Task{}, err
	}
	if n == 0 {
		// 0 行:要么没有这一行,要么它已终态 —— 查一次把两者分开。
		if _, err := s.Get(ctx, id); err != nil {
			return Task{}, err // ErrNotFound
		}
		return Task{}, ErrNotCancelable
	}
	return s.Get(ctx, id)
}

// AttachRemote records the gateway task handle on a running video task,
// before polling starts. ok=false reports the row left running while the
// submit was in flight (the user canceled): the caller must cancel the
// just-created gateway task and let the row's canceled state stand.
func (s *MySQLStore) AttachRemote(ctx context.Context, id, remoteTaskID string) (Task, bool, error) {
	res, err := s.DB.ExecContext(ctx,
		`UPDATE canvas_tasks SET remote_task_id = ? WHERE id = ? AND status = ?`,
		remoteTaskID, id, StatusRunning)
	if err != nil {
		return Task{}, false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return Task{}, false, err
	}
	if n == 0 {
		t, err := s.Get(ctx, id)
		return t, false, err
	}
	t, err := s.Get(ctx, id)
	return t, true, err
}

// attachVoiceSpec merges one spec mutation into the voice_spec column of a
// running task: 读改写以行内当前 JSON 为底(两个字段各自到达,互不覆盖),
// 条件 UPDATE 的守卫与 AttachRemote 同款 —— 行已不在 running 即输家。
func (s *MySQLStore) attachVoiceSpec(ctx context.Context, id string, mutate func(*VoiceSpec)) (Task, bool, error) {
	t, err := s.Get(ctx, id)
	if err != nil {
		return Task{}, false, err
	}
	if t.Status != StatusRunning {
		return t, false, nil
	}
	mutate(&t.VoiceSpec)
	res, err := s.DB.ExecContext(ctx,
		`UPDATE canvas_tasks SET voice_spec = ? WHERE id = ? AND status = ?`,
		encodeVoiceSpec(t.VoiceSpec), id, StatusRunning)
	if err != nil {
		return Task{}, false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return Task{}, false, err
	}
	if n == 0 {
		t, err := s.Get(ctx, id)
		return t, false, err
	}
	t, err = s.Get(ctx, id)
	return t, true, err
}

func (s *MySQLStore) AttachVoiceChannel(ctx context.Context, id string, channelID int64) (Task, bool, error) {
	return s.attachVoiceSpec(ctx, id, func(spec *VoiceSpec) { spec.ChannelID = channelID })
}

func (s *MySQLStore) AttachRemoteVoice(ctx context.Context, id, remoteVoiceID string) (Task, bool, error) {
	return s.attachVoiceSpec(ctx, id, func(spec *VoiceSpec) { spec.RemoteVoiceID = remoteVoiceID })
}

// FinalizeVoiceSuccess lands the preview asset (nil = 无试听,崩溃恢复
// 路径),the voices ledger row and the terminal state in one transaction
// (57 号票):上游音色 OK 而台账未落 = 比删行更难收拾的悬空,三件事必须
// 原子。输家(行被重试复活)的素材与台账行随事务回滚。
func (s *MySQLStore) FinalizeVoiceSuccess(ctx context.Context, id string, in voice.CreateInput, preview *asset.Asset) (Task, bool, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Task{}, false, err
	}
	defer tx.Rollback()

	var previewID int64
	if preview != nil {
		res, err := tx.ExecContext(ctx,
			`INSERT INTO assets (kind, canvas_id, task_id, model, prompt, url, object_key, content_type, size_bytes, ip_id)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			preview.Kind, preview.CanvasID, preview.TaskID, preview.Model, preview.Prompt, preview.URL,
			preview.ObjectKey, preview.ContentType, preview.SizeBytes, preview.IPID)
		if err != nil {
			return Task{}, false, err
		}
		if previewID, err = res.LastInsertId(); err != nil {
			return Task{}, false, err
		}
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO voices (voice_id, channel_id, target_model, name, source_mode, source_prompt, sample_asset_id, preview_asset_id, status)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		in.VoiceID, in.ChannelID, in.TargetModel, in.Name, in.SourceMode,
		voiceNullString(in.SourcePrompt), voiceNullInt64(in.SampleAssetID),
		voiceNullInt64(previewID), in.Status); err != nil {
		return Task{}, false, err
	}

	res, err := tx.ExecContext(ctx,
		`UPDATE canvas_tasks SET status = ?, asset_id = ? WHERE id = ? AND status = ?`,
		StatusSucceeded, previewID, id, StatusRunning)
	if err != nil {
		return Task{}, false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return Task{}, false, err
	}
	if n == 0 {
		// 终态被别人(重试复活)改走:素材与台账一行不落,原样回滚。
		t, err := s.Get(ctx, id)
		return t, false, err
	}
	if err := tx.Commit(); err != nil {
		return Task{}, false, err
	}
	t, err := s.Get(ctx, id)
	return t, true, err
}

// FinalizeTtsSuccess inserts the audio asset and closes the task succeeded
// in one transaction;任务行不设音频 URL 列 —— 产物地址(上游临时地址)
// 只落素材行作出处,前端按 asset_id 拼内容寻址路径。usage(字符数与上游
// 实报 token)并入 voice_spec 与终态同事务落行(评审 F2):任务行的结果
// 事实一次定格,无中间态。
func (s *MySQLStore) FinalizeTtsSuccess(ctx context.Context, id string, a asset.Asset, usage TtsUsage) (Task, bool, error) {
	// 先读行内当前 voice_spec 作合并底(与 attachVoiceSpec 同法);tts 的
	// spec 在提交后即静止,usage 是唯一的后提交变更,读改写无竞争。
	t, err := s.Get(ctx, id)
	if err != nil {
		return Task{}, false, err
	}
	t.VoiceSpec.Chars = usage.Chars
	t.VoiceSpec.InputTokens = usage.InputTokens
	t.VoiceSpec.OutputTokens = usage.OutputTokens
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Task{}, false, err
	}
	defer tx.Rollback()

	res, err := tx.ExecContext(ctx,
		`INSERT INTO assets (kind, canvas_id, task_id, model, prompt, url, object_key, content_type, size_bytes, ip_id)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		a.Kind, a.CanvasID, a.TaskID, a.Model, a.Prompt, a.URL,
		a.ObjectKey, a.ContentType, a.SizeBytes, a.IPID)
	if err != nil {
		return Task{}, false, err
	}
	assetID, err := res.LastInsertId()
	if err != nil {
		return Task{}, false, err
	}

	res, err = tx.ExecContext(ctx,
		`UPDATE canvas_tasks SET status = ?, asset_id = ?, voice_spec = ? WHERE id = ? AND status = ?`,
		StatusSucceeded, assetID, encodeVoiceSpec(t.VoiceSpec), id, StatusRunning)
	if err != nil {
		return Task{}, false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return Task{}, false, err
	}
	if n == 0 {
		t, err = s.Get(ctx, id)
		return t, false, err
	}
	if err := tx.Commit(); err != nil {
		return Task{}, false, err
	}
	t, err = s.Get(ctx, id)
	return t, true, err
}

// FinalizeMusicSuccess inserts the audio asset and closes the task
// succeeded in one transaction;任务行不设音频 URL 列(与 TTS 版同构),
// voice_spec 一列不动 —— 配乐的事实都在任务行的 prompt/model 列,前端按
// source 判别回填(60 号票)。
func (s *MySQLStore) FinalizeMusicSuccess(ctx context.Context, id string, a asset.Asset) (Task, bool, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Task{}, false, err
	}
	defer tx.Rollback()

	res, err := tx.ExecContext(ctx,
		`INSERT INTO assets (kind, canvas_id, task_id, model, prompt, url, object_key, content_type, size_bytes, ip_id)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		a.Kind, a.CanvasID, a.TaskID, a.Model, a.Prompt, a.URL,
		a.ObjectKey, a.ContentType, a.SizeBytes, a.IPID)
	if err != nil {
		return Task{}, false, err
	}
	assetID, err := res.LastInsertId()
	if err != nil {
		return Task{}, false, err
	}

	res, err = tx.ExecContext(ctx,
		`UPDATE canvas_tasks SET status = ?, asset_id = ? WHERE id = ? AND status = ?`,
		StatusSucceeded, assetID, id, StatusRunning)
	if err != nil {
		return Task{}, false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return Task{}, false, err
	}
	if n == 0 {
		t, err := s.Get(ctx, id)
		return t, false, err
	}
	if err := tx.Commit(); err != nil {
		return Task{}, false, err
	}
	t, err := s.Get(ctx, id)
	return t, true, err
}

// ResetForRetry sends one failed task of the canvas back to the queue and
// clears the failure fields, keeping the row (and its attempt history)
// intact so the same node keeps the same task id across retries.
func (s *MySQLStore) ResetForRetry(ctx context.Context, id string, canvasID int64) (Task, error) {
	res, err := s.DB.ExecContext(ctx,
		`UPDATE canvas_tasks SET status = ?, error = NULL, asset_id = NULL, image_url = NULL
		 WHERE id = ? AND canvas_id = ? AND status = ?`,
		StatusQueued, id, canvasID, StatusFailed)
	if err != nil {
		return Task{}, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return Task{}, err
	}
	if n == 0 {
		// 0 行:要么没有这一行,要么它不在 failed 态 —— 查一次把两者分开。
		if _, err := s.Get(ctx, id); err != nil {
			return Task{}, err // ErrNotFound
		}
		return Task{}, ErrNotRetryable
	}
	return s.Get(ctx, id)
}

// voiceNullString / voiceNullInt64 keep the voices nullable columns honest
// (0 与空串落 NULL)—— FinalizeVoiceSuccess 事务内写入的行内辅助,与
// voice 包的空值口径一致。
func voiceNullString(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func voiceNullInt64(n int64) any {
	if n == 0 {
		return nil
	}
	return n
}

type rowScanner interface {
	Scan(dest ...any) error
}

// coverStrengthOrNull keeps the nullable strength column honest(nil 落
// NULL = 未携带走上游缺省;指针值原样落)。
func coverStrengthOrNull(v *float64) any {
	if v == nil {
		return nil
	}
	return *v
}

// coverStrengthFromNull reads the nullable strength column back(nil =
// 未携带;scanTask 与 scanSQLiteTask 共用)。
func coverStrengthFromNull(n sql.NullFloat64) *float64 {
	if !n.Valid {
		return nil
	}
	v := n.Float64
	return &v
}

func scanTask(row rowScanner) (Task, error) {
	var t Task
	var errMsg, imageURL, videoURL, imageRef, imageRefs, videoRefs, voiceSpec, lyrics, audioRef sql.NullString
	var assetID sql.NullInt64
	var coverStrength sql.NullFloat64
	if err := row.Scan(&t.ID, &t.CanvasID, &t.NodeID, &t.IPID, &t.PayerKeyID, &t.Kind, &t.Prompt, &t.Model,
		&t.Size, &t.Ratio, &t.Background, &t.SceneType, &t.Seconds, &lyrics, &t.Instrumental, &audioRef, &coverStrength, &imageRef, &imageRefs, &videoRefs, &t.Status, &t.Attempts, &errMsg, &assetID,
		&imageURL, &videoURL, &t.RemoteTaskID, &voiceSpec, &t.CreatedAt, &t.UpdatedAt); err != nil {
		return Task{}, err
	}
	t.CoverStrength = coverStrengthFromNull(coverStrength)
	t.Error = errMsg.String
	t.AssetID = assetID.Int64
	t.ImageURL = imageURL.String
	t.VideoURL = videoURL.String
	t.ImageRef = imageRef.String
	t.ImageRefs = decodeImageRefs(imageRefs.String)
	t.VideoRefs = decodeVideoRefs(videoRefs.String)
	t.VoiceSpec = decodeVoiceSpec(voiceSpec.String)
	t.Lyrics = lyrics.String
	t.AudioRef = audioRef.String
	return t, nil
}
