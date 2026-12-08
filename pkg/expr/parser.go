package expr

import (
	"fmt"
	"regexp"
)

// 语法（优先级从低到高）：
//
//	or      = and { "||" and }
//	and     = cmp { "&&" cmp }
//	cmp     = unary [ ("=="|"!="|"<"|"<="|">"|">="|"in") unary ]
//	unary   = ("!"|"-") unary | postfix
//	postfix = primary { "." ident [ "(" args ")" ] | "[" or "]" }
//	primary = number | string | true | false | null | ident [ "(" args ")" ] | "(" or ")" | "[" args "]"
type node interface{}

type litNode struct{ v any }
type identNode struct{ name string }
type selectNode struct {
	x    node
	name string
}
type indexNode struct{ x, idx node }
type callNode struct {
	fn   string
	args []node
}
type methodNode struct {
	x    node
	name string
	args []node
	re   *regexp.Regexp // matches() 的预编译正则
}
type unaryNode struct {
	op string
	x  node
}
type binaryNode struct {
	op   string
	l, r node
}
type listNode struct{ elems []node }

const maxNodes = 256

type parser struct {
	toks  []token
	i     int
	nodes int
	refs  map[string]bool
}

func (p *parser) peek() token { return p.toks[p.i] }
func (p *parser) next() token { t := p.toks[p.i]; p.i++; return t }

func (p *parser) isOp(s string) bool {
	t := p.peek()
	return t.kind == tOp && t.text == s
}

func (p *parser) expectOp(s string) error {
	t := p.next()
	if t.kind != tOp || t.text != s {
		return fmt.Errorf("位置 %d：此处应为 %q", t.pos, s)
	}
	return nil
}

func (p *parser) count() error {
	p.nodes++
	if p.nodes > maxNodes {
		return fmt.Errorf("表达式过于复杂（超过 %d 个节点）", maxNodes)
	}
	return nil
}

func (p *parser) parseOr() (node, error) {
	l, err := p.parseAnd()
	if err != nil {
		return nil, err
	}
	for p.isOp("||") {
		p.next()
		r, err := p.parseAnd()
		if err != nil {
			return nil, err
		}
		if err := p.count(); err != nil {
			return nil, err
		}
		l = &binaryNode{op: "||", l: l, r: r}
	}
	return l, nil
}

func (p *parser) parseAnd() (node, error) {
	l, err := p.parseCmp()
	if err != nil {
		return nil, err
	}
	for p.isOp("&&") {
		p.next()
		r, err := p.parseCmp()
		if err != nil {
			return nil, err
		}
		if err := p.count(); err != nil {
			return nil, err
		}
		l = &binaryNode{op: "&&", l: l, r: r}
	}
	return l, nil
}

func (p *parser) parseCmp() (node, error) {
	l, err := p.parseUnary()
	if err != nil {
		return nil, err
	}
	t := p.peek()
	op := ""
	if t.kind == tOp {
		switch t.text {
		case "==", "!=", "<", "<=", ">", ">=":
			op = t.text
		}
	} else if t.kind == tIdent && t.text == "in" {
		op = "in"
	}
	if op == "" {
		return l, nil
	}
	p.next()
	r, err := p.parseUnary()
	if err != nil {
		return nil, err
	}
	if err := p.count(); err != nil {
		return nil, err
	}
	return &binaryNode{op: op, l: l, r: r}, nil
}

func (p *parser) parseUnary() (node, error) {
	if p.isOp("!") || p.isOp("-") {
		op := p.next().text
		x, err := p.parseUnary()
		if err != nil {
			return nil, err
		}
		if err := p.count(); err != nil {
			return nil, err
		}
		return &unaryNode{op: op, x: x}, nil
	}
	return p.parsePostfix()
}

func (p *parser) parseArgs(close string) ([]node, error) {
	var args []node
	if p.isOp(close) {
		p.next()
		return args, nil
	}
	for {
		a, err := p.parseOr()
		if err != nil {
			return nil, err
		}
		args = append(args, a)
		if p.isOp(",") {
			p.next()
			continue
		}
		if err := p.expectOp(close); err != nil {
			return nil, err
		}
		return args, nil
	}
}

func (p *parser) parsePostfix() (node, error) {
	x, err := p.parsePrimary()
	if err != nil {
		return nil, err
	}
	for {
		switch {
		case p.isOp("."):
			p.next()
			t := p.next()
			if t.kind != tIdent {
				return nil, fmt.Errorf("位置 %d：'.' 后应为字段名或方法名", t.pos)
			}
			if err := p.count(); err != nil {
				return nil, err
			}
			if p.isOp("(") {
				p.next()
				args, err := p.parseArgs(")")
				if err != nil {
					return nil, err
				}
				m := &methodNode{x: x, name: t.text, args: args}
				if err := checkMethod(m, t.pos); err != nil {
					return nil, err
				}
				x = m
			} else {
				x = &selectNode{x: x, name: t.text}
			}
		case p.isOp("["):
			p.next()
			idx, err := p.parseOr()
			if err != nil {
				return nil, err
			}
			if err := p.expectOp("]"); err != nil {
				return nil, err
			}
			if err := p.count(); err != nil {
				return nil, err
			}
			x = &indexNode{x: x, idx: idx}
		default:
			return x, nil
		}
	}
}

func (p *parser) parsePrimary() (node, error) {
	if err := p.count(); err != nil {
		return nil, err
	}
	t := p.next()
	switch t.kind {
	case tNumber:
		return &litNode{v: t.num}, nil
	case tString:
		return &litNode{v: t.str}, nil
	case tIdent:
		switch t.text {
		case "true":
			return &litNode{v: true}, nil
		case "false":
			return &litNode{v: false}, nil
		case "null":
			return &litNode{v: nil}, nil
		case "in":
			return nil, fmt.Errorf("位置 %d：'in' 前缺少左侧表达式", t.pos)
		}
		if p.isOp("(") {
			p.next()
			args, err := p.parseArgs(")")
			if err != nil {
				return nil, err
			}
			if err := checkFunc(t.text, len(args), t.pos); err != nil {
				return nil, err
			}
			return &callNode{fn: t.text, args: args}, nil
		}
		p.refs[t.text] = true
		return &identNode{name: t.text}, nil
	case tOp:
		switch t.text {
		case "(":
			x, err := p.parseOr()
			if err != nil {
				return nil, err
			}
			if err := p.expectOp(")"); err != nil {
				return nil, err
			}
			return x, nil
		case "[":
			elems, err := p.parseArgs("]")
			if err != nil {
				return nil, err
			}
			return &listNode{elems: elems}, nil
		}
	case tEOF:
		return nil, fmt.Errorf("表达式意外结束")
	}
	return nil, fmt.Errorf("位置 %d：此处不应出现 %q", t.pos, t.text)
}

var funcArity = map[string]int{
	"size":    1,
	"bucket":  2,
	"ver":     1,
	"in_cidr": 2,
	"lower":   1,
	"int":     1,
	"string":  1,
}

func checkFunc(name string, n, pos int) error {
	want, ok := funcArity[name]
	if !ok {
		return fmt.Errorf("位置 %d：未知函数 %s()", pos, name)
	}
	if want != n {
		return fmt.Errorf("位置 %d：函数 %s() 需要 %d 个参数", pos, name, want)
	}
	return nil
}

var methodArity = map[string]int{
	"startsWith": 1,
	"endsWith":   1,
	"contains":   1,
	"matches":    1,
	"lower":      0,
	"upper":      0,
	"trim":       0,
	"size":       0,
}

func checkMethod(m *methodNode, pos int) error {
	want, ok := methodArity[m.name]
	if !ok {
		return fmt.Errorf("位置 %d：未知方法 .%s()", pos, m.name)
	}
	if want != len(m.args) {
		return fmt.Errorf("位置 %d：方法 .%s() 需要 %d 个参数", pos, m.name, want)
	}
	if m.name == "matches" {
		var s string
		lit, ok := m.args[0].(*litNode)
		if ok {
			s, ok = lit.v.(string)
		}
		if !ok {
			return fmt.Errorf("位置 %d：matches() 的参数必须是字符串常量", pos)
		}
		re, err := regexp.Compile(s) // RE2：线性时间，无回溯风险
		if err != nil {
			return fmt.Errorf("位置 %d：正则表达式无效：%v", pos, err)
		}
		m.re = re
	}
	return nil
}
