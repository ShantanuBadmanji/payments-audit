// Package webui serves the built web app (web/dist) from the API server, so
// one process serves both on one origin: no CORS, and the auth cookies stay
// first-party.
package webui

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strings"
	"time"
)

// ContentSecurityPolicy is sent with the app's HTML. Scripts, fonts and API
// calls come only from this origin; styles may be inline because Mantine
// writes its CSS variables in a <style> element and components use style
// attributes.
const ContentSecurityPolicy = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; " +
	"img-src 'self' data: blob:; font-src 'self' data:; connect-src 'self'; object-src 'none'; " +
	"base-uri 'self'; form-action 'self'; frame-ancestors 'none'"

type file struct {
	data []byte
	etag string
}

type handler struct {
	files map[string]file
}

// Handler serves the files in dist. A path with no file extension that
// matches no file gets index.html, so the app's own router can show it
// (e.g. /transactions after a reload); a missing file such as an old
// /assets/*.js is a 404, not HTML the browser would try to run.
//
// Vite's hashed /assets/* never change, so browsers keep them for a year;
// everything else is revalidated with an ETag on every load, so a deploy
// takes effect at the next page load.
func Handler(dist fs.FS) (http.Handler, error) {
	h := &handler{files: map[string]file{}}
	err := fs.WalkDir(dist, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := fs.ReadFile(dist, p)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(data)
		// Weak: the bytes on the wire differ when the response is compressed.
		h.files[p] = file{data: data, etag: `W/"` + hex.EncodeToString(sum[:12]) + `"`}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if _, ok := h.files["index.html"]; !ok {
		return nil, errors.New("webui: the build has no index.html")
	}
	return h, nil
}

func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	f, ok := h.files[name]
	switch {
	case ok && name != "index.html":
	case ok || name == "" || path.Ext(name) == "":
		name, f = "index.html", h.files["index.html"]
	default:
		http.NotFound(w, r)
		return
	}

	hd := w.Header()
	switch {
	case name == "index.html":
		hd.Set("Cache-Control", "no-cache")
		hd.Set("Content-Security-Policy", ContentSecurityPolicy)
	case strings.HasPrefix(name, "assets/"):
		hd.Set("Cache-Control", "public, max-age=31536000, immutable")
	default:
		hd.Set("Cache-Control", "public, max-age=3600")
	}
	if ct := mime.TypeByExtension(path.Ext(name)); ct != "" {
		hd.Set("Content-Type", ct)
	}
	hd.Set("ETag", f.etag)
	http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(f.data))
}
