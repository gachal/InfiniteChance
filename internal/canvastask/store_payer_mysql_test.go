package canvastask_test

// 98 号票调用方付费的 MySQL 侧测试:payer_key_id 保真往返(含 Claim 带回)
// 与 ListByPayer 按付费 key 收窄 —— 与 SQLite 侧 store_payer_test.go 同一
// 组行为,双方言纪律的 MySQL 分支;无 compose 基础设施时随 openTaskTestDB
// 自动 skip。

import (
	"context"
	"testing"
	"time"

	"github.com/gachal/InfiniteChance/internal/canvastask"
)

func TestMySQLCanvasTaskPayerKeyIDRoundTripAndListByPayer(t *testing.T) {
	store, _ := openTaskTestDB(t)
	ctx := context.Background()

	seed := func(canvasID int64, payer int64) canvastask.Task {
		t.Helper()
		id, err := canvastask.NewID()
		if err != nil {
			t.Fatal(err)
		}
		task, err := store.Create(ctx, canvastask.Task{
			ID: id, CanvasID: canvasID, NodeID: "image-1", Kind: canvastask.KindImage,
			Prompt: "p", Model: "img-m", PayerKeyID: payer, Status: canvastask.StatusQueued,
		})
		if err != nil {
			t.Fatalf("seed payer %d: %v", payer, err)
		}
		time.Sleep(5 * time.Millisecond) // created_at 精度内拉开顺序
		return task
	}
	old := seed(1, 42)
	fresh := seed(2, 42)
	seed(3, 0)

	paid, err := store.Get(ctx, old.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if paid.PayerKeyID != 42 {
		t.Fatalf("payer_key_id = %d, want 42 verbatim", paid.PayerKeyID)
	}

	// 认领带回的行必须仍是 42:worker 拿凭据维度的入口。
	claimed, err := store.Claim(ctx)
	if err != nil {
		t.Fatalf("Claim: %v", err)
	}
	if claimed.PayerKeyID != 42 {
		t.Errorf("claimed payer_key_id = %d, want 42(worker 凭据维度不丢)", claimed.PayerKeyID)
	}

	got, err := store.ListByPayer(ctx, 42, "", 10)
	if err != nil {
		t.Fatalf("ListByPayer(42): %v", err)
	}
	if len(got) != 2 || got[0].ID != fresh.ID || got[1].ID != old.ID {
		t.Fatalf("ListByPayer(42) = %d 条 [%s %s], want 2 条 newest first", len(got), got[0].ID, got[1].ID)
	}
	// 状态过滤在 LIMIT 之前:old 已被认领(running),按 running 取 1 条越过
	// 更新的 queued 行拿到它。
	got, err = store.ListByPayer(ctx, 42, canvastask.StatusRunning, 1)
	if err != nil || len(got) != 1 || got[0].ID != old.ID {
		t.Fatalf("ListByPayer(42, running, 1) = %d 条 err %v, want the claimed older row", len(got), err)
	}

	empty, err := store.ListByPayer(ctx, 0, "", 10)
	if err != nil || len(empty) != 0 {
		t.Fatalf("ListByPayer(0) = %d 条 err %v, want empty(界面任务无付费维度)", len(empty), err)
	}
	empty, err = store.ListByPayer(ctx, -1, "", 10)
	if err != nil || len(empty) != 0 {
		t.Fatalf("ListByPayer(-1) = %d 条 err %v, want empty", len(empty), err)
	}
}
