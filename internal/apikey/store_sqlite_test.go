package apikey

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/gachal/InfiniteChance/internal/sqlitedb"
)

// newSQLiteStore opens a throwaway desktop-shaped store.
func newSQLiteStore(t *testing.T) *SQLiteStore {
	t.Helper()
	db, err := sqlitedb.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	s := NewSQLiteStore(db)
	if err := s.EnsureSchema(context.Background()); err != nil {
		t.Fatal(err)
	}
	return s
}

// 计费核心语义(与 MySQL 套件互为镜像):预扣的条件更新不超扣、
// 吊销即刻拒付、充值与流水原子。
func TestSQLiteReserveAndGuards(t *testing.T) {
	s := newSQLiteStore(t)
	ctx := context.Background()

	k, err := s.Create(ctx, Key{
		Name:        "billing",
		Prefix:      "sk-pref",
		KeyHash:     Hash("sk-full"),
		QuotaMicros: 1_000,
	})
	if err != nil {
		t.Fatal(err)
	}

	balance, err := s.Reserve(ctx, k.ID, 300, ReasonEstimate)
	if err != nil {
		t.Fatalf("Reserve 300: %v", err)
	}
	if balance != 700 {
		t.Fatalf("balance after reserve = %d, want 700", balance)
	}

	if _, err := s.Reserve(ctx, k.ID, 800, ReasonEstimate); !errors.Is(err, ErrInsufficientQuota) {
		t.Fatalf("oversized reserve err = %v, want ErrInsufficientQuota", err)
	}

	if _, err := s.Reserve(ctx, 999, 1, ReasonEstimate); !errors.Is(err, ErrKeyNotFound) {
		t.Fatalf("unknown key reserve err = %v, want ErrKeyNotFound", err)
	}

	revoked, err := s.Revoke(ctx, k.ID, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if revoked.Status(time.Now()) != StatusRevoked {
		t.Fatalf("status after revoke = %q", revoked.Status(time.Now()))
	}
	if _, err := s.Reserve(ctx, k.ID, 1, ReasonEstimate); !errors.Is(err, ErrKeyNotActive) {
		t.Fatalf("revoked reserve err = %v, want ErrKeyNotActive", err)
	}
	if _, err := s.TopUp(ctx, k.ID, 100, ReasonManualTopUp); !errors.Is(err, ErrKeyNotActive) {
		t.Fatalf("revoked topup err = %v, want ErrKeyNotActive", err)
	}
}

func TestSQLiteTopUpAndLedger(t *testing.T) {
	s := newSQLiteStore(t)
	ctx := context.Background()

	k, err := s.Create(ctx, Key{
		Name:        "ledger",
		Prefix:      "sk-pref",
		KeyHash:     Hash("sk-full-2"),
		QuotaMicros: 500,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Reserve(ctx, k.ID, 200, ReasonEstimate); err != nil {
		t.Fatal(err)
	}
	updated, err := s.TopUp(ctx, k.ID, 1_000, ReasonManualTopUp)
	if err != nil {
		t.Fatal(err)
	}
	if updated.QuotaMicros != 1_300 { // 500 - 200(预扣) + 1_000
		t.Fatalf("quota after topup = %d, want 1300", updated.QuotaMicros)
	}

	log, err := s.QuotaLog(ctx, k.ID, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(log) != 3 { // initial + estimate + manual_topup
		t.Fatalf("ledger entries = %d, want 3", len(log))
	}
}

// 98 号票:Agent 面作用域开关随行存取,存量库(没有 agent_enabled 列的
// api_keys)由 EnsureSchema 幂等补列。
func TestSQLiteAgentEnabledRoundTripAndMigration(t *testing.T) {
	s := newSQLiteStore(t)
	ctx := context.Background()

	created, err := s.Create(ctx, Key{
		Name: "agent", Prefix: "sk-agent", KeyHash: Hash("sk-agent-full"),
		AgentEnabled: true, QuotaMicros: 500,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !created.AgentEnabled {
		t.Fatal("Create 应带出 agent_enabled")
	}
	byHash, err := s.ByHash(ctx, Hash("sk-agent-full"))
	if err != nil || !byHash.AgentEnabled {
		t.Fatalf("ByHash agent_enabled = %v (%v)", byHash.AgentEnabled, err)
	}
	list, err := s.List(ctx)
	if err != nil || len(list) != 1 || !list[0].AgentEnabled {
		t.Fatalf("List agent_enabled: %v %+v %v", len(list), list, err)
	}

	off, err := s.SetAgentEnabled(ctx, created.ID, false)
	if err != nil || off.AgentEnabled {
		t.Fatalf("SetAgentEnabled(false) = %+v, %v", off, err)
	}
	on, err := s.SetAgentEnabled(ctx, created.ID, true)
	if err != nil || !on.AgentEnabled {
		t.Fatalf("SetAgentEnabled(true) = %+v, %v", on, err)
	}
	if _, err := s.SetAgentEnabled(ctx, 9999, true); !errors.Is(err, ErrKeyNotFound) {
		t.Fatalf("missing key err = %v, want ErrKeyNotFound", err)
	}

	// 存量库:先建一张 98 号票之前形状的表,EnsureSchema 之后列在、值缺省 0。
	db, err := sqlitedb.Open(filepath.Join(t.TempDir(), "legacy.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	legacy := NewSQLiteStore(db)
	if _, err := db.Exec(`CREATE TABLE api_keys (
		id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT NOT NULL, prefix TEXT NOT NULL,
		key_hash TEXT NOT NULL, quota_micros INTEGER NOT NULL DEFAULT 0,
		expires_at TEXT NULL, revoked_at TEXT NULL,
		created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f000Z','now')),
		updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f000Z','now')),
		CONSTRAINT uniq_api_key_hash UNIQUE (key_hash))`); err != nil {
		t.Fatal(err)
	}
	// 时间戳照仓库纪律由写入方显式给(DDL 默认值只是兜底,不是可解析格式)。
	now := sqlitedb.FormatTime(time.Now())
	if _, err := db.Exec(`INSERT INTO api_keys (name, prefix, key_hash, created_at, updated_at)
		VALUES ('old', 'sk-old', 'h-old', ?, ?)`, now, now); err != nil {
		t.Fatal(err)
	}
	if err := legacy.EnsureSchema(ctx); err != nil {
		t.Fatal(err)
	}
	if err := legacy.EnsureSchema(ctx); err != nil {
		t.Fatalf("EnsureSchema 二次执行应幂等: %v", err)
	}
	old, err := legacy.ByHash(ctx, "h-old")
	if err != nil {
		t.Fatal(err)
	}
	if old.AgentEnabled {
		t.Fatal("存量 key 不应因升级自动获得 agent 作用域")
	}
}
