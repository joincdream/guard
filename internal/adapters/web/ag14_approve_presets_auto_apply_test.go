package web_test

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"guard/internal/adapters/web/contract/schema"
)

func mustListPresets(t *testing.T, h http.Handler) []schema.ApprovePreset {
	t.Helper()
	rec := doAG9Request(t, h, http.MethodGet, "/api/approve-presets", "", false)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/approve-presets: want 200, got %d body=%s", rec.Code, rec.Body.String())
	}
	var resp schema.ApprovePresetListResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal ApprovePresetListResponse: %v", err)
	}
	return resp.Presets
}

func presetByID(presets []schema.ApprovePreset, id string) (schema.ApprovePreset, bool) {
	for _, p := range presets {
		if p.ID == id {
			return p, true
		}
	}
	return schema.ApprovePreset{}, false
}

func assertPresetAutoApply(t *testing.T, presets []schema.ApprovePreset, want map[string]bool) {
	t.Helper()
	for id, wantVal := range want {
		got, ok := presetByID(presets, id)
		if !ok {
			t.Fatalf("missing preset %q in list", id)
		}
		if got.AutoApply != wantVal {
			t.Errorf("preset %q: AutoApply=%v, want %v", id, got.AutoApply, wantVal)
		}
	}
}

func TestAPI_AG14_AutoApplyDefaultAndExclusivePerRoute(t *testing.T) {
	presetsPath := filepath.Join(t.TempDir(), "approve-presets.json")
	srv, _ := newAG9WebTestServer(t, presetsPath)
	h := srv.Handler()

	// 1. auto_apply omitted (nil) -> defaults to true
	p1 := mustPostPreset(t, h, `{"from_mode":"plan","to_mode":"dev","comment":"첫 번째 기본 지시어"}`)
	if !p1.AutoApply {
		t.Fatalf("expected omitted auto_apply to default to true, got %+v", p1)
	}

	// 2. Different route preset -> independent auto_apply=true
	pOther := mustPostPreset(t, h, `{"from_mode":"dev","to_mode":"test","comment":"DEV->TEST 기본"}`)
	if !pOther.AutoApply {
		t.Fatalf("expected different route preset auto_apply=true, got %+v", pOther)
	}

	// 3. Second preset on same route (plan->dev) with auto_apply=true -> clears p1.AutoApply to false
	p2 := mustPostPreset(t, h, `{"from_mode":"plan","to_mode":"dev","comment":"두 번째 기본 지시어","auto_apply":true}`)
	assertPresetAutoApply(t, mustListPresets(t, h), map[string]bool{
		p1.ID:     false,
		p2.ID:     true,
		pOther.ID: true,
	})

	// 4. Explicit auto_apply=false on same route preserves existing default (p2)
	p3 := mustPostPreset(t, h, `{"from_mode":"plan","to_mode":"dev","comment":"비기본 보조 지시어","auto_apply":false}`)
	assertPresetAutoApply(t, mustListPresets(t, h), map[string]bool{
		p2.ID: true,
		p3.ID: false,
	})

	// 5. Re-saving existing comment p1 with auto_apply=true promotes p1 back and demotes p2
	p1Promoted := mustPostPreset(t, h, `{"from_mode":"plan","to_mode":"dev","comment":"첫 번째 기본 지시어","auto_apply":true}`)
	if p1Promoted.ID != p1.ID {
		t.Fatalf("expected existing p1 promoted in-place, got %+v", p1Promoted)
	}
	assertPresetAutoApply(t, mustListPresets(t, h), map[string]bool{
		p1.ID: true,
		p2.ID: false,
	})

	// Verify persisted file version is 2
	raw, err := os.ReadFile(presetsPath)
	if err != nil {
		t.Fatalf("read persisted preset file: %v", err)
	}
	var file schema.ApprovePresetFile
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatalf("unmarshal persisted preset file: %v", err)
	}
	if file.Version != 2 {
		t.Errorf("expected persisted approvePresetFileVersion=2, got %d", file.Version)
	}
}

func TestAPI_AG14_LegacyV1PresetsNormalizedOnLoad(t *testing.T) {
	presetsPath := filepath.Join(t.TempDir(), "approve-presets.json")
	base := time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)

	legacyFile := schema.ApprovePresetFile{
		Version: 1,
		Presets: []schema.ApprovePreset{
			{
				ID:        "p-plan-dev-old",
				FromMode:  "plan",
				ToMode:    "dev",
				Comment:   "구버전 오래된 프리셋",
				UpdatedAt: base.Add(1 * time.Minute),
			},
			{
				ID:        "p-plan-dev-new",
				FromMode:  "plan",
				ToMode:    "dev",
				Comment:   "구버전 최신 프리셋",
				UpdatedAt: base.Add(5 * time.Minute),
			},
			{
				ID:        "p-any-test",
				FromMode:  "*",
				ToMode:    "test",
				Comment:   "TEST 수신 최신 프리셋",
				UpdatedAt: base.Add(3 * time.Minute),
			},
			{
				ID:        "p-global",
				FromMode:  "*",
				ToMode:    "*",
				Comment:   "전역 프리셋은 자동적용 제외",
				UpdatedAt: base.Add(10 * time.Minute),
			},
		},
	}
	raw, err := json.MarshalIndent(legacyFile, "", "  ")
	if err != nil {
		t.Fatalf("marshal legacy v1 file: %v", err)
	}
	if err := os.WriteFile(presetsPath, raw, 0o600); err != nil {
		t.Fatalf("write legacy v1 file: %v", err)
	}

	srv, _ := newAG9WebTestServer(t, presetsPath)
	assertPresetAutoApply(t, mustListPresets(t, srv.Handler()), map[string]bool{
		"p-plan-dev-old": false,
		"p-plan-dev-new": true,
		"p-any-test":     true,
		"p-global":       false,
	})
}
