package router

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"pams/internal/auth"
	"pams/internal/authz"
	"pams/internal/handlers"
	"pams/internal/store"
)

type okPinger struct{}

func (okPinger) Ping(context.Context) error { return nil }

// newTestRouter builds a router without a database. Only routes that never
// reach a service can be exercised with it.
func newTestRouter() http.Handler {
	tokens := auth.NewTokenIssuer([]byte(strings.Repeat("k", 32)), time.Minute)
	return New(Deps{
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
	})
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
