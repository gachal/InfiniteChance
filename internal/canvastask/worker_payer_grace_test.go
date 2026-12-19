package canvastask_test

// 付费任务的登记宽限(98 号票调用方付费):Agent 面是「先落任务行、后登记
// 调用方 key」,worker 的认领抢在登记前面时不该把合法提交判成「调用方 key
// 不可用」—— 落行不久的任务等一等就能等到登记;落行已久的任务(服务重启
// 后的孤儿)不等,照旧当场失败。

import (
	"context"
	"testing"
	"time"

	"github.com/gachal/InfiniteChance/internal/canvastask"
	"github.com/gachal/InfiniteChance/internal/sqlitedb"
)

// awaitSQLiteStatus 等任务进入指定状态(要在「已认领、还没判不可用」的
// 窗口里动手的测试用它)。
func awaitSQLiteStatus(t *testing.T, store *canvastask.SQLiteStore, id string, want canvastask.Status) canvastask.Task {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		task, err := store.Get(context.Background(), id)
		if err != nil {
			t.Fatalf("Get %s: %v", id, err)
		}
		if task.Status == want {
			return task
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("task %s never reached %s", id, want)
	return canvastask.Task{}
}

const payerUnavailablePlain = "Agent 面调用方 key 不可用(服务重启后内存登记丢失),任务中断,请重试"

func TestWorkerWaitsForLatePayerBinding(t *testing.T) {
	store, _, _ := newSQLiteVoiceWorld(t)
	srv, seen := sourceCaptureServer(t)
	service := canvastask.NewClient(srv.URL, "sk-service")
	payers := canvastask.NewPayers()
	// 先不登记:任务落行时登记表是空的,worker 会抢先认领。
	task := seedPayerImageTask(t, store, 12, 0, 7, "image-1")
	runSQLiteWorker(t, newSQLitePayerWorker(store, service,
		canvastask.WithPayers(payers),
		canvastask.WithPayerBindGrace(2*time.Second)))

	awaitSQLiteStatus(t, store, task.ID, canvastask.StatusRunning)
	payers.Bind(task.ID, "sk-caller")

	done := awaitSQLiteTask(t, store, task.ID)
	if done.Status != canvastask.StatusSucceeded {
		t.Fatalf("task = %s (%s), want succeeded(登记只晚了一步,不该判不可用)", done.Status, done.Error)
	}
	calls := seen()
	if len(calls) != 1 || calls[0].Authorization != "Bearer sk-caller" {
		t.Fatalf("gateway calls = %+v, want one call as the caller", calls)
	}
}

func TestWorkerPayerGraceOnlyCoversFreshTasks(t *testing.T) {
	store, _, db := newSQLiteVoiceWorld(t)
	const grace = 300 * time.Millisecond
	fresh := seedPayerImageTask(t, store, 0, 0, 7, "")
	stale := seedPayerImageTask(t, store, 0, 0, 7, "")
	// 把第二行的落行时间拨回一小时前:与重启后留在队列里的孤儿同形。
	if _, err := db.Exec("UPDATE canvas_tasks SET created_at = ? WHERE id = ?",
		sqlitedb.FormatTime(time.Now().Add(-time.Hour)), stale.ID); err != nil {
		t.Fatal(err)
	}

	started := time.Now()
	runSQLiteWorker(t, newSQLitePayerWorker(store, canvastask.NewClient("http://127.0.0.1:1", "sk-service"),
		canvastask.WithPayers(canvastask.NewPayers()),
		canvastask.WithPayerBindGrace(grace)))

	staleDone := awaitSQLiteTask(t, store, stale.ID)
	staleAfter := time.Since(started)
	freshDone := awaitSQLiteTask(t, store, fresh.ID)
	freshAfter := time.Since(started)

	for name, done := range map[string]canvastask.Task{"stale": staleDone, "fresh": freshDone} {
		if done.Status != canvastask.StatusFailed || done.Error != payerUnavailablePlain {
			t.Errorf("%s task = %s (%q), want failed with the unavailable reason", name, done.Status, done.Error)
		}
	}
	if staleAfter >= grace {
		t.Errorf("孤儿任务等了 %v 才失败,应不等宽限当场失败", staleAfter)
	}
	if freshAfter < grace/2 {
		t.Errorf("新任务 %v 就判了不可用,应先等满宽限(%v)", freshAfter, grace)
	}
}
