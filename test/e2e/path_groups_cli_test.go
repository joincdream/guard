package e2e_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestP1_E2E_GuardStatusAndDoctorReportGroupConfigErrors(t *testing.T) {
	t.Run("unknown_group_causes_status_and_doctor_exit_1", func(t *testing.T) {
		env := newIsolatedCLIEnv(t)
		badPolicy := `version: "1.0"
rules:
  - name: broken-group-ref
    mode: DEV
    type: write
    patterns:
      - "@unknown_group"
    message: "blocked"
`
		if err := os.WriteFile(filepath.Join(env.ws, "guard-policy.yaml"), []byte(badPolicy), 0o644); err != nil {
			t.Fatalf("WriteFile guard-policy.yaml: %v", err)
		}

		// guard status must exit 1 and print error details to stderr
		code, stdout, stderr := env.run("", withBinInPath(env.bin), "status")
		if code != 1 {
			t.Errorf("guard status exit = %d, want 1 (stdout=%s, stderr=%s)", code, stdout, stderr)
		}
		if !strings.Contains(stderr, "unknown_group") && !strings.Contains(stderr, "unknown pattern group") {
			t.Errorf("guard status stderr missing group error detail:\nstderr=%s\nstdout=%s", stderr, stdout)
		}

		// guard doctor must report error (exit 1)
		docCode, docStdout, docStderr := env.run("", withBinInPath(env.bin), "doctor")
		if docCode != 1 {
			t.Errorf("guard doctor exit = %d, want 1 (stdout=%s, stderr=%s)", docCode, docStdout, docStderr)
		}
		combined := docStdout + "\n" + docStderr
		if !strings.Contains(combined, "unknown_group") && !strings.Contains(combined, "unknown pattern group") {
			t.Errorf("guard doctor output missing group error detail:\n%s", combined)
		}
	})

	t.Run("cyclic_group_causes_status_exit_1", func(t *testing.T) {
		env := newIsolatedCLIEnv(t)
		cyclicPolicy := `version: "1.0"
groups:
  a: ["@b"]
  b: ["@a"]
rules:
  - name: cyclic-ref
    mode: DEV
    type: write
    patterns:
      - "@a"
`
		if err := os.WriteFile(filepath.Join(env.ws, "guard-policy.yaml"), []byte(cyclicPolicy), 0o644); err != nil {
			t.Fatalf("WriteFile guard-policy.yaml: %v", err)
		}

		code, stdout, stderr := env.run("", withBinInPath(env.bin), "status")
		if code != 1 {
			t.Errorf("guard status exit = %d, want 1 (stdout=%s, stderr=%s)", code, stdout, stderr)
		}
		if !strings.Contains(stderr, "cyclic") {
			t.Errorf("guard status stderr missing cycle detail:\nstderr=%s", stderr)
		}
	})

	t.Run("valid_group_policy_status_exit_0", func(t *testing.T) {
		env := newIsolatedCLIEnv(t)
		validPolicy := `version: "1.0"
groups:
  telemetry_root:
    - "src/internal/telemetry/*.go"
rules:
  - name: protect-telemetry
    mode: DEV
    type: write
    patterns:
      - "@telemetry_root"
    message: "telemetry protected"
`
		if err := os.WriteFile(filepath.Join(env.ws, "guard-policy.yaml"), []byte(validPolicy), 0o644); err != nil {
			t.Fatalf("WriteFile guard-policy.yaml: %v", err)
		}

		code, stdout, stderr := env.run("", withBinInPath(env.bin), "status")
		if code != 0 {
			t.Errorf("guard status exit = %d, want 0 (stdout=%s, stderr=%s)", code, stdout, stderr)
		}
	})
}

func TestP0P1_E2E_HookSymlinkPathNormalizationWithPatternGroups(t *testing.T) {
	env := newIsolatedCLIEnv(t)

	realWS, err := filepath.EvalSymlinks(env.ws)
	if err != nil {
		t.Fatalf("EvalSymlinks(env.ws): %v", err)
	}
	linkParent := t.TempDir()
	linkWS := filepath.Join(linkParent, "symlink_ws")
	if err := os.Symlink(realWS, linkWS); err != nil {
		t.Fatalf("Symlink: %v", err)
	}

	// Setup workspace files
	if err := os.MkdirAll(filepath.Join(realWS, "src", "internal", "telemetry", "runtime"), 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	if err := os.WriteFile(filepath.Join(realWS, "src", "internal", "telemetry", "emit.go"), []byte("package telemetry\n"), 0o644); err != nil {
		t.Fatalf("WriteFile emit.go: %v", err)
	}
	if err := os.WriteFile(filepath.Join(realWS, "src", "internal", "telemetry", "runtime", "service.go"), []byte("package runtime\n"), 0o644); err != nil {
		t.Fatalf("WriteFile service.go: %v", err)
	}

	policyYAML := `version: "1.0"
groups:
  telemetry_root:
    - "src/internal/telemetry/*.go"
rules:
  - name: protect-telemetry-write
    mode: DEV
    type: write
    patterns:
      - "@telemetry_root"
    message: "telemetry root write denied"
`
	if err := os.WriteFile(filepath.Join(realWS, "guard-policy.yaml"), []byte(policyYAML), 0o644); err != nil {
		t.Fatalf("WriteFile guard-policy.yaml: %v", err)
	}

	cases := []struct {
		name         string
		targetPath   string
		wantDecision string
	}{
		{
			name:         "symlink_abs_existing_denied",
			targetPath:   filepath.Join(linkWS, "src", "internal", "telemetry", "emit.go"),
			wantDecision: "deny",
		},
		{
			name:         "physical_abs_existing_denied",
			targetPath:   filepath.Join(realWS, "src", "internal", "telemetry", "emit.go"),
			wantDecision: "deny",
		},
		{
			name:         "uncreated_new_file_denied",
			targetPath:   filepath.Join(linkWS, "src", "internal", "telemetry", "brand_new.go"),
			wantDecision: "deny",
		},
		{
			name:         "nested_subdir_allowed",
			targetPath:   filepath.Join(linkWS, "src", "internal", "telemetry", "runtime", "service.go"),
			wantDecision: "allow",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			payloadObj := map[string]any{
				"cwd": linkWS,
				"toolCall": map[string]any{
					"name": "write_file",
					"args": map[string]any{"Path": tc.targetPath},
				},
			}
			raw, err := json.Marshal(payloadObj)
			if err != nil {
				t.Fatalf("Marshal: %v", err)
			}

			code, stdout, stderr := env.run(string(raw), []string{"AGENT_MODE=DEV", "GUARD_LANG=en"}, "hook")
			if code != 0 {
				t.Fatalf("guard hook exit = %d, want 0 (stdout=%s, stderr=%s)", code, stdout, stderr)
			}
			var out struct {
				Decision string `json:"decision"`
				Reason   string `json:"reason"`
			}
			if err := json.Unmarshal([]byte(stdout), &out); err != nil {
				t.Fatalf("unmarshal hook stdout %q: %v", stdout, err)
			}
			if out.Decision != tc.wantDecision {
				t.Errorf("Decision = %q, want %q (reason=%q, stderr=%q)", out.Decision, tc.wantDecision, out.Reason, stderr)
			}
		})
	}
}
