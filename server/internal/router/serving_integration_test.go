package router

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"pams/internal/authz"
)

// TestServingAndCredit follows an order through partial delivery, a
// shortfall request, the cashier's decision, and the customer credit that
// results being used on later orders.
func TestServingAndCredit(t *testing.T) {
	e := newIntegrationEnv(t)
	owner, orgA := e.signupOrgWith("owner@srv.test", "USD", "America/New_York")
	ownerB, _ := e.signupOrg("owner@srvb.test")
	cashier := e.addStaff(orgA, authz.RoleCashier, "cashier@srv.test")
	server := e.addStaff(orgA, authz.RoleServer, "server@srv.test")
	server2 := e.addStaff(orgA, authz.RoleServer, "server2@srv.test")
	manager := e.addStaff(orgA, authz.RoleManager, "manager@srv.test")
	auditor := e.addStaff(orgA, authz.RoleAuditor, "auditor@srv.test")

	coffee := str(e.expect(201, "POST", "/api/v1/items", `{"name":"Coffee","price":500,"group":"drinks"}`, owner).body, "id")
	tea := str(e.expect(201, "POST", "/api/v1/items", `{"name":"Tea","price":800,"group":"drinks"}`, owner).body, "id")
	alice := str(e.expect(201, "POST", "/api/v1/customers", `{"displayName":"Alice"}`, owner).body, "id")

	balance := func() int64 {
		return num(e.expect(200, "GET", "/api/v1/customers/"+alice, "", owner).body, "creditBalance")
	}
	order := func(who cookies, extra string, itemQty ...any) resp {
		var ls []string
		for i := 0; i < len(itemQty); i += 2 {
			ls = append(ls, fmt.Sprintf(`{"itemId":%q,"quantity":%d}`, itemQty[i], itemQty[i+1]))
		}
		return e.expect(201, "POST", "/api/v1/transactions",
			fmt.Sprintf(`{"customerId":%q,"lines":[%s],"paymentMethod":"UPI"%s}`, alice, strings.Join(ls, ","), extra), who)
	}

	// 5 coffees are sold for 2500.
	r := order(cashier, "", coffee, 5)
	txn := str(r.body, "id")
	line := lines(r)[0]["lineId"].(string)
	base := "/api/v1/transactions/" + txn + "/lines/" + line
	if num(r.body, "total") != 2500 || num(r.body, "creditApplied") != 0 {
		t.Fatalf("sale: %v", r.body)
	}

	// The person serving delivers in steps: never more than is left.
	if l := lines(e.expect(200, "POST", base+"/deliver", `{"quantity":2}`, server))[0]; num(l, "deliveredQty") != 2 || l["fulfillmentStatus"] != "PENDING" {
		t.Fatalf("partial delivery: %v", l)
	}
	if r := e.expect(400, "POST", base+"/deliver", `{"quantity":4}`, server); str(r.body, "fields", "quantity") == "" {
		t.Fatalf("over-delivery: %v", r.body)
	}
	e.expect(400, "POST", base+"/deliver", `{"quantity":0}`, server)

	// They can't change the order, settle money, or reach other orgs.
	e.expect(403, "POST", "/api/v1/transactions", fmt.Sprintf(`{"customerId":%q,"lines":[{"itemId":%q,"quantity":1}]}`, alice, coffee), server)
	e.expect(403, "PATCH", "/api/v1/transactions/"+txn+"/fulfillment", fmt.Sprintf(`{"lines":[{"lineId":%q,"status":"FAILED"}]}`, line), server)
	e.expect(403, "POST", base+"/settle", `{"decision":"approve"}`, server)
	e.expect(403, "POST", base+"/deliver", `{"quantity":1}`, auditor)
	e.expect(404, "POST", base+"/deliver", `{"quantity":1}`, ownerB)

	// Asking to close the rest leaves the line pending, for a cashier.
	e.expect(400, "POST", base+"/short", `{"reason":" "}`, server)
	l := lines(e.expect(200, "POST", base+"/short", `{"reason":"out of stock"}`, server))[0]
	if l["fulfillmentStatus"] != "PENDING" || num(l, "shortQty") != 0 || num(l["shortfall"].(map[string]any), "qty") != 3 {
		t.Fatalf("request: %v", l)
	}
	if balance() != 0 {
		t.Fatal("a request must not issue credit")
	}
	e.expect(409, "POST", base+"/short", `{"reason":"again"}`, server)
	e.expect(409, "POST", base+"/deliver", `{"quantity":1}`, server) // withdraw first
	queue := func() []string {
		var out []string
		for _, row := range list(e.expect(200, "GET", "/api/v1/transactions?shortfall=open", "", cashier)) {
			out = append(out, row["id"].(string))
		}
		return out
	}
	if !slices.Equal(queue(), []string{txn}) {
		t.Fatalf("cashier queue: %v", queue())
	}
	if n := num(e.expect(200, "GET", "/api/v1/transactions/count?shortfall=open", "", cashier).body, "count"); n != 1 {
		t.Fatalf("queue count: %d", n)
	}
	e.expect(400, "GET", "/api/v1/transactions?shortfall=maybe", "", cashier)

	// Only the person who asked, or a cashier, can take a request back.
	e.expect(403, "DELETE", base+"/short", "", server2)
	if l := lines(e.expect(200, "DELETE", base+"/short", "", server))[0]; l["shortfall"] != nil {
		t.Fatalf("withdrawn: %v", l)
	}
	e.expect(409, "DELETE", base+"/short", "", server)
	if len(queue()) != 0 {
		t.Fatal("withdrawn request is still queued")
	}

	// The cashier rejects one, saying why; the line goes back to serving.
	e.expect(200, "POST", base+"/short", `{"reason":"out of stock"}`, server)
	e.expect(400, "POST", base+"/settle", `{"decision":"reject"}`, cashier) // a reason is required
	e.expect(400, "POST", base+"/settle", `{"decision":"maybe"}`, cashier)
	l = lines(e.expect(200, "POST", base+"/settle", `{"decision":"reject","note":"more arrives at 3pm"}`, cashier))[0]
	if l["shortfall"] != nil || l["shortfallNote"] != "more arrives at 3pm" || l["fulfillmentStatus"] != "PENDING" {
		t.Fatalf("rejected: %v", l)
	}
	e.expect(409, "POST", base+"/settle", `{"decision":"approve"}`, cashier) // nothing open

	// Approved: the line closes, the total stays, the value becomes credit.
	e.expect(200, "POST", base+"/short", `{"reason":"supplier short"}`, server)
	r = e.expect(200, "POST", base+"/settle", `{"decision":"approve"}`, cashier)
	l = lines(r)[0]
	if l["fulfillmentStatus"] != "FULFILLED" || num(l, "deliveredQty") != 2 || num(l, "shortQty") != 3 || l["shortfall"] != nil {
		t.Fatalf("approved: %v", l)
	}
	if num(r.body, "total") != 2500 {
		t.Fatalf("the paid total must not change: %v", r.body["total"])
	}
	if balance() != 1500 {
		t.Fatalf("balance = %d, want 1500", balance())
	}
	view := e.expect(200, "GET", "/api/v1/customers/"+alice+"/credit", "", cashier)
	entries := list(resp{body: view.body["entries"].(map[string]any)})
	if num(view.body, "balance") != 1500 || len(entries) != 1 || entries[0]["kind"] != "shortfall" ||
		num(entries[0], "amount") != 1500 || str(entries[0], "txnId") != txn || entries[0]["createdByName"] == "" {
		t.Fatalf("ledger: %v", view.body)
	}
	e.expect(409, "POST", base+"/deliver", `{"quantity":1}`, server) // closed
	// Closing is final here too: it is not a status to flip back.
	e.expect(409, "PATCH", "/api/v1/transactions/"+txn+"/fulfillment", fmt.Sprintf(`{"lines":[{"lineId":%q,"status":"PENDING"}]}`, line), manager)

	// The story is in the activity log.
	var actions []string
	for _, row := range list(e.expect(200, "GET", "/api/v1/audit?entityId="+txn, "", owner)) {
		actions = append(actions, row["action"].(string))
	}
	if !slices.Equal(actions, []string{"short-approve", "short-request", "short-reject", "short-request", "short-request", "create"}) {
		t.Fatalf("audit actions: %v", actions)
	}

	// Reports: sold 2500, of which 1000 was delivered and 1500 credited back.
	ny, _ := time.LoadLocation("America/New_York")
	e.setTxn(txn, bson.D{{Key: "createdAt", Value: time.Date(2026, 3, 10, 12, 0, 0, 0, ny)}})
	rep := e.expect(200, "GET", "/api/v1/reports/daily?date=2026-03-10", "", owner)
	if got := amounts(currencies(rep)[0]); got != "1/5/2500/1000/0/1500" {
		t.Errorf("report amounts = %s, want 1/5/2500/1000/0/1500", got)
	}

	// Credit pays for a later order, and the sale records the breakdown.
	e.expect(400, "POST", "/api/v1/transactions", fmt.Sprintf(`{"customerId":%q,"lines":[{"itemId":%q,"quantity":1}],"creditAmount":-1}`, alice, tea), cashier)
	if r := e.expect(400, "POST", "/api/v1/transactions", fmt.Sprintf(`{"customerId":%q,"lines":[{"itemId":%q,"quantity":1}],"creditAmount":900}`, alice, tea), cashier); str(r.body, "fields", "creditAmount") == "" {
		t.Fatalf("credit above the total: %v", r.body)
	}
	r = order(cashier, `,"creditAmount":800`, tea, 1)
	tea1 := str(r.body, "id")
	if num(r.body, "total") != 800 || num(r.body, "creditApplied") != 800 || balance() != 700 {
		t.Fatalf("paid with credit: %v balance %d", r.body, balance())
	}
	// Credit covered it all, so no payment method is recorded (the one sent is ignored).
	if r.body["paymentMethod"] != nil || num(lines(r)[0], "creditShare") != 800 {
		t.Fatalf("credit-only sale: %v", r.body)
	}
	// Growing it gives the customer something to pay: how must be said.
	grow := func(want int, extra string) resp {
		return e.expect(want, "PATCH", "/api/v1/transactions/"+tea1, fmt.Sprintf(
			`{"version":1,"lines":[{"lineId":%q,"quantity":1},{"itemId":%q,"quantity":1}]%s}`, lines(r)[0]["lineId"], coffee, extra), manager)
	}
	if g := grow(400, ""); str(g.body, "fields", "paymentMethod") == "" {
		t.Fatalf("grown without a method: %v", g.body)
	}
	// The credit is split again across both lines: 800 × 800/1300 and 800 × 500/1300.
	if g := grow(200, `,"paymentMethod":"CASH"`); g.body["paymentMethod"] != "CASH" || num(g.body, "total") != 1300 ||
		num(lines(g)[0], "creditShare") != 492 || num(lines(g)[1], "creditShare") != 308 {
		t.Fatalf("grown: %v", g.body)
	}
	// A wrong method can be corrected, but not cleared; both are audited.
	e.expect(400, "PATCH", "/api/v1/transactions/"+tea1, `{"version":2,"paymentMethod":""}`, manager)
	e.expect(403, "PATCH", "/api/v1/transactions/"+tea1, `{"version":2,"paymentMethod":"UPI"}`, cashier)
	if g := e.expect(200, "PATCH", "/api/v1/transactions/"+tea1, `{"version":2,"paymentMethod":"upi"}`, manager); g.body["paymentMethod"] != "UPI" {
		t.Fatalf("corrected: %v", g.body)
	}
	if a := list(e.expect(200, "GET", "/api/v1/audit?entityId="+tea1, "", owner)); len(a) != 3 || a[0]["summary"] != "paid by cash → UPI" {
		t.Fatalf("audit: %v", a)
	}
	// More than the balance is refused, and nothing changes.
	big := fmt.Sprintf(`{"customerId":%q,"lines":[{"itemId":%q,"quantity":2}],"creditAmount":1600,"paymentMethod":"CASH"}`, alice, tea)
	if r := e.expect(409, "POST", "/api/v1/transactions", big, cashier); str(r.body, "fields", "creditAmount") == "" {
		t.Fatalf("overdrawn: %v", r.body)
	}
	if balance() != 700 || len(list(e.expect(200, "GET", "/api/v1/transactions?customerId="+alice, "", owner))) != 2 {
		t.Fatal("a refused sale must leave no trace")
	}

	// Manual adjustments need their own permission and a reason.
	adjust := func(want int, who cookies, body string) resp {
		return e.expect(want, "POST", "/api/v1/customers/"+alice+"/credit", body, who)
	}
	adjust(403, cashier, `{"amount":100,"reason":"goodwill"}`)
	adjust(400, manager, `{"amount":100}`)
	adjust(400, manager, `{"amount":0,"reason":"nothing"}`)
	if r := adjust(200, manager, `{"amount":300,"reason":"goodwill"}`); num(r.body, "balance") != 1000 {
		t.Fatalf("adjust: %v", r.body)
	}
	adjust(409, manager, `{"amount":-5000,"reason":"too much"}`)
	if balance() != 1000 {
		t.Fatalf("balance = %d", balance())
	}

	// Removing an order gives its credit back, but credit it issued can't
	// be taken back once spent.
	e.expect(200, "POST", "/api/v1/transactions/"+tea1+"/deprecate", `{"reason":"entered twice"}`, manager)
	if balance() != 1800 {
		t.Fatalf("after removing the order paid with credit: %d, want 1800", balance())
	}
	spent := order(cashier, `,"creditAmount":1500`, tea, 2)
	if balance() != 300 {
		t.Fatalf("balance = %d", balance())
	}
	if r := e.expect(409, "POST", "/api/v1/transactions/"+txn+"/deprecate", `{"reason":"mistake"}`, manager); !strings.Contains(str(r.body, "error"), "already used") {
		t.Fatalf("deprecating an order whose credit was spent: %v", r.body)
	}
	e.expect(200, "POST", "/api/v1/transactions/"+str(spent.body, "id")+"/deprecate", `{"reason":"mistake"}`, manager)
	e.expect(200, "POST", "/api/v1/transactions/"+txn+"/deprecate", `{"reason":"mistake"}`, manager)
	if balance() != 300 {
		t.Fatalf("final balance = %d, want 300", balance())
	}

	// Credit ties an order to its customer.
	bob := str(e.expect(201, "POST", "/api/v1/customers", `{"displayName":"Bob"}`, owner).body, "id")
	r = order(cashier, `,"creditAmount":100`, coffee, 1)
	e.expect(409, "PATCH", "/api/v1/transactions/"+str(r.body, "id"), fmt.Sprintf(`{"version":1,"customerId":%q}`, bob), manager)

	// A cashier closes a line as short straight away: no request needed.
	r = order(cashier, "", coffee, 1)
	direct := "/api/v1/transactions/" + str(r.body, "id") + "/lines/" + lines(r)[0]["lineId"].(string)
	before := balance()
	if l := lines(e.expect(200, "POST", direct+"/short", `{"reason":"customer left"}`, cashier))[0]; l["fulfillmentStatus"] != "FAILED" || num(l, "shortQty") != 1 {
		t.Fatalf("direct close: %v", l)
	}
	if balance() != before+500 {
		t.Fatalf("balance = %d, want %d", balance(), before+500)
	}

}
