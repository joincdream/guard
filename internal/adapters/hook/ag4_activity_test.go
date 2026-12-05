package hook_test

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"guard/internal/adapters/hook"
	"guard/internal/hub/session"
)

type hookDecisionOut struct {
	Decision string `json:"decision"`
	Reason   string `json:"reason,omitempty"`
}

func TestHandler_AG4_StopEventTransitionsToIdleAndFailOpen(t *testing.T) {
	t.Setenv("GUARD_SESSION_ID", "")
	t.Setenv("AGENT_MODE", "")

	t.Run("stop_transitions_working_session_to_idle", func(t *testing.T) {
		sessDir := t.TempDir()
		mgr := session.NewManager(sessDir)
		ws := t.TempDir()

		if err := mgr.Create(&session.Session{
			ID:        "sess-stop-1",
			Mode:      "DEV",
			PID:       os.Getpid(),
			Workspace: ws,
		}); err != nil {
			t.Fatalf("Create: %v", err)
		}
		if _, err := mgr.SetActivity("sess-stop-1", session.ActivityWorking, "edit_file"); err != nil {
			t.Fatalf("SetActivity(working): %v", err)
		}

		var stdout, stderr bytes.Buffer
		h := hook.NewHandler(mgr, ws, &stdout, &stderr)
		if err := h.HandleEvent("Stop", strings.NewReader(`{"sessionId":"sess-stop-1"}`)); err != nil {
			t.Fatalf("HandleEvent(Stop): %v", err)
		}

		var out hookDecisionOut
		if err := json.Unmarshal(stdout.Bytes(), &out); err != nil {
			t.Fatalf("unmarshal stdout %q: %v", stdout.String(), err)
		}
		if out.Decision != "allow" {
			t.Errorf("expected Stop decision allow, got %+v", out)
		}

		got, err := mgr.Get("sess-stop-1")
		if err != nil {
			t.Fatalf("Get: %v", err)
		}
		if got.ActivityState != session.ActivityIdle {
			t.Errorf("expected ActivityState %q after Stop, got %q", session.ActivityIdle, got.ActivityState)
		}
		if got.CurrentTool != "" {
			t.Errorf("expected CurrentTool cleared after Stop, got %q", got.CurrentTool)
		}
	})

	t.Run("stop_with_empty_workspace_still_transitions_tracked_session", func(t *testing.T) {
		sessDir := t.TempDir()
		mgr := session.NewManager(sessDir)

		if err := mgr.Create(&session.Session{
			ID:        "sess-stop-empty-ws",
			Mode:      "DEV",
			PID:       os.Getpid(),
			Workspace: "",
		}); err != nil {
			t.Fatalf("Create: %v", err)
		}
		if _, err := mgr.SetActivity("sess-stop-empty-ws", session.ActivityWorking, "run_command"); err != nil {
			t.Fatalf("SetActivity(working): %v", err)
		}

		var stdout, stderr bytes.Buffer
		h := hook.NewHandler(mgr, "", &stdout, &stderr)
		if err := h.HandleEvent("Stop", strings.NewReader(`{"sessionId":"sess-stop-empty-ws"}`)); err != nil {
			t.Fatalf("HandleEvent(Stop) with empty workspace: %v", err)
		}

		var out hookDecisionOut
		if err := json.Unmarshal(stdout.Bytes(), &out); err != nil {
			t.Fatalf("unmarshal stdout %q: %v", stdout.String(), err)
		}
		if out.Decision != "allow" {
			t.Errorf("expected allow, got %+v", out)
		}

		got, err := mgr.Get("sess-stop-empty-ws")
		if err != nil {
			t.Fatalf("Get: %v", err)
		}
		if got.ActivityState != session.ActivityIdle || got.CurrentTool != "" {
			t.Errorf("expected idle with empty tool, got state=%q tool=%q", got.ActivityState, got.CurrentTool)
		}
	})

	t.Run("stop_fail_open_on_missing_session_and_invalid_json", func(t *testing.T) {
		sessDir := t.TempDir()
		mgr := session.NewManager(sessDir)

		cases := []struct {
			name    string
			mgr     *session.Manager
			payload string
		}{
			{name: "missing_session", mgr: mgr, payload: `{"sessionId":"does-not-exist"}`},
			{name: "invalid_json", mgr: mgr, payload: `{not-valid-json`},
			{name: "nil_manager", mgr: nil, payload: `{"sessionId":"any"}`},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				var stdout, stderr bytes.Buffer
				h := hook.NewHandler(tc.mgr, "", &stdout, &stderr)
				if err := h.HandleEvent("Stop", strings.NewReader(tc.payload)); err != nil {
					t.Fatalf("HandleEvent(Stop) must fail-open, got err: %v", err)
				}
				var out hookDecisionOut
				if err := json.Unmarshal(stdout.Bytes(), &out); err != nil {
					t.Fatalf("unmarshal stdout %q: %v", stdout.String(), err)
				}
				if out.Decision != "allow" {
					t.Errorf("expected fail-open allow, got %+v", out)
				}
			})
		}
	})
}

func TestHandler_AG4_PreInvocationVsSessionStartWithoutStateDB(t *testing.T) {
	t.Setenv("GUARD_SESSION_ID", "")
	t.Setenv("AGENT_MODE", "")

	// Workspace without .guard/state.db
	ws := t.TempDir()
	sessDir := t.TempDir()
	mgr := session.NewManager(sessDir)

	if err := mgr.Create(&session.Session{
		ID:        "sess-preinv",
		Mode:      "DEV",
		PID:       os.Getpid(),
		Workspace: ws,
	}); err != nil {
		t.Fatalf("Create sess-preinv: %v", err)
	}
	if err := mgr.Create(&session.Session{
		ID:        "sess-start",
		Mode:      "DEV",
		PID:       os.Getpid(),
		Workspace: ws,
	}); err != nil {
		t.Fatalf("Create sess-start: %v", err)
	}

	// PreInvocation must mark session as working even when .guard/state.db does not exist.
	var out1, err1 bytes.Buffer
	h1 := hook.NewHandler(mgr, ws, &out1, &err1)
	if err := h1.HandleEvent("PreInvocation", strings.NewReader(`{"sessionId":"sess-preinv"}`)); err != nil {
		t.Fatalf("HandleEvent(PreInvocation): %v", err)
	}
	gotPreInv, err := mgr.Get("sess-preinv")
	if err != nil {
		t.Fatalf("Get sess-preinv: %v", err)
	}
	if gotPreInv.ActivityState != session.ActivityWorking {
		t.Errorf("PreInvocation without state.db: expected %q, got %q", session.ActivityWorking, gotPreInv.ActivityState)
	}
	if gotPreInv.CurrentTool != "" {
		t.Errorf("PreInvocation: expected empty CurrentTool, got %q", gotPreInv.CurrentTool)
	}

	// SessionStart must keep session in idle state.
	var out2, err2 bytes.Buffer
	h2 := hook.NewHandler(mgr, ws, &out2, &err2)
	if err := h2.HandleEvent("SessionStart", strings.NewReader(`{"sessionId":"sess-start"}`)); err != nil {
		t.Fatalf("HandleEvent(SessionStart): %v", err)
	}
	gotStart, err := mgr.Get("sess-start")
	if err != nil {
		t.Fatalf("Get sess-start: %v", err)
	}
	if gotStart.ActivityState != session.ActivityIdle {
		t.Errorf("SessionStart: expected %q preserved, got %q", session.ActivityIdle, gotStart.ActivityState)
	}
}

func TestHandler_AG4_PreToolUseSetsWorkingAndCurrentTool(t *testing.T) {
	t.Setenv("GUARD_SESSION_ID", "")
	t.Setenv("AGENT_MODE", "")

	ws := t.TempDir()
	sessDir := t.TempDir()
	mgr := session.NewManager(sessDir)

	if err := mgr.Create(&session.Session{
		ID:        "sess-pretool",
		Mode:      "ALL",
		PID:       os.Getpid(),
		Workspace: ws,
	}); err != nil {
		t.Fatalf("Create: %v", err)
	}

	var stdout, stderr bytes.Buffer
	h := hook.NewHandler(mgr, ws, &stdout, &stderr)
	payload := `{"sessionId":"sess-pretool","tool_name":"read_file","tool_args":{"Path":"README.md"}}`
	if err := h.HandleEvent("PreToolUse", strings.NewReader(payload)); err != nil {
		t.Fatalf("HandleEvent(PreToolUse): %v", err)
	}

	got, err := mgr.Get("sess-pretool")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.ActivityState != session.ActivityWorking {
		t.Errorf("expected ActivityState %q after PreToolUse, got %q", session.ActivityWorking, got.ActivityState)
	}
	if got.CurrentTool != "read_file" {
		t.Errorf("expected CurrentTool %q after PreToolUse, got %q", "read_file", got.CurrentTool)
	}
}
