package httpx

import (
	"bufio"
	"context"
	"log/slog"
	"net/http"
	"strings"
	"time"
)

// Subscribe 持续订阅一个 SSE 地址，断线自动重连。handler 收到 (事件名, 数据)。
// 用于网关订阅控制面的配置推送。
func Subscribe(ctx context.Context, url string, handler func(event string, data []byte)) {
	backoff := 500 * time.Millisecond
	for ctx.Err() == nil {
		err := subscribeOnce(ctx, url, handler)
		if ctx.Err() != nil {
			return
		}
		slog.Warn("订阅中断，稍后重连", "url", url, "err", err)
		time.Sleep(backoff)
		if backoff < 5*time.Second {
			backoff *= 2
		}
	}
}

func subscribeOnce(ctx context.Context, url string, handler func(string, []byte)) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "text/event-stream")
	resp, err := (&http.Client{}).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 64*1024), 32<<20)
	var event string
	var data strings.Builder
	for sc.Scan() {
		line := sc.Text()
		switch {
		case line == "":
			if data.Len() > 0 {
				handler(event, []byte(data.String()))
			}
			event = ""
			data.Reset()
		case strings.HasPrefix(line, "event:"):
			event = strings.TrimSpace(line[6:])
		case strings.HasPrefix(line, "data:"):
			data.WriteString(strings.TrimPrefix(line[5:], " "))
		}
	}
	return sc.Err()
}
