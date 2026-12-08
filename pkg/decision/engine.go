// Package decision 是 OmniRoute 的决策引擎。
//
// 它是一个独立、无副作用的库：输入请求，输出"去哪里、怎么去"以及完整的决策过程。
// 演示版内嵌在网关中；生产落地时可以包装成外部决策服务，挂到 Envoy ext_proc 等扩展点上。
package decision

import (
	"fmt"
	"sort"
	"time"

	"github.com/zlxzlx2025-netizen/omniroute/pkg/config"
	"github.com/zlxzlx2025-netizen/omniroute/pkg/dataset"
	"github.com/zlxzlx2025-netizen/omniroute/pkg/expr"
	"github.com/zlxzlx2025-netizen/omniroute/pkg/extract"
	"github.com/zlxzlx2025-netizen/omniroute/pkg/hashx"
)

// Engine 由某一版本的配置编译而成，只读、并发安全。
type Engine struct {
	version   int
	fields    []config.Field
	rules     []*compiledRule // 按优先级降序
	datasets  map[string]dataset.Dataset
	dsEnv     map[string]any
	parseBody bool
	releases  []*compiledRelease
}

type compiledRelease struct {
	rel     config.Release
	match   *expr.Program
	exclude *expr.Program
}

type compiledRule struct {
	rule config.Rule
	prog *expr.Program
}

// RuleError 描述一条规则的编译错误。
type RuleError struct {
	RuleID string `json:"rule_id"`
	Error  string `json:"error"`
}

// New 编译配置快照。编译失败的规则会被跳过并返回错误列表。
func New(s *config.Snapshot) (*Engine, []RuleError) {
	e := &Engine{
		version:  s.Version,
		fields:   s.Fields,
		datasets: map[string]dataset.Dataset{},
		dsEnv:    map[string]any{},
	}
	var errs []RuleError
	for _, spec := range s.Datasets {
		ds, err := dataset.Build(spec)
		if err != nil {
			errs = append(errs, RuleError{RuleID: "dataset:" + spec.Name, Error: err.Error()})
			continue
		}
		e.datasets[spec.Name] = ds
		e.dsEnv[spec.Name] = ds
	}
	for _, r := range s.Rules {
		prog, err := CompileRule(&r)
		if err != nil {
			errs = append(errs, RuleError{RuleID: r.ID, Error: err.Error()})
			continue
		}
		if prog.References("body") {
			e.parseBody = true
		}
		e.rules = append(e.rules, &compiledRule{rule: r, prog: prog})
	}
	for _, rel := range s.Releases {
		cr, err := CompileRelease(&rel)
		if err != nil {
			errs = append(errs, RuleError{RuleID: "release:" + rel.ID, Error: err.Error()})
			continue
		}
		for _, p := range []*expr.Program{cr.match, cr.exclude} {
			if p != nil && p.References("body") {
				e.parseBody = true
			}
		}
		e.releases = append(e.releases, cr)
	}
	sort.SliceStable(e.rules, func(i, j int) bool {
		if e.rules[i].rule.Priority != e.rules[j].rule.Priority {
			return e.rules[i].rule.Priority > e.rules[j].rule.Priority
		}
		return e.rules[i].rule.ID < e.rules[j].rule.ID
	})
	return e, errs
}

// CompileRule 校验并编译一条规则的条件。控制面在保存规则前调用它。
func CompileRule(r *config.Rule) (*expr.Program, error) {
	if r.ID == "" {
		return nil, fmt.Errorf("规则缺少 id")
	}
	if r.Kind != config.KindRoute && r.Kind != config.KindModifier {
		return nil, fmt.Errorf("规则 %s：kind 必须是 route 或 modifier", r.ID)
	}
	prog, err := expr.Compile(r.Match)
	if err != nil {
		return nil, fmt.Errorf("规则 %s 的条件有误：%v", r.ID, err)
	}
	if r.Kind == config.KindRoute && r.Action.Target == nil && r.Action.Reject == nil {
		return nil, fmt.Errorf("规则 %s：路由型规则必须配置 target 或 reject", r.ID)
	}
	if t := r.Action.Target; t != nil && t.Selector != "" {
		if _, err := expr.Compile(t.Selector); err != nil {
			return nil, fmt.Errorf("规则 %s 的标签选择器有误：%v", r.ID, err)
		}
	}
	return prog, nil
}

// CompileRelease 校验并编译一次灰度发布。
func CompileRelease(r *config.Release) (*compiledRelease, error) {
	if r.ID == "" || r.BaselinePool == "" || r.CanaryPool == "" {
		return nil, fmt.Errorf("灰度发布必须配置 id、baseline_pool 和 canary_pool")
	}
	cr := &compiledRelease{rel: *r}
	switch r.Strategy.Type {
	case "weight", "":
		if r.Strategy.Weight < 0 || r.Strategy.Weight > 100 {
			return nil, fmt.Errorf("灰度 %s：比例必须在 0–100 之间", r.ID)
		}
	case "feature":
		p, err := expr.Compile(r.Strategy.Match)
		if err != nil {
			return nil, fmt.Errorf("灰度 %s 的特征条件有误：%v", r.ID, err)
		}
		cr.match = p
	default:
		return nil, fmt.Errorf("灰度 %s：strategy.type 必须是 weight 或 feature", r.ID)
	}
	if r.Strategy.Exclude != "" {
		p, err := expr.Compile(r.Strategy.Exclude)
		if err != nil {
			return nil, fmt.Errorf("灰度 %s 的排除条件有误：%v", r.ID, err)
		}
		cr.exclude = p
	}
	return cr, nil
}

// Version 返回配置版本号。
func (e *Engine) Version() int { return e.version }

// Datasets 返回编译后的数据集（网关做动态目标解析时使用）。
func (e *Engine) Datasets() map[string]dataset.Dataset { return e.datasets }

// RuleStep 记录一条规则的求值结果。
type RuleStep struct {
	RuleID   string `json:"rule_id"`
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	Priority int    `json:"priority"`
	Matched  bool   `json:"matched"`
	Skipped  string `json:"skipped,omitempty"` // disabled / expired
	Error    string `json:"error,omitempty"`
}

// ReleaseStep 记录灰度分流的判断过程。
type ReleaseStep struct {
	ReleaseID string  `json:"release_id"`
	Name      string  `json:"name"`
	Strategy  string  `json:"strategy"`
	Bucket    int     `json:"bucket"`
	Weight    float64 `json:"weight"`
	Hit       bool    `json:"hit"`
	Reason    string  `json:"reason"`
	From      string  `json:"from"`
	To        string  `json:"to"`
}

// RateLimitSpec 是命中的限流动作。
type RateLimitSpec struct {
	RuleID string  `json:"rule_id"`
	QPS    float64 `json:"qps"`
	Burst  int     `json:"burst"`
}

// Decision 是决策结果。
type Decision struct {
	ConfigVersion int               `json:"config_version"`
	RouteRule     string            `json:"route_rule,omitempty"`
	RouteName     string            `json:"route_name,omitempty"`
	Modifiers     []string          `json:"modifiers,omitempty"`
	Target        *config.Target    `json:"target,omitempty"`
	Fallback      *config.Target    `json:"fallback,omitempty"`
	LB            string            `json:"lb"`
	HashKey       string            `json:"hash_key,omitempty"`
	HashValue     string            `json:"-"`
	Lane          string            `json:"lane,omitempty"`
	Tags          []string          `json:"tags,omitempty"`
	Skip          map[string]bool   `json:"skip,omitempty"`
	Reject        *config.Reject    `json:"reject,omitempty"`
	Fault         *config.Fault     `json:"fault,omitempty"`
	FaultRule     string            `json:"fault_rule,omitempty"`
	Mirror        *config.Mirror    `json:"mirror,omitempty"`
	RateLimits    []RateLimitSpec   `json:"ratelimits,omitempty"`
	Policy        config.Policy     `json:"policy"`
	Fields        map[string]string `json:"fields"`
	Steps         []RuleStep        `json:"steps"`
	Release       *ReleaseStep      `json:"release,omitempty"`
	EvalMicros    float64           `json:"eval_us"`

	raw map[string]string
}

// Raw 返回字段原值（网关内部使用）。
func (d *Decision) Raw(name string) string { return d.raw[name] }

// Decide 对一次请求做出决策。
func (e *Engine) Decide(in extract.Input) *Decision {
	start := time.Now()
	now := in.Now
	if now.IsZero() {
		now = start
	}
	ex := extract.Extract(e.fields, e.datasets, e.dsEnv, in, e.parseBody)
	d := &Decision{
		ConfigVersion: e.version,
		LB:            "p2c_ewma",
		Fields:        ex.Values,
		Skip:          map[string]bool{},
		raw:           ex.Raw,
		Steps:         make([]RuleStep, 0, len(e.rules)),
	}

	for _, cr := range e.rules {
		r := &cr.rule
		step := RuleStep{RuleID: r.ID, Name: r.Name, Kind: r.Kind, Priority: r.Priority}
		switch {
		case !r.Enabled:
			step.Skipped = "disabled"
			d.Steps = append(d.Steps, step)
			continue
		case r.Expired(now):
			step.Skipped = "expired"
			d.Steps = append(d.Steps, step)
			continue
		}
		ok, err := cr.prog.EvalBool(ex.Env)
		if err != nil {
			step.Error = err.Error()
		}
		step.Matched = ok
		d.Steps = append(d.Steps, step)
		if !ok {
			continue
		}
		e.apply(d, r)
		if r.Kind == config.KindRoute {
			d.RouteRule = r.ID
			d.RouteName = r.Name
			break
		}
		d.Modifiers = append(d.Modifiers, r.ID)
		if r.Action.Reject != nil {
			break // 修饰型规则直接拒绝（如安全封禁），后续不再求值
		}
	}
	e.applyRelease(d, ex.Env)
	if d.HashKey != "" {
		d.HashValue = ex.Raw[d.HashKey]
	}
	d.EvalMicros = float64(time.Since(start).Nanoseconds()) / 1000
	return d
}

func (e *Engine) apply(d *Decision, r *config.Rule) {
	a := &r.Action
	if a.Target != nil && r.Kind == config.KindRoute {
		t := *a.Target
		d.Target = &t
	}
	if a.LB != "" {
		d.LB = a.LB
	}
	if a.HashKey != "" {
		d.HashKey = a.HashKey
	}
	if a.Lane != "" {
		d.Lane = a.Lane
	}
	d.Tags = append(d.Tags, a.Tags...)
	for _, s := range a.Skip {
		d.Skip[s] = true
	}
	if a.Reject != nil {
		rj := *a.Reject
		d.Reject = &rj
	}
	if a.Fault != nil {
		f := *a.Fault
		d.Fault = &f
		d.FaultRule = r.ID
	}
	if a.Mirror != nil {
		m := *a.Mirror
		d.Mirror = &m
	}
	if a.RateLimit != nil {
		burst := a.RateLimit.Burst
		if burst <= 0 {
			burst = int(a.RateLimit.QPS)
			if burst < 1 {
				burst = 1
			}
		}
		d.RateLimits = append(d.RateLimits, RateLimitSpec{RuleID: r.ID, QPS: a.RateLimit.QPS, Burst: burst})
	}
	if r.Policy != nil {
		if r.Policy.TimeoutMs > 0 {
			d.Policy.TimeoutMs = r.Policy.TimeoutMs
		}
		if r.Policy.Retry != nil {
			rt := *r.Policy.Retry
			d.Policy.Retry = &rt
		}
		if r.Policy.Hedge != nil {
			h := *r.Policy.Hedge
			d.Policy.Hedge = &h
		}
	}
	if r.Fallback != nil && r.Kind == config.KindRoute {
		fb := *r.Fallback
		d.Fallback = &fb
	}
}

// applyRelease 在路由确定之后，按灰度策略把基线池的部分流量切到灰度池。
func (e *Engine) applyRelease(d *Decision, env map[string]any) {
	if d.Target == nil || d.Target.Pool == "" {
		return
	}
	for _, cr := range e.releases {
		r := &cr.rel
		if r.BaselinePool != d.Target.Pool || !r.Active() {
			continue
		}
		step := &ReleaseStep{ReleaseID: r.ID, Name: r.Name, Strategy: r.Strategy.Type, Weight: r.Strategy.Weight, From: r.BaselinePool}
		if step.Strategy == "" {
			step.Strategy = "weight"
		}
		d.Release = step
		switch {
		case d.Skip["canary"]:
			step.Reason = "命中的路由规则豁免灰度"
		case cr.exclude != nil && evalTrue(cr.exclude, env):
			step.Reason = "命中灰度排除条件"
		case r.Status == config.ReleasePromoted:
			step.Hit, step.Reason = true, "灰度已全量"
		case cr.match != nil:
			step.Hit = evalTrue(cr.match, env)
			step.Reason = map[bool]string{true: "命中灰度特征", false: "未命中灰度特征"}[step.Hit]
		default:
			key := r.Strategy.BucketKey
			if key == "" {
				key = "msisdn"
			}
			v := d.raw[key]
			if v == "" {
				step.Reason = "缺少分桶字段 " + key
				break
			}
			step.Bucket = hashx.Bucket(v, r.Strategy.Salt)
			step.Hit = float64(step.Bucket) < r.Strategy.Weight
			step.Reason = fmt.Sprintf("分桶 %d %s 灰度比例 %.0f%%", step.Bucket, map[bool]string{true: "<", false: "≥"}[step.Hit], r.Strategy.Weight)
		}
		if step.Hit {
			step.To = r.CanaryPool
			d.Target = &config.Target{Pool: r.CanaryPool}
			if d.Lane == "" {
				d.Lane = "canary"
			}
		}
		return
	}
}

func evalTrue(p *expr.Program, env map[string]any) bool {
	ok, err := p.EvalBool(env)
	return err == nil && ok
}
