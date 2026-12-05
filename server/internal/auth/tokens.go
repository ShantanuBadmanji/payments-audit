package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"time"
)

// NewRefreshToken returns a random opaque token and the hash to store.
// Only the hash is persisted; the raw token lives in the client's cookie.
func NewRefreshToken() (raw, hash string) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic("crypto/rand failed: " + err.Error())
	}
	raw = base64.RawURLEncoding.EncodeToString(b)
	return raw, HashToken(raw)
}

func HashToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

const (
	AccessCookie  = "pams_at"
	RefreshCookie = "pams_rt"
	// The refresh cookie is only sent to the auth endpoints that need it.
	refreshCookiePath = "/api/v1/auth"
)

type CookieConfig struct {
	Secure bool
}

// SetAuthCookies writes both auth cookies. Both are HttpOnly so page scripts
// cannot read them; SameSite blocks them on cross-site POSTs (CSRF).
func (c CookieConfig) SetAuthCookies(w http.ResponseWriter, access string, accessExp time.Time, refresh string, refreshExp time.Time) {
	http.SetCookie(w, &http.Cookie{
		Name: AccessCookie, Value: access, Path: "/api",
		Expires: accessExp, MaxAge: maxAge(accessExp),
		HttpOnly: true, Secure: c.Secure, SameSite: http.SameSiteLaxMode,
	})
	http.SetCookie(w, &http.Cookie{
		Name: RefreshCookie, Value: refresh, Path: refreshCookiePath,
		Expires: refreshExp, MaxAge: maxAge(refreshExp),
		HttpOnly: true, Secure: c.Secure, SameSite: http.SameSiteStrictMode,
	})
}

func (c CookieConfig) ClearAuthCookies(w http.ResponseWriter) {
	for _, ck := range []struct{ name, path string }{{AccessCookie, "/api"}, {RefreshCookie, refreshCookiePath}} {
		http.SetCookie(w, &http.Cookie{
			Name: ck.name, Value: "", Path: ck.path, MaxAge: -1,
			HttpOnly: true, Secure: c.Secure, SameSite: http.SameSiteLaxMode,
		})
	}
}

func maxAge(exp time.Time) int {
	s := int(time.Until(exp).Seconds())
	if s < 1 {
		return -1
	}
	return s
}
