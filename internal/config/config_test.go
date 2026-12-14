package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPrecedence(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "config"), 0o755)
	os.WriteFile(filepath.Join(dir, "application.yml"), []byte("host: http://root/\ninclude: |\n   <div class=\"alert\">\n      hi\n   </div>\nserver:\n  port: 1111\nspring.resources.static-locations:\n  - file:/a/\n  - classpath:/public/\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "config", "application.yml"), []byte("host: http://config/\nspring.datasource.url: jdbc:h2:file:${datadir}/shrtnr;MODE=MYSQL\n"), 0o644)

	load := func(env []string, args ...string) *Config {
		c, err := Load(Options{Dir: dir, Environ: env, Args: args})
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	c := load(nil)
	if c.Host() != "http://config/" {
		t.Errorf("config/ should beat ./: %q", c.Host())
	}
	if c.Include() != "<div class=\"alert\">\n   hi\n</div>\n" {
		t.Errorf("block scalar include: %q", c.Include())
	}
	if c.Addr() != ":1111" {
		t.Errorf("nested server.port: %q", c.Addr())
	}
	if got := strings.Join(c.List(KeyStaticLocations), ","); got != "file:/a/,classpath:/public/" {
		t.Errorf("yaml list: %q", got)
	}
	if d, _ := c.Datadir(); d != DefaultDatadir {
		t.Errorf("datadir default: %q", d)
	}

	c = load([]string{"HOST=http://env/", "SERVER_PORT=2222", "DATADIR=/envdata", "SPRING_THYMELEAF_PREFIX=file:/t/"})
	if c.Host() != "http://env/" || c.Addr() != ":2222" || c.Get(KeyTemplatePrefix) != "file:/t/" {
		t.Errorf("env: %q %q %q", c.Host(), c.Addr(), c.Get(KeyTemplatePrefix))
	}
	if d, _ := c.Datadir(); d != "/envdata" {
		t.Errorf("env datadir: %q", d)
	}
	if u := c.Get(KeyDatasourceURL); u != "jdbc:h2:file:/envdata/shrtnr;MODE=MYSQL" {
		t.Errorf("placeholder: %q", u)
	}

	c = load([]string{"HOST=http://env/", "JAVA_OPTS=-Xmx256m -Ddatadir=/jd -Dhost=https://vrtlr.de/ -XX:+UseG1GC"})
	if c.Host() != "https://vrtlr.de/" {
		t.Errorf("JAVA_OPTS beats env: %q", c.Host())
	}
	if d, _ := c.Datadir(); d != "/jd" {
		t.Errorf("JAVA_OPTS datadir: %q", d)
	}

	c = load([]string{"JAVA_OPTS=-Dhost=https://vrtlr.de/"}, "--host=http://arg/", "--server.port=3333")
	if c.Host() != "http://arg/" || c.Addr() != ":3333" {
		t.Errorf("args: %q %q", c.Host(), c.Addr())
	}
}

func TestDefaultsAndH2Datadir(t *testing.T) {
	dir := t.TempDir()
	c, _ := Load(Options{Dir: dir, Environ: []string{}})
	if c.Host() != "http://127.0.0.1:8080/" || c.Include() != "" || c.Addr() != ":8080" {
		t.Errorf("defaults: %q %q %q", c.Host(), c.Include(), c.Addr())
	}
	os.WriteFile(filepath.Join(dir, "application.yml"), []byte("spring.datasource.url: jdbc:h2:file:/srv/old/shrtnr;MODE=MYSQL\n"), 0o644)
	c, _ = Load(Options{Dir: dir, Environ: []string{}})
	if d, how := c.Datadir(); d != "/srv/old" {
		t.Errorf("datadir from H2 url: %q (%s)", d, how)
	}
}

func TestRelaxedKeysAndProperties(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "application.properties"), []byte("# c\nspring.resources.staticLocations = file:/x/\nhost=http://a\\\n  b/\nkey\\:x=\\u00e4\n"), 0o644)
	c, _ := Load(Options{Dir: dir, Environ: []string{}})
	if c.Get(KeyStaticLocations) != "file:/x/" {
		t.Errorf("relaxed: %q", c.Get(KeyStaticLocations))
	}
	if c.Host() != "http://ab/" {
		t.Errorf("continuation: %q", c.Host())
	}
	if c.Get("key:x") != "ä" {
		t.Errorf("escapes: %q", c.Get("key:x"))
	}
}
