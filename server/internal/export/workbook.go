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
	SummarySheet = "Summary"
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
	GroupBy     string // analytics.GroupByGroup or GroupByTags
	Currencies  []analytics.CurrencySummary
	GeneratedAt time.Time
	GeneratedBy string
	// Lines streams the period's line items, oldest first.
	Lines func(fn func(*store.ReportLine) error) error
}

// Workbook builds the report: a Summary sheet with one block per currency,
// and one sheet per group (or tag) listing its lines when there are at least
// two; with fewer, the lines are listed on the Summary sheet instead.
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
	taken := map[string]bool{strings.ToLower(SummarySheet): true, "history": true}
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

type lineTotals struct{ quantity, amount int64 }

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
	perGroup := len(keys) >= 2
	summary, err := b.newSheet(SummarySheet, !perGroup)
	if err != nil {
		return err
	}
	if err := b.writeSummary(summary); err != nil {
		return err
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

	all := []*sheet{summary}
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
	{"Quantity", 10}, {"Unit price", 12}, {"Line total", 13}, {"Currency", 10}, {"Status", 11},
	{"Status set by", 18}, {"Recorded by", 18},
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
	for i, w := range []float64{24, 13, 11, 15, 15, 15, 15} {
		if err := sw.SetColWidth(i+1, i+1, w); err != nil {
			return nil, err
		}
	}
	return s, nil
}

func (b *book) writeSummary(s *sheet) error {
	in := b.in
	label := "Item group"
	if in.GroupBy == analytics.GroupByTags {
		label = "Tag"
	}
	rows := [][]any{
		{excelize.Cell{StyleID: b.styles.title, Value: in.OrgName + " — sales report"}},
		nil,
		{excelize.Cell{StyleID: b.styles.bold, Value: "Period"}, periodLabel(in.Period)},
		{excelize.Cell{StyleID: b.styles.bold, Value: "Timezone"}, in.Period.Loc.String()},
		{excelize.Cell{StyleID: b.styles.bold, Value: "Grouped by"}, label},
		{excelize.Cell{StyleID: b.styles.bold, Value: "Generated"},
			fmt.Sprintf("%s by %s", in.GeneratedAt.In(in.Period.Loc).Format("2 Jan 2006 15:04"), in.GeneratedBy)},
		nil,
		{excelize.Cell{StyleID: b.styles.note, Value: "Deprecated transactions are excluded. Each currency is totalled separately; amounts in different currencies are never added together."}},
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
	allLabel := "All groups"
	if in.GroupBy == analytics.GroupByTags {
		allLabel = "All lines"
	}
	for i, c := range in.Currencies {
		if i > 0 {
			s.skip()
		}
		money, moneyBold := b.moneyStyles(c.Currency)
		if err := s.add(excelize.Cell{StyleID: b.styles.bold, Value: "Currency: " + c.Currency}); err != nil {
			return err
		}
		if err := s.add(h(label), h("Transactions"), h("Quantity"), h("Total"), h("Fulfilled"), h("Pending"), h("Failed")); err != nil {
			return err
		}
		row := func(name string, a analytics.Amounts, nameStyle, count, amount int) error {
			return s.add(
				excelize.Cell{StyleID: nameStyle, Value: name},
				excelize.Cell{StyleID: count, Value: a.Transactions},
				excelize.Cell{StyleID: count, Value: a.Quantity},
				excelize.Cell{StyleID: amount, Value: major(a.Total, c.Currency)},
				excelize.Cell{StyleID: amount, Value: major(a.Fulfilled, c.Currency)},
				excelize.Cell{StyleID: amount, Value: major(a.Pending, c.Currency)},
				excelize.Cell{StyleID: amount, Value: major(a.Failed, c.Currency)},
			)
		}
		for _, g := range c.Groups {
			if err := row(groupLabel(g.Key, in.GroupBy), g.Amounts, 0, b.styles.count, money); err != nil {
				return err
			}
		}
		if err := row(allLabel, c.Amounts, b.styles.bold, b.styles.countBold, moneyBold); err != nil {
			return err
		}
	}
	return nil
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
	t := s.totals[l.Currency]
	if t == nil {
		t = &lineTotals{}
		s.totals[l.Currency] = t
		s.order = append(s.order, l.Currency)
	}
	t.quantity += l.Quantity
	t.amount += l.Price * l.Quantity
	return s.add(
		excelize.Cell{StyleID: b.styles.datetime, Value: wallClock(l.CreatedAt, b.in.Period.Loc)},
		l.TxnID.Hex(),
		l.Customer,
		l.Name,
		l.Group,
		strings.Join(l.Tags, ", "),
		excelize.Cell{StyleID: b.styles.count, Value: l.Quantity},
		excelize.Cell{StyleID: money, Value: major(l.Price, l.Currency)},
		excelize.Cell{StyleID: money, Value: major(l.Price*l.Quantity, l.Currency)},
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
