package services

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"pams/internal/apperr"
	"pams/internal/authz"
	"pams/internal/db"
	"pams/internal/models"
	"pams/internal/store"
	"pams/internal/utils"
)

const (
	defaultTxnPage = 50
	maxTxnPage     = 100
	// MaxLineQuantity and MaxTotal keep every amount well inside
	// JavaScript's safe-integer range (2^53).
	MaxLineQuantity = 10_000
	MaxTotal        = 1_000_000_000_000_000
)

var errTxnNotFound = apperr.NotFound("transaction not found")

type TransactionService struct{ catalog }

func NewTransactionService(d *db.DB, st *store.Store) *TransactionService {
	return &TransactionService{catalog{db: d, st: st, now: time.Now}}
}

// ---- inputs ----

type LineInput struct {
	ItemID   string `json:"itemId" validate:"required,objectid"`
	Quantity int64  `json:"quantity" validate:"gte=1,lte=10000"`
}

// TransactionInput records a sale. The server snapshots the customer and
// items, computes the total and copies the org's currency. Repeated items
// are merged into one line.
type TransactionInput struct {
	CustomerID string      `json:"customerId" validate:"required,objectid"`
	Lines      []LineInput `json:"lines" validate:"required,min=1,max=100,dive"`
}

func (in *TransactionInput) Normalize() {
	in.CustomerID = strings.ToLower(strings.TrimSpace(in.CustomerID))
	for i := range in.Lines {
		in.Lines[i].ItemID = strings.ToLower(strings.TrimSpace(in.Lines[i].ItemID))
	}
}

// LineEdit is one line of the desired state in an edit: an existing line
// (LineID) with a possibly new quantity, or a new line (ItemID).
type LineEdit struct {
	LineID   string `json:"lineId" validate:"omitempty,objectid"`
	ItemID   string `json:"itemId" validate:"omitempty,objectid"`
	Quantity int64  `json:"quantity" validate:"gte=1,lte=10000"`
}

// TransactionEdit changes a transaction. Version must be the version the
// client last saw. Lines, when given, is the complete new list: existing
// lines left out are removed. Only PENDING lines can change or be removed.
type TransactionEdit struct {
	Version    *int64      `json:"version" validate:"required"`
	CustomerID *string     `json:"customerId" validate:"omitnil,objectid"`
	Lines      *[]LineEdit `json:"lines" validate:"omitnil,max=100,dive"`
}

func (in *TransactionEdit) Normalize() {
	if in.CustomerID != nil {
		*in.CustomerID = strings.ToLower(strings.TrimSpace(*in.CustomerID))
	}
	if in.Lines != nil {
		for i := range *in.Lines {
			l := &(*in.Lines)[i]
			l.LineID = strings.ToLower(strings.TrimSpace(l.LineID))
			l.ItemID = strings.ToLower(strings.TrimSpace(l.ItemID))
		}
	}
}

type DeprecateInput struct {
	Reason string `json:"reason" validate:"required,min=3,max=500"`
}

func (in *DeprecateInput) Normalize() { in.Reason = strings.TrimSpace(in.Reason) }

type TransactionQuery struct {
	Start, End string // YYYY-MM-DD in the org's timezone, both inclusive
	Status     string
	CustomerID string
	Deprecated string
	After      string
	Limit      int
}

// ---- reads ----

func (s *TransactionService) Get(ctx context.Context, orgID, id models.ID) (*models.Transaction, error) {
	t, err := s.st.Transactions.ByID(ctx, orgID, id)
	if errors.Is(err, store.ErrNotFound) {
		return nil, errTxnNotFound
	}
	return t, err
}

// List returns transactions newest first. Dates are calendar days in the
// org's timezone.
func (s *TransactionService) List(ctx context.Context, orgID models.ID, q TransactionQuery) (*Page[models.Transaction], error) {
	fields := map[string]string{}
	sq := store.TxnQuery{Limit: clampLimit(q.Limit, defaultTxnPage, maxTxnPage)}

	switch st := strings.ToUpper(q.Status); st {
	case "", models.LinePending, models.LineFulfilled, models.LineFailed:
		sq.Status = st
	default:
		fields["status"] = "must be one of: PENDING, FULFILLED, FAILED"
	}
	switch q.Deprecated {
	case "", store.DeprecatedExclude, store.DeprecatedInclude, store.DeprecatedOnly:
		sq.Deprecated = q.Deprecated
	default:
		fields["deprecated"] = "must be one of: exclude, include, only"
	}
	if q.CustomerID != "" {
		id, err := bson.ObjectIDFromHex(q.CustomerID)
		if err != nil {
			fields["customerId"] = "must be a valid id"
		}
		sq.CustomerID = id
	}
	if q.After != "" {
		c, err := store.ParseTimeCursor(q.After)
		if err != nil {
			fields["after"] = "is not a valid cursor"
		}
		sq.After = c
	}
	if q.Start != "" || q.End != "" {
		org, err := s.st.Orgs.ByID(ctx, orgID)
		if err != nil {
			return nil, err
		}
		loc, err := utils.LoadTimezone(org.Timezone)
		if err != nil {
			return nil, fmt.Errorf("org %s timezone: %w", orgID.Hex(), err)
		}
		if q.Start != "" {
			if sq.From, err = utils.ParseDate(q.Start, loc); err != nil {
				fields["start"] = "must be a date like 2026-01-31"
			}
		}
		if q.End != "" {
			if end, err := utils.ParseDate(q.End, loc); err != nil {
				fields["end"] = "must be a date like 2026-01-31"
			} else {
				sq.To = time.Date(end.Year(), end.Month(), end.Day()+1, 0, 0, 0, 0, loc)
			}
		}
		if !sq.From.IsZero() && !sq.To.IsZero() && !sq.To.After(sq.From) {
			fields["end"] = "must not be before the start date"
		}
	}
	if len(fields) > 0 {
		return nil, apperr.Invalid(fields)
	}

	limit := sq.Limit
	sq.Limit++
	rows, err := s.st.Transactions.List(ctx, orgID, sq)
	if err != nil {
		return nil, err
	}
	return pageOf(rows, limit, func(t models.Transaction) string {
		return store.TimeCursor{At: t.CreatedAt, ID: t.ID}.String()
	}), nil
}

// ---- writes ----

func (s *TransactionService) Create(ctx context.Context, p *authz.Principal, in TransactionInput) (*models.Transaction, error) {
	org, err := s.st.Orgs.ByID(ctx, p.OrgID)
	if err != nil {
		return nil, err
	}
	customer, err := s.customerRef(ctx, p.OrgID, in.CustomerID)
	if err != nil {
		return nil, err
	}

	// Merge repeated items, keeping the first occurrence's position.
	type want struct {
		itemID models.ID
		qty    int64
		index  int // first input index, for error messages
	}
	var wants []*want
	byItem := map[models.ID]*want{}
	for i, l := range in.Lines {
		id, _ := bson.ObjectIDFromHex(l.ItemID) // validated
		if w, ok := byItem[id]; ok {
			w.qty += l.Quantity
			continue
		}
		w := &want{itemID: id, qty: l.Quantity, index: i}
		byItem[id] = w
		wants = append(wants, w)
	}
	ids := make([]models.ID, len(wants))
	for i, w := range wants {
		ids[i] = w.itemID
	}
	items, err := s.itemsByID(ctx, p.OrgID, ids)
	if err != nil {
		return nil, err
	}

	now := s.now().UTC()
	lines := make([]models.LineItem, 0, len(wants))
	fields := map[string]string{}
	for _, w := range wants {
		it, ok := items[w.itemID]
		switch {
		case !ok:
			fields[fmt.Sprintf("lines[%d].itemId", w.index)] = "item not found"
		case w.qty > MaxLineQuantity:
			fields[fmt.Sprintf("lines[%d].quantity", w.index)] = fmt.Sprintf("must be at most %d in total for this item", MaxLineQuantity)
		default:
			lines = append(lines, newLine(it, w.qty, p, now))
		}
	}
	if len(fields) > 0 {
		return nil, apperr.Invalid(fields)
	}
	total, err := totalOf(lines)
	if err != nil {
		return nil, err
	}

	t := &models.Transaction{
		ID: bson.NewObjectID(), OrgID: p.OrgID, Customer: *customer, LineItems: lines,
		Currency: org.Currency, Total: total, Version: 1,
		CreatedAt: now, CreatedBy: p.UserID, CreatedByName: p.Name,
		UpdatedAt: now, UpdatedBy: p.UserID, UpdatedByName: p.Name,
	}
	summary := fmt.Sprintf("%s: %s (%s)", t.Customer.DisplayName, describeLines(lines), utils.FormatMinor(total, t.Currency))
	err = s.db.WithTxn(ctx, func(ctx context.Context) error {
		if err := s.st.Transactions.Insert(ctx, t); err != nil {
			return err
		}
		return s.st.Audit.Insert(ctx, s.auditEntry(p, models.AuditCreate, models.EntityTransaction, t.ID, summary, nil, t, now))
	})
	if err != nil {
		return nil, err
	}
	return t, nil
}

func (s *TransactionService) Update(ctx context.Context, p *authz.Principal, id models.ID, in TransactionEdit) (*models.Transaction, error) {
	var newItemIDs []models.ID
	if in.Lines != nil {
		fields := map[string]string{}
		for i, l := range *in.Lines {
			switch {
			case (l.LineID == "") == (l.ItemID == ""):
				fields[fmt.Sprintf("lines[%d]", i)] = "must have either lineId (existing line) or itemId (new line)"
			case l.ItemID != "":
				iid, _ := bson.ObjectIDFromHex(l.ItemID)
				newItemIDs = append(newItemIDs, iid)
			}
		}
		if len(*in.Lines) == 0 {
			fields["lines"] = "a transaction needs at least one line; deprecate it instead"
		}
		if len(fields) > 0 {
			return nil, apperr.Invalid(fields)
		}
	}

	var out *models.Transaction
	err := s.db.WithTxn(ctx, func(ctx context.Context) error {
		// Check the transaction itself first, so a missing, deprecated or
		// stale one is reported before anything about the request body.
		cur, err := s.st.Transactions.ByID(ctx, p.OrgID, id)
		if errors.Is(err, store.ErrNotFound) {
			return errTxnNotFound
		}
		if err != nil {
			return err
		}
		if cur.Deprecated {
			return apperr.Conflict("deprecated transactions can't be edited")
		}
		if *in.Version != cur.Version {
			return errStaleVersion(cur.Version)
		}
		org, err := s.st.Orgs.ByID(ctx, p.OrgID)
		if err != nil {
			return err
		}
		var newCustomer *models.CustomerRef
		if in.CustomerID != nil {
			if newCustomer, err = s.customerRef(ctx, p.OrgID, *in.CustomerID); err != nil {
				return err
			}
		}
		newItems, err := s.itemsByID(ctx, p.OrgID, newItemIDs)
		if err != nil {
			return err
		}

		now := s.now().UTC()
		next := *cur
		var changes []string
		if newCustomer != nil && newCustomer.ID != cur.Customer.ID {
			next.Customer = *newCustomer
			changes = append(changes, fmt.Sprintf("customer %s → %s", cur.Customer.DisplayName, newCustomer.DisplayName))
		}
		if in.Lines != nil {
			lines, lineChanges, err := applyLineEdits(cur, *in.Lines, newItems, org.Currency, p, now)
			if err != nil {
				return err
			}
			if len(lineChanges) > 0 {
				next.LineItems = lines
				if next.Total, err = totalOf(lines); err != nil {
					return err
				}
				changes = append(changes, lineChanges...)
			}
		}
		if len(changes) == 0 {
			out = cur
			return nil
		}
		next.Version++
		next.UpdatedAt, next.UpdatedBy, next.UpdatedByName = now, p.UserID, p.Name
		if err := s.st.Transactions.Replace(ctx, p.OrgID, &next, cur.Version); err != nil {
			if errors.Is(err, store.ErrVersionConflict) {
				return errStaleVersion(cur.Version + 1)
			}
			return err
		}
		if next.Total != cur.Total {
			changes = append(changes, fmt.Sprintf("total %s → %s",
				utils.FormatMinor(cur.Total, cur.Currency), utils.FormatMinor(next.Total, next.Currency)))
		}
		summary := strings.Join(changes, "; ")
		if err := s.st.Audit.Insert(ctx, s.auditEntry(p, models.AuditUpdate, models.EntityTransaction, id, summary, cur, &next, now)); err != nil {
			return err
		}
		out = &next
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// applyLineEdits turns the desired line list into new line items, enforcing
// that only PENDING lines change or disappear. It returns human-readable
// change descriptions for the audit log (none means no line changed).
func applyLineEdits(cur *models.Transaction, edits []LineEdit, items map[models.ID]*models.Item, orgCurrency string, p *authz.Principal, now time.Time) ([]models.LineItem, []string, error) {
	existing := make(map[models.ID]models.LineItem, len(cur.LineItems))
	for _, l := range cur.LineItems {
		existing[l.LineID] = l
	}
	kept := map[models.ID]bool{}
	lines := make([]models.LineItem, 0, len(edits))
	var changes []string
	fields := map[string]string{}
	conflict := false
	reorder := false

	for i, e := range edits {
		key := fmt.Sprintf("lines[%d]", i)
		if e.ItemID != "" {
			iid, _ := bson.ObjectIDFromHex(e.ItemID)
			it, ok := items[iid]
			switch {
			case !ok:
				fields[key+".itemId"] = "item not found"
			case orgCurrency != cur.Currency:
				fields[key+".itemId"] = fmt.Sprintf("can't add items: this transaction is in %s but the organization now uses %s", cur.Currency, orgCurrency)
				conflict = true
			default:
				l := newLine(it, e.Quantity, p, now)
				lines = append(lines, l)
				changes = append(changes, fmt.Sprintf("added %s ×%d", l.Name, l.Quantity))
			}
			continue
		}
		lid, _ := bson.ObjectIDFromHex(e.LineID)
		old, ok := existing[lid]
		switch {
		case !ok:
			fields[key+".lineId"] = "is not a line of this transaction"
			continue
		case kept[lid]:
			fields[key+".lineId"] = "appears more than once"
			continue
		}
		kept[lid] = true
		if len(lines) < len(cur.LineItems) && cur.LineItems[len(lines)].LineID != lid {
			reorder = true
		}
		if e.Quantity != old.Quantity {
			if old.FulfillmentStatus != models.LinePending {
				fields[key+".quantity"] = fmt.Sprintf("can't change: %s is %s", old.Name, old.FulfillmentStatus)
				conflict = true
				continue
			}
			changes = append(changes, fmt.Sprintf("%s ×%d → ×%d", old.Name, old.Quantity, e.Quantity))
			old.Quantity = e.Quantity
			old.UpdatedAt, old.UpdatedBy, old.UpdatedByName = now, p.UserID, p.Name
		}
		lines = append(lines, old)
	}
	for _, l := range cur.LineItems {
		if kept[l.LineID] {
			continue
		}
		if l.FulfillmentStatus != models.LinePending {
			fields["lines"] = fmt.Sprintf("can't remove %s: it is %s", l.Name, l.FulfillmentStatus)
			conflict = true
			continue
		}
		changes = append(changes, fmt.Sprintf("removed %s ×%d", l.Name, l.Quantity))
	}
	if len(fields) > 0 {
		e := apperr.Invalid(fields)
		if conflict {
			e = apperr.Conflict("some lines can't be changed")
			e.Fields = fields
		}
		return nil, nil, e
	}
	if len(changes) == 0 && reorder {
		changes = append(changes, "reordered lines")
	}
	return lines, changes, nil
}

func (s *TransactionService) Deprecate(ctx context.Context, p *authz.Principal, id models.ID, in DeprecateInput) (*models.Transaction, error) {
	var out *models.Transaction
	err := s.db.WithTxn(ctx, func(ctx context.Context) error {
		cur, err := s.st.Transactions.ByID(ctx, p.OrgID, id)
		if errors.Is(err, store.ErrNotFound) {
			return errTxnNotFound
		}
		if err != nil {
			return err
		}
		if cur.Deprecated {
			return apperr.Conflict("this transaction is already deprecated")
		}
		now := s.now().UTC()
		next := *cur
		next.Deprecated, next.DeprecatedReason, next.DeprecatedAt, next.DeprecatedBy = true, in.Reason, &now, p.UserID
		next.Version++
		next.UpdatedAt, next.UpdatedBy, next.UpdatedByName = now, p.UserID, p.Name
		if err := s.st.Transactions.Replace(ctx, p.OrgID, &next, cur.Version); err != nil {
			if errors.Is(err, store.ErrVersionConflict) {
				return errStaleVersion(cur.Version + 1)
			}
			return err
		}
		if err := s.st.Audit.Insert(ctx, s.auditEntry(p, models.AuditDeprecate, models.EntityTransaction, id, "deprecated: "+in.Reason, cur, &next, now)); err != nil {
			return err
		}
		out = &next
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// ---- helpers ----

func errStaleVersion(current int64) error {
	return apperr.Conflict("this transaction was changed by someone else; reload it and try again").
		WithDetail("currentVersion", current)
}

func (s *TransactionService) customerRef(ctx context.Context, orgID models.ID, hexID string) (*models.CustomerRef, error) {
	id, err := bson.ObjectIDFromHex(hexID)
	if err != nil {
		return nil, apperr.Invalid(map[string]string{"customerId": "must be a valid id"})
	}
	c, err := s.st.Customers.ByID(ctx, orgID, id)
	if errors.Is(err, store.ErrNotFound) {
		return nil, apperr.Invalid(map[string]string{"customerId": "customer not found"})
	}
	if err != nil {
		return nil, err
	}
	ref := c.Ref()
	return &ref, nil
}

func (s *TransactionService) itemsByID(ctx context.Context, orgID models.ID, ids []models.ID) (map[models.ID]*models.Item, error) {
	found, err := s.st.Items.ByIDs(ctx, orgID, ids)
	if err != nil {
		return nil, err
	}
	m := make(map[models.ID]*models.Item, len(found))
	for i := range found {
		m[found[i].ID] = &found[i]
	}
	return m, nil
}

// newLine snapshots an item into a fresh PENDING line.
func newLine(it *models.Item, qty int64, p *authz.Principal, now time.Time) models.LineItem {
	tags := append([]string{}, it.Tags...)
	return models.LineItem{
		LineID: bson.NewObjectID(), ItemID: it.ID, Name: it.Name, Price: it.Price,
		Group: it.Group, Tags: tags, Quantity: qty, FulfillmentStatus: models.LinePending,
		UpdatedAt: now, UpdatedBy: p.UserID, UpdatedByName: p.Name,
	}
}

func totalOf(lines []models.LineItem) (int64, error) {
	var total int64
	for _, l := range lines {
		total += l.Price * l.Quantity // each term <= 1e11 * 1e4, no overflow
		if total > MaxTotal {
			return 0, apperr.Invalid(map[string]string{"lines": "the total is too large"})
		}
	}
	return total, nil
}

// describeLines renders "Espresso ×2, Croissant ×1" for audit summaries.
func describeLines(lines []models.LineItem) string {
	parts := make([]string, len(lines))
	for i, l := range lines {
		parts[i] = fmt.Sprintf("%s ×%d", l.Name, l.Quantity)
	}
	return strings.Join(parts, ", ")
}
