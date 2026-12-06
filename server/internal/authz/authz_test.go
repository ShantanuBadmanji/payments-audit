package authz

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"pams/internal/apperr"
	"pams/internal/auth"
	"pams/internal/models"
	"pams/internal/store"
)

func TestPresetsUseKnownPermissions(t *testing.T) {
	seen := map[string]bool{}
	for _, p := range SystemPresets() {
		if seen[p.Name] {
			t.Fatalf("duplicate preset %s", p.Name)
		}
		seen[p.Name] = true
		for _, perm := range p.Permissions {
			if !IsValid(string(perm)) {
				t.Errorf("%s has unknown permission %s", p.Name, perm)
			}
		}
		if !slices.Contains(p.Permissions, OrgRead) {
			t.Errorf("%s must include org:read (UI needs currency/timezone)", p.Name)
		}
	}
}

func TestPresetMatrix(t *testing.T) {
	perms := map[string]Set{}
	for _, p := range SystemPresets() {
		perms[p.Name] = NewSet(p.Permissions...)
	}
	cases := []struct {
		role string
		perm Permission
		want bool
	}{
		{RoleAdmin, UsersManage, true},
		{RoleManager, ItemsDelete, true},
		{RoleManager, UsersManage, false},
		{RoleManager, RolesManage, false},
		{RoleManager, OrgUpdate, false},
		{RoleCashier, TransactionsCreate, true},
		{RoleCashier, TransactionsFulfill, true},
		{RoleCashier, CustomersCreate, true},
		{RoleCashier, CustomersUpdate, false},
		{RoleCashier, ItemsDelete, false},
		{RoleCashier, TransactionsEdit, false},
		{RoleCashier, ReportsRead, false},
		{RoleCashier, TransactionsServe, true},
		{RoleCashier, TransactionsSettle, true},
		{RoleCashier, CustomersCredit, false},
		{RoleManager, CustomersCredit, true},
		{RoleServer, TransactionsServe, true},
		{RoleServer, TransactionsSettle, false},
		{RoleServer, TransactionsFulfill, false},
		{RoleServer, TransactionsCreate, false},
		{RoleServer, TransactionsEdit, false},
		{RoleAuditor, ReportsRead, true},
		{RoleAuditor, AuditRead, true},
		{RoleAuditor, TransactionsCreate, false},
		{RoleAuditor, ItemsWrite, false},
	}
	for _, c := range cases {
		if got := perms[c.role].Has(c.perm); got != c.want {
			t.Errorf("%s has %s = %v, want %v", c.role, c.perm, got, c.want)
		}
	}
}

func TestEffective(t *testing.T) {
	orgID, otherOrg := bson.NewObjectID(), bson.NewObjectID()
	r1 := models.Role{ID: bson.NewObjectID(), OrgID: orgID, Permissions: []string{"items:read", "bogus:perm"}}
	r2 := models.Role{ID: bson.NewObjectID(), OrgID: orgID, Permissions: []string{"items:write"}}
	foreign := models.Role{ID: bson.NewObjectID(), OrgID: otherOrg, Permissions: []string{"users:manage"}}
	unassigned := models.Role{ID: bson.NewObjectID(), OrgID: orgID, Permissions: []string{"audit:read"}}
	u := &models.User{ID: bson.NewObjectID(), OrgID: orgID, RoleIDs: []models.ID{r1.ID, r2.ID, foreign.ID}}
	org := &models.Org{ID: orgID, OwnerID: bson.NewObjectID()}

	perms, owner := Effective(u, org, []models.Role{r1, r2, foreign, unassigned})
	if owner {
		t.Fatal("not owner")
	}
	if got := perms.List(); !slices.Equal(got, []Permission{ItemsRead, ItemsWrite}) {
		t.Fatalf("union = %v", got)
	}

	org.OwnerID = u.ID
	perms, owner = Effective(u, org, nil)
	if !owner || len(perms) != len(All()) {
		t.Fatal("owner must hold every permission")
	}
}

func TestCheckGrant(t *testing.T) {
	actor := &Principal{Perms: NewSet(ItemsRead, ItemsWrite, RolesManage)}
	if err := CheckGrant(actor, []Permission{ItemsRead}); err != nil {
		t.Fatal(err)
	}
	err := CheckGrant(actor, []Permission{ItemsRead, UsersManage})
	if ae, ok := apperr.As(err); !ok || ae.Status != http.StatusForbidden {
		t.Fatalf("want 403, got %v", err)
	}
	if _, err := ParsePermissions([]string{"items:read", "nope"}); err == nil {
		t.Fatal("unknown permission accepted")
	}
}

// ---- resolver ----

type fakeLoader struct {
	sess  map[models.ID]*models.Session
	users map[models.ID]*models.User
	orgs  map[models.ID]*models.Org
	roles []models.Role
	calls int
}

func (f *fakeLoader) Session(_ context.Context, id models.ID) (*models.Session, error) {
	f.calls++
	if s, ok := f.sess[id]; ok {
		return s, nil
	}
	return nil, store.ErrNotFound
}
func (f *fakeLoader) User(_ context.Context, orgID, id models.ID) (*models.User, error) {
	if u, ok := f.users[id]; ok && u.OrgID == orgID {
		return u, nil
	}
	return nil, store.ErrNotFound
}
func (f *fakeLoader) SuperAdmin(_ context.Context, id models.ID) (*models.User, error) {
	if u, ok := f.users[id]; ok && u.SuperAdmin {
		return u, nil
	}
	return nil, store.ErrNotFound
}
func (f *fakeLoader) Org(_ context.Context, id models.ID) (*models.Org, error) {
	if o, ok := f.orgs[id]; ok {
		return o, nil
	}
	return nil, store.ErrNotFound
}
func (f *fakeLoader) Roles(_ context.Context, orgID models.ID, ids []models.ID) ([]models.Role, error) {
	var out []models.Role
	for _, r := range f.roles {
		if r.OrgID == orgID && slices.Contains(ids, r.ID) {
			out = append(out, r)
		}
	}
	return out, nil
}

type fixture struct {
	loader *fakeLoader
	res    *Resolver
	user   *models.User
	org    *models.Org
	sid    models.ID
}

func newFixture() *fixture {
	orgID, userID, sid := bson.NewObjectID(), bson.NewObjectID(), bson.NewObjectID()
	role := models.Role{ID: bson.NewObjectID(), OrgID: orgID, Permissions: []string{"items:read"}}
	user := &models.User{ID: userID, OrgID: orgID, RoleIDs: []models.ID{role.ID}}
	org := &models.Org{ID: orgID, OwnerID: bson.NewObjectID(), Status: models.OrgActive}
	l := &fakeLoader{
		sess:  map[models.ID]*models.Session{sid: {ID: sid, UserID: userID, OrgID: orgID, ExpiresAt: time.Now().Add(time.Hour)}},
		users: map[models.ID]*models.User{userID: user},
		orgs:  map[models.ID]*models.Org{orgID: org},
		roles: []models.Role{role},
	}
	return &fixture{loader: l, res: NewResolver(l, time.Minute), user: user, org: org, sid: sid}
}

func (f *fixture) claims() *auth.Claims {
	c := &auth.Claims{OrgID: f.org.ID.Hex(), SessionID: f.sid.Hex()}
	c.Subject = f.user.ID.Hex()
	return c
}

func statusOf(err error) int {
	if ae, ok := apperr.As(err); ok {
		return ae.Status
	}
	return 500
}

func TestResolverHappyPathAndCache(t *testing.T) {
	f := newFixture()
	p, err := f.res.Resolve(context.Background(), f.claims())
	if err != nil {
		t.Fatal(err)
	}
	if !p.Can(ItemsRead) || p.Can(ItemsWrite) || p.IsOwner {
		t.Fatalf("bad principal %+v", p)
	}
	if _, err := f.res.Resolve(context.Background(), f.claims()); err != nil {
		t.Fatal(err)
	}
	if f.loader.calls != 1 {
		t.Fatalf("expected cached second resolve, loader calls = %d", f.loader.calls)
	}

	// Role change becomes visible after invalidation.
	f.loader.roles[0].Permissions = []string{"items:read", "items:write"}
	f.res.InvalidateUser(f.user.ID)
	p, _ = f.res.Resolve(context.Background(), f.claims())
	if !p.Can(ItemsWrite) {
		t.Fatal("invalidation did not refresh permissions")
	}
}

func TestResolverRejections(t *testing.T) {
	ctx := context.Background()

	f := newFixture()
	f.user.Disabled = true
	if _, err := f.res.Resolve(ctx, f.claims()); statusOf(err) != 403 {
		t.Errorf("disabled user: want 403, got %v", err)
	}

	f = newFixture()
	f.org.Status = models.OrgSuspended
	if _, err := f.res.Resolve(ctx, f.claims()); statusOf(err) != 403 {
		t.Errorf("suspended org: want 403, got %v", err)
	}

	f = newFixture()
	delete(f.loader.sess, f.sid) // logged out
	if _, err := f.res.Resolve(ctx, f.claims()); statusOf(err) != 401 {
		t.Errorf("revoked session: want 401, got %v", err)
	}

	f = newFixture()
	c := f.claims()
	c.OrgID = bson.NewObjectID().Hex() // token claims another org
	if _, err := f.res.Resolve(ctx, c); statusOf(err) != 401 {
		t.Errorf("org mismatch: want 401, got %v", err)
	}

	f = newFixture()
	f.loader.sess[f.sid].ExpiresAt = time.Now().Add(-time.Second)
	if _, err := f.res.Resolve(ctx, f.claims()); statusOf(err) != 401 {
		t.Errorf("expired session: want 401, got %v", err)
	}
}

func TestResolverOwner(t *testing.T) {
	f := newFixture()
	f.org.OwnerID = f.user.ID
	p, err := f.res.Resolve(context.Background(), f.claims())
	if err != nil {
		t.Fatal(err)
	}
	if !p.IsOwner || !p.Can(UsersManage) {
		t.Fatal("owner must have all permissions")
	}
}

func TestMiddleware(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) })
	run := func(h http.Handler, p *Principal) int {
		req := httptest.NewRequest("GET", "/", nil)
		if p != nil {
			req = req.WithContext(WithPrincipal(req.Context(), p))
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}
	tenant := &Principal{OrgID: bson.NewObjectID(), Perms: NewSet(ItemsRead)}
	super := &Principal{SuperAdmin: true, Perms: Set{}}

	if c := run(Require(ItemsRead)(ok), tenant); c != 204 {
		t.Errorf("Require allowed: %d", c)
	}
	if c := run(Require(ItemsRead, ItemsWrite)(ok), tenant); c != 403 {
		t.Errorf("Require missing perm: %d", c)
	}
	if c := run(Require(ItemsRead)(ok), nil); c != 401 {
		t.Errorf("Require unauthenticated: %d", c)
	}
	if c := run(RequireTenant(ok), super); c != 403 {
		t.Errorf("super admin on tenant route: %d", c)
	}
	if c := run(RequireTenant(ok), tenant); c != 204 {
		t.Errorf("tenant on tenant route: %d", c)
	}
	if c := run(RequireSuperAdmin(ok), tenant); c != 403 {
		t.Errorf("tenant on platform route: %d", c)
	}
	if c := run(RequireSuperAdmin(ok), super); c != 204 {
		t.Errorf("super admin on platform route: %d", c)
	}
}
