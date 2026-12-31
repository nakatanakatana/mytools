package web

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var embeddedDist embed.FS

//go:embed templates/sw.js templates/manifest.json
var staticFS embed.FS

// DistFS returns the embedded frontend build directory (rooted at dist/).
func DistFS() fs.FS {
	sub, err := fs.Sub(embeddedDist, "dist")
	if err != nil {
		panic(err)
	}
	return sub
}
