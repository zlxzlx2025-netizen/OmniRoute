package sim

import (
	"fmt"
	"math/rand/v2"
	"net/http"
	"time"

	"github.com/zlxzlx2025-netizen/omniroute/pkg/extract"
)

// businessResponse 生成各业务接口的模拟数据。蜜罐池返回结构相同的假数据。
func businessResponse(r *http.Request, in *instance, db string) map[string]any {
	msisdn := extract.Mask(extract.NormalizeMSISDN(r.Header.Get("X-MSISDN")))
	meta := map[string]any{"instance": in.cfg.ID, "pool": in.cfg.Pool, "version": in.cfg.Version, "db": db}
	fake := in.pool != nil && in.pool.Fake

	switch r.URL.Path {
	case "/api/package/list":
		pkgs := []map[string]any{
			{"id": "P5G129", "name": "5G 畅享套餐", "price": 129, "data_gb": 40, "voice_min": 500},
			{"id": "P5G199", "name": "5G 尊享套餐", "price": 199, "data_gb": 80, "voice_min": 1000},
			{"id": "PFAM239", "name": "家庭融合套餐", "price": 239, "data_gb": 100, "broadband": "1000M"},
		}
		if fake {
			for _, p := range pkgs {
				p["price"] = 1 + rand.IntN(9)
			}
		}
		return map[string]any{"packages": pkgs, "_meta": meta}
	case "/api/order/submit":
		return map[string]any{
			"order_id": fmt.Sprintf("OR%s%04d", time.Now().Format("20060102150405"), rand.IntN(10000)),
			"status":   "accepted",
			"msisdn":   msisdn,
			"_meta":    meta,
		}
	case "/api/bill/query":
		amount := 80 + rand.Float64()*200
		if fake {
			amount = rand.Float64() * 5
		}
		return map[string]any{
			"msisdn": msisdn,
			"month":  time.Now().Format("2006-01"),
			"amount": fmt.Sprintf("%.2f", amount),
			"_meta":  meta,
		}
	case "/api/user/profile":
		return map[string]any{
			"msisdn": msisdn,
			"level":  []string{"普通", "银卡", "金卡", "钻石"}[rand.IntN(4)],
			"_meta":  meta,
		}
	}
	return map[string]any{"ok": true, "path": r.URL.Path, "_meta": meta}
}
