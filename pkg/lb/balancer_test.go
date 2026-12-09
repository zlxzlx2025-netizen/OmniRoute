package lb

import (
	"fmt"
	"testing"
	"time"

	"github.com/zlxzlx2025-netizen/omniroute/pkg/config"
)

func makeSet(n int) *Set {
	s := &Set{Key: "test"}
	for i := 0; i < n; i++ {
		s.Endpoints = append(s.Endpoints, NewEndpoint(config.Instance{ID: fmt.Sprintf("e%04d", i)}))
	}
	return s
}

func TestP2CAvoidsSlowEndpoint(t *testing.T) {
	s := makeSet(10)
	slow := s.Endpoints[3]
	slow.Begin()
	slow.End(500*time.Millisecond, true) // 变慢
	for _, e := range s.Endpoints {
		if e != slow {
			e.Begin()
			e.End(10*time.Millisecond, true)
		}
	}
	hits := 0
	for i := 0; i < 10000; i++ {
		e, d := Pick(AlgoP2CEWMA, s, nil, "")
		if len(d.Considered) != 2 {
			t.Fatal("p2c should consider two candidates")
		}
		if e == slow {
			hits++
		}
	}
	if hits > 0 {
		t.Fatalf("slow endpoint picked %d times", hits)
	}
}

func TestMaglevStableAndMinimalDisruption(t *testing.T) {
	s := makeSet(100)
	keys := make([]string, 5000)
	before := map[string]string{}
	for i := range keys {
		keys[i] = fmt.Sprintf("1390000%04d", i)
		e, _ := Pick(AlgoMaglev, s, nil, keys[i])
		before[keys[i]] = e.ID
	}
	// 同一个键总是落在同一个实例
	for _, k := range keys[:100] {
		if e, _ := Pick(AlgoMaglev, s, nil, k); e.ID != before[k] {
			t.Fatal("maglev not stable")
		}
	}
	// 摘除一个实例，只有原本落在它上面的键会迁移
	down := s.Endpoints[42]
	healthy := func(e *Endpoint) bool { return e != down }
	moved := 0
	for _, k := range keys {
		e, _ := Pick(AlgoMaglev, s, healthy, k)
		if e == down {
			t.Fatal("picked unhealthy endpoint")
		}
		if e.ID != before[k] {
			if before[k] != down.ID {
				t.Fatalf("key %s moved although its endpoint is healthy", k)
			}
			moved++
		}
	}
	if moved == 0 || moved > 150 {
		t.Fatalf("moved=%d, expected about 50", moved)
	}
}

func TestBoundedHashRespectsLoadBound(t *testing.T) {
	s := makeSet(10)
	// 热点键对应的实例负载很高
	first, _ := Pick(AlgoBoundedHash, s, nil, "hot")
	for i := 0; i < 100; i++ {
		first.Begin()
	}
	e, d := Pick(AlgoBoundedHash, s, nil, "hot")
	if e == first {
		t.Fatalf("overloaded endpoint should be skipped: %+v", d)
	}
}

func TestEjectionAfterConsecutiveFailures(t *testing.T) {
	e := NewEndpoint(config.Instance{ID: "x"})
	for i := 0; i < ejectAfterConsecutive; i++ {
		e.Begin()
		e.End(time.Millisecond, false)
	}
	if !e.Ejected(time.Now()) {
		t.Fatal("should be ejected")
	}
	if e.Ejected(time.Now().Add(baseEjection + time.Second)) {
		t.Fatal("should recover after ejection period")
	}
}

func TestRoundRobin(t *testing.T) {
	s := makeSet(3)
	seen := map[string]int{}
	for i := 0; i < 30; i++ {
		e, _ := Pick(AlgoRoundRobin, s, nil, "")
		seen[e.ID]++
	}
	for _, c := range seen {
		if c != 10 {
			t.Fatalf("round robin uneven: %v", seen)
		}
	}
}
