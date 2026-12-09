package gateway

import (
	"fmt"
	"sync"
	"time"

	"github.com/zlxzlx2025-netizen/omniroute/pkg/config"
	"github.com/zlxzlx2025-netizen/omniroute/pkg/expr"
	"github.com/zlxzlx2025-netizen/omniroute/pkg/lb"
)

// panicThreshold：一个池中健康实例比例低于该值时进入"恐慌模式"，暂时忽略熔断，
// 宁可把流量均摊到所有实例，也不让少数幸存实例被压垮。
const panicThreshold = 0.3

// table 是网关的实例表：按 ID、按池索引，并缓存标签子集。
type table struct {
	version int
	all     []*lb.Endpoint
	byID    map[string]*lb.Endpoint
	pools   map[string]*lb.Set

	mu        sync.Mutex
	selectors map[string]*lb.Set
	singles   map[string]*lb.Set

	panicMu sync.RWMutex
	panic   map[string]bool // 池 → 是否处于恐慌模式
}

// buildTable 根据拓扑构建实例表，沿用旧表中同一实例的统计数据。
func buildTable(t config.Topology, old *table) *table {
	nt := &table{
		version:   t.Version,
		byID:      make(map[string]*lb.Endpoint, len(t.Instances)),
		pools:     map[string]*lb.Set{},
		selectors: map[string]*lb.Set{},
		singles:   map[string]*lb.Set{},
		panic:     map[string]bool{},
	}
	for _, inst := range t.Instances {
		var ep *lb.Endpoint
		if old != nil {
			if prev, ok := old.byID[inst.ID]; ok && prev.Addr == inst.Addr {
				ep = prev
			}
		}
		if ep == nil {
			ep = lb.NewEndpoint(inst)
		}
		nt.all = append(nt.all, ep)
		nt.byID[inst.ID] = ep
		set := nt.pools[inst.Pool]
		if set == nil {
			set = &lb.Set{Key: fmt.Sprintf("pool:%s@%d", inst.Pool, t.Version)}
			nt.pools[inst.Pool] = set
		}
		set.Endpoints = append(set.Endpoints, ep)
	}
	return nt
}

// resolve 把目标选择器解析成候选集合。
func (t *table) resolve(target *config.Target, lookup func(ds, key, attr string) string) (*lb.Set, string, error) {
	if target == nil {
		return nil, "", fmt.Errorf("没有目标")
	}
	switch {
	case target.Instance != "":
		return t.single(target.Instance), "instance:" + target.Instance, nil
	case target.Dynamic != nil:
		id := lookup(target.Dynamic.Dataset, target.Dynamic.Key, target.Dynamic.Attr)
		if id == "" {
			return nil, "dynamic", fmt.Errorf("动态目标未找到映射")
		}
		return t.single(id), "instance:" + id, nil
	case target.Selector != "":
		return t.selector(target.Selector)
	case target.Pool != "":
		set, ok := t.pools[target.Pool]
		if !ok {
			return nil, target.Pool, fmt.Errorf("池 %s 不存在", target.Pool)
		}
		return set, target.Pool, nil
	}
	return nil, "", fmt.Errorf("目标为空")
}

func (t *table) single(id string) *lb.Set {
	t.mu.Lock()
	defer t.mu.Unlock()
	if s, ok := t.singles[id]; ok {
		return s
	}
	s := &lb.Set{Key: "instance:" + id}
	if ep, ok := t.byID[id]; ok {
		s.Endpoints = []*lb.Endpoint{ep}
	}
	t.singles[id] = s
	return s
}

func (t *table) selector(src string) (*lb.Set, string, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if s, ok := t.selectors[src]; ok {
		return s, "selector", nil
	}
	prog, err := expr.Compile(src)
	if err != nil {
		return nil, "selector", err
	}
	s := &lb.Set{Key: fmt.Sprintf("selector:%s@%d", src, t.version)}
	for _, ep := range t.all {
		if ok, _ := prog.EvalBool(ep.Labels()); ok {
			s.Endpoints = append(s.Endpoints, ep)
		}
	}
	t.selectors[src] = s
	return s, "selector", nil
}

// refreshPanic 每秒重新计算各池是否进入恐慌模式。
func (t *table) refreshPanic(now time.Time) (entered []string) {
	next := make(map[string]bool, len(t.pools))
	for name, set := range t.pools {
		healthy := 0
		for _, ep := range set.Endpoints {
			if !ep.Ejected(now) {
				healthy++
			}
		}
		next[name] = len(set.Endpoints) > 0 && float64(healthy)/float64(len(set.Endpoints)) < panicThreshold
	}
	t.panicMu.Lock()
	for name, p := range next {
		if p && !t.panic[name] {
			entered = append(entered, name)
		}
	}
	t.panic = next
	t.panicMu.Unlock()
	return entered
}

func (t *table) inPanic(pool string) bool {
	t.panicMu.RLock()
	defer t.panicMu.RUnlock()
	return t.panic[pool]
}
