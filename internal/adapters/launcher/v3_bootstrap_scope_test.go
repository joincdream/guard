package launcher_test

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"guard/internal/adapters/launcher"
	"guard/internal/core"
	"guard/internal/hub/handoff"
	"guard/internal/hub/session"
)

// LCH-01: 오프라인 승인 후 세션 부트스트랩 시 SyncSessionScope로 AllowedWritePaths 자동 바인딩 및 초기 Inbox 기록
func TestV3Launcher01_BootstrapSyncSessionScopeAndInbox(t *testing.T) {
	isolateLauncherEnv(t)

	sessDir := t.TempDir()
	ws := t.TempDir()
	mgr := session.NewManager(sessDir)

	store, err := handoff.NewSQLiteStore(filepath.Join(ws, ".guard", "state.db"))
	if err != nil {
		t.Fatalf("NewSQLiteStore: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	board, err := handoff.NewMarkdownBoardWriter(filepath.Join(ws, ".guard", "board"))
	if err != nil {
		t.Fatalf("NewMarkdownBoardWriter: %v", err)
	}

	coord, err := handoff.NewCoordinator(store, board, mgr, ws, []string{"plan", "dev", "test", "all"}, handoff.TrustPolicy{})
	if err != nil {
		t.Fatalf("NewCoordinator: %v", err)
	}

	ctx := context.Background()
	msg, err := coord.Send(ctx, handoff.SendRequest{
		Type:    handoff.TypeTask,
		From:    handoff.HandoffNode{Mode: "plan"},
		To:      handoff.HandoffNode{Mode: "dev"},
		Summary: "오프라인 승인 Scope Lock 작업",
		Targets: []string{"internal/a.go"},
	})
	if err != nil {
		t.Fatalf("Send: %v", err)
	}
	if _, err := coord.Approve(ctx, msg.ID, "", "human"); err != nil {
		t.Fatalf("Approve: %v", err)
	}
	_ = store.Close()

	probeSess := filepath.Join(t.TempDir(), "sess.json")
	probeInbox := filepath.Join(t.TempDir(), "inbox.txt")
	script := `
cat "$SESS_DIR/$GUARD_SESSION_ID.json" > "$PROBE_SESS"
if [ -n "$GUARD_INBOX_PATH" ] && [ -f "$GUARD_INBOX_PATH" ]; then
  cat "$GUARD_INBOX_PATH" > "$PROBE_INBOX"
fi
`
	t.Setenv("SESS_DIR", sessDir)
	t.Setenv("PROBE_SESS", probeSess)
	t.Setenv("PROBE_INBOX", probeInbox)

	var stdout, stderr bytes.Buffer
	l := launcher.New(mgr, &stdout, &stderr)
	code := l.Run(core.ModeDev, ws, []string{"sh", "-c", script})
	if code != 0 {
		t.Fatalf("launcher.Run exit=%d, stderr=%q", code, stderr.String())
	}

	rawSess, err := os.ReadFile(probeSess)
	if err != nil {
		t.Fatalf("ReadFile probeSess: %v", err)
	}
	var sess session.Session
	if err := json.Unmarshal(rawSess, &sess); err != nil {
		t.Fatalf("Unmarshal session json: %v", err)
	}
	if !reflect.DeepEqual(sess.AllowedWritePaths, []string{"internal/a.go"}) {
		t.Errorf("LCH-01 AllowedWritePaths want [internal/a.go], got %v (stdout=%q stderr=%q)", sess.AllowedWritePaths, stdout.String(), stderr.String())
	}

	rawInbox, err := os.ReadFile(probeInbox)
	if err != nil {
		t.Fatalf("LCH-01 expected inbox file to be populated on bootstrap: %v", err)
	}
	if !strings.Contains(string(rawInbox), msg.ID) {
		t.Errorf("LCH-01 bootstrap inbox missing %s:\n%s", msg.ID, string(rawInbox))
	}
}
