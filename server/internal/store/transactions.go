package store

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"pams/internal/models"
)

// ErrVersionConflict means a versioned write found a different version.
var ErrVersionConflict = errors.New("version conflict")

// TimeCursor is a keyset position in a list ordered by (time desc, _id desc).
// Its string form is "<unix ms>_<hex id>"; BSON dates have millisecond
// precision, so the round trip is exact.
type TimeCursor struct {
	At time.Time
	ID models.ID
}

func (c TimeCursor) String() string {
	return strconv.FormatInt(c.At.UnixMilli(), 10) + "_" + c.ID.Hex()
}

func ParseTimeCursor(s string) (*TimeCursor, error) {
	ms, hex, ok := strings.Cut(s, "_")
	if !ok {
		return nil, fmt.Errorf("malformed cursor")
	}
	n, err := strconv.ParseInt(ms, 10, 64)
	if err != nil {
		return nil, fmt.Errorf("malformed cursor")
	}
	id, err := bson.ObjectIDFromHex(hex)
	if err != nil {
		return nil, fmt.Errorf("malformed cursor")
	}
	return &TimeCursor{At: time.UnixMilli(n).UTC(), ID: id}, nil
}

// olderThan is the filter for rows strictly after c in (field desc, _id desc) order.
func olderThan(field string, c *TimeCursor) bson.E {
	return bson.E{Key: "$or", Value: bson.A{
		bson.D{{Key: field, Value: bson.D{{Key: "$lt", Value: c.At}}}},
		bson.D{{Key: field, Value: c.At}, {Key: "_id", Value: bson.D{{Key: "$lt", Value: c.ID}}}},
	}}
}

// newerThan is the filter for rows strictly after c in (field asc, _id asc) order.
func newerThan(field string, c *TimeCursor) bson.E {
	return bson.E{Key: "$or", Value: bson.A{
		bson.D{{Key: field, Value: bson.D{{Key: "$gt", Value: c.At}}}},
		bson.D{{Key: field, Value: c.At}, {Key: "_id", Value: bson.D{{Key: "$gt", Value: c.ID}}}},
	}}
}

func newestFirst(field string, limit int) *options.FindOptionsBuilder {
	return options.Find().SetSort(bson.D{{Key: field, Value: -1}, {Key: "_id", Value: -1}}).SetLimit(int64(limit))
}

func oldestFirst(field string, limit int) *options.FindOptionsBuilder {
	return options.Find().SetSort(bson.D{{Key: field, Value: 1}, {Key: "_id", Value: 1}}).SetLimit(int64(limit))
}

// ---- Transactions ----

type TransactionStore struct{ c *mongo.Collection }

// Deprecated-filter modes for TxnQuery.
const (
	DeprecatedExclude = "exclude"
	DeprecatedInclude = "include"
	DeprecatedOnly    = "only"
)

type TxnQuery struct {
	From, To   time.Time // createdAt in [From, To); zero means unbounded
	Status     string    // only transactions with a line in this status
	CustomerID models.ID // zero means any customer
	Deprecated string    // DeprecatedExclude (default), DeprecatedInclude or DeprecatedOnly
	// ShortfallOpen keeps only transactions with a shortfall request awaiting a cashier.
	ShortfallOpen bool
	PaymentMethod string // only transactions paid this way
	CreditUsed    bool   // only transactions paid partly or wholly with customer credit
	OldestFirst   bool   // default is newest first; After follows the chosen order
	After         *TimeCursor
	Limit         int
}

func (s *TransactionStore) Insert(ctx context.Context, t *models.Transaction) error {
	if err := requireOrg("transactions.Insert", t.OrgID); err != nil {
		return err
	}
	_, err := s.c.InsertOne(ctx, t)
	return mapErr(err)
}

func (s *TransactionStore) ByID(ctx context.Context, orgID, id models.ID) (*models.Transaction, error) {
	if err := requireOrg("transactions.ByID", orgID); err != nil {
		return nil, err
	}
	return findOne[models.Transaction](ctx, s.c, bson.D{{Key: "_id", Value: id}, {Key: "orgId", Value: orgID}})
}

// Replace writes t if the stored version still equals prevVersion.
func (s *TransactionStore) Replace(ctx context.Context, orgID models.ID, t *models.Transaction, prevVersion int64) error {
	if err := requireOrg("transactions.Replace", orgID); err != nil {
		return err
	}
	if t.OrgID != orgID {
		return fmt.Errorf("transactions.Replace: transaction belongs to another org")
	}
	res, err := s.c.ReplaceOne(ctx,
		bson.D{{Key: "_id", Value: t.ID}, {Key: "orgId", Value: orgID}, {Key: "version", Value: prevVersion}}, t)
	if err != nil {
		return mapErr(err)
	}
	if res.MatchedCount == 0 {
		return ErrVersionConflict
	}
	return nil
}

// txnFilter matches q's transactions in the org; paging is the caller's.
func txnFilter(orgID models.ID, q TxnQuery) bson.D {
	f := bson.D{{Key: "orgId", Value: orgID}}
	switch q.Deprecated {
	case DeprecatedInclude:
	case DeprecatedOnly:
		f = append(f, bson.E{Key: "deprecated", Value: true})
	default:
		f = append(f, bson.E{Key: "deprecated", Value: false})
	}
	if !q.From.IsZero() || !q.To.IsZero() {
		r := bson.D{}
		if !q.From.IsZero() {
			r = append(r, bson.E{Key: "$gte", Value: q.From})
		}
		if !q.To.IsZero() {
			r = append(r, bson.E{Key: "$lt", Value: q.To})
		}
		f = append(f, bson.E{Key: "createdAt", Value: r})
	}
	if q.Status != "" {
		f = append(f, bson.E{Key: "lineItems.fulfillmentStatus", Value: q.Status})
	}
	if q.ShortfallOpen {
		f = append(f, bson.E{Key: "lineItems.shortfall.requestedAt", Value: bson.D{{Key: "$exists", Value: true}}})
	}
	if !q.CustomerID.IsZero() {
		f = append(f, bson.E{Key: "customer._id", Value: q.CustomerID})
	}
	if q.PaymentMethod != "" {
		f = append(f, bson.E{Key: "paymentMethod", Value: q.PaymentMethod})
	}
	if q.CreditUsed {
		f = append(f, bson.E{Key: "creditApplied", Value: bson.D{{Key: "$gt", Value: 0}}})
	}
	return f
}

// List returns transactions newest first, or oldest first with q.OldestFirst.
func (s *TransactionStore) List(ctx context.Context, orgID models.ID, q TxnQuery) ([]models.Transaction, error) {
	if err := requireOrg("transactions.List", orgID); err != nil {
		return nil, err
	}
	f := txnFilter(orgID, q)
	if q.OldestFirst {
		if q.After != nil {
			f = append(f, newerThan("createdAt", q.After))
		}
		return findAll[models.Transaction](ctx, s.c, f, oldestFirst("createdAt", q.Limit))
	}
	if q.After != nil {
		f = append(f, olderThan("createdAt", q.After))
	}
	return findAll[models.Transaction](ctx, s.c, f, newestFirst("createdAt", q.Limit))
}

// Count returns how many transactions match q; order, cursor and limit
// are ignored.
func (s *TransactionStore) Count(ctx context.Context, orgID models.ID, q TxnQuery) (int64, error) {
	if err := requireOrg("transactions.Count", orgID); err != nil {
		return 0, err
	}
	n, err := s.c.CountDocuments(ctx, txnFilter(orgID, q))
	return n, mapErr(err)
}

// ---- Audit log listing ----

type AuditQuery struct {
	Entity   string    // empty means any
	EntityID models.ID // zero means any
	ActorID  models.ID // zero means anyone
	Action   string    // empty means any
	From, To time.Time // at in [From, To); zero means unbounded
	After    *TimeCursor
	Limit    int
}

// List returns audit entries newest first.
func (s *AuditStore) List(ctx context.Context, orgID models.ID, q AuditQuery) ([]models.AuditLog, error) {
	if err := requireOrg("audit.List", orgID); err != nil {
		return nil, err
	}
	f := bson.D{{Key: "orgId", Value: orgID}}
	if q.Entity != "" {
		f = append(f, bson.E{Key: "entity", Value: q.Entity})
	}
	if !q.EntityID.IsZero() {
		f = append(f, bson.E{Key: "entityId", Value: q.EntityID})
	}
	if !q.ActorID.IsZero() {
		f = append(f, bson.E{Key: "actorId", Value: q.ActorID})
	}
	if q.Action != "" {
		f = append(f, bson.E{Key: "action", Value: q.Action})
	}
	if !q.From.IsZero() || !q.To.IsZero() {
		r := bson.D{}
		if !q.From.IsZero() {
			r = append(r, bson.E{Key: "$gte", Value: q.From})
		}
		if !q.To.IsZero() {
			r = append(r, bson.E{Key: "$lt", Value: q.To})
		}
		f = append(f, bson.E{Key: "at", Value: r})
	}
	if q.After != nil {
		f = append(f, olderThan("at", q.After))
	}
	return findAll[models.AuditLog](ctx, s.c, f, newestFirst("at", q.Limit))
}
