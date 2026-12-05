// Package config loads runtime configuration from environment variables.
package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Env          string // "development" or "production"
	Port         string
	MongoURI     string
	MongoDB      string
	JWTSecret    []byte
	AccessTTL    time.Duration
	RefreshTTL   time.Duration
	CookieSecure bool
	// TrustProxy makes the server take the client IP from X-Forwarded-For /
	// X-Real-IP (for rate limiting). Enable only behind a trusted proxy.
	TrustProxy bool
}

func (c Config) IsProduction() bool { return c.Env == "production" }

// Load reads configuration from the environment. Required: MONGODB_URI, JWT_SECRET.
func Load() (Config, error) {
	c := Config{
		Env:      getenv("APP_ENV", "development"),
		Port:     getenv("APP_PORT", "8080"),
		MongoURI: os.Getenv("MONGODB_URI"),
		MongoDB:  getenv("MONGODB_DB", "pams"),
	}
	var errs []error

	if err := checkMongoURI(c.MongoURI); err != nil {
		errs = append(errs, err)
	}
	secret := os.Getenv("JWT_SECRET")
	if len(secret) < 32 {
		errs = append(errs, errors.New("JWT_SECRET is required and must be at least 32 characters"))
	}
	c.JWTSecret = []byte(secret)

	var err error
	if c.AccessTTL, err = durationEnv("ACCESS_TOKEN_TTL", 15*time.Minute); err != nil {
		errs = append(errs, err)
	}
	if c.RefreshTTL, err = durationEnv("REFRESH_TOKEN_TTL", 30*24*time.Hour); err != nil {
		errs = append(errs, err)
	}
	if c.CookieSecure, err = boolEnv("COOKIE_SECURE", c.IsProduction()); err != nil {
		errs = append(errs, err)
	}
	if c.TrustProxy, err = boolEnv("TRUST_PROXY", false); err != nil {
		errs = append(errs, err)
	}
	if c.Env != "development" && c.Env != "production" {
		errs = append(errs, fmt.Errorf("APP_ENV must be development or production, got %q", c.Env))
	}
	return c, errors.Join(errs...)
}

// checkMongoURI catches common connection-string mistakes with a clearer
// message than the driver's "invalid connection string". It never echoes the
// URI, which contains credentials.
func checkMongoURI(uri string) error {
	if uri == "" {
		return errors.New("MONGODB_URI is required")
	}
	_, rest, ok := strings.Cut(uri, "://")
	if !ok || !(strings.HasPrefix(uri, "mongodb://") || strings.HasPrefix(uri, "mongodb+srv://")) {
		return errors.New("MONGODB_URI must start with mongodb:// or mongodb+srv://")
	}
	if i := strings.LastIndex(rest, "@"); i >= 0 {
		rest = rest[i+1:]
	}
	if host, _, hasQuery := strings.Cut(rest, "?"); hasQuery && !strings.Contains(host, "/") {
		return errors.New("MONGODB_URI needs a '/' before the '?' options, e.g. ...mongodb.net/?retryWrites=true")
	}
	return nil
}

func getenv(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

func durationEnv(key string, def time.Duration) (time.Duration, error) {
	v := os.Getenv(key)
	if v == "" {
		return def, nil
	}
	d, err := time.ParseDuration(v)
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("%s must be a positive duration like 15m: %q", key, v)
	}
	return d, nil
}

func boolEnv(key string, def bool) (bool, error) {
	v := os.Getenv(key)
	if v == "" {
		return def, nil
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return false, fmt.Errorf("%s must be true or false: %q", key, v)
	}
	return b, nil
}
