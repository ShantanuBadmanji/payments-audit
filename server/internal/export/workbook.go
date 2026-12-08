// Package export renders reports as XLSX workbooks.
package export

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/xuri/excelize/v2"

	"pams/internal/analytics"
	"pams/internal/models"
	"pams/internal/store"
	"pams/internal/utils"
)

const (
	SummarySheet  = "Summary"
	PaymentsSheet = "Payments"
	// maxRows stays under Excel's 1,048,576 rows per sheet, leaving room
	// for headers and totals.
	maxRows      = 1_048_000
	maxSheetName = 31
)

// ErrTooManyRows means a sheet would exceed Excel's row limit.
var ErrTooManyRows = errors.New("too many lines for one sheet")

// Input is everything a workbook shows.
type Input struct {
	OrgName     string
	Period      analytics.Period
	GroupBy     string // analytics.GroupByGroup, GroupByTags or GroupByItem
	Currencies  []analytics.CurrencySummary
	GeneratedAt time.Time
	GeneratedBy string
	// Lines streams the period's line items, oldest first.
	Lines func(fn func(*store.ReportLine) error) error
	// Transactions streams the period's transactions, oldest first.
	Transactions func(fn func(*store.ReportTxn) error) error
}

// Workbook builds the report: a Summary sheet with one block per currency
// (payments, then the breakdown), a Payments sheet listing each
// transaction's payment, and one sheet per group (or tag) listing its lines
// when there are at least two. With fewer, or a breakdown by item, the
// lines are listed on the Summary sheet instead.
func Workbook(in Input) (*excelize.File, error) {
	b := &book{f: excelize.NewFile(), in: in}
	if err := b.build(); err != nil {
		_ = b.f.Close()
		return nil, err
	}
	return b.f, nil
}

// Filename is e.g. "corner-cafe-report-2026-03-01-to-2026-03-07.xlsx".
func Filename(orgName string, p analytics.Period) string {
	base := utils.Kebab(orgName)
	if base == "" {
		base = "pams"
	}
	base = utils.TruncateSlug(base, 40)
	if p.Start == p.End {
		return fmt.Sprintf("%s-report-%s.xlsx", base, p.Start)
	}
	return fmt.Sprintf("%s-report-%s-to-%s.xlsx", base, p.Start, p.End)
}

// SheetNames maps each group key to a valid, unique sheet name: at most 31
// characters, none of : \ / ? * [ ], no leading or trailing apostrophe, and
// distinct (ignoring case) from each other and from the Summary sheet.
func SheetNames(keys []string, groupBy string) map[string]string {
	taken := map[string]bool{strings.ToLower(SummarySheet): true, strings.ToLower(PaymentsSheet): true, "history": true}
	out := make(map[string]string, len(keys))
	for _, k := range keys {
		base := sanitizeSheetName(groupLabel(k, groupBy))
		name := base
		for n := 2; taken[strings.ToLower(name)]; n++ {
			suffix := fmt.Sprintf(" (%d)", n)
			name = truncateUTF16(base, maxSheetName-len(suffix)) + suffix
		}
		taken[strings.ToLower(name)] = true
		out[k] = name
	}
	return out
}

func sanitizeSheetName(s string) string {
	s = strings.Map(func(r rune) rune {
		if strings.ContainsRune(`:\/?*[]`, r) {
			return '-'
		}
		return r
	}, s)
	s = strings.Trim(strings.TrimSpace(s), "'")
	s = strings.TrimSpace(truncateUTF16(s, maxSheetName))
	s = strings.TrimRight(s, "'")
	if s == "" {
		return "Sheet"
	}
	return s
}

// truncateUTF16 cuts s to at most n UTF-16 code units (Excel's measure)
// without splitting a character.
func truncateUTF16(s string, n int) string {
	units := 0
	for i, r := range s {
		w := len(utf16.Encode([]rune{r}))
		if units+w > n {
			return s[:i]
		}
		units += w
	}
	return s
}

func groupLabel(key, groupBy string) string {
	if key == "" && groupBy == analytics.GroupByTags {
		return "Untagged"
	}
	return key
}

// ---- building ----

type book struct {
	f      *excelize.File
	in     Input
	styles struct {
		title, bold, header, note, datetime, count, countBold int
		money, moneyBold                                      map[int]int // by minor-unit digits
	}
}

// sheet is a stream-written worksheet and its running totals per currency.
type sheet struct {
	sw     *excelize.StreamWriter
	row    int
	totals map[string]*lineTotals
	order  []string // currencies in first-seen order
}

type lineTotals struct{ quantity, amount, credit int64 }

func (s *sheet) add(cells ...any) error {
	if s.row >= maxRows {
		return ErrTooManyRows
	}
	s.row++
	cell, _ := excelize.CoordinatesToCellName(1, s.row)
	return s.sw.SetRow(cell, cells)
}

func (s *sheet) skip() { s.row++ }

func (b *book) build() error {
	if err := b.makeStyles(); err != nil {
		return err
	}
	in := b.in
	_ = b.f.SetDocProps(&excelize.DocProperties{
		Title:   fmt.Sprintf("%s sales report, %s", in.OrgName, periodLabel(in.Period)),
		Creator: "PAMS",
	})
	if err := b.f.SetSheetName("Sheet1", SummarySheet); err != nil {
		return err
	}

	keys := groupKeys(in.Currencies, in.GroupBy)
	perGroup := in.GroupBy != analytics.GroupByItem && len(keys) >= 2
	summary, err := b.newSheet(SummarySheet, !perGroup)
	if err != nil {
		return err
	}
	if err := b.writeSummary(summary); err != nil {
		return err
	}
	all := []*sheet{summary}
	if len(in.Currencies) > 0 {
		payments, err := b.writePayments()
		if err != nil {
			return err
		}
		all = append(all, payments)
	}

	groupSheets := map[string]*sheet{}
	if perGroup {
		names := SheetNames(keys, in.GroupBy)
		for _, k := range keys {
			if _, err := b.f.NewSheet(names[k]); err != nil {
				return err
			}
			s, err := b.newSheet(names[k], true)
			if err != nil {
				return err
			}
			if err := b.lineHeader(s); err != nil {
				return err
			}
			groupSheets[k] = s
		}
	} else if len(in.Currencies) > 0 {
		summary.skip()
		if err := summary.add(excelize.Cell{StyleID: b.styles.bold, Value: "Lines"}); err != nil {
			return err
		}
		if err := b.lineHeader(summary); err != nil {
			return err
		}
	}

	if len(in.Currencies) > 0 {
		err = in.Lines(func(l *store.ReportLine) error {
			if !perGroup {
				return b.writeLine(summary, l)
			}
			for _, k := range lineKeys(l, in.GroupBy) {
				if s := groupSheets[k]; s != nil {
					if err := b.writeLine(s, l); err != nil {
						return err
					}
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
	}

	if !perGroup && len(in.Currencies) > 0 {
		if err := b.lineTotals(summary); err != nil {
			return err
		}
	}
	for _, k := range keys {
		if s := groupSheets[k]; s != nil {
			if err := b.lineTotals(s); err != nil {
				return err
			}
			all = append(all, s)
		}
	}
	for _, s := range all {
		if err := s.sw.Flush(); err != nil {
			return err
		}
	}
	b.f.SetActiveSheet(0)
	return nil
}

// Column layout for line listings (also the Summary sheet's widths).
var lineColumns = []struct {
	title string
	width float64
}{
	{"Time", 18}, {"Transaction", 26}, {"Customer", 24}, {"Item", 24}, {"Group", 14}, {"Tags", 18},
	{"Quantity", 10}, {"Unit price", 12}, {"Line total", 13}, {"Credit used", 13}, {"Paid by", 15},
	{"Currency", 10}, {"Status", 11}, {"Status set by", 18}, {"Recorded by", 18},
}

// Column layout for the Payments sheet.
var paymentColumns = []struct {
	title string
	width float64
}{
	{"Time", 18}, {"Transaction", 26}, {"Customer", 24}, {"Paid by", 15}, {"Total", 13},
	{"Credit used", 13}, {"Paid", 13}, {"Currency", 10}, {"Recorded by", 18},
}

func (b *book) newSheet(name string, lineWidths bool) (*sheet, error) {
	sw, err := b.f.NewStreamWriter(name)
	if err != nil {
		return nil, err
	}
	s := &sheet{sw: sw, totals: map[string]*lineTotals{}}
	if lineWidths {
		for i, c := range lineColumns {
			w := c.width
			if i == 0 && name == SummarySheet {
				w = 24 // also holds the summary's labels and group names
			}
			if err := sw.SetColWidth(i+1, i+1, w); err != nil {
				return nil, err
			}
		}
		if name != SummarySheet {
			if err := sw.SetPanes(&excelize.Panes{Freeze: true, YSplit: 1, TopLeftCell: "A2", ActivePane: "bottomLeft"}); err != nil {
				return nil, err
			}
		}
		return s, nil
	}
	widths := []float64{24}
	if b.in.GroupBy == analytics.GroupByItem {
		widths = append(widths, 16) // the item's group
	}
	for len(widths) < 13 {
		widths = append(widths, 15)
	}
	for i, w := range widths {
		if err := sw.SetColWidth(i+1, i+1, w); err != nil {
			return nil, err
		}
	}
	return s, nil
}

// breakdownLabels names the breakdown column and its total row.
func breakdownLabels(groupBy string) (column, all string) {
	switch groupBy {
	case analytics.GroupByTags:
		return "Tag", "All lines"
	case analytics.GroupByItem:
		return "Item", "All items"
	}
	return "Item group", "All groups"
}

func (b *book) writeSummary(s *sheet) error {
	in := b.in
	label, allLabel := breakdownLabels(in.GroupBy)
	rows := [][]any{
		{excelize.Cell{StyleID: b.styles.title, Value: in.OrgName + " — sales report"}},
		nil,
		{excelize.Cell{StyleID: b.styles.bold, Value: "Period"}, periodLabel(in.Period)},
		{excelize.Cell{StyleID: b.styles.bold, Value: "Timezone"}, in.Period.Loc.String()},
		{excelize.Cell{StyleID: b.styles.bold, Value: "Broken down by"}, label},
		{excelize.Cell{StyleID: b.styles.bold, Value: "Generated"},
			fmt.Sprintf("%s by %s", in.GeneratedAt.In(in.Period.Loc).Format("2 Jan 2006 15:04"), in.GeneratedBy)},
		nil,
		{excelize.Cell{StyleID: b.styles.note, Value: "Deprecated transactions are excluded. Each currency is totalled separately; amounts in different currencies are never added together."}},
		{excelize.Cell{StyleID: b.styles.note, Value: "Payments add up to the total sold. Customer credit used on an order is split across its lines in proportion to their value."}},
	}
	if in.GroupBy == analytics.GroupByTags {
		rows = append(rows, []any{excelize.Cell{StyleID: b.styles.note,
			Value: "A line with several tags counts under each of them, so tag rows can add up to more than the total."}})
	}
	for _, r := range rows {
		if r == nil {
			s.skip()
			continue
		}
		if err := s.add(r...); err != nil {
			return err
		}
	}
	s.skip()
	if len(in.Currencies) == 0 {
		return s.add("No sales in this period.")
	}

	h := func(v string) excelize.Cell { return excelize.Cell{StyleID: b.styles.header, Value: v} }
	byItem := in.GroupBy == analytics.GroupByItem
	for i, c := range in.Currencies {
		if i > 0 {
			s.skip()
		}
		money, moneyBold := b.moneyStyles(c.Currency)
		amount := func(style int, v int64) excelize.Cell {
			return excelize.Cell{StyleID: style, Value: major(v, c.Currency)}
		}
		if err := s.add(excelize.Cell{StyleID: b.styles.bold, Value: "Currency: " + c.Currency}); err != nil {
			return err
		}

		// How customers paid; adds up to the total sold.
		if err := s.add(h("Paid with"), h("Orders"), h("Amount")); err != nil {
			return err
		}
		sources := make([]string, 0, len(c.Payments))
		for _, p := range c.Payments {
			sources = append(sources, p.Method)
			if err := s.add(paymentLabel(p.Method), excelize.Cell{StyleID: b.styles.count, Value: p.Transactions}, amount(money, p.Amount)); err != nil {
				return err
			}
		}
		if err := s.add(excelize.Cell{StyleID: b.styles.bold, Value: "Total sales"},
			excelize.Cell{StyleID: b.styles.countBold, Value: c.Transactions}, amount(moneyBold, c.Total)); err != nil {
			return err
		}
		s.skip()

		// The breakdown, with fulfillment and payment columns.
		header := []any{h(label)}
		if byItem {
			header = append(header, h("Group"))
		}
		header = append(header, h("Transactions"), h("Quantity"), h("Total"), h("Fulfilled"), h("Pending"), h("Failed"))
		for _, src := range sources {
			header = append(header, h(paymentLabel(src)))
		}
		if err := s.add(header...); err != nil {
			return err
		}
		row := func(name, group string, a analytics.Amounts, nameStyle, count, money int) error {
			cells := []any{excelize.Cell{StyleID: nameStyle, Value: name}}
			if byItem {
				cells = append(cells, excelize.Cell{StyleID: nameStyle, Value: group})
			}
			cells = append(cells,
				excelize.Cell{StyleID: count, Value: a.Transactions},
				excelize.Cell{StyleID: count, Value: a.Quantity},
				amount(money, a.Total), amount(money, a.Fulfilled), amount(money, a.Pending), amount(money, a.Failed))
			for _, src := range sources {
				cells = append(cells, amount(money, a.PaidWith[src]))
			}
			return s.add(cells...)
		}
		for _, g := range c.Groups {
			name := groupLabel(g.Key, in.GroupBy)
			if byItem && g.Name != "" {
				name = g.Name
			}
			if err := row(name, g.Group, g.Amounts, 0, b.styles.count, money); err != nil {
				return err
			}
		}
		if err := row(allLabel, "", c.Amounts, b.styles.bold, b.styles.countBold, moneyBold); err != nil {
			return err
		}
	}
	return nil
}

// writePayments adds the Payments sheet: one row per transaction with how
// it was paid, then a total per currency.
func (b *book) writePayments() (*sheet, error) {
	if _, err := b.f.NewSheet(PaymentsSheet); err != nil {
		return nil, err
	}
	sw, err := b.f.NewStreamWriter(PaymentsSheet)
	if err != nil {
		return nil, err
	}
	s := &sheet{sw: sw, totals: map[string]*lineTotals{}}
	header := make([]any, len(paymentColumns))
	for i, c := range paymentColumns {
		if err := sw.SetColWidth(i+1, i+1, c.width); err != nil {
			return nil, err
		}
		header[i] = excelize.Cell{StyleID: b.styles.header, Value: c.title}
	}
	if err := sw.SetPanes(&excelize.Panes{Freeze: true, YSplit: 1, TopLeftCell: "A2", ActivePane: "bottomLeft"}); err != nil {
		return nil, err
	}
	if err := s.add(header...); err != nil {
		return nil, err
	}
	err = b.in.Transactions(func(t *store.ReportTxn) error {
		money, _ := b.moneyStyles(t.Currency)
		paid := t.Total - t.CreditApplied
		s.tally(t.Currency, 0, t.Total, t.CreditApplied)
		return s.add(
			excelize.Cell{StyleID: b.styles.datetime, Value: wallClock(t.CreatedAt, b.in.Period.Loc)},
			t.ID.Hex(),
			t.Customer,
			paidBy(t.PaymentMethod, paid, t.CreditApplied),
			excelize.Cell{StyleID: money, Value: major(t.Total, t.Currency)},
			excelize.Cell{StyleID: money, Value: major(t.CreditApplied, t.Currency)},
			excelize.Cell{StyleID: money, Value: major(paid, t.Currency)},
			t.Currency,
			t.CreatedByName,
		)
	})
	if err != nil {
		return nil, err
	}
	for _, cur := range s.order {
		t := s.totals[cur]
		_, moneyBold := b.moneyStyles(cur)
		err := s.add(
			excelize.Cell{StyleID: b.styles.bold, Value: "Total " + cur},
			nil, nil, nil,
			excelize.Cell{StyleID: moneyBold, Value: major(t.amount, cur)},
			excelize.Cell{StyleID: moneyBold, Value: major(t.credit, cur)},
			excelize.Cell{StyleID: moneyBold, Value: major(t.amount-t.credit, cur)},
			excelize.Cell{StyleID: b.styles.bold, Value: cur},
		)
		if err != nil {
			return nil, err
		}
	}
	return s, nil
}

// tally adds to the sheet's running totals for a currency.
func (s *sheet) tally(currency string, quantity, amount, credit int64) {
	t := s.totals[currency]
	if t == nil {
		t = &lineTotals{}
		s.totals[currency] = t
		s.order = append(s.order, currency)
	}
	t.quantity += quantity
	t.amount += amount
	t.credit += credit
}

var paymentLabels = map[string]string{
	models.PaymentCash:   "Cash",
	models.PaymentUPI:    "UPI",
	store.PaidWithCredit: "Customer credit",
	store.PaidUnrecorded: "Not recorded",
}

func paymentLabel(source string) string {
	if l, ok := paymentLabels[source]; ok {
		return l
	}
	return source
}

// paidBy describes how an amount was paid: by its method, entirely with
// credit, or (for sales from before methods were recorded) unknown.
func paidBy(method string, paid, credit int64) string {
	switch {
	case method != "":
		return paymentLabel(method)
	case paid > 0:
		return paymentLabel(store.PaidUnrecorded)
	case credit > 0:
		return paymentLabel(store.PaidWithCredit)
	}
	return ""
}

func (b *book) lineHeader(s *sheet) error {
	cells := make([]any, len(lineColumns))
	for i, c := range lineColumns {
		cells[i] = excelize.Cell{StyleID: b.styles.header, Value: c.title}
	}
	return s.add(cells...)
}

var statusLabels = map[string]string{
	models.LinePending: "Pending", models.LineFulfilled: "Fulfilled", models.LineFailed: "Failed",
}

func (b *book) writeLine(s *sheet, l *store.ReportLine) error {
	money, _ := b.moneyStyles(l.Currency)
	setBy := ""
	if l.Status != models.LinePending {
		setBy = l.UpdatedByName
	}
	amount := l.Price * l.Quantity
	s.tally(l.Currency, l.Quantity, amount, l.CreditShare)
	return s.add(
		excelize.Cell{StyleID: b.styles.datetime, Value: wallClock(l.CreatedAt, b.in.Period.Loc)},
		l.TxnID.Hex(),
		l.Customer,
		l.Name,
		l.Group,
		strings.Join(l.Tags, ", "),
		excelize.Cell{StyleID: b.styles.count, Value: l.Quantity},
		excelize.Cell{StyleID: money, Value: major(l.Price, l.Currency)},
		excelize.Cell{StyleID: money, Value: major(amount, l.Currency)},
		excelize.Cell{StyleID: money, Value: major(l.CreditShare, l.Currency)},
		paidBy(l.PaymentMethod, amount-l.CreditShare, l.CreditShare),
		l.Currency,
		statusLabels[l.Status],
		setBy,
		l.CreatedByName,
	)
}

// lineTotals ends a line listing with one total row per currency.
func (b *book) lineTotals(s *sheet) error {
	if len(s.order) == 0 {
		return s.add(excelize.Cell{StyleID: b.styles.note, Value: "No lines."})
	}
	for _, cur := range s.order {
		t := s.totals[cur]
		_, moneyBold := b.moneyStyles(cur)
		err := s.add(
			excelize.Cell{StyleID: b.styles.bold, Value: "Total " + cur},
			nil, nil, nil, nil, nil,
			excelize.Cell{StyleID: b.styles.countBold, Value: t.quantity},
			nil,
			excelize.Cell{StyleID: moneyBold, Value: major(t.amount, cur)},
			excelize.Cell{StyleID: moneyBold, Value: major(t.credit, cur)},
			nil,
			excelize.Cell{StyleID: b.styles.bold, Value: cur},
		)
		if err != nil {
			return err
		}
	}
	return nil
}

func (b *book) makeStyles() error {
	f := b.f
	var err error
	style := func(s *excelize.Style) int {
		if err != nil {
			return 0
		}
		var id int
		id, err = f.NewStyle(s)
		return id
	}
	str := func(s string) *string { return &s }
	b.styles.title = style(&excelize.Style{Font: &excelize.Font{Bold: true, Size: 14}})
	b.styles.bold = style(&excelize.Style{Font: &excelize.Font{Bold: true}})
	b.styles.header = style(&excelize.Style{
		Font:   &excelize.Font{Bold: true},
		Fill:   excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"E9ECEF"}},
		Border: []excelize.Border{{Type: "bottom", Color: "ADB5BD", Style: 1}},
	})
	b.styles.note = style(&excelize.Style{Font: &excelize.Font{Italic: true, Color: "5F6368"}})
	b.styles.datetime = style(&excelize.Style{CustomNumFmt: str("yyyy-mm-dd hh:mm")})
	b.styles.count = style(&excelize.Style{NumFmt: 3})
	b.styles.countBold = style(&excelize.Style{NumFmt: 3, Font: &excelize.Font{Bold: true}})
	b.styles.money, b.styles.moneyBold = map[int]int{}, map[int]int{}
	for _, digits := range []int{0, 1, 2, 3, 4} {
		format := "#,##0"
		if digits > 0 {
			format += "." + strings.Repeat("0", digits)
		}
		b.styles.money[digits] = style(&excelize.Style{CustomNumFmt: str(format)})
		b.styles.moneyBold[digits] = style(&excelize.Style{CustomNumFmt: str(format), Font: &excelize.Font{Bold: true}})
	}
	return err
}

func (b *book) moneyStyles(code string) (int, int) {
	d := digits(code)
	if _, ok := b.styles.money[d]; !ok {
		d = 2
	}
	return b.styles.money[d], b.styles.moneyBold[d]
}

// ---- helpers ----

func digits(code string) int {
	if d, ok := utils.MinorUnits(code); ok {
		return d
	}
	return 2
}

// major converts minor units to the currency's main unit (cents to dollars).
func major(minor int64, code string) float64 {
	return float64(minor) / math.Pow10(digits(code))
}

// wallClock re-labels t's local time in loc as UTC, because excelize
// converts the absolute instant and Excel has no time zones.
func wallClock(t time.Time, loc *time.Location) time.Time {
	w := t.In(loc)
	return time.Date(w.Year(), w.Month(), w.Day(), w.Hour(), w.Minute(), w.Second(), 0, time.UTC)
}

func periodLabel(p analytics.Period) string {
	s, _ := time.Parse(utils.DateLayout, p.Start)
	e, _ := time.Parse(utils.DateLayout, p.End)
	if p.Start == p.End {
		return s.Format("2 Jan 2006")
	}
	return s.Format("2 Jan 2006") + " – " + e.Format("2 Jan 2006")
}

// groupKeys lists the distinct group keys across currencies, alphabetically
// with "untagged" last.
func groupKeys(cs []analytics.CurrencySummary, groupBy string) []string {
	seen := map[string]bool{}
	var keys []string
	for _, c := range cs {
		for _, g := range c.Groups {
			if !seen[g.Key] {
				seen[g.Key] = true
				keys = append(keys, g.Key)
			}
		}
	}
	slices.SortFunc(keys, func(a, b string) int {
		switch {
		case a == "" && b != "":
			return 1
		case b == "" && a != "":
			return -1
		}
		return strings.Compare(strings.ToLower(groupLabel(a, groupBy)), strings.ToLower(groupLabel(b, groupBy)))
	})
	return keys
}

func lineKeys(l *store.ReportLine, groupBy string) []string {
	if groupBy != analytics.GroupByTags {
		return []string{l.Group}
	}
	if len(l.Tags) == 0 {
		return []string{""}
	}
	return l.Tags
}
