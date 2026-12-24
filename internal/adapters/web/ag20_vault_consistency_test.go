package web_test

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"guard/internal/adapters/web"
	"guard/internal/adapters/web/contract"
	"guard/internal/adapters/web/contract/schema"
	"guard/internal/hub/handoff"
	"guard/internal/hub/session"
	"guard/internal/hub/vault"
)

func assertAG20VaultPendingCount(t *testing.T, h http.Handler, vID, label string, wantPending int) {
	t.Helper()
	recV := doJSONReq(t, h, http.MethodGet, "/api/vaults", nil)
	if recV.Code != http.StatusOK {
		t.Fatalf("%s GET /api/vaults = %d", label, recV.Code)
	}
	var vList schema.VaultListResponse
	mustDecodeJSON(t, recV.Body.Bytes(), &vList)
	for _, v := range vList.Vaults {
		if v.ID == vID {
			if v.PendingApprovalCount != wantPending {
				t.Errorf("%s VaultSummary.PendingApprovalCount = %d, want %d", label, v.PendingApprovalCount, wantPending)
			}
			return
		}
	}
	t.Fatalf("%s vault %s not found in /api/vaults", label, vID)
}

func assertAG20PendingAPIState(t *testing.T, h http.Handler, vID, label string, wantPending int, wantRoots ...string) {
	t.Helper()
	assertAG20VaultPendingCount(t, h, vID, label, wantPending)

	recO := doJSONReq(t, h, http.MethodGet, "/api/overview?vault="+vID, nil)
	if recO.Code != http.StatusOK {
		t.Fatalf("%s GET /api/overview = %d", label, recO.Code)
	}
	var ov schema.OverviewResponse
	mustDecodeJSON(t, recO.Body.Bytes(), &ov)
	if ov.PendingApprovalCount != wantPending {
		t.Errorf("%s Overview.PendingApprovalCount = %d, want %d", label, ov.PendingApprovalCount, wantPending)
	}

	recT := doJSONReq(t, h, http.MethodGet, "/api/threads?box=pending_approval&vault="+vID, nil)
	if recT.Code != http.StatusOK {
		t.Fatalf("%s GET /api/threads?box=pending_approval = %d", label, recT.Code)
	}
	var tList schema.ThreadListResponse
	mustDecodeJSON(t, recT.Body.Bytes(), &tList)
	if len(tList.Threads) != len(wantRoots) {
		t.Fatalf("%s box=pending_approval len=%d, want %d (%+v)", label, len(tList.Threads), len(wantRoots), tList.Threads)
	}
	gotRoots := map[string]bool{}
	for _, th := range tList.Threads {
		gotRoots[th.RootID] = true
	}
	for _, wr := range wantRoots {
		if !gotRoots[wr] {
			t.Errorf("%s box=pending_approval missing expected root %s (got %v)", label, wr, gotRoots)
		}
	}
}

func seedAG20SecondaryLegacyVault(t *testing.T, sessMgr *session.Manager) string {
	t.Helper()
	ctx := context.Background()
	wsB := t.TempDir()
	if err := os.WriteFile(filepath.Join(wsB, "README.md"), []byte("# Vault B"), 0o600); err != nil {
		t.Fatalf("write wsB README: %v", err)
	}
	storeB, err := handoff.NewSQLiteStore(filepath.Join(wsB, ".guard", "state.db"))
	if err != nil {
		t.Fatalf("NewSQLiteStore wsB: %v", err)
	}
	boardB, err := handoff.NewMarkdownBoardWriter(filepath.Join(wsB, ".guard", "board"))
	if err != nil {
		t.Fatalf("NewMarkdownBoardWriter wsB: %v", err)
	}
	coordB, err := handoff.NewCoordinator(storeB, boardB, sessMgr, wsB, []string{"plan", "dev"}, handoff.TrustPolicy{DefaultApproval: "manual"})
	if err != nil {
		t.Fatalf("NewCoordinator wsB: %v", err)
	}
	if _, err := coordB.Send(ctx, handoff.SendRequest{
		Type: handoff.TypeTask, From: handoff.HandoffNode{Mode: "plan"}, To: handoff.HandoffNode{Mode: "dev"}, Summary: "wsB open", Actor: "plan",
	}); err != nil {
		t.Fatalf("wsB Send open: %v", err)
	}
	// Legacy closed HUMAN pending (set thread status closed directly in store WITHOUT human ack transition).
	legacyHuman, err := coordB.Send(ctx, handoff.SendRequest{
		Type: handoff.TypeReview, From: handoff.HandoffNode{Mode: "plan"}, To: handoff.HandoffNode{Mode: "human"}, Summary: "wsB legacy human", Actor: "plan",
	})
	if err != nil {
		t.Fatalf("wsB Send legacyHuman: %v", err)
	}
	if _, err := storeB.SetThreadStatus(ctx, legacyHuman.RootID, handoff.ThreadClosed, "human", time.Now().UTC()); err != nil {
		t.Fatalf("wsB SetThreadStatus closed: %v", err)
	}
	if err := storeB.Close(); err != nil {
		t.Fatalf("storeB.Close: %v", err)
	}
	return wsB
}

func assertAG20ClosedBoxAndHumanAck(t *testing.T, h http.Handler, vID, t2RootID string) {
	t.Helper()
	recClosed := doJSONReq(t, h, http.MethodGet, "/api/threads?box=closed&vault="+vID, nil)
	if recClosed.Code != http.StatusOK {
		t.Fatalf("GET /api/threads?box=closed = %d", recClosed.Code)
	}
	var closedList schema.ThreadListResponse
	mustDecodeJSON(t, recClosed.Body.Bytes(), &closedList)
	if len(closedList.Threads) != 2 {
		t.Fatalf("box=closed want 2 threads (T2, T3), got %d", len(closedList.Threads))
	}
	for _, th := range closedList.Threads {
		if th.HasPendingApproval {
			t.Errorf("closed thread %s must have HasPendingApproval=false", th.RootID)
		}
	}

	recT2 := doJSONReq(t, h, http.MethodGet, "/api/threads/"+t2RootID+"?vault="+vID, nil)
	if recT2.Code != http.StatusOK {
		t.Fatalf("GET /api/threads/%s = %d", t2RootID, recT2.Code)
	}
	var dT2 schema.ThreadDetailResponse
	mustDecodeJSON(t, recT2.Body.Bytes(), &dT2)
	if len(dT2.Messages) != 1 || dT2.Messages[0].Status != "sent" {
		t.Errorf("T2 human message should be sent after CloseThread, got %+v", dT2.Messages)
	}
}

func seedAG20PrimaryThreads(t *testing.T, coord handoff.Coordinator) (string, string, string) {
	t.Helper()
	ctx := context.Background()
	t1, err := coord.Send(ctx, handoff.SendRequest{
		Type: handoff.TypeTask, From: handoff.HandoffNode{Mode: "plan"}, To: handoff.HandoffNode{Mode: "dev"},
		Summary: "T1 open pending", Actor: "plan",
	})
	if err != nil {
		t.Fatalf("Send T1: %v", err)
	}
	t2, err := coord.Send(ctx, handoff.SendRequest{
		Type: handoff.TypeReview, From: handoff.HandoffNode{Mode: "plan"}, To: handoff.HandoffNode{Mode: "human"},
		Summary: "T2 human report", Actor: "plan",
	})
	if err != nil {
		t.Fatalf("Send T2: %v", err)
	}
	if _, err := coord.CloseThread(ctx, t2.RootID, "human"); err != nil {
		t.Fatalf("CloseThread T2: %v", err)
	}
	t3, err := coord.Send(ctx, handoff.SendRequest{
		Type: handoff.TypeTask, From: handoff.HandoffNode{Mode: "plan"}, To: handoff.HandoffNode{Mode: "dev"},
		Summary: "T3 agent pending closed", Actor: "plan",
	})
	if err != nil {
		t.Fatalf("Send T3: %v", err)
	}
	if _, err := coord.CloseThread(ctx, t3.RootID, "human"); err != nil {
		t.Fatalf("CloseThread T3: %v", err)
	}
	return t1.RootID, t2.RootID, t3.RootID
}

// TestAG20_MultiVaultAndAPI_ClosedThreadPendingConsistency exercises the full SQLite -> Coordinator ->
// VaultManager -> ThreadService -> HTTP API stack for AG-20 invariants.
func TestAG20_MultiVaultAndAPI_ClosedThreadPendingConsistency(t *testing.T) {
	ctx := context.Background()
	ws := t.TempDir()
	sessDir := t.TempDir()
	regPath := filepath.Join(t.TempDir(), "vaults.json")

	if err := os.WriteFile(filepath.Join(ws, "README.md"), []byte("# AG20"), 0o600); err != nil {
		t.Fatalf("write README: %v", err)
	}

	sessMgr := session.NewManager(sessDir)
	coord, closeCoord, err := openCoordForWorkspace(t, ws, sessMgr, nil, nil)
	if err != nil {
		t.Fatalf("openCoordForWorkspace: %v", err)
	}
	defer closeCoord()

	t1Root, t2Root, t3Root := seedAG20PrimaryThreads(t, coord)

	srv, err := web.NewServer(contract.ServerConfig{
		Addr:              "127.0.0.1:0",
		SessionManager:    sessMgr,
		Coordinator:       coord,
		WorkspaceRoot:     ws,
		HasValidWorkspace: true,
		VaultRegistryPath: regPath,
		CoordinatorFactory: func(workspaceRoot string) (handoff.Coordinator, func(), error) {
			return openCoordForWorkspace(t, workspaceRoot, sessMgr, nil, nil)
		},
		PollInterval: 50 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	h := srv.Handler()
	vID := vault.VaultID(ws)

	// 1. Initial state: ONLY T1 counted (T2 human acked, T3 agent closed).
	assertAG20PendingAPIState(t, h, vID, "initial", 1, t1Root)
	assertAG20ClosedBoxAndHumanAck(t, h, vID, t2Root)

	// 2. Reopen T3 via HTTP API -> T3's untouched agent pending_approval immediately returns.
	if rec := doJSONReq(t, h, http.MethodPost, "/api/threads/"+t3Root+"/reopen?vault="+vID, nil); rec.Code != http.StatusOK {
		t.Fatalf("POST /api/threads/%s/reopen = %d (%s)", t3Root, rec.Code, rec.Body.String())
	}
	assertAG20PendingAPIState(t, h, vID, "after reopen T3", 2, t1Root, t3Root)

	// 3. AG-20: Send a new message to closed T2 -> T2 auto-reopens and shows in pending_approval.
	if _, err := coord.Send(ctx, handoff.SendRequest{
		ThreadID: t2Root, Type: handoff.TypeTask, From: handoff.HandoffNode{Mode: "plan"},
		To: handoff.HandoffNode{Mode: "dev"}, Summary: "T2 new task after close", Actor: "plan",
	}); err != nil {
		t.Fatalf("Send on closed T2: %v", err)
	}
	assertAG20PendingAPIState(t, h, vID, "after Send on closed T2", 3, t1Root, t2Root, t3Root)

	// 4. Secondary registered vault with legacy closed HUMAN pending directly in SQLite.
	wsB := seedAG20SecondaryLegacyVault(t, sessMgr)
	if recReg := doJSONReq(t, h, http.MethodPost, "/api/vaults", schema.RegisterVaultRequest{Path: wsB, Name: "Vault B Legacy"}); recReg.Code != http.StatusCreated {
		t.Fatalf("POST /api/vaults wsB = %d (%s)", recReg.Code, recReg.Body.String())
	}
	assertAG20VaultPendingCount(t, h, vault.VaultID(wsB), "secondary vault wsB", 1)
}
