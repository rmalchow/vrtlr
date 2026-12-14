// Package fetch loads a page the way Jsoup.connect(url).get() (jsoup 1.13)
// did and extracts the meta tags vrtlr stores.
package fetch

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"golang.org/x/net/html"
	"golang.org/x/net/html/charset"
)

// UserAgent is jsoup 1.13's default User-Agent.
const UserAgent = "Mozilla/5.0 (Windows NT 6.1; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/53.0.2785.143 Safari/537.36"

// MaxBody is jsoup's default maxBodySize (2 MB); longer bodies are truncated.
const MaxBody = 2 * 1024 * 1024

// Meta holds the first matching meta tag contents ("" when absent).
type Meta struct {
	Title, Description, OGTitle, OGDescription, OGImage string
}

// Fetcher performs the GET.
type Fetcher struct {
	Client *http.Client
}

// New returns a fetcher with jsoup's defaults: 30 s timeout, up to 20 redirects.
func New() *Fetcher {
	return &Fetcher{Client: &http.Client{
		Timeout: 30 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 20 {
				return errors.New("too many redirects")
			}
			return nil
		},
	}}
}

// jsoup: xmlContentTypeRxp = (application|text)/\w*\+?xml.*
var xmlType = regexp.MustCompile(`^(application|text)/\w*\+?xml.*`)

// Get fetches url and parses its meta tags. Errors mirror jsoup's: HTTP
// status outside 2xx/3xx, unsupported content type, I/O failure.
func (f *Fetcher) Get(url string) (*Meta, error) {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", UserAgent)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	resp, err := f.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 400 {
		return nil, fmt.Errorf("HTTP error fetching URL: status=%d", resp.StatusCode)
	}
	ct := resp.Header.Get("Content-Type")
	if ct != "" && !strings.HasPrefix(ct, "text/") && !xmlType.MatchString(ct) {
		return nil, fmt.Errorf("unhandled content type %q", ct)
	}
	body := io.LimitReader(resp.Body, MaxBody)
	var r io.Reader = body
	if cr, err := charset.NewReader(body, ct); err == nil {
		r = cr
	}
	doc, err := html.Parse(r)
	if err != nil {
		return nil, err
	}
	return Extract(doc), nil
}

// Extract returns the content attribute of the first element matching each
// of meta[name=title], meta[name=description], meta[property=og:title],
// meta[property=og:description], meta[property=og:image]. Like jsoup's
// attribute selector, the attribute value is trimmed and compared
// case-insensitively.
func Extract(doc *html.Node) *Meta {
	type sel struct {
		attr, val string
		dst       *string
		found     bool
	}
	m := &Meta{}
	sels := []*sel{
		{attr: "name", val: "title", dst: &m.Title},
		{attr: "name", val: "description", dst: &m.Description},
		{attr: "property", val: "og:title", dst: &m.OGTitle},
		{attr: "property", val: "og:description", dst: &m.OGDescription},
		{attr: "property", val: "og:image", dst: &m.OGImage},
	}
	var walk func(n *html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "meta" {
			for _, s := range sels {
				if s.found {
					continue
				}
				for _, a := range n.Attr {
					if a.Namespace == "" && a.Key == s.attr && strings.EqualFold(strings.TrimSpace(a.Val), s.val) {
						s.found = true
						*s.dst = attr(n, "content")
						break
					}
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	return m
}

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Namespace == "" && a.Key == key {
			return a.Val
		}
	}
	return ""
}
