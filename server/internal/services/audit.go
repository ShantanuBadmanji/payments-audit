package services

import (
	"context"

	"go.mongodb.org/mongo-driver/v2/bson"

	"pams/internal/apperr"
	"pams/internal/models"
	"pams/internal/store"
)

const (
	defaultAuditPage = 50
	maxAuditPage     = 200
)

type AuditService struct{ st *store.Store }

func NewAuditService(st *store.Store) *AuditService { return &AuditService{st: st} }

type AuditQuery struct {
	Entity   string
	EntityID string
	After    string
	Limit    int
}

// List returns audit entries newest first, optionally for one entity.
func (s *AuditService) List(ctx context.Context, orgID models.ID, q AuditQuery) (*Page[models.AuditLog], error) {
	fields := map[string]string{}
	sq := store.AuditQuery{Limit: clampLimit(q.Limit, defaultAuditPage, maxAuditPage)}
	switch q.Entity {
	case "", models.EntityCustomer, models.EntityItem, models.EntityTransaction:
		sq.Entity = q.Entity
	default:
		fields["entity"] = "must be one of: customer, item, transaction"
	}
	if q.EntityID != "" {
		id, err := bson.ObjectIDFromHex(q.EntityID)
		if err != nil {
			fields["entityId"] = "must be a valid id"
		}
		sq.EntityID = id
	}
	if q.After != "" {
		c, err := store.ParseTimeCursor(q.After)
		if err != nil {
			fields["after"] = "is not a valid cursor"
		}
		sq.After = c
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
	return pageOf(rows, limit, func(e models.AuditLog) string {
		return store.TimeCursor{At: e.At, ID: e.ID}.String()
	}), nil
}
