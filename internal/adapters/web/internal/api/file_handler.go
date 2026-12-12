package api

import (
	"context"
	"net/http"

	"guard/internal/adapters/web/contract"
	"guard/internal/adapters/web/contract/schema"
)

type fileHandler struct {
	svc    contract.FileService
	vaults contract.VaultManager
}

func (h *fileHandler) resolveService(ctx context.Context, w http.ResponseWriter, r *http.Request) contract.FileService {
	if h.vaults != nil {
		rt, err := h.vaults.Resolve(ctx, extractVaultID(r))
		if err != nil {
			writeDomainError(w, r, err)
			return nil
		}
		if rt != nil && rt.Files() != nil {
			return rt.Files()
		}
	}
	if h.svc == nil {
		writeError(w, r, http.StatusInternalServerError, schema.ErrCodeInternal, "file service unavailable")
		return nil
	}
	return h.svc
}

func (h *fileHandler) register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/files", h.handleReadFile)
}

func (h *fileHandler) handleReadFile(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := withRequestTimeout(r)
	defer cancel()

	svc := h.resolveService(ctx, w, r)
	if svc == nil {
		return
	}

	resp, err := svc.ReadFile(ctx, r.URL.Query().Get("path"))
	if err != nil {
		writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}
