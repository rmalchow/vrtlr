package thyme

import (
	"bytes"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"vrtlr/internal/assets"
	"vrtlr/internal/i18n"
)

// The golden files were produced by the real Thymeleaf 3.0.11 with
// tools/thymeleaf-golden/Gold.java; the cases below mirror that file.

func link(id string, url, title, desc, image *string, mnemonic string) map[string]any {
	v := func(p *string) any {
		if p == nil {
			return nil
		}
		return *p
	}
	return map[string]any{"id": id, "url": v(url), "title": v(title), "desc": v(desc), "image": v(image), "mnemonic": mnemonic, "hash": nil}
}

func sp(s string) *string { return &s }

func messages(t *testing.T, loc i18n.Locale) func(string) string {
	m, err := i18n.Load(assets.I18N)
	if err != nil {
		t.Fatal(err)
	}
	return func(k string) string {
		v, ok := m.Get(loc, k)
		if !ok {
			return "??" + k + "_" + loc.String() + "??"
		}
		return v
	}
}

func TestGolden(t *testing.T) {
	inc := `<div class="alert">inc & <b>x</b></div>`
	full := link("aB3_-x", sp(`https://example.com/a?b=1&c="2"`), sp(`Title <&> "q" 'x'`), sp("Desc & more"), sp("https://example.com/i.png?a=1&b=2"), "word_one_two")
	empty := link("Zz9", sp("https://example.org/"), sp(""), sp(" "), sp(""), "alpha_beta_gamma")
	nul := link("Nn1", sp("http://example.net/x y"), nil, nil, nil, "m_n_o")
	noimg := link("Ab", sp("https://x.example/"), sp("T"), nil, nil, "a_b_c")
	meta := func(l map[string]any) string { return "10; url = " + l["url"].(string) }
	en, de := i18n.Locale{Language: "en", Country: "US"}, i18n.Locale{Language: "de", Country: "DE"}
	cases := []struct {
		tmpl, golden string
		loc          i18n.Locale
		vars         map[string]any
	}{
		{"index", "index_get_en", en, map[string]any{"include": inc}},
		{"index", "index_get_de", de, map[string]any{"include": inc}},
		{"index", "index_empty_en", en, map[string]any{"url": "", "hasError": false}},
		{"index", "index_error_en", en, map[string]any{"url": `foo"<&>'bar`, "hasError": true, "error": "invalid URL"}},
		{"index", "index_error_de", de, map[string]any{"url": "x", "hasError": true, "error": "URL too long"}},
		{"shortened", "shortened_full", en, map[string]any{"url": "example.com", "hasError": false, "mnemonic": "word_one_two", "target": "https://vrtlr.de/aB3_-x", "link": full, "include": inc, "qr": "data:image/png;base64,iVBORw0KGgo+/="}},
		{"shortened", "shortened_notitle", en, map[string]any{"url": "example.org", "hasError": false, "mnemonic": "alpha_<b>&", "target": "http://127.0.0.1:8080/Zz9", "link": empty, "include": inc, "qr": "data:image/png;base64,AAAA"}},
		{"shortened", "shortened_null", de, map[string]any{"url": "example.net", "hasError": false, "mnemonic": "m_n_o", "target": "http://127.0.0.1:8080/Nn1", "link": nul, "include": "", "qr": "data:image/png;base64,AAAA"}},
		{"longer", "longer_full", en, map[string]any{"link": full, "meta": meta(full), "include": inc}},
		{"longer", "longer_notitle", en, map[string]any{"link": empty, "meta": meta(empty), "include": inc}},
		{"longer", "longer_null", de, map[string]any{"link": nul, "meta": meta(nul), "include": inc}},
		{"longer", "longer_noimage", en, map[string]any{"link": noimg, "meta": meta(noimg), "include": inc}},
		{"shortened", "shortened_noimage", en, map[string]any{"url": "x", "hasError": false, "mnemonic": "a_b_c", "target": "https://vrtlr.de/Ab", "link": noimg, "include": inc, "qr": "data:image/png;base64,AAAA"}},
	}
	var logs bytes.Buffer
	e := New("classpath:/templates/", ".html", assets.Templates, log.New(&logs, "", 0))
	for _, c := range cases {
		t.Run(c.golden, func(t *testing.T) {
			var out bytes.Buffer
			if err := e.Render(&out, c.tmpl, &Scope{Vars: c.vars, Message: messages(t, c.loc)}); err != nil {
				t.Fatal(err)
			}
			compareGolden(t, out.String(), filepath.Join("testdata", "golden", c.golden+".html"))
		})
	}
	if strings.Contains(logs.String(), "WARN") {
		t.Errorf("unexpected warnings:\n%s", logs.String())
	}
}

func TestGoldenFeatures(t *testing.T) {
	var logs bytes.Buffer
	e := New("file:testdata/custom/", ".html", assets.Templates, log.New(&logs, "", 0))
	vars := map[string]any{"name": "Bob", "n": float64(5), "flag": true, "empty": "", "cls": "c1 c2",
		"url": "https://e.x/?a=1&b='2'", "markup": "<i>x</i> & y"}
	var out bytes.Buffer
	if err := e.Render(&out, "features", &Scope{Vars: vars, Message: messages(t, i18n.Locale{Language: "de", Country: "DE"})}); err != nil {
		t.Fatal(err)
	}
	compareGolden(t, out.String(), filepath.Join("testdata", "golden", "features.html"))
	if strings.Contains(logs.String(), "WARN") {
		t.Errorf("unexpected warnings:\n%s", logs.String())
	}
}

func compareGolden(t *testing.T, got, file string) {
	t.Helper()
	want, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if got == string(want) {
		return
	}
	g, w := strings.Split(got, "\n"), strings.Split(string(want), "\n")
	for i := 0; i < len(g) || i < len(w); i++ {
		var gl, wl string
		if i < len(g) {
			gl = g[i]
		}
		if i < len(w) {
			wl = w[i]
		}
		if gl != wl {
			t.Fatalf("%s differs at line %d:\n got: %.300q\nwant: %.300q", file, i+1, gl, wl)
		}
	}
	t.Fatalf("%s differs", file)
}

func TestFileOverrideAndFallback(t *testing.T) {
	dir := t.TempDir()
	write := func(s string) {
		p := filepath.Join(dir, "index.html")
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
		// make sure the mtime changes between writes
		ft := time.Now().Add(time.Duration(len(s)) * time.Second)
		os.Chtimes(p, ft, ft)
	}
	write(`<p th:if="${hasError}" class="e" th:text="${error}">x</p><a th:href="${u}">l</a>`)
	var logs bytes.Buffer
	e := New("file:"+dir+"/", "", assets.Templates, log.New(&logs, "", 0))
	render := func(name string, vars map[string]any) string {
		var out bytes.Buffer
		if err := e.Render(&out, name, &Scope{Vars: vars, Message: func(k string) string { return k }}); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	if got := render("index", map[string]any{"hasError": true, "error": "a<b", "u": "/x?a&b"}); got != `<p class="e">a&lt;b</p><a href="/x?a&amp;b">l</a>` {
		t.Fatalf("got %q", got)
	}
	if got := render("index", map[string]any{"hasError": false}); got != `<a href="">l</a>` {
		t.Fatalf("got %q", got)
	}
	write(`<b th:text="${'v2: ' + n}">old</b>`)
	if got := render("index", map[string]any{"n": float64(2)}); got != `<b>v2: 2</b>` {
		t.Fatalf("after change got %q", got)
	}
	// missing on disk -> embedded longer.html
	got := render("longer", map[string]any{"link": link("a", sp("https://e/"), nil, nil, nil, "m"), "meta": "10; url = https://e/"})
	if !strings.Contains(got, `<meta http-equiv = "refresh" content="10; url = https://e/" />`) {
		t.Fatal("fallback to embedded template failed")
	}
	if !strings.Contains(logs.String(), "longer.html not found") {
		t.Errorf("expected fallback warning, logs: %s", logs.String())
	}
}

func TestBrokenExpressionWarnsOnce(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "x.html"), []byte(`<p class="a" th:text="${a +}" th:each="i : ${l}">keep</p>`), 0o644)
	var logs bytes.Buffer
	e := New("file:"+dir, ".html", assets.Templates, log.New(&logs, "", 0))
	for range 3 {
		var out bytes.Buffer
		if err := e.Render(&out, "x", &Scope{Vars: map[string]any{}, Message: func(k string) string { return k }}); err != nil {
			t.Fatal(err)
		}
		if out.String() != `<p class="a">keep</p>` {
			t.Fatalf("got %q", out.String())
		}
	}
	if n := strings.Count(logs.String(), "WARN"); n != 2 {
		t.Fatalf("want 2 warnings (one per attribute), got %d:\n%s", n, logs.String())
	}
}
