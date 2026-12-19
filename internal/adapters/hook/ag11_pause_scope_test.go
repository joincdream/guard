package hook

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"guard/internal/hub/session"
)

func TestAG11_HookPauseAndScopeLock(t *testing.T) {
	t.Setenv("GUARD_SESSION_ID", "")
	t.Setenv("AGENT_MODE", "")

	sessDir := t.TempDir()
	ws := t.TempDir()
	mgr := session.NewManager(sessDir)

	if err := mgr.Create(&session.Session{
		ID:        "sess-ag11-hook",
		Mode:      "ALL",
		PID:       0,
		Workspace: ws,
	}); err != nil {
		t.Fatalf("Create session: %v", err)
	}

	// 1. Pause session -> even ALL mode is immediately denied without incrementing ViolationCount
	if _, err := mgr.SetPaused("sess-ag11-hook", true, "manual pause"); err != nil {
		t.Fatalf("SetPaused(true): %v", err)
	}

	for i := 0; i < 2; i++ {
		var stdout, stderr bytes.Buffer
		h := NewHandler(mgr, ws, &stdout, &stderr)
		payload := `{"sessionId":"sess-ag11-hook","tool_name":"read_file","tool_args":{"Path":"README.md"}}`
		if err := h.Handle(strings.NewReader(payload)); err != nil {
			t.Fatalf("Handle paused %d: %v", i, err)
		}
		var out Output
		if err := json.Unmarshal(stdout.Bytes(), &out); err != nil {
			t.Fatalf("unmarshal stdout: %v", err)
		}
		if out.Decision != "deny" || !strings.Contains(out.Reason, "[GUARD PAUSED]") {
			t.Fatalf("expected [GUARD PAUSED] deny, got %+v", out)
		}
	}

	sess, err := mgr.Get("sess-ag11-hook")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if sess.ViolationCount != 0 {
		t.Errorf("expected ViolationCount=0 while paused, got %d", sess.ViolationCount)
	}
	if len(sess.Events) != 1 || sess.Events[0].RuleName != "session-paused" {
		t.Errorf("expected 1 merged session-paused event, got %+v", sess.Events)
	}

	// 2. Resume + SetManualScope -> allowed path succeeds, out-of-scope write is denied
	if _, err := mgr.SetPaused("sess-ag11-hook", false, ""); err != nil {
		t.Fatalf("SetPaused(false): %v", err)
	}
	if _, err := mgr.SetManualScope("sess-ag11-hook", []string{"internal/hub/**"}); err != nil {
		t.Fatalf("SetManualScope: %v", err)
	}

	{
		var stdout, stderr bytes.Buffer
		h := NewHandler(mgr, ws, &stdout, &stderr)
		payload := `{"sessionId":"sess-ag11-hook","tool_name":"write_file","tool_args":{"Path":"internal/hub/ok.go"}}`
		if err := h.Handle(strings.NewReader(payload)); err != nil {
			t.Fatalf("Handle allowed write: %v", err)
		}
		var out Output
		if err := json.Unmarshal(stdout.Bytes(), &out); err != nil {
			t.Fatalf("unmarshal stdout: %v", err)
		}
		if out.Decision != "allow" {
			t.Fatalf("expected allow for in-scope write after resume, got %+v", out)
		}
	}

	{
		var stdout, stderr bytes.Buffer
		h := NewHandler(mgr, ws, &stdout, &stderr)
		payload := `{"sessionId":"sess-ag11-hook","tool_name":"edit_file","tool_args":{"Path":"web/src/App.vue"}}`
		if err := h.Handle(strings.NewReader(payload)); err != nil {
			t.Fatalf("Handle out-of-scope edit: %v", err)
		}
		var out Output
		if err := json.Unmarshal(stdout.Bytes(), &out); err != nil {
			t.Fatalf("unmarshal stdout: %v", err)
		}
		if out.Decision != "deny" || !strings.Contains(out.Reason, "[SCOPE LOCK]") {
			t.Fatalf("expected [SCOPE LOCK] deny for out-of-scope edit, got %+v", out)
		}
		afterDeny, err := mgr.Get("sess-ag11-hook")
		if err != nil {
			t.Fatalf("Get after scope-lock deny: %v", err)
		}
		if len(afterDeny.Events) == 0 {
			t.Fatalf("expected recorded event after scope-lock deny")
		}
		lastEv := afterDeny.Events[len(afterDeny.Events)-1]
		if lastEv.Decision != "deny" || lastEv.RuleName != "session-scope-lock" {
			t.Fatalf("expected latest event to be deny/session-scope-lock, got %+v", lastEv)
		}
	}
}
