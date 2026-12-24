package service

import (
	"context"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"guard/internal/adapters/web/contract"
	"guard/internal/adapters/web/contract/schema"
)

const (
	defaultBrokerPollInterval = 500 * time.Millisecond
	subscriberChannelBuffer   = 16
	pollErrorCooldown         = 30 * time.Second
)

type eventBroker struct {
	handoffs     contract.HandoffRepo
	sessions     contract.SessionRepo
	workflow     contract.WorkflowRepo
	pollInterval time.Duration
	logger       *slog.Logger
	notifyCh     chan struct{}

	mu      sync.RWMutex
	subs    map[chan schema.SSEEvent]struct{}
	closed  bool
	running atomic.Bool

	pollMu       sync.Mutex
	prevMessages map[string]messageFingerprint
	prevThreads  map[string]string
	prevPending  map[string]struct{}
	prevSessions map[string]string
	prevAuditID  int64
	pollErrState map[string]pollErrorRecord
}

type pollErrorRecord struct {
	lastMsg     string
	lastEmitted time.Time
}

type messageFingerprint struct {
	rootID string
	digest string
}

var _ contract.EventBroker = (*eventBroker)(nil)

// NewEventBroker creates a contract.EventBroker with a 500ms diff poller,
// coalesced Notify triggers, non-blocking fan-out, and graceful shutdown.
func NewEventBroker(
	handoffs contract.HandoffRepo,
	sessions contract.SessionRepo,
	pollInterval time.Duration,
	logger *slog.Logger,
) contract.EventBroker {
	return NewEventBrokerWithWorkflow(handoffs, sessions, nil, pollInterval, logger)
}

// NewEventBrokerWithWorkflow creates a contract.EventBroker whose polling digest also tracks
// Workflow Guard audit log changes so CLI denials update connected dashboards within 500ms.
func NewEventBrokerWithWorkflow(
	handoffs contract.HandoffRepo,
	sessions contract.SessionRepo,
	workflow contract.WorkflowRepo,
	pollInterval time.Duration,
	logger *slog.Logger,
) contract.EventBroker {
	if pollInterval <= 0 {
		pollInterval = defaultBrokerPollInterval
	}
	if logger == nil {
		logger = slog.Default()
	}
	b := &eventBroker{
		handoffs:     handoffs,
		sessions:     sessions,
		workflow:     workflow,
		pollInterval: pollInterval,
		logger:       logger,
		notifyCh:     make(chan struct{}, 1),
		subs:         make(map[chan schema.SSEEvent]struct{}),
		prevMessages: make(map[string]messageFingerprint),
		prevThreads:  make(map[string]string),
		prevPending:  make(map[string]struct{}),
		prevSessions: make(map[string]string),
		pollErrState: make(map[string]pollErrorRecord),
	}
	b.seedBaseline(context.Background())
	return b
}

func (b *eventBroker) Start(ctx context.Context) {
	if ctx == nil {
		ctx = context.Background()
	}
	b.running.Store(true)
	defer b.running.Store(false)
	defer b.closeAllSubscribers()

	ticker := time.NewTicker(b.pollInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			b.pollOnce(ctx)
		case <-b.notifyCh:
			b.pollOnce(ctx)
		}
	}
}

func (b *eventBroker) Subscribe() (<-chan schema.SSEEvent, func()) {
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		ch := make(chan schema.SSEEvent)
		close(ch)
		return ch, func() {}
	}
	ch := make(chan schema.SSEEvent, subscriberChannelBuffer)
	b.subs[ch] = struct{}{}
	b.mu.Unlock()

	var once sync.Once
	unsubscribe := func() {
		once.Do(func() {
			b.mu.Lock()
			if _, ok := b.subs[ch]; ok {
				delete(b.subs, ch)
				close(ch)
			}
			b.mu.Unlock()
		})
	}
	return ch, unsubscribe
}

func (b *eventBroker) Snapshot(ctx context.Context) schema.SnapshotEventData {
	if ctx == nil {
		ctx = context.Background()
	}
	pendingCount := 0
	if b.handoffs != nil {
		msgs, err := b.handoffs.List(ctx, "")
		if err != nil {
			b.logger.Warn("event broker snapshot failed to list handoffs", "error", err)
		} else {
			states, stErr := b.handoffs.ListThreadStates(ctx)
			if stErr != nil {
				b.logger.Warn("event broker snapshot failed to list thread states", "error", stErr)
				states = nil
			}
			for _, msg := range filterOpenThreadMessages(msgs, states) {
				if msg.Status == statusPendingApproval {
					pendingCount++
				}
			}
		}
	}

	activeSessions := 0
	if b.sessions != nil {
		list, err := b.sessions.ListActive(ctx)
		if err != nil {
			b.logger.Warn("event broker snapshot failed to list sessions", "error", err)
		} else {
			activeSessions = len(list)
		}
	}

	return schema.SnapshotEventData{
		PendingApprovalCount: pendingCount,
		ActiveSessions:       activeSessions,
		Timestamp:            time.Now(),
	}
}

func (b *eventBroker) Notify() {
	if !b.running.Load() {
		b.pollOnce(context.Background())
		return
	}
	select {
	case b.notifyCh <- struct{}{}:
	default:
	}
}

func (b *eventBroker) PublishSystemLog(data schema.SystemLogEventData) {
	if data.Level == "" {
		data.Level = schema.SystemLogInfo
	}
	if data.Category == "" {
		data.Category = schema.SystemLogCategorySystem
	}
	if data.Timestamp.IsZero() {
		data.Timestamp = time.Now()
	}
	b.broadcast(schema.SSEEvent{
		Type: schema.SSEEventSystemLog,
		Data: data,
	})
}

func (b *eventBroker) broadcast(ev schema.SSEEvent) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	if b.closed {
		return
	}
	for ch := range b.subs {
		select {
		case ch <- ev:
		default:
		}
	}
}

func (b *eventBroker) closeAllSubscribers() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.closed = true
	for ch := range b.subs {
		delete(b.subs, ch)
		close(ch)
	}
}

func (b *eventBroker) seedBaseline(ctx context.Context) {
	b.pollMu.Lock()
	defer b.pollMu.Unlock()

	msgs, msgOK := b.fetchMessages(ctx, false)
	var states map[string]schema.ThreadStateResponse
	if msgOK {
		var statesOK bool
		states, statesOK = b.fetchThreadStates(ctx, false)
		b.prevMessages, b.prevPending = snapshotMessageFingerprints(msgs, states)
		if statesOK {
			b.prevThreads = snapshotThreadFingerprints(states)
		}
	}

	sessions, sessOK := b.fetchSessions(ctx, false)
	if sessOK && msgOK {
		b.prevSessions = snapshotSessionFingerprints(sessions, filterOpenThreadMessages(msgs, states), time.Now())
	}
	if b.workflow != nil {
		if latestID, err := b.workflow.LatestAuditID(ctx); err == nil {
			b.prevAuditID = latestID
		}
	}
}

func (b *eventBroker) pollOnce(ctx context.Context) {
	if ctx.Err() != nil {
		return
	}
	b.pollMu.Lock()
	defer b.pollMu.Unlock()

	now := time.Now()
	msgs, msgOK := b.fetchMessages(ctx, true)
	var states map[string]schema.ThreadStateResponse
	if msgOK {
		var statesOK bool
		states, statesOK = b.fetchThreadStates(ctx, true)
		b.diffAndBroadcastHandoffs(msgs, states, statesOK, now)
	}

	sessions, sessOK := b.fetchSessions(ctx, true)
	if sessOK && msgOK {
		b.diffAndBroadcastSessions(sessions, filterOpenThreadMessages(msgs, states), now)
	}

	b.diffAndBroadcastWorkflowAudit(ctx, now)
}

func (b *eventBroker) diffAndBroadcastWorkflowAudit(ctx context.Context, now time.Time) {
	if b.workflow == nil {
		return
	}
	latestID, err := b.workflow.LatestAuditID(ctx)
	if err != nil {
		b.logger.Warn("event broker failed to query latest workflow audit id", "error", err)
		b.emitPollError("workflow_audit", err)
		return
	}
	delete(b.pollErrState, "workflow_audit")
	if latestID == b.prevAuditID {
		return
	}
	b.prevAuditID = latestID
	b.broadcast(schema.SSEEvent{
		Type: schema.SSEEventHandoffsUpdated,
		Data: schema.HandoffsUpdatedEventData{
			PendingApprovalCount: len(b.prevPending),
			UpdatedRootIDs:       []string{},
			Timestamp:            now,
		},
	})
}

func (b *eventBroker) fetchMessages(ctx context.Context, emitLog bool) ([]schema.Message, bool) {
	if b.handoffs == nil {
		return nil, true
	}
	msgs, err := b.handoffs.List(ctx, "")
	if err != nil {
		b.logger.Warn("event broker failed to list handoffs", "error", err)
		if emitLog {
			b.emitPollError("handoffs", err)
		}
		return nil, false
	}
	if emitLog {
		delete(b.pollErrState, "handoffs")
	}
	return msgs, true
}

func (b *eventBroker) fetchSessions(ctx context.Context, emitLog bool) ([]schema.SessionView, bool) {
	if b.sessions == nil {
		return nil, true
	}
	list, err := b.sessions.ListActive(ctx)
	if err != nil {
		b.logger.Warn("event broker failed to list sessions", "error", err)
		if emitLog {
			b.emitPollError("sessions", err)
		}
		return nil, false
	}
	if emitLog {
		delete(b.pollErrState, "sessions")
	}
	return list, true
}

func (b *eventBroker) fetchThreadStates(ctx context.Context, emitLog bool) (map[string]schema.ThreadStateResponse, bool) {
	if b.handoffs == nil {
		return nil, true
	}
	states, err := b.handoffs.ListThreadStates(ctx)
	if err != nil {
		b.logger.Warn("event broker failed to list thread states", "error", err)
		if emitLog {
			b.emitPollError("thread_states", err)
		}
		return nil, false
	}
	if emitLog {
		delete(b.pollErrState, "thread_states")
	}
	return states, true
}

func (b *eventBroker) emitPollError(source string, err error) {
	msg := err.Error()
	now := time.Now()
	rec, exists := b.pollErrState[source]
	if exists && rec.lastMsg == msg && now.Sub(rec.lastEmitted) < pollErrorCooldown {
		return
	}
	b.pollErrState[source] = pollErrorRecord{
		lastMsg:     msg,
		lastEmitted: now,
	}
	b.PublishSystemLog(schema.SystemLogEventData{
		Level:     schema.SystemLogWarning,
		Category:  schema.SystemLogCategorySSE,
		Code:      schema.ErrCodeInternal,
		Title:     "실시간 상태 폴링 오류",
		Detail:    fmt.Sprintf("%s 폴링 중 오류가 발생했습니다: %s", source, msg),
		Meta:      map[string]any{"source": source},
		Timestamp: now,
	})
}

func (b *eventBroker) diffAndBroadcastHandoffs(msgs []schema.Message, states map[string]schema.ThreadStateResponse, statesOK bool, now time.Time) {
	nextFP, nextPending := snapshotMessageFingerprints(msgs, states)
	updatedRoots := diffUpdatedRootIDs(b.prevMessages, nextFP)
	if statesOK {
		nextThreads := snapshotThreadFingerprints(states)
		threadRoots := diffUpdatedThreadRoots(b.prevThreads, nextThreads)
		updatedRoots = mergeSortedStrings(updatedRoots, threadRoots)
		b.prevThreads = nextThreads
	}

	for _, msg := range msgs {
		if msg.Status != statusPendingApproval {
			continue
		}
		if isThreadClosed(effectiveRootID(msg), states) {
			continue
		}
		if _, existed := b.prevPending[msg.ID]; !existed {
			b.broadcast(schema.SSEEvent{
				Type: schema.SSEEventApprovalRequired,
				Data: schema.ApprovalRequiredEventData{
					MessageID: msg.ID,
					RootID:    effectiveRootID(msg),
					From:      formatNodeLabel(msg.From),
					To:        formatNodeLabel(msg.To),
					Type:      msg.Type,
					Summary:   msg.Summary,
					Timestamp: now,
				},
			})
		}
	}

	if len(updatedRoots) > 0 {
		b.broadcast(schema.SSEEvent{
			Type: schema.SSEEventHandoffsUpdated,
			Data: schema.HandoffsUpdatedEventData{
				PendingApprovalCount: len(nextPending),
				UpdatedRootIDs:       updatedRoots,
				Timestamp:            now,
			},
		})
	}

	b.prevMessages = nextFP
	b.prevPending = nextPending
}

func (b *eventBroker) diffAndBroadcastSessions(sessions []schema.SessionView, msgs []schema.Message, now time.Time) {
	nextFP := snapshotSessionFingerprints(sessions, msgs, now)
	if sessionMapsEqual(b.prevSessions, nextFP) {
		return
	}

	blockedIDs := make([]string, 0)
	workingIDs := make([]string, 0)
	for _, sess := range sessions {
		if deriveSessionState(sess, msgs, now) == schema.SessionStateBlocked {
			blockedIDs = append(blockedIDs, sess.ID)
		}
		if eff, _ := effectiveActivity(sess, now); eff == schema.ActivityStateWorking {
			workingIDs = append(workingIDs, sess.ID)
		}
	}
	sort.Strings(blockedIDs)
	sort.Strings(workingIDs)

	b.broadcast(schema.SSEEvent{
		Type: schema.SSEEventSessionsUpdated,
		Data: schema.SessionsUpdatedEventData{
			ActiveSessions:    len(sessions),
			BlockedSessionIDs: blockedIDs,
			WorkingSessionIDs: workingIDs,
			Timestamp:         now,
		},
	})
	b.prevSessions = nextFP
}

func snapshotMessageFingerprints(msgs []schema.Message, states map[string]schema.ThreadStateResponse) (map[string]messageFingerprint, map[string]struct{}) {
	fps := make(map[string]messageFingerprint, len(msgs))
	pending := make(map[string]struct{})
	for _, msg := range msgs {
		rid := effectiveRootID(msg)
		fps[msg.ID] = messageFingerprint{
			rootID: rid,
			digest: fmt.Sprintf("%s|%s|%d|%d", msg.Status, msg.WaitingForID, msg.UpdatedAt.UnixNano(), len(msg.History)),
		}
		if msg.Status == statusPendingApproval && !isThreadClosed(rid, states) {
			pending[msg.ID] = struct{}{}
		}
	}
	return fps, pending
}

func diffUpdatedRootIDs(prev, next map[string]messageFingerprint) []string {
	roots := make(map[string]struct{})
	for id, cur := range next {
		if old, ok := prev[id]; !ok || old.digest != cur.digest {
			roots[cur.rootID] = struct{}{}
		}
	}
	for id, old := range prev {
		if _, ok := next[id]; !ok {
			roots[old.rootID] = struct{}{}
		}
	}
	if len(roots) == 0 {
		return nil
	}
	out := make([]string, 0, len(roots))
	for rid := range roots {
		out = append(out, rid)
	}
	sort.Strings(out)
	return out
}

func snapshotThreadFingerprints(states map[string]schema.ThreadStateResponse) map[string]string {
	fps := make(map[string]string, len(states))
	for rootID, st := range states {
		fps[rootID] = fmt.Sprintf("%s|%d", st.Status, st.UpdatedAt.UnixNano())
	}
	return fps
}

func diffUpdatedThreadRoots(prev, next map[string]string) []string {
	roots := make(map[string]struct{})
	for id, cur := range next {
		if old, ok := prev[id]; !ok || old != cur {
			roots[id] = struct{}{}
		}
	}
	for id := range prev {
		if _, ok := next[id]; !ok {
			roots[id] = struct{}{}
		}
	}
	if len(roots) == 0 {
		return nil
	}
	out := make([]string, 0, len(roots))
	for rid := range roots {
		out = append(out, rid)
	}
	sort.Strings(out)
	return out
}

func mergeSortedStrings(a, b []string) []string {
	if len(b) == 0 {
		return a
	}
	if len(a) == 0 {
		return b
	}
	seen := make(map[string]struct{}, len(a)+len(b))
	out := make([]string, 0, len(a)+len(b))
	for _, s := range a {
		if _, ok := seen[s]; !ok {
			seen[s] = struct{}{}
			out = append(out, s)
		}
	}
	for _, s := range b {
		if _, ok := seen[s]; !ok {
			seen[s] = struct{}{}
			out = append(out, s)
		}
	}
	sort.Strings(out)
	return out
}

func snapshotSessionFingerprints(sessions []schema.SessionView, msgs []schema.Message, now time.Time) map[string]string {
	fps := make(map[string]string, len(sessions))
	for _, sess := range sessions {
		state := deriveSessionState(sess, msgs, now)
		eff, effTool := effectiveActivity(sess, now)
		var lastActNano int64
		if sess.LastActivityAt != nil {
			lastActNano = sess.LastActivityAt.UnixNano()
		}
		fps[sess.ID] = fmt.Sprintf(
			"%s|%s|%s|%s|%d|%s|%t|%t|%s|%d|%d|%d",
			sess.Mode,
			state,
			eff,
			effTool,
			lastActNano,
			sess.ActiveHandoffID,
			sess.Paused,
			sess.ManualScopeLock,
			strings.Join(sess.AllowedWritePaths, ","),
			sess.ViolationCount,
			len(sess.Events),
			sess.UpdatedAt.UnixNano(),
		)
	}
	return fps
}

func sessionMapsEqual(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if bv, ok := b[k]; !ok || bv != v {
			return false
		}
	}
	return true
}

func formatNodeLabel(n schema.NodeRef) string {
	if mode := strings.TrimSpace(n.Mode); mode != "" {
		return mode
	}
	return strings.TrimSpace(n.SessionID)
}
