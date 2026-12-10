package router

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"pams/internal/auth"
	"pams/internal/models"
)

func (e testEnv) login(email, password string) resp {
	e.c.t.Helper()
	return e.c.do("POST", "/api/v1/auth/login", fmt.Sprintf(`{"email":%q,"password":%q}`, email, password), nil)
}

func access(r resp) cookies { return cookies{auth.AccessCookie: r.cookies[auth.AccessCookie]} }

// roleID returns the id of the role named name from GET /roles.
func (e testEnv) roleID(who cookies, name string) string {
	e.c.t.Helper()
	for _, r := range e.expect(200, "GET", "/api/v1/roles", "", who).body["items"].([]any) {
		if m := r.(map[string]any); m["name"] == name {
			return m["id"].(string)
		}
	}
	e.c.t.Fatalf("no role %q", name)
	return ""
}

func perms(r resp) []string {
	var out []string
	for _, p := range r.body["permissions"].([]any) {
		out = append(out, p.(string))
	}
	return out
}

func TestUsersIntegration(t *testing.T) {
	e := newIntegrationEnv(t)
	owner, orgA := e.signupOrg("owner@users.test")
	manager := e.addStaff(orgA, "Manager", "manager@users.test")
	cashierRole := e.roleID(owner, "Cashier")

	// Create a cashier with a first password.
	r := e.expect(201, "POST", "/api/v1/users", fmt.Sprintf(
		`{"displayName":"  Cass   Cashier ","email":"Cass@Users.test","password":"firstpass12","roleIds":[%q]}`, cashierRole), owner)
	cass := str(r.body, "id")
	if r.body["displayName"] != "Cass Cashier" || r.body["email"] != "cass@users.test" || r.body["isOwner"] != false {
		t.Fatalf("created user: %v", r.body)
	}
	if _, ok := r.body["passwordHash"]; ok {
		t.Fatal("password hash in response")
	}
	cassSession := access(e.expect(200, "POST", "/api/v1/auth/login", `{"email":"cass@users.test","password":"firstpass12"}`, nil))
	if got := perms(e.expect(200, "GET", "/api/v1/me", "", cassSession)); !slices.Contains(got, "transactions:create") || slices.Contains(got, "users:read") {
		t.Fatalf("cashier perms: %v", got)
	}

	// Validation and conflicts.
	if r := e.expect(409, "POST", "/api/v1/users", `{"displayName":"X","email":"cass@users.test","password":"firstpass12"}`, owner); str(r.body, "fields", "email") == "" {
		t.Errorf("duplicate email: %v", r.body)
	}
	if r := e.expect(400, "POST", "/api/v1/users", fmt.Sprintf(`{"displayName":"X","email":"x@users.test","password":"firstpass12","roleIds":[%q]}`, bson.NewObjectID().Hex()), owner); str(r.body, "fields", "roleIds") == "" {
		t.Errorf("unknown role: %v", r.body)
	}
	if r := e.expect(400, "POST", "/api/v1/users", `{"displayName":"","email":"nope","password":"short"}`, owner); len(r.body["fields"].(map[string]any)) != 3 {
		t.Errorf("field errors: %v", r.body)
	}

	// The list marks the owner; reading needs users:read, changing needs users:manage.
	list := e.expect(200, "GET", "/api/v1/users", "", manager)
	var ownerID string
	for _, u := range list.body["items"].([]any) {
		if m := u.(map[string]any); m["isOwner"] == true {
			ownerID = m["id"].(string)
		}
	}
	if ownerID == "" || len(list.body["items"].([]any)) != 3 {
		t.Fatalf("users list: %v", list.body)
	}
	e.expect(403, "POST", "/api/v1/users", `{"displayName":"X","email":"x@users.test","password":"firstpass12"}`, manager)
	e.expect(403, "GET", "/api/v1/users", "", cassSession)

	// Lockout guards.
	e.expect(403, "PATCH", "/api/v1/users/"+ownerID, `{"disabled":true}`, owner)
	e.expect(403, "PATCH", "/api/v1/users/"+ownerID, `{"roleIds":[]}`, owner)
	if r := e.expect(200, "PATCH", "/api/v1/users/"+ownerID, `{"displayName":"Olive Owner"}`, owner); r.body["displayName"] != "Olive Owner" {
		t.Errorf("rename self: %v", r.body)
	}

	// A staff admin with users:manage can't hand out more than they hold,
	// nor touch anyone who can do more than they can.
	staffRole := str(e.expect(201, "POST", "/api/v1/roles", `{"name":"Staff admin","permissions":["users:read","users:manage","transactions:read","transactions:create","transactions:fulfill","transactions:serve","transactions:settle","customers:read","customers:create","customers:update","items:read","org:read"]}`, owner).body, "id")
	r = e.expect(201, "POST", "/api/v1/users", fmt.Sprintf(`{"displayName":"Sam Staff","email":"sam@users.test","password":"firstpass12","roleIds":[%q]}`, staffRole), owner)
	sam := access(e.login("sam@users.test", "firstpass12"))
	if r := e.expect(403, "POST", "/api/v1/users", fmt.Sprintf(`{"displayName":"Eve","email":"eve@users.test","password":"firstpass12","roleIds":[%q]}`, e.roleID(owner, "Admin")), sam); !strings.Contains(str(r.body, "error"), "users:") && !strings.Contains(str(r.body, "error"), "permissions you do not hold") {
		t.Errorf("escalation message: %v", r.body)
	}
	e.expect(201, "POST", "/api/v1/users", fmt.Sprintf(`{"displayName":"Cal","email":"cal@users.test","password":"firstpass12","roleIds":[%q]}`, cashierRole), sam)
	managerID := ""
	for _, u := range list.body["items"].([]any) {
		if m := u.(map[string]any); m["email"] == "manager@users.test" {
			managerID = m["id"].(string)
		}
	}
	if r := e.expect(403, "PATCH", "/api/v1/users/"+managerID, `{"disabled":true}`, sam); !strings.Contains(str(r.body, "error"), "permissions you don't hold") {
		t.Errorf("manage guard: %v", r.body)
	}
	e.expect(403, "PATCH", "/api/v1/users/"+ownerID, `{"displayName":"Hijacked"}`, sam)

	// Disabling signs the user out at once; enabling lets them back in.
	if r := e.expect(200, "DELETE", "/api/v1/users/"+cass, "", sam); r.body["disabled"] != true {
		t.Fatalf("disable: %v", r.body)
	}
	if r := e.c.do("GET", "/api/v1/me", "", cassSession); r.code != 401 && r.code != 403 {
		t.Fatalf("disabled user's session still works: %d", r.code)
	}
	if r := e.login("cass@users.test", "firstpass12"); r.code != 403 {
		t.Fatalf("disabled login: %d", r.code)
	}
	e.expect(200, "PATCH", "/api/v1/users/"+cass, `{"disabled":false}`, owner)
	cassSession = access(e.expect(200, "POST", "/api/v1/auth/login", `{"email":"cass@users.test","password":"firstpass12"}`, nil))

	// Role changes apply on the next request.
	e.expect(200, "PATCH", "/api/v1/users/"+cass, fmt.Sprintf(`{"roleIds":[%q,%q]}`, cashierRole, e.roleID(owner, "Auditor")), owner)
	if got := perms(e.expect(200, "GET", "/api/v1/me", "", cassSession)); !slices.Contains(got, "reports:read") {
		t.Fatalf("role change not applied: %v", got)
	}

	// Password resets sign the user out; nobody resets the owner's password.
	e.expect(400, "POST", "/api/v1/users/"+cass+"/password", `{"password":"short"}`, owner)
	e.expect(204, "POST", "/api/v1/users/"+cass+"/password", `{"password":"resetpass12"}`, owner)
	if r := e.c.do("GET", "/api/v1/me", "", cassSession); r.code != 401 {
		t.Fatalf("session survived a reset: %d", r.code)
	}
	if e.login("cass@users.test", "firstpass12").code != 401 || e.login("cass@users.test", "resetpass12").code != 200 {
		t.Fatal("reset password not in effect")
	}
	admin := e.addStaff(orgA, "Admin", "admin@users.test")
	e.expect(403, "POST", "/api/v1/users/"+ownerID+"/password", `{"password":"takeover123"}`, admin)
	e.expect(403, "POST", "/api/v1/users/"+ownerID+"/password", `{"password":"takeover123"}`, owner) // own: use /me/password

	// Changing your own password keeps this session and ends the others.
	other := access(e.login("cass@users.test", "resetpass12"))
	current := access(e.login("cass@users.test", "resetpass12"))
	if r := e.expect(400, "POST", "/api/v1/me/password", `{"currentPassword":"wrong-pass","newPassword":"mynewpass12"}`, current); str(r.body, "fields", "currentPassword") == "" {
		t.Errorf("wrong current password: %v", r.body)
	}
	e.expect(400, "POST", "/api/v1/me/password", `{"currentPassword":"resetpass12","newPassword":"resetpass12"}`, current)
	e.expect(204, "POST", "/api/v1/me/password", `{"currentPassword":"resetpass12","newPassword":"mynewpass12"}`, current)
	e.expect(200, "GET", "/api/v1/me", "", current)
	if r := e.c.do("GET", "/api/v1/me", "", other); r.code != 401 {
		t.Errorf("other session survived: %d", r.code)
	}

	// Other orgs' users are invisible.
	ownerB, _ := e.signupOrg("owner@users-b.test")
	e.expect(404, "PATCH", "/api/v1/users/"+cass, `{"displayName":"X"}`, ownerB)
	e.expect(404, "POST", "/api/v1/users/"+cass+"/password", `{"password":"resetpass12"}`, ownerB)
	e.expect(400, "PATCH", "/api/v1/users/"+cass, fmt.Sprintf(`{"roleIds":[%q]}`, e.roleID(ownerB, "Admin")), owner)
}

func TestRolesIntegration(t *testing.T) {
	e := newIntegrationEnv(t)
	owner, orgA := e.signupOrg("owner@roles.test")
	manager := e.addStaff(orgA, "Manager", "manager@roles.test")

	r := e.expect(201, "POST", "/api/v1/roles", `{"name":" Senior  cashier ","description":"Cashier who can fix sales","permissions":["transactions:read","transactions:create","transactions:edit","transactions:edit"]}`, owner)
	senior := str(r.body, "id")
	if r.body["name"] != "Senior cashier" || len(r.body["permissions"].([]any)) != 3 || r.body["system"] != false {
		t.Fatalf("created role: %v", r.body)
	}
	if got := names(e.expect(200, "GET", "/api/v1/roles", "", owner), "name"); !slices.Equal(got, []string{"Admin", "Manager", "Cashier", "Server", "Auditor", "Senior cashier"}) {
		t.Errorf("role order: %v", got)
	}
	if r := e.expect(409, "POST", "/api/v1/roles", `{"name":"senior CASHIER","permissions":["items:read"]}`, owner); str(r.body, "fields", "name") == "" {
		t.Errorf("case-insensitive name clash: %v", r.body)
	}
	if r := e.expect(400, "POST", "/api/v1/roles", `{"name":"X","permissions":["items:fly"]}`, owner); str(r.body, "fields", "permissions") == "" {
		t.Errorf("unknown permission: %v", r.body)
	}
	e.expect(400, "POST", "/api/v1/roles", `{"name":"X","permissions":[]}`, owner)
	e.expect(403, "PATCH", "/api/v1/roles/"+e.roleID(owner, "Cashier"), `{"name":"Till"}`, owner)
	e.expect(403, "DELETE", "/api/v1/roles/"+e.roleID(owner, "Auditor"), "", owner)
	// Managers can read role names (to see who has what) but not manage roles.
	e.expect(200, "GET", "/api/v1/roles", "", manager)
	e.expect(403, "POST", "/api/v1/roles", `{"name":"Y","permissions":["items:read"]}`, manager)

	// A role manager can't grant, or edit a role holding, what they lack.
	rm := str(e.expect(201, "POST", "/api/v1/roles", `{"name":"Role manager","permissions":["roles:manage","users:read","items:read","transactions:read","transactions:create"]}`, owner).body, "id")
	hash, _ := auth.HashPassword("supersecret1")
	orgID, _ := bson.ObjectIDFromHex(orgA)
	rmID, _ := bson.ObjectIDFromHex(rm)
	now := time.Now().UTC()
	if err := e.st.Users.Insert(context.Background(), &models.User{ID: bson.NewObjectID(), OrgID: orgID, Email: "rm@roles.test",
		PasswordHash: hash, DisplayName: "Rita", RoleIDs: []models.ID{rmID}, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	rita := access(e.login("rm@roles.test", "supersecret1"))
	e.expect(403, "POST", "/api/v1/roles", `{"name":"Mega","permissions":["users:manage"]}`, rita)
	e.expect(403, "PATCH", "/api/v1/roles/"+senior, `{"description":"mine now"}`, rita) // holds transactions:edit
	e.expect(201, "POST", "/api/v1/roles", `{"name":"Stock viewer","permissions":["items:read"]}`, rita)

	// Editing a role changes its holders' permissions at once.
	r = e.expect(201, "POST", "/api/v1/users", fmt.Sprintf(`{"displayName":"Sid","email":"sid@roles.test","password":"firstpass12","roleIds":[%q]}`, senior), owner)
	sid := access(e.login("sid@roles.test", "firstpass12"))
	if got := perms(e.expect(200, "GET", "/api/v1/me", "", sid)); !slices.Contains(got, "transactions:edit") {
		t.Fatalf("before edit: %v", got)
	}
	r = e.expect(200, "PATCH", "/api/v1/roles/"+senior, `{"permissions":["transactions:read","transactions:create","transactions:deprecate"]}`, owner)
	if r.body["userCount"] != float64(1) {
		t.Errorf("userCount: %v", r.body)
	}
	if got := perms(e.expect(200, "GET", "/api/v1/me", "", sid)); slices.Contains(got, "transactions:edit") || !slices.Contains(got, "transactions:deprecate") {
		t.Fatalf("after edit: %v", got)
	}

	// Roles in use can't be deleted.
	if r := e.expect(409, "DELETE", "/api/v1/roles/"+senior, "", owner); !strings.Contains(str(r.body, "error"), "1 user") {
		t.Errorf("in use: %v", r.body)
	}
	e.expect(204, "DELETE", "/api/v1/roles/"+e.roleID(owner, "Stock viewer"), "", owner)

	// The activity log tells the story, with the changed permissions spelled out.
	entries := e.expect(200, "GET", "/api/v1/audit?entity=role", "", owner).body["items"].([]any)
	if len(entries) != 5 { // 3 creates, an edit and a delete
		t.Fatalf("role audit entries: %d", len(entries))
	}
	var edit map[string]any
	for _, x := range entries {
		if m := x.(map[string]any); m["action"] == "update" {
			edit = m
		}
	}
	if edit == nil || !strings.Contains(edit["summary"].(string), "added transactions:deprecate") || !strings.Contains(edit["summary"].(string), "removed transactions:edit") {
		t.Fatalf("edit entry: %v", edit)
	}
	changes := edit["changes"].([]any)
	if len(changes) != 1 || changes[0].(map[string]any)["field"] != "permissions" {
		t.Errorf("edit changes: %v", changes)
	}

	ownerB, _ := e.signupOrg("owner@roles-b.test")
	e.expect(404, "PATCH", "/api/v1/roles/"+senior, `{"name":"Mine"}`, ownerB)
	e.expect(404, "DELETE", "/api/v1/roles/"+senior, "", ownerB)
}

func TestOrgSettingsAndOwnership(t *testing.T) {
	e := newIntegrationEnv(t)
	owner, orgA := e.signupOrg("owner@org.test")
	cashier := e.addStaff(orgA, "Cashier", "cashier@org.test")
	admin := e.addStaff(orgA, "Admin", "admin@org.test")

	if r := e.expect(200, "GET", "/api/v1/org", "", cashier); r.body["timezone"] != "UTC" {
		t.Fatalf("org: %v", r.body)
	}
	e.expect(403, "PATCH", "/api/v1/org", `{"timezone":"Asia/Kolkata"}`, cashier)
	if r := e.expect(400, "PATCH", "/api/v1/org", `{"timezone":"Mars/Olympus","currency":"XYZ"}`, owner); len(r.body["fields"].(map[string]any)) != 2 {
		t.Errorf("validation: %v", r.body)
	}
	if r := e.expect(200, "PATCH", "/api/v1/org", `{"timezone":"Asia/Kolkata","currency":"eur","name":"Org Two"}`, admin); r.body["currency"] != "EUR" || r.body["timezone"] != "Asia/Kolkata" {
		t.Fatalf("update: %v", r.body)
	}
	entry := e.expect(200, "GET", "/api/v1/audit?entity=org", "", owner).body["items"].([]any)[0].(map[string]any)
	if fields := names(resp{body: map[string]any{"items": entry["changes"]}}, "field"); !slices.Equal(fields, []string{"name", "currency", "timezone"}) {
		t.Errorf("org changes: %v (%v)", fields, entry)
	}

	// Only the owner can transfer, with their password, to an active user.
	var adminID, cashierID string
	for _, u := range e.expect(200, "GET", "/api/v1/users", "", owner).body["items"].([]any) {
		m := u.(map[string]any)
		switch m["email"] {
		case "admin@org.test":
			adminID = m["id"].(string)
		case "cashier@org.test":
			cashierID = m["id"].(string)
		}
	}
	e.expect(403, "POST", "/api/v1/org/transfer-ownership", fmt.Sprintf(`{"newOwnerId":%q,"password":"supersecret1"}`, cashierID), admin)
	if r := e.expect(400, "POST", "/api/v1/org/transfer-ownership", fmt.Sprintf(`{"newOwnerId":%q,"password":"wrong-password"}`, adminID), owner); str(r.body, "fields", "password") == "" {
		t.Errorf("wrong password: %v", r.body)
	}
	e.expect(200, "DELETE", "/api/v1/users/"+cashierID, "", owner)
	if r := e.expect(400, "POST", "/api/v1/org/transfer-ownership", fmt.Sprintf(`{"newOwnerId":%q,"password":"supersecret1"}`, cashierID), owner); !strings.Contains(str(r.body, "fields", "newOwnerId"), "disabled") {
		t.Errorf("disabled new owner: %v", r.body)
	}
	ownerB, _ := e.signupOrg("owner@org-b.test")
	_ = ownerB
	e.expect(400, "POST", "/api/v1/org/transfer-ownership", fmt.Sprintf(`{"newOwnerId":%q,"password":"supersecret1"}`, bson.NewObjectID().Hex()), owner)

	if r := e.expect(200, "POST", "/api/v1/org/transfer-ownership", fmt.Sprintf(`{"newOwnerId":%q,"password":"supersecret1"}`, adminID), owner); r.body["ownerId"] != adminID {
		t.Fatalf("transfer: %v", r.body)
	}
	if r := e.expect(200, "GET", "/api/v1/me", "", admin); r.body["isOwner"] != true {
		t.Errorf("new owner: %v", r.body)
	}
	// The previous owner keeps full access through the Admin role.
	if r := e.expect(200, "GET", "/api/v1/me", "", owner); r.body["isOwner"] != false || !slices.Contains(perms(r), "users:manage") {
		t.Errorf("previous owner: %v", r.body)
	}
	if r := e.expect(200, "GET", "/api/v1/audit?action=transfer-ownership", "", owner); len(r.body["items"].([]any)) != 1 {
		t.Errorf("transfer audit: %v", r.body)
	}
}

func TestActivityLogFilters(t *testing.T) {
	e := newIntegrationEnv(t)
	owner, orgA := e.signupOrg("owner@activity.test")
	manager := e.addStaff(orgA, "Manager", "manager@activity.test")
	auditor := e.addStaff(orgA, "Auditor", "auditor@activity.test")
	e.expect(201, "POST", "/api/v1/items", `{"name":"Tea","price":100,"group":"tea"}`, owner)
	item := str(e.expect(201, "POST", "/api/v1/items", `{"name":"Coffee","price":200,"group":"coffee"}`, manager).body, "id")
	e.expect(200, "PATCH", "/api/v1/items/"+item, `{"price":250}`, manager)

	var managerID string
	for _, u := range e.expect(200, "GET", "/api/v1/users", "", auditor).body["items"].([]any) {
		if m := u.(map[string]any); m["email"] == "manager@activity.test" {
			managerID = m["id"].(string)
		}
	}
	byManager := e.expect(200, "GET", "/api/v1/audit?actorId="+managerID, "", auditor).body["items"].([]any)
	if len(byManager) != 2 || byManager[0].(map[string]any)["action"] != "update" {
		t.Fatalf("by actor: %v", byManager)
	}
	if ch := byManager[0].(map[string]any)["changes"].([]any); len(ch) != 1 || ch[0].(map[string]any)["before"] != float64(200) {
		t.Errorf("price change: %v", ch)
	}
	today := time.Now().UTC().Format("2006-01-02")
	yesterday := time.Now().UTC().AddDate(0, 0, -1).Format("2006-01-02")
	if n := len(e.expect(200, "GET", "/api/v1/audit?entity=item&start="+today+"&end="+today, "", auditor).body["items"].([]any)); n != 3 {
		t.Errorf("today's item entries: %d", n)
	}
	if n := len(e.expect(200, "GET", "/api/v1/audit?end="+yesterday, "", auditor).body["items"].([]any)); n != 0 {
		t.Errorf("yesterday: %d", n)
	}
	if n := len(e.expect(200, "GET", "/api/v1/audit?action=create&entity=item", "", auditor).body["items"].([]any)); n != 2 {
		t.Errorf("creates: %d", n)
	}
	r := e.expect(400, "GET", "/api/v1/audit?entity=planet&actorId=x&action=DROP%20TABLE&start=soon", "", auditor)
	for _, f := range []string{"entity", "actorId", "action", "start"} {
		if str(r.body, "fields", f) == "" {
			t.Errorf("missing %s error: %v", f, r.body)
		}
	}
	e.expect(403, "GET", "/api/v1/audit", "", e.addStaff(orgA, "Cashier", "cashier@activity.test"))
}

func TestPlatformIntegration(t *testing.T) {
	e := newIntegrationEnv(t)
	ownerA, orgA := e.signupOrg("owner@plat-a.test")
	e.signupOrg("owner@plat-b.test")
	cashierA := e.addStaff(orgA, "Cashier", "cashier@plat-a.test")

	hash, _ := auth.HashPassword("platformpass1")
	now := time.Now().UTC()
	if err := e.st.Users.Insert(context.Background(), &models.User{ID: bson.NewObjectID(), Email: "ops@platform.test",
		PasswordHash: hash, DisplayName: "Opal Ops", SuperAdmin: true, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	ops := access(e.login("ops@platform.test", "platformpass1"))

	// Tenants can't reach platform routes, and the platform can't reach tenant data.
	e.expect(403, "GET", "/api/v1/platform/orgs", "", ownerA)
	e.expect(403, "GET", "/api/v1/users", "", ops)
	e.expect(403, "GET", "/api/v1/org", "", ops)

	r := e.expect(200, "GET", "/api/v1/platform/orgs?limit=1", "", ops)
	if len(r.body["items"].([]any)) != 1 || r.body["nextCursor"] == nil {
		t.Fatalf("first page: %v", r.body)
	}
	r = e.expect(200, "GET", "/api/v1/platform/orgs?search=plat-a", "", ops)
	org := r.body["items"].([]any)[0].(map[string]any)
	if org["id"] != orgA || org["ownerEmail"] != "owner@plat-a.test" || org["userCount"] != float64(2) {
		t.Fatalf("org summary: %v", org)
	}
	e.expect(400, "GET", "/api/v1/platform/orgs?status=deleted", "", ops)

	// Suspension blocks the org's users at once; reactivation restores them.
	e.expect(400, "PATCH", "/api/v1/platform/orgs/"+orgA, `{"status":"gone"}`, ops)
	if r := e.expect(200, "PATCH", "/api/v1/platform/orgs/"+orgA, `{"status":"suspended"}`, ops); r.body["status"] != "suspended" {
		t.Fatalf("suspend: %v", r.body)
	}
	if r := e.c.do("GET", "/api/v1/items", "", cashierA); r.code != 403 || !strings.Contains(str(r.body, "error"), "suspended") {
		t.Fatalf("suspended org still works: %d %v", r.code, r.body)
	}
	if r := e.login("owner@plat-a.test", "supersecret1"); r.code != 403 {
		t.Fatalf("suspended login: %d", r.code)
	}
	e.expect(200, "PATCH", "/api/v1/platform/orgs/"+orgA, `{"status":"active"}`, ops)
	e.expect(200, "GET", "/api/v1/items", "", cashierA)

	// Recovery: move ownership to another user of the org.
	var cashierID string
	for _, u := range e.expect(200, "GET", "/api/v1/platform/orgs/"+orgA+"/users", "", ops).body["items"].([]any) {
		if m := u.(map[string]any); m["email"] == "cashier@plat-a.test" {
			cashierID = m["id"].(string)
		}
	}
	e.expect(200, "POST", "/api/v1/platform/orgs/"+orgA+"/transfer-ownership", fmt.Sprintf(`{"newOwnerId":%q}`, cashierID), ops)
	if r := e.expect(200, "GET", "/api/v1/me", "", cashierA); r.body["isOwner"] != true {
		t.Errorf("recovered owner: %v", r.body)
	}
	actions := e.expect(200, "GET", "/api/v1/audit?entity=org", "", cashierA).body["items"].([]any)
	if len(actions) != 3 || !strings.HasSuffix(actions[0].(map[string]any)["actorName"].(string), "(platform)") {
		t.Errorf("platform audit entries: %v", actions)
	}
	e.expect(404, "PATCH", "/api/v1/platform/orgs/"+bson.NewObjectID().Hex(), `{"status":"active"}`, ops)
	e.expect(404, "GET", "/api/v1/platform/orgs/nope/users", "", ops)
}
