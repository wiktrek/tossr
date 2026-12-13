// Package web holds the built frontend (see package.json), embedded into the binary.
package web

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var dist embed.FS

// Dist is the contents of dist/: index.html and the assets it loads.
var Dist, _ = fs.Sub(dist, "dist")

