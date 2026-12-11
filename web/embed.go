// Package web holds the built UI. Run `bun run build` in this directory first.
package web

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var dist embed.FS

// FS is the built UI, rooted at index.html.
func FS() fs.FS {
	sub, _ := fs.Sub(dist, "dist")
	return sub
}
