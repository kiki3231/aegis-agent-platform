package builtin

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode"
)

// Calculator 内置计算器工具：自实现递归下降解析，避免引表达式引擎依赖，
// 且天然杜绝任意代码执行风险（相比 eval 类方案）。
// 支持 + - * / % ^ 括号 一元负号 浮点数。
func Calculator(_ context.Context, arguments json.RawMessage) (string, error) {
	var args struct {
		Expression string `json:"expression"`
	}
	if err := json.Unmarshal(arguments, &args); err != nil {
		return "", fmt.Errorf("参数解析失败: %w", err)
	}
	if strings.TrimSpace(args.Expression) == "" {
		return "", fmt.Errorf("expression 不能为空")
	}
	v, err := evalExpr(args.Expression)
	if err != nil {
		return "", err
	}
	return strconv.FormatFloat(v, 'g', -1, 64), nil
}

// ---- 递归下降解析器 ----

type parser struct {
	input []rune
	pos   int
}

func evalExpr(s string) (float64, error) {
	p := &parser{input: []rune(s)}
	v, err := p.parseAddSub()
	if err != nil {
		return 0, err
	}
	p.skipSpace()
	if p.pos < len(p.input) {
		return 0, fmt.Errorf("表达式在位置 %d 存在非法字符 %q", p.pos, string(p.input[p.pos]))
	}
	if math.IsInf(v, 0) || math.IsNaN(v) {
		return 0, fmt.Errorf("计算结果溢出或未定义")
	}
	return v, nil
}

func (p *parser) parseAddSub() (float64, error) {
	left, err := p.parseMulDiv()
	if err != nil {
		return 0, err
	}
	for {
		p.skipSpace()
		if p.peek() == '+' || p.peek() == '-' {
			op := p.next()
			right, err := p.parseMulDiv()
			if err != nil {
				return 0, err
			}
			if op == '+' {
				left += right
			} else {
				left -= right
			}
		} else {
			return left, nil
		}
	}
}

func (p *parser) parseMulDiv() (float64, error) {
	left, err := p.parsePower()
	if err != nil {
		return 0, err
	}
	for {
		p.skipSpace()
		c := p.peek()
		if c == '*' || c == '/' || c == '%' {
			p.next()
			right, err := p.parsePower()
			if err != nil {
				return 0, err
			}
			switch c {
			case '*':
				left *= right
			case '/':
				if right == 0 {
					return 0, fmt.Errorf("除数为零")
				}
				left /= right
			case '%':
				if right == 0 {
					return 0, fmt.Errorf("取模除数为零")
				}
				left = math.Mod(left, right)
			}
		} else {
			return left, nil
		}
	}
}

func (p *parser) parsePower() (float64, error) {
	base, err := p.parseUnary()
	if err != nil {
		return 0, err
	}
	p.skipSpace()
	if p.peek() == '^' {
		p.next()
		exp, err := p.parsePower() // 右结合
		if err != nil {
			return 0, err
		}
		return math.Pow(base, exp), nil
	}
	return base, nil
}

func (p *parser) parseUnary() (float64, error) {
	p.skipSpace()
	if p.peek() == '-' {
		p.next()
		v, err := p.parseUnary()
		return -v, err
	}
	if p.peek() == '+' {
		p.next()
		return p.parseUnary()
	}
	return p.parseAtom()
}

func (p *parser) parseAtom() (float64, error) {
	p.skipSpace()
	if p.peek() == '(' {
		p.next()
		v, err := p.parseAddSub()
		if err != nil {
			return 0, err
		}
		p.skipSpace()
		if p.peek() != ')' {
			return 0, fmt.Errorf("缺少右括号")
		}
		p.next()
		return v, nil
	}
	start := p.pos
	for p.pos < len(p.input) && (unicode.IsDigit(p.input[p.pos]) || p.input[p.pos] == '.') {
		p.pos++
	}
	if start == p.pos {
		return 0, fmt.Errorf("位置 %d 处期望数字", p.pos)
	}
	return strconv.ParseFloat(string(p.input[start:p.pos]), 64)
}

func (p *parser) skipSpace() {
	for p.pos < len(p.input) && unicode.IsSpace(p.input[p.pos]) {
		p.pos++
	}
}

func (p *parser) peek() rune {
	if p.pos >= len(p.input) {
		return 0
	}
	return p.input[p.pos]
}

func (p *parser) next() rune {
	c := p.peek()
	p.pos++
	return c
}
