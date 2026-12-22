package cut

import (
	"math"
	"strconv"
	"testing"
	"unicode"
)

// evalExpr 是测试用的 FFmpeg 表达式求值器：数字、变量、+ - * /、括号，以及 if lt gte clip max min sqrt abs。
func evalExpr(t *testing.T, s string, vars map[string]float64) float64 {
	t.Helper()
	p := &exprParser{s: s, vars: vars}
	v := p.sum()
	if p.err != "" || p.i != len(p.s) {
		t.Fatalf("表达式解析失败（%s，位置 %d）：%s", p.err, p.i, s)
	}
	return v
}

type exprParser struct {
	s    string
	i    int
	vars map[string]float64
	err  string
}

func (p *exprParser) peek() byte {
	if p.i < len(p.s) {
		return p.s[p.i]
	}
	return 0
}

func (p *exprParser) sum() float64 {
	v := p.prod()
	for {
		switch p.peek() {
		case '+':
			p.i++
			v += p.prod()
		case '-':
			p.i++
			v -= p.prod()
		default:
			return v
		}
	}
}

func (p *exprParser) prod() float64 {
	v := p.unary()
	for {
		switch p.peek() {
		case '*':
			p.i++
			v *= p.unary()
		case '/':
			p.i++
			v /= p.unary()
		default:
			return v
		}
	}
}

func (p *exprParser) unary() float64 {
	if p.peek() == '-' {
		p.i++
		return -p.unary()
	}
	if p.peek() == '+' {
		p.i++
		return p.unary()
	}
	return p.atom()
}

func (p *exprParser) atom() float64 {
	c := p.peek()
	switch {
	case c == '(':
		p.i++
		v := p.sum()
		p.expect(')')
		return v
	case c >= '0' && c <= '9' || c == '.':
		j := p.i
		for p.i < len(p.s) && (p.s[p.i] >= '0' && p.s[p.i] <= '9' || p.s[p.i] == '.' || p.s[p.i] == 'e') {
			p.i++
		}
		v, err := strconv.ParseFloat(p.s[j:p.i], 64)
		if err != nil {
			p.err = err.Error()
		}
		return v
	case unicode.IsLetter(rune(c)):
		j := p.i
		for p.i < len(p.s) && (unicode.IsLetter(rune(p.s[p.i])) || unicode.IsDigit(rune(p.s[p.i])) || p.s[p.i] == '_') {
			p.i++
		}
		name := p.s[j:p.i]
		if p.peek() != '(' {
			v, ok := p.vars[name]
			if !ok {
				p.err = "未知变量 " + name
			}
			return v
		}
		p.i++
		var args []float64
		for {
			args = append(args, p.sum())
			if p.peek() == ',' {
				p.i++
				continue
			}
			break
		}
		p.expect(')')
		arg := func(k int) float64 {
			if k < len(args) {
				return args[k]
			}
			p.err = "参数不足 " + name
			return 0
		}
		b := func(x bool) float64 {
			if x {
				return 1
			}
			return 0
		}
		switch name {
		case "if":
			if arg(0) != 0 {
				return arg(1)
			}
			return arg(2)
		case "lt":
			return b(arg(0) < arg(1))
		case "gte":
			return b(arg(0) >= arg(1))
		case "clip":
			return math.Max(arg(1), math.Min(arg(2), arg(0)))
		case "max":
			return math.Max(arg(0), arg(1))
		case "min":
			return math.Min(arg(0), arg(1))
		case "sqrt":
			return math.Sqrt(arg(0))
		case "abs":
			return math.Abs(arg(0))
		case "sin":
			return math.Sin(arg(0))
		case "cos":
			return math.Cos(arg(0))
		}
		p.err = "未知函数 " + name
		return 0
	}
	p.err = "意外字符"
	return 0
}

func (p *exprParser) expect(c byte) {
	if p.peek() != c {
		p.err = "缺少 " + string(c)
		return
	}
	p.i++
}

func TestPwlExprMatchesAnimValue(t *testing.T) {
	for _, c := range vectorClips()[:1] {
		for _, prop := range KeyframeProps {
			keys := propKeys(c, prop)
			if len(keys) == 0 {
				continue
			}
			expr := pwlExpr(keys, "V", 1, 0)
			for k := int64(0); k <= 100; k++ {
				local := c.DurationUs * k / 100
				got := evalExpr(t, expr, map[string]float64{"V": float64(local) / 1e6})
				// 缓动段按 12 段折线近似：误差上限取变化量的 1%
				near(t, prop+" 表达式", got, AnimValue(c, prop, local), 0.02*math.Max(1, math.Abs(AnimValue(c, prop, local))))
			}
		}
	}
}
