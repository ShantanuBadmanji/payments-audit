// Package services holds business rules. Handlers decode and validate input,
// then call a service; services talk to the store and return *apperr.Error
// for anything the client should see.
package services

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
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

// refreshReuseGrace is how long after a rotation a replayed old refresh token
// is treated as a benign race (two tabs refreshing at once) rather than theft.
const refreshReuseGrace = 30 * time.Second

type SessionInvalidator interface {
	InvalidateSession(sid models.ID)
}

type AuthService struct {
	db         *db.DB
	st         *store.Store
	tokens     *auth.TokenIssuer
	refreshTTL time.Duration
	cache      SessionInvalidator
	now        func() time.Time
	// loginFails blocks an email address after repeated wrong passwords,
	// whichever addresses the attempts come from.
	loginFails *auth.Throttle
}

// Failed sign-ins allowed per email address before it is blocked for the
// rest of the window.
const (
	loginFailMax    = 10
	loginFailWindow = 15 * time.Minute
)

func NewAuthService(d *db.DB, st *store.Store, tokens *auth.TokenIssuer, refreshTTL time.Duration, cache SessionInvalidator) *AuthService {
	return &AuthService{db: d, st: st, tokens: tokens, refreshTTL: refreshTTL, cache: cache, now: time.Now,
		loginFails: auth.NewThrottle(loginFailMax, loginFailWindow)}
}

type SignupInput struct {
	OrgName     string `json:"orgName" validate:"required,min=2,max=100"`
	Currency    string `json:"currency" validate:"required,currency"`
	Timezone    string `json:"timezone" validate:"required,iana_tz"`
	DisplayName string `json:"displayName" validate:"required,max=100"`
	Email       string `json:"email" validate:"required,email,max=254"`
	Password    string `json:"password" validate:"required,min=10,max=72"`
}

func (in *SignupInput) Normalize() {
	in.OrgName = utils.CollapseSpaces(in.OrgName)
	in.Currency = strings.ToUpper(strings.TrimSpace(in.Currency))
	in.Timezone = strings.TrimSpace(in.Timezone)
	in.DisplayName = utils.CollapseSpaces(in.DisplayName)
	in.Email = utils.NormalizeEmail(in.Email)
}

type LoginInput struct {
	Email    string `json:"email" validate:"required,email,max=254"`
	Password string `json:"password" validate:"required,max=72"`
}

func (in *LoginInput) Normalize() { in.Email = utils.NormalizeEmail(in.Email) }

// ClientMeta is recorded on the session for the user's "active sessions" view.
type ClientMeta struct {
	UserAgent string
	IP        string
}

type Tokens struct {
	Access     string
	AccessExp  time.Time
	Refresh    string
	RefreshExp time.Time
}

// Profile is what the client needs about the signed-in user (GET /me).
type Profile struct {
	User        *models.User       `json:"user"`
	Org         *models.Org        `json:"org"`
	Permissions []authz.Permission `json:"permissions"`
	IsOwner     bool               `json:"isOwner"`
	SuperAdmin  bool               `json:"superAdmin"`
}

type AuthResult struct {
	Profile *Profile
	Tokens  Tokens
}

var (
	errInvalidCredentials = apperr.Unauthorized("invalid email or password")
	errSessionExpired     = apperr.Unauthorized("session expired, please sign in again")
)

// Signup creates an org, its system roles and its owner in one transaction,
// then signs the owner in.
func (s *AuthService) Signup(ctx context.Context, in SignupInput, meta ClientMeta) (*AuthResult, error) {
	hash, err := auth.HashPassword(in.Password)
	if err != nil {
		return nil, apperr.Invalid(map[string]string{"password": err.Error()})
	}
	now := s.now().UTC()
	orgID, userID := bson.NewObjectID(), bson.NewObjectID()

	roles := make([]models.Role, 0, 4)
	var adminRoleID models.ID
	for _, p := range authz.SystemPresets() {
		r := models.Role{
			ID: bson.NewObjectID(), OrgID: orgID, Name: p.Name, Description: p.Description,
			Permissions: permStrings(p.Permissions), System: true,
			CreatedAt: now, CreatedBy: userID, UpdatedAt: now, UpdatedBy: userID,
		}
		if p.Name == authz.RoleAdmin {
			adminRoleID = r.ID
		}
		roles = append(roles, r)
	}
	org := &models.Org{
		ID: orgID, Name: in.OrgName, Currency: in.Currency, Timezone: in.Timezone,
		OwnerID: userID, Status: models.OrgActive, CreatedAt: now, UpdatedAt: now, UpdatedBy: userID,
	}
	user := &models.User{
		ID: userID, OrgID: orgID, Email: in.Email, PasswordHash: hash, DisplayName: in.DisplayName,
		RoleIDs: []models.ID{adminRoleID}, CreatedAt: now, CreatedBy: userID, UpdatedAt: now, UpdatedBy: userID,
	}

	err = s.db.WithTxn(ctx, func(ctx context.Context) error {
		if err := s.st.Users.Insert(ctx, user); err != nil {
			return err
		}
		if err := s.st.Orgs.Insert(ctx, org); err != nil {
			return err
		}
		return s.st.Roles.InsertMany(ctx, orgID, roles)
	})
	if errors.Is(err, store.ErrDuplicate) {
		return nil, apperr.Conflict("an account with this email already exists")
	}
	if err != nil {
		return nil, err
	}

	tokens, err := s.startSession(ctx, user, meta)
	if err != nil {
		return nil, err
	}
	perms, isOwner := authz.Effective(user, org, roles)
	return &AuthResult{
		Profile: &Profile{User: user, Org: org, Permissions: perms.List(), IsOwner: isOwner},
		Tokens:  tokens,
	}, nil
}

func (s *AuthService) Login(ctx context.Context, in LoginInput, meta ClientMeta) (*AuthResult, error) {
	// Unknown addresses are counted too, so a block says nothing about
	// whether an account exists.
	if left, blocked := s.loginFails.Blocked(in.Email); blocked {
		mins := int(math.Ceil(left.Minutes()))
		return nil, apperr.New(http.StatusTooManyRequests,
			fmt.Sprintf("too many wrong passwords for this email: try again in %d %s", mins, plural(mins, "minute", "minutes")))
	}
	user, err := s.st.Users.ByEmailForLogin(ctx, in.Email)
	if errors.Is(err, store.ErrNotFound) {
		auth.CheckPassword("", in.Password) // equalize timing with the found case
		s.loginFails.Fail(in.Email)
		return nil, errInvalidCredentials
	}
	if err != nil {
		return nil, err
	}
	if !auth.CheckPassword(user.PasswordHash, in.Password) {
		s.loginFails.Fail(in.Email)
		return nil, errInvalidCredentials
	}
	s.loginFails.Reset(in.Email)
	if user.Disabled {
		return nil, apperr.Forbidden("your account is disabled")
	}
	profile, err := s.profileFor(ctx, user)
	if err != nil {
		return nil, err
	}
	tokens, err := s.startSession(ctx, user, meta)
	if err != nil {
		return nil, err
	}
	return &AuthResult{Profile: profile, Tokens: tokens}, nil
}

// Refresh rotates a refresh token and issues a new access token. Replaying an
// already-rotated token outside the grace window revokes the whole session,
// since it means the token was copied.
func (s *AuthService) Refresh(ctx context.Context, rawRefresh string) (*AuthResult, error) {
	if rawRefresh == "" {
		return nil, errSessionExpired
	}
	now := s.now().UTC()
	hash := auth.HashToken(rawRefresh)
	sess, err := s.st.Sessions.ByTokenHash(ctx, hash)
	if errors.Is(err, store.ErrNotFound) {
		if prev, perr := s.st.Sessions.ByPrevTokenHash(ctx, hash); perr == nil {
			if now.Sub(prev.RotatedAt) > refreshReuseGrace {
				slog.WarnContext(ctx, "refresh token reuse detected; revoking session",
					"session", prev.ID.Hex(), "user", prev.UserID.Hex())
				_ = s.st.Sessions.Delete(ctx, prev.ID)
				s.cache.InvalidateSession(prev.ID)
			}
		}
		return nil, errSessionExpired
	}
	if err != nil {
		return nil, err
	}
	if !now.Before(sess.ExpiresAt) {
		_ = s.st.Sessions.Delete(ctx, sess.ID)
		return nil, errSessionExpired
	}

	user, err := s.loadSessionUser(ctx, sess)
	if err != nil {
		return nil, err
	}
	if user.Disabled {
		_ = s.st.Sessions.Delete(ctx, sess.ID)
		return nil, apperr.Forbidden("your account is disabled")
	}
	profile, err := s.profileFor(ctx, user)
	if err != nil {
		return nil, err
	}

	newRaw, newHash := auth.NewRefreshToken()
	newExp := now.Add(s.refreshTTL)
	ok, err := s.st.Sessions.Rotate(ctx, sess.ID, hash, newHash, newExp, now)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errSessionExpired // lost a race with a concurrent refresh
	}
	access, accessExp, err := s.issueAccess(user, sess.ID)
	if err != nil {
		return nil, err
	}
	return &AuthResult{Profile: profile, Tokens: Tokens{
		Access: access, AccessExp: accessExp, Refresh: newRaw, RefreshExp: newExp,
	}}, nil
}

// Logout revokes the session identified by the refresh token, if any.
func (s *AuthService) Logout(ctx context.Context, rawRefresh string) error {
	if rawRefresh == "" {
		return nil
	}
	sess, err := s.st.Sessions.ByTokenHash(ctx, auth.HashToken(rawRefresh))
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	s.cache.InvalidateSession(sess.ID)
	return s.st.Sessions.Delete(ctx, sess.ID)
}

// Profile loads fresh profile data for an authenticated principal.
func (s *AuthService) Profile(ctx context.Context, p *authz.Principal) (*Profile, error) {
	var user *models.User
	var err error
	if p.SuperAdmin {
		user, err = s.st.Users.SuperAdminByID(ctx, p.UserID)
	} else {
		user, err = s.st.Users.ByID(ctx, p.OrgID, p.UserID)
	}
	if errors.Is(err, store.ErrNotFound) {
		return nil, errSessionExpired
	}
	if err != nil {
		return nil, err
	}
	return s.profileFor(ctx, user)
}

// profileFor builds a profile and enforces org status. It is the single place
// login, refresh and /me derive permissions from.
func (s *AuthService) profileFor(ctx context.Context, user *models.User) (*Profile, error) {
	if user.SuperAdmin {
		return &Profile{User: user, Permissions: []authz.Permission{}, SuperAdmin: true}, nil
	}
	org, err := s.st.Orgs.ByID(ctx, user.OrgID)
	if err != nil {
		return nil, err
	}
	if org.Status == models.OrgSuspended {
		return nil, apperr.Forbidden("your organization is suspended")
	}
	roles, err := s.st.Roles.ByIDs(ctx, org.ID, user.RoleIDs)
	if err != nil {
		return nil, err
	}
	perms, isOwner := authz.Effective(user, org, roles)
	return &Profile{User: user, Org: org, Permissions: perms.List(), IsOwner: isOwner}, nil
}

func (s *AuthService) loadSessionUser(ctx context.Context, sess *models.Session) (*models.User, error) {
	var u *models.User
	var err error
	if sess.OrgID.IsZero() {
		u, err = s.st.Users.SuperAdminByID(ctx, sess.UserID)
	} else {
		u, err = s.st.Users.ByID(ctx, sess.OrgID, sess.UserID)
	}
	if errors.Is(err, store.ErrNotFound) {
		_ = s.st.Sessions.Delete(ctx, sess.ID)
		return nil, errSessionExpired
	}
	return u, err
}

func (s *AuthService) startSession(ctx context.Context, user *models.User, meta ClientMeta) (Tokens, error) {
	now := s.now().UTC()
	raw, hash := auth.NewRefreshToken()
	sess := &models.Session{
		ID: bson.NewObjectID(), UserID: user.ID, OrgID: user.OrgID, TokenHash: hash,
		ExpiresAt: now.Add(s.refreshTTL), CreatedAt: now,
		UserAgent: truncate(meta.UserAgent, 256), IP: truncate(meta.IP, 64),
	}
	if err := s.st.Sessions.Insert(ctx, sess); err != nil {
		return Tokens{}, err
	}
	access, accessExp, err := s.issueAccess(user, sess.ID)
	if err != nil {
		return Tokens{}, err
	}
	return Tokens{Access: access, AccessExp: accessExp, Refresh: raw, RefreshExp: sess.ExpiresAt}, nil
}

func (s *AuthService) issueAccess(user *models.User, sid models.ID) (string, time.Time, error) {
	orgID := ""
	if !user.OrgID.IsZero() {
		orgID = user.OrgID.Hex()
	}
	return s.tokens.Issue(user.ID.Hex(), orgID, sid.Hex(), user.SuperAdmin)
}

func permStrings(ps []authz.Permission) []string {
	out := make([]string, len(ps))
	for i, p := range ps {
		out[i] = string(p)
	}
	return out
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
