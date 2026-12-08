package utils

import (
	"strconv"
	"strings"

	"golang.org/x/text/currency"
)

// ValidCurrency reports whether code is a recognised ISO 4217 currency code.
// The code must already be uppercase ("USD", not "usd").
func ValidCurrency(code string) bool {
	if len(code) != 3 || strings.ToUpper(code) != code {
		return false
	}
	_, err := currency.ParseISO(code)
	return err == nil
}

// MinorUnits returns how many decimal places code's minor unit has:
// USD -> 2, JPY -> 0, KWD -> 3. Amounts are stored as integers in that unit.
func MinorUnits(code string) (int, bool) {
	if !ValidCurrency(code) {
		return 0, false
	}
	u, _ := currency.ParseISO(code)
	scale, _ := currency.Standard.Rounding(u)
	return scale, true
}

// FormatMinor renders a minor-unit amount as "6.00 USD" / "550 JPY" for
// plain-text contexts such as audit summaries.
func FormatMinor(amount int64, code string) string {
	digits, ok := MinorUnits(code)
	if !ok {
		digits = 2
	}
	neg := amount < 0
	if neg {
		amount = -amount
	}
	s := strconv.FormatInt(amount, 10)
	if digits > 0 {
		if len(s) <= digits {
			s = strings.Repeat("0", digits-len(s)+1) + s
		}
		s = s[:len(s)-digits] + "." + s[len(s)-digits:]
	}
	if neg {
		s = "-" + s
	}
	return s + " " + code
}
