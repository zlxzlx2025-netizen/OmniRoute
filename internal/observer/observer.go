// Package observer 是观测汇聚组件：收集各组件上报的追踪段和事件，
// 按秒聚合指标、按追踪 ID 拼出完整链路，并实时推送给前端。
package observer

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/zlxzlx2025-netizen/omniroute/internal/httpx"
	"github.com/zlxzlx2025-netizen/omniroute/pkg/trace"
)

// Options 是启动参数。
type Options struct {
	Addr    string // 默认 :9400
	DataDir string // 事件持久化目录
}

const (
	seriesSeconds   = 600  // 保留 10 分钟的秒级指标
	instanceSeconds = 60   // 实例级指标保留 1 分钟
	maxTraces       = 5000 // 保存的完整链路数
	maxEvents       = 2000
)

// Observer 是观测汇聚组件。
type Observer struct {
	mu      sync.Mutex
	seconds map[int64]*second

	traces     map[string]*Trace
	traceOrder []string

	events    []trace.Event
	eventFile *os.File

	subMu sync.Mutex
	subs  map[chan sseMsg]struct{}
}

type sseMsg struct {
	event string
	data  any
}

// Trace 是按追踪 ID 拼好的一条完整链路。
type Trace struct {
	TraceID string       `json:"trace_id"`
	Hero    bool         `json:"hero"`
	StartMs int64        `json:"start_ms"`
	Spans   []trace.Span `json:"spans"`
}

// TraceSummary 是链路列表中的一行。
type TraceSummary struct {
	TraceID    string  `json:"trace_id"`
	Hero       bool    `json:"hero"`
	StartMs    int64   `json:"start_ms"`
	DurationMs float64 `json:"duration_ms"`
	Status     string  `json:"status"`
	Code       int     `json:"code"`
	Rule       string  `json:"rule"`
	Pool       string  `json:"pool"`
	Instance   string  `json:"instance"`
	DB         string  `json:"db"`
	Persona    string  `json:"persona"`
	MSISDN     string  `json:"msisdn"`
	Path       string  `json:"path"`
	Lane       string  `json:"lane,omitempty"`
}

// New 创建观测组件。
func New(opts Options) *Observer {
	o := &Observer{
		seconds: map[int64]*second{},
		traces:  map[string]*Trace{},
		subs:    map[chan sseMsg]struct{}{},
	}
	if opts.DataDir != "" {
		_ = os.MkdirAll(opts.DataDir, 0o755)
		path := filepath.Join(opts.DataDir, "events.jsonl")
		o.loadEvents(path)
		if f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644); err == nil {
			o.eventFile = f
		}
	}
	return o
}

// Run 启动观测组件。
func Run(ctx context.Context, opts Options) error {
	o := New(opts)
	if opts.Addr == "" {
		opts.Addr = ":9400"
	}
	go o.tickLoop(ctx)
	return httpx.Serve("observer", opts.Addr, httpx.CORS(o.Handler()))
}

// Ingest 处理一批上报数据。
func (o *Observer) Ingest(b trace.Batch) {
	var heroDone []string
	o.mu.Lock()
	for i := range b.Spans {
		sp := &b.Spans[i]
		o.aggregate(sp)
		if sp.Sampled || sp.Hero {
			t := o.traces[sp.TraceID]
			if t == nil {
				t = &Trace{TraceID: sp.TraceID, StartMs: sp.StartMs}
				o.traces[sp.TraceID] = t
				o.traceOrder = append(o.traceOrder, sp.TraceID)
				if len(o.traceOrder) > maxTraces {
					delete(o.traces, o.traceOrder[0])
					o.traceOrder = o.traceOrder[1:]
				}
			}
			t.Spans = append(t.Spans, *sp)
			t.Hero = t.Hero || sp.Hero
			if sp.StartMs < t.StartMs {
				t.StartMs = sp.StartMs
			}
			if sp.Hero && sp.Layer == trace.LayerGateway {
				heroDone = append(heroDone, sp.TraceID)
			}
		}
	}
	for _, e := range b.Events {
		o.events = append(o.events, e)
		if len(o.events) > maxEvents {
			o.events = o.events[len(o.events)-maxEvents:]
		}
		if o.eventFile != nil {
			line, _ := json.Marshal(e)
			_, _ = o.eventFile.Write(append(line, '\n'))
		}
	}
	o.mu.Unlock()

	for _, e := range b.Events {
		o.broadcast("event", e)
	}
	for _, id := range heroDone {
		// 网关段最后到达；稍等片刻让其他层的段也到齐，再推送完整链路。
		id := id
		time.AfterFunc(150*time.Millisecond, func() {
			if t, ok := o.Trace(id); ok {
				o.broadcast("hero", t)
			}
		})
	}
}

func (o *Observer) sec(ts int64) *second {
	s := o.seconds[ts]
	if s == nil {
		s = newSecond(ts)
		o.seconds[ts] = s
	}
	return s
}

func (o *Observer) aggregate(sp *trace.Span) {
	ts := sp.StartMs / 1000
	if ts == 0 {
		ts = time.Now().Unix()
	}
	s := o.sec(ts)
	isErr := sp.Status != "ok"
	switch sp.Layer {
	case trace.LayerGateway:
		switch sp.Status {
		case "ratelimited":
			s.RateLimited++
		case "rejected":
			s.Rejected++
		}
		// 蜜罐流量是故意拖慢的，不计入业务延迟统计，只计数
		if sp.Pool == "honeypot" {
			s.Honeypot++
		} else {
			s.All.add(sp.DurationMs, isErr && sp.Status != "rejected")
		}
		if sp.Pool != "" {
			a := s.Pools[sp.Pool]
			if a == nil {
				a = &agg{}
				s.Pools[sp.Pool] = a
			}
			a.add(sp.DurationMs, isErr)
		}
		if r := sp.Attrs["rule"]; r != "" {
			s.Rules[r]++
		}
		if p := sp.Attrs["persona"]; p != "" {
			s.Personas[p]++
		}
		if l := sp.Attrs["lane"]; l != "" {
			s.Lanes[l]++
		}
		if inst := sp.Attrs["instance"]; inst != "" && s.Instances != nil {
			up, _ := strconv.ParseFloat(sp.Attrs["upstream_ms"], 64)
			l := s.Instances[inst]
			if l == nil {
				l = &light{}
				s.Instances[inst] = l
			}
			l.Count++
			l.LatSum += up
			if sp.Attrs["upstream_ok"] == "false" {
				l.Errors++
			}
		}
	case trace.LayerDB:
		a := s.DB[sp.Instance]
		if a == nil {
			a = &agg{}
			s.DB[sp.Instance] = a
		}
		a.add(sp.DurationMs, isErr)
	}
}

// window 返回最近 n 个完整秒（不含当前正在累积的这一秒）。
func (o *Observer) window(n int, now int64) []*second {
	out := make([]*second, 0, n)
	for ts := now - int64(n); ts < now; ts++ {
		if s := o.seconds[ts]; s != nil {
			out = append(out, s)
		}
	}
	return out
}

// Summary 返回最近 window 秒的汇总。
func (o *Observer) Summary(window int) Summary {
	now := time.Now().Unix()
	o.mu.Lock()
	defer o.mu.Unlock()
	return summarize(o.window(window, now), window, now)
}

// SeriesPoint 是时间序列中的一个点。
type SeriesPoint struct {
	TS          int64              `json:"ts"`
	QPS         int                `json:"qps"`
	Errors      int                `json:"errors"`
	RateLimited int                `json:"ratelimited"`
	P50Ms       float64            `json:"p50_ms"`
	P99Ms       float64            `json:"p99_ms"`
	Pools       map[string][2]int  `json:"pools"` // 池 → [请求数, 错误数]
	Rules       map[string]int     `json:"rules"` // 规则 → 命中数
	PoolP99     map[string]float64 `json:"pool_p99"`
}

// Series 返回最近 n 秒的逐秒序列。
func (o *Observer) Series(n int) []SeriesPoint {
	now := time.Now().Unix()
	o.mu.Lock()
	defer o.mu.Unlock()
	out := make([]SeriesPoint, 0, n)
	for ts := now - int64(n); ts < now; ts++ {
		p := SeriesPoint{TS: ts, Pools: map[string][2]int{}, Rules: map[string]int{}, PoolP99: map[string]float64{}}
		if s := o.seconds[ts]; s != nil {
			p.QPS, p.Errors, p.RateLimited = s.All.Count+s.Honeypot, s.All.Errors, s.RateLimited
			p.P50Ms, p.P99Ms = s.All.Hist.quantile(0.5), s.All.Hist.quantile(0.99)
			for k, v := range s.Pools {
				p.Pools[k] = [2]int{v.Count, v.Errors}
				p.PoolP99[k] = v.Hist.quantile(0.99)
			}
			for k, v := range s.Rules {
				p.Rules[k] = v
			}
		}
		out = append(out, p)
	}
	return out
}

// InstanceHeat 是单个实例最近一段时间的热度：[请求数, 错误数, 平均延迟毫秒]。
type InstanceHeat [3]float64

// Heat 返回最近 window 秒内每个实例的热度。
func (o *Observer) Heat(window int) map[string]InstanceHeat {
	now := time.Now().Unix()
	o.mu.Lock()
	defer o.mu.Unlock()
	acc := map[string]*light{}
	for _, s := range o.window(window, now) {
		for id, l := range s.Instances {
			a := acc[id]
			if a == nil {
				a = &light{}
				acc[id] = a
			}
			a.Count += l.Count
			a.Errors += l.Errors
			a.LatSum += l.LatSum
		}
	}
	out := make(map[string]InstanceHeat, len(acc))
	for id, a := range acc {
		avg := 0.0
		if a.Count > 0 {
			avg = round1(a.LatSum / float64(a.Count))
		}
		out[id] = InstanceHeat{float64(a.Count), float64(a.Errors), avg}
	}
	return out
}

// Trace 返回一条完整链路，段按开始时间和层级排序。
func (o *Observer) Trace(id string) (*Trace, bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	t, ok := o.traces[id]
	if !ok {
		return nil, false
	}
	cp := *t
	cp.Spans = append([]trace.Span(nil), t.Spans...)
	order := map[string]int{trace.LayerClient: 0, trace.LayerGateway: 1, trace.LayerApp: 2, trace.LayerDB: 3}
	sort.SliceStable(cp.Spans, func(i, j int) bool {
		return order[cp.Spans[i].Layer] < order[cp.Spans[j].Layer]
	})
	return &cp, true
}

// Traces 返回最近的链路摘要，可按条件过滤。
func (o *Observer) Traces(limit int, heroOnly bool, rule, persona string) []TraceSummary {
	o.mu.Lock()
	defer o.mu.Unlock()
	out := []TraceSummary{}
	for i := len(o.traceOrder) - 1; i >= 0 && len(out) < limit; i-- {
		t := o.traces[o.traceOrder[i]]
		if t == nil || (heroOnly && !t.Hero) {
			continue
		}
		s := summarizeTrace(t)
		if s.Rule == "" { // 网关段尚未到达
			continue
		}
		if (rule != "" && s.Rule != rule) || (persona != "" && s.Persona != persona) {
			continue
		}
		out = append(out, s)
	}
	return out
}

func summarizeTrace(t *Trace) TraceSummary {
	s := TraceSummary{TraceID: t.TraceID, Hero: t.Hero, StartMs: t.StartMs}
	for _, sp := range t.Spans {
		switch sp.Layer {
		case trace.LayerGateway:
			s.DurationMs, s.Status, s.Code = sp.DurationMs, sp.Status, sp.Code
			s.Rule, s.Pool = sp.Attrs["rule"], sp.Pool
			s.Instance, s.Persona = sp.Attrs["instance"], sp.Attrs["persona"]
			s.MSISDN, s.Path, s.Lane = sp.Attrs["msisdn"], sp.Attrs["path"], sp.Attrs["lane"]
		case trace.LayerDB:
			s.DB = sp.Instance
		}
	}
	return s
}

// Events 返回最近的事件。
func (o *Observer) Events(limit int, since int64) []trace.Event {
	o.mu.Lock()
	defer o.mu.Unlock()
	out := []trace.Event{}
	for i := len(o.events) - 1; i >= 0 && len(out) < limit; i-- {
		if o.events[i].TS <= since {
			break
		}
		out = append(out, o.events[i])
	}
	return out
}

func (o *Observer) loadEvents(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 4<<20)
	for sc.Scan() {
		var e trace.Event
		if json.Unmarshal(sc.Bytes(), &e) == nil {
			o.events = append(o.events, e)
		}
	}
	if len(o.events) > maxEvents {
		o.events = o.events[len(o.events)-maxEvents:]
	}
}

// tickLoop 每秒推送一次汇总，并清理过期数据。
func (o *Observer) tickLoop(ctx context.Context) {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			now := time.Now().Unix()
			o.mu.Lock()
			for ts, s := range o.seconds {
				if now-ts > seriesSeconds {
					delete(o.seconds, ts)
				} else if now-ts > instanceSeconds && s.Instances != nil {
					s.Instances = nil
				}
			}
			s1 := summarize(o.window(1, now), 1, now)
			s10 := summarize(o.window(10, now), 10, now)
			o.mu.Unlock()
			o.broadcast("tick", map[string]any{"ts": now, "s1": s1, "s10": s10})
		}
	}
}

func (o *Observer) broadcast(event string, data any) {
	o.subMu.Lock()
	defer o.subMu.Unlock()
	for ch := range o.subs {
		select {
		case ch <- sseMsg{event, data}:
		default: // 慢客户端丢帧，不阻塞
		}
	}
}

// Handler 返回 HTTP 路由。
func (o *Observer) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		httpx.JSON(w, 200, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("POST /v1/ingest", func(w http.ResponseWriter, r *http.Request) {
		var b trace.Batch
		if err := httpx.Decode(r, &b); err != nil {
			httpx.Error(w, 400, "%v", err)
			return
		}
		o.Ingest(b)
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET /api/summary", func(w http.ResponseWriter, r *http.Request) {
		httpx.JSON(w, 200, o.Summary(intParam(r, "window", 10, 1, seriesSeconds)))
	})
	mux.HandleFunc("GET /api/series", func(w http.ResponseWriter, r *http.Request) {
		httpx.JSON(w, 200, o.Series(intParam(r, "seconds", 120, 1, seriesSeconds)))
	})
	mux.HandleFunc("GET /api/heat", func(w http.ResponseWriter, r *http.Request) {
		httpx.JSON(w, 200, o.Heat(intParam(r, "window", 10, 1, instanceSeconds)))
	})
	mux.HandleFunc("GET /api/traces", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		httpx.JSON(w, 200, o.Traces(intParam(r, "limit", 50, 1, 500), q.Get("hero") == "1", q.Get("rule"), q.Get("persona")))
	})
	mux.HandleFunc("GET /api/traces/{id}", func(w http.ResponseWriter, r *http.Request) {
		t, ok := o.Trace(r.PathValue("id"))
		if !ok {
			httpx.Error(w, 404, "链路不存在或尚未上报：%s", r.PathValue("id"))
			return
		}
		httpx.JSON(w, 200, t)
	})
	mux.HandleFunc("GET /api/events", func(w http.ResponseWriter, r *http.Request) {
		since, _ := strconv.ParseInt(r.URL.Query().Get("since"), 10, 64)
		httpx.JSON(w, 200, o.Events(intParam(r, "limit", 100, 1, maxEvents), since))
	})
	mux.HandleFunc("GET /api/stream", o.serveStream)
	return mux
}

func (o *Observer) serveStream(w http.ResponseWriter, r *http.Request) {
	sse, ok := httpx.NewSSE(w)
	if !ok {
		httpx.Error(w, 500, "不支持流式响应")
		return
	}
	ch := make(chan sseMsg, 64)
	o.subMu.Lock()
	o.subs[ch] = struct{}{}
	o.subMu.Unlock()
	defer func() {
		o.subMu.Lock()
		delete(o.subs, ch)
		o.subMu.Unlock()
	}()
	ping := time.NewTicker(15 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case m := <-ch:
			if sse.Send(m.event, m.data) != nil {
				return
			}
		case <-ping.C:
			if sse.Ping() != nil {
				return
			}
		}
	}
}

func intParam(r *http.Request, name string, def, lo, hi int) int {
	v, err := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get(name)))
	if err != nil {
		return def
	}
	return min(max(v, lo), hi)
}
