package gateway

import (
	"bytes"
	"net/http"
	"sort"
	"sync"
	"time"

	"github.com/zlxzlx2025-netizen/omniroute/internal/httpx"
	"github.com/zlxzlx2025-netizen/omniroute/pkg/config"
	"github.com/zlxzlx2025-netizen/omniroute/pkg/decision"
	"github.com/zlxzlx2025-netizen/omniroute/pkg/extract"
)

// sample 是一条真实请求的样本。样本只保存在网关内存中，回放结果只返回统计和脱敏示例。
type sample struct {
	method string
	uri    string
	header http.Header
	body   []byte
	remote string
}

// sampleRing 是固定容量的环形缓冲区。
type sampleRing struct {
	mu   sync.Mutex
	buf  []sample
	next int
	full bool
}

func newSampleRing(n int) *sampleRing { return &sampleRing{buf: make([]sample, n)} }

func (s *sampleRing) add(r *http.Request, body []byte) {
	sm := sample{method: r.Method, uri: r.URL.RequestURI(), header: r.Header.Clone(), remote: r.RemoteAddr}
	if len(body) > 0 && len(body) <= 8<<10 {
		sm.body = append([]byte(nil), body...)
	}
	s.mu.Lock()
	s.buf[s.next] = sm
	s.next = (s.next + 1) % len(s.buf)
	if s.next == 0 {
		s.full = true
	}
	s.mu.Unlock()
}

func (s *sampleRing) all() []sample {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.full {
		out := make([]sample, 0, len(s.buf))
		out = append(out, s.buf[s.next:]...)
		return append(out, s.buf[:s.next]...)
	}
	return append([]sample(nil), s.buf[:s.next]...)
}

// ReplayResult 是回放验证的结果。
type ReplayResult struct {
	Samples     int                  `json:"samples"`
	Changed     int                  `json:"changed"`
	Transitions []Transition         `json:"transitions"`
	HitsBefore  map[string]int       `json:"hits_before"`
	HitsAfter   map[string]int       `json:"hits_after"`
	Shadowed    []string             `json:"shadowed"` // 原来有命中、新配置下一次都不命中的规则
	Examples    []ReplayExample      `json:"examples"`
	Errors      []decision.RuleError `json:"errors,omitempty"`
	ElapsedMs   float64              `json:"elapsed_ms"`
}

// Transition 是一类去向变化。
type Transition struct {
	From  string `json:"from"`
	To    string `json:"to"`
	Count int    `json:"count"`
}

// ReplayExample 是去向发生变化的请求示例（号码已脱敏）。
type ReplayExample struct {
	Method string `json:"method"`
	Path   string `json:"path"`
	MSISDN string `json:"msisdn"`
	City   string `json:"city"`
	From   string `json:"from"`
	To     string `json:"to"`
}

func outcome(d *decision.Decision) string {
	switch {
	case d.Reject != nil:
		return d.RouteRule + " → 拒绝"
	case d.Target == nil:
		return "无路由"
	case d.Target.Pool != "":
		return d.RouteRule + " → " + d.Target.Pool
	case d.Target.Selector != "":
		return d.RouteRule + " → 标签子集"
	}
	return d.RouteRule + " → 指定实例"
}

// serveReplay 用最近的真实请求分别跑一遍当前配置和候选配置，报告去向变化。
func (g *Gateway) serveReplay(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Snapshot config.Snapshot `json:"snapshot"`
	}
	if err := httpx.Decode(r, &req); err != nil {
		httpx.Error(w, 400, "%v", err)
		return
	}
	cur := g.engine.Load()
	if cur == nil {
		httpx.Error(w, 503, "网关尚未收到配置")
		return
	}
	cand, errs := decision.New(&req.Snapshot)
	if len(errs) > 0 {
		httpx.JSON(w, 200, ReplayResult{Errors: errs})
		return
	}
	start := time.Now()
	res := ReplayResult{HitsBefore: map[string]int{}, HitsAfter: map[string]int{}}
	trans := map[[2]string]int{}
	now := time.Now()
	for _, sm := range g.samples.all() {
		hr, err := http.NewRequest(sm.method, sm.uri, bytes.NewReader(sm.body))
		if err != nil {
			continue
		}
		hr.Header = sm.header
		hr.RemoteAddr = sm.remote
		in := extract.Input{Req: hr, Body: sm.body, Now: now}
		a, b := cur.Decide(in), cand.Decide(in)
		res.Samples++
		res.HitsBefore[a.RouteRule]++
		res.HitsAfter[b.RouteRule]++
		oa, ob := outcome(a), outcome(b)
		if oa != ob {
			res.Changed++
			trans[[2]string{oa, ob}]++
			if len(res.Examples) < 8 {
				res.Examples = append(res.Examples, ReplayExample{
					Method: sm.method, Path: hr.URL.Path, MSISDN: b.Fields["msisdn"], City: b.Fields["city"], From: oa, To: ob,
				})
			}
		}
	}
	for k, c := range trans {
		res.Transitions = append(res.Transitions, Transition{From: k[0], To: k[1], Count: c})
	}
	sort.Slice(res.Transitions, func(i, j int) bool { return res.Transitions[i].Count > res.Transitions[j].Count })
	for id, n := range res.HitsBefore {
		if n > 0 && res.HitsAfter[id] == 0 && id != "" {
			res.Shadowed = append(res.Shadowed, id)
		}
	}
	sort.Strings(res.Shadowed)
	res.ElapsedMs = round1(float64(time.Since(start).Microseconds()) / 1000)
	httpx.JSON(w, 200, res)
}
