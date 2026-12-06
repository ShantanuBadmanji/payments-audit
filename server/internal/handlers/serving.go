package handlers

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"go.mongodb.org/mongo-driver/v2/bson"

	"pams/internal/apperr"
	"pams/internal/authz"
	"pams/internal/httpx"
	"pams/internal/models"
	"pams/internal/services"
)

// Serving handles delivery and shortfall requests, per line.
type Serving struct{ Svc *services.ServingService }

var errNoLine = apperr.NotFound("line not found on this transaction")

func lineIDs(r *http.Request) (txn, line models.ID, err error) {
	if txn, err = pathID(r, errNoTxn); err != nil {
		return
	}
	if line, err = bson.ObjectIDFromHex(chi.URLParam(r, "lineId")); err != nil {
		err = errNoLine
	}
	return
}

func (h *Serving) Deliver(w http.ResponseWriter, r *http.Request) {
	txn, line, err := lineIDs(r)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	var in services.DeliverInput
	if err := httpx.Decode(w, r, &in); err != nil {
		httpx.Error(w, r, err)
		return
	}
	t, err := h.Svc.Deliver(r.Context(), authz.MustFromContext(r.Context()), txn, line, in)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, t)
}

func (h *Serving) RequestShort(w http.ResponseWriter, r *http.Request) {
	txn, line, err := lineIDs(r)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	var in services.ShortInput
	if err := httpx.Decode(w, r, &in); err != nil {
		httpx.Error(w, r, err)
		return
	}
	t, err := h.Svc.RequestShort(r.Context(), authz.MustFromContext(r.Context()), txn, line, in)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, t)
}

func (h *Serving) WithdrawShort(w http.ResponseWriter, r *http.Request) {
	txn, line, err := lineIDs(r)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	t, err := h.Svc.WithdrawShort(r.Context(), authz.MustFromContext(r.Context()), txn, line)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, t)
}

func (h *Serving) Settle(w http.ResponseWriter, r *http.Request) {
	txn, line, err := lineIDs(r)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	var in services.SettleInput
	if err := httpx.Decode(w, r, &in); err != nil {
		httpx.Error(w, r, err)
		return
	}
	t, err := h.Svc.Settle(r.Context(), authz.MustFromContext(r.Context()), txn, line, in)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, t)
}

// Credit serves a customer's credit balance and ledger.
type Credit struct{ Svc *services.CreditService }

func (h *Credit) Get(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, errNoCustomer)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	limit, err := queryLimit(r.URL.Query())
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	v, err := h.Svc.Get(r.Context(), authz.MustFromContext(r.Context()).OrgID, id, r.URL.Query().Get("after"), limit)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, v)
}

func (h *Credit) Adjust(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, errNoCustomer)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	var in services.CreditAdjustInput
	if err := httpx.Decode(w, r, &in); err != nil {
		httpx.Error(w, r, err)
		return
	}
	v, err := h.Svc.Adjust(r.Context(), authz.MustFromContext(r.Context()), id, in)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, v)
}
