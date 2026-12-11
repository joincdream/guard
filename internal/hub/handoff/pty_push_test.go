package handoff_test

import (
	"bufio"
	"context"
	"encoding/json"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"guard/internal/hub/handoff"
	"guard/internal/hub/session"
)

type pushTestEnv struct {
	ws      string
	sessDir string
	sessMgr *session.Manager
	coord   handoff.Coordinator
}

func newPushTestEnv(t *testing.T) *pushTestEnv {
	t.Helper()
	ws := t.TempDir()
	sessDir, err := os.MkdirTemp("/tmp", "gh-push-")
	if err != nil {
		t.Fatalf("MkdirTemp sessDir: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(sessDir) })

	store, err := handoff.NewSQLiteStore(filepath.Join(ws, ".guard", "state.db"))
	if err != nil {
		t.Fatalf("NewSQLiteStore: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	board, err := handoff.NewMarkdownBoardWriter(filepath.Join(ws, ".guard", "board"))
	if err != nil {
		t.Fatalf("NewMarkdownBoardWriter: %v", err)
	}

	sessMgr := session.NewManager(sessDir)
	coord, err := handoff.NewCoordinator(store, board, sessMgr, ws, []string{"plan", "dev", "test", "review", "all"}, handoff.TrustPolicy{})
	if err != nil {
		t.Fatalf("NewCoordinator: %v", err)
	}

	return &pushTestEnv{
		ws:      ws,
		sessDir: sessDir,
		sessMgr: sessMgr,
		coord:   coord,
	}
}

type pushWireReq struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

func startMockPushServer(t *testing.T, sockPath string, handler func(net.Conn)) {
	t.Helper()
	ln, err := net.Listen("unix", sockPath)
	if err != nil {
		t.Fatalf("Listen unix %s: %v", sockPath, err)
	}
	if err := os.Chmod(sockPath, 0o600); err != nil {
		_ = ln.Close()
		t.Fatalf("Chmod %s: %v", sockPath, err)
	}
	t.Cleanup(func() {
		_ = ln.Close()
		_ = os.Remove(sockPath)
	})
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				handler(c)
			}(conn)
		}
	}()
}

func TestApprove_PushSuccessAndControlCharSanitizing(t *testing.T) {
	env := newPushTestEnv(t)
	sockPath := env.sessMgr.SocketPath("dev-live")

	received := make(chan pushWireReq, 1)
	startMockPushServer(t, sockPath, func(conn net.Conn) {
		_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
		line, err := bufio.NewReader(conn).ReadBytes('\n')
		if err != nil {
			return
		}
		var req pushWireReq
		if err := json.Unmarshal(line, &req); err != nil {
			return
		}
		received <- req
		_, _ = conn.Write([]byte("{\"ok\":true}\n"))
	})

	if err := env.sessMgr.Create(&session.Session{
		ID:                "dev-live",
		Mode:              "DEV",
		PID:               os.Getpid(),
		Workspace:         env.ws,
		ControlSocketPath: sockPath,
	}); err != nil {
		t.Fatalf("Create session: %v", err)
	}

	ctx := context.Background()
	item, err := env.coord.Send(ctx, handoff.SendRequest{
		Type:    handoff.TypeTask,
		From:    handoff.HandoffNode{Mode: "plan"},
		To:      handoff.HandoffNode{Mode: "dev"},
		Summary: "인젝션\r\n테스트\x1b[31m\x07\x7f요약",
		Targets: []string{"internal/app.go"},
		Actor:   "plan",
	})
	if err != nil {
		t.Fatalf("Send: %v", err)
	}

	res, err := env.coord.Approve(ctx, item.ID, "", "human")
	if err != nil {
		t.Fatalf("Approve: %v", err)
	}
	if res.Item.Status != handoff.StatusSent {
		t.Fatalf("expected StatusSent, got %s", res.Item.Status)
	}
	if !res.Pushed {
		t.Fatalf("expected ApproveResult.Pushed=true, got false")
	}
	if res.SessionID != "dev-live" || res.InboxPath == "" {
		t.Errorf("unexpected delivery metadata: session=%q inbox=%q", res.SessionID, res.InboxPath)
	}

	select {
	case req := <-received:
		if req.Type != "prompt" {
			t.Errorf("expected push type=prompt, got %q", req.Type)
		}
		if !strings.Contains(req.Text, item.ID) || !strings.Contains(req.Text, item.RootID) {
			t.Errorf("expected prompt to contain ticket ID %q and root ID %q, got %q", item.ID, item.RootID, req.Text)
		}
		if !strings.Contains(req.Text, "guard handoff show") {
			t.Errorf("expected prompt to instruct guard handoff show, got %q", req.Text)
		}
		for _, r := range req.Text {
			if r <= 0x1f || r == 0x7f {
				t.Errorf("unsanitized control character 0x%02x found in pushed prompt: %q", r, req.Text)
			}
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for push request on mock unix socket")
	}
}

func TestApprove_PushNonBlockingFallbacks(t *testing.T) {
	t.Run("missing_socket_path", func(t *testing.T) {
		env := newPushTestEnv(t)
		if err := env.sessMgr.Create(&session.Session{
			ID:        "dev-nosock",
			Mode:      "DEV",
			PID:       os.Getpid(),
			Workspace: env.ws,
		}); err != nil {
			t.Fatalf("Create session: %v", err)
		}
		ctx := context.Background()
		item, err := env.coord.Send(ctx, handoff.SendRequest{
			Type:    handoff.TypeTask,
			From:    handoff.HandoffNode{Mode: "plan"},
			To:      handoff.HandoffNode{Mode: "dev"},
			Summary: "소켓 없는 비-TTY 세션",
		})
		if err != nil {
			t.Fatalf("Send: %v", err)
		}
		res, err := env.coord.Approve(ctx, item.ID, "", "human")
		if err != nil {
			t.Fatalf("Approve should not fail: %v", err)
		}
		if res.Item.Status != handoff.StatusSent || res.Pushed {
			t.Errorf("want StatusSent & Pushed=false, got status=%s pushed=%v", res.Item.Status, res.Pushed)
		}
		if res.InboxPath == "" {
			t.Errorf("expected InboxPath to be written even when push skipped")
		}
	})

	t.Run("nonexistent_socket_file", func(t *testing.T) {
		env := newPushTestEnv(t)
		if err := env.sessMgr.Create(&session.Session{
			ID:                "dev-missing",
			Mode:              "DEV",
			PID:               os.Getpid(),
			Workspace:         env.ws,
			ControlSocketPath: env.sessMgr.SocketPath("dev-missing"),
		}); err != nil {
			t.Fatalf("Create session: %v", err)
		}
		ctx := context.Background()
		item, err := env.coord.Send(ctx, handoff.SendRequest{
			Type:    handoff.TypeTask,
			From:    handoff.HandoffNode{Mode: "plan"},
			To:      handoff.HandoffNode{Mode: "dev"},
			Summary: "소켓 파일 부재",
		})
		if err != nil {
			t.Fatalf("Send: %v", err)
		}
		res, err := env.coord.Approve(ctx, item.ID, "", "human")
		if err != nil {
			t.Fatalf("Approve should not fail: %v", err)
		}
		if res.Item.Status != handoff.StatusSent || res.Pushed {
			t.Errorf("want StatusSent & Pushed=false, got status=%s pushed=%v", res.Item.Status, res.Pushed)
		}
	})

	t.Run("stale_pid_session_blocked_from_push", func(t *testing.T) {
		env := newPushTestEnv(t)
		cmd := exec.Command("true")
		if err := cmd.Run(); err != nil {
			t.Fatalf("spawn helper: %v", err)
		}
		deadPID := cmd.Process.Pid

		sockPath := env.sessMgr.SocketPath("dev-stale")
		var dialed atomic.Bool
		startMockPushServer(t, sockPath, func(conn net.Conn) {
			dialed.Store(true)
			_, _ = conn.Write([]byte("{\"ok\":true}\n"))
		})

		if err := env.sessMgr.Create(&session.Session{
			ID:                "dev-stale",
			Mode:              "DEV",
			PID:               deadPID,
			Workspace:         env.ws,
			ControlSocketPath: sockPath,
		}); err != nil {
			t.Fatalf("Create session: %v", err)
		}

		ctx := context.Background()
		item, err := env.coord.Send(ctx, handoff.SendRequest{
			Type:    handoff.TypeTask,
			From:    handoff.HandoffNode{Mode: "plan"},
			To:      handoff.HandoffNode{Mode: "dev", SessionID: "dev-stale"},
			Summary: "Stale PID 세션",
		})
		if err != nil {
			t.Fatalf("Send: %v", err)
		}
		res, err := env.coord.Approve(ctx, item.ID, "", "human")
		if err != nil {
			t.Fatalf("Approve should not fail: %v", err)
		}
		if res.Item.Status != handoff.StatusSent || res.Pushed {
			t.Errorf("want StatusSent & Pushed=false for stale PID, got status=%s pushed=%v", res.Item.Status, res.Pushed)
		}
		if dialed.Load() {
			t.Errorf("pusher should not dial socket when target session PID is dead")
		}
	})

	t.Run("regular_file_not_socket", func(t *testing.T) {
		env := newPushTestEnv(t)
		fakeSock := env.sessMgr.SocketPath("dev-regfile")
		if err := os.WriteFile(fakeSock, []byte("not a socket"), 0o600); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
		if err := env.sessMgr.Create(&session.Session{
			ID:                "dev-regfile",
			Mode:              "DEV",
			PID:               os.Getpid(),
			Workspace:         env.ws,
			ControlSocketPath: fakeSock,
		}); err != nil {
			t.Fatalf("Create session: %v", err)
		}
		ctx := context.Background()
		item, err := env.coord.Send(ctx, handoff.SendRequest{
			Type:    handoff.TypeTask,
			From:    handoff.HandoffNode{Mode: "plan"},
			To:      handoff.HandoffNode{Mode: "dev"},
			Summary: "일반 파일 소켓 위장",
		})
		if err != nil {
			t.Fatalf("Send: %v", err)
		}
		res, err := env.coord.Approve(ctx, item.ID, "", "human")
		if err != nil {
			t.Fatalf("Approve should not fail: %v", err)
		}
		if res.Item.Status != handoff.StatusSent || res.Pushed {
			t.Errorf("want StatusSent & Pushed=false for regular file, got status=%s pushed=%v", res.Item.Status, res.Pushed)
		}
	})

	t.Run("symlink_escape_outside_session_dir_blocked", func(t *testing.T) {
		env := newPushTestEnv(t)
		outsideDir, err := os.MkdirTemp("/tmp", "gh-out-")
		if err != nil {
			t.Fatalf("MkdirTemp outsideDir: %v", err)
		}
		t.Cleanup(func() { _ = os.RemoveAll(outsideDir) })

		outsideSock := filepath.Join(outsideDir, "evil.sock")
		var dialed atomic.Bool
		startMockPushServer(t, outsideSock, func(conn net.Conn) {
			dialed.Store(true)
			_, _ = conn.Write([]byte("{\"ok\":true}\n"))
		})

		symlinkSock := env.sessMgr.SocketPath("dev-symlink")
		if err := os.Symlink(outsideSock, symlinkSock); err != nil {
			t.Fatalf("Symlink: %v", err)
		}

		if err := env.sessMgr.Create(&session.Session{
			ID:                "dev-symlink",
			Mode:              "DEV",
			PID:               os.Getpid(),
			Workspace:         env.ws,
			ControlSocketPath: symlinkSock,
		}); err != nil {
			t.Fatalf("Create session: %v", err)
		}

		ctx := context.Background()
		item, err := env.coord.Send(ctx, handoff.SendRequest{
			Type:    handoff.TypeTask,
			From:    handoff.HandoffNode{Mode: "plan"},
			To:      handoff.HandoffNode{Mode: "dev"},
			Summary: "심볼릭 링크 경계 탈출 시도",
		})
		if err != nil {
			t.Fatalf("Send: %v", err)
		}
		res, err := env.coord.Approve(ctx, item.ID, "", "human")
		if err != nil {
			t.Fatalf("Approve should not fail: %v", err)
		}
		if res.Item.Status != handoff.StatusSent || res.Pushed {
			t.Errorf("want StatusSent & Pushed=false for symlink escape, got status=%s pushed=%v", res.Item.Status, res.Pushed)
		}
		if dialed.Load() {
			t.Errorf("pusher MUST NOT dial symlink target outside session dir")
		}
	})

	t.Run("outside_session_dir_direct_path_blocked", func(t *testing.T) {
		env := newPushTestEnv(t)
		outsideDir, err := os.MkdirTemp("/tmp", "gh-ext-")
		if err != nil {
			t.Fatalf("MkdirTemp outsideDir: %v", err)
		}
		t.Cleanup(func() { _ = os.RemoveAll(outsideDir) })

		outsideSock := filepath.Join(outsideDir, "direct.sock")
		var dialed atomic.Bool
		startMockPushServer(t, outsideSock, func(conn net.Conn) {
			dialed.Store(true)
			_, _ = conn.Write([]byte("{\"ok\":true}\n"))
		})

		if err := env.sessMgr.Create(&session.Session{
			ID:                "dev-ext",
			Mode:              "DEV",
			PID:               os.Getpid(),
			Workspace:         env.ws,
			ControlSocketPath: outsideSock,
		}); err != nil {
			t.Fatalf("Create session: %v", err)
		}

		ctx := context.Background()
		item, err := env.coord.Send(ctx, handoff.SendRequest{
			Type:    handoff.TypeTask,
			From:    handoff.HandoffNode{Mode: "plan"},
			To:      handoff.HandoffNode{Mode: "dev"},
			Summary: "세션 디렉토리 외부 소켓 직접 지정",
		})
		if err != nil {
			t.Fatalf("Send: %v", err)
		}
		res, err := env.coord.Approve(ctx, item.ID, "", "human")
		if err != nil {
			t.Fatalf("Approve should not fail: %v", err)
		}
		if res.Item.Status != handoff.StatusSent || res.Pushed {
			t.Errorf("want StatusSent & Pushed=false for outside socket, got status=%s pushed=%v", res.Item.Status, res.Pushed)
		}
		if dialed.Load() {
			t.Errorf("pusher MUST NOT dial socket outside session dir")
		}
	})

	t.Run("server_timeout_non_blocking", func(t *testing.T) {
		env := newPushTestEnv(t)
		sockPath := env.sessMgr.SocketPath("dev-hang")
		unblock := make(chan struct{})
		t.Cleanup(func() { close(unblock) })

		startMockPushServer(t, sockPath, func(conn net.Conn) {
			// Accept connection and intentionally hang without responding.
			<-unblock
		})

		if err := env.sessMgr.Create(&session.Session{
			ID:                "dev-hang",
			Mode:              "DEV",
			PID:               os.Getpid(),
			Workspace:         env.ws,
			ControlSocketPath: sockPath,
		}); err != nil {
			t.Fatalf("Create session: %v", err)
		}

		item, err := env.coord.Send(context.Background(), handoff.SendRequest{
			Type:    handoff.TypeTask,
			From:    handoff.HandoffNode{Mode: "plan"},
			To:      handoff.HandoffNode{Mode: "dev"},
			Summary: "소켓 응답 지연 타임아웃",
		})
		if err != nil {
			t.Fatalf("Send: %v", err)
		}

		// Use a short deadline ctx so the test finishes quickly while verifying ctx timeout fallback.
		start := time.Now()
		ctx, cancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
		defer cancel()

		res, err := env.coord.Approve(ctx, item.ID, "", "human")
		elapsed := time.Since(start)
		if err != nil {
			t.Fatalf("Approve should not fail on push timeout: %v", err)
		}
		if res.Item.Status != handoff.StatusSent || res.Pushed {
			t.Errorf("want StatusSent & Pushed=false on timeout, got status=%s pushed=%v", res.Item.Status, res.Pushed)
		}
		if elapsed > 2*time.Second {
			t.Errorf("Approve blocked too long on hanging socket: %v", elapsed)
		}
	})

	t.Run("server_returns_ok_false", func(t *testing.T) {
		env := newPushTestEnv(t)
		sockPath := env.sessMgr.SocketPath("dev-nack")
		startMockPushServer(t, sockPath, func(conn net.Conn) {
			_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
			_, _ = bufio.NewReader(conn).ReadBytes('\n')
			_, _ = conn.Write([]byte("{\"ok\":false,\"error\":\"busy\"}\n"))
		})

		if err := env.sessMgr.Create(&session.Session{
			ID:                "dev-nack",
			Mode:              "DEV",
			PID:               os.Getpid(),
			Workspace:         env.ws,
			ControlSocketPath: sockPath,
		}); err != nil {
			t.Fatalf("Create session: %v", err)
		}

		ctx := context.Background()
		item, err := env.coord.Send(ctx, handoff.SendRequest{
			Type:    handoff.TypeTask,
			From:    handoff.HandoffNode{Mode: "plan"},
			To:      handoff.HandoffNode{Mode: "dev"},
			Summary: "서버 ok=false 응답",
		})
		if err != nil {
			t.Fatalf("Send: %v", err)
		}
		res, err := env.coord.Approve(ctx, item.ID, "", "human")
		if err != nil {
			t.Fatalf("Approve should not fail on nack: %v", err)
		}
		if res.Item.Status != handoff.StatusSent || res.Pushed {
			t.Errorf("want StatusSent & Pushed=false on ok=false, got status=%s pushed=%v", res.Item.Status, res.Pushed)
		}
	})
}
