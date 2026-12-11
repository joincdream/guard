package web_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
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

func newAG9WebTestServer(t *testing.T, presetsPath string) (contract.Server, handoff.Coordinator) {
	t.Helper()
	ws := t.TempDir()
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
		Addr:               "127.0.0.1:0",
		SessionManager:     mgr,
		Coordinator:        coord,
		WorkspaceRoot:      ws,
		ApprovePresetsPath: presetsPath,
		PollInterval:       50 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("web.NewServer: %v", err)
	}
	return srv, coord
}

func doAG9Request(t *testing.T, h http.Handler, method, path, body string, setContentType bool) *httptest.ResponseRecorder {
	t.Helper()
	var req *http.Request
	if body == "" {
		req = httptest.NewRequest(method, path, nil)
	} else {
		req = httptest.NewRequest(method, path, strings.NewReader(body))
	}
	req.Host = "127.0.0.1:8787"
	req.Header.Set("Origin", "http://127.0.0.1:8787")
	if setContentType {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestAPI_AG9_ApproveMessageCompatAndValidation(t *testing.T) {
	presetsPath := filepath.Join(t.TempDir(), "approve-presets.json")
	srv, coord := newAG9WebTestServer(t, presetsPath)
	h := srv.Handler()
	ctx := context.Background()

	sendPending := func(summary string) string {
		t.Helper()
		it, err := coord.Send(ctx, handoff.SendRequest{
			Type:    handoff.TypeTask,
			From:    handoff.HandoffNode{Mode: "plan"},
			To:      handoff.HandoffNode{Mode: "dev"},
			Summary: summary,
		})
		if err != nil {
			t.Fatalf("coord.Send: %v", err)
		}
		return it.ID
	}

	// 1. 본문 없는 POST /api/messages/{id}/approve -> 200 OK (하위 호환)
	idEmpty := sendPending("empty body approve")
	rec := doAG9Request(t, h, http.MethodPost, "/api/messages/"+idEmpty+"/approve", "", false)
	if rec.Code != http.StatusOK {
		t.Fatalf("empty body approve: want 200, got %d body=%s", rec.Code, rec.Body.String())
	}

	// 2. {} 본문 -> 200 OK
	idObj := sendPending("empty json object approve")
	rec = doAG9Request(t, h, http.MethodPost, "/api/messages/"+idObj+"/approve", `{}`, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("{} approve: want 200, got %d body=%s", rec.Code, rec.Body.String())
	}

	// 3. {"comment":"지시사항"} -> 200 OK & approve_comment 반환
	idWithComment := sendPending("commented approve")
	rec = doAG9Request(t, h, http.MethodPost, "/api/messages/"+idWithComment+"/approve", `{"comment":"  단위 테스트 추가 필수  "}`, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("commented approve: want 200, got %d body=%s", rec.Code, rec.Body.String())
	}
	var apprResp schema.ApproveMessageResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &apprResp); err != nil {
		t.Fatalf("unmarshal ApproveMessageResponse: %v", err)
	}
	if apprResp.Message.ApproveComment != "단위 테스트 추가 필수" {
		t.Errorf("ApproveComment = %q, want %q", apprResp.Message.ApproveComment, "단위 테스트 추가 필수")
	}

	// 4. 잘못된 JSON 문법 -> 400 INVALID_INPUT
	idBadJSON := sendPending("bad json approve")
	rec = doAG9Request(t, h, http.MethodPost, "/api/messages/"+idBadJSON+"/approve", `{"comment":`, true)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("malformed JSON approve: want 400, got %d body=%s", rec.Code, rec.Body.String())
	}

	// 5. 2,001자 초과 코멘트 -> 400 INVALID_INPUT
	idTooLong := sendPending("too long approve")
	longBody, err := json.Marshal(schema.ApproveMessageRequest{Comment: strings.Repeat("a", 2001)})
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	rec = doAG9Request(t, h, http.MethodPost, "/api/messages/"+idTooLong+"/approve", string(longBody), true)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("2001 rune comment approve: want 400, got %d body=%s", rec.Code, rec.Body.String())
	}
}

func TestAPI_AG9_ApprovePresetsEmptyAndValidation(t *testing.T) {
	dir := t.TempDir()
	presetsPath := filepath.Join(dir, "nested", "approve-presets.json")
	srv, _ := newAG9WebTestServer(t, presetsPath)
	h := srv.Handler()

	// 1. 파일 미존재 시 GET -> 200 OK + 빈 배열 []
	rec := doAG9Request(t, h, http.MethodGet, "/api/approve-presets", "", false)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET missing presets: want 200, got %d body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"presets":[]`) {
		t.Errorf("expected non-null empty presets array [], got %s", rec.Body.String())
	}

	// 2. 유효성 검증 실패 -> 400
	invalidPayloads := []string{
		`{"from_mode":"plan","to_mode":"dev","comment":"   "}`,
		`{"from_mode":"../evil","to_mode":"dev","comment":"bad mode"}`,
		`{"from_mode":"plan","to_mode":"bad mode","comment":"bad to_mode"}`,
		fmt.Sprintf(`{"from_mode":"plan","to_mode":"dev","comment":%q}`, strings.Repeat("가", 2001)),
	}
	for _, body := range invalidPayloads {
		r := doAG9Request(t, h, http.MethodPost, "/api/approve-presets", body, true)
		if r.Code != http.StatusBadRequest {
			t.Errorf("POST invalid preset (%s): want 400, got %d body=%s", body[:min(len(body), 60)], r.Code, r.Body.String())
		}
	}
}

func mustPostPreset(t *testing.T, h http.Handler, body string) schema.ApprovePreset {
	t.Helper()
	rec := doAG9Request(t, h, http.MethodPost, "/api/approve-presets", body, true)
	if rec.Code != http.StatusOK && rec.Code != http.StatusCreated {
		t.Fatalf("POST preset failed: want 200/201, got %d body=%s", rec.Code, rec.Body.String())
	}
	var p schema.ApprovePreset
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatalf("unmarshal ApprovePreset: %v", err)
	}
	return p
}

func TestAPI_AG9_ApprovePresetsCRUD(t *testing.T) {
	dir := t.TempDir()
	presetsPath := filepath.Join(dir, "nested", "approve-presets.json")
	srv, _ := newAG9WebTestServer(t, presetsPath)
	h := srv.Handler()

	// 1. 정상 저장 + 파일 권한 0o600 + 중복 저장 시 updated_at만 갱신
	p1 := mustPostPreset(t, h, `{"from_mode":"PLAN","to_mode":"DEV","comment":"  커버리지 확인  "}`)
	if p1.FromMode != "plan" || p1.ToMode != "dev" || p1.Comment != "커버리지 확인" || p1.ID == "" {
		t.Errorf("unexpected saved preset p1: %+v", p1)
	}
	info, err := os.Stat(presetsPath)
	if err != nil {
		t.Fatalf("Stat presetsPath: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("presets file perm = %#o, want 0600", info.Mode().Perm())
	}

	time.Sleep(15 * time.Millisecond)
	p1Dup := mustPostPreset(t, h, `{"from_mode":"plan","to_mode":"dev","comment":"커버리지 확인"}`)
	if p1Dup.ID != p1.ID || !p1Dup.UpdatedAt.After(p1.UpdatedAt) {
		t.Errorf("duplicate preset should keep ID and bump updated_at: before=%+v after=%+v", p1, p1Dup)
	}

	// 2. DELETE 정상 삭제(200) 및 미존재 삭제(404)
	recDel := doAG9Request(t, h, http.MethodDelete, "/api/approve-presets/"+p1.ID, "", false)
	if recDel.Code != http.StatusOK {
		t.Fatalf("DELETE existing preset: want 200, got %d body=%s", recDel.Code, recDel.Body.String())
	}
	recDelMissing := doAG9Request(t, h, http.MethodDelete, "/api/approve-presets/nonexistent-id", "", false)
	if recDelMissing.Code != http.StatusNotFound {
		t.Fatalf("DELETE missing preset: want 404, got %d body=%s", recDelMissing.Code, recDelMissing.Body.String())
	}
}

func TestAPI_AG9_ApprovePresetsCapAndCorruptFileProtection(t *testing.T) {
	dir := t.TempDir()
	presetsPath := filepath.Join(dir, "nested", "approve-presets.json")
	srv, _ := newAG9WebTestServer(t, presetsPath)
	h := srv.Handler()

	// 1. 50건 상한 검증 (55건 저장 시 최신 50건 유지)
	for i := 1; i <= 55; i++ {
		body := fmt.Sprintf(`{"from_mode":"*","to_mode":"dev","comment":"preset-%02d"}`, i)
		r := doAG9Request(t, h, http.MethodPost, "/api/approve-presets", body, true)
		if r.Code != http.StatusOK && r.Code != http.StatusCreated {
			t.Fatalf("POST preset %d failed: %d %s", i, r.Code, r.Body.String())
		}
	}
	recList := doAG9Request(t, h, http.MethodGet, "/api/approve-presets", "", false)
	if recList.Code != http.StatusOK {
		t.Fatalf("GET presets after cap: want 200, got %d", recList.Code)
	}
	var listResp schema.ApprovePresetListResponse
	if err := json.Unmarshal(recList.Body.Bytes(), &listResp); err != nil {
		t.Fatalf("unmarshal listResp: %v", err)
	}
	if len(listResp.Presets) != 50 {
		t.Errorf("expected 50 presets cap, got %d", len(listResp.Presets))
	}

	// 2. 손상된 JSON 파일: GET/POST 모두 500 반환 + 원본 손상 파일 덮어쓰지 않음
	corruptBytes := []byte("{corrupted json!!!")
	if err := os.WriteFile(presetsPath, corruptBytes, 0o600); err != nil {
		t.Fatalf("WriteFile corrupt: %v", err)
	}
	if r := doAG9Request(t, h, http.MethodGet, "/api/approve-presets", "", false); r.Code != http.StatusInternalServerError {
		t.Errorf("GET corrupt presets: want 500, got %d body=%s", r.Code, r.Body.String())
	}
	if r := doAG9Request(t, h, http.MethodPost, "/api/approve-presets", `{"comment":"do not overwrite"}`, true); r.Code != http.StatusInternalServerError {
		t.Errorf("POST corrupt presets: want 500, got %d body=%s", r.Code, r.Body.String())
	}
	afterCorrupt, err := os.ReadFile(presetsPath)
	if err != nil {
		t.Fatalf("ReadFile corrupt after POST: %v", err)
	}
	if !bytes.Equal(corruptBytes, afterCorrupt) {
		t.Errorf("corrupt presets file must NOT be overwritten on error")
	}
}
