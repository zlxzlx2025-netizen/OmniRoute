package control

import (
	"testing"

	"github.com/zlxzlx2025-netizen/omniroute/pkg/config"
)

// 仓库自带的配置必须能通过校验。
func TestShippedConfigsAreValid(t *testing.T) {
	s, err := NewStore("../../configs", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Current().Rules) == 0 || len(s.Current().Datasets) == 0 {
		t.Fatal("configs are empty")
	}
}

func TestMutateValidatesAndRollback(t *testing.T) {
	s, err := NewStore("../../configs", "")
	if err != nil {
		t.Fatal(err)
	}
	v1 := s.Current().Version

	// 非法规则被拒绝，版本不变
	_, err = s.Mutate("bad", func(c *config.Snapshot) error {
		c.Rules = append(c.Rules, config.Rule{ID: "x", Kind: "route", Match: "city ==", Action: config.Action{Target: &config.Target{Pool: "default"}}})
		return nil
	})
	if err == nil || s.Current().Version != v1 {
		t.Fatal("invalid rule should be rejected")
	}

	// 合法修改生成新版本
	snap, err := s.Mutate("disable default", func(c *config.Snapshot) error {
		for i := range c.Rules {
			if c.Rules[i].ID == "vip-guarantee" {
				c.Rules[i].Enabled = false
			}
		}
		return nil
	})
	if err != nil || snap.Version != v1+1 {
		t.Fatalf("mutate failed: %v", err)
	}

	// 回滚生成内容相同的新版本
	rb, err := s.Rollback(v1)
	if err != nil || rb.Version != v1+2 {
		t.Fatalf("rollback failed: %v", err)
	}
	for _, r := range rb.Rules {
		if r.ID == "vip-guarantee" && !r.Enabled {
			t.Fatal("rollback did not restore rule")
		}
	}
	if len(s.Versions()) != 3 {
		t.Fatalf("versions=%d", len(s.Versions()))
	}
}
