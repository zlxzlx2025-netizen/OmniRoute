package control

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/zlxzlx2025-netizen/omniroute/pkg/config"
	"github.com/zlxzlx2025-netizen/omniroute/pkg/decision"
)

const maxHistory = 100

// Store 管理配置快照的版本历史，并在变化时通知订阅者（网关）。
type Store struct {
	mu       sync.RWMutex
	cur      *config.Snapshot
	history  []*config.Snapshot
	topology config.Topology
	path     string

	subMu sync.Mutex
	subs  map[chan storeEvent]struct{}
}

type storeEvent struct {
	kind string // config / topology
	data any
}

type persisted struct {
	Current *config.Snapshot   `json:"current"`
	History []*config.Snapshot `json:"history"`
}

// NewStore 优先从数据目录恢复上次的状态，否则从配置目录加载初始配置。
func NewStore(configDir, dataDir string) (*Store, error) {
	s := &Store{subs: map[chan storeEvent]struct{}{}}
	if dataDir != "" {
		_ = os.MkdirAll(dataDir, 0o755)
		s.path = filepath.Join(dataDir, "control-state.json")
		var p persisted
		if b, err := os.ReadFile(s.path); err == nil && json.Unmarshal(b, &p) == nil && p.Current != nil {
			s.cur, s.history = p.Current, p.History
			return s, nil
		}
	}
	snap, err := config.LoadDir(configDir)
	if err != nil {
		return nil, err
	}
	if _, errs := decision.New(snap); len(errs) > 0 {
		return nil, fmt.Errorf("初始配置有误：%s", errs[0].Error)
	}
	s.cur = snap
	s.history = []*config.Snapshot{snap}
	s.persist()
	return s, nil
}

// Current 返回当前配置（只读，调用方不得修改）。
func (s *Store) Current() *config.Snapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cur
}

// Mutate 在当前配置的副本上执行修改，校验通过后生成新版本。
func (s *Store) Mutate(comment string, fn func(*config.Snapshot) error) (*config.Snapshot, error) {
	s.mu.Lock()
	next := s.cur.Clone()
	if err := fn(next); err != nil {
		s.mu.Unlock()
		return nil, err
	}
	if _, errs := decision.New(next); len(errs) > 0 {
		s.mu.Unlock()
		msgs := make([]string, len(errs))
		for i, e := range errs {
			msgs[i] = e.Error
		}
		return nil, fmt.Errorf("%s", strings.Join(msgs, "；"))
	}
	next.Version = s.latestVersion() + 1
	next.UpdatedAt = time.Now()
	next.Comment = comment
	s.cur = next
	s.history = append(s.history, next)
	if len(s.history) > maxHistory {
		s.history = s.history[len(s.history)-maxHistory:]
	}
	s.persist()
	s.mu.Unlock()
	s.notify(storeEvent{"config", next})
	return next, nil
}

// Rollback 回滚到历史版本（生成一个内容相同的新版本，历史可追溯）。
func (s *Store) Rollback(version int) (*config.Snapshot, error) {
	s.mu.RLock()
	var target *config.Snapshot
	for _, h := range s.history {
		if h.Version == version {
			target = h
		}
	}
	s.mu.RUnlock()
	if target == nil {
		return nil, fmt.Errorf("版本 %d 不存在", version)
	}
	return s.Mutate(fmt.Sprintf("回滚到版本 %d", version), func(next *config.Snapshot) error {
		cp := target.Clone()
		next.Fields, next.Rules, next.Datasets = cp.Fields, cp.Rules, cp.Datasets
		return nil
	})
}

// VersionInfo 是版本列表中的一行。
type VersionInfo struct {
	Version   int       `json:"version"`
	UpdatedAt time.Time `json:"updated_at"`
	Comment   string    `json:"comment"`
	Rules     int       `json:"rules"`
	Current   bool      `json:"current"`
}

// Versions 返回版本历史（新的在前）。
func (s *Store) Versions() []VersionInfo {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]VersionInfo, 0, len(s.history))
	for i := len(s.history) - 1; i >= 0; i-- {
		h := s.history[i]
		out = append(out, VersionInfo{Version: h.Version, UpdatedAt: h.UpdatedAt, Comment: h.Comment, Rules: len(h.Rules), Current: h.Version == s.cur.Version})
	}
	return out
}

// Version 返回指定版本的完整内容。
func (s *Store) Version(v int) (*config.Snapshot, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, h := range s.history {
		if h.Version == v {
			return h, true
		}
	}
	return nil, false
}

func (s *Store) latestVersion() int {
	v := s.cur.Version
	for _, h := range s.history {
		if h.Version > v {
			v = h.Version
		}
	}
	return v
}

// SetTopology 更新实例拓扑，版本变化时通知订阅者。
func (s *Store) SetTopology(t config.Topology) bool {
	s.mu.Lock()
	changed := t.Version != s.topology.Version || len(t.Instances) != len(s.topology.Instances)
	if changed {
		s.topology = t
	}
	s.mu.Unlock()
	if changed {
		s.notify(storeEvent{"topology", t})
	}
	return changed
}

// Topology 返回当前拓扑。
func (s *Store) Topology() config.Topology {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.topology
}

func (s *Store) persist() {
	if s.path == "" {
		return
	}
	b, err := json.MarshalIndent(persisted{Current: s.cur, History: s.history}, "", "  ")
	if err != nil {
		return
	}
	tmp := s.path + ".tmp"
	if os.WriteFile(tmp, b, 0o644) == nil {
		_ = os.Rename(tmp, s.path)
	}
}

func (s *Store) subscribe() chan storeEvent {
	ch := make(chan storeEvent, 16)
	s.subMu.Lock()
	s.subs[ch] = struct{}{}
	s.subMu.Unlock()
	return ch
}

func (s *Store) unsubscribe(ch chan storeEvent) {
	s.subMu.Lock()
	delete(s.subs, ch)
	s.subMu.Unlock()
}

func (s *Store) notify(e storeEvent) {
	s.subMu.Lock()
	defer s.subMu.Unlock()
	for ch := range s.subs {
		select {
		case ch <- e:
		default:
		}
	}
}
