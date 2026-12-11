package e2e_test

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"guard/internal/hub/handoff"
	"guard/internal/hub/session"
)

// TC-ROUTE-01: 활성 세션 존재 시 승인 즉시 sent + .inbox Push + Scope Lock 바인딩
func TestHandoffRoute01_ActiveSessionImmediateDelivery(t *testing.T) {
	coord, sessMgr, ws, _ := newIsolatedV3Coordinator(t)
	ctx := context.Background()

	if err := sessMgr.Create(&session.Session{
		ID: "dev-live", Mode: "DEV", PID: os.Getpid(), Workspace: ws,
	}); err != nil {
		t.Fatalf("Create session: %v", err)
	}

	item, err := coord.Send(ctx, handoff.SendRequest{
		Type:    handoff.TypeFix,
		From:    handoff.HandoffNode{Mode: handoff.ModeTest},
		To:      handoff.HandoffNode{Mode: handoff.ModeDev},
		Summary: "활성 세션 즉시 배달",
		Targets: []string{"internal/a.go"},
	})
	if err != nil {
		t.Fatalf("Send: %v", err)
	}

	res, err := coord.Approve(ctx, item.ID, "", "human")
	if err != nil {
		t.Fatalf("Approve: %v", err)
	}
	if res.Item.Status != handoff.StatusSent || !res.ScopeLocked || res.SessionID != "dev-live" {
		t.Fatalf("unexpected approve result: %+v", res)
	}
	raw, err := os.ReadFile(res.InboxPath)
	if err != nil {
		t.Fatalf("ReadFile inbox: %v", err)
	}
	if !strings.Contains(string(raw), item.ID) {
		t.Errorf("inbox missing item ID %s", item.ID)
	}
}

// TC-ROUTE-02: 죽은 PID 세션 제외 후 오프라인 승인 -> sent + 신규 세션 부트스트랩 SyncSessionScope 바인딩
func TestHandoffRoute02_OfflineApproveAndBootstrapSyncScope(t *testing.T) {
	coord, sessMgr, ws, _ := newIsolatedV3Coordinator(t)
	ctx := context.Background()

	// 죽은 PID 등록 -> 활성 매칭에서 제외되어야 함
	if err := sessMgr.Create(&session.Session{
		ID: "dev-dead", Mode: "DEV", PID: 99999999, Workspace: ws,
	}); err != nil {
		t.Fatalf("Create dead session: %v", err)
	}

	item, err := coord.Send(ctx, handoff.SendRequest{
		Type:    handoff.TypeTask,
		From:    handoff.HandoffNode{Mode: handoff.ModePlan},
		To:      handoff.HandoffNode{Mode: handoff.ModeDev},
		Summary: "오프라인 승인 후 부트스트랩 동기화",
		Targets: []string{"pkg/offline.go"},
	})
	if err != nil {
		t.Fatalf("Send: %v", err)
	}

	res, err := coord.Approve(ctx, item.ID, "", "human")
	if err != nil {
		t.Fatalf("Approve offline: %v", err)
	}
	if res.Item.Status != handoff.StatusSent || res.ScopeLocked {
		t.Fatalf("offline approve want sent & ScopeLocked=false, got %+v", res)
	}

	// 신규 활성 세션 등록 후 SyncSessionScope -> Scope Lock 바인딩
	if err := sessMgr.Create(&session.Session{
		ID: "dev-new", Mode: "DEV", PID: os.Getpid(), Workspace: ws,
	}); err != nil {
		t.Fatalf("Create new session: %v", err)
	}
	if err := coord.SyncSessionScope(ctx, "dev", "dev-new"); err != nil {
		t.Fatalf("SyncSessionScope: %v", err)
	}
	sess, err := sessMgr.Get("dev-new")
	if err != nil {
		t.Fatalf("sessMgr.Get: %v", err)
	}
	if !reflect.DeepEqual(sess.AllowedWritePaths, []string{"pkg/offline.go"}) {
		t.Errorf("SyncSessionScope want [pkg/offline.go], got %v", sess.AllowedWritePaths)
	}

	// Inbox 조회 시 해당 sent 메시지 확인
	inbox, err := coord.Inbox(ctx, "dev", "dev-new")
	if err != nil {
		t.Fatalf("Inbox: %v", err)
	}
	if len(inbox) != 1 || inbox[0].ID != item.ID {
		t.Errorf("Inbox want [%s], got %+v", item.ID, inbox)
	}

	_ = filepath.Join(ws, ".guard")
}
