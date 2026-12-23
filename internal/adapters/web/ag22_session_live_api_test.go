package web_test

import (
	"bufio"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"guard/internal/adapters/web"
	"guard/internal/adapters/web/contract"
	"guard/internal/adapters/web/contract/schema"
	"guard/internal/hub/handoff"
	"guard/internal/hub/session"
)

func newAG22WebTestServer(t *testing.T) (contract.Server, *session.Manager, handoff.Coordinator, string) {
	t.Helper()
	ws := t.TempDir()
	sessDir, err := os.MkdirTemp("/tmp", "gw-ag22-")
	if err != nil {
		t.Fatalf("MkdirTemp sessDir: %v", err)
	}
	t.Cleanup(func() {
		if rerr := os.RemoveAll(sessDir); rerr != nil {
			t.Errorf("RemoveAll sessDir: %v", rerr)
		}
	})

	store, err := handoff.NewSQLiteStore(filepath.Join(ws, ".guard", "state.db"))
	if err != nil {
		t.Fatalf("NewSQLiteStore: %v", err)
	}
	t.Cleanup(func() {
		if cerr := store.Close(); cerr != nil {
			t.Errorf("store.Close: %v", cerr)
		}
	})

	bw, err := handoff.NewMarkdownBoardWriter(filepath.Join(ws, ".guard", "board"))
	if err != nil {
		t.Fatalf("NewMarkdownBoardWriter: %v", err)
	}
	mgr := session.NewManager(sessDir)
	coord, err := handoff.NewCoordinator(store, bw, mgr, ws, []string{"plan", "dev", "test", "review", "all"}, handoff.TrustPolicy{})
	if err != nil {
		t.Fatalf("NewCoordinator: %v", err)
	}
	srv, err := web.NewServer(contract.ServerConfig{
		Addr:           "127.0.0.1:0",
		SessionManager: mgr,
		Coordinator:    coord,
		WorkspaceRoot:  ws,
		PollInterval:   50 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("web.NewServer: %v", err)
	}
	return srv, mgr, coord, ws
}

func startAG22MockControlSocket(t *testing.T, sockPath string, handler func(net.Conn)) {
	t.Helper()
	ln, err := net.Listen("unix", sockPath)
	if err != nil {
		t.Fatalf("Listen unix %s: %v", sockPath, err)
	}
	if err := os.Chmod(sockPath, 0o600); err != nil {
		if cerr := ln.Close(); cerr != nil {
			t.Errorf("close listener: %v", cerr)
		}
		t.Fatalf("Chmod %s: %v", sockPath, err)
	}
	t.Cleanup(func() {
		if cerr := ln.Close(); cerr != nil && !strings.Contains(cerr.Error(), "use of closed") {
			t.Errorf("close listener: %v", cerr)
		}
		if rerr := os.Remove(sockPath); rerr != nil && !os.IsNotExist(rerr) {
			t.Errorf("remove socket: %v", rerr)
		}
	})
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer func() {
					if cerr := c.Close(); cerr != nil {
						return
					}
				}()
				handler(c)
			}(conn)
		}
	}()
}

func mustCreateAG22Session(t *testing.T, mgr *session.Manager, sess *session.Session) {
	t.Helper()
	if err := mgr.Create(sess); err != nil {
		t.Fatalf("Create session %s: %v", sess.ID, err)
	}
}

func writeAG22SockLine(conn net.Conn, line string) {
	if err := conn.SetDeadline(time.Now().Add(2 * time.Second)); err != nil {
		return
	}
	if _, err := conn.Write([]byte(line + "\n")); err != nil {
		return
	}
}

func readAG22SockLine(conn net.Conn) ([]byte, bool) {
	if err := conn.SetDeadline(time.Now().Add(2 * time.Second)); err != nil {
		return nil, false
	}
	b, err := bufio.NewReader(conn).ReadBytes('\n')
	if err != nil {
		return nil, false
	}
	return b, true
}

func setupAG22OutputSessions(t *testing.T, mgr *session.Manager, ws string) (*atomic.Int64, *atomic.Bool) {
	t.Helper()
	var lastLinesReq atomic.Int64
	liveSock := mgr.SocketPath("sess-live")
	startAG22MockControlSocket(t, liveSock, func(conn net.Conn) {
		line, ok := readAG22SockLine(conn)
		if !ok {
			return
		}
		var req struct {
			Type  string `json:"type"`
			Lines int    `json:"lines"`
		}
		if err := json.Unmarshal(line, &req); err != nil {
			return
		}
		lastLinesReq.Store(int64(req.Lines))
		writeAG22SockLine(conn, `{"ok":true,"lines":["line-1","line-2"],"updated_at":"2026-12-23T06:00:00Z"}`)
	})
	mustCreateAG22Session(t, mgr, &session.Session{ID: "sess-live", Mode: "DEV", PID: os.Getpid(), Workspace: ws, ControlSocketPath: liveSock})

	legacySock := mgr.SocketPath("sess-legacy")
	startAG22MockControlSocket(t, legacySock, func(conn net.Conn) {
		if _, ok := readAG22SockLine(conn); !ok {
			return
		}
		writeAG22SockLine(conn, `{"ok":false,"error":"unsupported type"}`)
	})
	mustCreateAG22Session(t, mgr, &session.Session{ID: "sess-legacy", Mode: "DEV", PID: os.Getpid(), Workspace: ws, ControlSocketPath: legacySock})
	mustCreateAG22Session(t, mgr, &session.Session{ID: "sess-nosock", Mode: "TEST", PID: os.Getpid(), Workspace: ws})

	var otherDialed atomic.Bool
	otherSock := mgr.SocketPath("sess-other-ws")
	startAG22MockControlSocket(t, otherSock, func(conn net.Conn) {
		otherDialed.Store(true)
		writeAG22SockLine(conn, `{"ok":true,"lines":["SECRET_OTHER_WS"]}`)
	})
	mustCreateAG22Session(t, mgr, &session.Session{ID: "sess-other-ws", Mode: "DEV", PID: os.Getpid(), Workspace: t.TempDir(), ControlSocketPath: otherSock})
	return &lastLinesReq, &otherDialed
}

// TestAPI_AG22_SessionOutput_Validation_Fallback_And_WorkspaceIsolation tests
// GET /api/sessions/{id}/output across live socket, legacy launcher fallback,
// missing socket (non-null lines array), lines query validation/clamping, and cross-workspace 404.
func TestAPI_AG22_SessionOutput_Validation_Fallback_And_WorkspaceIsolation(t *testing.T) {
	srv, mgr, _, ws := newAG22WebTestServer(t)
	h := srv.Handler()
	lastLinesReq, otherDialed := setupAG22OutputSessions(t, mgr, ws)

	out := doAG11ExpectJSON[schema.SessionOutputResponse](t, h, http.MethodGet, "/api/sessions/sess-live/output", "", false, http.StatusOK)
	if !out.Available || !out.CanPrompt || len(out.Lines) != 2 || lastLinesReq.Load() != 20 {
		t.Errorf("unexpected default output: resp=%+v reqLines=%d", out, lastLinesReq.Load())
	}

	_ = doAG11ExpectJSON[schema.SessionOutputResponse](t, h, http.MethodGet, "/api/sessions/sess-live/output?lines=150", "", false, http.StatusOK)
	if lastLinesReq.Load() != 100 {
		t.Errorf("?lines=150 want clamped to 100, got %d", lastLinesReq.Load())
	}

	for _, q := range []string{"?lines=0", "?lines=-5", "?lines=abc", "?lines=1.5", "?lines=999999999999999999999999999"} {
		rec := doAG9Request(t, h, http.MethodGet, "/api/sessions/sess-live/output"+q, "", false)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("GET output%s want 400, got %d: %s", q, rec.Code, rec.Body.String())
		}
	}

	leg := doAG11ExpectJSON[schema.SessionOutputResponse](t, h, http.MethodGet, "/api/sessions/sess-legacy/output", "", false, http.StatusOK)
	if leg.Available || !leg.CanPrompt || leg.Reason != "unsupported_launcher" {
		t.Errorf("legacy output want available=false can_prompt=true reason=unsupported_launcher, got %+v", leg)
	}

	recNoSock := doAG9Request(t, h, http.MethodGet, "/api/sessions/sess-nosock/output", "", false)
	if recNoSock.Code != http.StatusOK || strings.Contains(recNoSock.Body.String(), `"lines":null`) {
		t.Fatalf("nosock unexpected status=%d body=%s", recNoSock.Code, recNoSock.Body.String())
	}

	doAG11ExpectStatus(t, h, http.MethodGet, "/api/sessions/sess-other-ws/output", "", false, http.StatusNotFound)
	doAG11ExpectStatus(t, h, http.MethodGet, "/api/sessions/no-such-session/output", "", false, http.StatusNotFound)
	if otherDialed.Load() {
		t.Errorf("cross-workspace GET /output MUST NOT dial other workspace's control socket")
	}
}

func mustMarshalAG22Prompt(t *testing.T, text string) string {
	t.Helper()
	b, err := json.Marshal(schema.SendSessionPromptRequest{Text: text})
	if err != nil {
		t.Fatalf("Marshal prompt: %v", err)
	}
	return string(b)
}

func assertNoControlChars(t *testing.T, s string) {
	t.Helper()
	for _, r := range s {
		if r <= 0x1f || r == 0x7f {
			t.Errorf("control char 0x%02x leaked via POST /prompt: %q", r, s)
		}
	}
}

// TestAPI_AG22_SessionPrompt_Security_Validation_And_Sanitization tests POST /api/sessions/{id}/prompt
// for CSRF Origin protection, 2000-rune boundary, control-char sanitization, and workspace isolation.
func TestAPI_AG22_SessionPrompt_Security_Validation_And_Sanitization(t *testing.T) {
	srv, mgr, _, ws := newAG22WebTestServer(t)
	h := srv.Handler()

	liveSock := mgr.SocketPath("sess-prompt-live")
	received := make(chan string, 4)
	startAG22MockControlSocket(t, liveSock, func(conn net.Conn) {
		line, ok := readAG22SockLine(conn)
		if !ok {
			return
		}
		var req struct {
			Type string `json:"type"`
			Text string `json:"text"`
		}
		if err := json.Unmarshal(line, &req); err != nil {
			return
		}
		if req.Type == "prompt" {
			received <- req.Text
			writeAG22SockLine(conn, `{"ok":true}`)
		}
	})
	mustCreateAG22Session(t, mgr, &session.Session{ID: "sess-prompt-live", Mode: "DEV", PID: os.Getpid(), Workspace: ws, ControlSocketPath: liveSock})

	var otherDialed atomic.Bool
	otherSock := mgr.SocketPath("sess-prompt-other")
	startAG22MockControlSocket(t, otherSock, func(conn net.Conn) {
		otherDialed.Store(true)
		writeAG22SockLine(conn, `{"ok":true}`)
	})
	mustCreateAG22Session(t, mgr, &session.Session{ID: "sess-prompt-other", Mode: "DEV", PID: os.Getpid(), Workspace: t.TempDir(), ControlSocketPath: otherSock})

	evilReq := httptest.NewRequest(http.MethodPost, "/api/sessions/sess-prompt-live/prompt", strings.NewReader(`{"text":"hi"}`))
	evilReq.Header.Set("Content-Type", "application/json")
	evilReq.Header.Set("Origin", "https://evil.example.com")
	evilRec := httptest.NewRecorder()
	h.ServeHTTP(evilRec, evilReq)
	if evilRec.Code != http.StatusForbidden {
		t.Errorf("POST /prompt with external Origin want 403, got %d: %s", evilRec.Code, evilRec.Body.String())
	}

	doAG11ExpectStatus(t, h, http.MethodPost, "/api/sessions/sess-prompt-live/prompt", `{"text":"   "}`, true, http.StatusBadRequest)
	doAG11ExpectStatus(t, h, http.MethodPost, "/api/sessions/sess-prompt-live/prompt", `{"text":"`+strings.Repeat("한", 2001)+`"}`, true, http.StatusBadRequest)
	doAG11ExpectStatus(t, h, http.MethodPost, "/api/sessions/sess-prompt-live/prompt", `{broken`, true, http.StatusBadRequest)
	doAG11ExpectStatus(t, h, http.MethodPost, "/api/sessions/sess-prompt-other/prompt", `{"text":"pwn"}`, true, http.StatusNotFound)
	doAG11ExpectStatus(t, h, http.MethodPost, "/api/sessions/missing/prompt", `{"text":"pwn"}`, true, http.StatusNotFound)
	if otherDialed.Load() {
		t.Errorf("cross-workspace POST /prompt MUST NOT dial other workspace socket")
	}

	body := mustMarshalAG22Prompt(t, "check\r\n\x1b[31mstatus\x07\x7f")
	resp := doAG11ExpectJSON[schema.SendSessionPromptResponse](t, h, http.MethodPost, "/api/sessions/sess-prompt-live/prompt", body, true, http.StatusOK)
	if !resp.Pushed || resp.SessionID != "sess-prompt-live" {
		t.Errorf("expected Pushed=true, got %+v", resp)
	}
	select {
	case got := <-received:
		assertNoControlChars(t, got)
		if !strings.Contains(got, "check") || !strings.Contains(got, "status") {
			t.Errorf("unexpected sanitized prompt: %q", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for prompt on mock socket")
	}

	ctrlBody := mustMarshalAG22Prompt(t, "\x00\x01\x07\x7f")
	ctrlResp := doAG11ExpectJSON[schema.SendSessionPromptResponse](t, h, http.MethodPost, "/api/sessions/sess-prompt-live/prompt", ctrlBody, true, http.StatusOK)
	if ctrlResp.Pushed {
		t.Errorf("control-chars-only prompt must NOT report pushed=true: %+v", ctrlResp)
	}
}

// TestAPI_AG22_ThreadDetail_WireJSON_DualArtifacts verifies GET /api/threads/{root_id}
// serializes incoming_artifact, outgoing_artifact, details, payload, and created_at cleanly.
func TestAPI_AG22_ThreadDetail_WireJSON_DualArtifacts(t *testing.T) {
	srv, _, coord, _ := newAG22WebTestServer(t)
	h := srv.Handler()
	ctx := context.Background()

	m1, err := coord.Send(ctx, handoff.SendRequest{
		Type:       handoff.TypeTask,
		From:       handoff.HandoffNode{Mode: "plan"},
		To:         handoff.HandoffNode{Mode: "dev"},
		Summary:    "Step 1 task",
		Details:    &handoff.HandoffDetails{Goal: "Build I/O view", AcceptanceCriteria: []string{"AC1"}},
		References: []string{"https://jira.example.com/browse/AG-22", "AG-22", "README.md"},
		Payload:    "  Full markdown payload  ",
	})
	if err != nil {
		t.Fatalf("Send m1: %v", err)
	}
	if _, err := coord.Approve(ctx, m1.ID, "Go ahead", "human"); err != nil {
		t.Fatalf("Approve m1: %v", err)
	}
	if _, err := coord.Send(ctx, handoff.SendRequest{
		ThreadID: m1.RootID,
		Type:     handoff.TypeVerify,
		From:     handoff.HandoffNode{Mode: "dev"},
		To:       handoff.HandoffNode{Mode: "test"},
		Summary:  "Step 2 verify",
		Details:  &handoff.HandoffDetails{ChangesSummary: "All implemented", TestCommands: []string{"go test ./..."}},
		Payload:  "Verification notes",
	}); err != nil {
		t.Fatalf("Send m2: %v", err)
	}

	det := doAG11ExpectJSON[schema.ThreadDetailResponse](t, h, http.MethodGet, "/api/threads/"+m1.RootID, "", false, http.StatusOK)
	if det.Pipeline == nil || len(det.Pipeline.Stages) != 3 {
		t.Fatalf("expected 3 stages, got %+v", det.Pipeline)
	}
	devStage := det.Pipeline.Stages[1]
	if devStage.IncomingArtifact == nil || devStage.OutgoingArtifact == nil {
		t.Fatalf("DEV stage must have both incoming_artifact and outgoing_artifact: %+v", devStage)
	}
	if devStage.IncomingArtifact.Payload != "Full markdown payload" || devStage.IncomingArtifact.CreatedAt == nil {
		t.Errorf("DEV incoming_artifact payload/created_at mismatch: %+v", devStage.IncomingArtifact)
	}
	if devStage.IncomingArtifact.Details == nil || devStage.IncomingArtifact.Details.Goal != "Build I/O view" {
		t.Errorf("DEV incoming_artifact details mismatch: %+v", devStage.IncomingArtifact)
	}
	if devStage.OutgoingArtifact.Details == nil || devStage.OutgoingArtifact.Details.ChangesSummary != "All implemented" {
		t.Errorf("DEV outgoing_artifact details mismatch: %+v", devStage.OutgoingArtifact)
	}
}
