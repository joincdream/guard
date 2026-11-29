package tui

import (
	"guard/internal/hub/handoff"
	"guard/internal/hub/session"
)

// HandoffViewMode classifies the active handoff overlay in the TUI Control Tower.
type HandoffViewMode int

const (
	HandoffViewNone HandoffViewMode = iota
	HandoffViewSummary
	HandoffViewRefViewer
	HandoffViewDetail
)

// ControlTowerConfig defines the dependency contract injected into the TUI Control Tower.
type ControlTowerConfig struct {
	SessionManager *session.Manager
	Coordinator    handoff.Coordinator
	WorkspaceRoot  string
}
