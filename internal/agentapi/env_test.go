package agentapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/gachal/InfiniteChance/internal/apierr"
	"github.com/gachal/InfiniteChance/internal/apikey"
	"github.com/gachal/InfiniteChance/internal/asset"
	"github.com/gachal/InfiniteChance/internal/canvas"
	"github.com/gachal/InfiniteChance/internal/canvastask"
	"github.com/gachal/InfiniteChance/internal/channel"
	"github.com/gachal/InfiniteChance/internal/character"
	"github.com/gachal/InfiniteChance/internal/pricing"
	"github.com/gachal/InfiniteChance/internal/promptgen"
	"github.com/gachal/InfiniteChance/internal/prompttemplate"
	"github.com/gachal/InfiniteChance/internal/prop"
	"github.com/gachal/InfiniteChance/internal/scene"
	"github.com/gachal/InfiniteChance/internal/sqlitedb"
	"github.com/gachal/InfiniteChance/internal/voice"
)

// gwHit 是假网关收到的一次请求;gwReply 是测试预设的应答。
type gwHit struct {
	Method, Path, Auth, Source string
	Body                       string
}

type gwReply struct {
	Status int
	Body   string
}

// fakeGateway 扮演网关 /v1:按「METHOD PATH」查应答表,查不到回 200 {}。
type fakeGateway struct {
	mu      sync.Mutex
	hits    []gwHit
	replies map[string]gwReply
	srv     *httptest.Server
}

func newFakeGateway(t *testing.T) *fakeGateway {
	g := &fakeGateway{replies: map[string]gwReply{}}
	g.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := make([]byte, r.ContentLength)
		if r.ContentLength > 0 {
			r.Body.Read(body)
		}
		g.mu.Lock()
		g.hits = append(g.hits, gwHit{Method: r.Method, Path: r.URL.Path,
			Auth: r.Header.Get("Authorization"), Source: r.Header.Get("X-InfiniteChance-Source"), Body: string(body)})
		reply, ok := g.replies[r.Method+" "+r.URL.Path]
		g.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if !ok {
			w.WriteHeader(http.StatusOK)
			w.Write([]byte(`{}`))
			return
		}
		w.WriteHeader(reply.Status)
		w.Write([]byte(reply.Body))
	}))
	t.Cleanup(g.srv.Close)
	return g
}

func (g *fakeGateway) set(method, path string, status int, body string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.replies[method+" "+path] = gwReply{Status: status, Body: body}
}

func (g *fakeGateway) recorded() []gwHit {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]gwHit(nil), g.hits...)
}

// testEnv 把 Agent 面核心装配在一份临时 SQLite 上:store 全是真的,网关是
// 假的,调用方是一把开通了 agent 作用域的 key。
type testEnv struct {
	t          *testing.T
	svc        *Service
	caller     Caller
	keys       apikey.Store
	canvases   canvas.Store
	ips        canvas.IPStore
	characters character.Store
	scenes     scene.Store
	props      prop.Store
	voices     voice.Store
	assets     asset.Store
	tasks      canvastask.Store
	prices     pricing.Store
	channels   channel.Store
	templates  prompttemplate.Store
	payers     *canvastask.Payers
	gw         *fakeGateway
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	ctx := context.Background()
	db, err := sqlitedb.Open(t.TempDir() + "/agent.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })

	e := &testEnv{t: t}
	e.keys = apikey.NewSQLiteStore(db)
	e.canvases = canvas.NewSQLiteStore(db)
	e.ips = canvas.NewSQLiteIPStore(db)
	e.characters = character.NewSQLiteStore(db)
	e.scenes = scene.NewSQLiteStore(db)
	e.props = prop.NewSQLiteStore(db)
	e.voices = voice.NewSQLiteStore(db)
	e.assets = asset.NewSQLiteStore(db)
	e.prices = pricing.NewSQLiteStore(db)
	e.channels = channel.NewSQLiteStore(db)
	e.templates = prompttemplate.NewSQLiteStore(db)
	e.tasks = canvastask.NewSQLiteStore(db, e.assets.(*asset.SQLiteStore))
	for _, s := range []interface{ EnsureSchema(context.Context) error }{
		e.keys.(interface{ EnsureSchema(context.Context) error }), e.canvases.(interface{ EnsureSchema(context.Context) error }),
		e.ips.(interface{ EnsureSchema(context.Context) error }), e.characters.(interface{ EnsureSchema(context.Context) error }),
		e.scenes.(interface{ EnsureSchema(context.Context) error }), e.props.(interface{ EnsureSchema(context.Context) error }),
		e.voices.(interface{ EnsureSchema(context.Context) error }), e.assets.(interface{ EnsureSchema(context.Context) error }),
		e.prices.(interface{ EnsureSchema(context.Context) error }), e.channels.(interface{ EnsureSchema(context.Context) error }),
		e.templates.(interface{ EnsureSchema(context.Context) error }), e.tasks.(interface{ EnsureSchema(context.Context) error }),
	} {
		if err := s.EnsureSchema(ctx); err != nil {
			t.Fatalf("EnsureSchema: %v", err)
		}
	}

	e.gw = newFakeGateway(t)
	e.payers = canvastask.NewPayers()
	gateway := canvastask.NewClient(e.gw.srv.URL, "sk-service")
	e.svc = NewService(Deps{
		Keys:       e.keys,
		Canvases:   e.canvases,
		IPs:        e.ips,
		Characters: e.characters,
		Scenes:     e.scenes,
		Props:      e.props,
		Voices:     e.voices,
		Assets:     e.assets,
		Tasks:      e.tasks,
		TasksAPI: &canvastask.Handlers{Tasks: e.tasks, Canvases: e.canvases, Models: e.prices,
			Assets: e.assets, Gateway: gateway, Voices: e.voices, IPs: e.ips, Characters: e.characters,
			Payers: e.payers},
		TaskCatalogs: &canvastask.ModelHandlers{Prices: e.prices, Channels: e.channels},
		PromptAPI: &promptgen.Handlers{Templates: e.templates, Canvases: e.canvases, Assets: e.assets,
			Characters: e.characters, IPs: e.ips, Models: e.prices},
		PromptCatalog:  &promptgen.ModelHandlers{Prices: e.prices, Channels: e.channels},
		Templates:      &promptgen.CatalogHandlers{Templates: e.templates},
		Gateway:        gateway,
		Payers:         e.payers,
		GatewayBaseURL: e.gw.srv.URL,
	}).WithPollInterval(10 * time.Millisecond)

	full, err := apikey.Generate()
	if err != nil {
		t.Fatal(err)
	}
	k, err := e.keys.Create(ctx, apikey.Key{Name: "agent", Prefix: apikey.PrefixOf(full),
		KeyHash: apikey.Hash(full), AgentEnabled: true, QuotaMicros: 10_000_000})
	if err != nil {
		t.Fatal(err)
	}
	e.caller = Caller{Key: k, Secret: full}
	return e
}

// wantErr 断言 err 是指定状态码与 code 的 *apierr.Error。
func wantErr(t *testing.T, err error, status int, code string) {
	t.Helper()
	var e *apierr.Error
	if !errors.As(err, &e) {
		t.Fatalf("err = %v, want *apierr.Error %d %s", err, status, code)
	}
	if e.Status != status || e.Code != code {
		t.Fatalf("status/code = %d/%q, want %d/%q (%s)", e.Status, e.Code, status, code, e.Message)
	}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}
