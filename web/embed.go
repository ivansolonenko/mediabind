// Package web embeds the built front-end so it ships inside the server binary.
package web

import (
	"embed"
	"io/fs"
)

// dist is filled by `npm run build`; "all:" keeps `go build` working while it only contains .gitkeep.
//
//go:embed all:dist
var dist embed.FS

// FS holds the front-end files at its root (index.html, assets/, ...).
var FS = func() fs.FS {
	sub, err := fs.Sub(dist, "dist")
	if err != nil {
		panic(err)
	}
	return sub
}()
