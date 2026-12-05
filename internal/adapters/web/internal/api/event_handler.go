package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"guard/internal/adapters/web/contract"
	"guard/internal/adapters/web/contract/schema"
)

const sseHeartbeatInterval = 15 * time.Second

type eventHandler struct {
	broker contract.EventBroker
}

func (h *eventHandler) register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/events", h.handleEvents)
}

func (h *eventHandler) handleEvents(w http.ResponseWriter, r *http.Request) {
	if h.broker == nil {
		writeError(w, r, http.StatusInternalServerError, schema.ErrCodeInternal, "event broker unavailable")
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, r, http.StatusInternalServerError, schema.ErrCodeInternal, "streaming unsupported")
		return
	}

	ch, unsubscribe := h.broker.Subscribe()
	defer unsubscribe()

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	snapshot := schema.SSEEvent{
		Type: schema.SSEEventSnapshot,
		Data: h.broker.Snapshot(r.Context()),
	}
	if err := writeSSEEvent(w, flusher, snapshot); err != nil {
		return
	}

	ticker := time.NewTicker(sseHeartbeatInterval)
	defer ticker.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case ev, open := <-ch:
			if !open {
				return
			}
			if err := writeSSEEvent(w, flusher, ev); err != nil {
				return
			}
		case <-ticker.C:
			if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

func writeSSEEvent(w http.ResponseWriter, flusher http.Flusher, ev schema.SSEEvent) error {
	payload, err := json.Marshal(ev.Data)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.Type, payload); err != nil {
		return err
	}
	flusher.Flush()
	return nil
}
