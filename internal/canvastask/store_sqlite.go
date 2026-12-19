package canvastask

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/gachal/InfiniteChance/internal/asset"
	"github.com/gachal/InfiniteChance/internal/sqlitedb"
	"github.com/gachal/InfiniteChance/internal/voice"
)

// SQLiteStore backs Store with the canvas_tasks table in the desktop's
// single app database; FinalizeSuccess shares the asset insert through the
// same transaction. Same table shape as MySQLStore's minus the MySQL engine
// clauses; timestamps are canonical TEXT (see sqlitedb).
type SQLiteStore struct {
	DB     *sql.DB
	Assets *asset.SQLiteStore
}

func NewSQLiteStore(db *sql.DB, assets *asset.SQLiteStore) *SQLiteStore {
	return &SQLiteStore{DB: db, Assets: assets}
}

// SQLiteStore 与 MySQLStore 同构实现 canvastask.Store(worker 即经此接口
// 消费,NewWorker 无需改动)。
var _ Store = (*SQLiteStore)(nil)

// 时间列说明见 canvas/store_sqlite.go:TEXT 定宽 RFC3339 纳秒 UTC,字典序
// =时间序(Claim 的 FIFO 排序依赖它);表默认值只作兜底,store 的全部写
// 入都显式给 sqlitedb.FormatTime 生成的定宽值。
const sqliteSchema = `
CREATE TABLE IF NOT EXISTS canvas_tasks (
	id             TEXT    NOT NULL PRIMARY KEY,
	canvas_id      INTEGER NOT NULL,
	node_id        TEXT    NOT NULL,
	ip_id          INTEGER NOT NULL DEFAULT 0,
	payer_key_id   INTEGER NOT NULL DEFAULT 0,
	kind           TEXT    NOT NULL,
	prompt         TEXT    NOT NULL,
	model          TEXT    NOT NULL,
	size           TEXT    NOT NULL DEFAULT '',
	ratio          TEXT    NOT NULL DEFAULT '',
	background     TEXT    NOT NULL DEFAULT '',
	scene_type     TEXT    NOT NULL DEFAULT '',
	seconds        INTEGER NOT NULL DEFAULT 0,
	lyrics         TEXT    NULL,
	instrumental   INTEGER NOT NULL DEFAULT 1,
	audio_ref      TEXT    NULL,
	cover_strength REAL    NULL,
	image_ref      TEXT    NULL,
	image_refs     TEXT    NULL,
	video_refs     TEXT    NULL,
	status         TEXT    NOT NULL,
	attempts       INTEGER NOT NULL DEFAULT 0,
	error          TEXT    NULL,
	asset_id       INTEGER NULL,
	image_url      TEXT    NULL,
	video_url      TEXT    NULL,
	remote_task_id TEXT    NOT NULL DEFAULT '',
	voice_spec     TEXT    NULL,
	created_at     TEXT    NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f000Z','now')),
	updated_at     TEXT    NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f000Z','now'))
)`

// sqliteIndexes 是 MySQL 版表内 KEY idx_… 的 SQLite 对应物,名字沿用
// MySQL 版:status 索引是 worker 的队列扫描,canvas 索引服务画布任务列表。
var sqliteIndexes = []string{
	`CREATE INDEX IF NOT EXISTS idx_canvas_tasks_canvas ON canvas_tasks (canvas_id, created_at)`,
	`CREATE INDEX IF NOT EXISTS idx_canvas_tasks_status ON canvas_tasks (status, created_at)`,
}

// sqliteMigrations widens tables created by earlier desktop builds in place
// (21 号票起与 MySQL 侧同款决策:CREATE TABLE IF NOT EXISTS 不会加宽已存在
// 的表,存量 app.db 靠 PRAGMA table_info 检查后 ALTER)。此前视频列未迁移
// 是因为当时桌面尚无存量;如今有,就照同一条幂等路走。Idempotent.
// 62 号票的歌词/纯音乐开关两列:instrumental 缺省 1(纯音乐)让 60 号票
// 存量行零迁移即保语义。
var sqliteMigrations = []struct{ column, ddl string }{
	{"image_refs", "ALTER TABLE canvas_tasks ADD COLUMN image_refs TEXT NULL"},
	{"video_refs", "ALTER TABLE canvas_tasks ADD COLUMN video_refs TEXT NULL"},
	{"ratio", "ALTER TABLE canvas_tasks ADD COLUMN ratio TEXT NOT NULL DEFAULT ''"},
	{"background", "ALTER TABLE canvas_tasks ADD COLUMN background TEXT NOT NULL DEFAULT ''"},
	// 81 号票的全景开关:空串 = 普通生图,存量行零迁移。落点纪律同
	// cover_strength(48 号票教训:列不被两条索引引用,新装库随建表 DDL
	// 先于索引存在,存量库走迁移循环)。
	{"scene_type", "ALTER TABLE canvas_tasks ADD COLUMN scene_type TEXT NOT NULL DEFAULT ''"},
	{"voice_spec", "ALTER TABLE canvas_tasks ADD COLUMN voice_spec TEXT NULL"},
	{"lyrics", "ALTER TABLE canvas_tasks ADD COLUMN lyrics TEXT NULL"},
	{"instrumental", "ALTER TABLE canvas_tasks ADD COLUMN instrumental INTEGER NOT NULL DEFAULT 1"},
	// 70 号票的无画布任务:ip_id 缺省 0 = 画布任务,存量行不回填,与
	// MySQL 侧同一条幂等 ALTER 路。
	{"ip_id", "ALTER TABLE canvas_tasks ADD COLUMN ip_id INTEGER NOT NULL DEFAULT 0"},
	// 98 号票的调用方付费:payer_key_id 缺省 0 = 界面任务(服务级 key 池),
	// 存量行零迁移即保语义;>0 = agent 任务,worker 按调用方凭据发上游调用。
	// 明文 key 不落库(只存哈希),列只记 key id 供审计与 Agent 面按调用方
	// 收窄任务读。落点纪律同 audio_ref(48 号票教训:列不被索引引用,新装
	// 库随建表 DDL 先于索引存在,存量库走迁移循环)。
	{"payer_key_id", "ALTER TABLE canvas_tasks ADD COLUMN payer_key_id INTEGER NOT NULL DEFAULT 0"},
	// 78 号票的翻唱参考:NULL = 普通音乐/歌曲任务,存量行零迁移(SQLite
	// 加列先于索引建 —— EnsureSchema 的 ALTER 循环在两条索引之后,列已在
	// 建表 DDL 内,存量库走迁移,与 62 号票同序)。
	{"audio_ref", "ALTER TABLE canvas_tasks ADD COLUMN audio_ref TEXT NULL"},
	// 80 号票的旋律保持强度:NULL = 未携带走上游缺省,存量行零迁移。
	// 落点纪律同 audio_ref(48 号票教训:加列迁移的列在两条索引不引用的
	// 前提下,新装库随建表 DDL 先于索引存在,存量库走迁移循环)。
	{"cover_strength", "ALTER TABLE canvas_tasks ADD COLUMN cover_strength REAL NULL"},
}

// EnsureSchema creates the canvas_tasks table and its indexes when missing,
// then widens an existing table in place. Idempotent.
func (s *SQLiteStore) EnsureSchema(ctx context.Context) error {
	if _, err := s.DB.ExecContext(ctx, sqliteSchema); err != nil {
		return err
	}
	for _, ddl := range sqliteIndexes {
		if _, err := s.DB.ExecContext(ctx, ddl); err != nil {
			return err
		}
	}
	for _, m := range sqliteMigrations {
		rows, err := s.DB.QueryContext(ctx, `PRAGMA table_info(canvas_tasks)`)
		if err != nil {
			return err
		}
		found := false
		for rows.Next() {
			var cid int
			var name, ctype string
			var notNull, pk int
			var dfltValue any
			if err := rows.Scan(&cid, &name, &ctype, &notNull, &dfltValue, &pk); err != nil {
				rows.Close()
				return err
			}
			if name == m.column {
				found = true
			}
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()
		if found {
			continue
		}
		if _, err := s.DB.ExecContext(ctx, m.ddl); err != nil {
			return err
		}
	}
	return nil
}

func (s *SQLiteStore) Create(ctx context.Context, t Task) (Task, error) {
	if t.Status == "" {
		t.Status = StatusQueued
	}
	now := sqlitedb.FormatTime(time.Now())
	_, err := s.DB.ExecContext(ctx,
		`INSERT INTO canvas_tasks (id, canvas_id, node_id, ip_id, payer_key_id, kind, prompt, model, size, ratio, background, scene_type, seconds, lyrics, instrumental, audio_ref, cover_strength, image_ref, image_refs, video_refs, voice_spec, status, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		t.ID, t.CanvasID, t.NodeID, t.IPID, t.PayerKeyID, t.Kind, t.Prompt, t.Model, t.Size, t.Ratio, t.Background, t.SceneType,
		t.Seconds, t.Lyrics, t.Instrumental, t.AudioRef, coverStrengthOrNull(t.CoverStrength), t.ImageRef, encodeImageRefs(t.ImageRefs), encodeVideoRefs(t.VideoRefs),
		encodeVoiceSpec(t.VoiceSpec), t.Status, now, now)
	if err != nil {
		return Task{}, err
	}
	return s.Get(ctx, t.ID)
}

func (s *SQLiteStore) Get(ctx context.Context, id string) (Task, error) {
	t, err := scanSQLiteTask(s.DB.QueryRowContext(ctx,
		`SELECT `+taskColumns+` FROM canvas_tasks WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Task{}, ErrNotFound
	}
	return t, err
}

func (s *SQLiteStore) ListByCanvas(ctx context.Context, canvasID int64, limit int) ([]Task, error) {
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
		t, err := scanSQLiteTask(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// ListByIP answers the IP's canvas-free tasks (70 号票), newest first ——
// 与 MySQL 版同构,仅 canvas_id=0 的行进列表(画布任务归属照旧查画布)。
func (s *SQLiteStore) ListByIP(ctx context.Context, ipID int64, limit int) ([]Task, error) {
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
		t, err := scanSQLiteTask(rows)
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
// (界面任务没有付费 key 维度)恒回空切片、不发查询。与 MySQL 版同构,仅
// 列表来源不同。无专用索引:表小,付费 key 维度走全表筛(98 号票裁量;
// 量级上来再补)。
func (s *SQLiteStore) ListByPayer(ctx context.Context, keyID int64, status Status, limit int) ([]Task, error) {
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
		t, err := scanSQLiteTask(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// Claim hands one queued task to this worker: FIFO pick, state transition
// and attempt bump land as one conditional UPDATE, so racing workers each
// take a different row and no task is ever claimed twice. 与 MySQL 版同一
// 写法:SELECT 拾取 → 条件 UPDATE → 受影响行数定胜负。SQLite 的 UPDATE
// 由单写者串行化,输家的 WHERE 命不中已易主的行,RowsAffected 为 0,与
// MySQL 的 affected 计数同语义;created_at 定宽 TEXT 字典序=时间序,
// ORDER BY created_at, id 的 FIFO 顺序不变。
func (s *SQLiteStore) Claim(ctx context.Context) (Task, error) {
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
			`UPDATE canvas_tasks SET status = ?, attempts = attempts + 1, updated_at = ?
			 WHERE id = ? AND status = ?`,
			StatusRunning, sqlitedb.FormatTime(time.Now()), id, StatusQueued)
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
func (s *SQLiteStore) RequeueRunning(ctx context.Context) (int64, error) {
	res, err := s.DB.ExecContext(ctx,
		`UPDATE canvas_tasks SET status = ?, updated_at = ? WHERE status = ?`,
		StatusQueued, sqlitedb.FormatTime(time.Now()), StatusRunning)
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
func (s *SQLiteStore) FinalizeSuccess(ctx context.Context, id string, a asset.Asset) (Task, bool, error) {
	return s.finalizeSuccess(ctx, id, a,
		`UPDATE canvas_tasks SET status = ?, asset_id = ?, image_url = ?, updated_at = ?
		 WHERE id = ? AND status = ?`)
}

// FinalizeVideoSuccess is the video twin: same transaction, the delivered
// address lands in video_url and the asset row carries kind video.
func (s *SQLiteStore) FinalizeVideoSuccess(ctx context.Context, id string, a asset.Asset) (Task, bool, error) {
	return s.finalizeSuccess(ctx, id, a,
		`UPDATE canvas_tasks SET status = ?, asset_id = ?, video_url = ?, updated_at = ?
		 WHERE id = ? AND status = ?`)
}

// finalizeSuccess 与 MySQL 版同一事务形状:database/sql 的事务 API 两边
// 一致,SQLite 事务同样没有隐式提交 —— 终态 UPDATE 落 0 行时素材插入随
// defer Rollback 一并作废。updated_at 由写入显式带上(SQLite 没有 ON
// UPDATE CURRENT_TIMESTAMP),与 MySQL 版的行内可见行为对齐。
func (s *SQLiteStore) finalizeSuccess(ctx context.Context, id string, a asset.Asset, update string) (Task, bool, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Task{}, false, err
	}
	defer tx.Rollback()

	now := sqlitedb.FormatTime(time.Now())
	res, err := tx.ExecContext(ctx,
		`INSERT INTO assets (kind, canvas_id, task_id, model, prompt, url, object_key, content_type, size_bytes, ip_id, created_at, last_used_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		a.Kind, a.CanvasID, a.TaskID, a.Model, a.Prompt, a.URL,
		a.ObjectKey, a.ContentType, a.SizeBytes, a.IPID, now, now)
	if err != nil {
		return Task{}, false, err
	}
	assetID, err := res.LastInsertId()
	if err != nil {
		return Task{}, false, err
	}

	res, err = tx.ExecContext(ctx, update, StatusSucceeded, assetID, a.URL,
		sqlitedb.FormatTime(time.Now()), id, StatusRunning)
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
func (s *SQLiteStore) FinalizeFailure(ctx context.Context, id, errMsg string) (Task, bool, error) {
	res, err := s.DB.ExecContext(ctx,
		`UPDATE canvas_tasks SET status = ?, error = ?, updated_at = ? WHERE id = ? AND status = ?`,
		StatusFailed, errMsg, sqlitedb.FormatTime(time.Now()), id, StatusRunning)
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
func (s *SQLiteStore) FinalizeCanceled(ctx context.Context, id string) (Task, bool, error) {
	res, err := s.DB.ExecContext(ctx,
		`UPDATE canvas_tasks SET status = ?, updated_at = ? WHERE id = ? AND status = ?`,
		StatusCanceled, sqlitedb.FormatTime(time.Now()), id, StatusRunning)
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

// Cancel closes one active task of the canvas as canceled:guarded on
// queued/running so a worker finishing in parallel decides the winner —
// exactly one of cancel and finalize lands. The caller cancels the gateway
// task separately (the handler, before flipping this row).
func (s *SQLiteStore) Cancel(ctx context.Context, id string, canvasID int64) (Task, error) {
	res, err := s.DB.ExecContext(ctx,
		`UPDATE canvas_tasks SET status = ?, updated_at = ?
		 WHERE id = ? AND canvas_id = ? AND status IN (?, ?)`,
		StatusCanceled, sqlitedb.FormatTime(time.Now()), id, canvasID, StatusQueued, StatusRunning)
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
func (s *SQLiteStore) AttachRemote(ctx context.Context, id, remoteTaskID string) (Task, bool, error) {
	res, err := s.DB.ExecContext(ctx,
		`UPDATE canvas_tasks SET remote_task_id = ?, updated_at = ? WHERE id = ? AND status = ?`,
		remoteTaskID, sqlitedb.FormatTime(time.Now()), id, StatusRunning)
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
// running task: 读改写以行内当前 JSON 为底,条件 UPDATE 的守卫与
// AttachRemote 同款(MySQL 版同构,updated_at 显式带上)。
func (s *SQLiteStore) attachVoiceSpec(ctx context.Context, id string, mutate func(*VoiceSpec)) (Task, bool, error) {
	t, err := s.Get(ctx, id)
	if err != nil {
		return Task{}, false, err
	}
	if t.Status != StatusRunning {
		return t, false, nil
	}
	mutate(&t.VoiceSpec)
	res, err := s.DB.ExecContext(ctx,
		`UPDATE canvas_tasks SET voice_spec = ?, updated_at = ? WHERE id = ? AND status = ?`,
		encodeVoiceSpec(t.VoiceSpec), sqlitedb.FormatTime(time.Now()), id, StatusRunning)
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

func (s *SQLiteStore) AttachVoiceChannel(ctx context.Context, id string, channelID int64) (Task, bool, error) {
	return s.attachVoiceSpec(ctx, id, func(spec *VoiceSpec) { spec.ChannelID = channelID })
}

func (s *SQLiteStore) AttachRemoteVoice(ctx context.Context, id, remoteVoiceID string) (Task, bool, error) {
	return s.attachVoiceSpec(ctx, id, func(spec *VoiceSpec) { spec.RemoteVoiceID = remoteVoiceID })
}

// FinalizeVoiceSuccess lands the preview asset (nil = 无试听,崩溃恢复
// 路径),the voices ledger row and the terminal state in one transaction;
// 与 MySQL 版同一事务形状(database/sql 的事务 API 两边一致),素材行的
// created_at 显式带上(SQLite 无默认值兜底差异)。
func (s *SQLiteStore) FinalizeVoiceSuccess(ctx context.Context, id string, in voice.CreateInput, preview *asset.Asset) (Task, bool, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Task{}, false, err
	}
	defer tx.Rollback()

	var previewID int64
	if preview != nil {
		now := sqlitedb.FormatTime(time.Now())
		res, err := tx.ExecContext(ctx,
			`INSERT INTO assets (kind, canvas_id, task_id, model, prompt, url, object_key, content_type, size_bytes, ip_id, created_at, last_used_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			preview.Kind, preview.CanvasID, preview.TaskID, preview.Model, preview.Prompt, preview.URL,
			preview.ObjectKey, preview.ContentType, preview.SizeBytes, preview.IPID, now, now)
		if err != nil {
			return Task{}, false, err
		}
		if previewID, err = res.LastInsertId(); err != nil {
			return Task{}, false, err
		}
	}
	now := sqlitedb.FormatTime(time.Now())
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO voices (voice_id, channel_id, target_model, name, source_mode, source_prompt, sample_asset_id, preview_asset_id, status, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		in.VoiceID, in.ChannelID, in.TargetModel, in.Name, in.SourceMode,
		voiceNullString(in.SourcePrompt), voiceNullInt64(in.SampleAssetID),
		voiceNullInt64(previewID), in.Status, now, now); err != nil {
		return Task{}, false, err
	}

	res, err := tx.ExecContext(ctx,
		`UPDATE canvas_tasks SET status = ?, asset_id = ?, updated_at = ? WHERE id = ? AND status = ?`,
		StatusSucceeded, previewID, sqlitedb.FormatTime(time.Now()), id, StatusRunning)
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
// in one transaction;任务行不设音频 URL 列(与 MySQL 版同构)。usage(字符数
// 与上游实报 token)并入 voice_spec 与终态同事务落行(评审 F2),行内当前
// spec 作合并底。
func (s *SQLiteStore) FinalizeTtsSuccess(ctx context.Context, id string, a asset.Asset, usage TtsUsage) (Task, bool, error) {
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

	now := sqlitedb.FormatTime(time.Now())
	res, err := tx.ExecContext(ctx,
		`INSERT INTO assets (kind, canvas_id, task_id, model, prompt, url, object_key, content_type, size_bytes, ip_id, created_at, last_used_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		a.Kind, a.CanvasID, a.TaskID, a.Model, a.Prompt, a.URL,
		a.ObjectKey, a.ContentType, a.SizeBytes, a.IPID, now, now)
	if err != nil {
		return Task{}, false, err
	}
	assetID, err := res.LastInsertId()
	if err != nil {
		return Task{}, false, err
	}

	res, err = tx.ExecContext(ctx,
		`UPDATE canvas_tasks SET status = ?, asset_id = ?, voice_spec = ?, updated_at = ? WHERE id = ? AND status = ?`,
		StatusSucceeded, assetID, encodeVoiceSpec(t.VoiceSpec), sqlitedb.FormatTime(time.Now()), id, StatusRunning)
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
// succeeded in one transaction;任务行不设音频 URL 列(与 MySQL 版同构)。
// voice_spec 一列不动(60 号票:配乐的事实都在任务行的 prompt/model 列,
// 前端按 source 判别回填)。
func (s *SQLiteStore) FinalizeMusicSuccess(ctx context.Context, id string, a asset.Asset) (Task, bool, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Task{}, false, err
	}
	defer tx.Rollback()

	now := sqlitedb.FormatTime(time.Now())
	res, err := tx.ExecContext(ctx,
		`INSERT INTO assets (kind, canvas_id, task_id, model, prompt, url, object_key, content_type, size_bytes, ip_id, created_at, last_used_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		a.Kind, a.CanvasID, a.TaskID, a.Model, a.Prompt, a.URL,
		a.ObjectKey, a.ContentType, a.SizeBytes, a.IPID, now, now)
	if err != nil {
		return Task{}, false, err
	}
	assetID, err := res.LastInsertId()
	if err != nil {
		return Task{}, false, err
	}

	res, err = tx.ExecContext(ctx,
		`UPDATE canvas_tasks SET status = ?, asset_id = ?, updated_at = ? WHERE id = ? AND status = ?`,
		StatusSucceeded, assetID, sqlitedb.FormatTime(time.Now()), id, StatusRunning)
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
func (s *SQLiteStore) ResetForRetry(ctx context.Context, id string, canvasID int64) (Task, error) {
	res, err := s.DB.ExecContext(ctx,
		`UPDATE canvas_tasks SET status = ?, error = NULL, asset_id = NULL, image_url = NULL, updated_at = ?
		 WHERE id = ? AND canvas_id = ? AND status = ?`,
		StatusQueued, sqlitedb.FormatTime(time.Now()), id, canvasID, StatusFailed)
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

// scanSQLiteTask 是 scanTask 的 SQLite 版:created_at/updated_at 是 TEXT,
// 读出转回 time.Time,保持与 MySQL 版相同的 Go 返回类型。
func scanSQLiteTask(row rowScanner) (Task, error) {
	var t Task
	var errMsg, imageURL, videoURL, imageRef, imageRefs, videoRefs, voiceSpec, lyrics, audioRef sql.NullString
	var createdAt, updatedAt string
	var assetID sql.NullInt64
	var coverStrength sql.NullFloat64
	if err := row.Scan(&t.ID, &t.CanvasID, &t.NodeID, &t.IPID, &t.PayerKeyID, &t.Kind, &t.Prompt, &t.Model,
		&t.Size, &t.Ratio, &t.Background, &t.SceneType, &t.Seconds, &lyrics, &t.Instrumental, &audioRef, &coverStrength, &imageRef, &imageRefs, &videoRefs, &t.Status, &t.Attempts, &errMsg, &assetID,
		&imageURL, &videoURL, &t.RemoteTaskID, &voiceSpec, &createdAt, &updatedAt); err != nil {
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
	var err error
	if t.CreatedAt, err = sqlitedb.ParseTime(createdAt); err != nil {
		return Task{}, err
	}
	if t.UpdatedAt, err = sqlitedb.ParseTime(updatedAt); err != nil {
		return Task{}, err
	}
	return t, nil
}
