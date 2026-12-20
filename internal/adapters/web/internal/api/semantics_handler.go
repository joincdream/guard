package api

import (
	"context"
	"net/http"
	"strings"

	"guard/internal/adapters/web/contract"
	"guard/internal/adapters/web/contract/schema"
)

type semanticsHandler struct {
	svc    contract.SemanticsService
	vaults contract.VaultManager
}

func (h *semanticsHandler) resolveService(ctx context.Context, w http.ResponseWriter, r *http.Request) contract.SemanticsService {
	if h.vaults != nil {
		rt, err := h.vaults.Resolve(ctx, extractVaultID(r))
		if err != nil {
			writeDomainError(w, r, err)
			return nil
		}
		if rt != nil && rt.Semantics() != nil {
			return rt.Semantics()
		}
	}
	if h.svc == nil {
		writeError(w, r, http.StatusInternalServerError, schema.ErrCodeInternal, "semantics service unavailable")
		return nil
	}
	return h.svc
}

func (h *semanticsHandler) register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/semantics", h.handleGetSemantics)
	mux.HandleFunc("PUT /api/semantics", h.handleUpdateSemantics)
	mux.HandleFunc("DELETE /api/semantics", h.handleResetSemantics)
	mux.HandleFunc("POST /api/semantics/preset", h.handleApplyPreset)
	mux.HandleFunc("POST /api/semantics/import", h.handleImportYAML)
	mux.HandleFunc("GET /api/semantics/export", h.handleExportYAML)
	mux.HandleFunc("GET /api/semantics/preview", h.handlePreview)
	mux.HandleFunc("GET /api/semantics/revisions", h.handleListRevisions)
	mux.HandleFunc("POST /api/semantics/rollback", h.handleRollback)
}

func (h *semanticsHandler) handleGetSemantics(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := withRequestTimeout(r)
	defer cancel()

	svc := h.resolveService(ctx, w, r)
	if svc == nil {
		return
	}
	resp, err := svc.GetSemantics(ctx)
	if err != nil {
		writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *semanticsHandler) handleUpdateSemantics(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := withRequestTimeout(r)
	defer cancel()

	svc := h.resolveService(ctx, w, r)
	if svc == nil {
		return
	}
	var req schema.UpdateModeSemanticsRequest
	if err := decodeJSONBody(w, r, &req, false); err != nil {
		writeDomainError(w, r, err)
		return
	}
	resp, err := svc.UpdateSemantics(ctx, req)
	if err != nil {
		writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *semanticsHandler) handleResetSemantics(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := withRequestTimeout(r)
	defer cancel()

	svc := h.resolveService(ctx, w, r)
	if svc == nil {
		return
	}
	resp, err := svc.ResetToYAML(ctx)
	if err != nil {
		writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *semanticsHandler) handleApplyPreset(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := withRequestTimeout(r)
	defer cancel()

	svc := h.resolveService(ctx, w, r)
	if svc == nil {
		return
	}
	var req schema.ApplyModeSemanticsPresetRequest
	if err := decodeJSONBody(w, r, &req, false); err != nil {
		writeDomainError(w, r, err)
		return
	}
	resp, err := svc.ApplyPreset(ctx, req)
	if err != nil {
		writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *semanticsHandler) handleImportYAML(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := withRequestTimeout(r)
	defer cancel()

	svc := h.resolveService(ctx, w, r)
	if svc == nil {
		return
	}
	var req schema.ImportModeSemanticsYAMLRequest
	if err := decodeJSONBody(w, r, &req, true); err != nil {
		writeDomainError(w, r, err)
		return
	}
	resp, err := svc.ImportFromYAML(ctx, req)
	if err != nil {
		writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *semanticsHandler) handleExportYAML(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := withRequestTimeout(r)
	defer cancel()

	svc := h.resolveService(ctx, w, r)
	if svc == nil {
		return
	}
	resp, err := svc.ExportYAML(ctx)
	if err != nil {
		writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *semanticsHandler) handlePreview(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := withRequestTimeout(r)
	defer cancel()

	svc := h.resolveService(ctx, w, r)
	if svc == nil {
		return
	}
	mode := strings.TrimSpace(r.URL.Query().Get("mode"))
	resp, err := svc.Preview(ctx, mode)
	if err != nil {
		writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *semanticsHandler) handleListRevisions(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := withRequestTimeout(r)
	defer cancel()

	svc := h.resolveService(ctx, w, r)
	if svc == nil {
		return
	}
	limit := parsePositiveLimit(r.URL.Query().Get("limit"), 20)
	resp, err := svc.ListRevisions(ctx, limit)
	if err != nil {
		writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *semanticsHandler) handleRollback(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := withRequestTimeout(r)
	defer cancel()

	svc := h.resolveService(ctx, w, r)
	if svc == nil {
		return
	}
	var req schema.RollbackModeSemanticsRequest
	if err := decodeJSONBody(w, r, &req, false); err != nil {
		writeDomainError(w, r, err)
		return
	}
	resp, err := svc.Rollback(ctx, req)
	if err != nil {
		writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}
