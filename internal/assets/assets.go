// Package assets embeds the resources that the Java build shipped on its
// classpath: Thymeleaf templates, static files, message bundles and the
// word lists of the mnemonic generator.
package assets

import (
	"embed"
	"io/fs"
)

//go:embed templates i18n words public
var files embed.FS

// Templates holds the Thymeleaf templates (index.html, shortened.html, longer.html).
var Templates = sub("templates")

// I18N holds the messages*.properties bundles.
var I18N = sub("i18n")

// Words holds the mnemonic word lists (zero, first, second).
var Words = sub("words")

// Public holds the static document root (classpath:/public/).
var Public = sub("public")

func sub(dir string) fs.FS {
	s, err := fs.Sub(files, dir)
	if err != nil {
		panic(err)
	}
	return s
}
