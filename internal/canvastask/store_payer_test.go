package canvastask

// 98 号票调用方付费的落列与读路径测试(SQLite 侧,永不 skip):payer_key_id
// 随 Create/Get/Claim 保真往返、ListByPayer 按付费 key 收窄,存量旧表由
// EnsureSchema 原地加列(store_sqlite_test.go 的 80 号票迁移测试同范式)。
// MySQL 侧对应用例在 store_payer_mysql_test.go(无基础设施自动 skip)。

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/gachal/InfiniteChance/internal/asset"
	"github.com/gachal/InfiniteChance/internal/sqlitedb"
)

// TestSQLiteCanvasTaskPayerKeyIDRoundTrip 覆盖 98 号票的 payer_key_id 列:
// agent 任务行(>0)与界面任务行(缺省 0)都保真往返 —— worker 认领
// (Claim)与后续读取(Get)拿到的凭据维度必须与提交时一致,否则调用方
// 付费在重启/重试后失联。
func TestSQLiteCanvasTaskPayerKeyIDRoundTrip(t *testing.T) {
	s := newSQLiteStore(t)
	ctx := context.Background()

	paid, err := s.Create(ctx, Task{
		ID: mustTaskID(t), CanvasID: 1, NodeID: "image-1", Kind: KindImage,
		Prompt: "p", Model: "img-m", PayerKeyID: 42,
	})
	if err != nil {
		t.Fatalf("Create paid: %v", err)
	}
	got, err := s.Get(ctx, paid.ID)
	if err != nil {
		t.Fatalf("Get paid: %v", err)
	}
	if got.PayerKeyID != 42 {
		t.Fatalf("payer_key_id = %d, want 42 verbatim", got.PayerKeyID)
	}

	free, err := s.Create(ctx, Task{
		ID: mustTaskID(t), CanvasID: 1, NodeID: "image-2", Kind: KindImage,
		Prompt: "p", Model: "img-m",
	})
	if err != nil {
		t.Fatalf("Create free: %v", err)
	}
	got, err = s.Get(ctx, free.ID)
	if err != nil {
		t.Fatalf("Get free: %v", err)
	}
	if got.PayerKeyID != 0 {
		t.Errorf("plain payer_key_id = %d, want 0(缺省 = 界面任务)", got.PayerKeyID)
	}

	// 认领是 worker 拿到凭据维度的入口:Claim 带回的行必须仍是 42。
	if _, err := s.Claim(ctx); err != nil {
		t.Fatalf("Claim: %v", err)
	}
	claimed, err := s.Get(ctx, paid.ID)
	if err != nil {
		t.Fatalf("Get claimed: %v", err)
	}
	if claimed.Status != StatusRunning || claimed.PayerKeyID != 42 {
		t.Errorf("claimed = %s payer %d, want running 且凭据维度不丢", claimed.Status, claimed.PayerKeyID)
	}
}

// TestSQLiteCanvasTaskListByPayer 覆盖 98 号票的 ListByPayer:按付费 key
// 收窄、newest first、limit 截断;keyID <= 0 恒回空切片且不发查询(用已
// 取消的 context 证明 —— 真发查询必然报 context 已取消)。
func TestSQLiteCanvasTaskListByPayer(t *testing.T) {
	s := newSQLiteStore(t)
	ctx := context.Background()

	seed := func(canvasID int64, ipID int64, payer int64) Task {
		t.Helper()
		id, err := NewID()
		if err != nil {
			t.Fatal(err)
		}
		task, err := s.Create(ctx, Task{
			ID: id, CanvasID: canvasID, NodeID: "n", IPID: ipID, Kind: KindImage,
			Prompt: "p", Model: "img-m", PayerKeyID: payer,
		})
		if err != nil {
			t.Fatalf("seed payer %d: %v", payer, err)
		}
		time.Sleep(3 * time.Millisecond) // created_at 定宽 TEXT 按序可断言
		return task
	}
	old := seed(1, 0, 42)
	seed(0, 0, 43)
	fresh := seed(2, 0, 42)
	seed(0, 9, 0)

	got, err := s.ListByPayer(ctx, 42, "", 10)
	if err != nil {
		t.Fatalf("ListByPayer(42): %v", err)
	}
	if len(got) != 2 || got[0].ID != fresh.ID || got[1].ID != old.ID {
		t.Fatalf("ListByPayer(42) = [%s %s](%d 条), want [fresh old] newest first", got[0].ID, got[1].ID, len(got))
	}

	// limit 截断:只留最新一条。
	got, err = s.ListByPayer(ctx, 42, "", 1)
	if err != nil {
		t.Fatalf("ListByPayer(42, 1): %v", err)
	}
	if len(got) != 1 || got[0].ID != fresh.ID {
		t.Fatalf("ListByPayer(42, 1) = %d 条, want the newest only", len(got))
	}

	// 状态过滤发生在 LIMIT 之前:较旧的那条改成 failed 后,按 failed 取 1 条
	// 仍越过更新的 queued 行拿到它(先截断再筛会让窗口外的行永远查不到)。
	if _, err := s.DB.Exec(`UPDATE canvas_tasks SET status = ? WHERE id = ?`, StatusFailed, old.ID); err != nil {
		t.Fatal(err)
	}
	got, err = s.ListByPayer(ctx, 42, StatusFailed, 1)
	if err != nil || len(got) != 1 || got[0].ID != old.ID {
		t.Fatalf("ListByPayer(42, failed, 1) = %d 条 err %v, want the older failed row past the newer queued one", len(got), err)
	}

	// 界面任务没有付费 key 维度:keyID <= 0 恒空,且不发查询(已取消的
	// context 下任何真查询都会报错)。
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	got, err = s.ListByPayer(canceled, 0, "", 10)
	if err != nil || len(got) != 0 {
		t.Fatalf("ListByPayer(0) = %d 条 err %v, want empty without querying", len(got), err)
	}
	got, err = s.ListByPayer(canceled, -1, "", 10)
	if err != nil || len(got) != 0 {
		t.Fatalf("ListByPayer(-1) = %d 条 err %v, want empty without querying", len(got), err)
	}
}

// TestSQLiteCanvasTaskPayerKeyIDMigratesOldTable 覆盖 98 号票的存量桌面库
// 迁移:没有 payer_key_id 列的旧表必须被 EnsureSchema 原地加列(与 80 号票
// cover_strength 同一条幂等 ALTER 路),加列后 agent 任务行保真、旧行读 0
// (全部读作界面任务,零迁移保语义)。
func TestSQLiteCanvasTaskPayerKeyIDMigratesOldTable(t *testing.T) {
	db, err := sqlitedb.Open(filepath.Join(t.TempDir(), "old.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	ctx := context.Background()

	// 旧形状:98 号票为止的表(没有 payer_key_id)。
	if _, err := db.ExecContext(ctx, `CREATE TABLE canvas_tasks (
		id TEXT NOT NULL PRIMARY KEY,
		canvas_id INTEGER NOT NULL,
		node_id TEXT NOT NULL,
		ip_id INTEGER NOT NULL DEFAULT 0,
		kind TEXT NOT NULL,
		prompt TEXT NOT NULL,
		model TEXT NOT NULL,
		size TEXT NOT NULL DEFAULT '',
		ratio TEXT NOT NULL DEFAULT '',
		background TEXT NOT NULL DEFAULT '',
		scene_type TEXT NOT NULL DEFAULT '',
		seconds INTEGER NOT NULL DEFAULT 0,
		lyrics TEXT NULL,
		instrumental INTEGER NOT NULL DEFAULT 1,
		audio_ref TEXT NULL,
		cover_strength REAL NULL,
		image_ref TEXT NULL,
		image_refs TEXT NULL,
		video_refs TEXT NULL,
		status TEXT NOT NULL,
		attempts INTEGER NOT NULL DEFAULT 0,
		error TEXT NULL,
		asset_id INTEGER NULL,
		image_url TEXT NULL,
		video_url TEXT NULL,
		remote_task_id TEXT NOT NULL DEFAULT '',
		voice_spec TEXT NULL,
		created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f000Z','now')),
		updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f000Z','now'))
	)`); err != nil {
		t.Fatalf("create old table: %v", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO canvas_tasks
		(id, canvas_id, node_id, kind, prompt, model, status, created_at, updated_at)
		VALUES ('ct_legacy', 1, 'image-0', 'image', '旧行', 'img-m', 'failed',
			'2026-12-01T00:00:00.000000000Z', '2026-12-01T00:00:00.000000000Z')`); err != nil {
		t.Fatalf("seed legacy row: %v", err)
	}

	assets := asset.NewSQLiteStore(db)
	if err := assets.EnsureSchema(ctx); err != nil {
		t.Fatal(err)
	}
	s := NewSQLiteStore(db, assets)
	if err := s.EnsureSchema(ctx); err != nil {
		t.Fatalf("EnsureSchema on old table: %v", err)
	}

	// 旧行读 0 = 界面任务(缺省零迁移保语义)。
	legacy, err := s.Get(ctx, "ct_legacy")
	if err != nil {
		t.Fatalf("Get legacy: %v", err)
	}
	if legacy.PayerKeyID != 0 {
		t.Fatalf("legacy payer_key_id = %d, want 0(存量行 = 界面任务)", legacy.PayerKeyID)
	}

	// 加列后 agent 任务行保真往返。
	id, err := NewID()
	if err != nil {
		t.Fatal(err)
	}
	task, err := s.Create(ctx, Task{
		ID: id, CanvasID: 0, Kind: KindImage, Prompt: "p", Model: "img-m", PayerKeyID: 7,
	})
	if err != nil {
		t.Fatalf("Create after migration: %v", err)
	}
	got, err := s.Get(ctx, task.ID)
	if err != nil || got.PayerKeyID != 7 {
		t.Fatalf("got = %+v err %v, want payer_key_id 7 back after migration", got, err)
	}
}
