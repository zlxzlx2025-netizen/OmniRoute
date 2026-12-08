package observer

import (
	"math"
	"sort"
)

// 延迟直方图的桶上界（毫秒），用于近似计算 P50 / P99。
var bounds = []float64{1, 2, 3, 5, 7, 10, 15, 20, 30, 40, 50, 75, 100, 150, 200, 300, 500, 750, 1000, 1500, 2000, 3000, 5000, 10000}

type hist [25]int // len(bounds)+1

func (h *hist) add(ms float64) {
	i := sort.SearchFloat64s(bounds, ms)
	h[i]++
}

func (h *hist) merge(o *hist) {
	for i := range h {
		h[i] += o[i]
	}
}

func (h *hist) quantile(q float64) float64 {
	total := 0
	for _, c := range h {
		total += c
	}
	if total == 0 {
		return 0
	}
	target := int(math.Ceil(q * float64(total)))
	acc := 0
	for i, c := range h {
		acc += c
		if acc >= target {
			if i < len(bounds) {
				return bounds[i]
			}
			return bounds[len(bounds)-1]
		}
	}
	return 0
}

// agg 是一组请求的聚合。
type agg struct {
	Count  int
	Errors int
	LatSum float64
	Hist   hist
}

func (a *agg) add(ms float64, isErr bool) {
	a.Count++
	if isErr {
		a.Errors++
	}
	a.LatSum += ms
	a.Hist.add(ms)
}

func (a *agg) merge(o *agg) {
	a.Count += o.Count
	a.Errors += o.Errors
	a.LatSum += o.LatSum
	a.Hist.merge(&o.Hist)
}

// light 是不带直方图的轻量聚合（用于 2000 个实例）。
type light struct {
	Count  int
	Errors int
	LatSum float64
}

// second 是一秒内的全部聚合。
type second struct {
	TS          int64
	All         agg
	RateLimited int
	Rejected    int
	Honeypot    int
	Pools       map[string]*agg
	Rules       map[string]int
	Personas    map[string]int
	Lanes       map[string]int
	DB          map[string]*agg
	Instances   map[string]*light
}

func newSecond(ts int64) *second {
	return &second{
		TS: ts, Pools: map[string]*agg{}, Rules: map[string]int{}, Personas: map[string]int{},
		Lanes: map[string]int{}, DB: map[string]*agg{}, Instances: map[string]*light{},
	}
}

// Stat 是对外输出的指标。
type Stat struct {
	QPS       float64 `json:"qps"`
	Count     int     `json:"count"`
	Errors    int     `json:"errors"`
	ErrorRate float64 `json:"error_rate"`
	AvgMs     float64 `json:"avg_ms"`
	P50Ms     float64 `json:"p50_ms"`
	P99Ms     float64 `json:"p99_ms"`
}

func (a *agg) stat(seconds int) Stat {
	s := Stat{Count: a.Count, Errors: a.Errors}
	if seconds > 0 {
		s.QPS = round1(float64(a.Count) / float64(seconds))
	}
	if a.Count > 0 {
		s.ErrorRate = round4(float64(a.Errors) / float64(a.Count))
		s.AvgMs = round1(a.LatSum / float64(a.Count))
	}
	s.P50Ms = a.Hist.quantile(0.5)
	s.P99Ms = a.Hist.quantile(0.99)
	return s
}

// Summary 是一个时间窗口的汇总。
type Summary struct {
	TS          int64              `json:"ts"`
	Window      int                `json:"window_s"`
	All         Stat               `json:"all"` // 业务流量（不含蜜罐）
	TotalQPS    float64            `json:"total_qps"`
	RateLimited int                `json:"ratelimited"`
	Rejected    int                `json:"rejected"`
	Pools       map[string]Stat    `json:"pools"`
	Rules       map[string]float64 `json:"rules"`
	Personas    map[string]float64 `json:"personas"`
	Lanes       map[string]float64 `json:"lanes"`
	DB          map[string]Stat    `json:"db"`
}

func summarize(secs []*second, window int, ts int64) Summary {
	var all agg
	honeypot := 0
	pools := map[string]*agg{}
	dbs := map[string]*agg{}
	rules := map[string]int{}
	personas := map[string]int{}
	lanes := map[string]int{}
	out := Summary{TS: ts, Window: window}
	for _, s := range secs {
		all.merge(&s.All)
		out.RateLimited += s.RateLimited
		out.Rejected += s.Rejected
		honeypot += s.Honeypot
		for k, v := range s.Pools {
			mergeInto(pools, k, v)
		}
		for k, v := range s.DB {
			mergeInto(dbs, k, v)
		}
		for k, v := range s.Rules {
			rules[k] += v
		}
		for k, v := range s.Personas {
			personas[k] += v
		}
		for k, v := range s.Lanes {
			lanes[k] += v
		}
	}
	out.All = all.stat(window)
	out.TotalQPS = round1(float64(all.Count+honeypot) / float64(max(window, 1)))
	out.Pools = make(map[string]Stat, len(pools))
	for k, v := range pools {
		out.Pools[k] = v.stat(window)
	}
	out.DB = make(map[string]Stat, len(dbs))
	for k, v := range dbs {
		out.DB[k] = v.stat(window)
	}
	out.Rules = perSecond(rules, window)
	out.Personas = perSecond(personas, window)
	out.Lanes = perSecond(lanes, window)
	return out
}

func mergeInto(m map[string]*agg, k string, v *agg) {
	a := m[k]
	if a == nil {
		a = &agg{}
		m[k] = a
	}
	a.merge(v)
}

func perSecond(m map[string]int, window int) map[string]float64 {
	out := make(map[string]float64, len(m))
	for k, v := range m {
		out[k] = round1(float64(v) / float64(max(window, 1)))
	}
	return out
}

func round1(f float64) float64 { return math.Round(f*10) / 10 }
func round4(f float64) float64 { return math.Round(f*10000) / 10000 }
