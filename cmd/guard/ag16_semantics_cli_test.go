package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"guard/internal/hub/handoff"
)

func TestAG16_CLI_ReadOnlySemanticsCommands_DoNotCreateDB(t *testing.T) {
	bin := buildGuardBinaryForHandoffTest(t)
	ws := t.TempDir()
	home := t.TempDir()
	dbPath := filepath.Join(ws, ".guard", "state.db")

	roCommands := []struct {
		args      []string
		allowFail bool
	}{
		{args: []string{"semantics", "status"}},
		{args: []string{"semantics", "status", "--json"}},
		{args: []string{"semantics", "show", "dev"}, allowFail: true},
		{args: []string{"semantics", "preview", "--mode", "dev"}},
		{args: []string{"semantics", "preview", "--mode", "dev", "--json"}},
		{args: []string{"semantics", "preset", "list"}},
		{args: []string{"semantics", "history"}},
		{args: []string{"semantics", "export"}},
	}

	for _, tc := range roCommands {
		out, errOut, err := runGuardCLIWithMode(t, bin, ws, home, "", tc.args...)
		if err != nil && !tc.allowFail {
			t.Errorf("read-only command %v failed: %v\nstdout=%s\nstderr=%s", tc.args, err, out, errOut)
		}
		if _, statErr := os.Stat(dbPath); !os.IsNotExist(statErr) {
			t.Fatalf("read-only command %v MUST NOT create %s", tc.args, dbPath)
		}
	}
}

func TestAG16_CLI_SemanticsLifecycleAndCustomModeSend(t *testing.T) {
	bin := buildGuardBinaryForHandoffTest(t)
	ws := t.TempDir()
	home := t.TempDir()

	// 1. preset apply standard-4mode -> v1
	if out, errOut, err := runGuardCLIWithMode(t, bin, ws, home, "", "semantics", "preset", "apply", "standard-4mode", "-m", "init std"); err != nil {
		t.Fatalf("semantics preset apply failed: %v\nstdout=%s\nstderr=%s", err, out, errOut)
	}

	// 2. status --json
	type semStatusPayload struct {
		Effective handoff.EffectiveModeSemantics      `json:"effective"`
		Enabled   bool                                `json:"enabled"`
		Conflicts []handoff.SemanticsWorkflowConflict `json:"conflicts"`
	}
	parseSemStatus := func(raw string) semStatusPayload {
		t.Helper()
		var sp semStatusPayload
		if err := json.Unmarshal([]byte(raw), &sp); err != nil {
			t.Fatalf("unmarshal semantics status: %v\nraw=%s", err, raw)
		}
		return sp
	}

	stOut, errOut, err := runGuardCLIWithMode(t, bin, ws, home, "", "semantics", "status", "--json")
	if err != nil {
		t.Fatalf("semantics status --json failed: %v\nstderr=%s", err, errOut)
	}
	sp := parseSemStatus(stOut)
	if !sp.Enabled || sp.Effective.Source != handoff.WorkflowSourceDB || sp.Effective.Version != 1 || sp.Effective.PresetID != "standard-4mode" {
		t.Fatalf("unexpected semantics status: %+v", sp)
	}

	// 3. show dev & preview --mode dev --json
	showOut, errOut, err := runGuardCLIWithMode(t, bin, ws, home, "", "semantics", "show", "dev")
	if err != nil || !strings.Contains(showOut, "클린룸") {
		t.Fatalf("semantics show dev unexpected: err=%v stderr=%s\nout:\n%s", err, errOut, showOut)
	}
	prevOut, errOut, err := runGuardCLIWithMode(t, bin, ws, home, "", "semantics", "preview", "--mode", "dev", "--json")
	if err != nil {
		t.Fatalf("semantics preview --json failed: %v\nstderr=%s", err, errOut)
	}
	var prev handoff.ModeSemanticsPreview
	if err := json.Unmarshal([]byte(prevOut), &prev); err != nil {
		t.Fatalf("unmarshal preview: %v\nraw=%s", err, prevOut)
	}
	if !prev.Enabled || !strings.Contains(prev.EnvelopeBlock, `<mode_semantics`) || !strings.Contains(prev.WakeupSummary, "클린룸") {
		t.Errorf("unexpected preview payload: %+v", prev)
	}

	// 4. preset apply off -> v2, history, rollback 1 -> v3
	if o, eo, err := runGuardCLIWithMode(t, bin, ws, home, "", "semantics", "preset", "apply", "off", "-m", "turn off"); err != nil {
		t.Fatalf("preset apply off: %v\n%s\n%s", err, o, eo)
	}
	histOut, errOut, err := runGuardCLIWithMode(t, bin, ws, home, "", "semantics", "history")
	if err != nil || !strings.Contains(histOut, "standard-4mode") || !strings.Contains(histOut, "off") {
		t.Fatalf("semantics history unexpected: err=%v stderr=%s\nout:\n%s", err, errOut, histOut)
	}
	if o, eo, err := runGuardCLIWithMode(t, bin, ws, home, "", "semantics", "rollback", "1", "-m", "restore std"); err != nil {
		t.Fatalf("semantics rollback 1: %v\n%s\n%s", err, o, eo)
	}

	// 5. export, YAML drift, import, reset
	expOut, errOut, err := runGuardCLIWithMode(t, bin, ws, home, "", "semantics", "export")
	if err != nil || !strings.Contains(expOut, "modes:") {
		t.Fatalf("semantics export unexpected: err=%v stderr=%s\nout:\n%s", err, errOut, expOut)
	}

	// Write YAML with custom mode 'sec' (differs from DB standard-4mode -> YAMLDrift=true)
	yamlWithSec := `version: "1.0"
modes:
  sec:
    title: "보안 감사관"
    role: "보안 취약점 감사"
`
	if err := os.WriteFile(filepath.Join(ws, "guard-policy.yaml"), []byte(yamlWithSec), 0o600); err != nil {
		t.Fatal(err)
	}
	driftOut, _, err := runGuardCLIWithMode(t, bin, ws, home, "", "semantics", "status", "--json")
	if err != nil {
		t.Fatal(err)
	}
	if !parseSemStatus(driftOut).Effective.YAMLDrift {
		t.Errorf("expected yaml_drift=true when DB != YAML")
	}

	// Import YAML (with 'sec') into DB -> YAMLDrift=false
	if o, eo, err := runGuardCLIWithMode(t, bin, ws, home, "", "semantics", "import", "-m", "import sec"); err != nil {
		t.Fatalf("semantics import: %v\n%s\n%s", err, o, eo)
	}
	syncedOut, _, err := runGuardCLIWithMode(t, bin, ws, home, "", "semantics", "status", "--json")
	if err != nil {
		t.Fatal(err)
	}
	if parseSemStatus(syncedOut).Effective.YAMLDrift {
		t.Errorf("expected yaml_drift=false after import")
	}

	// 6. Custom semantic mode '--to sec' MUST be parsed as Mode="sec" (NOT SessionID="sec")!
	// Even after removing guard-policy.yaml (so 'sec' exists ONLY in DB mode_semantics_config)!
	if err := os.Remove(filepath.Join(ws, "guard-policy.yaml")); err != nil {
		t.Fatal(err)
	}
	sendOut, sendErr, err := runGuardCLIWithMode(t, bin, ws, home, "plan",
		"handoff", "send", "--to", "sec", "--type", "task", "-m", "audit custom mode",
	)
	if err != nil {
		t.Fatalf("handoff send --to sec failed: %v\nstdout=%s\nstderr=%s", err, sendOut, sendErr)
	}
	secTicketID := extractTicketID(t, sendOut)
	showJSON, _, err := runGuardCLIWithMode(t, bin, ws, home, "", "handoff", "show", secTicketID, "--json")
	if err != nil {
		t.Fatal(err)
	}
	var item handoff.HandoffItem
	if err := json.Unmarshal([]byte(showJSON), &item); err != nil {
		t.Fatal(err)
	}
	if item.To.Mode != "sec" || item.To.SessionID != "" {
		t.Errorf("BUG: --to sec was not parsed as Mode=\"sec\" (got To=%+v)", item.To)
	}

	// 7. Reset clears DB override (source=none since YAML was removed), preserves history
	if o, eo, err := runGuardCLIWithMode(t, bin, ws, home, "", "semantics", "reset"); err != nil {
		t.Fatalf("semantics reset: %v\n%s\n%s", err, o, eo)
	}
	resetOut, _, err := runGuardCLIWithMode(t, bin, ws, home, "", "semantics", "status", "--json")
	if err != nil {
		t.Fatal(err)
	}
	resetSP := parseSemStatus(resetOut)
	if resetSP.Effective.Source != handoff.WorkflowSourceNone || resetSP.Effective.Version != 0 {
		t.Errorf("after reset expected source=none v0, got %+v", resetSP)
	}

	// 8. Error cases: rollback nonexistent, preset unknown, import without YAML
	if _, _, err := runGuardCLIWithMode(t, bin, ws, home, "", "semantics", "rollback", "999"); err == nil {
		t.Errorf("expected rollback 999 to fail")
	}
	if _, _, err := runGuardCLIWithMode(t, bin, ws, home, "", "semantics", "preset", "apply", "unknown"); err == nil {
		t.Errorf("expected preset apply unknown to fail")
	}
	if _, _, err := runGuardCLIWithMode(t, bin, ws, home, "", "semantics", "import"); err == nil {
		t.Errorf("expected import without guard-policy.yaml to fail")
	}
	_ = context.Background()
}
