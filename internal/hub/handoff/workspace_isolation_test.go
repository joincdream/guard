package handoff_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"guard/internal/hub/handoff"
	"guard/internal/hub/session"
)

func newTestCoordinator(t *testing.T, wsRoot string, sessMgr *session.Manager) handoff.Coordinator {
	t.Helper()
	store, err := handoff.NewSQLiteStore(filepath.Join(wsRoot, ".guard", "state.db"))
	if err != nil {
		t.Fatalf("NewSQLiteStore: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	board, err := handoff.NewMarkdownBoardWriter(filepath.Join(wsRoot, ".guard", "board"))
	if err != nil {
		t.Fatalf("NewMarkdownBoardWriter: %v", err)
	}

	coord, err := handoff.NewCoordinator(store, board, sessMgr, wsRoot, []string{"dev"}, handoff.TrustPolicy{
		DefaultApproval: "manual",
	})
	if err != nil {
		t.Fatalf("NewCoordinator: %v", err)
	}
	return coord
}

func TestCoordinator_Approve_BlocksCrossWorkspaceSessionID(t *testing.T) {
	ctx := context.Background()
	sessDir := t.TempDir()
	sessMgr := session.NewManager(sessDir)

	wsA := t.TempDir()
	wsB := t.TempDir()

	// Active DEV session in workspace B.
	if err := sessMgr.Create(&session.Session{
		ID:        "sess-b-dev",
		Mode:      "DEV",
		PID:       os.Getpid(),
		Workspace: wsB,
	}); err != nil {
		t.Fatalf("Create sess-b-dev: %v", err)
	}

	coordA := newTestCoordinator(t, wsA, sessMgr)

	item, err := coordA.Send(ctx, handoff.SendRequest{
		Type:    handoff.TypeTask,
		From:    handoff.HandoffNode{Mode: "plan"},
		To:      handoff.HandoffNode{Mode: "dev", SessionID: "sess-b-dev"},
		Summary: "Cross-workspace target test",
		Targets: []string{"internal/a/**"},
		Actor:   "plan",
	})
	if err != nil {
		t.Fatalf("Send: %v", err)
	}

	res, err := coordA.Approve(ctx, item.ID, "", "human")
	// Either Approve returns an error or falls back without delivering to sess-b-dev.
	if err == nil {
		if res.SessionID == "sess-b-dev" {
			t.Fatalf("Approve must not deliver to cross-workspace session sess-b-dev: res=%+v", res)
		}
		if res.Pushed {
			t.Fatalf("Approve must not push to cross-workspace session: res=%+v", res)
		}
	}

	// Verify workspace B session state and inbox are completely untouched.
	sessB, getErr := sessMgr.Get("sess-b-dev")
	if getErr != nil {
		t.Fatalf("Get sess-b-dev: %v", getErr)
	}
	if len(sessB.AllowedWritePaths) != 0 || sessB.ActiveHandoffID != "" {
		t.Errorf("sess-b-dev was mutated by workspace A approve: %+v", sessB)
	}
	if _, statErr := os.Stat(filepath.Join(sessDir, "sess-b-dev.inbox")); !os.IsNotExist(statErr) {
		t.Errorf("sess-b-dev.inbox must not be created by workspace A approve, stat err=%v", statErr)
	}
}

func TestCoordinator_ReconcileWorkspaceScopes_IsolatesOtherWorkspace(t *testing.T) {
	ctx := context.Background()
	sessDir := t.TempDir()
	sessMgr := session.NewManager(sessDir)

	wsA := t.TempDir()
	wsB := t.TempDir()

	if err := sessMgr.Create(&session.Session{
		ID:        "sess-a-dev",
		Mode:      "DEV",
		PID:       os.Getpid(),
		Workspace: wsA,
	}); err != nil {
		t.Fatalf("Create sess-a-dev: %v", err)
	}
	if err := sessMgr.Create(&session.Session{
		ID:                "sess-b-dev",
		Mode:              "DEV",
		PID:               os.Getpid(),
		Workspace:         wsB,
		AllowedWritePaths: []string{"keep/b/**"},
		ActiveHandoffID:   "hnd-b-active",
	}); err != nil {
		t.Fatalf("Create sess-b-dev: %v", err)
	}

	coordA := newTestCoordinator(t, wsA, sessMgr)

	item, err := coordA.Send(ctx, handoff.SendRequest{
		Type:    handoff.TypeTask,
		From:    handoff.HandoffNode{Mode: "plan"},
		To:      handoff.HandoffNode{Mode: "dev"},
		Summary: "Workspace A scoped task",
		Targets: []string{"internal/a/**"},
		Actor:   "plan",
	})
	if err != nil {
		t.Fatalf("Send: %v", err)
	}

	res, err := coordA.Approve(ctx, item.ID, "", "human")
	if err != nil {
		t.Fatalf("Approve: %v", err)
	}
	if res.SessionID != "sess-a-dev" {
		t.Fatalf("expected delivery to sess-a-dev, got %q", res.SessionID)
	}

	// Closing thread triggers reconcileWorkspaceScopes in wsA.
	if _, err := coordA.CloseThread(ctx, item.RootID, "human"); err != nil {
		t.Fatalf("CloseThread: %v", err)
	}

	// Workspace A session scope should be cleared after thread close.
	sessA, err := sessMgr.Get("sess-a-dev")
	if err != nil {
		t.Fatalf("Get sess-a-dev: %v", err)
	}
	if len(sessA.AllowedWritePaths) != 0 {
		t.Errorf("expected sess-a-dev AllowedWritePaths cleared on CloseThread, got %v", sessA.AllowedWritePaths)
	}

	// Workspace B session scope and ActiveHandoffID must remain completely intact.
	sessB, err := sessMgr.Get("sess-b-dev")
	if err != nil {
		t.Fatalf("Get sess-b-dev: %v", err)
	}
	if len(sessB.AllowedWritePaths) != 1 || sessB.AllowedWritePaths[0] != "keep/b/**" {
		t.Errorf("sess-b-dev AllowedWritePaths mutated: got %v, want [keep/b/**]", sessB.AllowedWritePaths)
	}
	if sessB.ActiveHandoffID != "hnd-b-active" {
		t.Errorf("sess-b-dev ActiveHandoffID mutated: got %q, want hnd-b-active", sessB.ActiveHandoffID)
	}
}
