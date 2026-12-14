// Package store keeps shortened links in SQLite (${datadir}/vrtlr.db),
// using the column layout of the Java version's H2 table "shrtnd".
package store

import (
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite"
)

// Link is one row of shrtnd. Nil pointers are SQL NULLs.
type Link struct {
	ID       string
	URL      *string
	Title    *string
	Mnemonic *string
	Desc     *string // column "description"
	Image    *string
	Hash     *string
}

// ErrDuplicate is returned by Insert when the id is taken.
var ErrDuplicate = errors.New("duplicate id")

// Store wraps the database.
type Store struct {
	db *sql.DB
}

const schema = `
CREATE TABLE IF NOT EXISTS shrtnd (
  id          varchar(10) NOT NULL PRIMARY KEY,
  url         varchar(2048),
  title       varchar(2048),
  mnemonic    varchar(2048),
  description mediumtext,
  image       mediumtext,
  hash        varchar(512)
);
CREATE INDEX IF NOT EXISTS shrtnd_url ON shrtnd(url);
`

// DBFile is the database file name inside datadir.
const DBFile = "vrtlr.db"

// Open opens (and creates) the database file.
func Open(path string) (*Store, error) {
	dsn := "file:" + path + "?_pragma=busy_timeout(10000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("init schema in %s: %w", path, err)
	}
	return &Store{db: db}, nil
}

// OpenDir opens ${dir}/vrtlr.db, creating dir if needed.
func OpenDir(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	return Open(filepath.Join(dir, DBFile))
}

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

const cols = "id, url, title, mnemonic, description, image, hash"

func scan(row interface{ Scan(...any) error }) (*Link, error) {
	var l Link
	var u, t, m, d, i, h sql.NullString
	if err := row.Scan(&l.ID, &u, &t, &m, &d, &i, &h); err != nil {
		return nil, err
	}
	l.URL, l.Title, l.Mnemonic, l.Desc, l.Image, l.Hash = ptr(u), ptr(t), ptr(m), ptr(d), ptr(i), ptr(h)
	return &l, nil
}

func ptr(n sql.NullString) *string {
	if !n.Valid {
		return nil
	}
	s := n.String
	return &s
}

func val(p *string) any {
	if p == nil {
		return nil
	}
	return *p
}

// Get finds a link by id (nil if absent).
func (s *Store) Get(id string) (*Link, error) {
	l, err := scan(s.db.QueryRow("SELECT "+cols+" FROM shrtnd WHERE id = ?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return l, err
}

// FindByURL returns the first link (insertion order) whose url equals u exactly.
func (s *Store) FindByURL(u string) (*Link, error) {
	l, err := scan(s.db.QueryRow("SELECT "+cols+" FROM shrtnd WHERE url = ? ORDER BY rowid LIMIT 1", u))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return l, err
}

// Insert stores a new link; ErrDuplicate if the id exists.
func (s *Store) Insert(l *Link) error {
	return insert(s.db, l)
}

type execer interface {
	Exec(string, ...any) (sql.Result, error)
}

func insert(e execer, l *Link) error {
	_, err := e.Exec("INSERT INTO shrtnd ("+cols+") VALUES (?, ?, ?, ?, ?, ?, ?)",
		l.ID, val(l.URL), val(l.Title), val(l.Mnemonic), val(l.Desc), val(l.Image), val(l.Hash))
	if err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed") {
		return ErrDuplicate
	}
	return err
}

// Count returns the number of rows.
func (s *Store) Count() (int, error) {
	var n int
	err := s.db.QueryRow("SELECT COUNT(*) FROM shrtnd").Scan(&n)
	return n, err
}

// ImportCSV reads a CSV written by H2's CSVWRITE('...', 'SELECT * FROM shrtnd'):
// a header row of column names (any case, any order), comma separated,
// double-quote quoted with "" as escape. H2 writes NULL as an empty unquoted
// field and the empty string as "" - the two are kept apart. Unknown columns
// are ignored; a row whose id already exists is skipped. Returns rows
// imported and rows skipped. All inserts run in one transaction.
func (s *Store) ImportCSV(r io.Reader) (imported, skipped int, err error) {
	rd := newCSVReader(r)
	header, err := rd.read()
	if err != nil {
		return 0, 0, fmt.Errorf("read header: %w", err)
	}
	idx := map[string]int{}
	for i, h := range header {
		name := ""
		if h != nil {
			name = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(*h, "\ufeff")))
		}
		idx[name] = i
	}
	if _, ok := idx["id"]; !ok {
		return 0, 0, fmt.Errorf("CSV header has no ID column: %v", deref(header))
	}
	if _, ok := idx["url"]; !ok {
		return 0, 0, fmt.Errorf("CSV header has no URL column: %v", deref(header))
	}
	get := func(rec []*string, col string) *string {
		i, ok := idx[col]
		if !ok || i >= len(rec) {
			return nil
		}
		return rec[i]
	}
	tx, err := s.db.Begin()
	if err != nil {
		return 0, 0, err
	}
	defer tx.Rollback()
	line := 1
	for {
		rec, err := rd.read()
		if err == io.EOF {
			break
		}
		line++
		if err != nil {
			return 0, 0, fmt.Errorf("record %d: %w", line, err)
		}
		if len(rec) == 1 && rec[0] == nil {
			continue // blank line
		}
		id := get(rec, "id")
		if id == nil || *id == "" {
			return 0, 0, fmt.Errorf("record %d: empty ID", line)
		}
		l := &Link{ID: *id, URL: get(rec, "url"), Title: get(rec, "title"), Mnemonic: get(rec, "mnemonic"),
			Desc: get(rec, "description"), Image: get(rec, "image"), Hash: get(rec, "hash")}
		switch err := insert(tx, l); {
		case errors.Is(err, ErrDuplicate):
			skipped++
		case err != nil:
			return 0, 0, fmt.Errorf("record %d: %w", line, err)
		default:
			imported++
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, 0, err
	}
	return imported, skipped, nil
}

func deref(ps []*string) []string {
	out := make([]string, len(ps))
	for i, p := range ps {
		if p != nil {
			out[i] = *p
		}
	}
	return out
}

// csvReader is a small RFC 4180 reader that distinguishes an empty unquoted
// field (nil, SQL NULL) from "" (empty string). encoding/csv cannot.
type csvReader struct {
	r   *strings.Reader
	err error
}

func newCSVReader(r io.Reader) *csvReader {
	b, err := io.ReadAll(r)
	return &csvReader{r: strings.NewReader(string(b)), err: err}
}

func (c *csvReader) read() ([]*string, error) {
	if c.err != nil {
		return nil, c.err
	}
	if c.r.Len() == 0 {
		return nil, io.EOF
	}
	var rec []*string
	for {
		f, end, err := c.field()
		if err != nil {
			return nil, err
		}
		rec = append(rec, f)
		if end {
			return rec, nil
		}
	}
}

// field reads one field; end reports end of record.
func (c *csvReader) field() (*string, bool, error) {
	ch, _, err := c.r.ReadRune()
	if err == io.EOF {
		return nil, true, nil
	}
	if ch == '"' {
		var b strings.Builder
		for {
			ch, _, err := c.r.ReadRune()
			if err == io.EOF {
				return nil, true, errors.New("unterminated quoted field")
			}
			if ch == '"' {
				nx, _, err := c.r.ReadRune()
				if err == nil && nx == '"' {
					b.WriteRune('"')
					continue
				}
				if err == nil {
					c.r.UnreadRune()
				}
				break
			}
			b.WriteRune(ch)
		}
		s := b.String()
		end, err := c.sep()
		return &s, end, err
	}
	c.r.UnreadRune()
	var b strings.Builder
	for {
		ch, _, err := c.r.ReadRune()
		if err == io.EOF {
			return strOrNil(b.String()), true, nil
		}
		switch ch {
		case ',':
			return strOrNil(b.String()), false, nil
		case '\r':
			if nx, _, err := c.r.ReadRune(); err == nil && nx != '\n' {
				c.r.UnreadRune()
			}
			return strOrNil(b.String()), true, nil
		case '\n':
			return strOrNil(b.String()), true, nil
		}
		b.WriteRune(ch)
	}
}

func (c *csvReader) sep() (bool, error) {
	ch, _, err := c.r.ReadRune()
	if err == io.EOF {
		return true, nil
	}
	switch ch {
	case ',':
		return false, nil
	case '\n':
		return true, nil
	case '\r':
		if nx, _, err := c.r.ReadRune(); err == nil && nx != '\n' {
			c.r.UnreadRune()
		}
		return true, nil
	}
	return false, fmt.Errorf("unexpected %q after quoted field", ch)
}

func strOrNil(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
