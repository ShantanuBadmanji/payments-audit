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
