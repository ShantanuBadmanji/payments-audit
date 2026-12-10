package analytics

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"pams/internal/store"
)

func TestNewPeriod(t *testing.T) {
	ny, _ := time.LoadLocation("America/New_York")
	// The DST spring-forward day is 23 hours long.
	p, err := NewPeriod("2026-03-08", "2026-03-08", ny)
	if err != nil {
		t.Fatal(err)
	}
	if got := p.To.Sub(p.From); got != 23*time.Hour {
		t.Errorf("DST day length = %v", got)
	}
	if _, err := NewPeriod("2026-03-09", "2026-03-08", ny); err == nil {
		t.Error("end before start must fail")
	}
	if _, err := NewPeriod("2025-01-01", "2026-01-02", ny); err == nil {
		t.Error("367 days must fail")
	}
	if _, err := NewPeriod("2025-01-01", "2026-01-01", ny); err != nil {
		t.Errorf("366 days: %v", err)
	}
}

func TestLastDaysAndDates(t *testing.T) {
	kolkata, _ := time.LoadLocation("Asia/Kolkata")
	now := time.Date(2026, 3, 1, 20, 0, 0, 0, time.UTC) // already Mar 2 in Kolkata
	cur, prev := LastDays(7, kolkata, now)
	if cur.Start != "2026-02-24" || cur.End != "2026-03-02" || prev.Start != "2026-02-17" || prev.End != "2026-02-23" {
		t.Fatalf("cur %s..%s prev %s..%s", cur.Start, cur.End, prev.Start, prev.End)
	}
	if got := strings.Join(cur.Dates(), ","); got != "2026-02-24,2026-02-25,2026-02-26,2026-02-27,2026-02-28,2026-03-01,2026-03-02" {
		t.Errorf("dates = %s", got)
	}
}

func TestSoFarToday(t *testing.T) {
	kolkata, _ := time.LoadLocation("Asia/Kolkata")
	now := time.Date(2026, 3, 1, 20, 0, 0, 0, time.UTC) // Mar 2, 01:30 in Kolkata
	cur, prev := SoFarToday(kolkata, now)
	if cur.Start != "2026-03-02" || cur.End != "2026-03-02" || prev.Start != "2026-03-01" || prev.End != "2026-03-01" {
		t.Fatalf("cur %s..%s prev %s..%s", cur.Start, cur.End, prev.Start, prev.End)
	}
	if want := now.Add(-24 * time.Hour); !prev.To.Equal(want) || !prev.From.Equal(want.Add(-90*time.Minute)) {
		t.Errorf("prev = [%s, %s), want it to end at %s", prev.From, prev.To, want)
	}
}

func TestAssemble(t *testing.T) {
	p, _ := NewPeriod("2026-03-01", "2026-03-03", time.UTC)
	res := &store.SummaryResult{
		Totals: []store.SummaryRow{
			{Currency: "EUR", Transactions: 1, Total: 500},
			{Currency: "USD", Transactions: 3, Total: 1200},
			{Currency: "AUD", Transactions: 1, Total: 100},
		},
		Groups: []store.SummaryRow{
			{Currency: "USD", Key: "bakery", Total: 300},
			{Currency: "USD", Key: "coffee", Total: 900},
			{Currency: "USD", Key: "cold", Total: 300},
			{Currency: "EUR", Key: "coffee", Total: 500},
		},
		Days: []store.SummaryRow{
			{Currency: "USD", Date: "2026-03-01", Transactions: 2, Total: 700},
			{Currency: "USD", Date: "2026-03-03", Transactions: 1, Total: 500},
		},
	}
	out := Assemble(res, p, "USD", true)
	var codes []string
	for _, c := range out {
		codes = append(codes, c.Currency)
	}
	if strings.Join(codes, ",") != "USD,AUD,EUR" {
		t.Fatalf("currency order = %v (org currency first, then alphabetical)", codes)
	}
	usd := out[0]
	var keys []string
	for _, g := range usd.Groups {
		keys = append(keys, g.Key)
	}
	if strings.Join(keys, ",") != "coffee,bakery,cold" {
		t.Errorf("group order = %v (largest total first, ties by name)", keys)
	}
	if len(usd.Days) != 3 || usd.Days[1].Date != "2026-03-02" || usd.Days[1].Total != 0 || usd.Days[2].Total != 500 {
		t.Errorf("days = %+v", usd.Days)
	}
	if aud := out[1]; len(aud.Groups) != 0 || aud.Groups == nil || len(aud.Days) != 3 {
		t.Errorf("AUD = %+v (groups must be an empty list, days zero-filled)", aud)
	}
	if noDays := Assemble(res, p, "USD", false); noDays[0].Days != nil {
		t.Error("days requested off")
	}
}

func TestAssemblePayments(t *testing.T) {
	p, _ := NewPeriod("2026-03-01", "2026-03-01", time.UTC)
	res := &store.SummaryResult{
		Totals: []store.SummaryRow{
			{Currency: "INR", Transactions: 4, Total: 1000,
				Paid:   map[string]int64{"CASH": 300, "UPI": 650, "CREDIT": 50},
				Orders: map[string]int64{"CASH": 1, "UPI": 3, "CREDIT": 1}},
			{Currency: "USD", Transactions: 1, Total: 200, Paid: map[string]int64{"NONE": 200}, Orders: map[string]int64{"NONE": 1}},
		},
		Groups: []store.SummaryRow{
			{Currency: "INR", Key: "b2", Name: "Tea", Group: "drinks", Total: 400, Paid: map[string]int64{"UPI": 380, "CREDIT": 20}},
			{Currency: "INR", Key: "a1", Name: "Coffee", Group: "drinks", Total: 600, Paid: map[string]int64{"CASH": 300, "UPI": 270, "CREDIT": 30}},
		},
	}
	out := Assemble(res, p, "INR", false)
	row := func(r PaymentRow) string { return fmt.Sprintf("%s:%d:%d", r.Method, r.Transactions, r.Amount) }
	var got []string
	for _, r := range out[0].Payments {
		got = append(got, row(r))
	}
	// Every method is listed; credit only when used; unrecorded only when present.
	if strings.Join(got, ",") != "CASH:1:300,UPI:3:650,CREDIT:1:50" {
		t.Errorf("INR payments = %v", got)
	}
	got = nil
	for _, r := range out[1].Payments {
		got = append(got, row(r))
	}
	if strings.Join(got, ",") != "CASH:0:0,UPI:0:0,NONE:1:200" {
		t.Errorf("USD payments = %v", got)
	}
	// Rows carry every source, zeros included, and item names.
	coffee := out[0].Groups[0]
	if coffee.Name != "Coffee" || coffee.Group != "drinks" || len(coffee.PaidWith) != 4 || coffee.PaidWith["NONE"] != 0 || coffee.PaidWith["CREDIT"] != 30 {
		t.Errorf("coffee row = %+v", coffee)
	}
}
