// Package config reproduces the subset of Spring Boot's externalized
// configuration that the Java vrtlr used.
//
// Property sources, lowest to highest precedence (later wins), mirroring
// Spring Boot 2.2:
//
//	built-in defaults
//	./application.yml, ./application.properties
//	./config/application.yml, ./config/application.properties
//	environment variables (HOST, DATADIR, SERVER_PORT, SPRING_THYMELEAF_PREFIX, ...)
//	-Dkey=value entries in $JAVA_OPTS (what the old image's /start.sh passed to java)
//	--key=value command line arguments
//
// Keys are matched in Spring's relaxed form: case-insensitive, with '-' and
// '_' ignored, so "spring.resources.static-locations",
// "spring.resources.staticLocations" and the environment variable
// SPRING_RESOURCES_STATICLOCATIONS are the same key. ${key:default}
// placeholders in values are resolved.
package config

import (
	"bufio"
	"fmt"
	"io"
	"log"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// Known keys.
const (
	KeyHost            = "host"
	KeyInclude         = "include"
	KeyDatadir         = "datadir"
	KeyPort            = "server.port"
	KeyAddress         = "server.address"
	KeyDatasourceURL   = "spring.datasource.url"
	KeyTemplatePrefix  = "spring.thymeleaf.prefix"
	KeyTemplateSuffix  = "spring.thymeleaf.suffix"
	KeyStaticLocations = "spring.resources.static-locations"
)

var defaults = map[string]string{
	KeyHost:            "http://127.0.0.1:8080/",
	KeyInclude:         "",
	KeyPort:            "8080",
	KeyTemplatePrefix:  "classpath:/templates/",
	KeyTemplateSuffix:  ".html",
	KeyStaticLocations: "classpath:/META-INF/resources/,classpath:/resources/,classpath:/static/,classpath:/public/",
}

// DefaultDatadir is used when neither datadir nor an H2 file datasource URL is configured.
const DefaultDatadir = "/data"

type entry struct {
	value  string
	source string
}

// Config is the merged view of all property sources.
type Config struct {
	props map[string]entry // canonical key -> value
}

// Canonical returns Spring's relaxed-binding form of a property name.
func Canonical(key string) string {
	key = strings.ToLower(strings.TrimSpace(key))
	key = strings.ReplaceAll(key, "-", "")
	key = strings.ReplaceAll(key, "_", "")
	return key
}

// Options tell Load where to look. Zero values mean "the real process".
type Options struct {
	Dir     string            // working directory for application.yml lookup ("" = ".")
	Environ []string          // environment ("" = os.Environ())
	Args    []string          // command line args without program name
	Logger  *log.Logger       // nil = log.Default()
	Extra   map[string]string // highest precedence (tests)
}

// Load builds the configuration.
func Load(o Options) (*Config, error) {
	c := &Config{props: map[string]entry{}}
	lg := o.Logger
	if lg == nil {
		lg = log.Default()
	}
	for k, v := range defaults {
		c.set(k, v, "default")
	}
	dir := o.Dir
	if dir == "" {
		dir = "."
	}
	for _, d := range []string{dir, filepath.Join(dir, "config")} {
		for _, name := range []string{"application.yml", "application.yaml", "application.properties"} {
			p := filepath.Join(d, name)
			f, err := os.Open(p)
			if err != nil {
				continue
			}
			var m map[string]string
			if strings.HasSuffix(name, ".properties") {
				m, err = ParseProperties(f)
			} else {
				m, err = parseYAML(f)
			}
			f.Close()
			if err != nil {
				return nil, fmt.Errorf("%s: %w", p, err)
			}
			lg.Printf("config: loaded %s", p)
			for k, v := range m {
				c.set(k, v, p)
			}
		}
	}
	env := o.Environ
	if env == nil {
		env = os.Environ()
	}
	javaOpts := ""
	for _, kv := range env {
		k, v, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		if k == "JAVA_OPTS" {
			javaOpts = v
		}
		// SERVER_PORT -> server.port
		c.set(strings.ReplaceAll(k, "_", "."), v, "env "+k)
	}
	// /start.sh ran `java $JAVA_OPTS -jar *.jar`: plain shell word splitting, no quote handling.
	for _, w := range strings.Fields(javaOpts) {
		if strings.HasPrefix(w, "-D") {
			k, v, _ := strings.Cut(w[2:], "=")
			if k != "" {
				c.set(k, v, "JAVA_OPTS")
			}
		}
	}
	for _, a := range o.Args {
		if strings.HasPrefix(a, "--") {
			k, v, _ := strings.Cut(a[2:], "=")
			if k != "" {
				c.set(k, v, "command line")
			}
		}
	}
	for k, v := range o.Extra {
		c.set(k, v, "extra")
	}
	return c, nil
}

func (c *Config) set(k, v, src string) {
	c.props[Canonical(k)] = entry{v, src}
}

// Lookup returns the raw value with placeholders resolved.
func (c *Config) Lookup(key string) (string, bool) {
	return c.lookup(key, 0)
}

var placeholder = regexp.MustCompile(`\$\{([^}:]+)(?::([^}]*))?\}`)

func (c *Config) lookup(key string, depth int) (string, bool) {
	e, ok := c.props[Canonical(key)]
	if !ok {
		return "", false
	}
	if depth > 10 || !strings.Contains(e.value, "${") {
		return e.value, true
	}
	return placeholder.ReplaceAllStringFunc(e.value, func(m string) string {
		sm := placeholder.FindStringSubmatch(m)
		if v, ok := c.lookup(sm[1], depth+1); ok {
			return v
		}
		if strings.Contains(m, ":") {
			return sm[2]
		}
		return m
	}), true
}

// Get returns the value or "".
func (c *Config) Get(key string) string {
	v, _ := c.Lookup(key)
	return v
}

// Source names where a key's value came from ("" if unset).
func (c *Config) Source(key string) string {
	return c.props[Canonical(key)].source
}

// Host is the public base URL that ids are appended to.
func (c *Config) Host() string { return c.Get(KeyHost) }

// Include is the raw HTML include.
func (c *Config) Include() string { return c.Get(KeyInclude) }

// Addr is the listen address.
func (c *Config) Addr() string {
	port := strings.TrimSpace(c.Get(KeyPort))
	if _, err := strconv.Atoi(port); err != nil {
		port = "8080"
	}
	return c.Get(KeyAddress) + ":" + port
}

var h2FileURL = regexp.MustCompile(`^jdbc:h2:(?:file:)?([^;]+)`)

// Datadir resolves the data directory: explicit "datadir", else the directory
// of an H2 file datasource URL (spring.datasource.url: jdbc:h2:file:/data/shrtnr),
// else /data.
func (c *Config) Datadir() (dir string, how string) {
	if v, ok := c.Lookup(KeyDatadir); ok && strings.TrimSpace(v) != "" {
		return strings.TrimSpace(v), "datadir (" + c.Source(KeyDatadir) + ")"
	}
	if u, ok := c.Lookup(KeyDatasourceURL); ok {
		if m := h2FileURL.FindStringSubmatch(strings.TrimSpace(u)); m != nil && !strings.HasPrefix(m[1], "mem:") && !strings.Contains(m[1], "${") {
			return path.Dir(filepath.ToSlash(m[1])), "spring.datasource.url (" + c.Source(KeyDatasourceURL) + ")"
		}
	}
	return DefaultDatadir, "default"
}

// List splits a comma separated value.
func (c *Config) List(key string) []string {
	var out []string
	for _, s := range strings.Split(c.Get(key), ",") {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// Keys returns all canonical keys (sorted), for diagnostics.
func (c *Config) Keys() []string {
	var ks []string
	for k := range c.props {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}

func parseYAML(r io.Reader) (map[string]string, error) {
	var root any
	dec := yaml.NewDecoder(r)
	out := map[string]string{}
	for {
		root = nil
		err := dec.Decode(&root)
		if err == io.EOF {
			return out, nil
		}
		if err != nil {
			return nil, err
		}
		flatten("", root, out)
	}
}

func flatten(prefix string, v any, out map[string]string) {
	switch t := v.(type) {
	case map[string]any:
		for k, x := range t {
			flatten(join(prefix, k), x, out)
		}
	case map[any]any:
		for k, x := range t {
			flatten(join(prefix, fmt.Sprint(k)), x, out)
		}
	case []any:
		var parts []string
		for i, x := range t {
			flatten(fmt.Sprintf("%s[%d]", prefix, i), x, out)
			parts = append(parts, scalar(x))
		}
		out[prefix] = strings.Join(parts, ",")
	default:
		if prefix != "" {
			out[prefix] = scalar(t)
		}
	}
}

func scalar(v any) string {
	if v == nil {
		return ""
	}
	return fmt.Sprint(v)
}

func join(a, b string) string {
	if a == "" {
		return b
	}
	return a + "." + b
}

// ParseProperties reads the java.util.Properties text format (UTF-8).
func ParseProperties(r io.Reader) (map[string]string, error) {
	out := map[string]string{}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1024*1024), 16*1024*1024)
	var logical strings.Builder
	cont := false
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r")
		if cont {
			line = strings.TrimLeft(line, " \t\f")
		} else {
			t := strings.TrimLeft(line, " \t\f")
			if t == "" || t[0] == '#' || t[0] == '!' {
				continue
			}
			line = t
		}
		// odd number of trailing backslashes = continuation
		n := 0
		for i := len(line) - 1; i >= 0 && line[i] == '\\'; i-- {
			n++
		}
		if n%2 == 1 {
			logical.WriteString(line[:len(line)-1])
			cont = true
			continue
		}
		logical.WriteString(line)
		cont = false
		k, v := splitProperty(logical.String())
		out[k] = v
		logical.Reset()
	}
	if cont {
		k, v := splitProperty(logical.String())
		out[k] = v
	}
	return out, sc.Err()
}

func splitProperty(s string) (string, string) {
	i := 0
	for i < len(s) {
		c := s[i]
		if c == '\\' {
			i += 2
			continue
		}
		if c == '=' || c == ':' || c == ' ' || c == '\t' || c == '\f' {
			break
		}
		i++
	}
	if i > len(s) {
		i = len(s)
	}
	key := s[:i]
	rest := s[i:]
	rest = strings.TrimLeft(rest, " \t\f")
	if rest != "" && (rest[0] == '=' || rest[0] == ':') {
		rest = strings.TrimLeft(rest[1:], " \t\f")
	}
	return unescape(key), unescape(rest)
}

func unescape(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c != '\\' || i+1 >= len(s) {
			b.WriteByte(c)
			continue
		}
		i++
		switch s[i] {
		case 't':
			b.WriteByte('\t')
		case 'n':
			b.WriteByte('\n')
		case 'r':
			b.WriteByte('\r')
		case 'f':
			b.WriteByte('\f')
		case 'u':
			if i+4 < len(s) {
				if v, err := strconv.ParseUint(s[i+1:i+5], 16, 32); err == nil {
					b.WriteRune(rune(v))
					i += 4
					continue
				}
			}
			b.WriteByte('u')
		default:
			b.WriteByte(s[i])
		}
	}
	return b.String()
}
