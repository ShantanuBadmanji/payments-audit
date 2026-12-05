// Package auth handles credentials and tokens: bcrypt password hashing,
// short-lived JWT access tokens, opaque refresh tokens and auth cookies.
package auth

import (
	"fmt"

	"golang.org/x/crypto/bcrypt"
)

const (
	bcryptCost = 12
	// MinPasswordLen and MaxPasswordLen bound accepted passwords. bcrypt
	// silently ignores input past 72 bytes, so longer input is rejected.
	MinPasswordLen = 10
	MaxPasswordLen = 72
)

// dummyHash is compared against when a login names an unknown email, so
// unknown and known emails take about the same time to reject.
var dummyHash, _ = bcrypt.GenerateFromPassword([]byte("pams-timing-equalizer"), bcryptCost)

func HashPassword(pw string) (string, error) {
	if len(pw) < MinPasswordLen || len(pw) > MaxPasswordLen {
		return "", fmt.Errorf("password must be %d-%d bytes", MinPasswordLen, MaxPasswordLen)
	}
	h, err := bcrypt.GenerateFromPassword([]byte(pw), bcryptCost)
	if err != nil {
		return "", err
	}
	return string(h), nil
}

// CheckPassword reports whether pw matches hash. An empty hash (unknown user)
// still runs a full bcrypt comparison and returns false.
func CheckPassword(hash, pw string) bool {
	if hash == "" {
		_ = bcrypt.CompareHashAndPassword(dummyHash, []byte(pw))
		return false
	}
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(pw)) == nil
}
