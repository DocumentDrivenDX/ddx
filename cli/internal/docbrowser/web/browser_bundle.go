package web

import "io/fs"

// BrowserBundle returns the separately built document browser application.
func BrowserBundle() (fs.FS, error) {
	return fs.Sub(frontendFiles, "build/browser")
}
