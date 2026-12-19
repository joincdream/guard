package api

import (
	"context"
	"net/http"

	"guard/internal/adapters/web/contract"
	"guard/internal/adapters/web/contract/schema"
)

type sessionHandler struct {
	svc    contract.SessionService
	vaults contract.VaultManager
}

func (h *sessionHandler) resolveService(ctx context.Context, w http.ResponseWriter, r *http.Request) contract.SessionService {
	if h.vaults != nil {
		rt, err := h.vaults.Resolve(ctx, extractVaultID(r))
		if err != nil {
			writeDomainError(w, r, err)
			return nil
		}
		if rt != nil && rt.Sessions() != nil {
			return rt.Sessions()
		}
	}
	if h.svc == nil {
		writeError(w, r, http.StatusInternalServerError, schema.ErrCodeInternal, "session service unavailable")
		return nil
	}
	return h.svc
}

func (h *sessionHandler) register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/sessions", h.handleListSessions)
	mux.HandleFunc("GET /api/sessions/{id}/policy", h.handleGetSessionPolicy)
	mux.HandleFunc("GET /api/policies", h.handleGetWorkspacePolicies)
	mux.HandleFunc("POST /api/sessions/{id}/reset", h.handleResetViolations)
	mux.HandleFunc("PATCH /api/sessions/{id}/mode", h.handleUpdateMode)
	mux.HandleFunc("PATCH /api/sessions/{id}/scope", h.handleUpdateScope)
	mux.HandleFunc("POST /api/sessions/{id}/pause", h.handlePauseSession)
	mux.HandleFunc("POST /api/sessions/{id}/resume", h.handleResumeSession)
}

func (h *sessionHandler) handleListSessions(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := withRequestTimeout(r)
	defer cancel()

	svc := h.resolveService(ctx, w, r)
	if svc == nil {
		return
	}

	resp, err := svc.ListSessions(ctx)
	if err != nil {
		writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *sessionHandler) handleGetSessionPolicy(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := withRequestTimeout(r)
	defer cancel()

	svc := h.resolveService(ctx, w, r)
	if svc == nil {
		return
	}

	resp, err := svc.GetSessionPolicy(ctx, r.PathValue("id"))
	if err != nil {
		writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *sessionHandler) handleGetWorkspacePolicies(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := withRequestTimeout(r)
	defer cancel()

	svc := h.resolveService(ctx, w, r)
	if svc == nil {
		return
	}

	resp, err := svc.GetWorkspacePolicies(ctx)
	if err != nil {
		writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *sessionHandler) handleResetViolations(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := withRequestTimeout(r)
	defer cancel()

	svc := h.resolveService(ctx, w, r)
	if svc == nil {
		return
	}

	resp, err := svc.ResetViolations(ctx, r.PathValue("id"))
	if err != nil {
		writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *sessionHandler) handleUpdateMode(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := withRequestTimeout(r)
	defer cancel()

	svc := h.resolveService(ctx, w, r)
	if svc == nil {
		return
	}

	var req schema.UpdateSessionModeRequest
	if err := decodeJSONBody(w, r, &req, false); err != nil {
		writeDomainError(w, r, err)
		return
	}

	resp, err := svc.UpdateMode(ctx, r.PathValue("id"), req)
	if err != nil {
		writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *sessionHandler) handleUpdateScope(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := withRequestTimeout(r)
	defer cancel()

	svc := h.resolveService(ctx, w, r)
	if svc == nil {
		return
	}

	var req schema.UpdateSessionScopeRequest
	if err := decodeJSONBody(w, r, &req, false); err != nil {
		writeDomainError(w, r, err)
		return
	}

	resp, err := svc.UpdateScope(ctx, r.PathValue("id"), req)
	if err != nil {
		writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *sessionHandler) handlePauseSession(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := withRequestTimeout(r)
	defer cancel()

	svc := h.resolveService(ctx, w, r)
	if svc == nil {
		return
	}

	var req schema.PauseSessionRequest
	if err := decodeJSONBody(w, r, &req, true); err != nil {
		writeDomainError(w, r, err)
		return
	}

	resp, err := svc.PauseSession(ctx, r.PathValue("id"), req)
	if err != nil {
		writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *sessionHandler) handleResumeSession(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := withRequestTimeout(r)
	defer cancel()

	svc := h.resolveService(ctx, w, r)
	if svc == nil {
		return
	}

	var req schema.ResumeSessionRequest
	if err := decodeJSONBody(w, r, &req, true); err != nil {
		writeDomainError(w, r, err)
		return
	}

	resp, err := svc.ResumeSession(ctx, r.PathValue("id"), req)
	if err != nil {
		writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}
