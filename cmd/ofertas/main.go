// Command ofertas runs the ofertas.app server: the JSON API, the embedded web app and the background jobs.
// With "invite" as its first argument it creates a single-use sign-up code instead.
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

// main dispatches to the invite command or starts the server, exiting with status 1 on error.
func main() {
	if len(os.Args) > 1 && os.Args[1] == "invite" {
		if err := runInvite(os.Args[2:], os.Getenv, os.Stdout, time.Now()); err != nil {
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

// startRadar starts the fetch loop and the digest loop, which stop when ctx is cancelled. Pushes and the digest
// are off when ntfy or SMTP are not configured.
func startRadar(ctx context.Context, d *sql.DB, cfg config.Config, log *slog.Logger) {
	r := &radar.Radar{
		DB:       d,
		Resolver: &dedup.Resolver{DB: d, Now: time.Now},
		Cfg:      cfg,
		Now:      time.Now,
		Log:      log,
	}
	if cfg.NtfyTopic != "" {
		r.Ntfy = notify.Ntfy{Server: cfg.NtfyServer, Topic: cfg.NtfyTopic}
	}
	if cfg.DigestEnabled() {
		r.Mailer = notify.Mailer{Addr: cfg.SMTPAddr, User: cfg.SMTPUser, Password: cfg.SMTPPassword, From: cfg.SMTPUser, To: cfg.DigestTo}
	}
	go r.Loop(ctx, cfg.PollInterval)
	go r.DigestLoop(ctx)
}

// run loads the configuration, opens the database and serves HTTP until SIGINT or SIGTERM,
// then shuts down gracefully.
func run(log *slog.Logger) error {
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	d, err := db.Open(cfg.DBPath)
	if err != nil {
		return err
	}
	defer func() { _ = d.Close() }()

	bus := events.New()
	srv := api.New(d, cfg, bus, log)

	go srv.Housekeeping(ctx, time.Hour)
	if cfg.Collect {
		startRadar(ctx, d, cfg, log)
	}

	httpSrv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           srv.Routes(web.Dist()),
		ReadHeaderTimeout: 10 * time.Second,
		// no WriteTimeout: SSE connections stay open indefinitely
	}
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := httpSrv.Shutdown(shutdownCtx); err != nil {
			log.Error("shut down the server", "err", err)
		}
	}()

	log.Info("listening", "addr", cfg.Addr, "version", version, "db", cfg.DBPath)
	if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
