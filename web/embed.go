// Package web holds the built web app.
package web

import (
	"embed"
	"io/fs"
)

// The build directory always exists, with only .gitkeep before the first
// `make build`, so that Go code compiles without Node.js.
//
//go:embed all:build
var build embed.FS

// Files returns the built app.
func Files() (fs.FS, error) { return fs.Sub(build, "build") }
