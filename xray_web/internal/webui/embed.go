package webui

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var rawFS embed.FS

// FS returns the embedded Vue 3 dist filesystem rooted at dist/.
func FS() (fs.FS, error) {
	return fs.Sub(rawFS, "dist")
}
