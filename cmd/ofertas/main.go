// Command ofertas runs the ofertas.app server: the JSON API, the embedded web app and the background jobs.
// With "invite" as its first argument it creates a single-use sign-up code instead, and with "review" it runs one
// Claude review pass.
package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata"

	"ofertas/internal/api"
	"ofertas/internal/config"
	"ofertas/internal/db"
	"ofertas/internal/dedup"
	"ofertas/internal/events"
	"ofertas/internal/notify"
	"ofertas/internal/radar"
	"ofertas/web"
)

// version is the build identifier, set at link time with -X main.version.
var version = "dev"

// main runs the invite or review command when asked for one, otherwise starts the server, exiting with status 1 on error.
func main() {
	if len(os.Args) > 1 && os.Args[1] == "invite" {
		if err := runInvite(os.Args[2:], os.Getenv, os.Stdout, time.Now()); err != nil {
			fmt.Fprintln(os.Stderr, "erro:", err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "review" {
		if err := reviewMain(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "erro:", err)
			os.Exit(1)
		}
		return
	}
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(log); err != nil {
		log.Error("shutting down", "err", err)
		os.Exit(1)
	}
}

// newRadar builds the radar the API and the background jobs share. The digest is off when SMTP is not configured;
// each account has its own push topic and digest address.
func newRadar(d *sql.DB, cfg config.Config, log *slog.Logger) *radar.Radar {
	r := &radar.Radar{
		DB:       d,
		Resolver: &dedup.Resolver{DB: d, Now: time.Now},
		Cfg:      cfg,
		Now:      time.Now,
		Log:      log,
		Ntfy:     notify.Ntfy{Server: cfg.NtfyServer},
	}
	if cfg.DigestEnabled() {
		r.Mailer = notify.Mailer{Addr: cfg.SMTPAddr, User: cfg.SMTPUser, Password: cfg.SMTPPassword, From: cfg.DigestFrom}
	}
	return r
}

// serveAll serves every server until ctx is cancelled or one of them fails, then shuts all of them down
// gracefully and returns the first failure. A server that was shut down is not a failure.
func serveAll(ctx context.Context, log *slog.Logger, servers ...*http.Server) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	errs := make(chan error, len(servers))
	for _, srv := range servers {
		go func() {
			err := srv.ListenAndServe()
			if errors.Is(err, http.ErrServerClosed) {
				err = nil
			}
			errs <- err
		}()
	}
	go func() {
		<-ctx.Done()
		shutdownCtx, stop := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer stop()
		for _, srv := range servers {
			if err := srv.Shutdown(shutdownCtx); err != nil {
				log.Error("shut down the server", "addr", srv.Addr, "err", err)
			}
		}
	}()
	var first error
	for range servers {
		if err := <-errs; err != nil && first == nil {
			first = err
			cancel()
		}
	}
	return first
}

// run loads the configuration, opens the database and serves HTTP until SIGINT or SIGTERM,
// then shuts down gracefully.
func run(log *slog.Logger) error {
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		return err
	}
	if cfg.InviteCodeIgnored {
		log.Warn("OFERTAS_INVITE_CODE is ignored; make invites with sudo ofertas-invite")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	d, err := db.Open(cfg.DBPath)
	if err != nil {
		return err
	}
	defer func() { _ = d.Close() }()
	// OFERTAS_NTFY_TOPIC and OFERTAS_DIGEST_TO are defaults for the first account, copied once
	if err := db.SeedAdmin(ctx, d, cfg.NtfyTopic, cfg.DigestTo); err != nil {
		return fmt.Errorf("seed the administrator's notification settings: %w", err)
	}

	bus := events.New()
	r := newRadar(d, cfg, log)
	srv := api.New(d, cfg, bus, log, api.WithRadar(r))

	go srv.Housekeeping(ctx, time.Hour)
	if cfg.Collect {
		go r.Loop(ctx, cfg.PollInterval)
		go r.DigestLoop(ctx)
		go r.EndedLoop(ctx, time.Hour)
	}

	servers := []*http.Server{{
		Addr:              cfg.Addr,
		Handler:           srv.Routes(web.Dist()),
		ReadHeaderTimeout: 10 * time.Second,
		// no WriteTimeout: SSE connections stay open indefinitely
	}}
	// The internal listener, for `ofertas review`, exists only when a token is set.
	if cfg.InternalToken != "" {
		servers = append(servers, &http.Server{
			Addr:              cfg.InternalAddr,
			Handler:           srv.InternalRoutes(),
			ReadHeaderTimeout: 10 * time.Second,
			WriteTimeout:      30 * time.Second,
		})
		log.Info("internal listener", "addr", cfg.InternalAddr)
	}

	log.Info("listening", "addr", cfg.Addr, "version", version, "db", cfg.DBPath)
	return serveAll(ctx, log, servers...)
}
