package web

import (
	"embed"
	"io/fs"
	"net/http"
)

//go:embed index.html app.js styles/*.css
var assets embed.FS

// FileSystem returns an http.FileSystem rooted at the embedded web workbench assets.
func FileSystem() (http.FileSystem, error) {
	sub, err := fs.Sub(assets, ".")
	if err != nil {
		return nil, err
	}
	return http.FS(sub), nil
}
