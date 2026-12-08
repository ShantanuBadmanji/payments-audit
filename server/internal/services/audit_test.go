package services

import (
	"reflect"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"pams/internal/models"
)

// roundTrip stores v and reads it back the way the audit log does (as
// generic BSON), so the diff sees what it sees in production.
func roundTrip(t *testing.T, v any) any {
	t.Helper()
	if v == nil {
		return nil
	}
	raw, err := bson.Marshal(bson.D{{Key: "v", Value: v}})
	if err != nil {
		t.Fatal(err)
	}
	var out struct {
		V any `bson:"v"`
	}
	if err := bson.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out.V
}

func TestDiff(t *testing.T) {
	at := time.Date(2026, 3, 8, 10, 0, 0, 0, time.UTC)
	before := &models.Item{ID: bson.NewObjectID(), Name: "Latte", Slug: "latte", Price: 400, Group: "coffee",
		Tags: []string{"hot"}, CreatedAt: at, UpdatedAt: at}
	after := *before
	after.Price, after.Tags, after.UpdatedAt = 450, []string{"hot", "milk"}, at.Add(time.Hour)

	got := Diff(roundTrip(t, before), roundTrip(t, &after))
	want := []FieldChange{
		{Field: "price", Before: int64(400), After: int64(450)},
		{Field: "tags", Before: []any{"hot"}, After: []any{"hot", "milk"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("item update:\n got %#v\nwant %#v", got, want)
	}

	// A create lists every field it set; bookkeeping stays out.
	created := Diff(nil, roundTrip(t, before))
	for _, c := range created {
		if bookkeeping[c.Field] {
			t.Errorf("bookkeeping field %q in create diff", c.Field)
		}
		if c.Before != nil {
			t.Errorf("create has a before value for %q", c.Field)
		}
	}
	if len(created) != 5 { // name, slug, price, group, tags
		t.Errorf("create diff = %#v", created)
	}
	if deleted := Diff(roundTrip(t, before), nil); len(deleted) != 5 || deleted[0].After != nil {
		t.Errorf("delete diff = %#v", deleted)
	}
}

func TestDiffNamesEmbeddedRecords(t *testing.T) {
	txn := func(qty int64, status string) *models.Transaction {
		return &models.Transaction{
			ID:       bson.NewObjectID(),
			Customer: models.CustomerRef{ID: bson.NewObjectID(), DisplayName: "Alice", Slug: "alice"},
			LineItems: []models.LineItem{{LineID: bson.NewObjectID(), ItemID: bson.NewObjectID(), Name: "Espresso",
				Price: 300, Quantity: qty, FulfillmentStatus: status}},
			Currency: "USD", Total: 300 * qty, Version: qty,
		}
	}
	before, after := txn(1, models.LinePending), txn(2, models.LinePending)
	after.Customer.DisplayName = "Bob"
	got := Diff(roundTrip(t, before), roundTrip(t, after))
	want := []FieldChange{
		{Field: "customer", Before: "Alice", After: "Bob"},
		{Field: "lineItems", Before: []any{"Espresso ×1 (PENDING)"}, After: []any{"Espresso ×2 (PENDING)"}},
		{Field: "total", Before: int64(300), After: int64(600)},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("transaction edit:\n got %#v\nwant %#v", got, want)
	}
}

func TestUserSnapshotHasNoSecrets(t *testing.T) {
	cashier := models.Role{ID: bson.NewObjectID(), Name: "Cashier"}
	u := &models.User{ID: bson.NewObjectID(), Email: "c@x.test", PasswordHash: "$2a$secret", DisplayName: "Cass",
		RoleIDs: []models.ID{cashier.ID}}
	snap := roundTrip(t, snapshotUser(u, map[models.ID]models.Role{cashier.ID: cashier}))
	for _, c := range Diff(nil, snap) {
		if c.Field == "passwordHash" || c.After == "$2a$secret" {
			t.Fatalf("password hash leaked into the audit log: %#v", c)
		}
	}
	if got := Diff(nil, snap); !reflect.DeepEqual(got[2], FieldChange{Field: "roles", After: []any{"Cashier"}}) {
		t.Errorf("roles by name: %#v", got)
	}
}
