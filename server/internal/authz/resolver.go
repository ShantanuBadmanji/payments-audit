package authz

import (
	"context"
	"errors"
	"sync"
	"time"

	"pams/internal/apperr"
	"pams/internal/auth"
	"pams/internal/models"
	"pams/internal/store"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// Loader fetches what the resolver needs. Methods return store.ErrNotFound
// when a document does not exist.
type Loader interface {
	Session(ctx context.Context, id models.ID) (*models.Session, error)
	User(ctx context.Context, orgID, id models.ID) (*models.User, error)
	SuperAdmin(ctx context.Context, id models.ID) (*models.User, error)
	Org(ctx context.Context, id models.ID) (*models.Org, error)
	Roles(ctx context.Context, orgID models.ID, ids []models.ID) ([]models.Role, error)
}

var (
	errSessionInvalid = apperr.Unauthorized("session expired, please sign in again")
	errDisabled       = apperr.Forbidden("your account is disabled")
	errOrgSuspended   = apperr.Forbidden("your organization is suspended")
)

type cacheEntry struct {
	p       *Principal
	expires time.Time
}

// Resolver turns verified token claims into a Principal by loading the
// session, user, org and roles. Results are cached per session for a short
// TTL; writes to users, roles or sessions must call the Invalidate methods so
// that changes apply immediately on this instance (and within TTL elsewhere).
type Resolver struct {
	loader Loader
	ttl    time.Duration
	now    func() time.Time

	mu    sync.Mutex
	cache map[models.ID]cacheEntry // keyed by session ID
}

func NewResolver(loader Loader, ttl time.Duration) *Resolver {
	return &Resolver{loader: loader, ttl: ttl, now: time.Now, cache: map[models.ID]cacheEntry{}}
}

func (r *Resolver) Resolve(ctx context.Context, c *auth.Claims) (*Principal, error) {
	userID, err1 := bson.ObjectIDFromHex(c.Subject)
	sid, err2 := bson.ObjectIDFromHex(c.SessionID)
	if err1 != nil || err2 != nil {
		return nil, errSessionInvalid
	}
	var orgID models.ID
	if !c.SuperAdmin {
		if orgID, err1 = bson.ObjectIDFromHex(c.OrgID); err1 != nil {
			return nil, errSessionInvalid
		}
	}

	now := r.now()
	r.mu.Lock()
	if e, ok := r.cache[sid]; ok && now.Before(e.expires) {
		r.mu.Unlock()
		if e.p.UserID != userID || e.p.OrgID != orgID {
			return nil, errSessionInvalid
		}
		return e.p, nil
	}
	r.mu.Unlock()

	p, err := r.load(ctx, userID, orgID, sid, c.SuperAdmin, now)
	if err != nil {
		return nil, err
	}
	r.mu.Lock()
	r.cache[sid] = cacheEntry{p: p, expires: now.Add(r.ttl)}
	r.mu.Unlock()
	return p, nil
}

func (r *Resolver) load(ctx context.Context, userID, orgID, sid models.ID, superAdmin bool, now time.Time) (*Principal, error) {
	sess, err := r.loader.Session(ctx, sid)
	if err != nil {
		return nil, notFoundAs(err, errSessionInvalid)
	}
	if sess.UserID != userID || sess.OrgID != orgID || !now.Before(sess.ExpiresAt) {
		return nil, errSessionInvalid
	}

	if superAdmin {
		u, err := r.loader.SuperAdmin(ctx, userID)
		if err != nil {
			return nil, notFoundAs(err, errSessionInvalid)
		}
		if u.Disabled {
			return nil, errDisabled
		}
		return &Principal{UserID: u.ID, Name: u.DisplayName, SessionID: sid, SuperAdmin: true, Perms: Set{}}, nil
	}

	u, err := r.loader.User(ctx, orgID, userID)
	if err != nil {
		return nil, notFoundAs(err, errSessionInvalid)
	}
	if u.Disabled {
		return nil, errDisabled
	}
	org, err := r.loader.Org(ctx, orgID)
	if err != nil {
		return nil, notFoundAs(err, errSessionInvalid)
	}
	if org.Status == models.OrgSuspended {
		return nil, errOrgSuspended
	}
	roles, err := r.loader.Roles(ctx, orgID, u.RoleIDs)
	if err != nil {
		return nil, err
	}
	perms, isOwner := Effective(u, org, roles)
	return &Principal{UserID: u.ID, Name: u.DisplayName, OrgID: orgID, SessionID: sid, IsOwner: isOwner, Perms: perms}, nil
}

func notFoundAs(err error, as error) error {
	if errors.Is(err, store.ErrNotFound) {
		return as
	}
	return err
}

// InvalidateSession drops the cached principal for one session (logout).
func (r *Resolver) InvalidateSession(sid models.ID) {
	r.mu.Lock()
	delete(r.cache, sid)
	r.mu.Unlock()
}

// InvalidateUser drops every cached session of a user (role change, disable).
func (r *Resolver) InvalidateUser(userID models.ID) {
	r.mu.Lock()
	for k, e := range r.cache {
		if e.p.UserID == userID {
			delete(r.cache, k)
		}
	}
	r.mu.Unlock()
}

// InvalidateOrg drops every cached session in an org (role edits, ownership
// transfer, suspension).
func (r *Resolver) InvalidateOrg(orgID models.ID) {
	r.mu.Lock()
	for k, e := range r.cache {
		if e.p.OrgID == orgID {
			delete(r.cache, k)
		}
	}
	r.mu.Unlock()
}

// Sweep removes expired entries. Call periodically to bound memory.
func (r *Resolver) Sweep() {
	now := r.now()
	r.mu.Lock()
	for k, e := range r.cache {
		if !now.Before(e.expires) {
			delete(r.cache, k)
		}
	}
	r.mu.Unlock()
}
