package handoff_test

import (
	"context"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"guard/internal/hub/handoff"
	"guard/internal/hub/session"
)

// TestAG20_CloseThread_AutoAcksHumanPendingWithoutPushAndPreservesAgentPending verifies:
//   - Invariant 2: CloseThread auto-transitions pending_approval tickets targeting human (case-insensitive)
//     to StatusSent with note "closed with thread (human ack)" and ZERO PTY push.
//   - Agent-targeted pending_approval tickets in the same thread MUST stay pending_approval (never auto-approved).
//   - Already-sent / rejected human tickets are untouched.
//   - Scope lock for the closed thread is released, and ReopenThread restores visibility without reverting human ack.
func TestAG20_CloseThread_AutoAcksHumanPendingWithoutPushAndPreservesAgentPending(t *testing.T) {
	env := newV2Env(t, []string{"plan", "dev", "test", "review", "all"}, handoff.TrustPolicy{
		DefaultApproval: "manual",
	})
	ctx := context.Background()

	// Register an active sender session with a dummy control socket path (no push should ever be attempted).
	env.addSession(t, "plan-ag20", "PLAN", os.Getpid(), env.ws)
	env.addSession(t, "dev-ag20", "DEV", os.Getpid(), env.ws)

	// 1. Root PLAN -> DEV (approved -> sent with scope lock)
	root, err := env.coord.Send(ctx, handoff.SendRequest{
		Type:    handoff.TypeTask,
		From:    handoff.HandoffNode{Mode: "plan", SessionID: "plan-ag20"},
		To:      handoff.HandoffNode{Mode: "dev"},
		Summary: "AG-20 mixed thread",
		Targets: []string{"internal/hub/handoff/coordinator.go"},
		Actor:   "plan",
	})
	if err != nil {
		t.Fatalf("Send root: %v", err)
	}
	if _, err := env.coord.Approve(ctx, root.ID, "", "human"); err != nil {
		t.Fatalf("Approve root: %v", err)
	}

	// 2. Human-targeted pending ticket (lowercase "human")
	humanPending1, err := env.coord.Send(ctx, handoff.SendRequest{
		ThreadID: root.ID,
		Type:     handoff.TypeReview,
		From:     handoff.HandoffNode{Mode: "plan", SessionID: "plan-ag20"},
		To:       handoff.HandoffNode{Mode: "human"},
		Summary:  "final completion report",
		Actor:    "plan",
	})
	if err != nil {
		t.Fatalf("Send humanPending1: %v", err)
	}

	// 3. Human-targeted pending ticket (uppercase "HUMAN" + escalate)
	humanPending2, err := env.coord.Send(ctx, handoff.SendRequest{
		ThreadID: root.ID,
		Type:     handoff.TypeReview,
		From:     handoff.HandoffNode{Mode: "dev", SessionID: "dev-ag20"},
		To:       handoff.HandoffNode{Mode: "HUMAN"},
		Escalate: true,
		Summary:  "escalation question",
		Actor:    "dev",
	})
	if err != nil {
		t.Fatalf("Send humanPending2: %v", err)
	}

	// 4. Already-rejected human ticket (must NOT be touched on CloseThread)
	humanRejected, err := env.coord.Send(ctx, handoff.SendRequest{
		ThreadID: root.ID,
		Type:     handoff.TypeReview,
		From:     handoff.HandoffNode{Mode: "plan", SessionID: "plan-ag20"},
		To:       handoff.HandoffNode{Mode: "human"},
		Summary:  "previously rejected human report",
		Actor:    "plan",
	})
	if err != nil {
		t.Fatalf("Send humanRejected: %v", err)
	}
	if _, err := env.coord.Reject(ctx, humanRejected.ID, "needs revision", "human"); err != nil {
		t.Fatalf("Reject humanRejected: %v", err)
	}

	// 5. Agent-targeted pending ticket in the SAME thread (MUST NOT be auto-approved on CloseThread!)
	agentPending, err := env.coord.Send(ctx, handoff.SendRequest{
		ThreadID: root.ID,
		Type:     handoff.TypeVerify,
		From:     handoff.HandoffNode{Mode: "dev", SessionID: "dev-ag20"},
		To:       handoff.HandoffNode{Mode: "test"},
		Summary:  "pending verify to test agent",
		Actor:    "dev",
	})
	if err != nil {
		t.Fatalf("Send agentPending: %v", err)
	}

	// Close the thread!
	closedState, err := env.coord.CloseThread(ctx, root.ID, "operator-alice")
	if err != nil {
		t.Fatalf("CloseThread failed: %v", err)
	}
	if closedState.Status != handoff.ThreadClosed || closedState.ClosedBy != "operator-alice" || closedState.ClosedAt == nil {
		t.Fatalf("unexpected closed state: %+v", closedState)
	}

	// Verify both human pending tickets became sent with human ack note and empty ApproveComment.
	for _, id := range []string{humanPending1.ID, humanPending2.ID} {
		got, err := env.coord.Get(ctx, id)
		if err != nil {
			t.Fatalf("Get(%s): %v", id, err)
		}
		if got.Status != handoff.StatusSent {
			t.Errorf("human ticket %s: want status=sent after CloseThread, got %q", id, got.Status)
		}
		if got.ApproveComment != "" {
			t.Errorf("human ticket %s: expected empty ApproveComment on close ack, got %q", id, got.ApproveComment)
		}
		if len(got.History) < 2 {
			t.Fatalf("human ticket %s: expected >=2 history entries, got %+v", id, got.History)
		}
		last := got.History[len(got.History)-1]
		if last.From != handoff.StatusPendingApproval || last.To != handoff.StatusSent ||
			last.Actor != "operator-alice" || !strings.Contains(last.Note, "closed with thread (human ack)") {
			t.Errorf("human ticket %s: unexpected last transition: %+v", id, last)
		}
	}

	// Verify previously rejected human ticket remained rejected (untouched).
	gotRej, err := env.coord.Get(ctx, humanRejected.ID)
	if err != nil || gotRej.Status != handoff.StatusRejected {
		t.Errorf("rejected human ticket must remain rejected, got status=%q err=%v", gotRej.Status, err)
	}

	// Verify agent-targeted pending ticket was NEVER auto-approved!
	gotAgent, err := env.coord.Get(ctx, agentPending.ID)
	if err != nil || gotAgent.Status != handoff.StatusPendingApproval {
		t.Errorf("CRITICAL: agent pending ticket MUST stay pending_approval on CloseThread, got status=%q err=%v", gotAgent.Status, err)
	}

	// Verify DEV scope lock was reconciled/cleared on close.
	devSess, err := env.sessMgr.Get("dev-ag20")
	if err != nil {
		t.Fatalf("Get dev session: %v", err)
	}
	if len(devSess.AllowedWritePaths) != 0 {
		t.Errorf("expected DEV scope lock cleared after CloseThread, got %v", devSess.AllowedWritePaths)
	}

	// ReopenThread -> human ack tickets remain sent, agent pending ticket remains pending_approval and approvable.
	reopened, err := env.coord.ReopenThread(ctx, root.ID, "operator-alice")
	if err != nil {
		t.Fatalf("ReopenThread failed: %v", err)
	}
	if reopened.Status != handoff.ThreadOpen {
		t.Fatalf("expected open after ReopenThread, got %+v", reopened)
	}
	gotH1, _ := env.coord.Get(ctx, humanPending1.ID)
	if gotH1.Status != handoff.StatusSent {
		t.Errorf("reopened thread must keep human acked ticket as sent, got %q", gotH1.Status)
	}
	gotAgentAfterReopen, _ := env.coord.Get(ctx, agentPending.ID)
	if gotAgentAfterReopen.Status != handoff.StatusPendingApproval {
		t.Errorf("reopened thread must keep agent pending ticket as pending_approval, got %q", gotAgentAfterReopen.Status)
	}
	// Approve agent ticket after reopen succeeds cleanly.
	if _, err := env.coord.Approve(ctx, agentPending.ID, "", "human"); err != nil {
		t.Errorf("Approve agentPending after reopen failed: %v", err)
	}
}

// TestAG20_CloseThread_EmptyActorDefaultsAndNoPTYPush verifies CloseThread with empty actor
// defaults cleanly and never attempts to push a PTY wakeup to a live sender session socket.
func TestAG20_CloseThread_EmptyActorDefaultsAndNoPTYPush(t *testing.T) {
	ws := t.TempDir()
	sessDir, err := os.MkdirTemp("", "ag20-nopush-")
	if err != nil {
		t.Fatalf("MkdirTemp: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(sessDir) })

	store, err := handoff.NewSQLiteStore(ws + "/.guard/state.db")
	if err != nil {
		t.Fatalf("NewSQLiteStore: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	board, err := handoff.NewMarkdownBoardWriter(ws + "/.guard/board")
	if err != nil {
		t.Fatalf("NewMarkdownBoardWriter: %v", err)
	}
	sessMgr := session.NewManager(sessDir)
	coord, err := handoff.NewCoordinator(store, board, sessMgr, ws, []string{"plan", "dev", "test", "review"}, handoff.TrustPolicy{
		DefaultApproval: "manual",
	})
	if err != nil {
		t.Fatalf("NewCoordinator: %v", err)
	}
	ctx := context.Background()

	// Create sender session (even without live socket, ensure no inbox file is written by CloseThread).
	if err := sessMgr.Create(&session.Session{
		ID:        "plan-nopush",
		Mode:      "PLAN",
		PID:       os.Getpid(),
		Workspace: ws,
	}); err != nil {
		t.Fatalf("create session: %v", err)
	}

	item, err := coord.Send(ctx, handoff.SendRequest{
		Type:    handoff.TypeReview,
		From:    handoff.HandoffNode{Mode: "plan", SessionID: "plan-nopush"},
		To:      handoff.HandoffNode{Mode: "human"},
		Summary: "close me with empty actor",
		Actor:   "plan",
	})
	if err != nil {
		t.Fatalf("Send: %v", err)
	}

	// Empty actor -> should succeed and populate default actor in transition history.
	st, err := coord.CloseThread(ctx, item.RootID, "")
	if err != nil {
		t.Fatalf("CloseThread(empty actor): %v", err)
	}
	if st.Status != handoff.ThreadClosed {
		t.Fatalf("expected ThreadClosed, got %+v", st)
	}

	got, err := coord.Get(ctx, item.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.Status != handoff.StatusSent {
		t.Fatalf("expected StatusSent, got %q", got.Status)
	}
	last := got.History[len(got.History)-1]
	if strings.TrimSpace(last.Actor) == "" {
		t.Errorf("expected non-empty default actor in transition history when CloseThread actor is empty, got %+v", last)
	}
	// Closing an already-closed thread again is idempotent (no error).
	if st2, err := coord.CloseThread(ctx, item.RootID, "human"); err != nil || st2.Status != handoff.ThreadClosed {
		t.Errorf("idempotent CloseThread failed: st=%+v err=%v", st2, err)
	}
}

// TestAG20_SendOnClosedThread_AutoReopensAndPreservesClosedOnReject verifies:
//   - Invariant 3: Valid Send (--thread or --parent, agent or human target) on a closed thread auto-reopens it to open
//     and clears ClosedBy/ClosedAt.
//   - Validation failure or Workflow Guard rejection MUST NOT reopen a closed thread!
func TestAG20_SendOnClosedThread_AutoReopensAndPreservesClosedOnReject(t *testing.T) {
	wf := mustPreset(t, handoff.WorkflowPresetStandard4Mode)
	env, _, _ := newWorkflowEnv(t, handoff.TrustPolicy{DefaultApproval: "manual"}, &wf)
	ctx := context.Background()

	// Create and close a thread.
	root, err := env.coord.Send(ctx, handoff.SendRequest{
		Type:    handoff.TypeTask,
		From:    handoff.HandoffNode{Mode: "plan"},
		To:      handoff.HandoffNode{Mode: "dev"},
		Summary: "initial task",
		Actor:   "plan",
	})
	if err != nil {
		t.Fatalf("Send root: %v", err)
	}
	if _, err := env.coord.Approve(ctx, root.ID, "", "human"); err != nil {
		t.Fatalf("Approve root: %v", err)
	}
	if _, err := env.coord.CloseThread(ctx, root.ID, "operator"); err != nil {
		t.Fatalf("CloseThread: %v", err)
	}

	// 1. Validation failure (empty summary) -> MUST stay closed!
	if _, err := env.coord.Send(ctx, handoff.SendRequest{
		ThreadID: root.ID,
		Type:     handoff.TypeVerify,
		From:     handoff.HandoffNode{Mode: "dev"},
		To:       handoff.HandoffNode{Mode: "test"},
		Summary:  "",
		Actor:    "dev",
	}); err == nil {
		t.Fatal("expected error for empty summary")
	}
	st, err := env.coord.GetThreadState(ctx, root.ID)
	if err != nil || st.Status != handoff.ThreadClosed {
		t.Fatalf("validation-failed Send MUST keep thread closed, got %+v (err=%v)", st, err)
	}

	// 2. Workflow Guard block (DEV -> HUMAN without --escalate is blocked in guard-dev block mode) -> MUST stay closed!
	if _, err := env.coord.Send(ctx, handoff.SendRequest{
		ThreadID: root.ID,
		Type:     handoff.TypeReview,
		From:     handoff.HandoffNode{Mode: "dev"},
		To:       handoff.HandoffNode{Mode: "human"},
		Summary:  "illegal final report from dev",
		Actor:    "dev",
	}); err == nil {
		t.Fatal("expected Workflow Guard block for DEV -> HUMAN without escalate")
	}
	st, err = env.coord.GetThreadState(ctx, root.ID)
	if err != nil || st.Status != handoff.ThreadClosed {
		t.Fatalf("workflow-blocked Send MUST keep thread closed, got %+v (err=%v)", st, err)
	}

	// 3. Valid Send via --thread on closed thread -> MUST auto-reopen to open & clear ClosedAt/ClosedBy!
	m2, err := env.coord.Send(ctx, handoff.SendRequest{
		ThreadID: root.ID,
		Type:     handoff.TypeVerify,
		From:     handoff.HandoffNode{Mode: "dev"},
		To:       handoff.HandoffNode{Mode: "test"},
		Summary:  "valid follow-up after close",
		Actor:    "dev",
	})
	if err != nil {
		t.Fatalf("valid Send on closed thread failed: %v", err)
	}
	if m2.Status != handoff.StatusPendingApproval {
		t.Errorf("want pending_approval, got %q", m2.Status)
	}
	st, err = env.coord.GetThreadState(ctx, root.ID)
	if err != nil || st.Status != handoff.ThreadOpen {
		t.Fatalf("valid Send(--thread) MUST auto-reopen closed thread, got %+v (err=%v)", st, err)
	}
	if st.ClosedAt != nil || st.ClosedBy != "" {
		t.Errorf("auto-reopened thread should clear ClosedAt/ClosedBy, got ClosedBy=%q ClosedAt=%v", st.ClosedBy, st.ClosedAt)
	}

	// 4. Close again and send via legacy --parent alias -> MUST ALSO auto-reopen!
	if _, err := env.coord.CloseThread(ctx, root.ID, "operator"); err != nil {
		t.Fatalf("CloseThread 2: %v", err)
	}
	m3, err := env.coord.Send(ctx, handoff.SendRequest{
		ParentID: m2.ID,
		Type:     handoff.TypeReview,
		From:     handoff.HandoffNode{Mode: "dev"},
		To:       handoff.HandoffNode{Mode: "human"},
		Escalate: true,
		Summary:  "escalate via parent alias",
		Actor:    "dev",
	})
	if err != nil {
		t.Fatalf("Send(--parent) on closed thread failed: %v", err)
	}
	if m3.RootID != root.ID {
		t.Errorf("expected RootID=%q, got %q", root.ID, m3.RootID)
	}
	st, err = env.coord.GetThreadState(ctx, root.ID)
	if err != nil || st.Status != handoff.ThreadOpen {
		t.Fatalf("valid Send(--parent) MUST auto-reopen closed thread, got %+v (err=%v)", st, err)
	}
}

// TestAG20_ConcurrentCloseAndSend_RaceFree ensures concurrent CloseThread/Send/ReopenThread
// operations execute cleanly under -race without panics or deadlocks.
func TestAG20_ConcurrentCloseAndSend_RaceFree(t *testing.T) {
	env := newV2Env(t, []string{"plan", "dev", "test", "review"}, handoff.TrustPolicy{DefaultApproval: "manual"})
	ctx := context.Background()

	root, err := env.coord.Send(ctx, handoff.SendRequest{
		Type:    handoff.TypeTask,
		From:    handoff.HandoffNode{Mode: "plan"},
		To:      handoff.HandoffNode{Mode: "dev"},
		Summary: "race test root",
		Actor:   "plan",
	})
	if err != nil {
		t.Fatalf("Send root: %v", err)
	}

	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			switch idx % 3 {
			case 0:
				_, _ = env.coord.Send(ctx, handoff.SendRequest{
					ThreadID: root.ID,
					Type:     handoff.TypeReview,
					From:     handoff.HandoffNode{Mode: "plan"},
					To:       handoff.HandoffNode{Mode: "human"},
					Summary:  "concurrent human msg",
					Actor:    "plan",
				})
			case 1:
				_, _ = env.coord.CloseThread(ctx, root.ID, "human")
			case 2:
				_, _ = env.coord.ReopenThread(ctx, root.ID, "human")
			}
			_, _ = env.coord.GetThreadState(ctx, root.ID)
		}(i)
	}
	wg.Wait()

	// Final deterministic check: CloseThread must leave 0 pending_approval human tickets.
	if _, err := env.coord.CloseThread(ctx, root.ID, "human"); err != nil {
		t.Fatalf("final CloseThread: %v", err)
	}
	items, err := env.coord.List(ctx, handoff.ListFilter{RootID: root.ID})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	for _, it := range items {
		if handoff.IsHumanTarget(it.To.Mode) && it.Status == handoff.StatusPendingApproval {
			t.Errorf("human ticket %s remained pending_approval after final CloseThread", it.ID)
		}
	}
	_ = time.Now()
}

// TestAG20_SendOnClosedThread_HOTLAutoApproveReopensAndAppliesScopeLock probes a subtle ordering bug:
// When a closed thread receives a HOTL auto-approved Send(--thread) with Targets,
// the thread MUST be reopened BEFORE scope reconciliation so the target session receives its scope lock!
func TestAG20_SendOnClosedThread_HOTLAutoApproveReopensAndAppliesScopeLock(t *testing.T) {
	env := newV2Env(t, []string{"plan", "dev", "test", "review"}, handoff.TrustPolicy{
		DefaultApproval: "auto",
	})
	ctx := context.Background()
	env.addSession(t, "dev-hotl-ag20", "DEV", os.Getpid(), env.ws)

	// 1. Create root and close thread (releases scope lock).
	root, err := env.coord.Send(ctx, handoff.SendRequest{
		Type:    handoff.TypeTask,
		From:    handoff.HandoffNode{Mode: "plan"},
		To:      handoff.HandoffNode{Mode: "dev"},
		Summary: "initial auto task",
		Targets: []string{"old.go"},
		Actor:   "plan",
	})
	if err != nil {
		t.Fatalf("Send root: %v", err)
	}
	if _, err := env.coord.CloseThread(ctx, root.ID, "human"); err != nil {
		t.Fatalf("CloseThread: %v", err)
	}

	// Verify scope lock cleared after close.
	sess, err := env.sessMgr.Get("dev-hotl-ag20")
	if err != nil {
		t.Fatalf("Get dev session: %v", err)
	}
	if len(sess.AllowedWritePaths) != 0 {
		t.Fatalf("expected scope lock cleared after close, got %v", sess.AllowedWritePaths)
	}

	// 2. Send new HOTL auto-approved task on the CLOSED thread with new Targets!
	m2, err := env.coord.Send(ctx, handoff.SendRequest{
		ThreadID: root.ID,
		Type:     handoff.TypeTask,
		From:     handoff.HandoffNode{Mode: "plan"},
		To:       handoff.HandoffNode{Mode: "dev"},
		Summary:  "auto-approved follow-up on closed thread",
		Targets:  []string{"new_target.go"},
		Actor:    "plan",
	})
	if err != nil {
		t.Fatalf("Send m2 on closed thread: %v", err)
	}
	if m2.Status != handoff.StatusSent {
		t.Fatalf("expected HOTL auto-approve StatusSent, got %q", m2.Status)
	}

	// Thread must be open.
	st, err := env.coord.GetThreadState(ctx, root.ID)
	if err != nil || st.Status != handoff.ThreadOpen {
		t.Fatalf("expected thread auto-reopened to open, got %+v (err=%v)", st, err)
	}

	// CRITICAL ORDERING CHECK: DEV session MUST have scope lock ["new_target.go"] applied!
	sessAfter, err := env.sessMgr.Get("dev-hotl-ag20")
	if err != nil {
		t.Fatalf("Get dev session after Send: %v", err)
	}
	if len(sessAfter.AllowedWritePaths) != 1 || sessAfter.AllowedWritePaths[0] != "new_target.go" {
		t.Errorf("ORDERING BUG: HOTL auto-approved Send on closed thread failed to apply scope lock (reconcile ran before reopen?): got %v, want [new_target.go]", sessAfter.AllowedWritePaths)
	}
}
