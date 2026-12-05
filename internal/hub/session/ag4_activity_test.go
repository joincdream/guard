package session

import (
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestManager_ActivityLifecycleAndIdempotency(t *testing.T) {
	dir := t.TempDir()
	mgr := NewManager(dir)

	// 1. Create() initializes empty ActivityState to ActivityIdle.
	if err := mgr.Create(&Session{
		ID:        "sess-act-1",
		Mode:      "DEV",
		PID:       os.Getpid(),
		Workspace: "/repo",
	}); err != nil {
		t.Fatalf("Create failed: %v", err)
	}

	got, err := mgr.Get("sess-act-1")
	if err != nil {
		t.Fatalf("Get failed: %v", err)
	}
	if got.ActivityState != ActivityIdle {
		t.Errorf("expected initial ActivityState %q, got %q", ActivityIdle, got.ActivityState)
	}
	if got.CurrentTool != "" {
		t.Errorf("expected empty initial CurrentTool, got %q", got.CurrentTool)
	}

	// 2. AppendEvent atomically transitions to ActivityWorking and records CurrentTool & LastActivityAt.
	evTime := time.Now().UTC().Truncate(time.Millisecond)
	updated, err := mgr.AppendEvent("sess-act-1", Event{
		Timestamp:  evTime,
		ToolCallID: "call-001",
		Decision:   "allow",
		Tool:       "edit_file",
		Target:     "internal/foo.go",
	})
	if err != nil {
		t.Fatalf("AppendEvent failed: %v", err)
	}
	if updated.ActivityState != ActivityWorking {
		t.Errorf("expected ActivityState %q after AppendEvent, got %q", ActivityWorking, updated.ActivityState)
	}
	if updated.CurrentTool != "edit_file" {
		t.Errorf("expected CurrentTool %q, got %q", "edit_file", updated.CurrentTool)
	}
	if !updated.LastActivityAt.Equal(evTime) {
		t.Errorf("expected LastActivityAt %v, got %v", evTime, updated.LastActivityAt)
	}
	if len(updated.Events) != 1 {
		t.Fatalf("expected 1 event, got %d", len(updated.Events))
	}

	// 3. Duplicate ToolCallID is idempotent and does not corrupt ActivityState or CurrentTool.
	dup, err := mgr.AppendEvent("sess-act-1", Event{
		Timestamp:  evTime.Add(5 * time.Second),
		ToolCallID: "call-001",
		Decision:   "allow",
		Tool:       "read_file",
		Target:     "internal/bar.go",
	})
	if err != nil {
		t.Fatalf("duplicate AppendEvent failed: %v", err)
	}
	if len(dup.Events) != 1 {
		t.Errorf("expected idempotent duplicate to keep 1 event, got %d", len(dup.Events))
	}
	if dup.ActivityState != ActivityWorking {
		t.Errorf("expected ActivityState %q preserved on duplicate, got %q", ActivityWorking, dup.ActivityState)
	}
	if dup.CurrentTool != "edit_file" {
		t.Errorf("expected CurrentTool %q preserved on duplicate, got %q", "edit_file", dup.CurrentTool)
	}

	// 4. SetActivity(ActivityIdle, ...) clears CurrentTool even if a tool string is passed.
	idleSess, err := mgr.SetActivity("sess-act-1", ActivityIdle, "should-be-cleared")
	if err != nil {
		t.Fatalf("SetActivity(idle) failed: %v", err)
	}
	if idleSess.ActivityState != ActivityIdle {
		t.Errorf("expected ActivityState %q, got %q", ActivityIdle, idleSess.ActivityState)
	}
	if idleSess.CurrentTool != "" {
		t.Errorf("expected CurrentTool cleared on idle transition, got %q", idleSess.CurrentTool)
	}
	if idleSess.LastActivityAt.IsZero() {
		t.Errorf("expected non-zero LastActivityAt after SetActivity")
	}

	// 5. SetActivity(ActivityWorking, "wakeup") transitions back to working.
	wakeSess, err := mgr.SetActivity("sess-act-1", ActivityWorking, "wakeup")
	if err != nil {
		t.Fatalf("SetActivity(working, wakeup) failed: %v", err)
	}
	if wakeSess.ActivityState != ActivityWorking || wakeSess.CurrentTool != "wakeup" {
		t.Errorf("expected working/wakeup, got %q/%q", wakeSess.ActivityState, wakeSess.CurrentTool)
	}

	// 6. SetActivity on non-existent session returns an error.
	if _, err := mgr.SetActivity("non-existent-session", ActivityIdle, ""); err == nil {
		t.Errorf("expected error for SetActivity on missing session, got nil")
	}
}

func TestManager_SetActivityAndAppendEvent_Concurrency(t *testing.T) {
	dir := t.TempDir()
	mgr := NewManager(dir)

	if err := mgr.Create(&Session{
		ID:        "sess-race",
		Mode:      "DEV",
		PID:       os.Getpid(),
		Workspace: "/repo",
	}); err != nil {
		t.Fatalf("Create failed: %v", err)
	}

	const workers = 8
	const iters = 15

	var wg sync.WaitGroup
	errCh := make(chan error, workers*iters)

	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(workerID int) {
			defer wg.Done()
			for i := 0; i < iters; i++ {
				if (workerID+i)%2 == 0 {
					_, err := mgr.AppendEvent("sess-race", Event{
						ToolCallID: fmt.Sprintf("w%d-i%d", workerID, i),
						Decision:   "allow",
						Tool:       fmt.Sprintf("tool_%d", workerID),
						Target:     fmt.Sprintf("file_%d.go", i),
					})
					if err != nil {
						errCh <- fmt.Errorf("AppendEvent w=%d i=%d: %w", workerID, i, err)
					}
				} else {
					state := ActivityIdle
					tool := ""
					if i%3 == 0 {
						state = ActivityWorking
						tool = "wakeup"
					}
					_, err := mgr.SetActivity("sess-race", state, tool)
					if err != nil {
						errCh <- fmt.Errorf("SetActivity w=%d i=%d: %w", workerID, i, err)
					}
				}
			}
		}(w)
	}

	wg.Wait()
	close(errCh)

	for err := range errCh {
		t.Errorf("concurrent mutation failed: %v", err)
	}

	// Final session JSON must be readable, valid, and consistent.
	finalSess, err := mgr.Get("sess-race")
	if err != nil {
		t.Fatalf("Get after concurrent mutations failed: %v", err)
	}
	if finalSess.ActivityState != ActivityIdle && finalSess.ActivityState != ActivityWorking {
		t.Errorf("unexpected final ActivityState: %q", finalSess.ActivityState)
	}
	if finalSess.ActivityState == ActivityIdle && finalSess.CurrentTool != "" {
		t.Errorf("invariant violated: idle session has non-empty CurrentTool %q", finalSess.CurrentTool)
	}
	if len(finalSess.Events) > MaxEvents {
		t.Errorf("events exceeded MaxEvents (%d): got %d", MaxEvents, len(finalSess.Events))
	}

	// Ensure no leftover .tmp files exist.
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir failed: %v", err)
	}
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".tmp") {
			t.Errorf("leftover temp file after concurrent writes: %s", e.Name())
		}
	}
}
