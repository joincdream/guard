package web_test

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"guard/internal/adapters/web"
	"guard/internal/adapters/web/contract"
	"guard/internal/adapters/web/contract/schema"
	"guard/internal/hub/handoff"
	"guard/internal/hub/session"
	"guard/internal/hub/vault"
)

func newAG19WebTestEnv(t *testing.T) (contract.Server, *session.Manager, string) {
	t.Helper()
	t.Setenv("GUARD_POLICY_PATH", "")
	t.Setenv("HOME", t.TempDir())

	ws := t.TempDir()
	policyYAML := `version: "1.0"
rules:
  - name: "dev-deny-contract"
    mode: "DEV"
    type: "write"
    patterns: ["**/contract/**"]
    message: "DEV: contract read-only"
  - name: "review-deny-write"
    mode: "REVIEW"
    type: "write"
    patterns: ["internal/**"]
    message: "REVIEW: write denied"
`
	if err := os.WriteFile(filepath.Join(ws, "guard-policy.yaml"), []byte(policyYAML), 0o600); err != nil {
		t.Fatalf("write guard-policy.yaml: %v", err)
	}

	sessDir := t.TempDir()
	store, err := handoff.NewSQLiteStore(filepath.Join(ws, ".guard", "state.db"))
	if err != nil {
		t.Fatalf("NewSQLiteStore: %v", err)
	}
	t.Cleanup(func() {
		if cerr := store.Close(); cerr != nil {
			t.Errorf("store.Close: %v", cerr)
		}
	})
	bw, err := handoff.NewMarkdownBoardWriter(filepath.Join(ws, ".guard", "board"))
	if err != nil {
		t.Fatalf("NewMarkdownBoardWriter: %v", err)
	}
	mgr := session.NewManager(sessDir)
	coord, err := handoff.NewCoordinator(store, bw, mgr, ws, []string{"plan", "dev", "test", "review", "sec", "all"}, handoff.TrustPolicy{})
	if err != nil {
		t.Fatalf("NewCoordinator: %v", err)
	}

	srv, err := web.NewServer(contract.ServerConfig{
		Addr:           "127.0.0.1:0",
		SessionManager: mgr,
		Coordinator:    coord,
		WorkspaceRoot:  ws,
		PollInterval:   50 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("web.NewServer: %v", err)
	}
	return srv, mgr, ws
}

func stageByMode(t *testing.T, p *schema.ThreadPipelineSummary, mode string) schema.PipelineStageNode {
	t.Helper()
	if p == nil {
		t.Fatalf("expected non-nil pipeline while looking for %q", mode)
	}
	// AG-21: return latest chronological step matching mode
	for i := len(p.Stages) - 1; i >= 0; i-- {
		if p.Stages[i].Mode == mode {
			return p.Stages[i]
		}
	}
	t.Fatalf("stage %q not found in %+v", mode, p.Stages)
	return schema.PipelineStageNode{}
}

func assertLightweightStages(t *testing.T, threads []schema.ThreadSummary) {
	t.Helper()
	for _, th := range threads {
		if th.Pipeline == nil {
			t.Fatalf("thread %s missing pipeline", th.RootID)
		}
		for _, st := range th.Pipeline.Stages {
			if len(st.Guardrails) != 0 || st.Artifact != nil {
				t.Errorf("ListThreads leaked detail fields on %s/%s", th.RootID, st.Mode)
			}
		}
	}
}

// =============================================================================
// 1. End-to-End Pipeline API: ListThreads (lightweight + sort) vs GetThread (gates + artifact + sensitive boundary)
// =============================================================================

func assertTestGateInvalidated(t *testing.T, gates *schema.ThreadGateStatusResponse) {
	t.Helper()
	if gates == nil || len(gates.Gates) == 0 {
		t.Fatalf("expected workflow_gates to be populated")
	}
	for _, g := range gates.Gates {
		if g.From == "test" && g.Invalidated && !g.Satisfied {
			return
		}
	}
	t.Errorf("expected test workflow gate to be invalidated after REVIEW fix, got %+v", gates.Gates)
}

func TestAPI_AG19_PipelineLifecycle_IntermediateAndGates(t *testing.T) {
	srv, mgr, ws := newAG19WebTestEnv(t)
	h := srv.Handler()

	doAG17JSON[schema.WorkflowPolicyResponse](t, h, http.MethodPost, "/api/workflow/preset",
		schema.ApplyWorkflowPresetRequest{PresetID: "standard-4mode"}, "", true, http.StatusOK)
	doAG17JSON[schema.ModeSemanticsResponse](t, h, http.MethodPost, "/api/semantics/preset",
		schema.ApplyModeSemanticsPresetRequest{PresetID: "standard-4mode"}, "", true, http.StatusOK)

	if err := mgr.Create(&session.Session{
		ID: "dev-live-1", Mode: "DEV", PID: os.Getpid(), Workspace: ws,
		ViolationCount: 0, CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatalf("create devSess: %v", err)
	}

	// Thread 1: PLAN -> DEV (pending_approval with contract target)
	m1 := doAG17JSON[schema.Message](t, h, http.MethodPost, "/api/messages", schema.SendMessageRequest{
		Type: "task", From: schema.NodeRef{Mode: "plan", SessionID: "plan-dead"},
		To: schema.NodeRef{Mode: "dev", SessionID: "dev-live-1"}, Summary: "AG-19 Intermediate Task",
		References: []string{"doc/task/28_ag19_hotl_pipeline_ui_plan.md"},
		Targets:    []string{"internal/adapters/web/contract/schema/thread.go"},
	}, "", true, http.StatusCreated)
	root1 := m1.RootID

	// Thread 2: DEV -> HUMAN (pending escalation -> blocked)
	m2 := doAG17JSON[schema.Message](t, h, http.MethodPost, "/api/messages", schema.SendMessageRequest{
		Type: "review", From: schema.NodeRef{Mode: "dev", SessionID: "dev-live-1"},
		To: schema.NodeRef{Mode: "human"}, Details: &schema.MessageDetails{Escalation: true},
		Summary: "AG-19 Escalation Thread",
	}, "", true, http.StatusCreated)
	root2 := m2.RootID

	listResp := doAG17JSON[schema.ThreadListResponse](t, h, http.MethodGet, "/api/threads?box=open", nil, "", false, http.StatusOK)
	if len(listResp.Threads) != 2 || listResp.Threads[0].RootID != root2 || listResp.Threads[1].RootID != root1 {
		t.Fatalf("open sort order mismatch: got %+v", listResp.Threads)
	}
	assertLightweightStages(t, listResp.Threads)

	if st := stageByMode(t, listResp.Threads[1].Pipeline, "dev"); st.State != schema.PipelineStagePaused {
		t.Errorf("root1 dev want paused, got %s", st.State)
	}
	if hasPipelineMode(listResp.Threads[1].Pipeline.Stages, "human") {
		t.Errorf("AG-21 root1 must not synthesize unexecuted human idle slot")
	}
	if st := stageByMode(t, listResp.Threads[0].Pipeline, "human"); st.State != schema.PipelineStageBlocked {
		t.Errorf("root2 human want blocked, got %s", st.State)
	}

	// Progress root1: PLAN->DEV -> TEST -> REVIEW -> fix DEV (invalidates test-verify gate)
	doAG17JSON[schema.ApproveMessageResponse](t, h, http.MethodPost, "/api/messages/"+m1.ID+"/approve",
		schema.ApproveMessageRequest{Comment: "Check boundary cases"}, "", true, http.StatusOK)
	mDev := doAG17JSON[schema.Message](t, h, http.MethodPost, "/api/messages", schema.SendMessageRequest{
		ThreadID: root1, Type: "verify", From: schema.NodeRef{Mode: "dev", SessionID: "dev-live-1"}, To: schema.NodeRef{Mode: "test"}, Summary: "DEV verify",
	}, "", true, http.StatusCreated)
	doAG17JSON[schema.ApproveMessageResponse](t, h, http.MethodPost, "/api/messages/"+mDev.ID+"/approve", schema.ApproveMessageRequest{}, "", true, http.StatusOK)
	mTest := doAG17JSON[schema.Message](t, h, http.MethodPost, "/api/messages", schema.SendMessageRequest{
		ThreadID: root1, Type: "review", From: schema.NodeRef{Mode: "test"}, To: schema.NodeRef{Mode: "review"}, Summary: "TEST passed",
	}, "", true, http.StatusCreated)
	doAG17JSON[schema.ApproveMessageResponse](t, h, http.MethodPost, "/api/messages/"+mTest.ID+"/approve", schema.ApproveMessageRequest{}, "", true, http.StatusOK)
	mFix := doAG17JSON[schema.Message](t, h, http.MethodPost, "/api/messages", schema.SendMessageRequest{
		ThreadID: root1, Type: "fix", From: schema.NodeRef{Mode: "review"}, To: schema.NodeRef{Mode: "dev", SessionID: "dev-live-1"}, Summary: "REVIEW fix",
	}, "", true, http.StatusCreated)
	doAG17JSON[schema.ApproveMessageResponse](t, h, http.MethodPost, "/api/messages/"+mFix.ID+"/approve", schema.ApproveMessageRequest{}, "", true, http.StatusOK)

	det1 := doAG17JSON[schema.ThreadDetailResponse](t, h, http.MethodGet, "/api/threads/"+root1, nil, "", false, http.StatusOK)
	assertTestGateInvalidated(t, det1.WorkflowGates)
	if st := stageByMode(t, det1.Pipeline, "plan"); st.Artifact == nil || st.Artifact.ApproveComment != "Check boundary cases" {
		t.Errorf("PLAN artifact missing approve_comment: %+v", st.Artifact)
	}
	if det1.SensitiveBoundary == nil || len(det1.SensitiveBoundary.BoundaryTags) == 0 {
		t.Errorf("DEF-5 BUG: SensitiveBoundary missed prior thread contract target after subsequent empty-target handoffs: %+v", det1.SensitiveBoundary)
	}
}

func TestAPI_AG19_PipelineLifecycle_ClosedEscalationCleanup(t *testing.T) {
	srv, _, _ := newAG19WebTestEnv(t)
	h := srv.Handler()

	m := doAG17JSON[schema.Message](t, h, http.MethodPost, "/api/messages", schema.SendMessageRequest{
		Type: "review", From: schema.NodeRef{Mode: "dev"}, To: schema.NodeRef{Mode: "human"},
		Details: &schema.MessageDetails{Escalation: true}, Summary: "Escalation before close",
	}, "", true, http.StatusCreated)
	doAG17JSON[schema.ThreadStateResponse](t, h, http.MethodPost, "/api/threads/"+m.RootID+"/close", nil, "", true, http.StatusOK)

	detClosed := doAG17JSON[schema.ThreadDetailResponse](t, h, http.MethodGet, "/api/threads/"+m.RootID, nil, "", false, http.StatusOK)
	if detClosed.Pipeline.AttentionLevel != schema.AttentionNone || detClosed.Pipeline.HasEscalation {
		t.Errorf("DEF-1 BUG: closed escalation thread leaked attention/escalation: attention=%s has_escalation=%v",
			detClosed.Pipeline.AttentionLevel, detClosed.Pipeline.HasEscalation)
	}
}

// =============================================================================
// 2. Multi-Vault Isolation for Pipeline Custom Modes & Sessions (vault_manager.go)
// =============================================================================

func initVaultDirForAG19(t *testing.T) string {
	t.Helper()
	ws := t.TempDir()
	if err := os.WriteFile(filepath.Join(ws, "guard-policy.yaml"), []byte("version: \"1.0\"\nrules: []\n"), 0o600); err != nil {
		t.Fatalf("write policy: %v", err)
	}
	st, err := handoff.NewSQLiteStore(filepath.Join(ws, ".guard", "state.db"))
	if err != nil {
		t.Fatalf("init db %s: %v", ws, err)
	}
	if err := st.Close(); err != nil {
		t.Fatalf("close init db: %v", err)
	}
	return ws
}

func hasPipelineMode(stages []schema.PipelineStageNode, target string) bool {
	for _, s := range stages {
		if strings.EqualFold(s.Mode, target) {
			return true
		}
	}
	return false
}

func TestAPI_AG19_MultiVaultPipelineIsolation(t *testing.T) {
	t.Setenv("GUARD_POLICY_PATH", "")
	t.Setenv("HOME", t.TempDir())

	wsA := initVaultDirForAG19(t)
	wsB := initVaultDirForAG19(t)

	mgr := session.NewManager(t.TempDir())
	coordA, closeA, err := openCoordForWorkspace(t, wsA, mgr, nil, nil)
	if err != nil {
		t.Fatalf("openCoordForWorkspace(wsA): %v", err)
	}
	t.Cleanup(closeA)

	srv, err := web.NewServer(contract.ServerConfig{
		Addr:              "127.0.0.1:0",
		SessionManager:    mgr,
		Coordinator:       coordA,
		WorkspaceRoot:     wsA,
		VaultRegistryPath: filepath.Join(t.TempDir(), "vaults.json"),
		CoordinatorFactory: func(wsRoot string) (handoff.Coordinator, func(), error) {
			return openCoordForWorkspace(t, wsRoot, mgr, nil, nil)
		},
		PollInterval: 50 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	h := srv.Handler()

	regBody, err := json.Marshal(schema.RegisterVaultRequest{Path: wsB, Name: "Vault B"})
	if err != nil {
		t.Fatalf("marshal RegisterVaultRequest: %v", err)
	}
	rec := doAG17Req(t, h, http.MethodPost, "/api/vaults", string(regBody), "", true)
	if rec.Code != http.StatusCreated && rec.Code != http.StatusOK {
		t.Fatalf("register vault B failed: %d %s", rec.Code, rec.Body.String())
	}
	vaultBID := vault.VaultID(wsB)

	doAG17JSON[schema.ModeSemanticsResponse](t, h, http.MethodPut, "/api/semantics", schema.UpdateModeSemanticsRequest{
		Policy: schema.ModeSemanticsPolicyView{Modes: map[string]schema.ModeSemanticSpecView{"dev": {Role: "VaultA Custom Dev Role"}}},
	}, "", true, http.StatusOK)

	mA := doAG17JSON[schema.Message](t, h, http.MethodPost, "/api/messages", schema.SendMessageRequest{
		Type: "task", From: schema.NodeRef{Mode: "plan"}, To: schema.NodeRef{Mode: "dev"}, Summary: "Vault A dev thread",
	}, "", true, http.StatusCreated)
	mB := doAG17JSON[schema.Message](t, h, http.MethodPost, "/api/messages", schema.SendMessageRequest{
		Type: "task", From: schema.NodeRef{Mode: "plan"}, To: schema.NodeRef{Mode: "dev"}, Summary: "Vault B dev thread",
	}, vaultBID, true, http.StatusCreated)

	detA := doAG17JSON[schema.ThreadDetailResponse](t, h, http.MethodGet, "/api/threads/"+mA.RootID, nil, "", false, http.StatusOK)
	detB := doAG17JSON[schema.ThreadDetailResponse](t, h, http.MethodGet, "/api/threads/"+mB.RootID, nil, vaultBID, false, http.StatusOK)
	devA := stageByMode(t, detA.Pipeline, "dev")
	devB := stageByMode(t, detB.Pipeline, "dev")
	hasVaultASemantics := func(checks []schema.StageGuardrailCheck) bool {
		for _, c := range checks {
			if c.Category == "mode_semantics" && strings.Contains(c.Detail, "VaultA Custom Dev Role") {
				return true
			}
		}
		return false
	}
	if !hasVaultASemantics(devA.Guardrails) {
		t.Errorf("Vault A dev step missing its own 'VaultA Custom Dev Role' semantics: %+v", devA.Guardrails)
	}
	if hasVaultASemantics(devB.Guardrails) {
		t.Errorf("BUG: Vault A custom mode semantics leaked into Vault B dev step: %+v", devB.Guardrails)
	}
}
