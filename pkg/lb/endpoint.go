// Package lb 实现负载均衡算法与后端实例的实时统计。
package lb

import (
	"math"
	"sync"
	"sync/atomic"
	"time"

	"github.com/zlxzlx2025-netizen/omniroute/pkg/config"
)

// Endpoint 是网关视角的一个后端实例，带实时统计和被动熔断状态。
type Endpoint struct {
	config.Instance

	inflight atomic.Int64
	total    atomic.Int64
	failures atomic.Int64

	mu           sync.Mutex
	ewmaMs       float64   // Peak EWMA 延迟（毫秒）
	lastSample   time.Time // 上次更新时间
	consecFail   int
	ejectedUntil time.Time
	ejections    int
}

// NewEndpoint 创建实例。初始 EWMA 给一个保守值，避免新实例被瞬间压垮。
func NewEndpoint(inst config.Instance) *Endpoint {
	return &Endpoint{Instance: inst, ewmaMs: 30}
}

// 被动熔断参数。
const (
	ejectAfterConsecutive = 3
	baseEjection          = 10 * time.Second
	maxEjection           = 60 * time.Second
	ewmaDecay             = 2 * time.Second // EWMA 时间常数
)

// Begin 在请求发出前调用。
func (e *Endpoint) Begin() { e.inflight.Add(1); e.total.Add(1) }

// End 在请求结束后调用，更新延迟和熔断状态。返回值表示本次是否触发了熔断摘除。
func (e *Endpoint) End(latency time.Duration, ok bool) (ejected bool) {
	e.inflight.Add(-1)
	ms := float64(latency) / float64(time.Millisecond)
	now := time.Now()

	e.mu.Lock()
	defer e.mu.Unlock()
	// Peak EWMA：变慢立即反映，变快按时间衰减恢复。
	if ms > e.ewmaMs || e.lastSample.IsZero() {
		e.ewmaMs = ms
	} else {
		dt := now.Sub(e.lastSample)
		w := math.Exp(-float64(dt) / float64(ewmaDecay))
		e.ewmaMs = e.ewmaMs*w + ms*(1-w)
	}
	e.lastSample = now

	if ok {
		e.consecFail = 0
		return false
	}
	e.failures.Add(1)
	e.consecFail++
	if e.consecFail >= ejectAfterConsecutive && now.After(e.ejectedUntil) {
		e.ejections++
		d := baseEjection * time.Duration(1<<min(e.ejections-1, 3))
		if d > maxEjection {
			d = maxEjection
		}
		e.ejectedUntil = now.Add(d)
		e.consecFail = 0
		return true
	}
	return false
}

// Ejected 返回实例当前是否被熔断摘除。
func (e *Endpoint) Ejected(now time.Time) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return now.Before(e.ejectedUntil)
}

// Inflight 返回在途请求数。
func (e *Endpoint) Inflight() int64 { return e.inflight.Load() }

// EWMA 返回当前延迟估计（毫秒）。
func (e *Endpoint) EWMA() float64 {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.ewmaMs
}

// Score 是 P2C 的打分：延迟 × (在途 + 1)，越低越好。
func (e *Endpoint) Score() float64 {
	return e.EWMA() * float64(e.Inflight()+1)
}

// Stats 是实例统计的快照。
type Stats struct {
	ID           string  `json:"id"`
	Pool         string  `json:"pool"`
	Zone         string  `json:"zone"`
	Version      string  `json:"version"`
	Inflight     int64   `json:"inflight"`
	EWMAMs       float64 `json:"ewma_ms"`
	Total        int64   `json:"total"`
	Failures     int64   `json:"failures"`
	Ejected      bool    `json:"ejected"`
	EjectedUntil int64   `json:"ejected_until,omitempty"`
}

// Snapshot 返回统计快照。
func (e *Endpoint) Snapshot() Stats {
	e.mu.Lock()
	ewma, until := e.ewmaMs, e.ejectedUntil
	e.mu.Unlock()
	s := Stats{
		ID: e.ID, Pool: e.Pool, Zone: e.Zone, Version: e.Version,
		Inflight: e.inflight.Load(), EWMAMs: math.Round(ewma*10) / 10,
		Total: e.total.Load(), Failures: e.failures.Load(),
	}
	if time.Now().Before(until) {
		s.Ejected = true
		s.EjectedUntil = until.UnixMilli()
	}
	return s
}

// CarryStatsFrom 在拓扑更新时继承旧实例的统计，避免统计归零。
func (e *Endpoint) CarryStatsFrom(old *Endpoint) {
	old.mu.Lock()
	e.ewmaMs, e.lastSample = old.ewmaMs, old.lastSample
	e.consecFail, e.ejectedUntil, e.ejections = old.consecFail, old.ejectedUntil, old.ejections
	old.mu.Unlock()
	e.inflight.Store(old.inflight.Load())
	e.total.Store(old.total.Load())
	e.failures.Store(old.failures.Load())
}
