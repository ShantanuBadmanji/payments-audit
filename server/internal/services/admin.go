package services

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"pams/internal/apperr"
	"pams/internal/authz"
	"pams/internal/db"
	"pams/internal/models"
	"pams/internal/store"
)

// CacheInvalidator drops cached principals so that changes to users, roles
// and orgs apply on the next request instead of after the cache TTL.
type CacheInvalidator interface {
	InvalidateSession(sid models.ID)
	InvalidateUser(userID models.ID)
	InvalidateOrg(orgID models.ID)
}

// admin holds what the user, role, org and platform services share.
type admin struct {
	db    *db.DB
	st    *store.Store
	cache CacheInvalidator
	now   func() time.Time
}

var (
	errUserNotFound = apperr.NotFound("user not found")
	errRoleNotFound = apperr.NotFound("role not found")
	errOrgNotFound  = apperr.NotFound("organization not found")
)

// actor is who an audit entry names. Platform admins act on an org they
// don't belong to, so the org is explicit.
type actor struct {
	orgID models.ID
	id    models.ID
	name  string
}

func tenantActor(p *authz.Principal) actor { return actor{orgID: p.OrgID, id: p.UserID, name: p.Name} }

// platformActor marks entries written by a platform admin, so the org can
// tell them apart from its own staff.
func platformActor(p *authz.Principal, orgID models.ID) actor {
	return actor{orgID: orgID, id: p.UserID, name: p.Name + " (platform)"}
}

func (a actor) entry(action, entity string, id models.ID, summary string, before, after any, at time.Time) *models.AuditLog {
	return &models.AuditLog{
		ID: bson.NewObjectID(), OrgID: a.orgID, ActorID: a.id, ActorName: a.name,
		Action: action, Entity: entity, EntityID: id, Summary: summary,
		At: at, Before: before, After: after,
	}
}

// UserView is a user as the admin pages show it.
type UserView struct {
	*models.User
	IsOwner bool `json:"isOwner"`
}

func viewOf(u *models.User, org *models.Org) UserView {
	return UserView{User: u, IsOwner: org != nil && org.OwnerID == u.ID}
}

// userSnapshot is how a user appears in the audit log: never the password
// hash, and role names rather than ids so the log reads on its own.
type userSnapshot struct {
	Email       string   `bson:"email"`
	DisplayName string   `bson:"displayName"`
	Roles       []string `bson:"roles"`
	Disabled    bool     `bson:"disabled"`
}

func snapshotUser(u *models.User, roles map[models.ID]models.Role) userSnapshot {
	return userSnapshot{Email: u.Email, DisplayName: u.DisplayName, Roles: roleNames(u.RoleIDs, roles), Disabled: u.Disabled}
}

func roleNames(ids []models.ID, roles map[models.ID]models.Role) []string {
	out := []string{}
	for _, id := range ids {
		if r, ok := roles[id]; ok {
			out = append(out, r.Name)
		}
	}
	return out
}

func (a *admin) roleMap(ctx context.Context, orgID models.ID) (map[models.ID]models.Role, error) {
	rs, err := a.st.Roles.List(ctx, orgID)
	if err != nil {
		return nil, err
	}
	m := make(map[models.ID]models.Role, len(rs))
	for _, r := range rs {
		m[r.ID] = r
	}
	return m, nil
}

// pickRoles resolves role ids from a request against the org's roles.
func pickRoles(hexIDs []string, roles map[models.ID]models.Role) ([]models.ID, error) {
	ids := make([]models.ID, 0, len(hexIDs))
	for _, h := range hexIDs {
		id, err := bson.ObjectIDFromHex(h)
		if _, ok := roles[id]; err != nil || !ok {
			return nil, apperr.Invalid(map[string]string{"roleIds": "includes a role that doesn't exist"})
		}
		ids = append(ids, id)
	}
	return ids, nil
}

// permsOf is the union of the roles' permissions.
func permsOf(ids []models.ID, roles map[models.ID]models.Role) []authz.Permission {
	set := authz.Set{}
	for _, id := range ids {
		for p := range authz.SetFromStrings(roles[id].Permissions) {
			set[p] = struct{}{}
		}
	}
	return set.List()
}

func rolesOf(ids []models.ID, roles map[models.ID]models.Role) []models.Role {
	out := make([]models.Role, 0, len(ids))
	for _, id := range ids {
		if r, ok := roles[id]; ok {
			out = append(out, r)
		}
	}
	return out
}

// checkManage stops a user from changing someone more powerful than
// themselves: everything the target can do, the caller must be able to do.
func checkManage(p *authz.Principal, target *models.User, org *models.Org, roles map[models.ID]models.Role) error {
	perms, _ := authz.Effective(target, org, rolesOf(target.RoleIDs, roles))
	if len(p.Perms.Missing(perms.List())) > 0 {
		return apperr.Forbidden(fmt.Sprintf("you can't change %s: they have permissions you don't hold", target.DisplayName))
	}
	return nil
}

// ownerSnapshot shows an ownership change in the audit log by name.
type ownerSnapshot struct {
	Owner string `bson:"owner"`
}

// transferOwnership makes another active user of the org its owner. The
// previous owner keeps (or gets) the Admin role, so they keep full access
// until someone changes their roles.
func (a *admin) transferOwnership(ctx context.Context, by actor, orgID models.ID, newOwnerHex string) (*models.Org, error) {
	newOwnerID, err := bson.ObjectIDFromHex(newOwnerHex)
	if err != nil {
		return nil, apperr.Invalid(map[string]string{"newOwnerId": "must be a valid id"})
	}
	var out *models.Org
	err = a.db.WithTxn(ctx, func(ctx context.Context) error {
		org, err := a.st.Orgs.ByID(ctx, orgID)
		if errors.Is(err, store.ErrNotFound) {
			return errOrgNotFound
		}
		if err != nil {
			return err
		}
		next, err := a.st.Users.ByID(ctx, orgID, newOwnerID)
		switch {
		case errors.Is(err, store.ErrNotFound):
			return apperr.Invalid(map[string]string{"newOwnerId": "is not a user of this organization"})
		case err != nil:
			return err
		case next.ID == org.OwnerID:
			return apperr.Invalid(map[string]string{"newOwnerId": "is already the owner"})
		case next.Disabled:
			return apperr.Invalid(map[string]string{"newOwnerId": "is disabled; enable the account first"})
		}
		now := a.now().UTC()
		prevName := "unknown"
		if prev, err := a.st.Users.ByID(ctx, orgID, org.OwnerID); err == nil {
			prevName = prev.DisplayName
			if adminRole, err := a.st.Roles.ByName(ctx, orgID, authz.RoleAdmin); err == nil && !slices.Contains(prev.RoleIDs, adminRole.ID) {
				prev.RoleIDs = append(prev.RoleIDs, adminRole.ID)
				prev.UpdatedAt, prev.UpdatedBy = now, by.id
				if err := a.st.Users.Replace(ctx, orgID, prev); err != nil {
					return err
				}
			}
		} else if !errors.Is(err, store.ErrNotFound) {
			return err
		}
		updated := *org
		updated.OwnerID, updated.UpdatedAt, updated.UpdatedBy = next.ID, now, by.id
		if err := a.st.Orgs.Replace(ctx, &updated); err != nil {
			return err
		}
		summary := fmt.Sprintf("ownership transferred from %s to %s", prevName, next.DisplayName)
		if err := a.st.Audit.Insert(ctx, by.entry(models.AuditTransferOwnership, models.EntityOrg, orgID, summary,
			ownerSnapshot{prevName}, ownerSnapshot{next.DisplayName}, now)); err != nil {
			return err
		}
		out = &updated
		return nil
	})
	if err != nil {
		return nil, err
	}
	a.cache.InvalidateOrg(orgID)
	return out, nil
}
