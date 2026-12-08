package store

import (
	"context"
	"errors"
	"fmt"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"pams/internal/models"
)

// ErrInsufficientCredit means a debit would take the balance below zero.
var ErrInsufficientCredit = errors.New("insufficient credit")

// CreditStore keeps each customer's credit ledger and balance together.
// Call its methods inside db.WithTxn so a balance never changes without
// its ledger entry (or the other way round).
type CreditStore struct {
	c         *mongo.Collection
	customers *mongo.Collection
}

// Post adds e to the ledger and moves the customer's balance by e.Amount.
// A debit that would overdraw the balance returns ErrInsufficientCredit.
// It fills in e's ID-independent Balance field with the new balance.
func (s *CreditStore) Post(ctx context.Context, orgID models.ID, e *models.CreditEntry) error {
	if err := requireOrg("credit.Post", orgID); err != nil {
		return err
	}
	if e.OrgID != orgID {
		return fmt.Errorf("credit.Post: entry belongs to another org")
	}
	if e.Amount == 0 {
		return fmt.Errorf("credit.Post: zero amount")
	}
	f := bson.D{{Key: "_id", Value: e.CustomerID}, {Key: "orgId", Value: orgID}}
	if e.Amount < 0 {
		// A missing balance field counts as zero and never matches.
		f = append(f, bson.E{Key: "creditBalance", Value: bson.D{{Key: "$gte", Value: -e.Amount}}})
	}
	var after models.Customer
	err := s.customers.FindOneAndUpdate(ctx, f,
		bson.D{{Key: "$inc", Value: bson.D{{Key: "creditBalance", Value: e.Amount}}}},
		options.FindOneAndUpdate().SetReturnDocument(options.After).SetProjection(bson.D{{Key: "creditBalance", Value: 1}}),
	).Decode(&after)
	if errors.Is(err, mongo.ErrNoDocuments) {
		// Either the customer is missing or the debit overdraws.
		n, cerr := s.customers.CountDocuments(ctx, bson.D{{Key: "_id", Value: e.CustomerID}, {Key: "orgId", Value: orgID}})
		if cerr != nil {
			return cerr
		}
		if n == 0 {
			return ErrNotFound
		}
		return ErrInsufficientCredit
	}
	if err != nil {
		return err
	}
	e.Balance = after.CreditBalance
	_, err = s.c.InsertOne(ctx, e)
	return mapErr(err)
}

// List returns a customer's entries newest first.
func (s *CreditStore) List(ctx context.Context, orgID, customerID models.ID, after *TimeCursor, limit int) ([]models.CreditEntry, error) {
	if err := requireOrg("credit.List", orgID); err != nil {
		return nil, err
	}
	f := bson.D{{Key: "orgId", Value: orgID}, {Key: "customerId", Value: customerID}}
	if after != nil {
		f = append(f, olderThan("createdAt", after))
	}
	return findAll[models.CreditEntry](ctx, s.c, f, newestFirst("createdAt", limit))
}

// ForTxn returns the entries that belong to a transaction, oldest first.
func (s *CreditStore) ForTxn(ctx context.Context, orgID, txnID models.ID) ([]models.CreditEntry, error) {
	if err := requireOrg("credit.ForTxn", orgID); err != nil {
		return nil, err
	}
	return findAll[models.CreditEntry](ctx, s.c,
		bson.D{{Key: "orgId", Value: orgID}, {Key: "txnId", Value: txnID}},
		options.Find().SetSort(bson.D{{Key: "createdAt", Value: 1}, {Key: "_id", Value: 1}}))
}
