package services

import (
	"context"
	"errors"
	"fmt"
	"slices"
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

// RoleService manages custom roles. System roles (the presets seeded at
// signup) are read-only. A caller can only put permissions they hold into a
// role, and can only change or delete roles whose permissions they hold.
type RoleService struct{ admin }

func NewRoleService(d *db.DB, st *store.Store, cache CacheInvalidator) *RoleService {
	return &RoleService{admin{db: d, st: st, cache: cache, now: time.Now}}
}

type RoleView struct {
	*models.Role
	// UserCount is how many users hold the role, disabled ones included.
	UserCount int `json:"userCount"`
}

type RoleInput struct {
	Name        string   `json:"name" validate:"required,max=50"`
	Description string   `json:"description" validate:"max=200"`
	Permissions []string `json:"permissions" validate:"required,min=1,max=50"`
}

func (in *RoleInput) Normalize() {
	in.Name = utils.CollapseSpaces(in.Name)
	in.Description = strings.TrimSpace(in.Description)
}

// RolePatch changes a custom role; nil fields are left unchanged.
type RolePatch struct {
	Name        *string   `json:"name" validate:"omitnil,min=1,max=50"`
	Description *string   `json:"description" validate:"omitnil,max=200"`
	Permissions *[]string `json:"permissions" validate:"omitnil,min=1,max=50"`
}

func (in *RolePatch) Normalize() {
	if in.Name != nil {
		*in.Name = utils.CollapseSpaces(*in.Name)
	}
	if in.Description != nil {
		*in.Description = strings.TrimSpace(*in.Description)
	}
}

var errSystemRole = apperr.Forbidden("system roles can't be changed; create a custom role instead")

// List returns the system roles in preset order, then custom roles by name.
func (s *RoleService) List(ctx context.Context, orgID models.ID) ([]RoleView, error) {
	roles, err := s.st.Roles.List(ctx, orgID)
	if err != nil {
		return nil, err
	}
	counts, err := s.st.Users.CountByRole(ctx, orgID)
	if err != nil {
		return nil, err
	}
	presetRank := map[string]int{}
	for i, p := range authz.SystemPresets() {
		presetRank[p.Name] = i
	}
	slices.SortFunc(roles, func(a, b models.Role) int {
		if a.System != b.System {
			if a.System {
				return -1
			}
			return 1
		}
		if a.System {
			return presetRank[a.Name] - presetRank[b.Name]
		}
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	out := make([]RoleView, len(roles))
	for i := range roles {
		out[i] = RoleView{Role: &roles[i], UserCount: counts[roles[i].ID]}
	}
	return out, nil
}

func (s *RoleService) Create(ctx context.Context, p *authz.Principal, in RoleInput) (*RoleView, error) {
	perms, err := authz.ParsePermissions(in.Permissions)
	if err != nil {
		return nil, err
	}
	if err := authz.CheckGrant(p, perms); err != nil {
		return nil, err
	}
	if err := s.checkName(ctx, p.OrgID, in.Name, models.ID{}); err != nil {
		return nil, err
	}
	now := s.now().UTC()
	r := &models.Role{
		ID: bson.NewObjectID(), OrgID: p.OrgID, Name: in.Name, Description: in.Description,
		Permissions: permStrings(perms), CreatedAt: now, CreatedBy: p.UserID, UpdatedAt: now, UpdatedBy: p.UserID,
	}
	err = s.db.WithTxn(ctx, func(ctx context.Context) error {
		if err := s.st.Roles.Insert(ctx, r); err != nil {
			return err
		}
		return s.st.Audit.Insert(ctx, tenantActor(p).entry(models.AuditCreate, models.EntityRole, r.ID, r.Name, nil, r, now))
	})
	if errors.Is(err, store.ErrDuplicate) {
		return nil, errRoleName
	}
	if err != nil {
		return nil, err
	}
	return &RoleView{Role: r}, nil
}

func (s *RoleService) Update(ctx context.Context, p *authz.Principal, id models.ID, in RolePatch) (*RoleView, error) {
	var out *RoleView
	err := s.db.WithTxn(ctx, func(ctx context.Context) error {
		cur, err := s.loadCustom(ctx, p, id)
		if err != nil {
			return err
		}
		next := *cur
		var parts []string
		if in.Name != nil && *in.Name != cur.Name {
			if err := s.checkName(ctx, p.OrgID, *in.Name, id); err != nil {
				return err
			}
			next.Name = *in.Name
			parts = append(parts, "renamed from "+cur.Name)
		}
		if in.Description != nil && *in.Description != cur.Description {
			next.Description = *in.Description
			parts = append(parts, "description changed")
		}
		if in.Permissions != nil {
			perms, err := authz.ParsePermissions(*in.Permissions)
			if err != nil {
				return err
			}
			if err := authz.CheckGrant(p, perms); err != nil {
				return err
			}
			next.Permissions = permStrings(perms)
			added, removed := diffStrings(cur.Permissions, next.Permissions)
			if len(added) > 0 {
				parts = append(parts, "added "+strings.Join(added, ", "))
			}
			if len(removed) > 0 {
				parts = append(parts, "removed "+strings.Join(removed, ", "))
			}
		}
		count, err := s.userCount(ctx, p.OrgID, id)
		if err != nil {
			return err
		}
		if len(parts) == 0 {
			out = &RoleView{Role: cur, UserCount: count}
			return nil
		}
		now := s.now().UTC()
		next.UpdatedAt, next.UpdatedBy = now, p.UserID
		if err := s.st.Roles.Replace(ctx, p.OrgID, &next); err != nil {
			return err
		}
		if err := s.st.Audit.Insert(ctx, tenantActor(p).entry(models.AuditUpdate, models.EntityRole, id,
			next.Name+": "+strings.Join(parts, "; "), cur, &next, now)); err != nil {
			return err
		}
		out = &RoleView{Role: &next, UserCount: count}
		return nil
	})
	if errors.Is(err, store.ErrDuplicate) {
		return nil, errRoleName
	}
	if err != nil {
		return nil, err
	}
	// Everyone holding the role gets the new permissions on their next request.
	s.cache.InvalidateOrg(p.OrgID)
	return out, nil
}

// Delete removes a custom role that nobody holds.
func (s *RoleService) Delete(ctx context.Context, p *authz.Principal, id models.ID) error {
	return s.db.WithTxn(ctx, func(ctx context.Context) error {
		cur, err := s.loadCustom(ctx, p, id)
		if err != nil {
			return err
		}
		n, err := s.userCount(ctx, p.OrgID, id)
		if err != nil {
			return err
		}
		if n > 0 {
			return apperr.Conflict(fmt.Sprintf("%s is assigned to %d %s; remove it from them first", cur.Name, n, plural(n, "user", "users")))
		}
		if err := s.st.Roles.Delete(ctx, p.OrgID, id); err != nil {
			return err
		}
		return s.st.Audit.Insert(ctx, tenantActor(p).entry(models.AuditDelete, models.EntityRole, id, cur.Name, cur, nil, s.now().UTC()))
	})
}

// loadCustom loads a role the caller may change: a custom role whose
// permissions they all hold.
func (s *RoleService) loadCustom(ctx context.Context, p *authz.Principal, id models.ID) (*models.Role, error) {
	r, err := s.st.Roles.ByID(ctx, p.OrgID, id)
	if errors.Is(err, store.ErrNotFound) {
		return nil, errRoleNotFound
	}
	if err != nil {
		return nil, err
	}
	if r.System {
		return nil, errSystemRole
	}
	if err := authz.CheckGrant(p, authz.SetFromStrings(r.Permissions).List()); err != nil {
		return nil, apperr.Forbidden("you can't change " + r.Name + ": it has permissions you don't hold")
	}
	return r, nil
}

var errRoleName = apperr.Conflict("a role with this name already exists").WithField("name", "is already used by another role")

func (s *RoleService) checkName(ctx context.Context, orgID models.ID, name string, self models.ID) error {
	other, err := s.st.Roles.ByNameFold(ctx, orgID, name)
	switch {
	case errors.Is(err, store.ErrNotFound):
		return nil
	case err != nil:
		return err
	case other.ID == self:
		return nil
	default:
		return apperr.Conflict("a role with this name already exists").WithField("name", "is already used by "+other.Name)
	}
}

func (s *RoleService) userCount(ctx context.Context, orgID, roleID models.ID) (int, error) {
	counts, err := s.st.Users.CountByRole(ctx, orgID)
	if err != nil {
		return 0, err
	}
	return counts[roleID], nil
}

// diffStrings returns what b adds to a and what it drops from it.
func diffStrings(a, b []string) (added, removed []string) {
	for _, x := range b {
		if !slices.Contains(a, x) {
			added = append(added, x)
		}
	}
	for _, x := range a {
		if !slices.Contains(b, x) {
			removed = append(removed, x)
		}
	}
	return added, removed
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}
