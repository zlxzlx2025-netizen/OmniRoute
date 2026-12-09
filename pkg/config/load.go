package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/zlxzlx2025-netizen/omniroute/pkg/dataset"
)

// LoadDir 从配置目录加载初始配置：
//
//	fields.json        字段提取定义
//	rules.json         规则列表
//	datasets/*.json    每个文件一个数据集
func LoadDir(dir string) (*Snapshot, error) {
	s := &Snapshot{Version: 1, UpdatedAt: time.Now(), Comment: "初始配置"}
	if err := readJSON(filepath.Join(dir, "fields.json"), &s.Fields); err != nil {
		return nil, err
	}
	if err := readJSON(filepath.Join(dir, "rules.json"), &s.Rules); err != nil {
		return nil, err
	}
	if _, err := os.Stat(filepath.Join(dir, "releases.json")); err == nil {
		if err := readJSON(filepath.Join(dir, "releases.json"), &s.Releases); err != nil {
			return nil, err
		}
	}
	files, _ := filepath.Glob(filepath.Join(dir, "datasets", "*.json"))
	sort.Strings(files)
	for _, f := range files {
		var d dataset.Spec
		if err := readJSON(f, &d); err != nil {
			return nil, err
		}
		s.Datasets = append(s.Datasets, d)
	}
	for i := range s.Rules {
		if s.Rules[i].UpdatedAt.IsZero() {
			s.Rules[i].UpdatedAt = s.UpdatedAt
		}
	}
	return s, nil
}

// ReadJSON 读取 JSON 文件到 v。
func ReadJSON(path string, v any) error { return readJSON(path, v) }

func readJSON(path string, v any) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("读取 %s 失败：%w", path, err)
	}
	if err := json.Unmarshal(b, v); err != nil {
		return fmt.Errorf("解析 %s 失败：%w", path, err)
	}
	return nil
}

// Clone 深拷贝快照（通过 JSON 往返，配置体量小，足够简单可靠）。
func (s *Snapshot) Clone() *Snapshot {
	b, _ := json.Marshal(s)
	var out Snapshot
	_ = json.Unmarshal(b, &out)
	return &out
}
