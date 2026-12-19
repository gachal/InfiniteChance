package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/gachal/InfiniteChance/internal/canvas"
)

type stubCanvases struct {
	graph []byte
	err   error
}

func (s stubCanvases) Get(_ context.Context, _ int64) (canvas.Canvas, error) {
	return canvas.Canvas{Graph: s.graph}, s.err
}

// 98 号票:Agent 面的 read_canvas 复用同一份解析 —— 清单、连线、摘要截断
// 与节点数上限都由 ReadCanvas 一处把关。
func TestReadCanvasSummarizesNodesAndEdges(t *testing.T) {
	long := strings.Repeat("长", readCanvasSummaryRunes+10)
	graph := []byte(`{"nodes":[
		{"id":"image-1","type":"image","position":{"x":10,"y":20},"data":{"prompt":"` + long + `","model":"m"}},
		{"id":"script-2","type":"script","position":{"x":0,"y":0},"data":{"title":"第一幕","text":"正文"}},
		{"id":"bad","position":{"x":1,"y":1},"data":{}}
	],"edges":[{"id":"e1","source":"image-1","target":"script-2","sourceHandle":null}]}`)
	ov, err := ReadCanvas(context.Background(), stubCanvases{graph: graph}, 5)
	if err != nil {
		t.Fatal(err)
	}
	if ov.NodeCount != 3 || len(ov.Nodes) != 3 || len(ov.Edges) != 1 || ov.Truncated {
		t.Fatalf("overview = %+v", ov)
	}
	if ov.Nodes[0].Type != "image" || ov.Nodes[0].X != 10 || ov.Nodes[0].Y != 20 {
		t.Fatalf("node row = %+v", ov.Nodes[0])
	}
	// 超长摘要截到上限加省略号,并置位 summary_truncated。
	if !ov.Nodes[0].CutMore || len([]rune(ov.Nodes[0].Prompt)) != readCanvasSummaryRunes+1 {
		t.Fatalf("摘要未按上限截断: cut=%v len=%d", ov.Nodes[0].CutMore, len([]rune(ov.Nodes[0].Prompt)))
	}
	if ov.Nodes[1].Title != "第一幕" || ov.Nodes[1].Text != "正文" || ov.Nodes[1].CutMore {
		t.Fatalf("script row = %+v", ov.Nodes[1])
	}
	// 缺 type 的节点照列不误(type 空串),不让一条坏数据拖垮整图。
	if ov.Nodes[2].ID != "bad" || ov.Nodes[2].Type != "" {
		t.Fatalf("bad row = %+v", ov.Nodes[2])
	}
	if ov.Edges[0] != (CanvasEdge{ID: "e1", Source: "image-1", Target: "script-2"}) {
		t.Fatalf("edge = %+v", ov.Edges[0])
	}
	// payload 形状照旧:nodes / edges / node_count / truncated 四键。
	raw, _ := json.Marshal(ov)
	for _, key := range []string{`"nodes":[`, `"edges":[`, `"node_count":3`, `"truncated":false`} {
		if !strings.Contains(string(raw), key) {
			t.Fatalf("payload 缺 %s: %s", key, raw)
		}
	}
}

func TestReadCanvasTruncatesAndMapsErrors(t *testing.T) {
	nodes := make([]string, 0, readCanvasMaxNodes+1)
	for i := 0; i <= readCanvasMaxNodes; i++ {
		nodes = append(nodes, `{"id":"n","type":"image","position":{"x":0,"y":0},"data":{}}`)
	}
	ov, err := ReadCanvas(context.Background(),
		stubCanvases{graph: []byte(`{"nodes":[` + strings.Join(nodes, ",") + `],"edges":[]}`)}, 1)
	if err != nil {
		t.Fatal(err)
	}
	if !ov.Truncated || len(ov.Nodes) != readCanvasMaxNodes || ov.NodeCount != readCanvasMaxNodes+1 {
		t.Fatalf("超限未截断: truncated=%v listed=%d count=%d", ov.Truncated, len(ov.Nodes), ov.NodeCount)
	}

	if ov, err := ReadCanvas(context.Background(), stubCanvases{graph: []byte(`{}`)}, 1); err != nil ||
		len(ov.Nodes) != 0 || ov.Nodes == nil || ov.Edges == nil {
		t.Fatalf("空图应给空清单而非 nil: %+v %v", ov, err)
	}
	if _, err := ReadCanvas(context.Background(), stubCanvases{err: canvas.ErrNotFound}, 1); err == nil ||
		!strings.HasPrefix(err.Error(), "读取画布失败:") || !errors.Is(err, canvas.ErrNotFound) {
		t.Fatalf("读图失败应带上下文并保留哨兵: %v", err)
	}
	if _, err := ReadCanvas(context.Background(), stubCanvases{graph: []byte(`[1,2]`)}, 1); err == nil ||
		!strings.HasPrefix(err.Error(), "画布图不是可解析的 JSON:") {
		t.Fatalf("坏图应报可解析错误: %v", err)
	}
}
