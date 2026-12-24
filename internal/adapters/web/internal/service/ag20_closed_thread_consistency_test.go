package service_test

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"guard/internal/adapters/web/contract"
	"guard/internal/adapters/web/contract/schema"
	"guard/internal/adapters/web/internal/service"
)

func assertAG20ClosedDetailHasPending(t *testing.T, svc contract.ThreadService, rootID, wantMsgID string) {
	t.Helper()
	detail, err := svc.GetThread(context.Background(), rootID)
	if err != nil {
		t.Fatalf("GetThread(%s): %v", rootID, err)
	}
	if detail.ThreadStatus != "closed" || len(detail.Messages) != 2 {
		t.Errorf("unexpected closed thread detail: status=%q len=%d", detail.ThreadStatus, len(detail.Messages))
	}
	for _, m := range detail.Messages {
		if m.ID == wantMsgID && m.Status == "pending_approval" {
			return
		}
	}
	t.Errorf("GetThread(%s) should preserve pending_approval message %q for UI banner", rootID, wantMsgID)
}

func assertAG20ClosedListNoPendingFlag(t *testing.T, svc contract.ThreadService, wantCount int) {
	t.Helper()
	closedList, err := svc.ListThreads(context.Background(), schema.ThreadFilter{Box: "closed"})
	if err != nil {
		t.Fatalf("ListThreads(closed): %v", err)
	}
	if len(closedList.Threads) != wantCount {
		t.Fatalf("box=closed want %d threads, got %d (%+v)", wantCount, len(closedList.Threads), closedList.Threads)
	}
	for _, th := range closedList.Threads {
		if th.HasPendingApproval {
			t.Errorf("closed thread %q MUST have HasPendingApproval=false, got true", th.RootID)
		}
	}
}

// TestAG20_ThreadService_ExcludesClosedPendingAcrossOverviewListAndReopen verifies Invariant 1:
//   - Closed threads with legacy/untouched pending_approval messages are excluded from:
//     Overview.PendingApprovalCount, ListThreads(box=pending_approval), and ThreadSummary.HasPendingApproval.
//   - GetThread(closedRootID) still returns raw messages so UI can render the closed-pending banner.
//   - Reopening the closed thread immediately restores PendingApprovalCount, box=pending_approval, and HasPendingApproval.
func TestAG20_ThreadService_ExcludesClosedPendingAcrossOverviewListAndReopen(t *testing.T) {
	now := time.Now().UTC()
	closedAt := now.Add(-10 * time.Minute)

	hRepo := &mockHandoffRepo{
		messages: []schema.Message{
			{
				ID: "open-1", RootID: "open-1", Type: "task", Status: "pending_approval",
				From: schema.NodeRef{Mode: "plan", SessionID: "sess-plan"}, To: schema.NodeRef{Mode: "dev"},
				Summary: "Open pending", CreatedAt: now.Add(-5 * time.Minute), UpdatedAt: now.Add(-5 * time.Minute),
			},
			{
				ID: "closed-agent-root", RootID: "closed-agent-root", Type: "task", Status: "sent",
				From: schema.NodeRef{Mode: "plan"}, To: schema.NodeRef{Mode: "dev"},
				Summary: "Closed agent thread", CreatedAt: now.Add(-30 * time.Minute), UpdatedAt: now.Add(-20 * time.Minute),
			},
			{
				ID: "closed-agent-pend", RootID: "closed-agent-root", ParentID: "closed-agent-root", Type: "verify", Status: "pending_approval",
				From: schema.NodeRef{Mode: "dev", SessionID: "sess-dev-closed"}, To: schema.NodeRef{Mode: "test"},
				Summary: "Agent pending on closed thread", CreatedAt: now.Add(-15 * time.Minute), UpdatedAt: now.Add(-15 * time.Minute),
			},
			// Legacy closed thread with HUMAN pending_approval still in DB AND empty RootID fallback.
			{
				ID: "closed-legacy-human", RootID: "", Type: "review", Status: "pending_approval",
				From: schema.NodeRef{Mode: "plan", SessionID: "sess-legacy"}, To: schema.NodeRef{Mode: "human"},
				Summary: "Legacy closed human pending", CreatedAt: now.Add(-25 * time.Minute), UpdatedAt: now.Add(-25 * time.Minute),
			},
		},
		threadStates: map[string]schema.ThreadStateResponse{
			"open-1":              {RootID: "open-1", Status: "open", UpdatedAt: now.Add(-5 * time.Minute)},
			"closed-agent-root":   {RootID: "closed-agent-root", Status: "closed", ClosedBy: "human", ClosedAt: &closedAt, UpdatedAt: closedAt},
			"closed-legacy-human": {RootID: "closed-legacy-human", Status: "closed", ClosedBy: "human", ClosedAt: &closedAt, UpdatedAt: closedAt},
		},
	}
	sRepo := &mockSessionRepo{
		sessions: []schema.SessionView{
			{ID: "sess-plan", Mode: "PLAN", ActivityState: schema.ActivityStateIdle, UpdatedAt: now},
			{ID: "sess-dev-closed", Mode: "DEV", ActivityState: schema.ActivityStateWorking, LastActivityAt: &now, UpdatedAt: now},
			{ID: "sess-legacy", Mode: "PLAN", ActivityState: schema.ActivityStateIdle, UpdatedAt: now},
		},
	}

	svc := service.NewThreadService("/ws", hRepo, sRepo, &mockFileReader{}, &mockGitInspector{}, &spyEventBroker{})
	ctx := context.Background()

	ov, err := svc.Overview(ctx)
	if err != nil {
		t.Fatalf("Overview failed: %v", err)
	}
	if ov.PendingApprovalCount != 1 || ov.ActiveThreadsCount != 1 || ov.ClosedThreadsCount != 2 {
		t.Errorf("unexpected overview counts: pending=%d active=%d closed=%d, want 1/1/2",
			ov.PendingApprovalCount, ov.ActiveThreadsCount, ov.ClosedThreadsCount)
	}

	assertThreadCount(t, svc, "box=pending_approval", schema.ThreadFilter{Box: "pending_approval"}, 1, "open-1")
	assertAG20ClosedListNoPendingFlag(t, svc, 2)
	assertAG20ClosedDetailHasPending(t, svc, "closed-agent-root", "closed-agent-pend")

	// Reopen closed-agent-root -> immediately returns to PendingApprovalCount=2 & box=pending_approval.
	hRepo.setThreadState("closed-agent-root", schema.ThreadStateResponse{
		RootID: "closed-agent-root", Status: "open", UpdatedAt: now,
	})
	ov2, err := svc.Overview(ctx)
	if err != nil || ov2.PendingApprovalCount != 2 {
		t.Errorf("after reopen Overview.PendingApprovalCount = %d (err=%v), want 2", ov2.PendingApprovalCount, err)
	}
	assertThreadCount(t, svc, "after reopen box=pending_approval", schema.ThreadFilter{Box: "pending_approval"}, 2, "")
}

// TestAG20_SessionService_ClosedThreadPendingDoesNotStickSessionInWait verifies both
// ListSessions and single-session enrichment (UpdateScope) exclude closed-thread pending_approval.
func TestAG20_SessionService_ClosedThreadPendingDoesNotStickSessionInWait(t *testing.T) {
	now := time.Now().UTC()
	closedAt := now.Add(-5 * time.Minute)

	hRepo := &mockHandoffRepo{
		messages: []schema.Message{
			{
				ID: "m-closed-wait", RootID: "r-closed", Type: "verify", Status: "pending_approval",
				From: schema.NodeRef{Mode: "dev", SessionID: "s-dev-1"}, To: schema.NodeRef{Mode: "test"},
				Summary: "pending in closed thread", CreatedAt: now.Add(-10 * time.Minute), UpdatedAt: now.Add(-10 * time.Minute),
			},
			{
				ID: "m-open-wait", RootID: "r-open", Type: "task", Status: "pending_approval",
				From: schema.NodeRef{Mode: "plan", SessionID: "s-plan-1"}, To: schema.NodeRef{Mode: "dev"},
				Summary: "pending in open thread", CreatedAt: now.Add(-2 * time.Minute), UpdatedAt: now.Add(-2 * time.Minute),
			},
		},
		threadStates: map[string]schema.ThreadStateResponse{
			"r-closed": {RootID: "r-closed", Status: "closed", ClosedBy: "human", ClosedAt: &closedAt, UpdatedAt: closedAt},
			"r-open":   {RootID: "r-open", Status: "open", UpdatedAt: now},
		},
	}
	sRepo := &mockSessionRepo{
		sessions: []schema.SessionView{
			{
				ID: "s-dev-1", Mode: "DEV", ActivityState: schema.ActivityStateWorking,
				CurrentTool: "edit_file", LastActivityAt: &now, UpdatedAt: now,
			},
			{
				ID: "s-plan-1", Mode: "PLAN", ActivityState: schema.ActivityStateWorking,
				CurrentTool: "read_file", LastActivityAt: &now, UpdatedAt: now,
			},
		},
	}
	svc := service.NewSessionService("/ws", sRepo, hRepo, &mockPolicyRepo{}, &spyEventBroker{})
	ctx := context.Background()

	list, err := svc.ListSessions(ctx)
	if err != nil {
		t.Fatalf("ListSessions: %v", err)
	}
	byID := map[string]schema.SessionView{}
	for _, s := range list.Sessions {
		byID[s.ID] = s
	}
	if byID["s-dev-1"].State != schema.SessionStateActive {
		t.Errorf("s-dev-1 with only closed-thread pending MUST be ACTIVE (not WAIT), got %q", byID["s-dev-1"].State)
	}
	if byID["s-plan-1"].State != schema.SessionStateWait {
		t.Errorf("s-plan-1 with open-thread pending MUST be WAIT, got %q", byID["s-plan-1"].State)
	}

	updated, err := svc.UpdateScope(ctx, "s-dev-1", schema.UpdateSessionScopeRequest{AllowedWritePaths: []string{"a.go"}})
	if err != nil || updated.State != schema.SessionStateActive {
		t.Errorf("enrichSessionView(s-dev-1) MUST be ACTIVE (not WAIT), got %q (err=%v)", updated.State, err)
	}

	hRepo.setThreadState("r-closed", schema.ThreadStateResponse{RootID: "r-closed", Status: "open", UpdatedAt: now})
	list2, err := svc.ListSessions(ctx)
	if err != nil {
		t.Fatalf("ListSessions after reopen: %v", err)
	}
	for _, s := range list2.Sessions {
		if s.ID == "s-dev-1" && s.State != schema.SessionStateWait {
			t.Errorf("after reopen s-dev-1 MUST return to WAIT, got %q", s.State)
		}
	}
}

func assertNoApprovalRequiredEvent(t *testing.T, ch <-chan schema.SSEEvent, wait time.Duration) {
	t.Helper()
	deadline := time.After(wait)
	for {
		select {
		case ev := <-ch:
			if ev.Type == schema.SSEEventApprovalRequired {
				t.Fatalf("CRITICAL: EventBroker emitted approval_required for closed-thread message: %+v", ev.Data)
			}
		case <-deadline:
			return
		}
	}
}

func waitForAG20HandoffsCount(t *testing.T, ch <-chan schema.SSEEvent, broker contract.EventBroker, want int, label string) {
	t.Helper()
	dl := time.After(2 * time.Second)
	for {
		select {
		case ev := <-ch:
			if ev.Type != schema.SSEEventHandoffsUpdated {
				continue
			}
			if data, ok := ev.Data.(schema.HandoffsUpdatedEventData); ok && data.PendingApprovalCount == want {
				return
			}
		case <-dl:
			t.Fatalf("%s: timed out waiting for handoffs_updated with PendingApprovalCount=%d (snapshot=%d)",
				label, want, broker.Snapshot(context.Background()).PendingApprovalCount)
		}
	}
}

// TestAG20_EventBroker_ClosedThreadPendingExcludedAndOpenCloseReopenBroadcasts verifies:
// 1. Snapshot excludes closed-thread pending_approval messages.
// 2. Adding a pending_approval message in a closed thread does NOT broadcast approval_required.
// 3. Closing an open thread with an untouched agent pending_approval broadcasts handoffs_updated with count=0.
// 4. Reopening that closed thread broadcasts handoffs_updated with count=1.
func TestAG20_EventBroker_ClosedThreadPendingExcludedAndOpenCloseReopenBroadcasts(t *testing.T) {
	now := time.Now().UTC()
	closedAt := now.Add(-1 * time.Minute)

	hRepo := &mockHandoffRepo{
		threadStates: map[string]schema.ThreadStateResponse{
			"r-closed-only": {RootID: "r-closed-only", Status: "closed", ClosedBy: "human", ClosedAt: &closedAt, UpdatedAt: closedAt},
			"r-lifecycle":   {RootID: "r-lifecycle", Status: "open", UpdatedAt: now},
		},
	}
	sRepo := &mockSessionRepo{
		sessions: []schema.SessionView{
			{ID: "s-dev-eb", Mode: "DEV", ActivityState: schema.ActivityStateWorking, LastActivityAt: &now, UpdatedAt: now},
		},
	}
	broker := service.NewEventBroker(hRepo, sRepo, 20*time.Millisecond, slog.New(slog.NewTextHandler(io.Discard, nil)))

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go broker.Start(ctx)

	ch, unsub := broker.Subscribe()
	defer unsub()

	time.Sleep(50 * time.Millisecond)

	// Step 1: pending_approval on already-closed thread -> NO approval_required, Snapshot=0.
	closedMsg := schema.Message{
		ID: "m-on-closed", RootID: "r-closed-only", Type: "review", Status: "pending_approval",
		From: schema.NodeRef{Mode: "plan"}, To: schema.NodeRef{Mode: "human"},
		Summary: "closed thread pending", UpdatedAt: now,
	}
	hRepo.setMessages([]schema.Message{closedMsg})
	broker.Notify()
	assertNoApprovalRequiredEvent(t, ch, 150*time.Millisecond)
	if snap := broker.Snapshot(ctx); snap.PendingApprovalCount != 0 {
		t.Fatalf("Snapshot.PendingApprovalCount want 0 for closed-only pending, got %d", snap.PendingApprovalCount)
	}

	// Step 2: open-thread agent pending_approval -> Snapshot=1.
	hRepo.setMessages([]schema.Message{
		closedMsg,
		{
			ID: "m-life-pend", RootID: "r-lifecycle", Type: "verify", Status: "pending_approval",
			From: schema.NodeRef{Mode: "dev", SessionID: "s-dev-eb"}, To: schema.NodeRef{Mode: "test"},
			Summary: "lifecycle pending", UpdatedAt: now,
		},
	})
	broker.Notify()
	waitForAG20HandoffsCount(t, ch, broker, 1, "open pending added")

	// Step 3: Close r-lifecycle WITHOUT mutating m-life-pend -> handoffs_updated count=0.
	hRepo.setThreadState("r-lifecycle", schema.ThreadStateResponse{
		RootID: "r-lifecycle", Status: "closed", ClosedBy: "human", ClosedAt: &closedAt, UpdatedAt: now.Add(time.Second),
	})
	broker.Notify()
	waitForAG20HandoffsCount(t, ch, broker, 0, "after closing r-lifecycle")
	if snap := broker.Snapshot(ctx); snap.PendingApprovalCount != 0 {
		t.Errorf("Snapshot after close want 0, got %d", snap.PendingApprovalCount)
	}

	// Step 4: Reopen r-lifecycle WITHOUT mutating m-life-pend -> handoffs_updated count=1.
	hRepo.setThreadState("r-lifecycle", schema.ThreadStateResponse{
		RootID: "r-lifecycle", Status: "open", UpdatedAt: now.Add(2 * time.Second),
	})
	broker.Notify()
	waitForAG20HandoffsCount(t, ch, broker, 1, "after reopening r-lifecycle")
	if snap := broker.Snapshot(ctx); snap.PendingApprovalCount != 1 {
		t.Errorf("Snapshot after reopen want 1, got %d", snap.PendingApprovalCount)
	}
}

// TestAG20_EventBroker_SessionWaitBroadcastOnThreadClose probes diffAndBroadcastSessions:
// Closing a thread containing a session's pending_approval message MUST trigger sessions_updated
// because the session's derived state transitions from WAIT -> ACTIVE.
func TestAG20_EventBroker_SessionWaitBroadcastOnThreadClose(t *testing.T) {
	now := time.Now().UTC()
	closedAt := now.Add(time.Second)

	hRepo := &mockHandoffRepo{
		messages: []schema.Message{
			{
				ID: "m-sess-wait", RootID: "r-sess-wait", Type: "verify", Status: "pending_approval",
				From: schema.NodeRef{Mode: "dev", SessionID: "s-dev-wait"}, To: schema.NodeRef{Mode: "test"},
				Summary: "waiting for approval", UpdatedAt: now,
			},
		},
		threadStates: map[string]schema.ThreadStateResponse{
			"r-sess-wait": {RootID: "r-sess-wait", Status: "open", UpdatedAt: now},
		},
	}
	sRepo := &mockSessionRepo{
		sessions: []schema.SessionView{
			{
				ID: "s-dev-wait", Mode: "DEV",
				ActivityState: schema.ActivityStateWorking, CurrentTool: "edit_file",
				LastActivityAt: &now, UpdatedAt: now,
			},
		},
	}
	broker := service.NewEventBroker(hRepo, sRepo, 20*time.Millisecond, slog.New(slog.NewTextHandler(io.Discard, nil)))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go broker.Start(ctx)

	ch, unsub := broker.Subscribe()
	defer unsub()

	time.Sleep(60 * time.Millisecond)
	for len(ch) > 0 {
		<-ch
	}

	hRepo.setThreadState("r-sess-wait", schema.ThreadStateResponse{
		RootID: "r-sess-wait", Status: "closed", ClosedBy: "human", ClosedAt: &closedAt, UpdatedAt: closedAt,
	})
	broker.Notify()

	deadline := time.After(2 * time.Second)
	for {
		select {
		case ev := <-ch:
			if ev.Type == schema.SSEEventSessionsUpdated {
				return
			}
		case <-deadline:
			t.Fatal("BUG: closing thread with pending_approval did NOT broadcast sessions_updated when session left WAIT state")
		}
	}
}
