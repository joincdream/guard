package setup_test

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"guard/internal/hub/setup"
)

func TestSetup_AG4_MergeWorkspaceHook_StopHookSupport(t *testing.T) {
	t.Run("create_new_includes_pretooluse_and_stop_hooks", func(t *testing.T) {
		ws := t.TempDir()
		res, err := setup.MergeWorkspaceHook(ws, false)
		if err != nil {
			t.Fatalf("MergeWorkspaceHook: %v", err)
		}
		if res.Status != setup.StatusCreated {
			t.Fatalf("Status = %q, want %q", res.Status, setup.StatusCreated)
		}

		hookPath := filepath.Join(ws, ".agents", "hooks.json")
		var root map[string]any
		if err := json.Unmarshal(mustReadBytes(t, hookPath), &root); err != nil {
			t.Fatalf("unmarshal hooks.json: %v", err)
		}
		guardBlock, ok := root["guard"].(map[string]any)
		if !ok {
			t.Fatalf("expected guard object in hooks.json, got %#v", root["guard"])
		}
		preTool, ok := guardBlock["PreToolUse"].([]any)
		if !ok || len(preTool) != 1 {
			t.Fatalf("expected 1 PreToolUse entry, got %#v", guardBlock["PreToolUse"])
		}
		stopList, ok := guardBlock["Stop"].([]any)
		if !ok || len(stopList) != 1 {
			t.Fatalf("expected 1 Stop entry, got %#v", guardBlock["Stop"])
		}
		stopEntry, ok := stopList[0].(map[string]any)
		if !ok {
			t.Fatalf("expected Stop[0] object, got %#v", stopList[0])
		}
		if stopEntry["command"] != "guard hook --event Stop" {
			t.Errorf("Stop command = %#v, want %q", stopEntry["command"], "guard hook --event Stop")
		}
		if stopEntry["timeout"] != float64(5) {
			t.Errorf("Stop timeout = %#v, want 5", stopEntry["timeout"])
		}

		// Idempotent second call returns StatusSkipped.
		res2, err := setup.MergeWorkspaceHook(ws, false)
		if err != nil {
			t.Fatalf("2nd MergeWorkspaceHook: %v", err)
		}
		if res2.Status != setup.StatusSkipped {
			t.Errorf("2nd Status = %q, want %q", res2.Status, setup.StatusSkipped)
		}
	})

	t.Run("upgrade_pretooluse_only_file_adds_stop_without_duplication_and_preserves_other_keys", func(t *testing.T) {
		ws := t.TempDir()
		hookPath := filepath.Join(ws, ".agents", "hooks.json")
		existing := `{
  "obsidian-chatlog": {
    "PostToolUse": [
      {
        "command": "chatlog append"
      }
    ]
  },
  "guard": {
    "PreToolUse": [
      {
        "matcher": "*",
        "hooks": [
          {
            "type": "command",
            "command": "guard hook"
          }
        ]
      }
    ]
  }
}`
		mustWriteFile(t, hookPath, existing)

		res, err := setup.MergeWorkspaceHook(ws, false)
		if err != nil {
			t.Fatalf("MergeWorkspaceHook upgrade: %v", err)
		}
		if res.Status != setup.StatusMerged {
			t.Errorf("Status = %q, want %q", res.Status, setup.StatusMerged)
		}
		if !reflect.DeepEqual(res.PreservedKeys, []string{"obsidian-chatlog"}) {
			t.Errorf("PreservedKeys = %v, want [obsidian-chatlog]", res.PreservedKeys)
		}

		var got map[string]any
		if err := json.Unmarshal(mustReadBytes(t, hookPath), &got); err != nil {
			t.Fatalf("unmarshal upgraded hooks.json: %v", err)
		}
		var orig map[string]any
		_ = json.Unmarshal([]byte(existing), &orig)

		if !reflect.DeepEqual(got["obsidian-chatlog"], orig["obsidian-chatlog"]) {
			t.Errorf("obsidian-chatlog key modified during upgrade")
		}

		guardBlock := got["guard"].(map[string]any)
		preTool := guardBlock["PreToolUse"].([]any)
		if len(preTool) != 1 {
			t.Errorf("expected PreToolUse not duplicated (len=1), got len=%d: %#v", len(preTool), preTool)
		}
		stopList, ok := guardBlock["Stop"].([]any)
		if !ok || len(stopList) != 1 {
			t.Fatalf("expected 1 Stop hook added, got %#v", guardBlock["Stop"])
		}

		// Subsequent merge must skip cleanly.
		res2, err := setup.MergeWorkspaceHook(ws, false)
		if err != nil {
			t.Fatalf("post-upgrade MergeWorkspaceHook: %v", err)
		}
		if res2.Status != setup.StatusSkipped {
			t.Errorf("post-upgrade Status = %q, want %q", res2.Status, setup.StatusSkipped)
		}
	})

	t.Run("stop_command_variants_recognized_as_already_registered", func(t *testing.T) {
		variants := []string{
			`guard hook --event=Stop`,
			`/usr/local/bin/guard hook --event Stop`,
			`/usr/local/bin/guard hook --event=Stop`,
		}
		for _, cmd := range variants {
			t.Run(cmd, func(t *testing.T) {
				ws := t.TempDir()
				hookPath := filepath.Join(ws, ".agents", "hooks.json")
				body := `{
  "guard": {
    "PreToolUse": [{"matcher": "*", "hooks": [{"type": "command", "command": "guard hook"}]}],
    "Stop": [{"type": "command", "command": "` + cmd + `", "timeout": 5}]
  }
}`
				mustWriteFile(t, hookPath, body)
				res, err := setup.MergeWorkspaceHook(ws, false)
				if err != nil {
					t.Fatalf("MergeWorkspaceHook(%s): %v", cmd, err)
				}
				if res.Status != setup.StatusSkipped {
					t.Errorf("MergeWorkspaceHook(%s) Status = %q, want %q", cmd, res.Status, setup.StatusSkipped)
				}
			})
		}
	})

	t.Run("non_array_guard_stop_returns_ErrInvalidHooksJSON", func(t *testing.T) {
		ws := t.TempDir()
		hookPath := filepath.Join(ws, ".agents", "hooks.json")
		body := `{
  "guard": {
    "PreToolUse": [{"matcher": "*", "hooks": [{"type": "command", "command": "guard hook"}]}],
    "Stop": {"type": "command", "command": "guard hook --event Stop"}
  }
}`
		mustWriteFile(t, hookPath, body)

		_, err := setup.MergeWorkspaceHook(ws, false)
		if !errors.Is(err, setup.ErrInvalidHooksJSON) {
			t.Errorf("expected ErrInvalidHooksJSON for non-array guard.Stop, got %v", err)
		}
		if string(mustReadBytes(t, hookPath)) != body {
			t.Errorf("invalid hooks.json was unexpectedly modified")
		}
	})
}

func TestSetup_AG4_RunDoctor_DOC002_MissingStopHookWarnAndFix(t *testing.T) {
	isolateSetupEnv(t)
	ws, sessMgr := newHealthyWorkspace(t)
	hookPath := filepath.Join(ws, ".agents", "hooks.json")

	// Overwrite hooks.json with PreToolUse only + preserved third-party key.
	preToolOnly := `{
  "obsidian-chatlog": {"enabled": true},
  "guard": {
    "PreToolUse": [
      {
        "matcher": "*",
        "hooks": [
          {
            "type": "command",
            "command": "guard hook"
          }
        ]
      }
    ]
  }
}`
	mustWriteFile(t, hookPath, preToolOnly)

	// 1. Without --fix: DOC-002 reports WARN (fixable) and exit code 0.
	rep1 := setup.RunDoctor(setup.DoctorOptions{
		WorkspaceRoot: ws,
		SessionMgr:    sessMgr,
		Fix:           false,
		LookPath:      okLookPath,
	})
	c1 := findCheck(t, rep1, setup.CodeHooksJSON)
	if c1.Severity != setup.SeverityWarn || !c1.Fixable || c1.Fixed {
		t.Errorf("before fix DOC-002 = %+v, want WARN & Fixable=true & Fixed=false", c1)
	}
	if rep1.ExitCode() != 0 {
		t.Errorf("WARN should not fail exit code: got %d", rep1.ExitCode())
	}

	// 2. With --fix: DOC-002 upgrades hooks.json with Stop hook without duplicating PreToolUse.
	rep2 := setup.RunDoctor(setup.DoctorOptions{
		WorkspaceRoot: ws,
		SessionMgr:    sessMgr,
		Fix:           true,
		LookPath:      okLookPath,
	})
	c2 := findCheck(t, rep2, setup.CodeHooksJSON)
	if c2.Severity != setup.SeverityFixed || !c2.Fixed || rep2.ExitCode() != 0 {
		t.Errorf("after fix DOC-002 = %+v (exit=%d), want FIXED", c2, rep2.ExitCode())
	}

	raw := string(mustReadBytes(t, hookPath))
	if !strings.Contains(raw, "guard hook --event Stop") {
		t.Errorf("upgraded hooks.json missing Stop hook:\n%s", raw)
	}
	if !strings.Contains(raw, "obsidian-chatlog") {
		t.Errorf("upgraded hooks.json lost obsidian-chatlog key:\n%s", raw)
	}

	// 3. Re-check without --fix: DOC-002 is now OK.
	rep3 := setup.RunDoctor(setup.DoctorOptions{
		WorkspaceRoot: ws,
		SessionMgr:    sessMgr,
		Fix:           false,
		LookPath:      okLookPath,
	})
	if c3 := findCheck(t, rep3, setup.CodeHooksJSON); c3.Severity != setup.SeverityOK {
		t.Errorf("re-check DOC-002 = %+v, want OK", c3)
	}
}
