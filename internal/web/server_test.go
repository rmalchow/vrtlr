package web

import (
	"bytes"
	"encoding/base64"
	"image/png"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"vrtlr/internal/assets"
	"vrtlr/internal/fetch"
	"vrtlr/internal/gen"
	"vrtlr/internal/i18n"
	"vrtlr/internal/service"
	"vrtlr/internal/store"
	"vrtlr/internal/thyme"
)

const host = "https://vrtlr.test/"

func newServer(t *testing.T, static ...string) *Server {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	mn, _ := gen.NewMnemonic(assets.Words)
	msgs, _ := i18n.Load(assets.I18N)
	lg := log.New(io.Discard, "", 0)
	svc := &service.Service{Store: st, Fetcher: fetch.New(), Mnemonic: mn, Log: lg}
	if len(static) == 0 {
		static = []string{"classpath:/public/"}
	}
	return New(Options{Host: host, Include: "<b>inc</b>", StaticLocations: static, EmbeddedPublic: assets.Public},
		svc, msgs, thyme.New("classpath:/templates/", ".html", assets.Templates, lg), lg)
}

func do(s http.Handler, method, target string, form url.Values, hdr ...string) *httptest.ResponseRecorder {
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	r := httptest.NewRequest(method, target, body)
	if form != nil {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	for i := 0; i+1 < len(hdr); i += 2 {
		r.Header.Set(hdr[i], hdr[i+1])
	}
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	return w
}

func target(t *testing.T) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/page":
			w.Header().Set("Content-Type", "text/html")
			w.Write([]byte(`<html><head><meta name="title" content="ignored"><meta property="og:title" content="A &lt;Title&gt;">` +
				`<meta property="og:description" content="Desc"><meta property="og:image" content="https://img/i.png?a=1&amp;b=2"></head></html>`))
		case "/bare":
			w.Header().Set("Content-Type", "text/html")
			w.Write([]byte(`<html><head><meta name="title" content="only plain"></head></html>`))
		case "/json":
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(`{}`))
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestIndexAndLocale(t *testing.T) {
	s := newServer(t)
	w := do(s, "GET", "/", nil)
	if w.Code != 200 || w.Header().Get("Content-Type") != "text/html;charset=UTF-8" || w.Header().Get("Content-Language") != "en-US" {
		t.Fatalf("%d %v", w.Code, w.Header())
	}
	b := w.Body.String()
	if !strings.Contains(b, "<title>vrtlr - your friendly URL shortener</title>") || !strings.Contains(b, `class="form-control" value="" autofocus`) || strings.Contains(b, "th:value") {
		t.Error("index render")
	}
	if strings.Contains(b, "^^^ invalid URL") {
		t.Error("error block must be hidden")
	}
	w = do(s, "GET", "/?locale=de_DE", nil)
	if !strings.Contains(w.Body.String(), "<title>vrtlr - dein freundlicher url shortener</title>") || w.Header().Get("Content-Language") != "de-DE" ||
		w.Header().Get("Set-Cookie") != "vrtlr_loc=de-DE; Path=/" {
		t.Errorf("locale param: %v", w.Header())
	}
	w = do(s, "GET", "/", nil, "Cookie", "vrtlr_loc=de-DE")
	if !strings.Contains(w.Body.String(), "dein freundlicher") {
		t.Error("cookie locale")
	}
	w = do(s, "GET", "/", nil, "Accept-Language", "de")
	if strings.Contains(w.Body.String(), "dein freundlicher") || w.Header().Get("Content-Language") != "de" {
		t.Error("plain de must use default messages")
	}
}

func TestShortenAndLonger(t *testing.T) {
	s := newServer(t)
	tg := target(t)

	if w := do(s, "POST", "/shrtn", url.Values{}); w.Code != 400 {
		t.Errorf("missing url: %d", w.Code)
	}
	w := do(s, "POST", "/shrtn", url.Values{"url": {"   "}})
	if w.Code != 200 || !strings.Contains(w.Body.String(), `value="   " autofocus`) || strings.Contains(w.Body.String(), "^^^ invalid URL") {
		t.Error("empty url")
	}
	w = do(s, "POST", "/shrtn", url.Values{"url": {"http://" + strings.Repeat("a", 1020)}})
	if !strings.Contains(w.Body.String(), "^^^ invalid URL") {
		t.Error("too long must show error block")
	}
	w = do(s, "POST", "/shrtn", url.Values{"url": {tg.URL + "/json"}})
	if !strings.Contains(w.Body.String(), "^^^ invalid URL") || !strings.Contains(w.Body.String(), `value="`+tg.URL+`/json"`) {
		t.Error("non-html must be invalid URL")
	}

	w = do(s, "POST", "/shrtn", url.Values{"url": {" " + tg.URL + "/page "}})
	b := w.Body.String()
	m := regexp.MustCompile(`<a href="https://vrtlr\.test/([0-9A-Za-z_-]{6})"><span style="font-size: 35">https://vrtlr\.test/([0-9A-Za-z_-]{6})</span></a>`).FindStringSubmatch(b)
	if m == nil || m[1] != m[2] {
		t.Fatalf("shortened render:\n%.2000s", b)
	}
	id := m[1]
	if !strings.Contains(b, "<h3>A &lt;Title&gt;</h3>") || !strings.Contains(b, `<img src="https://img/i.png?a=1&amp;b=2" width="100%">`) || !strings.Contains(b, "<p>Desc</p>") {
		t.Error("preview block")
	}
	qm := regexp.MustCompile(`<img src="data:image/png;base64,([^"]+)" width="100%">`).FindStringSubmatch(b)
	if qm == nil {
		t.Fatal("qr missing")
	}
	raw, _ := base64.StdEncoding.DecodeString(qm[1])
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil || img.Bounds().Dx() != 240 || img.Bounds().Dy() != 240 {
		t.Fatalf("qr image: %v %v", err, img)
	}

	// same trimmed input -> same link; normalised form is a different input
	w = do(s, "POST", "/shrtn", url.Values{"url": {tg.URL + "/page"}})
	if !strings.Contains(w.Body.String(), host+id) {
		t.Error("existing url should return the same id")
	}

	w = do(s, "GET", "/"+id, nil)
	b = w.Body.String()
	if w.Code != 200 || !strings.Contains(b, `<meta http-equiv = "refresh" content="10; url = `+tg.URL+`/page" />`) ||
		!strings.Contains(b, `<a href="`+tg.URL+`/page"><span style="font-size:40">`+tg.URL+`/page</span></a>`) || !strings.Contains(b, "<h5>A &lt;Title&gt;</h5>") {
		t.Errorf("longer render:\n%.3000s", b)
	}
	if do(s, "GET", "/"+id+"/", nil).Code != 200 {
		t.Error("trailing slash")
	}

	// og:title absent -> title "" -> no preview (Java stored ogTitle even if empty)
	w = do(s, "POST", "/shrtn", url.Values{"url": {tg.URL + "/bare"}})
	if strings.Contains(w.Body.String(), "only plain") {
		t.Error("plain title must not be used")
	}
}

func TestRoutes(t *testing.T) {
	s := newServer(t)
	w := do(s, "GET", "/nope", nil)
	if w.Code != 302 || w.Header().Get("Location") != host || w.Body.Len() != 0 {
		t.Errorf("unknown id: %d %v", w.Code, w.Header())
	}
	if w := do(s, "GET", "/vrtlr.svg", nil); w.Code != 302 {
		t.Errorf("/vrtlr.svg is a shortened id in Spring: %d", w.Code)
	}
	w = do(s, "GET", "/"+strings.Repeat("a", 21), nil)
	if w.Code != 200 || w.Body.Len() != 0 {
		t.Errorf("long id: %d %q", w.Code, w.Body.String())
	}
	w = do(s, "GET", "/favicon.ico", nil)
	if w.Code != 200 || w.Header().Get("Content-Type") != "image/x-icon;charset=UTF-8" || !bytes.Equal(w.Body.Bytes(), Favicon) {
		t.Errorf("favicon: %d %v", w.Code, w.Header())
	}
	pub, _ := os.ReadFile("../assets/public/favicon.ico")
	if !bytes.Equal(pub, Favicon) {
		t.Error("embedded favicon differs from public/favicon.ico")
	}
	w = do(s, "GET", "/dist/css/vrtlr.css", nil)
	if w.Code != 200 || w.Header().Get("Content-Type") != "text/css;charset=UTF-8" {
		t.Errorf("css: %d %v", w.Code, w.Header())
	}
	w = do(s, "GET", "/dist/css/noun_Arrow%20Right_5297.svg", nil)
	if w.Code != 200 || w.Header().Get("Content-Type") != "image/svg+xml;charset=UTF-8" {
		t.Errorf("svg with space: %d", w.Code)
	}
	w = do(s, "GET", "/dist/nope.css", nil)
	if w.Code != 404 || !strings.Contains(w.Body.String(), `"status":404`) {
		t.Errorf("404: %d %s", w.Code, w.Body.String())
	}
	w = do(s, "GET", "/dist/nope.css", nil, "Accept", "text/html")
	if !strings.Contains(w.Body.String(), "Whitelabel Error Page") {
		t.Error("whitelabel")
	}
	if w := do(s, "POST", "/", url.Values{}); w.Code != 405 {
		t.Errorf("POST /: %d", w.Code)
	}
	if w := do(s, "GET", "/../../etc/passwd/x", nil); w.Code != 404 {
		t.Errorf("traversal: %d", w.Code)
	}
	w = do(s, "GET", "/actuator/health", nil)
	if w.Code != 200 || w.Body.String() != `{"status":"UP"}` {
		t.Errorf("health: %d %s", w.Code, w.Body.String())
	}
}

func TestStaticOverride(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "dist", "css"), 0o755)
	os.WriteFile(filepath.Join(dir, "dist", "css", "vrtlr.css"), []byte("custom"), 0o644)
	s := newServer(t, "file:"+dir+"/", "classpath:/public/")
	if w := do(s, "GET", "/dist/css/vrtlr.css", nil); w.Body.String() != "custom" {
		t.Error("file: location must win")
	}
	if w := do(s, "GET", "/dist/css/bootstrap.min.css", nil); w.Code != 200 || w.Body.Len() < 1000 {
		t.Error("fallback to classpath:/public/")
	}
}
