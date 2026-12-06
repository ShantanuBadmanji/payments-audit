package authz

import (
	"net/http"

	"pams/internal/apperr"
	"pams/internal/auth"
	"pams/internal/httpx"
)

var errUnauthenticated = apperr.Unauthorized("authentication required")

// Authenticate verifies the access-token cookie, resolves the principal and
// stores it in the request context.
func Authenticate(tokens *auth.TokenIssuer, res *Resolver) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var raw string
			if c, err := r.Cookie(auth.AccessCookie); err == nil {
				raw = c.Value
			}
			if raw == "" {
				httpx.Error(w, r, errUnauthenticated)
				return
			}
			claims, err := tokens.Parse(raw)
			if err != nil {
				httpx.Error(w, r, apperr.Unauthorized("invalid or expired access token"))
				return
			}
			p, err := res.Resolve(r.Context(), claims)
			if err != nil {
				httpx.Error(w, r, err)
				return
			}
			next.ServeHTTP(w, r.WithContext(WithPrincipal(r.Context(), p)))
		})
	}
}

// RequireTenant admits only org users. Platform super admins have no org and
// are kept out of tenant routes, so tenant data never crosses orgs.
func RequireTenant(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := FromContext(r.Context())
		if p == nil {
			httpx.Error(w, r, errUnauthenticated)
			return
		}
		if p.SuperAdmin || p.OrgID.IsZero() {
			httpx.Error(w, r, apperr.Forbidden("this action requires an organization account"))
			return
		}
		next.ServeHTTP(w, r)
	})
}

// RequireSuperAdmin admits only platform super admins.
func RequireSuperAdmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := FromContext(r.Context())
		if p == nil {
			httpx.Error(w, r, errUnauthenticated)
			return
		}
		if !p.SuperAdmin {
			httpx.Error(w, r, apperr.Forbidden("platform administrators only"))
			return
		}
		next.ServeHTTP(w, r)
	})
}

// Require admits principals holding every listed permission.
func Require(perms ...Permission) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			p := FromContext(r.Context())
			if p == nil {
				httpx.Error(w, r, errUnauthenticated)
				return
			}
			if missing := p.Perms.Missing(perms); len(missing) > 0 {
				httpx.Error(w, r, apperr.Forbidden("missing permission: "+string(missing[0])))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// RequireAny admits principals holding at least one of the listed
// permissions (e.g. role names are needed both to assign roles and to
// manage them).
func RequireAny(perms ...Permission) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			p := FromContext(r.Context())
			if p == nil {
				httpx.Error(w, r, errUnauthenticated)
				return
			}
			if len(p.Perms.Missing(perms)) == len(perms) {
				httpx.Error(w, r, apperr.Forbidden("missing permission: "+string(perms[0])))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
