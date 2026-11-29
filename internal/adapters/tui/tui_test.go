package tui_test

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"guard/internal/adapters/tui"
	"guard/internal/hub/handoff"
	"guard/internal/hub/session"
)

func newTUIHandoffFixture(t *testing.T) (string, *session.Manager, handoff.Coordinator) {
	t.Helper()
	ws := t.TempDir()
	store, err := handoff.NewSQLiteStore(filepath.Join(ws, ".guard", "state.db"))
	if err != nil {
		t.Fatalf("NewSQLiteStore: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	board, err := handoff.NewMarkdownBoardWriter(filepath.Join(ws, ".guard", "board"))
	if err != nil {
		t.Fatalf("NewMarkdownBoardWriter: %v", err)
	}
	sessMgr := session.NewManager(filepath.Join(t.TempDir(), "sessions"))
	coord, err := handoff.NewCoordinator(store, board, sessMgr, ws, []string{"plan", "dev", "test", "all"}, handoff.TrustPolicy{})
	if err != nil {
		t.Fatalf("NewCoordinator: %v", err)
	}
	return ws, sessMgr, coord
}

func dispatchKey(m tea.Model, msg tea.KeyMsg) tea.Model {
	updated, cmd := m.Update(msg)
	if cmd != nil {
		if nextMsg := cmd(); nextMsg != nil {
			updated, _ = updated.Update(nextMsg)
		}
	}
	return updated
}

func TestControlTower_ModeSwitchResetAndModals(t *testing.T) {
	dir := t.TempDir()
	ws := "/home/user/project/guard"
	mgr := session.NewManager(dir)

	if err := mgr.Create(&session.Session{
		ID:        "sess-tui-1",
		Mode:      "DEV",
		PID:       os.Getpid(),
		Workspace: ws,
	}); err != nil {
		t.Fatalf("Create session: %v", err)
	}
	_, _ = mgr.AppendEvent("sess-tui-1", session.Event{
		Timestamp: time.Now(),
		Decision:  "deny",
		Tool:      "read_file",
		Target:    "internal/core/evaluator_test.go",
		Reason:    "[POLICY VIOLATION] DEV blocked",
	})

	var m tea.Model = tui.NewControlTower(tui.ControlTowerConfig{
		SessionManager: mgr,
		WorkspaceRoot:  ws,
	})

	// Verify initial main View renders session and event
	view := m.View()
	if !strings.Contains(view, "GUARD CONTROL TOWER") || !strings.Contains(view, "sess-tui") || !strings.Contains(view, "evaluator_test.go") {
		t.Fatalf("unexpected initial view:\n%s", view)
	}

	// Press 't' -> TEST, 'p' -> PLAN, 'a' -> ALL, 'd' -> DEV
	for _, tc := range []struct {
		key  rune
		want string
	}{
		{'t', "TEST"},
		{'p', "PLAN"},
		{'a', "ALL"},
		{'d', "DEV"},
	} {
		m = dispatchKey(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{tc.key}})
		s, err := mgr.Get("sess-tui-1")
		if err != nil || s.Mode != tc.want {
			t.Errorf("after pressing %q expected mode %q, got %+v (err=%v)", tc.key, tc.want, s, err)
		}
	}

	// Press 'c' to reset violation count
	m = dispatchKey(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'c'}})
	sess, err := mgr.Get("sess-tui-1")
	if err != nil || sess.ViolationCount != 0 {
		t.Errorf("expected ViolationCount 0 after pressing 'c', got %d (err=%v)", sess.ViolationCount, err)
	}

	// Press Space to open full event log modal
	m = dispatchKey(m, tea.KeyMsg{Type: tea.KeySpace})
	modalView := m.View()
	if !strings.Contains(modalView, "전체 이벤트 로그") {
		t.Errorf("expected full event log modal title in view, got:\n%s", modalView)
	}

	// Press Esc to close modal
	m = dispatchKey(m, tea.KeyMsg{Type: tea.KeyEsc})
	if strings.Contains(m.View(), "전체 이벤트 로그") {
		t.Errorf("expected full event log modal closed after Esc")
	}

	// Press '?' to open help overlay
	m = dispatchKey(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'?'}})
	if !strings.Contains(m.View(), "도움말") {
		t.Errorf("expected help overlay view after '?'")
	}
}

func TestControlTower_V2ApprovalModalAutoPopupAndApproveDelivered(t *testing.T) {
	ws, sessMgr, coord := newTUIHandoffFixture(t)
	ctx := context.Background()

	if err := sessMgr.Create(&session.Session{
		ID:        "sess-dev-tui",
		Mode:      "DEV",
		PID:       os.Getpid(),
		Workspace: ws,
	}); err != nil {
		t.Fatalf("Create DEV session: %v", err)
	}

	item, err := coord.Send(ctx, handoff.SendRequest{
		Type:    handoff.TypeFix,
		From:    handoff.HandoffNode{Mode: "test"},
		To:      handoff.HandoffNode{Mode: "dev"},
		Summary: "TUI v2 승인 모달 전달 검증",
		Targets: []string{"pkg/a.go"},
	})
	if err != nil {
		t.Fatalf("Send: %v", err)
	}
	if item.Status != handoff.StatusPendingApproval {
		t.Fatalf("expected pending_approval, got %q", item.Status)
	}

	var m tea.Model = tui.NewControlTower(tui.ControlTowerConfig{
		SessionManager: sessMgr,
		Coordinator:    coord,
		WorkspaceRoot:  ws,
	})

	// pending_approval 티켓 존재 시 승인 모달 자동 팝업 확인
	view := m.View()
	if !strings.Contains(view, item.ID) || !strings.Contains(view, "TUI v2 승인 모달 전달 검증") {
		t.Fatalf("expected approval modal auto-popup with ticket ID & summary, got:\n%s", view)
	}

	// [Enter] 승인 -> Coordinator.Approve -> delivered + Scope Lock
	m = dispatchKey(m, tea.KeyMsg{Type: tea.KeyEnter})

	got, err := coord.Get(ctx, item.ID)
	if err != nil {
		t.Fatalf("coord.Get: %v", err)
	}
	if got.Status != handoff.StatusDelivered {
		t.Fatalf("after [Enter] approve with active session: want delivered, got %q", got.Status)
	}
	sess, err := sessMgr.Get("sess-dev-tui")
	if err != nil {
		t.Fatalf("sessMgr.Get: %v", err)
	}
	if !reflect.DeepEqual(sess.AllowedWritePaths, []string{"pkg/a.go"}) {
		t.Errorf("expected Scope Lock [pkg/a.go], got %v", sess.AllowedWritePaths)
	}
}

func TestControlTower_V2ApprovalModalApproveQueuedOffline(t *testing.T) {
	ws, sessMgr, coord := newTUIHandoffFixture(t)
	ctx := context.Background()

	// 활성 TEST 세션 없음 -> 승인 시 queued 전이
	item, err := coord.Send(ctx, handoff.SendRequest{
		Type:    handoff.TypeVerify,
		From:    handoff.HandoffNode{Mode: "dev"},
		To:      handoff.HandoffNode{Mode: "test"},
		Summary: "오프라인 큐 승인 테스트",
	})
	if err != nil {
		t.Fatalf("Send: %v", err)
	}

	var m tea.Model = tui.NewControlTower(tui.ControlTowerConfig{
		SessionManager: sessMgr,
		Coordinator:    coord,
		WorkspaceRoot:  ws,
	})
	m = dispatchKey(m, tea.KeyMsg{Type: tea.KeyEnter})

	got, err := coord.Get(ctx, item.ID)
	if err != nil {
		t.Fatalf("coord.Get: %v", err)
	}
	if got.Status != handoff.StatusQueued {
		t.Fatalf("after [Enter] approve without active session: want queued, got %q", got.Status)
	}
}

func TestControlTower_V2ApprovalModalRejectWithXAndC(t *testing.T) {
	for _, key := range []rune{'x', 'c'} {
		t.Run("reject_key_"+string(key), func(t *testing.T) {
			ws, sessMgr, coord := newTUIHandoffFixture(t)
			ctx := context.Background()

			item, err := coord.Send(ctx, handoff.SendRequest{
				Type:    handoff.TypeTask,
				From:    handoff.HandoffNode{Mode: "plan"},
				To:      handoff.HandoffNode{Mode: "dev"},
				Summary: "반려 테스트 " + string(key),
			})
			if err != nil {
				t.Fatalf("Send: %v", err)
			}

			var m tea.Model = tui.NewControlTower(tui.ControlTowerConfig{
				SessionManager: sessMgr,
				Coordinator:    coord,
				WorkspaceRoot:  ws,
			})
			m = dispatchKey(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{key}})

			got, err := coord.Get(ctx, item.ID)
			if err != nil {
				t.Fatalf("coord.Get: %v", err)
			}
			if got.Status != handoff.StatusRejected {
				t.Fatalf("after pressing %q: want rejected, got %q", key, got.Status)
			}
		})
	}
}

func TestControlTower_V2NoModalForNonPendingTickets(t *testing.T) {
	ws, sessMgr, coord := newTUIHandoffFixture(t)
	ctx := context.Background()

	item, err := coord.Send(ctx, handoff.SendRequest{
		Type:    handoff.TypeVerify,
		From:    handoff.HandoffNode{Mode: "dev"},
		To:      handoff.HandoffNode{Mode: "test"},
		Summary: "이미 승인된 티켓",
	})
	if err != nil {
		t.Fatalf("Send: %v", err)
	}
	if _, err := coord.Approve(ctx, item.ID, "user"); err != nil {
		t.Fatalf("Approve: %v", err)
	}

	var m tea.Model = tui.NewControlTower(tui.ControlTowerConfig{
		SessionManager: sessMgr,
		Coordinator:    coord,
		WorkspaceRoot:  ws,
	})
	m = dispatchKey(m, tea.KeyMsg{Type: tea.KeyEnter})

	got, err := coord.Get(ctx, item.ID)
	if err != nil {
		t.Fatalf("coord.Get: %v", err)
	}
	if got.Status != handoff.StatusQueued {
		t.Errorf("non-pending ticket must remain queued, got %q", got.Status)
	}
}
