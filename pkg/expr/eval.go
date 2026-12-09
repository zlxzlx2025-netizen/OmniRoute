// Package expr 实现 OmniRoute 的规则条件表达式：CEL 风格的安全子集。
//
// 特点：
//   - 只有求值，没有赋值、循环和副作用；
//   - 节点数有上限，正则使用 RE2（线性时间），不会被恶意表达式拖垮；
//   - 编译期检查函数名、参数个数和正则合法性。
//
// 示例：
//
//	msisdn in ds.vip_numbers
//	city == '苏州' && channel in ['hall', 'app']
//	ver(client_version) < ver('5.0.0')
//	ua.matches('(?i)(spider|crawler|bot)')
//	bucket(msisdn, 'r1') < 5
package expr

import (
	"fmt"
	"net"
	"sort"
	"strconv"
	"strings"

	"github.com/zlxzlx2025-netizen/omniroute/pkg/hashx"
)

// Container 是可以用 `x in c` 判断成员的自定义类型（例如数据集）。
type Container interface {
	Contains(v string) bool
}

// Program 是编译后的表达式。并发安全。
type Program struct {
	src  string
	root node
	refs []string
}

// Compile 编译表达式源码。
func Compile(src string) (*Program, error) {
	if strings.TrimSpace(src) == "" {
		return nil, fmt.Errorf("表达式为空")
	}
	toks, err := lex(src)
	if err != nil {
		return nil, err
	}
	p := &parser{toks: toks, refs: map[string]bool{}}
	root, err := p.parseOr()
	if err != nil {
		return nil, err
	}
	if t := p.peek(); t.kind != tEOF {
		return nil, fmt.Errorf("位置 %d：多余的内容 %q", t.pos, t.text+t.str)
	}
	refs := make([]string, 0, len(p.refs))
	for r := range p.refs {
		refs = append(refs, r)
	}
	sort.Strings(refs)
	return &Program{src: src, root: root, refs: refs}, nil
}

// MustCompile 编译失败时 panic，仅用于测试和内置表达式。
func MustCompile(src string) *Program {
	p, err := Compile(src)
	if err != nil {
		panic(err)
	}
	return p
}

// Source 返回源码。
func (p *Program) Source() string { return p.src }

// Refs 返回表达式引用的顶层变量名（如 msisdn、req、ds）。
func (p *Program) Refs() []string { return p.refs }

// References 判断表达式是否引用了某个顶层变量。
func (p *Program) References(name string) bool {
	for _, r := range p.refs {
		if r == name {
			return true
		}
	}
	return false
}

// Eval 在给定环境中求值。
func (p *Program) Eval(env map[string]any) (any, error) {
	return eval(p.root, env)
}

// EvalBool 求值并要求结果为布尔值。
func (p *Program) EvalBool(env map[string]any) (bool, error) {
	v, err := eval(p.root, env)
	if err != nil {
		return false, err
	}
	b, ok := v.(bool)
	if !ok {
		return false, fmt.Errorf("表达式结果不是布尔值，而是 %s", typeName(v))
	}
	return b, nil
}

func eval(n node, env map[string]any) (any, error) {
	switch n := n.(type) {
	case *litNode:
		return n.v, nil
	case *identNode:
		return env[n.name], nil
	case *selectNode:
		x, err := eval(n.x, env)
		if err != nil {
			return nil, err
		}
		return selectField(x, n.name)
	case *indexNode:
		x, err := eval(n.x, env)
		if err != nil {
			return nil, err
		}
		idx, err := eval(n.idx, env)
		if err != nil {
			return nil, err
		}
		return index(x, idx)
	case *listNode:
		out := make([]any, len(n.elems))
		for i, e := range n.elems {
			v, err := eval(e, env)
			if err != nil {
				return nil, err
			}
			out[i] = v
		}
		return out, nil
	case *unaryNode:
		x, err := eval(n.x, env)
		if err != nil {
			return nil, err
		}
		switch n.op {
		case "!":
			b, ok := x.(bool)
			if !ok {
				return nil, fmt.Errorf("'!' 只能用于布尔值，实际是 %s", typeName(x))
			}
			return !b, nil
		case "-":
			f, ok := x.(float64)
			if !ok {
				return nil, fmt.Errorf("'-' 只能用于数字，实际是 %s", typeName(x))
			}
			return -f, nil
		}
	case *binaryNode:
		return evalBinary(n, env)
	case *callNode:
		return evalCall(n, env)
	case *methodNode:
		return evalMethod(n, env)
	}
	return nil, fmt.Errorf("内部错误：未知节点")
}

func evalBinary(n *binaryNode, env map[string]any) (any, error) {
	l, err := eval(n.l, env)
	if err != nil {
		return nil, err
	}
	switch n.op {
	case "&&", "||":
		lb, ok := l.(bool)
		if !ok {
			return nil, fmt.Errorf("'%s' 左侧必须是布尔值，实际是 %s", n.op, typeName(l))
		}
		if n.op == "&&" && !lb {
			return false, nil
		}
		if n.op == "||" && lb {
			return true, nil
		}
		r, err := eval(n.r, env)
		if err != nil {
			return nil, err
		}
		rb, ok := r.(bool)
		if !ok {
			return nil, fmt.Errorf("'%s' 右侧必须是布尔值，实际是 %s", n.op, typeName(r))
		}
		return rb, nil
	}
	r, err := eval(n.r, env)
	if err != nil {
		return nil, err
	}
	switch n.op {
	case "==":
		return equal(l, r), nil
	case "!=":
		return !equal(l, r), nil
	case "<", "<=", ">", ">=":
		c, err := compare(l, r)
		if err != nil {
			return nil, err
		}
		switch n.op {
		case "<":
			return c < 0, nil
		case "<=":
			return c <= 0, nil
		case ">":
			return c > 0, nil
		default:
			return c >= 0, nil
		}
	case "in":
		return contains(r, l)
	}
	return nil, fmt.Errorf("未知运算符 %s", n.op)
}

func selectField(x any, name string) (any, error) {
	switch v := x.(type) {
	case map[string]any:
		return v[name], nil
	case map[string]string:
		return v[name], nil
	case nil:
		return nil, nil
	}
	return nil, fmt.Errorf("无法在 %s 上读取字段 .%s", typeName(x), name)
}

func index(x, idx any) (any, error) {
	switch v := x.(type) {
	case map[string]any:
		k, ok := idx.(string)
		if !ok {
			return nil, fmt.Errorf("映射的下标必须是字符串")
		}
		return v[k], nil
	case map[string]string:
		k, ok := idx.(string)
		if !ok {
			return nil, fmt.Errorf("映射的下标必须是字符串")
		}
		return v[k], nil
	case []any:
		f, ok := idx.(float64)
		if !ok {
			return nil, fmt.Errorf("列表的下标必须是数字")
		}
		i := int(f)
		if i < 0 || i >= len(v) {
			return nil, nil
		}
		return v[i], nil
	case nil:
		return nil, nil
	}
	return nil, fmt.Errorf("无法对 %s 使用下标", typeName(x))
}

func equal(a, b any) bool {
	switch av := a.(type) {
	case nil:
		return b == nil
	case bool:
		bv, ok := b.(bool)
		return ok && av == bv
	case float64:
		bv, ok := b.(float64)
		return ok && av == bv
	case string:
		bv, ok := b.(string)
		return ok && av == bv
	}
	return false
}

func compare(a, b any) (int, error) {
	switch av := a.(type) {
	case float64:
		if bv, ok := b.(float64); ok {
			switch {
			case av < bv:
				return -1, nil
			case av > bv:
				return 1, nil
			}
			return 0, nil
		}
	case string:
		if bv, ok := b.(string); ok {
			return strings.Compare(av, bv), nil
		}
	}
	return 0, fmt.Errorf("无法比较 %s 与 %s", typeName(a), typeName(b))
}

func contains(coll, item any) (bool, error) {
	switch c := coll.(type) {
	case []any:
		for _, e := range c {
			if equal(e, item) {
				return true, nil
			}
		}
		return false, nil
	case map[string]any:
		k, ok := item.(string)
		if !ok {
			return false, nil
		}
		_, found := c[k]
		return found, nil
	case Container:
		s, ok := item.(string)
		if !ok {
			return false, nil
		}
		return c.Contains(s), nil
	case nil:
		return false, nil
	}
	return false, fmt.Errorf("'in' 右侧必须是列表、映射或数据集，实际是 %s", typeName(coll))
}

func evalCall(n *callNode, env map[string]any) (any, error) {
	args := make([]any, len(n.args))
	for i, a := range n.args {
		v, err := eval(a, env)
		if err != nil {
			return nil, err
		}
		args[i] = v
	}
	switch n.fn {
	case "size":
		switch v := args[0].(type) {
		case string:
			return float64(len([]rune(v))), nil
		case []any:
			return float64(len(v)), nil
		case map[string]any:
			return float64(len(v)), nil
		case nil:
			return float64(0), nil
		}
		return nil, fmt.Errorf("size() 不支持 %s", typeName(args[0]))
	case "bucket":
		return float64(hashx.Bucket(toString(args[0]), toString(args[1]))), nil
	case "ver":
		return parseVersion(toString(args[0])), nil
	case "in_cidr":
		ip := net.ParseIP(toString(args[0]))
		_, cidr, err := net.ParseCIDR(toString(args[1]))
		if err != nil || ip == nil {
			return false, nil
		}
		return cidr.Contains(ip), nil
	case "lower":
		return strings.ToLower(toString(args[0])), nil
	case "int":
		switch v := args[0].(type) {
		case float64:
			return float64(int64(v)), nil
		case string:
			f, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
			if err != nil {
				return float64(0), nil
			}
			return float64(int64(f)), nil
		case bool:
			if v {
				return float64(1), nil
			}
			return float64(0), nil
		}
		return float64(0), nil
	case "string":
		return toString(args[0]), nil
	}
	return nil, fmt.Errorf("未知函数 %s()", n.fn)
}

func evalMethod(n *methodNode, env map[string]any) (any, error) {
	x, err := eval(n.x, env)
	if err != nil {
		return nil, err
	}
	if n.name == "size" {
		return evalCall(&callNode{fn: "size", args: []node{&litNode{v: x}}}, env)
	}
	s, ok := x.(string)
	if !ok {
		if x == nil {
			s = ""
		} else {
			return nil, fmt.Errorf(".%s() 只能用于字符串，实际是 %s", n.name, typeName(x))
		}
	}
	var arg string
	if len(n.args) == 1 {
		v, err := eval(n.args[0], env)
		if err != nil {
			return nil, err
		}
		arg = toString(v)
	}
	switch n.name {
	case "startsWith":
		return strings.HasPrefix(s, arg), nil
	case "endsWith":
		return strings.HasSuffix(s, arg), nil
	case "contains":
		return strings.Contains(s, arg), nil
	case "matches":
		return n.re.MatchString(s), nil
	case "lower":
		return strings.ToLower(s), nil
	case "upper":
		return strings.ToUpper(s), nil
	case "trim":
		return strings.TrimSpace(s), nil
	}
	return nil, fmt.Errorf("未知方法 .%s()", n.name)
}

// parseVersion 把 "5.2.10" 转成可比较的数字 5002010（每段最多 999）。
func parseVersion(s string) float64 {
	s = strings.TrimPrefix(strings.TrimSpace(s), "v")
	parts := strings.SplitN(s, ".", 3)
	var out float64
	mult := []float64{1e6, 1e3, 1}
	for i := 0; i < 3; i++ {
		if i >= len(parts) {
			break
		}
		digits := strings.TrimFunc(parts[i], func(r rune) bool { return r < '0' || r > '9' })
		n, _ := strconv.Atoi(digits)
		if n > 999 {
			n = 999
		}
		out += float64(n) * mult[i]
	}
	return out
}

func toString(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case nil:
		return ""
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(x)
	}
	return fmt.Sprint(v)
}

func typeName(v any) string {
	switch v.(type) {
	case nil:
		return "空值"
	case bool:
		return "布尔值"
	case float64:
		return "数字"
	case string:
		return "字符串"
	case []any:
		return "列表"
	case map[string]any, map[string]string:
		return "映射"
	case Container:
		return "数据集"
	}
	return fmt.Sprintf("%T", v)
}
