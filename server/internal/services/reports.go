package services

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/xuri/excelize/v2"

	"pams/internal/analytics"
	"pams/internal/apperr"
	"pams/internal/authz"
	"pams/internal/export"
	"pams/internal/models"
	"pams/internal/store"
	"pams/internal/utils"
)

type ReportService struct {
	st  *store.Store
	now func() time.Time
}

func NewReportService(st *store.Store) *ReportService {
	return &ReportService{st: st, now: time.Now}
}

// ReportQuery selects a report: one day (Daily, Date defaults to today in
// the org's timezone) or a range of StartDate..EndDate, both inclusive.
type ReportQuery struct {
	Daily              bool
	Date               string
	StartDate, EndDate string
	GroupBy            string // "item" (default), "group" or "tags"
}

// Report is the JSON form of a report; the workbook shows the same figures.
type Report struct {
	Start       string                      `json:"start"`
	End         string                      `json:"end"`
	Timezone    string                      `json:"timezone"`
	GroupBy     string                      `json:"groupBy"`
	Currencies  []analytics.CurrencySummary `json:"currencies"`
	GeneratedAt time.Time                   `json:"generatedAt"`
}

type reportScope struct {
	org     *models.Org
	period  analytics.Period
	groupBy string
}

func (s *ReportService) scope(ctx context.Context, orgID models.ID, q ReportQuery) (*reportScope, error) {
	org, loc, err := s.orgAndZone(ctx, orgID)
	if err != nil {
		return nil, err
	}
	fields := map[string]string{}
	groupBy, ok := parseGroupBy(q.GroupBy)
	if !ok {
		fields["groupBy"] = groupByError
	}

	start, end := q.StartDate, q.EndDate
	startField, endField := "startDate", "endDate"
	if q.Daily {
		if q.Date == "" {
			q.Date = s.now().In(loc).Format(utils.DateLayout)
		}
		start, end, startField, endField = q.Date, q.Date, "date", "date"
	}
	validDate := func(v, field string) bool {
		switch _, err := utils.ParseDate(v, loc); {
		case v == "":
			fields[field] = "is required"
		case err != nil:
			fields[field] = "must be a date like 2026-01-31"
		default:
			return true
		}
		return false
	}
	var period analytics.Period
	startOK, endOK := validDate(start, startField), validDate(end, endField)
	if startOK && endOK {
		p, err := analytics.NewPeriod(start, end, loc)
		switch {
		case err != nil && start > end: // YYYY-MM-DD compares chronologically
			fields[endField] = "must not be before " + startField
		case err != nil:
			fields[endField] = fmt.Sprintf("the range can cover at most %d days", analytics.MaxDays)
		default:
			period = p
		}
	}
	if len(fields) > 0 {
		return nil, apperr.Invalid(fields)
	}
	return &reportScope{org: org, period: period, groupBy: groupBy}, nil
}

func (s *ReportService) summarize(ctx context.Context, orgID models.ID, p analytics.Period, groupBy string, withDays bool) (*store.SummaryResult, error) {
	q := store.SummaryQuery{From: p.From, To: p.To, By: groupBy}
	if withDays {
		q.Timezone = p.Loc.String()
	}
	return s.st.Transactions.Summarize(ctx, orgID, q)
}

// Report returns totals per currency, broken down by payment method, by
// group, tag or item, and by day.
func (s *ReportService) Report(ctx context.Context, orgID models.ID, q ReportQuery) (*Report, error) {
	sc, err := s.scope(ctx, orgID, q)
	if err != nil {
		return nil, err
	}
	res, err := s.summarize(ctx, orgID, sc.period, sc.groupBy, true)
	if err != nil {
		return nil, err
	}
	return &Report{
		Start: sc.period.Start, End: sc.period.End, Timezone: sc.period.Loc.String(), GroupBy: sc.groupBy,
		Currencies:  analytics.Assemble(res, sc.period, sc.org.Currency, true),
		GeneratedAt: s.now().UTC(),
	}, nil
}

// Workbook builds the report's XLSX workbook and its download filename.
// The caller must Close the file.
func (s *ReportService) Workbook(ctx context.Context, p *authz.Principal, q ReportQuery) (*excelize.File, string, error) {
	sc, err := s.scope(ctx, p.OrgID, q)
	if err != nil {
		return nil, "", err
	}
	res, err := s.summarize(ctx, p.OrgID, sc.period, sc.groupBy, false)
	if err != nil {
		return nil, "", err
	}
	f, err := export.Workbook(export.Input{
		OrgName:     sc.org.Name,
		Period:      sc.period,
		GroupBy:     sc.groupBy,
		Currencies:  analytics.Assemble(res, sc.period, sc.org.Currency, false),
		GeneratedAt: s.now(),
		GeneratedBy: p.Name,
		Lines: func(fn func(*store.ReportLine) error) error {
			return s.st.Transactions.EachReportLine(ctx, p.OrgID, sc.period.From, sc.period.To, fn)
		},
		Transactions: func(fn func(*store.ReportTxn) error) error {
			return s.st.Transactions.EachReportTxn(ctx, p.OrgID, sc.period.From, sc.period.To, fn)
		},
	})
	if errors.Is(err, export.ErrTooManyRows) {
		return nil, "", apperr.BadRequest("this report has too many lines for one Excel sheet; choose a shorter range")
	}
	if err != nil {
		return nil, "", err
	}
	return f, export.Filename(sc.org.Name, sc.period), nil
}

// ---- dashboard ----

// DashboardCurrency is one currency's figures for the current period, with
// the previous period's totals for comparison.
type DashboardCurrency struct {
	analytics.CurrencySummary
	Previous analytics.Amounts `json:"previous"`
}

type DashboardSummary struct {
	Range         string `json:"range"`
	Start         string `json:"start"`
	End           string `json:"end"`
	PreviousStart string `json:"previousStart"`
	PreviousEnd   string `json:"previousEnd"`
	// PreviousUntil is set when the previous period is cut short to match a
	// day still in progress ("today" compares with yesterday up to this time).
	PreviousUntil *time.Time          `json:"previousUntil,omitempty"`
	Timezone      string              `json:"timezone"`
	GroupBy       string              `json:"groupBy"`
	Currencies    []DashboardCurrency `json:"currencies"`
	// PendingOrders counts transactions (of any date) with items still to hand over.
	PendingOrders int64 `json:"pendingOrders"`
}

type ChartSeries struct {
	Currency string          `json:"currency"`
	Days     []analytics.Day `json:"days"`
}

type DashboardChart struct {
	Range    string        `json:"range"`
	Start    string        `json:"start"`
	End      string        `json:"end"`
	Timezone string        `json:"timezone"`
	Series   []ChartSeries `json:"series"`
}

var dashboardRanges = map[string]int{"today": 1, "7d": 7, "30d": 30}

func parseRange(r string) (string, int, error) {
	if r == "" {
		r = "7d"
	}
	n, ok := dashboardRanges[r]
	if !ok {
		return "", 0, apperr.Invalid(map[string]string{"range": "must be one of: today, 7d, 30d"})
	}
	return r, n, nil
}

// DashboardSummary returns today, or the last 7 or 30 days (including today),
// per currency, compared with the period before. Today is compared with
// yesterday up to the same time of day.
func (s *ReportService) DashboardSummary(ctx context.Context, orgID models.ID, rangeParam, groupByParam string) (*DashboardSummary, error) {
	rng, n, err := parseRange(rangeParam)
	if err != nil {
		return nil, err
	}
	groupBy, ok := parseGroupBy(groupByParam)
	if !ok {
		return nil, apperr.Invalid(map[string]string{"groupBy": groupByError})
	}
	org, loc, err := s.orgAndZone(ctx, orgID)
	if err != nil {
		return nil, err
	}
	cur, prev := analytics.LastDays(n, loc, s.now())
	var prevUntil *time.Time
	if rng == "today" {
		cur, prev = analytics.SoFarToday(loc, s.now())
		prevUntil = &prev.To
	}
	curRes, err := s.summarize(ctx, orgID, cur, groupBy, false)
	if err != nil {
		return nil, err
	}
	prevRes, err := s.summarize(ctx, orgID, prev, groupBy, false)
	if err != nil {
		return nil, err
	}
	pending, err := s.st.Transactions.Count(ctx, orgID, store.TxnQuery{Status: models.LinePending})
	if err != nil {
		return nil, err
	}

	out := &DashboardSummary{
		Range: rng, Start: cur.Start, End: cur.End, PreviousStart: prev.Start, PreviousEnd: prev.End,
		PreviousUntil: prevUntil, Timezone: loc.String(), GroupBy: groupBy, Currencies: []DashboardCurrency{}, PendingOrders: pending,
	}
	index := map[string]int{}
	for _, c := range analytics.Assemble(curRes, cur, org.Currency, false) {
		index[c.Currency] = len(out.Currencies)
		out.Currencies = append(out.Currencies, DashboardCurrency{CurrencySummary: c})
	}
	for _, c := range analytics.Assemble(prevRes, prev, org.Currency, false) {
		i, ok := index[c.Currency]
		if !ok {
			i = len(out.Currencies)
			index[c.Currency] = i
			out.Currencies = append(out.Currencies, DashboardCurrency{
				CurrencySummary: analytics.CurrencySummary{
					Currency: c.Currency, Amounts: analytics.Amounts{PaidWith: map[string]int64{}},
					Payments: []analytics.PaymentRow{}, Groups: []analytics.GroupRow{},
				},
			})
		}
		out.Currencies[i].Previous = c.Amounts
	}
	analytics.SortCurrencies(out.Currencies, org.Currency, func(c DashboardCurrency) string { return c.Currency })
	return out, nil
}

// DashboardChart returns sales per day for the range, one series
// per currency. With no sales at all it returns a zero series in the org's
// currency, so the chart still has its time axis.
func (s *ReportService) DashboardChart(ctx context.Context, orgID models.ID, rangeParam string) (*DashboardChart, error) {
	rng, n, err := parseRange(rangeParam)
	if err != nil {
		return nil, err
	}
	org, loc, err := s.orgAndZone(ctx, orgID)
	if err != nil {
		return nil, err
	}
	cur, _ := analytics.LastDays(n, loc, s.now())
	res, err := s.summarize(ctx, orgID, cur, analytics.GroupByGroup, true)
	if err != nil {
		return nil, err
	}
	out := &DashboardChart{Range: rng, Start: cur.Start, End: cur.End, Timezone: loc.String(), Series: []ChartSeries{}}
	for _, c := range analytics.Assemble(res, cur, org.Currency, true) {
		out.Series = append(out.Series, ChartSeries{Currency: c.Currency, Days: c.Days})
	}
	if len(out.Series) == 0 {
		days := make([]analytics.Day, 0, n)
		for _, d := range cur.Dates() {
			days = append(days, analytics.Day{Date: d})
		}
		out.Series = append(out.Series, ChartSeries{Currency: org.Currency, Days: days})
	}
	return out, nil
}

// ---- helpers ----

func (s *ReportService) orgAndZone(ctx context.Context, orgID models.ID) (*models.Org, *time.Location, error) {
	org, err := s.st.Orgs.ByID(ctx, orgID)
	if err != nil {
		return nil, nil, err
	}
	loc, err := utils.LoadTimezone(org.Timezone)
	if err != nil {
		return nil, nil, fmt.Errorf("org %s timezone: %w", orgID.Hex(), err)
	}
	return org, loc, nil
}

const groupByError = "must be one of: item, group, tags"

func parseGroupBy(v string) (string, bool) {
	switch v {
	case "":
		return analytics.GroupByItem, true
	case analytics.GroupByGroup, analytics.GroupByTags, analytics.GroupByItem:
		return v, true
	}
	return "", false
}
