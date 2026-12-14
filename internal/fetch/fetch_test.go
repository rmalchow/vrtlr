package fetch

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

const page = `<html><head><meta name="title" content="plain title"><meta name="description" content="plain desc">
<meta property="og:title" content="OG &amp; Title"><meta property="og:title" content="second">
<meta property=" OG:Description " content="og desc"><meta property="og:image" content="https://img/x.png"></head><body></body></html>`

func TestGet(t *testing.T) {
	var ua string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ua = r.UserAgent()
		switch r.URL.Path {
		case "/redirect":
			http.Redirect(w, r, "/page", http.StatusMovedPermanently)
		case "/page":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Write([]byte(page))
		case "/latin1":
			w.Header().Set("Content-Type", "text/html; charset=ISO-8859-1")
			w.Write([]byte("<meta property=\"og:title\" content=\"M\xfcnchen\">"))
		case "/xhtml":
			w.Header().Set("Content-Type", "application/xhtml+xml")
			w.Write([]byte(page))
		case "/json":
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(`{}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	f := New()
	m, err := f.Get(srv.URL + "/redirect")
	if err != nil {
		t.Fatal(err)
	}
	want := Meta{Title: "plain title", Description: "plain desc", OGTitle: "OG & Title", OGDescription: "og desc", OGImage: "https://img/x.png"}
	if *m != want {
		t.Errorf("got %+v", *m)
	}
	if ua != UserAgent {
		t.Errorf("user agent %q", ua)
	}
	if m, err := f.Get(srv.URL + "/latin1"); err != nil || m.OGTitle != "München" {
		t.Errorf("latin1: %+v %v", m, err)
	}
	if _, err := f.Get(srv.URL + "/xhtml"); err != nil {
		t.Errorf("xhtml should be accepted: %v", err)
	}
	if _, err := f.Get(srv.URL + "/json"); err == nil {
		t.Error("json must be rejected")
	}
	if _, err := f.Get(srv.URL + "/missing"); err == nil {
		t.Error("404 must fail")
	}
}
