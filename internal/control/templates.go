package control

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/zlxzlx2025-netizen/omniroute/internal/httpx"
	"github.com/zlxzlx2025-netizen/omniroute/pkg/config"
	"github.com/zlxzlx2025-netizen/omniroute/pkg/decision"
)

// Template 是规则模板：现场出题时选模板、填参数，即可生成一条规则。
type Template struct {
	ID          string          `json:"id"`
	Name        string          `json:"name"`
	Category    string          `json:"category"`
	Description string          `json:"description"`
	Example     string          `json:"example,omitempty"` // 一句话的业务场景
	Params      []TemplateParam `json:"params"`
	Rule        json.RawMessage `json:"rule"` // 带 {{参数}} 占位符的规则
}

// TemplateParam 是模板参数。
type TemplateParam struct {
	Key     string   `json:"key"`
	Label   string   `json:"label"`
	Type    string   `json:"type"` // string / number / pool / city / select
	Default string   `json:"default,omitempty"`
	Options []string `json:"options,omitempty"`
	Help    string   `json:"help,omitempty"`
}

func (s *Server) loadTemplates() []Template {
	var out []Template
	b, err := os.ReadFile(filepath.Join(s.opts.ConfigDir, "templates.json"))
	if err != nil {
		return out
	}
	_ = json.Unmarshal(b, &out)
	return out
}

func (s *Server) registerTemplateRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/templates", func(w http.ResponseWriter, r *http.Request) {
		httpx.JSON(w, 200, s.loadTemplates())
	})
	mux.HandleFunc("POST /api/templates/{id}/render", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Params map[string]string `json:"params"`
		}
		if err := httpx.Decode(r, &req); err != nil {
			httpx.Error(w, 400, "%v", err)
			return
		}
		var tpl *Template
		for _, t := range s.loadTemplates() {
			if t.ID == r.PathValue("id") {
				t := t
				tpl = &t
			}
		}
		if tpl == nil {
			httpx.Error(w, 404, "模板 %s 不存在", r.PathValue("id"))
			return
		}
		rule, err := renderTemplate(tpl, req.Params)
		if err != nil {
			httpx.Error(w, 400, "%v", err)
			return
		}
		httpx.JSON(w, 200, rule)
	})
}

// renderTemplate 用参数替换占位符。数字参数如果独占一个 JSON 字符串值（"{{qps}}"），会替换成数字。
func renderTemplate(t *Template, params map[string]string) (*config.Rule, error) {
	text := string(t.Rule)
	for _, p := range t.Params {
		v, ok := params[p.Key]
		if !ok || strings.TrimSpace(v) == "" {
			v = p.Default
		}
		v = strings.TrimSpace(v)
		if p.Type == "number" {
			if _, err := strconv.ParseFloat(v, 64); err != nil {
				return nil, fmt.Errorf("参数「%s」必须是数字", p.Label)
			}
			text = strings.ReplaceAll(text, `"{{`+p.Key+`}}"`, v)
		}
		esc, _ := json.Marshal(v)
		inner := string(esc[1 : len(esc)-1])
		inner = strings.ReplaceAll(inner, `'`, `\\'`) // 参数会被放进表达式的单引号字符串中（JSON 里写作 \\'）
		text = strings.ReplaceAll(text, "{{"+p.Key+"}}", inner)
	}
	if strings.Contains(text, "{{") {
		return nil, fmt.Errorf("模板仍有未填写的参数")
	}
	var rule config.Rule
	if err := json.Unmarshal([]byte(text), &rule); err != nil {
		return nil, fmt.Errorf("模板渲染失败：%v", err)
	}
	if rule.ID == "" {
		rule.ID = fmt.Sprintf("%s-%s", t.ID, time.Now().Format("150405"))
	}
	if rule.Kind == "" {
		rule.Kind = config.KindRoute
	}
	rule.Enabled = true
	if _, err := decision.CompileRule(&rule); err != nil {
		return nil, err
	}
	return &rule, nil
}
