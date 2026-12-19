package handoff_test

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"guard/internal/hub/handoff"
	"guard/internal/hub/session"
)

func startAG11PushServer(t *testing.T, sockPath string) <-chan string {
	t.Helper()
	ch := make(chan string, 4)
	startMockPushServer(t, sockPath, func(conn net.Conn) {
		_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
		line, err := bufio.NewReader(conn).ReadBytes('\n')
		if err != nil {
			return
		}
		var req pushWireReq
		if err := json.Unmarshal(line, &req); err != nil {
			return
		}
		ch <- req.Text
		_, _ = conn.Write([]byte("{\"ok\":true}\n"))
	})
	return ch
}

func TestAG11_TrustOverrideStrictHITLAndReset(t *testing.T) {
	baseTrust := handoff.TrustPolicy{
		DefaultApproval: "manual",
		AutoApproveRules: []handoff.AutoApproveRule{
			{From: "dev", To: "test", Type: handoff.TypeVerify},
		},
	}
	env := newV2Env(t, []string{"plan", "dev", "test", "review"}, baseTrust)
	ctx := context.Background()

	// 1. Base YAML rule: dev -> test (verify) auto-approves.
	item1, err := env.coord.Send(ctx, handoff.SendRequest{
		Type:    handoff.TypeVerify,
		From:    handoff.HandoffNode{Mode: "dev"},
		To:      handoff.HandoffNode{Mode: "test"},
		Summary: "base auto-approve",
		Actor:   "dev",
	})
	if err != nil {
		t.Fatalf("Send item1: %v", err)
	}
	if item1.Status != handoff.StatusSent {
		t.Fatalf("expected StatusSent via base policy, got %s", item1.Status)
	}

	// 2. Strict HITL enabled: dev -> test (verify) must stay pending_approval.
	if _, err := handoff.SaveTrustOverride(env.ws, handoff.TrustOverride{
		StrictHITL: true,
	}); err != nil {
		t.Fatalf("SaveTrustOverride(StrictHITL): %v", err)
	}
	item2, err := env.coord.Send(ctx, handoff.SendRequest{
		Type:    handoff.TypeVerify,
		From:    handoff.HandoffNode{Mode: "dev"},
		To:      handoff.HandoffNode{Mode: "test"},
		Summary: "strict hitl blocks auto-approve",
		Actor:   "dev",
	})
	if err != nil {
		t.Fatalf("Send item2: %v", err)
	}
	if item2.Status != handoff.StatusPendingApproval {
		t.Fatalf("expected StatusPendingApproval under StrictHITL, got %s", item2.Status)
	}

	// 3. Dynamic path rule override: plan -> dev (task) auto-approves, dev -> test stays manual.
	if _, err := handoff.SaveTrustOverride(env.ws, handoff.TrustOverride{
		StrictHITL:      false,
		DefaultApproval: "manual",
		AutoApproveRules: []handoff.AutoApproveRule{
			{From: "plan", To: "dev", Type: handoff.TypeTask},
		},
	}); err != nil {
		t.Fatalf("SaveTrustOverride(dynamic): %v", err)
	}
	item3, err := env.coord.Send(ctx, handoff.SendRequest{
		Type:    handoff.TypeTask,
		From:    handoff.HandoffNode{Mode: "plan"},
		To:      handoff.HandoffNode{Mode: "dev"},
		Summary: "runtime override auto-approve",
		Actor:   "plan",
	})
	if err != nil {
		t.Fatalf("Send item3: %v", err)
	}
	if item3.Status != handoff.StatusSent {
		t.Fatalf("expected StatusSent via runtime override, got %s", item3.Status)
	}
	lastNote := item3.History[len(item3.History)-1].Note
	if !strings.Contains(lastNote, "runtime override") {
		t.Errorf("expected transition note to mention runtime override, got %q", lastNote)
	}

	item4, err := env.coord.Send(ctx, handoff.SendRequest{
		Type:    handoff.TypeVerify,
		From:    handoff.HandoffNode{Mode: "dev"},
		To:      handoff.HandoffNode{Mode: "test"},
		Summary: "overridden base rule should be manual",
		Actor:   "dev",
	})
	if err != nil {
		t.Fatalf("Send item4: %v", err)
	}
	if item4.Status != handoff.StatusPendingApproval {
		t.Fatalf("expected StatusPendingApproval when base rule replaced by override, got %s", item4.Status)
	}

	// 4. Delete override -> reverts to YAML base policy.
	if err := handoff.DeleteTrustOverride(env.ws); err != nil {
		t.Fatalf("DeleteTrustOverride: %v", err)
	}
	item5, err := env.coord.Send(ctx, handoff.SendRequest{
		Type:    handoff.TypeVerify,
		From:    handoff.HandoffNode{Mode: "dev"},
		To:      handoff.HandoffNode{Mode: "test"},
		Summary: "reverted to base policy",
		Actor:   "dev",
	})
	if err != nil {
		t.Fatalf("Send item5: %v", err)
	}
	if item5.Status != handoff.StatusSent {
		t.Fatalf("expected StatusSent after DeleteTrustOverride, got %s", item5.Status)
	}
}

func TestAG11_TrustOverrideVaultIsolationAndFailClosed(t *testing.T) {
	baseTrust := handoff.TrustPolicy{
		DefaultApproval: "manual",
		AutoApproveRules: []handoff.AutoApproveRule{
			{From: "dev", To: "test", Type: handoff.TypeVerify},
		},
	}
	env1 := newV2Env(t, []string{"plan", "dev", "test"}, baseTrust)
	env2 := newV2Env(t, []string{"plan", "dev", "test"}, baseTrust)
	ctx := context.Background()

	if _, err := handoff.SaveTrustOverride(env1.ws, handoff.TrustOverride{StrictHITL: true}); err != nil {
		t.Fatalf("SaveTrustOverride env1: %v", err)
	}

	// env2 must remain unaffected by env1's StrictHITL override.
	itemEnv2, err := env2.coord.Send(ctx, handoff.SendRequest{
		Type:    handoff.TypeVerify,
		From:    handoff.HandoffNode{Mode: "dev"},
		To:      handoff.HandoffNode{Mode: "test"},
		Summary: "env2 unaffected",
		Actor:   "dev",
	})
	if err != nil {
		t.Fatalf("Send env2: %v", err)
	}
	if itemEnv2.Status != handoff.StatusSent {
		t.Fatalf("expected env2 to auto-approve, got %s", itemEnv2.Status)
	}

	// Corrupted trust-override.json in env2 must fail-closed to pending_approval.
	overridePath := filepath.Join(env2.ws, ".guard", "trust-override.json")
	if err := os.WriteFile(overridePath, []byte("{corrupted json"), 0o600); err != nil {
		t.Fatalf("write corrupted override: %v", err)
	}
	itemCorrupt, err := env2.coord.Send(ctx, handoff.SendRequest{
		Type:    handoff.TypeVerify,
		From:    handoff.HandoffNode{Mode: "dev"},
		To:      handoff.HandoffNode{Mode: "test"},
		Summary: "corrupted override fail-closed",
		Actor:   "dev",
	})
	if err != nil {
		t.Fatalf("Send itemCorrupt: %v", err)
	}
	if itemCorrupt.Status != handoff.StatusPendingApproval {
		t.Fatalf("expected Fail-Closed StatusPendingApproval on corrupted override, got %s", itemCorrupt.Status)
	}
	if len(itemCorrupt.History) == 0 || !strings.Contains(itemCorrupt.History[0].Note, "trust override load failed") {
		t.Errorf("expected transition note to record trust override load failed, got %+v", itemCorrupt.History)
	}
}

func TestAG11_HumanTargetAndApproveCommentBranching(t *testing.T) {
	trust := handoff.TrustPolicy{
		DefaultApproval: "auto",
		AutoApproveRules: []handoff.AutoApproveRule{
			{From: "dev", To: "human", Type: handoff.TypeReview},
		},
	}
	pe := newPushTestEnv(t)
	coord, err := handoff.NewCoordinator(
		func() handoff.Store {
			st, err := handoff.NewSQLiteStore(filepath.Join(pe.ws, ".guard", "state2.db"))
			if err != nil {
				t.Fatalf("NewSQLiteStore: %v", err)
			}
			t.Cleanup(func() { _ = st.Close() })
			return st
		}(),
		func() handoff.BoardWriter {
			bw, err := handoff.NewMarkdownBoardWriter(filepath.Join(pe.ws, ".guard", "board"))
			if err != nil {
				t.Fatalf("NewMarkdownBoardWriter: %v", err)
			}
			return bw
		}(),
		pe.sessMgr, pe.ws, []string{"plan", "dev", "test", "review"}, trust,
	)
	if err != nil {
		t.Fatalf("NewCoordinator: %v", err)
	}
	ctx := context.Background()

	sockPath := pe.sessMgr.SocketPath("dev-human-1")
	pushedCh := startAG11PushServer(t, sockPath)

	senderSess := &session.Session{
		ID:                "dev-human-1",
		Mode:              "DEV",
		PID:               os.Getpid(),
		Workspace:         pe.ws,
		ControlSocketPath: sockPath,
	}
	if err := pe.sessMgr.Create(senderSess); err != nil {
		t.Fatalf("create sender session: %v", err)
	}

	// 1. --to human must ALWAYS stay pending_approval even with DefaultApproval=auto.
	ackItem, err := coord.Send(ctx, handoff.SendRequest{
		Type:    handoff.TypeReview,
		From:    handoff.HandoffNode{Mode: "dev", SessionID: senderSess.ID},
		To:      handoff.HandoffNode{Mode: "human"},
		Summary: "final report to human",
		Actor:   "dev",
	})
	if err != nil {
		t.Fatalf("Send to human: %v", err)
	}
	if ackItem.Status != handoff.StatusPendingApproval {
		t.Fatalf("expected --to human to force pending_approval, got %s", ackItem.Status)
	}

	// 2. Empty ApproveComment -> human_ack_only, no PTY push.
	ackRes, err := coord.Approve(ctx, ackItem.ID, "", "human")
	if err != nil {
		t.Fatalf("Approve(ack): %v", err)
	}
	if ackRes.Item.Status != handoff.StatusSent || ackRes.Pushed || ackRes.PushReason != "human_ack_only" {
		t.Fatalf("unexpected human_ack_only result: %+v", ackRes)
	}

	// 3. Non-empty ApproveComment -> routes reply to sender session inbox + PTY push.
	askItem, err := coord.Send(ctx, handoff.SendRequest{
		ThreadID: ackItem.RootID,
		Type:     handoff.TypeReview,
		From:     handoff.HandoffNode{Mode: "dev", SessionID: senderSess.ID},
		To:       handoff.HandoffNode{Mode: "human"},
		Summary:  "need human decision",
		Actor:    "dev",
	})
	if err != nil {
		t.Fatalf("Send askItem: %v", err)
	}
	replyRes, err := coord.Approve(ctx, askItem.ID, "Use option B", "human")
	if err != nil {
		t.Fatalf("Approve(reply): %v", err)
	}
	if replyRes.Item.Status != handoff.StatusSent || !replyRes.Pushed || replyRes.SessionID != senderSess.ID {
		t.Fatalf("expected push to sender session %s, got %+v", senderSess.ID, replyRes)
	}
	select {
	case msg := <-pushedCh:
		if !strings.Contains(msg, "Use option B") {
			t.Errorf("expected PTY wakeup to contain approve comment, got %q", msg)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for PTY push to sender session")
	}
}

func TestAG11_AutonomousRoutingTemplateIsolationAndPausedHold(t *testing.T) {
	trust := handoff.TrustPolicy{
		DefaultApproval: "manual",
		AutoApproveRules: []handoff.AutoApproveRule{
			{From: "dev", To: "test", Type: handoff.TypeVerify},
		},
	}
	ws := t.TempDir()
	sessDir, err := os.MkdirTemp("", "ag11-pty2-")
	if err != nil {
		t.Fatalf("MkdirTemp: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(sessDir) })

	store, err := handoff.NewSQLiteStore(filepath.Join(ws, ".guard", "state.db"))
	if err != nil {
		t.Fatalf("NewSQLiteStore: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	bw, err := handoff.NewMarkdownBoardWriter(filepath.Join(ws, ".guard", "board"))
	if err != nil {
		t.Fatalf("NewMarkdownBoardWriter: %v", err)
	}
	sessMgr := session.NewManager(sessDir)
	coord, err := handoff.NewCoordinator(store, bw, sessMgr, ws, []string{"plan", "dev", "test", "review"}, trust)
	if err != nil {
		t.Fatalf("NewCoordinator: %v", err)
	}
	ctx := context.Background()

	testSock := sessMgr.SocketPath("test-ag11-1")
	testPushedCh := startAG11PushServer(t, testSock)
	testSess := &session.Session{
		ID:                "test-ag11-1",
		Mode:              "TEST",
		PID:               os.Getpid(),
		Workspace:         ws,
		ControlSocketPath: testSock,
		CreatedAt:         time.Now(),
		UpdatedAt:         time.Now(),
	}
	if err := sessMgr.Save(testSess); err != nil {
		t.Fatalf("save test session: %v", err)
	}

	// Auto-approved ticket -> envelope contains autonomous routing instructions.
	autoItem, err := coord.Send(ctx, handoff.SendRequest{
		Type:    handoff.TypeVerify,
		From:    handoff.HandoffNode{Mode: "dev"},
		To:      handoff.HandoffNode{Mode: "test", SessionID: testSess.ID},
		Summary: "auto-approved verify",
		Actor:   "dev",
	})
	if err != nil {
		t.Fatalf("Send autoItem: %v", err)
	}
	if autoItem.Status != handoff.StatusSent {
		t.Fatalf("expected autoItem StatusSent, got %s", autoItem.Status)
	}
	inboxBytes, err := os.ReadFile(filepath.Join(sessDir, testSess.ID+".inbox"))
	if err != nil {
		t.Fatalf("read test inbox: %v", err)
	}
	inboxText := string(inboxBytes)
	if !strings.Contains(inboxText, "--to human") {
		t.Errorf("expected auto-approved envelope to contain autonomous routing (--to human), got:\n%s", inboxText)
	}
	select {
	case wakeup := <-testPushedCh:
		if !strings.Contains(wakeup, autoItem.ID) {
			t.Errorf("expected wakeup push for autoItem %s, got %q", autoItem.ID, wakeup)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for auto-approved PTY push to test session")
	}

	// Manual-approved ticket -> envelope must NOT contain autonomous routing instructions.
	devSock := sessMgr.SocketPath("dev-ag11-paused")
	devPushedCh := startAG11PushServer(t, devSock)
	devSess := &session.Session{
		ID:                "dev-ag11-paused",
		Mode:              "DEV",
		PID:               os.Getpid(),
		Workspace:         ws,
		ControlSocketPath: devSock,
		Paused:            true,
		PauseReason:       "operator pause",
		CreatedAt:         time.Now(),
		UpdatedAt:         time.Now(),
	}
	if err := sessMgr.Save(devSess); err != nil {
		t.Fatalf("save dev session: %v", err)
	}

	manualItem, err := coord.Send(ctx, handoff.SendRequest{
		Type:    handoff.TypeTask,
		From:    handoff.HandoffNode{Mode: "plan"},
		To:      handoff.HandoffNode{Mode: "dev", SessionID: devSess.ID},
		Summary: "manual task to paused dev",
		Actor:   "plan",
	})
	if err != nil {
		t.Fatalf("Send manualItem: %v", err)
	}
	if manualItem.Status != handoff.StatusPendingApproval {
		t.Fatalf("expected manualItem pending_approval, got %s", manualItem.Status)
	}

	// Approve while target session is paused -> inbox written, PTY push held ("session_paused").
	res, err := coord.Approve(ctx, manualItem.ID, "", "human")
	if err != nil {
		t.Fatalf("Approve manualItem: %v", err)
	}
	if res.Pushed || res.PushReason != "session_paused" {
		t.Fatalf("expected push held with reason=session_paused, got Pushed=%v Reason=%q", res.Pushed, res.PushReason)
	}
	devInboxBytes, err := os.ReadFile(res.InboxPath)
	if err != nil {
		t.Fatalf("read dev inbox: %v", err)
	}
	if strings.Contains(string(devInboxBytes), "--to human") {
		t.Errorf("manual-approved envelope should NOT contain autonomous routing instructions")
	}
	// Verify paused session socket actually received NO push message.
	select {
	case unexpected := <-devPushedCh:
		t.Fatalf("expected paused session NOT to receive PTY push, but got %q", unexpected)
	case <-time.After(150 * time.Millisecond):
	}
}

func TestAG11_CircuitBreakerMaxAutoHops(t *testing.T) {
	trust := handoff.TrustPolicy{
		DefaultApproval: "auto",
		MaxAutoHops:     2,
	}
	env := newV2Env(t, []string{"plan", "dev", "test", "review"}, trust)
	ctx := context.Background()

	// Hop 1: auto-approved
	m1, err := env.coord.Send(ctx, handoff.SendRequest{
		Type:    handoff.TypeTask,
		From:    handoff.HandoffNode{Mode: "plan"},
		To:      handoff.HandoffNode{Mode: "dev"},
		Summary: "hop 1",
		Actor:   "plan",
	})
	if err != nil || m1.Status != handoff.StatusSent {
		t.Fatalf("hop 1 expected sent, got status=%s err=%v", m1.Status, err)
	}

	// Hop 2: auto-approved
	m2, err := env.coord.Send(ctx, handoff.SendRequest{
		ThreadID: m1.RootID,
		Type:     handoff.TypeVerify,
		From:     handoff.HandoffNode{Mode: "dev"},
		To:       handoff.HandoffNode{Mode: "test"},
		Summary:  "hop 2",
		Actor:    "dev",
	})
	if err != nil || m2.Status != handoff.StatusSent {
		t.Fatalf("hop 2 expected sent, got status=%s err=%v", m2.Status, err)
	}

	// Hop 3: exceeds MaxAutoHops=2 -> circuit breaker forces pending_approval
	m3, err := env.coord.Send(ctx, handoff.SendRequest{
		ThreadID: m1.RootID,
		Type:     handoff.TypeFix,
		From:     handoff.HandoffNode{Mode: "test"},
		To:       handoff.HandoffNode{Mode: "dev"},
		Summary:  "hop 3 circuit break",
		Actor:    "test",
	})
	if err != nil {
		t.Fatalf("Send hop 3: %v", err)
	}
	if m3.Status != handoff.StatusPendingApproval {
		t.Fatalf("expected circuit breaker to force pending_approval on hop 3, got %s", m3.Status)
	}
	if len(m3.History) == 0 || !strings.Contains(m3.History[0].Note, "auto-approve hop limit reached") {
		t.Errorf("expected hop limit note, got %+v", m3.History)
	}

	// Human approves hop 3 -> resets consecutive auto-approve counter -> hop 4 auto-approves.
	if _, err := env.coord.Approve(ctx, m3.ID, "", "human"); err != nil {
		t.Fatalf("Approve hop 3: %v", err)
	}
	m4, err := env.coord.Send(ctx, handoff.SendRequest{
		ThreadID: m1.RootID,
		Type:     handoff.TypeVerify,
		From:     handoff.HandoffNode{Mode: "dev"},
		To:       handoff.HandoffNode{Mode: "test"},
		Summary:  "hop 4 after human reset",
		Actor:    "dev",
	})
	if err != nil || m4.Status != handoff.StatusSent {
		t.Fatalf("hop 4 expected sent after human approval reset, got status=%s err=%v", m4.Status, err)
	}
}

func TestAG11_ManualScopeLockPreservedAcrossApproveSyncAndClose(t *testing.T) {
	env := newV2Env(t, []string{"plan", "dev", "test", "review"}, handoff.TrustPolicy{DefaultApproval: "manual"})
	ctx := context.Background()

	devSess := &session.Session{
		ID:        "dev-manual-lock-1",
		Mode:      "DEV",
		PID:       os.Getpid(),
		Workspace: env.ws,
	}
	if err := env.sessMgr.Create(devSess); err != nil {
		t.Fatalf("create dev session: %v", err)
	}
	if _, err := env.sessMgr.SetManualScope(devSess.ID, []string{"internal/core/**"}); err != nil {
		t.Fatalf("SetManualScope: %v", err)
	}

	// Send and approve a task with different Targets -> must NOT overwrite ManualScopeLock.
	item, err := env.coord.Send(ctx, handoff.SendRequest{
		Type:    handoff.TypeTask,
		From:    handoff.HandoffNode{Mode: "plan"},
		To:      handoff.HandoffNode{Mode: "dev", SessionID: devSess.ID},
		Summary: "task with different targets",
		Targets: []string{"web/src/**"},
		Actor:   "plan",
	})
	if err != nil {
		t.Fatalf("Send: %v", err)
	}
	if _, err := env.coord.Approve(ctx, item.ID, "", "human"); err != nil {
		t.Fatalf("Approve: %v", err)
	}
	gotAfterApprove, err := env.sessMgr.Get(devSess.ID)
	if err != nil {
		t.Fatalf("Get after Approve: %v", err)
	}
	if !gotAfterApprove.ManualScopeLock || len(gotAfterApprove.AllowedWritePaths) != 1 || gotAfterApprove.AllowedWritePaths[0] != "internal/core/**" {
		t.Fatalf("expected ManualScopeLock paths preserved after Approve, got %+v", gotAfterApprove)
	}

	// Explicit SyncSessionScope -> must NOT overwrite ManualScopeLock.
	if err := env.coord.SyncSessionScope(ctx, "dev", devSess.ID); err != nil {
		t.Fatalf("SyncSessionScope: %v", err)
	}
	gotAfterSync, err := env.sessMgr.Get(devSess.ID)
	if err != nil {
		t.Fatalf("Get after SyncSessionScope: %v", err)
	}
	if !gotAfterSync.ManualScopeLock || len(gotAfterSync.AllowedWritePaths) != 1 || gotAfterSync.AllowedWritePaths[0] != "internal/core/**" {
		t.Fatalf("expected ManualScopeLock paths preserved after SyncSessionScope, got %+v", gotAfterSync)
	}

	// CloseThread -> must NOT clear ManualScopeLock.
	if _, err := env.coord.CloseThread(ctx, item.RootID, "human"); err != nil {
		t.Fatalf("CloseThread: %v", err)
	}
	gotAfterClose, err := env.sessMgr.Get(devSess.ID)
	if err != nil {
		t.Fatalf("Get after CloseThread: %v", err)
	}
	if !gotAfterClose.ManualScopeLock || len(gotAfterClose.AllowedWritePaths) != 1 || gotAfterClose.AllowedWritePaths[0] != "internal/core/**" {
		t.Fatalf("expected ManualScopeLock paths preserved after CloseThread, got %+v", gotAfterClose)
	}
}

func TestAG11_RequireManualIfScopeLockBranching(t *testing.T) {
	baseTrust := handoff.TrustPolicy{
		DefaultApproval: "manual",
		AutoApproveRules: []handoff.AutoApproveRule{
			{From: "plan", To: "dev", Type: handoff.TypeTask},
			{From: "test", To: "dev", Type: handoff.TypeFix},
		},
		RequireManualIfScopeLock: true,
	}
	env := newV2Env(t, []string{"plan", "dev", "test", "review"}, baseTrust)
	ctx := context.Background()

	// RequireManualIfScopeLock=true: task & fix with Targets -> pending_approval
	taskLocked, err := env.coord.Send(ctx, handoff.SendRequest{
		Type:    handoff.TypeTask,
		From:    handoff.HandoffNode{Mode: "plan"},
		To:      handoff.HandoffNode{Mode: "dev"},
		Summary: "scoped task requires manual",
		Targets: []string{"internal/hub/**"},
		Actor:   "plan",
	})
	if err != nil {
		t.Fatalf("Send taskLocked: %v", err)
	}
	if taskLocked.Status != handoff.StatusPendingApproval {
		t.Fatalf("expected pending_approval when RequireManualIfScopeLock=true (task), got %s", taskLocked.Status)
	}

	fixLocked, err := env.coord.Send(ctx, handoff.SendRequest{
		Type:    handoff.TypeFix,
		From:    handoff.HandoffNode{Mode: "test"},
		To:      handoff.HandoffNode{Mode: "dev"},
		Summary: "scoped fix requires manual",
		Targets: []string{"internal/hub/**"},
		Actor:   "test",
	})
	if err != nil {
		t.Fatalf("Send fixLocked: %v", err)
	}
	if fixLocked.Status != handoff.StatusPendingApproval {
		t.Fatalf("expected pending_approval when RequireManualIfScopeLock=true (fix), got %s", fixLocked.Status)
	}

	// Override RequireManualIfScopeLock=false -> both task & fix with Targets auto-approve
	reqFalse := false
	if _, err := handoff.SaveTrustOverride(env.ws, handoff.TrustOverride{
		StrictHITL:      false,
		DefaultApproval: "manual",
		AutoApproveRules: []handoff.AutoApproveRule{
			{From: "plan", To: "dev", Type: handoff.TypeTask},
			{From: "test", To: "dev", Type: handoff.TypeFix},
		},
		RequireManualIfScopeLock: &reqFalse,
	}); err != nil {
		t.Fatalf("SaveTrustOverride: %v", err)
	}

	taskAuto, err := env.coord.Send(ctx, handoff.SendRequest{
		Type:    handoff.TypeTask,
		From:    handoff.HandoffNode{Mode: "plan"},
		To:      handoff.HandoffNode{Mode: "dev"},
		Summary: "scoped task auto-approves",
		Targets: []string{"internal/hub/**"},
		Actor:   "plan",
	})
	if err != nil {
		t.Fatalf("Send taskAuto: %v", err)
	}
	if taskAuto.Status != handoff.StatusSent {
		t.Fatalf("expected StatusSent when RequireManualIfScopeLock=false (task), got %s", taskAuto.Status)
	}

	fixAuto, err := env.coord.Send(ctx, handoff.SendRequest{
		Type:    handoff.TypeFix,
		From:    handoff.HandoffNode{Mode: "test"},
		To:      handoff.HandoffNode{Mode: "dev"},
		Summary: "scoped fix auto-approves",
		Targets: []string{"internal/hub/**"},
		Actor:   "test",
	})
	if err != nil {
		t.Fatalf("Send fixAuto: %v", err)
	}
	if fixAuto.Status != handoff.StatusSent {
		t.Fatalf("expected StatusSent when RequireManualIfScopeLock=false (fix), got %s", fixAuto.Status)
	}
}

func TestAG11_HumanTargetOfflineFallbackAndInbox(t *testing.T) {
	env := newV2Env(t, []string{"plan", "dev", "test", "review"}, handoff.TrustPolicy{DefaultApproval: "auto"})
	ctx := context.Background()

	// 1. human_ack_only (empty comment) must NOT appear in Inbox for the sender mode.
	ackItem, err := env.coord.Send(ctx, handoff.SendRequest{
		Type:    handoff.TypeReview,
		From:    handoff.HandoffNode{Mode: "dev", SessionID: "offline-dev-1"},
		To:      handoff.HandoffNode{Mode: "human"},
		Summary: "ack-only report",
		Actor:   "dev",
	})
	if err != nil {
		t.Fatalf("Send ackItem: %v", err)
	}
	ackRes, err := env.coord.Approve(ctx, ackItem.ID, "", "human")
	if err != nil {
		t.Fatalf("Approve ackItem: %v", err)
	}
	if ackRes.PushReason != "human_ack_only" {
		t.Fatalf("expected human_ack_only, got %+v", ackRes)
	}
	inboxAfterAck, err := env.coord.Inbox(ctx, "dev", "new-dev-sess")
	if err != nil {
		t.Fatalf("Inbox after ack: %v", err)
	}
	if len(inboxAfterAck) != 0 {
		t.Fatalf("expected human_ack_only ticket NOT in dev Inbox, got %+v", inboxAfterAck)
	}

	// 2. Offline sender with non-empty ApproveComment -> Buffered=true, visible in Inbox for new session of same mode.
	askItem, err := env.coord.Send(ctx, handoff.SendRequest{
		Type:    handoff.TypeReview,
		From:    handoff.HandoffNode{Mode: "dev", SessionID: "offline-dev-2"},
		To:      handoff.HandoffNode{Mode: "human"},
		Summary: "need guidance while offline",
		Actor:   "dev",
	})
	if err != nil {
		t.Fatalf("Send askItem: %v", err)
	}
	replyRes, err := env.coord.Approve(ctx, askItem.ID, "Proceed with option A", "human")
	if err != nil {
		t.Fatalf("Approve askItem: %v", err)
	}
	if !replyRes.Buffered || replyRes.Pushed {
		t.Fatalf("expected Buffered=true Pushed=false for offline sender, got %+v", replyRes)
	}

	inboxAfterReply, err := env.coord.Inbox(ctx, "dev", "new-dev-sess")
	if err != nil {
		t.Fatalf("Inbox after reply: %v", err)
	}
	if len(inboxAfterReply) != 1 || inboxAfterReply[0].ID != askItem.ID {
		t.Fatalf("expected operator reply %s in new dev session Inbox, got %+v", askItem.ID, inboxAfterReply)
	}
}

func TestAG11_UserAliasAndDefaultMaxAutoHops(t *testing.T) {
	// MaxAutoHops == 0 -> uses DefaultMaxAutoHops (6)
	env := newV2Env(t, []string{"plan", "dev", "test", "review"}, handoff.TrustPolicy{
		DefaultApproval: "auto",
		MaxAutoHops:     0,
	})
	ctx := context.Background()

	// --to user normalizes to ModeHuman and forces pending_approval
	userItem, err := env.coord.Send(ctx, handoff.SendRequest{
		Type:    handoff.TypeReview,
		From:    handoff.HandoffNode{Mode: "dev"},
		To:      handoff.HandoffNode{Mode: "user"},
		Summary: "alias user target",
		Actor:   "dev",
	})
	if err != nil {
		t.Fatalf("Send --to user: %v", err)
	}
	if userItem.To.Mode != handoff.ModeHuman || userItem.Status != handoff.StatusPendingApproval {
		t.Fatalf("expected To.Mode=%q and pending_approval, got mode=%q status=%s", handoff.ModeHuman, userItem.To.Mode, userItem.Status)
	}

	// DefaultMaxAutoHops (6) hops auto-approve, 7th hop triggers circuit breaker.
	var rootID string
	for hop := 1; hop <= handoff.DefaultMaxAutoHops; hop++ {
		item, err := env.coord.Send(ctx, handoff.SendRequest{
			ThreadID: rootID,
			Type:     handoff.TypeVerify,
			From:     handoff.HandoffNode{Mode: "dev"},
			To:       handoff.HandoffNode{Mode: "test"},
			Summary:  "default max hops check",
			Actor:    "dev",
		})
		if err != nil {
			t.Fatalf("hop %d Send: %v", hop, err)
		}
		if item.Status != handoff.StatusSent {
			t.Fatalf("hop %d expected StatusSent within DefaultMaxAutoHops=%d, got %s", hop, handoff.DefaultMaxAutoHops, item.Status)
		}
		if rootID == "" {
			rootID = item.RootID
		}
	}

	seventh, err := env.coord.Send(ctx, handoff.SendRequest{
		ThreadID: rootID,
		Type:     handoff.TypeVerify,
		From:     handoff.HandoffNode{Mode: "dev"},
		To:       handoff.HandoffNode{Mode: "test"},
		Summary:  "7th hop breaks circuit",
		Actor:    "dev",
	})
	if err != nil {
		t.Fatalf("7th hop Send: %v", err)
	}
	if seventh.Status != handoff.StatusPendingApproval {
		t.Fatalf("expected 7th hop to trigger circuit breaker (pending_approval), got %s", seventh.Status)
	}
}

type failingListThreadStore struct {
	handoff.Store
	failNext bool
}

func (s *failingListThreadStore) ListThread(ctx context.Context, rootID string) ([]handoff.HandoffItem, error) {
	if s.failNext {
		return nil, errors.New("simulated ListThread failure")
	}
	return s.Store.ListThread(ctx, rootID)
}

func TestAG11_CircuitBreakerListThreadErrorFailClosed(t *testing.T) {
	ws := t.TempDir()
	baseStore, err := handoff.NewSQLiteStore(filepath.Join(ws, ".guard", "state.db"))
	if err != nil {
		t.Fatalf("NewSQLiteStore: %v", err)
	}
	t.Cleanup(func() { _ = baseStore.Close() })

	wrappedStore := &failingListThreadStore{Store: baseStore}
	bw, err := handoff.NewMarkdownBoardWriter(filepath.Join(ws, ".guard", "board"))
	if err != nil {
		t.Fatalf("NewMarkdownBoardWriter: %v", err)
	}
	sessMgr := session.NewManager(t.TempDir())
	coord, err := handoff.NewCoordinator(wrappedStore, bw, sessMgr, ws, []string{"plan", "dev", "test"}, handoff.TrustPolicy{
		DefaultApproval: "auto",
		MaxAutoHops:     5,
	})
	if err != nil {
		t.Fatalf("NewCoordinator: %v", err)
	}
	ctx := context.Background()

	// Create initial ticket normally
	m1, err := coord.Send(ctx, handoff.SendRequest{
		Type:    handoff.TypeTask,
		From:    handoff.HandoffNode{Mode: "plan"},
		To:      handoff.HandoffNode{Mode: "dev"},
		Summary: "seed thread",
		Actor:   "plan",
	})
	if err != nil || m1.Status != handoff.StatusSent {
		t.Fatalf("seed Send expected StatusSent, got status=%s err=%v", m1.Status, err)
	}

	// Inject ListThread error -> follow-up in same thread must fail-closed to pending_approval
	wrappedStore.failNext = true
	m2, err := coord.Send(ctx, handoff.SendRequest{
		ThreadID: m1.RootID,
		Type:     handoff.TypeVerify,
		From:     handoff.HandoffNode{Mode: "dev"},
		To:       handoff.HandoffNode{Mode: "test"},
		Summary:  "follow-up under ListThread error",
		Actor:    "dev",
	})
	if err != nil {
		t.Fatalf("Send under ListThread error should not fail request, got err=%v", err)
	}
	if m2.Status != handoff.StatusPendingApproval {
		t.Fatalf("expected Fail-Closed StatusPendingApproval on ListThread error, got %s", m2.Status)
	}
}
