package thyme

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode/utf16"
)

// Expressions: Thymeleaf standard expressions (${...}, *{...}, #{...},
// @{...}, '...' literals, literal tokens, + - * / %, comparisons, and/or/not,
// ?: conditionals) where the inside of ${...} is a SpEL subset (variables,
// property navigation a.b and a?.b, methods on strings such as length(),
// isEmpty(), trim(), equals(..), &&, ||, !, ==, != ...).

// Scope supplies variables and messages to an evaluation.
type Scope struct {
	Vars    map[string]any
	Message func(key string) string
}

type tokKind int

const (
	tEOF  tokKind = iota
	tVar          // ${...} / *{...}  (text = inner source)
	tMsg          // #{...}
	tLink         // @{...}
	tStr          // '...'
	tNum
	tIdent
	tOp
)

type token struct {
	kind tokKind
	text string
}

type lexer struct {
	src  string
	pos  int
	toks []token
}

func tokenize(src string) ([]token, error) {
	lx := &lexer{src: src}
	for {
		for lx.pos < len(src) && isSpace(src[lx.pos]) {
			lx.pos++
		}
		if lx.pos >= len(src) {
			lx.toks = append(lx.toks, token{kind: tEOF})
			return lx.toks, nil
		}
		c := src[lx.pos]
		rest := src[lx.pos:]
		switch {
		case len(rest) > 1 && rest[1] == '{' && strings.IndexByte("$*#@", c) >= 0:
			end, err := matchBrace(src, lx.pos+1)
			if err != nil {
				return nil, err
			}
			inner := src[lx.pos+2 : end]
			k := map[byte]tokKind{'$': tVar, '*': tVar, '#': tMsg, '@': tLink}[c]
			lx.toks = append(lx.toks, token{k, inner})
			lx.pos = end + 1
		case c == '\'':
			var b strings.Builder
			p := lx.pos + 1
			for {
				if p >= len(src) {
					return nil, fmt.Errorf("unterminated string literal")
				}
				if src[p] == '\\' && p+1 < len(src) {
					b.WriteByte(src[p+1])
					p += 2
					continue
				}
				if src[p] == '\'' {
					if p+1 < len(src) && src[p+1] == '\'' { // SpEL '' escape
						b.WriteByte('\'')
						p += 2
						continue
					}
					break
				}
				b.WriteByte(src[p])
				p++
			}
			lx.toks = append(lx.toks, token{tStr, b.String()})
			lx.pos = p + 1
		case c >= '0' && c <= '9':
			p := lx.pos
			for p < len(src) && (src[p] >= '0' && src[p] <= '9' || src[p] == '.') {
				p++
			}
			lx.toks = append(lx.toks, token{tNum, src[lx.pos:p]})
			lx.pos = p
		case c == '_' || isLetter(c) || c == '#':
			p := lx.pos + 1
			for p < len(src) && (src[p] == '_' || isLetter(src[p]) || src[p] >= '0' && src[p] <= '9') {
				p++
			}
			lx.toks = append(lx.toks, token{tIdent, src[lx.pos:p]})
			lx.pos = p
		default:
			op := ""
			for _, o := range []string{"?.", "?:", "==", "!=", ">=", "<=", "&&", "||", "+", "-", "*", "/", "%", "(", ")", "<", ">", "!", "?", ":", ".", ","} {
				if strings.HasPrefix(rest, o) {
					op = o
					break
				}
			}
			if op == "" {
				return nil, fmt.Errorf("unexpected character %q", c)
			}
			lx.toks = append(lx.toks, token{tOp, op})
			lx.pos += len(op)
		}
	}
}

// matchBrace returns the index of the '}' matching the '{' at open.
func matchBrace(s string, open int) (int, error) {
	depth := 0
	inStr := false
	for i := open; i < len(s); i++ {
		c := s[i]
		if inStr {
			if c == '\'' {
				inStr = false
			}
			continue
		}
		switch c {
		case '\'':
			inStr = true
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return i, nil
			}
		}
	}
	return 0, fmt.Errorf("unterminated expression")
}

// expression AST

type expr interface {
	eval(s *Scope) (any, error)
}

type (
	litExpr  struct{ v any }
	varExpr  struct{ name string }
	msgExpr  struct{ key string }
	propExpr struct {
		obj  expr
		name string
		safe bool
	}
	callExpr struct {
		obj  expr
		name string
		args []expr
		safe bool
	}
	unaryExpr struct {
		op string
		x  expr
	}
	binExpr struct {
		op   string
		l, r expr
	}
	condExpr  struct{ c, a, b expr } // b may be nil (Thymeleaf "if-then")
	elvisExpr struct{ a, b expr }
)

type parser struct {
	toks []token
	pos  int
	spel bool // identifiers are variables (inside ${...})
}

// compile parses a Thymeleaf standard expression.
func compile(src string) (expr, error) {
	return compileMode(src, false)
}

func compileMode(src string, spel bool) (expr, error) {
	toks, err := tokenize(src)
	if err != nil {
		return nil, err
	}
	p := &parser{toks: toks, spel: spel}
	e, err := p.ternary()
	if err != nil {
		return nil, err
	}
	if p.peek().kind != tEOF {
		return nil, fmt.Errorf("unexpected %q", p.peek().text)
	}
	return e, nil
}

func (p *parser) peek() token { return p.toks[p.pos] }
func (p *parser) next() token {
	t := p.toks[p.pos]
	if t.kind != tEOF {
		p.pos++
	}
	return t
}

func (p *parser) isOp(ops ...string) (string, bool) {
	t := p.peek()
	for _, o := range ops {
		if t.kind == tOp && t.text == o {
			return o, true
		}
		if t.kind == tIdent && strings.EqualFold(t.text, o) && isLetter(o[0]) {
			return strings.ToLower(o), true
		}
	}
	return "", false
}

func (p *parser) ternary() (expr, error) {
	c, err := p.or()
	if err != nil {
		return nil, err
	}
	if _, ok := p.isOp("?:"); ok {
		p.next()
		b, err := p.ternary()
		if err != nil {
			return nil, err
		}
		return elvisExpr{c, b}, nil
	}
	if _, ok := p.isOp("?"); ok {
		p.next()
		a, err := p.ternary()
		if err != nil {
			return nil, err
		}
		var b expr
		if _, ok := p.isOp(":"); ok {
			p.next()
			if b, err = p.ternary(); err != nil {
				return nil, err
			}
		}
		return condExpr{c, a, b}, nil
	}
	return c, nil
}

func (p *parser) binary(next func() (expr, error), ops map[string]string) (expr, error) {
	l, err := next()
	if err != nil {
		return nil, err
	}
	for {
		keys := make([]string, 0, len(ops))
		for k := range ops {
			keys = append(keys, k)
		}
		o, ok := p.isOp(keys...)
		if !ok {
			return l, nil
		}
		p.next()
		r, err := next()
		if err != nil {
			return nil, err
		}
		l = binExpr{ops[o], l, r}
	}
}

func (p *parser) or() (expr, error) {
	return p.binary(p.and, map[string]string{"||": "or", "or": "or"})
}
func (p *parser) and() (expr, error) {
	return p.binary(p.equality, map[string]string{"&&": "and", "and": "and"})
}
func (p *parser) equality() (expr, error) {
	return p.binary(p.relational, map[string]string{"==": "==", "!=": "!=", "eq": "==", "ne": "!=", "neq": "!="})
}
func (p *parser) relational() (expr, error) {
	return p.binary(p.additive, map[string]string{">=": ">=", "<=": "<=", ">": ">", "<": "<", "gt": ">", "lt": "<", "ge": ">=", "le": "<="})
}
func (p *parser) additive() (expr, error) {
	return p.binary(p.multiplicative, map[string]string{"+": "+", "-": "-"})
}
func (p *parser) multiplicative() (expr, error) {
	return p.binary(p.unary, map[string]string{"*": "*", "/": "/", "%": "%", "div": "/", "mod": "%"})
}

func (p *parser) unary() (expr, error) {
	if o, ok := p.isOp("!", "not", "-"); ok {
		p.next()
		x, err := p.unary()
		if err != nil {
			return nil, err
		}
		if o == "not" {
			o = "!"
		}
		return unaryExpr{o, x}, nil
	}
	return p.postfix()
}

func (p *parser) postfix() (expr, error) {
	x, err := p.primary()
	if err != nil {
		return nil, err
	}
	for {
		o, ok := p.isOp(".", "?.")
		if !ok {
			return x, nil
		}
		p.next()
		t := p.next()
		if t.kind != tIdent {
			return nil, fmt.Errorf("property name expected after %q", o)
		}
		if _, ok := p.isOp("("); ok {
			p.next()
			var args []expr
			if _, ok := p.isOp(")"); !ok {
				for {
					a, err := p.ternary()
					if err != nil {
						return nil, err
					}
					args = append(args, a)
					if _, ok := p.isOp(","); ok {
						p.next()
						continue
					}
					break
				}
			}
			if _, ok := p.isOp(")"); !ok {
				return nil, fmt.Errorf("missing )")
			}
			p.next()
			x = callExpr{x, t.text, args, o == "?."}
			continue
		}
		x = propExpr{x, t.text, o == "?."}
	}
}

func (p *parser) primary() (expr, error) {
	t := p.next()
	switch t.kind {
	case tStr:
		return litExpr{t.text}, nil
	case tNum:
		f, err := strconv.ParseFloat(t.text, 64)
		if err != nil {
			return nil, err
		}
		return litExpr{f}, nil
	case tVar:
		return compileMode(t.text, true)
	case tMsg:
		key := strings.TrimSpace(t.text)
		if strings.ContainsAny(key, "(${") {
			return nil, fmt.Errorf("message parameters are not supported: #{%s}", t.text)
		}
		return msgExpr{key}, nil
	case tLink:
		u := strings.TrimSpace(t.text)
		if strings.ContainsAny(u, "(${") {
			return nil, fmt.Errorf("link parameters are not supported: @{%s}", t.text)
		}
		return litExpr{u}, nil // context path is "/"
	case tIdent:
		switch strings.ToLower(t.text) {
		case "true":
			return litExpr{true}, nil
		case "false":
			return litExpr{false}, nil
		case "null":
			return litExpr{nil}, nil
		}
		if strings.HasPrefix(t.text, "#") {
			return nil, fmt.Errorf("expression utility objects are not supported: %s", t.text)
		}
		if p.spel {
			return varExpr{t.text}, nil
		}
		return litExpr{t.text}, nil // Thymeleaf literal token
	case tOp:
		if t.text == "(" {
			e, err := p.ternary()
			if err != nil {
				return nil, err
			}
			if _, ok := p.isOp(")"); !ok {
				return nil, fmt.Errorf("missing )")
			}
			p.next()
			return e, nil
		}
	}
	if t.kind == tEOF {
		return nil, fmt.Errorf("unexpected end of expression")
	}
	return nil, fmt.Errorf("unexpected %q", t.text)
}

// evaluation

func (e litExpr) eval(*Scope) (any, error) { return e.v, nil }

func (e varExpr) eval(s *Scope) (any, error) { return s.Vars[e.name], nil }

func (e msgExpr) eval(s *Scope) (any, error) { return s.Message(e.key), nil }

func (e propExpr) eval(s *Scope) (any, error) {
	o, err := e.obj.eval(s)
	if err != nil {
		return nil, err
	}
	if o == nil {
		if e.safe {
			return nil, nil
		}
		return nil, fmt.Errorf("property %q cannot be found on null", e.name)
	}
	if m, ok := o.(map[string]any); ok {
		return m[e.name], nil
	}
	return nil, fmt.Errorf("property %q cannot be found on %T", e.name, o)
}

func (e callExpr) eval(s *Scope) (any, error) {
	o, err := e.obj.eval(s)
	if err != nil {
		return nil, err
	}
	if o == nil {
		if e.safe {
			return nil, nil
		}
		return nil, fmt.Errorf("method %s() cannot be called on null", e.name)
	}
	var args []any
	for _, a := range e.args {
		v, err := a.eval(s)
		if err != nil {
			return nil, err
		}
		args = append(args, v)
	}
	str, ok := o.(string)
	if !ok {
		if e.name == "toString" && len(args) == 0 {
			return toString(o), nil
		}
		return nil, fmt.Errorf("method %s() not supported on %T", e.name, o)
	}
	arg := func() (string, error) {
		if len(args) != 1 {
			return "", fmt.Errorf("%s() takes one argument", e.name)
		}
		return toString(args[0]), nil
	}
	switch e.name {
	case "length":
		return float64(len(utf16.Encode([]rune(str)))), nil
	case "isEmpty":
		return str == "", nil
	case "trim":
		return strings.TrimFunc(str, func(r rune) bool { return r <= ' ' }), nil
	case "toUpperCase":
		return strings.ToUpper(str), nil
	case "toLowerCase":
		return strings.ToLower(str), nil
	case "toString":
		return str, nil
	case "equals", "equalsIgnoreCase", "contains", "startsWith", "endsWith":
		a, err := arg()
		if err != nil {
			return nil, err
		}
		switch e.name {
		case "equals":
			return args[0] != nil && str == a, nil
		case "equalsIgnoreCase":
			return args[0] != nil && strings.EqualFold(str, a), nil
		case "contains":
			return strings.Contains(str, a), nil
		case "startsWith":
			return strings.HasPrefix(str, a), nil
		default:
			return strings.HasSuffix(str, a), nil
		}
	}
	return nil, fmt.Errorf("method %s() not supported", e.name)
}

func (e unaryExpr) eval(s *Scope) (any, error) {
	v, err := e.x.eval(s)
	if err != nil {
		return nil, err
	}
	if e.op == "!" {
		return !truthy(v), nil
	}
	f, ok := v.(float64)
	if !ok {
		return nil, fmt.Errorf("cannot negate %T", v)
	}
	return -f, nil
}

func (e condExpr) eval(s *Scope) (any, error) {
	c, err := e.c.eval(s)
	if err != nil {
		return nil, err
	}
	if truthy(c) {
		return e.a.eval(s)
	}
	if e.b == nil {
		return nil, nil
	}
	return e.b.eval(s)
}

func (e elvisExpr) eval(s *Scope) (any, error) {
	a, err := e.a.eval(s)
	if err != nil {
		return nil, err
	}
	if a != nil {
		return a, nil
	}
	return e.b.eval(s)
}

func (e binExpr) eval(s *Scope) (any, error) {
	l, err := e.l.eval(s)
	if err != nil {
		return nil, err
	}
	switch e.op { // short circuit
	case "and":
		if !truthy(l) {
			return false, nil
		}
		r, err := e.r.eval(s)
		return truthy(r), err
	case "or":
		if truthy(l) {
			return true, nil
		}
		r, err := e.r.eval(s)
		return truthy(r), err
	}
	r, err := e.r.eval(s)
	if err != nil {
		return nil, err
	}
	switch e.op {
	case "==":
		return equal(l, r), nil
	case "!=":
		return !equal(l, r), nil
	case "+":
		lf, lok := l.(float64)
		rf, rok := r.(float64)
		if lok && rok {
			return lf + rf, nil
		}
		return toStringNull(l) + toStringNull(r), nil
	}
	lf, lok := l.(float64)
	rf, rok := r.(float64)
	if !lok || !rok {
		ls, lsok := l.(string)
		rs, rsok := r.(string)
		if lsok && rsok {
			switch e.op {
			case "<":
				return ls < rs, nil
			case ">":
				return ls > rs, nil
			case "<=":
				return ls <= rs, nil
			case ">=":
				return ls >= rs, nil
			}
		}
		return nil, fmt.Errorf("operator %s needs numbers, got %T and %T", e.op, l, r)
	}
	switch e.op {
	case "-":
		return lf - rf, nil
	case "*":
		return lf * rf, nil
	case "/":
		return lf / rf, nil
	case "%":
		return math.Mod(lf, rf), nil
	case "<":
		return lf < rf, nil
	case ">":
		return lf > rf, nil
	case "<=":
		return lf <= rf, nil
	case ">=":
		return lf >= rf, nil
	}
	return nil, fmt.Errorf("unknown operator %s", e.op)
}

func equal(a, b any) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	switch x := a.(type) {
	case string:
		y, ok := b.(string)
		return ok && x == y
	case float64:
		y, ok := b.(float64)
		return ok && x == y
	case bool:
		y, ok := b.(bool)
		return ok && x == y
	}
	return false
}

// truthy is Thymeleaf's EvaluationUtils.evaluateAsBoolean.
func truthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case float64:
		return x != 0
	case string:
		return !strings.EqualFold(x, "false") && !strings.EqualFold(x, "off") && !strings.EqualFold(x, "no")
	}
	return true
}

// toString renders a value for output (null -> "").
func toString(v any) string {
	if v == nil {
		return ""
	}
	return toStringNull(v)
}

func toStringNull(v any) string {
	switch x := v.(type) {
	case nil:
		return "null"
	case string:
		return x
	case bool:
		return strconv.FormatBool(x)
	case float64:
		if x == math.Trunc(x) && math.Abs(x) < 1e15 {
			return strconv.FormatInt(int64(x), 10)
		}
		return strconv.FormatFloat(x, 'f', -1, 64)
	}
	return fmt.Sprint(v)
}
