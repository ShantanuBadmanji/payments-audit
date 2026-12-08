package services

import (
	"strings"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"pams/internal/apperr"
	"pams/internal/authz"
	"pams/internal/models"
)

func testTxn() *models.Transaction {
	line := func(name string, price, qty int64, status string) models.LineItem {
		return models.LineItem{LineID: bson.NewObjectID(), ItemID: bson.NewObjectID(), Name: name,
			Price: price, Quantity: qty, FulfillmentStatus: status}
	}
	return &models.Transaction{Currency: "USD", LineItems: []models.LineItem{
		line("Espresso", 300, 2, models.LinePending),
		line("Croissant", 350, 1, models.LineFulfilled),
		line("Muffin", 300, 1, models.LinePending),
	}}
}

func keep(t *models.Transaction, qty ...int64) []LineEdit {
	out := make([]LineEdit, len(qty))
	for i, q := range qty {
		out[i] = LineEdit{LineID: t.LineItems[i].LineID.Hex(), Quantity: q}
	}
	return out
}

var editor = &authz.Principal{UserID: bson.NewObjectID(), Name: "Manny"}

// An order was paid in full, so it can only grow.
func TestApplyLineEditsNeverShrink(t *testing.T) {
	cur := testTxn()
	now := time.Now()
	for name, edits := range map[string][]LineEdit{
		"reduce a quantity": keep(cur, 1, 1, 1),
		"remove a line":     keep(cur, 2, 1),
	} {
		_, _, err := applyLineEdits(cur, edits, nil, "USD", editor, now)
		e, ok := apperr.As(err)
		if !ok || e.Status != 409 || !strings.Contains(strings.Join(mapValues(e.Fields), " "), "short") {
			t.Errorf("%s: err = %#v, want 409 pointing at close-as-short", name, err)
		}
	}
}

func mapValues(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for _, v := range m {
		out = append(out, v)
	}
	return out
}

func TestApplyLineEditsAllowed(t *testing.T) {
	cur := testTxn()
	now := time.Now()
	tea := &models.Item{ID: bson.NewObjectID(), Name: "Tea", Price: 200, Group: "tea", Tags: []string{"hot"}}

	// Raise a pending quantity and add an item.
	edits := append(keep(cur, 3, 1, 1), LineEdit{ItemID: tea.ID.Hex(), Quantity: 2})
	lines, changes, err := applyLineEdits(cur, edits, map[models.ID]*models.Item{tea.ID: tea}, "USD", editor, now)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"Espresso ×2 → ×3", "added Tea ×2"}
	if strings.Join(changes, "|") != strings.Join(want, "|") {
		t.Errorf("changes = %q, want %q", changes, want)
	}
	if len(lines) != 4 || lines[0].Quantity != 3 || lines[0].UpdatedByName != "Manny" {
		t.Errorf("lines = %+v", lines)
	}
	if lines[1].UpdatedByName != "" {
		t.Errorf("untouched fulfilled line must keep its metadata: %+v", lines[1])
	}
	added := lines[3]
	if added.FulfillmentStatus != models.LinePending || added.Price != 200 || added.LineID.IsZero() {
		t.Errorf("new line = %+v", added)
	}
	if total, _ := totalOf(lines); total != 3*300+350+300+2*200 {
		t.Errorf("total = %d", total)
	}

	// Same lines, same quantities: nothing changed.
	if _, changes, err := applyLineEdits(cur, keep(cur, 2, 1, 1), nil, "USD", editor, now); err != nil || len(changes) != 0 {
		t.Errorf("no-op edit: changes=%v err=%v", changes, err)
	}
	// Reordering alone is still recorded.
	reordered := []LineEdit{keep(cur, 2, 1, 1)[2], keep(cur, 2, 1, 1)[0], keep(cur, 2, 1, 1)[1]}
	if _, changes, _ := applyLineEdits(cur, reordered, nil, "USD", editor, now); len(changes) != 1 || changes[0] != "reordered lines" {
		t.Errorf("reorder: %v", changes)
	}
}

func TestApplyLineEditsRejected(t *testing.T) {
	cur := testTxn()
	now := time.Now()
	tea := &models.Item{ID: bson.NewObjectID(), Name: "Tea", Price: 200}
	items := map[models.ID]*models.Item{tea.ID: tea}

	cases := []struct {
		name   string
		edits  []LineEdit
		orgCur string
		status int
		field  string
	}{
		{"change fulfilled qty", keep(cur, 2, 5, 1), "USD", 409, "lines[1].quantity"},
		{"remove fulfilled line", keep(cur, 2), "USD", 409, "lines"},
		{"unknown line", append(keep(cur, 2, 1, 1), LineEdit{LineID: bson.NewObjectID().Hex(), Quantity: 1}), "USD", 400, "lines[3].lineId"},
		{"duplicate line", append(keep(cur, 2, 1, 1), keep(cur, 2)...), "USD", 400, "lines[3].lineId"},
		{"unknown item", append(keep(cur, 2, 1, 1), LineEdit{ItemID: bson.NewObjectID().Hex(), Quantity: 1}), "USD", 400, "lines[3].itemId"},
		{"currency changed", append(keep(cur, 2, 1, 1), LineEdit{ItemID: tea.ID.Hex(), Quantity: 1}), "EUR", 409, "lines[3].itemId"},
	}
	for _, c := range cases {
		_, _, err := applyLineEdits(cur, c.edits, items, c.orgCur, editor, now)
		ae, ok := apperr.As(err)
		if !ok {
			t.Errorf("%s: want apperr, got %v", c.name, err)
			continue
		}
		if ae.Status != c.status || ae.Fields[c.field] == "" {
			t.Errorf("%s: got %d %v, want %d with field %s", c.name, ae.Status, ae.Fields, c.status, c.field)
		}
	}
}

func TestTotalOfLimit(t *testing.T) {
	big := models.LineItem{Price: MaxPrice, Quantity: MaxLineQuantity}
	if _, err := totalOf([]models.LineItem{big}); err != nil {
		t.Errorf("one max line should fit: %v", err)
	}
	if _, err := totalOf([]models.LineItem{big, big}); err == nil {
		t.Error("two max lines exceed MaxTotal and must be rejected")
	}
}

func TestApplyFulfillment(t *testing.T) {
	now := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	cashier := &authz.Principal{UserID: bson.NewObjectID(), Name: "Cass", Perms: authz.NewSet(authz.TransactionsFulfill, authz.TransactionsSettle)}
	other := &authz.Principal{UserID: bson.NewObjectID(), Name: "Otto", Perms: authz.NewSet(authz.TransactionsFulfill, authz.TransactionsSettle)}
	manager := &authz.Principal{UserID: bson.NewObjectID(), Name: "Manny", Perms: authz.NewSet(authz.TransactionsFulfill, authz.TransactionsSettle, authz.TransactionsEdit)}
	set := func(cur *models.Transaction, i int, status, from string) LineStatusInput {
		return LineStatusInput{LineID: cur.LineItems[i].LineID.Hex(), Status: status, From: from}
	}
	// fresh has line 1 (Croissant) fulfilled by the cashier, `ago` before now.
	fresh := func(ago time.Duration) *models.Transaction {
		cur := testTxn()
		cur.Version = 4
		cur.LineItems[1].UpdatedBy, cur.LineItems[1].UpdatedByName, cur.LineItems[1].UpdatedAt = cashier.UserID, "Cass", now.Add(-ago)
		return cur
	}

	t.Run("routine steps", func(t *testing.T) {
		cur := fresh(time.Hour)
		next, corrections, _, err := applyFulfillment(cur, []LineStatusInput{
			set(cur, 0, models.LineFulfilled, models.LinePending),
			set(cur, 2, models.LineFailed, ""),
		}, other, now)
		if err != nil {
			t.Fatal(err)
		}
		if len(corrections) != 0 {
			t.Errorf("routine steps are not corrections: %q", corrections)
		}
		got := []string{next.LineItems[0].FulfillmentStatus, next.LineItems[1].FulfillmentStatus, next.LineItems[2].FulfillmentStatus}
		if strings.Join(got, ",") != "FULFILLED,FULFILLED,FAILED" {
			t.Errorf("statuses = %v", got)
		}
		if l := next.LineItems[0]; l.UpdatedBy != other.UserID || l.UpdatedByName != "Otto" || !l.UpdatedAt.Equal(now) {
			t.Errorf("line metadata = %+v", l)
		}
		if next.LineItems[1].UpdatedByName != "Cass" {
			t.Error("untouched line must keep its metadata")
		}
		if next.Version != 5 || next.UpdatedByName != "Otto" || !next.UpdatedAt.Equal(now) {
			t.Errorf("transaction metadata = v%d %q %v", next.Version, next.UpdatedByName, next.UpdatedAt)
		}
		if cur.LineItems[0].FulfillmentStatus != models.LinePending || cur.Version != 4 {
			t.Error("the current transaction must not be modified")
		}
	})

	t.Run("failing a line closes it as short and credits it", func(t *testing.T) {
		cur := fresh(time.Hour)
		cur.Customer.ID = bson.NewObjectID()
		cur.LineItems[0].DeliveredQty = 1 // 1 of 2 espressos already handed over
		next, _, credits, err := applyFulfillment(cur, []LineStatusInput{set(cur, 0, models.LineFailed, "")}, other, now)
		if err != nil {
			t.Fatal(err)
		}
		// Nothing was delivered after failing, so the whole line is short.
		l := next.LineItems[0]
		if l.FulfillmentStatus != models.LineFailed || l.ShortQty != 2 || l.DeliveredQty != 0 {
			t.Errorf("line = %+v", l)
		}
		if len(credits) != 1 || credits[0].Amount != 600 || credits[0].Kind != models.CreditShortfall || credits[0].CustomerID != cur.Customer.ID {
			t.Errorf("credits = %+v", credits)
		}
		if next.Total != cur.Total {
			t.Error("the total must never change")
		}
	})

	t.Run("failing needs transactions:settle", func(t *testing.T) {
		cur := fresh(time.Hour)
		server := &authz.Principal{UserID: bson.NewObjectID(), Name: "Sam", Perms: authz.NewSet(authz.TransactionsFulfill)}
		_, _, _, err := applyFulfillment(cur, []LineStatusInput{set(cur, 0, models.LineFailed, "")}, server, now)
		e, ok := apperr.As(err)
		if !ok || e.Status != 403 || e.Fields["lines[0].status"] == "" {
			t.Fatalf("err = %#v, want 403 on lines[0].status", err)
		}
	})

	t.Run("a line closed as short is not reopened here", func(t *testing.T) {
		cur := fresh(time.Hour)
		cur.LineItems[0].FulfillmentStatus, cur.LineItems[0].ShortQty = models.LineFailed, 2
		_, _, _, err := applyFulfillment(cur, []LineStatusInput{set(cur, 0, models.LinePending, "")}, manager, now)
		if e, ok := apperr.As(err); !ok || e.Status != 409 {
			t.Fatalf("err = %#v, want 409", err)
		}
	})

	t.Run("fulfilling delivers the whole quantity", func(t *testing.T) {
		cur := fresh(time.Hour)
		cur.LineItems[0].DeliveredQty = 1
		next, _, _, err := applyFulfillment(cur, []LineStatusInput{set(cur, 0, models.LineFulfilled, "")}, other, now)
		if err != nil || next.LineItems[0].DeliveredQty != 2 || next.LineItems[0].Delivered() != 2 {
			t.Fatalf("next = %+v, err = %v", next, err)
		}
	})

	t.Run("no-op", func(t *testing.T) {
		cur := fresh(time.Hour)
		next, _, _, err := applyFulfillment(cur, []LineStatusInput{set(cur, 1, models.LineFulfilled, "")}, other, now)
		if err != nil || next != nil {
			t.Fatalf("next = %v, err = %v; want nil, nil", next, err)
		}
	})

	t.Run("own undo within the window", func(t *testing.T) {
		cur := fresh(UndoWindow)
		next, corrections, _, err := applyFulfillment(cur, []LineStatusInput{set(cur, 1, models.LinePending, models.LineFulfilled)}, cashier, now)
		if err != nil {
			t.Fatal(err)
		}
		if next.LineItems[1].FulfillmentStatus != models.LinePending || len(corrections) != 0 {
			t.Errorf("status = %s, corrections = %q", next.LineItems[1].FulfillmentStatus, corrections)
		}
	})

	t.Run("own change to another final status is audited", func(t *testing.T) {
		cur := fresh(time.Second)
		_, corrections, _, err := applyFulfillment(cur, []LineStatusInput{set(cur, 1, models.LineFailed, "")}, cashier, now)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Join(corrections, "|") != "Croissant FULFILLED → FAILED" {
			t.Errorf("corrections = %q", corrections)
		}
	})

	for name, tc := range map[string]struct {
		p   *authz.Principal
		ago time.Duration
	}{
		"own change after the window": {cashier, UndoWindow + time.Second},
		"someone else's change":       {other, time.Second},
	} {
		t.Run(name, func(t *testing.T) {
			cur := fresh(tc.ago)
			_, _, _, err := applyFulfillment(cur, []LineStatusInput{
				set(cur, 0, models.LineFulfilled, ""), // allowed on its own, but the request is all or nothing
				set(cur, 1, models.LineFailed, ""),
			}, tc.p, now)
			e, ok := apperr.As(err)
			if !ok || e.Status != 403 || e.Fields["lines[1].status"] == "" {
				t.Fatalf("err = %#v, want 403 on lines[1].status", err)
			}
		})
	}

	t.Run("manager correction is audited", func(t *testing.T) {
		cur := fresh(time.Hour)
		next, corrections, _, err := applyFulfillment(cur, []LineStatusInput{set(cur, 1, models.LineFailed, models.LineFulfilled)}, manager, now)
		if err != nil {
			t.Fatal(err)
		}
		if next.LineItems[1].FulfillmentStatus != models.LineFailed {
			t.Errorf("status = %s", next.LineItems[1].FulfillmentStatus)
		}
		if strings.Join(corrections, "|") != "Croissant FULFILLED → FAILED" {
			t.Errorf("corrections = %q", corrections)
		}
	})

	t.Run("stale from", func(t *testing.T) {
		cur := fresh(time.Hour)
		_, _, _, err := applyFulfillment(cur, []LineStatusInput{set(cur, 1, models.LineFailed, models.LinePending)}, manager, now)
		e, ok := apperr.As(err)
		if !ok || e.Status != 409 || !strings.Contains(e.Fields["lines[0].from"], "Croissant is now FULFILLED (by Cass)") {
			t.Fatalf("err = %#v", err)
		}
	})

	t.Run("bad line ids", func(t *testing.T) {
		cur := fresh(time.Hour)
		_, _, _, err := applyFulfillment(cur, []LineStatusInput{
			set(cur, 0, models.LineFulfilled, ""),
			set(cur, 0, models.LineFailed, ""),
			{LineID: bson.NewObjectID().Hex(), Status: models.LineFulfilled},
		}, manager, now)
		e, ok := apperr.As(err)
		if !ok || e.Status != 400 || e.Fields["lines[1].lineId"] != "appears more than once" ||
			e.Fields["lines[2].lineId"] != "is not a line of this transaction" {
			t.Fatalf("err = %#v", err)
		}
	})
}
