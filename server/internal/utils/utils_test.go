package utils

import (
	"slices"
	"testing"
	"time"
)

func TestKebab(t *testing.T) {
	cases := map[string]string{
		"Alice Smith":         "alice-smith",
		"  To-Go  Box! ":      "to-go-box",
		"Café Crème":          "cafe-creme",
		"COLD_drinks":         "cold-drinks",
		"--already-kebab--":   "already-kebab",
		"Item #1 (large)":     "item-1-large",
		"":                    "",
		"!!!":                 "",
		"Ünïcödé Nàmé":        "unicode-name",
		"multi   space\ttabs": "multi-space-tabs",
	}
	for in, want := range cases {
		if got := Kebab(in); got != want {
			t.Errorf("Kebab(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestNormalizeTags(t *testing.T) {
	got := NormalizeTags([]string{"Hot", "hot", " Cold Drinks ", "", "!!", "cold-drinks", "Breakfast"})
	want := []string{"hot", "cold-drinks", "breakfast"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	if NormalizeTags(nil) == nil {
		t.Fatal("NormalizeTags(nil) must return an empty, non-nil slice")
	}
}

func TestCurrency(t *testing.T) {
	for code, want := range map[string]int{"USD": 2, "INR": 2, "JPY": 0, "KWD": 3, "EUR": 2} {
		got, ok := MinorUnits(code)
		if !ok || got != want {
			t.Errorf("MinorUnits(%s) = %d,%v want %d", code, got, ok, want)
		}
	}
	for _, bad := range []string{"usd", "US", "XYZ1", "", "ZZZ"} {
		if ValidCurrency(bad) {
			t.Errorf("ValidCurrency(%q) = true, want false", bad)
		}
	}
}

func TestDayBoundsDST(t *testing.T) {
	ny, err := LoadTimezone("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		date  string
		hours float64
		start string
	}{
		{"2026-03-08", 23, "2026-03-08T05:00:00Z"}, // spring forward
		{"2026-11-01", 25, "2026-11-01T04:00:00Z"}, // fall back
		{"2026-06-15", 24, "2026-06-15T04:00:00Z"},
	}
	for _, c := range cases {
		s, e, err := DayBounds(c.date, ny)
		if err != nil {
			t.Fatal(err)
		}
		if got := e.Sub(s).Hours(); got != c.hours {
			t.Errorf("%s: length %vh, want %vh", c.date, got, c.hours)
		}
		if s.Format(time.RFC3339) != c.start {
			t.Errorf("%s: start %s, want %s", c.date, s.Format(time.RFC3339), c.start)
		}
		if s.Location() != time.UTC {
			t.Errorf("bounds must be UTC")
		}
	}
}

func TestDayBoundsKolkata(t *testing.T) {
	loc, _ := LoadTimezone("Asia/Kolkata")
	s, e, err := DayBounds("2026-02-10", loc)
	if err != nil {
		t.Fatal(err)
	}
	if s.Format(time.RFC3339) != "2026-02-09T18:30:00Z" || e.Format(time.RFC3339) != "2026-02-10T18:30:00Z" {
		t.Fatalf("got [%s, %s)", s, e)
	}
}

func TestRangeBounds(t *testing.T) {
	loc, _ := LoadTimezone("UTC")
	s, e, err := RangeBounds("2026-01-01", "2026-01-31", loc)
	if err != nil {
		t.Fatal(err)
	}
	if e.Sub(s) != 31*24*time.Hour {
		t.Fatalf("range length %v", e.Sub(s))
	}
	if _, _, err := RangeBounds("2026-02-01", "2026-01-01", loc); err == nil {
		t.Fatal("expected error for end before start")
	}
	if _, _, err := RangeBounds("2026-13-01", "2026-01-01", loc); err == nil {
		t.Fatal("expected error for invalid date")
	}
	if n, _ := DaysBetween("2026-01-01", "2026-12-31"); n != 365 {
		t.Fatalf("DaysBetween = %d", n)
	}
}

func TestLoadTimezoneRejectsLocal(t *testing.T) {
	for _, bad := range []string{"", "Local", "Mars/Olympus"} {
		if ValidTimezone(bad) {
			t.Errorf("ValidTimezone(%q) = true", bad)
		}
	}
}

func TestTruncateSlug(t *testing.T) {
	cases := []struct {
		in   string
		max  int
		want string
	}{
		{"short", 10, "short"},
		{"alice-smith", 6, "alice"},   // cut lands after "alice-": hyphen dropped
		{"alice-smith", 7, "alice-s"}, // cut mid-word is fine
		{"café-bar", 4, "caf"},        // never splits the two-byte é
		{"ab", 0, ""},
	}
	for _, c := range cases {
		if got := TruncateSlug(c.in, c.max); got != c.want {
			t.Errorf("TruncateSlug(%q, %d) = %q, want %q", c.in, c.max, got, c.want)
		}
	}
}

func TestNextSlug(t *testing.T) {
	cases := []struct {
		base  string
		taken []string
		want  string
	}{
		{"bob", nil, "bob"},
		{"bob", []string{"bob-2"}, "bob"},
		{"bob", []string{"bob"}, "bob-2"},
		{"bob", []string{"bob", "bob-2", "bob-4"}, "bob-3"},
	}
	for _, c := range cases {
		if got := NextSlug(c.base, c.taken); got != c.want {
			t.Errorf("NextSlug(%q, %v) = %q, want %q", c.base, c.taken, got, c.want)
		}
	}
}

func TestSearchTokens(t *testing.T) {
	if got := SearchTokens("  Alice  SMI!"); !slices.Equal(got, []string{"alice", "smi"}) {
		t.Errorf("got %v", got)
	}
	if got := SearchTokens(" !! "); got != nil {
		t.Errorf("punctuation-only query should give no tokens, got %v", got)
	}
	if got := SearchTokens("a b c d e f g h"); len(got) != maxSearchTokens {
		t.Errorf("tokens not capped: %v", got)
	}
}

func TestFormatMinor(t *testing.T) {
	cases := map[string]struct {
		amount int64
		code   string
	}{
		"6.00 USD":   {600, "USD"},
		"0.05 USD":   {5, "USD"},
		"550 JPY":    {550, "JPY"},
		"1.250 KWD":  {1250, "KWD"},
		"-12.34 EUR": {-1234, "EUR"},
	}
	for want, c := range cases {
		if got := FormatMinor(c.amount, c.code); got != want {
			t.Errorf("FormatMinor(%d, %s) = %q, want %q", c.amount, c.code, got, want)
		}
	}
}
