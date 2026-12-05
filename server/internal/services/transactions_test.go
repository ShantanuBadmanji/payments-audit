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

func TestApplyLineEditsAllowed(t *testing.T) {
	cur := testTxn()
	now := time.Now()
	tea := &models.Item{ID: bson.NewObjectID(), Name: "Tea", Price: 200, Group: "tea", Tags: []string{"hot"}}

	// Change a pending quantity, drop a pending line, add an item.
	edits := append(keep(cur, 3, 1), LineEdit{ItemID: tea.ID.Hex(), Quantity: 2})
	lines, changes, err := applyLineEdits(cur, edits, map[models.ID]*models.Item{tea.ID: tea}, "USD", editor, now)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"Espresso ×2 → ×3", "added Tea ×2", "removed Muffin ×1"}
	if strings.Join(changes, "|") != strings.Join(want, "|") {
		t.Errorf("changes = %q, want %q", changes, want)
	}
	if len(lines) != 3 || lines[0].Quantity != 3 || lines[0].UpdatedByName != "Manny" {
		t.Errorf("lines = %+v", lines)
	}
	if lines[1].UpdatedByName != "" {
		t.Errorf("untouched fulfilled line must keep its metadata: %+v", lines[1])
	}
	added := lines[2]
	if added.FulfillmentStatus != models.LinePending || added.Price != 200 || added.LineID.IsZero() {
		t.Errorf("new line = %+v", added)
	}
	if total, _ := totalOf(lines); total != 3*300+350+2*200 {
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
