package tui

import (
	tea "github.com/charmbracelet/bubbletea"

	"guard/internal/hub/handoff"
	"guard/internal/hub/session"
)

// StartControlTower launches the Guard TUI Control Tower backed by v2 handoff.Coordinator.
func StartControlTower(cfg ControlTowerConfig) error {
	p := tea.NewProgram(NewControlTower(cfg), tea.WithAltScreen())
	_, err := p.Run()
	return err
}

// Start launches the Guard TUI Control Tower in alternate screen mode.
func Start(sessMgr *session.Manager) error {
	return StartControlTower(ControlTowerConfig{
		SessionManager: sessMgr,
	})
}

// StartWithHandoff launches the Guard TUI Control Tower with explicit legacy handoff manager and workspace root.
func StartWithHandoff(sessMgr *session.Manager, handoffMgr *handoff.Manager, workspaceRoot string) error {
	p := tea.NewProgram(NewModelWithHandoff(sessMgr, handoffMgr, workspaceRoot), tea.WithAltScreen())
	_, err := p.Run()
	return err
}
