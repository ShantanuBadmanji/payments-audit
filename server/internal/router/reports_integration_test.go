package router

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"
	"go.mongodb.org/mongo-driver/v2/bson"

	"pams/internal/authz"
	"pams/internal/db"
)

// setTxn overwrites fields of a stored transaction, e.g. to place it on
// another day or in another currency.
func (e testEnv) setTxn(txnHex string, set bson.D) {
	e.c.t.Helper()
	id, _ := bson.ObjectIDFromHex(txnHex)
	if _, err := e.d.Coll(db.CollTransactions).UpdateOne(context.Background(),
		bson.D{{Key: "_id", Value: id}}, bson.D{{Key: "$set", Value: set}}); err != nil {
		e.c.t.Fatal(err)
	}
}

// sale records a transaction through the API (itemQty alternates item ids
// and quantities) and returns its id and line ids.
func (e testEnv) sale(who cookies, customer string, itemQty ...any) (string, []string) {
	e.c.t.Helper()
	var parts []string
	for i := 0; i < len(itemQty); i += 2 {
		parts = append(parts, fmt.Sprintf(`{"itemId":%q,"quantity":%d}`, itemQty[i], itemQty[i+1]))
	}
	r := e.expect(201, "POST", "/api/v1/transactions",
		fmt.Sprintf(`{"customerId":%q,"lines":[%s]}`, customer, strings.Join(parts, ",")), who)
	var ids []string
	for _, l := range lines(r) {
		ids = append(ids, l["lineId"].(string))
	}
	return str(r.body, "id"), ids
}

func currencies(r resp) []map[string]any {
	raw, _ := r.body["currencies"].([]any)
	out := make([]map[string]any, len(raw))
	for i, v := range raw {
		out[i] = v.(map[string]any)
	}
	return out
}

func subList(m map[string]any, key string) []map[string]any {
	raw, _ := m[key].([]any)
	out := make([]map[string]any, len(raw))
	for i, v := range raw {
		out[i] = v.(map[string]any)
	}
	return out
}

// amounts renders "transactions/quantity/total/fulfilled/pending/failed".
func amounts(m map[string]any) string {
	return fmt.Sprintf("%d/%d/%d/%d/%d/%d", num(m, "transactions"), num(m, "quantity"), num(m, "total"),
		num(m, "fulfilled"), num(m, "pending"), num(m, "failed"))
}

func TestReportsIntegration(t *testing.T) {
	e := newIntegrationEnv(t)
	owner, orgA := e.signupOrgWith("owner@rep.test", "USD", "America/New_York")
	ownerB, _ := e.signupOrg("owner@repb.test")
	post := func(path, body string) string {
		return str(e.expect(201, "POST", "/api/v1"+path, body, owner).body, "id")
	}
	esp := post("/items", `{"name":"Espresso","price":300,"group":"coffee","tags":["hot"]}`)
	cro := post("/items", `{"name":"Croissant","price":350,"group":"bakery"}`)
	lat := post("/items", `{"name":"Latte","price":450,"group":"coffee","tags":["hot","milk"]}`)
	alice := post("/customers", `{"displayName":"Alice"}`)

	// 8 March 2026 is the DST change in New York (a 23-hour day).
	ny, _ := time.LoadLocation("America/New_York")
	at := func(day, hour, min int) time.Time { return time.Date(2026, 3, day, hour, min, 0, 0, ny) }
	t1, l1 := e.sale(owner, alice, esp, 2, cro, 1)
	e.setTxn(t1, bson.D{{Key: "createdAt", Value: at(8, 23, 30)}}) // last minutes of the day
	e.expect(200, "PATCH", "/api/v1/transactions/"+t1+"/fulfillment",
		fmt.Sprintf(`{"lines":[{"lineId":%q,"status":"FULFILLED"},{"lineId":%q,"status":"FAILED"}]}`, l1[0], l1[1]), owner)
	t2, _ := e.sale(owner, alice, lat, 1)
	e.setTxn(t2, bson.D{{Key: "createdAt", Value: at(8, 0, 30)}}) // first minutes
	t3, _ := e.sale(owner, alice, esp, 5)
	e.setTxn(t3, bson.D{{Key: "createdAt", Value: at(8, 12, 0)}})
	e.expect(200, "POST", "/api/v1/transactions/"+t3+"/deprecate", `{"reason":"entered twice"}`, owner)
	t4, _ := e.sale(owner, alice, esp, 1) // recorded before a currency change
	e.setTxn(t4, bson.D{{Key: "createdAt", Value: at(8, 10, 0)}, {Key: "currency", Value: "EUR"}})
	t5, _ := e.sale(owner, alice, cro, 1)
	e.setTxn(t5, bson.D{{Key: "createdAt", Value: at(9, 0, 30)}}) // the next day

	// Daily report by group: org currency first, deprecated and next-day
	// sales left out, currencies never mixed.
	r := e.expect(200, "GET", "/api/v1/reports/daily?date=2026-03-08", "", owner)
	cs := currencies(r)
	if len(cs) != 2 || cs[0]["currency"] != "USD" || cs[1]["currency"] != "EUR" {
		t.Fatalf("currencies: %v", r.body)
	}
	if got := amounts(cs[0]); got != "2/4/1400/600/450/350" {
		t.Errorf("USD totals = %s", got)
	}
	usdGroups := subList(cs[0], "groups")
	if len(usdGroups) != 2 || usdGroups[0]["key"] != "coffee" || amounts(usdGroups[0]) != "2/3/1050/600/450/0" ||
		usdGroups[1]["key"] != "bakery" || amounts(usdGroups[1]) != "1/1/350/0/0/350" {
		t.Errorf("USD groups = %v", usdGroups)
	}
	if got := amounts(cs[1]); got != "1/1/300/0/300/0" {
		t.Errorf("EUR totals = %s", got)
	}
	if r.body["timezone"] != "America/New_York" || r.body["groupBy"] != "group" || len(subList(cs[0], "days")) != 1 {
		t.Errorf("report meta: %v", r.body)
	}

	// By tag: a line counts under each of its tags; untagged lines get "".
	r = e.expect(200, "GET", "/api/v1/reports/daily?date=2026-03-08&groupBy=tags", "", owner)
	var tags []string
	for _, g := range subList(currencies(r)[0], "groups") {
		tags = append(tags, fmt.Sprintf("%s=%d", g["key"], num(g, "total")))
	}
	if strings.Join(tags, ",") != "hot=1050,milk=450,=350" {
		t.Errorf("tag rows = %v", tags)
	}

	// Range: both days, every day listed.
	r = e.expect(200, "GET", "/api/v1/reports/range?startDate=2026-03-08&endDate=2026-03-10", "", owner)
	usd := currencies(r)[0]
	var days []string
	for _, d := range subList(usd, "days") {
		days = append(days, fmt.Sprintf("%s=%d", d["date"], num(d, "total")))
	}
	if num(usd, "total") != 1750 || strings.Join(days, ",") != "2026-03-08=1400,2026-03-09=350,2026-03-10=0" {
		t.Errorf("range: total %d, days %v", num(usd, "total"), days)
	}

	// Validation.
	for path, field := range map[string]string{
		"/reports/daily?date=08-03-2026":                         "date",
		"/reports/daily?groupBy=colour":                          "groupBy",
		"/reports/daily?format=pdf":                              "format",
		"/reports/range?endDate=2026-03-08":                      "startDate",
		"/reports/range?startDate=2026-03-09&endDate=2026-03-08": "endDate",
		"/reports/range?startDate=2025-01-01&endDate=2026-01-02": "endDate",
		"/reports/range?startDate=2026-02-30&endDate=2026-03-01": "startDate",
	} {
		if r := e.expect(400, "GET", "/api/v1"+path, "", owner); str(r.body, "fields", field) == "" {
			t.Errorf("%s: want error on %s, got %v", path, field, r.body)
		}
	}
	e.expect(200, "GET", "/api/v1/reports/daily", "", owner) // today by default

	// Workbook export.
	x := e.expect(200, "GET", "/api/v1/reports/daily?date=2026-03-08&format=xlsx", "", owner)
	if ct := x.header.Get("Content-Type"); !strings.Contains(ct, "spreadsheetml") {
		t.Errorf("content type %q", ct)
	}
	if cd := x.header.Get("Content-Disposition"); !strings.HasPrefix(cd, "attachment") || !strings.Contains(cd, "-report-2026-03-08.xlsx") {
		t.Errorf("content disposition %q", cd)
	}
	wb, err := excelize.OpenReader(bytes.NewReader(x.raw))
	if err != nil {
		t.Fatal(err)
	}
	defer wb.Close()
	if got := strings.Join(wb.GetSheetList(), ","); got != "Summary,bakery,coffee" {
		t.Errorf("sheets = %s", got)
	}
	coffee, _ := wb.GetRows("coffee")
	if len(coffee) != 1+3+2 || coffee[1][0] != "2026-03-08 00:30" || coffee[1][3] != "Latte" {
		t.Errorf("coffee sheet = %q", coffee)
	}

	// Access and tenancy.
	cashier := e.addStaff(orgA, authz.RoleCashier, "cashier@rep.test")
	auditor := e.addStaff(orgA, authz.RoleAuditor, "auditor@rep.test")
	e.expect(403, "GET", "/api/v1/reports/daily", "", cashier)
	e.expect(403, "GET", "/api/v1/dashboard/summary", "", cashier)
	e.expect(200, "GET", "/api/v1/reports/range?startDate=2026-03-08&endDate=2026-03-08&format=xlsx", "", auditor)
	if r := e.expect(200, "GET", "/api/v1/reports/daily?date=2026-03-08", "", ownerB); len(currencies(r)) != 0 {
		t.Errorf("org B sees org A's sales: %v", r.body)
	}
}

func TestDashboardIntegration(t *testing.T) {
	e := newIntegrationEnv(t)
	owner, _ := e.signupOrgWith("owner@dash.test", "USD", "Asia/Kolkata")

	// An org without sales still gets a zero series to draw the axis.
	r := e.expect(200, "GET", "/api/v1/dashboard/chart?range=7d", "", owner)
	series := subList(r.body, "series")
	if len(series) != 1 || series[0]["currency"] != "USD" || len(subList(series[0], "days")) != 7 {
		t.Fatalf("empty chart: %v", r.body)
	}

	esp := str(e.expect(201, "POST", "/api/v1/items", `{"name":"Espresso","price":300,"group":"coffee"}`, owner).body, "id")
	cro := str(e.expect(201, "POST", "/api/v1/items", `{"name":"Croissant","price":350,"group":"bakery"}`, owner).body, "id")
	alice := str(e.expect(201, "POST", "/api/v1/customers", `{"displayName":"Alice"}`, owner).body, "id")
	today, todayLines := e.sale(owner, alice, esp, 2)
	e.expect(200, "PATCH", "/api/v1/transactions/"+today+"/fulfillment",
		fmt.Sprintf(`{"lines":[{"lineId":%q,"status":"FULFILLED"}]}`, todayLines[0]), owner)
	recent, _ := e.sale(owner, alice, cro, 1)
	e.setTxn(recent, bson.D{{Key: "createdAt", Value: time.Now().Add(-72 * time.Hour)}})
	older, _ := e.sale(owner, alice, esp, 1)
	e.setTxn(older, bson.D{{Key: "createdAt", Value: time.Now().Add(-240 * time.Hour)}})

	r = e.expect(200, "GET", "/api/v1/dashboard/summary?range=7d", "", owner)
	cs := currencies(r)
	if len(cs) != 1 || amounts(cs[0]) != "2/3/950/600/350/0" {
		t.Fatalf("7d summary: %v", r.body)
	}
	if prev := cs[0]["previous"].(map[string]any); num(prev, "transactions") != 1 || num(prev, "total") != 300 {
		t.Errorf("previous period: %v", prev)
	}
	if num(r.body, "pendingOrders") != 2 {
		t.Errorf("pendingOrders = %d", num(r.body, "pendingOrders"))
	}
	if groups := subList(cs[0], "groups"); len(groups) != 2 || groups[0]["key"] != "coffee" {
		t.Errorf("groups: %v", groups)
	}

	r = e.expect(200, "GET", "/api/v1/dashboard/chart?range=30d", "", owner)
	days := subList(subList(r.body, "series")[0], "days")
	var sum int64
	for _, d := range days {
		sum += num(d, "total")
	}
	if len(days) != 30 || num(days[29], "total") != 600 || sum != 1250 || days[29]["date"] != r.body["end"] {
		t.Errorf("30d chart: %d days, last %v, sum %d", len(days), days[len(days)-1], sum)
	}

	e.expect(400, "GET", "/api/v1/dashboard/chart?range=1y", "", owner)
	e.expect(400, "GET", "/api/v1/dashboard/summary?groupBy=colour", "", owner)
}
