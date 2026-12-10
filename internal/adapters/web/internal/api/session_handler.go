package api

import (
	"net/http"

	"guard/internal/adapters/web/contract"
	"guard/internal/adapters/web/contract/schema"
)

type sessionHandler struct {
	svc contract.SessionService
}

func (h *sessionHandler) register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/sessions", h.handleListSessions)
	mux.HandleFunc("GET /api/sessions/{id}/policy", h.handleGetSessionPolicy)
	mux.HandleFunc("GET /api/policies", h.handleGetWorkspacePolicies)
	mux.HandleFunc("POST /api/sessions/{id}/reset", h.handleResetViolations)
}

func (h *sessionHandler) handleListSessions(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeError(w, r, http.StatusInternalServerError, schema.ErrCodeInternal, "session service unavailable")
		return
	}
	ctx, cancel := withRequestTimeout(r)
	defer cancel()

	resp, err := h.svc.ListSessions(ctx)
	if err != nil {
		writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *sessionHandler) handleGetSessionPolicy(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeError(w, r, http.StatusInternalServerError, schema.ErrCodeInternal, "session service unavailable")
		return
	}
	ctx, cancel := withRequestTimeout(r)
	defer cancel()

	resp, err := h.svc.GetSessionPolicy(ctx, r.PathValue("id"))
	if err != nil {
		writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *sessionHandler) handleGetWorkspacePolicies(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeError(w, r, http.StatusInternalServerError, schema.ErrCodeInternal, "session service unavailable")
		return
	}
	ctx, cancel := withRequestTimeout(r)
	defer cancel()

	resp, err := h.svc.GetWorkspacePolicies(ctx)
	if err != nil {
		writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *sessionHandler) handleResetViolations(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeError(w, r, http.StatusInternalServerError, schema.ErrCodeInternal, "session service unavailable")
		return
	}
	ctx, cancel := withRequestTimeout(r)
	defer cancel()

	resp, err := h.svc.ResetViolations(ctx, r.PathValue("id"))
	if err != nil {
		writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}
