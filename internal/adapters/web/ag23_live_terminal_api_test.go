package web_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/creack/pty"

	"guard/internal/adapters/launcher"
	"guard/internal/adapters/web"
	"guard/internal/adapters/web/contract"
	"guard/internal/core"
	"guard/internal/hub/handoff"
	"guard/internal/hub/session"
	"guard/internal/hub/vault"
)

type wsTermFrame struct {
	Type    string `json:"type"`
	Cols    int    `json:"cols,omitempty"`
	Rows    int    `json:"rows,omitempty"`
	Data    string `json:"data,omitempty"`
	Code    string `json:"code,omitempty"`
	Message string `json:"message,omitempty"`
	Reason  string `json:"reason,omitempty"`
}

func wsURLFromHTTP(httpURL, path string) string {
	return "ws" + strings.TrimPrefix(httpURL, "http") + path
}

func readWSFrame(t *testing.T, ctx context.Context, c *websocket.Conn) (wsTermFrame, error) {
	t.Helper()
	_, raw, err := c.Read(ctx)
	if err != nil {
		return wsTermFrame{}, err
	}
	var f wsTermFrame
	if err := json.Unmarshal(raw, &f); err != nil {
		return wsTermFrame{}, err
	}
	return f, nil
}

func writeWSJSON(t *testing.T, ctx context.Context, c *websocket.Conn, v any) {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("Marshal ws frame: %v", err)
	}
	if err := c.Write(ctx, websocket.MessageText, b); err != nil {
		t.Fatalf("Write ws frame: %v", err)
	}
}

// TestAPI_AG23_TerminalWS_CSWSH_OriginBlocked verifies that WebSocket upgrade requests
// with non-loopback or null Origins are rejected with HTTP 403 FORBIDDEN_ORIGIN.
func TestAPI_AG23_TerminalWS_CSWSH_OriginBlocked(t *testing.T) {
	srv, mgr, _, ws := newAG22WebTestServer(t)
	sockPath := mgr.SocketPath("sess-cswsh")
	var dialed atomic.Bool
	startAG22MockControlSocket(t, sockPath, func(conn net.Conn) {
		dialed.Store(true)
		_, _ = readAG22SockLine(conn)
		writeAG22SockLine(conn, `{"type":"ready","cols":80,"rows":24}`)
		time.Sleep(500 * time.Millisecond)
	})
	mustCreateAG22Session(t, mgr, &session.Session{
		ID:                "sess-cswsh",
		Mode:              "DEV",
		PID:               os.Getpid(),
		Workspace:         ws,
		ControlSocketPath: sockPath,
	})

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	badOrigins := []string{
		"https://evil.example.com",
		"http://localhost.evil.com",
		"http://127.0.0.1.evil.com",
		"null",
		"file://",
	}
	for _, origin := range badOrigins {
		t.Run("origin="+origin, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			conn, resp, err := websocket.Dial(ctx, wsURLFromHTTP(ts.URL, "/api/sessions/sess-cswsh/terminal"), &websocket.DialOptions{
				HTTPHeader: http.Header{"Origin": []string{origin}},
			})
			if err == nil {
				_ = conn.Close(websocket.StatusNormalClosure, "")
				t.Fatalf("CSWSH origin %q MUST be blocked, but WebSocket upgraded!", origin)
			}
			if resp == nil || resp.StatusCode != http.StatusForbidden {
				code := 0
				if resp != nil {
					code = resp.StatusCode
				}
				t.Fatalf("CSWSH origin %q want HTTP 403, got status=%d err=%v", origin, code, err)
			}
		})
	}
	if dialed.Load() {
		t.Errorf("blocked CSWSH requests MUST NOT dial session control socket")
	}
}

// TestAPI_AG23_TerminalWS_NotFound_And_MultiVaultIsolation verifies:
// - Missing session returns HTTP 404
// - Session in Vault B returns HTTP 404 from Vault A (and Vault B socket is NEVER dialed)
// - Same Vault B session succeeds when ?vault=<vaultB_id> query parameter is provided
// - Unknown ?vault=<bogus> returns HTTP 404
func TestAPI_AG23_TerminalWS_NotFound_And_MultiVaultIsolation(t *testing.T) {
	wsA := t.TempDir()
	wsB := t.TempDir()
	regPath := filepath.Join(t.TempDir(), "workspaces.json")
	sessDir, err := os.MkdirTemp("/tmp", "gw-ag23-mv-")
	if err != nil {
		t.Fatalf("MkdirTemp: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(sessDir) })

	// Initialize SQLite stores for both vaults
	for _, ws := range []string{wsA, wsB} {
		st, err := handoff.NewSQLiteStore(filepath.Join(ws, ".guard", "state.db"))
		if err != nil {
			t.Fatalf("NewSQLiteStore(%s): %v", ws, err)
		}
		_ = st.Close()
	}

	mgr := session.NewManager(sessDir)
	coordA, closeA, err := openCoordForWorkspace(t, wsA, mgr, nil, nil)
	if err != nil {
		t.Fatalf("openCoord A: %v", err)
	}
	defer closeA()

	srv, err := web.NewServer(contract.ServerConfig{
		Addr:              "127.0.0.1:0",
		SessionManager:    mgr,
		Coordinator:       coordA,
		WorkspaceRoot:     wsA,
		VaultRegistryPath: regPath,
		CoordinatorFactory: func(workspaceRoot string) (handoff.Coordinator, func(), error) {
			return openCoordForWorkspace(t, workspaceRoot, mgr, nil, nil)
		},
		PollInterval: 50 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("web.NewServer: %v", err)
	}

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	// Register Vault B via POST /api/vaults
	regReqBody, _ := json.Marshal(map[string]any{"path": wsB, "name": "VaultB"})
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/vaults", bytes.NewReader(regReqBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", ts.URL)
	resp, err := http.DefaultClient.Do(req)
	if err != nil || (resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK) {
		t.Fatalf("register VaultB failed: resp=%v err=%v", resp, err)
	}
	_ = resp.Body.Close()

	vaultBID := vault.VaultID(wsB)

	var vaultBDialed atomic.Bool
	sockB := mgr.SocketPath("sess-vault-b")
	startAG22MockControlSocket(t, sockB, func(conn net.Conn) {
		vaultBDialed.Store(true)
		line, ok := readAG22SockLine(conn)
		if !ok || !strings.Contains(string(line), `"attach"`) {
			return
		}
		writeAG22SockLine(conn, `{"type":"ready","cols":90,"rows":30}`)
		writeAG22SockLine(conn, `{"type":"output","data":"`+base64.StdEncoding.EncodeToString([]byte("VAULT_B_SECRET"))+`"}`)
		writeAG22SockLine(conn, `{"type":"exit","reason":"session_closed"}`)
	})
	mustCreateAG22Session(t, mgr, &session.Session{
		ID:                "sess-vault-b",
		Mode:              "DEV",
		PID:               os.Getpid(),
		Workspace:         wsB,
		ControlSocketPath: sockB,
	})

	// 1. Missing session -> 404
	{
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		c, r, err := websocket.Dial(ctx, wsURLFromHTTP(ts.URL, "/api/sessions/no-such-sess/terminal"), &websocket.DialOptions{
			HTTPHeader: http.Header{"Origin": []string{ts.URL}},
		})
		if err == nil {
			_ = c.Close(websocket.StatusNormalClosure, "")
			t.Fatalf("missing session MUST NOT upgrade")
		}
		if r == nil || r.StatusCode != http.StatusNotFound {
			t.Errorf("missing session want 404, got resp=%v err=%v", r, err)
		}
	}

	// 2. Vault B session requested on default Vault A (no ?vault=) -> 404 & NEVER dialed
	{
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		c, r, err := websocket.Dial(ctx, wsURLFromHTTP(ts.URL, "/api/sessions/sess-vault-b/terminal"), &websocket.DialOptions{
			HTTPHeader: http.Header{"Origin": []string{ts.URL}},
		})
		if err == nil {
			_ = c.Close(websocket.StatusNormalClosure, "")
			t.Fatalf("cross-vault session MUST NOT upgrade on Vault A")
		}
		if r == nil || r.StatusCode != http.StatusNotFound {
			t.Errorf("cross-vault session want 404, got resp=%v err=%v", r, err)
		}
		if vaultBDialed.Load() {
			t.Errorf("Vault B control socket was dialed during cross-vault Vault A request!")
		}
	}

	// 3. Unknown ?vault=deadbeef0000 -> 404
	{
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		c, r, err := websocket.Dial(ctx, wsURLFromHTTP(ts.URL, "/api/sessions/sess-vault-b/terminal?vault=deadbeef0000"), &websocket.DialOptions{
			HTTPHeader: http.Header{"Origin": []string{ts.URL}},
		})
		if err == nil {
			_ = c.Close(websocket.StatusNormalClosure, "")
			t.Fatalf("unknown vault MUST NOT upgrade")
		}
		if r == nil || r.StatusCode != http.StatusNotFound {
			t.Errorf("unknown vault want 404, got resp=%v err=%v", r, err)
		}
	}

	// 4. Vault B session with ?vault=<vaultBID> -> succeeds and receives ready + output + exit
	{
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		c, _, err := websocket.Dial(ctx, wsURLFromHTTP(ts.URL, "/api/sessions/sess-vault-b/terminal?vault="+vaultBID), &websocket.DialOptions{
			HTTPHeader: http.Header{"Origin": []string{ts.URL}},
		})
		if err != nil {
			t.Fatalf("Vault B WebSocket dial with ?vault=%s failed: %v", vaultBID, err)
		}
		defer c.Close(websocket.StatusNormalClosure, "")

		f1, err := readWSFrame(t, ctx, c)
		if err != nil || f1.Type != "ready" || f1.Cols != 90 || f1.Rows != 30 {
			t.Fatalf("want ready(90x30), got %+v err=%v", f1, err)
		}
		f2, err := readWSFrame(t, ctx, c)
		if err != nil || f2.Type != "output" {
			t.Fatalf("want output, got %+v err=%v", f2, err)
		}
		dec, _ := base64.StdEncoding.DecodeString(f2.Data)
		if string(dec) != "VAULT_B_SECRET" {
			t.Errorf("output want VAULT_B_SECRET, got %q", string(dec))
		}
	}
}

// TestAPI_AG23_TerminalWS_LegacyLauncher_TooManyClients_And_MalformedClientFrames probes error propagation
// and defensive handling of broken/malicious WebSocket client frames.
func TestAPI_AG23_TerminalWS_LegacyLauncher_TooManyClients_And_MalformedClientFrames(t *testing.T) {
	srv, mgr, _, ws := newAG22WebTestServer(t)

	// Legacy launcher mock: replies unsupported type
	legacySock := mgr.SocketPath("sess-legacy-ws")
	startAG22MockControlSocket(t, legacySock, func(conn net.Conn) {
		_, _ = readAG22SockLine(conn)
		writeAG22SockLine(conn, `{"ok":false,"error":"unsupported type"}`)
	})
	mustCreateAG22Session(t, mgr, &session.Session{
		ID: "sess-legacy-ws", Mode: "DEV", PID: os.Getpid(), Workspace: ws, ControlSocketPath: legacySock,
	})

	// Too-many-clients mock
	fullSock := mgr.SocketPath("sess-full-ws")
	startAG22MockControlSocket(t, fullSock, func(conn net.Conn) {
		_, _ = readAG22SockLine(conn)
		writeAG22SockLine(conn, `{"ok":false,"error":"too_many_clients"}`)
	})
	mustCreateAG22Session(t, mgr, &session.Session{
		ID: "sess-full-ws", Mode: "DEV", PID: os.Getpid(), Workspace: ws, ControlSocketPath: fullSock,
	})

	// Abrupt EOF mock (socket dies mid-handshake)
	eofSock := mgr.SocketPath("sess-eof-ws")
	startAG22MockControlSocket(t, eofSock, func(conn net.Conn) {
		_, _ = readAG22SockLine(conn)
		_ = conn.Close()
	})
	mustCreateAG22Session(t, mgr, &session.Session{
		ID: "sess-eof-ws", Mode: "DEV", PID: os.Getpid(), Workspace: ws, ControlSocketPath: eofSock,
	})

	// Echo mock for malformed client frame resilience
	echoSock := mgr.SocketPath("sess-echo-ws")
	startAG22MockControlSocket(t, echoSock, func(conn net.Conn) {
		r := bufio.NewReader(conn)
		_, err := r.ReadBytes('\n')
		if err != nil {
			return
		}
		_, _ = conn.Write([]byte(`{"type":"ready","cols":80,"rows":24}` + "\n"))
		for {
			line, err := r.ReadBytes('\n')
			if err != nil {
				return
			}
			var in struct {
				Type string `json:"type"`
				Data string `json:"data"`
			}
			if json.Unmarshal(line, &in) == nil && in.Type == "input" {
				_, _ = conn.Write([]byte(`{"type":"output","data":"` + in.Data + `"}` + "\n"))
			}
		}
	})
	mustCreateAG22Session(t, mgr, &session.Session{
		ID: "sess-echo-ws", Mode: "DEV", PID: os.Getpid(), Workspace: ws, ControlSocketPath: echoSock,
	})

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	t.Run("legacy_launcher_unsupported_error_frame", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		c, _, err := websocket.Dial(ctx, wsURLFromHTTP(ts.URL, "/api/sessions/sess-legacy-ws/terminal"), &websocket.DialOptions{
			HTTPHeader: http.Header{"Origin": []string{ts.URL}},
		})
		if err != nil {
			t.Fatalf("dial legacy ws: %v", err)
		}
		defer c.Close(websocket.StatusNormalClosure, "")
		f, err := readWSFrame(t, ctx, c)
		if err != nil {
			t.Fatalf("read error frame: %v", err)
		}
		if f.Type != "error" || f.Code != "unsupported_launcher" {
			t.Errorf("want error frame code=unsupported_launcher, got %+v", f)
		}
	})

	t.Run("too_many_clients_error_frame", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		c, _, err := websocket.Dial(ctx, wsURLFromHTTP(ts.URL, "/api/sessions/sess-full-ws/terminal"), &websocket.DialOptions{
			HTTPHeader: http.Header{"Origin": []string{ts.URL}},
		})
		if err != nil {
			t.Fatalf("dial full ws: %v", err)
		}
		defer c.Close(websocket.StatusNormalClosure, "")
		f, err := readWSFrame(t, ctx, c)
		if err != nil {
			t.Fatalf("read error frame: %v", err)
		}
		if f.Type != "error" || f.Code != "too_many_clients" {
			t.Errorf("want error frame code=too_many_clients, got %+v", f)
		}
	})

	t.Run("abrupt_eof_handshake_closes_cleanly", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		c, _, err := websocket.Dial(ctx, wsURLFromHTTP(ts.URL, "/api/sessions/sess-eof-ws/terminal"), &websocket.DialOptions{
			HTTPHeader: http.Header{"Origin": []string{ts.URL}},
		})
		if err != nil {
			return // rejecting before upgrade is also acceptable
		}
		defer c.Close(websocket.StatusNormalClosure, "")
		f, readErr := readWSFrame(t, ctx, c)
		if readErr == nil && f.Type != "error" && f.Type != "exit" {
			t.Errorf("expected error/exit or close on abrupt socket EOF, got %+v", f)
		}
	})

	t.Run("malformed_frames_do_not_crash_bridge", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		c, _, err := websocket.Dial(ctx, wsURLFromHTTP(ts.URL, "/api/sessions/sess-echo-ws/terminal"), &websocket.DialOptions{
			HTTPHeader: http.Header{"Origin": []string{ts.URL}},
		})
		if err != nil {
			t.Fatalf("dial echo ws: %v", err)
		}
		defer c.Close(websocket.StatusNormalClosure, "")

		f1, err := readWSFrame(t, ctx, c)
		if err != nil || f1.Type != "ready" {
			t.Fatalf("want ready, got %+v err=%v", f1, err)
		}

		// Send bad JSON, unknown type, out-of-range resize, then valid input
		_ = c.Write(ctx, websocket.MessageText, []byte("{bad-json"))
		writeWSJSON(t, ctx, c, map[string]any{"type": "bogus"})
		writeWSJSON(t, ctx, c, map[string]any{"type": "resize", "cols": -1, "rows": 0})
		want := base64.StdEncoding.EncodeToString([]byte("ALIVE_AFTER_GARBAGE"))
		writeWSJSON(t, ctx, c, map[string]any{"type": "input", "data": want})

		f2, err := readWSFrame(t, ctx, c)
		if err != nil || f2.Type != "output" || f2.Data != want {
			t.Errorf("bridge failed to stay healthy after malformed frames: got %+v err=%v", f2, err)
		}
	})
}

// TestAPI_AG23_TerminalWS_RealPTY_E2E_Bidirectional_Resize_And_Exit runs a real launcher PTY
// connected through guard-web's WebSocket endpoint end-to-end under -race.
func TestAPI_AG23_TerminalWS_RealPTY_E2E_Bidirectional_Resize_And_Exit(t *testing.T) {
	ptmx, tty, err := pty.Open()
	if err != nil {
		t.Skipf("pty.Open unavailable: %v", err)
	}
	go func() { _, _ = io.Copy(io.Discard, ptmx) }()
	origStdin := os.Stdin
	os.Stdin = tty
	t.Cleanup(func() {
		os.Stdin = origStdin
		_ = tty.Close()
		_ = ptmx.Close()
	})

	ws := t.TempDir()
	sessDir, err := os.MkdirTemp("/tmp", "gw-ag23-e2e-")
	if err != nil {
		t.Fatalf("MkdirTemp: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(sessDir) })

	store, err := handoff.NewSQLiteStore(filepath.Join(ws, ".guard", "state.db"))
	if err != nil {
		t.Fatalf("NewSQLiteStore: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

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
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	// Isolate launcher env
	t.Setenv("GUARD_MODE", "")
	t.Setenv("GUARD_SESSION_ID", "")
	t.Setenv("GUARD_WORKSPACE", "")

	var stderr bytes.Buffer
	l := launcher.New(mgr, tty, &stderr)

	script := `
stty -echo 2>/dev/null || true
printf '\033[36mE2E_BANNER_READY\033[0m\n'
while IFS= read -r cmd; do
  if [ "$cmd" = "CHECK" ]; then
    printf 'E2E_DIM:%s\n' "$(stty size)"
  elif [ "$cmd" = "EXIT_NOW" ]; then
    printf 'E2E_GOODBYE\n'
    exit 0
  else
    printf 'E2E_GOT:%s\n' "$cmd"
  fi
done
`
	done := make(chan int, 1)
	go func() {
		done <- l.Run(core.ModeDev, ws, []string{"sh", "-c", script})
	}()

	// Wait for launcher session & socket
	var sess *session.Session
	waitDeadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(waitDeadline) {
		list, err := mgr.List()
		if err == nil && len(list) == 1 && list[0].ControlSocketPath != "" {
			if _, statErr := os.Stat(list[0].ControlSocketPath); statErr == nil {
				sess = list[0]
				break
			}
		}
		time.Sleep(25 * time.Millisecond)
	}
	if sess == nil {
		t.Fatal("timed out waiting for launcher session socket")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	c, _, err := websocket.Dial(ctx, wsURLFromHTTP(ts.URL, "/api/sessions/"+sess.ID+"/terminal"), &websocket.DialOptions{
		HTTPHeader: http.Header{"Origin": []string{ts.URL}},
	})
	if err != nil {
		t.Fatalf("WebSocket dial real PTY failed: %v", err)
	}
	defer c.Close(websocket.StatusNormalClosure, "")

	readUntil := func(marker string) string {
		t.Helper()
		var buf bytes.Buffer
		for {
			f, err := readWSFrame(t, ctx, c)
			if err != nil {
				t.Fatalf("readUntil(%q) failed: %v (buf=%q)", marker, err, buf.String())
			}
			if f.Type == "output" {
				raw, _ := base64.StdEncoding.DecodeString(f.Data)
				buf.Write(raw)
				if strings.Contains(buf.String(), marker) {
					return buf.String()
				}
			}
		}
	}

	// 1. Expect ready frame
	first, err := readWSFrame(t, ctx, c)
	if err != nil || first.Type != "ready" || first.Cols <= 0 || first.Rows <= 0 {
		t.Fatalf("want ready frame with positive dims, got %+v err=%v", first, err)
	}

	// 2. Expect startup banner (replay or live) with ANSI preserved
	banner := readUntil("E2E_BANNER_READY")
	if !strings.Contains(banner, "\x1b[36mE2E_BANNER_READY\x1b[0m") {
		t.Errorf("ANSI sequence lost through WebSocket bridge: %q", banner)
	}

	// 3. Resize via WS and verify PTY winsize updated
	writeWSJSON(t, ctx, c, map[string]any{"type": "resize", "cols": 105, "rows": 33})
	time.Sleep(80 * time.Millisecond)
	writeWSJSON(t, ctx, c, map[string]any{
		"type": "input",
		"data": base64.StdEncoding.EncodeToString([]byte("CHECK\r")),
	})
	_ = readUntil("E2E_DIM:33 105")

	// 4. Send oversized (>16 KiB) input via WS -> MUST NOT reach PTY child, followed by valid Korean UTF-8 command
	oversized := strings.Repeat("Z", 16*1024+32) + "WS_OVERSIZE_LEAK\r"
	writeWSJSON(t, ctx, c, map[string]any{
		"type": "input",
		"data": base64.StdEncoding.EncodeToString([]byte(oversized)),
	})
	writeWSJSON(t, ctx, c, map[string]any{
		"type": "input",
		"data": base64.StdEncoding.EncodeToString([]byte("실시간_터미널_검증\r")),
	})
	gotKorean := readUntil("E2E_GOT:실시간_터미널_검증")
	if strings.Contains(gotKorean, "WS_OVERSIZE_LEAK") {
		t.Errorf("oversized (>16 KiB) WS input leaked into PTY child!")
	}

	// 5. Exit child and verify exit frame propagates to WebSocket
	writeWSJSON(t, ctx, c, map[string]any{
		"type": "input",
		"data": base64.StdEncoding.EncodeToString([]byte("EXIT_NOW\r")),
	})

	gotExit := false
	for !gotExit {
		f, err := readWSFrame(t, ctx, c)
		if err != nil {
			break
		}
		if f.Type == "exit" {
			gotExit = true
		}
	}
	if !gotExit {
		t.Errorf("expected exit frame over WebSocket when PTY session terminates")
	}

	select {
	case code := <-done:
		if code != 0 {
			t.Fatalf("launcher.Run exit=%d stderr=%q", code, stderr.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for launcher E2E exit")
	}
}

// TestAPI_AG23_TerminalWS_Large128KiBReplay_Exact16KiBInput_And_NoSocket probes buffer/read-limit
// boundaries across the WebSocket bridge (128 KiB replay, exact 16 KiB input vs >16 KiB rejection,
// session without control socket, and abrupt disconnect cleanup).
func TestAPI_AG23_TerminalWS_Large128KiBReplay_Exact16KiBInput_And_NoSocket(t *testing.T) {
	srv, mgr, _, ws := newAG22WebTestServer(t)

	// 1. Session with NO control socket in same workspace
	mustCreateAG22Session(t, mgr, &session.Session{
		ID:        "sess-nosock-ws",
		Mode:      "TEST",
		PID:       os.Getpid(),
		Workspace: ws,
	})

	// 2. Mock launcher that replays 128 KiB in 4 x 32 KiB chunks and echoes received input length
	bigSock := mgr.SocketPath("sess-big-ws")
	var gotInputLens atomic.Int64
	startAG22MockControlSocket(t, bigSock, func(conn net.Conn) {
		r := bufio.NewReaderSize(conn, 256*1024)
		_, err := r.ReadBytes('\n')
		if err != nil {
			return
		}
		_, _ = conn.Write([]byte(`{"type":"ready","cols":120,"rows":40}` + "\n"))
		chunk32K := bytes.Repeat([]byte("A"), 32*1024)
		b64 := base64.StdEncoding.EncodeToString(chunk32K)
		for i := 0; i < 4; i++ {
			_, _ = conn.Write([]byte(`{"type":"output","data":"` + b64 + `"}` + "\n"))
		}
		endB64 := base64.StdEncoding.EncodeToString([]byte("REPLAY_128K_END"))
		_, _ = conn.Write([]byte(`{"type":"output","data":"` + endB64 + `"}` + "\n"))

		for {
			line, err := r.ReadBytes('\n')
			if err != nil {
				return
			}
			var in struct {
				Type string `json:"type"`
				Data string `json:"data"`
			}
			if json.Unmarshal(line, &in) == nil && in.Type == "input" {
				dec, decErr := base64.StdEncoding.DecodeString(in.Data)
				if decErr == nil {
					gotInputLens.Store(int64(len(dec)))
					ack := base64.StdEncoding.EncodeToString([]byte("ACK_LEN:" + strings.Repeat("x", 0) + string(rune('0'+len(dec)/16384))))
					_, _ = conn.Write([]byte(`{"type":"output","data":"` + ack + `"}` + "\n"))
				}
			}
		}
	})
	mustCreateAG22Session(t, mgr, &session.Session{
		ID: "sess-big-ws", Mode: "DEV", PID: os.Getpid(), Workspace: ws, ControlSocketPath: bigSock,
	})

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	t.Run("no_socket_session_returns_clean_error_not_500", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		c, resp, err := websocket.Dial(ctx, wsURLFromHTTP(ts.URL, "/api/sessions/sess-nosock-ws/terminal"), &websocket.DialOptions{
			HTTPHeader: http.Header{"Origin": []string{ts.URL}},
		})
		if err != nil {
			if resp != nil && resp.StatusCode >= 500 && resp.StatusCode != http.StatusServiceUnavailable {
				t.Errorf("no-socket session should not return HTTP %d; want 4xx/503 or WS error frame", resp.StatusCode)
			}
			return
		}
		defer c.Close(websocket.StatusNormalClosure, "")
		f, rerr := readWSFrame(t, ctx, c)
		if rerr != nil {
			return
		}
		if f.Type != "error" || f.Code == "" {
			t.Errorf("no-socket session expected error frame with code, got %+v", f)
		}
	})

	t.Run("128KiB_replay_4x32KiB_chunks_and_exact_16KiB_input", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		c, _, err := websocket.Dial(ctx, wsURLFromHTTP(ts.URL, "/api/sessions/sess-big-ws/terminal"), &websocket.DialOptions{
			HTTPHeader: http.Header{"Origin": []string{ts.URL}},
		})
		if err != nil {
			t.Fatalf("dial big ws: %v", err)
		}
		defer c.Close(websocket.StatusNormalClosure, "")
		c.SetReadLimit(256 * 1024)

		f1, err := readWSFrame(t, ctx, c)
		if err != nil || f1.Type != "ready" {
			t.Fatalf("want ready, got %+v err=%v", f1, err)
		}

		totalBytes := 0
		for {
			f, err := readWSFrame(t, ctx, c)
			if err != nil {
				t.Fatalf("reading 128KiB replay failed after %d bytes: %v", totalBytes, err)
			}
			if f.Type == "output" {
				raw, _ := base64.StdEncoding.DecodeString(f.Data)
				totalBytes += len(raw)
				if strings.Contains(string(raw), "REPLAY_128K_END") {
					break
				}
			}
		}
		if totalBytes < 128*1024 {
			t.Errorf("expected >= 128 KiB replayed through WS bridge, got %d bytes", totalBytes)
		}

		// Exact 16 KiB input boundary (16384 raw bytes -> 21848 base64 bytes) MUST succeed!
		exact16K := bytes.Repeat([]byte("B"), 16*1024)
		writeWSJSON(t, ctx, c, map[string]any{
			"type": "input",
			"data": base64.StdEncoding.EncodeToString(exact16K),
		})
		ackFrame, err := readWSFrame(t, ctx, c)
		if err != nil || ackFrame.Type != "output" {
			t.Fatalf("exact 16 KiB input failed through WS bridge: frame=%+v err=%v", ackFrame, err)
		}
		if gotInputLens.Load() != 16*1024 {
			t.Errorf("launcher received %d bytes for exact 16 KiB input, want %d", gotInputLens.Load(), 16*1024)
		}
	})
}
