package handoff

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"
)

const defaultWatchPollInterval = 300 * time.Millisecond

type watcher struct {
	coord  Coordinator
	dbPath string
	mu     sync.Mutex
	seen   map[string]bool
}

var _ Watcher = (*watcher)(nil)

// NewWatcher creates a Reactive Wakeup Watcher backed by coord and dbPath.
func NewWatcher(coord Coordinator, dbPath string) (Watcher, error) {
	if coord == nil {
		return nil, fmt.Errorf("%w: coordinator is required", ErrInvalidItem)
	}
	return &watcher{
		coord:  coord,
		dbPath: strings.TrimSpace(dbPath),
		seen:   make(map[string]bool),
	}, nil
}

func (w *watcher) isSeen(id string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.seen[id]
}

func (w *watcher) markSeen(id string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.seen == nil {
		w.seen = make(map[string]bool)
	}
	w.seen[id] = true
}

func (w *watcher) Watch(ctx context.Context, opts WatchOptions) (HandoffItem, string, error) {
	pollInterval := opts.PollInterval
	if pollInterval <= 0 {
		pollInterval = defaultWatchPollInterval
	}

	watchCtx := ctx
	var cancel context.CancelFunc
	if opts.Timeout > 0 {
		watchCtx, cancel = context.WithTimeout(ctx, opts.Timeout)
		defer cancel()
	}

	mode := strings.TrimSpace(opts.Mode)
	sessionID := strings.TrimSpace(opts.SessionID)

	check := func() (HandoffItem, string, bool, error) {
		items, err := w.coord.Inbox(watchCtx, mode, sessionID)
		if err != nil {
			return HandoffItem{}, "", false, err
		}
		for _, it := range items {
			if NormalizeLegacyStatus(it.Status, false) != StatusSent {
				continue
			}
			if w.isSeen(it.ID) {
				continue
			}
			scopeLocked := ShouldApplyScopeLock(it, it.To.Mode, nil)
			env, err := FormatEnvelope(it, scopeLocked)
			if err != nil {
				return HandoffItem{}, "", false, err
			}
			w.markSeen(it.ID)
			return it, env, true, nil
		}
		return HandoffItem{}, "", false, nil
	}

	if item, env, found, err := check(); err != nil {
		return HandoffItem{}, "", err
	} else if found {
		return item, env, nil
	}

	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()

	for {
		select {
		case <-watchCtx.Done():
			if opts.Timeout > 0 && ctx.Err() == nil {
				return HandoffItem{}, "", ErrWatchTimeout
			}
			return HandoffItem{}, "", watchCtx.Err()
		case <-ticker.C:
			item, env, found, err := check()
			if err != nil {
				return HandoffItem{}, "", err
			}
			if found {
				return item, env, nil
			}
		}
	}
}
