package extract

import (
	"encoding/base64"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/zlxzlx2025-netizen/omniroute/pkg/config"
	"github.com/zlxzlx2025-netizen/omniroute/pkg/dataset"
)

func TestNormalizeMSISDN(t *testing.T) {
	for in, want := range map[string]string{
		"+86 138-0000-1234": "13800001234",
		"008613800001234":   "13800001234",
		"8613800001234":     "13800001234",
		"13800001234":       "13800001234",
		"":                  "",
	} {
		if got := NormalizeMSISDN(in); got != want {
			t.Errorf("NormalizeMSISDN(%q)=%q want %q", in, got, want)
		}
	}
}

func TestMask(t *testing.T) {
	if got := Mask("13800001234"); got != "138****1234" {
		t.Fatal(got)
	}
}

func TestExtractSourcesAndDerive(t *testing.T) {
	seg, _ := dataset.Build(dataset.Spec{Name: "seg", Type: "prefix", Entries: map[string]map[string]string{
		"1390000": {"city": "苏州"}, "139": {"city": "其他"},
	}})
	ds := map[string]dataset.Dataset{"seg": seg}
	fields := []config.Field{
		{Name: "msisdn", From: []string{"header:X-MSISDN", "jwt:phone", "body:order.msisdn"}, Normalize: "msisdn_cn", Sensitive: true},
		{Name: "city", Derive: &config.Derive{Dataset: "seg", Key: "msisdn", Attr: "city"}},
		{Name: "channel", From: []string{"header:X-Channel"}, Default: "app"},
		{Name: "stress", From: []string{"header:X-Stress"}, Type: "bool"},
		{Name: "tenant", From: []string{"jwt:tenant"}},
	}

	// 1. 号码来自请求体
	req := httptest.NewRequest("POST", "/api/order/submit", nil)
	res := Extract(fields, ds, nil, Input{Req: req, Body: []byte(`{"order":{"msisdn":"+86 139-0000-1234"}}`)}, false)
	if res.Raw["msisdn"] != "13900001234" || res.Values["msisdn"] != "139****1234" {
		t.Fatalf("msisdn raw=%q masked=%q", res.Raw["msisdn"], res.Values["msisdn"])
	}
	if res.Env["city"] != "苏州" || res.Env["channel"] != "app" || res.Env["stress"] != false {
		t.Fatalf("env=%v", res.Env)
	}

	// 2. 号码来自 JWT，压测标记为真
	payload := base64.RawURLEncoding.EncodeToString([]byte(`{"phone":"13912345678","tenant":"ENT-9"}`))
	req = httptest.NewRequest("GET", "/api/bill/query", nil)
	req.Header.Set("Authorization", "Bearer x."+payload+".y")
	req.Header.Set("X-Stress", "true")
	res = Extract(fields, ds, nil, Input{Req: req}, false)
	if res.Raw["msisdn"] != "13912345678" || res.Env["city"] != "其他" || res.Env["tenant"] != "ENT-9" || res.Env["stress"] != true {
		t.Fatalf("env=%v", res.Env)
	}
	if !strings.Contains(res.Values["msisdn"], "****") {
		t.Fatal("not masked")
	}
}
