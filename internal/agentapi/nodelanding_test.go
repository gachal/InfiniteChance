package agentapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/gachal/InfiniteChance/internal/apierr"
	"github.com/gachal/InfiniteChance/internal/canvas"
	"github.com/gachal/InfiniteChance/internal/sqlitedb"
)

func newCanvasStore(t *testing.T) canvas.Store {
	t.Helper()
	db, err := sqlitedb.Open(t.TempDir() + "/canvas.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	s := canvas.NewSQLiteStore(db)
	if err := s.EnsureSchema(context.Background()); err != nil {
		t.Fatal(err)
	}
	return s
}

func mustCanvas(t *testing.T, s canvas.Store, graph string) canvas.Canvas {
	t.Helper()
	cv, err := s.Create(context.Background(), 7, "c", []byte(graph), "story")
	if err != nil {
		t.Fatal(err)
	}
	return cv
}

type graphShape struct {
	Nodes []json.RawMessage `json:"nodes"`
	Edges []json.RawMessage `json:"edges"`
	Extra map[string]any    `json:"-"`
	Raw   map[string]json.RawMessage
}

func loadShape(t *testing.T, s canvas.Store, id int64) graphShape {
	t.Helper()
	cv, err := s.Get(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	var shape graphShape
	if err := json.Unmarshal(cv.Graph, &shape.Raw); err != nil {
		t.Fatalf("graph 不是 JSON 对象: %v\n%s", err, cv.Graph)
	}
	if n, ok := shape.Raw["nodes"]; ok {
		json.Unmarshal(n, &shape.Nodes)
	}
	if e, ok := shape.Raw["edges"]; ok {
		json.Unmarshal(e, &shape.Edges)
	}
	return shape
}

type landedNode struct {
	ID       string         `json:"id"`
	Type     string         `json:"type"`
	Position Position       `json:"position"`
	Data     map[string]any `json:"data"`
}

func TestAppendNodeOnEmptyCanvasLandsAtOrigin(t *testing.T) {
	s := newCanvasStore(t)
	cv := mustCanvas(t, s, `{}`)
	id, err := AppendNode(context.Background(), s, cv.ID, "image",
		map[string]any{"url": "", "note": "", "prompt": "p", "model": "m"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^image-\d+-[0-9a-f]{8}$`).MatchString(id) {
		t.Fatalf("节点 id 形状 = %q", id)
	}
	shape := loadShape(t, s, cv.ID)
	if len(shape.Nodes) != 1 {
		t.Fatalf("nodes = %d, want 1", len(shape.Nodes))
	}
	var n landedNode
	if err := json.Unmarshal(shape.Nodes[0], &n); err != nil {
		t.Fatal(err)
	}
	if n.ID != id || n.Type != "image" || n.Position != (Position{}) {
		t.Fatalf("落下的节点 = %+v", n)
	}
	if n.Data["prompt"] != "p" || n.Data["model"] != "m" || n.Data["url"] != "" {
		t.Fatalf("data = %v", n.Data)
	}
	// 节点字段次序与键集照前端 snapshot():id / type / position / data,不多不少。
	var keys map[string]json.RawMessage
	json.Unmarshal(shape.Nodes[0], &keys)
	if len(keys) != 4 {
		t.Fatalf("节点键集 = %v, want 恰好 id/type/position/data", keys)
	}
	// 保存后版本号 +1:开着的编辑器下次保存会撞锁走冲突横幅。
	after, _ := s.Get(context.Background(), cv.ID)
	if after.Version != cv.Version+1 {
		t.Fatalf("version = %d, want %d", after.Version, cv.Version+1)
	}
}

func TestAppendNodeKeepsExistingBytesAndDerivesPosition(t *testing.T) {
	s := newCanvasStore(t)
	existing := `[{"id":"image-1-1","type":"image","position":{"x":100,"y":50},"data":{"url":"/api/assets/1/content","note":"n","prompt":"a b","model":"m"}},{"id":"video-2-2","type":"video","position":{"x":900,"y":-40},"data":{"url":"","note":""}}]`
	cv := mustCanvas(t, s, `{"nodes":`+existing+`,"edges":[{"id":"e-image-1-1-video-2-2","source":"image-1-1","target":"video-2-2","sourceHandle":null,"targetHandle":null}],"viewport":{"x":0,"y":0,"zoom":1}}`)

	id, err := AppendNode(context.Background(), s, cv.ID, "video", map[string]any{"url": "", "note": ""}, nil)
	if err != nil {
		t.Fatal(err)
	}
	shape := loadShape(t, s, cv.ID)
	if len(shape.Nodes) != 3 {
		t.Fatalf("nodes = %d, want 3", len(shape.Nodes))
	}
	// 既有节点原样保留(服务端只追加、不重新编码别人的节点)。
	var want []any
	if err := json.Unmarshal([]byte(existing), &want); err != nil {
		t.Fatal(err)
	}
	var got []any
	nodesRaw, _ := json.Marshal(shape.Nodes[:2])
	if err := json.Unmarshal(nodesRaw, &got); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(want, got) {
		t.Fatalf("既有节点被改写:\nwant %s\ngot  %s", existing, nodesRaw)
	}
	if len(shape.Edges) != 1 || string(shape.Raw["viewport"]) != `{"x":0,"y":0,"zoom":1}` {
		t.Fatalf("连线或顶层其他键被改动: edges=%d viewport=%s", len(shape.Edges), shape.Raw["viewport"])
	}
	var n landedNode
	json.Unmarshal(shape.Nodes[2], &n)
	if n.ID != id {
		t.Fatalf("新节点不在末尾或 id 错位: %+v", n)
	}
	// 最右节点 x=900 → 落 1220;两个节点 → 级联 2×120。
	if n.Position.X != 900+landingGapX || n.Position.Y != 2*landingStepY {
		t.Fatalf("缺省位置 = %+v, want {1220 240}", n.Position)
	}
}

func TestAppendNodeHonoursExplicitPositionAndRejectsMissingCanvas(t *testing.T) {
	s := newCanvasStore(t)
	cv := mustCanvas(t, s, `{"nodes":[],"edges":[]}`)
	_, err := AppendNode(context.Background(), s, cv.ID, "audio", nil, &Position{X: 55.5, Y: -3})
	if err != nil {
		t.Fatal(err)
	}
	shape := loadShape(t, s, cv.ID)
	var n landedNode
	json.Unmarshal(shape.Nodes[0], &n)
	if n.Position != (Position{X: 55.5, Y: -3}) || n.Data == nil || len(n.Data) != 0 {
		t.Fatalf("显式位置 / 空 data = %+v", n)
	}

	_, err = AppendNode(context.Background(), s, 999, "image", nil, nil)
	var e *apierr.Error
	if !errors.As(err, &e) || e.Status != http.StatusNotFound || e.Code != "not_found" {
		t.Fatalf("画布不存在: %v, want 404 not_found", err)
	}
}

func TestRemoveNodeAndNodeExists(t *testing.T) {
	s := newCanvasStore(t)
	cv := mustCanvas(t, s, `{"nodes":[{"id":"image-keep-0","type":"image","position":{"x":0,"y":0},"data":{}}],"edges":[]}`)
	id, err := AppendNode(context.Background(), s, cv.ID, "image", map[string]any{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	var e *apierr.Error
	ok, err := NodeExists(context.Background(), s, cv.ID, id)
	if err != nil || !ok {
		t.Fatalf("追加后应查得到: %v %v", ok, err)
	}
	if ok, _ := NodeExists(context.Background(), s, cv.ID, "image-none"); ok {
		t.Fatal("不存在的节点不应查到")
	}
	if _, err := NodeExists(context.Background(), s, 42, id); !errors.As(err, &e) || e.Status != http.StatusNotFound {
		t.Fatalf("画布不存在: %v, want 404", err)
	}
	if err := RemoveNode(context.Background(), s, cv.ID, id); err != nil {
		t.Fatal(err)
	}
	shape := loadShape(t, s, cv.ID)
	if len(shape.Nodes) != 1 || !strings.Contains(string(shape.Nodes[0]), "image-keep-0") {
		t.Fatalf("补偿删除只摘自己那个节点: %s", shape.Nodes)
	}
	if ok, _ := NodeExists(context.Background(), s, cv.ID, id); ok {
		t.Fatal("删除后不应再查到")
	}
}

// racingStore 在第一次 Get 之后模拟「开着的编辑器抢先保存了一帧」:追加
// 一个外来节点并抬版本号,逼 AppendNode 撞乐观锁后重读重做。
type racingStore struct {
	canvas.Store
	t     *testing.T
	raced bool
}

func (r *racingStore) Get(ctx context.Context, id int64) (canvas.Canvas, error) {
	cv, err := r.Store.Get(ctx, id)
	if err == nil && !r.raced {
		r.raced = true
		var doc map[string]json.RawMessage
		json.Unmarshal(cv.Graph, &doc)
		doc["nodes"] = []byte(`[{"id":"image-foreign-0","type":"image","position":{"x":10,"y":10},"data":{}}]`)
		graph, _ := json.Marshal(doc)
		if _, err := r.Store.SaveGraph(ctx, id, graph, cv.Version); err != nil {
			r.t.Fatal(err)
		}
	}
	return cv, err
}

func TestAppendNodeRetriesOnVersionConflict(t *testing.T) {
	base := newCanvasStore(t)
	cv := mustCanvas(t, base, `{"nodes":[],"edges":[]}`)
	s := &racingStore{Store: base, t: t}
	id, err := AppendNode(context.Background(), s, cv.ID, "image", map[string]any{}, nil)
	if err != nil {
		t.Fatalf("撞锁后应重试成功: %v", err)
	}
	shape := loadShape(t, base, cv.ID)
	if len(shape.Nodes) != 2 {
		t.Fatalf("重试后两个节点都在: %s", shape.Nodes)
	}
	// 重做是在别人的新版本上:位置按外来节点重算(最右 10 → 330)。
	var n landedNode
	json.Unmarshal(shape.Nodes[1], &n)
	if n.ID != id || n.Position.X != 10+landingGapX {
		t.Fatalf("重试落下的节点 = %+v", n)
	}
	after, _ := base.Get(context.Background(), cv.ID)
	if after.Version != cv.Version+2 {
		t.Fatalf("version = %d, want %d", after.Version, cv.Version+2)
	}
}

// 一直撞锁(编辑器连续保存)时放弃并回 409,不无限重试。
type alwaysRacingStore struct {
	canvas.Store
}

func (r *alwaysRacingStore) Get(ctx context.Context, id int64) (canvas.Canvas, error) {
	cv, err := r.Store.Get(ctx, id)
	if err == nil {
		r.Store.SaveGraph(ctx, id, cv.Graph, cv.Version) // 抬版本号,图不变
	}
	return cv, err
}

func TestAppendNodeGivesUpAfterMaxTries(t *testing.T) {
	base := newCanvasStore(t)
	cv := mustCanvas(t, base, `{"nodes":[],"edges":[]}`)
	s := &alwaysRacingStore{Store: base}
	_, err := AppendNode(context.Background(), s, cv.ID, "image", nil, nil)
	var e *apierr.Error
	if !errors.As(err, &e) || e.Status != http.StatusConflict || e.Code != "version_conflict" {
		t.Fatalf("err = %v, want 409 version_conflict", err)
	}
	if shape := loadShape(t, base, cv.ID); len(shape.Nodes) != 0 {
		t.Fatalf("放弃后不应留下节点: %s", shape.Nodes)
	}
	if errors.Is(err, canvas.ErrVersionConflict) {
		t.Fatal("内部哨兵不该泄漏给调用方")
	}
}
