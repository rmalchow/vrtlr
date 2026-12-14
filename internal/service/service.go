// Package service is ShrtnrService: look up or create shortened links.
package service

import (
	"errors"
	"log"
	"strings"

	"vrtlr/internal/fetch"
	"vrtlr/internal/gen"
	"vrtlr/internal/store"
)

// ErrInvalidURL is the only error Create reports, like the Java version.
var ErrInvalidURL = errors.New("invalid URL")

// Service ties store, fetcher and generators together.
type Service struct {
	Store    *store.Store
	Fetcher  *fetch.Fetcher
	Mnemonic *gen.Mnemonic
	NewID    func() string
	Log      *log.Logger
}

// Create returns the existing link for url or fetches the page and stores a
// new one. url must already be trimmed and non-empty.
//
// The existing-link lookup uses the input exactly as given, before
// "https://" is prepended, so "example.com" never matches the stored
// "https://example.com" (Java behaviour, kept).
func (s *Service) Create(url string) (*store.Link, error) {
	if l, err := s.Store.FindByURL(url); err != nil {
		s.logf("lookup %q: %v", url, err)
		return nil, ErrInvalidURL
	} else if l != nil {
		return l, nil
	}
	u := strings.ToUpper(url)
	if !strings.HasPrefix(u, "HTTP://") && !strings.HasPrefix(u, "HTTPS://") {
		url = "https://" + url
	}
	m, err := s.Fetcher.Get(url)
	if err != nil {
		s.logf("fetch %q: %v", url, err)
		return nil, ErrInvalidURL
	}
	// Java: title = defaultString(ogTitle, title) - ogTitle is never null,
	// so the og: values always win, even when empty.
	title, desc, image := m.OGTitle, m.OGDescription, m.OGImage
	mn := s.Mnemonic.Generate()
	newID := s.NewID
	if newID == nil {
		newID = gen.ID
	}
	for range 10 {
		l := &store.Link{ID: newID(), URL: &url, Title: &title, Mnemonic: &mn, Desc: &desc, Image: &image}
		err = s.Store.Insert(l)
		if err == nil {
			return l, nil
		}
		if !errors.Is(err, store.ErrDuplicate) {
			break
		}
	}
	s.logf("insert %q: %v", url, err)
	return nil, ErrInvalidURL
}

// Get returns the link with id, or nil.
func (s *Service) Get(id string) (*store.Link, error) {
	return s.Store.Get(id)
}

func (s *Service) logf(format string, args ...any) {
	if s.Log != nil {
		s.Log.Printf(format, args...)
	}
}
