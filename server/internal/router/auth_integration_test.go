package router

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"pams/internal/auth"
	"pams/internal/authz"
	"pams/internal/db"
	"pams/internal/handlers"
	"pams/internal/services"
	"pams/internal/store"
	"pams/internal/testutil"
)

// apiClient drives the real router with explicit cookies so each step of the
// session lifecycle is visible in the test.
type apiClient struct {
	t *testing.T
	h http.Handler
}

type resp struct {
	code    int
	body    map[string]any
	cookies map[string]string
	raw     []byte // the body as sent, for non-JSON responses
	header  http.Header
}

func (c apiClient) do(method, path, body string, cookies map[string]string) resp {
	c.t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range cookies {
		req.AddCookie(&http.Cookie{Name: k, Value: v})
	}
	rec := httptest.NewRecorder()
	c.h.ServeHTTP(rec, req)
	out := resp{code: rec.Code, body: map[string]any{}, cookies: map[string]string{}, raw: rec.Body.Bytes(), header: rec.Header()}
	_ = json.Unmarshal(rec.Body.Bytes(), &out.body)
	for _, ck := range rec.Result().Cookies() {
		out.cookies[ck.Name] = ck.Value
	}
	return out
}

// testEnv is a router backed by a throwaway database, plus direct store
// access for setup and assertions that the API doesn't expose yet.
type testEnv struct {
	c  apiClient
	st *store.Store
	d  *db.DB
}

func newIntegrationEnv(t *testing.T) testEnv {
	d := testutil.MongoDB(t)
	st := store.New(d)
	tokens := auth.NewTokenIssuer([]byte(strings.Repeat("k", 32)), 15*time.Minute)
	res := authz.NewResolver(store.AuthzLoader{S: st}, 30*time.Second)
	svc := services.NewAuthService(d, st, tokens, time.Hour, res)
	h := New(Deps{
		Log:          slog.New(slog.NewTextHandler(io.Discard, nil)),
		DB:           d,
		Tokens:       tokens,
		Resolver:     res,
		Auth:         &handlers.Auth{Svc: svc, Cookies: auth.CookieConfig{}},
		Customers:    &handlers.Customers{Svc: services.NewCustomerService(d, st)},
		Items:        &handlers.Items{Svc: services.NewItemService(d, st)},
		Transactions: &handlers.Transactions{Svc: services.NewTransactionService(d, st)},
		Serving:      &handlers.Serving{Svc: services.NewServingService(d, st)},
		Credit:       &handlers.Credit{Svc: services.NewCreditService(d, st)},
		Audit:        &handlers.Audit{Svc: services.NewAuditService(st)},
		Reports:      &handlers.Reports{Svc: services.NewReportService(st)},
		Dashboard:    &handlers.Dashboard{Svc: services.NewReportService(st)},
		Users:        &handlers.Users{Svc: services.NewUserService(d, st, res)},
		Roles:        &handlers.Roles{Svc: services.NewRoleService(d, st, res)},
		Org:          &handlers.Org{Svc: services.NewOrgService(d, st, res)},
		Platform:     &handlers.Platform{Svc: services.NewPlatformService(d, st, res)},
	})
	return testEnv{c: apiClient{t: t, h: h}, st: st, d: d}
}

func newIntegrationRouter(t *testing.T) http.Handler { return newIntegrationEnv(t).c.h }

const signupBody = `{"orgName":"Test Café","currency":"usd","timezone":"Asia/Kolkata",
	"displayName":"Owner One","email":"Owner@Example.com","password":"supersecret1"}`

func TestAuthLifecycle(t *testing.T) {
	c := apiClient{t: t, h: newIntegrationRouter(t)}

	// Signup creates the org and signs the owner in.
	r := c.do("POST", "/api/v1/auth/signup", signupBody, nil)
	if r.code != 201 {
		t.Fatalf("signup: %d %v", r.code, r.body)
	}
	if r.body["isOwner"] != true {
		t.Fatalf("signup user must be owner: %v", r.body)
	}
	org := r.body["org"].(map[string]any)
	if org["currency"] != "USD" || org["timezone"] != "Asia/Kolkata" {
		t.Fatalf("org not normalized: %v", org)
	}
	if perms := r.body["permissions"].([]any); len(perms) != len(authz.All()) {
		t.Fatalf("owner should hold all %d permissions, got %d", len(authz.All()), len(perms))
	}
	at, rt := r.cookies[auth.AccessCookie], r.cookies[auth.RefreshCookie]
	if at == "" || rt == "" {
		t.Fatalf("auth cookies not set: %v", r.cookies)
	}

	// Duplicate email (case-insensitive) is rejected.
	if r := c.do("POST", "/api/v1/auth/signup", signupBody, nil); r.code != 409 {
		t.Fatalf("duplicate signup: %d %v", r.code, r.body)
	}

	// /me works with the access cookie.
	if r := c.do("GET", "/api/v1/me", "", map[string]string{auth.AccessCookie: at}); r.code != 200 {
		t.Fatalf("me: %d %v", r.code, r.body)
	}

	// Login: wrong password, unknown email, then success.
	if r := c.do("POST", "/api/v1/auth/login", `{"email":"owner@example.com","password":"wrongwrong1"}`, nil); r.code != 401 {
		t.Fatalf("wrong password: %d", r.code)
	}
	if r := c.do("POST", "/api/v1/auth/login", `{"email":"ghost@example.com","password":"supersecret1"}`, nil); r.code != 401 {
		t.Fatalf("unknown email: %d", r.code)
	}
	if r := c.do("POST", "/api/v1/auth/login", `{"email":"OWNER@example.com","password":"supersecret1"}`, nil); r.code != 200 {
		t.Fatalf("login: %d %v", r.code, r.body)
	}

	// Refresh rotates the refresh token.
	r = c.do("POST", "/api/v1/auth/refresh", "", map[string]string{auth.RefreshCookie: rt})
	if r.code != 200 {
		t.Fatalf("refresh: %d %v", r.code, r.body)
	}
	at2, rt2 := r.cookies[auth.AccessCookie], r.cookies[auth.RefreshCookie]
	if rt2 == "" || rt2 == rt {
		t.Fatal("refresh token was not rotated")
	}

	// Replaying the old refresh token inside the grace window fails without
	// killing the session (benign multi-tab race).
	if r := c.do("POST", "/api/v1/auth/refresh", "", map[string]string{auth.RefreshCookie: rt}); r.code != 401 {
		t.Fatalf("old refresh token reuse: %d", r.code)
	}
	if r := c.do("GET", "/api/v1/me", "", map[string]string{auth.AccessCookie: at2}); r.code != 200 {
		t.Fatalf("session should survive in-grace replay: %d", r.code)
	}

	// Logout revokes the session immediately, even for a still-valid access token.
	if r := c.do("POST", "/api/v1/auth/logout", "", map[string]string{auth.RefreshCookie: rt2}); r.code != 204 {
		t.Fatalf("logout: %d", r.code)
	}
	if r := c.do("GET", "/api/v1/me", "", map[string]string{auth.AccessCookie: at2}); r.code != 401 {
		t.Fatalf("access token must stop working after logout: %d", r.code)
	}
	if r := c.do("POST", "/api/v1/auth/refresh", "", map[string]string{auth.RefreshCookie: rt2}); r.code != 401 {
		t.Fatalf("refresh after logout: %d", r.code)
	}
}

// Repeated wrong passwords block that email for a while, even with the
// right password and from any address; other accounts carry on.
func TestLoginThrottle(t *testing.T) {
	c := apiClient{t: t, h: newIntegrationRouter(t)}
	if r := c.do("POST", "/api/v1/auth/signup", signupBody, nil); r.code != 201 {
		t.Fatalf("signup: %d %v", r.code, r.body)
	}
	attempt := 0
	login := func(email, password string) resp {
		attempt++
		req := httptest.NewRequest("POST", "/api/v1/auth/login",
			strings.NewReader(fmt.Sprintf(`{"email":%q,"password":%q}`, email, password)))
		req.Header.Set("Content-Type", "application/json")
		req.RemoteAddr = fmt.Sprintf("198.51.100.%d:4000", attempt) // a new address every time
		rec := httptest.NewRecorder()
		c.h.ServeHTTP(rec, req)
		out := resp{code: rec.Code, body: map[string]any{}}
		_ = json.Unmarshal(rec.Body.Bytes(), &out.body)
		return out
	}
	for i := range 10 {
		if r := login("owner@example.com", "wrongwrong1"); r.code != 401 {
			t.Fatalf("wrong password %d: %d %v", i+1, r.code, r.body)
		}
	}
	r := login("OWNER@example.com", "supersecret1")
	if msg, _ := r.body["error"].(string); r.code != 429 || !strings.Contains(msg, "try again in 15 minutes") {
		t.Fatalf("after 10 wrong passwords: %d %v", r.code, r.body)
	}
	// An unknown address is counted the same way, so a block reveals nothing.
	for range 10 {
		login("ghost@example.com", "wrongwrong1")
	}
	if r := login("ghost@example.com", "wrongwrong1"); r.code != 429 || !strings.Contains(fmt.Sprint(r.body["error"]), "this email") {
		t.Fatalf("unknown email: %d %v", r.code, r.body)
	}
}

func TestSignupValidation(t *testing.T) {
	c := apiClient{t: t, h: newIntegrationRouter(t)}
	r := c.do("POST", "/api/v1/auth/signup",
		`{"orgName":"X","currency":"ZZZ","timezone":"Nowhere/City","displayName":"","email":"bad","password":"short"}`, nil)
	if r.code != 400 {
		t.Fatalf("want 400, got %d", r.code)
	}
	fields, _ := r.body["fields"].(map[string]any)
	for _, f := range []string{"orgName", "currency", "timezone", "displayName", "email", "password"} {
		if _, ok := fields[f]; !ok {
			t.Errorf("missing field error %q: %v", f, fields)
		}
	}
}
