package thyme

import (
	"bytes"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/html"
)

// Engine loads and renders templates. Templates come from a file: prefix
// directory when configured (re-parsed when the file changes), else from the
// embedded fallback.
type Engine struct {
	dir      string // "" = embedded only
	suffix   string
	embedded fs.FS
	log      *log.Logger

	mu     sync.Mutex
	cache  map[string]*compiled // key: "embed:<name>" or file path
	warned map[string]bool
}

type compiled struct {
	nodes   []node
	modTime time.Time
	size    int64
	origin  string
}

// New creates an engine. prefix is spring.thymeleaf.prefix
// ("classpath:/templates/" or "file:/some/dir/"), suffix spring.thymeleaf.suffix.
func New(prefix, suffix string, embedded fs.FS, logger *log.Logger) *Engine {
	if logger == nil {
		logger = log.Default()
	}
	e := &Engine{suffix: suffix, embedded: embedded, log: logger, cache: map[string]*compiled{}, warned: map[string]bool{}}
	if e.suffix == "" {
		e.suffix = ".html"
	}
	prefix = strings.TrimSpace(prefix)
	switch {
	case strings.HasPrefix(prefix, "file:"):
		e.dir = strings.TrimPrefix(prefix, "file:")
		if strings.HasPrefix(e.dir, "//") { // file:///x
			e.dir = e.dir[2:]
		}
		logger.Printf("templates: %s (falling back to built-in templates for missing files)", e.dir)
	case prefix == "" || prefix == "classpath:/templates/" || prefix == "classpath:templates/" || prefix == "classpath:/templates":
	default:
		logger.Printf("templates: prefix %q is not supported (only file: and classpath:/templates/), using built-in templates", prefix)
	}
	return e
}

func (e *Engine) warnOnce(key, format string, args ...any) {
	e.mu.Lock()
	seen := e.warned[key]
	e.warned[key] = true
	e.mu.Unlock()
	if !seen {
		e.log.Printf("WARN "+format, args...)
	}
}

func (e *Engine) load(name string) (*compiled, error) {
	file := name + e.suffix
	if e.dir != "" {
		p := filepath.Join(e.dir, filepath.FromSlash(file))
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			e.mu.Lock()
			c := e.cache[p]
			e.mu.Unlock()
			if c != nil && c.modTime.Equal(st.ModTime()) && c.size == st.Size() {
				return c, nil
			}
			b, err := os.ReadFile(p)
			if err == nil {
				c = &compiled{nodes: parse(string(b)), modTime: st.ModTime(), size: st.Size(), origin: p}
				e.mu.Lock()
				e.cache[p] = c
				e.mu.Unlock()
				return c, nil
			}
			e.warnOnce("read:"+p, "template %s: %v, using built-in", p, err)
		} else {
			e.warnOnce("missing:"+p, "template %s not found, using built-in %s", p, file)
		}
	}
	key := "embed:" + file
	e.mu.Lock()
	c := e.cache[key]
	e.mu.Unlock()
	if c != nil {
		return c, nil
	}
	b, err := fs.ReadFile(e.embedded, file)
	if err != nil {
		return nil, fmt.Errorf("template %q: %w", name, err)
	}
	c = &compiled{nodes: parse(string(b)), origin: "built-in " + file}
	e.mu.Lock()
	e.cache[key] = c
	e.mu.Unlock()
	return c, nil
}

// Render writes template name with the given variables.
func (e *Engine) Render(w io.Writer, name string, scope *Scope) error {
	c, err := e.load(name)
	if err != nil {
		return err
	}
	var buf bytes.Buffer
	r := &renderer{e: e, origin: c.origin, scope: scope, w: &buf}
	r.nodes(c.nodes)
	_, err = w.Write(buf.Bytes())
	return err
}

type renderer struct {
	e      *Engine
	origin string
	scope  *Scope
	w      *bytes.Buffer
}

func (r *renderer) warn(attrName, value string, err error) {
	r.e.warnOnce(r.origin+"|"+attrName+"|"+value, "template %s: %s=%q: %v (attribute ignored)", r.origin, attrName, value, err)
}

func (r *renderer) eval(a attr) (any, bool) {
	return r.evalSrc(a.name, html.UnescapeString(a.value))
}

func (r *renderer) evalSrc(attrName, src string) (any, bool) {
	ex, err := compile(src)
	if err == nil {
		var v any
		if v, err = ex.eval(r.scope); err == nil {
			return v, true
		}
	}
	r.warn(attrName, src, err)
	return nil, false
}

func (r *renderer) nodes(ns []node) {
	for _, n := range ns {
		switch t := n.(type) {
		case text:
			r.text(string(t))
		case *element:
			r.element(t)
		}
	}
}

// text handles [[...]] (escaped) and [(...)] (unescaped) inlined expressions.
func (r *renderer) text(s string) {
	if !strings.Contains(s, "[[") && !strings.Contains(s, "[(") {
		r.w.WriteString(s)
		return
	}
	for {
		i := strings.Index(s, "[[")
		j := strings.Index(s, "[(")
		if i < 0 && j < 0 {
			r.w.WriteString(s)
			return
		}
		raw := false
		closeMark := "]]"
		if i < 0 || (j >= 0 && j < i) {
			i, raw, closeMark = j, true, ")]"
		}
		k := strings.Index(s[i+2:], closeMark)
		if k < 0 {
			r.w.WriteString(s)
			return
		}
		r.w.WriteString(s[:i])
		src := s[i+2 : i+2+k]
		ex, err := compile(src)
		var v any
		if err == nil {
			v, err = ex.eval(r.scope)
		}
		if err != nil {
			r.warn("inline", src, err)
			r.w.WriteString(s[i : i+2+k+2])
		} else if raw {
			r.w.WriteString(toString(v))
		} else {
			r.w.WriteString(Escape(toString(v)))
		}
		s = s[i+2+k+2:]
	}
}

// Attributes whose th:* processor keeps them (as "") when the value is null
// or empty; all other attribute setters remove the attribute in that case.
var nonRemovable = map[string]bool{"href": true, "src": true, "value": true, "action": true, "method": true, "name": true, "type": true}

var booleanAttrs = map[string]bool{
	"async": true, "autofocus": true, "autoplay": true, "checked": true, "controls": true, "declare": true,
	"default": true, "defer": true, "disabled": true, "formnovalidate": true, "hidden": true, "ismap": true,
	"loop": true, "multiple": true, "novalidate": true, "nowrap": true, "open": true, "pubdate": true,
	"readonly": true, "required": true, "reversed": true, "selected": true, "scoped": true, "seamless": true,
}

// ignoredQuietly are processors that only influence features this engine
// does not have; the attribute is dropped without a warning.
var ignoredQuietly = map[string]bool{"inline": true, "fragment": true, "xmlns": true}

type outAttr struct {
	ws, text, lname string
	gone            bool
}

func (r *renderer) element(el *element) {
	if !el.hasTh {
		r.w.WriteString("<" + el.name)
		for _, a := range el.attrs {
			r.w.WriteString(a.ws + a.raw)
		}
		r.w.WriteString(el.tail)
		r.nodes(el.children)
		r.w.WriteString(el.end)
		return
	}
	// conditionals first (Thymeleaf precedence)
	for _, a := range el.attrs {
		p, ok := thName(a.name)
		if !ok || (p != "if" && p != "unless") {
			continue
		}
		v, ok := r.eval(a)
		if !ok {
			continue
		}
		if truthy(v) == (p == "unless") {
			return
		}
	}
	out := make([]outAttr, len(el.attrs))
	for i, a := range el.attrs {
		out[i] = outAttr{ws: a.ws, text: a.raw, lname: strings.ToLower(a.name)}
	}
	set := func(idx int, name string, v any, removeIfEmpty bool) {
		lname := strings.ToLower(name)
		existing := -1
		for i := range out {
			if !out[i].gone && out[i].lname == lname && i != idx {
				existing = i
				break
			}
		}
		if v == nil || (removeIfEmpty && toString(v) == "") {
			if v == nil && !removeIfEmpty {
				v = ""
			} else {
				out[idx].gone = true
				if existing >= 0 {
					out[existing].gone = true
				}
				return
			}
		}
		t := name + `="` + Escape(toString(v)) + `"`
		if existing >= 0 {
			out[existing].text = t
			out[idx].gone = true
			return
		}
		out[idx] = outAttr{ws: out[idx].ws, text: t, lname: lname}
	}
	var body *string
	block := false
	// th:attr before individual setters, text/utext last
	order := make([]int, 0, len(el.attrs))
	for pass := 0; pass < 3; pass++ {
		for i, a := range el.attrs {
			p, ok := thName(a.name)
			if !ok {
				continue
			}
			rank := 1
			switch p {
			case "attr":
				rank = 0
			case "text", "utext":
				rank = 2
			}
			if rank == pass {
				order = append(order, i)
			}
		}
	}
	for _, i := range order {
		a := el.attrs[i]
		p, _ := thName(a.name)
		switch {
		case p == "if" || p == "unless" || ignoredQuietly[p]:
			out[i].gone = true
		case p == "text" || p == "utext":
			out[i].gone = true
			if v, ok := r.eval(a); ok {
				s := toString(v)
				if p == "text" {
					s = Escape(s)
				}
				body = &s
			}
		case p == "attr":
			var parts []string
			for _, assign := range splitTopLevel(html.UnescapeString(a.value)) {
				n, src, ok := strings.Cut(assign, "=")
				n = strings.TrimSpace(n)
				if !ok || n == "" {
					r.warn(a.name, a.value, fmt.Errorf("bad assignment %q", assign))
					continue
				}
				v, ok := r.evalSrc(a.name, src)
				if !ok {
					continue
				}
				ln := strings.ToLower(n)
				done := false
				for k := range out {
					if k != i && !out[k].gone && out[k].lname == ln {
						if v == nil {
							out[k].gone = true
						} else {
							out[k].text = n + `="` + Escape(toString(v)) + `"`
						}
						done = true
						break
					}
				}
				if !done && v != nil {
					parts = append(parts, n+`="`+Escape(toString(v))+`"`)
				}
			}
			if len(parts) == 0 {
				out[i].gone = true
			} else {
				out[i].text = strings.Join(parts, " ")
				out[i].lname = "\x00"
			}
		case p == "block":
			out[i].gone = true
		case booleanAttrs[p]:
			if v, ok := r.eval(a); ok && truthy(v) {
				set(i, p, p, false)
			} else {
				out[i].gone = true
			}
		case p == "alt-title" || p == "lang-xmllang":
			out[i].gone = true
			r.warn(a.name, a.value, fmt.Errorf("th:%s is not supported", p))
		case isUnsupported(p):
			out[i].gone = true
			r.warn(a.name, a.value, fmt.Errorf("th:%s is not supported", p))
		default:
			v, ok := r.eval(a)
			if !ok {
				out[i].gone = true
				continue
			}
			set(i, p, v, !nonRemovable[p])
		}
	}
	if el.lname == "th:block" {
		block = true
	}
	if !block {
		// Thymeleaf drops a removed attribute together with the whitespace
		// that follows it (the next attribute keeps the removed one's
		// leading whitespace); a removed last attribute takes its leading
		// whitespace with it.
		r.w.WriteString("<" + el.name)
		pending, havePending := "", false
		for _, o := range out {
			if o.gone {
				if !havePending {
					pending, havePending = o.ws, true
				}
				continue
			}
			ws := o.ws
			if havePending {
				ws, havePending = pending, false
			}
			r.w.WriteString(ws + o.text)
		}
		r.w.WriteString(el.tail)
	}
	if body != nil {
		r.w.WriteString(*body)
	} else {
		r.nodes(el.children)
	}
	if !block {
		r.w.WriteString(el.end)
	}
}

func isUnsupported(p string) bool {
	switch p {
	case "each", "with", "object", "replace", "insert", "include", "substituteby", "remove", "switch", "case",
		"classappend", "styleappend", "attrappend", "attrprepend", "assert", "ref", "field", "errors", "errorclass":
		return true
	}
	return false
}

// splitTopLevel splits th:attr assignments on commas outside quotes/braces.
func splitTopLevel(s string) []string {
	var out []string
	depth, start := 0, 0
	inStr := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case inStr:
			if c == '\'' {
				inStr = false
			}
		case c == '\'':
			inStr = true
		case c == '{' || c == '(':
			depth++
		case c == '}' || c == ')':
			depth--
		case c == ',' && depth == 0:
			out = append(out, s[start:i])
			start = i + 1
		}
	}
	return append(out, s[start:])
}

// Escape is unbescape's HtmlEscape.escapeHtml4Xml, used by Thymeleaf for
// th:text and attribute values.
func Escape(s string) string {
	if !strings.ContainsAny(s, `&<>"'`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '&':
			b.WriteString("&amp;")
		case '<':
			b.WriteString("&lt;")
		case '>':
			b.WriteString("&gt;")
		case '"':
			b.WriteString("&quot;")
		case '\'':
			b.WriteString("&#39;")
		default:
			b.WriteByte(s[i])
		}
	}
	return b.String()
}
