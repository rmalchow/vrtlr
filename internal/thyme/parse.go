// Package thyme renders a subset of Thymeleaf 3 (HTML mode) templates.
//
// The template source is split into raw text and elements without
// normalising anything: markup that carries no th:* attribute is written out
// byte for byte (whitespace, comments, inline SVG, scripts), which is what
// Thymeleaf's AttoParser-based engine does as well. Elements carrying th:*
// attributes are processed: the th:* attributes disappear, the attributes
// they set appear in their place, th:text/th:utext replace the element body
// and th:if/th:unless may drop the whole element.
package thyme

import (
	"strings"
)

type node interface{}

type text string

type attr struct {
	ws    string // whitespace in front of the attribute
	raw   string // the attribute as written: name [ws = ws value]
	name  string // as written
	value string // value without quotes, not entity-decoded
}

type element struct {
	name      string
	lname     string
	attrs     []attr
	tail      string // whitespace + ">" or "/>"
	selfClose bool
	children  []node
	end       string // raw end tag, "" if none
	hasTh     bool
}

var voidElements = map[string]bool{
	"area": true, "base": true, "br": true, "col": true, "command": true, "embed": true, "hr": true,
	"img": true, "input": true, "keygen": true, "link": true, "meta": true, "param": true,
	"source": true, "track": true, "wbr": true,
}

var rawTextElements = map[string]bool{"script": true, "style": true, "textarea": true, "title": true}

func isSpace(c byte) bool { return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' }

func isLetter(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }

// parse builds the node tree. Unbalanced markup is handled leniently: an
// end tag closes the nearest open element with that name (and everything
// opened inside it); an end tag without an open element stays text.
func parse(src string) []node {
	root := &element{}
	stack := []*element{root}
	top := func() *element { return stack[len(stack)-1] }
	var txt strings.Builder
	flush := func() {
		if txt.Len() > 0 {
			top().children = append(top().children, text(txt.String()))
			txt.Reset()
		}
	}
	pos := 0
	for pos < len(src) {
		i := strings.IndexByte(src[pos:], '<')
		if i < 0 {
			txt.WriteString(src[pos:])
			break
		}
		txt.WriteString(src[pos : pos+i])
		pos += i
		rest := src[pos:]
		switch {
		case strings.HasPrefix(rest, "<!--"):
			e := strings.Index(rest[4:], "-->")
			n := len(rest)
			if e >= 0 {
				n = 4 + e + 3
			}
			txt.WriteString(rest[:n])
			pos += n
		case strings.HasPrefix(rest, "<![CDATA["):
			e := strings.Index(rest, "]]>")
			n := len(rest)
			if e >= 0 {
				n = e + 3
			}
			txt.WriteString(rest[:n])
			pos += n
		case strings.HasPrefix(rest, "<!") || strings.HasPrefix(rest, "<?"):
			e := strings.IndexByte(rest, '>')
			n := len(rest)
			if e >= 0 {
				n = e + 1
			}
			txt.WriteString(rest[:n])
			pos += n
		case strings.HasPrefix(rest, "</") && len(rest) > 2 && isLetter(rest[2]):
			e := strings.IndexByte(rest, '>')
			if e < 0 {
				txt.WriteString(rest)
				pos = len(src)
				continue
			}
			endTag := rest[:e+1]
			name := strings.ToLower(strings.TrimRightFunc(endTag[2:e], func(r rune) bool { return r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '\f' }))
			match := -1
			for k := len(stack) - 1; k > 0; k-- {
				if stack[k].lname == name {
					match = k
					break
				}
			}
			if match < 0 {
				txt.WriteString(endTag)
			} else {
				flush()
				stack[match].end = endTag
				stack = stack[:match]
			}
			pos += e + 1
		case len(rest) > 1 && isLetter(rest[1]):
			el, n, ok := parseStartTag(rest)
			if !ok {
				txt.WriteByte('<')
				pos++
				continue
			}
			flush()
			pos += n
			top().children = append(top().children, el)
			if el.selfClose || voidElements[el.lname] {
				continue
			}
			if rawTextElements[el.lname] {
				closeTag := "</" + el.lname
				lower := strings.ToLower(src[pos:])
				k := 0
				for {
					j := strings.Index(lower[k:], closeTag)
					if j < 0 {
						k = -1
						break
					}
					k += j
					after := k + len(closeTag)
					if after < len(lower) && (lower[after] == '>' || isSpace(lower[after])) {
						break
					}
					k = after
				}
				if k < 0 {
					el.children = append(el.children, text(src[pos:]))
					pos = len(src)
					continue
				}
				if k > 0 {
					el.children = append(el.children, text(src[pos:pos+k]))
				}
				e := strings.IndexByte(src[pos+k:], '>')
				el.end = src[pos+k : pos+k+e+1]
				pos += k + e + 1
				continue
			}
			stack = append(stack, el)
		default:
			txt.WriteByte('<')
			pos++
		}
	}
	flush()
	return root.children
}

// parseStartTag parses "<name attrs... >" at the start of s.
func parseStartTag(s string) (*element, int, bool) {
	p := 1
	for p < len(s) && !isSpace(s[p]) && s[p] != '>' && !(s[p] == '/' && p+1 < len(s) && s[p+1] == '>') {
		p++
	}
	el := &element{name: s[1:p]}
	el.lname = strings.ToLower(el.name)
	for {
		wsStart := p
		for p < len(s) && isSpace(s[p]) {
			p++
		}
		ws := s[wsStart:p]
		if p >= len(s) {
			return nil, 0, false
		}
		if s[p] == '>' {
			el.tail = ws + ">"
			return el, p + 1, true
		}
		if s[p] == '/' && p+1 < len(s) && s[p+1] == '>' {
			el.tail = ws + "/>"
			el.selfClose = true
			return el, p + 2, true
		}
		aStart := p
		for p < len(s) && !isSpace(s[p]) && s[p] != '=' && s[p] != '>' && !(s[p] == '/' && p+1 < len(s) && s[p+1] == '>') {
			p++
		}
		if p == aStart { // stray '='
			p++
		}
		a := attr{ws: ws, name: s[aStart:p]}
		// optional "= value", whitespace allowed around '='
		q := p
		for q < len(s) && isSpace(s[q]) {
			q++
		}
		if q < len(s) && s[q] == '=' && p > aStart && s[aStart] != '=' {
			q++
			for q < len(s) && isSpace(s[q]) {
				q++
			}
			if q >= len(s) {
				return nil, 0, false
			}
			switch s[q] {
			case '"', '\'':
				e := strings.IndexByte(s[q+1:], s[q])
				if e < 0 {
					return nil, 0, false
				}
				a.value = s[q+1 : q+1+e]
				p = q + 1 + e + 1
			default:
				v := q
				for v < len(s) && !isSpace(s[v]) && s[v] != '>' {
					v++
				}
				a.value = s[q:v]
				p = v
			}
		}
		a.raw = s[aStart:p]
		if isTh(a.name) {
			el.hasTh = true
		}
		el.attrs = append(el.attrs, a)
	}
}

// thName returns the processor name of a th:* / data-th-* attribute.
func thName(name string) (string, bool) {
	l := strings.ToLower(name)
	switch {
	case strings.HasPrefix(l, "th:"):
		return l[3:], true
	case strings.HasPrefix(l, "data-th-"):
		return l[8:], true
	case l == "xmlns:th":
		return "xmlns", true
	}
	return "", false
}

func isTh(name string) bool {
	_, ok := thName(name)
	return ok
}
