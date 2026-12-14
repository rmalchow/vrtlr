// Package i18n reproduces the message bundles and locale resolution of the
// Java vrtlr (Spring's ReloadableResourceBundleMessageSource with basename
// i18n/messages, LocaleChangeInterceptor on ?locale=, and the custom
// ChainedLocaleResolver: cookie "vrtlr_loc", then Accept-Language, then en_US).
package i18n

import (
	"io/fs"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"vrtlr/internal/config"
)

// CookieName is the locale cookie set by ?locale=.
const CookieName = "vrtlr_loc"

// Locale is a language/country pair (java.util.Locale without variants).
type Locale struct {
	Language string // lower case
	Country  string // upper case
}

// Default is what Tomcat reports when no Accept-Language header is present.
var Default = Locale{"en", "US"}

// String is the java.util.Locale toString form ("de_DE").
func (l Locale) String() string {
	if l.Country == "" {
		return l.Language
	}
	return l.Language + "_" + l.Country
}

// Tag is the BCP 47 form used for Content-Language and the cookie ("de-DE").
func (l Locale) Tag() string {
	if l.Language == "" {
		if l.Country == "" {
			return "und"
		}
		return "und-" + l.Country
	}
	if l.Country == "" {
		return l.Language
	}
	return l.Language + "-" + l.Country
}

// Parse accepts "de_DE", "de-DE", "de", "de_de" (Spring StringUtils.parseLocale).
func Parse(s string) (Locale, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return Locale{}, false
	}
	parts := strings.FieldsFunc(s, func(r rune) bool { return r == '_' || r == '-' })
	if len(parts) == 0 {
		return Locale{}, false
	}
	for _, p := range parts {
		for _, r := range p {
			if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9') {
				return Locale{}, false
			}
		}
	}
	l := Locale{Language: strings.ToLower(parts[0])}
	if len(parts) > 1 {
		l.Country = strings.ToUpper(parts[1])
	}
	return l, true
}

// Messages holds the default bundle and the de_DE bundle.
type Messages struct {
	def map[string]string
	de  map[string]string
}

// Load reads messages.properties and messages_de_DE.properties from fsys.
func Load(fsys fs.FS) (*Messages, error) {
	m := &Messages{}
	var err error
	if m.def, err = load(fsys, "messages.properties"); err != nil {
		return nil, err
	}
	if m.de, err = load(fsys, "messages_de_DE.properties"); err != nil {
		return nil, err
	}
	return m, nil
}

func load(fsys fs.FS, name string) (map[string]string, error) {
	f, err := fsys.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return config.ParseProperties(f)
}

// Get resolves a message. Spring's bundle lookup for locale de_DE tries
// messages_de_DE, messages_de, then (fallbackToSystemLocale, JVM default
// en_US) messages_en_US, messages_en, then messages. Only de_DE exists, so a
// plain "de" locale gets the default messages.
func (m *Messages) Get(l Locale, key string) (string, bool) {
	if l.Language == "de" && l.Country == "DE" {
		if v, ok := m.de[key]; ok {
			return v, true
		}
	}
	v, ok := m.def[key]
	return v, ok
}

// Resolve determines the request locale and, for ?locale=, sets the cookie.
func Resolve(w http.ResponseWriter, r *http.Request) Locale {
	if p := r.URL.Query().Get("locale"); p != "" {
		if l, ok := Parse(p); ok {
			http.SetCookie(w, &http.Cookie{Name: CookieName, Value: l.Tag(), Path: "/"})
			return l
		}
	}
	if c, err := r.Cookie(CookieName); err == nil {
		// Spring's cookie value may carry a time zone after a space.
		v, _, _ := strings.Cut(c.Value, " ")
		if l, ok := Parse(v); ok && !strings.EqualFold(l.Country, "zz") {
			return l
		}
	}
	return FromAcceptLanguage(r.Header.Get("Accept-Language"))
}

// FromAcceptLanguage mimics Tomcat's Request.getLocale(): highest q first,
// header order among equals, "*" and malformed entries ignored.
func FromAcceptLanguage(h string) Locale {
	type cand struct {
		l Locale
		q float64
		i int
	}
	var cs []cand
	for i, part := range strings.Split(h, ",") {
		tag, params, _ := strings.Cut(part, ";")
		tag = strings.TrimSpace(tag)
		q := 1.0
		for _, p := range strings.Split(params, ";") {
			k, v, ok := strings.Cut(strings.TrimSpace(p), "=")
			if ok && strings.TrimSpace(k) == "q" {
				if f, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil {
					q = f
				}
			}
		}
		if tag == "" || tag == "*" || q <= 0 {
			continue
		}
		l, ok := Parse(tag)
		if !ok {
			continue
		}
		cs = append(cs, cand{l, q, i})
	}
	if len(cs) == 0 {
		return Default
	}
	sort.SliceStable(cs, func(a, b int) bool { return cs[a].q > cs[b].q })
	return cs[0].l
}
