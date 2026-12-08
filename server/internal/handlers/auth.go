// Package handlers holds thin HTTP handlers: decode and validate the
// request, call a service, render the result.
package handlers

import (
	"net"
	"net/http"

	"github.com/go-chi/chi/v5/middleware"

	"pams/internal/auth"
	"pams/internal/authz"
	"pams/internal/httpx"
	"pams/internal/services"
)

type Auth struct {
	Svc     *services.AuthService
	Cookies auth.CookieConfig
}

func (h *Auth) Signup(w http.ResponseWriter, r *http.Request) {
	var in services.SignupInput
	if err := httpx.Decode(w, r, &in); err != nil {
		httpx.Error(w, r, err)
		return
	}
	res, err := h.Svc.Signup(r.Context(), in, clientMeta(r))
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	h.setCookies(w, res.Tokens)
	httpx.JSON(w, http.StatusCreated, res.Profile)
}

func (h *Auth) Login(w http.ResponseWriter, r *http.Request) {
	var in services.LoginInput
	if err := httpx.Decode(w, r, &in); err != nil {
		httpx.Error(w, r, err)
		return
	}
	res, err := h.Svc.Login(r.Context(), in, clientMeta(r))
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	h.setCookies(w, res.Tokens)
	httpx.JSON(w, http.StatusOK, res.Profile)
}

func (h *Auth) Refresh(w http.ResponseWriter, r *http.Request) {
	res, err := h.Svc.Refresh(r.Context(), refreshCookie(r))
	if err != nil {
		// Deliberately leave cookies alone. If two tabs refresh at once, the
		// loser's response must not wipe the cookies the winner just set
		// (cookies are shared between tabs). Stale cookies are useless anyway.
		httpx.Error(w, r, err)
		return
	}
	h.setCookies(w, res.Tokens)
	httpx.JSON(w, http.StatusOK, res.Profile)
}

func (h *Auth) Logout(w http.ResponseWriter, r *http.Request) {
	err := h.Svc.Logout(r.Context(), refreshCookie(r))
	h.Cookies.ClearAuthCookies(w)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	httpx.NoContent(w)
}

func (h *Auth) Me(w http.ResponseWriter, r *http.Request) {
	p, err := h.Svc.Profile(r.Context(), authz.MustFromContext(r.Context()))
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, p)
}

// Permissions lists the permission catalog for the roles editor.
func Permissions(w http.ResponseWriter, _ *http.Request) {
	httpx.JSON(w, http.StatusOK, authz.Catalog())
}

func (h *Auth) setCookies(w http.ResponseWriter, t services.Tokens) {
	h.Cookies.SetAuthCookies(w, t.Access, t.AccessExp, t.Refresh, t.RefreshExp)
}

func refreshCookie(r *http.Request) string {
	if c, err := r.Cookie(auth.RefreshCookie); err == nil {
		return c.Value
	}
	return ""
}

func clientMeta(r *http.Request) services.ClientMeta {
	ip := middleware.GetClientIP(r.Context()) // set by the router from the connection or our proxy
	if ip == "" {
		ip, _, _ = net.SplitHostPort(r.RemoteAddr)
	}
	return services.ClientMeta{UserAgent: r.UserAgent(), IP: ip}
}
