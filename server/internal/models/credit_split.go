package models

import (
	"math/big"
	"slices"
)

// SplitCredit spreads CreditApplied across the lines in proportion to their
// value, setting each line's CreditShare. It uses the largest remainder
// method: every line gets the whole part of its exact share, and the units
// left over go to the lines with the largest fractions (earlier lines first
// on ties). The shares sum exactly to CreditApplied, and none is more than
// its line's value because credit never exceeds the total. It reports
// whether any share changed.
func (t *Transaction) SplitCredit() bool {
	var total int64
	for _, l := range t.LineItems {
		total += l.Price * l.Quantity
	}
	shares := make([]int64, len(t.LineItems))
	if credit := t.CreditApplied; credit > 0 && total > 0 {
		type part struct {
			index int
			rem   *big.Int
		}
		parts := make([]part, len(t.LineItems))
		tot, c := big.NewInt(total), big.NewInt(credit)
		left := credit
		for i, l := range t.LineItems {
			// value × credit can exceed int64, so divide in big integers.
			q, r := new(big.Int).QuoRem(new(big.Int).Mul(big.NewInt(l.Price*l.Quantity), c), tot, new(big.Int))
			shares[i] = q.Int64()
			left -= shares[i]
			parts[i] = part{index: i, rem: r}
		}
		slices.SortStableFunc(parts, func(a, b part) int { return b.rem.Cmp(a.rem) })
		for _, p := range parts[:left] {
			shares[p.index]++
		}
	}
	changed := false
	for i := range t.LineItems {
		if t.LineItems[i].CreditShare != shares[i] {
			t.LineItems[i].CreditShare = shares[i]
			changed = true
		}
	}
	return changed
}
