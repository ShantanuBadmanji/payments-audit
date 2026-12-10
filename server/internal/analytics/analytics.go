// Package analytics turns aggregated sales into reports and dashboard data.
// Amounts are in minor units of their currency and are never summed across
// currencies: every figure lives under one currency.
package analytics

import (
	"cmp"
	"fmt"
	"slices"
	"time"

	"pams/internal/models"
	"pams/internal/store"
	"pams/internal/utils"
)

// Breakdowns: by item group, by tag, or by item.
const (
	GroupByGroup = store.ByGroup
	GroupByTags  = store.ByTags
	GroupByItem  = store.ByItem
	// MaxDays caps report ranges.
	MaxDays = 366
)

// Period is a span of whole calendar days in an org's timezone.
type Period struct {
	Start, End string    // YYYY-MM-DD, both inclusive
	From, To   time.Time // UTC bounds, [From, To)
	Loc        *time.Location
}

// NewPeriod validates the dates (end not before start, at most MaxDays) and
// computes DST-safe UTC bounds.
func NewPeriod(start, end string, loc *time.Location) (Period, error) {
	from, to, err := utils.RangeBounds(start, end, loc)
	if err != nil {
		return Period{}, err
	}
	if n, _ := utils.DaysBetween(start, end); n > MaxDays {
		return Period{}, fmt.Errorf("a report can cover at most %d days", MaxDays)
	}
	return Period{Start: start, End: end, From: from, To: to, Loc: loc}, nil
}

// LastDays is the period of n days ending today (in loc), and the n days before it.
func LastDays(n int, loc *time.Location, now time.Time) (cur, prev Period) {
	today := now.In(loc)
	day := func(offset int) string {
		return time.Date(today.Year(), today.Month(), today.Day()+offset, 0, 0, 0, 0, time.UTC).Format(utils.DateLayout)
	}
	cur, _ = NewPeriod(day(-(n - 1)), day(0), loc)
	prev, _ = NewPeriod(day(-(2*n - 1)), day(-n), loc)
	return cur, prev
}

// SoFarToday is today (in loc) and yesterday cut off at the same time of day,
// so a day still in progress is compared like for like rather than against
// a whole day.
func SoFarToday(loc *time.Location, now time.Time) (cur, prev Period) {
	cur, prev = LastDays(1, loc, now)
	t := now.In(loc)
	if cut := time.Date(t.Year(), t.Month(), t.Day()-1, t.Hour(), t.Minute(), t.Second(), t.Nanosecond(), loc).UTC(); cut.Before(prev.To) {
		prev.To = cut
	}
	return cur, prev
}

// Dates lists every calendar day in the period.
func (p Period) Dates() []string {
	s, _ := time.Parse(utils.DateLayout, p.Start)
	e, _ := time.Parse(utils.DateLayout, p.End)
	var out []string
	for d := s; !d.After(e); d = d.AddDate(0, 0, 1) {
		out = append(out, d.Format(utils.DateLayout))
	}
	return out
}

// Amounts are sums over a set of line items. Transactions counts distinct
// transactions with at least one of those lines.
type Amounts struct {
	Transactions int64 `json:"transactions"`
	Quantity     int64 `json:"quantity"`
	Total        int64 `json:"total"`
	Fulfilled    int64 `json:"fulfilled"`
	Pending      int64 `json:"pending"`
	Failed       int64 `json:"failed"`
	// PaidWith splits Total by payment source (store.PaymentSources), every
	// source present. Credit used on an order is split across its lines in
	// proportion to their value.
	PaidWith map[string]int64 `json:"paidWith"`
}

func amountsOf(r store.SummaryRow) Amounts {
	a := Amounts{Transactions: r.Transactions, Quantity: r.Quantity, Total: r.Total,
		Fulfilled: r.Fulfilled, Pending: r.Pending, Failed: r.Failed, PaidWith: map[string]int64{}}
	for _, src := range store.PaymentSources() {
		a.PaidWith[src] = r.Paid[src]
	}
	return a
}

// GroupRow is one item group, tag or item. Key "" means untagged lines.
// Item rows are keyed by item id and carry the item's latest name and group.
type GroupRow struct {
	Key   string `json:"key"`
	Name  string `json:"name,omitempty"`
	Group string `json:"group,omitempty"`
	Amounts
}

// PaymentRow is how much was paid by one source (a payment method,
// "CREDIT" or "NONE" for sales without a recorded method) and in how many
// orders.
type PaymentRow struct {
	Method       string `json:"method"`
	Transactions int64  `json:"transactions"`
	Amount       int64  `json:"amount"`
}

// payments lists every payment method, then credit and unrecorded
// payments when there are any.
func payments(r store.SummaryRow) []PaymentRow {
	out := []PaymentRow{}
	for _, src := range store.PaymentSources() {
		row := PaymentRow{Method: src, Transactions: r.Orders[src], Amount: r.Paid[src]}
		if row.Amount != 0 || slices.Contains(models.PaymentMethods, src) {
			out = append(out, row)
		}
	}
	return out
}

type Day struct {
	Date         string `json:"date"`
	Transactions int64  `json:"transactions"`
	Total        int64  `json:"total"`
}

// CurrencySummary is everything sold in one currency.
type CurrencySummary struct {
	Currency string `json:"currency"`
	Amounts
	// Payments adds up to Total: what customers paid by each method, and
	// with credit.
	Payments []PaymentRow `json:"payments"`
	Groups   []GroupRow   `json:"groups"`
	Days     []Day        `json:"days,omitempty"`
}

// Assemble shapes aggregation results into per-currency summaries. The
// org's current currency comes first, then others alphabetically; groups
// are sorted by total, largest first. Days, if the result has them, cover
// every day of p, with zeros for days without sales.
func Assemble(res *store.SummaryResult, p Period, orgCurrency string, withDays bool) []CurrencySummary {
	out := make([]CurrencySummary, 0, len(res.Totals))
	index := map[string]int{}
	for _, t := range res.Totals {
		index[t.Currency] = len(out)
		out = append(out, CurrencySummary{Currency: t.Currency, Amounts: amountsOf(t), Payments: payments(t), Groups: []GroupRow{}})
	}
	for _, g := range res.Groups {
		if i, ok := index[g.Currency]; ok {
			out[i].Groups = append(out[i].Groups, GroupRow{Key: g.Key, Name: g.Name, Group: g.Group, Amounts: amountsOf(g)})
		}
	}
	if withDays {
		dates := p.Dates()
		byDay := map[[2]string]store.SummaryRow{}
		for _, d := range res.Days {
			byDay[[2]string{d.Currency, d.Date}] = d
		}
		for i := range out {
			out[i].Days = make([]Day, len(dates))
			for j, date := range dates {
				r := byDay[[2]string{out[i].Currency, date}]
				out[i].Days[j] = Day{Date: date, Transactions: r.Transactions, Total: r.Total}
			}
		}
	}
	for i := range out {
		slices.SortFunc(out[i].Groups, func(a, b GroupRow) int {
			return cmp.Or(cmp.Compare(b.Total, a.Total), cmp.Compare(a.Name, b.Name), cmp.Compare(a.Key, b.Key))
		})
	}
	SortCurrencies(out, orgCurrency, func(c CurrencySummary) string { return c.Currency })
	return out
}

// SortCurrencies puts orgCurrency first and the rest in alphabetical order.
func SortCurrencies[T any](s []T, orgCurrency string, code func(T) string) {
	slices.SortFunc(s, func(a, b T) int {
		ca, cb := code(a), code(b)
		return cmp.Or(cmp.Compare(boolRank(ca != orgCurrency), boolRank(cb != orgCurrency)), cmp.Compare(ca, cb))
	})
}

func boolRank(b bool) int {
	if b {
		return 1
	}
	return 0
}
