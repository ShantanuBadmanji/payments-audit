package router

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"pams/internal/authz"
	"pams/internal/services"
)

// TestFulfillmentIntegration covers routine fulfillment steps, undo within
// the window, corrections, stale screens, validation and access.
func TestFulfillmentIntegration(t *testing.T) {
	e := newIntegrationEnv(t)
	owner, orgA := e.signupOrg("owner@ful.test")
	ownerB, _ := e.signupOrg("owner@fulb.test")
	cashier := e.addStaff(orgA, authz.RoleCashier, "cashier@ful.test")
	cashier2 := e.addStaff(orgA, authz.RoleCashier, "cashier2@ful.test")
	manager := e.addStaff(orgA, authz.RoleManager, "manager@ful.test")
	auditor := e.addStaff(orgA, authz.RoleAuditor, "auditor@ful.test")

	item := func(name string) string {
		return str(e.expect(201, "POST", "/api/v1/items", fmt.Sprintf(`{"name":%q,"price":100,"group":"food"}`, name), owner).body, "id")
	}
	esp, cro, muf := item("Espresso"), item("Croissant"), item("Muffin")
	cust := str(e.expect(201, "POST", "/api/v1/customers", `{"displayName":"Alice"}`, owner).body, "id")
	r := e.expect(201, "POST", "/api/v1/transactions", fmt.Sprintf(`{"customerId":%q,"lines":[
		{"itemId":%q,"quantity":1},{"itemId":%q,"quantity":1},{"itemId":%q,"quantity":1}]}`, cust, esp, cro, muf), cashier)
	txn := str(r.body, "id")
	ls := lines(r)
	espL, croL, mufL := ls[0]["lineId"].(string), ls[1]["lineId"].(string), ls[2]["lineId"].(string)

	path := "/api/v1/transactions/" + txn + "/fulfillment"
	set := func(want int, who cookies, body string, args ...any) resp {
		t.Helper()
		return e.expect(want, "PATCH", path, fmt.Sprintf(body, args...), who)
	}
	statuses := func(r resp) string {
		var out []string
		for _, l := range lines(r) {
			out = append(out, l["fulfillmentStatus"].(string))
		}
		return strings.Join(out, ",")
	}
	auditSummaries := func() []string {
		var out []string
		for _, row := range list(e.expect(200, "GET", "/api/v1/audit?entityId="+txn, "", owner)) {
			out = append(out, row["action"].(string)+": "+row["summary"].(string))
		}
		return out
	}

	// Routine steps: statuses change, line and transaction metadata follow,
	// the version bumps, and nothing goes to the audit log.
	r = set(200, cashier, `{"lines":[{"lineId":%q,"status":"FULFILLED","from":"PENDING"},{"lineId":%q,"status":"failed"}]}`, espL, croL)
	if statuses(r) != "FULFILLED,FAILED,PENDING" || num(r.body, "version") != 2 {
		t.Fatalf("routine step: %v", r.body)
	}
	if l := lines(r)[0]; l["updatedByName"] != "Cashier user" || r.body["updatedByName"] != "Cashier user" {
		t.Fatalf("metadata: %v", r.body)
	}
	// Repeating it changes nothing.
	if r := set(200, cashier, `{"lines":[{"lineId":%q,"status":"FULFILLED"}]}`, espL); num(r.body, "version") != 2 {
		t.Fatalf("no-op: version %d", num(r.body, "version"))
	}

	// The cashier can undo their own step right away, still without an
	// audit entry; another cashier can't touch it.
	if r := set(200, cashier, `{"lines":[{"lineId":%q,"status":"PENDING","from":"FULFILLED"}]}`, espL); statuses(r) != "PENDING,FAILED,PENDING" {
		t.Fatalf("undo: %v", r.body)
	}
	set(200, cashier, `{"lines":[{"lineId":%q,"status":"FULFILLED"}]}`, espL)
	if r := set(403, cashier2, `{"lines":[{"lineId":%q,"status":"FAILED"}]}`, espL); str(r.body, "fields", "lines[0].status") == "" {
		t.Fatalf("other cashier: %v", r.body)
	}
	// Past the undo window, the cashier can't either.
	e.backdateLine(txn, espL, services.UndoWindow+time.Minute)
	set(403, cashier, `{"lines":[{"lineId":%q,"status":"PENDING"}]}`, espL)
	if got := auditSummaries(); len(got) != 1 || !strings.HasPrefix(got[0], "create: ") {
		t.Fatalf("routine steps must not be audited: %q", got)
	}

	// A screen showing an old status is refused, naming who changed it.
	if r := set(409, cashier2, `{"lines":[{"lineId":%q,"status":"FULFILLED","from":"PENDING"}]}`, croL); !strings.Contains(str(r.body, "fields", "lines[0].from"), "Croissant is now FAILED (by Cashier user)") {
		t.Fatalf("stale from: %v", r.body)
	}

	// A manager corrects anything, and the correction is audited.
	r = set(200, manager, `{"lines":[{"lineId":%q,"status":"FAILED","from":"FULFILLED"},{"lineId":%q,"status":"FULFILLED"}]}`, espL, mufL)
	if statuses(r) != "FAILED,FAILED,FULFILLED" {
		t.Fatalf("manager correction: %v", r.body)
	}
	if got := auditSummaries(); len(got) != 2 || got[0] != "update: fulfillment corrected: Espresso FULFILLED → FAILED" {
		t.Fatalf("audit: %q", got)
	}

	// Validation.
	for body, field := range map[string]string{
		`{"lines":[]}`: "lines",
		fmt.Sprintf(`{"lines":[{"lineId":%q,"status":"DONE"}]}`, espL):                       "lines[0].status",
		fmt.Sprintf(`{"lines":[{"lineId":%q,"status":"FAILED","from":"MAYBE"}]}`, espL):      "lines[0].from",
		fmt.Sprintf(`{"lines":[{"lineId":%q,"status":"FAILED"}]}`, bson.NewObjectID().Hex()): "lines[0].lineId",
		`{"lines":[{"lineId":"nope","status":"FAILED"}]}`:                                    "lines[0].lineId",
	} {
		if r := set(400, manager, "%s", body); str(r.body, "fields", field) == "" {
			t.Errorf("%s: want error on %s, got %v", body, field, r.body)
		}
	}

	// Access: auditors can't fulfill; other orgs see nothing.
	set(403, auditor, `{"lines":[{"lineId":%q,"status":"PENDING"}]}`, croL)
	set(404, ownerB, `{"lines":[{"lineId":%q,"status":"PENDING"}]}`, croL)
	e.expect(404, "PATCH", "/api/v1/transactions/nope/fulfillment", `{"lines":[{"lineId":"`+croL+`","status":"PENDING"}]}`, owner)

	// Deprecated transactions are frozen.
	e.expect(200, "POST", "/api/v1/transactions/"+txn+"/deprecate", `{"reason":"test sale"}`, owner)
	set(409, owner, `{"lines":[{"lineId":%q,"status":"PENDING"}]}`, croL)
}

// TestPendingQueue checks the oldest-first listing the counter polls.
func TestPendingQueue(t *testing.T) {
	e := newIntegrationEnv(t)
	owner, _ := e.signupOrg("owner@queue.test")
	item := str(e.expect(201, "POST", "/api/v1/items", `{"name":"Tea","price":100,"group":"tea"}`, owner).body, "id")
	cust := str(e.expect(201, "POST", "/api/v1/customers", `{"displayName":"Alice"}`, owner).body, "id")
	var ids []string
	for range 4 {
		r := e.expect(201, "POST", "/api/v1/transactions", fmt.Sprintf(`{"customerId":%q,"lines":[{"itemId":%q,"quantity":1}]}`, cust, item), owner)
		ids = append(ids, str(r.body, "id"))
	}
	// The second is done, so it leaves the queue.
	done := lines(e.expect(200, "GET", "/api/v1/transactions/"+ids[1], "", owner))[0]["lineId"].(string)
	e.expect(200, "PATCH", "/api/v1/transactions/"+ids[1]+"/fulfillment", `{"lines":[{"lineId":"`+done+`","status":"FULFILLED"}]}`, owner)

	r := e.expect(200, "GET", "/api/v1/transactions?status=PENDING&order=oldest&limit=2", "", owner)
	if got := names(r, "id"); !slices.Equal(got, []string{ids[0], ids[2]}) {
		t.Fatalf("first page: %v, want %v", got, []string{ids[0], ids[2]})
	}
	cursor, _ := r.body["nextCursor"].(string)
	r = e.expect(200, "GET", "/api/v1/transactions?status=PENDING&order=oldest&limit=2&after="+cursor, "", owner)
	if got := names(r, "id"); !slices.Equal(got, []string{ids[3]}) || r.body["nextCursor"] != nil {
		t.Fatalf("second page: %v (next %v)", got, r.body["nextCursor"])
	}
	if got := names(e.expect(200, "GET", "/api/v1/transactions?status=PENDING", "", owner), "id"); !slices.Equal(got, []string{ids[3], ids[2], ids[0]}) {
		t.Fatalf("newest first by default: %v", got)
	}
	if r := e.expect(400, "GET", "/api/v1/transactions?order=sideways", "", owner); str(r.body, "fields", "order") == "" {
		t.Fatalf("bad order: %v", r.body)
	}
}
