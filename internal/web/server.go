// Package web is the HTTP layer: VrtlrController, static resources, Spring
// Boot's favicon mapping, error responses and actuator health/info.
package web

import (
	"bytes"
	"encoding/base64"
	"image/png"
	"io/fs"
	"log"
	"net/http"
	"strings"
	"unicode/utf16"

	"github.com/boombuler/barcode"
	"github.com/boombuler/barcode/qr"

	"vrtlr/internal/i18n"
	"vrtlr/internal/service"
	"vrtlr/internal/store"
	"vrtlr/internal/thyme"
)

// Server handles all requests.
type Server struct {
	Host     string
	Include  string
	Service  *service.Service
	Messages *i18n.Messages
	Engine   *thyme.Engine
	Log      *log.Logger
	static   []staticLocation
}

// Options configure New.
type Options struct {
	Host, Include   string
	StaticLocations []string // spring.resources.static-locations
	EmbeddedPublic  fs.FS
}

// New builds a server.
func New(o Options, svc *service.Service, msgs *i18n.Messages, eng *thyme.Engine, lg *log.Logger) *Server {
	if lg == nil {
		lg = log.Default()
	}
	return &Server{Host: o.Host, Include: o.Include, Service: svc, Messages: msgs, Engine: eng, Log: lg,
		static: newStatic(o.StaticLocations, o.EmbeddedPublic)}
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Path
	if p == "" {
		p = "/"
	}
	get := r.Method == http.MethodGet || r.Method == http.MethodHead

	// Spring Boot 2.2 FaviconConfiguration: "**/favicon.ico" has the
	// highest precedence and serves favicon.ico from the static locations.
	if get && (p == "/favicon.ico" || strings.HasSuffix(p, "/favicon.ico")) {
		if !s.serveStatic(w, r, "favicon.ico") {
			w.Header().Set("Content-Type", "image/x-icon;charset=UTF-8")
			w.Write(Favicon)
		}
		return
	}
	if strings.HasPrefix(p, "/actuator") && s.actuator(w, r, p) {
		return
	}

	loc := i18n.Resolve(w, r) // LocaleChangeInterceptor + ChainedLocaleResolver

	if p == "/shrtn" && r.Method == http.MethodPost {
		s.shorten(w, r, loc)
		return
	}
	if p == "/" {
		if !get {
			s.methodNotAllowed(w, r, "GET")
			return
		}
		s.render(w, loc, "index", map[string]any{"include": s.Include})
		return
	}
	// /{shortened}: one path segment (Spring's trailing slash match included)
	seg := strings.TrimPrefix(strings.TrimSuffix(p, "/"), "/")
	if seg != "" && !strings.Contains(seg, "/") {
		if !get {
			s.methodNotAllowed(w, r, "GET")
			return
		}
		if i := strings.IndexByte(seg, ';'); i >= 0 { // Spring strips ;matrix/jsessionid content
			seg = seg[:i]
		}
		s.longer(w, r, loc, seg)
		return
	}
	if !get {
		s.methodNotAllowed(w, r, "GET, HEAD")
		return
	}
	if s.serveStatic(w, r, p) {
		return
	}
	s.errorPage(w, r, http.StatusNotFound, "No message available")
}

func javaLen(s string) int { return len(utf16.Encode([]rune(s))) }

// shorten is POST /shrtn.
func (s *Server) shorten(w http.ResponseWriter, r *http.Request, loc i18n.Locale) {
	if err := r.ParseForm(); err != nil {
		s.errorPage(w, r, http.StatusBadRequest, err.Error())
		return
	}
	vals, ok := r.Form["url"]
	if !ok {
		s.errorPage(w, r, http.StatusBadRequest, "Required String parameter 'url' is not present")
		return
	}
	raw := strings.Join(vals, ",") // Spring's String[] -> String conversion
	model := map[string]any{"url": raw, "hasError": false}
	url := strings.TrimFunc(raw, func(r rune) bool { return r <= ' ' }) // String.trim()
	if url == "" {
		s.render(w, loc, "index", model)
		return
	}
	if javaLen(url) > 1024 {
		model["hasError"], model["error"] = true, "URL too long"
		s.render(w, loc, "index", model)
		return
	}
	l, err := s.Service.Create(url)
	if err == nil {
		target := s.Host + l.ID
		var qrURI string
		qrURI, err = qrDataURI(target)
		if err == nil {
			model["mnemonic"] = deref(l.Mnemonic)
			model["target"] = target
			model["link"] = LinkModel(l)
			model["include"] = s.Include
			model["qr"] = qrURI
			s.render(w, loc, "shortened", model)
			return
		}
	}
	model["hasError"], model["error"] = true, err.Error()
	s.render(w, loc, "index", model)
}

// longer is GET /{shortened}.
func (s *Server) longer(w http.ResponseWriter, r *http.Request, loc i18n.Locale, id string) {
	if javaLen(id) > 20 {
		return // controller returned null: empty 200
	}
	l, err := s.Service.Get(id)
	if err != nil {
		s.Log.Printf("get %q: %v", id, err)
		s.errorPage(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	if l == nil {
		// HttpServletResponse.sendRedirect: 302, Location, no body
		w.Header().Set("Location", s.Host)
		w.WriteHeader(http.StatusFound)
		return
	}
	s.render(w, loc, "longer", map[string]any{
		"link":    LinkModel(l),
		"meta":    "10; url = " + strOrNull(l.URL),
		"include": s.Include,
	})
}

func (s *Server) render(w http.ResponseWriter, loc i18n.Locale, name string, vars map[string]any) {
	var buf bytes.Buffer
	scope := &thyme.Scope{Vars: vars, Message: func(k string) string {
		if v, ok := s.Messages.Get(loc, k); ok {
			return v
		}
		return "??" + k + "_" + loc.String() + "??"
	}}
	if err := s.Engine.Render(&buf, name, scope); err != nil {
		s.Log.Printf("render %s: %v", name, err)
		http.Error(w, "template error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html;charset=UTF-8")
	w.Header().Set("Content-Language", loc.Tag())
	w.Write(buf.Bytes())
}

// LinkModel exposes a row to templates as the Java Shrtnd bean did
// (getUrl, getTitle, getDesc, getImage, getMnemonic, getHash, getId).
func LinkModel(l *store.Link) map[string]any {
	v := func(p *string) any {
		if p == nil {
			return nil
		}
		return *p
	}
	return map[string]any{"id": l.ID, "url": v(l.URL), "title": v(l.Title), "desc": v(l.Desc),
		"image": v(l.Image), "mnemonic": v(l.Mnemonic), "hash": v(l.Hash)}
}

func deref(p *string) any {
	if p == nil {
		return nil
	}
	return *p
}

func strOrNull(p *string) string {
	if p == nil {
		return "null"
	}
	return *p
}

// qrDataURI renders content as a 240x240 QR code PNG data URI (zxing used
// error correction L, margin 0, UTF-8, 240x240; the code is scaled by an
// integer factor and centred, like zxing's QRCodeWriter).
func qrDataURI(content string) (string, error) {
	code, err := qr.Encode(content, qr.L, qr.Auto)
	if err != nil {
		return "", err
	}
	code, err = barcode.Scale(code, 240, 240)
	if err != nil {
		return "", err
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, code); err != nil {
		return "", err
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes()), nil
}
