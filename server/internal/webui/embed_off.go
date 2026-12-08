//go:build !embedui

package webui

import "io/fs"

// Dist returns nil: this binary was built without the web app (the default
// for development, where Vite serves it). Build with -tags embedui to
// include it.
func Dist() fs.FS { return nil }
