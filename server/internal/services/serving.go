package services

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"pams/internal/apperr"
	"pams/internal/authz"
	"pams/internal/db"
	"pams/internal/models"
	"pams/internal/store"
	"pams/internal/utils"
)

// Serving is the hand-over side of a sale. The person serving records what
// was delivered, line by line and in as many steps as needed. If the rest
// of a line can't be delivered they ask for it to be closed as short; a
// cashier then approves (the undelivered value becomes customer credit) or
// rejects. The order's total never changes.
type ServingService struct{ catalog }

func NewServingService(d *db.DB, st *store.Store) *ServingService {
	return &ServingService{catalog{db: d, st: st, now: time.Now}}
}

type DeliverInput struct {
	Quantity int64 `json:"quantity" validate:"gte=1,lte=10000"`
}

// ShortInput asks to close the undelivered rest of a line.
type ShortInput struct {
	Reason string `json:"reason" validate:"required,min=3,max=200"`
}

func (in *ShortInput) Normalize() { in.Reason = strings.TrimSpace(in.Reason) }

// SettleInput is a cashier's decision on a shortfall request.
type SettleInput struct {
	Decision string `json:"decision" validate:"required,oneof=approve reject"`
	Note     string `json:"note" validate:"max=200"` // required when rejecting
}

func (in *SettleInput) Normalize() {
	in.Decision = strings.ToLower(strings.TrimSpace(in.Decision))
	in.Note = strings.TrimSpace(in.Note)
}

// lineChange edits one line of next (a copy of the stored transaction). It
// returns an audit action and summary, or "" for a routine step that only
// shows on the line, plus a credit entry to post.
type lineChange func(next *models.Transaction, l *models.LineItem, now time.Time) (action, summary string, credit *models.CreditEntry, err error)

func (s *ServingService) changeLine(ctx context.Context, p *authz.Principal, txnID, lineID models.ID, fn lineChange) (*models.Transaction, error) {
	var out *models.Transaction
	for attempt := 1; ; attempt++ {
		err := s.db.WithTxn(ctx, func(ctx context.Context) error {
			cur, err := s.st.Transactions.ByID(ctx, p.OrgID, txnID)
			if errors.Is(err, store.ErrNotFound) {
				return errTxnNotFound
			}
			if err != nil {
				return err
			}
			if cur.Deprecated {
				return apperr.Conflict("deprecated transactions can't be changed")
			}
			next := *cur
			next.LineItems = slices.Clone(cur.LineItems)
			j := slices.IndexFunc(next.LineItems, func(l models.LineItem) bool { return l.LineID == lineID })
			if j < 0 {
				return apperr.NotFound("line not found on this transaction")
			}
			now := s.now().UTC()
			action, summary, credit, err := fn(&next, &next.LineItems[j], now)
			if err != nil {
				return err
			}
			next.Version++
			next.UpdatedAt, next.UpdatedBy, next.UpdatedByName = now, p.UserID, p.Name
			if err := s.st.Transactions.Replace(ctx, p.OrgID, &next, cur.Version); err != nil {
				return err
			}
			if credit != nil {
				if err := s.postCredit(ctx, p.OrgID, credit, ""); err != nil {
					return err
				}
			}
			if action != "" {
				if err := s.st.Audit.Insert(ctx, s.auditEntry(p, action, models.EntityTransaction, txnID, summary, cur, &next, now)); err != nil {
					return err
				}
			}
			out = &next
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

// Deliver records that qty more of a line was handed over. The line
// becomes FULFILLED when the whole quantity has been delivered.
func (s *ServingService) Deliver(ctx context.Context, p *authz.Principal, txnID, lineID models.ID, in DeliverInput) (*models.Transaction, error) {
	return s.changeLine(ctx, p, txnID, lineID, func(_ *models.Transaction, l *models.LineItem, now time.Time) (string, string, *models.CreditEntry, error) {
		switch {
		case l.FulfillmentStatus != models.LinePending:
			return "", "", nil, apperr.Conflict(fmt.Sprintf("%s is already %s", l.Name, l.FulfillmentStatus))
		case l.Shortfall != nil:
			return "", "", nil, apperr.Conflict(fmt.Sprintf("there is an open request to close %s as short; withdraw it first", l.Name))
		case in.Quantity > l.Remaining():
			return "", "", nil, apperr.Invalid(map[string]string{"quantity": fmt.Sprintf("only %d of %s left to deliver", l.Remaining(), l.Name)})
		}
		l.DeliveredQty += in.Quantity
		if l.DeliveredQty == l.Quantity {
			l.FulfillmentStatus = models.LineFulfilled
		}
		l.UpdatedAt, l.UpdatedBy, l.UpdatedByName = now, p.UserID, p.Name
		return "", "", nil, nil
	})
}

// RequestShort asks to close the undelivered rest of a line as short. A
// user who may settle (a cashier) does so at once; anyone else leaves a
// request for a cashier.
func (s *ServingService) RequestShort(ctx context.Context, p *authz.Principal, txnID, lineID models.ID, in ShortInput) (*models.Transaction, error) {
	return s.changeLine(ctx, p, txnID, lineID, func(next *models.Transaction, l *models.LineItem, now time.Time) (string, string, *models.CreditEntry, error) {
		switch {
		case l.FulfillmentStatus != models.LinePending:
			return "", "", nil, apperr.Conflict(fmt.Sprintf("%s is already %s", l.Name, l.FulfillmentStatus))
		case l.Shortfall != nil:
			return "", "", nil, apperr.Conflict(fmt.Sprintf("closing %s as short was already requested", l.Name))
		}
		rest := l.Remaining()
		if p.Can(authz.TransactionsSettle) {
			c := settleLine(next, l, p, now, in.Reason)
			return models.AuditShortApprove, shortSummary(next, l, rest, in.Reason, ""), c, nil
		}
		l.Shortfall = &models.Shortfall{Qty: rest, Reason: in.Reason, RequestedAt: now, RequestedBy: p.UserID, RequestedByName: p.Name}
		l.ShortfallNote = ""
		l.UpdatedAt, l.UpdatedBy, l.UpdatedByName = now, p.UserID, p.Name
		return models.AuditShortRequest, shortSummary(next, l, rest, in.Reason, ""), nil, nil
	})
}

// WithdrawShort takes back an open request: by whoever made it, or by a cashier.
func (s *ServingService) WithdrawShort(ctx context.Context, p *authz.Principal, txnID, lineID models.ID) (*models.Transaction, error) {
	return s.changeLine(ctx, p, txnID, lineID, func(_ *models.Transaction, l *models.LineItem, now time.Time) (string, string, *models.CreditEntry, error) {
		switch {
		case l.Shortfall == nil:
			return "", "", nil, apperr.Conflict(fmt.Sprintf("there is no open request for %s", l.Name))
		case l.Shortfall.RequestedBy != p.UserID && !p.Can(authz.TransactionsSettle):
			return "", "", nil, apperr.Forbidden("only the person who asked, or a cashier, can withdraw a request")
		}
		l.Shortfall = nil
		l.UpdatedAt, l.UpdatedBy, l.UpdatedByName = now, p.UserID, p.Name
		return "", "", nil, nil
	})
}

// Settle approves or rejects an open request. Approving closes the rest of
// the line and credits its value to the customer; rejecting returns the
// line to the person serving, with a note.
func (s *ServingService) Settle(ctx context.Context, p *authz.Principal, txnID, lineID models.ID, in SettleInput) (*models.Transaction, error) {
	approve := in.Decision == "approve"
	if !approve && in.Note == "" {
		return nil, apperr.Invalid(map[string]string{"note": "tell them why, so they know what to do next"})
	}
	return s.changeLine(ctx, p, txnID, lineID, func(next *models.Transaction, l *models.LineItem, now time.Time) (string, string, *models.CreditEntry, error) {
		req := l.Shortfall
		if req == nil {
			return "", "", nil, apperr.Conflict(fmt.Sprintf("there is no open request for %s (someone may have settled or withdrawn it)", l.Name))
		}
		if !approve {
			l.Shortfall, l.ShortfallNote = nil, in.Note
			l.UpdatedAt, l.UpdatedBy, l.UpdatedByName = now, p.UserID, p.Name
			return models.AuditShortReject, "rejected: " + shortSummary(next, l, req.Qty, req.Reason, req.RequestedByName) + ". " + in.Note, nil, nil
		}
		c := settleLine(next, l, p, now, req.Reason)
		return models.AuditShortApprove, shortSummary(next, l, req.Qty, req.Reason, req.RequestedByName), c, nil
	})
}

func shortSummary(t *models.Transaction, l *models.LineItem, qty int64, reason, requestedBy string) string {
	s := fmt.Sprintf("%s ×%d of %d not delivered (%s)", l.Name, qty, l.Quantity, t.Customer.DisplayName)
	if requestedBy != "" {
		s += ", asked by " + requestedBy
	}
	if v := qty * l.Price; v > 0 {
		s += ", worth " + utils.FormatMinor(v, t.Currency)
	}
	return s + ": " + reason
}
