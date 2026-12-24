package storage_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"guard/internal/adapters/web/contract"
	"guard/internal/adapters/web/contract/schema"
	"guard/internal/adapters/web/internal/storage"
)

func initAG13GitRepo(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git binary not found")
	}
	dir := t.TempDir()
	runGitCmd(t, dir, "init")
	runGitCmd(t, dir, "config", "user.email", "qa@example.com")
	runGitCmd(t, dir, "config", "user.name", "QA Tester")
	return dir
}

func writeFileMust(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func findFileStat(stats []schema.GitDiffFileStat, path string) (schema.GitDiffFileStat, bool) {
	for _, st := range stats {
		if st.Path == path {
			return st, true
		}
	}
	return schema.GitDiffFileStat{}, false
}

func assertFileStat(t *testing.T, stats []schema.GitDiffFileStat, want schema.GitDiffFileStat) {
	t.Helper()
	got, ok := findFileStat(stats, want.Path)
	if !ok {
		t.Errorf("missing FileStat %q (all=%+v)", want.Path, stats)
		return
	}
	if got.Status != want.Status || got.OldPath != want.OldPath || got.Additions != want.Additions || got.Deletions != want.Deletions || got.Binary != want.Binary {
		t.Errorf("FileStat %q mismatch: got=%+v want=%+v", want.Path, got, want)
	}
}

func seedAG13MultiStatusRepo(t *testing.T) string {
	t.Helper()
	dir := initAG13GitRepo(t)
	writeFileMust(t, filepath.Join(dir, ".gitignore"), []byte("ignored.log\n"))
	writeFileMust(t, filepath.Join(dir, "unstaged.go"), []byte("package a\nvar x = 1\n"))
	writeFileMust(t, filepath.Join(dir, "staged_mod.go"), []byte("package a\nvar y = 1\n"))
	writeFileMust(t, filepath.Join(dir, "to_delete.go"), []byte("line1\nline2\nline3\n"))
	writeFileMust(t, filepath.Join(dir, "pkg", "old_name.go"), []byte("package pkg\nfunc a() {}\nfunc b() {}\nfunc c() {}\nfunc d() {}\n"))
	writeFileMust(t, filepath.Join(dir, "img.bin"), []byte{0x89, 0x50, 0x4e, 0x47, 0x00, 0x01})
	writeFileMust(t, filepath.Join(dir, "문서 파일.md"), []byte("# 초기\n"))
	runGitCmd(t, dir, "add", ".")
	runGitCmd(t, dir, "commit", "-m", "initial")

	writeFileMust(t, filepath.Join(dir, "unstaged.go"), []byte("package a\nvar x = 2\nvar z = 3\n"))
	writeFileMust(t, filepath.Join(dir, "staged_mod.go"), []byte("package a\nvar y = 99\n"))
	runGitCmd(t, dir, "add", "staged_mod.go")
	writeFileMust(t, filepath.Join(dir, "staged_new.go"), []byte("package a\n// new\n"))
	runGitCmd(t, dir, "add", "staged_new.go")
	if err := os.Remove(filepath.Join(dir, "to_delete.go")); err != nil {
		t.Fatalf("remove to_delete.go: %v", err)
	}
	runGitCmd(t, dir, "mv", "pkg/old_name.go", "pkg/new_name.go")
	writeFileMust(t, filepath.Join(dir, "pkg", "new_name.go"), []byte("package pkg\nfunc a() {}\nfunc b() {}\nfunc c() {}\nfunc d() {}\nfunc e() {}\n"))
	runGitCmd(t, dir, "add", "pkg/new_name.go")
	writeFileMust(t, filepath.Join(dir, "img.bin"), []byte{0x89, 0x50, 0x4e, 0x47, 0x00, 0x02, 0x03})
	writeFileMust(t, filepath.Join(dir, "문서 파일.md"), []byte("# 초기\n추가 내용\n"))
	writeFileMust(t, filepath.Join(dir, "untracked.txt"), []byte("u1\nu2\nu3\n"))
	writeFileMust(t, filepath.Join(dir, "untracked.bin"), []byte{0x00, 0x01, 0x02, 0x03})
	writeFileMust(t, filepath.Join(dir, "ignored.log"), []byte("must be ignored\n"))
	return dir
}

// TestAG13_GitInspector_DiffStat_AllStatusesRenameSubdirUnicodeAndIgnore probes
// staged/unstaged/added/deleted/subdir-rename/binary/untracked/UTF-8/gitignore handling.
func TestAG13_GitInspector_DiffStat_AllStatusesRenameSubdirUnicodeAndIgnore(t *testing.T) {
	dir := seedAG13MultiStatusRepo(t)
	stat := storage.NewGitInspector(dir).DiffStat(context.Background())
	if !stat.Available {
		t.Fatalf("expected Available=true, got %+v", stat)
	}
	if _, ok := findFileStat(stat.FileStats, "ignored.log"); ok {
		t.Errorf("gitignored file ignored.log must not appear in FileStats")
	}

	wants := []schema.GitDiffFileStat{
		{Path: "unstaged.go", Status: "M", Additions: 2, Deletions: 1},
		{Path: "staged_mod.go", Status: "M", Additions: 1, Deletions: 1},
		{Path: "staged_new.go", Status: "A", Additions: 2, Deletions: 0},
		{Path: "to_delete.go", Status: "D", Additions: 0, Deletions: 3},
		{Path: "pkg/new_name.go", OldPath: "pkg/old_name.go", Status: "R", Additions: 1, Deletions: 0},
		{Path: "img.bin", Status: "M", Binary: true},
		{Path: "문서 파일.md", Status: "M", Additions: 1, Deletions: 0},
		{Path: "untracked.txt", Status: "?", Additions: 3, Deletions: 0},
		{Path: "untracked.bin", Status: "?", Binary: true},
	}
	for _, w := range wants {
		assertFileStat(t, stat.FileStats, w)
	}
	for _, st := range stat.FileStats {
		if strings.Contains(st.Path, "=>") {
			t.Errorf("GARBLED RENAME PATH BUG: FileStats leaked raw numstat rename path %q", st.Path)
		}
	}

	// AG-13 Untracked Separation: GitDiffStat.Files & Summary MUST contain ONLY tracked changes (exclude Status "?").
	for _, f := range stat.Files {
		if f == "untracked.txt" || f == "untracked.bin" {
			t.Errorf("GitDiffStat.Files MUST exclude untracked file %q (got %v)", f, stat.Files)
		}
	}
	if len(stat.Files) != 7 {
		t.Errorf("GitDiffStat.Files want 7 tracked files (excluding 2 untracked), got %d (%v)", len(stat.Files), stat.Files)
	}
	if !strings.HasPrefix(stat.Summary, "7 files changed") {
		t.Errorf("GitDiffStat.Summary must summarize tracked files only (7 files changed...), got %q", stat.Summary)
	}
}

// TestAG13_GitInspector_DiffStat_UntrackedOnlyRepo verifies that a repo with 0 tracked changes
// and only untracked files reports Available=true, empty Files/Summary, and populated FileStats.
func TestAG13_GitInspector_DiffStat_UntrackedOnlyRepo(t *testing.T) {
	dir := initAG13GitRepo(t)
	writeFileMust(t, filepath.Join(dir, "committed.go"), []byte("package c\n"))
	runGitCmd(t, dir, "add", "committed.go")
	runGitCmd(t, dir, "commit", "-m", "init")

	writeFileMust(t, filepath.Join(dir, "only_untracked.txt"), []byte("a\nb\nc\n"))

	stat := storage.NewGitInspector(dir).DiffStat(context.Background())
	if !stat.Available {
		t.Fatalf("expected Available=true, got %+v", stat)
	}
	if len(stat.Files) != 0 {
		t.Errorf("untracked-only repo MUST have empty Files, got %v", stat.Files)
	}
	if stat.Summary != "" {
		t.Errorf("untracked-only repo MUST have empty Summary, got %q", stat.Summary)
	}
	assertFileStat(t, stat.FileStats, schema.GitDiffFileStat{Path: "only_untracked.txt", Status: "?", Additions: 3})
}

// TestAG13_GitInspector_UnbornHeadFallback probes an initialized git repository with ZERO commits.
func TestAG13_GitInspector_UnbornHeadFallback(t *testing.T) {
	dir := initAG13GitRepo(t)
	writeFileMust(t, filepath.Join(dir, "staged.go"), []byte("package main\nfunc main() {}\n"))
	runGitCmd(t, dir, "add", "staged.go")
	writeFileMust(t, filepath.Join(dir, "untracked.go"), []byte("package main\n// extra\n"))

	insp := storage.NewGitInspector(dir)
	stat := insp.DiffStat(context.Background())
	if !stat.Available {
		t.Fatalf("unborn HEAD repo must still report Available=true, got %+v", stat)
	}
	if _, ok := findFileStat(stat.FileStats, "staged.go"); !ok {
		t.Errorf("unborn HEAD missing staged.go in FileStats: %+v", stat.FileStats)
	}
	if _, ok := findFileStat(stat.FileStats, "untracked.go"); !ok {
		t.Errorf("unborn HEAD missing untracked.go in FileStats: %+v", stat.FileStats)
	}

	diffU, err := insp.FileDiff(context.Background(), "untracked.go", "")
	if err != nil || !strings.Contains(diffU.Diff, "--- /dev/null") || !strings.Contains(diffU.Diff, "+// extra") {
		t.Errorf("unborn HEAD FileDiff(untracked.go) mismatch: err=%v diff=%+v", err, diffU)
	}
	diffS, err := insp.FileDiff(context.Background(), "staged.go", "")
	if err != nil || !strings.Contains(diffS.Diff, "+func main() {}") {
		t.Errorf("unborn HEAD FileDiff(staged.go) mismatch: err=%v diff=%+v", err, diffS)
	}
}

func assertBlockedRelPath(t *testing.T, insp contract.GitInspector, relPath string, wantAny []error) {
	t.Helper()
	resp, err := insp.FileDiff(context.Background(), relPath, "")
	if err == nil {
		t.Fatalf("SECURITY FAILURE: relPath=%q succeeded with resp=%+v", relPath, resp)
	}
	if strings.Contains(resp.Diff, "SECRET") {
		t.Fatalf("SECURITY LEAK: secret leaked in diff for %q", relPath)
	}
	for _, w := range wantAny {
		if errors.Is(err, w) {
			return
		}
	}
	t.Errorf("relPath=%q: got err=%v, want one of %v", relPath, err, wantAny)
}

// TestAG13_GitInspector_FileDiff_SecurityPathAndFlagInjection probes path traversal,
// symlink escapes, NUL/whitespace, and git flag/baseRef injection.
func TestAG13_GitInspector_FileDiff_SecurityPathAndFlagInjection(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git binary not found")
	}
	parent := t.TempDir()
	ws := filepath.Join(parent, "repo")
	if err := os.MkdirAll(ws, 0o750); err != nil {
		t.Fatalf("mkdir ws: %v", err)
	}
	runGitCmd(t, ws, "init")
	runGitCmd(t, ws, "config", "user.email", "qa@example.com")
	runGitCmd(t, ws, "config", "user.name", "QA")
	writeFileMust(t, filepath.Join(ws, "ok.go"), []byte("package ok\n"))
	runGitCmd(t, ws, "add", "ok.go")
	runGitCmd(t, ws, "commit", "-m", "init")
	writeFileMust(t, filepath.Join(ws, "ok.go"), []byte("package ok\nvar v = 1\n"))

	outsideFile := filepath.Join(parent, "top_secret.txt")
	writeFileMust(t, outsideFile, []byte("SECRET_PAYLOAD\n"))
	outsideDir := filepath.Join(parent, "outside_dir")
	writeFileMust(t, filepath.Join(outsideDir, "nested_secret.txt"), []byte("NESTED_SECRET\n"))
	if err := os.Symlink(outsideFile, filepath.Join(ws, "escape_file.txt")); err != nil {
		t.Fatalf("symlink file: %v", err)
	}
	if err := os.Symlink(outsideDir, filepath.Join(ws, "escape_dir")); err != nil {
		t.Fatalf("symlink dir: %v", err)
	}

	pwnFile := filepath.Join(parent, "pwned_by_git_flag.txt")
	insp := storage.NewGitInspector(ws)

	badPaths := []struct {
		name    string
		relPath string
		wantAny []error
	}{
		{"empty", "", []error{contract.ErrInvalidInput}},
		{"whitespace", "   ", []error{contract.ErrInvalidInput}},
		{"nul byte", "ok.go\x00.txt", []error{contract.ErrInvalidInput}},
		{"flag -p", "-p", []error{contract.ErrInvalidInput}},
		{"flag --output", "--output=" + pwnFile, []error{contract.ErrInvalidInput}},
		{"flag --no-index", "--no-index", []error{contract.ErrInvalidInput}},
		{"parent traversal", "../top_secret.txt", []error{contract.ErrPathOutsideWorkspace, contract.ErrInvalidInput}},
		{"nested traversal", "sub/../../top_secret.txt", []error{contract.ErrPathOutsideWorkspace, contract.ErrInvalidInput}},
		{"absolute path", outsideFile, []error{contract.ErrPathOutsideWorkspace, contract.ErrInvalidInput}},
		{"symlink file escape", "escape_file.txt", []error{contract.ErrPathOutsideWorkspace}},
		{"symlink dir escape existing", "escape_dir/nested_secret.txt", []error{contract.ErrPathOutsideWorkspace}},
		{"symlink dir escape missing child", "escape_dir/deleted_or_missing.txt", []error{contract.ErrPathOutsideWorkspace}},
	}
	for _, tc := range badPaths {
		t.Run("relPath/"+tc.name, func(t *testing.T) {
			assertBlockedRelPath(t, insp, tc.relPath, tc.wantAny)
		})
	}

	badBaseRefs := []string{
		"-p", "--output=" + pwnFile, "--stat", "HEAD..HEAD~1",
		"HEAD:ok.go", "HEAD@{0}", "HEAD ; id", "HEAD\n--stat",
		"$(id)", strings.Repeat("a", 129), ".hidden",
	}
	for _, badBase := range badBaseRefs {
		t.Run("baseRef/"+badBase, func(t *testing.T) {
			resp, err := insp.FileDiff(context.Background(), "ok.go", badBase)
			if !errors.Is(err, contract.ErrInvalidInput) {
				t.Errorf("SECURITY FAILURE: baseRef=%q want ErrInvalidInput, got err=%v resp=%+v", badBase, err, resp)
			}
		})
	}

	if _, err := os.Stat(pwnFile); !os.IsNotExist(err) {
		t.Fatalf("CRITICAL SECURITY FAILURE: git flag injection created %s!", pwnFile)
	}
}

func seedAG13FileDiffFixtures(t *testing.T) string {
	t.Helper()
	dir := initAG13GitRepo(t)
	writeFileMust(t, filepath.Join(dir, "base.go"), []byte("line1\n"))
	writeFileMust(t, filepath.Join(dir, "clean.go"), []byte("clean\n"))
	writeFileMust(t, filepath.Join(dir, "sub", "del.go"), []byte("del1\ndel2\n"))
	writeFileMust(t, filepath.Join(dir, "bin.dat"), []byte{0x00, 0x01, 0x02})
	writeFileMust(t, filepath.Join(dir, "big_lines.txt"), []byte("start\n"))
	writeFileMust(t, filepath.Join(dir, "big_bytes.txt"), []byte("start\n"))
	runGitCmd(t, dir, "add", ".")
	runGitCmd(t, dir, "commit", "-m", "c1")

	writeFileMust(t, filepath.Join(dir, "base.go"), []byte("line1\nfrom_commit_2\n"))
	runGitCmd(t, dir, "add", "base.go")
	runGitCmd(t, dir, "commit", "-m", "c2")

	if err := os.Remove(filepath.Join(dir, "sub", "del.go")); err != nil {
		t.Fatalf("remove sub/del.go: %v", err)
	}
	writeFileMust(t, filepath.Join(dir, "bin.dat"), []byte{0x00, 0x01, 0x09, 0x0a})
	writeFileMust(t, filepath.Join(dir, "untracked_new.go"), []byte("package u\nvar u = 1\n"))
	writeFileMust(t, filepath.Join(dir, "untracked_bin.dat"), []byte{0x00, 0xff, 0xfe})
	writeFileMust(t, filepath.Join(dir, "empty_untracked.txt"), []byte{})
	writeFileMust(t, filepath.Join(dir, "staged_only.go"), []byte("package s\nvar s = 1\n"))
	runGitCmd(t, dir, "add", "staged_only.go")

	var lineBuf strings.Builder
	for i := 0; i < 4200; i++ {
		fmt.Fprintf(&lineBuf, "L%d\n", i)
	}
	writeFileMust(t, filepath.Join(dir, "big_lines.txt"), []byte(lineBuf.String()))

	chunk := bytes.Repeat([]byte("A"), 1024)
	var byteBuf bytes.Buffer
	for i := 0; i < 600; i++ {
		byteBuf.Write(chunk)
		byteBuf.WriteByte('\n')
	}
	writeFileMust(t, filepath.Join(dir, "big_bytes.txt"), byteBuf.Bytes())
	return dir
}

func assertAG13BinaryAndTruncation(t *testing.T, insp contract.GitInspector) {
	t.Helper()
	ctx := context.Background()
	for _, binPath := range []string{"bin.dat", "untracked_bin.dat"} {
		bRes, err := insp.FileDiff(ctx, binPath, "")
		if err != nil || !bRes.Binary || bRes.Diff != "" {
			t.Errorf("binary %s mismatch: err=%v Binary=%v len(Diff)=%d", binPath, err, bRes.Binary, len(bRes.Diff))
		}
	}
	linesRes, err := insp.FileDiff(ctx, "big_lines.txt", "")
	if err != nil || !linesRes.Truncated {
		t.Errorf("expected Truncated=true for >4,000 lines diff: err=%v truncated=%v", err, linesRes.Truncated)
	}
	bytesRes, err := insp.FileDiff(ctx, "big_bytes.txt", "")
	if err != nil || !bytesRes.Truncated || len(bytesRes.Diff) > 512*1024+1024 {
		t.Errorf("expected Truncated=true and bounded size for >512KiB diff: err=%v truncated=%v len=%d", err, bytesRes.Truncated, len(bytesRes.Diff))
	}
}

func assertAG13EmptyStagedAndInvalidRef(t *testing.T, insp contract.GitInspector) {
	t.Helper()
	ctx := context.Background()
	if st, ok := findFileStat(insp.DiffStat(ctx).FileStats, "empty_untracked.txt"); !ok || st.Status != "?" || st.Additions != 0 {
		t.Errorf("EMPTY UNTRACKED BUG (DiffStat): want Status=? Additions=0, got ok=%v st=%+v", ok, st)
	}
	if emptyDiff, eErr := insp.FileDiff(ctx, "empty_untracked.txt", ""); eErr != nil || emptyDiff.Additions != 0 {
		t.Errorf("EMPTY UNTRACKED BUG (FileDiff): err=%v resp=%+v", eErr, emptyDiff)
	}
	if stagedRes, sErr := insp.FileDiff(ctx, "staged_only.go", ""); sErr != nil || stagedRes.Status != "A" || stagedRes.Additions != 2 {
		t.Errorf("staged_only.go diff mismatch: err=%v resp=%+v", sErr, stagedRes)
	}
	if badRefRes, bErr := insp.FileDiff(ctx, "base.go", "HEAD~99"); bErr == nil {
		t.Errorf("expected error for invalid/nonexistent baseRef HEAD~99, got nil (resp=%+v)", badRefRes)
	}
	if badUntrackedRef, bErr := insp.FileDiff(ctx, "untracked_new.go", "HEAD~99"); bErr == nil {
		t.Errorf("expected error for invalid baseRef HEAD~99 even on untracked file, got nil (resp=%+v)", badUntrackedRef)
	}
	if binHead1, bErr := insp.FileDiff(ctx, "untracked_bin.dat", "HEAD~1"); bErr != nil || !binHead1.Binary || binHead1.Diff != "" || binHead1.BaseRef != "HEAD~1" {
		t.Errorf("untracked binary with HEAD~1 mismatch: err=%v resp=%+v", bErr, binHead1)
	}
}

// TestAG13_GitInspector_FileDiff_DeletedUntrackedBaseRefBinaryAndTruncation probes
// deleted files, HEAD~1 baseRef, untracked files (with "" and "HEAD~1"), binary, truncation, 0-byte, and invalid refs.
func TestAG13_GitInspector_FileDiff_DeletedUntrackedBaseRefBinaryAndTruncation(t *testing.T) {
	dir := seedAG13FileDiffFixtures(t)
	insp := storage.NewGitInspector(dir)
	ctx := context.Background()

	delRes, err := insp.FileDiff(ctx, "sub/del.go", "")
	if err != nil || delRes.Status != "D" || delRes.Deletions != 2 || !strings.Contains(delRes.Diff, "-del1") {
		t.Errorf("deleted file diff mismatch: err=%v resp=%+v", err, delRes)
	}
	baseRes, err := insp.FileDiff(ctx, "base.go", "HEAD~1")
	if err != nil || baseRes.BaseRef != "HEAD~1" || !strings.Contains(baseRes.Diff, "+from_commit_2") {
		t.Errorf("HEAD~1 diff mismatch: err=%v resp=%+v", err, baseRes)
	}
	cleanRes, err := insp.FileDiff(ctx, "clean.go", "")
	if err != nil || cleanRes.Status != "unchanged" || cleanRes.Diff != "" {
		t.Errorf("unchanged file mismatch: err=%v resp=%+v", err, cleanRes)
	}
	for _, base := range []string{"", "HEAD~1"} {
		uRes, uErr := insp.FileDiff(ctx, "untracked_new.go", base)
		if uErr != nil || !strings.Contains(uRes.Diff, "--- /dev/null") || !strings.Contains(uRes.Diff, "+var u = 1") {
			t.Errorf("UNTRACKED DIFF BUG (base=%q): expected synthetic diff, got err=%v resp=%+v", base, uErr, uRes)
		}
	}

	assertAG13BinaryAndTruncation(t, insp)
	assertAG13EmptyStagedAndInvalidRef(t, insp)
}
