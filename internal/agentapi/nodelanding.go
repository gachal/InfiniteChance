package agentapi

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/gachal/InfiniteChance/internal/apierr"
	"github.com/gachal/InfiniteChance/internal/canvas"
)

// Position 是落画布时节点的画布坐标(流程空间,与前端节点 position 同单位)。
type Position struct {
	X float64 `json:"x" jsonschema:"横坐标(流程空间)"`
	Y float64 `json:"y" jsonschema:"纵坐标(流程空间)"`
}

// 落画布的位置与重试旋钮。缺省位置 = 图最右一列再往右 landingGapX,并按
// 现有节点数向下级联 landingStepY —— 并发的多次追加不会叠在同一点;这
// 是 editor「视口中心级联」(placement.ts cascadeAnchor)的服务端近似:服务
// 端没有视口,只能拿图自身的包围盒当锚。
const (
	landingGapX     = 320
	landingStepY    = 120
	landingCascade  = 8
	maxLandingTries = 5
)

// graphDoc 是画布图 JSON 的服务端视图:顶层键原样保留(只改 nodes),节点
// 与连线各自保持原始字节 —— 服务端对图「只追加、不改写」(ADR 0009 决策
// 5),既有节点与连线一个字节都不重新编码。
type graphDoc struct {
	top   map[string]json.RawMessage
	nodes []json.RawMessage
	edges []json.RawMessage
}

func parseGraph(raw []byte) (*graphDoc, error) {
	doc := &graphDoc{top: map[string]json.RawMessage{}}
	if len(raw) == 0 {
		return doc, nil
	}
	if err := json.Unmarshal(raw, &doc.top); err != nil {
		return nil, fmt.Errorf("agentapi: graph is not a JSON object: %w", err)
	}
	if n, ok := doc.top["nodes"]; ok && len(n) > 0 && string(n) != "null" {
		if err := json.Unmarshal(n, &doc.nodes); err != nil {
			return nil, fmt.Errorf("agentapi: graph.nodes is not an array: %w", err)
		}
	}
	return doc, nil
}

func (d *graphDoc) marshal() ([]byte, error) {
	nodes, err := json.Marshal(d.nodes)
	if err != nil {
		return nil, err
	}
	// 空图也要落 [] 而不是 null:前端 setNodes([]) 与 setNodes(null) 不是
	// 一回事,缺省建图的 {nodes: [], edges: []} 形状照旧。
	if d.nodes == nil {
		nodes = []byte("[]")
	}
	d.top["nodes"] = nodes
	if _, ok := d.top["edges"]; !ok && d.edges != nil {
		edges, err := json.Marshal(d.edges)
		if err != nil {
			return nil, err
		}
		d.top["edges"] = edges
	}
	return json.Marshal(d.top)
}

type graphNodeMeta struct {
	ID       string `json:"id"`
	Position *struct {
		X float64 `json:"x"`
		Y float64 `json:"y"`
	} `json:"position"`
}

// metas 只读出定位与查重需要的 id / position;单条不是对象时跳过(前端
// 不会写出这种图,但也不该让一次追加把整张图判死)。
func (d *graphDoc) metas() []graphNodeMeta {
	metas := make([]graphNodeMeta, 0, len(d.nodes))
	for _, raw := range d.nodes {
		var m graphNodeMeta
		if json.Unmarshal(raw, &m) != nil {
			continue
		}
		metas = append(metas, m)
	}
	return metas
}

// hasNode 报告图里是否有这个节点 id。
func (d *graphDoc) hasNode(id string) bool {
	for _, m := range d.metas() {
		if m.ID == id {
			return true
		}
	}
	return false
}

// defaultPosition 落在图最右一列再往右一档,并按节点数向下级联;空图落
// 原点。
func (d *graphDoc) defaultPosition() Position {
	metas := d.metas()
	pos := Position{Y: float64(len(metas)%landingCascade) * landingStepY}
	rightmost, seen := 0.0, false
	for _, m := range metas {
		if m.Position == nil {
			continue
		}
		if !seen || m.Position.X > rightmost {
			rightmost, seen = m.Position.X, true
		}
	}
	if seen {
		pos.X = rightmost + landingGapX
	}
	return pos
}

// newLandingNodeID 铸一个节点 id:形状照前端 `{type}-{毫秒}-{序号}`,序号
// 位换成随机十六进制(服务端没有前端那个模块级计数器)。Agent 面先铸 id
// 再落任务行、后追加节点 —— 任务与节点共用同一个 id,所以这里不查重
// (查重在追加时做:撞上即失败,调用方撤销任务)。
func newLandingNodeID(nodeType string, now time.Time) string {
	buf := make([]byte, 4)
	if _, err := rand.Read(buf); err != nil {
		return fmt.Sprintf("%s-%d-agent", nodeType, now.UnixNano())
	}
	return fmt.Sprintf("%s-%d-%s", nodeType, now.UnixMilli(), hex.EncodeToString(buf))
}

// mutateGraph 读图 → 改图 → 整文档乐观锁保存;撞 canvas.ErrVersionConflict
// 说明有别的写者(开着的编辑器在自动保存)抢在前面,重读重改,至多
// maxLandingTries 次。改图函数必须只做「追加/摘除自己那一个节点」这类
// 可重放的改动 —— 重试时它是在别人的新版本上重做一遍。
func mutateGraph(ctx context.Context, canvases canvas.Store, canvasID int64,
	mutate func(*graphDoc) error,
) error {
	for try := 0; try < maxLandingTries; try++ {
		cv, err := canvases.Get(ctx, canvasID)
		if errors.Is(err, canvas.ErrNotFound) {
			return apierr.NotFoundErr("画布不存在")
		}
		if err != nil {
			log.Printf("agentapi: load canvas %d for landing: %v", canvasID, err)
			return apierr.InternalErr("服务内部错误,请稍后再试")
		}
		doc, err := parseGraph(cv.Graph)
		if err != nil {
			log.Printf("agentapi: %v", err)
			return apierr.InternalErr("服务内部错误,请稍后再试")
		}
		if err := mutate(doc); err != nil {
			return err
		}
		graph, err := doc.marshal()
		if err != nil {
			log.Printf("agentapi: encode canvas %d graph: %v", canvasID, err)
			return apierr.InternalErr("服务内部错误,请稍后再试")
		}
		_, err = canvases.SaveGraph(ctx, canvasID, graph, cv.Version)
		switch {
		case errors.Is(err, canvas.ErrVersionConflict):
			continue
		case errors.Is(err, canvas.ErrNotFound):
			return apierr.NotFoundErr("画布不存在")
		case err != nil:
			log.Printf("agentapi: save canvas %d graph for landing: %v", canvasID, err)
			return apierr.InternalErr("服务内部错误,请稍后再试")
		}
		return nil
	}
	return apierr.ConflictErr("version_conflict", "画布正被频繁修改,落画布失败,请重试")
}

// AppendNode 把一个节点追加进画布图 —— 服务端对图 JSON 的唯一写入点:只
// 追加,不读改既有节点与连线。nodeType / data 的形状由调用方按前端约定
// 给(见 Service 的节点落位);pos 为 nil 时落缺省位置;节点 id 由这里铸。
func AppendNode(ctx context.Context, canvases canvas.Store, canvasID int64,
	nodeType string, data map[string]any, pos *Position,
) (string, error) {
	id := newLandingNodeID(nodeType, time.Now())
	if err := AppendNodeWithID(ctx, canvases, canvasID, id, nodeType, data, pos); err != nil {
		return "", err
	}
	return id, nil
}

// AppendNodeWithID 是带定 id 的追加:调用方已经把这个 id 落在别处(任务行
// 的 node_id)时用它,保证任务与节点指向同一个 id。id 已在图里即拒绝,
// 不覆盖别人的节点。
func AppendNodeWithID(ctx context.Context, canvases canvas.Store, canvasID int64,
	nodeID, nodeType string, data map[string]any, pos *Position,
) error {
	if nodeID == "" {
		return apierr.BadRequest("节点 id 不能为空")
	}
	if data == nil {
		data = map[string]any{}
	}
	return mutateGraph(ctx, canvases, canvasID, func(doc *graphDoc) error {
		if doc.hasNode(nodeID) {
			return apierr.ConflictErr("node_id_conflict", "节点 id 已存在,请重试")
		}
		where := Position{}
		if pos != nil {
			where = *pos
		} else {
			where = doc.defaultPosition()
		}
		node := map[string]any{"id": nodeID, "type": nodeType, "position": where, "data": data}
		raw, err := json.Marshal(node)
		if err != nil {
			return apierr.InternalErr("服务内部错误,请稍后再试")
		}
		doc.nodes = append(doc.nodes, raw)
		return nil
	})
}

// RemoveNode 把一个节点从画布图里摘掉 —— 只用于补偿(节点追加成功而随后
// 的任务落行失败时撤回),不对外当删除接口:它只认 AppendNode 刚放进来的
// 那个 id,不动别的节点与连线。
func RemoveNode(ctx context.Context, canvases canvas.Store, canvasID int64, nodeID string) error {
	return mutateGraph(ctx, canvases, canvasID, func(doc *graphDoc) error {
		kept := doc.nodes[:0]
		for _, raw := range doc.nodes {
			var m graphNodeMeta
			if json.Unmarshal(raw, &m) == nil && m.ID == nodeID {
				continue
			}
			kept = append(kept, raw)
		}
		doc.nodes = kept
		return nil
	})
}

// NodeExists 报告画布图里是否有这个节点(绑定已有节点前的校验)。
func NodeExists(ctx context.Context, canvases canvas.Store, canvasID int64, nodeID string) (bool, error) {
	cv, err := canvases.Get(ctx, canvasID)
	if errors.Is(err, canvas.ErrNotFound) {
		return false, apierr.NotFoundErr("画布不存在")
	}
	if err != nil {
		log.Printf("agentapi: load canvas %d: %v", canvasID, err)
		return false, apierr.InternalErr("服务内部错误,请稍后再试")
	}
	doc, err := parseGraph(cv.Graph)
	if err != nil {
		log.Printf("agentapi: %v", err)
		return false, apierr.InternalErr("服务内部错误,请稍后再试")
	}
	return doc.hasNode(nodeID), nil
}

// canvasExists 是落画布前的存在性裁决(落任务行之前做:不为一张不存在的
// 画布落行再撤)。
func canvasExists(ctx context.Context, canvases canvas.Store, canvasID int64) error {
	if _, err := canvases.Get(ctx, canvasID); err != nil {
		if errors.Is(err, canvas.ErrNotFound) {
			return notFoundCanvas()
		}
		log.Printf("agentapi: load canvas %d: %v", canvasID, err)
		return apierr.InternalErr("服务内部错误,请稍后再试")
	}
	return nil
}
