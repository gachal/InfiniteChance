package canvastask

import (
	"sync"
	"testing"
	"time"
)

func TestPayersBindResolveRelease(t *testing.T) {
	p := NewPayers()
	if _, ok := p.Resolve("ct_none"); ok {
		t.Fatal("未登记的任务不应命中")
	}
	p.Bind("ct_a", "sk-caller-a")
	key, ok := p.Resolve("ct_a")
	if !ok || key != "sk-caller-a" {
		t.Fatalf("Resolve = %q %v, want sk-caller-a", key, ok)
	}
	// 原地重试:调用方重新出示 key,再登记一次即覆盖。
	p.Bind("ct_a", "sk-caller-a2")
	if key, _ := p.Resolve("ct_a"); key != "sk-caller-a2" {
		t.Fatalf("重复 Bind 应覆盖, got %q", key)
	}
	p.Release("ct_a")
	if _, ok := p.Resolve("ct_a"); ok {
		t.Fatal("Release 后不应命中")
	}
	p.Release("ct_a") // 重复释放无事发生
	if p.Len() != 0 {
		t.Fatalf("Len = %d, want 0", p.Len())
	}
}

// ReleaseIf 只放它那一代:原地重试会重新登记(新一代),哪怕 key 相同,
// 旧代的释放也不能把新登记删掉。
func TestPayersReleaseIfOnlyDropsItsOwnGeneration(t *testing.T) {
	p := NewPayers()
	p.Bind("ct_a", "sk-same")
	first, ok := p.Lookup("ct_a")
	if !ok || first.Key != "sk-same" || first.Gen == 0 {
		t.Fatalf("Lookup = %+v %v, want a bound generation", first, ok)
	}
	p.Bind("ct_a", "sk-same")
	second, _ := p.Lookup("ct_a")
	if second.Gen == first.Gen {
		t.Fatalf("重新登记应换一代:gen 仍是 %d", second.Gen)
	}

	p.ReleaseIf("ct_a", first.Gen)
	if key, ok := p.Resolve("ct_a"); !ok || key != "sk-same" {
		t.Fatalf("旧代的释放删掉了新登记:ok=%v key=%q", ok, key)
	}
	p.ReleaseIf("ct_a", second.Gen)
	if p.Len() != 0 {
		t.Fatalf("自己那一代应被释放, Len = %d", p.Len())
	}
	p.ReleaseIf("ct_none", 42) // 未登记 / 已过期:无事发生
	var nilPayers *Payers
	nilPayers.ReleaseIf("ct_a", 1)
	nilPayers.Lookup("ct_a")
}

func TestPayersExpiredBindingReadsAsMissing(t *testing.T) {
	p := NewPayers()
	now := time.Date(2026, 12, 19, 9, 0, 0, 0, time.UTC)
	p.now = func() time.Time { return now }
	p.ttl = payerTTL
	p.Bind("ct_old", "sk-old")
	now = now.Add(payerTTL + time.Second)
	if key, ok := p.Resolve("ct_old"); ok {
		t.Fatalf("过期登记不应命中, got %q", key)
	}
	if p.Len() != 0 {
		t.Fatalf("过期登记应被顺手清掉, Len = %d", p.Len())
	}
}

func TestPayersNilAndZeroValuesAreUsable(t *testing.T) {
	var nilPayers *Payers
	nilPayers.Bind("ct_x", "sk-x")
	if _, ok := nilPayers.Resolve("ct_x"); ok {
		t.Fatal("nil 登记表 Resolve 应恒未命中")
	}
	nilPayers.Release("ct_x")
	if nilPayers.Len() != 0 {
		t.Fatal("nil 登记表 Len 应为 0")
	}
	// 零值(未经 NewPayers):ttl 缺省回落生产 TTL,map 惰性建。
	var zero Payers
	zero.Bind("ct_y", "sk-y")
	if key, ok := zero.Resolve("ct_y"); !ok || key != "sk-y" {
		t.Fatalf("零值登记表应可用, got %q %v", key, ok)
	}
	// 空任务号 / 空 key 不登记:没有可用的凭据就不该占位。
	zero.Bind("", "sk-z")
	zero.Bind("ct_z", "")
	if zero.Len() != 1 {
		t.Fatalf("空 taskID / 空 key 不应登记, Len = %d", zero.Len())
	}
}

func TestPayersConcurrentAccess(t *testing.T) {
	p := NewPayers()
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			id := "ct_" + string(rune('a'+i%26))
			p.Bind(id, "sk-x")
			p.Resolve(id)
			p.Release(id)
		}(i)
	}
	wg.Wait()
}
