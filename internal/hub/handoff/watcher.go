package handoff

import (
	"context"
	"fmt"
	"strings"
	"time"
)

const defaultWatchPollInterval = 300 * time.Millisecond

type watcher struct {
	coord  Coordinator
	dbPath string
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
	}, nil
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

	filter := ListFilter{
		Status:      StatusDelivered,
		ToSessionID: strings.TrimSpace(opts.SessionID),
		ToMode:      strings.TrimSpace(opts.Mode),
	}

	check := func() (HandoffItem, string, bool, error) {
		items, err := w.coord.List(watchCtx, filter)
		if err != nil {
			return HandoffItem{}, "", false, err
		}
		for _, it := range items {
			// Strictly ignore non-delivered tickets (e.g. pending_approval).
			if it.Status != StatusDelivered {
				continue
			}
			sid := strings.TrimSpace(opts.SessionID)
			if sid == "" {
				sid = it.To.SessionID
			}
			started, err := w.coord.Start(watchCtx, it.ID, sid, "watch")
			if err != nil {
				return HandoffItem{}, "", false, err
			}
			scopeLocked := ShouldApplyScopeLock(started, started.To.Mode, nil)
			env, err := FormatEnvelope(started, scopeLocked)
			if err != nil {
				return HandoffItem{}, "", false, err
			}
			return started, env, true, nil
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
