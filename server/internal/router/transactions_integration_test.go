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

	"pams/internal/authz"
	"pams/internal/db"
	"pams/internal/models"
)

func lines(r resp) []map[string]any {
	raw, _ := r.body["lineItems"].([]any)
	out := make([]map[string]any, len(raw))
	for i, v := range raw {
		out[i] = v.(map[string]any)
	}
	return out
}

func num(m map[string]any, key string) int64 {
	f, _ := m[key].(float64)
	return int64(f)
}

// backdateLine moves a line's updatedAt into the past, e.g. beyond the
// undo window.
func (e testEnv) backdateLine(txnHex, lineHex string, by time.Duration) {
	e.c.t.Helper()
	txnID, _ := bson.ObjectIDFromHex(txnHex)
	lineID, _ := bson.ObjectIDFromHex(lineHex)
	_, err := e.d.Coll(db.CollTransactions).UpdateOne(context.Background(),
		bson.D{{Key: "_id", Value: txnID}, {Key: "lineItems.lineId", Value: lineID}},
		bson.D{{Key: "$set", Value: bson.D{{Key: "lineItems.$.updatedAt", Value: time.Now().Add(-by)}}}})
	if err != nil {
		e.c.t.Fatal(err)
	}
}

func TestTransactionsIntegration(t *testing.T) {
	e := newIntegrationEnv(t)
	owner, _ := e.signupOrgWith("owner@tx.test", "JPY", "Asia/Kolkata")
	post := func(want int, path, body string) resp { return e.expect(want, "POST", "/api/v1"+path, body, owner) }

	esp := str(post(201, "/items", `{"name":"Espresso","price":300,"group":"coffee","tags":["hot"]}`).body, "id")
	cro := str(post(201, "/items", `{"name":"Croissant","price":350,"group":"bakery"}`).body, "id")
	alice := str(post(201, "/customers", `{"displayName":"Alice Smith"}`).body, "id")
	bob := str(post(201, "/customers", `{"displayName":"Bob Jones"}`).body, "id")

	// Create: repeated items merge, the server snapshots and totals, and the
	// currency comes from the org.
	r := post(201, "/transactions", fmt.Sprintf(`{"customerId":%q,"lines":[
		{"itemId":%q,"quantity":1},{"itemId":%q,"quantity":1},{"itemId":%q,"quantity":2}],"paymentMethod":"cash"}`, alice, esp, cro, esp))
	txn := str(r.body, "id")
	ls := lines(r)
	if r.body["currency"] != "JPY" || num(r.body, "total") != 3*300+350 || num(r.body, "version") != 1 || r.body["paymentMethod"] != "CASH" {
		t.Fatalf("created: %v", r.body)
	}
	if len(ls) != 2 || ls[0]["name"] != "Espresso" || num(ls[0], "quantity") != 3 ||
		ls[0]["fulfillmentStatus"] != "PENDING" || fmt.Sprint(ls[0]["tags"]) != "[hot]" {
		t.Fatalf("lines: %v", ls)
	}
	if str(r.body, "customer", "displayName") != "Alice Smith" || r.body["createdByName"] != "Owner" {
		t.Fatalf("snapshots: %v", r.body)
	}
	espLine := ls[0]["lineId"].(string)

	// Snapshots don't follow later item changes.
	e.expect(200, "PATCH", "/api/v1/items/"+esp, `{"price":400}`, owner)
	if got := lines(e.expect(200, "GET", "/api/v1/transactions/"+txn, "", owner)); num(got[0], "price") != 300 {
		t.Fatalf("snapshot price changed: %v", got[0])
	}

	// Input validation.
	nobody := bson.NewObjectID().Hex()
	for body, field := range map[string]string{
		fmt.Sprintf(`{"customerId":%q,"lines":[{"itemId":%q,"quantity":1}]}`, alice, nobody):                     "lines[0].itemId",
		fmt.Sprintf(`{"customerId":%q,"lines":[{"itemId":%q,"quantity":0}]}`, alice, esp):                        "lines[0].quantity",
		fmt.Sprintf(`{"customerId":%q,"lines":[]}`, alice):                                                       "lines",
		fmt.Sprintf(`{"customerId":%q,"lines":[{"itemId":%q,"quantity":1}]}`, nobody, esp):                       "customerId",
		fmt.Sprintf(`{"customerId":%q,"lines":[{"itemId":%q,"quantity":1}]}`, alice, esp):                        "paymentMethod",
		fmt.Sprintf(`{"customerId":%q,"lines":[{"itemId":%q,"quantity":1}],"paymentMethod":"CARD"}`, alice, esp): "paymentMethod",
	} {
		if r := post(400, "/transactions", body); str(r.body, "fields", field) == "" {
			t.Errorf("%s: want error on %s, got %v", body, field, r.body)
		}
	}

	patch := func(want int, body string) resp {
		return e.expect(want, "PATCH", "/api/v1/transactions/"+txn, body, owner)
	}
	// Edit: an order only grows. Raise a quantity and add an item at today's price.
	croLine := ls[1]["lineId"].(string)
	r = patch(200, fmt.Sprintf(`{"version":1,"lines":[{"lineId":%q,"quantity":4},{"lineId":%q,"quantity":1},{"itemId":%q,"quantity":1}]}`, espLine, croLine, esp))
	ls = lines(r)
	if num(r.body, "version") != 2 || num(r.body, "total") != 4*300+350+400 || len(ls) != 3 || num(ls[2], "price") != 400 {
		t.Fatalf("edit: %v", r.body)
	}
	newLine := ls[2]["lineId"].(string)
	// It paid in full, so it can't shrink: reducing or removing is refused,
	// with a pointer to closing the rest as short.
	if r := patch(409, fmt.Sprintf(`{"version":2,"lines":[{"lineId":%q,"quantity":1},{"lineId":%q,"quantity":1},{"lineId":%q,"quantity":1}]}`, espLine, croLine, newLine)); !strings.Contains(str(r.body, "fields", "lines[0].quantity"), "short") {
		t.Fatalf("reducing: %v", r.body)
	}
	if r := patch(409, fmt.Sprintf(`{"version":2,"lines":[{"lineId":%q,"quantity":4},{"lineId":%q,"quantity":1}]}`, espLine, newLine)); !strings.Contains(str(r.body, "fields", "lines"), "short") {
		t.Fatalf("removing: %v", r.body)
	}

	// A stale version is refused and the current one reported.
	if r := patch(409, fmt.Sprintf(`{"version":1,"lines":[{"lineId":%q,"quantity":2}]}`, espLine)); num(r.body["details"].(map[string]any), "currentVersion") != 2 {
		t.Fatalf("stale version: %v", r.body)
	}

	// Fulfilled lines are locked.
	e.expect(200, "PATCH", "/api/v1/transactions/"+txn+"/fulfillment",
		fmt.Sprintf(`{"lines":[{"lineId":%q,"status":"FULFILLED"}]}`, espLine), owner) // version 3
	if r := patch(409, fmt.Sprintf(`{"version":3,"lines":[{"lineId":%q,"quantity":5},{"lineId":%q,"quantity":1},{"lineId":%q,"quantity":1}]}`, espLine, croLine, newLine)); str(r.body, "fields", "lines[0].quantity") == "" {
		t.Fatalf("changing a fulfilled line: %v", r.body)
	}
	patch(400, `{"version":3,"lines":[]}`)
	patch(400, `{"lines":[]}`) // version is required
	r = patch(200, fmt.Sprintf(`{"version":3,"lines":[{"lineId":%q,"quantity":4},{"lineId":%q,"quantity":1},{"lineId":%q,"quantity":2}]}`, espLine, croLine, newLine))
	if num(r.body, "version") != 4 || num(r.body, "total") != 4*300+350+800 {
		t.Fatalf("pending line edit: %v", r.body)
	}
	// An edit that changes nothing doesn't bump the version.
	if r := patch(200, fmt.Sprintf(`{"version":4,"lines":[{"lineId":%q,"quantity":4},{"lineId":%q,"quantity":1},{"lineId":%q,"quantity":2}]}`, espLine, croLine, newLine)); num(r.body, "version") != 4 {
		t.Fatalf("no-op edit: %v", r.body)
	}
	// Change the customer.
	if r := patch(200, fmt.Sprintf(`{"version":4,"customerId":%q}`, bob)); str(r.body, "customer", "displayName") != "Bob Jones" {
		t.Fatalf("customer change: %v", r.body)
	}

	// Deprecate: needs a reason, happens once, and freezes the transaction.
	post(400, "/transactions/"+txn+"/deprecate", `{"reason":" "}`)
	if r := post(200, "/transactions/"+txn+"/deprecate", `{"reason":"entered twice"}`); r.body["deprecated"] != true || r.body["deprecatedReason"] != "entered twice" {
		t.Fatalf("deprecate: %v", r.body)
	}
	post(409, "/transactions/"+txn+"/deprecate", `{"reason":"again"}`)
	patch(409, `{"version":6,"customerId":"`+alice+`"}`)

	// Lists hide deprecated transactions unless asked.
	if n := len(list(e.expect(200, "GET", "/api/v1/transactions", "", owner))); n != 0 {
		t.Errorf("deprecated transaction listed by default (%d rows)", n)
	}
	if ids := names(e.expect(200, "GET", "/api/v1/transactions?deprecated=only", "", owner), "id"); !slices.Equal(ids, []string{txn}) {
		t.Errorf("deprecated=only: %v", ids)
	}

	// The audit trail tells the story, newest first.
	a := e.expect(200, "GET", "/api/v1/audit?entity=transaction&entityId="+txn, "", owner)
	var actions []string
	for _, row := range list(a) {
		actions = append(actions, row["action"].(string))
	}
	if !slices.Equal(actions, []string{"deprecate", "update", "update", "update", "create"}) {
		t.Fatalf("audit actions: %v", actions)
	}
	firstEdit := list(a)[3]["summary"].(string)
	for _, want := range []string{"Espresso ×3 → ×4", "added Espresso ×1", "total 1250 JPY → 1950 JPY"} {
		if !strings.Contains(firstEdit, want) {
			t.Errorf("edit summary %q lacks %q", firstEdit, want)
		}
	}
	if list(a)[0]["actorName"] != "Owner" {
		t.Errorf("actor name: %v", list(a)[0])
	}
}

// TestTransactionListing checks date filtering in the org's timezone across
// a DST change, status and customer filters, and keyset paging.
func TestTransactionListing(t *testing.T) {
	e := newIntegrationEnv(t)
	owner, orgHex := e.signupOrgWith("owner@list.test", "USD", "America/New_York")
	orgID, _ := bson.ObjectIDFromHex(orgHex)
	alice := models.CustomerRef{ID: bson.NewObjectID(), OrgID: orgID, DisplayName: "Alice", Slug: "alice"}
	bob := models.CustomerRef{ID: bson.NewObjectID(), OrgID: orgID, DisplayName: "Bob", Slug: "bob"}

	// US DST starts 2026-03-08 at 02:00 local, so that day is 23 hours long.
	insert := func(name string, at string, cust models.CustomerRef, status string) {
		ts, _ := time.Parse(time.RFC3339, at)
		err := e.st.Transactions.Insert(context.Background(), &models.Transaction{
			ID: bson.NewObjectID(), OrgID: orgID, Customer: cust, Currency: "USD", Total: 100, Version: 1,
			LineItems: []models.LineItem{{LineID: bson.NewObjectID(), Name: name, Price: 100, Quantity: 1,
				FulfillmentStatus: status, Tags: []string{}}},
			CreatedAt: ts, UpdatedAt: ts,
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	insert("t1", "2026-03-08T04:30:00Z", alice, models.LinePending) // Mar 7, 23:30 EST
	insert("t2", "2026-03-08T05:30:00Z", bob, models.LineFulfilled) // Mar 8, 00:30 EST
	insert("t3", "2026-03-09T03:30:00Z", alice, models.LinePending) // Mar 8, 23:30 EDT
	insert("t4", "2026-03-09T04:30:00Z", alice, models.LinePending) // Mar 9, 00:30 EDT

	get := func(q string) resp { return e.expect(200, "GET", "/api/v1/transactions"+q, "", owner) }
	lineNames := func(r resp) []string {
		var out []string
		for _, row := range list(r) {
			out = append(out, row["lineItems"].([]any)[0].(map[string]any)["name"].(string))
		}
		return out
	}
	for q, want := range map[string][]string{
		"":                                 {"t4", "t3", "t2", "t1"},
		"?start=2026-03-08&end=2026-03-08": {"t3", "t2"},
		"?start=2026-03-07&end=2026-03-08": {"t3", "t2", "t1"},
		"?start=2026-03-09":                {"t4"},
		"?end=2026-03-07":                  {"t1"},
		"?status=fulfilled":                {"t2"},
		"?status=PENDING&start=2026-03-08": {"t4", "t3"},
		"?customerId=" + bob.ID.Hex():      {"t2"},
	} {
		if got := lineNames(get(q)); !slices.Equal(got, want) {
			t.Errorf("%q: got %v, want %v", q, got, want)
		}
	}

	p1 := get("?limit=3")
	cursor := str(p1.body, "nextCursor")
	if got := lineNames(p1); !slices.Equal(got, []string{"t4", "t3", "t2"}) || cursor == "" {
		t.Fatalf("page 1: %v %q", got, cursor)
	}
	p2 := get("?limit=3&after=" + url.QueryEscape(cursor))
	if got := lineNames(p2); !slices.Equal(got, []string{"t1"}) || str(p2.body, "nextCursor") != "" {
		t.Fatalf("page 2: %v", p2.body)
	}

	r := e.expect(400, "GET", "/api/v1/transactions?start=03/08/2026&status=DONE&deprecated=maybe&after=zz&customerId=x", "", owner)
	for _, f := range []string{"start", "status", "deprecated", "after", "customerId"} {
		if str(r.body, "fields", f) == "" {
			t.Errorf("missing error for %s: %v", f, r.body)
		}
	}
	e.expect(400, "GET", "/api/v1/transactions?start=2026-03-09&end=2026-03-08", "", owner)
}

func TestTransactionAccess(t *testing.T) {
	e := newIntegrationEnv(t)
	ownerA, orgA := e.signupOrg("owner@txa.test")
	ownerB, _ := e.signupOrg("owner@txb.test")
	item := str(e.expect(201, "POST", "/api/v1/items", `{"name":"Tea","price":100,"group":"tea"}`, ownerA).body, "id")
	cust := str(e.expect(201, "POST", "/api/v1/customers", `{"displayName":"Alice"}`, ownerA).body, "id")
	body := fmt.Sprintf(`{"customerId":%q,"lines":[{"itemId":%q,"quantity":1}],"paymentMethod":"UPI"}`, cust, item)
	txn := str(e.expect(201, "POST", "/api/v1/transactions", body, ownerA).body, "id")
	edit := `{"version":1,"lines":[]}`

	// Org B sees nothing of org A.
	e.expect(404, "GET", "/api/v1/transactions/"+txn, "", ownerB)
	e.expect(404, "PATCH", "/api/v1/transactions/"+txn, `{"version":1,"customerId":"`+cust+`"}`, ownerB)
	e.expect(404, "POST", "/api/v1/transactions/"+txn+"/deprecate", `{"reason":"not mine"}`, ownerB)
	e.expect(400, "POST", "/api/v1/transactions", body, ownerB) // A's customer and item
	if n := len(list(e.expect(200, "GET", "/api/v1/transactions", "", ownerB))); n != 0 {
		t.Errorf("org B lists %d of org A's transactions", n)
	}
	if n := len(list(e.expect(200, "GET", "/api/v1/audit?entityId="+txn, "", ownerB))); n != 0 {
		t.Errorf("org B sees %d of org A's audit entries", n)
	}

	cashier := e.addStaff(orgA, authz.RoleCashier, "cashier@txa.test")
	auditor := e.addStaff(orgA, authz.RoleAuditor, "auditor@txa.test")
	manager := e.addStaff(orgA, authz.RoleManager, "manager@txa.test")

	if r := e.expect(201, "POST", "/api/v1/transactions", body, cashier); r.body["createdByName"] != "Cashier user" {
		t.Errorf("createdByName: %v", r.body["createdByName"])
	}
	e.expect(200, "GET", "/api/v1/transactions", "", cashier)
	e.expect(403, "PATCH", "/api/v1/transactions/"+txn, edit, cashier)
	e.expect(403, "POST", "/api/v1/transactions/"+txn+"/deprecate", `{"reason":"nope"}`, cashier)
	e.expect(403, "GET", "/api/v1/audit", "", cashier)

	e.expect(200, "GET", "/api/v1/transactions/"+txn, "", auditor)
	e.expect(200, "GET", "/api/v1/audit", "", auditor)
	e.expect(403, "POST", "/api/v1/transactions", body, auditor)

	lineID := lines(e.expect(200, "GET", "/api/v1/transactions/"+txn, "", ownerA))[0]["lineId"].(string)
	e.expect(200, "PATCH", "/api/v1/transactions/"+txn, fmt.Sprintf(`{"version":1,"lines":[{"lineId":%q,"quantity":2}]}`, lineID), manager)
	e.expect(200, "POST", "/api/v1/transactions/"+txn+"/deprecate", `{"reason":"test sale"}`, manager)
}
