package sim

import (
	"context"
	"math"
	"net"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/zlxzlx2025-netizen/omniroute/pkg/config"
)

// instance 是一个模拟应用实例，监听自己的真实端口。
type instance struct {
	cfg  config.Instance
	pool *PoolSpec

	mu   sync.Mutex
	srv  *http.Server
	down bool

	faultLatencyMs atomic.Int64
	faultErrBits   atomic.Uint64 // float64 位模式

	inflight atomic.Int64
	served   atomic.Int64
	errors   atomic.Int64
}

func (in *instance) faultErr() float64 { return math.Float64frombits(in.faultErrBits.Load()) }

func (in *instance) setFault(latencyMs int64, errRate float64) {
	in.faultLatencyMs.Store(latencyMs)
	in.faultErrBits.Store(math.Float64bits(errRate))
}

// start 开始监听端口。
func (in *instance) start(h http.Handler) error {
	in.mu.Lock()
	defer in.mu.Unlock()
	if in.srv != nil {
		return nil
	}
	ln, err := net.Listen("tcp", in.cfg.Addr)
	if err != nil {
		return err
	}
	srv := &http.Server{Handler: h}
	in.srv = srv
	in.down = false
	go func() { _ = srv.Serve(ln) }()
	return nil
}

// stop 关闭监听，模拟实例宕机：之后的连接会被拒绝。
func (in *instance) stop() {
	in.mu.Lock()
	defer in.mu.Unlock()
	if in.srv == nil {
		return
	}
	_ = in.srv.Close()
	in.srv = nil
	in.down = true
}

// drain 优雅下线：不再接受新连接，等在途请求处理完（最多 5 秒）。用于缩容。
func (in *instance) drain() {
	in.mu.Lock()
	srv := in.srv
	in.srv = nil
	in.down = true
	in.mu.Unlock()
	if srv == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(ctx)
}

func (in *instance) isDown() bool {
	in.mu.Lock()
	defer in.mu.Unlock()
	return in.down
}

// InstanceState 是实例的运行状态。
type InstanceState struct {
	config.Instance
	Up             bool    `json:"up"`
	Inflight       int64   `json:"inflight"`
	Served         int64   `json:"served"`
	Errors         int64   `json:"errors"`
	FaultLatencyMs int64   `json:"fault_latency_ms,omitempty"`
	FaultErrorRate float64 `json:"fault_error_rate,omitempty"`
}

func (in *instance) state() InstanceState {
	return InstanceState{
		Instance:       in.cfg,
		Up:             !in.isDown(),
		Inflight:       in.inflight.Load(),
		Served:         in.served.Load(),
		Errors:         in.errors.Load(),
		FaultLatencyMs: in.faultLatencyMs.Load(),
		FaultErrorRate: in.faultErr(),
	}
}

// dbNode 是模拟数据库节点。
type dbNode struct {
	spec DBSpec

	mu        sync.Mutex
	down      bool
	latencyMs int64
	errRate   float64

	calls  atomic.Int64
	errors atomic.Int64
}

// DBState 是数据库节点状态。
type DBState struct {
	Name           string  `json:"name"`
	Role           string  `json:"role"`
	Up             bool    `json:"up"`
	Calls          int64   `json:"calls"`
	Errors         int64   `json:"errors"`
	FaultLatencyMs int64   `json:"fault_latency_ms,omitempty"`
	FaultErrorRate float64 `json:"fault_error_rate,omitempty"`
}

func (d *dbNode) state() DBState {
	d.mu.Lock()
	defer d.mu.Unlock()
	return DBState{
		Name: d.spec.Name, Role: d.spec.Role, Up: !d.down,
		Calls: d.calls.Load(), Errors: d.errors.Load(),
		FaultLatencyMs: d.latencyMs, FaultErrorRate: d.errRate,
	}
}

func (d *dbNode) faults() (down bool, latency int64, errRate float64) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.down, d.latencyMs, d.errRate
}
