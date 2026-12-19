package core

import (
	"path"
	"strings"
	"testing"
)

type ag11StubNormalizer struct {
	wsPrefix string
}

func (n ag11StubNormalizer) Normalize(targetPath string) NormalizedPath {
	clean := path.Clean(strings.ReplaceAll(targetPath, "\\", "/"))
	if strings.HasPrefix(clean, n.wsPrefix) {
		rel := strings.TrimPrefix(clean, n.wsPrefix)
		return NormalizedPath{
			Raw:         targetPath,
			Relative:    rel,
			Canonical:   clean,
			InWorkspace: true,
		}
	}
	if !strings.HasPrefix(clean, "/") {
		return NormalizedPath{
			Raw:         targetPath,
			Relative:    clean,
			Canonical:   n.wsPrefix + clean,
			InWorkspace: true,
		}
	}
	return NormalizedPath{
		Raw:         targetPath,
		Canonical:   clean,
		InWorkspace: false,
	}
}

func TestAG11_ScopeLockEnforcedIncludingALLMode(t *testing.T) {
	pol := testPolicy()

	for _, mode := range []string{"DEV", "ALL", "QA"} {
		// Allowed path -> allow
		dAllow := EvaluateRequest(pol, EvalRequest{
			Mode:              mode,
			ToolName:          "write_file",
			TargetPath:        "internal/hub/foo.go",
			AllowedWritePaths: []string{"internal/hub/**"},
		})
		if !dAllow.Allowed {
			t.Errorf("[%s] expected allowed write for matching scope, got %+v", mode, dAllow)
		}

		// Out-of-scope path -> deny with session-scope-lock
		dDeny := EvaluateRequest(pol, EvalRequest{
			Mode:              mode,
			ToolName:          "edit_file",
			TargetPath:        "web/src/App.vue",
			AllowedWritePaths: []string{"internal/hub/**"},
		})
		if dDeny.Allowed || dDeny.RuleName != "session-scope-lock" {
			t.Errorf("[%s] expected session-scope-lock deny, got %+v", mode, dDeny)
		}

		// Read-only tool -> not blocked by AllowedWritePaths
		dRead := EvaluateRequest(pol, EvalRequest{
			Mode:              mode,
			ToolName:          "read_file",
			TargetPath:        "web/src/App.vue",
			AllowedWritePaths: []string{"internal/hub/**"},
		})
		if !dRead.Allowed && dRead.RuleName == "session-scope-lock" {
			t.Errorf("[%s] read_file should not be blocked by session-scope-lock, got %+v", mode, dRead)
		}
	}
}

func TestAG11_ScopeLockWithPathNormalizer(t *testing.T) {
	pol := testPolicy()
	norm := ag11StubNormalizer{wsPrefix: "/mnt/data/ws/"}

	// Absolute in-workspace path normalized to relative -> matches internal/hub/**
	dAllow := EvaluateRequest(pol, EvalRequest{
		Mode:              "ALL",
		ToolName:          "write_file",
		TargetPath:        "/mnt/data/ws/internal/hub/session/manager.go",
		AllowedWritePaths: []string{"internal/hub/**"},
		PathNormalizer:    norm,
	})
	if !dAllow.Allowed {
		t.Fatalf("expected normalized in-workspace path to be allowed, got %+v", dAllow)
	}

	// Absolute in-workspace path outside scope -> denied with session-scope-lock
	dDenyInWS := EvaluateRequest(pol, EvalRequest{
		Mode:              "ALL",
		ToolName:          "edit_file",
		TargetPath:        "/mnt/data/ws/web/src/App.vue",
		AllowedWritePaths: []string{"internal/hub/**"},
		PathNormalizer:    norm,
	})
	if dDenyInWS.Allowed || dDenyInWS.RuleName != "session-scope-lock" {
		t.Fatalf("expected out-of-scope normalized path to be denied by session-scope-lock, got %+v", dDenyInWS)
	}

	// Outside-workspace path -> denied with session-scope-lock
	dDenyOutWS := EvaluateRequest(pol, EvalRequest{
		Mode:              "ALL",
		ToolName:          "write_file",
		TargetPath:        "/tmp/outside.go",
		AllowedWritePaths: []string{"internal/hub/**"},
		PathNormalizer:    norm,
	})
	if dDenyOutWS.Allowed || dDenyOutWS.RuleName != "session-scope-lock" {
		t.Fatalf("expected outside-workspace path to be denied by session-scope-lock, got %+v", dDenyOutWS)
	}
}

func TestAG11_ScopeLockEmptyAndWhitespaceBoundaries(t *testing.T) {
	pol := testPolicy()

	// Empty slice -> no scope lock applied
	dEmpty := EvaluateRequest(pol, EvalRequest{
		Mode:              "ALL",
		ToolName:          "write_file",
		TargetPath:        "web/src/App.vue",
		AllowedWritePaths: []string{},
	})
	if !dEmpty.Allowed {
		t.Fatalf("expected empty AllowedWritePaths to impose no scope lock, got %+v", dEmpty)
	}

	// Whitespace-only entries -> no valid scope pattern matches, so out-of-scope or ignored?
	// Specifically check whitespace-padded valid pattern matches and blank-only slice does not falsely match.
	dPadded := EvaluateRequest(pol, EvalRequest{
		Mode:              "ALL",
		ToolName:          "write_file",
		TargetPath:        "internal/hub/foo.go",
		AllowedWritePaths: []string{"", "   ", "  internal/hub/**  "},
	})
	if !dPadded.Allowed {
		t.Fatalf("expected whitespace-padded pattern to match, got %+v", dPadded)
	}

	dBlankOnly := EvaluateRequest(pol, EvalRequest{
		Mode:              "ALL",
		ToolName:          "write_file",
		TargetPath:        "web/src/App.vue",
		AllowedWritePaths: []string{"", "   "},
	})
	if !dBlankOnly.Allowed {
		t.Fatalf("expected blank-only AllowedWritePaths to be ignored without scope lock, got %+v", dBlankOnly)
	}
}

func TestAG11_ScopeLockCombinedWithModeWriteRules(t *testing.T) {
	pol := &Policy{
		Version: "1.0",
		Rules: []Rule{
			{
				Name:     "guard-test-files-write",
				Mode:     "DEV",
				Type:     "write",
				Patterns: []string{"*_test.go"},
				Message:  "[POLICY VIOLATION] DEV mode test file write blocked",
			},
		},
	}

	// Inside AllowedWritePaths, but violates DEV write rule (*_test.go) -> must still be denied by mode rule
	dTestFile := EvaluateRequest(pol, EvalRequest{
		Mode:              "DEV",
		ToolName:          "write_file",
		TargetPath:        "internal/hub/foo_test.go",
		AllowedWritePaths: []string{"internal/hub/**"},
	})
	if dTestFile.Allowed || dTestFile.RuleName != "guard-test-files-write" {
		t.Fatalf("expected DEV write rule to deny *_test.go even inside AllowedWritePaths, got %+v", dTestFile)
	}

	// Inside AllowedWritePaths and compliant with DEV write rules -> allowed
	dProdFile := EvaluateRequest(pol, EvalRequest{
		Mode:              "DEV",
		ToolName:          "write_file",
		TargetPath:        "internal/hub/foo.go",
		AllowedWritePaths: []string{"internal/hub/**"},
	})
	if !dProdFile.Allowed {
		t.Fatalf("expected in-scope prod file write to be allowed in DEV mode, got %+v", dProdFile)
	}

	// Outside AllowedWritePaths and compliant with DEV write rules -> denied by session-scope-lock
	dOutOfScope := EvaluateRequest(pol, EvalRequest{
		Mode:              "DEV",
		ToolName:          "write_file",
		TargetPath:        "cmd/guard/main.go",
		AllowedWritePaths: []string{"internal/hub/**"},
	})
	if dOutOfScope.Allowed || dOutOfScope.RuleName != "session-scope-lock" {
		t.Fatalf("expected out-of-scope file write to be denied by session-scope-lock, got %+v", dOutOfScope)
	}
}
