// Package testutil provides helpers for integration tests.
package testutil

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/joho/godotenv"

	"pams/internal/db"
)

// MongoDB connects to MONGODB_TEST_URI using a fresh, uniquely named database
// that is dropped when the test ends.
//
// Integration tests are opt-in: they run when MONGODB_TEST_URI is in the
// environment, or when PAMS_INTEGRATION=1 (then the URI is also read from
// server/.env). With PAMS_INTEGRATION=1 a missing URI fails the test instead
// of skipping it, so a misconfigured run can't pass silently.
func MongoDB(t *testing.T) *db.DB {
	t.Helper()
	requested := os.Getenv("PAMS_INTEGRATION") != ""
	uri := os.Getenv("MONGODB_TEST_URI")
	if uri == "" && requested {
		env, err := readDotEnv()
		if err != nil {
			t.Fatalf("PAMS_INTEGRATION set but server/.env could not be read: %v", err)
		}
		uri = env["MONGODB_TEST_URI"]
	}
	if uri == "" {
		if requested {
			t.Fatal("PAMS_INTEGRATION set but MONGODB_TEST_URI is empty")
		}
		t.Skip("integration test: set PAMS_INTEGRATION=1 (make test-integration) to run")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	name := fmt.Sprintf("pams_test_%d", time.Now().UnixNano())
	d, err := db.Connect(ctx, uri, name)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		// Drop collections rather than the database: Atlas app users usually
		// lack dropDatabase. Report failures so leaked databases get noticed.
		if err := db.DropAllCollections(ctx, d.DB); err != nil {
			t.Errorf("cleanup of %s failed (run `pamsctl purge-test-dbs`): %v", name, err)
		}
		_ = d.Close(ctx)
	})
	if err := d.EnsureIndexes(ctx); err != nil {
		t.Fatalf("ensure indexes: %v", err)
	}
	return d
}

// readDotEnv parses the .env next to go.mod without touching the process env.
// (Shell-sourcing .env is unsafe: an unquoted '&' in a Mongo URI backgrounds
// the assignment.)
func readDotEnv() (map[string]string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return nil, err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return godotenv.Read(filepath.Join(dir, ".env"))
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return nil, errors.New("go.mod not found above " + dir)
		}
		dir = parent
	}
}
