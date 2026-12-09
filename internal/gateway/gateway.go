// Package gateway 是数据面网关：按决策引擎的结果把请求转发到后端实例，
// 并负责负载均衡、限流、重试、熔断、镜像和追踪上报。
package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"net"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/zlxzlx2025-netizen/omniroute/internal/httpx"
	"github.com/zlxzlx2025-netizen/omniroute/pkg/config"
	"github.com/zlxzlx2025-netizen/omniroute/pkg/decision"
	"github.com/zlxzlx2025-netizen/omniroute/pkg/extract"
	"github.com/zlxzlx2025-netizen/omniroute/pkg/lb"
	"github.com/zlxzlx2025-netizen/omniroute/pkg/resilience"
	"github.com/zlxzlx2025-netizen/omniroute/pkg/trace"
)

// Options 是网关的启动参数。
type Options struct {
	Addr        string  // 业务入口，默认 :8080
	AdminAddr   string  // 管理接口，默认 :8081
	ControlURL  string  // 控制面地址
	ObserverURL string  // 观测汇聚地址
	SampleRate  float64 // 背景流量的完整链路抽样比例，默认 0.01
	ID          string  // 网关实例标识
}

// Gateway 是数据面网关。
type Gateway struct {
	opts   Options
	engine atomic.Pointer[decision.Engine]
	table  atomic.Pointer[table]

	limiters sync.Map // 规则 ID → *resilience.TokenBucket
	budget   *resilience.RetryBudget
	client   *http.Client
	rep      *trace.Reporter

	ejectMu sync.Mutex
	ejected []string // 待汇总上报的熔断实例

	samples *sampleRing // 最近的请求样本，用于新规则的回放验证
}

// New 创建网关。
func New(opts Options) *Gateway {
	if opts.SampleRate <= 0 {
		opts.SampleRate = 0.01
	}
	if opts.ID == "" {
		opts.ID = "gw-1"
	}
	tr := &http.Transport{
		DialContext:         (&net.Dialer{Timeout: 1 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		MaxIdleConns:        6000,
		MaxIdleConnsPerHost: 4,
		IdleConnTimeout:     30 * time.Second,
		DisableCompression:  true,
	}
	return &Gateway{
		opts:    opts,
		budget:  resilience.NewRetryBudget(5),
		client:  &http.Client{Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		rep:     trace.NewReporter(opts.ObserverURL),
		samples: newSampleRing(5000),
	}
}

// Run 启动网关。
func Run(ctx context.Context, opts Options) error {
	g := New(opts)
	if opts.Addr == "" {
		opts.Addr = ":8080"
	}
	if opts.AdminAddr == "" {
		opts.AdminAddr = ":8081"
	}
	go httpx.Subscribe(ctx, strings.TrimRight(opts.ControlURL, "/")+"/api/config/stream", g.onConfig)
	go g.background(ctx)
	go func() {
		if err := httpx.Serve("gateway-admin", opts.AdminAddr, httpx.CORS(g.adminMux())); err != nil {
			slog.Error("网关管理接口退出", "err", err)
		}
	}()
	return httpx.Serve("gateway", opts.Addr, httpx.CORS(g))
}

// onConfig 处理控制面推送的配置和拓扑。
func (g *Gateway) onConfig(event string, data []byte) {
	switch event {
	case "config":
		var snap config.Snapshot
		if err := json.Unmarshal(data, &snap); err != nil {
			slog.Error("配置解析失败", "err", err)
			return
		}
		eng, errs := decision.New(&snap)
		for _, e := range errs {
			slog.Warn("规则编译失败，已跳过", "rule", e.RuleID, "err", e.Error)
		}
		g.engine.Store(eng)
		slog.Info("配置已生效", "version", snap.Version, "rules", len(snap.Rules))
	case "topology":
		var topo config.Topology
		if err := json.Unmarshal(data, &topo); err != nil {
			slog.Error("拓扑解析失败", "err", err)
			return
		}
		g.table.Store(buildTable(topo, g.table.Load()))
		slog.Info("实例表已更新", "version", topo.Version, "instances", len(topo.Instances))
	}
}

// background 定期刷新恐慌模式，并把熔断事件每 5 秒汇总上报一次，避免刷屏。
func (g *Gateway) background(ctx context.Context) {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	tickN := 0
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-t.C:
			if tb := g.table.Load(); tb != nil {
				for _, pool := range tb.refreshPanic(now) {
					g.rep.Event(trace.Event{Type: "panic_mode", Level: "error", Source: "gateway",
						Title: fmt.Sprintf("池 %s 健康实例不足 30%%，进入恐慌模式，暂时忽略熔断均摊流量", pool),
						Data:  map[string]any{"pool": pool}})
				}
			}
			tickN++
			if tickN%5 != 0 {
				continue
			}
			g.ejectMu.Lock()
			ids := g.ejected
			g.ejected = nil
			g.ejectMu.Unlock()
			if len(ids) > 0 {
				sort.Strings(ids)
				g.rep.Event(trace.Event{Type: "circuit_open", Level: "warn", Source: "gateway",
					Title: fmt.Sprintf("被动熔断：近 5 秒摘除 %d 个连续出错的实例", len(ids)),
					Data:  map[string]any{"count": len(ids), "sample": ids[:min(len(ids), 10)]}})
			}
		}
	}
}

// attempt 记录一次转发尝试。
type attempt struct {
	Instance string  `json:"instance"`
	Pool     string  `json:"pool"`
	Status   int     `json:"status,omitempty"`
	Ms       float64 `json:"ms"`
	Error    string  `json:"error,omitempty"`
	Retry    bool    `json:"retry,omitempty"`
	Hedge    bool    `json:"hedge,omitempty"`
}

// detail 是网关段的完整决策过程（仅抽样请求上报）。
type detail struct {
	Fields     map[string]string     `json:"fields"`
	Steps      []decision.RuleStep   `json:"steps"`
	RouteRule  string                `json:"route_rule,omitempty"`
	RouteName  string                `json:"route_name,omitempty"`
	Modifiers  []string              `json:"modifiers,omitempty"`
	Target     string                `json:"target,omitempty"`
	Fallback   bool                  `json:"fallback,omitempty"`
	Panic      bool                  `json:"panic,omitempty"`
	LB         *lb.Detail            `json:"lb,omitempty"`
	Attempts   []attempt             `json:"attempts,omitempty"`
	EvalMicros float64               `json:"eval_us"`
	Lane       string                `json:"lane,omitempty"`
	Tags       []string              `json:"tags,omitempty"`
	Skip       []string              `json:"skip,omitempty"`
	Note       string                `json:"note,omitempty"`
	Config     int                   `json:"config_version"`
	Release    *decision.ReleaseStep `json:"release,omitempty"`
}

func (g *Gateway) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	eng, tb := g.engine.Load(), g.table.Load()
	if eng == nil || tb == nil {
		httpx.Error(w, http.StatusServiceUnavailable, "网关尚未收到配置或实例拓扑，请稍候")
		return
	}

	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "读取请求体失败")
		return
	}

	tc, ok := trace.ParseTraceparent(r.Header.Get("traceparent"))
	if !ok {
		tc = trace.Context{TraceID: trace.NewTraceID()}
	}
	hero := r.Header.Get("X-OmniRoute-Hero") != ""
	sampled := tc.Sampled || hero || rand.Float64() < g.opts.SampleRate
	gwSpan := trace.NewSpanID()

	d := eng.Decide(extract.Input{Req: r, Body: body, Now: start})
	det := &detail{
		Fields: d.Fields, Steps: d.Steps, RouteRule: d.RouteRule, RouteName: d.RouteName,
		Modifiers: d.Modifiers, EvalMicros: d.EvalMicros, Lane: d.Lane, Tags: d.Tags, Config: d.ConfigVersion,
		Release: d.Release,
	}
	g.samples.add(r, body)
	for k := range d.Skip {
		det.Skip = append(det.Skip, k)
	}
	sort.Strings(det.Skip)

	span := trace.Span{
		TraceID: tc.TraceID, SpanID: gwSpan, ParentID: tc.SpanID, Sampled: sampled, Hero: hero,
		Layer: trace.LayerGateway, Component: "omniroute-gateway", Instance: g.opts.ID,
		StartMs: start.UnixMilli(),
		Attrs: map[string]string{
			"rule": d.RouteRule, "rule_name": d.RouteName, "persona": d.Fields["persona"],
			"msisdn": d.Fields["msisdn"], "city": d.Fields["city"], "channel": d.Fields["channel"],
			"path": r.URL.Path, "method": r.Method, "lane": d.Lane, "lb": d.LB,
		},
	}
	if d.Release != nil && d.Release.Hit {
		span.Attrs["release"] = d.Release.ReleaseID
	}
	finish := func(status string, code int) {
		span.Status, span.Code = status, code
		span.DurationMs = msSince(start)
		if sampled {
			span.Detail, _ = json.Marshal(det)
		}
		g.rep.Span(span)
	}
	respond := func(code int, status, msg string) {
		w.Header().Set("X-OmniRoute-Trace", tc.TraceID)
		w.Header().Set("X-OmniRoute-Rule", d.RouteRule)
		w.Header().Set("X-OmniRoute-Gateway-Ms", strconv.FormatFloat(msSince(start), 'f', 1, 64))
		httpx.JSON(w, code, map[string]any{"error": msg, "trace_id": tc.TraceID, "rule": d.RouteRule})
		finish(status, code)
	}

	// 1. 拒绝
	if d.Reject != nil {
		code := d.Reject.Status
		if code == 0 {
			code = http.StatusForbidden
		}
		msg := d.Reject.Body
		if msg == "" {
			msg = "请求被规则拒绝"
		}
		det.Note = "命中拒绝动作"
		respond(code, "rejected", msg)
		return
	}
	// 2. 限流
	if !d.Skip["ratelimit"] {
		for _, rl := range d.RateLimits {
			if !g.limiter(rl).Allow() {
				det.Note = "被规则 " + rl.RuleID + " 限流"
				span.Attrs["ratelimit_rule"] = rl.RuleID
				respond(http.StatusTooManyRequests, "ratelimited", "请求过于频繁，已被限流")
				return
			}
		}
	}
	// 3. 网关侧故障注入
	if d.Fault != nil && !d.Skip["fault"] {
		pct := d.Fault.Percent
		if pct <= 0 {
			pct = 100
		}
		if rand.Float64()*100 < pct {
			if d.Fault.DelayMs > 0 {
				select {
				case <-time.After(time.Duration(d.Fault.DelayMs) * time.Millisecond):
				case <-r.Context().Done():
					return
				}
				span.Attrs["fault_delay_ms"] = strconv.Itoa(d.Fault.DelayMs)
			}
			if d.Fault.AbortStatus > 0 {
				det.Note = "命中故障注入（中止）：" + d.FaultRule
				respond(d.Fault.AbortStatus, "error", "故障注入：请求被中止")
				return
			}
		}
	}

	// 4. 目标解析
	lookup := func(dsName, key, attr string) string {
		ds, ok := eng.Datasets()[dsName]
		if !ok {
			return ""
		}
		attrs, ok := ds.Lookup(d.Raw(key))
		if !ok {
			return ""
		}
		if attr == "" {
			attr = "instance"
		}
		return attrs[attr]
	}
	set, label, rerr := tb.resolve(d.Target, lookup)
	if (rerr != nil || set == nil || len(set.Endpoints) == 0) && d.Fallback != nil {
		set, label, rerr = tb.resolve(d.Fallback, lookup)
		det.Fallback = true
	}
	if rerr != nil || set == nil || len(set.Endpoints) == 0 {
		msg := "没有可用的目标实例"
		if rerr != nil {
			msg += "：" + rerr.Error()
		}
		det.Note = msg
		respond(http.StatusServiceUnavailable, "error", msg)
		return
	}
	det.Target = label
	span.Pool = poolOf(set, label)

	// 5. 镜像
	if d.Mirror != nil && !d.Skip["mirror"] {
		pct := d.Mirror.Percent
		if pct <= 0 {
			pct = 100
		}
		if rand.Float64()*100 < pct {
			if ms, ok := tb.pools[d.Mirror.Pool]; ok {
				go g.mirror(ms, r, body)
				span.Attrs["mirror"] = d.Mirror.Pool
			}
		}
	}

	// 6. 负载均衡 + 转发 + 重试
	key := d.HashValue
	if key == "" {
		key = d.Raw("msisdn")
	}
	panicMode := tb.inPanic(span.Pool)
	det.Panic = panicMode
	tried := map[*lb.Endpoint]bool{}
	failedZones := map[string]bool{} // 跨故障域重试：重试时避开上次失败的可用区
	avoidZones := true
	healthy := func(e *lb.Endpoint) bool {
		if tried[e] || (avoidZones && failedZones[e.Zone]) {
			return false
		}
		return panicMode || !e.Ejected(time.Now())
	}

	isRead := r.Method == http.MethodGet || r.Method == http.MethodHead
	maxRetries := 1
	retry5xx := isRead
	budgetRatio := 0.2
	if rp := d.Policy.Retry; rp != nil {
		maxRetries = rp.Max
		retry5xx = rp.On5xx || isRead
		if rp.Budget > 0 {
			budgetRatio = rp.Budget
		}
	}
	timeout := 3 * time.Second
	if d.Policy.TimeoutMs > 0 {
		timeout = time.Duration(d.Policy.TimeoutMs) * time.Millisecond
	}

	hedgeAfter := time.Duration(0)
	if h := d.Policy.Hedge; h != nil && h.AfterMs > 0 && isRead {
		hedgeAfter = time.Duration(h.AfterMs) * time.Millisecond
	}
	var detMu sync.Mutex
	try := func(ctx context.Context, e *lb.Endpoint, retry, hedge bool) (*upstreamResp, error, time.Duration) {
		t0 := time.Now()
		e.Begin()
		res, err := g.forward(ctx, e, r, body, tc, gwSpan, sampled, d.Lane, timeout)
		took := time.Since(t0)
		canceled := err != nil && errors.Is(ctx.Err(), context.Canceled) && r.Context().Err() == nil
		okForLB := (err == nil && res.status < 500) || canceled
		if e.End(took, okForLB) {
			g.ejectMu.Lock()
			g.ejected = append(g.ejected, e.ID)
			g.ejectMu.Unlock()
		}
		at := attempt{Instance: e.ID, Pool: e.Pool, Ms: round1(float64(took.Microseconds()) / 1000), Retry: retry, Hedge: hedge}
		switch {
		case canceled:
			at.Error = "对冲落败，已取消"
		case err != nil:
			at.Error = err.Error()
		default:
			at.Status = res.status
		}
		detMu.Lock()
		det.Attempts = append(det.Attempts, at)
		detMu.Unlock()
		return res, err, took
	}

	g.budget.OnRequest()
	var (
		resp     *upstreamResp
		lastErr  error
		picked   *lb.Endpoint
		upstream time.Duration
	)
	for i := 0; i <= maxRetries; i++ {
		if i > 0 && !g.budget.TryRetry(budgetRatio) {
			det.Note = "重试预算已用尽，不再重试"
			break
		}
		algo := d.LB
		if i > 0 && (algo == lb.AlgoMaglev || algo == lb.AlgoBoundedHash) {
			algo = lb.AlgoP2CEWMA // 重试时不再追求亲和，换一台健康实例
		}
		ep, lbd := lb.Pick(algo, set, healthy, key)
		if ep == nil && len(failedZones) > 0 {
			avoidZones = false // 其他可用区都不可用时，放宽限制
			ep, lbd = lb.Pick(algo, set, healthy, key)
		}
		if i == 0 {
			det.LB = &lbd
		}
		if ep == nil {
			if lastErr == nil {
				lastErr = errors.New("没有健康实例：" + lbd.Note)
			}
			break
		}
		tried[ep] = true
		var (
			res  *upstreamResp
			err  error
			used = ep
			took time.Duration
		)
		if i == 0 && hedgeAfter > 0 {
			// 对冲请求：首发实例迟迟不回时，并发向另一台实例再发一次，谁先成功用谁。
			type result struct {
				res  *upstreamResp
				err  error
				ep   *lb.Endpoint
				took time.Duration
			}
			hctx, cancel := context.WithCancel(r.Context())
			ch := make(chan result, 2)
			launched := 0
			launch := func(e *lb.Endpoint, hedge bool) {
				launched++
				go func() {
					rr, er, tk := try(hctx, e, false, hedge)
					ch <- result{rr, er, e, tk}
				}()
			}
			launch(ep, false)
			timer := time.NewTimer(hedgeAfter)
			received, done := 0, false
			var best *result
			for !done && received < launched {
				select {
				case <-timer.C:
					if e2, _ := lb.Pick(lb.AlgoP2CEWMA, set, healthy, key); e2 != nil && launched == 1 {
						tried[e2] = true
						launch(e2, true)
						span.Attrs["hedged"] = "true"
					}
				case rr := <-ch:
					received++
					ok := rr.err == nil && rr.res.status < 500
					if best == nil || ok {
						cp := rr
						best = &cp
					}
					done = ok
				}
			}
			timer.Stop()
			cancel()
			for ; received < launched; received++ {
				<-ch // 等待落败的请求退出，避免并发写入
			}
			res, err, used, took = best.res, best.err, best.ep, best.took
		} else {
			res, err, took = try(r.Context(), ep, i > 0, false)
		}
		picked = used
		upstream = took
		if err != nil {
			lastErr = err
		} else {
			resp = res
		}
		ep = used

		if err == nil && res.status < 500 {
			break
		}
		// 502/503 表示请求未被处理，写请求也可以安全重试；其他 5xx 只有读请求（或策略允许）才重试。
		if err == nil && !retry5xx && res.status != http.StatusBadGateway && res.status != http.StatusServiceUnavailable {
			break
		}
		failedZones[ep.Zone] = true
		if err != nil && r.Context().Err() != nil {
			break // 客户端已断开
		}
	}

	span.Attrs["attempts"] = strconv.Itoa(len(det.Attempts))
	if picked != nil {
		span.Attrs["instance"] = picked.ID
		span.Attrs["upstream_ms"] = strconv.FormatFloat(round1(float64(upstream.Microseconds())/1000), 'f', -1, 64)
		span.Attrs["upstream_ok"] = strconv.FormatBool(resp != nil && resp.status < 500)
		span.Attrs["zone"] = picked.Zone
		span.Attrs["version"] = picked.Version
	}

	if resp == nil {
		msg := "上游不可用"
		status := "error"
		if lastErr != nil {
			msg += "：" + lastErr.Error()
			if errors.Is(lastErr, context.DeadlineExceeded) {
				status = "timeout"
			}
		}
		code := http.StatusBadGateway
		if status == "timeout" {
			code = http.StatusGatewayTimeout
		}
		det.Note = msg
		respond(code, status, msg)
		return
	}

	h := w.Header()
	for k, vs := range resp.header {
		if hopHeaders[k] {
			continue
		}
		for _, v := range vs {
			h.Add(k, v)
		}
	}
	h.Set("X-OmniRoute-Trace", tc.TraceID)
	h.Set("X-OmniRoute-Rule", d.RouteRule)
	h.Set("X-OmniRoute-Gateway-Ms", strconv.FormatFloat(msSince(start), 'f', 1, 64))
	w.WriteHeader(resp.status)
	_, _ = w.Write(resp.body)
	if db := resp.header.Get("X-OmniRoute-DB"); db != "" {
		span.Attrs["db"] = db
	}
	status := "ok"
	if resp.status >= 500 {
		status = "error"
	}
	finish(status, resp.status)
}

type upstreamResp struct {
	status int
	header http.Header
	body   []byte
}

var hopHeaders = map[string]bool{
	"Connection": true, "Keep-Alive": true, "Proxy-Authenticate": true, "Proxy-Authorization": true,
	"Te": true, "Trailer": true, "Transfer-Encoding": true, "Upgrade": true, "Content-Length": true,
}

func (g *Gateway) forward(ctx context.Context, ep *lb.Endpoint, r *http.Request, body []byte, tc trace.Context, gwSpan string, sampled bool, lane string, timeout time.Duration) (*upstreamResp, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	u := "http://" + ep.Addr + r.URL.Path
	if r.URL.RawQuery != "" {
		u += "?" + r.URL.RawQuery
	}
	req, err := http.NewRequestWithContext(ctx, r.Method, u, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	for k, vs := range r.Header {
		if hopHeaders[k] {
			continue
		}
		req.Header[k] = vs
	}
	req.Header.Set("traceparent", trace.Context{TraceID: tc.TraceID, SpanID: gwSpan, Sampled: sampled}.Traceparent())
	if lane != "" {
		req.Header.Set("X-Lane", lane)
	}
	if ip, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		req.Header.Set("X-Forwarded-For", ip)
	}
	resp, err := g.client.Do(req)
	if err != nil {
		return nil, simplifyErr(err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, simplifyErr(err)
	}
	return &upstreamResp{status: resp.StatusCode, header: resp.Header, body: b}, nil
}

// mirror 把请求复制一份发往镜像池，丢弃响应。
func (g *Gateway) mirror(set *lb.Set, r *http.Request, body []byte) {
	ep, _ := lb.Pick(lb.AlgoRandom, set, nil, "")
	if ep == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, r.Method, "http://"+ep.Addr+r.URL.RequestURI(), bytes.NewReader(body))
	if err != nil {
		return
	}
	for k, vs := range r.Header {
		if !hopHeaders[k] {
			req.Header[k] = vs
		}
	}
	req.Header.Set("X-OmniRoute-Mirror", "1")
	if resp, err := g.client.Do(req); err == nil {
		_, _ = io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
	}
}

func (g *Gateway) limiter(rl decision.RateLimitSpec) *resilience.TokenBucket {
	if v, ok := g.limiters.Load(rl.RuleID); ok {
		b := v.(*resilience.TokenBucket)
		b.Configure(rl.QPS, rl.Burst)
		return b
	}
	b := resilience.NewTokenBucket(rl.QPS, rl.Burst)
	actual, _ := g.limiters.LoadOrStore(rl.RuleID, b)
	return actual.(*resilience.TokenBucket)
}

func (g *Gateway) adminMux() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		httpx.JSON(w, 200, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		if g.engine.Load() == nil || g.table.Load() == nil {
			httpx.Error(w, http.StatusServiceUnavailable, "网关尚未收到配置或实例拓扑")
			return
		}
		httpx.JSON(w, 200, map[string]string{"status": "ready"})
	})
	mux.HandleFunc("GET /api/status", func(w http.ResponseWriter, r *http.Request) {
		out := map[string]any{"id": g.opts.ID}
		if e := g.engine.Load(); e != nil {
			out["config_version"] = e.Version()
		}
		if t := g.table.Load(); t != nil {
			now := time.Now()
			ejected := 0
			for _, ep := range t.all {
				if ep.Ejected(now) {
					ejected++
				}
			}
			pools := map[string]map[string]any{}
			for name, set := range t.pools {
				pools[name] = map[string]any{"size": len(set.Endpoints), "panic": t.inPanic(name)}
			}
			out["topology_version"] = t.version
			out["endpoints"] = len(t.all)
			out["ejected"] = ejected
			out["pools"] = pools
		}
		httpx.JSON(w, 200, out)
	})
	mux.HandleFunc("POST /api/replay", g.serveReplay)
	mux.HandleFunc("GET /api/endpoints", func(w http.ResponseWriter, r *http.Request) {
		t := g.table.Load()
		if t == nil {
			httpx.JSON(w, 200, []lb.Stats{})
			return
		}
		pool := r.URL.Query().Get("pool")
		out := make([]lb.Stats, 0, len(t.all))
		for _, ep := range t.all {
			if pool == "" || ep.Pool == pool {
				out = append(out, ep.Snapshot())
			}
		}
		httpx.JSON(w, 200, out)
	})
	return mux
}

func poolOf(set *lb.Set, label string) string {
	if len(set.Endpoints) > 0 {
		p := set.Endpoints[0].Pool
		for _, e := range set.Endpoints {
			if e.Pool != p {
				return label
			}
		}
		return p
	}
	return label
}

func simplifyErr(err error) error {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return fmt.Errorf("请求超时：%w", context.DeadlineExceeded)
	case strings.Contains(err.Error(), "connection refused"):
		return errors.New("连接被拒绝（实例可能已宕机）")
	case strings.Contains(err.Error(), "connection reset"):
		return errors.New("连接被重置")
	}
	return err
}

func msSince(t time.Time) float64 { return round1(float64(time.Since(t).Microseconds()) / 1000) }

func round1(f float64) float64 { return float64(int64(f*10+0.5)) / 10 }
