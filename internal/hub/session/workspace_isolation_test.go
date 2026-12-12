package session_test

import (
	"os"
	"path/filepath"
	"testing"

	"guard/internal/hub/session"
)

func TestNormalizeWorkspaceAndSameWorkspace(t *testing.T) {
	if got := session.NormalizeWorkspace("   "); got != "" {
		t.Fatalf("NormalizeWorkspace(blank) = %q, want empty", got)
	}

	home := t.TempDir()
	t.Setenv("HOME", home)

	realProj := filepath.Join(home, "real-project")
	if err := os.MkdirAll(realProj, 0o755); err != nil {
		t.Fatalf("mkdir realProj: %v", err)
	}
	linkProj := filepath.Join(home, "link-project")
	if err := os.Symlink(realProj, linkProj); err != nil {
		t.Fatalf("symlink: %v", err)
	}

	wantReal, err := filepath.EvalSymlinks(realProj)
	if err != nil {
		t.Fatalf("EvalSymlinks: %v", err)
	}

	if got := session.NormalizeWorkspace("~/real-project"); got != wantReal {
		t.Errorf("NormalizeWorkspace(~/real-project) = %q, want %q", got, wantReal)
	}
	if got := session.NormalizeWorkspace("~/link-project/"); got != wantReal {
		t.Errorf("NormalizeWorkspace(~/link-project/) = %q, want %q", got, wantReal)
	}
	if got := session.NormalizeWorkspace("~"); got != session.NormalizeWorkspace(home) {
		t.Errorf("NormalizeWorkspace(~) = %q, want %q", got, session.NormalizeWorkspace(home))
	}

	if !session.SameWorkspace(realProj, linkProj) {
		t.Errorf("expected SameWorkspace(realProj, linkProj) == true")
	}
	if !session.SameWorkspace("~/link-project", realProj) {
		t.Errorf("expected SameWorkspace(~/link-project, realProj) == true")
	}
	if session.SameWorkspace("", realProj) || session.SameWorkspace(realProj, "") || session.SameWorkspace("", "") {
		t.Errorf("expected SameWorkspace with empty path to be false")
	}
}

func TestListAndCleanByWorkspace_IsolatesOtherProjectsAndSockets(t *testing.T) {
	sessDir := t.TempDir()
	mgr := session.NewManager(sessDir)

	wsA := t.TempDir()
	wsB := t.TempDir()
	wsALink := filepath.Join(t.TempDir(), "wsA-link")
	if err := os.Symlink(wsA, wsALink); err != nil {
		t.Fatalf("symlink wsA: %v", err)
	}

	livePID := os.Getpid()
	deadPID := 999999 // guaranteed non-existent in test sandbox

	seed := []*session.Session{
		{ID: "a-live", Mode: "DEV", PID: livePID, Workspace: wsA},
		{ID: "a-dead", Mode: "TEST", PID: deadPID, Workspace: wsALink},
		{ID: "b-live", Mode: "DEV", PID: livePID, Workspace: wsB},
		{ID: "b-dead", Mode: "PLAN", PID: deadPID, Workspace: wsB},
	}
	for _, s := range seed {
		if err := mgr.Create(s); err != nil {
			t.Fatalf("Create %s: %v", s.ID, err)
		}
	}

	// Create socket files for both projects plus an orphan socket belonging to another process.
	bLiveSock := filepath.Join(sessDir, "b-live.sock")
	bOrphanSock := filepath.Join(sessDir, "other-orphan.sock")
	for _, p := range []string{bLiveSock, bOrphanSock} {
		if err := os.WriteFile(p, []byte("sock"), 0o600); err != nil {
			t.Fatalf("write %s: %v", p, err)
		}
	}

	// ListByWorkspace should match symlinked wsA and exclude wsB.
	listA, err := mgr.ListByWorkspace(wsALink)
	if err != nil {
		t.Fatalf("ListByWorkspace: %v", err)
	}
	if len(listA) != 2 {
		t.Fatalf("ListByWorkspace(wsALink) len = %d, want 2", len(listA))
	}

	// FindActiveByMode should resolve via SameWorkspace (symlink equivalence).
	found, err := mgr.FindActiveByMode("DEV", wsALink)
	if err != nil || found == nil || found.ID != "a-live" {
		t.Fatalf("FindActiveByMode(DEV, wsALink) = %+v, err=%v; want a-live", found, err)
	}

	// CleanAndListByWorkspace(wsA): cleans ONLY a-dead, preserves b-live, b-dead, and all *.sock files.
	activeA, removed, err := mgr.CleanAndListByWorkspace(wsA)
	if err != nil {
		t.Fatalf("CleanAndListByWorkspace: %v", err)
	}
	if len(activeA) != 1 || activeA[0].ID != "a-live" {
		t.Fatalf("activeA = %+v, want [a-live]", activeA)
	}
	if len(removed) != 1 || removed[0] != "a-dead" {
		t.Fatalf("removed = %v, want [a-dead]", removed)
	}

	// Verify wsB sessions and sockets are untouched.
	if _, err := mgr.Get("b-live"); err != nil {
		t.Errorf("b-live should be preserved, got err=%v", err)
	}
	if _, err := mgr.Get("b-dead"); err != nil {
		t.Errorf("b-dead should be preserved by wsA clean, got err=%v", err)
	}
	if _, err := os.Stat(bLiveSock); err != nil {
		t.Errorf("b-live.sock should be preserved, got err=%v", err)
	}
	if _, err := os.Stat(bOrphanSock); err != nil {
		t.Errorf("other-orphan.sock should be preserved by workspace-scoped clean, got err=%v", err)
	}
}

func TestDeleteByWorkspace_CleansInboxFilesAndPreservesOtherProject(t *testing.T) {
	sessDir := t.TempDir()
	mgr := session.NewManager(sessDir)

	if _, err := mgr.DeleteByWorkspace(""); err == nil {
		t.Fatalf("expected error for DeleteByWorkspace with empty workspace")
	}

	wsA := t.TempDir()
	wsB := t.TempDir()

	for _, s := range []*session.Session{
		{ID: "a-1", Mode: "DEV", PID: os.Getpid(), Workspace: wsA},
		{ID: "b-1", Mode: "DEV", PID: os.Getpid(), Workspace: wsB},
	} {
		if err := mgr.Create(s); err != nil {
			t.Fatalf("Create %s: %v", s.ID, err)
		}
		// Seed sidecar files: .sock, .inbox, .<id>.inbox.lock, .<id>.lock
		for _, name := range []string{
			s.ID + ".sock",
			s.ID + ".inbox",
			"." + s.ID + ".inbox.lock",
			"." + s.ID + ".lock",
		} {
			if err := os.WriteFile(filepath.Join(sessDir, name), []byte("x"), 0o600); err != nil {
				t.Fatalf("write sidecar %s: %v", name, err)
			}
		}
	}

	deleted, err := mgr.DeleteByWorkspace(wsA)
	if err != nil {
		t.Fatalf("DeleteByWorkspace(wsA): %v", err)
	}
	if deleted != 1 {
		t.Fatalf("deleted = %d, want 1", deleted)
	}

	// All a-1 artifacts must be removed.
	for _, name := range []string{"a-1.json", "a-1.sock", "a-1.inbox", ".a-1.inbox.lock", ".a-1.lock"} {
		if _, err := os.Stat(filepath.Join(sessDir, name)); !os.IsNotExist(err) {
			t.Errorf("expected %s to be deleted, stat err=%v", name, err)
		}
	}

	// All b-1 artifacts must be preserved.
	for _, name := range []string{"b-1.json", "b-1.sock", "b-1.inbox", ".b-1.inbox.lock"} {
		if _, err := os.Stat(filepath.Join(sessDir, name)); err != nil {
			t.Errorf("expected %s to be preserved, stat err=%v", name, err)
		}
	}
}
