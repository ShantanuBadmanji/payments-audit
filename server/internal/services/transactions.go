package services

import (
	"context"
	"errors"
	"fmt"
	"slices"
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
	// UndoWindow is how long someone may revert their own fulfillment step
	// without the transactions:edit permission (a mis-tap at the counter).
	UndoWindow = 2 * time.Minute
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
	// CreditAmount is customer credit (minor units) to pay part of the total
	// with. Zero uses none. It can't exceed the total or the customer's balance.
	CreditAmount int64 `json:"creditAmount" validate:"gte=0,lte=1000000000000000"`
	// PaymentMethod is how the customer paid what credit didn't cover
	// (models.PaymentMethods). It is required unless credit covers the
	// whole total, and ignored then.
	PaymentMethod string `json:"paymentMethod" validate:"omitempty,oneof=CASH UPI"`
}

func (in *TransactionInput) Normalize() {
	in.CustomerID = strings.ToLower(strings.TrimSpace(in.CustomerID))
	in.PaymentMethod = strings.ToUpper(strings.TrimSpace(in.PaymentMethod))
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
// client last saw. Lines, when given, is the complete new list (see
// applyLineEdits: an order only grows). PaymentMethod corrects how the
// customer paid; it is required when an edit gives an order paid entirely
// with credit something to pay.
type TransactionEdit struct {
	Version       *int64      `json:"version" validate:"required"`
	CustomerID    *string     `json:"customerId" validate:"omitnil,objectid"`
	Lines         *[]LineEdit `json:"lines" validate:"omitnil,max=100,dive"`
	PaymentMethod *string     `json:"paymentMethod" validate:"omitnil,oneof=CASH UPI"`
}

func (in *TransactionEdit) Normalize() {
	if in.CustomerID != nil {
		*in.CustomerID = strings.ToLower(strings.TrimSpace(*in.CustomerID))
	}
	if in.PaymentMethod != nil {
		*in.PaymentMethod = strings.ToUpper(strings.TrimSpace(*in.PaymentMethod))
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

// LineStatusInput sets one line's fulfillment status.
type LineStatusInput struct {
	LineID string `json:"lineId" validate:"required,objectid"`
	Status string `json:"status" validate:"required,oneof=PENDING FULFILLED FAILED"`
	// From, when set, is the status the client last showed. If the line has
	// moved on since, the request is refused with 409, so a stale screen
	// can't silently overwrite someone else's update.
	From string `json:"from" validate:"omitempty,oneof=PENDING FULFILLED FAILED"`
}

type FulfillmentInput struct {
	Lines []LineStatusInput `json:"lines" validate:"required,min=1,max=100,dive"`
}

func (in *FulfillmentInput) Normalize() {
	for i := range in.Lines {
		l := &in.Lines[i]
		l.LineID = strings.ToLower(strings.TrimSpace(l.LineID))
		l.Status = strings.ToUpper(strings.TrimSpace(l.Status))
		l.From = strings.ToUpper(strings.TrimSpace(l.From))
	}
}

type TransactionQuery struct {
	Start, End string // YYYY-MM-DD in the org's timezone, both inclusive
	Status     string
	CustomerID string
	Deprecated string
	Shortfall  string // "open": only transactions with a shortfall awaiting a cashier
	Payment    string // CASH or UPI: paid that way; CREDIT: paid partly or wholly with credit
	Order      string // "newest" (default) or "oldest"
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

// List returns transactions newest first, or oldest first with
// Order "oldest" (the pending queue). Dates are calendar days in the org's
// timezone.
func (s *TransactionService) List(ctx context.Context, orgID models.ID, q TransactionQuery) (*Page[models.Transaction], error) {
	fields := map[string]string{}
	sq, err := s.storeQuery(ctx, orgID, q, fields)
	if err != nil {
		return nil, err
	}
	switch q.Order {
	case "", "newest":
	case "oldest":
		sq.OldestFirst = true
	default:
		fields["order"] = "must be one of: newest, oldest"
	}
	if q.After != "" {
		c, err := store.ParseTimeCursor(q.After)
		if err != nil {
			fields["after"] = "is not a valid cursor"
		}
		sq.After = c
	}
	if len(fields) > 0 {
		return nil, apperr.Invalid(fields)
	}

	limit := clampLimit(q.Limit, defaultTxnPage, maxTxnPage)
	sq.Limit = limit + 1
	rows, err := s.st.Transactions.List(ctx, orgID, sq)
	if err != nil {
		return nil, err
	}
	return pageOf(rows, limit, func(t models.Transaction) string {
		return store.TimeCursor{At: t.CreatedAt, ID: t.ID}.String()
	}), nil
}

// Count returns how many transactions match q's filters, as List would
// return across all its pages; Order, After and Limit are ignored.
func (s *TransactionService) Count(ctx context.Context, orgID models.ID, q TransactionQuery) (int64, error) {
	fields := map[string]string{}
	sq, err := s.storeQuery(ctx, orgID, q, fields)
	if err != nil {
		return 0, err
	}
	if len(fields) > 0 {
		return 0, apperr.Invalid(fields)
	}
	return s.st.Transactions.Count(ctx, orgID, sq)
}

// storeQuery parses q's filters, recording invalid ones in fields; the
// error is for failures other than validation.
func (s *TransactionService) storeQuery(ctx context.Context, orgID models.ID, q TransactionQuery, fields map[string]string) (store.TxnQuery, error) {
	var sq store.TxnQuery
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
	switch q.Shortfall {
	case "":
	case "open":
		sq.ShortfallOpen = true
	default:
		fields["shortfall"] = "must be: open"
	}
	switch pm := strings.ToUpper(q.Payment); pm {
	case "":
	case models.PaymentCash, models.PaymentUPI:
		sq.PaymentMethod = pm
	case store.PaidWithCredit:
		sq.CreditUsed = true
	default:
		fields["payment"] = "must be one of: CASH, UPI, CREDIT"
	}
	if q.CustomerID != "" {
		id, err := bson.ObjectIDFromHex(q.CustomerID)
		if err != nil {
			fields["customerId"] = "must be a valid id"
		}
		sq.CustomerID = id
	}
	if q.Start == "" && q.End == "" {
		return sq, nil
	}
	org, err := s.st.Orgs.ByID(ctx, orgID)
	if err != nil {
		return sq, err
	}
	loc, err := utils.LoadTimezone(org.Timezone)
	if err != nil {
		return sq, fmt.Errorf("org %s timezone: %w", orgID.Hex(), err)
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
	return sq, nil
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
	if in.CreditAmount > total {
		return nil, apperr.Invalid(map[string]string{"creditAmount": "can't be more than the total"})
	}
	t.CreditApplied = in.CreditAmount
	if t.Paid() > 0 {
		if in.PaymentMethod == "" {
			return nil, apperr.Invalid(map[string]string{"paymentMethod": "choose how the customer paid"})
		}
		t.PaymentMethod = in.PaymentMethod
	}
	t.SplitCredit()
	summary := fmt.Sprintf("%s: %s (%s)", t.Customer.DisplayName, describeLines(lines), utils.FormatMinor(total, t.Currency))
	if t.CreditApplied > 0 {
		summary += fmt.Sprintf(", %s paid with credit", utils.FormatMinor(t.CreditApplied, t.Currency))
	}
	if t.PaymentMethod != "" {
		summary += fmt.Sprintf(", %s by %s", utils.FormatMinor(t.Paid(), t.Currency), paymentLabels[t.PaymentMethod])
	}
	err = s.db.WithTxn(ctx, func(ctx context.Context) error {
		if err := s.st.Transactions.Insert(ctx, t); err != nil {
			return err
		}
		if t.CreditApplied > 0 {
			e := newCreditEntry(p, t.Customer.ID, models.CreditApplied, -t.CreditApplied, "", now)
			e.TxnID = t.ID
			if err := s.postCredit(ctx, p.OrgID, e, "creditAmount"); err != nil {
				return err
			}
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
			if hasCredit(cur) {
				return apperr.Conflict("can't change the customer: credit on this order belongs to " + cur.Customer.DisplayName)
			}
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
				next.SplitCredit()
				changes = append(changes, lineChanges...)
			}
		}
		// The method covers what the customer paid, so it only applies
		// when credit didn't cover everything.
		if next.Paid() > 0 {
			method := next.PaymentMethod
			if in.PaymentMethod != nil {
				method = *in.PaymentMethod
			}
			if method == "" && cur.Paid() == 0 {
				return apperr.Invalid(map[string]string{"paymentMethod": "the order now has something to pay: choose how the customer paid"})
			}
			switch {
			case method == cur.PaymentMethod:
			case cur.Paid() == 0:
				next.PaymentMethod = method
				changes = append(changes, fmt.Sprintf("%s to pay, by %s", utils.FormatMinor(next.Paid(), next.Currency), paymentLabels[method]))
			default:
				next.PaymentMethod = method
				changes = append(changes, fmt.Sprintf("paid by %s → %s", paymentLabels[cur.PaymentMethod], paymentLabels[method]))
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

// applyLineEdits turns the desired line list into new line items. An order
// can only grow: lines can be added and quantities raised on PENDING lines,
// but nothing shrinks or disappears, because the customer already paid for
// it. What can't be delivered is closed as short and becomes credit. It returns human-readable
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
		if e.Quantity < old.Quantity {
			fields[key+".quantity"] = fmt.Sprintf("can't reduce %s: the order was paid in full. Close the undelivered part as short; it becomes customer credit", old.Name)
			conflict = true
			lines = append(lines, old)
			continue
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
		fields["lines"] = fmt.Sprintf("can't remove %s: the order was paid in full. Close it as short instead; it becomes customer credit", l.Name)
		conflict = true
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
		if err := s.reverseCredit(ctx, p, cur, now); err != nil {
			return err
		}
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

// SetFulfillment changes the fulfillment status of some lines.
//
// Moving a line out of PENDING is a routine step: per the spec it is
// recorded only in the line's updatedAt/updatedBy, not in the audit log.
// Changing a line that is already FULFILLED or FAILED is a correction. It
// needs transactions:edit, except that anyone may change their own step
// within UndoWindow. Corrections are audited, except an undo back to
// PENDING within the window, which just takes back a routine step. (An undo
// of an audited correction moves away from PENDING, so it is audited too.)
//
// The request is all or nothing: if any line can't change, none does.
func (s *TransactionService) SetFulfillment(ctx context.Context, p *authz.Principal, id models.ID, in FulfillmentInput) (*models.Transaction, error) {
	var out *models.Transaction
	// No client version is needed: each line's change is absolute (and
	// guarded by From), so a concurrent write to the same transaction is
	// simply retried against the fresh copy.
	for attempt := 1; ; attempt++ {
		err := s.db.WithTxn(ctx, func(ctx context.Context) error {
			cur, err := s.st.Transactions.ByID(ctx, p.OrgID, id)
			if errors.Is(err, store.ErrNotFound) {
				return errTxnNotFound
			}
			if err != nil {
				return err
			}
			if cur.Deprecated {
				return apperr.Conflict("deprecated transactions can't be changed")
			}
			now := s.now().UTC()
			next, corrections, credits, err := applyFulfillment(cur, in.Lines, p, now)
			if err != nil {
				return err
			}
			if next == nil { // every line already had the requested status
				out = cur
				return nil
			}
			if err := s.st.Transactions.Replace(ctx, p.OrgID, next, cur.Version); err != nil {
				return err
			}
			for _, e := range credits {
				if err := s.postCredit(ctx, p.OrgID, e, ""); err != nil {
					return err
				}
				summary := fmt.Sprintf("closed as short: %s, %s credited to %s", lineLabel(next, e.LineID), utils.FormatMinor(e.Amount, next.Currency), next.Customer.DisplayName)
				if err := s.st.Audit.Insert(ctx, s.auditEntry(p, models.AuditShortApprove, models.EntityTransaction, id, summary, cur, next, now)); err != nil {
					return err
				}
			}
			if len(corrections) > 0 {
				summary := "fulfillment corrected: " + strings.Join(corrections, "; ")
				if err := s.st.Audit.Insert(ctx, s.auditEntry(p, models.AuditUpdate, models.EntityTransaction, id, summary, cur, next, now)); err != nil {
					return err
				}
			}
			out = next
			return nil
		})
		switch {
		case err == nil:
			return out, nil
		case errors.Is(err, store.ErrVersionConflict) && attempt < 3:
			continue
		case errors.Is(err, store.ErrVersionConflict):
			return nil, apperr.Conflict("this transaction is being changed by someone else; try again")
		default:
			return nil, err
		}
	}
}

// applyFulfillment returns the transaction with the requested statuses, or
// nil if nothing changes, plus audit descriptions of the corrections.
func applyFulfillment(cur *models.Transaction, edits []LineStatusInput, p *authz.Principal, now time.Time) (*models.Transaction, []string, []*models.CreditEntry, error) {
	pos := make(map[models.ID]int, len(cur.LineItems))
	for i, l := range cur.LineItems {
		pos[l.LineID] = i
	}
	next := *cur
	next.LineItems = slices.Clone(cur.LineItems)
	seen := map[models.ID]bool{}
	invalid, stale, denied := map[string]string{}, map[string]string{}, map[string]string{}
	settled, needSettle := map[string]string{}, map[string]string{}
	var corrections []string
	var credits []*models.CreditEntry
	changed := false

	for i, e := range edits {
		key := fmt.Sprintf("lines[%d]", i)
		lid, _ := bson.ObjectIDFromHex(e.LineID) // validated
		j, ok := pos[lid]
		switch {
		case !ok:
			invalid[key+".lineId"] = "is not a line of this transaction"
			continue
		case seen[lid]:
			invalid[key+".lineId"] = "appears more than once"
			continue
		}
		seen[lid] = true
		l := &next.LineItems[j]
		if e.From != "" && e.From != l.FulfillmentStatus {
			stale[key+".from"] = fmt.Sprintf("%s is now %s (by %s)", l.Name, l.FulfillmentStatus, l.UpdatedByName)
			continue
		}
		if e.Status == l.FulfillmentStatus {
			continue
		}
		if l.ShortQty > 0 {
			settled[key+".status"] = fmt.Sprintf("%s was closed as short and credited to the customer; adjust their credit instead", l.Name)
			continue
		}
		if e.Status == models.LineFailed && !p.Can(authz.TransactionsSettle) {
			needSettle[key+".status"] = fmt.Sprintf("failed items become customer credit; ask a cashier to close %s as short", l.Name)
			continue
		}
		if l.FulfillmentStatus != models.LinePending {
			ownRecent := isOwnRecentStep(p, l, now)
			if !ownRecent && !p.Can(authz.TransactionsEdit) {
				denied[key+".status"] = fmt.Sprintf("%s is already %s; ask a manager to correct it", l.Name, l.FulfillmentStatus)
				continue
			}
			if !ownRecent || e.Status != models.LinePending {
				corrections = append(corrections, fmt.Sprintf("%s %s → %s", l.Name, l.FulfillmentStatus, e.Status))
			}
		}
		switch e.Status {
		case models.LineFulfilled:
			l.FulfillmentStatus, l.DeliveredQty = models.LineFulfilled, l.Quantity
			l.Shortfall, l.ShortfallNote = nil, ""
		case models.LineFailed:
			l.DeliveredQty = 0 // failing a line that was marked fulfilled takes that back
			if c := settleLine(&next, l, p, now, "marked not delivered at billing"); c != nil {
				credits = append(credits, c)
			}
		default: // back to PENDING
			l.FulfillmentStatus, l.DeliveredQty = e.Status, 0
		}
		l.UpdatedAt, l.UpdatedBy, l.UpdatedByName = now, p.UserID, p.Name
		changed = true
	}

	switch {
	case len(invalid) > 0:
		return nil, nil, nil, apperr.Invalid(invalid)
	case len(stale) > 0:
		e := apperr.Conflict("some items were updated by someone else; check them and try again")
		e.Fields = stale
		return nil, nil, nil, e
	case len(settled) > 0:
		e := apperr.Conflict("some items were already closed as short")
		e.Fields = settled
		return nil, nil, nil, e
	case len(needSettle) > 0:
		e := apperr.Forbidden("failed items become customer credit, which needs the transactions:settle permission")
		e.Fields = needSettle
		return nil, nil, nil, e
	case len(denied) > 0:
		e := apperr.Forbidden(fmt.Sprintf("only your own changes can be undone, within %d minutes", int(UndoWindow.Minutes())))
		e.Fields = denied
		return nil, nil, nil, e
	case !changed:
		return nil, nil, nil, nil
	}
	next.Version++
	next.UpdatedAt, next.UpdatedBy, next.UpdatedByName = now, p.UserID, p.Name
	return &next, corrections, credits, nil
}

// isOwnRecentStep reports whether p set l's current status within UndoWindow.
func isOwnRecentStep(p *authz.Principal, l *models.LineItem, now time.Time) bool {
	return l.UpdatedBy == p.UserID && now.Sub(l.UpdatedAt) <= UndoWindow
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
