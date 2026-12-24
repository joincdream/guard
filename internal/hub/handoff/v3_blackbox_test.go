package handoff_test

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"guard/internal/hub/handoff"
)

// =============================================================================
// HUB-ST-01 ~ HUB-ST-03 & HUB-TH-01 ~ HUB-TH-04
// =============================================================================

func TestV3Hub01_ThreeStateAndThreadAttribution(t *testing.T) {
	env := newV2Env(t, nil, handoff.TrustPolicy{})
	ctx := context.Background()

	// HUB-TH-01: 신규 스레드 생성
	root, err := env.coord.Send(ctx, handoff.SendRequest{
		Type:    handoff.TypeTask,
		From:    handoff.HandoffNode{Mode: "plan"},
		To:      handoff.HandoffNode{Mode: "dev"},
		Summary: "루트 스레드",
		Actor:   "plan",
	})
	if err != nil {
		t.Fatalf("Send root failed: %v", err)
	}
	if root.RootID != root.ID || root.Status != handoff.StatusPendingApproval {
		t.Fatalf("unexpected root: %+v", root)
	}
	ts, err := env.coord.GetThreadState(ctx, root.ID)
	if err != nil {
		t.Fatalf("GetThreadState(root) failed: %v", err)
	}
	if ts.Status != handoff.ThreadOpen || ts.Subject != "루트 스레드" {
		t.Errorf("unexpected initial thread state: %+v", ts)
	}

	// HUB-ST-01 & HUB-ST-03: 오프라인 승인 즉시 sent
	res, err := env.coord.Approve(ctx, root.ID, "", "human")
	if err != nil {
		t.Fatalf("Approve(root) failed: %v", err)
	}
	if res.Item.Status != handoff.StatusSent || res.ScopeLocked {
		t.Errorf("offline approve: want sent & ScopeLocked=false, got %+v", res)
	}
	if len(res.Item.History) < 2 {
		t.Errorf("expected audit history >= 2, got %d", len(res.Item.History))
	}

	// HUB-ST-02: sent 재승인/반려 거부
	if _, err := env.coord.Approve(ctx, root.ID, "", "human"); !errors.Is(err, handoff.ErrInvalidTransition) {
		t.Errorf("re-approve sent: want ErrInvalidTransition, got %v", err)
	}
	if _, err := env.coord.Reject(ctx, root.ID, "late", "human"); !errors.Is(err, handoff.ErrInvalidTransition) {
		t.Errorf("reject sent: want ErrInvalidTransition, got %v", err)
	}

	// HUB-TH-02: ThreadID와 ParentID 동시 전달 시 ThreadID 우선
	otherRoot, err := env.coord.Send(ctx, handoff.SendRequest{
		Type:    handoff.TypeTask,
		From:    handoff.HandoffNode{Mode: "plan"},
		To:      handoff.HandoffNode{Mode: "dev"},
		Summary: "다른 스레드",
		Actor:   "plan",
	})
	if err != nil {
		t.Fatalf("Send otherRoot: %v", err)
	}
	mThreadPref, err := env.coord.Send(ctx, handoff.SendRequest{
		ThreadID: root.ID,
		ParentID: otherRoot.ID,
		Type:     handoff.TypeVerify,
		From:     handoff.HandoffNode{Mode: "dev"},
		To:       handoff.HandoffNode{Mode: "test"},
		Summary:  "ThreadID 우선 메시지",
		Actor:    "dev",
	})
	if err != nil {
		t.Fatalf("Send with ThreadID+ParentID: %v", err)
	}
	if mThreadPref.RootID != root.ID {
		t.Errorf("ThreadID precedence failed: got RootID=%q, want %q", mThreadPref.RootID, root.ID)
	}

	// HUB-TH-03: 미존재 ThreadID 거부 (암묵 생성 금지)
	if _, err := env.coord.Send(ctx, handoff.SendRequest{
		ThreadID: "hnd-20261205-deadbeef",
		Type:     handoff.TypeTask,
		From:     handoff.HandoffNode{Mode: "plan"},
		To:       handoff.HandoffNode{Mode: "dev"},
		Summary:  "미존재 스레드",
	}); !errors.Is(err, handoff.ErrNotFound) {
		t.Errorf("non-existent ThreadID: want ErrNotFound, got %v", err)
	}

	// HUB-TH-04: ParentID 하위 호환 귀속
	mParentAlias, err := env.coord.Send(ctx, handoff.SendRequest{
		ParentID: mThreadPref.ID,
		Type:     handoff.TypeFix,
		From:     handoff.HandoffNode{Mode: "test"},
		To:       handoff.HandoffNode{Mode: "dev"},
		Summary:  "ParentID 호환",
	})
	if err != nil {
		t.Fatalf("Send with ParentID alias: %v", err)
	}
	if mParentAlias.RootID != root.ID {
		t.Errorf("ParentID alias RootID mismatch: got %q, want %q", mParentAlias.RootID, root.ID)
	}

	// HUB-ST-01/02: rejected 종결 상태 재전이 거부
	rej, err := env.coord.Reject(ctx, otherRoot.ID, "반려 사유", "human")
	if err != nil || rej.Item.Status != handoff.StatusRejected {
		t.Fatalf("Reject otherRoot failed: err=%v res=%+v", err, rej)
	}
	if _, err := env.coord.Approve(ctx, otherRoot.ID, "", "human"); !errors.Is(err, handoff.ErrInvalidTransition) {
		t.Errorf("approve rejected: want ErrInvalidTransition, got %v", err)
	}
	if _, err := env.coord.Reject(ctx, otherRoot.ID, "again", "human"); !errors.Is(err, handoff.ErrInvalidTransition) {
		t.Errorf("re-reject rejected: want ErrInvalidTransition, got %v", err)
	}
}

// =============================================================================
// HUB-IB-01 ~ HUB-IB-04: Inbox 최신 sent 기준 필터링
// =============================================================================

func TestV3Hub02_InboxLatestSentFiltering(t *testing.T) {
	env := newV2Env(t, nil, handoff.TrustPolicy{})
	ctx := context.Background()

	// 스레드 A: PLAN -> DEV (sent)
	m1, err := env.coord.Send(ctx, handoff.SendRequest{
		Type: handoff.TypeTask, From: handoff.HandoffNode{Mode: "plan"},
		To: handoff.HandoffNode{Mode: "dev"}, Summary: "step 1",
	})
	if err != nil {
		t.Fatalf("Send m1: %v", err)
	}
	if _, err := env.coord.Approve(ctx, m1.ID, "", "human"); err != nil {
		t.Fatalf("Approve m1: %v", err)
	}

	// HUB-IB-02: DEV -> TEST (pending_approval) & (rejected) 는 기준에서 제외 -> DEV 인박스에 m1 유지
	m2Pending, err := env.coord.Send(ctx, handoff.SendRequest{
		ThreadID: m1.RootID, Type: handoff.TypeVerify,
		From: handoff.HandoffNode{Mode: "dev"}, To: handoff.HandoffNode{Mode: "test"},
		Summary: "step 2 pending",
	})
	if err != nil {
		t.Fatalf("Send m2Pending: %v", err)
	}
	m2Rej, err := env.coord.Send(ctx, handoff.SendRequest{
		ThreadID: m1.RootID, Type: handoff.TypeVerify,
		From: handoff.HandoffNode{Mode: "dev"}, To: handoff.HandoffNode{Mode: "test"},
		Summary: "step 2 rejected",
	})
	if err != nil {
		t.Fatalf("Send m2Rej: %v", err)
	}
	if _, err := env.coord.Reject(ctx, m2Rej.ID, "nope", "human"); err != nil {
		t.Fatalf("Reject m2Rej: %v", err)
	}

	devInbox, err := env.coord.Inbox(ctx, "dev", "")
	if err != nil {
		t.Fatalf("Inbox(dev): %v", err)
	}
	if len(devInbox) != 1 || devInbox[0].ID != m1.ID {
		t.Errorf("HUB-IB-02 DEV inbox want [%s], got %+v", m1.ID, devInbox)
	}
	testInbox, err := env.coord.Inbox(ctx, "test", "")
	if err != nil {
		t.Fatalf("Inbox(test): %v", err)
	}
	if len(testInbox) != 0 {
		t.Errorf("HUB-IB-02 TEST inbox want empty, got %+v", testInbox)
	}

	// HUB-IB-01: m2Pending 승인 -> DEV 인박스 자동 정리, TEST 인박스에만 노출
	if _, err := env.coord.Approve(ctx, m2Pending.ID, "", "human"); err != nil {
		t.Fatalf("Approve m2Pending: %v", err)
	}
	devInbox, _ = env.coord.Inbox(ctx, "dev", "")
	if len(devInbox) != 0 {
		t.Errorf("HUB-IB-01 DEV inbox should be cleared, got %+v", devInbox)
	}
	testInbox, _ = env.coord.Inbox(ctx, "test", "")
	if len(testInbox) != 1 || testInbox[0].ID != m2Pending.ID {
		t.Errorf("HUB-IB-01 TEST inbox want [%s], got %+v", m2Pending.ID, testInbox)
	}

	// HUB-IB-03: 스레드 Close -> 모든 인박스에서 제외
	if _, err := env.coord.CloseThread(ctx, m1.RootID, "human"); err != nil {
		t.Fatalf("CloseThread: %v", err)
	}
	testInbox, _ = env.coord.Inbox(ctx, "test", "")
	if len(testInbox) != 0 {
		t.Errorf("HUB-IB-03 closed thread must be excluded from TEST inbox, got %+v", testInbox)
	}

	// HUB-IB-04: to_mode == "all" 브로드캐스트
	mAll, err := env.coord.Send(ctx, handoff.SendRequest{
		Type: handoff.TypeReview, From: handoff.HandoffNode{Mode: "plan"},
		To: handoff.HandoffNode{Mode: "all"}, Summary: "broadcast notice",
	})
	if err != nil {
		t.Fatalf("Send mAll: %v", err)
	}
	if _, err := env.coord.Approve(ctx, mAll.ID, "", "human"); err != nil {
		t.Fatalf("Approve mAll: %v", err)
	}
	for _, mode := range []string{"dev", "test", "plan"} {
		items, err := env.coord.Inbox(ctx, mode, "")
		if err != nil {
			t.Fatalf("Inbox(%s): %v", mode, err)
		}
		if len(items) != 1 || items[0].ID != mAll.ID {
			t.Errorf("HUB-IB-04 broadcast missing in Inbox(%s): %+v", mode, items)
		}
	}
}

// =============================================================================
// HUB-SC-01 ~ HUB-SC-07: Scope Lock 2중 보장 및 해제 불변식
// =============================================================================

func TestV3Hub03_ScopeLockBootstrapReconcileAndMultiThread(t *testing.T) {
	env := newV2Env(t, nil, handoff.TrustPolicy{})
	ctx := context.Background()

	// HUB-SC-02: 오프라인 상태에서 targets 포함 메시지 2건(스레드 A, B) 승인 후 부트스트랩 SyncSessionScope
	mA, _ := env.coord.Send(ctx, handoff.SendRequest{
		Type: handoff.TypeTask, From: handoff.HandoffNode{Mode: "plan"},
		To: handoff.HandoffNode{Mode: "dev"}, Summary: "task A", Targets: []string{"a.go"},
	})
	mB, _ := env.coord.Send(ctx, handoff.SendRequest{
		Type: handoff.TypeFix, From: handoff.HandoffNode{Mode: "test"},
		To: handoff.HandoffNode{Mode: "dev"}, Summary: "fix B", Targets: []string{"b.go"},
	})
	if _, err := env.coord.Approve(ctx, mA.ID, "", "human"); err != nil {
		t.Fatalf("Approve mA: %v", err)
	}
	if _, err := env.coord.Approve(ctx, mB.ID, "", "human"); err != nil {
		t.Fatalf("Approve mB: %v", err)
	}

	env.addSession(t, "sess-dev-boot", "DEV", os.Getpid(), env.ws)
	if err := env.coord.SyncSessionScope(ctx, "dev", "sess-dev-boot"); err != nil {
		t.Fatalf("SyncSessionScope failed: %v", err)
	}
	sess, _ := env.sessMgr.Get("sess-dev-boot")
	gotPaths := append([]string(nil), sess.AllowedWritePaths...)
	sort.Strings(gotPaths)
	if !reflect.DeepEqual(gotPaths, []string{"a.go", "b.go"}) {
		t.Fatalf("HUB-SC-02 SyncSessionScope want [a.go b.go], got %v", gotPaths)
	}

	// HUB-SC-03: 스레드 A에서 DEV -> TEST 후속 send(pending_approval) 발행 -> 승인 전에는 a.go Lock 유지
	mAFwd, err := env.coord.Send(ctx, handoff.SendRequest{
		ThreadID: mA.RootID, Type: handoff.TypeVerify,
		From: handoff.HandoffNode{Mode: "dev"}, To: handoff.HandoffNode{Mode: "test"},
		Summary: "verify A",
	})
	if err != nil {
		t.Fatalf("Send mAFwd: %v", err)
	}
	sess, _ = env.sessMgr.Get("sess-dev-boot")
	gotPaths = append([]string(nil), sess.AllowedWritePaths...)
	sort.Strings(gotPaths)
	if !reflect.DeepEqual(gotPaths, []string{"a.go", "b.go"}) {
		t.Errorf("HUB-SC-03 Lock prematurely released on pending_approval: got %v", gotPaths)
	}

	// HUB-SC-04 & HUB-SC-07: mAFwd 승인 -> A만 해제되고 스레드 B의 b.go Lock은 유지
	if _, err := env.coord.Approve(ctx, mAFwd.ID, "", "human"); err != nil {
		t.Fatalf("Approve mAFwd: %v", err)
	}
	sess, _ = env.sessMgr.Get("sess-dev-boot")
	if !reflect.DeepEqual(sess.AllowedWritePaths, []string{"b.go"}) {
		t.Errorf("HUB-SC-04/07 want [b.go] after A forwarded, got %v", sess.AllowedWritePaths)
	}

	// HUB-SC-05: 스레드 B Close -> b.go Lock 해제
	if _, err := env.coord.CloseThread(ctx, mB.RootID, "human"); err != nil {
		t.Fatalf("CloseThread B: %v", err)
	}
	sess, _ = env.sessMgr.Get("sess-dev-boot")
	if len(sess.AllowedWritePaths) != 0 {
		t.Errorf("HUB-SC-05 Lock should be empty after closing B, got %v", sess.AllowedWritePaths)
	}

	// HUB-SC-06: 스레드 B Reopen -> b.go Lock 즉시 재바인딩
	if _, err := env.coord.ReopenThread(ctx, mB.RootID, "human"); err != nil {
		t.Fatalf("ReopenThread B: %v", err)
	}
	sess, _ = env.sessMgr.Get("sess-dev-boot")
	if !reflect.DeepEqual(sess.AllowedWritePaths, []string{"b.go"}) {
		t.Errorf("HUB-SC-06 Lock should be restored to [b.go] after Reopen, got %v", sess.AllowedWritePaths)
	}
}

// =============================================================================
// HUB-CL-01 ~ HUB-CL-03 & HUB-DL-01 ~ HUB-DL-04: 수동 제어, 삭제, Path Traversal
// =============================================================================

func TestV3Hub04_ManualCloseReopenAndDeleteInvariants(t *testing.T) {
	env := newV2Env(t, nil, handoff.TrustPolicy{})
	ctx := context.Background()
	env.addSession(t, "sess-dev-del", "DEV", os.Getpid(), env.ws)

	m1, _ := env.coord.Send(ctx, handoff.SendRequest{
		Type: handoff.TypeTask, From: handoff.HandoffNode{Mode: "plan"},
		To: handoff.HandoffNode{Mode: "dev"}, Summary: "thread 1 msg 1", Targets: []string{"x.go"},
	})
	if _, err := env.coord.Approve(ctx, m1.ID, "", "human"); err != nil {
		t.Fatalf("Approve m1: %v", err)
	}
	m2Pending, _ := env.coord.Send(ctx, handoff.SendRequest{
		ThreadID: m1.RootID, Type: handoff.TypeVerify,
		From: handoff.HandoffNode{Mode: "dev"}, To: handoff.HandoffNode{Mode: "test"},
		Summary: "thread 1 pending",
	})

	// HUB-CL-01 & HUB-CL-02: Close 시 잔여 pending_approval 유지 (rejected로 자동 변경 금지)
	closedState, err := env.coord.CloseThread(ctx, m1.RootID, "operator")
	if err != nil {
		t.Fatalf("CloseThread: %v", err)
	}
	if closedState.Status != handoff.ThreadClosed || closedState.ClosedBy != "operator" || closedState.ClosedAt == nil {
		t.Errorf("HUB-CL-01 unexpected closedState: %+v", closedState)
	}
	gotPending, err := env.coord.Get(ctx, m2Pending.ID)
	if err != nil || gotPending.Status != handoff.StatusPendingApproval {
		t.Errorf("HUB-CL-02 pending_approval must stay pending_approval after Close, got err=%v status=%q", err, gotPending.Status)
	}

	// HUB-CL-03 (AG-20 개정): closed 스레드에 유효한 후속 send 발행 시 자동 open 재개
	m3OnClosed, err := env.coord.Send(ctx, handoff.SendRequest{
		ThreadID: m1.RootID, Type: handoff.TypeReview,
		From: handoff.HandoffNode{Mode: "dev"}, To: handoff.HandoffNode{Mode: "plan"},
		Summary: "send on closed",
	})
	if err != nil {
		t.Fatalf("Send on closed thread: %v", err)
	}
	if m3OnClosed.Status != handoff.StatusPendingApproval {
		t.Errorf("m3OnClosed status want pending_approval, got %q", m3OnClosed.Status)
	}
	tsAfterSend, err := env.coord.GetThreadState(ctx, m1.RootID)
	if err != nil || tsAfterSend.Status != handoff.ThreadOpen {
		t.Errorf("HUB-CL-03 (AG-20) closed thread must auto-reopen on valid Send, got %+v (err=%v)", tsAfterSend, err)
	}

	// Reopen 후 개별 메시지 삭제 (잔여 메시지 존재 -> deletedRootID == rootID, 스레드·보드 유지)
	if _, err := env.coord.ReopenThread(ctx, m1.RootID, "operator"); err != nil {
		t.Fatalf("ReopenThread: %v", err)
	}
	bp1, _ := env.board.BoardPath(m1.RootID)

	// HUB-DL-02: 잔여 메시지 존재 시 DeleteMessage
	delRoot, err := env.coord.DeleteMessage(ctx, m3OnClosed.ID)
	if err != nil {
		t.Fatalf("DeleteMessage(m3OnClosed): %v", err)
	}
	if delRoot != m1.RootID {
		t.Errorf("HUB-DL-02 deletedRootID want %q, got %q", m1.RootID, delRoot)
	}
	if _, err := env.coord.GetThreadState(ctx, m1.RootID); err != nil {
		t.Errorf("HUB-DL-02 thread state must remain when messages left: %v", err)
	}
	if _, err := os.Stat(bp1); err != nil {
		t.Errorf("HUB-DL-02 board file must remain when messages left: %v", err)
	}

	// HUB-DL-01: 스레드 단위 삭제 -> DB + 보드 파일 삭제 + Scope Lock 해제
	if err := env.coord.DeleteThread(ctx, m1.RootID); err != nil {
		t.Fatalf("DeleteThread: %v", err)
	}
	if _, err := env.coord.GetThreadState(ctx, m1.RootID); !errors.Is(err, handoff.ErrNotFound) {
		t.Errorf("HUB-DL-01 GetThreadState after DeleteThread: want ErrNotFound, got %v", err)
	}
	if _, err := os.Stat(bp1); !os.IsNotExist(err) {
		t.Errorf("HUB-DL-01 board file should be removed, stat err=%v", err)
	}
	sess, _ := env.sessMgr.Get("sess-dev-del")
	if len(sess.AllowedWritePaths) != 0 {
		t.Errorf("HUB-DL-01 Scope Lock should be cleared after DeleteThread, got %v", sess.AllowedWritePaths)
	}

	// HUB-DL-03: 메시지 1건뿐인 스레드에서 마지막 메시지 삭제 -> 스레드 + 보드 파일 동시 삭제 + Lock 해제
	mSingle, _ := env.coord.Send(ctx, handoff.SendRequest{
		Type: handoff.TypeFix, From: handoff.HandoffNode{Mode: "test"},
		To: handoff.HandoffNode{Mode: "dev"}, Summary: "single msg", Targets: []string{"y.go"},
	})
	if _, err := env.coord.Approve(ctx, mSingle.ID, "", "human"); err != nil {
		t.Fatalf("Approve mSingle: %v", err)
	}
	bpSingle, _ := env.board.BoardPath(mSingle.RootID)
	delRootSingle, err := env.coord.DeleteMessage(ctx, mSingle.ID)
	if err != nil {
		t.Fatalf("DeleteMessage(mSingle): %v", err)
	}
	if delRootSingle != mSingle.RootID {
		t.Errorf("HUB-DL-03 deletedRootID want %q, got %q", mSingle.RootID, delRootSingle)
	}
	if _, err := env.coord.GetThreadState(ctx, mSingle.RootID); !errors.Is(err, handoff.ErrNotFound) {
		t.Errorf("HUB-DL-03 thread state must be removed on last message delete, got %v", err)
	}
	if _, err := os.Stat(bpSingle); !os.IsNotExist(err) {
		t.Errorf("HUB-DL-03 board file must be removed on last message delete, stat err=%v", err)
	}
	sess, _ = env.sessMgr.Get("sess-dev-del")
	if len(sess.AllowedWritePaths) != 0 {
		t.Errorf("HUB-DL-03 Scope Lock must be cleared on last message delete, got %v", sess.AllowedWritePaths)
	}

	// HUB-DL-04: Path Traversal 및 비정상 ID 거부
	evilFile := filepath.Join(env.ws, ".guard", "evil.md")
	if err := os.WriteFile(evilFile, []byte("keep me"), 0o600); err != nil {
		t.Fatalf("WriteFile evil.md: %v", err)
	}
	for _, badID := range []string{"../evil", "/etc/passwd", "a/b", "..\\evil"} {
		if _, err := env.coord.CloseThread(ctx, badID, "human"); !errors.Is(err, handoff.ErrInvalidItem) {
			t.Errorf("CloseThread(%q): want ErrInvalidItem, got %v", badID, err)
		}
		if _, err := env.coord.ReopenThread(ctx, badID, "human"); !errors.Is(err, handoff.ErrInvalidItem) {
			t.Errorf("ReopenThread(%q): want ErrInvalidItem, got %v", badID, err)
		}
		if err := env.coord.DeleteThread(ctx, badID); !errors.Is(err, handoff.ErrInvalidItem) {
			t.Errorf("DeleteThread(%q): want ErrInvalidItem, got %v", badID, err)
		}
		if _, err := env.coord.DeleteMessage(ctx, badID); !errors.Is(err, handoff.ErrInvalidItem) {
			t.Errorf("DeleteMessage(%q): want ErrInvalidItem, got %v", badID, err)
		}
		if err := env.board.Delete(badID); !errors.Is(err, handoff.ErrInvalidItem) {
			t.Errorf("BoardWriter.Delete(%q): want ErrInvalidItem, got %v", badID, err)
		}
	}
	if _, err := os.Stat(evilFile); err != nil {
		t.Errorf("HUB-DL-04 external file evil.md was deleted: %v", err)
	}
}

// =============================================================================
// HUB-LG-01 ~ HUB-LG-02: 레거시 DB Read-time 정규화 및 스레드 상태 폴백
// =============================================================================

func TestV3Hub05_LegacyDBReadTimeNormalizationAndThreadFallback(t *testing.T) {
	env := newV2Env(t, nil, handoff.TrustPolicy{})
	ctx := context.Background()

	// raw SQLite 연결로 handoff_threads 행 없이 레거시 상태 티켓 직접 삽입
	db, err := sql.Open("sqlite", env.dbPath)
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	nowStr := time.Now().UTC().Format(time.RFC3339Nano)
	insertTicket := func(id, rootID, summary, status string) {
		t.Helper()
		_, err := db.Exec(`
			INSERT INTO handoff_tickets (
				id, root_id, board_path, type, from_mode, to_mode, summary, status, created_at, updated_at
			) VALUES (?, ?, ?, 'task', 'plan', 'dev', ?, ?, ?, ?)
		`, id, rootID, ".guard/board/"+rootID+".md", summary, status, nowStr, nowStr)
		if err != nil {
			t.Fatalf("insertTicket(%s, %s): %v", id, status, err)
		}
	}

	// HUB-LG-01: 모든 레거시 상태 매핑 검증 (open 스레드 1개에 비종결 포함)
	legacyCases := []struct {
		id     string
		raw    string
		wantV3 handoff.HandoffStatus
	}{
		{"hnd-20261201-00000001", "pending", handoff.StatusPendingApproval},
		{"hnd-20261201-00000002", "approved", handoff.StatusSent},
		{"hnd-20261201-00000003", "queued", handoff.StatusSent},
		{"hnd-20261201-00000004", "delivered", handoff.StatusSent},
		{"hnd-20261201-00000005", "in_progress", handoff.StatusSent},
		{"hnd-20261201-00000006", "waiting_response", handoff.StatusSent},
		{"hnd-20261201-00000007", "resolved", handoff.StatusSent},
		{"hnd-20261201-00000008", "cancelled", handoff.StatusSent},
		{"hnd-20261201-00000009", "acked", handoff.StatusSent},
		{"hnd-20261201-00000010", "rejected", handoff.StatusRejected},
	}
	openRoot := "hnd-20261201-00000001"
	for _, tc := range legacyCases {
		insertTicket(tc.id, openRoot, "legacy-"+tc.raw, tc.raw)
	}
	for _, tc := range legacyCases {
		got, err := env.store.Get(ctx, tc.id)
		if err != nil {
			t.Fatalf("store.Get(%s): %v", tc.id, err)
		}
		if got.Status != tc.wantV3 {
			t.Errorf("HUB-LG-01 raw=%q: want %q, got %q", tc.raw, tc.wantV3, got.Status)
		}
	}

	// HUB-LG-02: handoff_threads 행이 없는 레거시 스레드 판정
	// (a) 비종결 티켓이 포함된 openRoot -> open + subject 폴백
	stOpen, err := env.store.GetThreadState(ctx, openRoot)
	if err != nil {
		t.Fatalf("GetThreadState(openRoot): %v", err)
	}
	if stOpen.Status != handoff.ThreadOpen || stOpen.Subject != "legacy-pending" {
		t.Errorf("HUB-LG-02 openRoot fallback mismatch: %+v", stOpen)
	}

	// (b) 모든 티켓이 terminal(resolved/cancelled/rejected/acked)인 closedRoot -> closed + subject 폴백
	closedRoot := "hnd-20261201-99000001"
	insertTicket(closedRoot, closedRoot, "terminal-first", "resolved")
	insertTicket("hnd-20261201-99000002", closedRoot, "terminal-second", "cancelled")
	insertTicket("hnd-20261201-99000003", closedRoot, "terminal-third", "rejected")
	insertTicket("hnd-20261201-99000004", closedRoot, "terminal-fourth", "acked")

	stClosed, err := env.store.GetThreadState(ctx, closedRoot)
	if err != nil {
		t.Fatalf("GetThreadState(closedRoot): %v", err)
	}
	if stClosed.Status != handoff.ThreadClosed || stClosed.Subject != "terminal-first" {
		t.Errorf("HUB-LG-02 closedRoot fallback mismatch: %+v", stClosed)
	}
}

// =============================================================================
// HUB-WT-01 ~ HUB-WT-03: Watcher v3 sent 감지, 중복 기상 방지, closed 무시
// =============================================================================

func TestV3Hub06_WatcherSentDetectionDedupeAndClosedIgnored(t *testing.T) {
	env := newV2Env(t, nil, handoff.TrustPolicy{})
	ctx := context.Background()
	env.addSession(t, "sess-watch-v3", "DEV", os.Getpid(), env.ws)

	// HUB-WT-03: pending_approval 및 closed 스레드 메시지는 무시 -> ErrWatchTimeout
	mClosed, _ := env.coord.Send(ctx, handoff.SendRequest{
		Type: handoff.TypeTask, From: handoff.HandoffNode{Mode: "plan"},
		To: handoff.HandoffNode{Mode: "dev"}, Summary: "closed msg",
	})
	_, _ = env.coord.Approve(ctx, mClosed.ID, "", "human")
	_, _ = env.coord.CloseThread(ctx, mClosed.RootID, "human")

	_, _ = env.coord.Send(ctx, handoff.SendRequest{
		Type: handoff.TypeTask, From: handoff.HandoffNode{Mode: "plan"},
		To: handoff.HandoffNode{Mode: "dev"}, Summary: "pending msg",
	})

	w, err := handoff.NewWatcher(env.coord, env.dbPath)
	if err != nil {
		t.Fatalf("NewWatcher: %v", err)
	}
	if _, _, err := w.Watch(ctx, handoff.WatchOptions{
		SessionID: "sess-watch-v3", Mode: "dev",
		Timeout: 120 * time.Millisecond, PollInterval: 20 * time.Millisecond,
	}); !errors.Is(err, handoff.ErrWatchTimeout) {
		t.Errorf("HUB-WT-03 want ErrWatchTimeout for closed/pending only, got %v", err)
	}

	// HUB-WT-01: 신규 sent 메시지 M1 감지 및 작업 지시서 필드 포함 반환
	m1, _ := env.coord.Send(ctx, handoff.SendRequest{
		Type: handoff.TypeTask, From: handoff.HandoffNode{Mode: "plan"},
		To: handoff.HandoffNode{Mode: "dev"}, Summary: "M1 작업 지시",
		References: []string{"doc/spec.md"}, Targets: []string{"pkg/a.go"},
		Payload: "상세 페이로드 M1",
	})
	_, _ = env.coord.Approve(ctx, m1.ID, "", "human")

	got1, env1, err := w.Watch(ctx, handoff.WatchOptions{
		SessionID: "sess-watch-v3", Mode: "dev",
		Timeout: 1 * time.Second, PollInterval: 20 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("HUB-WT-01 Watch(M1) failed: %v", err)
	}
	if got1.ID != m1.ID || got1.Status != handoff.StatusSent {
		t.Errorf("HUB-WT-01 unexpected item: %+v", got1)
	}
	for _, sub := range []string{m1.ID, "M1 작업 지시", "doc/spec.md", "pkg/a.go"} {
		if !strings.Contains(env1, sub) {
			t.Errorf("HUB-WT-01 envelope missing %q:\n%s", sub, env1)
		}
	}

	// HUB-WT-02: 동일 Watcher 인스턴스 재호출 시 M1으로 재기상하지 않고, M2 도착 시 M2만 반환
	if _, _, err := w.Watch(ctx, handoff.WatchOptions{
		SessionID: "sess-watch-v3", Mode: "dev",
		Timeout: 120 * time.Millisecond, PollInterval: 20 * time.Millisecond,
	}); !errors.Is(err, handoff.ErrWatchTimeout) {
		t.Errorf("HUB-WT-02 same Watcher must not re-wake on already seen M1, got %v", err)
	}

	m2, _ := env.coord.Send(ctx, handoff.SendRequest{
		Type: handoff.TypeFix, From: handoff.HandoffNode{Mode: "test"},
		To: handoff.HandoffNode{Mode: "dev"}, Summary: "M2 후속 작업",
	})
	go func() {
		time.Sleep(60 * time.Millisecond)
		_, _ = env.coord.Approve(context.Background(), m2.ID, "", "human")
	}()
	got2, _, err := w.Watch(ctx, handoff.WatchOptions{
		SessionID: "sess-watch-v3", Mode: "dev",
		Timeout: 1 * time.Second, PollInterval: 20 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("HUB-WT-02 Watch(M2) failed: %v", err)
	}
	if got2.ID != m2.ID {
		t.Errorf("HUB-WT-02 want M2(%s), got %s", m2.ID, got2.ID)
	}
}
