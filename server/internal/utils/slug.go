// Package utils holds small, dependency-free helpers: string normalization,
// money scales and timezone day bounds.
package utils

import (
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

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

// MaxSlugLen bounds slugs in bytes. Derived slugs are cut to MaxSlugBase so
// a "-N" suffix always fits.
const (
	MaxSlugLen  = 120
	MaxSlugBase = 110
)

// TruncateSlug cuts a kebab-case slug to at most max bytes without splitting
// a character, then drops any trailing hyphen.
func TruncateSlug(s string, max int) string {
	if len(s) <= max {
		return s
	}
	cut := max
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return strings.TrimRight(s[:cut], "-")
}

// NextSlug returns base if it is not in taken, otherwise the first free
// "base-N" for N >= 2.
func NextSlug(base string, taken []string) string {
	used := make(map[string]struct{}, len(taken))
	for _, t := range taken {
		used[t] = struct{}{}
	}
	if _, ok := used[base]; !ok {
		return base
	}
	for n := 2; ; n++ {
		cand := base + "-" + strconv.Itoa(n)
		if _, ok := used[cand]; !ok {
			return cand
		}
	}
}

// SearchTokens splits a free-text query into kebab-case words, e.g.
// "  Alice  SMI" -> ["alice", "smi"]. At most maxSearchTokens are kept.
func SearchTokens(q string) []string {
	k := Kebab(q)
	if k == "" {
		return nil
	}
	parts := strings.Split(k, "-")
	if len(parts) > maxSearchTokens {
		parts = parts[:maxSearchTokens]
	}
	return parts
}

const maxSearchTokens = 6
