package agentapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/gachal/InfiniteChance/internal/apierr"
	"github.com/gachal/InfiniteChance/internal/apikey"
	"github.com/gachal/InfiniteChance/internal/sqlitedb"
)

// scopeEnv 是 Agent 面鉴权用例的最小装配:一把把 key 落在真实 SQLite store 里。
type scopeEnv struct {
	store apikey.Store
}

func newScopeEnv(t *testing.T) *scopeEnv {
	t.Helper()
	db, err := sqlitedb.Open(filepath.Join(t.TempDir(), "scope.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	s := apikey.NewSQLiteStore(db)
	if err := s.EnsureSchema(context.Background()); err != nil {
		t.Fatal(err)
	}
	return &scopeEnv{store: s}
}

// seed 签一把 key 并返回完整值。
func (e *scopeEnv) seed(t *testing.T, name string, agent bool, mut func(*apikey.Key)) string {
	t.Helper()
	full, err := apikey.Generate()
	if err != nil {
		t.Fatal(err)
	}
	k := apikey.Key{Name: name, Prefix: apikey.PrefixOf(full), KeyHash: apikey.Hash(full), AgentEnabled: agent}
	if mut != nil {
		mut(&k)
	}
	if _, err := e.store.Create(context.Background(), k); err != nil {
		t.Fatal(err)
	}
	return full
}

func TestAuthenticateDecisions(t *testing.T) {
	env := newScopeEnv(t)
	ctx := context.Background()
	past := time.Now().Add(-time.Hour)

	cases := []struct {
		name       string
		presented  string
		seed       func() string
		wantStatus int
		wantCode   string
	}{
		{name: "没带 key", wantStatus: http.StatusUnauthorized, wantCode: apikey.CodeMissingAPIKey},
		{name: "未知 key", presented: "sk-unknown", wantStatus: http.StatusUnauthorized, wantCode: apikey.CodeInvalidAPIKey},
		{name: "已吊销", seed: func() string {
			return env.seed(t, "revoked", true, func(k *apikey.Key) { k.RevokedAt = &past })
		}, wantStatus: http.StatusUnauthorized, wantCode: apikey.CodeKeyRevoked},
		{name: "已过期", seed: func() string {
			return env.seed(t, "expired", true, func(k *apikey.Key) { k.ExpiresAt = &past })
		}, wantStatus: http.StatusUnauthorized, wantCode: apikey.CodeKeyExpired},
		// 吊销/过期先于作用域裁决:一把死 key 报的是死,不是没开通。
		{name: "已吊销且未开通", seed: func() string {
			return env.seed(t, "revoked-plain", false, func(k *apikey.Key) { k.RevokedAt = &past })
		}, wantStatus: http.StatusUnauthorized, wantCode: apikey.CodeKeyRevoked},
		{name: "有效但未开通 agent 面", seed: func() string {
			return env.seed(t, "plain", false, nil)
		}, wantStatus: http.StatusForbidden, wantCode: CodeAgentScopeRequired},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			presented := tc.presented
			if tc.seed != nil {
				presented = tc.seed()
			}
			_, err := authenticate(ctx, env.store, presented)
			var e *apierr.Error
			if !errorAs(err, &e) {
				t.Fatalf("err = %v, want *apierr.Error", err)
			}
			if e.Status != tc.wantStatus || e.Code != tc.wantCode {
				t.Fatalf("status/code = %d/%q, want %d/%q", e.Status, e.Code, tc.wantStatus, tc.wantCode)
			}
			// 文案不得回显明文 key。
			if presented != "" && strings.Contains(e.Message, presented) {
				t.Fatalf("拒绝文案回显了明文 key: %q", e.Message)
			}
		})
	}

	ok := env.seed(t, "agent", true, nil)
	caller, err := authenticate(ctx, env.store, ok)
	if err != nil {
		t.Fatalf("开通的 key 应通过: %v", err)
	}
	if caller.Secret != ok || caller.Key.Name != "agent" || !caller.Key.AgentEnabled {
		t.Fatalf("Caller = %+v, secret 回传错位", caller.Key)
	}
}

func errorAs(err error, target **apierr.Error) bool {
	e, ok := err.(*apierr.Error)
	if ok {
		*target = e
	}
	return ok
}

func TestRequireScopePutsCallerInContextAndRejectsBeforeHandler(t *testing.T) {
	gin.SetMode(gin.TestMode)
	env := newScopeEnv(t)
	plain := env.seed(t, "plain", false, nil)
	agent := env.seed(t, "agent", true, nil)

	reached := 0
	r := gin.New()
	group := r.Group("/agent/v1", RequireScope(env.store))
	group.GET("/ping", func(c *gin.Context) {
		reached++
		caller, ok := CallerFrom(c)
		if !ok || caller.Key.Name != "agent" {
			c.String(http.StatusInternalServerError, "no caller")
			return
		}
		c.String(http.StatusOK, "pong")
	})

	do := func(key string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/agent/v1/ping", nil)
		if key != "" {
			req.Header.Set("Authorization", "Bearer "+key)
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}

	if w := do(agent); w.Code != http.StatusOK {
		t.Fatalf("开通的 key: %d %s", w.Code, w.Body.String())
	}
	if w := do(plain); w.Code != http.StatusForbidden {
		t.Fatalf("未开通的 key: %d, want 403", w.Code)
	}
	var body struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(do(plain).Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Error.Code != CodeAgentScopeRequired || body.Error.Message == "" {
		t.Fatalf("403 形状 = %+v", body.Error)
	}
	if w := do(""); w.Code != http.StatusUnauthorized {
		t.Fatalf("没带 key: %d, want 401", w.Code)
	}
	if w := do("sk-nope"); w.Code != http.StatusUnauthorized {
		t.Fatalf("未知 key: %d, want 401", w.Code)
	}
	if reached != 1 {
		t.Fatalf("被拒的请求不该进到 handler,reached = %d", reached)
	}
}

func TestCallerTravelsThroughRequestContext(t *testing.T) {
	caller := Caller{Secret: "sk-x"}
	r := withCaller(httptest.NewRequest(http.MethodPost, "/mcp", nil), caller)
	got, ok := callerFromContext(r.Context())
	if !ok || got.Secret != "sk-x" {
		t.Fatalf("context 里的调用方 = %+v %v", got, ok)
	}
	if _, ok := callerFromContext(context.Background()); ok {
		t.Fatal("没放过的 context 不应取出调用方")
	}
}
