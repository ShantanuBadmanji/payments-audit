// Package store contains the MongoDB repositories.
//
// Tenancy rule: every method that reads or writes tenant data takes the orgId
// as an explicit argument and includes it in the filter. The only exceptions
// are documented on the method (login by email, session lookup by token).
package store

import (
	"context"
	"errors"

	"go.mongodb.org/mongo-driver/v2/mongo"

	"pams/internal/db"
)

var (
	ErrNotFound  = errors.New("not found")
	ErrDuplicate = errors.New("duplicate key")
)

// mapErr converts driver errors to store sentinels.
func mapErr(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, mongo.ErrNoDocuments):
		return ErrNotFound
	case mongo.IsDuplicateKeyError(err):
		return errors.Join(ErrDuplicate, err)
	default:
		return err
	}
}

type Store struct {
	Orgs         *OrgStore
	Users        *UserStore
	Roles        *RoleStore
	Sessions     *SessionStore
	Customers    *CustomerStore
	Items        *ItemStore
	Transactions *TransactionStore
	Audit        *AuditStore
	Credit       *CreditStore
}

func New(d *db.DB) *Store {
	return &Store{
		Orgs:         &OrgStore{c: d.Coll(db.CollOrgs)},
		Users:        &UserStore{c: d.Coll(db.CollUsers)},
		Roles:        &RoleStore{c: d.Coll(db.CollRoles)},
		Sessions:     &SessionStore{c: d.Coll(db.CollSessions)},
		Customers:    &CustomerStore{c: d.Coll(db.CollCustomers)},
		Items:        &ItemStore{c: d.Coll(db.CollItems)},
		Transactions: &TransactionStore{c: d.Coll(db.CollTransactions)},
		Audit:        &AuditStore{c: d.Coll(db.CollAuditLogs)},
		Credit:       &CreditStore{c: d.Coll(db.CollCreditEntries), customers: d.Coll(db.CollCustomers)},
	}
}

func findOne[T any](ctx context.Context, c *mongo.Collection, filter any) (*T, error) {
	var out T
	if err := c.FindOne(ctx, filter).Decode(&out); err != nil {
		return nil, mapErr(err)
	}
	return &out, nil
}

func findAll[T any](ctx context.Context, c *mongo.Collection, filter any, opts ...mongoFindOpt) ([]T, error) {
	cur, err := c.Find(ctx, filter, opts...)
	if err != nil {
		return nil, err
	}
	out := []T{}
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}
