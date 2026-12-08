// Package dataset 实现规则可以引用的数据集：名单、加盐哈希名单、映射表、号段表。
// 数据集与规则分开管理、单独热更新，规则里用 `x in ds.名称` 引用。
package dataset

import (
	"fmt"
	"sort"
	"strings"

	"github.com/zlxzlx2025-netizen/omniroute/pkg/hashx"
)

// 数据集类型。
const (
	TypeSet       = "set"        // 明文名单
	TypeHashedSet = "hashed_set" // 加盐哈希名单（敏感号码）
	TypeMap       = "map"        // 键 → 属性
	TypePrefix    = "prefix"     // 前缀 → 属性（号段表，最长前缀匹配）
)

// Spec 是数据集的配置形式。
type Spec struct {
	Name        string                       `json:"name"`
	Type        string                       `json:"type"`
	Description string                       `json:"description,omitempty"`
	Salt        string                       `json:"salt,omitempty"`
	Items       []string                     `json:"items,omitempty"`
	Entries     map[string]map[string]string `json:"entries,omitempty"`
}

// Size 返回条目数。
func (s Spec) Size() int {
	if s.Type == TypeSet || s.Type == TypeHashedSet {
		return len(s.Items)
	}
	return len(s.Entries)
}

// Dataset 是编译后的数据集，可直接用于表达式的 `in` 运算。
type Dataset interface {
	Contains(v string) bool
	// Lookup 返回键对应的属性；名单类型只返回是否存在。
	Lookup(key string) (map[string]string, bool)
	Size() int
}

// Build 把配置编译成数据集。
func Build(s Spec) (Dataset, error) {
	switch s.Type {
	case TypeSet:
		m := make(map[string]struct{}, len(s.Items))
		for _, it := range s.Items {
			m[strings.TrimSpace(it)] = struct{}{}
		}
		return setDS(m), nil
	case TypeHashedSet:
		if s.Salt == "" {
			return nil, fmt.Errorf("数据集 %s：hashed_set 必须配置 salt", s.Name)
		}
		m := make(map[string]struct{}, len(s.Items))
		for _, it := range s.Items {
			m[strings.ToLower(strings.TrimSpace(it))] = struct{}{}
		}
		return &hashedSetDS{salt: s.Salt, hashes: m}, nil
	case TypeMap:
		return mapDS(copyEntries(s.Entries)), nil
	case TypePrefix:
		p := &prefixDS{entries: copyEntries(s.Entries)}
		for k := range p.entries {
			p.lengths = appendUnique(p.lengths, len(k))
		}
		sort.Sort(sort.Reverse(sort.IntSlice(p.lengths)))
		return p, nil
	}
	return nil, fmt.Errorf("数据集 %s：未知类型 %q", s.Name, s.Type)
}

type setDS map[string]struct{}

func (s setDS) Contains(v string) bool { _, ok := s[v]; return ok }
func (s setDS) Lookup(k string) (map[string]string, bool) {
	return nil, s.Contains(k)
}
func (s setDS) Size() int { return len(s) }

type hashedSetDS struct {
	salt   string
	hashes map[string]struct{}
}

func (h *hashedSetDS) Contains(v string) bool {
	if v == "" {
		return false
	}
	_, ok := h.hashes[hashx.SaltedSHA256(h.salt, v)]
	return ok
}
func (h *hashedSetDS) Lookup(k string) (map[string]string, bool) { return nil, h.Contains(k) }
func (h *hashedSetDS) Size() int                                 { return len(h.hashes) }

type mapDS map[string]map[string]string

func (m mapDS) Contains(v string) bool { _, ok := m[v]; return ok }
func (m mapDS) Lookup(k string) (map[string]string, bool) {
	v, ok := m[k]
	return v, ok
}
func (m mapDS) Size() int { return len(m) }

type prefixDS struct {
	entries map[string]map[string]string
	lengths []int // 降序，用于最长前缀匹配
}

func (p *prefixDS) Lookup(k string) (map[string]string, bool) {
	for _, l := range p.lengths {
		if l <= len(k) {
			if v, ok := p.entries[k[:l]]; ok {
				return v, true
			}
		}
	}
	return nil, false
}
func (p *prefixDS) Contains(v string) bool { _, ok := p.Lookup(v); return ok }
func (p *prefixDS) Size() int              { return len(p.entries) }

func copyEntries(in map[string]map[string]string) map[string]map[string]string {
	out := make(map[string]map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func appendUnique(xs []int, v int) []int {
	for _, x := range xs {
		if x == v {
			return xs
		}
	}
	return append(xs, v)
}
