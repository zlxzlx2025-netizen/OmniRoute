package sim

import (
	"context"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/zlxzlx2025-netizen/omniroute/internal/httpx"
	"github.com/zlxzlx2025-netizen/omniroute/pkg/config"
	"github.com/zlxzlx2025-netizen/omniroute/pkg/expr"
	"github.com/zlxzlx2025-netizen/omniroute/pkg/trace"
)

// Options 是模拟集群的启动参数。
type Options struct {
	TopologyFile string // configs/topology.json
	AdminAddr    string // 管理接口，默认 :9200
	ObserverURL  string // 观测汇聚地址
}

// Simulator 是模拟集群。
type Simulator struct {
	spec      TopologySpec
	pools     map[string]*PoolSpec
	mu        sync.RWMutex
	instances []*instance
	byID      map[string]*instance
	version   atomic.Int64

	db       []*dbNode
	replicaN atomic.Uint64

	nextPort int            // 扩容时分配的下一个端口
	poolSeq  map[string]int // 每个池下一个实例序号

	rep *trace.Reporter
}

// New 创建模拟集群。
func New(opts Options) (*Simulator, error) {
	s := &Simulator{pools: map[string]*PoolSpec{}, byID: map[string]*instance{}}
	if err := config.ReadJSON(opts.TopologyFile, &s.spec); err != nil {
		return nil, err
	}
	for i := range s.spec.Pools {
		p := &s.spec.Pools[i]
		if p.Capacity <= 0 {
			p.Capacity = 40
		}
		s.pools[p.Name] = p
	}
	for _, d := range s.spec.DB {
		s.db = append(s.db, &dbNode{spec: d})
	}
	s.rep = trace.NewReporter(opts.ObserverURL)
	return s, nil
}

// Run 启动所有实例和管理接口，阻塞直到 ctx 结束。
func Run(ctx context.Context, opts Options) error {
	s, err := New(opts)
	if err != nil {
		return err
	}
	if err := s.startAll(); err != nil {
		return err
	}
	if opts.AdminAddr == "" {
		opts.AdminAddr = ":9200"
	}
	go func() {
		<-ctx.Done()
		s.stopAll()
	}()
	return httpx.Serve("sim", opts.AdminAddr, httpx.CORS(s.adminMux()))
}

func (s *Simulator) startAll() error {
	insts := s.spec.Generate()
	start := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, c := range insts {
		in := &instance{cfg: c, pool: s.pools[c.Pool]}
		if err := in.start(s.handler(in)); err != nil {
			return fmt.Errorf("实例 %s 监听 %s 失败：%w（可能需要提高文件句柄上限）", c.ID, c.Addr, err)
		}
		s.instances = append(s.instances, in)
		s.byID[c.ID] = in
	}
	s.version.Store(1)
	s.nextPort = s.spec.BasePort + len(insts)
	s.poolSeq = map[string]int{}
	for _, p := range s.spec.Pools {
		s.poolSeq[p.Name] = p.Count
	}
	slog.Info("模拟集群已启动", "instances", len(insts), "db_nodes", len(s.db), "elapsed", time.Since(start).Round(time.Millisecond))
	return nil
}

func (s *Simulator) stopAll() {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, in := range s.instances {
		in.stop()
	}
}

// Topology 返回当前实例拓扑（注册中心视图）。
func (s *Simulator) Topology() config.Topology {
	s.mu.RLock()
	defer s.mu.RUnlock()
	t := config.Topology{Version: int(s.version.Load()), Instances: make([]config.Instance, 0, len(s.instances))}
	for _, in := range s.instances {
		t.Instances = append(t.Instances, in.cfg)
	}
	return t
}

// handler 返回某个实例的业务处理函数。
func (s *Simulator) handler(in *instance) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		in.inflight.Add(1)
		defer in.inflight.Add(-1)
		in.served.Add(1)

		tc, hasTrace := trace.ParseTraceparent(r.Header.Get("traceparent"))
		if !hasTrace {
			tc = trace.Context{TraceID: trace.NewTraceID()}
		}
		appSpan := trace.NewSpanID()
		hero := r.Header.Get("X-OmniRoute-Hero") != ""
		stress := isTrue(r.Header.Get("X-Stress"))
		write := r.Method == http.MethodPost || r.Method == http.MethodPut
		lane := r.Header.Get("X-Lane")

		// 处理耗时：基础耗时 × 饱和系数 + 注入延迟 + 蜜罐拖慢
		p := in.pool
		base := between(p.LatencyMs)
		if inf := in.inflight.Load(); inf > int64(p.Capacity) {
			base *= 1 + float64(inf-int64(p.Capacity))/float64(p.Capacity)
		}
		base += float64(in.faultLatencyMs.Load())
		if p.TarpitMs[1] > 0 {
			base += between(p.TarpitMs)
		}

		// 访问数据库
		node := s.pickDB(write, stress)
		dbStart := time.Now()
		dbLatency, dbErr := s.callDB(node)

		total := time.Duration((base + dbLatency) * float64(time.Millisecond))
		select {
		case <-time.After(total):
		case <-r.Context().Done():
			in.errors.Add(1)
			return
		}

		status := http.StatusOK
		errMsg := ""
		switch {
		case rand.Float64() < in.faultErr():
			status, errMsg = http.StatusServiceUnavailable, "实例内部错误"
		case dbErr != "":
			status, errMsg = http.StatusInternalServerError, dbErr
		}
		if status != http.StatusOK {
			in.errors.Add(1)
		}

		dbName := ""
		if node != nil {
			dbName = node.spec.Name
		}
		h := w.Header()
		h.Set("X-OmniRoute-Instance", in.cfg.ID)
		h.Set("X-OmniRoute-Pool", in.cfg.Pool)
		h.Set("X-OmniRoute-Version", in.cfg.Version)
		h.Set("X-OmniRoute-DB", dbName)
		if errMsg != "" {
			httpx.JSON(w, status, map[string]any{"error": errMsg, "instance": in.cfg.ID})
		} else {
			httpx.JSON(w, status, businessResponse(r, in, dbName))
		}

		// 上报应用层与数据库层追踪段
		appStatus := statusText(status)
		s.rep.Span(trace.Span{
			TraceID: tc.TraceID, SpanID: appSpan, ParentID: tc.SpanID, Sampled: tc.Sampled, Hero: hero,
			Layer: trace.LayerApp, Component: "omniroute-sim", Instance: in.cfg.ID, Pool: in.cfg.Pool,
			StartMs: start.UnixMilli(), DurationMs: ms(time.Since(start)), Status: appStatus, Code: status,
			Attrs: map[string]string{"zone": in.cfg.Zone, "version": in.cfg.Version, "lane": lane, "db": dbName, "path": r.URL.Path},
		})
		if node != nil {
			dbStatus := "ok"
			if dbErr != "" {
				dbStatus = "error"
			}
			op := "read"
			if write {
				op = "write"
			}
			s.rep.Span(trace.Span{
				TraceID: tc.TraceID, SpanID: trace.NewSpanID(), ParentID: appSpan, Sampled: tc.Sampled, Hero: hero,
				Layer: trace.LayerDB, Component: "omniroute-sim", Instance: node.spec.Name, Pool: node.spec.Role,
				StartMs: dbStart.UnixMilli(), DurationMs: dbLatency, Status: dbStatus,
				Attrs: map[string]string{"op": op, "role": node.spec.Role},
			})
		}
	})
}

// pickDB 选择数据库节点：压测流量进影子库，写请求进主库，读请求轮询健康的从库。
func (s *Simulator) pickDB(write, stress bool) *dbNode {
	var primary, shadow *dbNode
	var replicas []*dbNode
	for _, d := range s.db {
		switch d.spec.Role {
		case "primary":
			primary = d
		case "shadow":
			shadow = d
		case "replica":
			if down, _, _ := d.faults(); !down {
				replicas = append(replicas, d)
			}
		}
	}
	switch {
	case stress && shadow != nil:
		return shadow
	case write || len(replicas) == 0:
		return primary
	}
	return replicas[int(s.replicaN.Add(1))%len(replicas)]
}

func (s *Simulator) callDB(d *dbNode) (latencyMs float64, errMsg string) {
	if d == nil {
		return 0, ""
	}
	d.calls.Add(1)
	down, extra, errRate := d.faults()
	if down {
		d.errors.Add(1)
		return 1, "数据库 " + d.spec.Name + " 不可用"
	}
	l := between(d.spec.LatencyMs) + float64(extra)
	if rand.Float64() < errRate {
		d.errors.Add(1)
		return l, "数据库 " + d.spec.Name + " 访问出错"
	}
	return l, ""
}

// ---------- 管理接口 ----------

// FaultRequest 是故障注入请求。
type FaultRequest struct {
	Target    string   `json:"target"`   // instances（默认）/ db
	Selector  string   `json:"selector"` // 标签表达式，如 pool == 'default' && zone == 'az1'
	IDs       []string `json:"ids"`
	Percent   float64  `json:"percent"` // 只作用于选中实例中的一部分（0–100，缺省 100）
	LatencyMs int64    `json:"latency_ms"`
	ErrorRate float64  `json:"error_rate"`
	Down      bool     `json:"down"`
	Reason    string   `json:"reason"`
}

func (s *Simulator) adminMux() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		httpx.JSON(w, 200, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("GET /api/instances", func(w http.ResponseWriter, r *http.Request) {
		httpx.JSON(w, 200, s.Topology())
	})
	mux.HandleFunc("GET /api/pools", func(w http.ResponseWriter, r *http.Request) {
		httpx.JSON(w, 200, s.spec.Pools)
	})
	mux.HandleFunc("GET /api/state", func(w http.ResponseWriter, r *http.Request) {
		s.mu.RLock()
		insts := make([]InstanceState, 0, len(s.instances))
		for _, in := range s.instances {
			insts = append(insts, in.state())
		}
		s.mu.RUnlock()
		dbs := make([]DBState, 0, len(s.db))
		for _, d := range s.db {
			dbs = append(dbs, d.state())
		}
		httpx.JSON(w, 200, map[string]any{"version": s.version.Load(), "instances": insts, "db": dbs})
	})
	mux.HandleFunc("POST /api/faults", func(w http.ResponseWriter, r *http.Request) {
		var req FaultRequest
		if err := httpx.Decode(r, &req); err != nil {
			httpx.Error(w, 400, "%v", err)
			return
		}
		ids, err := s.applyFault(req)
		if err != nil {
			httpx.Error(w, 400, "%v", err)
			return
		}
		httpx.JSON(w, 200, map[string]any{"affected": len(ids), "ids": sample(ids, 20)})
	})
	mux.HandleFunc("POST /api/scale", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Pool  string `json:"pool"`
			Count *int   `json:"count"` // 目标实例数
			Delta int    `json:"delta"` // 或增减数量
		}
		if err := httpx.Decode(r, &req); err != nil {
			httpx.Error(w, 400, "%v", err)
			return
		}
		res, err := s.scale(req.Pool, req.Count, req.Delta)
		if err != nil {
			httpx.Error(w, 400, "%v", err)
			return
		}
		httpx.JSON(w, 200, res)
	})
	mux.HandleFunc("POST /api/faults/reset", func(w http.ResponseWriter, r *http.Request) {
		n := s.resetFaults()
		s.rep.Event(trace.Event{Type: "fault_reset", Level: "success", Title: "故障已全部恢复", Source: "sim", Data: map[string]any{"affected": n}})
		httpx.JSON(w, 200, map[string]any{"affected": n})
	})
	return mux
}

func (s *Simulator) applyFault(req FaultRequest) ([]string, error) {
	if req.Percent <= 0 || req.Percent > 100 {
		req.Percent = 100
	}
	var affected []string
	if req.Target == "db" {
		for _, d := range s.db {
			if !matchDB(d, req) {
				continue
			}
			d.mu.Lock()
			d.down, d.latencyMs, d.errRate = req.Down, req.LatencyMs, req.ErrorRate
			d.mu.Unlock()
			affected = append(affected, d.spec.Name)
		}
	} else {
		var prog *expr.Program
		if req.Selector != "" {
			p, err := expr.Compile(req.Selector)
			if err != nil {
				return nil, fmt.Errorf("选择器有误：%v", err)
			}
			prog = p
		}
		idset := map[string]bool{}
		for _, id := range req.IDs {
			idset[id] = true
		}
		s.mu.RLock()
		var selected []*instance
		for _, in := range s.instances {
			ok := len(idset) == 0 && prog == nil
			if idset[in.cfg.ID] {
				ok = true
			}
			if prog != nil {
				m, err := prog.EvalBool(in.cfg.Labels())
				if err != nil {
					s.mu.RUnlock()
					return nil, fmt.Errorf("选择器求值出错：%v", err)
				}
				ok = ok || m
			}
			if ok {
				selected = append(selected, in)
			}
		}
		s.mu.RUnlock()
		// 按比例挑选：确定性地取前 N 个（按实例顺序打散）
		n := int(float64(len(selected))*req.Percent/100 + 0.5)
		if req.Percent < 100 {
			rand.Shuffle(len(selected), func(i, j int) { selected[i], selected[j] = selected[j], selected[i] })
		}
		for _, in := range selected[:n] {
			in.setFault(req.LatencyMs, req.ErrorRate)
			if req.Down {
				in.stop()
			} else if in.isDown() {
				_ = in.start(s.handler(in))
			}
			affected = append(affected, in.cfg.ID)
		}
	}
	title := describeFault(req, len(affected))
	s.rep.Event(trace.Event{Type: "fault_injected", Level: "warn", Title: title, Source: "sim",
		Data: map[string]any{"target": req.Target, "selector": req.Selector, "affected": len(affected), "sample": sample(affected, 10)}})
	return affected, nil
}

func matchDB(d *dbNode, req FaultRequest) bool {
	if len(req.IDs) > 0 {
		for _, id := range req.IDs {
			if id == d.spec.Name {
				return true
			}
		}
		return false
	}
	if req.Selector == "" {
		return true
	}
	p, err := expr.Compile(req.Selector)
	if err != nil {
		return false
	}
	ok, _ := p.EvalBool(map[string]any{"name": d.spec.Name, "role": d.spec.Role})
	return ok
}

func (s *Simulator) resetFaults() int {
	n := 0
	s.mu.RLock()
	for _, in := range s.instances {
		if in.faultLatencyMs.Load() != 0 || in.faultErr() != 0 || in.isDown() {
			n++
		}
		in.setFault(0, 0)
		if in.isDown() {
			_ = in.start(s.handler(in))
		}
	}
	s.mu.RUnlock()
	for _, d := range s.db {
		d.mu.Lock()
		d.down, d.latencyMs, d.errRate = false, 0, 0
		d.mu.Unlock()
	}
	return n
}

func describeFault(req FaultRequest, n int) string {
	var parts []string
	if req.Down {
		parts = append(parts, "宕机")
	}
	if req.LatencyMs > 0 {
		parts = append(parts, fmt.Sprintf("延迟 +%dms", req.LatencyMs))
	}
	if req.ErrorRate > 0 {
		parts = append(parts, fmt.Sprintf("错误率 %.0f%%", req.ErrorRate*100))
	}
	if len(parts) == 0 {
		parts = append(parts, "恢复正常")
	}
	target := "实例"
	if req.Target == "db" {
		target = "数据库节点"
	}
	if req.Reason != "" {
		return fmt.Sprintf("%s：%d 个%s%s", req.Reason, n, target, strings.Join(parts, "、"))
	}
	return fmt.Sprintf("故障注入：%d 个%s%s", n, target, strings.Join(parts, "、"))
}

func sample(xs []string, n int) []string {
	if len(xs) <= n {
		return xs
	}
	return xs[:n]
}

func isTrue(v string) bool {
	v = strings.ToLower(strings.TrimSpace(v))
	return v == "1" || v == "true" || v == "yes"
}

func statusText(code int) string {
	if code >= 500 {
		return "error"
	}
	return "ok"
}

func ms(d time.Duration) float64 { return float64(d.Microseconds()) / 1000 }

// ScaleResult 是扩缩容结果。
type ScaleResult struct {
	Pool    string `json:"pool"`
	Before  int    `json:"before"`
	After   int    `json:"after"`
	Version int64  `json:"version"`
}

// scale 调整池的实例数：扩容时监听新端口，缩容时关闭序号最大的实例。
func (s *Simulator) scale(pool string, count *int, delta int) (ScaleResult, error) {
	p, ok := s.pools[pool]
	if !ok {
		return ScaleResult{}, fmt.Errorf("池 %s 不存在", pool)
	}
	s.mu.Lock()
	var members []*instance
	for _, in := range s.instances {
		if in.cfg.Pool == pool {
			members = append(members, in)
		}
	}
	before := len(members)
	target := before + delta
	if count != nil {
		target = *count
	}
	if target < 1 || target > 5000 {
		s.mu.Unlock()
		return ScaleResult{}, fmt.Errorf("目标实例数必须在 1–5000 之间")
	}
	host := s.spec.Host
	if host == "" {
		host = "127.0.0.1"
	}
	var startErr error
	switch {
	case target > before:
		for i := before; i < target; i++ {
			c := makeInstance(p, s.poolSeq[pool], host, s.nextPort)
			s.poolSeq[pool]++
			s.nextPort++
			in := &instance{cfg: c, pool: p}
			if err := in.start(s.handler(in)); err != nil {
				startErr = err
				break
			}
			s.instances = append(s.instances, in)
			s.byID[c.ID] = in
		}
	case target < before:
		remove := map[*instance]bool{}
		for _, in := range members[target:] {
			remove[in] = true
			delete(s.byID, in.cfg.ID)
		}
		kept := s.instances[:0]
		for _, in := range s.instances {
			if remove[in] {
				go in.drain() // 优雅下线：在途请求处理完再关闭
				continue
			}
			kept = append(kept, in)
		}
		s.instances = kept
	}
	after := 0
	for _, in := range s.instances {
		if in.cfg.Pool == pool {
			after++
		}
	}
	v := s.version.Add(1)
	s.mu.Unlock()

	verb, level := "扩容", "info"
	if after < before {
		verb = "缩容"
	}
	title := fmt.Sprintf("%s：%s 池 %d → %d 台实例", verb, pool, before, after)
	s.rep.Event(trace.Event{Type: "scaled", Level: level, Title: title, Source: "sim",
		Data: map[string]any{"pool": pool, "before": before, "after": after, "version": v}})
	if startErr != nil {
		return ScaleResult{pool, before, after, v}, fmt.Errorf("部分实例启动失败：%v", startErr)
	}
	return ScaleResult{Pool: pool, Before: before, After: after, Version: v}, nil
}
