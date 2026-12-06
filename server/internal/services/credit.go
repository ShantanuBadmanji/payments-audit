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

// Customer credit. A sale is paid in full when it is recorded, so whatever
// can't be delivered is not taken off the order: it is credited to the
// customer, who can use it on a later order. Every change is a ledger
// entry (store.CreditStore) written in the same database transaction as
// the change that caused it.

func newCreditEntry(p *authz.Principal, customerID models.ID, kind string, amount int64, reason string, now time.Time) *models.CreditEntry {
	return &models.CreditEntry{
		ID: bson.NewObjectID(), OrgID: p.OrgID, CustomerID: customerID, Kind: kind, Amount: amount,
		Reason: reason, CreatedAt: now, CreatedBy: p.UserID, CreatedByName: p.Name,
	}
}

// postCredit writes e, turning ledger errors into API errors. field names
// the request field to blame when the customer lacks the credit.
func (c catalog) postCredit(ctx context.Context, orgID models.ID, e *models.CreditEntry, field string) error {
	err := c.st.Credit.Post(ctx, orgID, e)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, store.ErrInsufficientCredit):
		ae := apperr.Conflict("the customer doesn't have that much credit")
		if field != "" {
			ae.Fields = map[string]string{field: "is more than the customer's credit balance"}
		}
		return ae
	case errors.Is(err, store.ErrNotFound):
		return apperr.Conflict("the customer no longer exists")
	}
	return err
}

// hasCredit reports whether credit is tied to t: used to pay for it, or
// issued from it.
func hasCredit(t *models.Transaction) bool {
	if t.CreditApplied > 0 {
		return true
	}
	for _, l := range t.LineItems {
		if l.ShortQty > 0 {
			return true
		}
	}
	return false
}

// settleLine closes the undelivered rest of l as short: the line becomes
// FULFILLED if anything was delivered, otherwise FAILED. It returns the
// credit entry for the customer, or nil when the rest is worth nothing.
// t is the transaction being changed (a copy the caller will save).
func settleLine(t *models.Transaction, l *models.LineItem, p *authz.Principal, now time.Time, reason string) *models.CreditEntry {
	short := l.Quantity - l.DeliveredQty
	l.ShortQty = short
	l.Shortfall, l.ShortfallNote = nil, ""
	l.FulfillmentStatus = models.LineFailed
	if l.DeliveredQty > 0 {
		l.FulfillmentStatus = models.LineFulfilled
	}
	l.UpdatedAt, l.UpdatedBy, l.UpdatedByName = now, p.UserID, p.Name
	if short*l.Price == 0 {
		return nil
	}
	e := newCreditEntry(p, t.Customer.ID, models.CreditShortfall, short*l.Price, reason, now)
	e.TxnID, e.LineID = t.ID, l.LineID
	return e
}

func lineLabel(t *models.Transaction, lineID models.ID) string {
	for _, l := range t.LineItems {
		if l.LineID == lineID {
			return fmt.Sprintf("%s ×%d", l.Name, l.ShortQty)
		}
	}
	return "item"
}

// reverseCredit undoes a transaction's credit when it is deprecated: credit
// used to pay for it goes back to the customer, and credit it issued is
// taken back (refused if the customer has already spent it).
func (c catalog) reverseCredit(ctx context.Context, p *authz.Principal, t *models.Transaction, now time.Time) error {
	var issued int64
	for _, l := range t.LineItems {
		issued += l.ShortQty * l.Price
	}
	if issued > 0 {
		e := newCreditEntry(p, t.Customer.ID, models.CreditReversal, -issued, "order removed: credit for undelivered items taken back", now)
		e.TxnID = t.ID
		if err := c.postCredit(ctx, p.OrgID, e, ""); err != nil {
			var ae *apperr.Error
			if errors.As(err, &ae) {
				return apperr.Conflict("can't remove this order: credit issued for its undelivered items was already used")
			}
			return err
		}
	}
	if t.CreditApplied > 0 {
		e := newCreditEntry(p, t.Customer.ID, models.CreditReversal, t.CreditApplied, "order removed: credit paid into it given back", now)
		e.TxnID = t.ID
		return c.postCredit(ctx, p.OrgID, e, "")
	}
	return nil
}

// ---- customer credit service ----

type CreditService struct{ catalog }

func NewCreditService(d *db.DB, st *store.Store) *CreditService {
	return &CreditService{catalog{db: d, st: st, now: time.Now}}
}

// CreditAdjustInput changes a balance by hand: positive adds credit,
// negative takes it back. A reason is required.
type CreditAdjustInput struct {
	Amount int64  `json:"amount" validate:"required,gte=-1000000000000000,lte=1000000000000000"`
	Reason string `json:"reason" validate:"required,min=3,max=200"`
}

func (in *CreditAdjustInput) Normalize() { in.Reason = strings.TrimSpace(in.Reason) }

// CreditView is a customer's balance with the latest ledger entries.
type CreditView struct {
	Balance int64                     `json:"balance"`
	Entries *Page[models.CreditEntry] `json:"entries"`
}

func (s *CreditService) Get(ctx context.Context, orgID, customerID models.ID, after string, limit int) (*CreditView, error) {
	cust, err := s.st.Customers.ByID(ctx, orgID, customerID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, apperr.NotFound("customer not found")
	}
	if err != nil {
		return nil, err
	}
	var cur *store.TimeCursor
	if after != "" {
		if cur, err = store.ParseTimeCursor(after); err != nil {
			return nil, apperr.Invalid(map[string]string{"after": "is not a valid cursor"})
		}
	}
	limit = clampLimit(limit, defaultTxnPage, maxTxnPage)
	rows, err := s.st.Credit.List(ctx, orgID, customerID, cur, limit+1)
	if err != nil {
		return nil, err
	}
	return &CreditView{Balance: cust.CreditBalance, Entries: pageOf(rows, limit, func(e models.CreditEntry) string {
		return store.TimeCursor{At: e.CreatedAt, ID: e.ID}.String()
	})}, nil
}

// Adjust changes a customer's balance by hand and returns the new view.
func (s *CreditService) Adjust(ctx context.Context, p *authz.Principal, customerID models.ID, in CreditAdjustInput) (*CreditView, error) {
	err := s.db.WithTxn(ctx, func(ctx context.Context) error {
		cust, err := s.st.Customers.ByID(ctx, p.OrgID, customerID)
		if errors.Is(err, store.ErrNotFound) {
			return apperr.NotFound("customer not found")
		}
		if err != nil {
			return err
		}
		org, err := s.st.Orgs.ByID(ctx, p.OrgID)
		if err != nil {
			return err
		}
		now := s.now().UTC()
		e := newCreditEntry(p, customerID, models.CreditAdjust, in.Amount, in.Reason, now)
		if err := s.postCredit(ctx, p.OrgID, e, "amount"); err != nil {
			return err
		}
		summary := fmt.Sprintf("credit %s %s: %s", signed(in.Amount, org.Currency), "for "+cust.DisplayName, in.Reason)
		before := map[string]any{"creditBalance": e.Balance - in.Amount}
		after := map[string]any{"creditBalance": e.Balance}
		return s.st.Audit.Insert(ctx, s.auditEntry(p, models.AuditCreditAdjust, models.EntityCustomer, customerID, summary, before, after, now))
	})
	if err != nil {
		return nil, err
	}
	return s.Get(ctx, p.OrgID, customerID, "", 20)
}

func signed(minor int64, currency string) string {
	if minor < 0 {
		return "−" + utils.FormatMinor(-minor, currency)
	}
	return "+" + utils.FormatMinor(minor, currency)
}
