package authz

import (
	"context"
	"slices"

	"pams/internal/models"
)

// Set is a set of permissions.
type Set map[Permission]struct{}

func NewSet(perms ...Permission) Set {
	s := make(Set, len(perms))
	for _, p := range perms {
		s[p] = struct{}{}
	}
	return s
}

// SetFromStrings builds a set from stored strings, ignoring unknown keys
// (e.g. a permission that was removed from the catalog).
func SetFromStrings(perms []string) Set {
	s := make(Set, len(perms))
	for _, p := range perms {
		if IsValid(p) {
			s[Permission(p)] = struct{}{}
		}
	}
	return s
}

func (s Set) Has(p Permission) bool { _, ok := s[p]; return ok }

// Missing returns the permissions in want that s does not hold.
func (s Set) Missing(want []Permission) []Permission {
	var out []Permission
	for _, p := range want {
		if !s.Has(p) {
			out = append(out, p)
		}
	}
	return out
}

// List returns the permissions in catalog order.
func (s Set) List() []Permission {
	out := make([]Permission, 0, len(s))
	for _, p := range All() {
		if s.Has(p) {
			out = append(out, p)
		}
	}
	return out
}

// Effective computes a user's permissions: the union of their roles, or
// every permission for the org owner. Roles from another org are ignored.
func Effective(user *models.User, org *models.Org, roles []models.Role) (perms Set, isOwner bool) {
	if org != nil && !org.OwnerID.IsZero() && org.OwnerID == user.ID {
		return NewSet(All()...), true
	}
	perms = Set{}
	for _, r := range roles {
		if r.OrgID != user.OrgID || !slices.Contains(user.RoleIDs, r.ID) {
			continue
		}
		for p := range SetFromStrings(r.Permissions) {
			perms[p] = struct{}{}
		}
	}
	return perms, false
}

// Principal is the authenticated caller of a request.
type Principal struct {
	UserID models.ID
	// Name is the user's display name, snapshotted onto records they write
	// (createdByName, audit actorName) so history reads without joins.
	Name       string
	OrgID      models.ID // zero for platform super admins
	SessionID  models.ID
	SuperAdmin bool
	IsOwner    bool
	Perms      Set
}

func (p *Principal) Can(perm Permission) bool { return p != nil && p.Perms.Has(perm) }

type ctxKey struct{}

func WithPrincipal(ctx context.Context, p *Principal) context.Context {
	return context.WithValue(ctx, ctxKey{}, p)
}

// FromContext returns the request's principal, or nil if unauthenticated.
func FromContext(ctx context.Context) *Principal {
	p, _ := ctx.Value(ctxKey{}).(*Principal)
	return p
}

// MustFromContext returns the principal and panics if there is none. Use only
// in handlers mounted behind Authenticate (the panic is a wiring bug).
func MustFromContext(ctx context.Context) *Principal {
	p := FromContext(ctx)
	if p == nil {
		panic("authz: no principal in context; route is missing Authenticate middleware")
	}
	return p
}
