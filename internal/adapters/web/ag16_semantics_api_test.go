package web_test

import (
	"bytes"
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

func containsMode(modes []string, target string) bool {
	for _, m := range modes {
		if strings.EqualFold(m, target) {
			return true
		}
	}
	return false
}

// =============================================================================
// 1. All 9 Semantics REST API Endpoints, Conflicts, AvailableModes Integration
// =============================================================================

func TestAPI_AG16_SemanticsEndpointsConflictsAndAvailableModes(t *testing.T) {
	srv, ws := newAG17WebTestServer(t)
	h := srv.Handler()

	t.Run("initial_preset_and_put_validation", func(t *testing.T) {
		assertAG16InitialPresetAndPut(t, h)
	})
	t.Run("conflicts_and_available_modes_sync", func(t *testing.T) {
		assertAG16ConflictsAndAvailableModes(t, h)
	})
	t.Run("preview_export_revisions_rollback", func(t *testing.T) {
		assertAG16PreviewExportRollback(t, h)
	})
	t.Run("yaml_drift_import_and_delete", func(t *testing.T) {
		assertAG16YAMLDriftImportDelete(t, h, ws)
	})
}

func assertAG16InitialPresetAndPut(t *testing.T, h http.Handler) {
	t.Helper()
	// 1. GET /api/semantics (initial: source=none, 2 presets)
	initSem := doAG17JSON[schema.ModeSemanticsResponse](t, h, http.MethodGet, "/api/semantics", nil, "", false, http.StatusOK)
	if initSem.Source != "none" || initSem.Version != 0 || initSem.YAMLDrift {
		t.Fatalf("unexpected initial semantics: %+v", initSem)
	}
	if len(initSem.Presets) != 2 {
		t.Fatalf("expected 2 semantics presets, got %d", len(initSem.Presets))
	}

	// 2. POST /api/semantics/import without YAML modes: -> 404
	errImp := doAG17JSON[schema.ErrorResponse](t, h, http.MethodPost, "/api/semantics/import", schema.ImportModeSemanticsYAMLRequest{Note: "missing"}, "", true, http.StatusNotFound)
	if errImp.Error.Code != "NOT_FOUND" {
		t.Errorf("import without yaml modes: want NOT_FOUND, got %+v", errImp)
	}

	// 3. POST /api/semantics/preset invalid -> 400, valid standard-4mode -> 200 v1
	doAG17JSON[schema.ErrorResponse](t, h, http.MethodPost, "/api/semantics/preset", schema.ApplyModeSemanticsPresetRequest{PresetID: ""}, "", true, http.StatusBadRequest)
	doAG17JSON[schema.ErrorResponse](t, h, http.MethodPost, "/api/semantics/preset", schema.ApplyModeSemanticsPresetRequest{PresetID: "unknown"}, "", true, http.StatusBadRequest)

	v1 := doAG17JSON[schema.ModeSemanticsResponse](t, h, http.MethodPost, "/api/semantics/preset", schema.ApplyModeSemanticsPresetRequest{
		PresetID: "standard-4mode",
		Note:     "enable std semantics",
	}, "", true, http.StatusOK)
	if v1.Source != "db" || v1.Version != 1 || v1.PresetID != "standard-4mode" {
		t.Fatalf("unexpected v1: %+v", v1)
	}

	// 4. PUT /api/semantics invalid cases -> 400
	doAG17JSON[schema.ErrorResponse](t, h, http.MethodPut, "/api/semantics", schema.UpdateModeSemanticsRequest{
		Policy: schema.ModeSemanticsPolicyView{
			Modes: map[string]schema.ModeSemanticSpecView{"human": {Role: "reserved"}},
		},
	}, "", true, http.StatusBadRequest)
	doAG17JSON[schema.ErrorResponse](t, h, http.MethodPut, "/api/semantics", schema.UpdateModeSemanticsRequest{
		Policy: schema.ModeSemanticsPolicyView{
			Modes: map[string]schema.ModeSemanticSpecView{"sec": {Role: ""}},
		},
	}, "", true, http.StatusBadRequest)
	doAG17JSON[schema.ErrorResponse](t, h, http.MethodPut, "/api/semantics", schema.UpdateModeSemanticsRequest{
		Policy: schema.ModeSemanticsPolicyView{
			Modes: map[string]schema.ModeSemanticSpecView{
				"sec": {
					Role:         "Security",
					RoutingRules: []schema.ModeRoutingGuidanceView{{When: "bad", To: "dev", Type: "bogus"}},
				},
			},
		},
	}, "", true, http.StatusBadRequest)
	if rec := doAG17Req(t, h, http.MethodPut, "/api/semantics", "{corrupt", "", true); rec.Code != http.StatusBadRequest {
		t.Errorf("corrupt json PUT /api/semantics: want 400, got %d", rec.Code)
	}
}

func assertAG16ConflictsAndAvailableModes(t *testing.T, h http.Handler) {
	t.Helper()
	// Enable AG-17 standard-4mode workflow guard
	doAG17JSON[schema.WorkflowPolicyResponse](t, h, http.MethodPost, "/api/workflow/preset", schema.ApplyWorkflowPresetRequest{
		PresetID: "standard-4mode",
	}, "", true, http.StatusOK)

	// PUT /api/semantics adding custom 'sec' mode + conflicting 'test -> plan' routing rule -> v2
	v2 := doAG17JSON[schema.ModeSemanticsResponse](t, h, http.MethodPut, "/api/semantics", schema.UpdateModeSemanticsRequest{
		PresetID: "custom",
		Note:     "add sec and conflict",
		Policy: schema.ModeSemanticsPolicyView{
			Modes: map[string]schema.ModeSemanticSpecView{
				"sec": {
					Title: "보안 감사관",
					Role:  "취약점 정적 감사",
					RoutingRules: []schema.ModeRoutingGuidanceView{
						{When: "취약점 발견", To: "dev", Type: "fix"},
					},
				},
				"test": {
					Title: "QA",
					Role:  "품질 검증",
					RoutingRules: []schema.ModeRoutingGuidanceView{
						{When: "잘못된 직행", To: "plan", Type: "review"},
					},
				},
			},
		},
	}, "", true, http.StatusOK)
	if v2.Version != 2 {
		t.Fatalf("expected v2, got v%d", v2.Version)
	}
	if len(v2.WorkflowConflicts) != 1 || v2.WorkflowConflicts[0].FromMode != "test" || v2.WorkflowConflicts[0].ToMode != "plan" {
		t.Errorf("expected 1 workflow conflict (test->plan), got %+v", v2.WorkflowConflicts)
	}

	// Custom mode 'sec' MUST appear consistently in /api/semantics, /api/workflow, and /api/trust-policy!
	if !containsMode(v2.AvailableModes, "sec") {
		t.Errorf("/api/semantics available_modes missing 'sec': %v", v2.AvailableModes)
	}
	wf := doAG17JSON[schema.WorkflowPolicyResponse](t, h, http.MethodGet, "/api/workflow", nil, "", false, http.StatusOK)
	if !containsMode(wf.AvailableModes, "sec") {
		t.Errorf("/api/workflow available_modes missing 'sec': %v", wf.AvailableModes)
	}
	tp := doAG17JSON[schema.TrustPolicyResponse](t, h, http.MethodGet, "/api/trust-policy", nil, "", false, http.StatusOK)
	if !containsMode(tp.AvailableModes, "sec") {
		t.Errorf("/api/trust-policy available_modes missing 'sec': %v", tp.AvailableModes)
	}
}

func assertAG16PreviewExportRollback(t *testing.T, h http.Handler) {
	t.Helper()
	// 1. GET /api/semantics/preview?mode=sec & missing mode -> 400
	doAG17JSON[schema.ErrorResponse](t, h, http.MethodGet, "/api/semantics/preview", nil, "", false, http.StatusBadRequest)
	prev := doAG17JSON[schema.ModeSemanticsPreviewResponse](t, h, http.MethodGet, "/api/semantics/preview?mode=sec", nil, "", false, http.StatusOK)
	if !prev.Enabled || !strings.Contains(prev.EnvelopeBlock, `mode="sec"`) || !strings.Contains(prev.WakeupSummary, "보안 감사관") {
		t.Errorf("unexpected preview for sec: %+v", prev)
	}

	// 2. GET /api/semantics/export
	exp := doAG17JSON[schema.ModeSemanticsExportResponse](t, h, http.MethodGet, "/api/semantics/export", nil, "", false, http.StatusOK)
	if !strings.Contains(exp.YAML, "modes:") || !strings.Contains(exp.YAML, "sec:") {
		t.Errorf("unexpected export yaml:\n%s", exp.YAML)
	}

	// 3. GET /api/semantics/revisions & POST /api/semantics/rollback
	revs := doAG17JSON[schema.ModeSemanticsRevisionsResponse](t, h, http.MethodGet, "/api/semantics/revisions?limit=1", nil, "", false, http.StatusOK)
	if len(revs.Revisions) != 1 || revs.Revisions[0].Version != 2 {
		t.Errorf("revisions limit=1 unexpected: %+v", revs.Revisions)
	}
	doAG17JSON[schema.ErrorResponse](t, h, http.MethodPost, "/api/semantics/rollback", schema.RollbackModeSemanticsRequest{Version: 0}, "", true, http.StatusBadRequest)
	doAG17JSON[schema.ErrorResponse](t, h, http.MethodPost, "/api/semantics/rollback", schema.RollbackModeSemanticsRequest{Version: 999}, "", true, http.StatusNotFound)

	v3 := doAG17JSON[schema.ModeSemanticsResponse](t, h, http.MethodPost, "/api/semantics/rollback", schema.RollbackModeSemanticsRequest{Version: 1, Note: "restore std"}, "", true, http.StatusOK)
	if v3.Version != 3 || v3.PresetID != "standard-4mode" || len(v3.WorkflowConflicts) != 0 {
		t.Fatalf("rollback v3 unexpected: %+v", v3)
	}
}

func assertAG16YAMLDriftImportDelete(t *testing.T, h http.Handler, ws string) {
	t.Helper()
	// 4. YAML drift + POST /api/semantics/import + DELETE /api/semantics
	yamlModes := `version: "1.0"
modes:
  docs:
    title: "문서 담당"
    role: "문서 정합성 관리"
`
	if err := os.WriteFile(filepath.Join(ws, "guard-policy.yaml"), []byte(yamlModes), 0o600); err != nil {
		t.Fatal(err)
	}
	driftResp := doAG17JSON[schema.ModeSemanticsResponse](t, h, http.MethodGet, "/api/semantics", nil, "", false, http.StatusOK)
	if !driftResp.YAMLDrift || !driftResp.HasYAMLBase {
		t.Errorf("expected YAMLDrift=true HasYAMLBase=true, got %+v", driftResp)
	}

	imported := doAG17JSON[schema.ModeSemanticsResponse](t, h, http.MethodPost, "/api/semantics/import", schema.ImportModeSemanticsYAMLRequest{Note: "sync"}, "", true, http.StatusOK)
	if imported.Version != 4 || imported.YAMLDrift {
		t.Fatalf("imported v4 unexpected: %+v", imported)
	}

	deleted := doAG17JSON[schema.ModeSemanticsResponse](t, h, http.MethodDelete, "/api/semantics", nil, "", true, http.StatusOK)
	if deleted.Source != "yaml" || deleted.Version != 0 {
		t.Fatalf("DELETE /api/semantics should revert to yaml v0, got %+v", deleted)
	}
	revsAfter := doAG17JSON[schema.ModeSemanticsRevisionsResponse](t, h, http.MethodGet, "/api/semantics/revisions", nil, "", false, http.StatusOK)
	if len(revsAfter.Revisions) != 4 {
		t.Errorf("DELETE /api/semantics must preserve 4 revisions, got %d", len(revsAfter.Revisions))
	}
}

// =============================================================================
// 2. Multi-Vault Isolation (X-Guard-Vault) & Read-Only Vault DB Non-Creation (AG-7)
// =============================================================================

func TestAPI_AG16_MultiVaultIsolationAndReadOnlyNoDBCreate(t *testing.T) {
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

	vB := doAG17JSON[schema.VaultSummary](t, h, http.MethodPost, "/api/vaults", schema.RegisterVaultRequest{
		Path: wsB,
		Name: "vault-b-sem",
	}, "", true, http.StatusCreated)
	if vB.ID != vault.VaultID(wsB) {
		t.Fatalf("unexpected Vault B ID: %+v", vB)
	}

	// Apply standard-4mode semantics to Vault A
	doAG17JSON[schema.ModeSemanticsResponse](t, h, http.MethodPost, "/api/semantics/preset", schema.ApplyModeSemanticsPresetRequest{
		PresetID: "standard-4mode",
	}, "", true, http.StatusOK)

	// Read-only calls against Vault B must return 200, remain isolated (source=none), and NEVER create .guard/state.db!
	semB := doAG17JSON[schema.ModeSemanticsResponse](t, h, http.MethodGet, "/api/semantics", nil, vB.ID, false, http.StatusOK)
	if semB.Source != "none" || semB.Version != 0 {
		t.Errorf("Vault B must stay isolated from Vault A, got %+v", semB)
	}
	doAG17JSON[schema.ModeSemanticsRevisionsResponse](t, h, http.MethodGet, "/api/semantics/revisions", nil, vB.ID, false, http.StatusOK)
	doAG17JSON[schema.ModeSemanticsExportResponse](t, h, http.MethodGet, "/api/semantics/export", nil, vB.ID, false, http.StatusOK)
	doAG17JSON[schema.ModeSemanticsPreviewResponse](t, h, http.MethodGet, "/api/semantics/preview?mode=dev", nil, vB.ID, false, http.StatusOK)

	dbPathB := filepath.Join(wsB, ".guard", "state.db")
	if _, err := os.Stat(dbPathB); !os.IsNotExist(err) {
		t.Errorf("AG-7 Read-Only Vault violated: %s was created by semantics read endpoints (stat err=%v)", dbPathB, err)
	}

	// Forbidden cross-origin POST -> 403
	reqBad := httptest.NewRequest(http.MethodPost, "/api/semantics/preset", bytes.NewBufferString(`{"preset_id":"off"}`))
	reqBad.Header.Set("Content-Type", "application/json")
	reqBad.Header.Set("Origin", "http://evil.example")
	recBad := httptest.NewRecorder()
	h.ServeHTTP(recBad, reqBad)
	if recBad.Code != http.StatusForbidden {
		t.Errorf("cross-origin POST /api/semantics/preset: want 403, got %d", recBad.Code)
	}
}
