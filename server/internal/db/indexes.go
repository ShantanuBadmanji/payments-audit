package db

import (
	"context"
	"errors"
	"fmt"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

func idx(name string, keys bson.D) mongo.IndexModel {
	return mongo.IndexModel{Keys: keys, Options: options.Index().SetName(name)}
}

func uniqueIdx(name string, keys bson.D) mongo.IndexModel {
	return mongo.IndexModel{Keys: keys, Options: options.Index().SetName(name).SetUnique(true)}
}

// indexSpecs lists every index the application relies on, per collection.
// Every tenant collection leads with orgId so queries stay scoped and efficient.
func indexSpecs() map[string][]mongo.IndexModel {
	return map[string][]mongo.IndexModel{
		CollOrgs: {
			idx("status", bson.D{{Key: "status", Value: 1}}),
			idx("created_id", bson.D{{Key: "createdAt", Value: -1}, {Key: "_id", Value: -1}}),
		},
		CollUsers: {
			uniqueIdx("email_unique", bson.D{{Key: "email", Value: 1}}),
			idx("org", bson.D{{Key: "orgId", Value: 1}, {Key: "displayName", Value: 1}}),
		},
		CollRoles: {
			uniqueIdx("org_name_unique", bson.D{{Key: "orgId", Value: 1}, {Key: "name", Value: 1}}),
		},
		CollSessions: {
			uniqueIdx("token_hash_unique", bson.D{{Key: "tokenHash", Value: 1}}),
			mongo.IndexModel{
				Keys: bson.D{{Key: "prevTokenHash", Value: 1}},
				Options: options.Index().SetName("prev_token_hash").
					SetPartialFilterExpression(bson.D{{Key: "prevTokenHash", Value: bson.D{{Key: "$type", Value: "string"}}}}),
			},
			idx("user", bson.D{{Key: "userId", Value: 1}}),
			mongo.IndexModel{
				Keys:    bson.D{{Key: "expiresAt", Value: 1}},
				Options: options.Index().SetName("expires_ttl").SetExpireAfterSeconds(0),
			},
		},
		CollCustomers: {
			uniqueIdx("org_slug_unique", bson.D{{Key: "orgId", Value: 1}, {Key: "slug", Value: 1}}),
			idx("org_name_key", bson.D{{Key: "orgId", Value: 1}, {Key: "nameKey", Value: 1}}),
			idx("org_assoc_slug", bson.D{{Key: "orgId", Value: 1}, {Key: "associations.slug", Value: 1}}),
			idx("org_assoc_id", bson.D{{Key: "orgId", Value: 1}, {Key: "associations._id", Value: 1}}),
		},
		CollItems: {
			uniqueIdx("org_slug_unique", bson.D{{Key: "orgId", Value: 1}, {Key: "slug", Value: 1}}),
			idx("org_group", bson.D{{Key: "orgId", Value: 1}, {Key: "group", Value: 1}}),
		},
		// Lists sort by (createdAt desc, _id desc) for stable keyset paging,
		// so _id is part of each index to avoid in-memory sorts.
		CollTransactions: {
			idx("org_deprecated_created_id", bson.D{{Key: "orgId", Value: 1}, {Key: "deprecated", Value: 1}, {Key: "createdAt", Value: -1}, {Key: "_id", Value: -1}}),
			idx("org_customer_created_id", bson.D{{Key: "orgId", Value: 1}, {Key: "customer._id", Value: 1}, {Key: "createdAt", Value: -1}, {Key: "_id", Value: -1}}),
			// Also walked in reverse for the oldest-first pending queue.
			idx("org_line_status_created_id", bson.D{{Key: "orgId", Value: 1}, {Key: "lineItems.fulfillmentStatus", Value: 1}, {Key: "createdAt", Value: -1}, {Key: "_id", Value: -1}}),
		},
		CollCreditEntries: {
			idx("org_customer_created_id", bson.D{{Key: "orgId", Value: 1}, {Key: "customerId", Value: 1}, {Key: "createdAt", Value: -1}, {Key: "_id", Value: -1}}),
			idx("org_txn", bson.D{{Key: "orgId", Value: 1}, {Key: "txnId", Value: 1}}),
		},
		CollAuditLogs: {
			idx("org_at_id", bson.D{{Key: "orgId", Value: 1}, {Key: "at", Value: -1}, {Key: "_id", Value: -1}}),
			idx("org_entity_at_id", bson.D{{Key: "orgId", Value: 1}, {Key: "entity", Value: 1}, {Key: "entityId", Value: 1}, {Key: "at", Value: -1}, {Key: "_id", Value: -1}}),
			// Activity log filters: by entity type, or by who acted.
			idx("org_type_at_id", bson.D{{Key: "orgId", Value: 1}, {Key: "entity", Value: 1}, {Key: "at", Value: -1}, {Key: "_id", Value: -1}}),
			idx("org_actor_at_id", bson.D{{Key: "orgId", Value: 1}, {Key: "actorId", Value: 1}, {Key: "at", Value: -1}, {Key: "_id", Value: -1}}),
		},
	}
}

// obsoleteIndexes were created by earlier versions and are superseded by
// indexSpecs; EnsureIndexes drops them if present.
var obsoleteIndexes = map[string][]string{
	CollTransactions: {"org_deprecated_created", "org_customer_created", "org_line_status", "org_line_status_created"},
	CollAuditLogs:    {"org_at", "org_entity"},
}

// EnsureIndexes creates every collection and index the app needs. It is
// idempotent. Collections are created explicitly because MongoDB transactions
// (used at signup) cannot create them implicitly on older server versions.
func (d *DB) EnsureIndexes(ctx context.Context) error {
	existing, err := d.DB.ListCollectionNames(ctx, bson.D{})
	if err != nil {
		return fmt.Errorf("list collections: %w", err)
	}
	have := make(map[string]bool, len(existing))
	for _, n := range existing {
		have[n] = true
	}
	for coll, models := range indexSpecs() {
		if !have[coll] {
			if err := d.DB.CreateCollection(ctx, coll); err != nil && !isNamespaceExists(err) {
				return fmt.Errorf("create collection %s: %w", coll, err)
			}
		}
		if _, err := d.Coll(coll).Indexes().CreateMany(ctx, models); err != nil {
			return fmt.Errorf("create indexes on %s: %w", coll, err)
		}
		for _, name := range obsoleteIndexes[coll] {
			if err := d.Coll(coll).Indexes().DropOne(ctx, name); err != nil && !isIndexNotFound(err) {
				return fmt.Errorf("drop obsolete index %s.%s: %w", coll, name, err)
			}
		}
	}
	return nil
}

// isIndexNotFound matches MongoDB error 27 (IndexNotFound).
func isIndexNotFound(err error) bool {
	var ce mongo.CommandError
	return errors.As(err, &ce) && ce.Code == 27
}

// isNamespaceExists matches MongoDB error 48 (another process created the
// collection between our list and create calls).
func isNamespaceExists(err error) bool {
	var ce mongo.CommandError
	return errors.As(err, &ce) && ce.Code == 48
}
