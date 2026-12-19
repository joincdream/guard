package api

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"guard/internal/adapters/web/contract"
	"guard/internal/adapters/web/contract/schema"
)

type workflowHandler struct {
	svc    contract.WorkflowService
	vaults contract.VaultManager
}

func (h *workflowHandler) resolveService(ctx context.Context, w http.ResponseWriter, r *http.Request) contract.WorkflowService {
	if h.vaults != nil {
		rt, err := h.vaults.Resolve(ctx, extractVaultID(r))
		if err != nil {
			writeDomainError(w, r, err)
			return nil
		}
		if rt != nil && rt.Workflow() != nil {
			return rt.Workflow()
		}
	}
	if h.svc == nil {
		writeError(w, r, http.StatusInternalServerError, schema.ErrCodeInternal, "workflow service unavailable")
		return nil
	}
	return h.svc
}

func (h *workflowHandler) register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/workflow", h.handleGetWorkflow)
	mux.HandleFunc("PUT /api/workflow", h.handleUpdateWorkflow)
	mux.HandleFunc("DELETE /api/workflow", h.handleResetWorkflow)
	mux.HandleFunc("POST /api/workflow/preset", h.handleApplyPreset)
	mux.HandleFunc("POST /api/workflow/import", h.handleImportYAML)
	mux.HandleFunc("GET /api/workflow/export", h.handleExportYAML)
	mux.HandleFunc("POST /api/workflow/simulate", h.handleSimulate)
	mux.HandleFunc("GET /api/workflow/revisions", h.handleListRevisions)
	mux.HandleFunc("POST /api/workflow/rollback", h.handleRollback)
	mux.HandleFunc("GET /api/workflow/audit", h.handleListAudits)
}

func (h *workflowHandler) handleGetWorkflow(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := withRequestTimeout(r)
	defer cancel()

	svc := h.resolveService(ctx, w, r)
	if svc == nil {
		return
	}
	resp, err := svc.GetWorkflow(ctx)
	if err != nil {
		writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *workflowHandler) handleUpdateWorkflow(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := withRequestTimeout(r)
	defer cancel()

	svc := h.resolveService(ctx, w, r)
	if svc == nil {
		return
	}
	var req schema.UpdateWorkflowPolicyRequest
	if err := decodeJSONBody(w, r, &req, false); err != nil {
		writeDomainError(w, r, err)
		return
	}
	resp, err := svc.UpdateWorkflow(ctx, req)
	if err != nil {
		writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *workflowHandler) handleResetWorkflow(w http.ResponseWriter, r *http.Request) {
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

func (h *workflowHandler) handleApplyPreset(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := withRequestTimeout(r)
	defer cancel()

	svc := h.resolveService(ctx, w, r)
	if svc == nil {
		return
	}
	var req schema.ApplyWorkflowPresetRequest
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

func (h *workflowHandler) handleImportYAML(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := withRequestTimeout(r)
	defer cancel()

	svc := h.resolveService(ctx, w, r)
	if svc == nil {
		return
	}
	var req schema.ImportWorkflowYAMLRequest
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

func (h *workflowHandler) handleExportYAML(w http.ResponseWriter, r *http.Request) {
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

func (h *workflowHandler) handleSimulate(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := withRequestTimeout(r)
	defer cancel()

	svc := h.resolveService(ctx, w, r)
	if svc == nil {
		return
	}
	var req schema.WorkflowSimulateRequest
	if err := decodeJSONBody(w, r, &req, false); err != nil {
		writeDomainError(w, r, err)
		return
	}
	resp, err := svc.Simulate(ctx, req)
	if err != nil {
		writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *workflowHandler) handleListRevisions(w http.ResponseWriter, r *http.Request) {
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

func (h *workflowHandler) handleRollback(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := withRequestTimeout(r)
	defer cancel()

	svc := h.resolveService(ctx, w, r)
	if svc == nil {
		return
	}
	var req schema.RollbackWorkflowRequest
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

func (h *workflowHandler) handleListAudits(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := withRequestTimeout(r)
	defer cancel()

	svc := h.resolveService(ctx, w, r)
	if svc == nil {
		return
	}
	decision := strings.TrimSpace(r.URL.Query().Get("decision"))
	limit := parsePositiveLimit(r.URL.Query().Get("limit"), 50)
	resp, err := svc.ListAudits(ctx, decision, limit)
	if err != nil {
		writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func parsePositiveLimit(raw string, fallback int) int {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return fallback
	}
	n, err := strconv.Atoi(trimmed)
	if err != nil || n <= 0 {
		return fallback
	}
	if n > 200 {
		return 200
	}
	return n
}
