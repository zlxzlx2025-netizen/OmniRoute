package expr

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"
)

type tokKind int

const (
	tEOF tokKind = iota
	tIdent
	tNumber
	tString
	tOp
)

type token struct {
	kind tokKind
	text string  // 原文（标识符、运算符）
	str  string  // 字符串字面量的值
	num  float64 // 数字字面量的值
	pos  int     // 在源码中的字符位置
}

func lex(src string) ([]token, error) {
	var toks []token
	rs := []rune(src)
	i := 0
	for i < len(rs) {
		c := rs[i]
		switch {
		case unicode.IsSpace(c):
			i++
		case c == '_' || unicode.IsLetter(c):
			start := i
			for i < len(rs) && (rs[i] == '_' || unicode.IsLetter(rs[i]) || unicode.IsDigit(rs[i])) {
				i++
			}
			toks = append(toks, token{kind: tIdent, text: string(rs[start:i]), pos: start})
		case unicode.IsDigit(c):
			start := i
			for i < len(rs) && (unicode.IsDigit(rs[i]) || rs[i] == '.') {
				i++
			}
			text := string(rs[start:i])
			n, err := strconv.ParseFloat(text, 64)
			if err != nil {
				return nil, fmt.Errorf("位置 %d：无法识别的数字 %q", start, text)
			}
			toks = append(toks, token{kind: tNumber, text: text, num: n, pos: start})
		case c == '\'' || c == '"':
			quote := c
			start := i
			i++
			var sb strings.Builder
			closed := false
			for i < len(rs) {
				ch := rs[i]
				if ch == '\\' && i+1 < len(rs) {
					i++
					switch rs[i] {
					case 'n':
						sb.WriteRune('\n')
					case 't':
						sb.WriteRune('\t')
					default:
						sb.WriteRune(rs[i])
					}
					i++
					continue
				}
				if ch == quote {
					closed = true
					i++
					break
				}
				sb.WriteRune(ch)
				i++
			}
			if !closed {
				return nil, fmt.Errorf("位置 %d：字符串缺少结束引号", start)
			}
			if sb.Len() > 4096 {
				return nil, fmt.Errorf("位置 %d：字符串过长", start)
			}
			toks = append(toks, token{kind: tString, str: sb.String(), pos: start})
		default:
			two := ""
			if i+1 < len(rs) {
				two = string(rs[i : i+2])
			}
			switch two {
			case "&&", "||", "==", "!=", "<=", ">=":
				toks = append(toks, token{kind: tOp, text: two, pos: i})
				i += 2
				continue
			}
			switch c {
			case '<', '>', '!', '(', ')', '[', ']', ',', '.', '-':
				toks = append(toks, token{kind: tOp, text: string(c), pos: i})
				i++
			default:
				return nil, fmt.Errorf("位置 %d：无法识别的字符 %q", i, string(c))
			}
		}
	}
	toks = append(toks, token{kind: tEOF, pos: len(rs)})
	return toks, nil
}
