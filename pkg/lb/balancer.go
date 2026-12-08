package lb

import (
	"math"
	"math/rand/v2"
	"sort"
	"sync"
	"sync/atomic"

	"github.com/zlxzlx2025-netizen/omniroute/pkg/hashx"
)

// 算法名称。
const (
	AlgoP2CEWMA     = "p2c_ewma"
	AlgoMaglev      = "maglev"
	AlgoBoundedHash = "bounded_hash"
	AlgoRoundRobin  = "round_robin"
	AlgoRandom      = "random"
)

// Candidate 是选择过程中被考察过的实例，用于解释"为什么选它"。
type Candidate struct {
	ID       string  `json:"id"`
	Score    float64 `json:"score"`
	EWMAMs   float64 `json:"ewma_ms"`
	Inflight int64   `json:"inflight"`
	Picked   bool    `json:"picked,omitempty"`
}

// Detail 是一次选择的解释信息。
type Detail struct {
	Algo       string      `json:"algo"`
	PoolSize   int         `json:"pool_size"`
	Healthy    int         `json:"healthy"`
	Considered []Candidate `json:"considered,omitempty"`
	Note       string      `json:"note,omitempty"`
}

// Set 是一组候选实例（一个池或一个标签子集），附带一致性哈希所需的缓存。
type Set struct {
	Key       string // 唯一标识（含拓扑版本），用于缓存
	Endpoints []*Endpoint

	rr     atomic.Uint64
	once   sync.Once
	maglev []int32 // Maglev 查找表：槽位 → Endpoints 下标

	ringOnce sync.Once
	ring     []ringPoint
}

type ringPoint struct {
	hash uint32
	idx  int32
}

// Pick 按算法从 Set 中选出一个健康实例。healthy 为 nil 表示都健康。
func Pick(algo string, s *Set, healthy func(*Endpoint) bool, key string) (*Endpoint, Detail) {
	d := Detail{Algo: algo, PoolSize: len(s.Endpoints)}
	if len(s.Endpoints) == 0 {
		d.Note = "候选集合为空"
		return nil, d
	}
	if healthy == nil {
		healthy = func(*Endpoint) bool { return true }
	}
	switch algo {
	case AlgoMaglev:
		return pickMaglev(s, healthy, key, d)
	case AlgoBoundedHash:
		return pickBounded(s, healthy, key, d)
	}

	hs := make([]*Endpoint, 0, len(s.Endpoints))
	for _, e := range s.Endpoints {
		if healthy(e) {
			hs = append(hs, e)
		}
	}
	d.Healthy = len(hs)
	if len(hs) == 0 {
		d.Note = "没有健康实例"
		return nil, d
	}
	switch algo {
	case AlgoRoundRobin:
		e := hs[int(s.rr.Add(1)-1)%len(hs)]
		d.Considered = []Candidate{candidate(e, true)}
		return e, d
	case AlgoRandom:
		e := hs[rand.IntN(len(hs))]
		d.Considered = []Candidate{candidate(e, true)}
		return e, d
	default: // p2c_ewma
		d.Algo = AlgoP2CEWMA
		if len(hs) == 1 {
			d.Considered = []Candidate{candidate(hs[0], true)}
			return hs[0], d
		}
		i := rand.IntN(len(hs))
		j := rand.IntN(len(hs) - 1)
		if j >= i {
			j++
		}
		a, b := hs[i], hs[j]
		pick := a
		if b.Score() < a.Score() {
			pick = b
		}
		d.Considered = []Candidate{candidate(a, pick == a), candidate(b, pick == b)}
		return pick, d
	}
}

func candidate(e *Endpoint, picked bool) Candidate {
	ewma := e.EWMA()
	in := e.Inflight()
	return Candidate{
		ID: e.ID, EWMAMs: round1(ewma), Inflight: in,
		Score: round1(ewma * float64(in+1)), Picked: picked,
	}
}

func round1(f float64) float64 { return math.Round(f*10) / 10 }

// ---------- Maglev 一致性哈希 ----------

const maglevSize = 65537 // 质数，远大于单池实例数

func (s *Set) buildMaglev() {
	n := len(s.Endpoints)
	table := make([]int32, maglevSize)
	for i := range table {
		table[i] = -1
	}
	offsets := make([]uint64, n)
	skips := make([]uint64, n)
	for i, e := range s.Endpoints {
		offsets[i] = uint64(hashx.Murmur3String(e.ID, 0xdead)) % maglevSize
		skips[i] = uint64(hashx.Murmur3String(e.ID, 0xbeef))%(maglevSize-1) + 1
	}
	next := make([]uint64, n)
	filled := 0
	for filled < maglevSize {
		for i := 0; i < n && filled < maglevSize; i++ {
			c := (offsets[i] + next[i]*skips[i]) % maglevSize
			for table[c] >= 0 {
				next[i]++
				c = (offsets[i] + next[i]*skips[i]) % maglevSize
			}
			table[c] = int32(i)
			next[i]++
			filled++
		}
	}
	s.maglev = table
}

func pickMaglev(s *Set, healthy func(*Endpoint) bool, key string, d Detail) (*Endpoint, Detail) {
	s.once.Do(s.buildMaglev)
	h := uint64(hashx.Murmur3String(key, 0x5eed))
	slot := h % maglevSize
	// 命中实例不健康时，沿查找表往后探测，只有不健康实例上的键会被迁移。
	for probe := uint64(0); probe < 64; probe++ {
		e := s.Endpoints[s.maglev[(slot+probe*7919)%maglevSize]]
		if healthy(e) {
			d.Considered = []Candidate{candidate(e, true)}
			if probe > 0 {
				d.Note = "首选实例不健康，已顺延"
			}
			d.Healthy = -1
			return e, d
		}
	}
	d.Note = "附近槽位均不健康"
	return nil, d
}

// ---------- 带负载上限的一致性哈希 ----------

const (
	virtualNodes = 64
	loadFactor   = 1.25
)

func (s *Set) buildRing() {
	pts := make([]ringPoint, 0, len(s.Endpoints)*virtualNodes)
	for i, e := range s.Endpoints {
		for v := 0; v < virtualNodes; v++ {
			pts = append(pts, ringPoint{hash: hashx.Murmur3String(e.ID, uint32(v)), idx: int32(i)})
		}
	}
	sort.Slice(pts, func(a, b int) bool { return pts[a].hash < pts[b].hash })
	s.ring = pts
}

func pickBounded(s *Set, healthy func(*Endpoint) bool, key string, d Detail) (*Endpoint, Detail) {
	s.ringOnce.Do(s.buildRing)
	var total int64
	nHealthy := 0
	for _, e := range s.Endpoints {
		if healthy(e) {
			total += e.Inflight()
			nHealthy++
		}
	}
	d.Healthy = nHealthy
	if nHealthy == 0 {
		d.Note = "没有健康实例"
		return nil, d
	}
	bound := int64(math.Ceil(loadFactor * float64(total+1) / float64(nHealthy)))
	h := hashx.Murmur3String(key, 0x5eed)
	start := sort.Search(len(s.ring), func(i int) bool { return s.ring[i].hash >= h })
	for k := 0; k < len(s.ring); k++ {
		e := s.Endpoints[s.ring[(start+k)%len(s.ring)].idx]
		if !healthy(e) {
			continue
		}
		if e.Inflight() < bound {
			d.Considered = []Candidate{candidate(e, true)}
			if k > 0 {
				d.Note = "首选实例负载超过上限，已顺延"
			}
			return e, d
		}
	}
	return nil, d
}
