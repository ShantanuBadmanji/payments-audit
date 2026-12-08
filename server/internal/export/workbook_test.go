package export

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"
	"go.mongodb.org/mongo-driver/v2/bson"

	"pams/internal/analytics"
	"pams/internal/models"
	"pams/internal/store"
)

func TestSheetNames(t *testing.T) {
	long := strings.Repeat("a", 40)
	got := SheetNames([]string{"coffee", "a/b:c?", "Summary", "'quoted'", long, long + "x", "", "History"}, analytics.GroupByTags)
	want := map[string]string{
		"coffee":   "coffee",
		"a/b:c?":   "a-b-c-",
		"Summary":  "Summary (2)",
		"'quoted'": "quoted",
		long:       strings.Repeat("a", 31),
		long + "x": strings.Repeat("a", 27) + " (2)",
		"":         "Untagged",
		"History":  "History (2)",
	}
	for k, w := range want {
		if got[k] != w {
			t.Errorf("SheetNames[%q] = %q, want %q", k, got[k], w)
		}
		if n := len([]rune(got[k])); n > 31 {
			t.Errorf("%q is %d characters", got[k], n)
		}
	}
	// Multi-byte names are cut on character boundaries.
	if n := SheetNames([]string{strings.Repeat("é", 40)}, analytics.GroupByGroup)[strings.Repeat("é", 40)]; n != strings.Repeat("é", 31) {
		t.Errorf("unicode name = %q", n)
	}
}

func TestFilename(t *testing.T) {
	kol, _ := time.LoadLocation("Asia/Kolkata")
	day, _ := analytics.NewPeriod("2026-03-08", "2026-03-08", kol)
	rng, _ := analytics.NewPeriod("2026-03-01", "2026-03-08", kol)
	if got := Filename("Corner Café", day); got != "corner-cafe-report-2026-03-08.xlsx" {
		t.Errorf("day: %s", got)
	}
	if got := Filename("!!!", rng); got != "pams-report-2026-03-01-to-2026-03-08.xlsx" {
		t.Errorf("range: %s", got)
	}
}

// fixture: on 8 March 2026 in Kolkata, Alice's USD order (two espressos and
// a croissant, 1.00 of it paid with credit and the rest by UPI), Bob's latte
// paid in cash, and Eve's espresso in EUR from before payment methods were
// recorded.
func fixture(groupBy string) Input {
	kol, _ := time.LoadLocation("Asia/Kolkata")
	p, _ := analytics.NewPeriod("2026-03-08", "2026-03-08", kol)
	at := time.Date(2026, 3, 8, 4, 30, 0, 0, time.UTC) // 10:00 in Kolkata
	t1, t2, t3 := bson.NewObjectID(), bson.NewObjectID(), bson.NewObjectID()
	lines := []store.ReportLine{
		{TxnID: t1, CreatedAt: at, CreatedByName: "Cass", Customer: "Alice", Currency: "USD", Name: "Espresso", Group: "coffee", Tags: []string{"hot"}, Price: 300, Quantity: 2, Status: models.LineFulfilled, UpdatedByName: "Otto", PaymentMethod: models.PaymentUPI, CreditShare: 63},
		{TxnID: t1, CreatedAt: at, CreatedByName: "Cass", Customer: "Alice", Currency: "USD", Name: "Croissant", Group: "bakery", Price: 350, Quantity: 1, Status: models.LinePending, UpdatedByName: "Cass", PaymentMethod: models.PaymentUPI, CreditShare: 37},
		{TxnID: t2, CreatedAt: at.Add(time.Hour), CreatedByName: "Cass", Customer: "Bob", Currency: "USD", Name: "Latte", Group: "coffee", Tags: []string{"hot", "milk"}, Price: 450, Quantity: 1, Status: models.LineFailed, UpdatedByName: "Cass", PaymentMethod: models.PaymentCash},
		{TxnID: t3, CreatedAt: at.Add(2 * time.Hour), CreatedByName: "Cass", Customer: "Eve", Currency: "EUR", Name: "Espresso", Group: "coffee", Price: 250, Quantity: 1, Status: models.LinePending},
	}
	txns := []store.ReportTxn{
		{ID: t1, CreatedAt: at, CreatedByName: "Cass", Customer: "Alice", Currency: "USD", Total: 950, CreditApplied: 100, PaymentMethod: models.PaymentUPI},
		{ID: t2, CreatedAt: at.Add(time.Hour), CreatedByName: "Cass", Customer: "Bob", Currency: "USD", Total: 450, PaymentMethod: models.PaymentCash},
		{ID: t3, CreatedAt: at.Add(2 * time.Hour), CreatedByName: "Cass", Customer: "Eve", Currency: "EUR", Total: 250},
	}
	paid := func(cash, upi, credit, none int64) map[string]int64 {
		return map[string]int64{"CASH": cash, "UPI": upi, "CREDIT": credit, "NONE": none}
	}
	cs := []analytics.CurrencySummary{
		{Currency: "USD", Amounts: analytics.Amounts{Transactions: 2, Quantity: 4, Total: 1400, Fulfilled: 600, Pending: 350, Failed: 450, PaidWith: paid(450, 850, 100, 0)},
			Payments: []analytics.PaymentRow{{Method: "CASH", Transactions: 1, Amount: 450}, {Method: "UPI", Transactions: 1, Amount: 850}, {Method: "CREDIT", Transactions: 1, Amount: 100}},
			Groups: []analytics.GroupRow{
				{Key: "coffee", Amounts: analytics.Amounts{Transactions: 2, Quantity: 3, Total: 1050, Fulfilled: 600, Failed: 450, PaidWith: paid(450, 537, 63, 0)}},
				{Key: "bakery", Amounts: analytics.Amounts{Transactions: 1, Quantity: 1, Total: 350, Pending: 350, PaidWith: paid(0, 313, 37, 0)}},
			}},
		{Currency: "EUR", Amounts: analytics.Amounts{Transactions: 1, Quantity: 1, Total: 250, Pending: 250, PaidWith: paid(0, 0, 0, 250)},
			Payments: []analytics.PaymentRow{{Method: "CASH"}, {Method: "UPI"}, {Method: "NONE", Transactions: 1, Amount: 250}},
			Groups:   []analytics.GroupRow{{Key: "coffee", Amounts: analytics.Amounts{Transactions: 1, Quantity: 1, Total: 250, Pending: 250, PaidWith: paid(0, 0, 0, 250)}}}},
	}
	switch groupBy {
	case analytics.GroupByItem:
		cs[0].Groups = []analytics.GroupRow{
			{Key: "e1", Name: "Espresso", Group: "coffee", Amounts: analytics.Amounts{Transactions: 1, Quantity: 2, Total: 600, Fulfilled: 600, PaidWith: paid(0, 537, 63, 0)}},
			{Key: "l1", Name: "Latte", Group: "coffee", Amounts: analytics.Amounts{Transactions: 1, Quantity: 1, Total: 450, Failed: 450, PaidWith: paid(450, 0, 0, 0)}},
			{Key: "c1", Name: "Croissant", Group: "bakery", Amounts: analytics.Amounts{Transactions: 1, Quantity: 1, Total: 350, Pending: 350, PaidWith: paid(0, 313, 37, 0)}},
		}
		cs[1].Groups = []analytics.GroupRow{{Key: "e1", Name: "Espresso", Group: "coffee", Amounts: cs[1].Amounts}}
	case analytics.GroupByTags:
		cs[0].Groups = []analytics.GroupRow{
			{Key: "hot", Amounts: analytics.Amounts{Transactions: 2, Quantity: 3, Total: 1050}},
			{Key: "milk", Amounts: analytics.Amounts{Transactions: 1, Quantity: 1, Total: 450}},
			{Key: "", Amounts: analytics.Amounts{Transactions: 1, Quantity: 1, Total: 350}},
		}
		cs[1].Groups = []analytics.GroupRow{{Key: "", Amounts: analytics.Amounts{Transactions: 1, Quantity: 1, Total: 250}}}
	}
	return Input{
		OrgName: "Corner Café", Period: p, GroupBy: groupBy, Currencies: cs,
		GeneratedAt: at, GeneratedBy: "Manny",
		Lines: func(fn func(*store.ReportLine) error) error {
			for i := range lines {
				if err := fn(&lines[i]); err != nil {
					return err
				}
			}
			return nil
		},
		Transactions: func(fn func(*store.ReportTxn) error) error {
			for i := range txns {
				if err := fn(&txns[i]); err != nil {
					return err
				}
			}
			return nil
		},
	}
}

// reopen writes the workbook and reads it back, as a user's Excel would.
func reopen(t *testing.T, in Input) *excelize.File {
	t.Helper()
	f, err := Workbook(in)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	out, err := excelize.OpenReader(&buf)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = out.Close() })
	return out
}

func rows(t *testing.T, f *excelize.File, sheet string) [][]string {
	t.Helper()
	r, err := f.GetRows(sheet)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// find returns the first row whose first cell is label.
func find(rs [][]string, label string) []string {
	for _, r := range rs {
		if len(r) > 0 && r[0] == label {
			return r
		}
	}
	return nil
}

func TestWorkbookByGroup(t *testing.T) {
	f := reopen(t, fixture(analytics.GroupByGroup))
	if got := strings.Join(f.GetSheetList(), ","); got != "Summary,Payments,bakery,coffee" {
		t.Fatalf("sheets = %s", got)
	}

	sum := rows(t, f, "Summary")
	if sum[0][0] != "Corner Café — sales report" || find(sum, "Period")[1] != "8 Mar 2026" || find(sum, "Timezone")[1] != "Asia/Kolkata" {
		t.Errorf("summary header: %q", sum[:6])
	}
	// One block per currency; amounts in major units with the currency's decimals.
	// Payments add up to the total; then the breakdown with a column per
	// payment source the currency used.
	if got := strings.Join(find(sum, "Paid with"), "|") + " / " + strings.Join(find(sum, "Cash"), "|") + " / " +
		strings.Join(find(sum, "UPI"), "|") + " / " + strings.Join(find(sum, "Customer credit"), "|") + " / " +
		strings.Join(find(sum, "Total sales"), "|"); got != "Paid with|Orders|Amount / Cash|1|4.50 / UPI|1|8.50 / Customer credit|1|1.00 / Total sales|2|14.00" {
		t.Errorf("USD payments = %s", got)
	}
	if r := find(sum, "Item group"); strings.Join(r, "|") != "Item group|Transactions|Quantity|Total|Fulfilled|Pending|Failed|Cash|UPI|Customer credit" {
		t.Errorf("USD breakdown header = %q", r)
	}
	if r := find(sum, "coffee"); strings.Join(r, "|") != "coffee|2|3|10.50|6.00|0.00|4.50|4.50|5.37|0.63" {
		t.Errorf("USD coffee row = %q", r)
	}
	if r := find(sum, "All groups"); strings.Join(r, "|") != "All groups|2|4|14.00|6.00|3.50|4.50|4.50|8.50|1.00" {
		t.Errorf("USD total row = %q", r)
	}
	if r := find(sum, "Not recorded"); strings.Join(r, "|") != "Not recorded|1|2.50" {
		t.Errorf("EUR unrecorded payments = %q", r)
	}
	if find(sum, "Currency: EUR") == nil || find(sum, "Lines") != nil {
		t.Errorf("EUR block missing or lines listed on Summary despite group sheets")
	}

	coffee := rows(t, f, "coffee")
	if strings.Join(coffee[0][:4], "|") != "Time|Transaction|Customer|Item" {
		t.Errorf("header = %q", coffee[0])
	}
	if len(coffee) != 1+3+2 { // header, 3 lines, a total per currency
		t.Fatalf("coffee rows = %d: %q", len(coffee), coffee)
	}
	first := coffee[1]
	if first[0] != "2026-03-08 10:00" || first[2] != "Alice" || first[6] != "2" || first[7] != "3.00" || first[8] != "6.00" ||
		first[9] != "0.63" || first[10] != "UPI" || first[11] != "USD" || first[12] != "Fulfilled" || first[13] != "Otto" || first[14] != "Cass" {
		t.Errorf("first coffee line = %q", first)
	}
	if r := find(coffee, "Total USD"); r == nil || r[6] != "3" || r[8] != "10.50" || r[9] != "0.63" {
		t.Errorf("USD total = %q", r)
	}
	if r := coffee[3]; r[3] != "Espresso" || r[10] != "Not recorded" {
		t.Errorf("EUR line = %q", r)
	}
	if r := find(coffee, "Total EUR"); r == nil || r[8] != "2.50" {
		t.Errorf("EUR total = %q", r)
	}
	if bakery := rows(t, f, "bakery"); len(bakery) != 3 || bakery[1][13] != "" {
		t.Errorf("bakery = %q (pending lines have no 'status set by')", bakery)
	}
}

func TestWorkbookByTags(t *testing.T) {
	f := reopen(t, fixture(analytics.GroupByTags))
	if got := strings.Join(f.GetSheetList(), ","); got != "Summary,Payments,hot,milk,Untagged" {
		t.Fatalf("sheets = %s", got)
	}
	sum := rows(t, f, "Summary")
	if r := find(sum, "Untagged"); r == nil || find(sum, "All lines") == nil {
		t.Errorf("tag summary rows missing: %q", sum)
	}
	if !strings.Contains(strings.Join(sum[9], ""), "counts under each") {
		t.Errorf("tag note missing: %q", sum[:11])
	}
	// The Latte (hot, milk) appears on both tag sheets.
	if hot, milk := rows(t, f, "hot"), rows(t, f, "milk"); len(hot) != 1+2+1 || len(milk) != 1+1+1 || milk[1][3] != "Latte" {
		t.Errorf("hot = %q, milk = %q", hot, milk)
	}
}

func TestWorkbookSingleGroupListsLinesOnSummary(t *testing.T) {
	in := fixture(analytics.GroupByGroup)
	in.Currencies = in.Currencies[1:] // only EUR coffee
	all := in.Lines
	in.Lines = func(fn func(*store.ReportLine) error) error {
		return all(func(l *store.ReportLine) error {
			if l.Currency != "EUR" {
				return nil
			}
			return fn(l)
		})
	}
	f := reopen(t, in)
	if got := strings.Join(f.GetSheetList(), ","); got != "Summary,Payments" {
		t.Fatalf("sheets = %s (no group sheets for a single group)", got)
	}
	sum := rows(t, f, "Summary")
	if find(sum, "Lines") == nil || find(sum, "Time") == nil || find(sum, "Total EUR") == nil {
		t.Errorf("lines not listed on Summary: %q", sum)
	}
}

func TestWorkbookEmpty(t *testing.T) {
	in := fixture(analytics.GroupByGroup)
	in.Currencies = nil
	f := reopen(t, in)
	if got := strings.Join(f.GetSheetList(), ","); got != "Summary" {
		t.Fatalf("sheets = %s", got)
	}
	if find(rows(t, f, "Summary"), "No sales in this period.") == nil {
		t.Error("empty report must say so")
	}
}

func TestWorkbookPayments(t *testing.T) {
	f := reopen(t, fixture(analytics.GroupByGroup))
	pay := rows(t, f, "Payments")
	if got := strings.Join(pay[0], "|"); got != "Time|Transaction|Customer|Paid by|Total|Credit used|Paid|Currency|Recorded by" {
		t.Fatalf("header = %s", got)
	}
	if len(pay) != 1+3+2 { // header, 3 transactions, a total per currency
		t.Fatalf("rows = %q", pay)
	}
	if got := strings.Join(append(pay[1][:1:1], pay[1][2:]...), "|"); got != "2026-03-08 10:00|Alice|UPI|9.50|1.00|8.50|USD|Cass" {
		t.Errorf("Alice = %s", got)
	}
	if pay[2][3] != "Cash" || pay[3][3] != "Not recorded" {
		t.Errorf("methods = %q, %q", pay[2], pay[3])
	}
	if r := find(pay, "Total USD"); strings.Join(r, "|") != "Total USD||||14.00|1.00|13.00|USD" {
		t.Errorf("USD total = %q", r)
	}
}

func TestWorkbookByItem(t *testing.T) {
	f := reopen(t, fixture(analytics.GroupByItem))
	// Items would make too many sheets: their lines go on the Summary sheet.
	if got := strings.Join(f.GetSheetList(), ","); got != "Summary,Payments" {
		t.Fatalf("sheets = %s", got)
	}
	sum := rows(t, f, "Summary")
	if r := find(sum, "Broken down by"); r[1] != "Item" {
		t.Errorf("label = %q", r)
	}
	if r := find(sum, "Item"); strings.Join(r[:4], "|") != "Item|Group|Transactions|Quantity" {
		t.Errorf("header = %q", r)
	}
	if r := find(sum, "Espresso"); strings.Join(r, "|") != "Espresso|coffee|1|2|6.00|6.00|0.00|0.00|0.00|5.37|0.63" {
		t.Errorf("espresso = %q", r)
	}
	if find(sum, "All items") == nil || find(sum, "Lines") == nil {
		t.Errorf("summary = %q", sum)
	}
}
