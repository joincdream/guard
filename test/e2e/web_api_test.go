package e2e_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"guard/internal/adapters/web/contract/schema"
	"guard/internal/hub/handoff"
	"guard/internal/hub/session"
)

func buildGuardWebBinary(t *testing.T) string {
	t.Helper()
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("resolve repo root: %v", err)
	}
	binPath := filepath.Join(t.TempDir(), "guard-web")
	cmd := exec.Command("go", "build", "-o", binPath, "./cmd/guard-web")
	cmd.Dir = repoRoot
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go build ./cmd/guard-web failed: %v\n%s", err, string(out))
	}
	return binPath
}

func decodeStrictE2E[T any](t *testing.T, body io.Reader) T {
	t.Helper()
	raw, err := io.ReadAll(body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	var out T
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&out); err != nil {
		t.Fatalf("strict decode %T failed: %v\nbody=%s", out, err, string(raw))
	}
	return out
}

func TestWebAPI_E2E_FullFlowAndGracefulSIGTERM(t *testing.T) {
	binPath := buildGuardWebBinary(t)

	ws := t.TempDir()
	homeDir := t.TempDir()

	// Prepare reference document inside isolated workspace
	if err := os.MkdirAll(filepath.Join(ws, "doc"), 0o755); err != nil {
		t.Fatalf("mkdir doc: %v", err)
	}
	if err := os.WriteFile(filepath.Join(ws, "doc", "ref.md"), []byte("# E2E Reference\n"), 0o644); err != nil {
		t.Fatalf("write ref.md: %v", err)
	}

	// Register an active DEV session in isolated HOME/.guard/sessions
	sessDir := filepath.Join(homeDir, ".guard", "sessions")
	mgr := session.NewManager(sessDir)
	if err := mgr.Create(&session.Session{
		ID:        "dev-e2e",
		Mode:      "DEV",
		PID:       os.Getpid(),
		Workspace: ws,
	}); err != nil {
		t.Fatalf("create e2e session: %v", err)
	}

	// Start ./guard-web --addr 127.0.0.1:0 --no-open
	cmd := exec.Command(binPath, "--addr", "127.0.0.1:0", "--no-open")
	cmd.Dir = ws
	cmd.Env = append(os.Environ(), "HOME="+homeDir)

	pr, pw := io.Pipe()
	cmd.Stdout = pw
	cmd.Stderr = pw

	if err := cmd.Start(); err != nil {
		t.Fatalf("start guard-web: %v", err)
	}
	waitCh := make(chan error, 1)
	go func() {
		err := cmd.Wait()
		_ = pw.Close()
		waitCh <- err
	}()
	t.Cleanup(func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
	})

	addrRe := regexp.MustCompile(`127\.0\.0\.1:([1-9][0-9]*)`)
	addrCh := make(chan string, 1)
	var logBuf bytes.Buffer
	var logMu sync.Mutex

	go func() {
		scanner := bufio.NewScanner(pr)
		for scanner.Scan() {
			line := scanner.Text()
			logMu.Lock()
			logBuf.WriteString(line + "\n")
			logMu.Unlock()
			if m := addrRe.FindStringSubmatch(line); len(m) == 2 {
				select {
				case addrCh <- "http://127.0.0.1:" + m[1]:
				default:
				}
			}
		}
	}()

	var baseURL string
	select {
	case baseURL = <-addrCh:
	case err := <-waitCh:
		logMu.Lock()
		logs := logBuf.String()
		logMu.Unlock()
		t.Fatalf("guard-web exited before listening: %v\nlogs:\n%s", err, logs)
	case <-time.After(5 * time.Second):
		logMu.Lock()
		logs := logBuf.String()
		logMu.Unlock()
		t.Fatalf("timed out waiting for guard-web 127.0.0.1:<port> listen log\nlogs:\n%s", logs)
	}

	// Wait for HTTP readiness via GET /api/overview
	ready := false
	for i := 0; i < 30; i++ {
		resp, err := http.Get(baseURL + "/api/overview")
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				ready = true
				break
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !ready {
		t.Fatalf("guard-web did not become ready at %s", baseURL)
	}

	// Keep an active SSE connection open to verify graceful shutdown unblocks SSE streams
	sseCtx, sseCancel := context.WithCancel(context.Background())
	defer sseCancel()
	sseReq, err := http.NewRequestWithContext(sseCtx, http.MethodGet, baseURL+"/api/events", nil)
	if err != nil {
		t.Fatalf("new SSE request: %v", err)
	}
	sseResp, err := http.DefaultClient.Do(sseReq)
	if err != nil {
		t.Fatalf("connect SSE: %v", err)
	}
	defer func() { _ = sseResp.Body.Close() }()
	if sseResp.StatusCode != http.StatusOK {
		t.Fatalf("SSE status: expected 200, got %d", sseResp.StatusCode)
	}

	// 1. Send message with Targets (Scope Lock) and References
	sendPayload, err := json.Marshal(schema.SendMessageRequest{
		Type:       "task",
		From:       schema.NodeRef{Mode: "plan"},
		To:         schema.NodeRef{Mode: "dev", SessionID: "dev-e2e"},
		Summary:    "E2E scope lock task",
		References: []string{"doc/ref.md"},
		Targets:    []string{"internal/adapters/web/internal/api/**"},
	})
	if err != nil {
		t.Fatalf("marshal send payload: %v", err)
	}
	postResp, err := http.Post(baseURL+"/api/messages", "application/json", bytes.NewReader(sendPayload))
	if err != nil {
		t.Fatalf("POST /api/messages: %v", err)
	}
	defer func() { _ = postResp.Body.Close() }()
	if postResp.StatusCode != http.StatusCreated {
		b, _ := io.ReadAll(postResp.Body)
		t.Fatalf("POST /api/messages: expected 201, got %d body=%s", postResp.StatusCode, string(b))
	}
	sent := decodeStrictE2E[schema.Message](t, postResp.Body)
	if sent.Status != string(handoff.StatusPendingApproval) {
		t.Fatalf("expected pending_approval, got %q", sent.Status)
	}

	// 2. Query thread list and thread detail
	thResp, err := http.Get(baseURL + "/api/threads?box=pending_approval")
	if err != nil {
		t.Fatalf("GET /api/threads: %v", err)
	}
	defer func() { _ = thResp.Body.Close() }()
	thList := decodeStrictE2E[schema.ThreadListResponse](t, thResp.Body)
	if len(thList.Threads) != 1 || thList.Threads[0].RootID != sent.RootID {
		t.Fatalf("unexpected thread list: %+v", thList)
	}

	detResp, err := http.Get(baseURL + "/api/threads/" + sent.RootID)
	if err != nil {
		t.Fatalf("GET /api/threads/{root_id}: %v", err)
	}
	defer func() { _ = detResp.Body.Close() }()
	detail := decodeStrictE2E[schema.ThreadDetailResponse](t, detResp.Body)
	if detail.RootID != sent.RootID || len(detail.Messages) != 1 {
		t.Fatalf("unexpected thread detail: %+v", detail)
	}

	// 3. Approve message -> verify delivery, board file write, and Scope Lock
	apprResp, err := http.Post(baseURL+"/api/messages/"+sent.ID+"/approve", "application/json", nil)
	if err != nil {
		t.Fatalf("POST approve: %v", err)
	}
	defer func() { _ = apprResp.Body.Close() }()
	if apprResp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(apprResp.Body)
		t.Fatalf("POST approve: expected 200, got %d body=%s", apprResp.StatusCode, string(b))
	}
	appr := decodeStrictE2E[schema.ApproveMessageResponse](t, apprResp.Body)
	if appr.Message.Status != string(handoff.StatusSent) {
		t.Errorf("expected sent after approve, got %+v", appr)
	}
	if !appr.ScopeLocked {
		t.Errorf("expected ScopeLocked=true after approving task with targets, got %+v", appr)
	}

	// Verify board file on disk
	boardFile := filepath.Join(ws, ".guard", "board", sent.RootID+".md")
	boardRaw, err := os.ReadFile(boardFile)
	if err != nil {
		t.Fatalf("expected board file %s to exist: %v", boardFile, err)
	}
	if !strings.Contains(string(boardRaw), sent.ID) {
		t.Errorf("expected board file to mention %s, got:\n%s", sent.ID, string(boardRaw))
	}

	// Verify GET /api/files for reference document
	refResp, err := http.Get(baseURL + "/api/files?path=doc/ref.md")
	if err != nil {
		t.Fatalf("GET /api/files: %v", err)
	}
	defer func() { _ = refResp.Body.Close() }()
	refContent := decodeStrictE2E[schema.FileContentResponse](t, refResp.Body)
	if refContent.Content != "# E2E Reference\n" {
		t.Errorf("unexpected ref file content: %+v", refContent)
	}

	// Verify Scope Lock reflected on dev-e2e session via GET /api/sessions
	sessResp, err := http.Get(baseURL + "/api/sessions")
	if err != nil {
		t.Fatalf("GET /api/sessions: %v", err)
	}
	defer func() { _ = sessResp.Body.Close() }()
	sessList := decodeStrictE2E[schema.SessionListResponse](t, sessResp.Body)
	foundScopeLock := false
	for _, s := range sessList.Sessions {
		if s.ID == "dev-e2e" {
			for _, p := range s.AllowedWritePaths {
				if p == "internal/adapters/web/internal/api/**" {
					foundScopeLock = true
				}
			}
		}
	}
	if !foundScopeLock {
		t.Errorf("expected Scope Lock path in dev-e2e session AllowedWritePaths, got %+v", sessList.Sessions)
	}

	// E2E-01: Close thread -> Scope Lock 해제 확인 -> Reopen -> Scope Lock 복원 확인 -> Delete
	closeResp, err := http.Post(baseURL+"/api/threads/"+sent.RootID+"/close", "application/json", nil)
	if err != nil {
		t.Fatalf("POST close: %v", err)
	}
	_ = closeResp.Body.Close()
	if closeResp.StatusCode != http.StatusOK {
		t.Fatalf("POST close expected 200, got %d", closeResp.StatusCode)
	}
	sessAfterClose, err := mgr.Get("dev-e2e")
	if err != nil {
		t.Fatalf("mgr.Get after close: %v", err)
	}
	if len(sessAfterClose.AllowedWritePaths) != 0 {
		t.Errorf("E2E-01 expected Scope Lock cleared on close, got %v", sessAfterClose.AllowedWritePaths)
	}

	reopenResp, err := http.Post(baseURL+"/api/threads/"+sent.RootID+"/reopen", "application/json", nil)
	if err != nil {
		t.Fatalf("POST reopen: %v", err)
	}
	_ = reopenResp.Body.Close()
	if reopenResp.StatusCode != http.StatusOK {
		t.Fatalf("POST reopen expected 200, got %d", reopenResp.StatusCode)
	}
	sessAfterReopen, err := mgr.Get("dev-e2e")
	if err != nil {
		t.Fatalf("mgr.Get after reopen: %v", err)
	}
	if len(sessAfterReopen.AllowedWritePaths) != 1 || sessAfterReopen.AllowedWritePaths[0] != "internal/adapters/web/internal/api/**" {
		t.Errorf("E2E-01 expected Scope Lock restored on reopen, got %v", sessAfterReopen.AllowedWritePaths)
	}

	delReq, _ := http.NewRequest(http.MethodDelete, baseURL+"/api/threads/"+sent.RootID, nil)
	delResp, err := http.DefaultClient.Do(delReq)
	if err != nil {
		t.Fatalf("DELETE thread: %v", err)
	}
	_ = delResp.Body.Close()
	if delResp.StatusCode != http.StatusOK {
		t.Fatalf("DELETE thread expected 200, got %d", delResp.StatusCode)
	}

	// 4. Send SIGTERM and verify clean exit (exit code 0 within 5s)
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatalf("send SIGTERM: %v", err)
	}

	select {
	case err := <-waitCh:
		if err != nil {
			logMu.Lock()
			logs := logBuf.String()
			logMu.Unlock()
			t.Fatalf("guard-web did not exit cleanly on SIGTERM: %v\nlogs:\n%s", err, logs)
		}
	case <-time.After(5 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatalf("guard-web did not exit within 5s after SIGTERM (possible active SSE shutdown hang)")
	}
}

// E2E-03: guard-web 심볼릭 링크 워크스페이스 경로 정규화(EvalSymlinks) 회귀 검증
func TestWebAPI_E2E_SymlinkWorkspaceNormalization(t *testing.T) {
	binPath := buildGuardWebBinary(t)

	base := t.TempDir()
	realWS := filepath.Join(base, "real-ws")
	if err := os.MkdirAll(realWS, 0o755); err != nil {
		t.Fatalf("mkdir realWS: %v", err)
	}
	evalRealWS, err := filepath.EvalSymlinks(realWS)
	if err != nil {
		t.Fatalf("EvalSymlinks(realWS): %v", err)
	}
	linkWS := filepath.Join(base, "link-ws")
	if err := os.Symlink(realWS, linkWS); err != nil {
		t.Fatalf("symlink: %v", err)
	}

	homeDir := t.TempDir()
	sessDir := filepath.Join(homeDir, ".guard", "sessions")
	mgr := session.NewManager(sessDir)
	if err := mgr.Create(&session.Session{
		ID:        "dev-sym",
		Mode:      "DEV",
		PID:       os.Getpid(),
		Workspace: evalRealWS,
	}); err != nil {
		t.Fatalf("create symlink test session: %v", err)
	}

	cmd := exec.Command(binPath, "--addr", "127.0.0.1:0", "--no-open")
	cmd.Dir = linkWS
	cmd.Env = append(os.Environ(), "HOME="+homeDir)

	pr, pw := io.Pipe()
	cmd.Stdout = pw
	cmd.Stderr = pw
	if err := cmd.Start(); err != nil {
		t.Fatalf("start guard-web: %v", err)
	}
	t.Cleanup(func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		_ = pw.Close()
	})

	addrRe := regexp.MustCompile(`127\.0\.0\.1:([1-9][0-9]*)`)
	addrCh := make(chan string, 1)
	go func() {
		scanner := bufio.NewScanner(pr)
		for scanner.Scan() {
			if m := addrRe.FindStringSubmatch(scanner.Text()); len(m) == 2 {
				select {
				case addrCh <- "http://127.0.0.1:" + m[1]:
				default:
				}
			}
		}
	}()

	var baseURL string
	select {
	case baseURL = <-addrCh:
	case <-time.After(5 * time.Second):
		t.Fatalf("timed out waiting for guard-web on symlink workspace")
	}

	sendBody, _ := json.Marshal(schema.SendMessageRequest{
		Type:    "task",
		From:    schema.NodeRef{Mode: "plan"},
		To:      schema.NodeRef{Mode: "dev"},
		Summary: "symlink workspace match",
		Targets: []string{"pkg/sym.go"},
	})
	resp, err := http.Post(baseURL+"/api/messages", "application/json", bytes.NewReader(sendBody))
	if err != nil {
		t.Fatalf("POST /api/messages: %v", err)
	}
	sent := decodeStrictE2E[schema.Message](t, resp.Body)
	_ = resp.Body.Close()

	apprResp, err := http.Post(baseURL+"/api/messages/"+sent.ID+"/approve", "application/json", nil)
	if err != nil {
		t.Fatalf("POST approve: %v", err)
	}
	appr := decodeStrictE2E[schema.ApproveMessageResponse](t, apprResp.Body)
	_ = apprResp.Body.Close()

	if appr.Message.Status != string(handoff.StatusSent) || !appr.ScopeLocked || appr.SessionID != "dev-sym" {
		t.Fatalf("E2E-03 symlink workspace failed to match active session: %+v", appr)
	}
	inboxPath := filepath.Join(sessDir, "dev-sym.inbox")
	if _, err := os.Stat(inboxPath); err != nil {
		t.Errorf("E2E-03 expected .inbox file pushed at %s: %v", inboxPath, err)
	}
}
