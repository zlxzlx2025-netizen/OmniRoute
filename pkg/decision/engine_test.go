package decision

import (
	"fmt"
	"net/http/httptest"
	"testing"

	"github.com/zlxzlx2025-netizen/omniroute/pkg/config"
	"github.com/zlxzlx2025-netizen/omniroute/pkg/dataset"
	"github.com/zlxzlx2025-netizen/omniroute/pkg/extract"
	"github.com/zlxzlx2025-netizen/omniroute/pkg/hashx"
)

func snapshot() *config.Snapshot {
	salt := "test-salt"
	return &config.Snapshot{
		Version: 7,
		Fields: []config.Field{
			{Name: "msisdn", From: []string{"header:X-MSISDN"}, Normalize: "msisdn_cn", Sensitive: true},
			{Name: "ua", From: []string{"header:User-Agent"}},
			{Name: "city", Derive: &config.Derive{Dataset: "segments", Key: "msisdn", Attr: "city"}},
		},
		Datasets: []dataset.Spec{
			{Name: "vip_numbers", Type: "hashed_set", Salt: salt, Items: []string{hashx.SaltedSHA256(salt, "13900000001")}},
			{Name: "segments", Type: "prefix", Entries: map[string]map[string]string{"1391111": {"city": "苏州"}}},
		},
		Rules: []config.Rule{
			{ID: "default", Kind: "route", Priority: 0, Enabled: true, Match: "true",
				Action: config.Action{Target: &config.Target{Pool: "default"}}},
			{ID: "vip", Name: "VIP", Kind: "route", Priority: 900, Enabled: true, Match: "msisdn in ds.vip_numbers",
				Action: config.Action{Target: &config.Target{Pool: "vip"}, Lane: "vip", Skip: []string{"ratelimit"}}},
			{ID: "limit", Kind: "modifier", Priority: 1000, Enabled: true, Match: "true",
				Action: config.Action{RateLimit: &config.RateLimit{QPS: 50}}},
			{ID: "crawler", Kind: "route", Priority: 850, Enabled: true, Match: "ua.matches('(?i)bot')",
				Action: config.Action{Target: &config.Target{Pool: "honeypot"}, LB: "random"}},
			{ID: "cutover", Kind: "route", Priority: 400, Enabled: false, Match: "city == '苏州'",
				Action: config.Action{Target: &config.Target{Pool: "newsys"}}},
		},
	}
}

func decide(t *testing.T, e *Engine, headers map[string]string) *Decision {
	t.Helper()
	req := httptest.NewRequest("GET", "/api/package/list", nil)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	return e.Decide(extract.Input{Req: req})
}

func TestDecide(t *testing.T) {
	e, errs := New(snapshot())
	if len(errs) > 0 {
		t.Fatal(errs)
	}

	d := decide(t, e, map[string]string{"X-MSISDN": "+86 139 0000 0001"})
	if d.RouteRule != "vip" || d.Target.Pool != "vip" || d.Lane != "vip" || !d.Skip["ratelimit"] {
		t.Fatalf("vip decision wrong: %+v", d)
	}
	if len(d.RateLimits) != 1 || d.Modifiers[0] != "limit" {
		t.Fatalf("modifier not applied: %+v", d)
	}
	if d.Fields["msisdn"] != "139****0001" {
		t.Fatalf("msisdn not masked: %v", d.Fields)
	}

	d = decide(t, e, map[string]string{"X-MSISDN": "13800000000", "User-Agent": "FooBot/1.0"})
	if d.RouteRule != "crawler" || d.LB != "random" {
		t.Fatalf("crawler decision wrong: %+v", d)
	}

	d = decide(t, e, map[string]string{"X-MSISDN": "13911110000"})
	if d.RouteRule != "default" {
		t.Fatalf("disabled rule should be skipped: %+v", d.Steps)
	}
	var sawSkipped bool
	for _, s := range d.Steps {
		if s.RuleID == "cutover" && s.Skipped == "disabled" {
			sawSkipped = true
		}
	}
	if !sawSkipped {
		t.Fatal("expected skipped step for disabled rule")
	}
}

func TestPriorityOrder(t *testing.T) {
	e, _ := New(snapshot())
	want := []string{"limit", "vip", "crawler", "cutover", "default"}
	for i, cr := range e.rules {
		if cr.rule.ID != want[i] {
			t.Fatalf("order[%d]=%s want %s", i, cr.rule.ID, want[i])
		}
	}
}

func TestCompileRuleValidation(t *testing.T) {
	bad := []config.Rule{
		{ID: "", Kind: "route", Match: "true"},
		{ID: "a", Kind: "weird", Match: "true"},
		{ID: "b", Kind: "route", Match: "city =="},
		{ID: "c", Kind: "route", Match: "true"},
		{ID: "d", Kind: "route", Match: "true", Action: config.Action{Target: &config.Target{Selector: "zone =="}}},
	}
	for _, r := range bad {
		r := r
		if _, err := CompileRule(&r); err == nil {
			t.Errorf("rule %q should fail", r.ID)
		}
	}
}

func BenchmarkDecide(b *testing.B) {
	e, _ := New(snapshot())
	req := httptest.NewRequest("GET", "/api/package/list", nil)
	req.Header.Set("X-MSISDN", "13800001234")
	req.Header.Set("User-Agent", "Mozilla/5.0")
	in := extract.Input{Req: req}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		e.Decide(in)
	}
}

func TestCanaryRelease(t *testing.T) {
	s := snapshot()
	s.Releases = []config.Release{{
		ID: "r1", Name: "订单 v2", BaselinePool: "default", CanaryPool: "canary", Status: config.ReleaseRunning,
		Strategy: config.Strategy{Type: "weight", Weight: 30, Salt: "s1", Exclude: "msisdn == '13800000000'"},
	}}
	e, errs := New(s)
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	hits := 0
	for i := 0; i < 2000; i++ {
		d := decide(t, e, map[string]string{"X-MSISDN": fmt.Sprintf("1381%07d", i)})
		if d.Release == nil {
			t.Fatal("release step missing")
		}
		if d.Release.Hit {
			hits++
			if d.Target.Pool != "canary" || d.Lane != "canary" {
				t.Fatalf("canary target wrong: %+v", d.Target)
			}
		}
	}
	if hits < 500 || hits > 700 {
		t.Fatalf("canary hits=%d, want about 600 (30%%)", hits)
	}
	// 同一号码结果稳定
	a := decide(t, e, map[string]string{"X-MSISDN": "13810000042"}).Release.Hit
	for i := 0; i < 10; i++ {
		if decide(t, e, map[string]string{"X-MSISDN": "13810000042"}).Release.Hit != a {
			t.Fatal("bucketing not deterministic")
		}
	}
	// 排除名单不进灰度
	if d := decide(t, e, map[string]string{"X-MSISDN": "13800000000"}); d.Release.Hit {
		t.Fatal("excluded number entered canary")
	}
	// VIP 规则豁免灰度（其目标也不是基线池）
	if d := decide(t, e, map[string]string{"X-MSISDN": "13900000001"}); d.Release != nil {
		t.Fatal("vip should not be affected")
	}
}
