package router

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"pams/internal/auth"
	"pams/internal/authz"
	"pams/internal/handlers"
	"pams/internal/store"
	"pams/internal/webui"
)

type okPinger struct{}

func (okPinger) Ping(context.Context) error { return nil }

// newTestRouter builds a router without a database. Only routes that never
// reach a service can be exercised with it.
func newTestRouter(opts ...func(*Deps)) http.Handler {
	tokens := auth.NewTokenIssuer([]byte(strings.Repeat("k", 32)), time.Minute)
	d := Deps{
		Log:          slog.New(slog.NewTextHandler(io.Discard, nil)),
		DB:           okPinger{},
		Tokens:       tokens,
		Resolver:     authz.NewResolver(store.AuthzLoader{}, time.Minute),
		Auth:         &handlers.Auth{},
		Customers:    &handlers.Customers{},
		Items:        &handlers.Items{},
		Transactions: &handlers.Transactions{},
		Serving:      &handlers.Serving{},
		Credit:       &handlers.Credit{},
		Audit:        &handlers.Audit{},
		Reports:      &handlers.Reports{},
		Dashboard:    &handlers.Dashboard{},
		Users:        &handlers.Users{},
		Roles:        &handlers.Roles{},
		Org:          &handlers.Org{},
		Platform:     &handlers.Platform{},
	}
	for _, o := range opts {
		o(&d)
	}
	return New(d)
}

func TestRouterBasics(t *testing.T) {
	h := newTestRouter()
	cases := []struct {
		name, method, path, ctype, body string
		want                            int
	}{
		{"health", "GET", "/healthz", "", "", 200},
		{"me unauthenticated", "GET", "/api/v1/me", "", "", 401},
		{"permissions unauthenticated", "GET", "/api/v1/permissions", "", "", 401},
		{"unknown endpoint", "GET", "/api/v1/nope", "", "", 404},
		{"form post rejected", "POST", "/api/v1/auth/login", "application/x-www-form-urlencoded", "email=a", 415},
		{"bad token", "GET", "/api/v1/me", "", "", 401},
		{"customers unauthenticated", "GET", "/api/v1/customers", "", "", 401},
		{"transactions unauthenticated", "POST", "/api/v1/transactions", "application/json", "{}", 401},
		{"audit unauthenticated", "GET", "/api/v1/audit", "", "", 401},
		{"items unauthenticated", "DELETE", "/api/v1/items/0123456789abcdef01234567", "", "", 401},
	}
	for _, c := range cases {
		req := httptest.NewRequest(c.method, c.path, strings.NewReader(c.body))
		if c.ctype != "" {
			req.Header.Set("Content-Type", c.ctype)
		}
		if c.name == "bad token" {
			req.AddCookie(&http.Cookie{Name: auth.AccessCookie, Value: "garbage"})
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != c.want {
			t.Errorf("%s: status %d, want %d (body %s)", c.name, rec.Code, c.want, rec.Body)
		}
		if strings.HasPrefix(c.path, "/api/") {
			if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
				t.Errorf("%s: content-type %q, want JSON", c.name, ct)
			}
			if rec.Header().Get("Cache-Control") != "no-store" {
				t.Errorf("%s: missing Cache-Control: no-store", c.name)
			}
		}
	}
}

func get(h http.Handler, method, path string, header ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(""))
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// One process serves the web app and the API on one origin.
func TestWebApp(t *testing.T) {
	web, err := webui.Handler(fstest.MapFS{
		"index.html":       {Data: []byte("<!doctype html><title>PAMS</title>" + strings.Repeat(" ", 2048))},
		"assets/app-1.js":  {Data: []byte("console.log(1)")},
		"assets/app-1.css": {Data: []byte("body{}")},
	})
	if err != nil {
		t.Fatal(err)
	}
	h := newTestRouter(func(d *Deps) { d.Web = web; d.HSTS = true })

	page := get(h, "GET", "/transactions")
	if page.Code != 200 || !strings.Contains(page.Body.String(), "<title>PAMS") {
		t.Fatalf("app route: %d %q", page.Code, page.Body)
	}
	if csp := page.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "script-src 'self'") {
		t.Errorf("app CSP %q", csp)
	}
	if got := page.Header().Get("Strict-Transport-Security"); got == "" {
		t.Error("no HSTS over HTTPS")
	}
	if got := get(h, "GET", "/assets/app-1.js").Header().Get("Cache-Control"); !strings.Contains(got, "immutable") {
		t.Errorf("asset Cache-Control %q", got)
	}
	// Compressed when the browser accepts it.
	if gz := get(h, "GET", "/", "Accept-Encoding", "gzip"); gz.Header().Get("Content-Encoding") != "gzip" {
		t.Errorf("index.html not compressed: %v", gz.Header())
	}

	// /api never falls through to the app.
	for _, path := range []string{"/api/v1/nope", "/api/v2/me", "/api"} {
		rec := get(h, "GET", path)
		if rec.Code != 404 || !strings.HasPrefix(rec.Header().Get("Content-Type"), "application/json") {
			t.Errorf("%s: %d %s", path, rec.Code, rec.Header().Get("Content-Type"))
		}
	}
	api := get(h, "GET", "/api/v1/me")
	if csp := api.Header().Get("Content-Security-Policy"); csp != "default-src 'none'; frame-ancestors 'none'" {
		t.Errorf("API CSP %q", csp)
	}
	if get(h, "GET", "/healthz").Code != 200 {
		t.Error("health check broken by the app mount")
	}
	if rec := get(h, "POST", "/transactions"); rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST to an app route: %d", rec.Code)
	}

	// Without the app (development), nothing but the API is served.
	if rec := get(newTestRouter(), "GET", "/transactions"); rec.Code != 404 {
		t.Errorf("no app: %d", rec.Code)
	}
	if rec := get(newTestRouter(), "GET", "/healthz"); rec.Header().Get("Strict-Transport-Security") != "" {
		t.Error("HSTS without HTTPS")
	}
}

// Rate limits key on the address our proxy saw: a client can't dodge them by
// sending its own X-Forwarded-For.
func TestRateLimitBehindProxy(t *testing.T) {
	h := newTestRouter(func(d *Deps) { d.ProxyHops = 1 })
	signup := func(xff string) *httptest.ResponseRecorder {
		// Invalid JSON: the limiter runs first, then the handler rejects it without a database.
		return get(h, "POST", "/api/v1/auth/signup", "Content-Type", "application/json", "X-Forwarded-For", xff)
	}
	for i := range 10 {
		if rec := signup(fmt.Sprintf("10.0.0.%d, 203.0.113.7", i)); rec.Code == http.StatusTooManyRequests {
			t.Fatalf("request %d limited too early", i+1)
		}
	}
	rec := signup("10.9.9.9, 203.0.113.7")
	if rec.Code != http.StatusTooManyRequests || !strings.Contains(rec.Body.String(), "too many attempts") {
		t.Fatalf("11th request from 203.0.113.7: %d %s", rec.Code, rec.Body)
	}
	if rec := signup("203.0.113.8"); rec.Code == http.StatusTooManyRequests {
		t.Error("another client was limited too")
	}
}

// With CLIENT_IP_HEADER the edge's header is the client IP, and a client's
// own X-Forwarded-For counts for nothing.
func TestClientIPHeader(t *testing.T) {
	h := newTestRouter(func(d *Deps) { d.ClientIPHeader = "CF-Connecting-IP"; d.DebugClientIP = true })
	rec := get(h, "GET", "/api/v1/debug/client-ip", "CF-Connecting-IP", "198.51.100.4", "X-Forwarded-For", "203.0.113.9")
	if rec.Code != 200 {
		t.Fatalf("debug endpoint: %d %s", rec.Code, rec.Body)
	}
	var got struct {
		Resolved   string              `json:"resolved"`
		RemoteAddr string              `json:"remoteAddr"`
		Headers    map[string][]string `json:"headers"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Resolved != "198.51.100.4" || got.RemoteAddr == "" || got.Headers["X-Forwarded-For"][0] != "203.0.113.9" {
		t.Errorf("debug report: %+v", got)
	}

	// Limits follow the header, whatever X-Forwarded-For says.
	for i := range 10 {
		get(h, "POST", "/api/v1/auth/signup", "Content-Type", "application/json",
			"CF-Connecting-IP", "198.51.100.4", "X-Forwarded-For", fmt.Sprintf("10.0.0.%d", i))
	}
	if rec := get(h, "POST", "/api/v1/auth/signup", "Content-Type", "application/json",
		"CF-Connecting-IP", "198.51.100.4", "X-Forwarded-For", "10.1.1.1"); rec.Code != http.StatusTooManyRequests {
		t.Errorf("11th signup from 198.51.100.4: %d", rec.Code)
	}
}

func TestDebugClientIPOffByDefault(t *testing.T) {
	if rec := get(newTestRouter(), "GET", "/api/v1/debug/client-ip"); rec.Code != 404 {
		t.Errorf("debug endpoint without DEBUG_CLIENT_IP: %d", rec.Code)
	}
}
