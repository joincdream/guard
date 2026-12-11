package api

import (
	"net/http"

	"guard/internal/adapters/web/contract"
	"guard/internal/adapters/web/contract/schema"
)

type presetHandler struct {
	svc contract.PresetService
}

func (h *presetHandler) register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/approve-presets", h.handleListPresets)
	mux.HandleFunc("POST /api/approve-presets", h.handleSavePreset)
	mux.HandleFunc("DELETE /api/approve-presets/{id}", h.handleDeletePreset)
}

func (h *presetHandler) handleListPresets(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeError(w, r, http.StatusInternalServerError, schema.ErrCodeInternal, "preset service unavailable")
		return
	}
	ctx, cancel := withRequestTimeout(r)
	defer cancel()

	resp, err := h.svc.ListPresets(ctx)
	if err != nil {
		writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *presetHandler) handleSavePreset(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeError(w, r, http.StatusInternalServerError, schema.ErrCodeInternal, "preset service unavailable")
		return
	}
	var req schema.SaveApprovePresetRequest
	if err := decodeJSONBody(w, r, &req, false); err != nil {
		writeDomainError(w, r, err)
		return
	}
	ctx, cancel := withRequestTimeout(r)
	defer cancel()

	resp, err := h.svc.SavePreset(ctx, req)
	if err != nil {
		writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *presetHandler) handleDeletePreset(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeError(w, r, http.StatusInternalServerError, schema.ErrCodeInternal, "preset service unavailable")
		return
	}
	ctx, cancel := withRequestTimeout(r)
	defer cancel()

	resp, err := h.svc.DeletePreset(ctx, r.PathValue("id"))
	if err != nil {
		writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}
