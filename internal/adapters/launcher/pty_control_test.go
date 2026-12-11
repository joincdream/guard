package launcher_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/creack/pty"

	"guard/internal/adapters/launcher"
	"guard/internal/core"
	"guard/internal/hub/handoff"
	"guard/internal/hub/session"
)

func newShortSessDir(t *testing.T, prefix string) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", prefix)
	if err != nil {
		t.Fatalf("MkdirTemp: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

func waitForActiveSessionSocket(t *testing.T, mgr *session.Manager, timeout time.Duration) *session.Session {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		list, err := mgr.List()
		if err == nil && len(list) == 1 && list[0].ControlSocketPath != "" {
			if _, statErr := os.Stat(list[0].ControlSocketPath); statErr == nil {
				return list[0]
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for active session with ControlSocketPath")
	return nil
}

func sendSocketPrompt(t *testing.T, sockPath, text string) {
	t.Helper()
	conn, err := net.DialTimeout("unix", sockPath, 2*time.Second)
	if err != nil {
		t.Fatalf("Dial unix %s: %v", sockPath, err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(3 * time.Second))

	payload, err := json.Marshal(struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}{
		Type: "prompt",
		Text: text,
	})
	if err != nil {
		t.Fatalf("Marshal push payload: %v", err)
	}
	payload = append(payload, '\n')
	if _, err := conn.Write(payload); err != nil {
		t.Fatalf("Write push payload: %v", err)
	}

	line, err := bufio.NewReader(conn).ReadBytes('\n')
	if err != nil {
		t.Fatalf("Read push response: %v", err)
	}
	var resp struct {
		OK    bool   `json:"ok"`
		Error string `json:"error,omitempty"`
	}
	if err := json.Unmarshal(line, &resp); err != nil {
		t.Fatalf("Unmarshal push response %q: %v", string(line), err)
	}
	if !resp.OK {
		t.Fatalf("expected push response ok=true, got ok=false error=%q", resp.Error)
	}
}

func withMockHostTTY(t *testing.T) *os.File {
	t.Helper()
	ptmx, tty, err := pty.Open()
	if err != nil {
		t.Skipf("pty.Open unavailable in this environment: %v", err)
	}
	// Continuously drain host master side so child/launcher writes never block.
	go func() { _, _ = io.Copy(io.Discard, ptmx) }()

	origStdin := os.Stdin
	os.Stdin = tty
	t.Cleanup(func() {
		os.Stdin = origStdin
		_ = tty.Close()
		_ = ptmx.Close()
	})
	return tty
}

func TestLauncher_PTYPush_SanitizeDeliverAndCleanup(t *testing.T) {
	isolateLauncherEnv(t)
	hostTTY := withMockHostTTY(t)

	sessDir := newShortSessDir(t, "gl-pty-")
	ws := t.TempDir()
	mgr := session.NewManager(sessDir)

	outFile := filepath.Join(t.TempDir(), "received.txt")
	t.Setenv("OUT_FILE", outFile)

	var stderr bytes.Buffer
	l := launcher.New(mgr, hostTTY, &stderr)

	done := make(chan int, 1)
	go func() {
		// Child waits for one line submitted over PTY stdin, saves it, and exits.
		done <- l.Run(core.ModeDev, ws, []string{"sh", "-c", `IFS= read -r line; printf "%s" "$line" > "$OUT_FILE"`})
	}()

	sess := waitForActiveSessionSocket(t, mgr, 5*time.Second)

	// Verify socket file permissions are 0600.
	info, err := os.Stat(sess.ControlSocketPath)
	if err != nil {
		t.Fatalf("Stat socket %s: %v", sess.ControlSocketPath, err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("socket perm want 0600, got %04o", perm)
	}

	// Push prompt containing control characters; receiver must sanitize and submit with \r.
	sendSocketPrompt(t, sess.ControlSocketPath, "WAKEUP\r\n\x1b\x07\x7fTOKEN")

	select {
	case code := <-done:
		if code != 0 {
			t.Fatalf("launcher.Run exit=%d, stderr=%q", code, stderr.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for PTY child to receive pushed prompt and exit")
	}

	rawOut, err := os.ReadFile(outFile)
	if err != nil {
		t.Fatalf("ReadFile outFile: %v", err)
	}
	gotLine := string(rawOut)
	if !strings.Contains(gotLine, "WAKEUP") || !strings.Contains(gotLine, "TOKEN") {
		t.Errorf("expected child to receive sanitized WAKEUP...TOKEN, got %q", gotLine)
	}
	for _, r := range gotLine {
		if r <= 0x1f || r == 0x7f {
			t.Errorf("control char 0x%02x leaked to PTY child: %q", r, gotLine)
		}
	}

	// Verify socket and session JSON are cleaned up after exit.
	if _, err := os.Stat(sess.ControlSocketPath); !os.IsNotExist(err) {
		t.Errorf("expected control socket %s to be cleaned up on exit, got err=%v", sess.ControlSocketPath, err)
	}
	if _, err := mgr.Get(sess.ID); !os.IsNotExist(err) {
		t.Errorf("expected session %s to be deleted on exit, got err=%v", sess.ID, err)
	}
}

func TestLauncher_PTYPush_ConcurrentSerialization(t *testing.T) {
	isolateLauncherEnv(t)
	hostTTY := withMockHostTTY(t)

	sessDir := newShortSessDir(t, "gl-conc-")
	ws := t.TempDir()
	mgr := session.NewManager(sessDir)

	outFile := filepath.Join(t.TempDir(), "lines.txt")
	t.Setenv("OUT_FILE", outFile)

	var stderr bytes.Buffer
	l := launcher.New(mgr, hostTTY, &stderr)

	done := make(chan int, 1)
	go func() {
		script := `
for i in 1 2 3; do
  IFS= read -r line || exit 2
  printf "%s\n" "$line" >> "$OUT_FILE"
done
`
		done <- l.Run(core.ModeDev, ws, []string{"sh", "-c", script})
	}()

	sess := waitForActiveSessionSocket(t, mgr, 5*time.Second)

	prompts := []string{"ALPHA_11111", "BETA_22222", "GAMMA_33333"}
	startGate := make(chan struct{})
	var wg sync.WaitGroup
	for _, p := range prompts {
		wg.Add(1)
		go func(msg string) {
			defer wg.Done()
			<-startGate
			sendSocketPrompt(t, sess.ControlSocketPath, msg)
		}(p)
	}
	close(startGate)
	wg.Wait()

	select {
	case code := <-done:
		if code != 0 {
			t.Fatalf("launcher.Run exit=%d, stderr=%q", code, stderr.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for PTY child to consume 3 concurrent prompts")
	}

	rawOut, err := os.ReadFile(outFile)
	if err != nil {
		t.Fatalf("ReadFile outFile: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(rawOut)), "\n")
	if len(lines) != 3 {
		t.Fatalf("expected 3 separate prompt lines, got %d: %q", len(lines), string(rawOut))
	}
	sort.Strings(lines)
	want := []string{"ALPHA_11111", "BETA_22222", "GAMMA_33333"}
	for i := range want {
		if lines[i] != want[i] {
			t.Errorf("line[%d] want %q, got %q (all=%v)", i, want[i], lines[i], lines)
		}
	}
}

func TestLauncher_DevNullStdoutFallsBackToNonTTY(t *testing.T) {
	isolateLauncherEnv(t)
	_ = withMockHostTTY(t) // Stdin IS a TTY, while stdout is /dev/null (char device, non-TTY).

	devNull, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		t.Fatalf("open %s: %v", os.DevNull, err)
	}
	defer devNull.Close()

	sessDir := newShortSessDir(t, "gl-null-")
	ws := t.TempDir()
	mgr := session.NewManager(sessDir)

	probeSess := filepath.Join(t.TempDir(), "sess.json")
	t.Setenv("SESS_DIR", sessDir)
	t.Setenv("PROBE_SESS", probeSess)

	var stderr bytes.Buffer
	l := launcher.New(mgr, devNull, &stderr)
	code := l.Run(core.ModeDev, ws, []string{"sh", "-c", `cat "$SESS_DIR/$GUARD_SESSION_ID.json" > "$PROBE_SESS"`})
	if code != 0 {
		t.Fatalf("launcher.Run exit=%d, stderr=%q", code, stderr.String())
	}

	raw, err := os.ReadFile(probeSess)
	if err != nil {
		t.Fatalf("ReadFile probeSess: %v", err)
	}
	var sess session.Session
	if err := json.Unmarshal(raw, &sess); err != nil {
		t.Fatalf("Unmarshal sess: %v", err)
	}
	if sess.ControlSocketPath != "" {
		t.Errorf("expected ControlSocketPath to be empty when stdout is /dev/null, got %q", sess.ControlSocketPath)
	}
}

func TestLauncher_BootstrapInboxCreatesSessionDir0700(t *testing.T) {
	isolateLauncherEnv(t)

	base := newShortSessDir(t, "gl-boot-")
	sessDir := filepath.Join(base, "sessions")
	ws := t.TempDir()
	mgr := session.NewManager(sessDir)

	// Prepare an approved offline handoff so writeBootstrapInbox runs before sessionMgr.Create.
	store, err := handoff.NewSQLiteStore(filepath.Join(ws, ".guard", "state.db"))
	if err != nil {
		t.Fatalf("NewSQLiteStore: %v", err)
	}
	board, err := handoff.NewMarkdownBoardWriter(filepath.Join(ws, ".guard", "board"))
	if err != nil {
		_ = store.Close()
		t.Fatalf("NewMarkdownBoardWriter: %v", err)
	}
	coord, err := handoff.NewCoordinator(store, board, mgr, ws, []string{"plan", "dev", "test", "all"}, handoff.TrustPolicy{})
	if err != nil {
		_ = store.Close()
		t.Fatalf("NewCoordinator: %v", err)
	}
	ctx := context.Background()
	msg, err := coord.Send(ctx, handoff.SendRequest{
		Type:    handoff.TypeTask,
		From:    handoff.HandoffNode{Mode: "plan"},
		To:      handoff.HandoffNode{Mode: "dev"},
		Summary: "부트스트랩 디렉토리 권한 테스트",
	})
	if err != nil {
		_ = store.Close()
		t.Fatalf("Send: %v", err)
	}
	if _, err := coord.Approve(ctx, msg.ID, "", "human"); err != nil {
		_ = store.Close()
		t.Fatalf("Approve: %v", err)
	}
	_ = store.Close()

	// Remove sessDir if anything touched it so launcher's writeBootstrapInbox creates it fresh.
	_ = os.RemoveAll(sessDir)

	var stdout, stderr bytes.Buffer
	l := launcher.New(mgr, &stdout, &stderr)
	code := l.Run(core.ModeDev, ws, []string{"sh", "-c", "true"})
	if code != 0 {
		t.Fatalf("launcher.Run exit=%d, stderr=%q", code, stderr.String())
	}

	info, err := os.Stat(sessDir)
	if err != nil {
		t.Fatalf("Stat sessDir: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o700 {
		t.Errorf("bootstrap session dir perm want 0700, got %04o", perm)
	}
}
