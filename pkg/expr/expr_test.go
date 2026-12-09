package expr

import (
	"strings"
	"testing"
)

type set map[string]bool

func (s set) Contains(v string) bool { return s[v] }

func env() map[string]any {
	return map[string]any{
		"msisdn":         "13900001234",
		"city":           "苏州",
		"channel":        "app",
		"client_version": "4.9.2",
		"ua":             "Mozilla/5.0 Googlebot/2.1",
		"stress":         false,
		"req": map[string]any{
			"method": "POST",
			"path":   "/api/order/submit",
			"header": map[string]string{"x-tenant": "ENT-001"},
			"ip":     "10.1.2.3",
		},
		"body": map[string]any{"order": map[string]any{"amount": float64(1200000)}},
		"ds": map[string]any{
			"vip_numbers": set{"13900001234": true},
		},
	}
}

func TestEvalTrueCases(t *testing.T) {
	cases := []string{
		`msisdn in ds.vip_numbers`,
		`city == '苏州' && channel in ['hall', 'app']`,
		`ver(client_version) < ver('5.0.0')`,
		`ua.matches('(?i)(spider|crawler|bot)')`,
		`req.method == "POST" && req.path.startsWith('/api/order')`,
		`req.header['x-tenant'] == 'ENT-001'`,
		`body.order.amount >= 1000000`,
		`!stress`,
		`in_cidr(req.ip, '10.0.0.0/8')`,
		`size(msisdn) == 11`,
		`msisdn.size() == 11 && msisdn.endsWith('1234')`,
		`bucket(msisdn, 'r1') < 100 && bucket(msisdn, 'r1') >= 0`,
		`missing == null`,
		`-1 < 0`,
		`(city == '南京' || city == '苏州') && !(channel == 'hall')`,
		`true`,
	}
	for _, src := range cases {
		p, err := Compile(src)
		if err != nil {
			t.Fatalf("compile %q: %v", src, err)
		}
		got, err := p.EvalBool(env())
		if err != nil {
			t.Fatalf("eval %q: %v", src, err)
		}
		if !got {
			t.Errorf("%q = false, want true", src)
		}
	}
}

func TestEvalFalseCases(t *testing.T) {
	cases := []string{
		`'13800000000' in ds.vip_numbers`,
		`city == '南京'`,
		`ver('5.10.0') < ver('5.9.0')`,
		`stress`,
		`false && undefined_fn_never_called`,
	}
	for _, src := range cases {
		p, err := Compile(src)
		if err != nil {
			t.Fatalf("compile %q: %v", src, err)
		}
		got, err := p.EvalBool(env())
		if err != nil {
			t.Fatalf("eval %q: %v", src, err)
		}
		if got {
			t.Errorf("%q = true, want false", src)
		}
	}
}

func TestCompileErrors(t *testing.T) {
	cases := map[string]string{
		``:                               "为空",
		`city ==`:                        "意外结束",
		`foo(1)`:                         "未知函数",
		`ua.matches(x)`:                  "字符串常量",
		`ua.matches('(')`:                "正则",
		`city == 'a`:                     "引号",
		`city == 'a' city`:               "多余",
		`a.nosuch()`:                     "未知方法",
		`bucket(1)`:                      "参数",
		strings.Repeat("a||", 300) + "a": "复杂",
	}
	for src, want := range cases {
		_, err := Compile(src)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("Compile(%.40q) err=%v, want contains %q", src, err, want)
		}
	}
}

func TestRuntimeTypeErrors(t *testing.T) {
	p := MustCompile(`city < 3`)
	if _, err := p.EvalBool(env()); err == nil {
		t.Fatal("expected type error")
	}
	p = MustCompile(`city`)
	if _, err := p.EvalBool(env()); err == nil {
		t.Fatal("expected non-bool error")
	}
}

func TestRefs(t *testing.T) {
	p := MustCompile(`msisdn in ds.vip && body.a == 1 && size(city) > 0`)
	got := strings.Join(p.Refs(), ",")
	if got != "body,city,ds,msisdn" {
		t.Fatalf("refs=%s", got)
	}
	if !p.References("body") || p.References("req") {
		t.Fatal("References wrong")
	}
}

func BenchmarkVIPRule(b *testing.B) {
	p := MustCompile(`msisdn in ds.vip_numbers && channel in ['hall','app'] && ver(client_version) >= ver('4.0.0')`)
	e := env()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _ = p.EvalBool(e)
	}
}
