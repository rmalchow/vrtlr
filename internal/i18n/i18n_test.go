package i18n

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"vrtlr/internal/assets"
)

func TestMessages(t *testing.T) {
	m, err := Load(assets.I18N)
	if err != nil {
		t.Fatal(err)
	}
	de := Locale{"de", "DE"}
	if v, _ := m.Get(de, "shorten.button"); v != "mach kurz" {
		t.Errorf("de_DE: %q", v)
	}
	if v, _ := m.Get(Locale{"de", ""}, "shorten.button"); v != "shorten this" {
		t.Errorf("plain de must fall back to default: %q", v)
	}
	if v, ok := m.Get(de, "keepItShort.svg"); !ok || !strings.HasPrefix(v, "<svg") {
		t.Errorf("missing de key falls back to default: %q", v)
	}
}

func TestResolve(t *testing.T) {
	cases := []struct {
		url, cookie, accept string
		want                Locale
		setCookie           string
	}{
		{"/", "", "", Default, ""},
		{"/", "", "de-DE,de;q=0.9,en;q=0.8", Locale{"de", "DE"}, ""},
		{"/", "", "en;q=0.5, de-de", Locale{"de", "DE"}, ""},
		{"/", "", "de", Locale{"de", ""}, ""},
		{"/", "de-DE", "en-US", Locale{"de", "DE"}, ""},
		{"/", "de_DE", "", Locale{"de", "DE"}, ""},
		{"/?locale=de_DE", "", "en-US", Locale{"de", "DE"}, "vrtlr_loc=de-DE; Path=/"},
		{"/?locale=en_US", "de-DE", "", Locale{"en", "US"}, "vrtlr_loc=en-US; Path=/"},
		{"/?locale=de-DE", "", "", Locale{"de", "DE"}, "vrtlr_loc=de-DE; Path=/"},
	}
	for _, c := range cases {
		r := httptest.NewRequest("GET", c.url, nil)
		if c.cookie != "" {
			r.AddCookie(&http.Cookie{Name: CookieName, Value: c.cookie})
		}
		if c.accept != "" {
			r.Header.Set("Accept-Language", c.accept)
		}
		w := httptest.NewRecorder()
		if got := Resolve(w, r); got != c.want {
			t.Errorf("%+v: got %v", c, got)
		}
		if got := w.Header().Get("Set-Cookie"); got != c.setCookie {
			t.Errorf("%+v: cookie %q", c, got)
		}
	}
	if (Locale{"de", "DE"}).Tag() != "de-DE" || (Locale{"en", "US"}).String() != "en_US" {
		t.Error("formatting")
	}
}
