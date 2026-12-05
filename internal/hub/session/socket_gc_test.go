package session

import (
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func newShortTempDir(t *testing.T, prefix string) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", prefix)
	if err != nil {
		t.Fatalf("MkdirTemp: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

func TestManager_SocketPathAndDirPermissions(t *testing.T) {
	base := newShortTempDir(t, "gs-perm-")
	sessDir := filepath.Join(base, "sessions")
	mgr := NewManager(sessDir)

	gotPath := mgr.SocketPath("abc12345")
	wantPath := filepath.Join(sessDir, "abc12345.sock")
	if gotPath != wantPath {
		t.Fatalf("SocketPath want %q, got %q", wantPath, gotPath)
	}

	if err := mgr.Create(&Session{
		ID:                "abc12345",
		Mode:              "DEV",
		PID:               os.Getpid(),
		Workspace:         "/tmp/ws",
		ControlSocketPath: gotPath,
	}); err != nil {
		t.Fatalf("Create failed: %v", err)
	}

	info, err := os.Stat(sessDir)
	if err != nil {
		t.Fatalf("Stat sessDir: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o700 {
		t.Errorf("session dir perm want 0700, got %04o", perm)
	}

	got, err := mgr.Get("abc12345")
	if err != nil {
		t.Fatalf("Get failed: %v", err)
	}
	if got.ControlSocketPath != gotPath {
		t.Errorf("ControlSocketPath want %q, got %q", gotPath, got.ControlSocketPath)
	}
}

func TestManager_DeleteAndDeleteAllCleanSockets(t *testing.T) {
	dir := newShortTempDir(t, "gs-del-")
	mgr := NewManager(dir)

	// Session 1: verify Delete removes both .json and .sock
	sock1 := mgr.SocketPath("sess-del-1")
	if err := mgr.Create(&Session{
		ID:                "sess-del-1",
		Mode:              "DEV",
		PID:               os.Getpid(),
		Workspace:         "/tmp/ws",
		ControlSocketPath: sock1,
	}); err != nil {
		t.Fatalf("Create sess-del-1: %v", err)
	}
	if err := os.WriteFile(sock1, nil, 0o600); err != nil {
		t.Fatalf("create dummy sock1: %v", err)
	}

	if err := mgr.Delete("sess-del-1"); err != nil {
		t.Fatalf("Delete sess-del-1: %v", err)
	}
	if _, err := os.Stat(sock1); !os.IsNotExist(err) {
		t.Errorf("expected sock1 to be removed by Delete, got err=%v", err)
	}

	// Session 2 + orphan socket: verify DeleteAll removes all .json and .sock files
	sock2 := mgr.SocketPath("sess-del-2")
	if err := mgr.Create(&Session{
		ID:                "sess-del-2",
		Mode:              "TEST",
		PID:               os.Getpid(),
		Workspace:         "/tmp/ws",
		ControlSocketPath: sock2,
	}); err != nil {
		t.Fatalf("Create sess-del-2: %v", err)
	}
	if err := os.WriteFile(sock2, nil, 0o600); err != nil {
		t.Fatalf("create dummy sock2: %v", err)
	}
	orphanSock := mgr.SocketPath("orphan-del")
	if err := os.WriteFile(orphanSock, nil, 0o600); err != nil {
		t.Fatalf("create orphan sock: %v", err)
	}

	if _, err := mgr.DeleteAll(); err != nil {
		t.Fatalf("DeleteAll: %v", err)
	}
	for _, p := range []string{sock2, orphanSock} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("expected %s to be removed by DeleteAll, got err=%v", p, err)
		}
	}
}

func TestManager_CleanAndList_OrphanAndStaleSockets(t *testing.T) {
	dir := newShortTempDir(t, "gs-gc-")
	mgr := NewManager(dir)

	// Obtain a guaranteed dead PID.
	cmd := exec.Command("true")
	if err := cmd.Run(); err != nil {
		t.Fatalf("run helper process: %v", err)
	}
	deadPID := cmd.Process.Pid

	// 1. Alive session with its socket -> must be preserved.
	aliveSock := mgr.SocketPath("alive-1")
	if err := mgr.Create(&Session{
		ID:                "alive-1",
		Mode:              "DEV",
		PID:               os.Getpid(),
		Workspace:         "/tmp/ws",
		ControlSocketPath: aliveSock,
	}); err != nil {
		t.Fatalf("Create alive-1: %v", err)
	}
	if err := os.WriteFile(aliveSock, nil, 0o600); err != nil {
		t.Fatalf("create aliveSock: %v", err)
	}

	// 2. Dead session with stale socket -> both .json and .sock must be removed.
	deadSock := mgr.SocketPath("dead-1")
	if err := mgr.Create(&Session{
		ID:                "dead-1",
		Mode:              "PLAN",
		PID:               deadPID,
		Workspace:         "/tmp/ws",
		ControlSocketPath: deadSock,
	}); err != nil {
		t.Fatalf("Create dead-1: %v", err)
	}
	if err := os.WriteFile(deadSock, nil, 0o600); err != nil {
		t.Fatalf("create deadSock: %v", err)
	}

	// 3. Orphan dead socket (real Unix socket file with no .json and closed listener) -> must be removed.
	orphanDeadSock := mgr.SocketPath("orphan-dead")
	deadLn, err := net.Listen("unix", orphanDeadSock)
	if err != nil {
		t.Fatalf("Listen unix %s: %v", orphanDeadSock, err)
	}
	deadLn.(*net.UnixListener).SetUnlinkOnClose(false)
	_ = deadLn.Close()

	// 4. Orphan actively listening socket (simulates launcher startup before .json write) -> must be protected.
	orphanLiveSock := mgr.SocketPath("orphan-live")
	ln, err := net.Listen("unix", orphanLiveSock)
	if err != nil {
		t.Fatalf("Listen unix %s: %v", orphanLiveSock, err)
	}
	defer ln.Close()
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			_ = conn.Close()
		}
	}()

	active, removed, err := mgr.CleanAndList()
	if err != nil {
		t.Fatalf("CleanAndList failed: %v", err)
	}
	if len(removed) != 1 || removed[0] != "dead-1" {
		t.Errorf("expected removed=[dead-1], got %v", removed)
	}
	if len(active) != 1 || active[0].ID != "alive-1" {
		t.Fatalf("expected only alive-1 active, got %+v", active)
	}

	if _, err := os.Stat(aliveSock); err != nil {
		t.Errorf("alive session socket should be preserved, got err=%v", err)
	}
	if _, err := os.Stat(deadSock); !os.IsNotExist(err) {
		t.Errorf("dead session socket should be removed, got err=%v", err)
	}
	if _, err := os.Stat(orphanDeadSock); !os.IsNotExist(err) {
		t.Errorf("orphan dead socket should be removed, got err=%v", err)
	}
	if _, err := os.Stat(orphanLiveSock); err != nil {
		t.Errorf("actively listening orphan socket should be protected, got err=%v", err)
	}
}
