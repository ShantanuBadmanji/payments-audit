package utils

import (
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
