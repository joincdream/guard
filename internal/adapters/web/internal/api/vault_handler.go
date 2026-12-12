package api

import (
	"net/http"
	"strings"

	"guard/internal/adapters/web/contract"
	"guard/internal/adapters/web/contract/schema"
)

func extractVaultID(r *http.Request) string {
	if r == nil {
		return ""
	}
	if q := strings.TrimSpace(r.URL.Query().Get("vault")); q != "" {
		return q
	}
	return strings.TrimSpace(r.Header.Get("X-Guard-Vault"))
}

type vaultHandler struct {
	mgr contract.VaultManager
}

func (h *vaultHandler) register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/vaults", h.handleListVaults)
	mux.HandleFunc("POST /api/vaults", h.handleRegisterVault)
	mux.HandleFunc("GET /api/vaults/{id}", h.handleGetVault)
	mux.HandleFunc("PATCH /api/vaults/{id}", h.handleUpdateVault)
	mux.HandleFunc("DELETE /api/vaults/{id}", h.handleUnregisterVault)
}

func (h *vaultHandler) handleListVaults(w http.ResponseWriter, r *http.Request) {
	if h.mgr == nil {
		writeError(w, r, http.StatusInternalServerError, schema.ErrCodeInternal, "vault manager unavailable")
		return
	}
	ctx, cancel := withRequestTimeout(r)
	defer cancel()

	resp, err := h.mgr.ListVaults(ctx)
	if err != nil {
		writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *vaultHandler) handleRegisterVault(w http.ResponseWriter, r *http.Request) {
	if h.mgr == nil {
		writeError(w, r, http.StatusInternalServerError, schema.ErrCodeInternal, "vault manager unavailable")
		return
	}
	var req schema.RegisterVaultRequest
	if err := decodeJSONBody(w, r, &req, false); err != nil {
		writeDomainError(w, r, err)
		return
	}
	ctx, cancel := withRequestTimeout(r)
	defer cancel()

	summary, created, err := h.mgr.RegisterVault(ctx, req)
	if err != nil {
		writeDomainError(w, r, err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	writeJSON(w, status, summary)
}

func (h *vaultHandler) handleGetVault(w http.ResponseWriter, r *http.Request) {
	if h.mgr == nil {
		writeError(w, r, http.StatusInternalServerError, schema.ErrCodeInternal, "vault manager unavailable")
		return
	}
	ctx, cancel := withRequestTimeout(r)
	defer cancel()

	summary, err := h.mgr.GetVault(ctx, r.PathValue("id"))
	if err != nil {
		writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, summary)
}

func (h *vaultHandler) handleUpdateVault(w http.ResponseWriter, r *http.Request) {
	if h.mgr == nil {
		writeError(w, r, http.StatusInternalServerError, schema.ErrCodeInternal, "vault manager unavailable")
		return
	}
	var req schema.UpdateVaultRequest
	if err := decodeJSONBody(w, r, &req, false); err != nil {
		writeDomainError(w, r, err)
		return
	}
	ctx, cancel := withRequestTimeout(r)
	defer cancel()

	summary, err := h.mgr.UpdateVault(ctx, r.PathValue("id"), req)
	if err != nil {
		writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, summary)
}

func (h *vaultHandler) handleUnregisterVault(w http.ResponseWriter, r *http.Request) {
	if h.mgr == nil {
		writeError(w, r, http.StatusInternalServerError, schema.ErrCodeInternal, "vault manager unavailable")
		return
	}
	ctx, cancel := withRequestTimeout(r)
	defer cancel()

	resp, err := h.mgr.UnregisterVault(ctx, r.PathValue("id"))
	if err != nil {
		writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}
