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
	if appr.Message.Status != string(handoff.StatusDelivered) {
		t.Errorf("expected delivered status, got %+v", appr)
	}

	verifyAskReplyFlow(t, env, sent.ID)
	verifyRejectCancelFlow(t, env)
}

func verifyAskReplyFlow(t *testing.T, env *apiTestEnv, parentID string) {
	t.Helper()
	if _, err := env.coord.Start(context.Background(), parentID, "dev-01", "dev-01"); err != nil {
		t.Fatalf("Coordinator.Start: %v", err)
	}
	asked := doExpectJSON[schema.AskMessageResponse](t, http.MethodPost, env.httpSrv.URL+"/api/messages/"+parentID+"/ask", schema.AskMessageRequest{
		From:      schema.NodeRef{Mode: "dev", SessionID: "dev-01"},
		To:        schema.NodeRef{Mode: "plan", SessionID: "plan-01"},
		Summary:   "Need schema clarification",
		Questions: []string{"Should empty slice be []?"},
	}, "http://127.0.0.1:8787", http.StatusCreated)
	if asked.Parent.Status != string(handoff.StatusWaitingResponse) || asked.Child.ParentID != parentID {
		t.Errorf("unexpected ask response: %+v", asked)
	}

	if asked.Child.Status == string(handoff.StatusPendingApproval) {
		doExpectJSON[schema.ApproveMessageResponse](t, http.MethodPost, env.httpSrv.URL+"/api/messages/"+asked.Child.ID+"/approve", nil, "", http.StatusOK)
	}

	replied := doExpectJSON[schema.ReplyMessageResponse](t, http.MethodPost, env.httpSrv.URL+"/api/messages/"+asked.Child.ID+"/reply", schema.ReplyMessageRequest{
		Outcome: "answered",
		Summary: "Yes, use non-nil slice",
	}, "http://127.0.0.1:8787", http.StatusOK)
	if replied.Resolved.Status != string(handoff.StatusResolved) {
		t.Errorf("expected resolved status, got %+v", replied)
	}
}

func verifyRejectCancelFlow(t *testing.T, env *apiTestEnv) {
	t.Helper()
	msg2 := doExpectJSON[schema.Message](t, http.MethodPost, env.httpSrv.URL+"/api/messages", schema.SendMessageRequest{
		Type: "task", From: schema.NodeRef{Mode: "plan"}, To: schema.NodeRef{Mode: "dev"}, Summary: "reject target",
	}, "", http.StatusCreated)
	rejMsg := doExpectJSON[schema.Message](t, http.MethodPost, env.httpSrv.URL+"/api/messages/"+msg2.ID+"/reject", schema.RejectMessageRequest{
		Reason: "scope too broad",
	}, "", http.StatusOK)
	if rejMsg.Status != string(handoff.StatusRejected) {
		t.Errorf("expected rejected, got %q", rejMsg.Status)
	}

	msg3 := doExpectJSON[schema.Message](t, http.MethodPost, env.httpSrv.URL+"/api/messages", schema.SendMessageRequest{
		Type: "task", From: schema.NodeRef{Mode: "plan"}, To: schema.NodeRef{Mode: "dev"}, Summary: "cancel target",
	}, "", http.StatusCreated)
	canMsg := doExpectJSON[schema.Message](t, http.MethodPost, env.httpSrv.URL+"/api/messages/"+msg3.ID+"/cancel", schema.CancelMessageRequest{
		Reason: "superseded",
	}, "", http.StatusOK)
	if canMsg.Status != string(handoff.StatusCancelled) {
		t.Errorf("expected cancelled, got %q", canMsg.Status)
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

func TestAPI_ResolveMessage_EmptyBodyAndErrors(t *testing.T) {
	env := newAPITestEnv(t)
	seedTestSessions(t, env)

	msg := doExpectJSON[schema.Message](t, http.MethodPost, env.httpSrv.URL+"/api/messages", schema.SendMessageRequest{
		Type: "task", From: schema.NodeRef{Mode: "plan", SessionID: "plan-01"},
		To: schema.NodeRef{Mode: "dev", SessionID: "dev-01"}, Summary: "resolve with empty body",
	}, "", http.StatusCreated)

	pendingErr := doExpectJSON[schema.ErrorResponse](t, http.MethodPost, env.httpSrv.URL+"/api/messages/"+msg.ID+"/resolve", nil, "", http.StatusConflict)
	if pendingErr.Error.Code != schema.ErrCodeInvalidTransition {
		t.Errorf("pending_approval resolve: expected INVALID_TRANSITION, got %+v", pendingErr)
	}

	doExpectJSON[schema.ApproveMessageResponse](t, http.MethodPost, env.httpSrv.URL+"/api/messages/"+msg.ID+"/approve", nil, "", http.StatusOK)

	resEmpty := doExpectJSON[schema.ResolveMessageResponse](t, http.MethodPost, env.httpSrv.URL+"/api/messages/"+msg.ID+"/resolve", nil, "http://127.0.0.1:8787", http.StatusOK)
	if resEmpty.Resolved.Status != string(handoff.StatusResolved) {
		t.Errorf("expected resolved status, got %+v", resEmpty)
	}
	if resEmpty.Resolved.Resolution == nil || resEmpty.Resolved.Resolution.Outcome != "completed" {
		t.Errorf("expected default outcome=completed, got %+v", resEmpty.Resolved.Resolution)
	}

	dupErr := doExpectJSON[schema.ErrorResponse](t, http.MethodPost, env.httpSrv.URL+"/api/messages/"+msg.ID+"/resolve", "{}", "", http.StatusConflict)
	if dupErr.Error.Code != schema.ErrCodeInvalidTransition {
		t.Errorf("already resolved: expected INVALID_TRANSITION, got %+v", dupErr)
	}

	badJSON := doExpectJSON[schema.ErrorResponse](t, http.MethodPost, env.httpSrv.URL+"/api/messages/"+msg.ID+"/resolve", "{invalid", "", http.StatusBadRequest)
	if badJSON.Error.Code != schema.ErrCodeInvalidInput {
		t.Errorf("malformed JSON: expected INVALID_INPUT, got %+v", badJSON)
	}
	missingErr := doExpectJSON[schema.ErrorResponse](t, http.MethodPost, env.httpSrv.URL+"/api/messages/hnd-does-not-exist/resolve", "{}", "", http.StatusNotFound)
	if missingErr.Error.Code != schema.ErrCodeNotFound {
		t.Errorf("missing ID: expected NOT_FOUND, got %+v", missingErr)
	}
	replyEmptyErr := doExpectJSON[schema.ErrorResponse](t, http.MethodPost, env.httpSrv.URL+"/api/messages/"+msg.ID+"/reply", schema.ReplyMessageRequest{Outcome: "completed"}, "", http.StatusBadRequest)
	if replyEmptyErr.Error.Code != schema.ErrCodeInvalidInput {
		t.Errorf("reply blank summary regression: expected INVALID_INPUT, got %+v", replyEmptyErr)
	}
}

func TestAPI_ResolveMessage_ChildWakesParentAndSSE(t *testing.T) {
	env := newAPITestEnv(t)
	seedTestSessions(t, env)

	parent := doExpectJSON[schema.Message](t, http.MethodPost, env.httpSrv.URL+"/api/messages", schema.SendMessageRequest{
		Type: "task", From: schema.NodeRef{Mode: "plan", SessionID: "plan-01"},
		To: schema.NodeRef{Mode: "dev", SessionID: "dev-01"}, Summary: "in_progress parent",
	}, "", http.StatusCreated)
	doExpectJSON[schema.ApproveMessageResponse](t, http.MethodPost, env.httpSrv.URL+"/api/messages/"+parent.ID+"/approve", nil, "", http.StatusOK)
	if _, err := env.coord.Start(context.Background(), parent.ID, "dev-01", "dev-01"); err != nil {
		t.Fatalf("Coordinator.Start: %v", err)
	}

	asked := doExpectJSON[schema.AskMessageResponse](t, http.MethodPost, env.httpSrv.URL+"/api/messages/"+parent.ID+"/ask", schema.AskMessageRequest{
		From: schema.NodeRef{Mode: "dev", SessionID: "dev-01"},
		To:   schema.NodeRef{Mode: "plan", SessionID: "plan-01"}, Summary: "clarification needed",
	}, "", http.StatusCreated)
	if asked.Child.Status == string(handoff.StatusPendingApproval) {
		doExpectJSON[schema.ApproveMessageResponse](t, http.MethodPost, env.httpSrv.URL+"/api/messages/"+asked.Child.ID+"/approve", nil, "", http.StatusOK)
	}

	waitErr := doExpectJSON[schema.ErrorResponse](t, http.MethodPost, env.httpSrv.URL+"/api/messages/"+parent.ID+"/resolve", "{}", "", http.StatusConflict)
	if waitErr.Error.Code != schema.ErrCodeInvalidTransition {
		t.Errorf("waiting_response resolve: expected INVALID_TRANSITION, got %+v", waitErr)
	}

	sseCtx, sseCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer sseCancel()
	sseReq, err := http.NewRequestWithContext(sseCtx, http.MethodGet, env.httpSrv.URL+"/api/events", nil)
	if err != nil {
		t.Fatalf("new SSE request: %v", err)
	}
	sseResp, err := http.DefaultClient.Do(sseReq)
	if err != nil {
		t.Fatalf("GET /api/events: %v", err)
	}
	defer closeMust(t, sseResp.Body)
	eventsCh := startSSEReader(sseResp.Body)
	select {
	case <-eventsCh:
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for initial snapshot")
	}

	childRes := doExpectJSON[schema.ResolveMessageResponse](t, http.MethodPost, env.httpSrv.URL+"/api/messages/"+asked.Child.ID+"/resolve", schema.ResolveMessageRequest{
		Outcome: "completed",
		Summary: "answered by human",
	}, "", http.StatusOK)
	if childRes.Resolved.Status != string(handoff.StatusResolved) || childRes.WokenParent == nil || childRes.WokenParent.ID != parent.ID {
		t.Errorf("unexpected child resolve response: %+v", childRes)
	}
	if childRes.Resolved.Resolution == nil || childRes.Resolved.Resolution.Summary != "answered by human" {
		t.Errorf("expected summary preserved, got %+v", childRes.Resolved.Resolution)
	}

	waitForSSEEventType(t, eventsCh, string(schema.SSEEventHandoffsUpdated))

	parentRes := doExpectJSON[schema.ResolveMessageResponse](t, http.MethodPost, env.httpSrv.URL+"/api/messages/"+parent.ID+"/resolve", "{}", "", http.StatusOK)
	if parentRes.Resolved.Status != string(handoff.StatusResolved) {
		t.Errorf("expected parent resolved with {}, got %+v", parentRes)
	}
}

func waitForSSEEventType(t *testing.T, eventsCh <-chan rawSSE, wantEvent string) {
	t.Helper()
	deadline := time.After(2 * time.Second)
	for {
		select {
		case ev := <-eventsCh:
			if ev.event == wantEvent {
				_ = decodeStrict[schema.HandoffsUpdatedEventData](t, strings.NewReader(ev.data))
				return
			}
		case <-deadline:
			t.Fatalf("timed out waiting for %q SSE event", wantEvent)
		}
	}
}
