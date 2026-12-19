package session

import (
	"testing"
	"time"
)

func TestAG11_SetPausedAndAppendEventDedup(t *testing.T) {
	mgr := NewManager(t.TempDir())
	if err := mgr.Create(&Session{
		ID:        "sess-pause-1",
		Mode:      "DEV",
		Workspace: "/tmp/ws",
	}); err != nil {
		t.Fatalf("Create: %v", err)
	}

	// Pause
	sess, err := mgr.SetPaused("sess-pause-1", true, "  emergency stop  ")
	if err != nil {
		t.Fatalf("SetPaused(true): %v", err)
	}
	if !sess.Paused || sess.PauseReason != "emergency stop" || sess.PausedAt.IsZero() {
		t.Fatalf("unexpected paused session: %+v", sess)
	}

	// Consecutive session-paused events do not increment ViolationCount and are merged
	for i := 0; i < 3; i++ {
		if _, err := mgr.AppendEvent("sess-pause-1", Event{
			Timestamp: time.Now(),
			Decision:  "deny",
			Tool:      "write_file",
			Target:    "foo.go",
			RuleName:  "session-paused",
			Reason:    "paused",
		}); err != nil {
			t.Fatalf("AppendEvent %d: %v", i, err)
		}
	}
	afterEvents, err := mgr.Get("sess-pause-1")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if afterEvents.ViolationCount != 0 {
		t.Errorf("expected ViolationCount=0 for session-paused events, got %d", afterEvents.ViolationCount)
	}
	if len(afterEvents.Events) != 1 {
		t.Errorf("expected consecutive session-paused events to merge to 1, got %d", len(afterEvents.Events))
	}

	// Resume
	resumed, err := mgr.SetPaused("sess-pause-1", false, "")
	if err != nil {
		t.Fatalf("SetPaused(false): %v", err)
	}
	if resumed.Paused || resumed.PauseReason != "" || !resumed.PausedAt.IsZero() {
		t.Fatalf("expected cleared pause state, got %+v", resumed)
	}
}

func TestAG11_SetManualScopeLockAndUnlock(t *testing.T) {
	mgr := NewManager(t.TempDir())
	ws := "/tmp/ws-scope"
	if err := mgr.Create(&Session{
		ID:        "sess-scope-1",
		Mode:      "DEV",
		Workspace: ws,
	}); err != nil {
		t.Fatalf("Create: %v", err)
	}

	// Lock manual scope (trims whitespace, ignores blank entries)
	locked, err := mgr.SetManualScope("sess-scope-1", []string{"internal/hub/**", "  internal/core/evaluator.go  ", "   "})
	if err != nil {
		t.Fatalf("SetManualScope(lock): %v", err)
	}
	if !locked.ManualScopeLock || len(locked.AllowedWritePaths) != 2 {
		t.Fatalf("unexpected manual scope lock state: %+v", locked)
	}
	if locked.AllowedWritePaths[1] != "internal/core/evaluator.go" {
		t.Fatalf("expected trimmed path, got %q", locked.AllowedWritePaths[1])
	}

	// Blank-only slice unlocks manual scope
	unlockedBlank, err := mgr.SetManualScope("sess-scope-1", []string{"", "   "})
	if err != nil {
		t.Fatalf("SetManualScope(blank): %v", err)
	}
	if unlockedBlank.ManualScopeLock || len(unlockedBlank.AllowedWritePaths) != 0 {
		t.Fatalf("expected blank-only SetManualScope to unlock, got %+v", unlockedBlank)
	}

	// Re-lock then unlock with nil slice
	if _, err := mgr.SetManualScope("sess-scope-1", []string{"internal/hub/**"}); err != nil {
		t.Fatalf("SetManualScope(relock): %v", err)
	}
	unlocked, err := mgr.SetManualScope("sess-scope-1", nil)
	if err != nil {
		t.Fatalf("SetManualScope(unlock): %v", err)
	}
	if unlocked.ManualScopeLock || len(unlocked.AllowedWritePaths) != 0 {
		t.Fatalf("expected unlocked empty scope, got %+v", unlocked)
	}
}
