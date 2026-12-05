// Package utils holds small, dependency-free helpers: string normalization,
// money scales and timezone day bounds.
package utils

import (
	"strings"
	"unicode"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
)

// Kebab normalizes s to lowercase kebab-case: diacritics are stripped
// ("Café" -> "cafe"), every run of characters that is not a letter or digit
// becomes a single hyphen, and leading/trailing hyphens are removed.
// "  To-Go  Box! " -> "to-go-box".
func Kebab(s string) string {
	t := transform.Chain(norm.NFKD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)
	folded, _, err := transform.String(t, s)
	if err != nil {
		folded = s
	}
	var b strings.Builder
	b.Grow(len(folded))
	pendingHyphen := false
	for _, r := range strings.ToLower(folded) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			if pendingHyphen && b.Len() > 0 {
				b.WriteByte('-')
			}
			pendingHyphen = false
			b.WriteRune(r)
			continue
		}
		pendingHyphen = true
	}
	return b.String()
}

// NormalizeTags kebab-cases each tag, drops empties and removes duplicates
// while keeping first-seen order. It never returns nil.
func NormalizeTags(tags []string) []string {
	out := make([]string, 0, len(tags))
	seen := make(map[string]struct{}, len(tags))
	for _, t := range tags {
		k := Kebab(t)
		if k == "" {
			continue
		}
		if _, dup := seen[k]; dup {
			continue
		}
		seen[k] = struct{}{}
		out = append(out, k)
	}
	return out
}

// NormalizeEmail trims and lowercases an email address.
func NormalizeEmail(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

// CollapseSpaces trims s and collapses internal whitespace runs to one space.
// Used for display names.
func CollapseSpaces(s string) string { return strings.Join(strings.Fields(s), " ") }
