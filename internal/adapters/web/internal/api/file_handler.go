package api

import (
	"net/http"

	"guard/internal/adapters/web/contract"
	"guard/internal/adapters/web/contract/schema"
)

type fileHandler struct {
	svc contract.FileService
}

func (h *fileHandler) register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/files", h.handleReadFile)
}

func (h *fileHandler) handleReadFile(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeError(w, r, http.StatusInternalServerError, schema.ErrCodeInternal, "file service unavailable")
		return
	}
	ctx, cancel := withRequestTimeout(r)
	defer cancel()

	resp, err := h.svc.ReadFile(ctx, r.URL.Query().Get("path"))
	if err != nil {
		writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}
