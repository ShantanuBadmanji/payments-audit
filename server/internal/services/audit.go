package services

import (
	"context"
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"pams/internal/apperr"
	"pams/internal/models"
	"pams/internal/store"
	"pams/internal/utils"
)

const (
	defaultAuditPage = 50
	maxAuditPage     = 200
)

type AuditService struct{ st *store.Store }

func NewAuditService(st *store.Store) *AuditService { return &AuditService{st: st} }

type AuditQuery struct {
	Entity     string
	EntityID   string
	ActorID    string
	Action     string
	Start, End string // YYYY-MM-DD in the org's timezone, both inclusive
	After      string
	Limit      int
}

// AuditEntry is an audit log entry with its changes spelled out.
type AuditEntry struct {
	models.AuditLog
	// Changes lists the fields that differ between the before and after
	// snapshots (all fields for a create or delete), in document order.
	Changes []FieldChange `json:"changes"`
}

// FieldChange is one changed field. Values are display-ready: ids as hex,
// times as RFC 3339, embedded customers by name and line items as
// "Name ×qty (STATUS)"; amounts stay in minor units.
type FieldChange struct {
	Field  string `json:"field"`
	Before any    `json:"before"`
	After  any    `json:"after"`
}

var actionPattern = regexp.MustCompile(`^[a-z-]{1,40}$`)

// List returns audit entries newest first, filtered by entity, record,
// actor, action and dates.
func (s *AuditService) List(ctx context.Context, orgID models.ID, q AuditQuery) (*Page[AuditEntry], error) {
	fields := map[string]string{}
	sq := store.AuditQuery{Limit: clampLimit(q.Limit, defaultAuditPage, maxAuditPage)}
	if q.Entity != "" && !slices.Contains(models.AuditEntities, q.Entity) {
		fields["entity"] = "must be one of: " + strings.Join(models.AuditEntities, ", ")
	}
	sq.Entity = q.Entity
	parseID := func(v, field string) models.ID {
		if v == "" {
			return models.ID{}
		}
		id, err := bson.ObjectIDFromHex(v)
		if err != nil {
			fields[field] = "must be a valid id"
		}
		return id
	}
	sq.EntityID = parseID(q.EntityID, "entityId")
	sq.ActorID = parseID(q.ActorID, "actorId")
	if q.Action != "" && !actionPattern.MatchString(q.Action) {
		fields["action"] = "is not a valid action"
	}
	sq.Action = q.Action
	if q.After != "" {
		c, err := store.ParseTimeCursor(q.After)
		if err != nil {
			fields["after"] = "is not a valid cursor"
		}
		sq.After = c
	}
	if q.Start != "" || q.End != "" {
		org, err := s.st.Orgs.ByID(ctx, orgID)
		if err != nil {
			return nil, err
		}
		loc, err := utils.LoadTimezone(org.Timezone)
		if err != nil {
			return nil, fmt.Errorf("org %s timezone: %w", orgID.Hex(), err)
		}
		if q.Start != "" {
			if sq.From, err = utils.ParseDate(q.Start, loc); err != nil {
				fields["start"] = "must be a date like 2026-01-31"
			}
		}
		if q.End != "" {
			if end, err := utils.ParseDate(q.End, loc); err != nil {
				fields["end"] = "must be a date like 2026-01-31"
			} else {
				sq.To = time.Date(end.Year(), end.Month(), end.Day()+1, 0, 0, 0, 0, loc)
			}
		}
		if !sq.From.IsZero() && !sq.To.IsZero() && !sq.To.After(sq.From) {
			fields["end"] = "must not be before the start date"
		}
	}
	if len(fields) > 0 {
		return nil, apperr.Invalid(fields)
	}
	limit := sq.Limit
	sq.Limit++
	rows, err := s.st.Audit.List(ctx, orgID, sq)
	if err != nil {
		return nil, err
	}
	page := pageOf(rows, limit, func(e models.AuditLog) string {
		return store.TimeCursor{At: e.At, ID: e.ID}.String()
	})
	out := &Page[AuditEntry]{Items: make([]AuditEntry, len(page.Items)), NextCursor: page.NextCursor}
	for i, e := range page.Items {
		out.Items[i] = AuditEntry{AuditLog: e, Changes: Diff(e.Before, e.After)}
	}
	return out, nil
}

// bookkeeping fields are left out of diffs: they change on every write or
// are internal, and the entry itself says who acted and when.
var bookkeeping = map[string]bool{
	"_id": true, "orgId": true, "createdAt": true, "createdBy": true, "createdByName": true,
	"updatedAt": true, "updatedBy": true, "updatedByName": true, "version": true,
	"passwordHash": true, "nameKey": true, "lineId": true, "itemId": true,
}

// Diff compares two stored snapshots field by field.
func Diff(before, after any) []FieldChange {
	b, a := fieldsOf(before), fieldsOf(after)
	out := []FieldChange{}
	seen := map[string]bool{}
	add := func(key string) {
		if seen[key] || bookkeeping[key] {
			return
		}
		seen[key] = true
		bv, av := display(lookup(b, key)), display(lookup(a, key))
		if !reflect.DeepEqual(bv, av) {
			out = append(out, FieldChange{Field: key, Before: bv, After: av})
		}
	}
	for _, e := range a {
		add(e.Key)
	}
	for _, e := range b {
		add(e.Key)
	}
	return out
}

// fieldsOf reads a snapshot as an ordered document. Snapshots come back
// from MongoDB as bson.D; anything else is marshalled first.
func fieldsOf(v any) bson.D {
	switch x := v.(type) {
	case nil:
		return nil
	case bson.D:
		return x
	default:
		raw, err := bson.Marshal(x)
		if err != nil {
			return nil
		}
		var d bson.D
		if err := bson.Unmarshal(raw, &d); err != nil {
			return nil
		}
		return d
	}
}

func lookup(d bson.D, key string) any {
	for _, e := range d {
		if e.Key == key {
			return e.Value
		}
	}
	return nil
}

// display turns a BSON value into a JSON-friendly one a person can read.
func display(v any) any {
	switch x := v.(type) {
	case nil:
		return nil
	case bson.D:
		return displayDoc(x)
	case bson.M:
		return displayDoc(fieldsOf(x))
	case bson.A:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = display(e)
		}
		return out
	case []any:
		return display(bson.A(x))
	case bson.ObjectID:
		return x.Hex()
	case bson.DateTime:
		return x.Time().UTC().Format(time.RFC3339)
	case time.Time:
		return x.UTC().Format(time.RFC3339)
	case int32:
		return int64(x)
	default:
		return x
	}
}

// displayDoc names embedded records instead of dumping them: a customer
// reference by its name, a line item by what was sold.
func displayDoc(d bson.D) any {
	if name, ok := lookup(d, "displayName").(string); ok {
		return name
	}
	if name, ok := lookup(d, "name").(string); ok {
		if qty := lookup(d, "quantity"); qty != nil {
			s := fmt.Sprintf("%s ×%v", name, display(qty))
			if st, ok := lookup(d, "fulfillmentStatus").(string); ok {
				s += " (" + st + ")"
			}
			return s
		}
	}
	out := map[string]any{}
	for _, e := range d {
		if !bookkeeping[e.Key] {
			out[e.Key] = display(e.Value)
		}
	}
	return out
}
