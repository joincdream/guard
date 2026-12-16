package web_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"guard/internal/adapters/web"
	"guard/internal/adapters/web/contract"
	"guard/internal/adapters/web/contract/schema"
	"guard/internal/hub/handoff"
	"guard/internal/hub/session"
)

type apiTestEnv struct {
	ws      string
	mgr     *session.Manager
	coord   handoff.Coordinator
	srv     contract.Server
	httpSrv *httptest.Server
}

func closeMust(t *testing.T, c io.Closer) {
	t.Helper()
	if err := c.Close(); err != nil {
		t.Errorf("close failed: %v", err)
	}
}

func readAllMust(t *testing.T, r io.Reader) []byte {
	t.Helper()
	b, err := io.ReadAll(r)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	return b
}

func newAPITestEnv(t *testing.T) *apiTestEnv {
	t.Helper()
	ws := t.TempDir()
	mgr := session.NewManager(filepath.Join(t.TempDir(), "sessions"))

	store, err := handoff.NewSQLiteStore(filepath.Join(ws, ".guard", "state.db"))
	if err != nil {
		t.Fatalf("NewSQLiteStore: %v", err)
	}
	t.Cleanup(func() { closeMust(t, store) })

	board, err := handoff.NewMarkdownBoardWriter(filepath.Join(ws, ".guard", "board"))
	if err != nil {
		t.Fatalf("NewMarkdownBoardWriter: %v", err)
	}

	coord, err := handoff.NewCoordinator(store, board, mgr, ws, nil, handoff.TrustPolicy{
		DefaultApproval: "manual",
	})
	if err != nil {
		t.Fatalf("NewCoordinator: %v", err)
	}

	srv, err := web.NewServer(contract.ServerConfig{
		Addr:           "127.0.0.1:0",
		SessionManager: mgr,
		Coordinator:    coord,
		WorkspaceRoot:  ws,
		PollInterval:   30 * time.Millisecond,
		Logger:         slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	if err != nil {
		t.Fatalf("web.NewServer: %v", err)
	}

	httpSrv := httptest.NewServer(srv.Handler())
	t.Cleanup(httpSrv.Close)

	return &apiTestEnv{ws: ws, mgr: mgr, coord: coord, srv: srv, httpSrv: httpSrv}
}

func decodeStrict[T any](t *testing.T, body io.Reader) T {
	t.Helper()
	raw := readAllMust(t, body)
	var out T
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&out); err != nil {
		t.Fatalf("strict JSON decode into %T failed: %v\nbody=%s", out, err, string(raw))
	}
	return out
}

func doJSONRequest(t *testing.T, method, url string, payload any, origin string) *http.Response {
	t.Helper()
	var body io.Reader
	if payload != nil {
		switch v := payload.(type) {
		case string:
			body = strings.NewReader(v)
		default:
			b, err := json.Marshal(payload)
			if err != nil {
				t.Fatalf("marshal payload: %v", err)
			}
			body = bytes.NewReader(b)
		}
	}
	req, err := http.NewRequest(method, url, body)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s failed: %v", method, url, err)
	}
	return resp
}

func doExpectJSON[T any](t *testing.T, method, url string, payload any, origin string, wantStatus int) T {
	t.Helper()
	resp := doJSONRequest(t, method, url, payload, origin)
	defer closeMust(t, resp.Body)
	if resp.StatusCode != wantStatus {
		t.Fatalf("%s %s: expected %d, got %d body=%s", method, url, wantStatus, resp.StatusCode, string(readAllMust(t, resp.Body)))
	}
	return decodeStrict[T](t, resp.Body)
}

func TestNewServer_ConfigValidation(t *testing.T) {
	ws := t.TempDir()
	mgr := session.NewManager(filepath.Join(t.TempDir(), "sessions"))
	store, err := handoff.NewSQLiteStore(filepath.Join(ws, ".guard", "state.db"))
	if err != nil {
		t.Fatalf("NewSQLiteStore: %v", err)
	}
	defer closeMust(t, store)

	board, err := handoff.NewMarkdownBoardWriter(filepath.Join(ws, ".guard", "board"))
	if err != nil {
		t.Fatalf("NewMarkdownBoardWriter: %v", err)
	}
	coord, err := handoff.NewCoordinator(store, board, mgr, ws, nil, handoff.TrustPolicy{})
	if err != nil {
		t.Fatalf("NewCoordinator: %v", err)
	}

	cases := []struct {
		name string
		cfg  contract.ServerConfig
	}{
		{"missing SessionManager", contract.ServerConfig{Coordinator: coord, WorkspaceRoot: ws}},
		{"missing Coordinator", contract.ServerConfig{SessionManager: mgr, WorkspaceRoot: ws}},
		{"missing WorkspaceRoot", contract.ServerConfig{SessionManager: mgr, Coordinator: coord}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv, err := web.NewServer(tc.cfg)
			if err == nil || srv != nil {
				t.Errorf("expected error and nil server, got srv=%v err=%v", srv, err)
			}
		})
	}
}

func seedTestSessions(t *testing.T, env *apiTestEnv) {
	t.Helper()
	for _, s := range []*session.Session{
		{ID: "dev-01", Mode: "DEV", PID: os.Getpid(), Workspace: env.ws},
		{ID: "plan-01", Mode: "PLAN", PID: os.Getpid(), Workspace: env.ws},
	} {
		if err := env.mgr.Create(s); err != nil {
			t.Fatalf("create %s: %v", s.ID, err)
		}
	}
}

func TestAPI_OverviewThreadsAndMessageLifecycle(t *testing.T) {
	env := newAPITestEnv(t)
	seedTestSessions(t, env)

	sent := doExpectJSON[schema.Message](t, http.MethodPost, env.httpSrv.URL+"/api/messages", schema.SendMessageRequest{
		Type:    "task",
		From:    schema.NodeRef{Mode: "plan", SessionID: "plan-01"},
		To:      schema.NodeRef{Mode: "dev", SessionID: "dev-01"},
		Summary: "Implement contract API",
		Details: &schema.MessageDetails{
			Goal:               "Deliver web backend",
			AcceptanceCriteria: []string{"all tests pass"},
		},
		Targets: []string{"internal/adapters/web/internal/api/**"},
	}, "http://127.0.0.1:8787", http.StatusCreated)
	if sent.ID == "" || sent.RootID == "" || sent.Status != string(handoff.StatusPendingApproval) {
		t.Fatalf("unexpected sent message: %+v", sent)
	}

	ov := doExpectJSON[schema.OverviewResponse](t, http.MethodGet, env.httpSrv.URL+"/api/overview", nil, "", http.StatusOK)
	if ov.PendingApprovalCount != 1 || ov.ActiveSessions != 2 {
		t.Errorf("unexpected overview: %+v", ov)
	}

	threads := doExpectJSON[schema.ThreadListResponse](t, http.MethodGet, env.httpSrv.URL+"/api/threads?box=pending_approval", nil, "", http.StatusOK)
	if len(threads.Threads) != 1 || threads.Threads[0].RootID != sent.RootID || !threads.Threads[0].HasPendingApproval {
		t.Errorf("unexpected threads: %+v", threads)
	}

	detail := doExpectJSON[schema.ThreadDetailResponse](t, http.MethodGet, env.httpSrv.URL+"/api/threads/"+sent.RootID, nil, "", http.StatusOK)
	if detail.RootID != sent.RootID || len(detail.Messages) != 1 {
		t.Errorf("unexpected thread detail: %+v", detail)
	}

	appr := doExpectJSON[schema.ApproveMessageResponse](t, http.MethodPost, env.httpSrv.URL+"/api/messages/"+sent.ID+"/approve", nil, "http://localhost:5173", http.StatusOK)
	if appr.Message.Status != string(handoff.StatusSent) {
		t.Errorf("expected sent status, got %+v", appr)
	}

	verifyCloseReopenDeleteFlow(t, env, sent.RootID)
	verifyRejectFlow(t, env)
}

func verifyCloseReopenDeleteFlow(t *testing.T, env *apiTestEnv, rootID string) {
	t.Helper()
	// BE-API-01: Close -> Reopen
	closed := doExpectJSON[schema.ThreadStateResponse](t, http.MethodPost, env.httpSrv.URL+"/api/threads/"+rootID+"/close", nil, "http://127.0.0.1:8787", http.StatusOK)
	if closed.Status != "closed" {
		t.Errorf("BE-API-01 expected closed status, got %+v", closed)
	}
	reopened := doExpectJSON[schema.ThreadStateResponse](t, http.MethodPost, env.httpSrv.URL+"/api/threads/"+rootID+"/reopen", nil, "http://127.0.0.1:8787", http.StatusOK)
	if reopened.Status != "open" {
		t.Errorf("BE-API-01 expected open status, got %+v", reopened)
	}

	// 후속 메시지 추가 후 개별 삭제 및 스레드 삭제 (BE-API-02, BE-API-03)
	child := doExpectJSON[schema.Message](t, http.MethodPost, env.httpSrv.URL+"/api/messages", schema.SendMessageRequest{
		ThreadID: rootID, Type: "verify",
		From: schema.NodeRef{Mode: "dev", SessionID: "dev-01"},
		To:   schema.NodeRef{Mode: "test"}, Summary: "follow-up verify",
	}, "", http.StatusCreated)
	delMsg := doExpectJSON[schema.DeleteResponse](t, http.MethodDelete, env.httpSrv.URL+"/api/messages/"+child.ID, nil, "", http.StatusOK)
	if delMsg.DeletedID != child.ID {
		t.Errorf("BE-API-03 unexpected delete message response: %+v", delMsg)
	}

	delThread := doExpectJSON[schema.DeleteResponse](t, http.MethodDelete, env.httpSrv.URL+"/api/threads/"+rootID, nil, "", http.StatusOK)
	if delThread.DeletedID != rootID {
		t.Errorf("BE-API-02 unexpected delete thread response: %+v", delThread)
	}
	doExpectJSON[schema.ErrorResponse](t, http.MethodGet, env.httpSrv.URL+"/api/threads/"+rootID, nil, "", http.StatusNotFound)
}

func verifyRejectFlow(t *testing.T, env *apiTestEnv) {
	t.Helper()
	msg2 := doExpectJSON[schema.Message](t, http.MethodPost, env.httpSrv.URL+"/api/messages", schema.SendMessageRequest{
		Type: "task", From: schema.NodeRef{Mode: "plan"}, To: schema.NodeRef{Mode: "dev"}, Summary: "reject target",
	}, "", http.StatusCreated)
	rejResp := doExpectJSON[schema.RejectMessageResponse](t, http.MethodPost, env.httpSrv.URL+"/api/messages/"+msg2.ID+"/reject", schema.RejectMessageRequest{
		Reason: "scope too broad",
	}, "", http.StatusOK)
	if rejResp.Message.Status != string(handoff.StatusRejected) || rejResp.Message.RejectReason != "scope too broad" {
		t.Errorf("expected rejected with reason, got %+v", rejResp)
	}
}

func TestAPI_SessionsPolicyReset(t *testing.T) {
	env := newAPITestEnv(t)

	if err := env.mgr.Create(&session.Session{
		ID: "dev-sess", Mode: "DEV", PID: os.Getpid(), Workspace: env.ws,
	}); err != nil {
		t.Fatalf("create session: %v", err)
	}
	if _, err := env.mgr.AppendEvent("dev-sess", session.Event{
		Decision: "deny", Tool: "edit_file", Target: "contract/server.go", Reason: "locked",
	}); err != nil {
		t.Fatalf("append event: %v", err)
	}

	sList := doExpectJSON[schema.SessionListResponse](t, http.MethodGet, env.httpSrv.URL+"/api/sessions", nil, "", http.StatusOK)
	if len(sList.Sessions) != 1 || sList.Sessions[0].ID != "dev-sess" {
		t.Errorf("unexpected sessions: %+v", sList)
	}

	pol := doExpectJSON[schema.SessionPolicyResponse](t, http.MethodGet, env.httpSrv.URL+"/api/sessions/dev-sess/policy", nil, "", http.StatusOK)
	if pol.SessionID != "dev-sess" || pol.Mode != "DEV" {
		t.Errorf("unexpected policy: %+v", pol)
	}

	rst := doExpectJSON[schema.ResetViolationsResponse](t, http.MethodPost, env.httpSrv.URL+"/api/sessions/dev-sess/reset", nil, "", http.StatusOK)
	if rst.SessionID != "dev-sess" || rst.ViolationCount != 0 {
		t.Errorf("unexpected reset response: %+v", rst)
	}
}

func TestAPI_ReadWorkspaceFile(t *testing.T) {
	env := newAPITestEnv(t)

	if err := os.MkdirAll(filepath.Join(env.ws, "doc"), 0o750); err != nil {
		t.Fatalf("mkdir doc: %v", err)
	}
	if err := os.WriteFile(filepath.Join(env.ws, "doc", "spec.md"), []byte("# Spec\n"), 0o600); err != nil {
		t.Fatalf("write spec.md: %v", err)
	}

	fc := doExpectJSON[schema.FileContentResponse](t, http.MethodGet, env.httpSrv.URL+"/api/files?path=doc/spec.md", nil, "", http.StatusOK)
	if fc.Path != "doc/spec.md" || fc.Content != "# Spec\n" {
		t.Errorf("unexpected file response: %+v", fc)
	}
}

func TestAPI_DomainErrorStatusMapping(t *testing.T) {
	env := newAPITestEnv(t)

	seedMsg := doExpectJSON[schema.Message](t, http.MethodPost, env.httpSrv.URL+"/api/messages", schema.SendMessageRequest{
		Type: "task", From: schema.NodeRef{Mode: "plan"}, To: schema.NodeRef{Mode: "dev"}, Summary: "conflict seed",
	}, "", http.StatusCreated)
	doExpectJSON[schema.ApproveMessageResponse](t, http.MethodPost, env.httpSrv.URL+"/api/messages/"+seedMsg.ID+"/approve", nil, "", http.StatusOK)

	if err := os.WriteFile(filepath.Join(env.ws, "huge.bin"), bytes.Repeat([]byte("x"), (1<<20)+10), 0o600); err != nil {
		t.Fatalf("write huge.bin: %v", err)
	}

	cases := []struct {
		name       string
		method     string
		path       string
		payload    any
		origin     string
		wantStatus int
		wantCode   schema.ErrorCode
	}{
		{
			name: "400 malformed JSON", method: http.MethodPost, path: "/api/messages",
			payload: "{bad-json", wantStatus: http.StatusBadRequest, wantCode: schema.ErrCodeInvalidInput,
		},
		{
			name: "400 missing required fields on Send", method: http.MethodPost, path: "/api/messages",
			payload: schema.SendMessageRequest{}, wantStatus: http.StatusBadRequest, wantCode: schema.ErrCodeInvalidInput,
		},
		{
			name: "400 blank reject reason", method: http.MethodPost, path: "/api/messages/" + seedMsg.ID + "/reject",
			payload: schema.RejectMessageRequest{Reason: "   "}, wantStatus: http.StatusBadRequest, wantCode: schema.ErrCodeInvalidInput,
		},
		{
			name: "400 empty file path query", method: http.MethodGet, path: "/api/files",
			wantStatus: http.StatusBadRequest, wantCode: schema.ErrCodeInvalidInput,
		},
		{
			name: "403 forbidden external origin", method: http.MethodPost, path: "/api/messages",
			payload: schema.SendMessageRequest{Type: "task", To: schema.NodeRef{Mode: "dev"}, Summary: "x"},
			origin:  "https://evil.example.com", wantStatus: http.StatusForbidden, wantCode: schema.ErrCodeForbiddenOrigin,
		},
		{
			name: "403 path outside workspace", method: http.MethodGet, path: "/api/files?path=../outside.txt",
			wantStatus: http.StatusForbidden, wantCode: schema.ErrCodePathOutsideWorkspace,
		},
		{
			name: "404 missing thread", method: http.MethodGet, path: "/api/threads/hnd-missing",
			wantStatus: http.StatusNotFound, wantCode: schema.ErrCodeNotFound,
		},
		{
			name: "404 missing session policy", method: http.MethodGet, path: "/api/sessions/no-such-sess/policy",
			wantStatus: http.StatusNotFound, wantCode: schema.ErrCodeNotFound,
		},
		{
			name: "404 missing file", method: http.MethodGet, path: "/api/files?path=missing.md",
			wantStatus: http.StatusNotFound, wantCode: schema.ErrCodeNotFound,
		},
		{
			name: "409 duplicate approve", method: http.MethodPost, path: "/api/messages/" + seedMsg.ID + "/approve",
			wantStatus: http.StatusConflict, wantCode: schema.ErrCodeInvalidTransition,
		},
		{
			name: "413 file too large", method: http.MethodGet, path: "/api/files?path=huge.bin",
			wantStatus: http.StatusRequestEntityTooLarge, wantCode: schema.ErrCodeFileTooLarge,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			errResp := doExpectJSON[schema.ErrorResponse](t, tc.method, env.httpSrv.URL+tc.path, tc.payload, tc.origin, tc.wantStatus)
			if errResp.Error.Code != tc.wantCode {
				t.Errorf("expected error code %q, got %q (msg=%q)", tc.wantCode, errResp.Error.Code, errResp.Error.Message)
			}
		})
	}
}

type rawSSE struct {
	event string
	data  string
}

func startSSEReader(r io.Reader) <-chan rawSSE {
	ch := make(chan rawSSE, 16)
	go func() {
		scanner := bufio.NewScanner(r)
		var cur rawSSE
		for scanner.Scan() {
			line := scanner.Text()
			switch {
			case strings.HasPrefix(line, "event:"):
				cur.event = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
			case strings.HasPrefix(line, "data:"):
				cur.data = strings.TrimSpace(strings.TrimPrefix(line, "data:"))
			case line == "":
				if cur.event != "" || cur.data != "" {
					ch <- cur
					cur = rawSSE{}
				}
			}
		}
	}()
	return ch
}

func assertSSEHeaders(t *testing.T, h http.Header) {
	t.Helper()
	if ct := h.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		t.Errorf("expected Content-Type text/event-stream, got %q", ct)
	}
	if cc := h.Get("Cache-Control"); !strings.Contains(cc, "no-cache") {
		t.Errorf("expected Cache-Control no-cache, got %q", cc)
	}
	if xb := h.Get("X-Accel-Buffering"); xb != "no" {
		t.Errorf("expected X-Accel-Buffering no, got %q", xb)
	}
}

func TestAPI_SSE_SnapshotAndLiveEvents(t *testing.T) {
	env := newAPITestEnv(t)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, env.httpSrv.URL+"/api/events", nil)
	if err != nil {
		t.Fatalf("new SSE request: %v", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET /api/events failed: %v", err)
	}
	defer closeMust(t, resp.Body)

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 OK for SSE, got %d", resp.StatusCode)
	}
	assertSSEHeaders(t, resp.Header)

	eventsCh := startSSEReader(resp.Body)

	select {
	case ev := <-eventsCh:
		if ev.event != string(schema.SSEEventSnapshot) {
			t.Fatalf("expected first SSE event 'snapshot', got %q (data=%s)", ev.event, ev.data)
		}
		_ = decodeStrict[schema.SnapshotEventData](t, strings.NewReader(ev.data))
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for initial snapshot SSE event")
	}

	doExpectJSON[schema.Message](t, http.MethodPost, env.httpSrv.URL+"/api/messages", schema.SendMessageRequest{
		Type: "task", From: schema.NodeRef{Mode: "plan"}, To: schema.NodeRef{Mode: "dev"}, Summary: "trigger sse",
	}, "", http.StatusCreated)

	deadline := time.After(2 * time.Second)
	for {
		select {
		case ev := <-eventsCh:
			switch ev.event {
			case string(schema.SSEEventHandoffsUpdated):
				_ = decodeStrict[schema.HandoffsUpdatedEventData](t, strings.NewReader(ev.data))
				return
			case string(schema.SSEEventApprovalRequired):
				_ = decodeStrict[schema.ApprovalRequiredEventData](t, strings.NewReader(ev.data))
				return
			}
		case <-deadline:
			t.Fatalf("timed out waiting for live SSE event (handoffs_updated/approval_required) after POST /api/messages")
		}
	}
}

func TestAPI_StaticAssetsAndSPAFallback(t *testing.T) {
	env := newAPITestEnv(t)

	for _, path := range []string{"/", "/threads/hnd-123"} {
		resp := doJSONRequest(t, http.MethodGet, env.httpSrv.URL+path, nil, "")
		body := readAllMust(t, resp.Body)
		if err := resp.Body.Close(); err != nil {
			t.Errorf("close body for %s: %v", path, err)
		}
		if resp.StatusCode != http.StatusOK {
			t.Errorf("GET %s: expected 200 OK, got %d", path, resp.StatusCode)
		}
		if len(body) == 0 {
			t.Errorf("GET %s: expected non-empty SPA HTML body", path)
		}
	}

	notFound := doJSONRequest(t, http.MethodGet, env.httpSrv.URL+"/api/does-not-exist", nil, "")
	if err := notFound.Body.Close(); err != nil {
		t.Errorf("close notFound body: %v", err)
	}
	if notFound.StatusCode != http.StatusNotFound {
		t.Errorf("GET /api/does-not-exist: expected 404, got %d", notFound.StatusCode)
	}
}

func TestAPI_V3ThreadErrorsAndLegacyRemoved(t *testing.T) {
	env := newAPITestEnv(t)
	seedTestSessions(t, env)

	msg := doExpectJSON[schema.Message](t, http.MethodPost, env.httpSrv.URL+"/api/messages", schema.SendMessageRequest{
		Type: "task", From: schema.NodeRef{Mode: "plan", SessionID: "plan-01"},
		To: schema.NodeRef{Mode: "dev", SessionID: "dev-01"}, Summary: "single msg thread",
	}, "", http.StatusCreated)

	// BE-API-03: 단건 스레드 마지막 메시지 삭제 시 스레드도 404
	delRes := doExpectJSON[schema.DeleteResponse](t, http.MethodDelete, env.httpSrv.URL+"/api/messages/"+msg.ID, nil, "", http.StatusOK)
	if delRes.DeletedID != msg.ID {
		t.Errorf("BE-API-03 unexpected delete response: %+v", delRes)
	}
	doExpectJSON[schema.ErrorResponse](t, http.MethodGet, env.httpSrv.URL+"/api/threads/"+msg.RootID, nil, "", http.StatusNotFound)

	// BE-API-04: 미존재 리소스 404
	for _, tc := range []struct {
		method string
		path   string
	}{
		{http.MethodPost, "/api/threads/hnd-20261205-deadbeef/close"},
		{http.MethodPost, "/api/threads/hnd-20261205-deadbeef/reopen"},
		{http.MethodDelete, "/api/threads/hnd-20261205-deadbeef"},
		{http.MethodDelete, "/api/messages/hnd-20261205-deadbeef"},
	} {
		errResp := doExpectJSON[schema.ErrorResponse](t, tc.method, env.httpSrv.URL+tc.path, nil, "", http.StatusNotFound)
		if errResp.Error.Code != schema.ErrCodeNotFound {
			t.Errorf("BE-API-04 %s %s: want NOT_FOUND, got %+v", tc.method, tc.path, errResp)
		}
	}

	// BE-API-05: SendMessage 미존재 thread_id -> 404
	missingThreadErr := doExpectJSON[schema.ErrorResponse](t, http.MethodPost, env.httpSrv.URL+"/api/messages", schema.SendMessageRequest{
		ThreadID: "hnd-20261205-deadbeef", Type: "task",
		From: schema.NodeRef{Mode: "plan"}, To: schema.NodeRef{Mode: "dev"}, Summary: "missing thread",
	}, "", http.StatusNotFound)
	if missingThreadErr.Error.Code != schema.ErrCodeNotFound {
		t.Errorf("BE-API-05 want NOT_FOUND, got %+v", missingThreadErr)
	}

	// BE-API-06: 레거시 엔드포인트 제거 확인 -> 404 NOT_FOUND
	for _, action := range []string{"ask", "reply", "resolve", "cancel"} {
		errResp := doExpectJSON[schema.ErrorResponse](t, http.MethodPost, env.httpSrv.URL+"/api/messages/"+msg.ID+"/"+action, "{}", "", http.StatusNotFound)
		if errResp.Error.Code != schema.ErrCodeNotFound {
			t.Errorf("BE-API-06 legacy /%s: want 404 NOT_FOUND, got %+v", action, errResp)
		}
	}

	// BE-API-07: Path Traversal 및 잘못된 box 쿼리 -> 400 INVALID_INPUT
	for _, tc := range []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/threads?box=invalid"},
		{http.MethodPost, "/api/threads/..%2Fevil/close"},
		{http.MethodDelete, "/api/threads/..%2Fevil"},
	} {
		errResp := doExpectJSON[schema.ErrorResponse](t, tc.method, env.httpSrv.URL+tc.path, nil, "", http.StatusBadRequest)
		if errResp.Error.Code != schema.ErrCodeInvalidInput {
			t.Errorf("BE-API-07 %s %s: want 400 INVALID_INPUT, got %+v", tc.method, tc.path, errResp)
		}
	}
}

// TC-BE-API-01: RequestID propagation on custom header and generated header error responses.
func TestAPI_AG3_RequestIDPropagation(t *testing.T) {
	env := newAPITestEnv(t)
	seedTestSessions(t, env)
	reqIDRe := regexp.MustCompile(`^req-[0-9a-f]{16}$`)

	// TC-BE-API-01a: custom valid X-Request-Id echoed in header & ErrorDetail.request_id (404).
	req404, err := http.NewRequest(http.MethodGet, env.httpSrv.URL+"/api/threads/hnd-20261205-missing0", nil)
	if err != nil {
		t.Fatalf("new 404 req: %v", err)
	}
	req404.Header.Set(schema.RequestIDHeader, "ui.req-404_test")
	resp404, err := http.DefaultClient.Do(req404)
	if err != nil {
		t.Fatalf("do 404 req: %v", err)
	}
	defer func() { closeMust(t, resp404.Body) }()
	if resp404.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", resp404.StatusCode)
	}
	err404 := decodeStrict[schema.ErrorResponse](t, resp404.Body)
	if hdr := resp404.Header.Get(schema.RequestIDHeader); hdr != "ui.req-404_test" || err404.Error.RequestID != hdr {
		t.Errorf("TC-BE-API-01a request_id mismatch: header=%q body=%q", hdr, err404.Error.RequestID)
	}

	// TC-BE-API-01b: missing X-Request-Id generates req-<16hex> in header & ErrorDetail.request_id (400).
	resp400 := doJSONRequest(t, http.MethodPost, env.httpSrv.URL+"/api/messages", "{broken-json", "")
	defer func() { closeMust(t, resp400.Body) }()
	if resp400.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", resp400.StatusCode)
	}
	err400 := decodeStrict[schema.ErrorResponse](t, resp400.Body)
	hdr400 := resp400.Header.Get(schema.RequestIDHeader)
	if !reqIDRe.MatchString(hdr400) || err400.Error.RequestID != hdr400 {
		t.Errorf("TC-BE-API-01b generated request_id mismatch: header=%q body=%q", hdr400, err400.Error.RequestID)
	}
}

type apiSSEFrame struct {
	event string
	data  string
}

func startAG3SSEReader(r io.Reader) <-chan apiSSEFrame {
	frames := make(chan apiSSEFrame, 32)
	go func() {
		scanner := bufio.NewScanner(r)
		var curEvent, curData string
		for scanner.Scan() {
			line := scanner.Text()
			switch {
			case strings.HasPrefix(line, "event: "):
				curEvent = strings.TrimPrefix(line, "event: ")
			case strings.HasPrefix(line, "data: "):
				curData = strings.TrimPrefix(line, "data: ")
			case line == "" && curEvent != "":
				frames <- apiSSEFrame{event: curEvent, data: curData}
				curEvent, curData = "", ""
			}
		}
		close(frames)
	}()
	return frames
}

func waitForSSEEvent(ctx context.Context, t *testing.T, frames <-chan apiSSEFrame, wantEvent string) apiSSEFrame {
	t.Helper()
	for {
		select {
		case f, ok := <-frames:
			if !ok {
				t.Fatalf("SSE stream closed before receiving %q", wantEvent)
			}
			if f.event == wantEvent {
				return f
			}
		case <-ctx.Done():
			t.Fatalf("timed out waiting for SSE event %q", wantEvent)
		}
	}
}

// TC-BE-API-02 & TC-BE-API-03: Approve push fields and SSE system_log stream.
func TestAPI_AG3_ApprovePushAndSSESystemLog(t *testing.T) {
	env := newAPITestEnv(t)
	seedTestSessions(t, env)

	sseCtx, sseCancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer sseCancel()
	sseReq, err := http.NewRequestWithContext(sseCtx, http.MethodGet, env.httpSrv.URL+"/api/events", nil)
	if err != nil {
		t.Fatalf("new sse req: %v", err)
	}
	sseResp, err := http.DefaultClient.Do(sseReq)
	if err != nil {
		t.Fatalf("open sse: %v", err)
	}
	defer func() {
		if closeErr := sseResp.Body.Close(); closeErr != nil {
			t.Errorf("close sse body: %v", closeErr)
		}
	}()

	frames := startAG3SSEReader(sseResp.Body)
	waitForSSEEvent(sseCtx, t, frames, string(schema.SSEEventSnapshot))

	// TC-BE-API-02: approve message targeting active session without PTY socket -> pushed=false, push_reason=socket_unavailable_or_failed.
	msg := doExpectJSON[schema.Message](t, http.MethodPost, env.httpSrv.URL+"/api/messages", schema.SendMessageRequest{
		Type: "task", From: schema.NodeRef{Mode: "plan", SessionID: "plan-01"},
		To: schema.NodeRef{Mode: "dev", SessionID: "dev-01"}, Summary: "AG-3 approve push check",
	}, "", http.StatusCreated)

	appr := doExpectJSON[schema.ApproveMessageResponse](t, http.MethodPost, env.httpSrv.URL+"/api/messages/"+msg.ID+"/approve", nil, "", http.StatusOK)
	if appr.Pushed || appr.PushReason != "socket_unavailable_or_failed" {
		t.Errorf("TC-BE-API-02 expected pushed=false push_reason=socket_unavailable_or_failed, got %+v", appr)
	}

	// TC-BE-API-03: SSE system_log arrives and strictly decodes into schema.SystemLogEventData.
	sysFrame := waitForSSEEvent(sseCtx, t, frames, string(schema.SSEEventSystemLog))
	logData := decodeStrict[schema.SystemLogEventData](t, strings.NewReader(sysFrame.data))
	if logData.Level != schema.SystemLogInfo || logData.Category != schema.SystemLogCategoryHandoff || logData.Timestamp.IsZero() {
		t.Errorf("TC-BE-API-03 unexpected system_log payload: %+v", logData)
	}
}

func assertRejectPushAndLog(
	sseCtx context.Context,
	t *testing.T,
	env *apiTestEnv,
	frames <-chan apiSSEFrame,
	from schema.NodeRef,
	reason, wantSessionID, wantPushReason string,
) {
	t.Helper()
	msg := doExpectJSON[schema.Message](t, http.MethodPost, env.httpSrv.URL+"/api/messages", schema.SendMessageRequest{
		Type: "verify", From: from,
		To: schema.NodeRef{Mode: "test"}, Summary: "Reject push check " + wantPushReason,
	}, "", http.StatusCreated)

	rej := doExpectJSON[schema.RejectMessageResponse](t, http.MethodPost, env.httpSrv.URL+"/api/messages/"+msg.ID+"/reject", schema.RejectMessageRequest{
		Reason: reason,
	}, "", http.StatusOK)
	if rej.Message.Status != string(handoff.StatusRejected) || rej.Message.RejectReason != reason {
		t.Errorf("unexpected rejected message: %+v", rej)
	}
	if rej.Pushed || rej.SessionID != wantSessionID || rej.PushReason != wantPushReason {
		t.Errorf("expected pushed=false session_id=%q push_reason=%q, got %+v", wantSessionID, wantPushReason, rej)
	}

	sysFrame := waitForSSEEvent(sseCtx, t, frames, string(schema.SSEEventSystemLog))
	logData := decodeStrict[schema.SystemLogEventData](t, strings.NewReader(sysFrame.data))
	if logData.Level != schema.SystemLogInfo || logData.Category != schema.SystemLogCategoryHandoff || logData.Timestamp.IsZero() {
		t.Errorf("unexpected reject system_log payload (%s): %+v", wantPushReason, logData)
	}
}

func TestAPI_RejectPushAndSSESystemLog(t *testing.T) {
	env := newAPITestEnv(t)
	seedTestSessions(t, env)

	sseCtx, sseCancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer sseCancel()
	sseReq, err := http.NewRequestWithContext(sseCtx, http.MethodGet, env.httpSrv.URL+"/api/events", nil)
	if err != nil {
		t.Fatalf("new sse req: %v", err)
	}
	sseResp, err := http.DefaultClient.Do(sseReq)
	if err != nil {
		t.Fatalf("open sse: %v", err)
	}
	defer func() {
		if closeErr := sseResp.Body.Close(); closeErr != nil {
			t.Errorf("close sse body: %v", closeErr)
		}
	}()

	frames := startAG3SSEReader(sseResp.Body)
	waitForSSEEvent(sseCtx, t, frames, string(schema.SSEEventSnapshot))

	// 1. Active sender session without PTY socket -> socket_unavailable_or_failed
	assertRejectPushAndLog(sseCtx, t, env, frames,
		schema.NodeRef{Mode: "dev", SessionID: "dev-01"},
		"재확인 필요", "dev-01", "socket_unavailable_or_failed")

	// 2. No active sender session -> no_active_session
	assertRejectPushAndLog(sseCtx, t, env, frames,
		schema.NodeRef{Mode: "test"},
		"요구사항 변경", "", "no_active_session")
}

// AG-6: GET /api/policies works with 0 active sessions, handles empty rules warning, and loads workspace rules.
func TestAPI_AG6_WorkspacePolicies(t *testing.T) {
	env := newAPITestEnv(t)

	// 1. GET /api/policies with 0 active sessions and no policy file -> 200 OK (builtin fallback)
	builtinPol := doExpectJSON[schema.WorkspacePoliciesResponse](t, http.MethodGet, env.httpSrv.URL+"/api/policies", nil, "", http.StatusOK)
	if builtinPol.WorkspaceRoot != env.ws || builtinPol.PolicySource == "" {
		t.Errorf("unexpected builtin workspace policies: %+v", builtinPol)
	}

	// 2. Write empty .agents/guard-policy.yaml (rules: []) -> emits warning and falls back to builtin rules.
	agentsDir := filepath.Join(env.ws, ".agents")
	if err := os.MkdirAll(agentsDir, 0o750); err != nil {
		t.Fatalf("mkdir .agents: %v", err)
	}
	policyPath := filepath.Join(agentsDir, "guard-policy.yaml")
	if err := os.WriteFile(policyPath, []byte("version: \"1\"\nrules: []\n"), 0o600); err != nil {
		t.Fatalf("write empty guard-policy.yaml: %v", err)
	}
	warnPol := doExpectJSON[schema.WorkspacePoliciesResponse](t, http.MethodGet, env.httpSrv.URL+"/api/policies", nil, "", http.StatusOK)
	if warnPol.WorkspaceRoot != env.ws || len(warnPol.Warnings) == 0 {
		t.Errorf("expected warning for empty guard-policy.yaml, got %+v", warnPol)
	}

	// 3. Write .agents/guard-policy.yaml with a rule and verify GET /api/policies returns parsed rules.
	policyYAML := `version: "1"
rules:
  - name: dev-deny-tests
    mode: DEV
    type: write
    patterns: ["**/*_test.go"]
    message: "DEV cannot edit tests"
`
	if err := os.WriteFile(policyPath, []byte(policyYAML), 0o600); err != nil {
		t.Fatalf("write guard-policy.yaml: %v", err)
	}
	loadedPol := doExpectJSON[schema.WorkspacePoliciesResponse](t, http.MethodGet, env.httpSrv.URL+"/api/policies", nil, "", http.StatusOK)
	if len(loadedPol.Rules) != 1 || loadedPol.Rules[0].Name != "dev-deny-tests" {
		t.Errorf("unexpected loaded workspace policies: %+v", loadedPol)
	}
}

// AG-6: GET /api/threads?mode=<mode> performs bidirectional From/To mode filtering while keeping legacy to_mode.
func TestAPI_AG6_BidirectionalModeFilter(t *testing.T) {
	env := newAPITestEnv(t)

	sent := doExpectJSON[schema.Message](t, http.MethodPost, env.httpSrv.URL+"/api/messages", schema.SendMessageRequest{
		Type:    "task",
		From:    schema.NodeRef{Mode: "plan"},
		To:      schema.NodeRef{Mode: "dev"},
		Summary: "AG-6 bidirectional mode filter check",
	}, "", http.StatusCreated)

	cases := []struct {
		query     string
		wantCount int
		wantRoot  string
	}{
		{"box=pending_approval&mode=plan", 1, sent.RootID},
		{"box=pending_approval&mode=dev", 1, sent.RootID},
		{"box=pending_approval&mode=test", 0, ""},
		{"box=pending_approval&to_mode=plan", 0, ""},
	}
	for _, tc := range cases {
		resp := doExpectJSON[schema.ThreadListResponse](t, http.MethodGet, env.httpSrv.URL+"/api/threads?"+tc.query, nil, "", http.StatusOK)
		if len(resp.Threads) != tc.wantCount {
			t.Errorf("GET /api/threads?%s: want %d threads, got %+v", tc.query, tc.wantCount, resp)
			continue
		}
		if tc.wantRoot != "" && resp.Threads[0].RootID != tc.wantRoot {
			t.Errorf("GET /api/threads?%s: want root %q, got %q", tc.query, tc.wantRoot, resp.Threads[0].RootID)
		}
	}
}
