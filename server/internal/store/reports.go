package store

import (
	"context"
	"fmt"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"pams/internal/models"
)

// SummaryQuery selects the non-deprecated transactions created in [From, To).
type SummaryQuery struct {
	From, To time.Time
	// ByTags groups lines by each of their tags (an untagged line gets the
	// key ""); otherwise by item group.
	ByTags bool
	// Timezone, when set, also returns per-day rows for calendar days in
	// that IANA zone.
	Timezone string
}

// SummaryRow holds sums for one currency, optionally narrowed to a group key
// or a day. Transactions counts distinct transactions; amounts are in minor
// units of Currency and are never summed across currencies.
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
)

func amountOf(qty any) bson.D {
	return bson.D{{Key: "$multiply", Value: bson.A{"$lineItems.price", qty}}}
}

// Summarize aggregates sales in one pass: totals per currency, rows per
// group key and, if q.Timezone is set, rows per day.
func (s *TransactionStore) Summarize(ctx context.Context, orgID models.ID, q SummaryQuery) (*SummaryResult, error) {
	if err := requireOrg("transactions.Summarize", orgID); err != nil {
		return nil, err
	}
	keys := any(bson.A{"$lineItems.group"})
	if q.ByTags {
		tags := bson.D{{Key: "$ifNull", Value: bson.A{"$lineItems.tags", bson.A{}}}}
		keys = bson.D{{Key: "$cond", Value: bson.A{
			bson.D{{Key: "$gt", Value: bson.A{bson.D{{Key: "$size", Value: tags}}, 0}}},
			tags,
			bson.A{""},
		}}}
	}
	// Two-stage grouping: first per transaction (so a transaction is counted
	// once however many of its lines match), then per currency/key/day.
	perTxn := func(id bson.D) bson.D {
		return bson.D{{Key: "$group", Value: bson.D{
			{Key: "_id", Value: append(id, bson.E{Key: "t", Value: "$txn"})},
			{Key: "quantity", Value: bson.D{{Key: "$sum", Value: "$qty"}}},
			{Key: "total", Value: bson.D{{Key: "$sum", Value: "$amount"}}},
			{Key: "fulfilled", Value: bson.D{{Key: "$sum", Value: "$fulfilled"}}},
			{Key: "pending", Value: bson.D{{Key: "$sum", Value: "$pending"}}},
			{Key: "failed", Value: bson.D{{Key: "$sum", Value: "$failed"}}},
		}}}
	}
	rollUp := func(id any, out ...bson.E) []bson.D {
		project := bson.D{{Key: "_id", Value: 0}}
		project = append(project, out...)
		for _, f := range []string{"transactions", "quantity", "total", "fulfilled", "pending", "failed"} {
			project = append(project, bson.E{Key: f, Value: 1})
		}
		return []bson.D{
			{{Key: "$group", Value: bson.D{
				{Key: "_id", Value: id},
				{Key: "transactions", Value: bson.D{{Key: "$sum", Value: 1}}},
				{Key: "quantity", Value: bson.D{{Key: "$sum", Value: "$quantity"}}},
				{Key: "total", Value: bson.D{{Key: "$sum", Value: "$total"}}},
				{Key: "fulfilled", Value: bson.D{{Key: "$sum", Value: "$fulfilled"}}},
				{Key: "pending", Value: bson.D{{Key: "$sum", Value: "$pending"}}},
				{Key: "failed", Value: bson.D{{Key: "$sum", Value: "$failed"}}},
			}}},
			{{Key: "$project", Value: project}},
		}
	}

	totals := append([]bson.D{perTxn(bson.D{{Key: "c", Value: "$currency"}})},
		rollUp("$_id.c", bson.E{Key: "currency", Value: "$_id"})...)
	groups := append([]bson.D{
		{{Key: "$unwind", Value: "$keys"}},
		perTxn(bson.D{{Key: "c", Value: "$currency"}, {Key: "k", Value: "$keys"}}),
	}, rollUp(bson.D{{Key: "c", Value: "$_id.c"}, {Key: "k", Value: "$_id.k"}},
		bson.E{Key: "currency", Value: "$_id.c"}, bson.E{Key: "key", Value: "$_id.k"})...)
	facets := bson.D{{Key: "totals", Value: totals}, {Key: "groups", Value: groups}}
	if q.Timezone != "" {
		day := bson.D{{Key: "$dateToString", Value: bson.D{
			{Key: "format", Value: "%Y-%m-%d"}, {Key: "date", Value: "$createdAt"}, {Key: "timezone", Value: q.Timezone},
		}}}
		days := append([]bson.D{perTxn(bson.D{{Key: "c", Value: "$currency"}, {Key: "d", Value: day}})},
			rollUp(bson.D{{Key: "c", Value: "$_id.c"}, {Key: "d", Value: "$_id.d"}},
				bson.E{Key: "currency", Value: "$_id.c"}, bson.E{Key: "date", Value: "$_id.d"})...)
		facets = append(facets, bson.E{Key: "days", Value: days})
	}

	cur, err := s.c.Aggregate(ctx, mongo.Pipeline{
		{{Key: "$match", Value: reportMatch(orgID, q.From, q.To)}},
		{{Key: "$unwind", Value: "$lineItems"}},
		{{Key: "$project", Value: bson.D{
			{Key: "_id", Value: 0},
			{Key: "txn", Value: "$_id"},
			{Key: "currency", Value: 1},
			{Key: "createdAt", Value: 1},
			{Key: "qty", Value: "$lineItems.quantity"},
			{Key: "amount", Value: bson.D{{Key: "$multiply", Value: bson.A{"$lineItems.price", "$lineItems.quantity"}}}},
			{Key: "fulfilled", Value: amountOf(delivered)},
			{Key: "pending", Value: amountOf(pendingQty)},
			{Key: "failed", Value: amountOf(shortQty)},
			{Key: "keys", Value: keys},
		}}},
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
