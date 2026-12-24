package launcher

import (
	"errors"
	"sync"
)

const (
	ptyReplayBufferSize    = 128 * 1024 // 128 KiB raw replay ring buffer
	ptyMaxSubscribers      = 8
	ptySubscriberQueueCap  = 64
	ptyMaxOutputChunkBytes = 32 * 1024 // 32 KiB per frame
	attachMaxInputBytes    = 16 * 1024 // 16 KiB per input frame

	defaultPTYCols = 80
	defaultPTYRows = 24
	minPTYCols     = 20
	maxPTYCols     = 500
	minPTYRows     = 5
	maxPTYRows     = 200
)

var (
	errTooManyTerminalClients = errors.New("too_many_clients")
	errTerminalHubClosed      = errors.New("session_closed")
)

type ptyHubEventKind uint8

const (
	ptyEventOutput ptyHubEventKind = iota + 1
	ptyEventSize
	ptyEventExit
)

type ptyHubEvent struct {
	kind   ptyHubEventKind
	data   []byte
	cols   int
	rows   int
	reason string
}

// ptyStreamHub fans out raw PTY output and terminal size updates to up to ptyMaxSubscribers
// concurrent web terminal clients without ever blocking the host PTY output stream.
type ptyStreamHub struct {
	mu          sync.Mutex
	ring        []byte
	ringHead    int
	ringLen     int
	cols        int
	rows        int
	nextID      uint64
	subs        map[uint64]chan ptyHubEvent
	closed      bool
	closeReason string
}

func newPTYStreamHub(cols, rows int) *ptyStreamHub {
	if cols <= 0 {
		cols = defaultPTYCols
	}
	if rows <= 0 {
		rows = defaultPTYRows
	}
	return &ptyStreamHub{
		ring: make([]byte, ptyReplayBufferSize),
		cols: cols,
		rows: rows,
		subs: make(map[uint64]chan ptyHubEvent),
	}
}

// Write appends raw PTY bytes to the 128 KiB replay ring buffer and broadcasts chunks
// non-blockingly to all active subscribers. Always returns (len(p), nil) so host stdout
// is never stalled or failed by web subscribers.
func (h *ptyStreamHub) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}

	h.mu.Lock()
	defer h.mu.Unlock()

	h.appendReplayLocked(p)
	if h.closed || len(h.subs) == 0 {
		return len(p), nil
	}

	for offset := 0; offset < len(p); offset += ptyMaxOutputChunkBytes {
		end := offset + ptyMaxOutputChunkBytes
		if end > len(p) {
			end = len(p)
		}
		chunk := make([]byte, end-offset)
		copy(chunk, p[offset:end])
		h.broadcastLocked(ptyHubEvent{
			kind: ptyEventOutput,
			data: chunk,
		})
	}
	return len(p), nil
}

// NotifySize updates the known PTY dimensions and broadcasts a size frame to subscribers.
func (h *ptyStreamHub) NotifySize(cols, rows int) {
	if cols <= 0 || rows <= 0 {
		return
	}

	h.mu.Lock()
	defer h.mu.Unlock()

	h.cols = cols
	h.rows = rows
	if h.closed || len(h.subs) == 0 {
		return
	}
	h.broadcastLocked(ptyHubEvent{
		kind: ptyEventSize,
		cols: cols,
		rows: rows,
	})
}

// Subscribe atomically snapshots the replay buffer and current PTY size, registers a new
// subscriber channel, and returns an idempotent unsubscribe function.
func (h *ptyStreamHub) Subscribe() (replay []byte, cols int, rows int, ch <-chan ptyHubEvent, unsubscribe func(), err error) {
	h.mu.Lock()
	defer h.mu.Unlock()

	if h.closed {
		return nil, 0, 0, nil, nil, errTerminalHubClosed
	}
	if len(h.subs) >= ptyMaxSubscribers {
		return nil, 0, 0, nil, nil, errTooManyTerminalClients
	}

	replay = h.snapshotReplayLocked()
	cols = h.cols
	rows = h.rows

	h.nextID++
	subID := h.nextID
	subCh := make(chan ptyHubEvent, ptySubscriberQueueCap)
	h.subs[subID] = subCh

	var once sync.Once
	unsubscribe = func() {
		once.Do(func() {
			h.mu.Lock()
			if existing, ok := h.subs[subID]; ok {
				delete(h.subs, subID)
				close(existing)
			}
			h.mu.Unlock()
		})
	}

	return replay, cols, rows, subCh, unsubscribe, nil
}

// Close marks the hub closed, notifies active subscribers with an exit event, and closes
// all subscriber channels. Safe to call multiple times.
func (h *ptyStreamHub) Close(reason string) {
	h.mu.Lock()
	defer h.mu.Unlock()

	if h.closed {
		return
	}
	if reason == "" {
		reason = "session_closed"
	}
	h.closed = true
	h.closeReason = reason

	exitEv := ptyHubEvent{
		kind:   ptyEventExit,
		reason: reason,
	}
	for id, subCh := range h.subs {
		select {
		case subCh <- exitEv:
		default:
		}
		delete(h.subs, id)
		close(subCh)
	}
}

func (h *ptyStreamHub) broadcastLocked(ev ptyHubEvent) {
	for id, subCh := range h.subs {
		select {
		case subCh <- ev:
		default:
			// Slow consumer: disconnect only this subscriber so host PTY stdout never blocks.
			delete(h.subs, id)
			close(subCh)
		}
	}
}

func (h *ptyStreamHub) appendReplayLocked(p []byte) {
	capLen := len(h.ring)
	if capLen == 0 {
		return
	}
	if len(p) >= capLen {
		copy(h.ring, p[len(p)-capLen:])
		h.ringHead = 0
		h.ringLen = capLen
		return
	}

	writePos := (h.ringHead + h.ringLen) % capLen
	firstPart := capLen - writePos
	if firstPart >= len(p) {
		copy(h.ring[writePos:], p)
	} else {
		copy(h.ring[writePos:], p[:firstPart])
		copy(h.ring[0:], p[firstPart:])
	}

	if h.ringLen+len(p) <= capLen {
		h.ringLen += len(p)
	} else {
		overflow := (h.ringLen + len(p)) - capLen
		h.ringHead = (h.ringHead + overflow) % capLen
		h.ringLen = capLen
	}
}

func (h *ptyStreamHub) snapshotReplayLocked() []byte {
	if h.ringLen == 0 {
		return nil
	}
	out := make([]byte, h.ringLen)
	capLen := len(h.ring)
	firstPart := capLen - h.ringHead
	if firstPart >= h.ringLen {
		copy(out, h.ring[h.ringHead:h.ringHead+h.ringLen])
	} else {
		copy(out, h.ring[h.ringHead:])
		copy(out[firstPart:], h.ring[:h.ringLen-firstPart])
	}
	return out
}

func clampTerminalSize(cols, rows int) (int, int, bool) {
	if cols <= 0 || rows <= 0 {
		return 0, 0, false
	}
	if cols < minPTYCols {
		cols = minPTYCols
	} else if cols > maxPTYCols {
		cols = maxPTYCols
	}
	if rows < minPTYRows {
		rows = minPTYRows
	} else if rows > maxPTYRows {
		rows = maxPTYRows
	}
	return cols, rows, true
}
