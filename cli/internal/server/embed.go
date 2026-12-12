package server

import (
	"embed"
	"io/fs"
)

// Keep frontend/build/.gitkeep tracked so fresh checkouts can compile this
// package before Bun populates the real SPA bundle.
//
//go:embed all:frontend/build
var frontendFiles embed.FS

// DocumentBrowserAssets returns the standalone document browser bundle.
func DocumentBrowserAssets() fs.FS {
	app, err := fs.Sub(frontendFiles, "frontend/build/browser")
	if err != nil {
		panic(err)
	}
	return app
}
