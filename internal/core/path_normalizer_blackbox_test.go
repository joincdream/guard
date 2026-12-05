package core_test

import (
	"path"
	"strings"
	"testing"

	"guard/internal/core"
)

type stubPathNormalizer struct {
	fn    func(targetPath string) core.NormalizedPath
	calls []string
}

func (s *stubPathNormalizer) Normalize(targetPath string) core.NormalizedPath {
	s.calls = append(s.calls, targetPath)
	return s.fn(targetPath)
}

func telemetryWritePolicy() *core.Policy {
	return &core.Policy{
		Version: "1.0",
		Rules: []core.Rule{
			{
				Name:     "deny-telemetry-root-go",
				Mode:     core.ModeDev,
				Type:     "write",
				Patterns: []string{"src/internal/telemetry/*.go"},
				Message:  "telemetry root go files are protected",
			},
			{
				Name:     "deny-telemetry-root-read",
				Mode:     core.ModeDev,
				Type:     "read",
				Patterns: []string{"src/internal/telemetry/*.go"},
				Message:  "telemetry root go read denied",
			},
		},
	}
}

func TestP0_NormalizedPath_MatchTarget(t *testing.T) {
	tests := []struct {
		name string
		np   core.NormalizedPath
		want string
	}{
		{
			name: "in_workspace_prefers_relative",
			np: core.NormalizedPath{
				Raw:         "/home/link/ws/src/internal/telemetry/emit.go",
				Relative:    "src/internal/telemetry/emit.go",
				Canonical:   "/mnt/data/ws/src/internal/telemetry/emit.go",
				InWorkspace: true,
			},
			want: "src/internal/telemetry/emit.go",
		},
		{
			name: "outside_workspace_prefers_canonical",
			np: core.NormalizedPath{
				Raw:         "/tmp/link/../outside.go",
				Relative:    "",
				Canonical:   "/tmp/outside.go",
				InWorkspace: false,
			},
			want: "/tmp/outside.go",
		},
		{
			name: "outside_workspace_falls_back_to_raw_when_canonical_empty",
			np: core.NormalizedPath{
				Raw:         "/tmp/unresolvable.go",
				Relative:    "",
				Canonical:   "",
				InWorkspace: false,
			},
			want: "/tmp/unresolvable.go",
		},
		{
			name: "in_workspace_empty_relative_falls_back_to_canonical",
			np: core.NormalizedPath{
				Raw:         "/link/ws",
				Relative:    "",
				Canonical:   "/real/ws",
				InWorkspace: true,
			},
			want: "/real/ws",
		},
		{
			name: "all_empty",
			np:   core.NormalizedPath{},
			want: "",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.np.MatchTarget(); got != tc.want {
				t.Errorf("MatchTarget() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestP0_EvaluateRequest_PathNormalizer_WriteAndRead(t *testing.T) {
	pol := telemetryWritePolicy()

	normalizer := &stubPathNormalizer{
		fn: func(targetPath string) core.NormalizedPath {
			clean := path.Clean(strings.ReplaceAll(targetPath, "\\", "/"))
			for _, prefix := range []string{"/home/user/ws/", "/mnt/data/ws/"} {
				if strings.HasPrefix(clean, prefix) {
					rel := strings.TrimPrefix(clean, prefix)
					return core.NormalizedPath{
						Raw:         targetPath,
						Relative:    rel,
						Canonical:   "/mnt/data/ws/" + rel,
						InWorkspace: true,
					}
				}
			}
			if !strings.HasPrefix(clean, "/") {
				return core.NormalizedPath{
					Raw:         targetPath,
					Relative:    clean,
					Canonical:   "/mnt/data/ws/" + clean,
					InWorkspace: true,
				}
			}
			return core.NormalizedPath{
				Raw:         targetPath,
				Canonical:   clean,
				InWorkspace: false,
			}
		},
	}

	tests := []struct {
		name        string
		tool        string
		target      string
		wantAllowed bool
		wantRule    string
	}{
		{
			name:        "relative_path_denied",
			tool:        "write_file",
			target:      "src/internal/telemetry/emit.go",
			wantAllowed: false,
			wantRule:    "deny-telemetry-root-go",
		},
		{
			name:        "symlink_abs_path_denied",
			tool:        "write_file",
			target:      "/home/user/ws/src/internal/telemetry/emit.go",
			wantAllowed: false,
			wantRule:    "deny-telemetry-root-go",
		},
		{
			name:        "physical_abs_path_denied",
			tool:        "edit_file",
			target:      "/mnt/data/ws/src/internal/telemetry/emit.go",
			wantAllowed: false,
			wantRule:    "deny-telemetry-root-go",
		},
		{
			name:        "nested_subdir_not_matched_by_single_star_allowed",
			tool:        "write_file",
			target:      "/home/user/ws/src/internal/telemetry/runtime/service.go",
			wantAllowed: true,
		},
		{
			name:        "outside_workspace_allowed",
			tool:        "write_file",
			target:      "/tmp/outside.go",
			wantAllowed: true,
		},
		{
			name:        "read_abs_path_denied",
			tool:        "read_file",
			target:      "/home/user/ws/src/internal/telemetry/emit.go",
			wantAllowed: false,
			wantRule:    "deny-telemetry-root-read",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dec := core.EvaluateRequest(pol, core.EvalRequest{
				Mode:           core.ModeDev,
				ToolName:       tc.tool,
				TargetPath:     tc.target,
				PathNormalizer: normalizer,
			})
			if dec.Allowed != tc.wantAllowed {
				t.Fatalf("Allowed = %v, want %v (rule=%q reason=%q)", dec.Allowed, tc.wantAllowed, dec.RuleName, dec.Reason)
			}
			if !tc.wantAllowed && dec.RuleName != tc.wantRule {
				t.Errorf("RuleName = %q, want %q", dec.RuleName, tc.wantRule)
			}
		})
	}
}

func TestP0_EvaluateRequest_NilPathNormalizerBackwardCompat(t *testing.T) {
	pol := telemetryWritePolicy()

	// Nil normalizer with relative path still matches
	decRel := core.EvaluateRequest(pol, core.EvalRequest{
		Mode:           core.ModeDev,
		ToolName:       "write_file",
		TargetPath:     "src/internal/telemetry/emit.go",
		PathNormalizer: nil,
	})
	if decRel.Allowed {
		t.Fatalf("expected relative path to be denied when PathNormalizer is nil")
	}

	// Nil normalizer with absolute path keeps legacy behavior (does not panic)
	decAbs := core.EvaluateRequest(pol, core.EvalRequest{
		Mode:           core.ModeDev,
		ToolName:       "write_file",
		TargetPath:     "/mnt/data/ws/src/internal/telemetry/emit.go",
		PathNormalizer: nil,
	})
	if !decAbs.Allowed {
		t.Errorf("legacy nil PathNormalizer unexpectedly denied non-globstar absolute path: %+v", decAbs)
	}
}

func TestP0_EvaluateRequest_CommandLineAbsolutePathNormalization(t *testing.T) {
	pol := telemetryWritePolicy()
	normalizer := &stubPathNormalizer{
		fn: func(targetPath string) core.NormalizedPath {
			clean := path.Clean(strings.ReplaceAll(targetPath, "\\", "/"))
			for _, prefix := range []string{"/home/user/ws/", "/mnt/data/ws/"} {
				if strings.HasPrefix(clean, prefix) {
					rel := strings.TrimPrefix(clean, prefix)
					return core.NormalizedPath{
						Raw:         targetPath,
						Relative:    rel,
						Canonical:   "/mnt/data/ws/" + rel,
						InWorkspace: true,
					}
				}
			}
			return core.NormalizedPath{
				Raw:         targetPath,
				Canonical:   clean,
				InWorkspace: false,
			}
		},
	}

	tests := []struct {
		name        string
		cmd         string
		wantAllowed bool
		wantRule    string
	}{
		{
			name:        "cat_symlink_abs_path_denied",
			cmd:         "cat /home/user/ws/src/internal/telemetry/emit.go",
			wantAllowed: false,
			wantRule:    "deny-telemetry-root-read",
		},
		{
			name:        "cat_quoted_abs_path_denied",
			cmd:         `cat "/home/user/ws/src/internal/telemetry/emit.go"`,
			wantAllowed: false,
			wantRule:    "deny-telemetry-root-read",
		},
		{
			name:        "cat_single_quoted_abs_path_denied",
			cmd:         `cat '/mnt/data/ws/src/internal/telemetry/emit.go'`,
			wantAllowed: false,
			wantRule:    "deny-telemetry-root-read",
		},
		{
			name:        "redirect_write_abs_path_denied",
			cmd:         "echo x > /home/user/ws/src/internal/telemetry/emit.go",
			wantAllowed: false,
			wantRule:    "deny-telemetry-root-go",
		},
		{
			name:        "redirect_append_abs_path_denied",
			cmd:         "echo x >> /mnt/data/ws/src/internal/telemetry/emit.go",
			wantAllowed: false,
			wantRule:    "deny-telemetry-root-go",
		},
		{
			name:        "redirect_no_space_abs_path_denied",
			cmd:         "echo x>/home/user/ws/src/internal/telemetry/emit.go",
			wantAllowed: false,
			wantRule:    "deny-telemetry-root-go",
		},
		{
			name:        "chained_command_cat_abs_path_denied",
			cmd:         "ls -la && cat /home/user/ws/src/internal/telemetry/emit.go",
			wantAllowed: false,
			wantRule:    "deny-telemetry-root-read",
		},
		{
			name:        "pipe_tee_abs_path_denied",
			cmd:         "echo hi | tee /mnt/data/ws/src/internal/telemetry/emit.go",
			wantAllowed: false,
			wantRule:    "deny-telemetry-root-go",
		},
		{
			name:        "sed_inplace_abs_path_denied",
			cmd:         "sed -i 's/a/b/' /home/user/ws/src/internal/telemetry/emit.go",
			wantAllowed: false,
			wantRule:    "deny-telemetry-root-go",
		},
		{
			name:        "cat_subdir_abs_path_allowed",
			cmd:         "cat /home/user/ws/src/internal/telemetry/runtime/service.go",
			wantAllowed: true,
		},
		{
			name:        "cat_outside_workspace_allowed",
			cmd:         "cat /tmp/outside.go",
			wantAllowed: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dec := core.EvaluateRequest(pol, core.EvalRequest{
				Mode:           core.ModeDev,
				ToolName:       "run_command",
				CommandLine:    tc.cmd,
				PathNormalizer: normalizer,
			})
			if dec.Allowed != tc.wantAllowed {
				t.Fatalf("cmd=%q: Allowed=%v, want %v (rule=%q reason=%q)", tc.cmd, dec.Allowed, tc.wantAllowed, dec.RuleName, dec.Reason)
			}
			if !tc.wantAllowed && dec.RuleName != tc.wantRule {
				t.Errorf("cmd=%q: RuleName=%q, want %q", tc.cmd, dec.RuleName, tc.wantRule)
			}
		})
	}
}

func TestP0_EvaluateRequest_ExcludePatternsWithNormalizedPath(t *testing.T) {
	pol := &core.Policy{
		Version: "1.0",
		Rules: []core.Rule{
			{
				Name:            "deny-internal-except-telemetry-root",
				Mode:            core.ModeDev,
				Type:            "write",
				Patterns:        []string{"src/internal/**"},
				ExcludePatterns: []string{"src/internal/telemetry/*.go"},
				Message:         "internal write denied",
			},
		},
	}
	normalizer := &stubPathNormalizer{
		fn: func(targetPath string) core.NormalizedPath {
			rel := strings.TrimPrefix(targetPath, "/home/user/ws/")
			return core.NormalizedPath{
				Raw:         targetPath,
				Relative:    rel,
				Canonical:   "/mnt/data/ws/" + rel,
				InWorkspace: true,
			}
		},
	}

	// Excluded by relative pattern after normalization -> must be allowed
	decAllowed := core.EvaluateRequest(pol, core.EvalRequest{
		Mode:           core.ModeDev,
		ToolName:       "write_file",
		TargetPath:     "/home/user/ws/src/internal/telemetry/emit.go",
		PathNormalizer: normalizer,
	})
	if !decAllowed.Allowed {
		t.Fatalf("expected excluded path to be allowed, got deny: %+v", decAllowed)
	}

	// Not excluded (nested subdir) -> must be denied
	decDenied := core.EvaluateRequest(pol, core.EvalRequest{
		Mode:           core.ModeDev,
		ToolName:       "write_file",
		TargetPath:     "/home/user/ws/src/internal/telemetry/runtime/service.go",
		PathNormalizer: normalizer,
	})
	if decDenied.Allowed {
		t.Fatalf("expected non-excluded subdir path to be denied")
	}
}
