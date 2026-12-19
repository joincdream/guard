package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"guard/internal/hub/handoff"
)

func runGuardCLIWithMode(t *testing.T, bin, ws, home, mode string, args ...string) (string, string, error) {
	t.Helper()
	cmd := exec.Command(bin, args...)
	cmd.Dir = ws
	cmd.Env = append(os.Environ(),
		"HOME="+home,
		"GUARD_POLICY_PATH=",
		"GUARD_SESSION_ID=",
		"AGENT_MODE="+mode,
	)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	return stdout.String(), stderr.String(), err
}

func extractTicketID(t *testing.T, out string) string {
	t.Helper()
	for _, field := range strings.Fields(out) {
		trimmed := strings.Trim(field, "()[],:")
		if strings.HasPrefix(trimmed, "hnd-") {
			return trimmed
		}
	}
	t.Fatalf("could not extract ticket ID from output: %q", out)
	return ""
}

func TestAG17_CLI_ReadOnlyCommands_DoNotCreateDB(t *testing.T) {
	bin := buildGuardBinaryForHandoffTest(t)
	ws := t.TempDir()
	home := t.TempDir()
	dbPath := filepath.Join(ws, ".guard", "state.db")

	roCommands := [][]string{
		{"workflow", "status"},
		{"workflow", "status", "--json"},
		{"workflow", "preset", "list"},
		{"workflow", "check", "--from", "test", "--to", "plan", "--type", "review"},
		{"workflow", "check", "--from", "test", "--to", "plan", "--type", "review", "--json"},
		{"workflow", "history"},
		{"workflow", "audit"},
		{"workflow", "audit", "--json"},
		{"workflow", "export"},
	}

	for _, args := range roCommands {
		out, errOut, err := runGuardCLIWithMode(t, bin, ws, home, "", args...)
		if err != nil {
			t.Errorf("read-only command %v failed: %v\nstdout=%s\nstderr=%s", args, err, out, errOut)
		}
		if _, statErr := os.Stat(dbPath); !os.IsNotExist(statErr) {
			t.Fatalf("read-only command %v MUST NOT create %s", args, dbPath)
		}
	}
}

func TestAG17_CLI_WorkflowLifecycleAndHandoffEnforcement(t *testing.T) {
	bin := buildGuardBinaryForHandoffTest(t)
	ws := t.TempDir()
	home := t.TempDir()

	// Seed guard-policy.yaml with REVIEW custom mode rule (no workflow section yet)
	basePolicy := `version: "1.0"
rules:
  - name: "review-deny-write"
    mode: "REVIEW"
    type: "write"
    patterns:
      - "internal/**"
    message: "REVIEW: write denied"
`
	if err := os.WriteFile(filepath.Join(ws, "guard-policy.yaml"), []byte(basePolicy), 0o600); err != nil {
		t.Fatal(err)
	}

	// 1. Apply standard-4mode preset -> v1
	out, errOut, err := runGuardCLIWithMode(t, bin, ws, home, "", "workflow", "preset", "apply", "standard-4mode", "-m", "initial standard")
	if err != nil {
		t.Fatalf("preset apply standard-4mode failed: %v\nstdout=%s\nstderr=%s", err, out, errOut)
	}

	// 2. status --json -> source=db, preset_id=standard-4mode, version=1
	type statusPayload struct {
		Effective       handoff.EffectiveWorkflowPolicy `json:"effective"`
		Enabled         bool                            `json:"enabled"`
		RecentDenyCount int                             `json:"recent_deny_count"`
	}
	parseStatus := func(raw string) statusPayload {
		t.Helper()
		var sp statusPayload
		if err := json.Unmarshal([]byte(raw), &sp); err != nil {
			t.Fatalf("unmarshal status json: %v\nraw=%s", err, raw)
		}
		return sp
	}

	statusOut, errOut, err := runGuardCLIWithMode(t, bin, ws, home, "", "workflow", "status", "--json")
	if err != nil {
		t.Fatalf("workflow status --json failed: %v\nstderr=%s", err, errOut)
	}
	sp := parseStatus(statusOut)
	if !sp.Enabled || sp.Effective.Source != handoff.WorkflowSourceDB || sp.Effective.PresetID != handoff.WorkflowPresetStandard4Mode || sp.Effective.Version != 1 {
		t.Fatalf("unexpected status: %+v", sp)
	}

	// 3. workflow check (dry-run): denied & allowed cases
	type checkPayload struct {
		Result    handoff.WorkflowEvalResult      `json:"result"`
		Effective handoff.EffectiveWorkflowPolicy `json:"effective"`
	}
	checkDenyOut, _, checkDenyErr := runGuardCLIWithMode(t, bin, ws, home, "",
		"workflow", "check", "--from", "test", "--to", "plan", "--type", "review", "--json",
	)
	if checkDenyErr == nil {
		t.Errorf("expected non-zero exit code for denied workflow check")
	}
	var denyCP checkPayload
	if err := json.Unmarshal([]byte(checkDenyOut), &denyCP); err != nil {
		t.Fatalf("unmarshal check deny json: %v\nraw=%s", err, checkDenyOut)
	}
	if denyCP.Result.Allowed || denyCP.Result.ViolationCode != handoff.ViolationTransitionDenied {
		t.Errorf("check test->plan: got %+v, want Allowed=false transition_denied", denyCP.Result)
	}

	checkAllowOut, errOut, err := runGuardCLIWithMode(t, bin, ws, home, "",
		"workflow", "check", "--from", "review", "--to", "human", "--type", "review", "--escalate", "--json",
	)
	if err != nil {
		t.Fatalf("check review->human --escalate failed: %v\nstderr=%s", err, errOut)
	}
	var allowCP checkPayload
	if err := json.Unmarshal([]byte(checkAllowOut), &allowCP); err != nil {
		t.Fatalf("unmarshal check allow json: %v\nraw=%s", err, checkAllowOut)
	}
	if !allowCP.Result.Allowed {
		t.Errorf("check review->human --escalate should be allowed, got %+v", allowCP.Result)
	}

	// 4. guard handoff send enforcement
	// 4a. TEST -> PLAN blocked
	_, errOut, err = runGuardCLIWithMode(t, bin, ws, home, "test",
		"handoff", "send", "--to", "plan", "--type", "review", "-m", "blocked test to plan",
	)
	if err == nil {
		t.Fatalf("expected TEST -> PLAN handoff send to fail under standard-4mode")
	}

	// 4b. REVIEW -> human (non-escalate) blocked
	_, errOut, err = runGuardCLIWithMode(t, bin, ws, home, "review",
		"handoff", "send", "--to", "human", "--type", "review", "-m", "blocked review to human",
	)
	if err == nil {
		t.Fatalf("expected REVIEW -> human non-escalate send to fail under standard-4mode")
	}

	// 4c. REVIEW -> dev --escalate blocked (non-human escalate forbidden)
	_, _, err = runGuardCLIWithMode(t, bin, ws, home, "review",
		"handoff", "send", "--to", "dev", "--type", "fix", "--escalate", "-m", "invalid escalate target",
	)
	if err == nil {
		t.Fatalf("expected --escalate to non-human target to fail")
	}

	// 4d. REVIEW -> human --escalate succeeds & persists details.escalation=true
	escOut, errOut, err := runGuardCLIWithMode(t, bin, ws, home, "review",
		"handoff", "send", "--to", "human", "--type", "review", "--escalate", "-m", "blocker decision needed",
	)
	if err != nil {
		t.Fatalf("REVIEW -> human --escalate failed: %v\nstdout=%s\nstderr=%s", err, escOut, errOut)
	}
	escID := extractTicketID(t, escOut)
	showEscJSON, errOut, err := runGuardCLIWithMode(t, bin, ws, home, "", "handoff", "show", escID, "--json")
	if err != nil {
		t.Fatalf("handoff show --json failed: %v\nstderr=%s", err, errOut)
	}
	var escItem handoff.HandoffItem
	if err := json.Unmarshal([]byte(showEscJSON), &escItem); err != nil {
		t.Fatalf("unmarshal escItem: %v", err)
	}
	if escItem.Details == nil || !escItem.Details.Escalation {
		t.Errorf("expected details.escalation=true on escalated ticket, got %+v", escItem.Details)
	}

	// 5. Full thread lifecycle + workflow gates <root-id> --json
	sendAndApprove := func(mode, threadID, to, hType, msg string) string {
		t.Helper()
		args := []string{"handoff", "send", "--to", to, "--type", hType, "-m", msg}
		if threadID != "" {
			args = append(args, "--thread", threadID)
		}
		o, eo, e := runGuardCLIWithMode(t, bin, ws, home, mode, args...)
		if e != nil {
			t.Fatalf("send (%s->%s %s) failed: %v\nstdout=%s\nstderr=%s", mode, to, hType, e, o, eo)
		}
		id := extractTicketID(t, o)
		ao, aeo, ae := runGuardCLIWithMode(t, bin, ws, home, "", "handoff", "approve", id)
		if ae != nil {
			t.Fatalf("approve %s failed: %v\nstdout=%s\nstderr=%s", id, ae, ao, aeo)
		}
		return id
	}

	rootID := sendAndApprove("plan", "", "dev", "task", "implement feature")
	sendAndApprove("dev", rootID, "test", "verify", "verify feature")

	// Before test->review & review->plan: PLAN -> human must be blocked
	if _, _, err := runGuardCLIWithMode(t, bin, ws, home, "plan",
		"handoff", "send", "--thread", rootID, "--to", "human", "--type", "review", "-m", "too early",
	); err == nil {
		t.Fatalf("expected premature PLAN -> human final report to be blocked before gates")
	}

	sendAndApprove("test", rootID, "review", "review", "test passed")
	sendAndApprove("review", rootID, "plan", "review", "review approved")

	// Check workflow gates <rootID> --json -> both satisfied
	gatesOut, errOut, err := runGuardCLIWithMode(t, bin, ws, home, "", "workflow", "gates", rootID, "--json")
	if err != nil {
		t.Fatalf("workflow gates --json failed: %v\nstderr=%s", err, errOut)
	}
	if !strings.Contains(gatesOut, `"satisfied": true`) || strings.Contains(gatesOut, `"satisfied": false`) {
		t.Errorf("expected all gates satisfied in gates json:\n%s", gatesOut)
	}

	// Now PLAN -> human succeeds!
	if o, eo, err := runGuardCLIWithMode(t, bin, ws, home, "plan",
		"handoff", "send", "--thread", rootID, "--to", "human", "--type", "review", "-m", "final completion report",
	); err != nil {
		t.Fatalf("PLAN -> human final report after gates failed: %v\nstdout=%s\nstderr=%s", err, o, eo)
	}

	// 6. History, Rollback, Audit, Export, Drift, Import, Reset
	if o, eo, err := runGuardCLIWithMode(t, bin, ws, home, "", "workflow", "preset", "apply", "strict-4mode", "-m", "strict"); err != nil {
		t.Fatalf("preset apply strict-4mode failed: %v\nstdout=%s\nstderr=%s", err, o, eo)
	}
	histOut, errOut, err := runGuardCLIWithMode(t, bin, ws, home, "", "workflow", "history")
	if err != nil || !strings.Contains(histOut, "strict-4mode") || !strings.Contains(histOut, "standard-4mode") {
		t.Fatalf("workflow history unexpected: err=%v stderr=%s\nout:\n%s", err, errOut, histOut)
	}
	if o, eo, err := runGuardCLIWithMode(t, bin, ws, home, "", "workflow", "rollback", "1", "-m", "revert to standard"); err != nil {
		t.Fatalf("workflow rollback 1 failed: %v\nstdout=%s\nstderr=%s", err, o, eo)
	}

	auditOut, errOut, err := runGuardCLIWithMode(t, bin, ws, home, "", "workflow", "audit", "--decision", "deny", "--json")
	if err != nil {
		t.Fatalf("workflow audit --decision deny --json failed: %v\nstderr=%s", err, errOut)
	}
	var denyAudits []handoff.WorkflowAuditEntry
	if err := json.Unmarshal([]byte(auditOut), &denyAudits); err != nil {
		t.Fatalf("unmarshal audit json: %v\nraw=%s", err, auditOut)
	}
	if len(denyAudits) < 3 {
		t.Errorf("expected >= 3 deny audit entries, got %d", len(denyAudits))
	}

	exportOut, errOut, err := runGuardCLIWithMode(t, bin, ws, home, "", "workflow", "export")
	if err != nil || !strings.Contains(exportOut, "workflow:") || !strings.Contains(exportOut, "allowed_transitions:") {
		t.Fatalf("workflow export unexpected: err=%v stderr=%s\nout:\n%s", err, errOut, exportOut)
	}

	// Write different guard-policy.yaml (strict) -> status must report yaml_drift=true
	strictYAML, err := handoff.FormatWorkflowPolicyYAML(func() handoff.WorkflowPolicy {
		p, _ := handoff.LookupWorkflowPreset(handoff.WorkflowPresetStrict4Mode)
		return p.Policy
	}())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, "guard-policy.yaml"), []byte(strictYAML), 0o600); err != nil {
		t.Fatal(err)
	}
	driftStatusOut, _, err := runGuardCLIWithMode(t, bin, ws, home, "", "workflow", "status", "--json")
	if err != nil {
		t.Fatal(err)
	}
	driftSP := parseStatus(driftStatusOut)
	if !driftSP.Effective.YAMLDrift {
		t.Errorf("expected yaml_drift=true when DB=standard-4mode and YAML=strict-4mode: %+v", driftSP)
	}

	// Import YAML -> yaml_drift=false
	if o, eo, err := runGuardCLIWithMode(t, bin, ws, home, "", "workflow", "import", "-m", "sync from yaml"); err != nil {
		t.Fatalf("workflow import failed: %v\nstdout=%s\nstderr=%s", err, o, eo)
	}
	syncedOut, _, err := runGuardCLIWithMode(t, bin, ws, home, "", "workflow", "status", "--json")
	if err != nil {
		t.Fatal(err)
	}
	syncedSP := parseStatus(syncedOut)
	if syncedSP.Effective.YAMLDrift {
		t.Errorf("expected yaml_drift=false after import: %+v", syncedSP)
	}

	// Reset -> source=yaml, version=0
	if o, eo, err := runGuardCLIWithMode(t, bin, ws, home, "", "workflow", "reset"); err != nil {
		t.Fatalf("workflow reset failed: %v\nstdout=%s\nstderr=%s", err, o, eo)
	}
	resetOut, _, err := runGuardCLIWithMode(t, bin, ws, home, "", "workflow", "status", "--json")
	if err != nil {
		t.Fatal(err)
	}
	resetSP := parseStatus(resetOut)
	if resetSP.Effective.Source != handoff.WorkflowSourceYAML || resetSP.Effective.Version != 0 {
		t.Errorf("after workflow reset expected source=yaml version=0, got %+v", resetSP)
	}

	// 7. Adversarial error cases & thread-aware check
	if _, _, err := runGuardCLIWithMode(t, bin, ws, home, "", "workflow", "rollback", "999"); err == nil {
		t.Errorf("expected rollback 999 to fail")
	}
	if _, _, err := runGuardCLIWithMode(t, bin, ws, home, "", "workflow", "preset", "apply", "nonexistent"); err == nil {
		t.Errorf("expected preset apply nonexistent to fail")
	}
	emptyWS := t.TempDir()
	if _, _, err := runGuardCLIWithMode(t, bin, emptyWS, home, "", "workflow", "import"); err == nil {
		t.Errorf("expected workflow import without guard-policy.yaml to fail")
	}

	// Thread-aware workflow check: satisfied thread -> allowed
	chkThreadOut, chkThreadErr, err := runGuardCLIWithMode(t, bin, ws, home, "",
		"workflow", "check", "--from", "plan", "--to", "human", "--type", "review", "--thread", rootID, "--json",
	)
	if err != nil {
		t.Fatalf("workflow check --thread %s failed: %v\nstdout=%s\nstderr=%s", rootID, err, chkThreadOut, chkThreadErr)
	}
	var threadCP checkPayload
	if err := json.Unmarshal([]byte(chkThreadOut), &threadCP); err != nil {
		t.Fatalf("unmarshal thread check json: %v", err)
	}
	if !threadCP.Result.Allowed {
		t.Errorf("expected satisfied thread check to be allowed, got %+v", threadCP.Result)
	}
}

func TestAG17_CLI_DoctorDetectsCorruptWorkflowPolicy(t *testing.T) {
	bin := buildGuardBinaryForHandoffTest(t)
	ws := t.TempDir()
	home := t.TempDir()

	// Write guard-policy.yaml with valid top-level rules but invalid workflow gate type
	corruptPolicy := `version: 1
modes:
  plan:
    description: "plan"
workflow:
  allowed_transitions:
    - from: "plan"
      to: ["dev"]
      types: ["not_a_valid_type"]
`
	if err := os.WriteFile(filepath.Join(ws, "guard-policy.yaml"), []byte(corruptPolicy), 0o600); err != nil {
		t.Fatal(err)
	}

	out, errOut, err := runGuardCLIWithMode(t, bin, ws, home, "", "doctor")
	combined := out + "\n" + errOut
	if err == nil && !strings.Contains(strings.ToLower(combined), "workflow") {
		t.Errorf("guard doctor should detect invalid workflow policy:\nstdout=%s\nstderr=%s", out, errOut)
	}
	if !strings.Contains(strings.ToLower(combined), "workflow") {
		t.Errorf("guard doctor output should mention workflow error:\n%s", combined)
	}
}
