// Package control 是控制面：管理规则、数据集和配置版本，向网关推送配置，
// 并作为前端的统一入口（代理到观测、网关、模拟集群和流量发生器）。
package control

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/zlxzlx2025-netizen/omniroute/internal/httpx"
	"github.com/zlxzlx2025-netizen/omniroute/pkg/config"
	"github.com/zlxzlx2025-netizen/omniroute/pkg/dataset"
	"github.com/zlxzlx2025-netizen/omniroute/pkg/decision"
	"github.com/zlxzlx2025-netizen/omniroute/pkg/expr"
	"github.com/zlxzlx2025-netizen/omniroute/pkg/extract"
	"github.com/zlxzlx2025-netizen/omniroute/pkg/hashx"
	"github.com/zlxzlx2025-netizen/omniroute/pkg/trace"
)

// Options 是控制面的启动参数。
type Options struct {
	Addr         string // 默认 :9090
	ConfigDir    string
	DataDir      string
	SimURL       string // 模拟集群管理接口
	GatewayURL   string // 网关业务入口
	GatewayAdmin string // 网关管理接口
	LoadgenURL   string
	ObserverURL  string
	Web          fs.FS // 前端静态文件（可为空）
}

// Server 是控制面。
type Server struct {
	opts  Options
	store *Store
	rep   *trace.Reporter
	demo  demoState
}

// Run 启动控制面。
func Run(ctx context.Context, opts Options) error {
	if opts.Addr == "" {
		opts.Addr = ":9090"
	}
	store, err := NewStore(opts.ConfigDir, opts.DataDir)
	if err != nil {
		return err
	}
	s := &Server{opts: opts, store: store, rep: trace.NewReporter(opts.ObserverURL)}
	go s.syncTopology(ctx)
	go s.watchReleases(ctx)
	return httpx.Serve("control", opts.Addr, httpx.CORS(s.Handler()))
}

// syncTopology 定期从模拟集群（相当于注册中心）同步实例拓扑。
func (s *Server) syncTopology(ctx context.Context) {
	client := &http.Client{Timeout: 5 * time.Second}
	t := time.NewTicker(time.Second)
	defer t.Stop()
	logged := false
	for {
		var topo config.Topology
		resp, err := client.Get(s.opts.SimURL + "/api/instances")
		if err == nil {
			err = json.NewDecoder(resp.Body).Decode(&topo)
			resp.Body.Close()
		}
		if err == nil {
			if s.store.SetTopology(topo) {
				slog.Info("实例拓扑已更新", "version", topo.Version, "instances", len(topo.Instances))
			}
			logged = false
		} else if !logged {
			slog.Warn("暂时无法从模拟集群同步拓扑，将持续重试", "err", err)
			logged = true
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Handler 返回控制面的全部路由。
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		httpx.JSON(w, 200, map[string]any{"status": "ok", "config_version": s.store.Current().Version})
	})

	// 配置推送与查询
	mux.HandleFunc("GET /api/config/stream", s.serveConfigStream)
	mux.HandleFunc("GET /api/config", func(w http.ResponseWriter, r *http.Request) {
		httpx.JSON(w, 200, s.store.Current())
	})
	mux.HandleFunc("GET /api/topology", func(w http.ResponseWriter, r *http.Request) {
		httpx.JSON(w, 200, s.store.Topology())
	})
	mux.HandleFunc("GET /api/fields", func(w http.ResponseWriter, r *http.Request) {
		httpx.JSON(w, 200, s.store.Current().Fields)
	})

	// 规则
	mux.HandleFunc("GET /api/rules", s.listRules)
	mux.HandleFunc("POST /api/rules", s.createRule)
	mux.HandleFunc("PUT /api/rules/{id}", s.updateRule)
	mux.HandleFunc("DELETE /api/rules/{id}", s.deleteRule)
	mux.HandleFunc("POST /api/rules/{id}/enable", s.toggleRule(true))
	mux.HandleFunc("POST /api/rules/{id}/disable", s.toggleRule(false))
	mux.HandleFunc("POST /api/validate", s.validate)
	mux.HandleFunc("POST /api/dry-run", s.dryRun)
	mux.HandleFunc("POST /api/replay-check", s.replayCheck)
	s.registerReleaseRoutes(mux)
	s.registerTemplateRoutes(mux)
	s.registerDemoRoutes(mux)

	// 数据集
	mux.HandleFunc("GET /api/datasets", s.listDatasets)
	mux.HandleFunc("GET /api/datasets/{name}", s.getDataset)
	mux.HandleFunc("PUT /api/datasets/{name}", s.putDataset)
	mux.HandleFunc("POST /api/datasets/{name}/items", s.editDatasetItems)

	// 版本
	mux.HandleFunc("GET /api/versions", func(w http.ResponseWriter, r *http.Request) {
		httpx.JSON(w, 200, s.store.Versions())
	})
	mux.HandleFunc("GET /api/versions/{v}", func(w http.ResponseWriter, r *http.Request) {
		v, _ := strconv.Atoi(r.PathValue("v"))
		snap, ok := s.store.Version(v)
		if !ok {
			httpx.Error(w, 404, "版本 %d 不存在", v)
			return
		}
		httpx.JSON(w, 200, snap)
	})
	mux.HandleFunc("POST /api/versions/{v}/rollback", func(w http.ResponseWriter, r *http.Request) {
		v, _ := strconv.Atoi(r.PathValue("v"))
		snap, err := s.store.Rollback(v)
		if err != nil {
			httpx.Error(w, 400, "%v", err)
			return
		}
		s.event("rollback", "warn", fmt.Sprintf("配置回滚到版本 %d（新版本 %d）", v, snap.Version), map[string]any{"from": v, "version": snap.Version})
		httpx.JSON(w, 200, snap)
	})

	// 转发到其他组件：前端只需访问控制面一个地址
	mux.Handle("/obs/", proxyTo(s.opts.ObserverURL, "/obs"))
	mux.Handle("/gw/", proxyTo(s.opts.GatewayURL, "/gw"))
	mux.Handle("/gwadmin/", proxyTo(s.opts.GatewayAdmin, "/gwadmin"))
	mux.Handle("/sim/", proxyTo(s.opts.SimURL, "/sim"))
	mux.Handle("/loadgen/", proxyTo(s.opts.LoadgenURL, "/loadgen"))

	// 前端
	if s.opts.Web != nil {
		mux.Handle("/", spaHandler(s.opts.Web))
	} else {
		mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
			httpx.JSON(w, 200, map[string]any{
				"name":    "OmniRoute 智能流量调度平台",
				"message": "控制面已启动。前端尚未构建，可先使用 API。",
				"apis":    []string{"/api/rules", "/api/datasets", "/api/versions", "/api/topology", "/api/dry-run", "/obs/api/summary"},
			})
		})
	}
	return mux
}

func (s *Server) event(typ, level, title string, data map[string]any) {
	s.rep.Event(trace.Event{Type: typ, Level: level, Title: title, Source: "control", Data: data})
}

// serveConfigStream 向网关推送配置：连接时先发全量，之后每次变化再发。
func (s *Server) serveConfigStream(w http.ResponseWriter, r *http.Request) {
	sse, ok := httpx.NewSSE(w)
	if !ok {
		httpx.Error(w, 500, "不支持流式响应")
		return
	}
	ch := s.store.subscribe()
	defer s.store.unsubscribe(ch)
	if sse.Send("config", s.store.Current()) != nil {
		return
	}
	if t := s.store.Topology(); t.Version > 0 {
		if sse.Send("topology", t) != nil {
			return
		}
	}
	ping := time.NewTicker(15 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case e := <-ch:
			if sse.Send(e.kind, e.data) != nil {
				return
			}
		case <-ping.C:
			if sse.Ping() != nil {
				return
			}
		}
	}
}

// ---------- 规则 ----------

func (s *Server) listRules(w http.ResponseWriter, r *http.Request) {
	rules := append([]config.Rule(nil), s.store.Current().Rules...)
	sort.SliceStable(rules, func(i, j int) bool {
		if rules[i].Priority != rules[j].Priority {
			return rules[i].Priority > rules[j].Priority
		}
		return rules[i].ID < rules[j].ID
	})
	httpx.JSON(w, 200, rules)
}

func (s *Server) createRule(w http.ResponseWriter, r *http.Request) {
	var rule config.Rule
	if err := httpx.Decode(r, &rule); err != nil {
		httpx.Error(w, 400, "%v", err)
		return
	}
	rule.ID = strings.TrimSpace(rule.ID)
	rule.UpdatedAt = time.Now()
	snap, err := s.store.Mutate("新增规则："+displayName(&rule), func(c *config.Snapshot) error {
		for _, x := range c.Rules {
			if x.ID == rule.ID {
				return fmt.Errorf("规则 %s 已存在", rule.ID)
			}
		}
		c.Rules = append(c.Rules, rule)
		return nil
	})
	if err != nil {
		httpx.Error(w, 400, "%v", err)
		return
	}
	s.event("rule_published", "info", "新增规则："+displayName(&rule), map[string]any{"rule": rule.ID, "version": snap.Version})
	httpx.JSON(w, 201, map[string]any{"rule": rule, "version": snap.Version})
}

func (s *Server) updateRule(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var rule config.Rule
	if err := httpx.Decode(r, &rule); err != nil {
		httpx.Error(w, 400, "%v", err)
		return
	}
	rule.ID = id
	rule.UpdatedAt = time.Now()
	snap, err := s.store.Mutate("修改规则："+displayName(&rule), func(c *config.Snapshot) error {
		for i := range c.Rules {
			if c.Rules[i].ID == id {
				c.Rules[i] = rule
				return nil
			}
		}
		return fmt.Errorf("规则 %s 不存在", id)
	})
	if err != nil {
		httpx.Error(w, 400, "%v", err)
		return
	}
	s.event("rule_published", "info", "修改规则："+displayName(&rule), map[string]any{"rule": id, "version": snap.Version})
	httpx.JSON(w, 200, map[string]any{"rule": rule, "version": snap.Version})
}

func (s *Server) deleteRule(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var name string
	snap, err := s.store.Mutate("删除规则："+id, func(c *config.Snapshot) error {
		for i := range c.Rules {
			if c.Rules[i].ID == id {
				name = displayName(&c.Rules[i])
				c.Rules = append(c.Rules[:i], c.Rules[i+1:]...)
				return nil
			}
		}
		return fmt.Errorf("规则 %s 不存在", id)
	})
	if err != nil {
		httpx.Error(w, 400, "%v", err)
		return
	}
	s.event("rule_published", "warn", "删除规则："+name, map[string]any{"rule": id, "version": snap.Version})
	httpx.JSON(w, 200, map[string]any{"version": snap.Version})
}

func (s *Server) toggleRule(enable bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		verb := "停用规则"
		level := "warn"
		if enable {
			verb, level = "启用规则", "success"
		}
		var name string
		snap, err := s.store.Mutate(verb+"："+id, func(c *config.Snapshot) error {
			for i := range c.Rules {
				if c.Rules[i].ID == id {
					c.Rules[i].Enabled = enable
					c.Rules[i].UpdatedAt = time.Now()
					name = displayName(&c.Rules[i])
					return nil
				}
			}
			return fmt.Errorf("规则 %s 不存在", id)
		})
		if err != nil {
			httpx.Error(w, 400, "%v", err)
			return
		}
		s.event("rule_published", level, verb+"："+name, map[string]any{"rule": id, "enabled": enable, "version": snap.Version})
		httpx.JSON(w, 200, map[string]any{"version": snap.Version})
	}
}

func displayName(r *config.Rule) string {
	if r.Name != "" {
		return r.Name
	}
	return r.ID
}

// validate 校验一个条件表达式，返回引用的字段。
func (s *Server) validate(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Match string `json:"match"`
	}
	if err := httpx.Decode(r, &req); err != nil {
		httpx.Error(w, 400, "%v", err)
		return
	}
	p, err := expr.Compile(req.Match)
	if err != nil {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "refs": p.Refs()})
}

// DryRunRequest 是试跑请求：用一个模拟请求走一遍决策，不影响真实流量。
type DryRunRequest struct {
	Method  string            `json:"method"`
	Path    string            `json:"path"`
	Headers map[string]string `json:"headers"`
	Query   map[string]string `json:"query"`
	Body    json.RawMessage   `json:"body"`
	Rules   []config.Rule     `json:"rules"` // 可选：临时追加或覆盖的规则（用于"保存前先试一下"）
}

func (s *Server) dryRun(w http.ResponseWriter, r *http.Request) {
	var req DryRunRequest
	if err := httpx.Decode(r, &req); err != nil {
		httpx.Error(w, 400, "%v", err)
		return
	}
	snap := s.store.Current().Clone()
	for _, nr := range req.Rules {
		replaced := false
		for i := range snap.Rules {
			if snap.Rules[i].ID == nr.ID {
				snap.Rules[i], replaced = nr, true
			}
		}
		if !replaced {
			snap.Rules = append(snap.Rules, nr)
		}
	}
	eng, errs := decision.New(snap)
	if len(errs) > 0 {
		httpx.JSON(w, 200, map[string]any{"ok": false, "errors": errs})
		return
	}
	if req.Method == "" {
		req.Method = "GET"
	}
	if req.Path == "" {
		req.Path = "/api/package/list"
	}
	u := &url.URL{Path: req.Path}
	q := u.Query()
	for k, v := range req.Query {
		q.Set(k, v)
	}
	u.RawQuery = q.Encode()
	var body []byte
	if len(req.Body) > 0 && string(req.Body) != "null" {
		body = req.Body
	}
	hr := httptest.NewRequest(req.Method, u.String(), bytes.NewReader(body))
	for k, v := range req.Headers {
		hr.Header.Set(k, v)
	}
	d := eng.Decide(extract.Input{Req: hr, Body: body})
	httpx.JSON(w, 200, map[string]any{"ok": true, "decision": d, "target": s.describeTarget(d)})
}

// replayCheck 回放验证：把候选配置交给网关，用最近的真实请求重放，报告去向变化。
// 请求样本只留在网关内存里，返回的只有统计和脱敏示例。
func (s *Server) replayCheck(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Rules    []config.Rule `json:"rules"`    // 新增或覆盖的规则
		Delete   []string      `json:"delete"`   // 要删除的规则
		Announce bool          `json:"announce"` // 把结论作为事件发布（剧本中使用，大屏可见）
	}
	if err := httpx.Decode(r, &req); err != nil {
		httpx.Error(w, 400, "%v", err)
		return
	}
	cand := s.store.Current().Clone()
	del := map[string]bool{}
	for _, id := range req.Delete {
		del[id] = true
	}
	kept := cand.Rules[:0]
	for _, x := range cand.Rules {
		if !del[x.ID] {
			kept = append(kept, x)
		}
	}
	cand.Rules = kept
	for _, nr := range req.Rules {
		replaced := false
		for i := range cand.Rules {
			if cand.Rules[i].ID == nr.ID {
				cand.Rules[i], replaced = nr, true
			}
		}
		if !replaced {
			cand.Rules = append(cand.Rules, nr)
		}
	}
	if _, errs := decision.New(cand); len(errs) > 0 {
		httpx.JSON(w, 200, map[string]any{"errors": errs})
		return
	}
	body, _ := json.Marshal(map[string]any{"snapshot": cand})
	resp, err := (&http.Client{Timeout: 15 * time.Second}).Post(s.opts.GatewayAdmin+"/api/replay", "application/json", bytes.NewReader(body))
	if err != nil {
		httpx.Error(w, 502, "网关不可用：%v", err)
		return
	}
	defer resp.Body.Close()
	var res ReplayResult
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		httpx.Error(w, 502, "网关返回的回放结果无法解析：%v", err)
		return
	}
	names := map[string]string{}
	for _, r := range cand.Rules {
		names[r.ID] = displayName(&r)
	}
	res.Summary, res.Affected = summarizeReplay(&res, names)
	if req.Announce && len(res.Errors) == 0 {
		level := "info"
		if len(res.Shadowed) > 0 || res.Changed > 0 && len(res.Affected) > 1 {
			level = "warn"
		}
		s.event("replay_check", level, "回放验证："+res.Summary, map[string]any{
			"samples": res.Samples, "changed": res.Changed, "affected": res.Affected, "shadowed": res.Shadowed,
		})
	}
	httpx.JSON(w, 200, res)
}

// ReplayResult 是网关返回的回放结果，控制面在此基础上补充中文结论。
type ReplayResult struct {
	Samples     int               `json:"samples"`
	Changed     int               `json:"changed"`
	Transitions []json.RawMessage `json:"transitions"`
	HitsBefore  map[string]int    `json:"hits_before"`
	HitsAfter   map[string]int    `json:"hits_after"`
	Shadowed    []string          `json:"shadowed"`
	Examples    []json.RawMessage `json:"examples"`
	Errors      []json.RawMessage `json:"errors,omitempty"`
	ElapsedMs   float64           `json:"elapsed_ms"`
	Summary     string            `json:"summary"`
	Affected    []AffectedRule    `json:"affected"` // 原本由哪些规则处理的请求会改变去向
}

// AffectedRule 是受影响的原规则及其请求数。
type AffectedRule struct {
	RuleID string `json:"rule_id"`
	Name   string `json:"name"`
	Count  int    `json:"count"`
}

// summarizeReplay 生成一句话结论，例如：
// "5000 条真实请求中 612 条（12.2%）将改变去向，涉及 VIP 号码保障 38 条、默认路由 520 条"。
func summarizeReplay(r *ReplayResult, names map[string]string) (string, []AffectedRule) {
	if r.Samples == 0 {
		return "网关最近还没有收到请求，暂时无法回放", nil
	}
	var trans []struct {
		From  string `json:"from"`
		Count int    `json:"count"`
	}
	for _, raw := range r.Transitions {
		var t struct {
			From  string `json:"from"`
			Count int    `json:"count"`
		}
		if json.Unmarshal(raw, &t) == nil {
			trans = append(trans, t)
		}
	}
	byRule := map[string]int{}
	for _, t := range trans {
		id, _, _ := strings.Cut(t.From, " → ")
		byRule[id] += t.Count
	}
	var affected []AffectedRule
	for id, n := range byRule {
		name := names[id]
		if name == "" {
			name = id
		}
		affected = append(affected, AffectedRule{RuleID: id, Name: name, Count: n})
	}
	sort.Slice(affected, func(i, j int) bool { return affected[i].Count > affected[j].Count })

	pct := float64(r.Changed) / float64(r.Samples) * 100
	msg := fmt.Sprintf("%d 条真实请求中 %d 条（%.1f%%）将改变去向", r.Samples, r.Changed, pct)
	if r.Changed == 0 {
		msg = fmt.Sprintf("%d 条真实请求中没有请求会改变去向", r.Samples)
	}
	if len(affected) > 0 {
		parts := make([]string, 0, 6)
		for i, a := range affected {
			if i == 6 {
				parts = append(parts, fmt.Sprintf("等 %d 条规则", len(affected)))
				break
			}
			parts = append(parts, fmt.Sprintf("%s %d 条", a.Name, a.Count))
		}
		msg += "，原本由" + strings.Join(parts, "、") + "处理"
	}
	if len(r.Shadowed) > 0 {
		sh := make([]string, len(r.Shadowed))
		for i, id := range r.Shadowed {
			sh[i] = names[id]
			if sh[i] == "" {
				sh[i] = id
			}
		}
		msg += "；" + strings.Join(sh, "、") + "将被完全遮蔽"
	}
	return msg, affected
}

// describeTarget 统计决策目标在当前拓扑中对应多少个实例。
func (s *Server) describeTarget(d *decision.Decision) map[string]any {
	if d.Target == nil {
		return nil
	}
	topo := s.store.Topology()
	t := d.Target
	n := 0
	var prog *expr.Program
	if t.Selector != "" {
		prog, _ = expr.Compile(t.Selector)
	}
	for _, in := range topo.Instances {
		switch {
		case t.Instance != "":
			if in.ID == t.Instance {
				n++
			}
		case prog != nil:
			if ok, _ := prog.EvalBool(in.Labels()); ok {
				n++
			}
		case t.Pool != "":
			if in.Pool == t.Pool {
				n++
			}
		}
	}
	return map[string]any{"pool": t.Pool, "selector": t.Selector, "instance": t.Instance, "candidates": n}
}

// ---------- 数据集 ----------

// DatasetInfo 是数据集列表中的一行。
type DatasetInfo struct {
	Name        string `json:"name"`
	Type        string `json:"type"`
	Description string `json:"description"`
	Size        int    `json:"size"`
}

func (s *Server) listDatasets(w http.ResponseWriter, r *http.Request) {
	var out []DatasetInfo
	for _, d := range s.store.Current().Datasets {
		out = append(out, DatasetInfo{Name: d.Name, Type: d.Type, Description: d.Description, Size: d.Size()})
	}
	httpx.JSON(w, 200, out)
}

func (s *Server) findDataset(name string) (dataset.Spec, bool) {
	for _, d := range s.store.Current().Datasets {
		if d.Name == name {
			return d, true
		}
	}
	return dataset.Spec{}, false
}

func (s *Server) getDataset(w http.ResponseWriter, r *http.Request) {
	d, ok := s.findDataset(r.PathValue("name"))
	if !ok {
		httpx.Error(w, 404, "数据集 %s 不存在", r.PathValue("name"))
		return
	}
	httpx.JSON(w, 200, d)
}

func (s *Server) putDataset(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	var d dataset.Spec
	if err := httpx.Decode(r, &d); err != nil {
		httpx.Error(w, 400, "%v", err)
		return
	}
	d.Name = name
	snap, err := s.store.Mutate("更新数据集："+name, func(c *config.Snapshot) error {
		for i := range c.Datasets {
			if c.Datasets[i].Name == name {
				c.Datasets[i] = d
				return nil
			}
		}
		c.Datasets = append(c.Datasets, d)
		return nil
	})
	if err != nil {
		httpx.Error(w, 400, "%v", err)
		return
	}
	s.event("dataset_updated", "info", fmt.Sprintf("更新数据集：%s（%d 条）", name, d.Size()), map[string]any{"dataset": name, "version": snap.Version})
	httpx.JSON(w, 200, map[string]any{"version": snap.Version})
}

// editDatasetItems 增删名单条目。hashed_set 由控制面负责加盐哈希，明文不落盘。
func (s *Server) editDatasetItems(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	var req struct {
		Add    []string `json:"add"`
		Remove []string `json:"remove"`
	}
	if err := httpx.Decode(r, &req); err != nil {
		httpx.Error(w, 400, "%v", err)
		return
	}
	var size int
	snap, err := s.store.Mutate("编辑数据集："+name, func(c *config.Snapshot) error {
		for i := range c.Datasets {
			d := &c.Datasets[i]
			if d.Name != name {
				continue
			}
			if d.Type != dataset.TypeSet && d.Type != dataset.TypeHashedSet {
				return fmt.Errorf("只有名单类型的数据集支持增删条目")
			}
			conv := func(v string) string {
				v = strings.TrimSpace(v)
				if d.Type == dataset.TypeHashedSet {
					return hashx.SaltedSHA256(d.Salt, extract.NormalizeMSISDN(v))
				}
				return v
			}
			set := map[string]bool{}
			for _, it := range d.Items {
				set[it] = true
			}
			for _, v := range req.Add {
				set[conv(v)] = true
			}
			for _, v := range req.Remove {
				delete(set, conv(v))
			}
			d.Items = d.Items[:0]
			for k := range set {
				d.Items = append(d.Items, k)
			}
			sort.Strings(d.Items)
			size = len(d.Items)
			return nil
		}
		return fmt.Errorf("数据集 %s 不存在", name)
	})
	if err != nil {
		httpx.Error(w, 400, "%v", err)
		return
	}
	s.event("dataset_updated", "info", fmt.Sprintf("编辑数据集：%s（新增 %d，移除 %d，共 %d 条）", name, len(req.Add), len(req.Remove), size),
		map[string]any{"dataset": name, "version": snap.Version})
	httpx.JSON(w, 200, map[string]any{"version": snap.Version, "size": size})
}

// ---------- 代理与静态文件 ----------

func proxyTo(target, prefix string) http.Handler {
	u, err := url.Parse(target)
	if err != nil || target == "" {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			httpx.Error(w, 502, "未配置 %s 的后端地址", prefix)
		})
	}
	p := httputil.NewSingleHostReverseProxy(u)
	p.FlushInterval = -1 // 支持 SSE
	orig := p.Director
	p.Director = func(r *http.Request) {
		orig(r)
		r.URL.Path = strings.TrimPrefix(r.URL.Path, prefix)
		if r.URL.Path == "" {
			r.URL.Path = "/"
		}
		r.URL.RawPath = ""
		r.Host = u.Host
	}
	p.ModifyResponse = func(resp *http.Response) error {
		// 后端已设置跨域头时去重，避免浏览器报错
		resp.Header.Del("Access-Control-Allow-Origin")
		return nil
	}
	p.ErrorHandler = func(w http.ResponseWriter, r *http.Request, err error) {
		httpx.Error(w, 502, "%s 暂不可用：%v", prefix, err)
	}
	return p
}

// spaHandler 提供前端静态文件；找不到的路径回退到 index.html（前端路由）。
func spaHandler(web fs.FS) http.Handler {
	files := http.FileServer(http.FS(web))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(r.URL.Path, "/")
		if p == "" {
			p = "index.html"
		}
		if f, err := web.Open(p); err == nil {
			f.Close()
			if strings.HasPrefix(p, "assets/") {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			}
			files.ServeHTTP(w, r)
			return
		}
		f, err := web.Open("index.html")
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer f.Close()
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = io.Copy(w, f.(io.Reader))
	})
}
