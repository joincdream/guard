package setup_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"guard/internal/hub/handoff"
	"guard/internal/hub/setup"
)

func TestAG16_Doctor_CorruptModesYAML_ErrorAndNoDBCreate(t *testing.T) {
	isolateSetupEnv(t)
	ws := t.TempDir()
	dbPath := filepath.Join(ws, ".guard", "state.db")

	// Corrupt modes: section (reserved mode "human")
	corruptYAML := `version: "1.0"
rules:
  - name: dummy
    mode: DEV
    type: write
    patterns: ["x/**"]
    message: blocked
modes:
  human:
    role: "reserved mode name must fail"
`
	mustWriteFile(t, filepath.Join(ws, "guard-policy.yaml"), corruptYAML)

	report := setup.RunDoctor(setup.DoctorOptions{
		WorkspaceRoot: ws,
		LookPath:      okLookPath,
	})

	chk := findCheck(t, report, setup.CodePolicyYAML)
	if chk.Severity != setup.SeverityError {
		t.Errorf("expected policy_yaml SeverityError for corrupt modes:, got %+v", chk)
	}
	if _, err := os.Stat(dbPath); !os.IsNotExist(err) {
		t.Errorf("Doctor MUST NOT create %s when DB does not exist (stat err=%v)", dbPath, err)
	}
}

func TestAG16_Doctor_DBEffectiveSemanticsWorkflowConflict_Warn(t *testing.T) {
	isolateSetupEnv(t)
	ws := t.TempDir()

	// Valid guard-policy.yaml (no conflicts in YAML)
	validYAML := `version: "1.0"
rules:
  - name: dummy
    mode: DEV
    type: write
    patterns: ["x/**"]
    message: blocked
`
	mustWriteFile(t, filepath.Join(ws, "guard-policy.yaml"), validYAML)

	// Configure conflicting Workflow (standard-4mode) + Semantics (test -> plan) in SQLite DB
	dbPath := filepath.Join(ws, ".guard", "state.db")
	st, err := handoff.NewSQLiteStore(dbPath)
	if err != nil {
		t.Fatalf("NewSQLiteStore: %v", err)
	}
	ctx := context.Background()
	wfClient, err := handoff.NewLocalWorkflowClient(st, st.(handoff.WorkflowStore), ws)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := wfClient.ApplyPreset(ctx, handoff.WorkflowPresetStandard4Mode, "human", "std wf"); err != nil {
		t.Fatal(err)
	}
	semClient, err := handoff.NewLocalModeSemanticsClient(st, st.(handoff.ModeSemanticsStore), ws)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := semClient.Save(ctx, "custom", handoff.ModeSemanticsPolicy{
		Modes: map[string]handoff.ModeSemanticSpec{
			"test": {
				Role: "QA",
				RoutingRules: []handoff.ModeRoutingGuidance{
					{When: "conflict shortcut", To: "plan", Type: "review"},
				},
			},
		},
	}, "human", "conflicting sem"); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}

	report := setup.RunDoctor(setup.DoctorOptions{
		WorkspaceRoot: ws,
		LookPath:      okLookPath,
	})

	chk := findCheck(t, report, setup.CodePolicyYAML)
	if chk.Severity != setup.SeverityWarn {
		t.Fatalf("expected policy_yaml SeverityWarn for DB semantics/workflow conflict, got %+v", chk)
	}
	combined := strings.ToLower(chk.Message)
	if !strings.Contains(combined, "test") || !strings.Contains(combined, "plan") {
		t.Errorf("expected doctor warning to mention representative conflicting route (test -> plan), got: %+v", chk)
	}
}
