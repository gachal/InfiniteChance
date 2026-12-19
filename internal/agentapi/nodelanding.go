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
	X float64 `json:"x"`
	Y float64 `json:"y"`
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
// 位换成随机十六进制(服务端没有前端那个模块级计数器),并与图内既有 id
// 查重(碰撞概率本就极低,查重只为确定性)。
func newLandingNodeID(d *graphDoc, nodeType string, now time.Time) string {
	for i := 0; i < 5; i++ {
		buf := make([]byte, 3)
		if _, err := rand.Read(buf); err != nil {
			break
		}
		id := fmt.Sprintf("%s-%d-%s", nodeType, now.UnixMilli(), hex.EncodeToString(buf))
		if !d.hasNode(id) {
			return id
		}
	}
	return fmt.Sprintf("%s-%d-agent", nodeType, now.UnixNano())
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
// 给(见 Service 的 landingData);pos 为 nil 时落缺省位置。
func AppendNode(ctx context.Context, canvases canvas.Store, canvasID int64,
	nodeType string, data map[string]any, pos *Position,
) (string, error) {
	if data == nil {
		data = map[string]any{}
	}
	var id string
	// 重试时 id 与缺省位置按重读后的图重算:mutate 在每个版本上各跑一遍。
	err := mutateGraph(ctx, canvases, canvasID, func(doc *graphDoc) error {
		id = newLandingNodeID(doc, nodeType, time.Now())
		where := Position{}
		if pos != nil {
			where = *pos
		} else {
			where = doc.defaultPosition()
		}
		node := map[string]any{"id": id, "type": nodeType, "position": where, "data": data}
		raw, err := json.Marshal(node)
		if err != nil {
			return apierr.InternalErr("服务内部错误,请稍后再试")
		}
		doc.nodes = append(doc.nodes, raw)
		return nil
	})
	return id, err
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
