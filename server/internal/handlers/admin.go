package handlers

import (
	"net/http"

	"pams/internal/apperr"
	"pams/internal/authz"
	"pams/internal/httpx"
	"pams/internal/services"
)

// ---- Users ----

type Users struct{ Svc *services.UserService }

var errNoUser = apperr.NotFound("user not found")

func (h *Users) List(w http.ResponseWriter, r *http.Request) {
	page, err := h.Svc.List(r.Context(), authz.MustFromContext(r.Context()).OrgID)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, page)
}

func (h *Users) Create(w http.ResponseWriter, r *http.Request) {
	var in services.NewUserInput
	if err := httpx.Decode(w, r, &in); err != nil {
		httpx.Error(w, r, err)
		return
	}
	u, err := h.Svc.Create(r.Context(), authz.MustFromContext(r.Context()), in)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, u)
}

func (h *Users) Update(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, errNoUser)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	var in services.UserPatch
	if err := httpx.Decode(w, r, &in); err != nil {
		httpx.Error(w, r, err)
		return
	}
	u, err := h.Svc.Update(r.Context(), authz.MustFromContext(r.Context()), id, in)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, u)
}

// Disable is DELETE /users/{id}: users are disabled, never deleted, so the
// records they wrote keep a valid author. PATCH {"disabled": false} undoes it.
func (h *Users) Disable(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, errNoUser)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	disabled := true
	u, err := h.Svc.Update(r.Context(), authz.MustFromContext(r.Context()), id, services.UserPatch{Disabled: &disabled})
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, u)
}

func (h *Users) ResetPassword(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, errNoUser)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	var in services.PasswordInput
	if err := httpx.Decode(w, r, &in); err != nil {
		httpx.Error(w, r, err)
		return
	}
	if err := h.Svc.ResetPassword(r.Context(), authz.MustFromContext(r.Context()), id, in); err != nil {
		httpx.Error(w, r, err)
		return
	}
	httpx.NoContent(w)
}

func (h *Users) ChangeOwnPassword(w http.ResponseWriter, r *http.Request) {
	var in services.OwnPasswordInput
	if err := httpx.Decode(w, r, &in); err != nil {
		httpx.Error(w, r, err)
		return
	}
	if err := h.Svc.ChangeOwnPassword(r.Context(), authz.MustFromContext(r.Context()), in); err != nil {
		httpx.Error(w, r, err)
		return
	}
	httpx.NoContent(w)
}

// ---- Roles ----

type Roles struct{ Svc *services.RoleService }

var errNoRole = apperr.NotFound("role not found")

func (h *Roles) List(w http.ResponseWriter, r *http.Request) {
	roles, err := h.Svc.List(r.Context(), authz.MustFromContext(r.Context()).OrgID)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, services.Page[services.RoleView]{Items: roles})
}

func (h *Roles) Create(w http.ResponseWriter, r *http.Request) {
	var in services.RoleInput
	if err := httpx.Decode(w, r, &in); err != nil {
		httpx.Error(w, r, err)
		return
	}
	role, err := h.Svc.Create(r.Context(), authz.MustFromContext(r.Context()), in)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, role)
}

func (h *Roles) Update(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, errNoRole)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	var in services.RolePatch
	if err := httpx.Decode(w, r, &in); err != nil {
		httpx.Error(w, r, err)
		return
	}
	role, err := h.Svc.Update(r.Context(), authz.MustFromContext(r.Context()), id, in)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, role)
}

func (h *Roles) Delete(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, errNoRole)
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

// ---- Org settings ----

type Org struct{ Svc *services.OrgService }

func (h *Org) Get(w http.ResponseWriter, r *http.Request) {
	org, err := h.Svc.Get(r.Context(), authz.MustFromContext(r.Context()).OrgID)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, org)
}

func (h *Org) Update(w http.ResponseWriter, r *http.Request) {
	var in services.OrgPatch
	if err := httpx.Decode(w, r, &in); err != nil {
		httpx.Error(w, r, err)
		return
	}
	org, err := h.Svc.Update(r.Context(), authz.MustFromContext(r.Context()), in)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, org)
}

func (h *Org) TransferOwnership(w http.ResponseWriter, r *http.Request) {
	var in services.TransferInput
	if err := httpx.Decode(w, r, &in); err != nil {
		httpx.Error(w, r, err)
		return
	}
	org, err := h.Svc.TransferOwnership(r.Context(), authz.MustFromContext(r.Context()), in)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, org)
}

// ---- Platform ----

type Platform struct{ Svc *services.PlatformService }

var errNoOrg = apperr.NotFound("organization not found")

func (h *Platform) ListOrgs(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, err := queryLimit(q)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	page, err := h.Svc.ListOrgs(r.Context(), services.PlatformOrgQuery{
		Search: q.Get("search"), Status: q.Get("status"), After: q.Get("after"), Limit: limit,
	})
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, page)
}

func (h *Platform) SetStatus(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, errNoOrg)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	var in services.OrgStatusInput
	if err := httpx.Decode(w, r, &in); err != nil {
		httpx.Error(w, r, err)
		return
	}
	org, err := h.Svc.SetStatus(r.Context(), authz.MustFromContext(r.Context()), id, in)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, org)
}

func (h *Platform) OrgUsers(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, errNoOrg)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	page, err := h.Svc.OrgUsers(r.Context(), id)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, page)
}

func (h *Platform) TransferOwnership(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, errNoOrg)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	var in services.PlatformTransferInput
	if err := httpx.Decode(w, r, &in); err != nil {
		httpx.Error(w, r, err)
		return
	}
	org, err := h.Svc.TransferOwnership(r.Context(), authz.MustFromContext(r.Context()), id, in)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, org)
}
