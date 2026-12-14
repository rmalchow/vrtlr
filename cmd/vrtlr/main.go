// Command vrtlr is the vrtlr.de URL shortener.
//
//	vrtlr [--key=value ...]                  serve HTTP
//	vrtlr import <file.csv> [--key=value ...] import an H2 CSVWRITE export
package main

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"vrtlr/internal/assets"
	"vrtlr/internal/config"
	"vrtlr/internal/fetch"
	"vrtlr/internal/gen"
	"vrtlr/internal/i18n"
	"vrtlr/internal/service"
	"vrtlr/internal/store"
	"vrtlr/internal/thyme"
	"vrtlr/internal/web"
)

func main() {
	log.SetFlags(log.LstdFlags | log.LUTC)
	args := os.Args[1:]
	importFile := ""
	if len(args) > 0 && args[0] == "import" {
		if len(args) < 2 || strings.HasPrefix(args[1], "--") {
			fmt.Fprintln(os.Stderr, "usage: vrtlr import <file.csv> [--datadir=/data]")
			os.Exit(2)
		}
		importFile = args[1]
		args = args[2:]
	}
	cfg, err := config.Load(config.Options{Args: args})
	if err != nil {
		log.Fatalf("config: %v", err)
	}
	datadir, how := cfg.Datadir()
	log.Printf("datadir %s (from %s)", datadir, how)
	st, err := store.OpenDir(datadir)
	if err != nil {
		log.Fatalf("database: %v", err)
	}
	defer st.Close()

	if importFile != "" {
		n, skipped, err := importCSV(st, importFile)
		if err != nil {
			log.Fatalf("import %s: %v", importFile, err)
		}
		log.Printf("imported %d rows from %s into %s (%d skipped: id already present)", n, importFile, filepath.Join(datadir, store.DBFile), skipped)
		return
	}
	startupImport(st, datadir, cfg)

	mn, err := gen.NewMnemonic(assets.Words)
	if err != nil {
		log.Fatalf("words: %v", err)
	}
	msgs, err := i18n.Load(assets.I18N)
	if err != nil {
		log.Fatalf("messages: %v", err)
	}
	svc := &service.Service{Store: st, Fetcher: fetch.New(), Mnemonic: mn, Log: log.Default()}
	eng := thyme.New(cfg.Get(config.KeyTemplatePrefix), cfg.Get(config.KeyTemplateSuffix), assets.Templates, log.Default())
	srv := web.New(web.Options{
		Host:            cfg.Host(),
		Include:         cfg.Include(),
		StaticLocations: cfg.List(config.KeyStaticLocations),
		EmbeddedPublic:  assets.Public,
	}, svc, msgs, eng, log.Default())

	addr := cfg.Addr()
	log.Printf("vrtlr listening on %s, host=%s", addr, cfg.Host())
	hs := &http.Server{Addr: addr, Handler: srv, ReadHeaderTimeout: 30 * time.Second}
	log.Fatal(hs.ListenAndServe())
}

func importCSV(st *store.Store, file string) (int, int, error) {
	f, err := os.Open(file)
	if err != nil {
		return 0, 0, err
	}
	defer f.Close()
	return st.ImportCSV(f)
}

var h2Name = regexp.MustCompile(`^jdbc:h2:(?:file:)?([^;]+)`)

// startupImport performs the one-time migration from the Java version: if
// ${datadir}/shrtnd.csv exists and the table is empty, import it and rename
// the file to shrtnd.csv.imported.
func startupImport(st *store.Store, datadir string, cfg *config.Config) {
	n, err := st.Count()
	if err != nil {
		log.Fatalf("database: %v", err)
	}
	csvPath := filepath.Join(datadir, "shrtnd.csv")
	if _, err := os.Stat(csvPath); err == nil {
		if n > 0 {
			log.Printf("WARN %s exists but the database already has %d links; not importing it automatically (use `vrtlr import %s` to merge)", csvPath, n, csvPath)
			return
		}
		imported, skipped, err := importCSV(st, csvPath)
		if err != nil {
			log.Fatalf("import %s: %v", csvPath, err)
		}
		if err := os.Rename(csvPath, csvPath+".imported"); err != nil {
			log.Printf("WARN imported %s but could not rename it: %v", csvPath, err)
		}
		log.Printf("imported %d links from %s (%d duplicate ids skipped), renamed to %s.imported", imported, csvPath, skipped, filepath.Base(csvPath))
		return
	} else if !errors.Is(err, os.ErrNotExist) {
		log.Printf("WARN %s: %v", csvPath, err)
	}
	if n > 0 {
		log.Printf("%d links in %s", n, filepath.Join(datadir, store.DBFile))
		return
	}
	h2 := filepath.Join(datadir, "shrtnr.mv.db")
	if m := h2Name.FindStringSubmatch(cfg.Get(config.KeyDatasourceURL)); m != nil && !strings.Contains(m[1], "${") {
		h2 = filepath.Join(datadir, path.Base(m[1])+".mv.db")
	}
	if _, err := os.Stat(h2); err == nil {
		log.Printf("WARN old H2 data found (%s) but the database is empty and there is no %s: export it with H2's CSVWRITE to %s and restart - see README", h2, csvPath, csvPath)
	}
}
