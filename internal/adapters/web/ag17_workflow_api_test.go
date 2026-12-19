package web_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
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

func newAG17WebTestServer(t *testing.T) (contract.Server, string) {
	t.Helper()
	t.Setenv("GUARD_POLICY_PATH", "")
	t.Setenv("HOME", t.TempDir())

	ws := t.TempDir()
	policyYAML := `version: "1.0"
rules:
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
	coord, err := handoff.NewCoordinator(store, bw, mgr, ws, []string{"plan", "dev", "test", "review", "all"}, handoff.TrustPolicy{})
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
	return srv, ws
}

func doAG17Req(t *testing.T, h http.Handler, method, path, body, vaultID string, withOrigin bool) *httptest.ResponseRecorder {
	t.Helper()
	var req *http.Request
	if body != "" {
		req = httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
	} else {
		req = httptest.NewRequest(method, path, nil)
	}
	if withOrigin {
		req.Header.Set("Origin", "http://127.0.0.1:0")
	}
	if vaultID != "" {
		req.Header.Set("X-Guard-Vault", vaultID)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func doAG17JSON[T any](t *testing.T, h http.Handler, method, path string, payload any, vaultID string, withOrigin bool, wantStatus int) T {
	t.Helper()
	var body string
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil {
			t.Fatalf("marshal payload: %v", err)
		}
		body = string(b)
	}
	rec := doAG17Req(t, h, method, path, body, vaultID, withOrigin)
	if rec.Code != wantStatus {
		t.Fatalf("%s %s want %d, got %d: %s", method, path, wantStatus, rec.Code, rec.Body.String())
	}
	var out T
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("unmarshal %s %s: %v (raw=%s)", method, path, err, rec.Body.String())
	}
	return out
}

// =============================================================================
// 1. All 10 REST API Endpoints, Validation, Rollback, Drift, Empty [] Preservation
// =============================================================================

func TestAPI_AG17_WorkflowEndpointsAndEdgeCases(t *testing.T) {
	srv, ws := newAG17WebTestServer(t)
	h := srv.Handler()

	t.Run("initial_preset_and_put_empty_inv", func(t *testing.T) {
		assertAG17InitialPresetAndPut(t, h)
	})
	t.Run("revisions_rollback_and_simulate", func(t *testing.T) {
		assertAG17RevisionsRollbackAndSimulate(t, h)
	})
	t.Run("yaml_drift_import_and_delete", func(t *testing.T) {
		assertAG17YAMLDriftImportAndDelete(t, h, ws)
	})
}

func assertAG17InitialPresetAndPut(t *testing.T, h http.Handler) {
	t.Helper()
	// 1. GET /api/workflow (initial: source=none, 3 presets, review in available_modes)
	initWF := doAG17JSON[schema.WorkflowPolicyResponse](t, h, http.MethodGet, "/api/workflow", nil, "", false, http.StatusOK)
	if initWF.Source != "none" || initWF.Version != 0 || initWF.YAMLDrift {
		t.Fatalf("unexpected initial workflow: %+v", initWF)
	}
	if len(initWF.Presets) != 3 {
		t.Fatalf("expected 3 presets, got %d", len(initWF.Presets))
	}

	// 2. POST /api/workflow/import when guard-policy.yaml has NO workflow section -> 404
	errImp := doAG17JSON[schema.ErrorResponse](t, h, http.MethodPost, "/api/workflow/import", schema.ImportWorkflowYAMLRequest{Note: "no yaml"}, "", true, http.StatusNotFound)
	if errImp.Error.Code != "NOT_FOUND" {
		t.Errorf("import without yaml workflow: want NOT_FOUND, got %+v", errImp)
	}

	// 3. POST /api/workflow/preset: invalid & valid
	doAG17JSON[schema.ErrorResponse](t, h, http.MethodPost, "/api/workflow/preset", schema.ApplyWorkflowPresetRequest{PresetID: ""}, "", true, http.StatusBadRequest)
	doAG17JSON[schema.ErrorResponse](t, h, http.MethodPost, "/api/workflow/preset", schema.ApplyWorkflowPresetRequest{PresetID: "unknown-preset"}, "", true, http.StatusBadRequest)

	v1 := doAG17JSON[schema.WorkflowPolicyResponse](t, h, http.MethodPost, "/api/workflow/preset", schema.ApplyWorkflowPresetRequest{
		PresetID: "standard-4mode",
		Note:     "enable standard",
	}, "", true, http.StatusOK)
	if v1.Source != "db" || v1.Version != 1 || v1.PresetID != "standard-4mode" {
		t.Fatalf("unexpected v1: %+v", v1)
	}

	// 4. PUT /api/workflow: adversarial empty invalidated_by_types: [] preservation!
	customReq := schema.UpdateWorkflowPolicyRequest{
		PresetID: "custom",
		Note:     "sticky gate with empty invalidated_by_types",
		Policy: schema.WorkflowPolicyView{
			StrictTransitions: false,
			AllowedTransitions: []schema.WorkflowTransitionRuleView{
				{From: "plan", To: []string{"review", "human"}},
				{From: "review", To: []string{"plan", "dev"}, Types: []string{"review", "fix"}},
			},
			FinalReport: schema.WorkflowFinalReportPolicyView{
				AllowedFrom:         []string{"plan"},
				AllowEscalationFrom: []string{"*"},
				RequiredGates: []schema.WorkflowGateRuleView{
					{
						Name:               "sticky-review",
						From:               "review",
						To:                 "plan",
						Types:              []string{"review"},
						InvalidatedByTypes: []string{}, // explicit empty array = NO invalidation
						Hint:               "sticky",
					},
				},
			},
		},
	}
	v2 := doAG17JSON[schema.WorkflowPolicyResponse](t, h, http.MethodPut, "/api/workflow", customReq, "", true, http.StatusOK)
	if v2.Version != 2 || len(v2.Effective.FinalReport.RequiredGates) != 1 {
		t.Fatalf("unexpected v2: %+v", v2)
	}
	gotInv := v2.Effective.FinalReport.RequiredGates[0].InvalidatedByTypes
	if gotInv == nil || len(gotInv) != 0 {
		t.Errorf("BUG: PUT /api/workflow lost explicit empty invalidated_by_types ([] -> %#v)", gotInv)
	}

	// GET /api/workflow/export must also preserve invalidated_by_types: []
	exp := doAG17JSON[schema.WorkflowExportResponse](t, h, http.MethodGet, "/api/workflow/export", nil, "", false, http.StatusOK)
	if !strings.Contains(exp.YAML, "invalidated_by_types: []") {
		t.Errorf("GET /api/workflow/export must preserve invalidated_by_types: [], got:\n%s", exp.YAML)
	}

	// PUT /api/workflow invalid cases -> 400
	doAG17JSON[schema.ErrorResponse](t, h, http.MethodPut, "/api/workflow", schema.UpdateWorkflowPolicyRequest{
		Policy: schema.WorkflowPolicyView{
			AllowedTransitions: []schema.WorkflowTransitionRuleView{{From: "", To: []string{"dev"}}},
		},
	}, "", true, http.StatusBadRequest)
	doAG17JSON[schema.ErrorResponse](t, h, http.MethodPut, "/api/workflow", schema.UpdateWorkflowPolicyRequest{
		Policy: schema.WorkflowPolicyView{
			FinalReport: schema.WorkflowFinalReportPolicyView{
				RequiredGates: []schema.WorkflowGateRuleView{
					{Name: "dup", From: "test"},
					{Name: "DUP", From: "review"},
				},
			},
		},
	}, "", true, http.StatusBadRequest)
	if rec := doAG17Req(t, h, http.MethodPut, "/api/workflow", "{invalid json", "", true); rec.Code != http.StatusBadRequest {
		t.Errorf("corrupt json PUT /api/workflow: want 400, got %d", rec.Code)
	}
}

func assertAG17RevisionsRollbackAndSimulate(t *testing.T, h http.Handler) {
	t.Helper()
	// 5. GET /api/workflow/revisions & POST /api/workflow/rollback
	revs := doAG17JSON[schema.WorkflowRevisionsResponse](t, h, http.MethodGet, "/api/workflow/revisions?limit=10", nil, "", false, http.StatusOK)
	if len(revs.Revisions) != 2 || revs.Revisions[0].Version != 2 || revs.Revisions[1].Version != 1 {
		t.Fatalf("unexpected revisions: %+v", revs.Revisions)
	}
	revsLimit1 := doAG17JSON[schema.WorkflowRevisionsResponse](t, h, http.MethodGet, "/api/workflow/revisions?limit=1", nil, "", false, http.StatusOK)
	if len(revsLimit1.Revisions) != 1 || revsLimit1.Revisions[0].Version != 2 {
		t.Errorf("limit=1 failed: %+v", revsLimit1.Revisions)
	}

	// Rollback validation & 404
	doAG17JSON[schema.ErrorResponse](t, h, http.MethodPost, "/api/workflow/rollback", schema.RollbackWorkflowRequest{Version: 0}, "", true, http.StatusBadRequest)
	doAG17JSON[schema.ErrorResponse](t, h, http.MethodPost, "/api/workflow/rollback", schema.RollbackWorkflowRequest{Version: 999}, "", true, http.StatusNotFound)

	// Rollback to v1 (standard-4mode) -> creates immutable v3
	v3 := doAG17JSON[schema.WorkflowPolicyResponse](t, h, http.MethodPost, "/api/workflow/rollback", schema.RollbackWorkflowRequest{Version: 1, Note: "back to std"}, "", true, http.StatusOK)
	if v3.Version != 3 || v3.PresetID != "standard-4mode" {
		t.Fatalf("unexpected rollback v3: %+v", v3)
	}

	// 6. POST /api/workflow/simulate
	simDeny := doAG17JSON[schema.WorkflowSimulateResponse](t, h, http.MethodPost, "/api/workflow/simulate", schema.WorkflowSimulateRequest{
		FromMode: "test", ToMode: "plan", Type: "review",
	}, "", true, http.StatusOK)
	if simDeny.Allowed || simDeny.ViolationCode != handoff.ViolationTransitionDenied || len(simDeny.SuggestedRoutes) == 0 {
		t.Errorf("unexpected simDeny: %+v", simDeny)
	}
	simEsc := doAG17JSON[schema.WorkflowSimulateResponse](t, h, http.MethodPost, "/api/workflow/simulate", schema.WorkflowSimulateRequest{
		FromMode: "review", ToMode: "human", Type: "review", Escalate: true,
	}, "", true, http.StatusOK)
	if !simEsc.Allowed {
		t.Errorf("expected escalation simulate allowed, got %+v", simEsc)
	}
	// Non-existent thread_id -> 404
	doAG17JSON[schema.ErrorResponse](t, h, http.MethodPost, "/api/workflow/simulate", schema.WorkflowSimulateRequest{
		FromMode: "plan", ToMode: "human", Type: "review", ThreadID: "hnd-20261219-deadbeef",
	}, "", true, http.StatusNotFound)
	// Invalid type -> 400
	doAG17JSON[schema.ErrorResponse](t, h, http.MethodPost, "/api/workflow/simulate", schema.WorkflowSimulateRequest{
		FromMode: "plan", ToMode: "dev", Type: "bogus",
	}, "", true, http.StatusBadRequest)
}

func assertAG17YAMLDriftImportAndDelete(t *testing.T, h http.Handler, ws string) {
	t.Helper()
	// 7. YAML drift detection + POST /api/workflow/import + DELETE /api/workflow
	strictPreset, _ := handoff.LookupWorkflowPreset(handoff.WorkflowPresetStrict4Mode)
	strictYAML, err := handoff.FormatWorkflowPolicyYAML(strictPreset.Policy)
	if err != nil {
		t.Fatal(err)
	}
	fullPolicy := "version: \"1.0\"\nrules:\n  - name: review-deny-write\n    mode: REVIEW\n    type: write\n    patterns: [\"internal/**\"]\n    message: blocked\n" + strictYAML
	if err := os.WriteFile(filepath.Join(ws, "guard-policy.yaml"), []byte(fullPolicy), 0o600); err != nil {
		t.Fatal(err)
	}
	driftResp := doAG17JSON[schema.WorkflowPolicyResponse](t, h, http.MethodGet, "/api/workflow", nil, "", false, http.StatusOK)
	if !driftResp.YAMLDrift || !driftResp.HasYAMLBase {
		t.Errorf("expected YAMLDrift=true HasYAMLBase=true, got %+v", driftResp)
	}

	imported := doAG17JSON[schema.WorkflowPolicyResponse](t, h, http.MethodPost, "/api/workflow/import", schema.ImportWorkflowYAMLRequest{Note: "sync yaml"}, "", true, http.StatusOK)
	if imported.Version != 4 || imported.YAMLDrift || !imported.Effective.StrictTransitions {
		t.Fatalf("unexpected imported response: %+v", imported)
	}

	deleted := doAG17JSON[schema.WorkflowPolicyResponse](t, h, http.MethodDelete, "/api/workflow", nil, "", true, http.StatusOK)
	if deleted.Source != "yaml" || deleted.Version != 0 {
		t.Fatalf("DELETE /api/workflow should revert to yaml v0, got %+v", deleted)
	}
	// Revisions must remain preserved after DELETE /api/workflow
	revsAfterDel := doAG17JSON[schema.WorkflowRevisionsResponse](t, h, http.MethodGet, "/api/workflow/revisions", nil, "", false, http.StatusOK)
	if len(revsAfterDel.Revisions) != 4 {
		t.Errorf("DELETE /api/workflow must preserve revisions, got %d", len(revsAfterDel.Revisions))
	}
}

// =============================================================================
// 2. Message Enforcement (HTTP 409), Escalation Round-Trip, Overview & ThreadGates
// =============================================================================

func TestAPI_AG17_MessageEnforcementOverviewAndThreadGates(t *testing.T) {
	srv, _ := newAG17WebTestServer(t)
	h := srv.Handler()

	// Enable standard-4mode
	doAG17JSON[schema.WorkflowPolicyResponse](t, h, http.MethodPost, "/api/workflow/preset", schema.ApplyWorkflowPresetRequest{
		PresetID: "standard-4mode",
	}, "", true, http.StatusOK)

	t.Run("deny_409_audit_overview_and_escalation", func(t *testing.T) {
		assertAG17DenyAndEscalation(t, h)
	})
	t.Run("thread_gates_code_and_non_code", func(t *testing.T) {
		assertAG17ThreadGatesLifecycle(t, h)
	})
}

func assertAG17DenyAndEscalation(t *testing.T, h http.Handler) {
	t.Helper()
	// 1. Blocked transition (test -> plan) -> HTTP 409 INVALID_TRANSITION, Zero Side-Effect
	denyErr := doAG17JSON[schema.ErrorResponse](t, h, http.MethodPost, "/api/messages", schema.SendMessageRequest{
		Type:    "review",
		From:    schema.NodeRef{Mode: "test"},
		To:      schema.NodeRef{Mode: "plan"},
		Summary: "blocked test to plan",
	}, "", true, http.StatusConflict)
	if denyErr.Error.Code != "INVALID_TRANSITION" {
		t.Errorf("want INVALID_TRANSITION on workflow violation, got %+v", denyErr)
	}

	// 2. Blocked non-escalation review -> human -> HTTP 409
	doAG17JSON[schema.ErrorResponse](t, h, http.MethodPost, "/api/messages", schema.SendMessageRequest{
		Type:    "review",
		From:    schema.NodeRef{Mode: "review"},
		To:      schema.NodeRef{Mode: "human"},
		Summary: "blocked review final report",
	}, "", true, http.StatusConflict)

	// Verify GET /api/workflow/audit & GET /api/overview reflect 2 denies
	audits := doAG17JSON[schema.WorkflowAuditsResponse](t, h, http.MethodGet, "/api/workflow/audit?decision=deny&limit=10", nil, "", false, http.StatusOK)
	if len(audits.Audits) != 2 || audits.RecentDenyCount != 2 {
		t.Errorf("expected 2 deny audits, got len=%d recent=%d", len(audits.Audits), audits.RecentDenyCount)
	}
	ov := doAG17JSON[schema.OverviewResponse](t, h, http.MethodGet, "/api/overview", nil, "", false, http.StatusOK)
	if ov.Workflow == nil || !ov.Workflow.Enabled || ov.Workflow.PresetID != "standard-4mode" || ov.Workflow.RecentDenyCount != 2 {
		t.Fatalf("unexpected overview workflow badge: %+v", ov.Workflow)
	}

	// 3. Escalation message (review -> human with details.escalation=true) -> 201 Created & persisted
	escMsg := doAG17JSON[schema.Message](t, h, http.MethodPost, "/api/messages", schema.SendMessageRequest{
		Type:    "review",
		From:    schema.NodeRef{Mode: "review"},
		To:      schema.NodeRef{Mode: "human"},
		Summary: "needs human decision",
		Details: &schema.MessageDetails{Escalation: true},
	}, "", true, http.StatusCreated)
	if escMsg.Details == nil || !escMsg.Details.Escalation {
		t.Fatalf("expected Details.Escalation=true on created message, got %+v", escMsg.Details)
	}
	escDetail := doAG17JSON[schema.ThreadDetailResponse](t, h, http.MethodGet, "/api/threads/"+escMsg.RootID, nil, "", false, http.StatusOK)
	if len(escDetail.Messages) != 1 || escDetail.Messages[0].Details == nil || !escDetail.Messages[0].Details.Escalation {
		t.Errorf("GET /api/threads/{root} lost Details.Escalation: %+v", escDetail.Messages)
	}
}

func assertAG17ThreadGatesLifecycle(t *testing.T, h http.Handler) {
	t.Helper()
	sendApprove := func(threadID, from, to, typ, summary string) schema.Message {
		t.Helper()
		m := doAG17JSON[schema.Message](t, h, http.MethodPost, "/api/messages", schema.SendMessageRequest{
			ThreadID: threadID,
			Type:     typ,
			From:     schema.NodeRef{Mode: from},
			To:       schema.NodeRef{Mode: to},
			Summary:  summary,
		}, "", true, http.StatusCreated)
		doAG17JSON[schema.ApproveMessageResponse](t, h, http.MethodPost, "/api/messages/"+m.ID+"/approve", schema.ApproveMessageRequest{}, "", true, http.StatusOK)
		return m
	}

	root := sendApprove("", "plan", "dev", "task", "code task")
	sendApprove(root.ID, "dev", "test", "verify", "verify code")

	detailBefore := doAG17JSON[schema.ThreadDetailResponse](t, h, http.MethodGet, "/api/threads/"+root.ID, nil, "", false, http.StatusOK)
	if detailBefore.WorkflowGates == nil || !detailBefore.WorkflowGates.Enabled || detailBefore.WorkflowGates.AllSatisfied {
		t.Fatalf("expected unsatisfied gates before test/review: %+v", detailBefore.WorkflowGates)
	}

	sendApprove(root.ID, "test", "review", "review", "test pass")
	sendApprove(root.ID, "review", "plan", "review", "review approve")

	detailSatisfied := doAG17JSON[schema.ThreadDetailResponse](t, h, http.MethodGet, "/api/threads/"+root.ID, nil, "", false, http.StatusOK)
	if detailSatisfied.WorkflowGates == nil || !detailSatisfied.WorkflowGates.AllSatisfied {
		t.Fatalf("expected all_satisfied=true after test+review: %+v", detailSatisfied.WorkflowGates)
	}

	// Fix invalidates both gates
	sendApprove(root.ID, "review", "dev", "fix", "found regression")
	detailInvalidated := doAG17JSON[schema.ThreadDetailResponse](t, h, http.MethodGet, "/api/threads/"+root.ID, nil, "", false, http.StatusOK)
	if detailInvalidated.WorkflowGates == nil || detailInvalidated.WorkflowGates.AllSatisfied {
		t.Fatalf("expected all_satisfied=false after fix: %+v", detailInvalidated.WorkflowGates)
	}
	for _, g := range detailInvalidated.WorkflowGates.Gates {
		if !g.Invalidated || g.Satisfied {
			t.Errorf("gate %q should be invalidated after fix: %+v", g.Name, g)
		}
	}

	// 5. Non-code thread (plan -> review -> plan): test-verify Applicable=false, all_satisfied=true
	ncRoot := sendApprove("", "plan", "review", "review", "design review")
	sendApprove(ncRoot.ID, "review", "plan", "review", "design approved")
	ncDetail := doAG17JSON[schema.ThreadDetailResponse](t, h, http.MethodGet, "/api/threads/"+ncRoot.ID, nil, "", false, http.StatusOK)
	if ncDetail.WorkflowGates == nil || !ncDetail.WorkflowGates.AllSatisfied || ncDetail.WorkflowGates.Gates[0].Applicable {
		t.Errorf("non-code thread should have test-verify Applicable=false and AllSatisfied=true: %+v", ncDetail.WorkflowGates)
	}
}

// =============================================================================
// 3. Multi-Vault Isolation (X-Guard-Vault) & Read-Only Vault DB Non-Creation (AG-7)
// =============================================================================

func TestAPI_AG17_MultiVaultIsolationAndReadOnlyNoDBCreate(t *testing.T) {
	t.Setenv("GUARD_POLICY_PATH", "")
	t.Setenv("HOME", t.TempDir())

	wsA := t.TempDir()
	wsB := t.TempDir() // Fresh uninitialized vault: must NOT get .guard/state.db on reads!
	sessDir := t.TempDir()
	mgr := session.NewManager(sessDir)

	regPath := filepath.Join(t.TempDir(), "vaults.json")
	coordA, cleanupA, err := openCoordForWorkspace(t, wsA, mgr, nil, nil)
	if err != nil {
		t.Fatalf("openCoordForWorkspace(wsA): %v", err)
	}
	t.Cleanup(cleanupA)

	srv, err := web.NewServer(contract.ServerConfig{
		Addr:              "127.0.0.1:0",
		SessionManager:    mgr,
		Coordinator:       coordA,
		WorkspaceRoot:     wsA,
		VaultRegistryPath: regPath,
		CoordinatorFactory: func(workspaceRoot string) (handoff.Coordinator, func(), error) {
			return openCoordForWorkspace(t, workspaceRoot, mgr, nil, nil)
		},
		PollInterval: 50 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("web.NewServer: %v", err)
	}
	h := srv.Handler()

	// Register Vault B via POST /api/vaults
	vB := doAG17JSON[schema.VaultSummary](t, h, http.MethodPost, "/api/vaults", schema.RegisterVaultRequest{
		Path: wsB,
		Name: "vault-b",
	}, "", true, http.StatusCreated)
	if vB.ID != vault.VaultID(wsB) {
		t.Fatalf("unexpected Vault B ID: %+v", vB)
	}

	// Apply strict-4mode to Vault A
	doAG17JSON[schema.WorkflowPolicyResponse](t, h, http.MethodPost, "/api/workflow/preset", schema.ApplyWorkflowPresetRequest{
		PresetID: "strict-4mode",
	}, "", true, http.StatusOK)

	// Read-only calls against Vault B must return 200, remain isolated (source=none), and NEVER create .guard/state.db!
	wfB := doAG17JSON[schema.WorkflowPolicyResponse](t, h, http.MethodGet, "/api/workflow", nil, vB.ID, false, http.StatusOK)
	if wfB.Source != "none" || wfB.Version != 0 {
		t.Errorf("Vault B must stay isolated from Vault A, got %+v", wfB)
	}
	doAG17JSON[schema.WorkflowRevisionsResponse](t, h, http.MethodGet, "/api/workflow/revisions", nil, vB.ID, false, http.StatusOK)
	doAG17JSON[schema.WorkflowAuditsResponse](t, h, http.MethodGet, "/api/workflow/audit", nil, vB.ID, false, http.StatusOK)
	doAG17JSON[schema.WorkflowExportResponse](t, h, http.MethodGet, "/api/workflow/export", nil, vB.ID, false, http.StatusOK)
	doAG17JSON[schema.WorkflowSimulateResponse](t, h, http.MethodPost, "/api/workflow/simulate", schema.WorkflowSimulateRequest{
		FromMode: "test", ToMode: "plan", Type: "review",
	}, vB.ID, true, http.StatusOK)
	doAG17JSON[schema.OverviewResponse](t, h, http.MethodGet, "/api/overview", nil, vB.ID, false, http.StatusOK)

	dbPathB := filepath.Join(wsB, ".guard", "state.db")
	if _, err := os.Stat(dbPathB); !os.IsNotExist(err) {
		t.Errorf("AG-7 Read-Only Vault violated: %s was created by read endpoints (stat err=%v)", dbPathB, err)
	}

	// Ensure forbidden cross-origin POST is rejected with 403
	reqBadOrigin := httptest.NewRequest(http.MethodPost, "/api/workflow/preset", bytes.NewBufferString(`{"preset_id":"off"}`))
	reqBadOrigin.Header.Set("Content-Type", "application/json")
	reqBadOrigin.Header.Set("Origin", "http://evil.example")
	recBad := httptest.NewRecorder()
	h.ServeHTTP(recBad, reqBadOrigin)
	if recBad.Code != http.StatusForbidden {
		t.Errorf("cross-origin POST /api/workflow/preset: want 403, got %d", recBad.Code)
	}
}
