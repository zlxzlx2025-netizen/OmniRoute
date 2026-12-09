// Package loadgen 是流量发生器：按角色（普通用户、VIP 号码、老客户端、爬虫、大客户、压测）
// 持续产生背景流量，速率和角色占比可在运行时调整。
package loadgen

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/zlxzlx2025-netizen/omniroute/internal/httpx"
	"github.com/zlxzlx2025-netizen/omniroute/pkg/config"
	"github.com/zlxzlx2025-netizen/omniroute/pkg/trace"
)

// Options 是启动参数。
type Options struct {
	Addr       string // 管理接口，默认 :9300
	ConfigFile string // configs/loadgen.json
	TargetURL  string // 网关地址，覆盖配置文件
	ReadyURL   string // 网关就绪检查地址；设置后等网关就绪再开始发流量
}

// Spec 是 configs/loadgen.json 的格式。
type Spec struct {
	Target      string    `json:"target"`
	Enabled     bool      `json:"enabled"`
	QPS         float64   `json:"qps"`
	MaxInflight int       `json:"max_inflight"`
	APIs        []API     `json:"apis"`
	Personas    []Persona `json:"personas"`
}

// API 是一个业务接口及其占比。
type API struct {
	Method string `json:"method"`
	Path   string `json:"path"`
	Weight int    `json:"weight"`
}

// Persona 是一种流量角色。
type Persona struct {
	Name           string   `json:"name"`
	Label          string   `json:"label"`
	Weight         int      `json:"weight"`
	Prefixes       []string `json:"prefixes,omitempty"` // 7 位号段，随机补足后 4 位
	Numbers        []string `json:"numbers,omitempty"`  // 固定号码
	UserAgents     []string `json:"user_agents,omitempty"`
	Channels       []string `json:"channels,omitempty"`
	ClientVersions []string `json:"client_versions,omitempty"`
	Tenants        []string `json:"tenants,omitempty"`
	Stress         bool     `json:"stress,omitempty"`
}

// Generator 是流量发生器。
type Generator struct {
	mu      sync.RWMutex
	spec    Spec
	initial Spec // 启动时的配置，用于恢复现场

	client *http.Client
	sem    chan struct{}

	sent, ok, errs, dropped atomic.Int64
	limited                 atomic.Int64
	ready                   atomic.Bool
	errMu                   sync.Mutex
	errReasons              map[string]int64
	window                  [10]int64
	windowSec               [10]int64
	wmu                     sync.Mutex
}

// Run 启动流量发生器。
func Run(ctx context.Context, opts Options) error {
	var spec Spec
	if err := config.ReadJSON(opts.ConfigFile, &spec); err != nil {
		return err
	}
	if opts.TargetURL != "" {
		spec.Target = opts.TargetURL
	}
	if spec.MaxInflight <= 0 {
		spec.MaxInflight = 500
	}
	initial := spec
	initial.Personas = append([]Persona(nil), spec.Personas...)
	g := &Generator{
		spec:    spec,
		initial: initial,
		sem:     make(chan struct{}, spec.MaxInflight),
		client: &http.Client{
			Timeout: 10 * time.Second,
			Transport: &http.Transport{
				DialContext:         (&net.Dialer{Timeout: time.Second}).DialContext,
				MaxIdleConns:        spec.MaxInflight,
				MaxIdleConnsPerHost: spec.MaxInflight,
				IdleConnTimeout:     30 * time.Second,
			},
		},
	}
	g.errReasons = map[string]int64{}
	go func() {
		g.waitReady(ctx, opts.ReadyURL)
		g.loop(ctx)
	}()
	if opts.Addr == "" {
		opts.Addr = ":9300"
	}
	return httpx.Serve("loadgen", opts.Addr, httpx.CORS(g.mux()))
}

// waitReady 等网关收到配置和拓扑后再开始发流量，避免启动瞬间产生无意义的 503。
func (g *Generator) waitReady(ctx context.Context, url string) {
	defer g.ready.Store(true)
	if url == "" {
		return
	}
	client := &http.Client{Timeout: time.Second}
	deadline := time.Now().Add(60 * time.Second)
	for ctx.Err() == nil && time.Now().Before(deadline) {
		if resp, err := client.Get(url); err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				slog.Info("网关已就绪，开始产生背景流量")
				return
			}
		}
		time.Sleep(300 * time.Millisecond)
	}
	slog.Warn("等待网关就绪超时，仍然开始产生背景流量")
}

func (g *Generator) countErr(reason string) {
	g.errs.Add(1)
	g.errMu.Lock()
	g.errReasons[reason]++
	g.errMu.Unlock()
}

func (g *Generator) loop(ctx context.Context) {
	const tick = 20 * time.Millisecond
	t := time.NewTicker(tick)
	defer t.Stop()
	var acc float64
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		g.mu.RLock()
		enabled, qps := g.spec.Enabled, g.spec.QPS
		g.mu.RUnlock()
		if !enabled || qps <= 0 {
			acc = 0
			continue
		}
		acc += qps * tick.Seconds()
		n := int(acc)
		acc -= float64(n)
		for i := 0; i < n; i++ {
			select {
			case g.sem <- struct{}{}:
				go func() {
					defer func() { <-g.sem }()
					g.fire(ctx)
				}()
			default:
				g.dropped.Add(1)
			}
		}
	}
}

func (g *Generator) fire(ctx context.Context) {
	g.mu.RLock()
	p := pickPersona(g.spec.Personas)
	api := pickAPI(g.spec.APIs)
	target := strings.TrimRight(g.spec.Target, "/")
	g.mu.RUnlock()
	if p == nil || api == nil {
		return
	}
	msisdn := p.number()
	var body io.Reader
	if api.Method == http.MethodPost {
		body = bytes.NewBufferString(fmt.Sprintf(`{"order":{"msisdn":"%s","package_id":"P5G129"}}`, msisdn))
	}
	req, err := http.NewRequestWithContext(ctx, api.Method, target+api.Path, body)
	if err != nil {
		return
	}
	h := req.Header
	h.Set("X-MSISDN", msisdn)
	h.Set("X-Persona", p.Name)
	h.Set("User-Agent", choose(p.UserAgents, "Mozilla/5.0 (iPhone; CPU iPhone OS 17_4 like Mac OS X) OmniApp/6.1"))
	h.Set("X-Channel", choose(p.Channels, "app"))
	if v := choose(p.ClientVersions, ""); v != "" {
		h.Set("X-Client-Version", v)
	}
	if v := choose(p.Tenants, ""); v != "" {
		h.Set("X-Tenant", v)
	}
	if p.Stress {
		h.Set("X-Stress", "true")
	}
	if body != nil {
		h.Set("Content-Type", "application/json")
	}
	h.Set("traceparent", trace.Context{TraceID: trace.NewTraceID(), SpanID: trace.NewSpanID()}.Traceparent())

	g.sent.Add(1)
	g.count()
	resp, err := g.client.Do(req)
	if err != nil {
		g.countErr("网络错误")
		return
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusTooManyRequests:
		g.limited.Add(1)
	case resp.StatusCode >= 500:
		g.countErr(fmt.Sprintf("HTTP %d", resp.StatusCode))
	default:
		g.ok.Add(1)
	}
}

func (g *Generator) count() {
	now := time.Now().Unix()
	i := now % 10
	g.wmu.Lock()
	if g.windowSec[i] != now {
		g.windowSec[i], g.window[i] = now, 0
	}
	g.window[i]++
	g.wmu.Unlock()
}

func (g *Generator) actualQPS() float64 {
	now := time.Now().Unix()
	g.wmu.Lock()
	defer g.wmu.Unlock()
	var sum int64
	n := 0
	for k := 0; k < 10; k++ {
		if age := now - g.windowSec[k]; age >= 1 && age <= 5 {
			sum += g.window[k]
			n++
		}
	}
	if n == 0 {
		return 0
	}
	return float64(sum) / float64(n)
}

func (p *Persona) number() string {
	if len(p.Numbers) > 0 {
		return p.Numbers[rand.IntN(len(p.Numbers))]
	}
	prefix := choose(p.Prefixes, "1380000")
	return fmt.Sprintf("%s%04d", prefix, rand.IntN(10000))
}

func pickPersona(ps []Persona) *Persona {
	total := 0
	for _, p := range ps {
		total += p.Weight
	}
	if total <= 0 {
		return nil
	}
	n := rand.IntN(total)
	for i := range ps {
		n -= ps[i].Weight
		if n < 0 {
			return &ps[i]
		}
	}
	return nil
}

func pickAPI(as []API) *API {
	total := 0
	for _, a := range as {
		total += a.Weight
	}
	if total <= 0 {
		return nil
	}
	n := rand.IntN(total)
	for i := range as {
		n -= as[i].Weight
		if n < 0 {
			return &as[i]
		}
	}
	return nil
}

func choose(xs []string, def string) string {
	if len(xs) == 0 {
		return def
	}
	return xs[rand.IntN(len(xs))]
}

// Status 是流量发生器的状态。
type Status struct {
	Enabled   bool             `json:"enabled"`
	QPS       float64          `json:"qps"`
	ActualQPS float64          `json:"actual_qps"`
	Mix       map[string]int   `json:"mix"`
	Personas  []PersonaInfo    `json:"personas"`
	Sent      int64            `json:"sent"`
	OK        int64            `json:"ok"`
	Errors    int64            `json:"errors"`
	Limited   int64            `json:"ratelimited"`
	Dropped   int64            `json:"dropped"`
	Inflight  int              `json:"inflight"`
	Ready     bool             `json:"ready"`            // 是否已开始产生流量
	ErrorsBy  map[string]int64 `json:"errors_by_reason"` // 错误按原因分类
}

// PersonaInfo 是角色的展示信息。
type PersonaInfo struct {
	Name   string `json:"name"`
	Label  string `json:"label"`
	Weight int    `json:"weight"`
}

func (g *Generator) status() Status {
	g.mu.RLock()
	defer g.mu.RUnlock()
	s := Status{
		Enabled: g.spec.Enabled, QPS: g.spec.QPS, ActualQPS: g.actualQPS(), Mix: map[string]int{},
		Sent: g.sent.Load(), OK: g.ok.Load(), Errors: g.errs.Load(), Limited: g.limited.Load(),
		Dropped: g.dropped.Load(), Inflight: len(g.sem), Ready: g.ready.Load(), ErrorsBy: map[string]int64{},
	}
	g.errMu.Lock()
	for k, v := range g.errReasons {
		s.ErrorsBy[k] = v
	}
	g.errMu.Unlock()
	for _, p := range g.spec.Personas {
		s.Mix[p.Name] = p.Weight
		s.Personas = append(s.Personas, PersonaInfo{Name: p.Name, Label: p.Label, Weight: p.Weight})
	}
	return s
}

func (g *Generator) mux() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		httpx.JSON(w, 200, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("GET /api/loadgen", func(w http.ResponseWriter, r *http.Request) {
		httpx.JSON(w, 200, g.status())
	})
	mux.HandleFunc("PUT /api/loadgen", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Enabled *bool          `json:"enabled"`
			QPS     *float64       `json:"qps"`
			Mix     map[string]int `json:"mix"`
			Reset   bool           `json:"reset"`
		}
		if err := httpx.Decode(r, &req); err != nil {
			httpx.Error(w, 400, "%v", err)
			return
		}
		g.mu.Lock()
		if req.Reset {
			g.spec.Enabled, g.spec.QPS = g.initial.Enabled, g.initial.QPS
			g.spec.Personas = append([]Persona(nil), g.initial.Personas...)
			// 恢复现场时清零累计计数，避免演示中注入的故障留下误导性的数字
			g.sent.Store(0)
			g.ok.Store(0)
			g.errs.Store(0)
			g.limited.Store(0)
			g.dropped.Store(0)
			g.errMu.Lock()
			g.errReasons = map[string]int64{}
			g.errMu.Unlock()
		}
		if req.Enabled != nil {
			g.spec.Enabled = *req.Enabled
		}
		if req.QPS != nil {
			g.spec.QPS = min(max(*req.QPS, 0), 20000)
		}
		for i := range g.spec.Personas {
			if v, ok := req.Mix[g.spec.Personas[i].Name]; ok {
				g.spec.Personas[i].Weight = max(v, 0)
			}
		}
		g.mu.Unlock()
		httpx.JSON(w, 200, g.status())
	})
	return mux
}
