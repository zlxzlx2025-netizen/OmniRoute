// Package trace 定义追踪段与事件的数据格式，并提供批量上报客户端。
package trace

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

// 层级。
const (
	LayerClient  = "client"
	LayerGateway = "gateway"
	LayerApp     = "app"
	LayerDB      = "db"
)

// Span 是一个追踪段。
type Span struct {
	TraceID    string            `json:"trace_id"`
	SpanID     string            `json:"span_id"`
	ParentID   string            `json:"parent_id,omitempty"`
	Sampled    bool              `json:"sampled,omitempty"`
	Hero       bool              `json:"hero,omitempty"` // 讲解者在仿真页发起的"主角请求"
	Layer      string            `json:"layer"`
	Component  string            `json:"component"`
	Instance   string            `json:"instance,omitempty"`
	Pool       string            `json:"pool,omitempty"`
	StartMs    int64             `json:"start_ms"`
	DurationMs float64           `json:"duration_ms"`
	Status     string            `json:"status"` // ok / error / timeout / rejected / ratelimited
	Code       int               `json:"code,omitempty"`
	Attrs      map[string]string `json:"attrs,omitempty"`
	Detail     json.RawMessage   `json:"detail,omitempty"` // 网关段的完整决策过程（仅抽样请求）
}

// Event 是平台事件（规则发布、回滚、故障注入、熔断、剧本步骤……）。
type Event struct {
	TS     int64          `json:"ts"`
	Type   string         `json:"type"`
	Level  string         `json:"level,omitempty"` // info / warn / error / success
	Title  string         `json:"title"`
	Source string         `json:"source,omitempty"`
	Data   map[string]any `json:"data,omitempty"`
}

// Batch 是一次上报的内容。
type Batch struct {
	Spans  []Span  `json:"spans,omitempty"`
	Events []Event `json:"events,omitempty"`
}

// NewTraceID 生成 32 位十六进制追踪 ID。
func NewTraceID() string { return randHex(16) }

// NewSpanID 生成 16 位十六进制段 ID。
func NewSpanID() string { return randHex(8) }

func randHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// Context 是 W3C traceparent 携带的上下文。
type Context struct {
	TraceID string
	SpanID  string
	Sampled bool
}

// ParseTraceparent 解析 "00-<trace>-<span>-<flags>"。
func ParseTraceparent(v string) (Context, bool) {
	parts := strings.Split(strings.TrimSpace(v), "-")
	if len(parts) != 4 || len(parts[1]) != 32 || len(parts[2]) != 16 {
		return Context{}, false
	}
	return Context{TraceID: parts[1], SpanID: parts[2], Sampled: parts[3] == "01"}, true
}

// Traceparent 格式化为 W3C traceparent。
func (c Context) Traceparent() string {
	flags := "00"
	if c.Sampled {
		flags = "01"
	}
	return "00-" + c.TraceID + "-" + c.SpanID + "-" + flags
}

// Reporter 把追踪段和事件批量上报到观测汇聚组件。
// 上报是尽力而为：观测组件不可用时丢弃数据，绝不阻塞业务请求。
type Reporter struct {
	url    string
	ch     chan any
	client *http.Client
}

// NewReporter 创建上报客户端。url 为空时只丢弃。
func NewReporter(url string) *Reporter {
	r := &Reporter{
		url:    strings.TrimRight(url, "/"),
		ch:     make(chan any, 50000),
		client: &http.Client{Timeout: 3 * time.Second},
	}
	if r.url != "" {
		go r.loop()
	}
	return r
}

// Span 提交一个追踪段。
func (r *Reporter) Span(s Span) {
	if r == nil || r.url == "" {
		return
	}
	select {
	case r.ch <- s:
	default:
	}
}

// Event 提交一个事件。
func (r *Reporter) Event(e Event) {
	if r == nil || r.url == "" {
		return
	}
	if e.TS == 0 {
		e.TS = time.Now().UnixMilli()
	}
	select {
	case r.ch <- e:
	default:
	}
}

func (r *Reporter) loop() {
	tick := time.NewTicker(200 * time.Millisecond)
	defer tick.Stop()
	var b Batch
	flush := func() {
		if len(b.Spans) == 0 && len(b.Events) == 0 {
			return
		}
		body, _ := json.Marshal(b)
		b = Batch{}
		resp, err := r.client.Post(r.url+"/v1/ingest", "application/json", bytes.NewReader(body))
		if err == nil {
			resp.Body.Close()
		}
	}
	for {
		select {
		case it := <-r.ch:
			switch v := it.(type) {
			case Span:
				b.Spans = append(b.Spans, v)
			case Event:
				b.Events = append(b.Events, v)
			}
			if len(b.Spans) >= 2000 {
				flush()
			}
		case <-tick.C:
			flush()
		}
	}
}
