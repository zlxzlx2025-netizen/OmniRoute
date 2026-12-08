package gateway

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/zlxzlx2025-netizen/omniroute/pkg/config"
	"github.com/zlxzlx2025-netizen/omniroute/pkg/dataset"
	"github.com/zlxzlx2025-netizen/omniroute/pkg/hashx"
)

type backend struct {
	srv  *httptest.Server
	hits atomic.Int64
}

func newBackend(t *testing.T, id string, status int) *backend {
	b := &backend{}
	b.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b.hits.Add(1)
		w.Header().Set("X-OmniRoute-Instance", id)
		w.WriteHeader(status)
		_, _ = w.Write([]byte(`{}`))
	}))
	t.Cleanup(b.srv.Close)
	return b
}

func setup(t *testing.T) (*Gateway, map[string]*backend) {
	t.Helper()
	backends := map[string]*backend{
		"vip-az1-0001":     newBackend(t, "vip-az1-0001", 200),
		"default-az1-0001": newBackend(t, "default-az1-0001", 503), // az1 整个可用区故障
		"default-az1-0002": newBackend(t, "default-az1-0002", 503),
		"default-az2-0001": newBackend(t, "default-az2-0001", 200),
	}
	var topo config.Topology
	topo.Version = 1
	for id, b := range backends {
		parts := strings.Split(id, "-")
		topo.Instances = append(topo.Instances, config.Instance{
			ID: id, Addr: strings.TrimPrefix(b.srv.URL, "http://"), Pool: parts[0], Zone: parts[1], Version: "v1",
		})
	}
	salt := "s"
	snap := config.Snapshot{
		Version: 1,
		Fields:  []config.Field{{Name: "msisdn", From: []string{"header:X-MSISDN"}, Normalize: "msisdn_cn"}},
		Datasets: []dataset.Spec{{Name: "vip", Type: "hashed_set", Salt: salt,
			Items: []string{hashx.SaltedSHA256(salt, "13900000001")}}},
		Rules: []config.Rule{
			{ID: "vip", Kind: "route", Priority: 900, Enabled: true, Match: "msisdn in ds.vip",
				Action: config.Action{Target: &config.Target{Pool: "vip"}}},
			{ID: "default", Kind: "route", Priority: 0, Enabled: true, Match: "true",
				Action: config.Action{Target: &config.Target{Pool: "default"}}},
		},
	}
	g := New(Options{})
	sb, _ := json.Marshal(snap)
	tb, _ := json.Marshal(topo)
	g.onConfig("config", sb)
	g.onConfig("topology", tb)
	return g, backends
}

func TestGatewayRoutesVIP(t *testing.T) {
	g, backends := setup(t)
	req := httptest.NewRequest("GET", "/api/package/list", nil)
	req.Header.Set("X-MSISDN", "+86 139 0000 0001")
	rec := httptest.NewRecorder()
	g.ServeHTTP(rec, req)
	if rec.Code != 200 || rec.Header().Get("X-OmniRoute-Rule") != "vip" {
		t.Fatalf("code=%d rule=%s", rec.Code, rec.Header().Get("X-OmniRoute-Rule"))
	}
	if backends["vip-az1-0001"].hits.Load() != 1 {
		t.Fatal("vip backend not hit")
	}
}

func TestGatewayRetriesAcrossZones(t *testing.T) {
	g, backends := setup(t)
	for i := 0; i < 50; i++ {
		req := httptest.NewRequest("GET", "/api/package/list", nil)
		req.Header.Set("X-MSISDN", "13800000000")
		rec := httptest.NewRecorder()
		g.ServeHTTP(rec, req)
		if rec.Code != 200 {
			t.Fatalf("request %d failed with %d; cross-zone retry should succeed", i, rec.Code)
		}
		if got := rec.Header().Get("X-OmniRoute-Instance"); got != "default-az2-0001" {
			t.Fatalf("served by %s", got)
		}
	}
	// 坏实例会在连续失败后被熔断，之后不再收到请求
	before := backends["default-az1-0001"].hits.Load() + backends["default-az1-0002"].hits.Load()
	for i := 0; i < 50; i++ {
		req := httptest.NewRequest("GET", "/api/package/list", nil)
		g.ServeHTTP(httptest.NewRecorder(), req)
	}
	after := backends["default-az1-0001"].hits.Load() + backends["default-az1-0002"].hits.Load()
	if after != before {
		t.Fatalf("ejected endpoints still received %d requests", after-before)
	}
}

func TestGatewayWriteRetriesOn503Only(t *testing.T) {
	g, _ := setup(t)
	req := httptest.NewRequest("POST", "/api/order/submit", strings.NewReader(`{}`))
	req.Header.Set("X-MSISDN", "13800000000")
	rec := httptest.NewRecorder()
	g.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("write with 503 should be retried, got %d", rec.Code)
	}
}

func TestGatewayHedgedRequest(t *testing.T) {
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(400 * time.Millisecond):
		case <-r.Context().Done():
			return
		}
		w.Header().Set("X-OmniRoute-Instance", "p-az1-0001")
	}))
	fast := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-OmniRoute-Instance", "p-az2-0001")
	}))
	t.Cleanup(slow.Close)
	t.Cleanup(fast.Close)
	topo := config.Topology{Version: 1, Instances: []config.Instance{
		{ID: "p-az1-0001", Addr: strings.TrimPrefix(slow.URL, "http://"), Pool: "p", Zone: "az1"},
		{ID: "p-az2-0001", Addr: strings.TrimPrefix(fast.URL, "http://"), Pool: "p", Zone: "az2"},
	}}
	snap := config.Snapshot{Version: 1, Rules: []config.Rule{{
		ID: "r", Kind: "route", Enabled: true, Match: "true",
		Action: config.Action{Target: &config.Target{Pool: "p"}, LB: "round_robin"},
		Policy: &config.Policy{Hedge: &config.Hedge{AfterMs: 30}},
	}}}
	g := New(Options{})
	sb, _ := json.Marshal(snap)
	tb, _ := json.Marshal(topo)
	g.onConfig("config", sb)
	g.onConfig("topology", tb)
	for i := 0; i < 6; i++ {
		start := time.Now()
		rec := httptest.NewRecorder()
		g.ServeHTTP(rec, httptest.NewRequest("GET", "/x", nil))
		if rec.Code != 200 || rec.Header().Get("X-OmniRoute-Instance") != "p-az2-0001" {
			t.Fatalf("code=%d inst=%s", rec.Code, rec.Header().Get("X-OmniRoute-Instance"))
		}
		if el := time.Since(start); el > 250*time.Millisecond {
			t.Fatalf("hedge did not cut latency: %v", el)
		}
	}
}
