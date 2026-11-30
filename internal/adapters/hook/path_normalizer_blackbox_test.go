package hook_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"guard/internal/adapters/hook"
	"guard/internal/core"
	"guard/internal/hub/session"
)

func setupSymlinkWorkspace(t *testing.T) (realWS, linkWS, outsideDir string) {
	t.Helper()
	base := t.TempDir()
	// Resolve base itself in case OS temp dir is a symlink (e.g., /var -> /private/var)
	realBase, err := filepath.EvalSymlinks(base)
	if err != nil {
		t.Fatalf("EvalSymlinks(base): %v", err)
	}
	realWS = filepath.Join(realBase, "real_ws")
	linkWS = filepath.Join(realBase, "link_ws")
	outsideDir = filepath.Join(realBase, "outside")

	for _, dir := range []string{
		filepath.Join(realWS, "src", "internal", "telemetry", "runtime"),
		outsideDir,
	} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("MkdirAll(%s): %v", dir, err)
		}
	}
	if err := os.WriteFile(filepath.Join(realWS, "src", "internal", "telemetry", "emit.go"), []byte("package telemetry\n"), 0o644); err != nil {
		t.Fatalf("WriteFile emit.go: %v", err)
	}
	if err := os.WriteFile(filepath.Join(realWS, "src", "internal", "telemetry", "runtime", "service.go"), []byte("package runtime\n"), 0o644); err != nil {
		t.Fatalf("WriteFile service.go: %v", err)
	}
	if err := os.WriteFile(filepath.Join(outsideDir, "outside.go"), []byte("package outside\n"), 0o644); err != nil {
		t.Fatalf("WriteFile outside.go: %v", err)
	}
	if err := os.Symlink(realWS, linkWS); err != nil {
		t.Fatalf("Symlink(%s -> %s): %v", linkWS, realWS, err)
	}
	return realWS, linkWS, outsideDir
}

func TestP0_FSPathNormalizer_SymlinksNewFilesAndBoundaries(t *testing.T) {
	realWS, linkWS, outsideDir := setupSymlinkWorkspace(t)

	// Sibling directory with shared prefix (e.g. real_ws2) to test prefix-collision attacks
	siblingWS := realWS + "2"
	if err := os.MkdirAll(filepath.Join(siblingWS, "src"), 0o755); err != nil {
		t.Fatalf("MkdirAll siblingWS: %v", err)
	}
	siblingFile := filepath.Join(siblingWS, "src", "leak.go")
	if err := os.WriteFile(siblingFile, []byte("package src\n"), 0o644); err != nil {
		t.Fatalf("WriteFile siblingFile: %v", err)
	}

	// File starting with ".." inside workspace root: ..foo.go (must NOT be misclassified as outside!)
	dotDotFile := filepath.Join(realWS, "..foo.go")
	if err := os.WriteFile(dotDotFile, []byte("package root\n"), 0o644); err != nil {
		t.Fatalf("WriteFile ..foo.go: %v", err)
	}

	// Symlink inside workspace pointing to telemetry dir
	innerLink := filepath.Join(realWS, "telemetry_link")
	if err := os.Symlink(filepath.Join(realWS, "src", "internal", "telemetry"), innerLink); err != nil {
		t.Fatalf("Symlink innerLink: %v", err)
	}

	// Symlink inside workspace escaping to outsideDir
	escapeLink := filepath.Join(realWS, "escape_link")
	if err := os.Symlink(outsideDir, escapeLink); err != nil {
		t.Fatalf("Symlink escapeLink: %v", err)
	}

	// Dangling symlink inside workspace
	danglingLink := filepath.Join(realWS, "dangling_link")
	if err := os.Symlink(filepath.Join(realWS, "src", "internal", "telemetry", "nonexistent_target.go"), danglingLink); err != nil {
		t.Fatalf("Symlink danglingLink: %v", err)
	}

	// Test both when normalizer is constructed with linkWS and with realWS
	for _, rootCase := range []struct {
		name string
		root string
	}{
		{name: "root_is_symlink", root: linkWS},
		{name: "root_is_real", root: realWS},
	} {
		t.Run(rootCase.name, func(t *testing.T) {
			n := hook.NewFSPathNormalizer(rootCase.root)

			tests := []struct {
				name            string
				input           string
				wantInWorkspace bool
				wantRel         string
				wantTarget      string
			}{
				{
					name:            "relative_existing",
					input:           "src/internal/telemetry/emit.go",
					wantInWorkspace: true,
					wantRel:         "src/internal/telemetry/emit.go",
					wantTarget:      "src/internal/telemetry/emit.go",
				},
				{
					name:            "relative_with_dot_and_dotdot",
					input:           "./src/internal/./telemetry/../telemetry/emit.go",
					wantInWorkspace: true,
					wantRel:         "src/internal/telemetry/emit.go",
					wantTarget:      "src/internal/telemetry/emit.go",
				},
				{
					name:            "symlink_abs_existing",
					input:           filepath.Join(linkWS, "src", "internal", "telemetry", "emit.go"),
					wantInWorkspace: true,
					wantRel:         "src/internal/telemetry/emit.go",
					wantTarget:      "src/internal/telemetry/emit.go",
				},
				{
					name:            "physical_abs_existing",
					input:           filepath.Join(realWS, "src", "internal", "telemetry", "emit.go"),
					wantInWorkspace: true,
					wantRel:         "src/internal/telemetry/emit.go",
					wantTarget:      "src/internal/telemetry/emit.go",
				},
				{
					name:            "uncreated_new_file_under_symlink",
					input:           filepath.Join(linkWS, "src", "internal", "telemetry", "new_file.go"),
					wantInWorkspace: true,
					wantRel:         "src/internal/telemetry/new_file.go",
					wantTarget:      "src/internal/telemetry/new_file.go",
				},
				{
					name:            "uncreated_nested_dirs_and_file",
					input:           filepath.Join(linkWS, "src", "internal", "telemetry", "sub1", "sub2", "deep.go"),
					wantInWorkspace: true,
					wantRel:         "src/internal/telemetry/sub1/sub2/deep.go",
					wantTarget:      "src/internal/telemetry/sub1/sub2/deep.go",
				},
				{
					name:            "inner_symlink_resolves_to_canonical_relative",
					input:           filepath.Join(linkWS, "telemetry_link", "emit.go"),
					wantInWorkspace: true,
					wantRel:         "src/internal/telemetry/emit.go",
					wantTarget:      "src/internal/telemetry/emit.go",
				},
				{
					name:            "dotdot_prefixed_filename_inside_workspace",
					input:           dotDotFile,
					wantInWorkspace: true,
					wantRel:         "..foo.go",
					wantTarget:      "..foo.go",
				},
				{
					name:            "dotdot_prefixed_relative_filename",
					input:           "..foo.go",
					wantInWorkspace: true,
					wantRel:         "..foo.go",
					wantTarget:      "..foo.go",
				},
				{
					name:            "outside_workspace_absolute",
					input:           filepath.Join(outsideDir, "outside.go"),
					wantInWorkspace: false,
					wantRel:         "",
					wantTarget:      filepath.ToSlash(filepath.Join(outsideDir, "outside.go")),
				},
				{
					name:            "outside_workspace_via_dotdot",
					input:           filepath.Join(linkWS, "..", "outside", "outside.go"),
					wantInWorkspace: false,
					wantRel:         "",
					wantTarget:      filepath.ToSlash(filepath.Join(outsideDir, "outside.go")),
				},
				{
					name:            "sibling_prefix_collision_is_outside",
					input:           siblingFile,
					wantInWorkspace: false,
					wantRel:         "",
					wantTarget:      filepath.ToSlash(siblingFile),
				},
				{
					name:            "symlink_escape_to_outside_is_outside",
					input:           filepath.Join(linkWS, "escape_link", "outside.go"),
					wantInWorkspace: false,
					wantRel:         "",
					wantTarget:      filepath.ToSlash(filepath.Join(outsideDir, "outside.go")),
				},
				{
					name:            "unicode_and_spaces_uncreated",
					input:           filepath.Join(linkWS, "src", "internal", "telemetry", "한글 file.go"),
					wantInWorkspace: true,
					wantRel:         "src/internal/telemetry/한글 file.go",
					wantTarget:      "src/internal/telemetry/한글 file.go",
				},
			}

			for _, tc := range tests {
				t.Run(tc.name, func(t *testing.T) {
					got := n.Normalize(tc.input)
					if got.Raw != tc.input {
						t.Errorf("Raw = %q, want %q", got.Raw, tc.input)
					}
					if got.InWorkspace != tc.wantInWorkspace {
						t.Errorf("InWorkspace = %v, want %v (got=%+v)", got.InWorkspace, tc.wantInWorkspace, got)
					}
					if got.Relative != tc.wantRel {
						t.Errorf("Relative = %q, want %q (got=%+v)", got.Relative, tc.wantRel, got)
					}
					if got.MatchTarget() != tc.wantTarget {
						t.Errorf("MatchTarget() = %q, want %q (got=%+v)", got.MatchTarget(), tc.wantTarget, got)
					}
				})
			}

			// Edge cases that must not panic
			t.Run("empty_and_whitespace_no_panic", func(t *testing.T) {
				for _, in := range []string{"", "   ", ".", rootCase.root, danglingLink} {
					_ = n.Normalize(in)
				}
			})
		})
	}
}

func TestP0_HookHandler_SymlinkWorkspaceNormalizationAndAuditPreservation(t *testing.T) {
	realWS, linkWS, outsideDir := setupSymlinkWorkspace(t)

	policyYAML := `version: "1.0"
rules:
  - name: deny-telemetry-root-write
    mode: DEV
    type: write
    patterns:
      - "src/internal/telemetry/*.go"
    message: "telemetry root write denied"
  - name: deny-telemetry-root-read
    mode: DEV
    type: read
    patterns:
      - "src/internal/telemetry/*.go"
    message: "telemetry root read denied"
`
	if err := os.WriteFile(filepath.Join(realWS, "guard-policy.yaml"), []byte(policyYAML), 0o644); err != nil {
		t.Fatalf("WriteFile guard-policy.yaml: %v", err)
	}

	tests := []struct {
		name           string
		toolName       string
		args           map[string]any
		payloadCWD     string
		handlerWS      string
		wantDecision   string
		wantRawTarget  string
	}{
		{
			name:          "relative_path_deny",
			toolName:      "write_file",
			args:          map[string]any{"Path": "src/internal/telemetry/emit.go"},
			handlerWS:     linkWS,
			wantDecision:  "deny",
			wantRawTarget: "src/internal/telemetry/emit.go",
		},
		{
			name:          "symlink_abs_path_deny_preserves_raw_audit_target",
			toolName:      "write_file",
			args:          map[string]any{"Path": filepath.Join(linkWS, "src", "internal", "telemetry", "emit.go")},
			handlerWS:     linkWS,
			wantDecision:  "deny",
			wantRawTarget: filepath.Join(linkWS, "src", "internal", "telemetry", "emit.go"),
		},
		{
			name:          "physical_abs_path_deny_when_handler_uses_symlink_ws",
			toolName:      "write_file",
			args:          map[string]any{"Path": filepath.Join(realWS, "src", "internal", "telemetry", "emit.go")},
			handlerWS:     linkWS,
			wantDecision:  "deny",
			wantRawTarget: filepath.Join(realWS, "src", "internal", "telemetry", "emit.go"),
		},
		{
			name:          "uncreated_new_file_write_deny",
			toolName:      "write_file",
			args:          map[string]any{"Path": filepath.Join(linkWS, "src", "internal", "telemetry", "new_file.go")},
			handlerWS:     linkWS,
			wantDecision:  "deny",
			wantRawTarget: filepath.Join(linkWS, "src", "internal", "telemetry", "new_file.go"),
		},
		{
			name:         "subdir_runtime_service_allowed_single_star",
			toolName:     "write_file",
			args:         map[string]any{"Path": filepath.Join(linkWS, "src", "internal", "telemetry", "runtime", "service.go")},
			handlerWS:    linkWS,
			wantDecision: "allow",
		},
		{
			name:         "outside_workspace_allowed",
			toolName:     "write_file",
			args:         map[string]any{"Path": filepath.Join(outsideDir, "outside.go")},
			handlerWS:    linkWS,
			wantDecision: "allow",
		},
		{
			name:          "run_command_cat_symlink_abs_deny",
			toolName:      "run_command",
			args:          map[string]any{"CommandLine": "cat " + filepath.Join(linkWS, "src", "internal", "telemetry", "emit.go")},
			handlerWS:     linkWS,
			wantDecision:  "deny",
			wantRawTarget: "cat " + filepath.Join(linkWS, "src", "internal", "telemetry", "emit.go"),
		},
		{
			name:          "run_command_echo_redirect_physical_abs_deny",
			toolName:      "run_command",
			args:          map[string]any{"CommandLine": "echo x > " + filepath.Join(realWS, "src", "internal", "telemetry", "emit.go")},
			handlerWS:     linkWS,
			wantDecision:  "deny",
			wantRawTarget: "echo x > " + filepath.Join(realWS, "src", "internal", "telemetry", "emit.go"),
		},
		{
			name:          "payload_cwd_overrides_handler_workspace_root",
			toolName:      "write_file",
			args:          map[string]any{"Path": filepath.Join(realWS, "src", "internal", "telemetry", "emit.go")},
			payloadCWD:    linkWS,
			handlerWS:     t.TempDir(), // unrelated directory
			wantDecision:  "deny",
			wantRawTarget: filepath.Join(realWS, "src", "internal", "telemetry", "emit.go"),
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			isolateHookEnv(t)

			mgr := session.NewManager(t.TempDir())
			if err := mgr.Create(&session.Session{
				ID:        "sess-p0",
				Mode:      core.ModeDev,
				PID:       os.Getpid(),
				Workspace: tc.handlerWS,
			}); err != nil {
				t.Fatalf("Create session: %v", err)
			}

			payloadObj := map[string]any{
				"sessionId": "sess-p0",
				"toolCall": map[string]any{
					"name": tc.toolName,
					"args": tc.args,
				},
			}
			if tc.payloadCWD != "" {
				payloadObj["cwd"] = tc.payloadCWD
			}
			rawPayload, err := json.Marshal(payloadObj)
			if err != nil {
				t.Fatalf("Marshal payload: %v", err)
			}

			var stdout, stderr bytes.Buffer
			h := hook.NewHandler(mgr, tc.handlerWS, &stdout, &stderr)
			if err := h.Handle(bytes.NewReader(rawPayload)); err != nil {
				t.Fatalf("Handle: %v", err)
			}

			out := decodeOutput(t, &stdout)
			if out.Decision != tc.wantDecision {
				t.Fatalf("Decision = %q, want %q (reason=%q, stderr=%q)", out.Decision, tc.wantDecision, out.Reason, stderr.String())
			}

			if tc.wantDecision == "deny" && tc.wantRawTarget != "" {
				sess, err := mgr.Get("sess-p0")
				if err != nil {
					t.Fatalf("Get session: %v", err)
				}
				if len(sess.Events) == 0 {
					t.Fatalf("expected recorded audit event on deny")
				}
				gotTarget := sess.Events[len(sess.Events)-1].Target
				if gotTarget != tc.wantRawTarget {
					t.Errorf("audit Event.Target = %q, want original raw target %q", gotTarget, tc.wantRawTarget)
				}
				if strings.TrimSpace(out.Reason) == "" {
					t.Errorf("expected non-empty deny reason")
				}
			}
		})
	}
}
