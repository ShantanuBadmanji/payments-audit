package handlers

import (
	"net/http"

	"pams/internal/apperr"
	"pams/internal/authz"
	"pams/internal/httpx"
	"pams/internal/services"
)

type Transactions struct{ Svc *services.TransactionService }

var errNoTxn = apperr.NotFound("transaction not found")

func (h *Transactions) List(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, err := queryLimit(q)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	page, err := h.Svc.List(r.Context(), authz.MustFromContext(r.Context()).OrgID, services.TransactionQuery{
		Start: q.Get("start"), End: q.Get("end"), Status: q.Get("status"),
		CustomerID: q.Get("customerId"), Deprecated: q.Get("deprecated"), Shortfall: q.Get("shortfall"),
		Payment: q.Get("payment"), Order: q.Get("order"), After: q.Get("after"), Limit: limit,
	})
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, page)
}

// Count takes List's filters and answers {"count": n}, e.g. for the
// pending orders outside the counter's chosen dates.
func (h *Transactions) Count(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	n, err := h.Svc.Count(r.Context(), authz.MustFromContext(r.Context()).OrgID, services.TransactionQuery{
		Start: q.Get("start"), End: q.Get("end"), Status: q.Get("status"),
		CustomerID: q.Get("customerId"), Deprecated: q.Get("deprecated"), Shortfall: q.Get("shortfall"),
		Payment: q.Get("payment"),
	})
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]int64{"count": n})
}

func (h *Transactions) Get(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, errNoTxn)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	t, err := h.Svc.Get(r.Context(), authz.MustFromContext(r.Context()).OrgID, id)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, t)
}

func (h *Transactions) Create(w http.ResponseWriter, r *http.Request) {
	var in services.TransactionInput
	if err := httpx.Decode(w, r, &in); err != nil {
		httpx.Error(w, r, err)
		return
	}
	t, err := h.Svc.Create(r.Context(), authz.MustFromContext(r.Context()), in)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, t)
}

func (h *Transactions) Update(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, errNoTxn)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	var in services.TransactionEdit
	if err := httpx.Decode(w, r, &in); err != nil {
		httpx.Error(w, r, err)
		return
	}
	t, err := h.Svc.Update(r.Context(), authz.MustFromContext(r.Context()), id, in)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, t)
}

func (h *Transactions) SetFulfillment(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, errNoTxn)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	var in services.FulfillmentInput
	if err := httpx.Decode(w, r, &in); err != nil {
		httpx.Error(w, r, err)
		return
	}
	t, err := h.Svc.SetFulfillment(r.Context(), authz.MustFromContext(r.Context()), id, in)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, t)
}

func (h *Transactions) Deprecate(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, errNoTxn)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	var in services.DeprecateInput
	if err := httpx.Decode(w, r, &in); err != nil {
		httpx.Error(w, r, err)
		return
	}
	t, err := h.Svc.Deprecate(r.Context(), authz.MustFromContext(r.Context()), id, in)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, t)
}

type Audit struct{ Svc *services.AuditService }

func (h *Audit) List(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, err := queryLimit(q)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	page, err := h.Svc.List(r.Context(), authz.MustFromContext(r.Context()).OrgID, services.AuditQuery{
		Entity: q.Get("entity"), EntityID: q.Get("entityId"), ActorID: q.Get("actorId"), Action: q.Get("action"),
		Start: q.Get("start"), End: q.Get("end"), After: q.Get("after"), Limit: limit,
	})
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, page)
}
