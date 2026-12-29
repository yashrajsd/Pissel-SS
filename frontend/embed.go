package frontend

import (
	"embed"
	"io/fs"
)

//go:embed all:src
var embeddedFiles embed.FS

// FS returns the embedded frontend/src filesystem rooted at index.html.
func FS() fs.FS {
	sub, err := fs.Sub(embeddedFiles, "src")
	if err != nil {
		panic(err)
	}
	return sub
}
