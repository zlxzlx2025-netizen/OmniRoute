// Package config 定义 OmniRoute 的配置模型：字段提取、规则、数据集、实例拓扑。
// 控制面负责管理和版本化，网关和其他组件只读使用。
package config

import (
	"time"

	"github.com/zlxzlx2025-netizen/omniroute/pkg/dataset"
)

// 规则类型。
const (
	KindRoute    = "route"    // 路由型：决定目标，按优先级命中第一条即停止
	KindModifier = "modifier" // 修饰型：叠加生效（打标签、镜像、故障注入、限流……）
)

// Snapshot 是某一版本的完整配置。
type Snapshot struct {
	Version   int            `json:"version"`
	UpdatedAt time.Time      `json:"updated_at"`
	Comment   string         `json:"comment,omitempty"`
	Fields    []Field        `json:"fields"`
	Rules     []Rule         `json:"rules"`
	Datasets  []dataset.Spec `json:"datasets"`
}

// Field 定义请求上下文中的一个字段如何提取。
type Field struct {
	Name        string   `json:"name"`
	Description string   `json:"description,omitempty"`
	From        []string `json:"from,omitempty"`      // 按顺序尝试的来源，如 header:X-MSISDN、jwt:phone、body:order.msisdn
	Normalize   string   `json:"normalize,omitempty"` // msisdn_cn / lower / upper / trim
	Default     string   `json:"default,omitempty"`
	Type        string   `json:"type,omitempty"` // string（默认）/ bool / number
	Derive      *Derive  `json:"derive,omitempty"`
	Sensitive   bool     `json:"sensitive,omitempty"` // 敏感字段：追踪里只出现脱敏值
}

// Derive 表示通过数据集派生字段，如用号码查号段表得到地市。
type Derive struct {
	Dataset string `json:"dataset"`
	Key     string `json:"key"`  // 作为查询键的字段名
	Attr    string `json:"attr"` // 取哪个属性
}

// Rule 是一条路由规则。
type Rule struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	Description string     `json:"description,omitempty"`
	Kind        string     `json:"kind"`
	Priority    int        `json:"priority"`
	Enabled     bool       `json:"enabled"`
	Match       string     `json:"match"`
	Action      Action     `json:"action"`
	Policy      *Policy    `json:"policy,omitempty"`
	Fallback    *Target    `json:"fallback,omitempty"`
	Owner       string     `json:"owner,omitempty"`
	Tags        []string   `json:"tags,omitempty"` // 分类标签，用于界面筛选
	ExpiresAt   *time.Time `json:"expires_at,omitempty"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

// Expired 判断临时规则是否已过期。
func (r *Rule) Expired(now time.Time) bool {
	return r.ExpiresAt != nil && now.After(*r.ExpiresAt)
}

// Action 是规则命中后的动作。
type Action struct {
	Target    *Target    `json:"target,omitempty"`
	LB        string     `json:"lb,omitempty"`       // p2c_ewma / maglev / bounded_hash / round_robin / random
	HashKey   string     `json:"hash_key,omitempty"` // 一致性哈希使用的字段名
	Lane      string     `json:"lane,omitempty"`
	Tags      []string   `json:"tags,omitempty"`
	Skip      []string   `json:"skip,omitempty"` // ratelimit / fault / mirror / canary
	Reject    *Reject    `json:"reject,omitempty"`
	Fault     *Fault     `json:"fault,omitempty"`
	Mirror    *Mirror    `json:"mirror,omitempty"`
	RateLimit *RateLimit `json:"ratelimit,omitempty"`
}

// Target 是目标选择器。四种方式任选其一。
type Target struct {
	Pool     string   `json:"pool,omitempty"`     // 按池
	Selector string   `json:"selector,omitempty"` // 按标签表达式，如 zone == 'az1' && version == 'v2'
	Instance string   `json:"instance,omitempty"` // 指定实例
	Dynamic  *Dynamic `json:"dynamic,omitempty"`  // 从映射表动态计算
}

// Dynamic 通过映射表把字段值换算成实例 ID（如会话 → 节点）。
type Dynamic struct {
	Dataset string `json:"dataset"`
	Key     string `json:"key"`
	Attr    string `json:"attr"`
}

// Reject 直接返回响应。
type Reject struct {
	Status int    `json:"status"`
	Body   string `json:"body,omitempty"`
}

// Fault 是网关侧故障注入。
type Fault struct {
	DelayMs     int     `json:"delay_ms,omitempty"`
	AbortStatus int     `json:"abort_status,omitempty"`
	Percent     float64 `json:"percent,omitempty"` // 0–100，缺省 100
}

// Mirror 把请求异步复制一份发往另一个池，丢弃响应。
type Mirror struct {
	Pool    string  `json:"pool"`
	Percent float64 `json:"percent,omitempty"`
}

// RateLimit 是令牌桶限流。
type RateLimit struct {
	QPS   float64 `json:"qps"`
	Burst int     `json:"burst,omitempty"`
}

// Policy 是弹性策略。
type Policy struct {
	TimeoutMs int    `json:"timeout_ms,omitempty"`
	Retry     *Retry `json:"retry,omitempty"`
	Hedge     *Hedge `json:"hedge,omitempty"`
}

// Retry 是重试策略。
type Retry struct {
	Max    int     `json:"max"`
	Budget float64 `json:"budget,omitempty"` // 重试量占正常请求量的上限比例
	On5xx  bool    `json:"on_5xx,omitempty"` // 5xx 是否重试（缺省只对读请求重试）
}

// Hedge 是对冲请求：等待超过 AfterMs 仍未返回，就并发向另一实例再发一次。
type Hedge struct {
	AfterMs int `json:"after_ms"`
}

// Instance 是一个后端应用实例。
type Instance struct {
	ID      string `json:"id"`
	Addr    string `json:"addr"`
	Pool    string `json:"pool"`
	Zone    string `json:"zone"`
	Version string `json:"version"`
	Machine string `json:"machine"`
}

// Labels 返回实例标签，供标签选择器求值。
func (i *Instance) Labels() map[string]any {
	return map[string]any{
		"id": i.ID, "pool": i.Pool, "zone": i.Zone, "version": i.Version, "machine": i.Machine,
	}
}

// Topology 是实例拓扑（相当于注册中心的视图）。
type Topology struct {
	Version   int        `json:"version"`
	Instances []Instance `json:"instances"`
}
