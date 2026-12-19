package handoff_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"guard/internal/hub/handoff"
	"guard/internal/hub/session"
)

// --- Helpers ---

func mustPreset(t *testing.T, id string) handoff.WorkflowPolicy {
	t.Helper()
	info, ok := handoff.LookupWorkflowPreset(id)
	if !ok {
		t.Fatalf("LookupWorkflowPreset(%q) returned false", id)
	}
	return info.Policy
}

func makeSentTicket(id, rootID, fromMode, toMode string, hType handoff.HandoffType, at time.Time) handoff.HandoffItem {
	return handoff.HandoffItem{
		ID:        id,
		RootID:    rootID,
		Type:      hType,
		From:      handoff.HandoffNode{Mode: fromMode},
		To:        handoff.HandoffNode{Mode: toMode},
		Status:    handoff.StatusSent,
		CreatedAt: at,
		UpdatedAt: at,
	}
}

type failListThreadStore struct {
	handoff.Store
	listErr error
}

func (f *failListThreadStore) ListThread(ctx context.Context, rootID string) ([]handoff.HandoffItem, error) {
	if f.listErr != nil {
		return nil, f.listErr
	}
	return f.Store.ListThread(ctx, rootID)
}

func newWorkflowEnv(t *testing.T, trust handoff.TrustPolicy, explicitWF *handoff.WorkflowPolicy) (*v2Env, handoff.WorkflowStore, handoff.WorkflowClient) {
	t.Helper()
	ws := t.TempDir()
	dbPath := filepath.Join(ws, ".guard", "state.db")
	boardDir := filepath.Join(ws, ".guard", "board")
	sessDir := filepath.Join(t.TempDir(), "sessions")

	store, err := handoff.NewSQLiteStore(dbPath)
	if err != nil {
		t.Fatalf("NewSQLiteStore failed: %v", err)
	}
	t.Cleanup(func() {
		if cerr := store.Close(); cerr != nil {
			t.Errorf("store.Close failed: %v", cerr)
		}
	})

	wfStore, ok := store.(handoff.WorkflowStore)
	if !ok {
		t.Fatalf("SQLiteStore does not implement WorkflowStore")
	}

	board, err := handoff.NewMarkdownBoardWriter(boardDir)
	if err != nil {
		t.Fatalf("NewMarkdownBoardWriter failed: %v", err)
	}

	sessMgr := session.NewManager(sessDir)
	knownModes := []string{"plan", "dev", "test", "review", "all"}

	coord, err := handoff.NewCoordinatorWithWorkflow(store, board, sessMgr, ws, knownModes, trust, explicitWF, nil)
	if err != nil {
		t.Fatalf("NewCoordinatorWithWorkflow failed: %v", err)
	}

	client, err := handoff.NewLocalWorkflowClient(store, wfStore, ws)
	if err != nil {
		t.Fatalf("NewLocalWorkflowClient failed: %v", err)
	}

	env := &v2Env{
		ws:        ws,
		dbPath:    dbPath,
		boardDir:  boardDir,
		sessDir:   sessDir,
		store:     store,
		board:     board,
		sessMgr:   sessMgr,
		coord:     coord,
		knownMode: knownModes,
	}
	return env, wfStore, client
}

// =============================================================================
// 1. Presets, Validation, Equality, YAML Round-Trip & Load Precedence
// =============================================================================

func TestAG17_PresetsValidationAndEquality(t *testing.T) {
	presets := handoff.BuiltinWorkflowPresets()
	if len(presets) != 3 {
		t.Fatalf("expected 3 builtin presets, got %d", len(presets))
	}
	seenIDs := map[string]bool{}
	for _, p := range presets {
		seenIDs[p.ID] = true
		if err := handoff.ValidateWorkflowPolicy(p.Policy); err != nil {
			t.Errorf("builtin preset %q failed validation: %v", p.ID, err)
		}
		got, ok := handoff.LookupWorkflowPreset(p.ID)
		if !ok || got.ID != p.ID {
			t.Errorf("LookupWorkflowPreset(%q) failed: ok=%v got=%+v", p.ID, ok, got)
		}
		// YAML format -> parse round-trip must preserve semantic equality
		yml, err := handoff.FormatWorkflowPolicyYAML(p.Policy)
		if err != nil {
			t.Fatalf("FormatWorkflowPolicyYAML(%q): %v", p.ID, err)
		}
		ws := t.TempDir()
		if err := os.WriteFile(filepath.Join(ws, "guard-policy.yaml"), []byte(yml), 0o600); err != nil {
			t.Fatalf("write yaml: %v", err)
		}
		loaded, found, err := handoff.LoadWorkflowPolicyFromYAML(ws)
		if err != nil {
			t.Fatalf("LoadWorkflowPolicyFromYAML(%q): %v\nyaml:\n%s", p.ID, err, yml)
		}
		if p.ID != handoff.WorkflowPresetOff && !found {
			t.Errorf("expected found=true for preset %q", p.ID)
		}
		if !handoff.WorkflowPoliciesEqual(p.Policy, loaded) {
			t.Errorf("round-trip mismatch for preset %q:\norig:   %+v\nloaded: %+v\nyaml:\n%s", p.ID, p.Policy, loaded, yml)
		}
	}
	for _, id := range []string{handoff.WorkflowPresetOff, handoff.WorkflowPresetStandard4Mode, handoff.WorkflowPresetStrict4Mode} {
		if !seenIDs[id] {
			t.Errorf("missing expected preset %q", id)
		}
	}
	if _, ok := handoff.LookupWorkflowPreset("nonexistent-preset"); ok {
		t.Errorf("LookupWorkflowPreset should return false for unknown id")
	}
}

func TestAG17_ValidateWorkflowPolicy_InvalidCases(t *testing.T) {
	cases := []struct {
		name string
		wf   handoff.WorkflowPolicy
	}{
		{
			name: "transition empty from",
			wf: handoff.WorkflowPolicy{
				AllowedTransitions: []handoff.WorkflowTransitionRule{{From: "", To: []string{"dev"}}},
			},
		},
		{
			name: "transition empty to list",
			wf: handoff.WorkflowPolicy{
				AllowedTransitions: []handoff.WorkflowTransitionRule{{From: "plan", To: nil}},
			},
		},
		{
			name: "transition blank to element",
			wf: handoff.WorkflowPolicy{
				AllowedTransitions: []handoff.WorkflowTransitionRule{{From: "plan", To: []string{"   "}}},
			},
		},
		{
			name: "transition invalid type",
			wf: handoff.WorkflowPolicy{
				AllowedTransitions: []handoff.WorkflowTransitionRule{{From: "plan", To: []string{"dev"}, Types: []string{"bogus"}}},
			},
		},
		{
			name: "gate empty name",
			wf: handoff.WorkflowPolicy{
				FinalReport: handoff.WorkflowFinalReportPolicy{
					RequiredGates: []handoff.WorkflowGateRule{{Name: "", From: "test"}},
				},
			},
		},
		{
			name: "gate empty from",
			wf: handoff.WorkflowPolicy{
				FinalReport: handoff.WorkflowFinalReportPolicy{
					RequiredGates: []handoff.WorkflowGateRule{{Name: "g1", From: ""}},
				},
			},
		},
		{
			name: "gate duplicate name case-insensitive",
			wf: handoff.WorkflowPolicy{
				FinalReport: handoff.WorkflowFinalReportPolicy{
					RequiredGates: []handoff.WorkflowGateRule{
						{Name: "Test-Verify", From: "test"},
						{Name: "test-verify", From: "review"},
					},
				},
			},
		},
		{
			name: "gate invalid type",
			wf: handoff.WorkflowPolicy{
				FinalReport: handoff.WorkflowFinalReportPolicy{
					RequiredGates: []handoff.WorkflowGateRule{{Name: "g1", From: "test", Types: []string{"invalid_type"}}},
				},
			},
		},
		{
			name: "gate invalid invalidated_by_types",
			wf: handoff.WorkflowPolicy{
				FinalReport: handoff.WorkflowFinalReportPolicy{
					RequiredGates: []handoff.WorkflowGateRule{{Name: "g1", From: "test", InvalidatedByTypes: []string{"not_a_type"}}},
				},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := handoff.ValidateWorkflowPolicy(tc.wf); err == nil {
				t.Errorf("expected validation error for %s, got nil", tc.name)
			}
		})
	}
}

func TestAG17_WorkflowPoliciesEqual_EdgeCases(t *testing.T) {
	// Order & case insensitivity
	a := handoff.WorkflowPolicy{
		AllowedTransitions: []handoff.WorkflowTransitionRule{
			{From: "DEV", To: []string{"REVIEW", "PLAN"}, Types: []string{"REPLY", "REVIEW"}},
		},
		FinalReport: handoff.WorkflowFinalReportPolicy{
			AllowedFrom: []string{"PLAN"},
			RequiredGates: []handoff.WorkflowGateRule{
				{Name: "g1", From: "TEST", To: "REVIEW", Types: []string{"VERIFY", "REVIEW"}, WhenParticipated: []string{"DEV"}},
			},
		},
	}
	b := handoff.WorkflowPolicy{
		AllowedTransitions: []handoff.WorkflowTransitionRule{
			{From: "dev", To: []string{"plan", "review"}, Types: []string{"review", "reply"}},
		},
		FinalReport: handoff.WorkflowFinalReportPolicy{
			AllowedFrom: []string{"plan"},
			RequiredGates: []handoff.WorkflowGateRule{
				{Name: "g1", From: "test", To: "review", Types: []string{"review", "verify"}, WhenParticipated: []string{"dev"}},
			},
		},
	}
	if !handoff.WorkflowPoliciesEqual(a, b) {
		t.Errorf("expected case/order-normalized policies to be equal")
	}

	// nil InvalidatedByTypes (default ["fix","task"]) vs explicit empty slice (no invalidation)
	gDefault := handoff.WorkflowPolicy{
		FinalReport: handoff.WorkflowFinalReportPolicy{
			RequiredGates: []handoff.WorkflowGateRule{
				{Name: "g1", From: "test", InvalidatedByTypes: nil},
			},
		},
	}
	gExplicitDefault := handoff.WorkflowPolicy{
		FinalReport: handoff.WorkflowFinalReportPolicy{
			RequiredGates: []handoff.WorkflowGateRule{
				{Name: "g1", From: "test", InvalidatedByTypes: []string{"fix", "task"}},
			},
		},
	}
	gNoInvalidation := handoff.WorkflowPolicy{
		FinalReport: handoff.WorkflowFinalReportPolicy{
			RequiredGates: []handoff.WorkflowGateRule{
				{Name: "g1", From: "test", InvalidatedByTypes: []string{}},
			},
		},
	}
	if !handoff.WorkflowPoliciesEqual(gDefault, gExplicitDefault) {
		t.Errorf("nil InvalidatedByTypes should be semantically equal to default [fix, task]")
	}
	if handoff.WorkflowPoliciesEqual(gDefault, gNoInvalidation) {
		t.Errorf("nil InvalidatedByTypes (default [fix,task]) MUST NOT equal empty slice []string{} (no invalidation)")
	}
}

func TestAG17_LoadWorkflowPolicyFromYAML_FailClosedAndPrecedence(t *testing.T) {
	// 1. Missing file -> empty, found=false, nil
	emptyWS := t.TempDir()
	t.Setenv("GUARD_POLICY_PATH", "")
	t.Setenv("HOME", t.TempDir())
	wf, found, err := handoff.LoadWorkflowPolicyFromYAML(emptyWS)
	if err != nil || found || !wf.IsEmpty() {
		t.Fatalf("missing yaml: got wf=%+v found=%v err=%v", wf, found, err)
	}

	// 2. Policy file without workflow section -> empty, found=false, nil
	noWFWS := t.TempDir()
	if err := os.WriteFile(filepath.Join(noWFWS, "guard-policy.yaml"), []byte("version: 1\nrules: []\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	wf, found, err = handoff.LoadWorkflowPolicyFromYAML(noWFWS)
	if err != nil || found || !wf.IsEmpty() {
		t.Fatalf("yaml without workflow section: got wf=%+v found=%v err=%v", wf, found, err)
	}

	// 3. Corrupt YAML syntax -> error (Fail-Closed)
	badSyntaxWS := t.TempDir()
	if err := os.WriteFile(filepath.Join(badSyntaxWS, "guard-policy.yaml"), []byte("workflow:\n  allowed_transitions: [broken\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := handoff.LoadWorkflowPolicyFromYAML(badSyntaxWS); err == nil {
		t.Errorf("expected error for corrupt YAML syntax, got nil")
	}

	// 4. Invalid workflow rule in YAML -> error (Fail-Closed)
	badRuleWS := t.TempDir()
	badRule := "workflow:\n  allowed_transitions:\n    - from: plan\n      to: [dev]\n      types: [unknown_type]\n"
	if err := os.WriteFile(filepath.Join(badRuleWS, "guard-policy.yaml"), []byte(badRule), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := handoff.LoadWorkflowPolicyFromYAML(badRuleWS); err == nil {
		t.Errorf("expected error for invalid workflow rule in YAML, got nil")
	}

	// 5. GUARD_POLICY_PATH overrides workspace file
	overrideFile := filepath.Join(t.TempDir(), "override.yaml")
	overrideYAML := "workflow:\n  strict_transitions: true\n  allowed_transitions:\n    - from: plan\n      to: [dev]\n"
	if err := os.WriteFile(overrideFile, []byte(overrideYAML), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GUARD_POLICY_PATH", overrideFile)
	wf, found, err = handoff.LoadWorkflowPolicyFromYAML(noWFWS)
	if err != nil || !found || !wf.StrictTransitions {
		t.Fatalf("GUARD_POLICY_PATH override failed: wf=%+v found=%v err=%v", wf, found, err)
	}
}

// =============================================================================
// 2. Pure Evaluation Engine: Transitions, Escalate, Gates, Invalidation
// =============================================================================

func TestAG17_EvaluateWorkflowGuard_Standard4ModeTransitions(t *testing.T) {
	std := mustPreset(t, handoff.WorkflowPresetStandard4Mode)

	cases := []struct {
		name      string
		input     handoff.WorkflowEvalInput
		wantAllow bool
		wantCode  string
	}{
		// TEST -> PLAN blocked for every type
		{"test->plan review blocked", handoff.WorkflowEvalInput{FromMode: "test", ToMode: "plan", Type: handoff.TypeReview}, false, handoff.ViolationTransitionDenied},
		{"test->plan verify blocked", handoff.WorkflowEvalInput{FromMode: "test", ToMode: "plan", Type: handoff.TypeVerify}, false, handoff.ViolationTransitionDenied},
		{"test->plan fix blocked", handoff.WorkflowEvalInput{FromMode: "test", ToMode: "plan", Type: handoff.TypeFix}, false, handoff.ViolationTransitionDenied},
		{"test->plan reply blocked", handoff.WorkflowEvalInput{FromMode: "test", ToMode: "plan", Type: handoff.TypeReply}, false, handoff.ViolationTransitionDenied},
		// TEST allowed routes
		{"test->review review allowed", handoff.WorkflowEvalInput{FromMode: "test", ToMode: "review", Type: handoff.TypeReview}, true, handoff.ViolationNone},
		{"test->review verify allowed", handoff.WorkflowEvalInput{FromMode: "test", ToMode: "review", Type: handoff.TypeVerify}, true, handoff.ViolationNone},
		{"test->review task blocked", handoff.WorkflowEvalInput{FromMode: "test", ToMode: "review", Type: handoff.TypeTask}, false, handoff.ViolationTransitionDenied},
		{"test->dev fix allowed", handoff.WorkflowEvalInput{FromMode: "test", ToMode: "dev", Type: handoff.TypeFix}, true, handoff.ViolationNone},
		{"test->dev review allowed", handoff.WorkflowEvalInput{FromMode: "test", ToMode: "dev", Type: handoff.TypeReview}, true, handoff.ViolationNone},
		{"test->dev task blocked", handoff.WorkflowEvalInput{FromMode: "test", ToMode: "dev", Type: handoff.TypeTask}, false, handoff.ViolationTransitionDenied},
		// DEV <-> PLAN & DEV -> TEST/REVIEW
		{"dev->plan review allowed", handoff.WorkflowEvalInput{FromMode: "dev", ToMode: "plan", Type: handoff.TypeReview}, true, handoff.ViolationNone},
		{"dev->plan reply allowed", handoff.WorkflowEvalInput{FromMode: "dev", ToMode: "plan", Type: handoff.TypeReply}, true, handoff.ViolationNone},
		{"dev->plan task blocked", handoff.WorkflowEvalInput{FromMode: "dev", ToMode: "plan", Type: handoff.TypeTask}, false, handoff.ViolationTransitionDenied},
		{"dev->test verify allowed", handoff.WorkflowEvalInput{FromMode: "dev", ToMode: "test", Type: handoff.TypeVerify}, true, handoff.ViolationNone},
		{"dev->review review allowed", handoff.WorkflowEvalInput{FromMode: "dev", ToMode: "review", Type: handoff.TypeReview}, true, handoff.ViolationNone},
		{"plan->dev task allowed", handoff.WorkflowEvalInput{FromMode: "plan", ToMode: "dev", Type: handoff.TypeTask}, true, handoff.ViolationNone},
		// REVIEW routes
		{"review->plan review allowed", handoff.WorkflowEvalInput{FromMode: "review", ToMode: "plan", Type: handoff.TypeReview}, true, handoff.ViolationNone},
		{"review->plan fix allowed", handoff.WorkflowEvalInput{FromMode: "review", ToMode: "plan", Type: handoff.TypeFix}, true, handoff.ViolationNone},
		{"review->plan reply allowed", handoff.WorkflowEvalInput{FromMode: "review", ToMode: "plan", Type: handoff.TypeReply}, true, handoff.ViolationNone},
		{"review->test fix allowed", handoff.WorkflowEvalInput{FromMode: "review", ToMode: "test", Type: handoff.TypeFix}, true, handoff.ViolationNone},
		{"review->test reply blocked", handoff.WorkflowEvalInput{FromMode: "review", ToMode: "test", Type: handoff.TypeReply}, false, handoff.ViolationTransitionDenied},
		{"review->human non-escalate blocked", handoff.WorkflowEvalInput{FromMode: "review", ToMode: "human", Type: handoff.TypeReview}, false, handoff.ViolationFinalReportForbidden},
		{"dev->human non-escalate blocked", handoff.WorkflowEvalInput{FromMode: "dev", ToMode: "human", Type: handoff.TypeReview}, false, handoff.ViolationFinalReportForbidden},
		// Escalate rules
		{"review->human escalate allowed", handoff.WorkflowEvalInput{FromMode: "review", ToMode: "human", Type: handoff.TypeReview, Escalate: true}, true, handoff.ViolationNone},
		{"test->human escalate allowed", handoff.WorkflowEvalInput{FromMode: "test", ToMode: "human", Type: handoff.TypeReview, Escalate: true}, true, handoff.ViolationNone},
		{"dev->plan escalate blocked", handoff.WorkflowEvalInput{FromMode: "dev", ToMode: "plan", Type: handoff.TypeReview, Escalate: true}, false, handoff.ViolationInvalidEscalate},
		// Operator bypass & custom mode under non-strict
		{"human bypass", handoff.WorkflowEvalInput{FromMode: "human", ToMode: "plan", Type: handoff.TypeTask}, true, handoff.ViolationNone},
		{"all bypass", handoff.WorkflowEvalInput{FromMode: "all", ToMode: "human", Type: handoff.TypeReview}, true, handoff.ViolationNone},
		{"qa bypass", handoff.WorkflowEvalInput{FromMode: "QA", ToMode: "plan", Type: handoff.TypeReview}, true, handoff.ViolationNone},
		{"custom mode allowed in non-strict", handoff.WorkflowEvalInput{FromMode: "docs", ToMode: "plan", Type: handoff.TypeReview}, true, handoff.ViolationNone},
		// Unresolved target mode
		{"empty target mode fail-closed", handoff.WorkflowEvalInput{FromMode: "dev", ToMode: "", Type: handoff.TypeVerify}, false, handoff.ViolationUnresolvedTargetMode},
		// Case insensitivity
		{"uppercase TEST->PLAN blocked", handoff.WorkflowEvalInput{FromMode: "TEST", ToMode: "PLAN", Type: handoff.TypeReview}, false, handoff.ViolationTransitionDenied},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := handoff.EvaluateWorkflowGuardDetailed(std, tc.input)
			if res.Allowed != tc.wantAllow || res.ViolationCode != tc.wantCode {
				t.Errorf("got Allowed=%v Code=%q Reason=%q; want Allowed=%v Code=%q",
					res.Allowed, res.ViolationCode, res.Reason, tc.wantAllow, tc.wantCode)
			}
		})
	}
}

func TestAG17_EvaluateWorkflowGuard_EscalateEdgeCasesAndStrictMode(t *testing.T) {
	// Step 0: non-human --escalate MUST be blocked even when WorkflowPolicy is empty!
	emptyWF := handoff.WorkflowPolicy{}
	res := handoff.EvaluateWorkflowGuardDetailed(emptyWF, handoff.WorkflowEvalInput{
		FromMode: "dev",
		ToMode:   "plan",
		Type:     handoff.TypeReview,
		Escalate: true,
	})
	if res.Allowed || res.ViolationCode != handoff.ViolationInvalidEscalate {
		t.Errorf("non-human escalate on empty policy: got Allowed=%v Code=%q, want ViolationInvalidEscalate", res.Allowed, res.ViolationCode)
	}

	// Restricted allow_escalation_from
	restrictedEsc := handoff.WorkflowPolicy{
		FinalReport: handoff.WorkflowFinalReportPolicy{
			AllowedFrom:         []string{"plan"},
			AllowEscalationFrom: []string{"plan", "review"},
		},
	}
	resDeny := handoff.EvaluateWorkflowGuardDetailed(restrictedEsc, handoff.WorkflowEvalInput{
		FromMode: "dev", ToMode: "human", Type: handoff.TypeReview, Escalate: true,
	})
	if resDeny.Allowed || resDeny.ViolationCode != handoff.ViolationEscalationForbidden {
		t.Errorf("restricted escalation for dev: got Allowed=%v Code=%q, want ViolationEscalationForbidden", resDeny.Allowed, resDeny.ViolationCode)
	}
	resAllow := handoff.EvaluateWorkflowGuardDetailed(restrictedEsc, handoff.WorkflowEvalInput{
		FromMode: "review", ToMode: "human", Type: handoff.TypeReview, Escalate: true,
	})
	if !resAllow.Allowed {
		t.Errorf("restricted escalation for review should be allowed, got %+v", resAllow)
	}

	// strict-4mode: empty sender mode & unknown custom mode must be blocked
	strict := mustPreset(t, handoff.WorkflowPresetStrict4Mode)
	resEmptySender := handoff.EvaluateWorkflowGuardDetailed(strict, handoff.WorkflowEvalInput{
		FromMode: "", ToMode: "dev", Type: handoff.TypeTask,
	})
	if resEmptySender.Allowed || resEmptySender.ViolationCode != handoff.ViolationSenderModeRequired {
		t.Errorf("strict empty sender: got Allowed=%v Code=%q, want ViolationSenderModeRequired", resEmptySender.Allowed, resEmptySender.ViolationCode)
	}
	resCustom := handoff.EvaluateWorkflowGuardDetailed(strict, handoff.WorkflowEvalInput{
		FromMode: "docs", ToMode: "plan", Type: handoff.TypeReview,
	})
	if resCustom.Allowed || resCustom.ViolationCode != handoff.ViolationTransitionDenied {
		t.Errorf("strict unknown mode: got Allowed=%v Code=%q, want ViolationTransitionDenied", resCustom.Allowed, resCustom.ViolationCode)
	}

	// Custom policy: final_report.allowed_from includes plan, but allowed_transitions for plan omits human
	noHumanTrans := handoff.WorkflowPolicy{
		AllowedTransitions: []handoff.WorkflowTransitionRule{
			{From: "plan", To: []string{"dev"}},
		},
		FinalReport: handoff.WorkflowFinalReportPolicy{
			AllowedFrom: []string{"plan"},
		},
	}
	resNoHuman := handoff.EvaluateWorkflowGuardDetailed(noHumanTrans, handoff.WorkflowEvalInput{
		FromMode: "plan", ToMode: "human", Type: handoff.TypeReview,
	})
	if resNoHuman.Allowed || resNoHuman.ViolationCode != handoff.ViolationTransitionDenied {
		t.Errorf("plan->human omitted from allowed_transitions: got Allowed=%v Code=%q, want ViolationTransitionDenied", resNoHuman.Allowed, resNoHuman.ViolationCode)
	}
}

func TestAG17_EvaluateThreadGates_NonCodeCodeInvalidationAndStatuses(t *testing.T) {
	std := mustPreset(t, handoff.WorkflowPresetStandard4Mode)
	strict := mustPreset(t, handoff.WorkflowPresetStrict4Mode)
	base := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)

	// 1. Non-code thread (PLAN -> REVIEW -> PLAN) under standard-4mode:
	// test-verify has when_participated: [dev] -> Applicable=false, Satisfied=true.
	nonCodeItems := []handoff.HandoffItem{
		makeSentTicket("t1", "t1", "plan", "review", handoff.TypeReview, base),
		makeSentTicket("t2", "t1", "review", "plan", handoff.TypeReview, base.Add(time.Minute)),
	}
	resNonCode := handoff.EvaluateWorkflowGuardDetailed(std, handoff.WorkflowEvalInput{
		FromMode: "plan", ToMode: "human", Type: handoff.TypeReview, ThreadItems: nonCodeItems,
	})
	if !resNonCode.Allowed {
		t.Fatalf("non-code thread under standard-4mode should be allowed, got %+v", resNonCode)
	}
	if len(resNonCode.Gates) != 2 || resNonCode.Gates[0].Applicable || !resNonCode.Gates[0].Satisfied || !resNonCode.Gates[1].Applicable || !resNonCode.Gates[1].Satisfied {
		t.Errorf("unexpected non-code gates: %+v", resNonCode.Gates)
	}

	// Same non-code thread under strict-4mode MUST be blocked (no when_participated exemption)
	resStrictNonCode := handoff.EvaluateWorkflowGuardDetailed(strict, handoff.WorkflowEvalInput{
		FromMode: "plan", ToMode: "human", Type: handoff.TypeReview, ThreadItems: nonCodeItems,
	})
	if resStrictNonCode.Allowed || resStrictNonCode.ViolationCode != handoff.ViolationMissingRequiredGates {
		t.Errorf("non-code thread under strict-4mode must be blocked: %+v", resStrictNonCode)
	}

	// 2. Code thread (DEV participated): missing test-verify must block
	codeMissingTest := []handoff.HandoffItem{
		makeSentTicket("t1", "t1", "plan", "dev", handoff.TypeTask, base),
		makeSentTicket("t2", "t1", "dev", "review", handoff.TypeReview, base.Add(time.Minute)),
		makeSentTicket("t3", "t1", "review", "plan", handoff.TypeReview, base.Add(2*time.Minute)),
	}
	resMissingTest := handoff.EvaluateWorkflowGuardDetailed(std, handoff.WorkflowEvalInput{
		FromMode: "plan", ToMode: "human", Type: handoff.TypeReview, ThreadItems: codeMissingTest,
	})
	if resMissingTest.Allowed || resMissingTest.ViolationCode != handoff.ViolationMissingRequiredGates {
		t.Fatalf("code thread missing test-verify must be blocked: %+v", resMissingTest)
	}
	if !resMissingTest.Gates[0].Applicable || resMissingTest.Gates[0].Satisfied {
		t.Errorf("expected test-verify Applicable=true Satisfied=false, got %+v", resMissingTest.Gates[0])
	}

	// 3. pending_approval & rejected tickets MUST NOT satisfy gates AND MUST NOT trigger when_participated
	unapprovedItems := []handoff.HandoffItem{
		{ID: "t1", RootID: "t1", Type: handoff.TypeTask, From: handoff.HandoffNode{Mode: "plan"}, To: handoff.HandoffNode{Mode: "dev"}, Status: handoff.StatusRejected, CreatedAt: base, UpdatedAt: base},
		{ID: "t2", RootID: "t1", Type: handoff.TypeReview, From: handoff.HandoffNode{Mode: "test"}, To: handoff.HandoffNode{Mode: "review"}, Status: handoff.StatusPendingApproval, CreatedAt: base.Add(time.Minute), UpdatedAt: base.Add(time.Minute)},
		{ID: "t3", RootID: "t1", Type: handoff.TypeReview, From: handoff.HandoffNode{Mode: "review"}, To: handoff.HandoffNode{Mode: "plan"}, Status: handoff.StatusRejected, CreatedAt: base.Add(2 * time.Minute), UpdatedAt: base.Add(2 * time.Minute)},
	}
	gatesUnapproved := handoff.EvaluateThreadGates(std, unapprovedItems)
	if gatesUnapproved[0].Applicable {
		t.Errorf("rejected plan->dev should not mark dev as participated (Applicable should be false)")
	}
	if gatesUnapproved[1].Satisfied {
		t.Errorf("rejected review->plan should not satisfy review-approve")
	}

	// 4. REVIEW -> PLAN --type fix or --type reply MUST NOT satisfy review-approve
	reviewNotApprove := []handoff.HandoffItem{
		makeSentTicket("t1", "t1", "plan", "review", handoff.TypeReview, base),
		makeSentTicket("t2", "t1", "review", "plan", handoff.TypeFix, base.Add(time.Minute)),
		makeSentTicket("t3", "t1", "review", "plan", handoff.TypeReply, base.Add(2*time.Minute)),
	}
	gatesNotApprove := handoff.EvaluateThreadGates(std, reviewNotApprove)
	if gatesNotApprove[1].Satisfied {
		t.Errorf("review->plan with fix/reply must NOT satisfy review-approve")
	}

	// 5. Invalidation by fix and task + re-satisfaction + unsorted input determinism
	fullCycleUnsorted := []handoff.HandoffItem{
		// Deliberately out of chronological order
		makeSentTicket("t5", "t1", "review", "dev", handoff.TypeFix, base.Add(4*time.Minute)),
		makeSentTicket("t4", "t1", "review", "plan", handoff.TypeReview, base.Add(3*time.Minute)),
		makeSentTicket("t1", "t1", "plan", "dev", handoff.TypeTask, base),
		makeSentTicket("t3", "t1", "test", "review", handoff.TypeReview, base.Add(2*time.Minute)),
		makeSentTicket("t2", "t1", "dev", "test", handoff.TypeVerify, base.Add(time.Minute)),
	}
	gatesInvalidated := handoff.EvaluateThreadGates(std, fullCycleUnsorted)
	for _, g := range gatesInvalidated {
		if g.Satisfied || !g.Invalidated || g.InvalidatedByTicketID != "t5" {
			t.Errorf("gate %q should be invalidated by t5: %+v", g.Name, g)
		}
	}

	// Pending fix must NOT invalidate already-satisfied gates
	withPendingFix := []handoff.HandoffItem{
		makeSentTicket("t1", "t1", "plan", "dev", handoff.TypeTask, base),
		makeSentTicket("t2", "t1", "test", "review", handoff.TypeReview, base.Add(time.Minute)),
		makeSentTicket("t3", "t1", "review", "plan", handoff.TypeReview, base.Add(2*time.Minute)),
		{ID: "t4", RootID: "t1", Type: handoff.TypeFix, From: handoff.HandoffNode{Mode: "review"}, To: handoff.HandoffNode{Mode: "dev"}, Status: handoff.StatusPendingApproval, CreatedAt: base.Add(3 * time.Minute), UpdatedAt: base.Add(3 * time.Minute)},
	}
	gatesPendingFix := handoff.EvaluateThreadGates(std, withPendingFix)
	for _, g := range gatesPendingFix {
		if !g.Satisfied || g.Invalidated {
			t.Errorf("pending_approval fix must NOT invalidate gate %q: %+v", g.Name, g)
		}
	}

	// Re-verify after fix -> satisfied again with new ticket IDs
	reverified := append(fullCycleUnsorted,
		makeSentTicket("t6", "t1", "test", "review", handoff.TypeVerify, base.Add(5*time.Minute)),
		makeSentTicket("t7", "t1", "review", "plan", handoff.TypeReview, base.Add(6*time.Minute)),
	)
	gatesReverified := handoff.EvaluateThreadGates(std, reverified)
	if !gatesReverified[0].Satisfied || gatesReverified[0].Invalidated || gatesReverified[0].SatisfiedByTicketID != "t6" {
		t.Errorf("test-verify should be re-satisfied by t6: %+v", gatesReverified[0])
	}
	if !gatesReverified[1].Satisfied || gatesReverified[1].Invalidated || gatesReverified[1].SatisfiedByTicketID != "t7" {
		t.Errorf("review-approve should be re-satisfied by t7: %+v", gatesReverified[1])
	}

	// Multi-stage: Stage 2 task invalidates Stage 1 gates
	stage2 := append(reverified,
		makeSentTicket("t8", "t1", "plan", "dev", handoff.TypeTask, base.Add(7*time.Minute)),
	)
	gatesStage2 := handoff.EvaluateThreadGates(std, stage2)
	for _, g := range gatesStage2 {
		if g.Satisfied || !g.Invalidated || g.InvalidatedByTicketID != "t8" {
			t.Errorf("stage 2 task t8 should invalidate gate %q: %+v", g.Name, g)
		}
	}

	// Explicit empty InvalidatedByTypes ([]string{}) disables invalidation
	noInvPolicy := handoff.WorkflowPolicy{
		FinalReport: handoff.WorkflowFinalReportPolicy{
			AllowedFrom: []string{"plan"},
			RequiredGates: []handoff.WorkflowGateRule{
				{Name: "sticky", From: "review", To: "plan", Types: []string{"review"}, InvalidatedByTypes: []string{}},
			},
		},
	}
	gatesSticky := handoff.EvaluateThreadGates(noInvPolicy, []handoff.HandoffItem{
		makeSentTicket("t1", "t1", "review", "plan", handoff.TypeReview, base),
		makeSentTicket("t2", "t1", "review", "dev", handoff.TypeFix, base.Add(time.Minute)),
	})
	if len(gatesSticky) != 1 || !gatesSticky[0].Satisfied || gatesSticky[0].Invalidated {
		t.Errorf("explicit empty InvalidatedByTypes should not invalidate: %+v", gatesSticky)
	}
}

// =============================================================================
// 3. SQLite WorkflowStore & LocalWorkflowClient (Precedence, Drift, Rollback, RO)
// =============================================================================

func TestAG17_WorkflowStoreAndClient_RevisionsRollbackClearAndDrift(t *testing.T) {
	t.Setenv("GUARD_POLICY_PATH", "")
	t.Setenv("HOME", t.TempDir())
	env, wfStore, client := newWorkflowEnv(t, handoff.TrustPolicy{}, nil)
	ctx := context.Background()

	// 1. Fresh workspace: Source=none, Version=0, YAMLDrift=false
	eff, err := client.GetEffective(ctx)
	if err != nil {
		t.Fatalf("GetEffective empty: %v", err)
	}
	if eff.Source != handoff.WorkflowSourceNone || eff.Version != 0 || eff.YAMLDrift || !eff.Policy.IsEmpty() {
		t.Fatalf("unexpected empty effective policy: %+v", eff)
	}

	// 2. Write standard-4mode YAML baseline -> Source=yaml, YAMLDrift=false
	std := mustPreset(t, handoff.WorkflowPresetStandard4Mode)
	stdYAML, err := handoff.FormatWorkflowPolicyYAML(std)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(env.ws, "guard-policy.yaml"), []byte(stdYAML), 0o600); err != nil {
		t.Fatal(err)
	}
	eff, err = client.GetEffective(ctx)
	if err != nil {
		t.Fatalf("GetEffective yaml: %v", err)
	}
	if eff.Source != handoff.WorkflowSourceYAML || eff.Version != 0 || eff.YAMLDrift {
		t.Fatalf("unexpected yaml effective: %+v", eff)
	}

	// 3. Apply DB 'off' preset -> MUST NOT fallback to YAML! YAMLDrift MUST be true!
	rec1, err := client.ApplyPreset(ctx, handoff.WorkflowPresetOff, "human", "disable temporarily")
	if err != nil {
		t.Fatalf("ApplyPreset(off): %v", err)
	}
	if rec1.Version != 1 || rec1.PresetID != handoff.WorkflowPresetOff {
		t.Fatalf("unexpected rec1: %+v", rec1)
	}
	eff, err = client.GetEffective(ctx)
	if err != nil {
		t.Fatalf("GetEffective db off: %v", err)
	}
	if eff.Source != handoff.WorkflowSourceDB || eff.PresetID != handoff.WorkflowPresetOff || !eff.Policy.IsEmpty() || !eff.YAMLDrift {
		t.Fatalf("DB off must override YAML without fallback and set YAMLDrift=true: %+v", eff)
	}

	// 4. ImportFromYAML -> v2, matches YAML -> YAMLDrift=false
	rec2, err := client.ImportFromYAML(ctx, "human", "import baseline")
	if err != nil {
		t.Fatalf("ImportFromYAML: %v", err)
	}
	if rec2.Version != 2 {
		t.Fatalf("expected v2, got v%d", rec2.Version)
	}
	eff, err = client.GetEffective(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if eff.Source != handoff.WorkflowSourceDB || eff.Version != 2 || eff.YAMLDrift {
		t.Fatalf("after ImportFromYAML expected YAMLDrift=false: %+v", eff)
	}

	// 5. Apply strict-4mode -> v3, YAMLDrift=true
	rec3, err := client.ApplyPreset(ctx, handoff.WorkflowPresetStrict4Mode, "human", "strict")
	if err != nil {
		t.Fatalf("ApplyPreset(strict): %v", err)
	}
	if rec3.Version != 3 {
		t.Fatalf("expected v3, got v%d", rec3.Version)
	}

	// 6. Rollback to v1 -> immutable v4, default note "rollback to v1"
	rec4, err := client.Rollback(ctx, 1, "human", "")
	if err != nil {
		t.Fatalf("Rollback(1): %v", err)
	}
	if rec4.Version != 4 || rec4.PresetID != handoff.WorkflowPresetOff || rec4.Note != "rollback to v1" {
		t.Fatalf("unexpected rollback rec4: %+v", rec4)
	}
	// Non-existent rollback version -> ErrNotFound
	if _, err := client.Rollback(ctx, 999, "human", ""); !errors.Is(err, handoff.ErrNotFound) {
		t.Errorf("Rollback(999): want ErrNotFound, got %v", err)
	}

	// 7. Revisions list must preserve all 4 versions in descending order
	revs, err := client.ListRevisions(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(revs) != 4 || revs[0].Version != 4 || revs[3].Version != 1 {
		t.Fatalf("unexpected revisions order/count: %+v", revs)
	}

	// 8. Append audit logs and test ClearWorkflowConfig / ResetToYAML preserves revisions & audits
	if err := wfStore.AppendWorkflowAudit(ctx, handoff.WorkflowAuditEntry{
		FromMode: "test", ToMode: "plan", HandoffType: "review", Decision: "deny",
		ViolationCode: handoff.ViolationTransitionDenied, PolicyVersion: 3, PolicySource: handoff.WorkflowSourceDB,
	}); err != nil {
		t.Fatal(err)
	}
	effReset, err := client.ResetToYAML(ctx)
	if err != nil {
		t.Fatalf("ResetToYAML: %v", err)
	}
	if effReset.Source != handoff.WorkflowSourceYAML || effReset.Version != 0 {
		t.Fatalf("after ResetToYAML expected yaml source: %+v", effReset)
	}
	revsAfter, err := client.ListRevisions(ctx, 10)
	if err != nil || len(revsAfter) != 4 {
		t.Fatalf("ResetToYAML must preserve revisions: len=%d err=%v", len(revsAfter), err)
	}
	auditsAfter, err := client.ListAudits(ctx, "deny", 10)
	if err != nil || len(auditsAfter) != 1 {
		t.Fatalf("ResetToYAML must preserve audit logs: len=%d err=%v", len(auditsAfter), err)
	}

	// 9. Saving again after ClearWorkflowConfig must issue v5 (never reset to v1)
	rec5, err := client.ApplyPreset(ctx, handoff.WorkflowPresetStandard4Mode, "human", "re-enable")
	if err != nil {
		t.Fatalf("ApplyPreset after reset: %v", err)
	}
	if rec5.Version != 5 {
		t.Fatalf("version after ClearWorkflowConfig must continue monotonically to v5, got v%d", rec5.Version)
	}
}

func TestAG17_ReadOnlyWorkflowClient_NoDBCreation(t *testing.T) {
	t.Setenv("GUARD_POLICY_PATH", "")
	t.Setenv("HOME", t.TempDir())
	ws := t.TempDir()
	dbPath := filepath.Join(ws, ".guard", "state.db")

	client, err := handoff.NewLocalWorkflowClient(nil, nil, ws)
	if err != nil {
		t.Fatalf("NewLocalWorkflowClient(nil, nil, ws): %v", err)
	}
	ctx := context.Background()

	// All read operations must succeed without creating .guard/state.db
	if eff, err := client.GetEffective(ctx); err != nil || eff.Source != handoff.WorkflowSourceNone {
		t.Fatalf("GetEffective RO: eff=%+v err=%v", eff, err)
	}
	if _, err := client.ExportYAML(ctx); err != nil {
		t.Fatalf("ExportYAML RO: %v", err)
	}
	if _, _, err := client.Simulate(ctx, handoff.WorkflowEvalInput{FromMode: "test", ToMode: "plan", Type: handoff.TypeReview}); err != nil {
		t.Fatalf("Simulate RO: %v", err)
	}
	if revs, err := client.ListRevisions(ctx, 10); err != nil || len(revs) != 0 {
		t.Fatalf("ListRevisions RO: len=%d err=%v", len(revs), err)
	}
	if audits, err := client.ListAudits(ctx, "", 10); err != nil || len(audits) != 0 {
		t.Fatalf("ListAudits RO: len=%d err=%v", len(audits), err)
	}
	if cnt, err := client.CountRecentDenies(ctx, 24*time.Hour); err != nil || cnt != 0 {
		t.Fatalf("CountRecentDenies RO: cnt=%d err=%v", cnt, err)
	}
	if id, err := client.LatestAuditID(ctx); err != nil || id != 0 {
		t.Fatalf("LatestAuditID RO: id=%d err=%v", id, err)
	}

	// Write operations must return error cleanly (no panic)
	if _, err := client.ApplyPreset(ctx, handoff.WorkflowPresetStandard4Mode, "human", ""); err == nil {
		t.Errorf("ApplyPreset on RO client should return error")
	}
	if _, err := client.ResetToYAML(ctx); err == nil {
		t.Errorf("ResetToYAML on RO client should return error")
	}

	if _, err := os.Stat(dbPath); !os.IsNotExist(err) {
		t.Errorf("Read-Only WorkflowClient must NOT create %s (stat err=%v)", dbPath, err)
	}
}

// =============================================================================
// 4. Coordinator Integration: Zero Side-Effect, SessionID Bypass, HOTL, Fail-Closed
// =============================================================================

func TestAG17_Coordinator_ZeroSideEffectAndHOTLIsolation(t *testing.T) {
	t.Setenv("GUARD_POLICY_PATH", "")
	t.Setenv("HOME", t.TempDir())
	env, _, client := newWorkflowEnv(t, handoff.TrustPolicy{DefaultApproval: "auto"}, nil)
	ctx := context.Background()

	// Enable HOTL runtime override (default_approval: auto)
	if _, err := handoff.SaveTrustOverride(env.ws, handoff.TrustOverride{
		StrictHITL:      false,
		DefaultApproval: "auto",
	}); err != nil {
		t.Fatalf("SaveTrustOverride: %v", err)
	}

	// Enable standard-4mode in DB
	if _, err := client.ApplyPreset(ctx, handoff.WorkflowPresetStandard4Mode, "human", "enable"); err != nil {
		t.Fatal(err)
	}

	// 1. Blocked transition (TEST -> PLAN) under HOTL: must fail, zero tickets, zero board files, 1 deny audit
	_, err := env.coord.Send(ctx, handoff.SendRequest{
		Type:    handoff.TypeReview,
		From:    handoff.HandoffNode{Mode: "test"},
		To:      handoff.HandoffNode{Mode: "plan"},
		Summary: "should be blocked",
		Actor:   "test",
	})
	if !errors.Is(err, handoff.ErrWorkflowViolation) {
		t.Fatalf("TEST -> PLAN under HOTL: want ErrWorkflowViolation, got %v", err)
	}

	items, err := env.store.List(ctx, handoff.ListFilter{})
	if err != nil || len(items) != 0 {
		t.Fatalf("Zero Side-Effect violated: store has %d items (err=%v)", len(items), err)
	}
	if entries, err := os.ReadDir(env.boardDir); err == nil && len(entries) != 0 {
		t.Fatalf("Zero Side-Effect violated: board dir has %d files", len(entries))
	}
	audits, err := client.ListAudits(ctx, "deny", 10)
	if err != nil || len(audits) != 1 || audits[0].ViolationCode != handoff.ViolationTransitionDenied {
		t.Fatalf("expected 1 deny audit with transition_denied, got %+v (err=%v)", audits, err)
	}

	// 2. Escalation to human under HOTL: allowed by Workflow Guard, stays pending_approval, recorded as allow audit
	escItem, err := env.coord.Send(ctx, handoff.SendRequest{
		Type:     handoff.TypeReview,
		From:     handoff.HandoffNode{Mode: "test"},
		To:       handoff.HandoffNode{Mode: "human"},
		Summary:  "blocker escalation",
		Actor:    "test",
		Escalate: true,
	})
	if err != nil {
		t.Fatalf("TEST -> human --escalate failed: %v", err)
	}
	if escItem.Status != handoff.StatusPendingApproval {
		t.Errorf("escalation to human must stay pending_approval, got %s", escItem.Status)
	}
	if escItem.Details == nil || !escItem.Details.Escalation {
		t.Errorf("escalation ticket must set Details.Escalation=true, got %+v", escItem.Details)
	}
	allowAudits, err := client.ListAudits(ctx, "allow", 10)
	if err != nil || len(allowAudits) != 1 || !allowAudits[0].Escalate {
		t.Fatalf("expected 1 allow audit with Escalate=true, got %+v (err=%v)", allowAudits, err)
	}
}

func TestAG17_Coordinator_SessionIDResolutionAndMismatchProtection(t *testing.T) {
	t.Setenv("GUARD_POLICY_PATH", "")
	t.Setenv("HOME", t.TempDir())
	env, _, client := newWorkflowEnv(t, handoff.TrustPolicy{}, nil)
	ctx := context.Background()

	if _, err := client.ApplyPreset(ctx, handoff.WorkflowPresetStandard4Mode, "human", "enable"); err != nil {
		t.Fatal(err)
	}

	// Register a PLAN session in this workspace
	planSess := &session.Session{
		ID:        "plan-sess-1",
		Mode:      "PLAN",
		PID:       os.Getpid(),
		Workspace: env.ws,
	}
	if err := env.sessMgr.Create(planSess); err != nil {
		t.Fatalf("Create plan session: %v", err)
	}

	// 1. TEST -> SessionID(plan) with empty Mode must be resolved to "plan" and BLOCKED
	_, err := env.coord.Send(ctx, handoff.SendRequest{
		Type:    handoff.TypeReview,
		From:    handoff.HandoffNode{Mode: "test"},
		To:      handoff.HandoffNode{SessionID: planSess.ID},
		Summary: "bypass via session id",
	})
	if !errors.Is(err, handoff.ErrWorkflowViolation) {
		t.Fatalf("TEST -> plan session ID: want ErrWorkflowViolation, got %v", err)
	}

	// 2. P2-1 regression: TEST -> {Mode: "review", SessionID: planSess.ID} (spoofed Mode!)
	// SessionID must take precedence over Mode, resolving to "plan" and BLOCKING!
	_, err = env.coord.Send(ctx, handoff.SendRequest{
		Type:    handoff.TypeReview,
		From:    handoff.HandoffNode{Mode: "test"},
		To:      handoff.HandoffNode{Mode: "review", SessionID: planSess.ID},
		Summary: "spoofed mode with plan session id",
	})
	if !errors.Is(err, handoff.ErrWorkflowViolation) {
		t.Fatalf("TEST -> spoofed Mode=review + plan SessionID: want ErrWorkflowViolation, got %v", err)
	}

	// 3. Unresolved SessionID target -> Fail-Closed
	_, err = env.coord.Send(ctx, handoff.SendRequest{
		Type:    handoff.TypeReview,
		From:    handoff.HandoffNode{Mode: "test"},
		To:      handoff.HandoffNode{SessionID: "deadbeef"},
		Summary: "unknown session id",
	})
	if !errors.Is(err, handoff.ErrWorkflowViolation) {
		t.Fatalf("TEST -> unresolved session ID: want ErrWorkflowViolation, got %v", err)
	}
}

func TestAG17_Coordinator_FailClosedOnCorruptYAMLAndListThreadError(t *testing.T) {
	t.Setenv("GUARD_POLICY_PATH", "")
	t.Setenv("HOME", t.TempDir())

	// 1. Corrupt YAML with no DB config -> Fail-Closed
	env, _, _ := newWorkflowEnv(t, handoff.TrustPolicy{}, nil)
	ctx := context.Background()
	if err := os.WriteFile(filepath.Join(env.ws, "guard-policy.yaml"), []byte("workflow:\n  allowed_transitions: [corrupt\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := env.coord.Send(ctx, handoff.SendRequest{
		Type:    handoff.TypeTask,
		From:    handoff.HandoffNode{Mode: "plan"},
		To:      handoff.HandoffNode{Mode: "dev"},
		Summary: "corrupt yaml fail-closed",
	})
	if !errors.Is(err, handoff.ErrWorkflowViolation) {
		t.Fatalf("corrupt YAML: want ErrWorkflowViolation, got %v", err)
	}

	// 2. ListThread error during final report gate check -> Fail-Closed
	ws2 := t.TempDir()
	dbPath2 := filepath.Join(ws2, ".guard", "state.db")
	baseStore, err := handoff.NewSQLiteStore(dbPath2)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = baseStore.Close() })
	board2, err := handoff.NewMarkdownBoardWriter(filepath.Join(ws2, ".guard", "board"))
	if err != nil {
		t.Fatal(err)
	}
	sessMgr2 := session.NewManager(filepath.Join(t.TempDir(), "sessions"))
	std := mustPreset(t, handoff.WorkflowPresetStandard4Mode)

	wrapped := &failListThreadStore{Store: baseStore}
	coord2, err := handoff.NewCoordinatorWithWorkflow(wrapped, board2, sessMgr2, ws2, []string{"plan", "dev", "test", "review"}, handoff.TrustPolicy{}, &std, nil)
	if err != nil {
		t.Fatal(err)
	}

	root, err := coord2.Send(ctx, handoff.SendRequest{
		Type: handoff.TypeTask, From: handoff.HandoffNode{Mode: "plan"}, To: handoff.HandoffNode{Mode: "dev"}, Summary: "root",
	})
	if err != nil {
		t.Fatalf("Send root: %v", err)
	}
	// Inject ListThread failure
	wrapped.listErr = errors.New("simulated sqlite read error")
	_, err = coord2.Send(ctx, handoff.SendRequest{
		ThreadID: root.ID,
		Type:     handoff.TypeReview,
		From:     handoff.HandoffNode{Mode: "plan"},
		To:       handoff.HandoffNode{Mode: "human"},
		Summary:  "final report during list error",
	})
	if !errors.Is(err, handoff.ErrWorkflowViolation) {
		t.Fatalf("ListThread failure on final report: want ErrWorkflowViolation, got %v", err)
	}
}

// =============================================================================
// 5. Prompt Injection (Envelope & Wakeup) & Backward Compatibility
// =============================================================================

func TestAG17_PromptInjection_EnvelopeWakeupAndBackwardCompat(t *testing.T) {
	t.Setenv("GUARD_POLICY_PATH", "")
	t.Setenv("HOME", t.TempDir())

	// 1. Disabled workflow -> Envelope & Wakeup unchanged (no <workflow_guard>, no [WORKFLOW:])
	envOff, _, _ := newWorkflowEnv(t, handoff.TrustPolicy{}, nil)
	ctx := context.Background()

	sockOff := envOff.sessMgr.SocketPath("test-off-1")
	if err := os.MkdirAll(filepath.Dir(sockOff), 0o700); err != nil {
		t.Fatal(err)
	}
	pushOff := startAG11PushServer(t, sockOff)
	sessOff := &session.Session{
		ID:                "test-off-1",
		Mode:              "TEST",
		PID:               os.Getpid(),
		Workspace:         envOff.ws,
		ControlSocketPath: sockOff,
	}
	if err := envOff.sessMgr.Create(sessOff); err != nil {
		t.Fatal(err)
	}

	itemOff, err := envOff.coord.Send(ctx, handoff.SendRequest{
		Type: handoff.TypeVerify, From: handoff.HandoffNode{Mode: "dev"}, To: handoff.HandoffNode{Mode: "test"}, Summary: "no workflow",
	})
	if err != nil {
		t.Fatal(err)
	}
	appOff, err := envOff.coord.Approve(ctx, itemOff.ID, "", "human")
	if err != nil {
		t.Fatal(err)
	}
	envBytesOff, err := os.ReadFile(appOff.InboxPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(envBytesOff), "<workflow_guard") {
		t.Errorf("disabled workflow must NOT inject <workflow_guard> into envelope:\n%s", string(envBytesOff))
	}
	select {
	case wakeup := <-pushOff:
		if strings.Contains(wakeup, "[WORKFLOW:") {
			t.Errorf("disabled workflow must NOT inject [WORKFLOW:] into wakeup: %q", wakeup)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for wakeup push (off)")
	}

	// 2. Enabled standard-4mode -> Envelope has <workflow_guard>, Wakeup has [WORKFLOW:]
	envOn, _, clientOn := newWorkflowEnv(t, handoff.TrustPolicy{}, nil)
	if _, err := clientOn.ApplyPreset(ctx, handoff.WorkflowPresetStandard4Mode, "human", "enable"); err != nil {
		t.Fatal(err)
	}
	sockOn := envOn.sessMgr.SocketPath("test-on-1")
	if err := os.MkdirAll(filepath.Dir(sockOn), 0o700); err != nil {
		t.Fatal(err)
	}
	pushOn := startAG11PushServer(t, sockOn)
	sessOn := &session.Session{
		ID:                "test-on-1",
		Mode:              "TEST",
		PID:               os.Getpid(),
		Workspace:         envOn.ws,
		ControlSocketPath: sockOn,
	}
	if err := envOn.sessMgr.Create(sessOn); err != nil {
		t.Fatal(err)
	}

	itemOn, err := envOn.coord.Send(ctx, handoff.SendRequest{
		Type: handoff.TypeVerify, From: handoff.HandoffNode{Mode: "dev"}, To: handoff.HandoffNode{Mode: "test"}, Summary: "with workflow",
	})
	if err != nil {
		t.Fatal(err)
	}
	appOn, err := envOn.coord.Approve(ctx, itemOn.ID, "", "human")
	if err != nil {
		t.Fatal(err)
	}
	envBytesOn, err := os.ReadFile(appOn.InboxPath)
	if err != nil {
		t.Fatal(err)
	}
	envStr := string(envBytesOn)
	if !strings.Contains(envStr, "<workflow_guard") || !strings.Contains(envStr, `mode="test"`) {
		t.Errorf("enabled workflow must inject <workflow_guard mode=\"test\">:\n%s", envStr)
	}
	select {
	case wakeup := <-pushOn:
		if !strings.Contains(wakeup, "[WORKFLOW:") {
			t.Errorf("enabled workflow must inject [WORKFLOW:] into wakeup: %q", wakeup)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for wakeup push (on)")
	}

	// 3. Escalation board & envelope formatting
	escItem, err := envOn.coord.Send(ctx, handoff.SendRequest{
		Type: handoff.TypeReview, From: handoff.HandoffNode{Mode: "test"}, To: handoff.HandoffNode{Mode: "human"},
		Summary: "escalation display check", Escalate: true,
	})
	if err != nil {
		t.Fatalf("Send escalate: %v", err)
	}
	boardBytes, err := os.ReadFile(escItem.BoardPath)
	if err != nil {
		t.Fatalf("read board: %v", err)
	}
	if !strings.Contains(string(boardBytes), "ESCALATION") {
		t.Errorf("board entry for escalation ticket should contain ESCALATION:\n%s", string(boardBytes))
	}
	formattedEnv, err := handoff.FormatEnvelope(escItem, false)
	if err != nil {
		t.Fatalf("FormatEnvelope: %v", err)
	}
	if !strings.Contains(formattedEnv, "에스컬레이션") {
		t.Errorf("envelope for escalation ticket should mention 에스컬레이션:\n%s", formattedEnv)
	}
}

func TestAG17_ConcurrentWorkflowOperations_RaceFree(t *testing.T) {
	t.Setenv("GUARD_POLICY_PATH", "")
	t.Setenv("HOME", t.TempDir())
	env, _, client := newWorkflowEnv(t, handoff.TrustPolicy{}, nil)
	ctx := context.Background()

	if _, err := client.ApplyPreset(ctx, handoff.WorkflowPresetStandard4Mode, "human", "init"); err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			for j := 0; j < 5; j++ {
				if idx%2 == 0 {
					_, _ = env.coord.Send(ctx, handoff.SendRequest{
						Type:    handoff.TypeReview,
						From:    handoff.HandoffNode{Mode: "test"},
						To:      handoff.HandoffNode{Mode: "plan"},
						Summary: "concurrent deny",
					})
				} else {
					_, _ = client.GetEffective(ctx)
					_, _ = client.ListAudits(ctx, "deny", 10)
				}
			}
		}(i)
	}
	wg.Wait()

	audits, err := client.ListAudits(ctx, "deny", 100)
	if err != nil {
		t.Fatalf("ListAudits after concurrent denies: %v", err)
	}
	if len(audits) != 15 {
		t.Errorf("expected 15 deny audits from 3 goroutines x 5 sends, got %d", len(audits))
	}
}

// =============================================================================
// 6. Adversarial Edge-Case & Boundary Tests (Bug Hunting)
// =============================================================================

func TestAG17_Adversarial_EmptyInvalidatedByTypesRoundTrip(t *testing.T) {
	t.Setenv("GUARD_POLICY_PATH", "")
	t.Setenv("HOME", t.TempDir())
	_, _, client := newWorkflowEnv(t, handoff.TrustPolicy{}, nil)
	ctx := context.Background()

	// Contract in model.go:
	// InvalidatedByTypes []string // nil -> default ["fix", "task"]; empty slice -> no invalidation
	noInvPolicy := handoff.WorkflowPolicy{
		FinalReport: handoff.WorkflowFinalReportPolicy{
			AllowedFrom: []string{"plan"},
			RequiredGates: []handoff.WorkflowGateRule{
				{
					Name:               "sticky-review",
					From:               "review",
					To:                 "plan",
					Types:              []string{"review"},
					InvalidatedByTypes: []string{}, // explicit empty slice = NO invalidation
				},
			},
		},
	}

	// 1. SQLite Save -> GetEffective round-trip must preserve "no invalidation" semantics!
	if _, err := client.Save(ctx, handoff.WorkflowPresetCustom, noInvPolicy, "human", "sticky gate"); err != nil {
		t.Fatalf("Save noInvPolicy: %v", err)
	}
	eff, err := client.GetEffective(ctx)
	if err != nil {
		t.Fatalf("GetEffective: %v", err)
	}
	base := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	items := []handoff.HandoffItem{
		makeSentTicket("t1", "t1", "review", "plan", handoff.TypeReview, base),
		makeSentTicket("t2", "t1", "review", "dev", handoff.TypeFix, base.Add(time.Minute)),
	}
	gatesDB := handoff.EvaluateThreadGates(eff.Policy, items)
	if len(gatesDB) != 1 || !gatesDB[0].Satisfied || gatesDB[0].Invalidated {
		t.Errorf("BUG: SQLite round-trip lost empty InvalidatedByTypes ([]string{} -> nil), causing fix to invalidate gate: %+v", gatesDB)
	}

	// 2. YAML Export -> Load round-trip must also preserve "no invalidation" semantics!
	yml, err := handoff.FormatWorkflowPolicyYAML(noInvPolicy)
	if err != nil {
		t.Fatalf("FormatWorkflowPolicyYAML: %v", err)
	}
	ws := t.TempDir()
	if err := os.WriteFile(filepath.Join(ws, "guard-policy.yaml"), []byte(yml), 0o600); err != nil {
		t.Fatal(err)
	}
	loaded, found, err := handoff.LoadWorkflowPolicyFromYAML(ws)
	if err != nil || !found {
		t.Fatalf("LoadWorkflowPolicyFromYAML: found=%v err=%v", found, err)
	}
	gatesYAML := handoff.EvaluateThreadGates(loaded, items)
	if len(gatesYAML) != 1 || !gatesYAML[0].Satisfied || gatesYAML[0].Invalidated {
		t.Errorf("BUG: YAML round-trip lost empty InvalidatedByTypes ([]string{} -> nil), causing fix to invalidate gate: %+v\nyaml:\n%s", gatesYAML, yml)
	}

	// 3. Wire-struct field completeness check: ensure WhenParticipated, Hint, To, Types are NOT dropped when InvalidatedByTypes == []string{}
	richNoInv := handoff.WorkflowPolicy{
		FinalReport: handoff.WorkflowFinalReportPolicy{
			AllowedFrom: []string{"plan"},
			RequiredGates: []handoff.WorkflowGateRule{
				{
					Name:               "rich-sticky",
					From:               "test",
					To:                 "review",
					Types:              []string{"review", "verify"},
					WhenParticipated:   []string{"dev"},
					InvalidatedByTypes: []string{},
					Hint:               "keep all fields",
				},
			},
		},
	}
	recRich, err := client.Save(ctx, handoff.WorkflowPresetCustom, richNoInv, "human", "rich sticky")
	if err != nil {
		t.Fatalf("Save richNoInv: %v", err)
	}
	// Rollback after overwriting with another preset must also preserve all fields + []string{}
	if _, err := client.ApplyPreset(ctx, handoff.WorkflowPresetStandard4Mode, "human", "overwrite"); err != nil {
		t.Fatal(err)
	}
	if _, err := client.Rollback(ctx, recRich.Version, "human", "restore rich sticky"); err != nil {
		t.Fatalf("Rollback to richNoInv: %v", err)
	}
	effRich, err := client.GetEffective(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(effRich.Policy.FinalReport.RequiredGates) != 1 {
		t.Fatalf("expected 1 gate after rollback, got %d", len(effRich.Policy.FinalReport.RequiredGates))
	}
	g := effRich.Policy.FinalReport.RequiredGates[0]
	if g.Name != "rich-sticky" || g.From != "test" || g.To != "review" || len(g.Types) != 2 || len(g.WhenParticipated) != 1 || g.WhenParticipated[0] != "dev" || g.Hint != "keep all fields" || g.InvalidatedByTypes == nil || len(g.InvalidatedByTypes) != 0 {
		t.Errorf("BUG: wire struct dropped or altered fields on empty InvalidatedByTypes round-trip/rollback: %+v", g)
	}

	// 4. YAMLDrift must distinguish DB(InvalidatedByTypes: []string{}) from YAML(omitted/nil)
	wsDrift := t.TempDir()
	dbDrift := filepath.Join(wsDrift, ".guard", "state.db")
	stDrift, err := handoff.NewSQLiteStore(dbDrift)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = stDrift.Close() })
	clDrift, err := handoff.NewLocalWorkflowClient(stDrift, stDrift.(handoff.WorkflowStore), wsDrift)
	if err != nil {
		t.Fatal(err)
	}
	nilInvYAML, err := handoff.FormatWorkflowPolicyYAML(handoff.WorkflowPolicy{
		FinalReport: handoff.WorkflowFinalReportPolicy{
			AllowedFrom: []string{"plan"},
			RequiredGates: []handoff.WorkflowGateRule{
				{Name: "g1", From: "review", To: "plan", Types: []string{"review"}, InvalidatedByTypes: nil},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(nilInvYAML, "invalidated_by_types") {
		t.Errorf("nil InvalidatedByTypes should be omitted in YAML, got:\n%s", nilInvYAML)
	}
	if err := os.WriteFile(filepath.Join(wsDrift, "guard-policy.yaml"), []byte(nilInvYAML), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := clDrift.Save(ctx, handoff.WorkflowPresetCustom, handoff.WorkflowPolicy{
		FinalReport: handoff.WorkflowFinalReportPolicy{
			AllowedFrom: []string{"plan"},
			RequiredGates: []handoff.WorkflowGateRule{
				{Name: "g1", From: "review", To: "plan", Types: []string{"review"}, InvalidatedByTypes: []string{}},
			},
		},
	}, "human", "empty inv"); err != nil {
		t.Fatal(err)
	}
	effDrift, err := clDrift.GetEffective(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !effDrift.YAMLDrift {
		t.Errorf("expected YAMLDrift=true when DB has InvalidatedByTypes=[]string{} and YAML omits it")
	}

	// 5. Wildcard gate (empty To, empty Types) & WhenParticipated matching From-only
	wildPolicy := handoff.WorkflowPolicy{
		FinalReport: handoff.WorkflowFinalReportPolicy{
			AllowedFrom: []string{"plan"},
			RequiredGates: []handoff.WorkflowGateRule{
				{Name: "any-review-out", From: "review", To: "", Types: nil, WhenParticipated: []string{"dev"}},
			},
		},
	}
	fromOnlyItems := []handoff.HandoffItem{
		makeSentTicket("w1", "w1", "dev", "plan", handoff.TypeReview, base),
		makeSentTicket("w2", "w1", "review", "test", handoff.TypeFix, base.Add(time.Minute)),
	}
	wildGates := handoff.EvaluateThreadGates(wildPolicy, fromOnlyItems)
	if len(wildGates) != 1 || !wildGates[0].Applicable || !wildGates[0].Satisfied {
		t.Errorf("wildcard gate with dev From-only participation should be Applicable=true Satisfied=true, got %+v", wildGates)
	}
}

func TestAG17_Adversarial_CoordinatorEdgeCases(t *testing.T) {
	t.Setenv("GUARD_POLICY_PATH", "")
	t.Setenv("HOME", t.TempDir())
	env, _, client := newWorkflowEnv(t, handoff.TrustPolicy{}, nil)
	ctx := context.Background()

	if _, err := client.ApplyPreset(ctx, handoff.WorkflowPresetStandard4Mode, "human", "enable"); err != nil {
		t.Fatal(err)
	}

	// 1. Brand-new thread PLAN -> human (non-escalate) must be blocked (review-approve missing)
	_, err := env.coord.Send(ctx, handoff.SendRequest{
		Type:    handoff.TypeReview,
		From:    handoff.HandoffNode{Mode: "plan"},
		To:      handoff.HandoffNode{Mode: "human"},
		Summary: "premature final report on new thread",
	})
	if !errors.Is(err, handoff.ErrWorkflowViolation) {
		t.Errorf("brand-new thread PLAN -> human must be blocked by missing review-approve, got err=%v", err)
	}

	// 2. Cross-workspace SessionID must NOT resolve in this workspace (Fail-Closed)
	otherWS := t.TempDir()
	otherSess := &session.Session{
		ID:        "other-ws-review-1",
		Mode:      "REVIEW",
		PID:       os.Getpid(),
		Workspace: otherWS,
	}
	if err := env.sessMgr.Create(otherSess); err != nil {
		t.Fatal(err)
	}
	_, err = env.coord.Send(ctx, handoff.SendRequest{
		Type:    handoff.TypeReview,
		From:    handoff.HandoffNode{Mode: "test"},
		To:      handoff.HandoffNode{SessionID: otherSess.ID},
		Summary: "cross-workspace session id",
	})
	if !errors.Is(err, handoff.ErrWorkflowViolation) {
		t.Errorf("cross-workspace SessionID target should fail-closed with ErrWorkflowViolation, got err=%v", err)
	}

	// 3. Spoofed From.Mode with TEST SessionID trying to send to PLAN -> SessionID precedence must block!
	testSess := &session.Session{
		ID:        "test-sess-spoof-1",
		Mode:      "TEST",
		PID:       os.Getpid(),
		Workspace: env.ws,
	}
	if err := env.sessMgr.Create(testSess); err != nil {
		t.Fatal(err)
	}
	_, err = env.coord.Send(ctx, handoff.SendRequest{
		Type:    handoff.TypeReview,
		From:    handoff.HandoffNode{Mode: "plan", SessionID: testSess.ID},
		To:      handoff.HandoffNode{Mode: "plan"},
		Summary: "spoofed sender mode with test session id",
	})
	if !errors.Is(err, handoff.ErrWorkflowViolation) {
		t.Errorf("spoofed From.Mode=plan + TEST SessionID -> plan must be blocked, got err=%v", err)
	}

	// 4. Full code thread using ParentID alias (legacy) for final report -> must resolve rootID and ALLOW!
	t1, err := env.coord.Send(ctx, handoff.SendRequest{
		Type: handoff.TypeTask, From: handoff.HandoffNode{Mode: "plan"}, To: handoff.HandoffNode{Mode: "dev"}, Summary: "step1",
	})
	if err != nil {
		t.Fatalf("t1: %v", err)
	}
	if _, err := env.coord.Approve(ctx, t1.ID, "", "human"); err != nil {
		t.Fatal(err)
	}
	t2, err := env.coord.Send(ctx, handoff.SendRequest{
		ThreadID: t1.ID, Type: handoff.TypeVerify, From: handoff.HandoffNode{Mode: "dev"}, To: handoff.HandoffNode{Mode: "test"}, Summary: "step2",
	})
	if err != nil {
		t.Fatalf("t2: %v", err)
	}
	if _, err := env.coord.Approve(ctx, t2.ID, "", "human"); err != nil {
		t.Fatal(err)
	}
	t3, err := env.coord.Send(ctx, handoff.SendRequest{
		ThreadID: t1.ID, Type: handoff.TypeReview, From: handoff.HandoffNode{Mode: "test"}, To: handoff.HandoffNode{Mode: "review"}, Summary: "step3",
	})
	if err != nil {
		t.Fatalf("t3: %v", err)
	}
	if _, err := env.coord.Approve(ctx, t3.ID, "", "human"); err != nil {
		t.Fatal(err)
	}
	t4, err := env.coord.Send(ctx, handoff.SendRequest{
		ThreadID: t1.ID, Type: handoff.TypeReview, From: handoff.HandoffNode{Mode: "review"}, To: handoff.HandoffNode{Mode: "plan"}, Summary: "step4",
	})
	if err != nil {
		t.Fatalf("t4: %v", err)
	}
	if _, err := env.coord.Approve(ctx, t4.ID, "", "human"); err != nil {
		t.Fatal(err)
	}
	// Send final report using ParentID (t4.ID) instead of ThreadID (t1.ID)
	t5, err := env.coord.Send(ctx, handoff.SendRequest{
		ParentID: t4.ID, Type: handoff.TypeReview, From: handoff.HandoffNode{Mode: "plan"}, To: handoff.HandoffNode{Mode: "human"}, Summary: "final via parent_id",
	})
	if err != nil {
		t.Errorf("final report via ParentID alias should succeed when thread gates are satisfied, got err=%v", err)
	} else if t5.RootID != t1.ID {
		t.Errorf("expected RootID=%s, got %s", t1.ID, t5.RootID)
	}

	// 5. Simulate with ThreadID loads thread items automatically
	simRes, _, err := client.Simulate(ctx, handoff.WorkflowEvalInput{
		FromMode: "plan", ToMode: "human", Type: handoff.TypeReview, ThreadID: t1.ID,
	})
	if err != nil {
		t.Fatalf("Simulate with ThreadID: %v", err)
	}
	if !simRes.Allowed {
		t.Errorf("Simulate(plan->human, thread=%s) should be allowed, got %+v", t1.ID, simRes)
	}

	// 6. Legacy statuses and equal-timestamp determinism in EvaluateThreadGates
	sameTime := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	std := mustPreset(t, handoff.WorkflowPresetStandard4Mode)
	legacyItems := []handoff.HandoffItem{
		{ID: "a1", RootID: "a1", Type: handoff.TypeTask, From: handoff.HandoffNode{Mode: "plan"}, To: handoff.HandoffNode{Mode: "dev"}, Status: handoff.StatusDelivered, CreatedAt: sameTime, UpdatedAt: sameTime},
		{ID: "a3", RootID: "a1", Type: handoff.TypeFix, From: handoff.HandoffNode{Mode: "review"}, To: handoff.HandoffNode{Mode: "dev"}, Status: handoff.StatusResolved, CreatedAt: sameTime, UpdatedAt: sameTime},
		{ID: "a2", RootID: "a1", Type: handoff.TypeReview, From: handoff.HandoffNode{Mode: "test"}, To: handoff.HandoffNode{Mode: "review"}, Status: handoff.StatusApproved, CreatedAt: sameTime, UpdatedAt: sameTime},
	}
	legacyGates := handoff.EvaluateThreadGates(std, legacyItems)
	// a1 (dev participated), a2 (test->review satisfies), a3 (fix invalidates a2) because ID ASC: a1 < a2 < a3
	if !legacyGates[0].Applicable || legacyGates[0].Satisfied || !legacyGates[0].Invalidated || legacyGates[0].InvalidatedByTicketID != "a3" {
		t.Errorf("equal-timestamp + legacy status gate eval unexpected: %+v", legacyGates[0])
	}
}

func TestAG17_BuildWorkflowPromptContext_AllModes(t *testing.T) {
	std := mustPreset(t, handoff.WorkflowPresetStandard4Mode)

	// Disabled
	ctxOff := handoff.BuildWorkflowPromptContext(handoff.WorkflowPolicy{}, 0, handoff.WorkflowSourceNone, "", "test")
	if ctxOff.Enabled {
		t.Errorf("empty policy should yield Enabled=false")
	}

	// TEST mode under standard-4mode
	ctxTest := handoff.BuildWorkflowPromptContext(std, 2, handoff.WorkflowSourceDB, handoff.WorkflowPresetStandard4Mode, "test")
	if !ctxTest.Enabled || ctxTest.CanFinalReport || !ctxTest.CanEscalate || ctxTest.SummaryLine == "" {
		t.Errorf("unexpected test prompt context: %+v", ctxTest)
	}
	if len(ctxTest.AllowedNext) == 0 {
		t.Errorf("expected non-empty AllowedNext for test mode")
	}

	// PLAN mode under standard-4mode
	ctxPlan := handoff.BuildWorkflowPromptContext(std, 2, handoff.WorkflowSourceDB, handoff.WorkflowPresetStandard4Mode, "plan")
	if !ctxPlan.Enabled || !ctxPlan.CanFinalReport || len(ctxPlan.RequiredGates) != 2 {
		t.Errorf("unexpected plan prompt context: %+v", ctxPlan)
	}
}
