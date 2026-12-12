package web_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"guard/internal/adapters/web"
	"guard/internal/adapters/web/contract"
	"guard/internal/adapters/web/contract/schema"
	"guard/internal/hub/handoff"
	"guard/internal/hub/session"
	"guard/internal/hub/vault"
)

func mustClose(t *testing.T, c io.Closer) {
	t.Helper()
	if err := c.Close(); err != nil {
		t.Errorf("close failed: %v", err)
	}
}

func mustDecodeJSON(t *testing.T, data []byte, dst any) {
	t.Helper()
	if err := json.Unmarshal(data, dst); err != nil {
		t.Fatalf("json.Unmarshal failed: %v (body=%s)", err, string(data))
	}
}

func openCoordForWorkspace(t *testing.T, wsRoot string, sessMgr *session.Manager, openCount, closeCount *atomic.Int32) (handoff.Coordinator, func(), error) {
	t.Helper()
	store, err := handoff.NewSQLiteStore(filepath.Join(wsRoot, ".guard", "state.db"))
	if err != nil {
		return nil, nil, err
	}
	board, err := handoff.NewMarkdownBoardWriter(filepath.Join(wsRoot, ".guard", "board"))
	if err != nil {
		mustClose(t, store)
		return nil, nil, err
	}
	coord, err := handoff.NewCoordinator(store, board, sessMgr, wsRoot, []string{"dev"}, handoff.TrustPolicy{
		DefaultApproval: "manual",
	})
	if err != nil {
		mustClose(t, store)
		return nil, nil, err
	}
	if openCount != nil {
		openCount.Add(1)
	}
	var once sync.Once
	cleanup := func() {
		once.Do(func() {
			if closeErr := store.Close(); closeErr != nil {
				t.Errorf("store.Close failed: %v", closeErr)
			}
			if closeCount != nil {
				closeCount.Add(1)
			}
		})
	}
	return coord, cleanup, nil
}

func seedVaultWorkspace(t *testing.T, wsRoot, markerContent, policyRuleName string, pendingCount int, sessMgr *session.Manager) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(wsRoot, "README.md"), []byte(markerContent), 0o600); err != nil {
		t.Fatalf("write README: %v", err)
	}
	policyYAML := "version: \"1.0\"\nrules:\n  - name: " + policyRuleName + "\n    mode: DEV\n    type: write\n    patterns:\n      - \"secret/**\"\n"
	if err := os.MkdirAll(filepath.Join(wsRoot, ".agents"), 0o750); err != nil {
		t.Fatalf("mkdir .agents: %v", err)
	}
	if err := os.WriteFile(filepath.Join(wsRoot, ".agents", "guard-policy.yaml"), []byte(policyYAML), 0o600); err != nil {
		t.Fatalf("write policy: %v", err)
	}
	if pendingCount <= 0 {
		return
	}
	coord, closeFn, err := openCoordForWorkspace(t, wsRoot, sessMgr, nil, nil)
	if err != nil {
		t.Fatalf("seed openCoordForWorkspace: %v", err)
	}
	defer closeFn()
	for i := 0; i < pendingCount; i++ {
		if _, err := coord.Send(context.Background(), handoff.SendRequest{
			Type:    handoff.TypeTask,
			From:    handoff.HandoffNode{Mode: "plan"},
			To:      handoff.HandoffNode{Mode: "dev"},
			Summary: markerContent + " task",
			Actor:   "plan",
		}); err != nil {
			t.Fatalf("seed Send: %v", err)
		}
	}
}

func doJSONReq(t *testing.T, handler http.Handler, method, target string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal body: %v", err)
		}
		reader = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, target, reader)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func assertVaultList(t *testing.T, h http.Handler, idA, idB, idC string) {
	t.Helper()
	rec := doJSONReq(t, h, http.MethodGet, "/api/vaults", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/vaults = %d", rec.Code)
	}
	var listResp schema.VaultListResponse
	mustDecodeJSON(t, rec.Body.Bytes(), &listResp)
	if listResp.DefaultVaultID != idA {
		t.Errorf("default_vault_id = %q, want %q", listResp.DefaultVaultID, idA)
	}
	byID := map[string]schema.VaultSummary{}
	for _, v := range listResp.Vaults {
		byID[v.ID] = v
	}
	if vA, ok := byID[idA]; !ok || vA.PendingApprovalCount != 1 || vA.ActiveSessions != 2 || vA.BlockedSessions != 1 {
		t.Errorf("unexpected vault A summary: %+v", vA)
	}
	if vB, ok := byID[idB]; !ok || vB.Source != schema.VaultSourceActiveSession || vB.PendingApprovalCount != 2 || vB.ActiveSessions != 1 {
		t.Errorf("unexpected vault B summary: %+v", vB)
	}
	if vC, ok := byID[idC]; !ok || vC.Source != schema.VaultSourceRegistered || vC.PendingApprovalCount != 0 {
		t.Errorf("unexpected vault C summary: %+v", vC)
	}
}

func assertLazyDBNoCreate(t *testing.T, h http.Handler, idC, wsC string) {
	t.Helper()
	// Lazy DB invariant: reading overview & threads of uninitialized wsC must NOT create .guard/state.db.
	if r := doJSONReq(t, h, http.MethodGet, "/api/overview?vault="+idC, nil); r.Code != http.StatusOK {
		t.Errorf("GET /api/overview?vault=C = %d", r.Code)
	}
	if r := doJSONReq(t, h, http.MethodGet, "/api/threads?vault="+idC, nil); r.Code != http.StatusOK {
		t.Errorf("GET /api/threads?vault=C = %d", r.Code)
	}
	if _, err := os.Stat(filepath.Join(wsC, ".guard", "state.db")); !os.IsNotExist(err) {
		t.Errorf("uninitialized vault C must NOT have .guard/state.db created on read, stat err=%v", err)
	}
}

func assertVaultResourceIsolation(t *testing.T, h http.Handler, idA, idB string) {
	t.Helper()
	var tA, tB schema.ThreadListResponse
	mustDecodeJSON(t, doJSONReq(t, h, http.MethodGet, "/api/threads?vault="+idA, nil).Body.Bytes(), &tA)
	mustDecodeJSON(t, doJSONReq(t, h, http.MethodGet, "/api/threads?vault="+idB, nil).Body.Bytes(), &tB)
	if len(tA.Threads) != 1 || len(tB.Threads) != 2 {
		t.Errorf("thread isolation failed: len(A)=%d len(B)=%d, want 1 and 2", len(tA.Threads), len(tB.Threads))
	}

	var sA, sB schema.SessionListResponse
	mustDecodeJSON(t, doJSONReq(t, h, http.MethodGet, "/api/sessions?vault="+idA, nil).Body.Bytes(), &sA)
	mustDecodeJSON(t, doJSONReq(t, h, http.MethodGet, "/api/sessions?vault="+idB, nil).Body.Bytes(), &sB)
	if len(sA.Sessions) != 2 || len(sB.Sessions) != 1 || sB.Sessions[0].ID != "sess-b-1" {
		t.Errorf("session isolation failed: A=%+v B=%+v", sA.Sessions, sB.Sessions)
	}

	polA := doJSONReq(t, h, http.MethodGet, "/api/policies?vault="+idA, nil).Body.String()
	polB := doJSONReq(t, h, http.MethodGet, "/api/policies?vault="+idB, nil).Body.String()
	if !strings.Contains(polA, "rule-vault-a") || strings.Contains(polA, "rule-vault-b") {
		t.Errorf("policy A isolation failed: %s", polA)
	}
	if !strings.Contains(polB, "rule-vault-b") || strings.Contains(polB, "rule-vault-a") {
		t.Errorf("policy B isolation failed: %s", polB)
	}

	fileA := doJSONReq(t, h, http.MethodGet, "/api/files?path=README.md&vault="+idA, nil).Body.String()
	fileB := doJSONReq(t, h, http.MethodGet, "/api/files?path=README.md&vault="+idB, nil).Body.String()
	if !strings.Contains(fileA, "VAULT_A_CONTENT") || !strings.Contains(fileB, "VAULT_B_CONTENT") {
		t.Errorf("file isolation failed: A=%s B=%s", fileA, fileB)
	}
}

func assertCrossVault404AndConcurrentResolve(t *testing.T, h http.Handler, idA, idB string) {
	t.Helper()
	// Cross-vault session lookup/reset -> HTTP 404.
	if rec := doJSONReq(t, h, http.MethodGet, "/api/sessions/sess-b-1/policy?vault="+idA, nil); rec.Code != http.StatusNotFound {
		t.Errorf("cross-vault session policy = %d, want 404", rec.Code)
	}
	if rec := doJSONReq(t, h, http.MethodPost, "/api/sessions/sess-b-1/reset?vault="+idA, nil); rec.Code != http.StatusNotFound {
		t.Errorf("cross-vault session reset = %d, want 404", rec.Code)
	}
	// Control check: owning vault reset succeeds with HTTP 200.
	if rec := doJSONReq(t, h, http.MethodPost, "/api/sessions/sess-b-1/reset?vault="+idB, nil); rec.Code != http.StatusOK {
		t.Errorf("same-vault session reset = %d body=%s, want 200", rec.Code, rec.Body.String())
	}
	// Unknown vault -> HTTP 404.
	if rec := doJSONReq(t, h, http.MethodGet, "/api/overview?vault=000000000000", nil); rec.Code != http.StatusNotFound {
		t.Errorf("unknown vault overview = %d, want 404", rec.Code)
	}

	// Concurrent Resolve race check.
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if r := doJSONReq(t, h, http.MethodGet, "/api/overview?vault="+idB, nil); r.Code != http.StatusOK {
				t.Errorf("concurrent overview B = %d", r.Code)
			}
		}()
	}
	wg.Wait()
}

func assertVaultCRUD(t *testing.T, h http.Handler, idA, idC, wsC string) {
	t.Helper()
	if rec := doJSONReq(t, h, http.MethodGet, "/api/vaults/"+idC, nil); rec.Code != http.StatusOK {
		t.Errorf("GET /api/vaults/C = %d, want 200", rec.Code)
	}
	if rec := doJSONReq(t, h, http.MethodGet, "/api/vaults/000000000000", nil); rec.Code != http.StatusNotFound {
		t.Errorf("GET /api/vaults/missing = %d, want 404", rec.Code)
	}
	if rec := doJSONReq(t, h, http.MethodPatch, "/api/vaults/"+idC, schema.UpdateVaultRequest{}); rec.Code != http.StatusBadRequest {
		t.Errorf("PATCH /api/vaults/C (empty) = %d, want 400", rec.Code)
	}
	newName := "Renamed C"
	pinned := true
	if rec := doJSONReq(t, h, http.MethodPatch, "/api/vaults/"+idC, schema.UpdateVaultRequest{Name: &newName, Pinned: &pinned}); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Renamed C") {
		t.Errorf("PATCH /api/vaults/C = %d body=%s, want 200 with Renamed C", rec.Code, rec.Body.String())
	}
	if rec := doJSONReq(t, h, http.MethodPatch, "/api/vaults/000000000000", schema.UpdateVaultRequest{Name: &newName}); rec.Code != http.StatusNotFound {
		t.Errorf("PATCH /api/vaults/missing = %d, want 404", rec.Code)
	}
	if rec := doJSONReq(t, h, http.MethodDelete, "/api/vaults/"+idC, nil); rec.Code != http.StatusOK {
		t.Errorf("DELETE /api/vaults/C = %d body=%s, want 200", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(wsC); err != nil {
		t.Errorf("DELETE /api/vaults/C must not remove disk dir: %v", err)
	}
	if rec := doJSONReq(t, h, http.MethodDelete, "/api/vaults/"+idA, nil); rec.Code != http.StatusBadRequest {
		t.Errorf("DELETE /api/vaults/A (non-registered default) = %d, want 400", rec.Code)
	}
	if rec := doJSONReq(t, h, http.MethodDelete, "/api/vaults/000000000000", nil); rec.Code != http.StatusNotFound {
		t.Errorf("DELETE /api/vaults/missing = %d, want 404", rec.Code)
	}
}

func TestWebMultiVault_Isolation_CRUD_LazyDB_AndCrossVault404(t *testing.T) {
	sessMgr := session.NewManager(t.TempDir())
	wsA := t.TempDir()
	wsB := t.TempDir()
	wsC := t.TempDir() // uninitialized: NO .guard/state.db
	regPath := filepath.Join(t.TempDir(), "workspaces.json")

	seedVaultWorkspace(t, wsA, "VAULT_A_CONTENT", "rule-vault-a", 1, sessMgr)
	seedVaultWorkspace(t, wsB, "VAULT_B_CONTENT", "rule-vault-b", 2, sessMgr)

	for _, s := range []*session.Session{
		{ID: "sess-a-1", Mode: "DEV", PID: os.Getpid(), Workspace: wsA},
		{ID: "sess-a-2", Mode: "TEST", PID: os.Getpid(), Workspace: wsA},
		{ID: "sess-b-1", Mode: "DEV", PID: os.Getpid(), Workspace: wsB},
	} {
		if err := sessMgr.Create(s); err != nil {
			t.Fatalf("Create %s: %v", s.ID, err)
		}
	}
	if _, err := sessMgr.AppendEvent("sess-a-2", session.Event{
		Decision: "deny", Tool: "edit_file", Target: "x.go", Reason: "blocked",
	}); err != nil {
		t.Fatalf("AppendEvent: %v", err)
	}

	coordA, closeA, err := openCoordForWorkspace(t, wsA, sessMgr, nil, nil)
	if err != nil {
		t.Fatalf("openCoord A: %v", err)
	}
	defer closeA()

	srv, err := web.NewServer(contract.ServerConfig{
		Addr:              "127.0.0.1:0",
		SessionManager:    sessMgr,
		Coordinator:       coordA,
		WorkspaceRoot:     wsA,
		HasValidWorkspace: false,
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

	// POST /api/vaults validation & idempotency.
	if rec := doJSONReq(t, h, http.MethodPost, "/api/vaults", schema.RegisterVaultRequest{Path: "/"}); rec.Code != http.StatusBadRequest {
		t.Errorf("POST /api/vaults (/) = %d, want 400", rec.Code)
	}
	if rec := doJSONReq(t, h, http.MethodPost, "/api/vaults", schema.RegisterVaultRequest{Path: filepath.Join(t.TempDir(), "missing")}); rec.Code != http.StatusBadRequest {
		t.Errorf("POST /api/vaults (missing) = %d, want 400", rec.Code)
	}
	if rec := doJSONReq(t, h, http.MethodPost, "/api/vaults", schema.RegisterVaultRequest{Path: wsC, Name: "Vault C"}); rec.Code != http.StatusCreated {
		t.Fatalf("POST /api/vaults (wsC) = %d body=%s, want 201", rec.Code, rec.Body.String())
	}
	if rec := doJSONReq(t, h, http.MethodPost, "/api/vaults", schema.RegisterVaultRequest{Path: wsC, Name: "Vault C Updated"}); rec.Code != http.StatusOK {
		t.Fatalf("POST /api/vaults (wsC repeat) = %d body=%s, want 200", rec.Code, rec.Body.String())
	}

	idA, idB, idC := vault.VaultID(wsA), vault.VaultID(wsB), vault.VaultID(wsC)
	assertVaultList(t, h, idA, idB, idC)
	assertLazyDBNoCreate(t, h, idC, wsC)
	assertVaultResourceIsolation(t, h, idA, idB)
	assertCrossVault404AndConcurrentResolve(t, h, idA, idB)
	assertVaultCRUD(t, h, idA, idC, wsC)
}

func reserveLoopbackAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	addr := ln.Addr().String()
	mustClose(t, ln)
	return addr
}

func waitServerReady(t *testing.T, client *http.Client, baseURL string) {
	t.Helper()
	for i := 0; i < 40; i++ {
		resp, err := client.Get(baseURL + "/api/vaults")
		if err == nil {
			if closeErr := resp.Body.Close(); closeErr != nil {
				t.Errorf("close ready resp: %v", closeErr)
			}
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("server failed to become ready on %s", baseURL)
}

func expectSSEEvent(t *testing.T, body io.Reader, wantEvent string) {
	t.Helper()
	scanner := bufio.NewScanner(body)
	target := "event: " + wantEvent
	for scanner.Scan() {
		if strings.TrimSpace(scanner.Text()) == target {
			return
		}
	}
	t.Fatalf("did not receive %q on SSE stream (scanner err=%v)", target, scanner.Err())
}

func registerAndOpenVaultHTTP(t *testing.T, client *http.Client, baseURL, wsPath string) {
	t.Helper()
	regBody, err := json.Marshal(schema.RegisterVaultRequest{Path: wsPath, Name: "Vault B"})
	if err != nil {
		t.Fatalf("marshal RegisterVaultRequest: %v", err)
	}
	postResp, err := client.Post(baseURL+"/api/vaults", "application/json", bytes.NewReader(regBody))
	if err != nil {
		t.Fatalf("POST /api/vaults: %v", err)
	}
	if closeErr := postResp.Body.Close(); closeErr != nil {
		t.Errorf("close postResp: %v", closeErr)
	}

	threadsResp, err := client.Get(baseURL + "/api/threads?vault=" + vault.VaultID(wsPath))
	if err != nil {
		t.Fatalf("GET /api/threads?vault=B: %v", err)
	}
	if closeErr := threadsResp.Body.Close(); closeErr != nil {
		t.Errorf("close threadsResp: %v", closeErr)
	}
}

func TestWebMultiVault_SSEVaultsUpdated_AndShutdownCleanup(t *testing.T) {
	sessMgr := session.NewManager(t.TempDir())
	wsA := t.TempDir()
	wsB := t.TempDir()
	regPath := filepath.Join(t.TempDir(), "workspaces.json")

	seedVaultWorkspace(t, wsA, "VAULT_A", "rule-a", 1, sessMgr)
	seedVaultWorkspace(t, wsB, "VAULT_B", "rule-b", 1, sessMgr)

	coordA, closeA, err := openCoordForWorkspace(t, wsA, sessMgr, nil, nil)
	if err != nil {
		t.Fatalf("openCoord A: %v", err)
	}
	defer closeA()

	var opened, closed atomic.Int32
	addr := reserveLoopbackAddr(t)

	srv, err := web.NewServer(contract.ServerConfig{
		Addr:              addr,
		SessionManager:    sessMgr,
		Coordinator:       coordA,
		WorkspaceRoot:     wsA,
		HasValidWorkspace: true,
		VaultRegistryPath: regPath,
		CoordinatorFactory: func(workspaceRoot string) (handoff.Coordinator, func(), error) {
			return openCoordForWorkspace(t, workspaceRoot, sessMgr, &opened, &closed)
		},
		PollInterval: 40 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	errCh := make(chan error, 1)
	go func() {
		errCh <- srv.Start(ctx)
	}()

	httpClient := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}
	baseURL := "http://" + addr
	waitServerReady(t, httpClient, baseURL)

	sseCtx, sseCancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer sseCancel()
	sseReq, err := http.NewRequestWithContext(sseCtx, http.MethodGet, baseURL+"/api/events?vault="+vault.VaultID(wsA), nil)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	sseResp, err := httpClient.Do(sseReq)
	if err != nil {
		t.Fatalf("SSE connect: %v", err)
	}

	registerAndOpenVaultHTTP(t, httpClient, baseURL, wsB)

	expectSSEEvent(t, sseResp.Body, "vaults_updated")
	sseCancel()
	if closeErr := sseResp.Body.Close(); closeErr != nil {
		t.Errorf("close sseResp: %v", closeErr)
	}

	cancel()
	select {
	case startErr := <-errCh:
		if startErr != nil {
			t.Errorf("Start returned unexpected error: %v", startErr)
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("server did not shut down within 3s")
	}

	if opened.Load() == 0 {
		t.Errorf("expected CoordinatorFactory to have opened at least 1 dynamic vault store")
	}
	if closed.Load() != opened.Load() {
		t.Errorf("SQLite store cleanup mismatch: opened=%d closed=%d", opened.Load(), closed.Load())
	}
}
