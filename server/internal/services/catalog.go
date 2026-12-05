package services

import (
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"pams/internal/apperr"
	"pams/internal/authz"
	"pams/internal/db"
	"pams/internal/models"
	"pams/internal/store"
	"pams/internal/utils"
)

// Page is a list response. NextCursor is set when more rows follow (pass it
// back as ?after=); Truncated is set when a search hit its result limit.
type Page[T any] struct {
	Items      []T    `json:"items"`
	NextCursor string `json:"nextCursor,omitempty"`
	Truncated  bool   `json:"truncated,omitempty"`
}

// pageOf trims rows fetched with limit+1 to limit and sets the cursor.
func pageOf[T any](rows []T, limit int, slugOf func(T) string) *Page[T] {
	p := &Page[T]{Items: rows}
	if len(rows) > limit {
		p.Items = rows[:limit]
		p.NextCursor = slugOf(rows[limit-1])
	}
	return p
}

func clampLimit(n, def, max int) int {
	switch {
	case n <= 0:
		return def
	case n > max:
		return max
	default:
		return n
	}
}

// catalog holds what the customer and item services share.
type catalog struct {
	db  *db.DB
	st  *store.Store
	now func() time.Time
}

func (c catalog) auditEntry(p *authz.Principal, action, entity string, id models.ID, summary string, before, after any, at time.Time) *models.AuditLog {
	return &models.AuditLog{
		ID: bson.NewObjectID(), OrgID: p.OrgID, ActorID: p.UserID, ActorName: p.Name,
		Action: action, Entity: entity, EntityID: id, Summary: summary,
		At: at, Before: before, After: after,
	}
}

// normalizeKebabInput kebab-cases a user-supplied slug or group. Input with
// no letters or digits ("!!!") is kept as typed so validation rejects it
// instead of it silently becoming empty.
func normalizeKebabInput(raw string) string {
	raw = strings.TrimSpace(raw)
	if k := utils.Kebab(raw); k != "" {
		return k
	}
	return raw
}

// normalizeIDs lowercases, trims and de-duplicates hex ids, keeping order.
func normalizeIDs(ids []string) []string {
	out := make([]string, 0, len(ids))
	seen := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		id = strings.ToLower(strings.TrimSpace(id))
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}

func errNoLettersOrDigits(field string) error {
	return apperr.Invalid(map[string]string{field: "must contain a letter or digit"})
}
