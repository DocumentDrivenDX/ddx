package web

import "embed"

// build/.gitkeep lets CLI-only builds compile before Bun builds the browser.
//
//go:embed all:build
var frontendFiles embed.FS
