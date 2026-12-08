package webui

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func TestHandler(t *testing.T) {
	h, err := Handler(fstest.MapFS{
		"index.html":          {Data: []byte("<!doctype html><title>PAMS</title>")},
		"assets/index-ab1.js": {Data: []byte("console.log(1)")},
		"favicon.svg":         {Data: []byte("<svg/>")},
	})
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		path        string
		status      int
		body, cache string
		csp         bool
	}{
		{"/", 200, "<!doctype", "no-cache", true},
		{"/index.html", 200, "<!doctype", "no-cache", true},
		{"/transactions", 200, "<!doctype", "no-cache", true}, // the app's own routes
		{"/customers/bob-smith", 200, "<!doctype", "no-cache", true},
		{"/assets/index-ab1.js", 200, "console.log", "public, max-age=31536000, immutable", false},
		{"/favicon.svg", 200, "<svg", "public, max-age=3600", false},
		{"/assets/index-old.js", 404, "", "", false}, // never HTML in place of a script
		{"/robots.txt", 404, "", "", false},
		{"/../index.html", 200, "<!doctype", "no-cache", true},
	}
	for _, c := range cases {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", c.path, nil))
		if rec.Code != c.status {
			t.Errorf("%s: status %d, want %d", c.path, rec.Code, c.status)
			continue
		}
		if c.status != 200 {
			continue
		}
		if !strings.HasPrefix(rec.Body.String(), c.body) {
			t.Errorf("%s: body %q", c.path, rec.Body)
		}
		if got := rec.Header().Get("Cache-Control"); got != c.cache {
			t.Errorf("%s: Cache-Control %q, want %q", c.path, got, c.cache)
		}
		if got := rec.Header().Get("Content-Security-Policy") != ""; got != c.csp {
			t.Errorf("%s: CSP sent = %v", c.path, got)
		}
	}

	// Content types come from the extension.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/assets/index-ab1.js", nil))
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "javascript") {
		t.Errorf("js content type %q", ct)
	}

	// A reload revalidates index.html cheaply.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	etag := rec.Header().Get("ETag")
	req := httptest.NewRequest("GET", "/dashboard", nil)
	req.Header.Set("If-None-Match", etag)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if etag == "" || rec.Code != http.StatusNotModified {
		t.Errorf("revalidation: etag %q, status %d", etag, rec.Code)
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST: status %d", rec.Code)
	}

	if _, err := Handler(fstest.MapFS{"assets/a.js": {Data: []byte("x")}}); err == nil {
		t.Error("a build without index.html should be refused")
	}
}
