# vrtlr

The URL shortener behind vrtlr.de. A Go reimplementation of the former Java/Spring Boot
application. It is a drop-in replacement: same port (8080), same URLs, same pages, same
configuration keys, and the same `/data` volume. The only change in the compose stack is the
image. Existing links have to be imported once (see below).

The Go build ships the original Thymeleaf templates, static files, message bundles and word
lists from `internal/assets/`, and renders the templates itself. The output is byte-identical to
Thymeleaf 3.0.11 for the shipped templates.

## Configuration

Keys, with precedence like Spring Boot (later wins):

built-in default < `./application.yml` < `./config/application.yml` (working dir `/app`) <
environment variable < `-Dkey=value` in `JAVA_OPTS` < `--key=value` argument

(`application.properties` next to the `.yml` works too.)

| key | env | default | meaning |
|---|---|---|---|
| `host` | `HOST` | `http://127.0.0.1:8080/` | public base URL; ids are appended to it |
| `include` | `INCLUDE` | empty | raw HTML include (the shipped templates have it commented out) |
| `datadir` | `DATADIR` | dir of `spring.datasource.url` (`jdbc:h2:file:/data/shrtnr` → `/data`), else `/data` | data directory |
| `server.port` | `SERVER_PORT` | `8080` | listen port |
| `spring.thymeleaf.prefix` | `SPRING_THYMELEAF_PREFIX` | `classpath:/templates/` (built-in) | `file:/app/templates/` loads `index.html`, `shortened.html` and `longer.html` from disk. The server re-reads a file when it changes. A template that is missing on disk falls back to the built-in one. |
| `spring.resources.static-locations` | `SPRING_RESOURCES_STATICLOCATIONS` | `classpath:/public/` (built-in) | comma list. `file:` directories are searched in order. `classpath:/public/` is the built-in document root. |

Example: `JAVA_OPTS="-Ddatadir=/data -Dhost=https://vrtlr.de/"`. The `-X…` JVM flags are ignored.

Data lives in `${datadir}/vrtlr.db` (SQLite, table `shrtnd`).

## Run

    go test ./... && CGO_ENABLED=0 go build ./cmd/vrtlr
    ./vrtlr --datadir=./data --host=http://127.0.0.1:8080/

    docker build -t vrtlr .
    docker run -p 8080:8080 -v vrtlr-data:/data -e HOST=https://vrtlr.de/ vrtlr

The image is distroless/static and runs as root, because the existing data volumes are
root-owned. `WORKDIR` is `/app`, so a mounted `/app/application.yml` or
`/app/config/application.yml` is picked up as before.

Endpoints: `GET /`, `POST /shrtn` (form field `url`), `GET /{id}`, `/favicon.ico`, static files,
and `GET /actuator/health` (`{"status":"UP"}`).

## Data import from the Java version (one time)

The Java version kept its links in an H2 database file, `${datadir}/shrtnr.mv.db`. Go cannot
read that file, so export it to CSV once with the H2 tooling inside the **old** image. Then start
the new image:

1. Stop the old app, so H2 releases its file lock. Then export with the old image (it contains
   Java and the H2 jar). Adjust the service name, and the path if your `spring.datasource.url`
   is not `jdbc:h2:file:/data/shrtnr`:

       docker compose stop vrtlr
       docker compose run --rm --no-deps --entrypoint sh vrtlr -c \
         "mkdir -p /tmp/x && cd /tmp/x && unzip -oq /app/*.jar && \
          java -cp 'BOOT-INF/lib/*' org.h2.tools.Shell \
            -url 'jdbc:h2:file:/data/shrtnr;MODE=MYSQL' -user sa -password '' \
            -sql \"CALL CSVWRITE('/data/shrtnd.csv', 'SELECT * FROM shrtnd')\""

   This writes `/data/shrtnd.csv`. If your config set its own `spring.datasource.username` or
   `password`, use those values in place of `sa` and the empty password.

2. Switch the service's image to the Go build and start it. On startup, if
   `${datadir}/shrtnd.csv` exists and the database is empty, the app imports the file, logs the
   row count (`imported N links from /data/shrtnd.csv ...`) and renames it to
   `shrtnd.csv.imported`. The old `shrtnr.mv.db` is left untouched. Keep it as a backup.

   If the database is empty, `shrtnr.mv.db` exists and no CSV is present, the log says
   `old H2 data found ... see README`.

   You can also import by hand. Rows whose id already exists are skipped:

       docker compose run --rm vrtlr import /data/shrtnd.csv

## Differences from the Java version

- Intentional: mnemonics now use the word lists `zero`, `first` and `second`. The Java code
  loaded `first` twice by mistake and never used `second`. Mnemonics are display-only, and
  lookups use the id, so existing links are unaffected.
- A newly generated id that collides with an existing one is retried. Java answered
  "invalid URL" in that case.
- The QR code PNG has the same content, size (240×240) and error correction level, but its bytes
  are not identical to zxing's. zxing wrote an extra ECI segment and encoded the PNG differently.
- The template engine is a Thymeleaf subset: `th:text`, `th:utext`, `th:if`, `th:unless`,
  `th:attr`, `th:href`, `th:src`, `th:value`, `th:content` and other attribute setters,
  `[[…]]`/`[(…)]` and `th:block`. Expressions cover `${a.b}`, `#{key}`, `'literals'`, `+`,
  comparisons, `and`/`or`/`not`, `?:`, and `.length()`/`.isEmpty()` on strings. An attribute it
  does not support is logged once and dropped, and the element is kept.

`tools/thymeleaf-golden/Gold.java` regenerates the golden files in
`internal/thyme/testdata/golden` with the real Thymeleaf 3.0.11.
