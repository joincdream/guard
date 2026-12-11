package api

import (
	"net/http"

	"guard/internal/adapters/web/contract"
	"guard/internal/adapters/web/contract/schema"
)

type threadHandler struct {
	svc contract.ThreadService
}

func (h *threadHandler) register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/overview", h.handleOverview)
	mux.HandleFunc("GET /api/threads", h.handleListThreads)
	mux.HandleFunc("GET /api/threads/{root_id}", h.handleGetThread)
	mux.HandleFunc("POST /api/threads/{root_id}/close", h.handleCloseThread)
	mux.HandleFunc("POST /api/threads/{root_id}/reopen", h.handleReopenThread)
	mux.HandleFunc("DELETE /api/threads/{root_id}", h.handleDeleteThread)
	mux.HandleFunc("POST /api/messages", h.handleSendMessage)
	mux.HandleFunc("POST /api/messages/{id}/approve", h.handleApproveMessage)
	mux.HandleFunc("POST /api/messages/{id}/reject", h.handleRejectMessage)
	mux.HandleFunc("DELETE /api/messages/{id}", h.handleDeleteMessage)
}

func (h *threadHandler) handleOverview(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeError(w, r, http.StatusInternalServerError, schema.ErrCodeInternal, "thread service unavailable")
		return
	}
	ctx, cancel := withRequestTimeout(r)
	defer cancel()

	resp, err := h.svc.Overview(ctx)
	if err != nil {
		writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *threadHandler) handleListThreads(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeError(w, r, http.StatusInternalServerError, schema.ErrCodeInternal, "thread service unavailable")
		return
	}
	ctx, cancel := withRequestTimeout(r)
	defer cancel()

	q := r.URL.Query()
	filter := schema.ThreadFilter{
		Box:       q.Get("box"),
		Mode:      q.Get("mode"),
		ToMode:    q.Get("to_mode"),
		SessionID: q.Get("session_id"),
	}
	resp, err := h.svc.ListThreads(ctx, filter)
	if err != nil {
		writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *threadHandler) handleGetThread(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeError(w, r, http.StatusInternalServerError, schema.ErrCodeInternal, "thread service unavailable")
		return
	}
	ctx, cancel := withRequestTimeout(r)
	defer cancel()

	resp, err := h.svc.GetThread(ctx, r.PathValue("root_id"))
	if err != nil {
		writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *threadHandler) handleSendMessage(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeError(w, r, http.StatusInternalServerError, schema.ErrCodeInternal, "thread service unavailable")
		return
	}
	var req schema.SendMessageRequest
	if err := decodeJSONBody(w, r, &req, false); err != nil {
		writeDomainError(w, r, err)
		return
	}
	ctx, cancel := withRequestTimeout(r)
	defer cancel()

	resp, err := h.svc.SendMessage(ctx, req)
	if err != nil {
		writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, resp)
}

func (h *threadHandler) handleApproveMessage(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeError(w, r, http.StatusInternalServerError, schema.ErrCodeInternal, "thread service unavailable")
		return
	}
	var req schema.ApproveMessageRequest
	if err := decodeJSONBody(w, r, &req, true); err != nil {
		writeDomainError(w, r, err)
		return
	}
	ctx, cancel := withRequestTimeout(r)
	defer cancel()

	resp, err := h.svc.ApproveMessage(ctx, r.PathValue("id"), req)
	if err != nil {
		writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *threadHandler) handleRejectMessage(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeError(w, r, http.StatusInternalServerError, schema.ErrCodeInternal, "thread service unavailable")
		return
	}
	var req schema.RejectMessageRequest
	if err := decodeJSONBody(w, r, &req, false); err != nil {
		writeDomainError(w, r, err)
		return
	}
	ctx, cancel := withRequestTimeout(r)
	defer cancel()

	resp, err := h.svc.RejectMessage(ctx, r.PathValue("id"), req)
	if err != nil {
		writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *threadHandler) handleCloseThread(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeError(w, r, http.StatusInternalServerError, schema.ErrCodeInternal, "thread service unavailable")
		return
	}
	ctx, cancel := withRequestTimeout(r)
	defer cancel()

	resp, err := h.svc.CloseThread(ctx, r.PathValue("root_id"))
	if err != nil {
		writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *threadHandler) handleReopenThread(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeError(w, r, http.StatusInternalServerError, schema.ErrCodeInternal, "thread service unavailable")
		return
	}
	ctx, cancel := withRequestTimeout(r)
	defer cancel()

	resp, err := h.svc.ReopenThread(ctx, r.PathValue("root_id"))
	if err != nil {
		writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *threadHandler) handleDeleteThread(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeError(w, r, http.StatusInternalServerError, schema.ErrCodeInternal, "thread service unavailable")
		return
	}
	ctx, cancel := withRequestTimeout(r)
	defer cancel()

	resp, err := h.svc.DeleteThread(ctx, r.PathValue("root_id"))
	if err != nil {
		writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *threadHandler) handleDeleteMessage(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeError(w, r, http.StatusInternalServerError, schema.ErrCodeInternal, "thread service unavailable")
		return
	}
	ctx, cancel := withRequestTimeout(r)
	defer cancel()

	resp, err := h.svc.DeleteMessage(ctx, r.PathValue("id"))
	if err != nil {
		writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}
