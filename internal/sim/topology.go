// Package sim 是模拟集群：在一个进程里运行 2000 个监听真实端口的应用实例，
// 以及主库、从库、影子库组成的模拟数据库，并支持故障注入。
package sim

import (
	"fmt"
	"math/rand/v2"

	"github.com/zlxzlx2025-netizen/omniroute/pkg/config"
)

// TopologySpec 是 configs/topology.json 的格式。
type TopologySpec struct {
	Host     string     `json:"host"`
	BasePort int        `json:"base_port"`
	Pools    []PoolSpec `json:"pools"`
	DB       []DBSpec   `json:"db"`
}

// PoolSpec 描述一个实例池。
type PoolSpec struct {
	Name        string   `json:"name"`
	Description string   `json:"description,omitempty"`
	Count       int      `json:"count"`
	Zones       []string `json:"zones"`
	Versions    []string `json:"versions"`
	Machines    []string `json:"machines"`
	LatencyMs   [2]int   `json:"latency_ms"`          // 正常处理耗时区间
	Capacity    int      `json:"capacity"`            // 超过该并发后延迟按比例上升
	TarpitMs    [2]int   `json:"tarpit_ms,omitempty"` // 蜜罐：额外拖慢
	Fake        bool     `json:"fake,omitempty"`      // 返回假数据
}

// DBSpec 描述一个数据库节点。
type DBSpec struct {
	Name      string `json:"name"`
	Role      string `json:"role"` // primary / replica / shadow
	LatencyMs [2]int `json:"latency_ms"`
}

// Generate 按池配置生成实例列表，实例 ID 形如 default-az1-0412。
func (t *TopologySpec) Generate() []config.Instance {
	host := t.Host
	if host == "" {
		host = "127.0.0.1"
	}
	port := t.BasePort
	var out []config.Instance
	for i := range t.Pools {
		p := &t.Pools[i]
		for k := 0; k < p.Count; k++ {
			out = append(out, makeInstance(p, k, host, port))
			port++
		}
	}
	return out
}

// makeInstance 生成池中第 idx 个实例（从 0 开始）。
func makeInstance(p *PoolSpec, idx int, host string, port int) config.Instance {
	zone := pick(p.Zones, idx, "az1")
	return config.Instance{
		ID:      fmt.Sprintf("%s-%s-%04d", p.Name, zone, idx+1),
		Addr:    fmt.Sprintf("%s:%d", host, port),
		Pool:    p.Name,
		Zone:    zone,
		Version: pick(p.Versions, idx/len(orDefault(p.Zones)), "v1"),
		Machine: pick(p.Machines, idx/7, "c6.large"),
	}
}

func pick(xs []string, i int, def string) string {
	if len(xs) == 0 {
		return def
	}
	return xs[i%len(xs)]
}

func orDefault(xs []string) []string {
	if len(xs) == 0 {
		return []string{""}
	}
	return xs
}

func between(r [2]int) float64 {
	lo, hi := r[0], r[1]
	if hi <= lo {
		return float64(lo)
	}
	return float64(lo) + rand.Float64()*float64(hi-lo)
}
