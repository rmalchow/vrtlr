package web

import (
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"strings"
	"time"
)

// errorPage mimics Spring Boot 2.2's BasicErrorController: the "Whitelabel
// Error Page" for browsers (Accept: text/html), JSON otherwise.
func (s *Server) errorPage(w http.ResponseWriter, r *http.Request, status int, message string) {
	now := time.Now()
	if strings.Contains(r.Header.Get("Accept"), "text/html") {
		w.Header().Set("Content-Type", "text/html;charset=UTF-8")
		w.WriteHeader(status)
		fmt.Fprintf(w, "<html><body><h1>Whitelabel Error Page</h1><p>This application has no explicit mapping for /error, so you are seeing this as a fallback.</p><div id='created'>%s</div><div>There was an unexpected error (type=%s, status=%d).</div><div>%s</div></body></html>",
			now.UTC().Format("Mon Jan 02 15:04:05 GMT 2006"), html.EscapeString(http.StatusText(status)), status, html.EscapeString(message))
		return
	}
	type body struct {
		Timestamp string `json:"timestamp"`
		Status    int    `json:"status"`
		Error     string `json:"error"`
		Message   string `json:"message"`
		Path      string `json:"path"`
	}
	b, _ := json.Marshal(body{now.Format("2006-01-02T15:04:05.000-0700"), status, http.StatusText(status), message, r.URL.Path})
	w.Header().Set("Content-Type", "application/json;charset=UTF-8")
	w.WriteHeader(status)
	w.Write(b)
}

func (s *Server) methodNotAllowed(w http.ResponseWriter, r *http.Request, allow string) {
	w.Header().Set("Allow", allow)
	s.errorPage(w, r, http.StatusMethodNotAllowed, "Request method '"+r.Method+"' not supported")
}

// actuator serves the endpoints spring-boot-starter-actuator exposed over
// HTTP by default: /actuator, /actuator/health, /actuator/info.
func (s *Server) actuator(w http.ResponseWriter, r *http.Request, p string) bool {
	p = strings.TrimSuffix(p, "/")
	if p != "/actuator" && p != "/actuator/health" && p != "/actuator/info" {
		return false
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		s.methodNotAllowed(w, r, "GET")
		return true
	}
	ct := "application/vnd.spring-boot.actuator.v3+json"
	if a := r.Header.Get("Accept"); strings.Contains(a, "application/json") && !strings.Contains(a, "actuator") {
		ct = "application/json"
	}
	w.Header().Set("Content-Type", ct)
	switch p {
	case "/actuator/health":
		if _, err := s.Service.Store.Count(); err != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			w.Write([]byte(`{"status":"DOWN"}`))
			return true
		}
		w.Write([]byte(`{"status":"UP"}`))
	case "/actuator/info":
		w.Write([]byte(`{}`))
	default:
		base := "http://" + r.Host + "/actuator"
		fmt.Fprintf(w, `{"_links":{"self":{"href":%q,"templated":false},"health":{"href":%q,"templated":false},"health-path":{"href":%q,"templated":true},"info":{"href":%q,"templated":false}}}`,
			base, base+"/health", base+"/health/{*path}", base+"/info")
	}
	return true
}
