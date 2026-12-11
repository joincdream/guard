package e2e_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"testing"

	"guard/internal/hub/handoff"
	"guard/internal/hub/session"
)

func newIsolatedHandoffManager(t *testing.T) (*handoff.Manager, string, string) {
	t.Helper()
	tmp := t.TempDir()
	handoffDir := filepath.Join(tmp, "handoff")
	sessionDir := filepath.Join(tmp, "sessions")
	mgr, err := handoff.NewManager(handoffDir, sessionDir)
	if err != nil {
		t.Fatalf("NewManager failed: %v", err)
	}
	return mgr, handoffDir, sessionDir
}

func newIsolatedV3Coordinator(t *testing.T) (handoff.Coordinator, *session.Manager, string, string) {
	t.Helper()
	ws := t.TempDir()
	sessionDir := t.TempDir()
	sessMgr := session.NewManager(sessionDir)

	store, err := handoff.NewSQLiteStore(filepath.Join(ws, ".guard", "state.db"))
	if err != nil {
		t.Fatalf("NewSQLiteStore: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	board, err := handoff.NewMarkdownBoardWriter(filepath.Join(ws, ".guard", "board"))
	if err != nil {
		t.Fatalf("NewMarkdownBoardWriter: %v", err)
	}
	coord, err := handoff.NewCoordinator(store, board, sessMgr, ws, []string{"plan", "dev", "test", "all"}, handoff.TrustPolicy{})
	if err != nil {
		t.Fatalf("NewCoordinator: %v", err)
	}
	return coord, sessMgr, ws, sessionDir
}

// TC-STATE-01: v3 3-상태 정상 생명주기 전이 및 ID/타임스탬프 계약
func TestHandoffState01_LifecycleAndIDTimestamp(t *testing.T) {
	coord, _, _, _ := newIsolatedV3Coordinator(t)
	ctx := context.Background()

	sent, err := coord.Send(ctx, handoff.SendRequest{
		Type:    handoff.TypeFix,
		From:    handoff.HandoffNode{Mode: handoff.ModeTest},
		To:      handoff.HandoffNode{Mode: handoff.ModeDev},
		Summary: "결함 수정",
	})
	if err != nil {
		t.Fatalf("Send failed: %v", err)
	}

	idPattern := regexp.MustCompile(`^hnd-\d{8}-[0-9a-f]{8}$`)
	if !idPattern.MatchString(sent.ID) {
		t.Fatalf("generated ID %q does not match contract regex %q", sent.ID, idPattern.String())
	}
	if sent.Status != handoff.StatusPendingApproval {
		t.Fatalf("expected initial status %q, got %q", handoff.StatusPendingApproval, sent.Status)
	}
	if sent.CreatedAt.IsZero() {
		t.Fatalf("expected non-zero CreatedAt")
	}

	appr, err := coord.Approve(ctx, sent.ID, "", "human")
	if err != nil {
		t.Fatalf("Approve failed: %v", err)
	}
	if appr.Item.Status != handoff.StatusSent {
		t.Fatalf("expected %q after Approve, got %q", handoff.StatusSent, appr.Item.Status)
	}
}

// TC-STATE-03: v3 금지 상태 전이 거부
func TestHandoffState03_InvalidTransitions(t *testing.T) {
	coord, _, _, _ := newIsolatedV3Coordinator(t)
	ctx := context.Background()

	m1, err := coord.Send(ctx, handoff.SendRequest{
		Type: handoff.TypeTask, From: handoff.HandoffNode{Mode: "plan"},
		To: handoff.HandoffNode{Mode: "dev"}, Summary: "approve once",
	})
	if err != nil {
		t.Fatalf("Send m1: %v", err)
	}
	if _, err := coord.Approve(ctx, m1.ID, "", "human"); err != nil {
		t.Fatalf("Approve m1: %v", err)
	}
	if _, err := coord.Approve(ctx, m1.ID, "", "human"); !errors.Is(err, handoff.ErrInvalidTransition) {
		t.Errorf("re-approve sent: want ErrInvalidTransition, got %v", err)
	}
	if _, err := coord.Reject(ctx, m1.ID, "late", "human"); !errors.Is(err, handoff.ErrInvalidTransition) {
		t.Errorf("reject sent: want ErrInvalidTransition, got %v", err)
	}

	m2, _ := coord.Send(ctx, handoff.SendRequest{
		Type: handoff.TypeTask, From: handoff.HandoffNode{Mode: "plan"},
		To: handoff.HandoffNode{Mode: "dev"}, Summary: "reject once",
	})
	if _, err := coord.Reject(ctx, m2.ID, "nope", "human"); err != nil {
		t.Fatalf("Reject m2: %v", err)
	}
	if _, err := coord.Approve(ctx, m2.ID, "", "human"); !errors.Is(err, handoff.ErrInvalidTransition) {
		t.Errorf("approve rejected: want ErrInvalidTransition, got %v", err)
	}
}

// TC-STATE-05: 동시 Approve 경합 시 정확히 1건만 성공
func TestHandoffState05_ConcurrencyApprove(t *testing.T) {
	coord, _, _, _ := newIsolatedV3Coordinator(t)
	ctx := context.Background()

	m, err := coord.Send(ctx, handoff.SendRequest{
		Type: handoff.TypeTask, From: handoff.HandoffNode{Mode: "plan"},
		To: handoff.HandoffNode{Mode: "dev"}, Summary: "concurrent approve",
	})
	if err != nil {
		t.Fatalf("Send: %v", err)
	}

	const workers = 8
	var wg sync.WaitGroup
	var mu sync.Mutex
	successCount := 0
	startCh := make(chan struct{})
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-startCh
			if _, err := coord.Approve(ctx, m.ID, "", fmt.Sprintf("human-%d", idx)); err == nil {
				mu.Lock()
				successCount++
				mu.Unlock()
			}
		}(i)
	}
	close(startCh)
	wg.Wait()

	if successCount != 1 {
		t.Fatalf("expected exactly 1 successful approve, got %d", successCount)
	}
	got, err := coord.Get(ctx, m.ID)
	if err != nil || got.Status != handoff.StatusSent {
		t.Fatalf("final state want sent, got %+v err=%v", got, err)
	}
}

// TC-STATE-06: 스레드 삭제 후 잔여 데이터 정합성
func TestHandoffState06_ThreadDeletionIntegrity(t *testing.T) {
	coord, _, ws, _ := newIsolatedV3Coordinator(t)
	ctx := context.Background()

	var ids []string
	for i := 0; i < 3; i++ {
		it, err := coord.Send(ctx, handoff.SendRequest{
			Type: handoff.TypeTask, From: handoff.HandoffNode{Mode: "plan"},
			To: handoff.HandoffNode{Mode: "dev"}, Summary: fmt.Sprintf("thread-%d", i),
		})
		if err != nil {
			t.Fatalf("Send %d: %v", i, err)
		}
		if _, err := coord.Approve(ctx, it.ID, "", "human"); err != nil {
			t.Fatalf("Approve %d: %v", i, err)
		}
		ids = append(ids, it.ID)
	}

	if err := coord.DeleteThread(ctx, ids[0]); err != nil {
		t.Fatalf("DeleteThread(ids[0]): %v", err)
	}
	if _, err := os.Stat(filepath.Join(ws, ".guard", "board", ids[0]+".md")); !os.IsNotExist(err) {
		t.Errorf("expected board file for deleted thread to be removed, err=%v", err)
	}
	remaining, err := coord.List(ctx, handoff.ListFilter{})
	if err != nil || len(remaining) != 2 {
		t.Fatalf("expected 2 remaining items, got %d (err=%v)", len(remaining), err)
	}
}
