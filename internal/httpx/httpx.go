// Package httpx 提供各组件共用的 HTTP 小工具：JSON 读写、跨域、SSE、日志。
package httpx

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"
)

// JSON 写出 JSON 响应。
func JSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

// Error 写出错误响应：{"error": "..."}。
func Error(w http.ResponseWriter, status int, format string, args ...any) {
	JSON(w, status, map[string]string{"error": fmt.Sprintf(format, args...)})
}

// Decode 读取 JSON 请求体，限制 4MB。
func Decode(r *http.Request, v any) error {
	dec := json.NewDecoder(io.LimitReader(r.Body, 4<<20))
	if err := dec.Decode(v); err != nil {
		return fmt.Errorf("请求体不是合法的 JSON：%v", err)
	}
	return nil
}

// CORS 允许本地前端开发服务器跨域访问。
func CORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-MSISDN, X-Channel, X-Persona, X-Client-Version, X-Tenant, X-Stress, X-OmniRoute-Hero, traceparent")
		w.Header().Set("Access-Control-Expose-Headers", "X-OmniRoute-Trace, X-OmniRoute-Rule, X-OmniRoute-Instance, X-OmniRoute-Pool, X-OmniRoute-DB, X-OmniRoute-Gateway-Ms")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// SSE 是 Server-Sent Events 写入器。
type SSE struct {
	w http.ResponseWriter
	f http.Flusher
}

// NewSSE 把响应切换为事件流。
func NewSSE(w http.ResponseWriter) (*SSE, bool) {
	f, ok := w.(http.Flusher)
	if !ok {
		return nil, false
	}
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("Connection", "keep-alive")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	f.Flush()
	return &SSE{w: w, f: f}, true
}

// Send 发送一个事件。
func (s *SSE) Send(event string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(s.w, "event: %s\ndata: %s\n\n", event, b); err != nil {
		return err
	}
	s.f.Flush()
	return nil
}

// Ping 发送注释行保持连接。
func (s *SSE) Ping() error {
	if _, err := io.WriteString(s.w, ": ping\n\n"); err != nil {
		return err
	}
	s.f.Flush()
	return nil
}

// Serve 启动 HTTP 服务并记录日志。
func Serve(name, addr string, h http.Handler) error {
	srv := &http.Server{
		Addr:              addr,
		Handler:           h,
		ReadHeaderTimeout: 10 * time.Second,
	}
	slog.Info("服务启动", "component", name, "addr", addr)
	return srv.ListenAndServe()
}
