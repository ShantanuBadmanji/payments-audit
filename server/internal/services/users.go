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
	"pams/internal/auth"
	"pams/internal/authz"
	"pams/internal/db"
	"pams/internal/models"
	"pams/internal/store"
	"pams/internal/utils"
)

// UserService manages an org's staff accounts. Users are never deleted,
// only disabled, so everything they recorded keeps a valid author.
type UserService struct{ admin }

func NewUserService(d *db.DB, st *store.Store, cache CacheInvalidator) *UserService {
	return &UserService{admin{db: d, st: st, cache: cache, now: time.Now}}
}

// NewUserInput creates a user with a first password, which the admin
// passes on and the user changes from their account menu.
type NewUserInput struct {
	DisplayName string   `json:"displayName" validate:"required,max=100"`
	Email       string   `json:"email" validate:"required,email,max=254"`
	Password    string   `json:"password" validate:"required,min=10,max=72"`
	RoleIDs     []string `json:"roleIds" validate:"max=20,dive,objectid"`
}

func (in *NewUserInput) Normalize() {
	in.DisplayName = utils.CollapseSpaces(in.DisplayName)
	in.Email = utils.NormalizeEmail(in.Email)
	in.RoleIDs = normalizeIDs(in.RoleIDs)
}

// UserPatch changes a user; nil fields are left unchanged.
type UserPatch struct {
	DisplayName *string   `json:"displayName" validate:"omitnil,min=1,max=100"`
	RoleIDs     *[]string `json:"roleIds" validate:"omitnil,max=20,dive,objectid"`
	Disabled    *bool     `json:"disabled"`
}

func (in *UserPatch) Normalize() {
	if in.DisplayName != nil {
		*in.DisplayName = utils.CollapseSpaces(*in.DisplayName)
	}
	if in.RoleIDs != nil {
		*in.RoleIDs = normalizeIDs(*in.RoleIDs)
	}
}

// PasswordInput sets a new password for someone else.
type PasswordInput struct {
	Password string `json:"password" validate:"required,min=10,max=72"`
}

// OwnPasswordInput changes the caller's own password.
type OwnPasswordInput struct {
	CurrentPassword string `json:"currentPassword" validate:"required,max=72"`
	NewPassword     string `json:"newPassword" validate:"required,min=10,max=72"`
}

// List returns the org's users sorted by name.
func (s *UserService) List(ctx context.Context, orgID models.ID) (*Page[UserView], error) {
	org, err := s.st.Orgs.ByID(ctx, orgID)
	if err != nil {
		return nil, err
	}
	users, err := s.st.Users.List(ctx, orgID)
	if err != nil {
		return nil, err
	}
	out := &Page[UserView]{Items: make([]UserView, len(users)), Truncated: len(users) == store.MaxOrgUsers}
	for i := range users {
		out.Items[i] = viewOf(&users[i], org)
	}
	return out, nil
}

func (s *UserService) Create(ctx context.Context, p *authz.Principal, in NewUserInput) (*UserView, error) {
	roles, err := s.roleMap(ctx, p.OrgID)
	if err != nil {
		return nil, err
	}
	roleIDs, err := pickRoles(in.RoleIDs, roles)
	if err != nil {
		return nil, err
	}
	if err := authz.CheckGrant(p, permsOf(roleIDs, roles)); err != nil {
		return nil, err
	}
	hash, err := auth.HashPassword(in.Password)
	if err != nil {
		return nil, apperr.Invalid(map[string]string{"password": err.Error()})
	}
	now := s.now().UTC()
	u := &models.User{
		ID: bson.NewObjectID(), OrgID: p.OrgID, Email: in.Email, PasswordHash: hash,
		DisplayName: in.DisplayName, RoleIDs: roleIDs,
		CreatedAt: now, CreatedBy: p.UserID, UpdatedAt: now, UpdatedBy: p.UserID,
	}
	err = s.db.WithTxn(ctx, func(ctx context.Context) error {
		if err := s.st.Users.Insert(ctx, u); err != nil {
			return err
		}
		return s.st.Audit.Insert(ctx, tenantActor(p).entry(models.AuditCreate, models.EntityUser, u.ID,
			fmt.Sprintf("%s (%s)", u.DisplayName, u.Email), nil, snapshotUser(u, roles), now))
	})
	if errors.Is(err, store.ErrDuplicate) {
		return nil, apperr.Conflict("an account with this email already exists").WithField("email", "is already used by another account")
	}
	if err != nil {
		return nil, err
	}
	return &UserView{User: u}, nil
}

// Update renames a user, changes their roles, or disables/enables them.
//
// Guards: nobody changes their own roles or disables themselves (no
// lockouts); the owner's roles and access can't be changed (transfer
// ownership first); and nobody changes a user who can do more than they can.
func (s *UserService) Update(ctx context.Context, p *authz.Principal, id models.ID, in UserPatch) (*UserView, error) {
	var out *UserView
	err := s.db.WithTxn(ctx, func(ctx context.Context) error {
		org, cur, roles, err := s.load(ctx, p.OrgID, id)
		if err != nil {
			return err
		}
		next := *cur
		next.RoleIDs = slices.Clone(cur.RoleIDs)
		var parts []string
		if in.DisplayName != nil && *in.DisplayName != cur.DisplayName {
			next.DisplayName = *in.DisplayName
			parts = append(parts, "name was "+cur.DisplayName)
		}
		rolesChanged := false
		if in.RoleIDs != nil {
			ids, err := pickRoles(*in.RoleIDs, roles)
			if err != nil {
				return err
			}
			if !sameIDs(ids, cur.RoleIDs) {
				rolesChanged = true
				next.RoleIDs = ids
				parts = append(parts, fmt.Sprintf("roles %s → %s",
					listOrNone(roleNames(cur.RoleIDs, roles)), listOrNone(roleNames(ids, roles))))
			}
		}
		disabledChanged := in.Disabled != nil && *in.Disabled != cur.Disabled
		if disabledChanged {
			next.Disabled = *in.Disabled
			parts = append(parts, map[bool]string{true: "disabled", false: "enabled"}[next.Disabled])
		}
		if len(parts) == 0 {
			v := viewOf(cur, org)
			out = &v
			return nil
		}

		self, isOwner := cur.ID == p.UserID, cur.ID == org.OwnerID
		switch {
		case self && rolesChanged:
			return apperr.Forbidden("you can't change your own roles")
		case self && disabledChanged:
			return apperr.Forbidden("you can't disable your own account")
		case isOwner && (rolesChanged || disabledChanged):
			return apperr.Forbidden("the owner always has full access; transfer ownership first")
		}
		if !self {
			if err := checkManage(p, cur, org, roles); err != nil {
				return err
			}
		}
		if rolesChanged {
			var added []models.ID
			for _, rid := range next.RoleIDs {
				if !slices.Contains(cur.RoleIDs, rid) {
					added = append(added, rid)
				}
			}
			if err := authz.CheckGrant(p, permsOf(added, roles)); err != nil {
				return err
			}
		}

		now := s.now().UTC()
		next.UpdatedAt, next.UpdatedBy = now, p.UserID
		if err := s.st.Users.Replace(ctx, p.OrgID, &next); err != nil {
			return err
		}
		if disabledChanged && next.Disabled {
			if err := s.st.Sessions.DeleteByUser(ctx, id); err != nil {
				return err
			}
		}
		action := models.AuditUpdate
		if disabledChanged {
			action = map[bool]string{true: models.AuditDisable, false: models.AuditEnable}[next.Disabled]
		}
		if err := s.st.Audit.Insert(ctx, tenantActor(p).entry(action, models.EntityUser, id,
			next.DisplayName+": "+strings.Join(parts, "; "), snapshotUser(cur, roles), snapshotUser(&next, roles), now)); err != nil {
			return err
		}
		v := viewOf(&next, org)
		out = &v
		return nil
	})
	if err != nil {
		return nil, err
	}
	// The principal carries the name and permissions; refresh it at once.
	s.cache.InvalidateUser(id)
	return out, nil
}

// ResetPassword sets someone else's password and signs them out everywhere.
// Nobody but the owner can change the owner's password, so an admin can't
// take over the owner account.
func (s *UserService) ResetPassword(ctx context.Context, p *authz.Principal, id models.ID, in PasswordInput) error {
	hash, err := auth.HashPassword(in.Password)
	if err != nil {
		return apperr.Invalid(map[string]string{"password": err.Error()})
	}
	err = s.db.WithTxn(ctx, func(ctx context.Context) error {
		org, cur, roles, err := s.load(ctx, p.OrgID, id)
		if err != nil {
			return err
		}
		switch {
		case cur.ID == p.UserID:
			return apperr.Forbidden("change your own password from your account menu")
		case cur.ID == org.OwnerID:
			return apperr.Forbidden("only the owner can change the owner's password")
		}
		if err := checkManage(p, cur, org, roles); err != nil {
			return err
		}
		now := s.now().UTC()
		next := *cur
		next.PasswordHash, next.UpdatedAt, next.UpdatedBy = hash, now, p.UserID
		if err := s.st.Users.Replace(ctx, p.OrgID, &next); err != nil {
			return err
		}
		if err := s.st.Sessions.DeleteByUser(ctx, id); err != nil {
			return err
		}
		return s.st.Audit.Insert(ctx, tenantActor(p).entry(models.AuditPasswordReset, models.EntityUser, id,
			"password reset for "+cur.DisplayName, nil, nil, now))
	})
	if err != nil {
		return err
	}
	s.cache.InvalidateUser(id)
	return nil
}

// ChangeOwnPassword checks the current password, sets the new one and signs
// the user out of their other sessions.
func (s *UserService) ChangeOwnPassword(ctx context.Context, p *authz.Principal, in OwnPasswordInput) error {
	var revoked []models.ID
	err := s.db.WithTxn(ctx, func(ctx context.Context) error {
		cur, err := s.st.Users.ByID(ctx, p.OrgID, p.UserID)
		if err != nil {
			return err
		}
		if !auth.CheckPassword(cur.PasswordHash, in.CurrentPassword) {
			return apperr.Invalid(map[string]string{"currentPassword": "is incorrect"})
		}
		if in.NewPassword == in.CurrentPassword {
			return apperr.Invalid(map[string]string{"newPassword": "must differ from the current password"})
		}
		hash, err := auth.HashPassword(in.NewPassword)
		if err != nil {
			return apperr.Invalid(map[string]string{"newPassword": err.Error()})
		}
		now := s.now().UTC()
		next := *cur
		next.PasswordHash, next.UpdatedAt, next.UpdatedBy = hash, now, p.UserID
		if err := s.st.Users.Replace(ctx, p.OrgID, &next); err != nil {
			return err
		}
		if revoked, err = s.st.Sessions.DeleteOthers(ctx, p.UserID, p.SessionID); err != nil {
			return err
		}
		return s.st.Audit.Insert(ctx, tenantActor(p).entry(models.AuditPasswordChange, models.EntityUser, p.UserID,
			cur.DisplayName+" changed their password", nil, nil, now))
	})
	for _, sid := range revoked {
		s.cache.InvalidateSession(sid)
	}
	return err
}

func (s *UserService) load(ctx context.Context, orgID, id models.ID) (*models.Org, *models.User, map[models.ID]models.Role, error) {
	org, err := s.st.Orgs.ByID(ctx, orgID)
	if err != nil {
		return nil, nil, nil, err
	}
	u, err := s.st.Users.ByID(ctx, orgID, id)
	if errors.Is(err, store.ErrNotFound) {
		return nil, nil, nil, errUserNotFound
	}
	if err != nil {
		return nil, nil, nil, err
	}
	roles, err := s.roleMap(ctx, orgID)
	if err != nil {
		return nil, nil, nil, err
	}
	return org, u, roles, nil
}

// sameIDs reports whether a and b hold the same ids, in any order.
func sameIDs(a, b []models.ID) bool {
	if len(a) != len(b) {
		return false
	}
	for _, id := range a {
		if !slices.Contains(b, id) {
			return false
		}
	}
	return true
}

func listOrNone(names []string) string {
	if len(names) == 0 {
		return "none"
	}
	return strings.Join(names, ", ")
}
