package main

import (
	"bytes"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"vrtlr/internal/config"
	"vrtlr/internal/store"
)

func TestStartupImport(t *testing.T) {
	dir := t.TempDir()
	var logs bytes.Buffer
	log.SetOutput(&logs)
	defer log.SetOutput(os.Stderr)
	cfg, _ := config.Load(config.Options{Dir: dir, Environ: []string{}})

	st, err := store.OpenDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	os.WriteFile(filepath.Join(dir, "shrtnr.mv.db"), []byte("h2"), 0o644)
	startupImport(st, dir, cfg)
	if !strings.Contains(logs.String(), "old H2 data found") {
		t.Errorf("expected H2 hint, got %s", logs.String())
	}

	csv := "\"ID\",\"URL\",\"TITLE\",\"MNEMONIC\",\"DESCRIPTION\",\"IMAGE\",\"HASH\"\n\"1Cxz8M\",\"https://ondaire.net/\",\"t\",\"a_b_c\",\"d\",\"i\",\n"
	os.WriteFile(filepath.Join(dir, "shrtnd.csv"), []byte(csv), 0o644)
	startupImport(st, dir, cfg)
	if n, _ := st.Count(); n != 1 {
		t.Fatalf("count %d", n)
	}
	if _, err := os.Stat(filepath.Join(dir, "shrtnd.csv.imported")); err != nil {
		t.Error("csv not renamed")
	}
	if !strings.Contains(logs.String(), "imported 1 links") {
		t.Errorf("log: %s", logs.String())
	}
	// a new CSV with a non-empty table is left alone
	os.WriteFile(filepath.Join(dir, "shrtnd.csv"), []byte(csv), 0o644)
	startupImport(st, dir, cfg)
	if _, err := os.Stat(filepath.Join(dir, "shrtnd.csv")); err != nil {
		t.Error("csv must stay when table is not empty")
	}
}
