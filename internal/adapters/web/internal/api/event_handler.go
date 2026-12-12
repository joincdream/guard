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
	vaults contract.VaultManager
}

func (h *eventHandler) register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/events", h.handleEvents)
}

func (h *eventHandler) resolveBroker(w http.ResponseWriter, r *http.Request) contract.EventBroker {
	broker := h.broker
	if h.vaults != nil {
		rt, err := h.vaults.Resolve(r.Context(), extractVaultID(r))
		if err != nil {
			writeDomainError(w, r, err)
			return nil
		}
		if rt != nil && rt.Events() != nil {
			broker = rt.Events()
		}
	}
	if broker == nil {
		writeError(w, r, http.StatusInternalServerError, schema.ErrCodeInternal, "event broker unavailable")
		return nil
	}
	return broker
}

func (h *eventHandler) handleEvents(w http.ResponseWriter, r *http.Request) {
	broker := h.resolveBroker(w, r)
	if broker == nil {
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, r, http.StatusInternalServerError, schema.ErrCodeInternal, "streaming unsupported")
		return
	}

	ch, unsubscribe := broker.Subscribe()
	defer unsubscribe()

	var vaultCh <-chan schema.SSEEvent
	if h.vaults != nil {
		vch, unsubVaults := h.vaults.SubscribeVaultUpdates()
		defer unsubVaults()
		vaultCh = vch
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	snapshot := schema.SSEEvent{
		Type: schema.SSEEventSnapshot,
		Data: broker.Snapshot(r.Context()),
	}
	if err := writeSSEEvent(w, flusher, snapshot); err != nil {
		return
	}

	streamSSELoop(w, r, flusher, ch, vaultCh)
}

func streamSSELoop(
	w http.ResponseWriter,
	r *http.Request,
	flusher http.Flusher,
	ch <-chan schema.SSEEvent,
	vaultCh <-chan schema.SSEEvent,
) {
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
		case ev, open := <-vaultCh:
			if !open {
				vaultCh = nil
				continue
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
