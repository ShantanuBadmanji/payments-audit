package auth

import (
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

func TestPassword(t *testing.T) {
	h, err := HashPassword("correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	if !CheckPassword(h, "correct horse battery") {
		t.Fatal("expected match")
	}
	if CheckPassword(h, "wrong password!") {
		t.Fatal("expected mismatch")
	}
	if CheckPassword("", "anything at all") {
		t.Fatal("empty hash must never match")
	}
	if _, err := HashPassword("short"); err == nil {
		t.Fatal("expected error for short password")
	}
	if _, err := HashPassword(strings.Repeat("a", 73)); err == nil {
		t.Fatal("expected error for >72 byte password")
	}
}

func TestJWTRoundTrip(t *testing.T) {
	iss := NewTokenIssuer([]byte(strings.Repeat("k", 32)), 15*time.Minute)
	tok, exp, err := iss.Issue("u1", "o1", "s1", false)
	if err != nil {
		t.Fatal(err)
	}
	if time.Until(exp) < 14*time.Minute {
		t.Fatalf("unexpected expiry %v", exp)
	}
	c, err := iss.Parse(tok)
	if err != nil {
		t.Fatal(err)
	}
	if c.Subject != "u1" || c.OrgID != "o1" || c.SessionID != "s1" || c.SuperAdmin {
		t.Fatalf("bad claims %+v", c)
	}
}

func TestJWTRejects(t *testing.T) {
	secret := []byte(strings.Repeat("k", 32))
	iss := NewTokenIssuer(secret, time.Minute)

	// Expired.
	past := NewTokenIssuer(secret, time.Minute)
	past.now = func() time.Time { return time.Now().Add(-time.Hour) }
	old, _, _ := past.Issue("u", "o", "s", false)
	if _, err := iss.Parse(old); err == nil {
		t.Error("expired token accepted")
	}

	// Wrong secret.
	other := NewTokenIssuer([]byte(strings.Repeat("z", 32)), time.Minute)
	forged, _, _ := other.Issue("u", "o", "s", false)
	if _, err := iss.Parse(forged); err == nil {
		t.Error("token signed with another secret accepted")
	}

	// alg=none.
	none, _ := jwt.NewWithClaims(jwt.SigningMethodNone, jwt.MapClaims{
		"sub": "u", "sid": "s", "iss": "pams", "exp": time.Now().Add(time.Hour).Unix(),
	}).SignedString(jwt.UnsafeAllowNoneSignatureType)
	if _, err := iss.Parse(none); err == nil {
		t.Error("alg=none token accepted")
	}

	// Missing session id.
	noSid, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"sub": "u", "iss": "pams", "exp": time.Now().Add(time.Hour).Unix(),
	}).SignedString(secret)
	if _, err := iss.Parse(noSid); err == nil {
		t.Error("token without sid accepted")
	}

	if _, err := iss.Parse("garbage"); err == nil {
		t.Error("garbage accepted")
	}
}

func TestRefreshToken(t *testing.T) {
	a, ha := NewRefreshToken()
	b, hb := NewRefreshToken()
	if a == b || ha == hb {
		t.Fatal("tokens must be unique")
	}
	if HashToken(a) != ha || len(ha) != 64 {
		t.Fatal("hash mismatch")
	}
}
