package models

import (
	"fmt"
	"testing"
)

func TestSplitCredit(t *testing.T) {
	txn := func(credit int64, values ...int64) *Transaction {
		t := &Transaction{CreditApplied: credit}
		for _, v := range values {
			t.LineItems = append(t.LineItems, LineItem{Price: v, Quantity: 1})
		}
		return t
	}
	shares := func(t *Transaction) string {
		s := ""
		for _, l := range t.LineItems {
			s += fmt.Sprintf("%d,", l.CreditShare)
		}
		return s
	}
	for _, tc := range []struct {
		name   string
		txn    *Transaction
		want   string
		change bool
	}{
		{"proportional", txn(20, 60, 40), "12,8,", true},
		// 3 lines worth 1 each with 2 of credit: nobody gets more than their line.
		{"small lines", txn(2, 1, 1, 1), "1,1,0,", true},
		// 100 / 3: the leftover unit goes to the largest fraction, earlier lines on ties.
		{"remainder", txn(100, 100, 100, 100), "34,33,33,", true},
		{"remainder by fraction", txn(5, 1, 2, 4), "1,1,3,", true},
		{"all credit", txn(70, 50, 20), "50,20,", true},
		{"no credit", txn(0, 50, 20), "0,0,", false},
		{"free items", txn(0, 0, 0), "0,0,", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			changed := tc.txn.SplitCredit()
			if got := shares(tc.txn); got != tc.want || changed != tc.change {
				t.Errorf("shares = %s changed %v, want %s %v", got, changed, tc.want, tc.change)
			}
			var sum int64
			for _, l := range tc.txn.LineItems {
				sum += l.CreditShare
				if l.CreditShare > l.Price*l.Quantity {
					t.Errorf("share %d exceeds line value %d", l.CreditShare, l.Price)
				}
			}
			if sum != tc.txn.CreditApplied {
				t.Errorf("shares sum to %d, want %d", sum, tc.txn.CreditApplied)
			}
			if tc.txn.SplitCredit() {
				t.Error("a second split must change nothing")
			}
		})
	}
	// Large values don't overflow.
	big := txn(9_000_000_000_000, 9_000_000_000_000, 1_000_000_000_000)
	big.SplitCredit()
	if shares(big) != "8100000000000,900000000000," {
		t.Errorf("large = %s", shares(big))
	}
}
