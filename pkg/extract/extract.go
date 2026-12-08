// Package extract 负责把 HTTP 请求整理成统一的请求上下文，供规则表达式使用。
package extract

import (
	"encoding/base64"
	"encoding/json"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/zlxzlx2025-netizen/omniroute/pkg/config"
	"github.com/zlxzlx2025-netizen/omniroute/pkg/dataset"
)

// Input 是一次请求的原始输入。
type Input struct {
	Req  *http.Request
	Body []byte
	Now  time.Time
}

// Result 是提取结果。
type Result struct {
	Env    map[string]any    // 表达式求值环境
	Values map[string]string // 字段值（敏感字段已脱敏），用于追踪和界面展示
	Raw    map[string]string // 字段原值（仅在网关内部使用，不外传）
}

// Extract 按字段定义提取请求上下文。
func Extract(fields []config.Field, datasets map[string]dataset.Dataset, dsEnv map[string]any, in Input, parseBody bool) *Result {
	r := in.Req
	now := in.Now
	if now.IsZero() {
		now = time.Now()
	}

	headers := make(map[string]string, len(r.Header))
	for k, v := range r.Header {
		headers[strings.ToLower(k)] = strings.Join(v, ",")
	}
	query := map[string]string{}
	for k, v := range r.URL.Query() {
		query[k] = strings.Join(v, ",")
	}
	cookies := map[string]string{}
	for _, c := range r.Cookies() {
		cookies[c.Name] = c.Value
	}

	var body map[string]any
	if parseBody && len(in.Body) > 0 {
		_ = json.Unmarshal(in.Body, &body)
	}
	var claims map[string]any // 懒解析

	src := sourceCtx{headers: headers, query: query, cookies: cookies, req: r, rawBody: in.Body, body: body, claimsFn: func() map[string]any {
		if claims == nil {
			claims = parseJWT(headers["authorization"])
		}
		return claims
	}}

	res := &Result{
		Env:    make(map[string]any, len(fields)+8),
		Values: make(map[string]string, len(fields)),
		Raw:    make(map[string]string, len(fields)),
	}
	ip := clientIP(r)
	res.Env["req"] = map[string]any{
		"method": r.Method,
		"path":   r.URL.Path,
		"host":   r.Host,
		"header": headers,
		"query":  query,
		"cookie": cookies,
		"ip":     ip,
	}
	if body != nil {
		res.Env["body"] = body
	}
	res.Env["now"] = map[string]any{
		"hour":    float64(now.Hour()),
		"minute":  float64(now.Minute()),
		"weekday": float64(int(now.Weekday())),
		"day":     float64(now.Day()),
		"month":   float64(int(now.Month())),
		"unix":    float64(now.Unix()),
	}
	res.Env["ds"] = dsEnv

	for _, f := range fields {
		var val string
		if f.Derive != nil {
			key := res.Raw[f.Derive.Key]
			if ds, ok := datasets[f.Derive.Dataset]; ok && key != "" {
				if attrs, ok := ds.Lookup(key); ok {
					val = attrs[f.Derive.Attr]
				}
			}
		} else {
			for _, s := range f.From {
				if v := src.get(s); v != "" {
					val = v
					break
				}
			}
		}
		val = Normalize(f.Normalize, val)
		if val == "" {
			val = f.Default
		}
		res.Raw[f.Name] = val
		if f.Sensitive {
			res.Values[f.Name] = Mask(val)
		} else {
			res.Values[f.Name] = val
		}
		switch f.Type {
		case "bool":
			b, _ := strconv.ParseBool(val)
			if val == "1" || strings.EqualFold(val, "yes") {
				b = true
			}
			res.Env[f.Name] = b
		case "number":
			n, _ := strconv.ParseFloat(val, 64)
			res.Env[f.Name] = n
		default:
			res.Env[f.Name] = val
		}
	}
	return res
}

type sourceCtx struct {
	headers, query, cookies map[string]string
	req                     *http.Request
	rawBody                 []byte
	body                    map[string]any
	claimsFn                func() map[string]any
}

// get 解析形如 "header:X-MSISDN" 的来源描述。
func (s *sourceCtx) get(spec string) string {
	kind, arg, _ := strings.Cut(spec, ":")
	switch kind {
	case "header":
		return s.headers[strings.ToLower(arg)]
	case "query":
		return s.query[arg]
	case "cookie":
		return s.cookies[arg]
	case "jwt":
		return stringify(s.claimsFn()[arg])
	case "body":
		body := s.body
		if body == nil && len(s.rawBody) > 0 {
			_ = json.Unmarshal(s.rawBody, &body)
			s.body = body
		}
		return stringify(jsonPath(body, arg))
	case "path":
		idx, err := strconv.Atoi(arg)
		if err != nil {
			return ""
		}
		parts := strings.Split(strings.Trim(s.req.URL.Path, "/"), "/")
		if idx >= 0 && idx < len(parts) {
			return parts[idx]
		}
	case "ip":
		return clientIP(s.req)
	case "method":
		return s.req.Method
	}
	return ""
}

// jsonPath 支持 "a.b.c" 和 "$.a.b.c" 两种写法。
func jsonPath(m map[string]any, path string) any {
	path = strings.TrimPrefix(strings.TrimPrefix(path, "$"), ".")
	var cur any = m
	for _, seg := range strings.Split(path, ".") {
		mm, ok := cur.(map[string]any)
		if !ok {
			return nil
		}
		cur = mm[seg]
	}
	return cur
}

// parseJWT 只解码载荷用于路由判断，不校验签名（演示环境；生产应由认证组件校验后透传）。
func parseJWT(auth string) map[string]any {
	tok := strings.TrimSpace(strings.TrimPrefix(auth, "Bearer "))
	parts := strings.Split(tok, ".")
	if len(parts) != 3 {
		return map[string]any{}
	}
	b, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return map[string]any{}
	}
	var out map[string]any
	if json.Unmarshal(b, &out) != nil {
		return map[string]any{}
	}
	return out
}

func stringify(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(x)
	}
	b, _ := json.Marshal(v)
	return string(b)
}

func clientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		first, _, _ := strings.Cut(xff, ",")
		return strings.TrimSpace(first)
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// Normalize 对字段值做归一化。
func Normalize(kind, v string) string {
	switch kind {
	case "msisdn_cn":
		return NormalizeMSISDN(v)
	case "lower":
		return strings.ToLower(strings.TrimSpace(v))
	case "upper":
		return strings.ToUpper(strings.TrimSpace(v))
	case "trim":
		return strings.TrimSpace(v)
	}
	return v
}

// NormalizeMSISDN 把 +86 138-0000-1234、0086 13800001234、8613800001234 统一成 13800001234。
func NormalizeMSISDN(v string) string {
	if v == "" {
		return ""
	}
	digits := strings.Map(func(r rune) rune {
		if unicode.IsDigit(r) {
			return r
		}
		return -1
	}, v)
	switch {
	case len(digits) == 15 && strings.HasPrefix(digits, "0086"):
		digits = digits[4:]
	case len(digits) == 13 && strings.HasPrefix(digits, "86"):
		digits = digits[2:]
	}
	return digits
}

// Mask 号码脱敏：13800001234 → 138****1234。
func Mask(v string) string {
	rs := []rune(v)
	switch {
	case len(rs) >= 11:
		return string(rs[:3]) + "****" + string(rs[len(rs)-4:])
	case len(rs) >= 7:
		return string(rs[:2]) + "***" + string(rs[len(rs)-2:])
	case len(rs) > 0:
		return "***"
	}
	return ""
}
