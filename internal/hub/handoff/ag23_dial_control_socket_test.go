package handoff_test

import (
	"context"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"guard/internal/hub/handoff"
	"guard/internal/hub/session"
)

func TestAG23_DialControlSocket_ValidAndSecurityBoundaries(t *testing.T) {
	t.Run("valid_socket_dials_without_short_deadline", func(t *testing.T) {
		env := newPushTestEnv(t)
		sockPath := env.sessMgr.SocketPath("ag23-valid")

		startMockPushServer(t, sockPath, func(conn net.Conn) {
			buf := make([]byte, 16)
			n, err := conn.Read(buf)
			if err != nil {
				return
			}
			_, _ = conn.Write(buf[:n])
		})

		sess := &session.Session{
			ID:                "ag23-valid",
			Mode:              "DEV",
			PID:               os.Getpid(),
			Workspace:         env.ws,
			ControlSocketPath: sockPath,
		}
		if err := env.sessMgr.Create(sess); err != nil {
			t.Fatalf("Create session: %v", err)
		}

		conn, err := handoff.DialControlSocket(context.Background(), env.sessMgr, sess)
		if err != nil {
			t.Fatalf("DialControlSocket valid want nil err, got %v", err)
		}
		defer conn.Close()

		_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
		if _, err := conn.Write([]byte("ping")); err != nil {
			t.Fatalf("write: %v", err)
		}
		buf := make([]byte, 4)
		if _, err := conn.Read(buf); err != nil || string(buf) != "ping" {
			t.Fatalf("read echo want 'ping', got %q err=%v", string(buf), err)
		}
	})

	t.Run("nil_args_and_empty_socket_path", func(t *testing.T) {
		env := newPushTestEnv(t)
		if conn, err := handoff.DialControlSocket(context.Background(), nil, &session.Session{ID: "x"}); err == nil {
			_ = conn.Close()
			t.Errorf("nil sessMgr must fail")
		}
		if conn, err := handoff.DialControlSocket(context.Background(), env.sessMgr, nil); err == nil {
			_ = conn.Close()
			t.Errorf("nil targetSess must fail")
		}
		if conn, err := handoff.DialControlSocket(context.Background(), env.sessMgr, &session.Session{
			ID:        "nosock",
			PID:       os.Getpid(),
			Workspace: env.ws,
		}); err == nil {
			_ = conn.Close()
			t.Errorf("empty ControlSocketPath must fail")
		}
	})

	t.Run("dead_pid_never_dials", func(t *testing.T) {
		env := newPushTestEnv(t)
		cmd := exec.Command("true")
		if err := cmd.Run(); err != nil {
			t.Fatalf("run true: %v", err)
		}
		deadPID := cmd.Process.Pid

		sockPath := env.sessMgr.SocketPath("ag23-dead")
		var dialed atomic.Bool
		startMockPushServer(t, sockPath, func(conn net.Conn) {
			dialed.Store(true)
		})

		sess := &session.Session{
			ID:                "ag23-dead",
			Mode:              "DEV",
			PID:               deadPID,
			Workspace:         env.ws,
			ControlSocketPath: sockPath,
		}
		if conn, err := handoff.DialControlSocket(context.Background(), env.sessMgr, sess); err == nil {
			_ = conn.Close()
			t.Errorf("dead PID must fail DialControlSocket")
		}
		if dialed.Load() {
			t.Errorf("DialControlSocket MUST NOT dial socket for dead PID")
		}
	})

	t.Run("symlink_escape_blocked", func(t *testing.T) {
		env := newPushTestEnv(t)
		outsideDir, err := os.MkdirTemp("/tmp", "ag23-out-")
		if err != nil {
			t.Fatalf("MkdirTemp: %v", err)
		}
		t.Cleanup(func() { _ = os.RemoveAll(outsideDir) })

		outsideSock := filepath.Join(outsideDir, "evil.sock")
		var dialed atomic.Bool
		startMockPushServer(t, outsideSock, func(conn net.Conn) {
			dialed.Store(true)
		})

		symSock := env.sessMgr.SocketPath("ag23-sym")
		if err := os.Symlink(outsideSock, symSock); err != nil {
			t.Fatalf("Symlink: %v", err)
		}

		sess := &session.Session{
			ID:                "ag23-sym",
			Mode:              "DEV",
			PID:               os.Getpid(),
			Workspace:         env.ws,
			ControlSocketPath: symSock,
		}
		if conn, err := handoff.DialControlSocket(context.Background(), env.sessMgr, sess); err == nil {
			_ = conn.Close()
			t.Errorf("symlink escape must fail DialControlSocket")
		}
		if dialed.Load() {
			t.Errorf("DialControlSocket MUST NOT dial symlink target outside session dir")
		}
	})

	t.Run("direct_outside_path_blocked", func(t *testing.T) {
		env := newPushTestEnv(t)
		outsideDir, err := os.MkdirTemp("/tmp", "ag23-direct-")
		if err != nil {
			t.Fatalf("MkdirTemp: %v", err)
		}
		t.Cleanup(func() { _ = os.RemoveAll(outsideDir) })

		outsideSock := filepath.Join(outsideDir, "outside.sock")
		var dialed atomic.Bool
		startMockPushServer(t, outsideSock, func(conn net.Conn) {
			dialed.Store(true)
		})

		sess := &session.Session{
			ID:                "ag23-outside",
			Mode:              "DEV",
			PID:               os.Getpid(),
			Workspace:         env.ws,
			ControlSocketPath: outsideSock,
		}
		if conn, err := handoff.DialControlSocket(context.Background(), env.sessMgr, sess); err == nil {
			_ = conn.Close()
			t.Errorf("outside socket path must fail DialControlSocket")
		}
		if dialed.Load() {
			t.Errorf("DialControlSocket MUST NOT dial socket outside session dir")
		}
	})

	t.Run("permissive_0666_socket_rejected", func(t *testing.T) {
		env := newPushTestEnv(t)
		sockPath := env.sessMgr.SocketPath("ag23-perm666")
		var dialed atomic.Bool
		startMockPushServer(t, sockPath, func(conn net.Conn) {
			dialed.Store(true)
		})
		// Deliberately weaken permissions to world-writable 0666 (violates 0600 requirement in AG-23 spec 3.3)
		if err := os.Chmod(sockPath, 0o666); err != nil {
			t.Fatalf("Chmod 0666: %v", err)
		}

		sess := &session.Session{
			ID:                "ag23-perm666",
			Mode:              "DEV",
			PID:               os.Getpid(),
			Workspace:         env.ws,
			ControlSocketPath: sockPath,
		}
		if conn, err := handoff.DialControlSocket(context.Background(), env.sessMgr, sess); err == nil {
			_ = conn.Close()
			t.Errorf("world-writable 0666 socket MUST be rejected (spec 3.3 requires 0600 verification)")
		}
		if dialed.Load() {
			t.Errorf("DialControlSocket MUST NOT dial non-0600 socket")
		}
	})

	t.Run("canceled_context_fails", func(t *testing.T) {
		env := newPushTestEnv(t)
		sockPath := env.sessMgr.SocketPath("ag23-cancel")
		startMockPushServer(t, sockPath, func(conn net.Conn) {})

		sess := &session.Session{
			ID:                "ag23-cancel",
			Mode:              "DEV",
			PID:               os.Getpid(),
			Workspace:         env.ws,
			ControlSocketPath: sockPath,
		}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if conn, err := handoff.DialControlSocket(ctx, env.sessMgr, sess); err == nil {
			_ = conn.Close()
			t.Errorf("canceled context must fail DialControlSocket")
		}
	})
}
