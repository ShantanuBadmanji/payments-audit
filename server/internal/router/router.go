// Package router wires middleware and routes.
package router

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/httprate"

	"pams/internal/apperr"
	"pams/internal/auth"
	"pams/internal/authz"
	"pams/internal/handlers"
	"pams/internal/httpx"
)

type Pinger interface {
	Ping(ctx context.Context) error
}

type Deps struct {
	Log *slog.Logger
	// ProxyHops is the number of reverse proxies in front of the server
	// (see config.Config.ProxyHops).
	ProxyHops int
	// ClientIPHeader names a header our edge overwrites with the client IP
	// (see config.Config.ClientIPHeader); exclusive with ProxyHops.
	ClientIPHeader string
	// DebugClientIP mounts GET /api/v1/debug/client-ip.
	DebugClientIP bool
	// HSTS tells browsers to use HTTPS only; set it when served over HTTPS.
	HSTS bool
	// Web serves the web app for every path outside /api; nil when the
	// binary was built without it (development, where Vite serves it).
	Web          http.Handler
	DB           Pinger
	Tokens       *auth.TokenIssuer
	Resolver     *authz.Resolver
	Auth         *handlers.Auth
	Customers    *handlers.Customers
	Items        *handlers.Items
	Transactions *handlers.Transactions
	Serving      *handlers.Serving
	Credit       *handlers.Credit
	Audit        *handlers.Audit
	Reports      *handlers.Reports
	Dashboard    *handlers.Dashboard
	Users        *handlers.Users
	Roles        *handlers.Roles
	Org          *handlers.Org
	Platform     *handlers.Platform
}

func New(d Deps) http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	r.Use(clientIP(d.ClientIPHeader, d.ProxyHops))
	r.Use(requestLogger(d.Log))
	r.Use(recoverer(d.Log))
	r.Use(securityHeaders(d.HSTS))
	r.Use(middleware.Compress(5))

	r.Get("/healthz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()
		if err := d.DB.Ping(ctx); err != nil {
			httpx.JSON(w, http.StatusServiceUnavailable, map[string]string{"status": "db unavailable"})
			return
		}
		httpx.JSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})

	r.Route("/api/v1", func(r chi.Router) {
		r.Use(noStore, requireJSON)
		r.NotFound(func(w http.ResponseWriter, r *http.Request) {
			httpx.Error(w, r, apperr.NotFound("no such endpoint"))
		})
		r.MethodNotAllowed(func(w http.ResponseWriter, r *http.Request) {
			httpx.Error(w, r, apperr.New(http.StatusMethodNotAllowed, "method not allowed"))
		})

		if d.DebugClientIP {
			r.With(limitByIP(30, time.Minute)).Get("/debug/client-ip", debugClientIP)
		}

		r.Route("/auth", func(r chi.Router) {
			r.With(limitByIP(10, time.Minute)).Post("/signup", d.Auth.Signup)
			r.With(limitByIP(20, time.Minute)).Post("/login", d.Auth.Login)
			r.With(limitByIP(120, time.Minute)).Post("/refresh", d.Auth.Refresh)
			r.Post("/logout", d.Auth.Logout)
		})

		// Authenticated routes.
		r.Group(func(r chi.Router) {
			r.Use(authz.Authenticate(d.Tokens, d.Resolver))
			r.Get("/me", d.Auth.Me)
			r.Get("/permissions", handlers.Permissions)

			// Tenant routes (org users only; super admins are excluded).
			r.Group(func(r chi.Router) {
				r.Use(authz.RequireTenant)
				// Password checks are rate limited against guessing.
				passwordLimit := limitByIP(10, time.Minute)
				r.With(passwordLimit).Post("/me/password", d.Users.ChangeOwnPassword)
				r.Route("/org", func(r chi.Router) {
					r.With(authz.Require(authz.OrgRead)).Get("/", d.Org.Get)
					r.With(authz.Require(authz.OrgUpdate)).Patch("/", d.Org.Update)
					r.With(passwordLimit).Post("/transfer-ownership", d.Org.TransferOwnership)
				})
				usersManage := authz.Require(authz.UsersManage)
				r.Route("/users", func(r chi.Router) {
					r.With(authz.Require(authz.UsersRead)).Get("/", d.Users.List)
					r.With(usersManage).Post("/", d.Users.Create)
					r.With(usersManage).Patch("/{id}", d.Users.Update)
					r.With(usersManage).Delete("/{id}", d.Users.Disable)
					r.With(usersManage).Post("/{id}/password", d.Users.ResetPassword)
				})
				rolesManage := authz.Require(authz.RolesManage)
				r.Route("/roles", func(r chi.Router) {
					r.With(authz.RequireAny(authz.UsersRead, authz.RolesManage)).Get("/", d.Roles.List)
					r.With(rolesManage).Post("/", d.Roles.Create)
					r.With(rolesManage).Patch("/{id}", d.Roles.Update)
					r.With(rolesManage).Delete("/{id}", d.Roles.Delete)
				})
				custRead, custCreate, custUpdate := authz.Require(authz.CustomersRead), authz.Require(authz.CustomersCreate), authz.Require(authz.CustomersUpdate)
				r.Route("/customers", func(r chi.Router) {
					r.With(custRead).Get("/", d.Customers.List)
					r.With(custCreate).Post("/", d.Customers.Create)
					r.With(custRead).Get("/{id}", d.Customers.Get)
					r.With(custUpdate).Patch("/{id}", d.Customers.Update)
					r.With(custRead).Get("/{id}/credit", d.Credit.Get)
					r.With(authz.Require(authz.CustomersCredit)).Post("/{id}/credit", d.Credit.Adjust)
				})
				itemsRead, itemsWrite, itemsDelete := authz.Require(authz.ItemsRead), authz.Require(authz.ItemsWrite), authz.Require(authz.ItemsDelete)
				r.Route("/items", func(r chi.Router) {
					r.With(itemsRead).Get("/", d.Items.List)
					r.With(itemsWrite).Post("/", d.Items.Create)
					r.With(itemsRead).Get("/facets", d.Items.Facets)
					r.With(itemsRead).Get("/{id}", d.Items.Get)
					r.With(itemsWrite).Patch("/{id}", d.Items.Update)
					r.With(itemsDelete).Delete("/{id}", d.Items.Delete)
				})
				r.Route("/transactions", func(r chi.Router) {
					txRead := authz.Require(authz.TransactionsRead)
					r.With(txRead).Get("/", d.Transactions.List)
					r.With(txRead).Get("/count", d.Transactions.Count)
					r.With(authz.Require(authz.TransactionsCreate)).Post("/", d.Transactions.Create)
					r.With(txRead).Get("/{id}", d.Transactions.Get)
					r.With(authz.Require(authz.TransactionsEdit)).Patch("/{id}", d.Transactions.Update)
					r.With(authz.Require(authz.TransactionsFulfill)).Patch("/{id}/fulfillment", d.Transactions.SetFulfillment)
					r.With(authz.Require(authz.TransactionsDeprecate)).Post("/{id}/deprecate", d.Transactions.Deprecate)
					// Delivery: the person serving records what was handed over and
					// asks for the rest to be closed as short; a cashier settles.
					serve, settle := authz.Require(authz.TransactionsServe), authz.Require(authz.TransactionsSettle)
					r.With(serve).Post("/{id}/lines/{lineId}/deliver", d.Serving.Deliver)
					r.With(serve).Post("/{id}/lines/{lineId}/short", d.Serving.RequestShort)
					r.With(serve).Delete("/{id}/lines/{lineId}/short", d.Serving.WithdrawShort)
					r.With(settle).Post("/{id}/lines/{lineId}/settle", d.Serving.Settle)
				})
				r.With(authz.Require(authz.AuditRead)).Get("/audit", d.Audit.List)
				r.Route("/reports", func(r chi.Router) {
					r.Use(authz.Require(authz.ReportsRead))
					r.Get("/daily", d.Reports.Daily)
					r.Get("/range", d.Reports.Range)
				})
				r.Route("/dashboard", func(r chi.Router) {
					r.Use(authz.Require(authz.DashboardRead))
					r.Get("/summary", d.Dashboard.Summary)
					r.Get("/chart", d.Dashboard.Chart)
				})
			})

			// Platform routes (super admins only).
			r.Route("/platform", func(r chi.Router) {
				r.Use(authz.RequireSuperAdmin)
				r.Get("/orgs", d.Platform.ListOrgs)
				r.Patch("/orgs/{id}", d.Platform.SetStatus)
				r.Get("/orgs/{id}/users", d.Platform.OrgUsers)
				r.Post("/orgs/{id}/transfer-ownership", d.Platform.TransferOwnership)
			})
		})
	})

	if d.Web != nil {
		noEndpoint := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			httpx.Error(w, r, apperr.NotFound("no such endpoint"))
		})
		r.Handle("/api", noEndpoint)
		r.Handle("/api/*", noEndpoint)
		r.Get("/*", d.Web.ServeHTTP)
		r.Head("/*", d.Web.ServeHTTP)
	}
	return r
}

// clientIP finds the client's address for rate limits and the request log:
// the connection's own address, or with proxies in front, the entry our
// nearest proxy added to X-Forwarded-For (entries further left come from the
// client and can be forged).
func clientIP(header string, proxyHops int) func(http.Handler) http.Handler {
	switch {
	case header != "":
		return middleware.ClientIPFromHeader(header)
	case proxyHops > 0:
		return middleware.ClientIPFromXFFTrustedProxies(proxyHops)
	default:
		return middleware.ClientIPFromRemoteAddr
	}
}

// debugIPHeaders are the headers proxies commonly use to pass on the client
// address.
var debugIPHeaders = []string{"X-Forwarded-For", "Forwarded", "X-Real-IP", "True-Client-IP", "CF-Connecting-IP", "CF-Ray"}

// debugClientIP shows how this request's client IP is seen: the connection's
// address, the forwarding headers as received and the IP the current
// settings resolve to. It is for choosing TRUST_PROXY or CLIENT_IP_HEADER
// after a deploy, and is mounted only while DEBUG_CLIENT_IP is on.
func debugClientIP(w http.ResponseWriter, r *http.Request) {
	headers := map[string][]string{}
	for _, h := range debugIPHeaders {
		if v := r.Header.Values(h); len(v) > 0 {
			headers[h] = v
		}
	}
	httpx.JSON(w, http.StatusOK, map[string]any{
		"resolved":   middleware.GetClientIP(r.Context()),
		"remoteAddr": r.RemoteAddr,
		"headers":    headers,
	})
}

// limitByIP allows n requests per window from one client IP (IPv6 by /64)
// and answers the rest with a JSON 429 the web app can show.
func limitByIP(n int, window time.Duration) func(http.Handler) http.Handler {
	return httprate.Limit(n, window,
		httprate.WithKeyFuncs(func(r *http.Request) (string, error) {
			return httprate.CanonicalizeIP(middleware.GetClientIP(r.Context())), nil
		}),
		httprate.WithLimitHandler(func(w http.ResponseWriter, r *http.Request) {
			httpx.Error(w, r, apperr.New(http.StatusTooManyRequests, "too many attempts: wait a minute and try again"))
		}),
	)
}
