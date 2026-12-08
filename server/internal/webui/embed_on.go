//go:build embedui

package webui

import (
	"embed"
	"io/fs"
)

// dist is web/dist, copied here by `make build` and the Dockerfile before
// building with -tags embedui.
//
//go:embed all:dist
var dist embed.FS

// Dist returns the embedded web app.
func Dist() fs.FS {
	sub, err := fs.Sub(dist, "dist")
	if err != nil {
		panic(err) // cannot happen: the directive above guarantees dist exists
	}
	return sub
}
