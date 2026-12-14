package store

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestImportH2CSV(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	csv := `"ID","URL","TITLE","MNEMONIC","DESCRIPTION","IMAGE","HASH"
"1Cxz8M","https://ondaire.net/","ondaire — synchronized multiroom audio","tusks_swift_cuddly","Open-source, self-hosted …","assets/img/overview.png",
"aB_-9z","https://e.x/?q=""a""",,"m_n_o","",,
"multi","https://e.y/","line1
line2","x_y_z","d",,"h"
`
	n, skipped, err := s.ImportCSV(strings.NewReader(csv))
	if err != nil || n != 3 || skipped != 0 {
		t.Fatalf("import: %d %d %v", n, skipped, err)
	}
	l, _ := s.Get("1Cxz8M")
	if l == nil || *l.URL != "https://ondaire.net/" || *l.Title != "ondaire — synchronized multiroom audio" || *l.Desc != "Open-source, self-hosted …" || *l.Image != "assets/img/overview.png" || l.Hash != nil {
		t.Fatalf("row 1: %+v", l)
	}
	l, _ = s.Get("aB_-9z")
	if *l.URL != `https://e.x/?q="a"` || l.Title != nil || *l.Desc != "" || l.Image != nil {
		t.Fatalf("row 2: %+v", l)
	}
	l, _ = s.Get("multi")
	if *l.Title != "line1\nline2" || *l.Hash != "h" {
		t.Fatalf("row 3: %+v", l)
	}
	if l, _ := s.Get("1cxz8m"); l != nil {
		t.Fatal("ids must be case sensitive")
	}
	// lower case header, other order, CRLF; duplicate id skipped
	n, skipped, err = s.ImportCSV(strings.NewReader("\"url\",\"id\"\r\n\"https://z/\",\"new1\"\r\n\"https://dup/\",\"multi\"\r\n"))
	if err != nil || n != 1 || skipped != 1 {
		t.Fatalf("second import: %d %d %v", n, skipped, err)
	}
	if c, _ := s.Count(); c != 4 {
		t.Fatalf("count %d", c)
	}
	f, _ := s.FindByURL("https://z/")
	if f == nil || f.ID != "new1" {
		t.Fatalf("find by url: %+v", f)
	}
	if _, _, err := s.ImportCSV(strings.NewReader("\"FOO\"\n\"x\"\n")); err == nil {
		t.Fatal("missing ID column must fail")
	}
}

func TestInsertDuplicate(t *testing.T) {
	s, _ := Open(filepath.Join(t.TempDir(), "t.db"))
	defer s.Close()
	u := "https://a/"
	if err := s.Insert(&Link{ID: "abc", URL: &u}); err != nil {
		t.Fatal(err)
	}
	if err := s.Insert(&Link{ID: "abc", URL: &u}); err != ErrDuplicate {
		t.Fatalf("want ErrDuplicate, got %v", err)
	}
}
