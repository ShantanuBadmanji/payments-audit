package router

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"pams/internal/auth"
	"pams/internal/authz"
	"pams/internal/models"
)

type cookies = map[string]string

// signupOrg creates a USD/UTC org and returns its owner's cookies and the org id.
func (e testEnv) signupOrg(email string) (cookies, string) {
	e.c.t.Helper()
	return e.signupOrgWith(email, "USD", "UTC")
}

func (e testEnv) signupOrgWith(email, currency, tz string) (cookies, string) {
	e.c.t.Helper()
	r := e.c.do("POST", "/api/v1/auth/signup", fmt.Sprintf(
		`{"orgName":"Org %s","currency":%q,"timezone":%q,"displayName":"Owner","email":%q,"password":"supersecret1"}`,
		email, currency, tz, email), nil)
	if r.code != 201 {
		e.c.t.Fatalf("signup %s: %d %v", email, r.code, r.body)
	}
	return cookies{auth.AccessCookie: r.cookies[auth.AccessCookie]}, r.body["org"].(map[string]any)["id"].(string)
}

// addStaff inserts a user holding one system role and signs them in.
func (e testEnv) addStaff(orgHex, role, email string) cookies {
	t := e.c.t
	t.Helper()
	ctx := context.Background()
	orgID, _ := bson.ObjectIDFromHex(orgHex)
	r, err := e.st.Roles.ByName(ctx, orgID, role)
	if err != nil {
		t.Fatalf("role %s: %v", role, err)
	}
	hash, err := auth.HashPassword("supersecret1")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	u := &models.User{ID: bson.NewObjectID(), OrgID: orgID, Email: email, PasswordHash: hash,
		DisplayName: role + " user", RoleIDs: []models.ID{r.ID}, CreatedAt: now, UpdatedAt: now}
	if err := e.st.Users.Insert(ctx, u); err != nil {
		t.Fatal(err)
	}
	res := e.c.do("POST", "/api/v1/auth/login", fmt.Sprintf(`{"email":%q,"password":"supersecret1"}`, email), nil)
	if res.code != 200 {
		t.Fatalf("login %s: %d", email, res.code)
	}
	return cookies{auth.AccessCookie: res.cookies[auth.AccessCookie]}
}

func (e testEnv) expect(want int, method, path, body string, who cookies) resp {
	e.c.t.Helper()
	r := e.c.do(method, path, body, who)
	if r.code != want {
		e.c.t.Fatalf("%s %s: got %d, want %d: %v", method, path, r.code, want, r.body)
	}
	return r
}

func str(m map[string]any, path ...string) string {
	var cur any = m
	for _, p := range path {
		mm, ok := cur.(map[string]any)
		if !ok {
			return ""
		}
		cur = mm[p]
	}
	s, _ := cur.(string)
	return s
}

func list(r resp) []map[string]any {
	raw, _ := r.body["items"].([]any)
	out := make([]map[string]any, len(raw))
	for i, v := range raw {
		out[i] = v.(map[string]any)
	}
	return out
}

func names(r resp, key string) []string {
	var out []string
	for _, row := range list(r) {
		out = append(out, row[key].(string))
	}
	return out
}

func TestCustomersIntegration(t *testing.T) {
	e := newIntegrationEnv(t)
	owner, _ := e.signupOrg("owner@cust.test")
	post := func(want int, body string) resp { return e.expect(want, "POST", "/api/v1/customers", body, owner) }
	patch := func(want int, id, body string) resp {
		return e.expect(want, "PATCH", "/api/v1/customers/"+id, body, owner)
	}
	search := func(q string) []string {
		return names(e.expect(200, "GET", "/api/v1/customers?search="+url.QueryEscape(q), "", owner), "displayName")
	}

	bob := post(201, `{"displayName":"Bob Smith"}`)
	bobID := str(bob.body, "id")
	if str(bob.body, "slug") != "bob-smith" {
		t.Fatalf("slug: %v", bob.body)
	}
	alice := post(201, `{"displayName":"  Alice   Smith ","tags":["VIP","vip "],"associationIds":["`+bobID+`"]}`)
	aliceID := str(alice.body, "id")
	if str(alice.body, "displayName") != "Alice Smith" || fmt.Sprint(alice.body["tags"]) != "[vip]" {
		t.Fatalf("not normalized: %v", alice.body)
	}
	assoc := alice.body["associations"].([]any)[0].(map[string]any)
	if assoc["id"] != bobID || assoc["displayName"] != "Bob Smith" || assoc["slug"] != "bob-smith" {
		t.Fatalf("association snapshot: %v", assoc)
	}

	// An explicit slug that is taken: 409 naming the owner, with a suggestion.
	r := post(409, `{"displayName":"Robert Smith","slug":"Bob Smith"}`)
	if !strings.Contains(str(r.body, "fields", "slug"), "Bob Smith") || str(r.body, "details", "suggestion") != "bob-smith-2" {
		t.Fatalf("conflict body: %v", r.body)
	}
	// No slug given (counter quick-add): the server picks a free one.
	bob2 := post(201, `{"displayName":"bob smith"}`)
	bob2ID := str(bob2.body, "id")
	if str(bob2.body, "slug") != "bob-smith-2" {
		t.Fatalf("auto slug: %v", bob2.body)
	}

	// Association rules.
	if r := patch(400, bobID, `{"associationIds":["`+bobID+`"]}`); str(r.body, "fields", "associationIds") == "" {
		t.Fatalf("self association: %v", r.body)
	}
	post(400, `{"displayName":"Zed","associationIds":["000000000000000000000000"]}`)

	// Search: word prefixes in any order; direct matches first, then customers
	// associated with a match.
	if got := search("ali"); !slices.Equal(got, []string{"Alice Smith"}) {
		t.Errorf("search ali: %v", got)
	}
	if got := search("bob"); !slices.Equal(got, []string{"Bob Smith", "bob smith", "Alice Smith"}) {
		t.Errorf("search bob: %v", got)
	}
	if got := search("smi ALI"); !slices.Equal(got, []string{"Alice Smith"}) {
		t.Errorf("search 'smi ALI': %v", got)
	}
	if got := search("lice"); len(got) != 0 {
		t.Errorf("mid-word match should not count: %v", got)
	}

	// Renaming re-derives the slug and refreshes association snapshots.
	r = patch(200, bobID, `{"displayName":"Robert Smith"}`)
	if str(r.body, "slug") != "robert-smith" {
		t.Fatalf("rename slug: %v", r.body)
	}
	r = e.expect(200, "GET", "/api/v1/customers/"+aliceID, "", owner)
	assoc = r.body["associations"].([]any)[0].(map[string]any)
	if assoc["displayName"] != "Robert Smith" || assoc["slug"] != "robert-smith" {
		t.Fatalf("snapshot not refreshed: %v", assoc)
	}

	// A hand-edited slug survives a capitalization fix, and search still
	// finds the customer by name.
	patch(200, bob2ID, `{"slug":"bobby"}`)
	if r := patch(200, bob2ID, `{"displayName":"Bob Smith"}`); str(r.body, "slug") != "bobby" {
		t.Fatalf("custom slug lost: %v", r.body)
	}
	if got := search("bob smi"); !slices.Equal(got, []string{"Bob Smith"}) {
		t.Errorf("search by name with custom slug: %v", got)
	}
	r = patch(409, bob2ID, `{"slug":"alice-smith"}`)
	if str(r.body, "details", "suggestion") != "alice-smith-2" {
		t.Fatalf("rename conflict: %v", r.body)
	}

	// Keyset paging.
	page1 := e.expect(200, "GET", "/api/v1/customers?limit=2", "", owner)
	cursor := str(page1.body, "nextCursor")
	if len(list(page1)) != 2 || cursor == "" {
		t.Fatalf("page 1: %v", page1.body)
	}
	page2 := e.expect(200, "GET", "/api/v1/customers?limit=2&after="+url.QueryEscape(cursor), "", owner)
	if len(list(page2)) != 1 || str(page2.body, "nextCursor") != "" {
		t.Fatalf("page 2: %v", page2.body)
	}
	e.expect(400, "GET", "/api/v1/customers?limit=abc", "", owner)

	// Audit: one entry per real change; a no-op patch writes nothing.
	patch(200, aliceID, `{"tags":["vip"]}`)
	ctx := context.Background()
	orgID, _ := bson.ObjectIDFromHex(str(bob.body, "orgId"))
	for id, want := range map[string]int{bobID: 2, aliceID: 1, bob2ID: 3} {
		oid, _ := bson.ObjectIDFromHex(id)
		entries, err := e.st.Audit.ForEntity(ctx, orgID, models.EntityCustomer, oid)
		if err != nil {
			t.Fatal(err)
		}
		if len(entries) != want {
			t.Errorf("audit entries for %s: got %d, want %d", id, len(entries), want)
		}
	}
}

func TestItemsIntegration(t *testing.T) {
	e := newIntegrationEnv(t)
	owner, _ := e.signupOrg("owner@items.test")
	post := func(want int, body string) resp { return e.expect(want, "POST", "/api/v1/items", body, owner) }
	get := func(q string) []string { return names(e.expect(200, "GET", "/api/v1/items"+q, "", owner), "name") }

	esp := post(201, `{"name":" Espresso ","price":300,"group":"Coffee","tags":["Hot","caffeinated"]}`)
	espID := str(esp.body, "id")
	if str(esp.body, "slug") != "espresso" || str(esp.body, "group") != "coffee" || fmt.Sprint(esp.body["tags"]) != "[hot caffeinated]" {
		t.Fatalf("not normalized: %v", esp.body)
	}
	if r := post(409, `{"name":"ESPRESSO!","price":1,"group":"coffee"}`); !strings.Contains(str(r.body, "fields", "name"), "Espresso") {
		t.Fatalf("duplicate name: %v", r.body)
	}
	post(201, `{"name":"Iced Latte","price":450,"group":"Cold Drinks","tags":["iced"]}`)
	post(201, `{"name":"Croissant","price":350,"group":"bakery"}`)
	if r := post(400, `{"name":"Bad","price":3.5,"group":"x"}`); str(r.body, "fields", "price") == "" {
		t.Fatalf("fractional price: %v", r.body)
	}
	post(400, `{"name":"Bad","group":"x"}`)

	if got := get(""); !slices.Equal(got, []string{"Croissant", "Espresso", "Iced Latte"}) {
		t.Errorf("list: %v", got)
	}
	if got := get("?group=" + url.QueryEscape("Cold Drinks")); !slices.Equal(got, []string{"Iced Latte"}) {
		t.Errorf("by group: %v", got)
	}
	if got := get("?search=hot"); !slices.Equal(got, []string{"Espresso"}) {
		t.Errorf("search by tag: %v", got)
	}
	if got := get("?search=cof"); !slices.Equal(got, []string{"Espresso"}) {
		t.Errorf("search by group: %v", got)
	}
	if got := get("?search=ice+lat"); !slices.Equal(got, []string{"Iced Latte"}) {
		t.Errorf("search by name words: %v", got)
	}

	f := e.expect(200, "GET", "/api/v1/items/facets", "", owner)
	if fmt.Sprint(f.body["groups"]) != "[map[count:1 name:bakery] map[count:1 name:coffee] map[count:1 name:cold-drinks]]" {
		t.Errorf("group facets: %v", f.body["groups"])
	}
	if fmt.Sprint(f.body["tags"]) != "[map[count:1 name:caffeinated] map[count:1 name:hot] map[count:1 name:iced]]" {
		t.Errorf("tag facets: %v", f.body["tags"])
	}

	if r := e.expect(200, "PATCH", "/api/v1/items/"+espID, `{"price":350}`, owner); r.body["price"] != float64(350) {
		t.Fatalf("price update: %v", r.body)
	}
	e.expect(409, "PATCH", "/api/v1/items/"+espID, `{"name":"iced latte"}`, owner)
	e.expect(204, "DELETE", "/api/v1/items/"+espID, "", owner)
	e.expect(404, "GET", "/api/v1/items/"+espID, "", owner)
	e.expect(404, "DELETE", "/api/v1/items/"+espID, "", owner)

	orgID, _ := bson.ObjectIDFromHex(str(esp.body, "orgId"))
	oid, _ := bson.ObjectIDFromHex(espID)
	entries, err := e.st.Audit.ForEntity(context.Background(), orgID, models.EntityItem, oid)
	if err != nil {
		t.Fatal(err)
	}
	var actions []string
	for _, en := range entries {
		actions = append(actions, en.Action)
	}
	if !slices.Equal(actions, []string{"delete", "update", "create"}) {
		t.Errorf("audit trail: %v", actions)
	}
}

// TestCatalogAccess checks tenant isolation (another org's ids behave like
// missing ones) and that each system role gets exactly its permissions.
func TestCatalogAccess(t *testing.T) {
	e := newIntegrationEnv(t)
	ownerA, orgA := e.signupOrg("owner@a.test")
	ownerB, _ := e.signupOrg("owner@b.test")

	cust := str(e.expect(201, "POST", "/api/v1/customers", `{"displayName":"Alice"}`, ownerA).body, "id")
	item := str(e.expect(201, "POST", "/api/v1/items", `{"name":"Tea","price":100,"group":"tea"}`, ownerA).body, "id")

	// Org B cannot see or touch org A's records.
	e.expect(404, "GET", "/api/v1/customers/"+cust, "", ownerB)
	e.expect(404, "PATCH", "/api/v1/customers/"+cust, `{"displayName":"Hacked"}`, ownerB)
	e.expect(404, "GET", "/api/v1/items/"+item, "", ownerB)
	e.expect(404, "PATCH", "/api/v1/items/"+item, `{"price":1}`, ownerB)
	e.expect(404, "DELETE", "/api/v1/items/"+item, "", ownerB)
	e.expect(400, "POST", "/api/v1/customers", `{"displayName":"Bob","associationIds":["`+cust+`"]}`, ownerB)
	if n := len(list(e.expect(200, "GET", "/api/v1/customers?search=alice", "", ownerB))); n != 0 {
		t.Errorf("org B sees %d of org A's customers", n)
	}
	if n := len(list(e.expect(200, "GET", "/api/v1/items", "", ownerB))); n != 0 {
		t.Errorf("org B sees %d of org A's items", n)
	}
	e.expect(404, "GET", "/api/v1/customers/not-an-id", "", ownerA)

	// Role matrix inside org A.
	cashier := e.addStaff(orgA, authz.RoleCashier, "cashier@a.test")
	auditor := e.addStaff(orgA, authz.RoleAuditor, "auditor@a.test")
	manager := e.addStaff(orgA, authz.RoleManager, "manager@a.test")

	e.expect(200, "GET", "/api/v1/items", "", cashier)
	e.expect(403, "POST", "/api/v1/items", `{"name":"Cake","price":1,"group":"cake"}`, cashier)
	e.expect(403, "DELETE", "/api/v1/items/"+item, "", cashier)
	e.expect(201, "POST", "/api/v1/customers", `{"displayName":"Walk In"}`, cashier)
	e.expect(403, "PATCH", "/api/v1/customers/"+cust, `{"displayName":"Renamed"}`, cashier)

	e.expect(200, "GET", "/api/v1/customers", "", auditor)
	e.expect(200, "GET", "/api/v1/items/facets", "", auditor)
	e.expect(403, "POST", "/api/v1/customers", `{"displayName":"Nope"}`, auditor)
	e.expect(403, "PATCH", "/api/v1/items/"+item, `{"price":1}`, auditor)

	e.expect(200, "PATCH", "/api/v1/customers/"+cust, `{"displayName":"Alice Smith"}`, manager)
	e.expect(204, "DELETE", "/api/v1/items/"+item, "", manager)
}
