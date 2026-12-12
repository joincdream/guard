package tui

import (
	"context"
	"time"

	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"

	"guard/internal/hub/handoff"
	"guard/internal/hub/session"
	"guard/internal/i18n"
)

const pollInterval = 500 * time.Millisecond

type toastState struct {
	text  string
	isErr bool
	until time.Time
}

func (t *toastState) set(msg string, isErr bool) {
	t.text = msg
	t.isErr = isErr
	t.until = time.Now().Add(2500 * time.Millisecond)
}

func (t *toastState) clearIfExpired(now time.Time) {
	if t.text != "" && !t.until.IsZero() && now.After(t.until) {
		t.text = ""
	}
}

type tickMsg time.Time

// controlTower is the unexported BubbleTea implementation of the ControlTower contract.
type controlTower struct {
	sessMgr       *session.Manager
	coord         handoff.Coordinator
	handoffMgr    *handoff.Manager
	workspaceRoot string
	sessions      []*session.Session
	cursor        int
	selectedID    string

	width  int
	height int
	now    time.Time

	toast toastState

	showModal bool
	showHelp  bool
	viewport  viewport.Model

	handoffs          []handoff.HandoffItem
	activeHandoff     *handoff.HandoffItem
	handoffMode       HandoffViewMode
	showHandoffQueue  bool
	refViewerTitle    string
	refIndex          int
	dismissedHandoffs map[string]bool
}

var _ ControlTower = controlTower{}

// NewControlTower initializes the TUI Control Tower backed by v2 handoff.Coordinator.
func NewControlTower(cfg ControlTowerConfig) ControlTower {
	sessMgr := cfg.SessionManager
	if sessMgr == nil {
		sessMgr = session.NewManager("")
	}
	vp := viewport.New(80, 20)
	m := controlTower{
		sessMgr:           sessMgr,
		coord:             cfg.Coordinator,
		workspaceRoot:     cfg.WorkspaceRoot,
		width:             100,
		height:            30,
		now:               time.Now(),
		viewport:          vp,
		dismissedHandoffs: make(map[string]bool),
	}
	m.reloadSessions()
	m.reloadHandoffs()
	return m
}

// NewModel initializes a ControlTower with default session manager support.
func NewModel(sessMgr *session.Manager) ControlTower {
	return NewControlTower(ControlTowerConfig{
		SessionManager: sessMgr,
	})
}

// NewModelWithHandoff initializes a ControlTower backed by a legacy v1 handoff.Manager.
func NewModelWithHandoff(sessMgr *session.Manager, handoffMgr *handoff.Manager, workspaceRoot string) ControlTower {
	if sessMgr == nil {
		sessMgr = session.NewManager("")
	}
	if handoffMgr == nil {
		if mgr, err := handoff.NewManager("", sessMgr.Dir()); err == nil {
			handoffMgr = mgr
		}
	}
	vp := viewport.New(80, 20)
	m := controlTower{
		sessMgr:           sessMgr,
		handoffMgr:        handoffMgr,
		workspaceRoot:     workspaceRoot,
		width:             100,
		height:            30,
		now:               time.Now(),
		viewport:          vp,
		dismissedHandoffs: make(map[string]bool),
	}
	m.reloadSessions()
	m.reloadHandoffs()
	return m
}

// Init starts the 0.5-second polling ticker.
func (m controlTower) Init() tea.Cmd {
	return tickCmd()
}

func tickCmd() tea.Cmd {
	return tea.Tick(pollInterval, func(t time.Time) tea.Msg {
		return tickMsg(t)
	})
}

func (m *controlTower) selectedSession() *session.Session {
	if len(m.sessions) == 0 || m.cursor < 0 || m.cursor >= len(m.sessions) {
		return nil
	}
	return m.sessions[m.cursor]
}

func (m *controlTower) reloadSessions() {
	list, _, err := m.sessMgr.CleanAndListByWorkspace(m.workspaceRoot)
	if err != nil {
		m.setToast(i18n.T("tui.toast.load_failed", err.Error()), true)
		return
	}
	m.sessions = list

	if len(m.sessions) == 0 {
		m.cursor = 0
		m.selectedID = ""
		return
	}

	if m.selectedID != "" {
		for i, s := range m.sessions {
			if s.ID == m.selectedID {
				m.cursor = i
				return
			}
		}
	}

	if m.cursor >= len(m.sessions) {
		m.cursor = len(m.sessions) - 1
	}
	if m.cursor < 0 {
		m.cursor = 0
	}
	m.selectedID = m.sessions[m.cursor].ID
}

func (m *controlTower) reloadHandoffs() {
	var (
		items []handoff.HandoffItem
		err   error
	)
	switch {
	case m.coord != nil:
		items, err = m.coord.List(context.Background(), handoff.ListFilter{})
	case m.handoffMgr != nil:
		items, err = m.handoffMgr.List(handoff.ListFilter{})
	default:
		return
	}
	if err != nil {
		m.setToast(i18n.T("tui.handoff.toast.load_failed", err.Error()), true)
		return
	}
	m.handoffs = items

	// Find the oldest ticket awaiting human approval (v2 pending_approval or v1 pending).
	var nextPending *handoff.HandoffItem
	for i := range items {
		isPending := items[i].Status == handoff.StatusPendingApproval || items[i].Status == handoff.StatusPending
		if isPending && !m.dismissedHandoffs[items[i].ID] {
			cp := items[i]
			nextPending = &cp
			break
		}
	}

	if nextPending == nil {
		m.activeHandoff = nil
		if m.handoffMode != HandoffViewNone {
			m.handoffMode = HandoffViewNone
		}
		return
	}

	m.activeHandoff = nextPending
	if !m.showHelp && !m.showModal && m.handoffMode == HandoffViewNone {
		m.handoffMode = HandoffViewSummary
	}
}

func (m *controlTower) setToast(msg string, isErr bool) {
	m.toast.set(msg, isErr)
}

func (m *controlTower) syncViewportSize() {
	w := m.width - 6
	if w < 30 {
		w = 30
	}
	h := m.height - 8
	if h < 8 {
		h = 8
	}
	m.viewport.Width = w
	m.viewport.Height = h
}
