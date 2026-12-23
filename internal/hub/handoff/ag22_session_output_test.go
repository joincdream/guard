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

func TestAG22_ReadSessionOutput_SuccessAndLinesClamping(t *testing.T) {
	env := newPushTestEnv(t)
	sockPath := env.sessMgr.SocketPath("dev-tail-ok")

	var gotReq struct {
		Type  string `json:"type"`
		Lines int    `json:"lines"`
	}
	startMockPushServer(t, sockPath, func(conn net.Conn) {
		_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
		line, err := bufio.NewReader(conn).ReadBytes('\n')
		if err != nil {
			return
		}
		_ = json.Unmarshal(line, &gotReq)
		_, _ = conn.Write([]byte(`{"ok":true,"lines":["PASS core","RUN test"],"updated_at":"2026-12-23T05:30:00Z"}` + "\n"))
	})

	sess := &session.Session{
		ID:                "dev-tail-ok",
		Mode:              "DEV",
		PID:               os.Getpid(),
		Workspace:         env.ws,
		ControlSocketPath: sockPath,
	}
	if err := env.sessMgr.Create(sess); err != nil {
		t.Fatalf("Create session: %v", err)
	}

	snap := handoff.ReadSessionOutput(context.Background(), env.sessMgr, sess, 25)
	if !snap.Available || !snap.CanPrompt || snap.Reason != "" {
		t.Fatalf("want Available=true CanPrompt=true Reason='', got %+v", snap)
	}
	if len(snap.Lines) != 2 || snap.Lines[0] != "PASS core" || snap.Lines[1] != "RUN test" {
		t.Errorf("unexpected lines: %+v", snap.Lines)
	}
	if snap.UpdatedAt == nil || snap.UpdatedAt.UTC().Format(time.RFC3339) != "2026-12-23T05:30:00Z" {
		t.Errorf("unexpected updated_at: %+v", snap.UpdatedAt)
	}
	if gotReq.Type != "tail" || gotReq.Lines != 25 {
		t.Errorf("expected wire request type=tail lines=25, got %+v", gotReq)
	}

	// Verify lines clamping on wire (>100 -> 100, <=0 -> default 20)
	_ = handoff.ReadSessionOutput(context.Background(), env.sessMgr, sess, 999)
	if gotReq.Lines != 100 {
		t.Errorf("expected lines=999 clamped to 100 on wire, got %d", gotReq.Lines)
	}
	_ = handoff.ReadSessionOutput(context.Background(), env.sessMgr, sess, 0)
	if gotReq.Lines != 20 {
		t.Errorf("expected lines=0 defaulted to 20 on wire, got %d", gotReq.Lines)
	}
}

func TestAG22_ReadSessionOutput_LegacyLauncherFallback(t *testing.T) {
	env := newPushTestEnv(t)
	sockPath := env.sessMgr.SocketPath("dev-legacy")

	startMockPushServer(t, sockPath, func(conn net.Conn) {
		_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
		_, _ = bufio.NewReader(conn).ReadBytes('\n')
		_, _ = conn.Write([]byte(`{"ok":false,"error":"unsupported type"}` + "\n"))
	})

	sess := &session.Session{
		ID:                "dev-legacy",
		Mode:              "DEV",
		PID:               os.Getpid(),
		Workspace:         env.ws,
		ControlSocketPath: sockPath,
	}
	if err := env.sessMgr.Create(sess); err != nil {
		t.Fatalf("Create session: %v", err)
	}

	snap := handoff.ReadSessionOutput(context.Background(), env.sessMgr, sess, 20)
	if snap.Available {
		t.Errorf("legacy launcher must return Available=false, got true")
	}
	if !snap.CanPrompt {
		t.Errorf("legacy launcher must still allow CanPrompt=true, got false")
	}
	if snap.Reason != "unsupported_launcher" {
		t.Errorf("legacy launcher want Reason='unsupported_launcher', got %q", snap.Reason)
	}
	if snap.Lines == nil {
		t.Errorf("expected non-nil empty slice for Lines, got nil")
	}
}

func TestAG22_ReadSessionOutput_SecurityAndUnavailableBoundaries(t *testing.T) {
	t.Run("nil_session_or_manager", func(t *testing.T) {
		env := newPushTestEnv(t)
		snap1 := handoff.ReadSessionOutput(context.Background(), nil, &session.Session{ID: "x"}, 20)
		if snap1.Available || snap1.CanPrompt || snap1.Reason != "socket_unavailable" {
			t.Errorf("nil sessMgr want unavailable/socket_unavailable, got %+v", snap1)
		}
		snap2 := handoff.ReadSessionOutput(context.Background(), env.sessMgr, nil, 20)
		if snap2.Available || snap2.CanPrompt || snap2.Reason == "" {
			t.Errorf("nil targetSess want Available=false CanPrompt=false non-empty reason, got %+v", snap2)
		}
	})

	t.Run("dead_pid_never_dials_socket", func(t *testing.T) {
		env := newPushTestEnv(t)
		cmd := exec.Command("true")
		if err := cmd.Run(); err != nil {
			t.Fatalf("spawn helper: %v", err)
		}
		deadPID := cmd.Process.Pid

		sockPath := env.sessMgr.SocketPath("dev-dead-tail")
		var dialed atomic.Bool
		startMockPushServer(t, sockPath, func(conn net.Conn) {
			dialed.Store(true)
			_, _ = conn.Write([]byte(`{"ok":true,"lines":["leak"]}` + "\n"))
		})

		sess := &session.Session{
			ID:                "dev-dead-tail",
			Mode:              "DEV",
			PID:               deadPID,
			Workspace:         env.ws,
			ControlSocketPath: sockPath,
		}
		snap := handoff.ReadSessionOutput(context.Background(), env.sessMgr, sess, 20)
		if snap.Available || snap.CanPrompt || snap.Reason != "socket_unavailable" {
			t.Errorf("dead PID want socket_unavailable, got %+v", snap)
		}
		if dialed.Load() {
			t.Errorf("ReadSessionOutput MUST NOT dial socket for dead PID")
		}
	})

	t.Run("symlink_escape_blocked", func(t *testing.T) {
		env := newPushTestEnv(t)
		outsideDir, err := os.MkdirTemp("/tmp", "gh-tail-out-")
		if err != nil {
			t.Fatalf("MkdirTemp: %v", err)
		}
		t.Cleanup(func() { _ = os.RemoveAll(outsideDir) })

		outsideSock := filepath.Join(outsideDir, "evil.sock")
		var dialed atomic.Bool
		startMockPushServer(t, outsideSock, func(conn net.Conn) {
			dialed.Store(true)
			_, _ = conn.Write([]byte(`{"ok":true,"lines":["stolen"]}` + "\n"))
		})

		symlinkSock := env.sessMgr.SocketPath("dev-sym-tail")
		if err := os.Symlink(outsideSock, symlinkSock); err != nil {
			t.Fatalf("Symlink: %v", err)
		}

		sess := &session.Session{
			ID:                "dev-sym-tail",
			Mode:              "DEV",
			PID:               os.Getpid(),
			Workspace:         env.ws,
			ControlSocketPath: symlinkSock,
		}
		snap := handoff.ReadSessionOutput(context.Background(), env.sessMgr, sess, 20)
		if snap.Available || snap.CanPrompt || snap.Reason != "socket_unavailable" {
			t.Errorf("symlink escape want socket_unavailable, got %+v", snap)
		}
		if dialed.Load() {
			t.Errorf("ReadSessionOutput MUST NOT dial symlink target outside session dir")
		}
	})

	t.Run("regular_file_not_socket", func(t *testing.T) {
		env := newPushTestEnv(t)
		fakeSock := env.sessMgr.SocketPath("dev-reg-tail")
		if err := os.WriteFile(fakeSock, []byte("fake"), 0o600); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
		sess := &session.Session{
			ID:                "dev-reg-tail",
			Mode:              "DEV",
			PID:               os.Getpid(),
			Workspace:         env.ws,
			ControlSocketPath: fakeSock,
		}
		snap := handoff.ReadSessionOutput(context.Background(), env.sessMgr, sess, 20)
		if snap.Available || snap.CanPrompt || snap.Reason != "socket_unavailable" {
			t.Errorf("regular file want socket_unavailable, got %+v", snap)
		}
	})

	t.Run("hanging_socket_respects_ctx_timeout", func(t *testing.T) {
		env := newPushTestEnv(t)
		sockPath := env.sessMgr.SocketPath("dev-hang-tail")
		unblock := make(chan struct{})
		t.Cleanup(func() { close(unblock) })
		startMockPushServer(t, sockPath, func(conn net.Conn) {
			<-unblock
		})

		sess := &session.Session{
			ID:                "dev-hang-tail",
			Mode:              "DEV",
			PID:               os.Getpid(),
			Workspace:         env.ws,
			ControlSocketPath: sockPath,
		}
		ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		defer cancel()
		start := time.Now()
		snap := handoff.ReadSessionOutput(ctx, env.sessMgr, sess, 20)
		if snap.Available {
			t.Errorf("hanging socket want Available=false, got true")
		}
		if time.Since(start) > 2*time.Second {
			t.Errorf("ReadSessionOutput blocked past ctx deadline: %v", time.Since(start))
		}
	})

	t.Run("malformed_json_and_oversized_response_bounded", func(t *testing.T) {
		env := newPushTestEnv(t)
		sockPath := env.sessMgr.SocketPath("dev-badjson-tail")
		startMockPushServer(t, sockPath, func(conn net.Conn) {
			_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
			_, _ = bufio.NewReader(conn).ReadBytes('\n')
			// Send >200KB garbage without crashing or OOMing reader
			_, _ = conn.Write([]byte(strings.Repeat("X", 200*1024) + "\n"))
		})

		sess := &session.Session{
			ID:                "dev-badjson-tail",
			Mode:              "DEV",
			PID:               os.Getpid(),
			Workspace:         env.ws,
			ControlSocketPath: sockPath,
		}
		snap := handoff.ReadSessionOutput(context.Background(), env.sessMgr, sess, 20)
		if snap.Available {
			t.Errorf("garbage/oversized response must return Available=false, got true")
		}
	})
}

func TestAG22_PushRawPrompt_SanitizationAndEmptyAfterSanitize(t *testing.T) {
	env := newPushTestEnv(t)
	sockPath := env.sessMgr.SocketPath("dev-raw-prompt")

	received := make(chan pushWireReq, 2)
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
		_, _ = conn.Write([]byte(`{"ok":true}` + "\n"))
	})

	sess := &session.Session{
		ID:                "dev-raw-prompt",
		Mode:              "DEV",
		PID:               os.Getpid(),
		Workspace:         env.ws,
		ControlSocketPath: sockPath,
	}

	// 1. Control chars ONLY -> must be rejected without dialing/pushing empty prompt!
	pushedEmpty, reasonEmpty := handoff.PushRawPrompt(context.Background(), env.sessMgr, sess, "\r\n\x1b\x07\x7f   ")
	if pushedEmpty || reasonEmpty == "" {
		t.Errorf("control-char-only prompt must NOT be pushed: pushed=%v reason=%q", pushedEmpty, reasonEmpty)
	}

	// 2. Mixed control chars + text -> sanitized before wire transmission
	pushed, reason := handoff.PushRawPrompt(context.Background(), env.sessMgr, sess, "run\r\n\x1b[31mtests\x07\x7fnow")
	if !pushed || reason != "" {
		t.Fatalf("expected PushRawPrompt success, got pushed=%v reason=%q", pushed, reason)
	}
	select {
	case req := <-received:
		if req.Type != "prompt" {
			t.Errorf("want type=prompt, got %q", req.Type)
		}
		for _, r := range req.Text {
			if r <= 0x1f || r == 0x7f {
				t.Errorf("control char 0x%02x leaked in PushRawPrompt: %q", r, req.Text)
			}
		}
		if !strings.Contains(req.Text, "run") || !strings.Contains(req.Text, "tests") {
			t.Errorf("unexpected sanitized prompt text: %q", req.Text)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for PushRawPrompt")
	}
}
