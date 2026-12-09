package control

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/zlxzlx2025-netizen/omniroute/internal/httpx"
	"github.com/zlxzlx2025-netizen/omniroute/pkg/config"
)

// Scenario 是一个演示剧本。动作由前端按步骤执行，控制面负责提供剧本和同步当前进度。
type Scenario struct {
	ID      string          `json:"id"`
	Order   int             `json:"order"`
	Title   string          `json:"title"`
	Summary string          `json:"summary"`
	Steps   json.RawMessage `json:"steps"`
}

// ScenarioState 是当前演示进度，监控大屏据此显示剧本进度和聚焦面板。
type ScenarioState struct {
	ScenarioID string   `json:"scenario_id"`
	Title      string   `json:"title"`
	Step       int      `json:"step"`
	Total      int      `json:"total"`
	Say        string   `json:"say"`
	Focus      []string `json:"focus"`
	UpdatedAt  int64    `json:"updated_at"`
}

type demoState struct {
	mu    sync.Mutex
	state ScenarioState
}

func (s *Server) loadScenarios() []Scenario {
	files, _ := filepath.Glob(filepath.Join(s.opts.ConfigDir, "scenarios", "*.json"))
	var out []Scenario
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		var sc Scenario
		if json.Unmarshal(b, &sc) == nil && sc.ID != "" {
			out = append(out, sc)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Order < out[j].Order })
	return out
}

func (s *Server) registerDemoRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/scenarios", func(w http.ResponseWriter, r *http.Request) {
		out := s.loadScenarios()
		if out == nil {
			out = []Scenario{}
		}
		httpx.JSON(w, 200, out)
	})
	mux.HandleFunc("GET /api/scenario-state", func(w http.ResponseWriter, r *http.Request) {
		s.demo.mu.Lock()
		defer s.demo.mu.Unlock()
		httpx.JSON(w, 200, s.demo.state)
	})
	mux.HandleFunc("POST /api/scenario-state", func(w http.ResponseWriter, r *http.Request) {
		var st ScenarioState
		if err := httpx.Decode(r, &st); err != nil {
			httpx.Error(w, 400, "%v", err)
			return
		}
		st.UpdatedAt = time.Now().UnixMilli()
		s.demo.mu.Lock()
		s.demo.state = st
		s.demo.mu.Unlock()
		data := map[string]any{"scenario_id": st.ScenarioID, "step": st.Step, "total": st.Total, "focus": st.Focus, "say": st.Say}
		title := st.Title
		if st.Say != "" {
			title = st.Title + "：" + st.Say
		}
		s.event("scenario_step", "info", title, data)
		httpx.JSON(w, 200, st)
	})
	mux.HandleFunc("POST /api/demo/reset", s.resetDemo)
}

// resetDemo 恢复现场：配置恢复为初始配置，故障全部恢复，实例数与背景流量恢复默认。
func (s *Server) resetDemo(w http.ResponseWriter, r *http.Request) {
	initial, err := config.LoadDir(s.opts.ConfigDir)
	if err != nil {
		httpx.Error(w, 500, "%v", err)
		return
	}
	snap, err := s.store.Mutate("恢复现场", func(c *config.Snapshot) error {
		c.Fields, c.Rules, c.Datasets, c.Releases = initial.Fields, initial.Rules, initial.Datasets, initial.Releases
		return nil
	})
	if err != nil {
		httpx.Error(w, 400, "%v", err)
		return
	}
	client := &http.Client{Timeout: 10 * time.Second}
	post := func(url, body string) {
		resp, err := client.Post(url, "application/json", bytes.NewBufferString(body))
		if err == nil {
			resp.Body.Close()
		}
	}
	post(s.opts.SimURL+"/api/faults/reset", "{}")
	var topo struct {
		Pools []struct {
			Name  string `json:"name"`
			Count int    `json:"count"`
		}
	}
	if b, err := os.ReadFile(filepath.Join(s.opts.ConfigDir, "topology.json")); err == nil && json.Unmarshal(b, &topo) == nil {
		cur := map[string]int{}
		for _, in := range s.store.Topology().Instances {
			cur[in.Pool]++
		}
		for _, p := range topo.Pools {
			if cur[p.Name] != p.Count {
				b, _ := json.Marshal(map[string]any{"pool": p.Name, "count": p.Count})
				post(s.opts.SimURL+"/api/scale", string(b))
			}
		}
	}
	req, _ := http.NewRequest(http.MethodPut, s.opts.LoadgenURL+"/api/loadgen", bytes.NewBufferString(`{"reset":true}`))
	req.Header.Set("Content-Type", "application/json")
	if resp, err := client.Do(req); err == nil {
		resp.Body.Close()
	}
	s.demo.mu.Lock()
	s.demo.state = ScenarioState{}
	s.demo.mu.Unlock()
	s.event("demo_reset", "success", "现场已恢复：配置、故障、实例数和背景流量均已恢复默认", map[string]any{"version": snap.Version})
	httpx.JSON(w, 200, map[string]any{"version": snap.Version})
}
