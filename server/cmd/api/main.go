// Command api runs the PAMS HTTP API.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata" // embed IANA tz data so org timezones work in minimal images

	"github.com/joho/godotenv"

	"pams/internal/auth"
	"pams/internal/authz"
	"pams/internal/config"
	"pams/internal/db"
	"pams/internal/handlers"
	"pams/internal/router"
	"pams/internal/services"
	"pams/internal/store"
	"pams/internal/webui"
)

func main() {
	if err := run(); err != nil {
		slog.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func run() error {
	_ = godotenv.Load() // optional .env for local development; real env vars win
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	log := newLogger(cfg)
	slog.SetDefault(log)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	d, err := db.Connect(ctx, cfg.MongoURI, cfg.MongoDB)
	if err != nil {
		return err
	}
	defer func() {
		closeCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = d.Close(closeCtx)
	}()
	if err := d.EnsureIndexes(ctx); err != nil {
		return err
	}

	st := store.New(d)
	tokens := auth.NewTokenIssuer(cfg.JWTSecret, cfg.AccessTTL)
	resolver := authz.NewResolver(store.AuthzLoader{S: st}, 30*time.Second)
	go sweepLoop(ctx, resolver)

	authSvc := services.NewAuthService(d, st, tokens, cfg.RefreshTTL, resolver)

	var web http.Handler
	if dist := webui.Dist(); dist != nil {
		if web, err = webui.Handler(dist); err != nil {
			return err
		}
	}

	reports := services.NewReportService(st)
	handler := router.New(router.Deps{
		Log:            log,
		ProxyHops:      cfg.ProxyHops,
		ClientIPHeader: cfg.ClientIPHeader,
		DebugClientIP:  cfg.DebugClientIP,
		HSTS:           cfg.CookieSecure, // secure cookies mean the site is served over HTTPS
		Web:            web,
		DB:             d,
		Tokens:         tokens,
		Resolver:       resolver,
		Auth:           &handlers.Auth{Svc: authSvc, Cookies: auth.CookieConfig{Secure: cfg.CookieSecure}},
		Customers:      &handlers.Customers{Svc: services.NewCustomerService(d, st)},
		Items:          &handlers.Items{Svc: services.NewItemService(d, st)},
		Transactions:   &handlers.Transactions{Svc: services.NewTransactionService(d, st)},
		Serving:        &handlers.Serving{Svc: services.NewServingService(d, st)},
		Credit:         &handlers.Credit{Svc: services.NewCreditService(d, st)},
		Audit:          &handlers.Audit{Svc: services.NewAuditService(st)},
		Reports:        &handlers.Reports{Svc: reports},
		Dashboard:      &handlers.Dashboard{Svc: reports},
		Users:          &handlers.Users{Svc: services.NewUserService(d, st, resolver)},
		Roles:          &handlers.Roles{Svc: services.NewRoleService(d, st, resolver)},
		Org:            &handlers.Org{Svc: services.NewOrgService(d, st, resolver)},
		Platform:       &handlers.Platform{Svc: services.NewPlatformService(d, st, resolver)},
	})

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      120 * time.Second, // report exports can take a while
		IdleTimeout:       120 * time.Second,
	}

	if cfg.DebugClientIP {
		log.Warn("DEBUG_CLIENT_IP is on: GET /api/v1/debug/client-ip shows forwarding headers; turn it off once the client IP is configured")
	}

	errCh := make(chan error, 1)
	go func() {
		log.Info("listening", "addr", srv.Addr, "env", cfg.Env, "db", cfg.MongoDB, "web_app", web != nil, "proxy_hops", cfg.ProxyHops, "client_ip_header", cfg.ClientIPHeader)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
	}
	log.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return srv.Shutdown(shutdownCtx)
}

func newLogger(cfg config.Config) *slog.Logger {
	if cfg.IsProduction() {
		return slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	}
	return slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelDebug}))
}

func sweepLoop(ctx context.Context, r *authz.Resolver) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			r.Sweep()
		}
	}
}
