package control

import (
	"encoding/json"
	"testing"

	"github.com/zlxzlx2025-netizen/omniroute/pkg/config"
)

// 仓库自带的配置必须能通过校验。
func TestShippedConfigsAreValid(t *testing.T) {
	s, err := NewStore("../../configs", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Current().Rules) == 0 || len(s.Current().Datasets) == 0 {
		t.Fatal("configs are empty")
	}
}

func TestMutateValidatesAndRollback(t *testing.T) {
	s, err := NewStore("../../configs", "")
	if err != nil {
		t.Fatal(err)
	}
	v1 := s.Current().Version

	// 非法规则被拒绝，版本不变
	_, err = s.Mutate("bad", func(c *config.Snapshot) error {
		c.Rules = append(c.Rules, config.Rule{ID: "x", Kind: "route", Match: "city ==", Action: config.Action{Target: &config.Target{Pool: "default"}}})
		return nil
	})
	if err == nil || s.Current().Version != v1 {
		t.Fatal("invalid rule should be rejected")
	}

	// 合法修改生成新版本
	snap, err := s.Mutate("disable default", func(c *config.Snapshot) error {
		for i := range c.Rules {
			if c.Rules[i].ID == "vip-guarantee" {
				c.Rules[i].Enabled = false
			}
		}
		return nil
	})
	if err != nil || snap.Version != v1+1 {
		t.Fatalf("mutate failed: %v", err)
	}

	// 回滚生成内容相同的新版本
	rb, err := s.Rollback(v1)
	if err != nil || rb.Version != v1+2 {
		t.Fatalf("rollback failed: %v", err)
	}
	for _, r := range rb.Rules {
		if r.ID == "vip-guarantee" && !r.Enabled {
			t.Fatal("rollback did not restore rule")
		}
	}
	if len(s.Versions()) != 3 {
		t.Fatalf("versions=%d", len(s.Versions()))
	}
}

// 每个模板用默认参数都能渲染出合法规则。
func TestTemplatesRender(t *testing.T) {
	s := &Server{opts: Options{ConfigDir: "../../configs"}}
	tpls := s.loadTemplates()
	if len(tpls) < 15 {
		t.Fatalf("only %d templates", len(tpls))
	}
	for _, tp := range tpls {
		tp := tp
		r, err := renderTemplate(&tp, nil)
		if err != nil {
			t.Errorf("template %s: %v", tp.ID, err)
			continue
		}
		if r.Name == "" || r.Match == "" {
			t.Errorf("template %s rendered empty rule", tp.ID)
		}
	}
	// 参数里的单引号不会破坏表达式
	for _, tp := range tpls {
		if tp.ID == "city-route" {
			r, err := renderTemplate(&tp, map[string]string{"city": "O'Brien"})
			if err != nil || r.Match != `city == 'O\'Brien'` {
				t.Fatalf("quote escaping: %v %q", err, r.Match)
			}
		}
	}
}

func TestRollbackReason(t *testing.T) {
	ar := &config.AutoRollback{Enabled: true, ErrorRateRatio: 3, MinErrorRate: 0.03, P99Ratio: 2, MinSamples: 50}
	if rollbackReason(ar, poolStat{Count: 10, ErrorRate: 0.9}, poolStat{}) != "" {
		t.Fatal("too few samples should not roll back")
	}
	if rollbackReason(ar, poolStat{Count: 100, ErrorRate: 0.02, P99Ms: 40}, poolStat{Count: 1000, ErrorRate: 0.01, P99Ms: 30}) != "" {
		t.Fatal("healthy canary should not roll back")
	}
	if rollbackReason(ar, poolStat{Count: 100, ErrorRate: 0.3}, poolStat{Count: 1000, ErrorRate: 0.01}) == "" {
		t.Fatal("error spike should roll back")
	}
	if rollbackReason(ar, poolStat{Count: 100, P99Ms: 400}, poolStat{Count: 1000, P99Ms: 50}) == "" {
		t.Fatal("latency spike should roll back")
	}
}

// 9 个剧本都能加载，且每一步都有讲解词。
func TestScenariosLoad(t *testing.T) {
	s := &Server{opts: Options{ConfigDir: "../../configs"}}
	list := s.loadScenarios()
	if len(list) != 9 {
		t.Fatalf("scenarios=%d, want 9", len(list))
	}
	for i, sc := range list {
		if sc.Order != i+1 {
			t.Fatalf("scenario %s order=%d", sc.ID, sc.Order)
		}
		var steps []struct {
			Say string `json:"say"`
		}
		if err := json.Unmarshal(sc.Steps, &steps); err != nil || len(steps) == 0 {
			t.Fatalf("scenario %s steps invalid: %v", sc.ID, err)
		}
		for _, st := range steps {
			if st.Say == "" {
				t.Fatalf("scenario %s has a step without narration", sc.ID)
			}
		}
	}
}

func TestSummarizeReplay(t *testing.T) {
	r := &ReplayResult{
		Samples: 5000, Changed: 600,
		Transitions: []json.RawMessage{
			json.RawMessage(`{"from":"default → default","to":"x → newsys","count":520}`),
			json.RawMessage(`{"from":"vip-guarantee → vip","to":"x → newsys","count":80}`),
		},
		Shadowed: []string{"legacy-client"},
	}
	msg, aff := summarizeReplay(r, map[string]string{"default": "默认路由", "vip-guarantee": "VIP 号码保障", "legacy-client": "老客户端兜底"})
	want := "5000 条真实请求中 600 条（12.0%）将改变去向，原本由默认路由 520 条、VIP 号码保障 80 条处理；老客户端兜底将被完全遮蔽"
	if msg != want {
		t.Fatalf("got  %s\nwant %s", msg, want)
	}
	if len(aff) != 2 || aff[1].RuleID != "vip-guarantee" {
		t.Fatalf("affected=%+v", aff)
	}
}
