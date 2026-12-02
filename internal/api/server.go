// Package api serves the JSON API under /api, the web app and /healthz.
package api

import (
	"context"
	"database/sql"
	"io/fs"
	"log/slog"
	"net/http"
	"time"

	"ofertas/internal/api/auth"
	"ofertas/internal/api/collect"
	"ofertas/internal/api/deal"
	"ofertas/internal/api/httpx"
	"ofertas/internal/api/internalroutes"
	"ofertas/internal/api/people"
	"ofertas/internal/api/settings"
	apisource "ofertas/internal/api/source"
	"ofertas/internal/api/topic"
	"ofertas/internal/config"
	"ofertas/internal/events"
	"ofertas/internal/radar"
)

// Server holds what the HTTP handlers share: the database, the settings and the background services.
type Server struct {
	*httpx.Env
	auth     *auth.Handler
	deals    *deal.Handler
	topics   *topic.Handler
	sources  *apisource.Handler
	settings *settings.Handler
	collect  *collect.Handler
	people   *people.Handler
	internal *internalroutes.Handler
}

// Option changes how New builds a Server.
type Option func(*options)

// options are what the Options set before the handlers are built.
type options struct {
	radar *radar.Radar
	check apisource.Checker
}

// WithRadar sets the radar the API asks to rematch topics and push confirmed deals, and whose Ntfy sends the
// test push. Without it the Server builds a radar with no pushes.
func WithRadar(r *radar.Radar) Option { return func(o *options) { o.radar = r } }

// WithChannelCheck replaces the check that a Telegram channel has a public preview, which by default fetches
// it from t.me. Tests use it to stay off the network.
func WithChannelCheck(c apisource.Checker) Option { return func(o *options) { o.check = c } }

// New returns a Server ready to route requests.
func New(db *sql.DB, cfg config.Config, bus *events.Bus, log *slog.Logger, opts ...Option) *Server {
	env := &httpx.Env{DB: db, Cfg: cfg, Bus: bus, Log: log, Now: time.Now}
	o := options{check: apisource.CheckTelegram}
	for _, opt := range opts {
		opt(&o)
	}
	if o.radar == nil {
		o.radar = &radar.Radar{DB: db, Cfg: cfg, Log: log, Now: func() time.Time { return env.Now() }}
	}
	if o.radar.OnChange == nil {
		o.radar.OnChange = func() { env.NotifyAll(context.Background()) }
	}
	return &Server{
		Env:      env,
		auth:     auth.New(env, httpx.NewRateLimiter(10, 15*time.Minute)),
		deals:    deal.New(env),
		topics:   topic.New(env, o.radar),
		sources:  apisource.New(env, o.check, o.radar),
		settings: settings.New(env, o.radar.Ntfy, o.radar),
		collect:  collect.New(env, o.radar),
		people:   people.New(env),
		internal: internalroutes.New(env, cfg.InternalToken, o.radar),
	}
}

// Routes returns the handler for every route: the API, /healthz and the web app served from spa,
// wrapped in logging, panic recovery and the security headers.
func (s *Server) Routes(spa fs.FS) http.Handler {
	mux := http.NewServeMux()
	public := s.Handle
	user := func(h httpx.HandlerFunc) http.Handler { return s.auth.RequireUser(s.Handle(h)) }

	s.auth.Routes(mux, public, user)
	mux.Handle("GET /api/events", user(s.events))
	s.deals.Routes(mux, user)
	s.topics.Routes(mux, user)
	s.sources.Routes(mux, user)
	s.settings.Routes(mux, user)
	s.collect.Routes(mux, user)
	s.people.Routes(mux, user)

	mux.HandleFunc("GET /healthz", s.healthz)
	mux.Handle("/api/", public(func(http.ResponseWriter, *http.Request) error { return httpx.ErrNotFound }))
	mux.Handle("/", spaHandler(spa))

	return s.logRequests(s.recoverPanic(s.securityHeaders(s.devCORS(s.sameOriginWrites(mux)))))
}

// InternalRoutes returns the handler of the internal listener, which serves /internal/* behind the bearer token
// of the configuration. It is meant for a listener of its own, never for the public one.
func (s *Server) InternalRoutes() http.Handler {
	mux := http.NewServeMux()
	s.internal.Routes(mux)
	return s.logRequests(s.recoverPanic(mux))
}

// healthz answers "ok" while the database responds, and 503 otherwise.
func (s *Server) healthz(w http.ResponseWriter, r *http.Request) {
	if err := s.DB.PingContext(r.Context()); err != nil {
		http.Error(w, "database unavailable", http.StatusServiceUnavailable)
		return
	}
	_, _ = w.Write([]byte("ok"))
}
