package storage_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"guard/internal/adapters/web/contract"
	"guard/internal/adapters/web/contract/schema"
	"guard/internal/adapters/web/internal/storage"
	"guard/internal/hub/handoff"
	"guard/internal/hub/session"
)

func closeMust(t *testing.T, c io.Closer) {
	t.Helper()
	if err := c.Close(); err != nil {
		t.Errorf("close failed: %v", err)
	}
}

func TestFileReader_ReadWorkspaceFile_Normal(t *testing.T) {
	ws := t.TempDir()
	docDir := filepath.Join(ws, "doc")
	if err := os.MkdirAll(docDir, 0o750); err != nil {
		t.Fatalf("mkdir doc: %v", err)
	}
	content := "# Sample Design\nhello world\n"
	if err := os.WriteFile(filepath.Join(docDir, "sample.md"), []byte(content), 0o600); err != nil {
		t.Fatalf("write sample.md: %v", err)
	}

	reader := storage.NewFileReader(ws)
	got, err := reader.ReadWorkspaceFile(context.Background(), "doc/sample.md")
	if err != nil {
		t.Fatalf("ReadWorkspaceFile failed: %v", err)
	}
	if got.Path != "doc/sample.md" {
		t.Errorf("expected Path doc/sample.md, got %q", got.Path)
	}
	if got.SizeBytes != int64(len(content)) {
		t.Errorf("expected SizeBytes %d, got %d", len(content), got.SizeBytes)
	}
	if got.Content != content {
		t.Errorf("content mismatch: got %q, want %q", got.Content, content)
	}
	if strings.TrimSpace(got.ContentType) == "" {
		t.Errorf("expected non-empty ContentType")
	}
}

func TestFileReader_ReadWorkspaceFile_PathTraversalBlocked(t *testing.T) {
	parent := t.TempDir()
	ws := filepath.Join(parent, "workspace")
	if err := os.MkdirAll(filepath.Join(ws, "sub"), 0o750); err != nil {
		t.Fatalf("mkdir workspace: %v", err)
	}
	outsideFile := filepath.Join(parent, "outside.txt")
	if err := os.WriteFile(outsideFile, []byte("secret"), 0o600); err != nil {
		t.Fatalf("write outside.txt: %v", err)
	}

	reader := storage.NewFileReader(ws)
	cases := []struct {
		name string
		path string
	}{
		{name: "parent traversal", path: "../outside.txt"},
		{name: "nested traversal", path: "sub/../../outside.txt"},
		{name: "absolute outside path", path: outsideFile},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := reader.ReadWorkspaceFile(context.Background(), tc.path)
			if !errors.Is(err, contract.ErrPathOutsideWorkspace) {
				t.Errorf("path=%q: expected contract.ErrPathOutsideWorkspace, got %v", tc.path, err)
			}
		})
	}
}

func TestFileReader_ReadWorkspaceFile_SymlinkEscapeBlocked(t *testing.T) {
	parent := t.TempDir()
	ws := filepath.Join(parent, "workspace")
	if err := os.MkdirAll(ws, 0o750); err != nil {
		t.Fatalf("mkdir workspace: %v", err)
	}
	outsideFile := filepath.Join(parent, "secret.txt")
	if err := os.WriteFile(outsideFile, []byte("top-secret"), 0o600); err != nil {
		t.Fatalf("write secret.txt: %v", err)
	}
	linkPath := filepath.Join(ws, "escape.md")
	if err := os.Symlink(outsideFile, linkPath); err != nil {
		t.Fatalf("create symlink: %v", err)
	}

	reader := storage.NewFileReader(ws)
	_, err := reader.ReadWorkspaceFile(context.Background(), "escape.md")
	if !errors.Is(err, contract.ErrPathOutsideWorkspace) {
		t.Fatalf("expected contract.ErrPathOutsideWorkspace for symlink escape, got %v", err)
	}
}

func TestFileReader_ReadWorkspaceFile_SizeLimit(t *testing.T) {
	ws := t.TempDir()
	const maxBytes = 1 << 20

	exactPath := filepath.Join(ws, "exact_1mb.txt")
	if err := os.WriteFile(exactPath, bytes.Repeat([]byte("a"), maxBytes), 0o600); err != nil {
		t.Fatalf("write exact 1MB file: %v", err)
	}
	overPath := filepath.Join(ws, "over_1mb.txt")
	if err := os.WriteFile(overPath, bytes.Repeat([]byte("b"), maxBytes+1), 0o600); err != nil {
		t.Fatalf("write over 1MB file: %v", err)
	}

	reader := storage.NewFileReader(ws)

	got, err := reader.ReadWorkspaceFile(context.Background(), "exact_1mb.txt")
	if err != nil {
		t.Fatalf("expected exact 1MB file to succeed, got %v", err)
	}
	if got.SizeBytes != maxBytes {
		t.Errorf("expected SizeBytes=%d, got %d", maxBytes, got.SizeBytes)
	}

	_, err = reader.ReadWorkspaceFile(context.Background(), "over_1mb.txt")
	if !errors.Is(err, contract.ErrFileTooLarge) {
		t.Fatalf("expected contract.ErrFileTooLarge for 1MB+1 file, got %v", err)
	}
}

func TestFileReader_ReadWorkspaceFile_NonRegularAndMissing(t *testing.T) {
	ws := t.TempDir()
	if err := os.MkdirAll(filepath.Join(ws, "subdir"), 0o750); err != nil {
		t.Fatalf("mkdir subdir: %v", err)
	}

	reader := storage.NewFileReader(ws)

	if _, err := reader.ReadWorkspaceFile(context.Background(), "subdir"); err == nil {
		t.Errorf("expected error when reading a directory, got nil")
	}

	_, err := reader.ReadWorkspaceFile(context.Background(), "does_not_exist.md")
	if !errors.Is(err, contract.ErrNotFound) && !errors.Is(err, os.ErrNotExist) {
		t.Errorf("expected ErrNotFound or os.ErrNotExist for missing file, got %v", err)
	}
}

func runGitCmd(t *testing.T, dir string, args ...string) {
	t.Helper()
	//nolint:gosec // test helper invokes git with fixed subcommands in t.TempDir()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
	}
}

func TestGitInspector_DiffStat_Fallbacks(t *testing.T) {
	dir := t.TempDir()
	inspector := storage.NewGitInspector(dir)

	if stat := inspector.DiffStat(context.Background()); stat.Available {
		t.Errorf("expected Available=false for non-git dir, got %+v", stat)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if stat := inspector.DiffStat(ctx); stat.Available {
		t.Errorf("expected Available=false for cancelled context, got %+v", stat)
	}
}

func TestGitInspector_DiffStat_ModifiedRepo(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git binary not found")
	}
	dir := t.TempDir()
	runGitCmd(t, dir, "init")
	runGitCmd(t, dir, "config", "user.email", "test@example.com")
	runGitCmd(t, dir, "config", "user.name", "Test User")

	filePath := filepath.Join(dir, "hello.txt")
	if err := os.WriteFile(filePath, []byte("line1\n"), 0o600); err != nil {
		t.Fatalf("write hello.txt: %v", err)
	}
	runGitCmd(t, dir, "add", "hello.txt")
	runGitCmd(t, dir, "commit", "-m", "initial commit")

	if err := os.WriteFile(filePath, []byte("line1\nline2\n"), 0o600); err != nil {
		t.Fatalf("modify hello.txt: %v", err)
	}

	stat := storage.NewGitInspector(dir).DiffStat(context.Background())
	if !stat.Available {
		t.Fatalf("expected Available=true in git repo, got %+v", stat)
	}
	if strings.TrimSpace(stat.Summary) == "" {
		t.Errorf("expected non-empty Summary for modified file, got %+v", stat)
	}
	for _, f := range stat.Files {
		if strings.Contains(f, "hello.txt") {
			return
		}
	}
	t.Errorf("expected hello.txt in Files, got %v", stat.Files)
}

func newIsolatedHandoffEnv(t *testing.T) (string, *session.Manager, handoff.Coordinator) {
	t.Helper()
	ws := t.TempDir()
	sessDir := filepath.Join(t.TempDir(), "sessions")
	mgr := session.NewManager(sessDir)

	store, err := handoff.NewSQLiteStore(filepath.Join(ws, ".guard", "state.db"))
	if err != nil {
		t.Fatalf("NewSQLiteStore: %v", err)
	}
	t.Cleanup(func() { closeMust(t, store) })

	board, err := handoff.NewMarkdownBoardWriter(filepath.Join(ws, ".guard", "board"))
	if err != nil {
		t.Fatalf("NewMarkdownBoardWriter: %v", err)
	}

	coord, err := handoff.NewCoordinator(store, board, mgr, ws, nil, handoff.TrustPolicy{
		DefaultApproval: "manual",
	})
	if err != nil {
		t.Fatalf("NewCoordinator: %v", err)
	}
	return ws, mgr, coord
}

func TestHandoffRepo_SendGetAndList(t *testing.T) {
	_, _, coord := newIsolatedHandoffEnv(t)
	repo := storage.NewHandoffRepo(coord)
	ctx := context.Background()

	msg, err := repo.Send(ctx, schema.SendMessageRequest{
		Type:    "task",
		From:    schema.NodeRef{Mode: "plan"},
		To:      schema.NodeRef{Mode: "dev"},
		Summary: "implement storage",
		Targets: []string{"internal/adapters/web/internal/storage/**"},
	}, "human")
	if err != nil {
		t.Fatalf("Send failed: %v", err)
	}
	if msg.ID == "" || msg.RootID == "" || msg.Status != string(handoff.StatusPendingApproval) {
		t.Fatalf("unexpected sent message: %+v", msg)
	}

	got, err := repo.Get(ctx, msg.ID)
	if err != nil || got.ID != msg.ID || got.Summary != "implement storage" {
		t.Fatalf("Get mismatch: got=%+v err=%v", got, err)
	}

	list, err := repo.List(ctx, msg.RootID)
	if err != nil || len(list) != 1 || list[0].ID != msg.ID {
		t.Fatalf("List mismatch: list=%+v err=%v", list, err)
	}

	if _, err := repo.Get(ctx, "hnd-does-not-exist"); !errors.Is(err, contract.ErrNotFound) {
		t.Errorf("expected contract.ErrNotFound for missing ID, got %v", err)
	}
}

func TestHandoffRepo_ApproveAndDuplicateConflict(t *testing.T) {
	_, mgr, coord := newIsolatedHandoffEnv(t)
	if err := mgr.Create(&session.Session{
		ID: "dev-01", Mode: "DEV", PID: os.Getpid(), Workspace: t.TempDir(),
	}); err != nil {
		t.Fatalf("create session: %v", err)
	}

	repo := storage.NewHandoffRepo(coord)
	ctx := context.Background()

	msg, err := repo.Send(ctx, schema.SendMessageRequest{
		Type: "task", From: schema.NodeRef{Mode: "plan"}, To: schema.NodeRef{Mode: "dev"}, Summary: "approve target",
	}, "human")
	if err != nil {
		t.Fatalf("Send failed: %v", err)
	}

	appr, err := repo.Approve(ctx, msg.ID, "", "human")
	if err != nil {
		t.Fatalf("Approve failed: %v", err)
	}
	if appr.Message.Status != string(handoff.StatusSent) {
		t.Errorf("expected sent after Approve, got %q", appr.Message.Status)
	}
	if _, err := repo.Approve(ctx, msg.ID, "", "human"); !errors.Is(err, contract.ErrInvalidTransition) {
		t.Errorf("expected contract.ErrInvalidTransition on duplicate Approve, got %v", err)
	}
}

func TestHandoffRepo_RejectAndThreadLifecycle(t *testing.T) {
	ws, mgr, coord := newIsolatedHandoffEnv(t)
	seedStorageSessions(t, ws, mgr)
	repo := storage.NewHandoffRepo(coord)
	ctx := context.Background()

	msgRej, err := repo.Send(ctx, schema.SendMessageRequest{
		Type: "task", From: schema.NodeRef{Mode: "plan"}, To: schema.NodeRef{Mode: "dev"}, Summary: "to be rejected",
	}, "human")
	if err != nil {
		t.Fatalf("Send msgRej failed: %v", err)
	}
	rej, err := repo.Reject(ctx, msgRej.ID, "out of scope", "human")
	if err != nil || rej.Message.Status != string(handoff.StatusRejected) {
		t.Fatalf("Reject failed: rej=%+v err=%v", rej, err)
	}

	msg1, msg2 := seedTwoMessageThread(t, repo)
	verifyThreadCloseReopen(t, repo, msg1.RootID)
	verifyThreadAndMessageDeletes(t, repo, msg1, msg2, msgRej.RootID)
}

func seedTwoMessageThread(t *testing.T, repo contract.HandoffRepo) (schema.Message, schema.Message) {
	t.Helper()
	ctx := context.Background()
	msg1, err := repo.Send(ctx, schema.SendMessageRequest{
		Type: "task", From: schema.NodeRef{Mode: "plan", SessionID: "plan-01"},
		To: schema.NodeRef{Mode: "dev", SessionID: "dev-01"}, Summary: "thread root",
	}, "human")
	if err != nil {
		t.Fatalf("Send msg1 failed: %v", err)
	}
	msg2, err := repo.Send(ctx, schema.SendMessageRequest{
		ThreadID: msg1.RootID, Type: "verify",
		From: schema.NodeRef{Mode: "dev", SessionID: "dev-01"},
		To:   schema.NodeRef{Mode: "test"}, Summary: "second message",
	}, "human")
	if err != nil {
		t.Fatalf("Send msg2 failed: %v", err)
	}
	return msg1, msg2
}

func verifyThreadCloseReopen(t *testing.T, repo contract.HandoffRepo, rootID string) {
	t.Helper()
	ctx := context.Background()
	closed, err := repo.CloseThread(ctx, rootID, "human")
	if err != nil || closed.Status != "closed" {
		t.Fatalf("BE-ST-01 CloseThread failed: state=%+v err=%v", closed, err)
	}
	states, err := repo.ListThreadStates(ctx)
	if err != nil {
		t.Fatalf("BE-ST-03 ListThreadStates failed: %v", err)
	}
	if st, ok := states[rootID]; !ok || st.Status != "closed" {
		t.Errorf("BE-ST-03 ListThreadStates mismatch for %s: %+v", rootID, st)
	}
	gotState, err := repo.GetThreadState(ctx, rootID)
	if err != nil || gotState.Status != "closed" {
		t.Errorf("BE-ST-03 GetThreadState mismatch: %+v err=%v", gotState, err)
	}
	reopened, err := repo.ReopenThread(ctx, rootID, "human")
	if err != nil || reopened.Status != "open" {
		t.Fatalf("BE-ST-01 ReopenThread failed: state=%+v err=%v", reopened, err)
	}
}

func verifyThreadAndMessageDeletes(t *testing.T, repo contract.HandoffRepo, msg1, msg2 schema.Message, rejRootID string) {
	t.Helper()
	ctx := context.Background()
	delRoot1, err := repo.DeleteMessage(ctx, msg2.ID)
	if err != nil || delRoot1 != msg1.RootID {
		t.Fatalf("BE-ST-02 DeleteMessage(msg2) want root=%q, got %q (err=%v)", msg1.RootID, delRoot1, err)
	}
	if _, err := repo.GetThreadState(ctx, msg1.RootID); err != nil {
		t.Errorf("BE-ST-02 thread should still exist while msg1 remains: %v", err)
	}
	delRoot2, err := repo.DeleteMessage(ctx, msg1.ID)
	if err != nil || delRoot2 != msg1.RootID {
		t.Fatalf("BE-ST-02 DeleteMessage(last msg1) want root=%q, got %q (err=%v)", msg1.RootID, delRoot2, err)
	}
	if _, err := repo.GetThreadState(ctx, msg1.RootID); !errors.Is(err, contract.ErrNotFound) {
		t.Errorf("BE-ST-02 thread should be removed after last message delete, got err=%v", err)
	}
	if err := repo.DeleteThread(ctx, rejRootID); err != nil {
		t.Fatalf("BE-ST-02 DeleteThread failed: %v", err)
	}
	if err := repo.DeleteThread(ctx, "hnd-20261205-deadbeef"); !errors.Is(err, contract.ErrNotFound) {
		t.Errorf("BE-ST-02 DeleteThread missing: want ErrNotFound, got %v", err)
	}
	if _, err := repo.DeleteMessage(ctx, "hnd-20261205-deadbeef"); !errors.Is(err, contract.ErrNotFound) {
		t.Errorf("BE-ST-02 DeleteMessage missing: want ErrNotFound, got %v", err)
	}
}

func seedStorageSessions(t *testing.T, ws string, mgr *session.Manager) {
	t.Helper()
	for _, s := range []*session.Session{
		{ID: "dev-01", Mode: "DEV", PID: os.Getpid(), Workspace: ws},
		{ID: "plan-01", Mode: "PLAN", PID: os.Getpid(), Workspace: ws},
	} {
		if err := mgr.Create(s); err != nil {
			t.Fatalf("create %s: %v", s.ID, err)
		}
	}
}

func TestSessionRepoAndPolicyRepo(t *testing.T) {
	ws := t.TempDir()
	mgr := session.NewManager(filepath.Join(t.TempDir(), "sessions"))

	if err := mgr.Create(&session.Session{
		ID: "sess-dev", Mode: "DEV", PID: os.Getpid(), Workspace: ws,
	}); err != nil {
		t.Fatalf("Create session: %v", err)
	}
	if _, err := mgr.AppendEvent("sess-dev", session.Event{
		Decision: "deny", Tool: "edit_file", Target: "contract/server.go", Reason: "read-only",
	}); err != nil {
		t.Fatalf("AppendEvent: %v", err)
	}

	sRepo := storage.NewSessionRepo(mgr, ws)
	ctx := context.Background()

	list, err := sRepo.ListActive(ctx)
	if err != nil || len(list) != 1 || list[0].ID != "sess-dev" || list[0].ViolationCount != 1 {
		t.Fatalf("unexpected ListActive: list=%+v err=%v", list, err)
	}

	if got, err := sRepo.Get(ctx, "sess-dev"); err != nil || got.ID != "sess-dev" {
		t.Fatalf("unexpected Get: got=%+v err=%v", got, err)
	}
	if _, err := sRepo.Get(ctx, "missing-sess"); !errors.Is(err, contract.ErrNotFound) {
		t.Errorf("expected contract.ErrNotFound for missing session, got %v", err)
	}

	resetRes, err := sRepo.ResetViolations(ctx, "sess-dev")
	if err != nil || resetRes.SessionID != "sess-dev" || resetRes.ViolationCount != 0 {
		t.Fatalf("unexpected ResetViolations: res=%+v err=%v", resetRes, err)
	}

	if snap := storage.NewPolicyRepo().LoadForWorkspace(ws); snap.Source == "" {
		t.Errorf("expected non-empty policy source from LoadForWorkspace, got %+v", snap)
	}
}

type stubApproveCoordinator struct {
	handoff.Coordinator
	res handoff.ApproveResult
	err error
}

func (s *stubApproveCoordinator) Approve(_ context.Context, _, _, _ string) (handoff.ApproveResult, error) {
	return s.res, s.err
}

// TC-BE-ST-01: storage.NewHandoffRepo.Approve deterministically derives Pushed and PushReason for all 4 branches.
func TestHandoffRepo_Approve_DerivePushReason(t *testing.T) {
	cases := []struct {
		name           string
		approveResult  handoff.ApproveResult
		wantPushed     bool
		wantBuffered   bool
		wantPushReason string
	}{
		{
			name: "pushed true",
			approveResult: handoff.ApproveResult{
				Item:      handoff.HandoffItem{ID: "msg-1", RootID: "msg-1", Status: handoff.StatusSent},
				SessionID: "sess-1",
				Pushed:    true,
				Buffered:  false,
			},
			wantPushed:     true,
			wantBuffered:   false,
			wantPushReason: "",
		},
		{
			name: "offline buffered",
			approveResult: handoff.ApproveResult{
				Item:      handoff.HandoffItem{ID: "msg-2", RootID: "msg-2", Status: handoff.StatusSent},
				SessionID: "",
				Pushed:    false,
				Buffered:  true,
			},
			wantPushed:     false,
			wantBuffered:   true,
			wantPushReason: "offline_buffered",
		},
		{
			name: "no active session",
			approveResult: handoff.ApproveResult{
				Item:      handoff.HandoffItem{ID: "msg-3", RootID: "msg-3", Status: handoff.StatusSent},
				SessionID: "",
				Pushed:    false,
				Buffered:  false,
			},
			wantPushed:     false,
			wantBuffered:   false,
			wantPushReason: "no_active_session",
		},
		{
			name: "socket unavailable or failed",
			approveResult: handoff.ApproveResult{
				Item:      handoff.HandoffItem{ID: "msg-4", RootID: "msg-4", Status: handoff.StatusSent},
				SessionID: "sess-4",
				Pushed:    false,
				Buffered:  false,
			},
			wantPushed:     false,
			wantBuffered:   false,
			wantPushReason: "socket_unavailable_or_failed",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := storage.NewHandoffRepo(&stubApproveCoordinator{res: tc.approveResult})
			got, err := repo.Approve(context.Background(), tc.approveResult.Item.ID, "", "human")
			if err != nil {
				t.Fatalf("Approve failed: %v", err)
			}
			if got.Pushed != tc.wantPushed || got.Buffered != tc.wantBuffered || got.PushReason != tc.wantPushReason {
				t.Errorf("got pushed=%v buffered=%v push_reason=%q, want pushed=%v buffered=%v push_reason=%q",
					got.Pushed, got.Buffered, got.PushReason, tc.wantPushed, tc.wantBuffered, tc.wantPushReason)
			}
		})
	}
}
