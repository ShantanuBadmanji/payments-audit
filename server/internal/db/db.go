// Package db owns the MongoDB connection, collection names, index creation
// and the transaction helper.
package db

import (
	"context"
	"fmt"
	"regexp"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"go.mongodb.org/mongo-driver/v2/mongo/readpref"
)

const (
	CollOrgs          = "orgs"
	CollUsers         = "users"
	CollRoles         = "roles"
	CollSessions      = "sessions"
	CollCustomers     = "customers"
	CollItems         = "items"
	CollTransactions  = "transactions"
	CollAuditLogs     = "audit_logs"
	CollCreditEntries = "credit_entries"
)

type DB struct {
	Client *mongo.Client
	DB     *mongo.Database
}

// Connect opens a client and verifies connectivity with a ping.
func Connect(ctx context.Context, uri, dbName string) (*DB, error) {
	opts := options.Client().
		ApplyURI(uri).
		SetAppName("pams").
		SetServerSelectionTimeout(10 * time.Second)
	client, err := mongo.Connect(opts)
	if err != nil {
		return nil, fmt.Errorf("mongo connect: %w", err)
	}
	pingCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if err := client.Ping(pingCtx, readpref.Primary()); err != nil {
		_ = client.Disconnect(context.Background())
		return nil, fmt.Errorf("mongo ping: %w", err)
	}
	return &DB{Client: client, DB: client.Database(dbName)}, nil
}

func (d *DB) Close(ctx context.Context) error { return d.Client.Disconnect(ctx) }

func (d *DB) Ping(ctx context.Context) error { return d.Client.Ping(ctx, readpref.Primary()) }

func (d *DB) Coll(name string) *mongo.Collection { return d.DB.Collection(name) }

// WithTxn runs fn inside a multi-document transaction, retrying on transient
// errors as the driver allows. Use the ctx passed to fn for every operation
// that must be part of the transaction.
func (d *DB) WithTxn(ctx context.Context, fn func(ctx context.Context) error) error {
	sess, err := d.Client.StartSession()
	if err != nil {
		return fmt.Errorf("start session: %w", err)
	}
	defer sess.EndSession(ctx)
	_, err = sess.WithTransaction(ctx, func(ctx context.Context) (any, error) {
		return nil, fn(ctx)
	})
	return err
}

// DropAllCollections removes every collection, which removes the database
// itself. Unlike dropDatabase it needs only the readWrite role, which is all
// a typical Atlas application user has.
func DropAllCollections(ctx context.Context, d *mongo.Database) error {
	names, err := d.ListCollectionNames(ctx, bson.D{})
	if err != nil {
		return fmt.Errorf("list collections in %s: %w", d.Name(), err)
	}
	for _, n := range names {
		if err := d.Collection(n).Drop(ctx); err != nil {
			return fmt.Errorf("drop %s.%s: %w", d.Name(), n, err)
		}
	}
	return nil
}

// throwawayDB matches databases created by integration and e2e test runs.
var throwawayDB = regexp.MustCompile(`^pams_(test|e2e)_[A-Za-z0-9_]+$`)

// PurgeThrowawayDBs empties every pams_test_* / pams_e2e_* database left by
// interrupted test runs, and returns their names. Other databases are never
// touched.
func PurgeThrowawayDBs(ctx context.Context, c *mongo.Client) ([]string, error) {
	names, err := c.ListDatabaseNames(ctx, bson.D{})
	if err != nil {
		return nil, fmt.Errorf("list databases: %w", err)
	}
	var purged []string
	for _, n := range names {
		if !throwawayDB.MatchString(n) {
			continue
		}
		if err := DropAllCollections(ctx, c.Database(n)); err != nil {
			return purged, err
		}
		purged = append(purged, n)
	}
	return purged, nil
}
