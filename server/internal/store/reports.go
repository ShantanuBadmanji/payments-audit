package store

import (
	"context"
	"fmt"
	"slices"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"pams/internal/models"
)

// Breakdowns of a summary: by item group, by tag, or by item.
const (
	ByGroup = "group"
	ByTags  = "tags"
	ByItem  = "item"
)

// Payment sources in report figures: the payment methods
// (models.PaymentMethods), customer credit, and the paid part of sales
// recorded before payment methods were.
const (
	PaidWithCredit = "CREDIT"
	PaidUnrecorded = "NONE"
)

// PaymentSources lists every payment source, in display order.
func PaymentSources() []string {
	return append(slices.Clone(models.PaymentMethods), PaidWithCredit, PaidUnrecorded)
}

// SummaryQuery selects the non-deprecated transactions created in [From, To).
type SummaryQuery struct {
	From, To time.Time
	// By is the breakdown: ByGroup (default), ByTags (a line counts under
	// each of its tags; an untagged line gets the key "") or ByItem (the
	// key is the item id).
	By string
	// Timezone, when set, also returns per-day rows for calendar days in
	// that IANA zone.
	Timezone string
}

// SummaryRow holds sums for one currency, optionally narrowed to a
// breakdown key or a day. Transactions counts distinct transactions;
// amounts are in minor units of Currency and are never summed across
// currencies.
type SummaryRow struct {
	Currency     string `bson:"currency"`
	Key          string `bson:"key,omitempty"`
	Date         string `bson:"date,omitempty"`
	Transactions int64  `bson:"transactions"`
	Quantity     int64  `bson:"quantity"`
	Total        int64  `bson:"total"`
	Fulfilled    int64  `bson:"fulfilled"`
	Pending      int64  `bson:"pending"`
	Failed       int64  `bson:"failed"`
	// Paid splits Total by payment source (PaymentSources). Credit is
	// counted per line (LineItem.CreditShare), the rest under the
	// transaction's payment method, so the sources add up to Total.
	Paid map[string]int64 `bson:"paid"`
	// Orders counts transactions with a part paid by each source (totals
	// only; a transaction paid partly with credit counts under two).
	Orders map[string]int64 `bson:"orders,omitempty"`
	// Name and Group of an item row: its latest name and group in the period.
	Name  string `bson:"name,omitempty"`
	Group string `bson:"group,omitempty"`
}

type SummaryResult struct {
	Totals []SummaryRow `bson:"totals"` // one per currency
	Groups []SummaryRow `bson:"groups"` // one per currency and key
	Days   []SummaryRow `bson:"days"`   // one per currency and day with sales
}

func reportMatch(orgID models.ID, from, to time.Time) bson.D {
	return bson.D{
		{Key: "orgId", Value: orgID},
		{Key: "deprecated", Value: false},
		{Key: "createdAt", Value: bson.D{{Key: "$gte", Value: from}, {Key: "$lt", Value: to}}},
	}
}

// Quantities of a line by outcome, as aggregation expressions. A line may
// be partly delivered: FULFILLED lines delivered everything except what was
// closed as short, FAILED lines delivered nothing, and PENDING lines have
// delivered what deliveredQty says (older lines have neither field).
var (
	lineQty    = "$lineItems.quantity"
	lineShort  = bson.D{{Key: "$ifNull", Value: bson.A{"$lineItems.shortQty", 0}}}
	lineDeliv  = bson.D{{Key: "$ifNull", Value: bson.A{"$lineItems.deliveredQty", 0}}}
	isStatus   = func(st string) bson.D { return bson.D{{Key: "$eq", Value: bson.A{"$lineItems.fulfillmentStatus", st}}} }
	cond       = func(c, then, els any) bson.D { return bson.D{{Key: "$cond", Value: bson.A{c, then, els}}} }
	delivered  = cond(isStatus(models.LineFulfilled), bson.D{{Key: "$subtract", Value: bson.A{lineQty, lineShort}}}, cond(isStatus(models.LineFailed), 0, lineDeliv))
	shortQty   = cond(isStatus(models.LineFulfilled), lineShort, cond(isStatus(models.LineFailed), lineQty, 0))
	pendingQty = cond(isStatus(models.LinePending), bson.D{{Key: "$subtract", Value: bson.A{lineQty, lineDeliv}}}, 0)
	// What a line paid: its credit share, and the rest under the
	// transaction's method ("" for sales recorded before methods were).
	lineAmount = bson.D{{Key: "$multiply", Value: bson.A{"$lineItems.price", lineQty}}}
	lineCredit = bson.D{{Key: "$ifNull", Value: bson.A{"$lineItems.creditShare", 0}}}
	linePaid   = bson.D{{Key: "$subtract", Value: bson.A{lineAmount, lineCredit}}}
	txnMethod  = bson.D{{Key: "$ifNull", Value: bson.A{"$paymentMethod", ""}}}
)

func amountOf(qty any) bson.D {
	return bson.D{{Key: "$multiply", Value: bson.A{"$lineItems.price", qty}}}
}

// paidBy is the part of a line paid by source, as an expression.
func paidBy(source string) any {
	method := source
	switch source {
	case PaidWithCredit:
		return lineCredit
	case PaidUnrecorded:
		method = ""
	}
	return cond(bson.D{{Key: "$eq", Value: bson.A{txnMethod, method}}}, linePaid, 0)
}

// Summarize aggregates sales in one pass: totals per currency, rows per
// breakdown key and, if q.Timezone is set, rows per day.
func (s *TransactionStore) Summarize(ctx context.Context, orgID models.ID, q SummaryQuery) (*SummaryResult, error) {
	if err := requireOrg("transactions.Summarize", orgID); err != nil {
		return nil, err
	}
	var keys any
	switch q.By {
	case "", ByGroup:
		keys = bson.A{"$lineItems.group"}
	case ByTags:
		tags := bson.D{{Key: "$ifNull", Value: bson.A{"$lineItems.tags", bson.A{}}}}
		keys = cond(bson.D{{Key: "$gt", Value: bson.A{bson.D{{Key: "$size", Value: tags}}, 0}}}, tags, bson.A{""})
	case ByItem:
		keys = bson.A{bson.D{{Key: "$toString", Value: "$lineItems.itemId"}}}
	default:
		return nil, fmt.Errorf("summarize: unknown breakdown %q", q.By)
	}
	byItem := q.By == ByItem
	sources := PaymentSources()
	sums := []string{"quantity", "total", "fulfilled", "pending", "failed"}
	for _, src := range sources {
		sums = append(sums, "paid_"+src)
	}
	sum := func(f string) bson.E { return bson.E{Key: f, Value: bson.D{{Key: "$sum", Value: "$" + f}}} }

	// Two-stage grouping: first per transaction (so a transaction is counted
	// once however many of its lines match), then per currency/key/day.
	perTxn := func(id bson.D, item bool) bson.D {
		g := bson.D{{Key: "_id", Value: append(id, bson.E{Key: "t", Value: "$txn"})}}
		for _, f := range sums {
			g = append(g, sum(f))
		}
		if item {
			g = append(g,
				bson.E{Key: "at", Value: bson.D{{Key: "$max", Value: "$createdAt"}}},
				bson.E{Key: "name", Value: bson.D{{Key: "$last", Value: "$name"}}},
				bson.E{Key: "group", Value: bson.D{{Key: "$last", Value: "$group"}}},
			)
		}
		return bson.D{{Key: "$group", Value: g}}
	}
	rollUp := func(id any, item, orders bool, out ...bson.E) []bson.D {
		g := bson.D{{Key: "_id", Value: id}, {Key: "transactions", Value: bson.D{{Key: "$sum", Value: 1}}}}
		for _, f := range sums {
			g = append(g, sum(f))
		}
		project := append(bson.D{{Key: "_id", Value: 0}}, out...)
		for _, f := range []string{"transactions", "quantity", "total", "fulfilled", "pending", "failed"} {
			project = append(project, bson.E{Key: f, Value: 1})
		}
		paid, count := bson.D{}, bson.D{}
		for _, src := range sources {
			paid = append(paid, bson.E{Key: src, Value: "$paid_" + src})
			if orders {
				g = append(g, bson.E{Key: "orders_" + src, Value: bson.D{{Key: "$sum",
					Value: cond(bson.D{{Key: "$gt", Value: bson.A{"$paid_" + src, 0}}}, 1, 0)}}})
				count = append(count, bson.E{Key: src, Value: "$orders_" + src})
			}
		}
		project = append(project, bson.E{Key: "paid", Value: paid})
		if orders {
			project = append(project, bson.E{Key: "orders", Value: count})
		}
		if item {
			latest := func(f string) bson.D {
				return bson.D{{Key: "$top", Value: bson.D{{Key: "sortBy", Value: bson.D{{Key: "at", Value: -1}}}, {Key: "output", Value: "$" + f}}}}
			}
			g = append(g, bson.E{Key: "name", Value: latest("name")}, bson.E{Key: "group", Value: latest("group")})
			project = append(project, bson.E{Key: "name", Value: 1}, bson.E{Key: "group", Value: 1})
		}
		return []bson.D{{{Key: "$group", Value: g}}, {{Key: "$project", Value: project}}}
	}

	totals := append([]bson.D{perTxn(bson.D{{Key: "c", Value: "$currency"}}, false)},
		rollUp("$_id.c", false, true, bson.E{Key: "currency", Value: "$_id"})...)
	groups := append([]bson.D{
		{{Key: "$unwind", Value: "$keys"}},
		perTxn(bson.D{{Key: "c", Value: "$currency"}, {Key: "k", Value: "$keys"}}, byItem),
	}, rollUp(bson.D{{Key: "c", Value: "$_id.c"}, {Key: "k", Value: "$_id.k"}}, byItem, false,
		bson.E{Key: "currency", Value: "$_id.c"}, bson.E{Key: "key", Value: "$_id.k"})...)
	facets := bson.D{{Key: "totals", Value: totals}, {Key: "groups", Value: groups}}
	if q.Timezone != "" {
		day := bson.D{{Key: "$dateToString", Value: bson.D{
			{Key: "format", Value: "%Y-%m-%d"}, {Key: "date", Value: "$createdAt"}, {Key: "timezone", Value: q.Timezone},
		}}}
		days := append([]bson.D{perTxn(bson.D{{Key: "c", Value: "$currency"}, {Key: "d", Value: day}}, false)},
			rollUp(bson.D{{Key: "c", Value: "$_id.c"}, {Key: "d", Value: "$_id.d"}}, false, false,
				bson.E{Key: "currency", Value: "$_id.c"}, bson.E{Key: "date", Value: "$_id.d"})...)
		facets = append(facets, bson.E{Key: "days", Value: days})
	}

	line := bson.D{
		{Key: "_id", Value: 0},
		{Key: "txn", Value: "$_id"},
		{Key: "currency", Value: 1},
		{Key: "createdAt", Value: 1},
		{Key: "quantity", Value: lineQty},
		{Key: "total", Value: lineAmount},
		{Key: "fulfilled", Value: amountOf(delivered)},
		{Key: "pending", Value: amountOf(pendingQty)},
		{Key: "failed", Value: amountOf(shortQty)},
		{Key: "keys", Value: keys},
	}
	for _, src := range sources {
		line = append(line, bson.E{Key: "paid_" + src, Value: paidBy(src)})
	}
	if byItem {
		line = append(line, bson.E{Key: "name", Value: "$lineItems.name"}, bson.E{Key: "group", Value: "$lineItems.group"})
	}
	cur, err := s.c.Aggregate(ctx, mongo.Pipeline{
		{{Key: "$match", Value: reportMatch(orgID, q.From, q.To)}},
		{{Key: "$unwind", Value: "$lineItems"}},
		{{Key: "$project", Value: line}},
		{{Key: "$facet", Value: facets}},
	}, options.Aggregate().SetAllowDiskUse(true))
	if err != nil {
		return nil, fmt.Errorf("summarize: %w", err)
	}
	var out []SummaryResult
	if err := cur.All(ctx, &out); err != nil {
		return nil, fmt.Errorf("summarize: %w", err)
	}
	if len(out) == 0 {
		return &SummaryResult{}, nil
	}
	return &out[0], nil
}

// ReportLine is one line item of a transaction, flattened for exports.
type ReportLine struct {
	TxnID         models.ID `bson:"txn"`
	CreatedAt     time.Time `bson:"createdAt"`
	CreatedByName string    `bson:"createdByName"`
	Customer      string    `bson:"customer"`
	Currency      string    `bson:"currency"`
	Name          string    `bson:"name"`
	Group         string    `bson:"group"`
	Tags          []string  `bson:"tags"`
	Price         int64     `bson:"price"`
	Quantity      int64     `bson:"quantity"`
	Status        string    `bson:"status"`
	UpdatedAt     time.Time `bson:"updatedAt"`
	UpdatedByName string    `bson:"updatedByName"`
	PaymentMethod string    `bson:"paymentMethod"` // the transaction's; "" if not recorded
	CreditShare   int64     `bson:"creditShare"`   // the part paid with customer credit
}

// EachReportLine streams the line items of non-deprecated transactions
// created in [from, to), oldest transaction first, to fn.
func (s *TransactionStore) EachReportLine(ctx context.Context, orgID models.ID, from, to time.Time, fn func(*ReportLine) error) error {
	if err := requireOrg("transactions.EachReportLine", orgID); err != nil {
		return err
	}
	cur, err := s.c.Aggregate(ctx, mongo.Pipeline{
		{{Key: "$match", Value: reportMatch(orgID, from, to)}},
		{{Key: "$sort", Value: bson.D{{Key: "createdAt", Value: 1}, {Key: "_id", Value: 1}}}},
		{{Key: "$unwind", Value: "$lineItems"}},
		{{Key: "$project", Value: bson.D{
			{Key: "_id", Value: 0},
			{Key: "txn", Value: "$_id"},
			{Key: "createdAt", Value: 1},
			{Key: "createdByName", Value: 1},
			{Key: "customer", Value: "$customer.displayName"},
			{Key: "currency", Value: 1},
			{Key: "name", Value: "$lineItems.name"},
			{Key: "group", Value: "$lineItems.group"},
			{Key: "tags", Value: "$lineItems.tags"},
			{Key: "price", Value: "$lineItems.price"},
			{Key: "quantity", Value: "$lineItems.quantity"},
			{Key: "status", Value: "$lineItems.fulfillmentStatus"},
			{Key: "updatedAt", Value: "$lineItems.updatedAt"},
			{Key: "updatedByName", Value: "$lineItems.updatedByName"},
			{Key: "paymentMethod", Value: txnMethod},
			{Key: "creditShare", Value: lineCredit},
		}}},
	}, options.Aggregate().SetAllowDiskUse(true))
	if err != nil {
		return fmt.Errorf("report lines: %w", err)
	}
	defer cur.Close(ctx)
	for cur.Next(ctx) {
		var l ReportLine
		if err := cur.Decode(&l); err != nil {
			return fmt.Errorf("report lines: %w", err)
		}
		if err := fn(&l); err != nil {
			return err
		}
	}
	return cur.Err()
}

// ReportTxn is one transaction's payment, for exports.
type ReportTxn struct {
	ID            models.ID `bson:"_id"`
	CreatedAt     time.Time `bson:"createdAt"`
	CreatedByName string    `bson:"createdByName"`
	Customer      string    `bson:"customer"`
	Currency      string    `bson:"currency"`
	Total         int64     `bson:"total"`
	CreditApplied int64     `bson:"creditApplied"`
	PaymentMethod string    `bson:"paymentMethod"`
}

// EachReportTxn streams the non-deprecated transactions created in
// [from, to), oldest first, to fn.
func (s *TransactionStore) EachReportTxn(ctx context.Context, orgID models.ID, from, to time.Time, fn func(*ReportTxn) error) error {
	if err := requireOrg("transactions.EachReportTxn", orgID); err != nil {
		return err
	}
	cur, err := s.c.Aggregate(ctx, mongo.Pipeline{
		{{Key: "$match", Value: reportMatch(orgID, from, to)}},
		{{Key: "$sort", Value: bson.D{{Key: "createdAt", Value: 1}, {Key: "_id", Value: 1}}}},
		{{Key: "$project", Value: bson.D{
			{Key: "createdAt", Value: 1},
			{Key: "createdByName", Value: 1},
			{Key: "customer", Value: "$customer.displayName"},
			{Key: "currency", Value: 1},
			{Key: "total", Value: 1},
			{Key: "creditApplied", Value: bson.D{{Key: "$ifNull", Value: bson.A{"$creditApplied", 0}}}},
			{Key: "paymentMethod", Value: txnMethod},
		}}},
	})
	if err != nil {
		return fmt.Errorf("report transactions: %w", err)
	}
	defer cur.Close(ctx)
	for cur.Next(ctx) {
		var t ReportTxn
		if err := cur.Decode(&t); err != nil {
			return fmt.Errorf("report transactions: %w", err)
		}
		if err := fn(&t); err != nil {
			return err
		}
	}
	return cur.Err()
}
