// Package api implements the HTTP router, JSON/error response helpers,
// REST handlers, and SSE streaming endpoint for guard-web.
package api

import (
	"net/http"

	"guard/internal/adapters/web/contract"
	"guard/internal/adapters/web/contract/schema"
)

// NewRouter builds the guard-web HTTP handler with standard REST/SSE routes
// and the RequestID -> Recover -> Logging -> OriginCheck middleware chain.
func NewRouter(cfg contract.RouterConfig) http.Handler {
	mux := http.NewServeMux()

	vaults := &vaultHandler{mgr: cfg.Vaults}
	vaults.register(mux)

	threads := &threadHandler{svc: cfg.Threads, vaults: cfg.Vaults}
	threads.register(mux)

	sessions := &sessionHandler{svc: cfg.Sessions, vaults: cfg.Vaults}
	sessions.register(mux)

	trustPolicy := &trustPolicyHandler{svc: cfg.TrustPolicy, vaults: cfg.Vaults}
	trustPolicy.register(mux)

	workflow := &workflowHandler{svc: cfg.Workflow, vaults: cfg.Vaults}
	workflow.register(mux)

	semantics := &semanticsHandler{svc: cfg.Semantics, vaults: cfg.Vaults}
	semantics.register(mux)

	files := &fileHandler{svc: cfg.Files, vaults: cfg.Vaults}
	files.register(mux)

	presets := &presetHandler{svc: cfg.Presets}
	presets.register(mux)

	events := &eventHandler{broker: cfg.Events, vaults: cfg.Vaults}
	events.register(mux)

	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, r, http.StatusNotFound, schema.ErrCodeNotFound, "endpoint not found")
	})

	if cfg.StaticHandler != nil {
		mux.Handle("/", cfg.StaticHandler)
	}

	var handler http.Handler = mux
	if cfg.Middlewares.OriginCheck != nil {
		handler = cfg.Middlewares.OriginCheck(handler)
	}
	if cfg.Middlewares.Logging != nil {
		handler = cfg.Middlewares.Logging(handler)
	}
	if cfg.Middlewares.Recover != nil {
		handler = cfg.Middlewares.Recover(handler)
	}
	if cfg.Middlewares.RequestID != nil {
		handler = cfg.Middlewares.RequestID(handler)
	}
	return handler
}
