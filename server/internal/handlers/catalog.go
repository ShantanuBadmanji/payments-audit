package handlers

import (
	"net/http"
	"net/url"
	"strconv"

	"github.com/go-chi/chi/v5"
	"go.mongodb.org/mongo-driver/v2/bson"

	"pams/internal/apperr"
	"pams/internal/authz"
	"pams/internal/httpx"
	"pams/internal/models"
	"pams/internal/services"
)

// pathID parses the {id} URL parameter. A malformed id is reported as
// notFound, exactly like an id from another org.
func pathID(r *http.Request, notFound error) (models.ID, error) {
	id, err := bson.ObjectIDFromHex(chi.URLParam(r, "id"))
	if err != nil {
		return models.ID{}, notFound
	}
	return id, nil
}

func queryLimit(q url.Values) (int, error) {
	s := q.Get("limit")
	if s == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 {
		return 0, apperr.Invalid(map[string]string{"limit": "must be a positive integer"})
	}
	return n, nil
}

// ---- Customers ----

type Customers struct{ Svc *services.CustomerService }

var errNoCustomer = apperr.NotFound("customer not found")

func (h *Customers) List(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, err := queryLimit(q)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	p := authz.MustFromContext(r.Context())
	page, err := h.Svc.List(r.Context(), p.OrgID, services.CustomerQuery{
		Search: q.Get("search"), After: q.Get("after"), Limit: limit,
	})
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, page)
}

func (h *Customers) Get(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, errNoCustomer)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	c, err := h.Svc.Get(r.Context(), authz.MustFromContext(r.Context()).OrgID, id)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, c)
}

func (h *Customers) Create(w http.ResponseWriter, r *http.Request) {
	var in services.CustomerInput
	if err := httpx.Decode(w, r, &in); err != nil {
		httpx.Error(w, r, err)
		return
	}
	c, err := h.Svc.Create(r.Context(), authz.MustFromContext(r.Context()), in)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, c)
}

func (h *Customers) Update(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, errNoCustomer)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	var in services.CustomerPatch
	if err := httpx.Decode(w, r, &in); err != nil {
		httpx.Error(w, r, err)
		return
	}
	c, err := h.Svc.Update(r.Context(), authz.MustFromContext(r.Context()), id, in)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, c)
}

// ---- Items ----

type Items struct{ Svc *services.ItemService }

var errNoItem = apperr.NotFound("item not found")

func (h *Items) List(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, err := queryLimit(q)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	page, err := h.Svc.List(r.Context(), authz.MustFromContext(r.Context()).OrgID, services.ItemQuery{
		Search: q.Get("search"), Group: q.Get("group"), Tag: q.Get("tag"), After: q.Get("after"), Limit: limit,
	})
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, page)
}

func (h *Items) Facets(w http.ResponseWriter, r *http.Request) {
	f, err := h.Svc.Facets(r.Context(), authz.MustFromContext(r.Context()).OrgID)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, f)
}

func (h *Items) Get(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, errNoItem)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	it, err := h.Svc.Get(r.Context(), authz.MustFromContext(r.Context()).OrgID, id)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, it)
}

func (h *Items) Create(w http.ResponseWriter, r *http.Request) {
	var in services.ItemInput
	if err := httpx.Decode(w, r, &in); err != nil {
		httpx.Error(w, r, err)
		return
	}
	it, err := h.Svc.Create(r.Context(), authz.MustFromContext(r.Context()), in)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, it)
}

func (h *Items) Update(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, errNoItem)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	var in services.ItemPatch
	if err := httpx.Decode(w, r, &in); err != nil {
		httpx.Error(w, r, err)
		return
	}
	it, err := h.Svc.Update(r.Context(), authz.MustFromContext(r.Context()), id, in)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, it)
}

func (h *Items) Delete(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, errNoItem)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	if err := h.Svc.Delete(r.Context(), authz.MustFromContext(r.Context()), id); err != nil {
		httpx.Error(w, r, err)
		return
	}
	httpx.NoContent(w)
}
