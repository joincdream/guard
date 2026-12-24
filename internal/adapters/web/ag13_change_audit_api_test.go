package web_test

import (
	"context"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"guard/internal/adapters/web"
	"guard/internal/adapters/web/contract"
	"guard/internal/adapters/web/contract/schema"
	"guard/internal/hub/handoff"
	"guard/internal/hub/session"
	"guard/internal/hub/vault"
)

func initAG13WebGitRepo(t *testing.T, dir, initialFile, initialContent string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git binary not found")
	}
	runGit := func(args ...string) {
		t.Helper()
		//nolint:gosec // test helper invokes git in isolated t.TempDir()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
		}
	}
	runGit("init")
	runGit("config", "user.email", "qa@example.com")
	runGit("config", "user.name", "QA")
	if err := os.WriteFile(filepath.Join(dir, ".gitignore"), []byte(".guard/\n"), 0o600); err != nil {
		t.Fatalf("write .gitignore: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, initialFile), []byte(initialContent), 0o600); err != nil {
		t.Fatalf("write %s: %v", initialFile, err)
	}
	runGit("add", ".gitignore", initialFile)
	runGit("commit", "-m", "initial")
}

func assertAG13SecurityErrors(t *testing.T, h http.Handler, vID string) {
	t.Helper()
	badQueries := []struct {
		name     string
		query    string
		wantCode int
	}{
		{"missing path", "vault=" + vID, http.StatusBadRequest},
		{"flag injection path", "path=--output=/tmp/pwn&vault=" + vID, http.StatusBadRequest},
		{"bad base ref range", "path=alpha.go&base=HEAD..main&vault=" + vID, http.StatusBadRequest},
		{"bad base ref flag", "path=alpha.go&base=--stat&vault=" + vID, http.StatusBadRequest},
	}
	for _, tc := range badQueries {
		rec := doJSONReq(t, h, http.MethodGet, "/api/git/diff?"+tc.query, nil)
		if rec.Code != tc.wantCode {
			t.Errorf("%s: status=%d want %d body=%s", tc.name, rec.Code, tc.wantCode, rec.Body.String())
		}
	}

	recTrav := doJSONReq(t, h, http.MethodGet, "/api/git/diff?path="+url.QueryEscape("../outside.txt")+"&vault="+vID, nil)
	if recTrav.Code != http.StatusForbidden && recTrav.Code != http.StatusBadRequest {
		t.Errorf("traversal status=%d want 400 or 403 body=%s", recTrav.Code, recTrav.Body.String())
	}
}

func assertAG13VaultDiff(t *testing.T, h http.Handler, vID, path, wantSubstr string) {
	t.Helper()
	rec := doJSONReq(t, h, http.MethodGet, "/api/git/diff?path="+url.QueryEscape(path)+"&vault="+vID, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/git/diff %s = %d (%s)", path, rec.Code, rec.Body.String())
	}
	var resp schema.GitFileDiffResponse
	mustDecodeJSON(t, rec.Body.Bytes(), &resp)
	if !strings.Contains(resp.Diff, wantSubstr) {
		t.Errorf("diff(%s) missing %q: %+v", path, wantSubstr, resp)
	}
}

func assertAG13ThreadAudit(t *testing.T, h http.Handler, rootID, vID string) {
	t.Helper()
	rec := doJSONReq(t, h, http.MethodGet, "/api/threads/"+rootID+"?vault="+vID, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET thread = %d (%s)", rec.Code, rec.Body.String())
	}
	var detail schema.ThreadDetailResponse
	mustDecodeJSON(t, rec.Body.Bytes(), &detail)
	if detail.ChangeAudit == nil || !detail.ChangeAudit.Available {
		t.Fatalf("expected available ChangeAudit in GET /api/threads, got %+v", detail.ChangeAudit)
	}
	// alpha.go (tracked in-target) + in_target_new.go (untracked in-target) = 2 in_targets;
	// tracked_out.go (tracked out-of-target) = 1 out_of_targets;
	// outside.go (untracked out-of-target) = 1 unrelated_untracked (excluded from main counts & GitDiffStat.Files).
	if detail.ChangeAudit.InTargetsCount != 2 || detail.ChangeAudit.OutOfTargetsCount != 1 || detail.ChangeAudit.UnrelatedUntrackedCount != 1 {
		t.Errorf("ChangeAudit counts mismatch: in=%d out=%d unrelated=%d (files=%+v, unrelated=%+v)",
			detail.ChangeAudit.InTargetsCount, detail.ChangeAudit.OutOfTargetsCount, detail.ChangeAudit.UnrelatedUntrackedCount,
			detail.ChangeAudit.Files, detail.ChangeAudit.UnrelatedUntrackedFiles)
	}
	for _, f := range detail.GitDiffStat.Files {
		if f == "outside.go" || f == "in_target_new.go" {
			t.Errorf("GitDiffStat.Files must exclude untracked file %q (got %v)", f, detail.GitDiffStat.Files)
		}
	}
}

// TestAG13_API_ChangeAuditAndMultiVaultGitDiff verifies ChangeAudit in GET /api/threads,
// GET /api/git/diff security boundaries, and strict multi-vault isolation.
func TestAG13_API_ChangeAuditAndMultiVaultGitDiff(t *testing.T) {
	wsA, wsB := t.TempDir(), t.TempDir()
	sessDir := t.TempDir()
	regPath := filepath.Join(t.TempDir(), "vaults.json")

	initAG13WebGitRepo(t, wsA, "alpha.go", "package alpha\nvar a = 1\n")
	// Add a second tracked file outside Targets so we test both tracked out-of-targets AND unrelated untracked.
	if err := os.WriteFile(filepath.Join(wsA, "tracked_out.go"), []byte("package out\nvar o = 1\n"), 0o600); err != nil {
		t.Fatalf("write tracked_out.go: %v", err)
	}
	//nolint:gosec // test helper commits fixture file in isolated t.TempDir()
	if out, err := exec.Command("git", "-C", wsA, "add", "tracked_out.go").CombinedOutput(); err != nil {
		t.Fatalf("git add tracked_out.go: %v\n%s", err, string(out))
	}
	//nolint:gosec // test helper commits fixture file in isolated t.TempDir()
	if out, err := exec.Command("git", "-C", wsA, "commit", "-m", "add tracked_out").CombinedOutput(); err != nil {
		t.Fatalf("git commit tracked_out.go: %v\n%s", err, string(out))
	}
	if err := os.WriteFile(filepath.Join(wsA, "alpha.go"), []byte("package alpha\nvar a = 2\n"), 0o600); err != nil {
		t.Fatalf("modify alpha.go: %v", err)
	}
	if err := os.WriteFile(filepath.Join(wsA, "tracked_out.go"), []byte("package out\nvar o = 2\n"), 0o600); err != nil {
		t.Fatalf("modify tracked_out.go: %v", err)
	}
	if err := os.WriteFile(filepath.Join(wsA, "in_target_new.go"), []byte("package alpha\nvar n = 1\n"), 0o600); err != nil {
		t.Fatalf("write in_target_new.go: %v", err)
	}
	if err := os.WriteFile(filepath.Join(wsA, "outside.go"), []byte("package out\n"), 0o600); err != nil {
		t.Fatalf("write outside.go: %v", err)
	}
	initAG13WebGitRepo(t, wsB, "beta.go", "package beta\nvar b = 1\n")
	if err := os.WriteFile(filepath.Join(wsB, "beta.go"), []byte("package beta\nvar b = 999\n"), 0o600); err != nil {
		t.Fatalf("modify beta.go: %v", err)
	}

	sessMgr := session.NewManager(sessDir)
	coordA, closeA, err := openCoordForWorkspace(t, wsA, sessMgr, nil, nil)
	if err != nil {
		t.Fatalf("openCoord A: %v", err)
	}
	defer closeA()

	msg, err := coordA.Send(context.Background(), handoff.SendRequest{
		Type: handoff.TypeTask, From: handoff.HandoffNode{Mode: "plan"}, To: handoff.HandoffNode{Mode: "dev"},
		Summary: "AG-13 audit thread", Targets: []string{"alpha.go", "in_target_new.go"}, Actor: "plan",
	})
	if err != nil {
		t.Fatalf("Send: %v", err)
	}

	srv, err := web.NewServer(contract.ServerConfig{
		Addr: "127.0.0.1:0", SessionManager: sessMgr, Coordinator: coordA,
		WorkspaceRoot: wsA, HasValidWorkspace: true, VaultRegistryPath: regPath,
		CoordinatorFactory: func(workspaceRoot string) (handoff.Coordinator, func(), error) {
			return openCoordForWorkspace(t, workspaceRoot, sessMgr, nil, nil)
		},
		PollInterval: 50 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	h := srv.Handler()
	if rec := doJSONReq(t, h, http.MethodPost, "/api/vaults", schema.RegisterVaultRequest{Path: wsB, Name: "Vault B"}); rec.Code != http.StatusCreated {
		t.Fatalf("register wsB = %d (%s)", rec.Code, rec.Body.String())
	}

	idA, idB := vault.VaultID(wsA), vault.VaultID(wsB)
	assertAG13ThreadAudit(t, h, msg.RootID, idA)
	assertAG13VaultDiff(t, h, idA, "alpha.go", "+var a = 2")
	assertAG13VaultDiff(t, h, idA, "outside.go", "+package out")
	assertAG13VaultDiff(t, h, idB, "beta.go", "+var b = 999")

	if recCross := doJSONReq(t, h, http.MethodGet, "/api/git/diff?path=alpha.go&vault="+idB, nil); strings.Contains(recCross.Body.String(), "var a = 2") {
		t.Fatalf("CRITICAL ISOLATION LEAK: Vault B leaked Vault A diff for alpha.go!")
	}
	assertAG13SecurityErrors(t, h, idA)
}
