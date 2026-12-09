// Package resilience 提供弹性组件：令牌桶限流、重试预算。
package resilience

import (
	"sync"
	"time"
)

// TokenBucket 是线程安全的令牌桶。
type TokenBucket struct {
	mu     sync.Mutex
	rate   float64 // 每秒补充的令牌数
	burst  float64
	tokens float64
	last   time.Time
}

// NewTokenBucket 创建令牌桶，初始为满。
func NewTokenBucket(qps float64, burst int) *TokenBucket {
	if burst < 1 {
		burst = 1
	}
	return &TokenBucket{rate: qps, burst: float64(burst), tokens: float64(burst), last: time.Now()}
}

// Configure 在规则参数变化时更新速率，保留当前令牌。
func (b *TokenBucket) Configure(qps float64, burst int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if burst < 1 {
		burst = 1
	}
	b.rate, b.burst = qps, float64(burst)
	if b.tokens > b.burst {
		b.tokens = b.burst
	}
}

// Allow 尝试取一个令牌。
func (b *TokenBucket) Allow() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	now := time.Now()
	b.tokens += now.Sub(b.last).Seconds() * b.rate
	if b.tokens > b.burst {
		b.tokens = b.burst
	}
	b.last = now
	if b.tokens >= 1 {
		b.tokens--
		return true
	}
	return false
}

// RetryBudget 限制重试量不超过正常请求量的一定比例，防止下游变慢时重试放大成雪崩。
// 统计窗口为最近 10 秒，按秒分桶。
type RetryBudget struct {
	mu       sync.Mutex
	requests [10]int
	retries  [10]int
	sec      [10]int64
	minPerS  int
}

// NewRetryBudget 创建重试预算，minPerSecond 是低流量时允许的最少重试次数。
func NewRetryBudget(minPerSecond int) *RetryBudget {
	return &RetryBudget{minPerS: minPerSecond}
}

func (r *RetryBudget) slot(now int64) int {
	i := int(now % 10)
	if r.sec[i] != now {
		r.sec[i] = now
		r.requests[i], r.retries[i] = 0, 0
	}
	return i
}

// OnRequest 记录一次首发请求。
func (r *RetryBudget) OnRequest() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.requests[r.slot(time.Now().Unix())]++
}

// TryRetry 判断预算是否允许一次重试；允许则计入。
func (r *RetryBudget) TryRetry(ratio float64) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now().Unix()
	i := r.slot(now)
	var reqs, rets int
	for k := 0; k < 10; k++ {
		if now-r.sec[k] < 10 {
			reqs += r.requests[k]
			rets += r.retries[k]
		}
	}
	limit := int(float64(reqs)*ratio) + r.minPerS*10
	if rets >= limit {
		return false
	}
	r.retries[i]++
	return true
}
