package main

import (
	"context"
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"

	"pams/internal/db"
	"pams/internal/models"
	"pams/internal/testutil"
)

// splitCredit fills in credit shares on orders saved without them, once,
// leaving versions alone.
func TestSplitCredit(t *testing.T) {
	d := testutil.MongoDB(t)
	ctx := context.Background()
	line := func(price int64) models.LineItem {
		return models.LineItem{LineID: bson.NewObjectID(), ItemID: bson.NewObjectID(), Name: "x", Price: price, Quantity: 1,
			FulfillmentStatus: models.LinePending}
	}
	org := bson.NewObjectID()
	old := models.Transaction{ID: bson.NewObjectID(), OrgID: org, LineItems: []models.LineItem{line(60), line(40)},
		Total: 100, CreditApplied: 20, Version: 3}
	plain := models.Transaction{ID: bson.NewObjectID(), OrgID: org, LineItems: []models.LineItem{line(50)}, Total: 50, Version: 1}
	if _, err := d.Coll(db.CollTransactions).InsertMany(ctx, []any{old, plain}); err != nil {
		t.Fatal(err)
	}
	for range 2 { // the second run finds nothing to do
		if err := splitCredit(ctx, d); err != nil {
			t.Fatal(err)
		}
	}
	var got models.Transaction
	if err := d.Coll(db.CollTransactions).FindOne(ctx, bson.D{{Key: "_id", Value: old.ID}}).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if got.LineItems[0].CreditShare != 12 || got.LineItems[1].CreditShare != 8 || got.Version != 3 {
		t.Errorf("after upgrade: %+v (version %d)", got.LineItems, got.Version)
	}
}
