package web_test

import (
	"context"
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
)

func newAG11WebTestServer(t *testing.T) (contract.Server, *session.Manager, string) {
	t.Helper()
	ws := t.TempDir()
	policyYAML := `version: "1.0"
rules:
  - name: test-rule
    mode: DEV
    type: write
    patterns: ["web/**"]
    message: blocked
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
	return srv, mgr, ws
}

func mustUnmarshalAG11(t *testing.T, data []byte, dst any) {
	t.Helper()
	if err := json.Unmarshal(data, dst); err != nil {
		t.Fatalf("unmarshal failed: %v (raw: %s)", err, string(data))
	}
}

func doAG11ExpectJSON[T any](t *testing.T, h http.Handler, method, path, body string, withOrigin bool, wantStatus int) T {
	t.Helper()
	rec := doAG9Request(t, h, method, path, body, withOrigin)
	if rec.Code != wantStatus {
		t.Fatalf("%s %s want %d, got %d: %s", method, path, wantStatus, rec.Code, rec.Body.String())
	}
	var out T
	mustUnmarshalAG11(t, rec.Body.Bytes(), &out)
	return out
}

func doAG11ExpectStatus(t *testing.T, h http.Handler, method, path, body string, withOrigin bool, wantStatus int) {
	t.Helper()
	rec := doAG9Request(t, h, method, path, body, withOrigin)
	if rec.Code != wantStatus {
		t.Fatalf("%s %s want %d, got %d: %s", method, path, wantStatus, rec.Code, rec.Body.String())
	}
}

func TestAPI_AG11_TrustPolicyCRUDAndStrictHITLPreservation(t *testing.T) {
	srv, _, _ := newAG11WebTestServer(t)
	h := srv.Handler()

	t.Run("initial_get", func(t *testing.T) {
		initial := doAG11ExpectJSON[schema.TrustPolicyResponse](t, h, http.MethodGet, "/api/trust-policy", "", false, http.StatusOK)
		if initial.HasOverride || initial.StrictHITL || initial.Base.DefaultApproval != "manual" {
			t.Fatalf("unexpected initial trust policy: %+v", initial)
		}
	})

	t.Run("put_custom_runtime_rules", func(t *testing.T) {
		putBody := `{
			"strict_hitl": false,
			"default_approval": "manual",
			"auto_approve_rules": [{"from":"plan","to":"dev","type":"task"}],
			"require_manual_if_scope_lock": false,
			"max_auto_hops": 4
		}`
		updated := doAG11ExpectJSON[schema.TrustPolicyResponse](t, h, http.MethodPut, "/api/trust-policy", putBody, true, http.StatusOK)
		if !updated.HasOverride || updated.StrictHITL || len(updated.Effective.AutoApproveRules) != 1 || updated.Effective.MaxAutoHops != 4 {
			t.Fatalf("unexpected updated trust policy: %+v", updated)
		}
	})

	t.Run("toggle_strict_hitl_on", func(t *testing.T) {
		strictOnBody := `{
			"strict_hitl": true,
			"default_approval": "manual",
			"auto_approve_rules": [{"from":"plan","to":"dev","type":"task"}],
			"require_manual_if_scope_lock": false,
			"max_auto_hops": 4
		}`
		strictOn := doAG11ExpectJSON[schema.TrustPolicyResponse](t, h, http.MethodPut, "/api/trust-policy", strictOnBody, true, http.StatusOK)
		if !strictOn.StrictHITL || len(strictOn.Effective.AutoApproveRules) != 0 {
			t.Fatalf("expected StrictHITL=true to mask effective rules, got %+v", strictOn)
		}
	})

	t.Run("toggle_strict_hitl_off_restores_rules", func(t *testing.T) {
		strictOff := doAG11ExpectJSON[schema.TrustPolicyResponse](t, h, http.MethodPut, "/api/trust-policy", `{"strict_hitl": false}`, true, http.StatusOK)
		if strictOff.StrictHITL || len(strictOff.Effective.AutoApproveRules) != 1 || strictOff.Effective.AutoApproveRules[0].From != "plan" {
			t.Fatalf("expected StrictHITL OFF to restore runtime rule plan->dev, got %+v", strictOff)
		}
	})
}

func TestAPI_AG11_TrustPolicyValidationAndReset(t *testing.T) {
	srv, _, _ := newAG11WebTestServer(t)
	h := srv.Handler()

	invalidCases := []struct {
		name string
		body string
	}{
		{name: "invalid_default_approval", body: `{"default_approval":"yolo"}`},
		{name: "rule_to_human", body: `{"auto_approve_rules":[{"from":"dev","to":"human","type":"review"}]}`},
		{name: "rule_to_user_alias", body: `{"auto_approve_rules":[{"from":"dev","to":"user","type":"review"}]}`},
		{name: "empty_rule", body: `{"auto_approve_rules":[{}]}`},
		{name: "negative_max_auto_hops", body: `{"max_auto_hops":-1}`},
		{name: "excessive_max_auto_hops", body: `{"max_auto_hops":101}`},
		{name: "invalid_rule_type", body: `{"auto_approve_rules":[{"from":"dev","to":"test","type":"bogus"}]}`},
	}
	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			doAG11ExpectStatus(t, h, http.MethodPut, "/api/trust-policy", tc.body, true, http.StatusBadRequest)
		})
	}

	resetResp := doAG11ExpectJSON[schema.TrustPolicyResponse](t, h, http.MethodDelete, "/api/trust-policy/override", "", false, http.StatusOK)
	if resetResp.HasOverride {
		t.Fatalf("expected HasOverride=false after reset, got %+v", resetResp)
	}
}

func TestAPI_AG11_SessionModeAndScopeControl(t *testing.T) {
	srv, mgr, ws := newAG11WebTestServer(t)
	h := srv.Handler()

	if err := mgr.Create(&session.Session{
		ID:        "sess-web-1",
		Mode:      "DEV",
		PID:       os.Getpid(),
		Workspace: ws,
	}); err != nil {
		t.Fatalf("create sess-web-1: %v", err)
	}

	// Update mode -> TEST
	sv := doAG11ExpectJSON[schema.SessionView](t, h, http.MethodPatch, "/api/sessions/sess-web-1/mode", `{"mode":"TEST"}`, true, http.StatusOK)
	if sv.Mode != "TEST" {
		t.Fatalf("expected mode TEST, got %s", sv.Mode)
	}

	// Invalid mode -> 400
	doAG11ExpectStatus(t, h, http.MethodPatch, "/api/sessions/sess-web-1/mode", `{"mode":"NONEXISTENT"}`, true, http.StatusBadRequest)

	// Update scope -> ManualScopeLock=true
	sv = doAG11ExpectJSON[schema.SessionView](t, h, http.MethodPatch, "/api/sessions/sess-web-1/scope", `{"allowed_write_paths":["internal/hub/**"]}`, true, http.StatusOK)
	if !sv.ManualScopeLock || len(sv.AllowedWritePaths) != 1 || sv.AllowedWritePaths[0] != "internal/hub/**" {
		t.Fatalf("unexpected scope response: %+v", sv)
	}

	// Empty array [] -> unlocks ManualScopeLock
	sv = doAG11ExpectJSON[schema.SessionView](t, h, http.MethodPatch, "/api/sessions/sess-web-1/scope", `{"allowed_write_paths":[]}`, true, http.StatusOK)
	if sv.ManualScopeLock || len(sv.AllowedWritePaths) != 0 {
		t.Fatalf("expected empty scope array to clear ManualScopeLock, got %+v", sv)
	}

	// Invalid scope paths -> 400 (traversal and absolute path)
	doAG11ExpectStatus(t, h, http.MethodPatch, "/api/sessions/sess-web-1/scope", `{"allowed_write_paths":["../etc/passwd"]}`, true, http.StatusBadRequest)
	doAG11ExpectStatus(t, h, http.MethodPatch, "/api/sessions/sess-web-1/scope", `{"allowed_write_paths":["/etc/passwd"]}`, true, http.StatusBadRequest)
}

func TestAPI_AG11_SessionPauseResumeAndWorkspaceIsolation(t *testing.T) {
	srv, mgr, ws := newAG11WebTestServer(t)
	h := srv.Handler()

	if err := mgr.Create(&session.Session{
		ID:        "sess-web-2",
		Mode:      "DEV",
		PID:       os.Getpid(),
		Workspace: ws,
	}); err != nil {
		t.Fatalf("create sess-web-2: %v", err)
	}
	if err := mgr.Create(&session.Session{
		ID:        "sess-other-ws",
		Mode:      "DEV",
		PID:       os.Getpid(),
		Workspace: t.TempDir(),
	}); err != nil {
		t.Fatalf("create sess-other-ws: %v", err)
	}

	for i := 0; i < 4; i++ {
		if _, err := mgr.AppendEvent("sess-web-2", session.Event{
			Timestamp: time.Now(),
			Decision:  "deny",
			Tool:      "write_file",
			Target:    "foo.go",
			RuleName:  "session-paused",
			Reason:    "paused",
		}); err != nil {
			t.Fatalf("AppendEvent: %v", err)
		}
	}

	sv := doAG11ExpectJSON[schema.SessionView](t, h, http.MethodPost, "/api/sessions/sess-web-2/pause", `{"reason":"manual check"}`, true, http.StatusOK)
	if !sv.Paused || sv.State != schema.SessionStatePaused || sv.PauseReason != "manual check" {
		t.Fatalf("expected PAUSED state, got %+v", sv)
	}

	// Pause reason > 300 chars -> 400
	tooLong := strings.Repeat("a", 301)
	doAG11ExpectStatus(t, h, http.MethodPost, "/api/sessions/sess-web-2/pause", `{"reason":"`+tooLong+`"}`, true, http.StatusBadRequest)

	// Resume session -> State must NOT be falsely classified as BLOCKED despite prior session-paused events
	resResp := doAG11ExpectJSON[schema.ResumeSessionResponse](t, h, http.MethodPost, "/api/sessions/sess-web-2/resume", `{"notify":true}`, true, http.StatusOK)
	if resResp.Session.Paused || resResp.Pushed {
		t.Fatalf("expected Paused=false and Pushed=false without socket, got %+v", resResp)
	}
	if resResp.Session.State == schema.SessionStateBlocked || resResp.Session.State == schema.SessionStatePaused {
		t.Fatalf("expected resumed session state to recover (not BLOCKED/PAUSED), got %s", resResp.Session.State)
	}

	// Cross-workspace & non-existent session 404 isolation across all 4 endpoints
	isolationChecks := []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodPatch, "/api/sessions/sess-other-ws/mode", `{"mode":"TEST"}`},
		{http.MethodPatch, "/api/sessions/sess-other-ws/scope", `{"allowed_write_paths":["internal/hub/**"]}`},
		{http.MethodPost, "/api/sessions/sess-other-ws/pause", `{"reason":"x"}`},
		{http.MethodPost, "/api/sessions/sess-other-ws/resume", `{"notify":false}`},
		{http.MethodPatch, "/api/sessions/nonexistent-sess/mode", `{"mode":"TEST"}`},
		{http.MethodPatch, "/api/sessions/nonexistent-sess/scope", `{"allowed_write_paths":["internal/hub/**"]}`},
		{http.MethodPost, "/api/sessions/nonexistent-sess/pause", `{"reason":"x"}`},
		{http.MethodPost, "/api/sessions/nonexistent-sess/resume", `{"notify":false}`},
	}
	for _, tc := range isolationChecks {
		doAG11ExpectStatus(t, h, tc.method, tc.path, tc.body, true, http.StatusNotFound)
	}
}

func TestAPI_AG11_SSEBroadcastOnControlMutations(t *testing.T) {
	srv, mgr, ws := newAG11WebTestServer(t)
	httpSrv := httptest.NewServer(srv.Handler())
	t.Cleanup(httpSrv.Close)

	if err := mgr.Create(&session.Session{
		ID:        "sess-sse-1",
		Mode:      "DEV",
		PID:       os.Getpid(),
		Workspace: ws,
	}); err != nil {
		t.Fatalf("create sess-sse-1: %v", err)
	}

	sseCtx, sseCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer sseCancel()
	sseReq, err := http.NewRequestWithContext(sseCtx, http.MethodGet, httpSrv.URL+"/api/events", nil)
	if err != nil {
		t.Fatalf("new sse req: %v", err)
	}
	sseResp, err := http.DefaultClient.Do(sseReq)
	if err != nil {
		t.Fatalf("open sse: %v", err)
	}
	t.Cleanup(func() { closeMust(t, sseResp.Body) })

	frames := startAG3SSEReader(sseResp.Body)
	waitForSSEEvent(sseCtx, t, frames, string(schema.SSEEventSnapshot))

	mutations := []struct {
		name   string
		method string
		path   string
		body   string
	}{
		{name: "pause", method: http.MethodPost, path: "/api/sessions/sess-sse-1/pause", body: `{"reason":"sse check"}`},
		{name: "resume", method: http.MethodPost, path: "/api/sessions/sess-sse-1/resume", body: `{"notify":false}`},
		{name: "mode", method: http.MethodPatch, path: "/api/sessions/sess-sse-1/mode", body: `{"mode":"TEST"}`},
		{name: "scope", method: http.MethodPatch, path: "/api/sessions/sess-sse-1/scope", body: `{"allowed_write_paths":["internal/hub/**"]}`},
		{name: "trust_policy", method: http.MethodPut, path: "/api/trust-policy", body: `{"strict_hitl":true}`},
	}

	for _, m := range mutations {
		t.Run(m.name, func(t *testing.T) {
			resp := doJSONRequest(t, m.method, httpSrv.URL+m.path, m.body, "")
			defer closeMust(t, resp.Body)
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("%s %s want 200, got %d: %s", m.method, m.path, resp.StatusCode, string(readAllMust(t, resp.Body)))
			}
			frame := waitForSSEEvent(sseCtx, t, frames, string(schema.SSEEventSystemLog))
			logData := decodeStrict[schema.SystemLogEventData](t, strings.NewReader(frame.data))
			if logData.Timestamp.IsZero() || logData.Title == "" {
				t.Errorf("%s expected structured SSE system_log, got %+v", m.name, logData)
			}
		})
	}
}
