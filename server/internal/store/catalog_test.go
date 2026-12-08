package store

import (
	"regexp"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

func TestWordPrefixPattern(t *testing.T) {
	cases := []struct {
		token, subject string
		want           bool
	}{
		{"ali", "alice-smith", true},
		{"smi", "alice-smith", true},
		{"lic", "alice-smith", false}, // not at a word start
		{"smith", "blacksmith", false},
		{"a.c", "abc", false}, // regex metacharacters are literal
		{"a.c", "a.c-x", true},
	}
	for _, c := range cases {
		re := regexp.MustCompile(wordPrefixPattern(c.token))
		if got := re.MatchString(c.subject); got != c.want {
			t.Errorf("token %q on %q: got %v, want %v", c.token, c.subject, got, c.want)
		}
	}
}

func TestSlugFamilyPattern(t *testing.T) {
	re := regexp.MustCompile(slugFamilyPattern("bob-smith"))
	for s, want := range map[string]bool{
		"bob-smith":     true,
		"bob-smith-2":   true,
		"bob-smith-12":  true,
		"bob-smith-jr":  false,
		"bob-smithers":  false,
		"x-bob-smith":   false,
		"bob-smith-2-2": false,
	} {
		if got := re.MatchString(s); got != want {
			t.Errorf("%q: got %v, want %v", s, got, want)
		}
	}
}

func TestTimeCursorRoundTrip(t *testing.T) {
	c := TimeCursor{At: time.UnixMilli(1767225600123).UTC(), ID: bson.NewObjectID()}
	got, err := ParseTimeCursor(c.String())
	if err != nil || !got.At.Equal(c.At) || got.ID != c.ID {
		t.Fatalf("round trip: %v %v", got, err)
	}
	for _, bad := range []string{"", "123", "abc_0123456789abcdef01234567", "123_nothex"} {
		if _, err := ParseTimeCursor(bad); err == nil {
			t.Errorf("%q should be rejected", bad)
		}
	}
}
