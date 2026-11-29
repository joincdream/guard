package tui

import tea "github.com/charmbracelet/bubbletea"

// ControlTower defines the TUI Control Tower contract backed by BubbleTea
// and v2 handoff.Coordinator. Concrete implementations must remain unexported.
type ControlTower interface {
	Init() tea.Cmd
	Update(msg tea.Msg) (tea.Model, tea.Cmd)
	View() string
}

// Compile-time constructor and entrypoint contract locks (verified on go build).
var (
	_ func(ControlTowerConfig) ControlTower = NewControlTower
	_ func(ControlTowerConfig) error        = StartControlTower
)
