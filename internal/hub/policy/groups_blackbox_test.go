package policy_test

import (
	"errors"
	"path/filepath"
	"reflect"
	"testing"

	"guard/internal/core"
	"guard/internal/hub/policy"
)

func TestP1_PolicyLoader_GroupsValidAndLegacyCompat(t *testing.T) {
	isolatePolicyEnv(t)
	root := t.TempDir()

	// 1. Legacy YAML without groups
	legacyPath := filepath.Join(root, "legacy.yaml")
	writeYAML(t, legacyPath, validYAML("legacy-rule"))
	legacyPol, err := policy.LoadFile(legacyPath)
	if err != nil {
		t.Fatalf("LoadFile(legacy) failed: %v", err)
	}
	if len(legacyPol.Rules) != 1 || legacyPol.Rules[0].Name != "legacy-rule" {
		t.Fatalf("unexpected legacy policy: %+v", legacyPol)
	}

	// 2. YAML with nested groups, patterns + exclude_patterns, and literal @scope
	groupYAML := `version: "1.0"
groups:
  test_files:
    - "*_test.go"
    - "**/tests/**"
  contracts:
    - "**/model.go"
    - "**/contract.go"
  all_protected:
    - "@test_files"
    - "@contracts"
rules:
  - name: dev-write-guard
    mode: DEV
    type: write
    patterns:
      - "@all_protected"
      - "@scope/pkg/**"
    exclude_patterns:
      - "@contracts"
      - "@types/**"
    message: "blocked"
`
	groupPath := filepath.Join(root, "grouped.yaml")
	writeYAML(t, groupPath, groupYAML)

	pol, err := policy.LoadFile(groupPath)
	if err != nil {
		t.Fatalf("LoadFile(grouped) failed: %v", err)
	}
	wantPatterns := []string{"*_test.go", "**/tests/**", "**/model.go", "**/contract.go", "@scope/pkg/**"}
	if !reflect.DeepEqual(pol.Rules[0].Patterns, wantPatterns) {
		t.Errorf("Patterns = %v, want %v", pol.Rules[0].Patterns, wantPatterns)
	}
	wantExclude := []string{"**/model.go", "**/contract.go", "@types/**"}
	if !reflect.DeepEqual(pol.Rules[0].ExcludePatterns, wantExclude) {
		t.Errorf("ExcludePatterns = %v, want %v", pol.Rules[0].ExcludePatterns, wantExclude)
	}

	// Verify actual evaluation matches expanded patterns and respects exclude_patterns
	decDeny := core.Evaluate(core.ModeDev, pol, "write_file", "internal/foo_test.go", "")
	if decDeny.Allowed {
		t.Errorf("expected *_test.go from @all_protected to be denied")
	}
	decAllow := core.Evaluate(core.ModeDev, pol, "write_file", "internal/hub/policy/model.go", "")
	if !decAllow.Allowed {
		t.Errorf("expected model.go excluded by @contracts to be allowed, got deny: %+v", decAllow)
	}
}

func TestP1_PolicyLoader_LoadFileGroupErrors(t *testing.T) {
	isolatePolicyEnv(t)
	root := t.TempDir()

	tests := []struct {
		name    string
		yaml    string
		wantErr error
	}{
		{
			name: "unknown_group",
			yaml: `version: "1.0"
rules:
  - name: bad-ref
    mode: DEV
    type: read
    patterns:
      - "@unknown_group"
`,
			wantErr: core.ErrUnknownPatternGroup,
		},
		{
			name: "cyclic_group",
			yaml: `version: "1.0"
groups:
  a: ["@b"]
  b: ["@a"]
rules:
  - name: cyc-ref
    mode: DEV
    type: read
    patterns:
      - "@a"
`,
			wantErr: core.ErrCyclicPatternGroup,
		},
		{
			name: "invalid_group_name",
			yaml: `version: "1.0"
groups:
  "bad/group": ["*.go"]
rules:
  - name: ok
    mode: DEV
    type: read
    patterns:
      - "*.go"
`,
			wantErr: core.ErrInvalidGroupName,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := filepath.Join(root, tc.name+".yaml")
			writeYAML(t, p, tc.yaml)
			_, err := policy.LoadFile(p)
			if err == nil {
				t.Fatalf("expected error %v, got nil", tc.wantErr)
			}
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("errors.Is(%v, %v) = false", err, tc.wantErr)
			}
		})
	}
}

func TestP1_PolicyLoader_ConfigErrorsAndNotExistHandling(t *testing.T) {
	isolatePolicyEnv(t)

	t.Run("missing_files_do_not_produce_config_errors", func(t *testing.T) {
		root := t.TempDir()
		res := policy.LoadDetailedWithOptions(policy.LoadOptions{
			EnvPath:       filepath.Join(root, "does-not-exist.yaml"),
			CWD:           filepath.Join(root, "empty-cwd"),
			WorkspaceRoot: filepath.Join(root, "empty-ws"),
			HomeDir:       filepath.Join(root, "empty-home"),
		})
		if res.Source != policy.BuiltinSource {
			t.Errorf("Source = %q, want %q", res.Source, policy.BuiltinSource)
		}
		if res.HasConfigErrors() {
			t.Errorf("HasConfigErrors() = true for missing files, want false (ConfigErrors=%+v)", res.ConfigErrors)
		}
		if len(res.ConfigErrors) != 0 {
			t.Errorf("len(ConfigErrors) = %d, want 0", len(res.ConfigErrors))
		}
	})

	t.Run("unknown_group_in_higher_priority_records_config_error_and_falls_back", func(t *testing.T) {
		root := t.TempDir()
		badPath := filepath.Join(root, "cwd", policy.PolicyFileName)
		wsPath := filepath.Join(root, "ws", ".agents", policy.PolicyFileName)

		writeYAML(t, badPath, `version: "1.0"
rules:
  - name: bad-rule
    mode: DEV
    type: read
    patterns:
      - "@unknown_group"
`)
		writeYAML(t, wsPath, validYAML("fallback-ws-rule"))

		res := policy.LoadDetailedWithOptions(policy.LoadOptions{
			CWD:           filepath.Join(root, "cwd"),
			WorkspaceRoot: filepath.Join(root, "ws"),
			HomeDir:       filepath.Join(root, "home"),
		})

		if !res.HasConfigErrors() {
			t.Fatalf("expected HasConfigErrors() == true")
		}
		if len(res.ConfigErrors) != 1 {
			t.Fatalf("len(ConfigErrors) = %d, want 1 (%+v)", len(res.ConfigErrors), res.ConfigErrors)
		}
		if res.ConfigErrors[0].Path != badPath {
			t.Errorf("ConfigErrors[0].Path = %q, want %q", res.ConfigErrors[0].Path, badPath)
		}
		if !errors.Is(res.ConfigErrors[0].Err, core.ErrUnknownPatternGroup) {
			t.Errorf("ConfigErrors[0].Err = %v, want ErrUnknownPatternGroup", res.ConfigErrors[0].Err)
		}
		if len(res.Warnings) == 0 {
			t.Errorf("expected Warnings to also be populated for backward compatibility")
		}
		if res.Source != wsPath {
			t.Errorf("Source = %q, want fallback %q", res.Source, wsPath)
		}
	})
}
