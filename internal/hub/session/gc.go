package session

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

const (
	orphanSocketDialTimeout = 100 * time.Millisecond
)

// IsProcessAlive checks whether a process with the given PID is currently alive
// using POSIX signal 0 (process.Signal(syscall.Signal(0))).
func IsProcessAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	proc, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	err = proc.Signal(syscall.Signal(0))
	if err == nil {
		return true
	}
	// EPERM means the process exists, even though we lack permission to signal it.
	if errors.Is(err, syscall.EPERM) {
		return true
	}
	return false
}

// CleanAndList scans all persisted sessions once, removes any session whose bound PID is non-positive
// or no longer alive (along with orphan control sockets lacking a live session JSON), and returns
// the surviving active sessions along with the removed session IDs.
func (m *Manager) CleanAndList() ([]*Session, []string, error) {
	sessions, err := m.List()
	if err != nil {
		return nil, nil, err
	}

	aliveFn := m.isAlive
	if aliveFn == nil {
		aliveFn = IsProcessAlive
	}

	active := make([]*Session, 0, len(sessions))
	activeSanitizedIDs := make(map[string]struct{}, len(sessions))
	var removed []string
	for _, sess := range sessions {
		if sess.PID <= 0 || !aliveFn(sess.PID) {
			if err := m.Delete(sess.ID); err == nil {
				removed = append(removed, sess.ID)
			}
			continue
		}
		active = append(active, sess)
		activeSanitizedIDs[sanitizeID(sess.ID)] = struct{}{}
	}

	m.cleanOrphanSockets(activeSanitizedIDs)

	return active, removed, nil
}

// cleanOrphanSockets removes *.sock files in the session directory that have no corresponding
// active session JSON and fail a short net.DialTimeout probe (preserving sockets that are
// actively listening before their session JSON is written).
func (m *Manager) cleanOrphanSockets(activeSanitizedIDs map[string]struct{}) {
	entries, err := os.ReadDir(m.dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.HasSuffix(name, ".sock") || strings.HasPrefix(name, ".") {
			continue
		}
		baseID := strings.TrimSuffix(name, ".sock")
		if _, ok := activeSanitizedIDs[baseID]; ok {
			continue
		}

		sockPath := filepath.Join(m.dir, name)
		info, statErr := os.Lstat(sockPath)
		if statErr != nil {
			continue
		}
		// Only consider Unix domain sockets (or stale regular/non-dir entries matching *.sock)
		if info.Mode()&os.ModeSocket == 0 {
			continue
		}
		// Probe socket first; if a launcher is actively listening, leave it alone
		// (prevents racing with a freshly bound socket before its session JSON is written).
		if conn, dialErr := net.DialTimeout("unix", sockPath, orphanSocketDialTimeout); dialErr == nil {
			_ = conn.Close()
			continue
		}
		_ = os.Remove(sockPath)
	}
}

// CleanStaleSessions scans all persisted sessions and removes any session whose bound PID is no longer alive,
// or whose PID is non-positive (unbound/invalid).
// Returns the list of removed session IDs.
func (m *Manager) CleanStaleSessions() ([]string, error) {
	_, removed, err := m.CleanAndList()
	return removed, err
}

// CleanAndListByWorkspace scans persisted sessions scoped to workspace, removing only stale sessions
// belonging to that workspace without touching sessions or control sockets of other workspaces.
// If workspace is empty, it delegates to CleanAndList().
func (m *Manager) CleanAndListByWorkspace(workspace string) ([]*Session, []string, error) {
	if strings.TrimSpace(workspace) == "" {
		return m.CleanAndList()
	}

	sessions, err := m.List()
	if err != nil {
		return nil, nil, err
	}

	aliveFn := m.isAlive
	if aliveFn == nil {
		aliveFn = IsProcessAlive
	}

	active := make([]*Session, 0, len(sessions))
	var removed []string
	for _, sess := range sessions {
		if !SameWorkspace(sess.Workspace, workspace) {
			continue
		}
		if sess.PID <= 0 || !aliveFn(sess.PID) {
			if err := m.Delete(sess.ID); err == nil {
				removed = append(removed, sess.ID)
			}
			continue
		}
		active = append(active, sess)
	}

	return active, removed, nil
}

// CleanStaleSessionsByWorkspace removes stale sessions belonging only to workspace.
// Returns the list of removed session IDs.
func (m *Manager) CleanStaleSessionsByWorkspace(workspace string) ([]string, error) {
	_, removed, err := m.CleanAndListByWorkspace(workspace)
	return removed, err
}
