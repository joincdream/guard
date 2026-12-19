package api

import (
	"context"
	"net/http"

	"guard/internal/adapters/web/contract"
	"guard/internal/adapters/web/contract/schema"
)

type trustPolicyHandler struct {
	svc    contract.TrustPolicyService
	vaults contract.VaultManager
}

func (h *trustPolicyHandler) resolveService(ctx context.Context, w http.ResponseWriter, r *http.Request) contract.TrustPolicyService {
	if h.vaults != nil {
		rt, err := h.vaults.Resolve(ctx, extractVaultID(r))
		if err != nil {
			writeDomainError(w, r, err)
			return nil
		}
		if rt != nil && rt.TrustPolicy() != nil {
			return rt.TrustPolicy()
		}
	}
	if h.svc == nil {
		writeError(w, r, http.StatusInternalServerError, schema.ErrCodeInternal, "trust policy service unavailable")
		return nil
	}
	return h.svc
}

func (h *trustPolicyHandler) register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/trust-policy", h.handleGetTrustPolicy)
	mux.HandleFunc("PUT /api/trust-policy", h.handleUpdateTrustPolicy)
	mux.HandleFunc("DELETE /api/trust-policy/override", h.handleResetTrustPolicyOverride)
}

func (h *trustPolicyHandler) handleGetTrustPolicy(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := withRequestTimeout(r)
	defer cancel()

	svc := h.resolveService(ctx, w, r)
	if svc == nil {
		return
	}

	resp, err := svc.GetTrustPolicy(ctx)
	if err != nil {
		writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *trustPolicyHandler) handleUpdateTrustPolicy(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := withRequestTimeout(r)
	defer cancel()

	svc := h.resolveService(ctx, w, r)
	if svc == nil {
		return
	}

	var req schema.UpdateTrustPolicyRequest
	if err := decodeJSONBody(w, r, &req, false); err != nil {
		writeDomainError(w, r, err)
		return
	}

	resp, err := svc.UpdateTrustPolicy(ctx, req)
	if err != nil {
		writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *trustPolicyHandler) handleResetTrustPolicyOverride(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := withRequestTimeout(r)
	defer cancel()

	svc := h.resolveService(ctx, w, r)
	if svc == nil {
		return
	}

	resp, err := svc.ResetTrustPolicyOverride(ctx)
	if err != nil {
		writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}
