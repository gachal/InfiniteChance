package canvastask

import (
	"sync"
	"sync/atomic"
	"time"
)

// payerTTL 是一条调用方 key 登记的最长寿命:任务自身的时限上限是 15 分钟
// (视频/音乐),1 小时留足余量。它只是兜底 —— 正常路径由 worker 在任务
// 终态时释放;没人来释放的登记(进程内协程异常退出之类)到点自清,
// 明文 key 不会无限期留在内存里。
const payerTTL = time.Hour

// Payers 是 Agent 面调用方 key 的进程内登记表(98 号票):Agent 面落任务
// 行时把调用方的明文 key 按 taskID 登记在这里,worker 认领到该任务时经
// Worker.gatewayFor 取出一把带这把 key 的网关 client —— 上游调用的预扣/
// 结算/退款于是全记在调用方额度上(网关的异步任务读取按 key 校验归属,
// 所以必须整段生命周期都用同一把 key,不能事后换服务级 key 续轮询)。
//
// 明文只活在内存:不落盘(API key 只存哈希,AGENTS.md 硬性约束 1)、不进
// 日志。服务重启后登记表为空,对应的在途任务由 worker 按「调用方 key
// 不可用」失败收尾。零值与 nil 指针都可用:没有登记表时 Resolve 恒未命中,
// 等价于「没有任何调用方付费的任务」。
type Payers struct {
	mu   sync.Mutex
	keys map[string]payerEntry
	ttl  time.Duration
	now  func() time.Time
}

type payerEntry struct {
	key     string
	boundAt time.Time
	gen     uint64
}

// payerGen 是登记「代」号的来源:进程内单调递增,每次 Bind 取一个新值 ——
// 同一任务的前后两代登记哪怕 key 相同(原地重试多半还是同一把 key)也
// 分得开。
var payerGen atomic.Uint64

// Binding 是任务当前那一代登记:调用方明文 key 与它的代号。
type Binding struct {
	Key string
	Gen uint64
}

// NewPayers wires a registry with the production TTL.
func NewPayers() *Payers {
	return &Payers{keys: map[string]payerEntry{}, ttl: payerTTL, now: time.Now}
}

// Bind registers the caller's key for one task, replacing any earlier
// binding(原地重试会带着调用方新出示的 key 再登记一次,新登记是新的一代)。
func (p *Payers) Bind(taskID, key string) {
	if p == nil || taskID == "" || key == "" {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.keys == nil {
		p.keys = map[string]payerEntry{}
	}
	p.keys[taskID] = payerEntry{key: key, boundAt: p.clock(), gen: payerGen.Add(1)}
}

// Resolve returns the key bound for the task. An expired binding reads as
// missing and is dropped on the spot.
func (p *Payers) Resolve(taskID string) (string, bool) {
	b, ok := p.Lookup(taskID)
	return b.Key, ok
}

// Lookup 取任务当前那一代登记;过期的登记读作未命中并顺手清掉。
func (p *Payers) Lookup(taskID string) (Binding, bool) {
	if p == nil {
		return Binding{}, false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	e, ok := p.keys[taskID]
	if !ok {
		return Binding{}, false
	}
	ttl := p.ttl
	if ttl <= 0 {
		ttl = payerTTL
	}
	if p.clock().Sub(e.boundAt) > ttl {
		delete(p.keys, taskID)
		return Binding{}, false
	}
	return Binding{Key: e.key, Gen: e.gen}, true
}

// Release drops the binding — for callers that know no newer binding can
// exist(任务行还没到可重试的终态,或调用方自己刚登记的那一代)。
func (p *Payers) Release(taskID string) {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.keys, taskID)
}

// ReleaseIf 只在登记仍是 gen 那一代时才删。worker 在任务终态之后释放自己
// 用过的那一代必须走这里:行先于释放变成 failed,agent 可能已经原地重试并
// 重新登记(新一代),按 taskID 裸删会把新登记一并删掉,重试的任务随即以
// 「调用方 key 不可用」再失败一轮。
func (p *Payers) ReleaseIf(taskID string, gen uint64) {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if e, ok := p.keys[taskID]; ok && e.gen == gen {
		delete(p.keys, taskID)
	}
}

// clock answers the registry's time source; a zero-value Payers has none
// wired, so fall back to the wall clock instead of panicking.
func (p *Payers) clock() time.Time {
	if p.now == nil {
		return time.Now()
	}
	return p.now()
}

// Len reports the number of live bindings (diagnostics and tests).
func (p *Payers) Len() int {
	if p == nil {
		return 0
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.keys)
}
