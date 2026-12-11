package hook_test

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"guard/internal/adapters/hook"
	"guard/internal/hub/handoff"
	"guard/internal/hub/session"
)

type v3HookOut struct {
	InjectSteps []struct {
		SystemMessage string `json:"systemMessage"`
	} `json:"injectSteps"`
}

// HOK-01: Inbox 기반 최신 sent 주입, deliveredSet 중복 방지, closed 스레드 미주입
func TestV3Hook01_InboxLatestSentInjectDedupeAndClosedIgnored(t *testing.T) {
	ws := t.TempDir()
	sessDir := t.TempDir()
	mgr := session.NewManager(sessDir)

	store, err := handoff.NewSQLiteStore(filepath.Join(ws, ".guard", "state.db"))
	if err != nil {
		t.Fatalf("NewSQLiteStore: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	board, err := handoff.NewMarkdownBoardWriter(filepath.Join(ws, ".guard", "board"))
	if err != nil {
		t.Fatalf("NewMarkdownBoardWriter: %v", err)
	}
	coord, err := handoff.NewCoordinator(store, board, mgr, ws, []string{"plan", "dev", "test", "all"}, handoff.TrustPolicy{})
	if err != nil {
		t.Fatalf("NewCoordinator: %v", err)
	}

	t.Setenv("GUARD_SESSION_ID", "sess-dev-hok")
	t.Setenv("AGENT_MODE", "DEV")
	if err := mgr.Create(&session.Session{ID: "sess-dev-hok", Mode: "DEV", PID: os.Getpid(), Workspace: ws}); err != nil {
		t.Fatalf("Create session: %v", err)
	}

	ctx := context.Background()
	// 1) open 스레드 최신 sent 메시지 (주입 대상)
	mOpen, err := coord.Send(ctx, handoff.SendRequest{
		Type: handoff.TypeTask, From: handoff.HandoffNode{Mode: "plan"},
		To: handoff.HandoffNode{Mode: "dev"}, Summary: "open task for hook",
	})
	if err != nil {
		t.Fatalf("Send mOpen: %v", err)
	}
	if _, err := coord.Approve(ctx, mOpen.ID, "", "human"); err != nil {
		t.Fatalf("Approve mOpen: %v", err)
	}

	// 2) closed 스레드 sent 메시지 (미주입 대상)
	mClosed, err := coord.Send(ctx, handoff.SendRequest{
		Type: handoff.TypeTask, From: handoff.HandoffNode{Mode: "plan"},
		To: handoff.HandoffNode{Mode: "dev"}, Summary: "closed task ignored",
	})
	if err != nil {
		t.Fatalf("Send mClosed: %v", err)
	}
	if _, err := coord.Approve(ctx, mClosed.ID, "", "human"); err != nil {
		t.Fatalf("Approve mClosed: %v", err)
	}
	if _, err := coord.CloseThread(ctx, mClosed.RootID, "human"); err != nil {
		t.Fatalf("CloseThread mClosed: %v", err)
	}

	// 1회차 PreInvocation -> mOpen만 1건 주입, mClosed 미주입
	var out1, err1 bytes.Buffer
	h1 := hook.NewHandler(mgr, ws, &out1, &err1)
	if err := h1.HandleEvent("PreInvocation", strings.NewReader(`{"sessionId":"sess-dev-hok"}`)); err != nil {
		t.Fatalf("1st PreInvocation: %v", err)
	}
	var parsed1 v3HookOut
	if err := json.Unmarshal(out1.Bytes(), &parsed1); err != nil {
		t.Fatalf("unmarshal out1 %q: %v", out1.String(), err)
	}
	if len(parsed1.InjectSteps) != 1 || !strings.Contains(parsed1.InjectSteps[0].SystemMessage, mOpen.ID) {
		t.Fatalf("HOK-01 expected only mOpen(%s) injected, got %+v", mOpen.ID, parsed1.InjectSteps)
	}
	if strings.Contains(parsed1.InjectSteps[0].SystemMessage, mClosed.ID) {
		t.Errorf("HOK-01 closed thread message %s must NOT be injected", mClosed.ID)
	}

	// 2회차 PreInvocation -> deliveredSet 중복 방지 (0건)
	var out2, err2 bytes.Buffer
	h2 := hook.NewHandler(mgr, ws, &out2, &err2)
	if err := h2.HandleEvent("PreInvocation", strings.NewReader(`{"sessionId":"sess-dev-hok"}`)); err != nil {
		t.Fatalf("2nd PreInvocation: %v", err)
	}
	if strings.TrimSpace(out2.String()) != "" {
		var parsed2 v3HookOut
		if err := json.Unmarshal(out2.Bytes(), &parsed2); err != nil {
			t.Fatalf("unmarshal out2 %q: %v", out2.String(), err)
		}
		if len(parsed2.InjectSteps) != 0 {
			t.Errorf("HOK-01 duplicate injection occurred on 2nd PreInvocation: %+v", parsed2.InjectSteps)
		}
	}
}
