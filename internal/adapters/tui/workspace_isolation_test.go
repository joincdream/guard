package tui_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"guard/internal/adapters/tui"
	"guard/internal/hub/handoff"
	"guard/internal/hub/session"
)

func TestControlTower_IsolatesSessionsByWorkspace(t *testing.T) {
	sessMgr := session.NewManager(t.TempDir())
	wsA := t.TempDir()
	wsB := t.TempDir()

	for _, s := range []*session.Session{
		{ID: "tuia1111", Mode: "DEV", PID: os.Getpid(), Workspace: wsA},
		{ID: "tuib2222", Mode: "DEV", PID: os.Getpid(), Workspace: wsB},
	} {
		if err := sessMgr.Create(s); err != nil {
			t.Fatalf("Create %s: %v", s.ID, err)
		}
	}

	store, err := handoff.NewSQLiteStore(filepath.Join(wsA, ".guard", "state.db"))
	if err != nil {
		t.Fatalf("NewSQLiteStore: %v", err)
	}
	defer func() { _ = store.Close() }()

	board, err := handoff.NewMarkdownBoardWriter(filepath.Join(wsA, ".guard", "board"))
	if err != nil {
		t.Fatalf("NewMarkdownBoardWriter: %v", err)
	}
	coord, err := handoff.NewCoordinator(store, board, sessMgr, wsA, []string{"dev"}, handoff.TrustPolicy{
		DefaultApproval: "manual",
	})
	if err != nil {
		t.Fatalf("NewCoordinator: %v", err)
	}

	ct := tui.NewControlTower(tui.ControlTowerConfig{
		SessionManager: sessMgr,
		Coordinator:    coord,
		WorkspaceRoot:  wsA,
	})
	m, _ := ct.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	view := m.View()

	if !strings.Contains(view, "tuia1111") {
		t.Errorf("expected TUI view for wsA to contain tuia1111, got:\n%s", view)
	}
	if strings.Contains(view, "tuib2222") {
		t.Errorf("expected TUI view for wsA to exclude other-workspace session tuib2222, got:\n%s", view)
	}
}
