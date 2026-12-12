package main_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"guard/internal/hub/session"
)

func buildGuardBinary(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "guard-test-bin")
	cmd := exec.Command("go", "build", "-o", bin, ".")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build cmd/guard failed: %v\n%s", err, string(out))
	}
	return bin
}

func runGuardCLI(t *testing.T, bin, homeDir, workDir string, args ...string) string {
	t.Helper()
	cmd := exec.Command(bin, args...)
	cmd.Dir = workDir
	cmd.Env = append(os.Environ(), "HOME="+homeDir, "GUARD_LANG=en")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("guard %v failed: %v\n%s", args, err, string(out))
	}
	return string(out)
}

func TestCLI_StatusAndClean_WorkspaceIsolation(t *testing.T) {
	bin := buildGuardBinary(t)
	home := t.TempDir()
	sessDir := filepath.Join(home, ".guard", "sessions")
	mgr := session.NewManager(sessDir)

	wsA := filepath.Join(home, "proj-a")
	wsB := filepath.Join(home, "proj-b")
	for _, d := range []string{wsA, wsB} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", d, err)
		}
	}

	// Seed live sessions and socket files for both projects.
	for _, s := range []*session.Session{
		{ID: "clia1111", Mode: "DEV", PID: os.Getpid(), Workspace: wsA},
		{ID: "clib2222", Mode: "DEV", PID: os.Getpid(), Workspace: wsB},
	} {
		if err := mgr.Create(s); err != nil {
			t.Fatalf("Create %s: %v", s.ID, err)
		}
		if err := os.WriteFile(filepath.Join(sessDir, s.ID+".sock"), []byte("sock"), 0o600); err != nil {
			t.Fatalf("write sock %s: %v", s.ID, err)
		}
	}

	// 1. `guard status` in wsA shows ONLY clia1111.
	outScoped := runGuardCLI(t, bin, home, wsA, "status")
	if !strings.Contains(outScoped, "clia1111") {
		t.Errorf("guard status (wsA) should contain clia1111:\n%s", outScoped)
	}
	if strings.Contains(outScoped, "clib2222") {
		t.Errorf("guard status (wsA) should NOT contain clib2222:\n%s", outScoped)
	}

	// 2. `guard status --all-workspaces` shows BOTH clia1111 and clib2222.
	outAll := runGuardCLI(t, bin, home, wsA, "status", "--all-workspaces")
	if !strings.Contains(outAll, "clia1111") || !strings.Contains(outAll, "clib2222") {
		t.Errorf("guard status --all-workspaces should contain both sessions:\n%s", outAll)
	}

	// 3. `guard clean --all` in wsA deletes ONLY clia1111 and protects clib2222 + clib2222.sock.
	_ = runGuardCLI(t, bin, home, wsA, "clean", "--all")
	if _, err := mgr.Get("clia1111"); err == nil {
		t.Errorf("expected clia1111 to be deleted by `guard clean --all` in wsA")
	}
	if _, err := mgr.Get("clib2222"); err != nil {
		t.Errorf("expected clib2222 to be preserved by `guard clean --all` in wsA: %v", err)
	}
	if _, err := os.Stat(filepath.Join(sessDir, "clib2222.sock")); err != nil {
		t.Errorf("expected clib2222.sock to be preserved by `guard clean --all` in wsA: %v", err)
	}

	// 4. `guard clean --all --all-workspaces` removes remaining wsB session.
	_ = runGuardCLI(t, bin, home, wsA, "clean", "--all", "--all-workspaces")
	if _, err := mgr.Get("clib2222"); err == nil {
		t.Errorf("expected clib2222 to be deleted by `guard clean --all --all-workspaces`")
	}
}
