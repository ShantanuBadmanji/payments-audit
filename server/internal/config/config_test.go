package config

import (
	"strings"
	"testing"
)

func TestCheckMongoURI(t *testing.T) {
	ok := []string{
		"mongodb+srv://u:p@c0.abcd.mongodb.net/?retryWrites=true&w=majority",
		"mongodb+srv://u:p@c0.abcd.mongodb.net/pams?retryWrites=true",
		"mongodb://localhost:27017",
		"mongodb://localhost:27017/?replicaSet=rs0",
	}
	for _, u := range ok {
		if err := checkMongoURI(u); err != nil {
			t.Errorf("%s: unexpected error %v", u, err)
		}
	}
	bad := map[string]string{
		"":             "required",
		"postgres://x": "must start with",
		"mongodb+srv://u:p@c0.abcd.mongodb.net?retryWrites=true": "'/' before the '?'",
	}
	for u, want := range bad {
		err := checkMongoURI(u)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: got %v, want error containing %q", u, err, want)
		}
		if err != nil && strings.Contains(err.Error(), "u:p@") {
			t.Errorf("error leaks credentials: %v", err)
		}
	}
}

func TestProxyHops(t *testing.T) {
	for v, want := range map[string]int{"": 0, "0": 0, "false": 0, "true": 1, "1": 1, "2": 2, " 2 ": 2} {
		if got, err := proxyHops(v); err != nil || got != want {
			t.Errorf("%q: got %d, %v; want %d", v, got, err, want)
		}
	}
	for _, v := range []string{"-1", "9", "yes please"} {
		if _, err := proxyHops(v); err == nil {
			t.Errorf("%q: want an error", v)
		}
	}
}

func TestLoadPort(t *testing.T) {
	t.Setenv("MONGODB_URI", "mongodb://localhost:27017")
	t.Setenv("JWT_SECRET", strings.Repeat("s", 32))
	t.Setenv("APP_PORT", "")
	t.Setenv("PORT", "10000") // what Render sets
	if c, err := Load(); err != nil || c.Port != "10000" {
		t.Fatalf("PORT: %q, %v", c.Port, err)
	}
	t.Setenv("APP_PORT", "8091")
	if c, _ := Load(); c.Port != "8091" {
		t.Errorf("APP_PORT should win over PORT, got %q", c.Port)
	}
}

func TestLoadClientIP(t *testing.T) {
	t.Setenv("MONGODB_URI", "mongodb://localhost:27017")
	t.Setenv("JWT_SECRET", strings.Repeat("s", 32))
	t.Setenv("TRUST_PROXY", "")
	t.Setenv("CLIENT_IP_HEADER", " CF-Connecting-IP ")
	t.Setenv("DEBUG_CLIENT_IP", "true")
	c, err := Load()
	if err != nil || c.ClientIPHeader != "CF-Connecting-IP" || c.ProxyHops != 0 || !c.DebugClientIP {
		t.Fatalf("header mode: %+v, %v", c, err)
	}
	t.Setenv("TRUST_PROXY", "1")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "not both") {
		t.Errorf("header and hops together: %v", err)
	}
	t.Setenv("CLIENT_IP_HEADER", "")
	t.Setenv("DEBUG_CLIENT_IP", "")
	if c, err := Load(); err != nil || c.ProxyHops != 1 || c.DebugClientIP {
		t.Errorf("defaults: %+v, %v", c, err)
	}
}
