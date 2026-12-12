package tarsserver

import (
	"io"
	"net/http"
	"time"

	"github.com/devlikebear/tars/internal/apihandlers"
	"github.com/devlikebear/tars/internal/config"
	"github.com/devlikebear/tars/internal/llm"
	"github.com/rs/zerolog"
)

// buildSetupOnlyAPIMux constructs the *serveAPIRuntime that powers the
// degraded boot mode: an HTTP server with the wizard surface only.
// Background fields (agentRuntime, cronManager, pulseRuntime,
// reflectionRuntime, extensionsManager, telegramPoller,
// agentRuntimeAgentsWatch, watchdogManager) stay nil so the existing
// nil-checks in startBackgrounds and shutdownRuntime skip them.
//
// deps.LLMReady must be false; the caller (buildAPIMux) is responsible
// for the branch.
func buildSetupOnlyAPIMux(opts *options, deps runtimeDeps, nowFn func() time.Time, logger zerolog.Logger, _ io.Writer) (*serveAPIRuntime, error) {
	cfg := deps.cfg
	consoleHandler, consoleBuild, err := newConsoleHandler(logger)
	if err != nil {
		return nil, err
	}
	healthzHandler := newHealthzAPIHandler(nowFn, dashboardAuthHealthzStatus(cfg), func() bool { return config.NeedsSetup(cfg) }, func() string { return consoleBuild }, func() string { return cfg.Console.DefaultMode }, func() bool { return cfg.Console.ExpertMode }, true)
	setupHandler := apihandlers.NewSetupHandler(opts.ConfigPath, cfg, logger)
	configHandler := apihandlers.NewConfigHandler(opts.ConfigPath, cfg, cfg.WorkspaceDir, execRestart, logger)
	authHandler := newAuthAPIHandler(cfg.APIAuthMode, cfg.WorkspaceDir)
	remoteAccessHandler := apihandlers.NewRemoteAccessHandler(apihandlers.RemoteAccessOptions{
		Config:     cfg,
		ConfigPath: opts.ConfigPath,
		Logger:     logger,
	})
	// providers/models picker — wired even in setup-only so the Step 2
	// "Refresh from provider" button can call /v1/models with the user's
	// just-typed credentials. The cache lives in the workspace dir; the
	// user-supplied workspace dir is created by buildBaseDeps already.
	providerModelsCache, err := newProviderModelsCache(providerModelsCachePath(cfg), providerModelsCacheTTL, nowFn)
	if err != nil {
		return nil, err
	}
	providerModelsService := newProviderModelsService(cfg, providerModelsCache, llm.NewModelFetcher(), nowFn)
	providersModelsHandler := newProvidersModelsAPIHandler(providerModelsService, logger)

	mux := http.NewServeMux()
	registerSetupOnlyRoutes(mux, setupOnlyHandlers{
		healthz:         healthzHandler,
		setup:           setupHandler,
		config:          configHandler,
		auth:            authHandler,
		remoteAccess:    remoteAccessHandler,
		console:         consoleHandler,
		providersModels: providersModelsHandler,
		// What this computer still needs before the engine can start
		// (installed? signed in? gh?): the focus setup screen reads these
		// while the server has no engine. Both stand on the config alone.
		easyReadiness:  newEasyReadinessHandler(cfg),
		focusReadiness: newFocusReadinessHandler(cfg),
		// events handler intentionally omitted for now — the SPA falls back
		// to polling healthz when the SSE stream is unavailable, and adding
		// the broker here would pull in unused background goroutines.
	})
	rootHandler := applyAPIMiddleware(cfg, logger, mux, io.Discard)

	server := &http.Server{
		Addr:    opts.APIAddr,
		Handler: rootHandler,
	}
	return &serveAPIRuntime{
		cfg:        cfg,
		configPath: opts.ConfigPath,
		server:     server,
	}, nil
}

// setupOnlyHandlers groups the small set of HTTP handlers that the
// degraded boot mode (Phase 2 of the onboarding plan) wires into a
// dedicated mux. Anything outside this set is intentionally absent —
// chat / agent runtime / cron / pulse / reflection / memory / sessions
// have no useful response without an LLM router and the catch-all
// 503 fallback steers the wizard toward the supported surface.
type setupOnlyHandlers struct {
	healthz         http.Handler
	setup           http.Handler
	config          http.Handler // serves /v1/admin/config{,/values,/schema} and /v1/admin/restart
	auth            http.Handler
	remoteAccess    http.Handler
	events          http.Handler // optional — SSE keepalive so the SPA stays connected
	console         http.Handler
	providersModels http.Handler // optional — /v1/providers + /v1/models for the wizard model picker
	easyReadiness   http.Handler // optional — /v1/easy/readiness + /v1/easy/sign-in-window
	focusReadiness  http.Handler // optional — /v1/focus/readiness
}

// registerSetupOnlyRoutes wires the minimal set of endpoints the
// onboarding wizard needs onto mux. All other /v1/* paths get the
// setupOnlyFallback (HTTP 503 + JSON hint), and "/" redirects to the
// console so a browser hitting the root lands on the wizard.
func registerSetupOnlyRoutes(mux *http.ServeMux, handlers setupOnlyHandlers) {
	mux.Handle("/v1/healthz", handlers.healthz)
	mux.Handle("/v1/setup/status", handlers.setup)
	mux.Handle("/v1/admin/config", handlers.config)
	mux.Handle("/v1/admin/config/values", handlers.config)
	mux.Handle("/v1/admin/config/schema", handlers.config)
	mux.Handle("/v1/admin/restart", handlers.config)
	// Easy mode's first run: Claude Code on every tier, then a restart.
	mux.Handle("/v1/admin/setup/easy", handlers.config)
	mux.Handle("/v1/auth/whoami", handlers.auth)
	mux.Handle("/v1/auth/login", handlers.auth)
	mux.Handle("/v1/auth/pairing-login", handlers.auth)
	mux.Handle("/v1/auth/logout", handlers.auth)
	mux.Handle("/v1/auth/users/", handlers.auth)
	if handlers.remoteAccess != nil {
		mux.Handle("/v1/admin/remote-access/status", handlers.remoteAccess)
		mux.Handle("/v1/admin/remote-access/enable", handlers.remoteAccess)
		mux.Handle("/v1/admin/remote-access/disable", handlers.remoteAccess)
	}
	if handlers.providersModels != nil {
		mux.Handle("/v1/providers", handlers.providersModels)
		mux.Handle("/v1/models", handlers.providersModels)
		mux.Handle("/v1/admin/setup/discover", handlers.providersModels)
	}
	if handlers.easyReadiness != nil {
		mux.Handle("/v1/easy/readiness", handlers.easyReadiness)
		mux.Handle("/v1/easy/sign-in-window", handlers.easyReadiness)
	}
	if handlers.focusReadiness != nil {
		mux.Handle("/v1/focus/readiness", handlers.focusReadiness)
	}
	if handlers.events != nil {
		mux.Handle("/v1/events/stream", handlers.events)
	}
	if handlers.console != nil {
		mux.Handle("/console", handlers.console)
		mux.Handle("/console/", handlers.console)
	}
	mux.Handle("/v1/", http.HandlerFunc(setupOnlyFallback))
	mux.Handle("/", http.HandlerFunc(setupOnlyRoot))
}

// setupOnlyFallback rejects unsupported /v1/* requests with a 503 +
// JSON hint pointing at /console. The Phase 3 wizard should never
// hit this path in practice, but a clear response beats a confusing
// 404 if it does (or if external code probes the server).
func setupOnlyFallback(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusServiceUnavailable, map[string]any{
		"error":       "service unavailable in setup-only mode",
		"hint":        "complete setup at /console to enable this endpoint",
		"path":        r.URL.Path,
		"needs_setup": true,
	})
}

// setupOnlyRoot mirrors the production root handler: "/" redirects to
// the console wizard, anything else 404s. Console assets themselves
// are served by the dedicated /console handler registered above.
func setupOnlyRoot(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/" {
		http.Redirect(w, r, "/console/", http.StatusFound)
		return
	}
	http.NotFound(w, r)
}
