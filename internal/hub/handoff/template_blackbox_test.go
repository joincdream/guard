package handoff_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"guard/internal/hub/handoff"
	"guard/internal/hub/session"
)

func writeTemplateFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("MkdirAll(%q): %v", dir, err)
	}
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatalf("WriteFile(%q): %v", p, err)
	}
	return p
}

func sampleItem(typ handoff.HandoffType) handoff.HandoffItem {
	return handoff.HandoffItem{
		ID:        "hnd-20261129-11112222",
		RootID:    "hnd-20261129-11112222",
		BoardPath: ".guard/board/hnd-20261129-11112222.md",
		Type:      typ,
		Status:    handoff.StatusDelivered,
		From:      handoff.HandoffNode{Mode: "plan", SessionID: "sess-plan"},
		To:        handoff.HandoffNode{Mode: "dev", SessionID: "sess-dev"},
		Summary:   "템플릿 테스트 요약",
		Details: &handoff.HandoffDetails{
			Goal:               "목표 G",
			AcceptanceCriteria: []string{"AC-1"},
			DefectID:           "DEF-77",
			Severity:           "high",
		},
		References: []string{"doc/a.md", "@doc/b.md"},
		Targets:    []string{"pkg/x.go"},
		CreatedAt:  time.Date(2026, 11, 29, 12, 34, 0, 0, time.UTC),
		UpdatedAt:  time.Date(2026, 11, 29, 12, 34, 0, 0, time.UTC),
	}
}

// =============================================================================
// 2.1 계층적 템플릿 해석 & 유형 매칭 (TC-TMPL-RES-01 ~ TC-TMPL-RES-05)
// =============================================================================

func TestTmplRes01_ZeroConfigEmbeddedFallback(t *testing.T) {
	cases := []struct {
		name string
		dirs []string
	}{
		{"nil_dirs", nil},
		{"empty_dirs", []string{}},
		{"nonexistent_dir", []string{filepath.Join(t.TempDir(), "does-not-exist")}},
	}

	item := sampleItem(handoff.TypeTask)
	entry := handoff.BoardEntry{
		Ticket:     item,
		EventLabel: "TASK",
		Note:       "hello",
		Timestamp:  item.CreatedAt,
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r, err := handoff.NewTemplateRenderer(tc.dirs)
			if err != nil {
				t.Fatalf("NewTemplateRenderer(%v) failed: %v", tc.dirs, err)
			}
			env, err := r.RenderEnvelope(item, true)
			if err != nil {
				t.Fatalf("RenderEnvelope failed: %v", err)
			}
			if !strings.Contains(env, item.ID) || !strings.Contains(env, item.Summary) {
				t.Errorf("embedded envelope missing expected content:\n%s", env)
			}
			bd, err := r.RenderBoardEntry(entry)
			if err != nil {
				t.Fatalf("RenderBoardEntry failed: %v", err)
			}
			if !strings.Contains(bd, item.ID) || !strings.Contains(bd, item.Summary) {
				t.Errorf("embedded board entry missing expected content:\n%s", bd)
			}
		})
	}
}

func TestTmplRes02_TypeSpecificOverDefault(t *testing.T) {
	dir := t.TempDir()
	writeTemplateFile(t, dir, "envelope.default.md.tmpl", "ENV-DEFAULT: {{ .Item.Summary }}")
	writeTemplateFile(t, dir, "envelope.fix.md.tmpl", "ENV-FIX-ONLY: {{ .Item.Summary }}")
	writeTemplateFile(t, dir, "board.default.md.tmpl", "BOARD-DEFAULT: {{ .Item.Summary }}")
	writeTemplateFile(t, dir, "board.fix.md.tmpl", "BOARD-FIX-ONLY: {{ .Item.Summary }}")

	r, err := handoff.NewTemplateRenderer([]string{dir})
	if err != nil {
		t.Fatalf("NewTemplateRenderer: %v", err)
	}

	fixEnv, err := r.RenderEnvelope(sampleItem(handoff.TypeFix), true)
	if err != nil {
		t.Fatalf("RenderEnvelope(fix): %v", err)
	}
	if !strings.Contains(fixEnv, "ENV-FIX-ONLY:") || strings.Contains(fixEnv, "ENV-DEFAULT:") {
		t.Errorf("fix envelope should use envelope.fix.md.tmpl, got:\n%s", fixEnv)
	}

	taskEnv, err := r.RenderEnvelope(sampleItem(handoff.TypeTask), true)
	if err != nil {
		t.Fatalf("RenderEnvelope(task): %v", err)
	}
	if !strings.Contains(taskEnv, "ENV-DEFAULT:") {
		t.Errorf("task envelope should fall back to envelope.default.md.tmpl, got:\n%s", taskEnv)
	}

	fixBoard, err := r.RenderBoardEntry(handoff.BoardEntry{Ticket: sampleItem(handoff.TypeFix), EventLabel: "FIX", Timestamp: time.Now().UTC()})
	if err != nil {
		t.Fatalf("RenderBoardEntry(fix): %v", err)
	}
	if !strings.Contains(fixBoard, "BOARD-FIX-ONLY:") {
		t.Errorf("fix board should use board.fix.md.tmpl, got:\n%s", fixBoard)
	}

	taskBoard, err := r.RenderBoardEntry(handoff.BoardEntry{Ticket: sampleItem(handoff.TypeTask), EventLabel: "TASK", Timestamp: time.Now().UTC()})
	if err != nil {
		t.Fatalf("RenderBoardEntry(task): %v", err)
	}
	if !strings.Contains(taskBoard, "BOARD-DEFAULT:") {
		t.Errorf("task board should use board.default.md.tmpl, got:\n%s", taskBoard)
	}
}

func TestTmplRes03_DirectoryPriorityOrder(t *testing.T) {
	dirPolicy := filepath.Join(t.TempDir(), "policy")
	dirWorkspace := filepath.Join(t.TempDir(), "workspace")
	dirGlobal := filepath.Join(t.TempDir(), "global")

	pPolicy := writeTemplateFile(t, dirPolicy, "envelope.fix.md.tmpl", "FROM-POLICY: {{ .Item.ID }}")
	pWorkspace := writeTemplateFile(t, dirWorkspace, "envelope.fix.md.tmpl", "FROM-WORKSPACE: {{ .Item.ID }}")
	writeTemplateFile(t, dirGlobal, "envelope.fix.md.tmpl", "FROM-GLOBAL: {{ .Item.ID }}")

	r, err := handoff.NewTemplateRenderer([]string{dirPolicy, dirWorkspace, dirGlobal})
	if err != nil {
		t.Fatalf("NewTemplateRenderer: %v", err)
	}

	out1, err := r.RenderEnvelope(sampleItem(handoff.TypeFix), false)
	if err != nil {
		t.Fatalf("RenderEnvelope 1: %v", err)
	}
	if !strings.Contains(out1, "FROM-POLICY:") {
		t.Errorf("expected policy dir priority, got:\n%s", out1)
	}

	if err := os.Remove(pPolicy); err != nil {
		t.Fatalf("Remove policy template: %v", err)
	}
	out2, err := r.RenderEnvelope(sampleItem(handoff.TypeFix), false)
	if err != nil {
		t.Fatalf("RenderEnvelope 2: %v", err)
	}
	if !strings.Contains(out2, "FROM-WORKSPACE:") {
		t.Errorf("expected workspace dir priority after removing policy, got:\n%s", out2)
	}

	if err := os.Remove(pWorkspace); err != nil {
		t.Fatalf("Remove workspace template: %v", err)
	}
	out3, err := r.RenderEnvelope(sampleItem(handoff.TypeFix), false)
	if err != nil {
		t.Fatalf("RenderEnvelope 3: %v", err)
	}
	if !strings.Contains(out3, "FROM-GLOBAL:") {
		t.Errorf("expected global dir priority after removing workspace, got:\n%s", out3)
	}
}

func TestTmplRes04_HigherDirDefaultVsLowerDirTypeSpecific(t *testing.T) {
	dirHigh := filepath.Join(t.TempDir(), "high")
	dirLow := filepath.Join(t.TempDir(), "low")

	writeTemplateFile(t, dirHigh, "envelope.default.md.tmpl", "HIGH-DIR-DEFAULT: {{ .Item.ID }}")
	writeTemplateFile(t, dirLow, "envelope.fix.md.tmpl", "LOW-DIR-FIX: {{ .Item.ID }}")

	r, err := handoff.NewTemplateRenderer([]string{dirHigh, dirLow})
	if err != nil {
		t.Fatalf("NewTemplateRenderer: %v", err)
	}

	out, err := r.RenderEnvelope(sampleItem(handoff.TypeFix), false)
	if err != nil {
		t.Fatalf("RenderEnvelope: %v", err)
	}
	// 설계서 3.2절: "각 디렉토리에서 아래 순서로 첫 번째 존재하는 파일을 선택합니다."
	if !strings.Contains(out, "HIGH-DIR-DEFAULT:") {
		t.Errorf("higher-priority dir default template should win over lower-priority dir type template per doc/15 3.2, got:\n%s", out)
	}
}

func TestTmplRes05_DefaultTemplateFilesAndDefensiveCopy(t *testing.T) {
	files1 := handoff.DefaultTemplateFiles()
	for _, req := range []string{"envelope.default.md.tmpl", "board.default.md.tmpl"} {
		v, ok := files1[req]
		if !ok || strings.TrimSpace(v) == "" {
			t.Errorf("DefaultTemplateFiles() missing or empty %q", req)
		}
	}

	// 반환 맵 변조 시 내부 상태 오염 여부 확인
	files1["envelope.default.md.tmpl"] = "CORRUPTED"
	files1["injected.md.tmpl"] = "EVIL"

	files2 := handoff.DefaultTemplateFiles()
	if files2["envelope.default.md.tmpl"] == "CORRUPTED" {
		t.Errorf("DefaultTemplateFiles() returned mutable shared map (corrupted existing key)")
	}
	if _, leaked := files2["injected.md.tmpl"]; leaked {
		t.Errorf("DefaultTemplateFiles() returned mutable shared map (leaked injected key)")
	}
}

// =============================================================================
// 2.2 프로토콜 마커 강제 래핑 & Board 헤더 보호 (TC-TMPL-WRAP-01 ~ TC-TMPL-WRAP-04)
// =============================================================================

func TestTmplWrap01_ProtocolMarkersForcedWrapping(t *testing.T) {
	dir := t.TempDir()
	writeTemplateFile(t, dir, "envelope.task.md.tmpl", "CUSTOM BODY: {{ .Item.Summary }}")

	r, err := handoff.NewTemplateRenderer([]string{dir})
	if err != nil {
		t.Fatalf("NewTemplateRenderer: %v", err)
	}

	// (a) ParentID 없음
	itNoParent := sampleItem(handoff.TypeTask)
	itNoParent.ParentID = ""
	out1, err := r.RenderEnvelope(itNoParent, false)
	if err != nil {
		t.Fatalf("RenderEnvelope(no parent): %v", err)
	}
	lines1 := strings.Split(strings.TrimSpace(out1), "\n")
	if !strings.HasPrefix(lines1[0], "<!-- GUARD_HANDOFF_ENVELOPE: START (") ||
		!strings.Contains(lines1[0], "ID: "+itNoParent.ID) ||
		!strings.Contains(lines1[0], "Type: task") ||
		!strings.Contains(lines1[0], "Status: delivered") ||
		strings.Contains(lines1[0], "Parent:") {
		t.Errorf("unexpected START marker (no parent): %q", lines1[0])
	}
	if lines1[len(lines1)-1] != "<!-- GUARD_HANDOFF_ENVELOPE: END -->" {
		t.Errorf("unexpected END marker: %q", lines1[len(lines1)-1])
	}
	if !strings.Contains(out1, "CUSTOM BODY: 템플릿 테스트 요약") {
		t.Errorf("custom body missing:\n%s", out1)
	}

	// (b) ParentID 있음
	itWithParent := sampleItem(handoff.TypeTask)
	itWithParent.ParentID = "hnd-20261129-00009999"
	out2, err := r.RenderEnvelope(itWithParent, false)
	if err != nil {
		t.Fatalf("RenderEnvelope(with parent): %v", err)
	}
	lines2 := strings.Split(strings.TrimSpace(out2), "\n")
	if !strings.Contains(lines2[0], "Parent: "+itWithParent.ParentID) {
		t.Errorf("expected Parent in START marker, got: %q", lines2[0])
	}
}

func TestTmplWrap02_RequiredFieldsValidatedBeforeCustomTemplate(t *testing.T) {
	dir := t.TempDir()
	writeTemplateFile(t, dir, "envelope.default.md.tmpl", "STATIC BODY")

	r, err := handoff.NewTemplateRenderer([]string{dir})
	if err != nil {
		t.Fatalf("NewTemplateRenderer: %v", err)
	}

	cases := []handoff.HandoffItem{
		{ID: "", Type: handoff.TypeTask, Summary: "ok"},
		{ID: "hnd-20261129-11112222", Type: "", Summary: "ok"},
		{ID: "hnd-20261129-11112222", Type: handoff.TypeTask, Summary: ""},
		{ID: "hnd-20261129-11112222", Type: handoff.TypeTask, Summary: "   "},
	}
	for i, it := range cases {
		if _, err := r.RenderEnvelope(it, false); !errors.Is(err, handoff.ErrInvalidItem) {
			t.Errorf("case %d: want ErrInvalidItem, got %v", i, err)
		}
	}
}

func TestTmplWrap03_BoardHeaderProtectedAndAppendOnly(t *testing.T) {
	tmplDir := t.TempDir()
	writeTemplateFile(t, tmplDir, "board.default.md.tmpl", "\n---\nCUSTOM-BOARD-ENTRY: {{ .EventLabel }} / {{ .Item.Summary }}\n")

	r, err := handoff.NewTemplateRenderer([]string{tmplDir})
	if err != nil {
		t.Fatalf("NewTemplateRenderer: %v", err)
	}
	bw, err := handoff.NewMarkdownBoardWriterWithRenderer(filepath.Join(t.TempDir(), "board"), r)
	if err != nil {
		t.Fatalf("NewMarkdownBoardWriterWithRenderer: %v", err)
	}

	rootID := "hnd-20261129-abcd1234"
	it := sampleItem(handoff.TypeTask)
	it.ID = rootID
	it.RootID = rootID

	p1, err := bw.Append(handoff.BoardEntry{Ticket: it, EventLabel: "TASK", Timestamp: time.Now().UTC()})
	if err != nil {
		t.Fatalf("1st Append: %v", err)
	}
	b1, err := os.ReadFile(p1)
	if err != nil {
		t.Fatalf("ReadFile 1: %v", err)
	}
	if !strings.HasPrefix(string(b1), "# Ticket Board: "+rootID) {
		t.Errorf("board missing protected top-level header:\n%s", string(b1))
	}
	if !strings.Contains(string(b1), "CUSTOM-BOARD-ENTRY: TASK") {
		t.Errorf("board missing custom rendered entry:\n%s", string(b1))
	}

	it.Summary = "두번째 라운드"
	p2, err := bw.Append(handoff.BoardEntry{Ticket: it, EventLabel: "RESOLVED", Timestamp: time.Now().UTC()})
	if err != nil {
		t.Fatalf("2nd Append: %v", err)
	}
	b2, err := os.ReadFile(p2)
	if err != nil {
		t.Fatalf("ReadFile 2: %v", err)
	}
	if !bytes.HasPrefix(b2, b1) {
		t.Errorf("Append-Only invariant violated with custom board renderer")
	}
	if !strings.Contains(string(b2), "CUSTOM-BOARD-ENTRY: RESOLVED / 두번째 라운드") {
		t.Errorf("2nd custom board entry missing:\n%s", string(b2))
	}
}

func TestTmplWrap04_CoordinatorWithRendererIntegration(t *testing.T) {
	ws := t.TempDir()
	tmplDir := filepath.Join(ws, ".agents", "templates", "handoff")
	writeTemplateFile(t, tmplDir, "envelope.fix.md.tmpl", "COORD-CUSTOM-ENV: {{ .Item.Summary }}")
	writeTemplateFile(t, tmplDir, "board.fix.md.tmpl", "\n---\nCOORD-CUSTOM-BOARD: {{ .Item.Summary }}\n")

	r, err := handoff.NewTemplateRenderer([]string{tmplDir})
	if err != nil {
		t.Fatalf("NewTemplateRenderer: %v", err)
	}
	store, err := handoff.NewSQLiteStore(filepath.Join(ws, ".guard", "state.db"))
	if err != nil {
		t.Fatalf("NewSQLiteStore: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	bw, err := handoff.NewMarkdownBoardWriterWithRenderer(filepath.Join(ws, ".guard", "board"), r)
	if err != nil {
		t.Fatalf("NewMarkdownBoardWriterWithRenderer: %v", err)
	}
	sessMgr := session.NewManager(filepath.Join(t.TempDir(), "sessions"))
	if err := sessMgr.Create(&session.Session{ID: "sess-dev", Mode: "DEV", PID: os.Getpid(), Workspace: ws}); err != nil {
		t.Fatalf("Create session: %v", err)
	}

	coord, err := handoff.NewCoordinatorWithRenderer(store, bw, sessMgr, ws, []string{"plan", "dev", "test", "all"}, handoff.TrustPolicy{}, r)
	if err != nil {
		t.Fatalf("NewCoordinatorWithRenderer: %v", err)
	}

	ctx := context.Background()
	item, err := coord.Send(ctx, handoff.SendRequest{
		Type: handoff.TypeFix, From: handoff.HandoffNode{Mode: "test"},
		To: handoff.HandoffNode{Mode: "dev"}, Summary: "통합 커스텀 테스트", Targets: []string{"a.go"},
	})
	if err != nil {
		t.Fatalf("Send: %v", err)
	}
	res, err := coord.Approve(ctx, item.ID, "", "user")
	if err != nil {
		t.Fatalf("Approve: %v", err)
	}

	inboxRaw, err := os.ReadFile(res.InboxPath)
	if err != nil {
		t.Fatalf("ReadFile inbox: %v", err)
	}
	inboxStr := string(inboxRaw)
	if !strings.Contains(inboxStr, "<!-- GUARD_HANDOFF_ENVELOPE: START (") ||
		!strings.Contains(inboxStr, "COORD-CUSTOM-ENV: 통합 커스텀 테스트") ||
		!strings.Contains(inboxStr, "<!-- GUARD_HANDOFF_ENVELOPE: END -->") {
		t.Errorf("inbox missing custom envelope or forced markers:\n%s", inboxStr)
	}

	bp, _ := bw.BoardPath(item.RootID)
	boardRaw, err := os.ReadFile(bp)
	if err != nil {
		t.Fatalf("ReadFile board: %v", err)
	}
	if !strings.Contains(string(boardRaw), "COORD-CUSTOM-BOARD: 통합 커스텀 테스트") {
		t.Errorf("board missing custom entry:\n%s", string(boardRaw))
	}
}

// =============================================================================
// 2.3 안전한 런타임 폴백 & 보안 불변식 (TC-TMPL-SEC-01 ~ TC-TMPL-SEC-06)
// =============================================================================

func TestTmplSec01_SyntaxErrorFallbackEnvelope(t *testing.T) {
	dir := t.TempDir()
	writeTemplateFile(t, dir, "envelope.fix.md.tmpl", "BROKEN {{ .Item.ID ")

	r, err := handoff.NewTemplateRenderer([]string{dir})
	if err != nil {
		t.Fatalf("NewTemplateRenderer: %v", err)
	}

	item := sampleItem(handoff.TypeFix)
	out, err := r.RenderEnvelope(item, true)
	if err != nil {
		t.Fatalf("RenderEnvelope must gracefully fallback on syntax error, got err: %v", err)
	}
	if !strings.Contains(out, "<!-- GUARD_HANDOFF_ENVELOPE: START (") ||
		!strings.Contains(out, item.Summary) ||
		!strings.Contains(out, "<!-- GUARD_HANDOFF_ENVELOPE: END -->") {
		t.Errorf("fallback envelope incomplete:\n%s", out)
	}
}

func TestTmplSec02_ExecErrorFallbackEnvelope(t *testing.T) {
	dir := t.TempDir()
	writeTemplateFile(t, dir, "envelope.fix.md.tmpl", "EXEC-ERR {{ .Item.NoSuchMethod }}")

	r, err := handoff.NewTemplateRenderer([]string{dir})
	if err != nil {
		t.Fatalf("NewTemplateRenderer: %v", err)
	}

	item := sampleItem(handoff.TypeFix)
	out, err := r.RenderEnvelope(item, false)
	if err != nil {
		t.Fatalf("RenderEnvelope must gracefully fallback on exec error, got err: %v", err)
	}
	if !strings.Contains(out, item.Summary) || !strings.Contains(out, "<!-- GUARD_HANDOFF_ENVELOPE: END -->") {
		t.Errorf("fallback envelope incomplete:\n%s", out)
	}
}

func TestTmplSec03_BoardErrorFallback(t *testing.T) {
	dir := t.TempDir()
	writeTemplateFile(t, dir, "board.task.md.tmpl", "BROKEN {{ .Item.NoSuchMethod }}")

	r, err := handoff.NewTemplateRenderer([]string{dir})
	if err != nil {
		t.Fatalf("NewTemplateRenderer: %v", err)
	}

	item := sampleItem(handoff.TypeTask)
	out, err := r.RenderBoardEntry(handoff.BoardEntry{Ticket: item, EventLabel: "TASK", Timestamp: item.CreatedAt})
	if err != nil {
		t.Fatalf("RenderBoardEntry must gracefully fallback, got err: %v", err)
	}
	if !strings.Contains(out, item.ID) || !strings.Contains(out, item.Summary) {
		t.Errorf("fallback board entry incomplete:\n%s", out)
	}
}

func TestTmplSec04_MissingKeyZeroSafe(t *testing.T) {
	dir := t.TempDir()
	writeTemplateFile(t, dir, "envelope.task.md.tmpl", "OK={{ .Item.Summary }}|NIL={{ if .Item.Details }}{{ .Item.Details.Goal }}{{ end }}")

	r, err := handoff.NewTemplateRenderer([]string{dir})
	if err != nil {
		t.Fatalf("NewTemplateRenderer: %v", err)
	}
	it := sampleItem(handoff.TypeTask)
	it.Details = nil
	out, err := r.RenderEnvelope(it, false)
	if err != nil {
		t.Fatalf("RenderEnvelope with nil Details: %v", err)
	}
	if !strings.Contains(out, "OK=템플릿 테스트 요약|NIL=") {
		t.Errorf("unexpected rendered output:\n%s", out)
	}
}

func TestTmplSec05_PathTraversalBlocked(t *testing.T) {
	base := t.TempDir()
	// 상위 디렉토리에 함정 템플릿 배치
	writeTemplateFile(t, base, "evil.md.tmpl", "PWNED-SECRET-TEMPLATE")
	writeTemplateFile(t, base, "envelope.evil.md.tmpl", "PWNED-ENVELOPE-EVIL")

	subDir := filepath.Join(base, "sub")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}

	r, err := handoff.NewTemplateRenderer([]string{subDir})
	if err != nil {
		t.Fatalf("NewTemplateRenderer: %v", err)
	}

	for _, badType := range []handoff.HandoffType{"../evil", "../../etc/passwd", "../envelope.evil"} {
		it := sampleItem(badType)
		env, envErr := r.RenderEnvelope(it, false)
		if strings.Contains(env, "PWNED") {
			t.Fatalf("SECURITY VIOLATION: path traversal via Type=%q read external template:\n%s", badType, env)
		}
		if envErr == nil {
			// 설계서 2절 불변식 4: Type은 ValidSafeID 검증 필요
			t.Errorf("expected error or rejection for unsafe Type=%q in RenderEnvelope, got nil", badType)
		}

		bd, _ := r.RenderBoardEntry(handoff.BoardEntry{Ticket: it, EventLabel: "TASK", Timestamp: it.CreatedAt})
		if strings.Contains(bd, "PWNED") {
			t.Fatalf("SECURITY VIOLATION: path traversal via Type=%q in RenderBoardEntry:\n%s", badType, bd)
		}
	}
}

func TestTmplSec06_DangerousFunctionsNotExposed(t *testing.T) {
	dir := t.TempDir()
	writeTemplateFile(t, dir, "envelope.task.md.tmpl", `{{ exec "id" }}`)
	writeTemplateFile(t, dir, "board.task.md.tmpl", `{{ readFile "/etc/passwd" }}`)

	r, err := handoff.NewTemplateRenderer([]string{dir})
	if err != nil {
		t.Fatalf("NewTemplateRenderer: %v", err)
	}

	// Validate는 두 파일 모두 오류로 탐지해야 함
	issues := r.Validate()
	if len(issues) < 2 {
		t.Fatalf("expected Validate() to catch both unauthorized function templates, got %d issues: %+v", len(issues), issues)
	}

	// 런타임에는 내장 기본 폴백
	out, err := r.RenderEnvelope(sampleItem(handoff.TypeTask), false)
	if err != nil {
		t.Fatalf("RenderEnvelope fallback failed: %v", err)
	}
	if strings.Contains(out, "uid=") {
		t.Fatalf("SECURITY VIOLATION: exec function executed inside template")
	}
}

// =============================================================================
// 2.4 FuncMap 7종 & 컨텍스트 데이터 (TC-TMPL-FUNC-01 ~ TC-TMPL-FUNC-03)
// =============================================================================

func TestTmplFunc01_AllSevenHelpers(t *testing.T) {
	dir := t.TempDir()
	tmpl := strings.Join([]string{
		`UPPER={{ upper "abc" }}`,
		`LOWER={{ lower "XYZ" }}`,
		`TRIM={{ trim "  hi  " }}`,
		`JOIN={{ join .Item.Targets "," }}`,
		`NODE_FULL={{ formatNode .Item.From }}`,
		`NODE_MODE={{ formatNode .Item.To }}`,
		`TIME_CUSTOM={{ formatTime .Item.CreatedAt "2006/01/02" }}`,
		`TIME_DEFAULT={{ formatTime .Item.CreatedAt "" }}`,
		`REF_RAW={{ atRef "doc/a.md" }}`,
		`REF_AT={{ atRef "@doc/b.md" }}`,
		`REF_SPACE={{ atRef "  doc/c.md  " }}`,
	}, "\n")
	writeTemplateFile(t, dir, "envelope.task.md.tmpl", tmpl)

	r, err := handoff.NewTemplateRenderer([]string{dir})
	if err != nil {
		t.Fatalf("NewTemplateRenderer: %v", err)
	}

	it := sampleItem(handoff.TypeTask)
	it.From = handoff.HandoffNode{Mode: "dev", SessionID: "s1"}
	it.To = handoff.HandoffNode{Mode: "plan"}
	it.Targets = []string{"a.go", "b.go"}
	it.CreatedAt = time.Date(2026, 11, 29, 9, 5, 0, 0, time.UTC)

	out, err := r.RenderEnvelope(it, false)
	if err != nil {
		t.Fatalf("RenderEnvelope: %v", err)
	}
	checks := []string{
		"UPPER=ABC",
		"LOWER=xyz",
		"TRIM=hi",
		"JOIN=a.go,b.go",
		"NODE_FULL=DEV(s1)",
		"NODE_MODE=PLAN",
		"TIME_CUSTOM=2026/11/29",
		"TIME_DEFAULT=2026-11-29 09:05",
		"REF_RAW=@doc/a.md",
		"REF_AT=@doc/b.md",
		"REF_SPACE=@doc/c.md",
	}
	for _, want := range checks {
		if !strings.Contains(out, want) {
			t.Errorf("FuncMap check missing %q\n--- output ---\n%s", want, out)
		}
	}

	// 빈 HandoffNode -> UNKNOWN 검증
	itEmptyNode := sampleItem(handoff.TypeTask)
	itEmptyNode.From = handoff.HandoffNode{}
	outEmpty, err := r.RenderEnvelope(itEmptyNode, false)
	if err != nil {
		t.Fatalf("RenderEnvelope(empty node): %v", err)
	}
	if !strings.Contains(outEmpty, "NODE_FULL=UNKNOWN") {
		t.Errorf("expected formatNode(empty) == UNKNOWN, got:\n%s", outEmpty)
	}
}

func TestTmplFunc02_EnvelopeTemplateDataFields(t *testing.T) {
	dir := t.TempDir()
	tmpl := `ID={{ .Item.ID }}|LOCK={{ .ScopeLocked }}|FROM={{ .FromLabel }}|TO={{ .ToLabel }}|BOARD={{ .BoardRef }}|DETAILS={{ len .DetailLines }}`
	writeTemplateFile(t, dir, "envelope.task.md.tmpl", tmpl)

	r, err := handoff.NewTemplateRenderer([]string{dir})
	if err != nil {
		t.Fatalf("NewTemplateRenderer: %v", err)
	}

	out, err := r.RenderEnvelope(sampleItem(handoff.TypeTask), true)
	if err != nil {
		t.Fatalf("RenderEnvelope: %v", err)
	}
	for _, want := range []string{
		"ID=hnd-20261129-11112222",
		"LOCK=true",
		"FROM=PLAN(sess-plan)",
		"TO=DEV(sess-dev)",
		"BOARD=@.guard/board/hnd-20261129-11112222.md",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("EnvelopeTemplateData missing %q\n--- output ---\n%s", want, out)
		}
	}
	if strings.Contains(out, "DETAILS=0") {
		t.Errorf("expected non-zero DetailLines for populated Details, got:\n%s", out)
	}
}

func TestTmplFunc03_BoardTemplateDataFields(t *testing.T) {
	dir := t.TempDir()
	tmpl := `ID={{ .Item.ID }}|EVT={{ .EventLabel }}|FROM={{ .FromLabel }}|TO={{ .ToLabel }}|NOTE={{ .Note }}|TS={{ formatTime .Timestamp "2006-01-02" }}|DETAILS={{ len .DetailLines }}`
	writeTemplateFile(t, dir, "board.fix.md.tmpl", tmpl)

	r, err := handoff.NewTemplateRenderer([]string{dir})
	if err != nil {
		t.Fatalf("NewTemplateRenderer: %v", err)
	}

	it := sampleItem(handoff.TypeFix)
	out, err := r.RenderBoardEntry(handoff.BoardEntry{
		Ticket:     it,
		EventLabel: "FIX-EVENT",
		Note:       "board-note",
		Timestamp:  time.Date(2026, 11, 29, 15, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("RenderBoardEntry: %v", err)
	}
	for _, want := range []string{
		"ID=hnd-20261129-11112222",
		"EVT=FIX-EVENT",
		"FROM=PLAN(sess-plan)",
		"TO=DEV(sess-dev)",
		"NOTE=board-note",
		"TS=2026-11-29",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("BoardTemplateData missing %q\n--- output ---\n%s", want, out)
		}
	}
	if strings.Contains(out, "DETAILS=0") {
		t.Errorf("expected non-zero DetailLines in BoardTemplateData, got:\n%s", out)
	}
}

// =============================================================================
// 2.5 명시적 검증 TemplateRenderer.Validate() (TC-TMPL-VAL-01 ~ TC-TMPL-VAL-04)
// =============================================================================

func TestTmplVal01_ValidDirectoryReturnsNoIssues(t *testing.T) {
	dir := t.TempDir()
	writeTemplateFile(t, dir, "envelope.default.md.tmpl", "OK: {{ .Item.ID }}")
	writeTemplateFile(t, dir, "board.fix.md.tmpl", "OK: {{ .EventLabel }}")

	r, err := handoff.NewTemplateRenderer([]string{dir})
	if err != nil {
		t.Fatalf("NewTemplateRenderer: %v", err)
	}
	if issues := r.Validate(); len(issues) != 0 {
		t.Errorf("expected 0 issues for valid templates, got %+v", issues)
	}
}

func TestTmplVal02_DetectsAllSyntaxAndExecIssues(t *testing.T) {
	dir := t.TempDir()
	p1 := writeTemplateFile(t, dir, "envelope.task.md.tmpl", "SYNTAX {{ .Item.ID ")
	p2 := writeTemplateFile(t, dir, "board.fix.md.tmpl", "EXEC {{ .Item.NoSuchMethod }}")

	r, err := handoff.NewTemplateRenderer([]string{dir})
	if err != nil {
		t.Fatalf("NewTemplateRenderer: %v", err)
	}
	issues := r.Validate()
	if len(issues) != 2 {
		t.Fatalf("expected 2 issues (syntax + exec), got %d: %+v", len(issues), issues)
	}
	found := map[string]bool{}
	for _, iss := range issues {
		if strings.TrimSpace(iss.Path) == "" || strings.TrimSpace(iss.Message) == "" {
			t.Errorf("TemplateIssue must have non-empty Path and Message: %+v", iss)
		}
		found[iss.Path] = true
	}
	if !found[p1] || !found[p2] {
		t.Errorf("Validate() missed expected paths (%q, %q); got %+v", p1, p2, issues)
	}
}

func TestTmplVal03_IgnoresNonTemplateFiles(t *testing.T) {
	dir := t.TempDir()
	writeTemplateFile(t, dir, "README.md", "{{ broken syntax not a template")
	writeTemplateFile(t, dir, "scratch.txt", "{{ .BadMethod }}")

	r, err := handoff.NewTemplateRenderer([]string{dir})
	if err != nil {
		t.Fatalf("NewTemplateRenderer: %v", err)
	}
	if issues := r.Validate(); len(issues) != 0 {
		t.Errorf("non-.md.tmpl files must be ignored by Validate(), got %+v", issues)
	}
}

func TestTmplVal04_EmptyOrMissingDirsSafe(t *testing.T) {
	r, err := handoff.NewTemplateRenderer([]string{filepath.Join(t.TempDir(), "missing"), t.TempDir()})
	if err != nil {
		t.Fatalf("NewTemplateRenderer: %v", err)
	}
	if issues := r.Validate(); len(issues) != 0 {
		t.Errorf("expected 0 issues for empty/missing dirs, got %+v", issues)
	}
}

// =============================================================================
// 2.7 동시성 검증 (TC-TMPL-COMPAT-02)
// =============================================================================

func TestTmplCompat02_ConcurrentRenderAndValidateRace(t *testing.T) {
	dir := t.TempDir()
	writeTemplateFile(t, dir, "envelope.task.md.tmpl", "CONC-ENV: {{ .Item.ID }}")
	writeTemplateFile(t, dir, "board.task.md.tmpl", "CONC-BOARD: {{ .Item.ID }}")

	r, err := handoff.NewTemplateRenderer([]string{dir})
	if err != nil {
		t.Fatalf("NewTemplateRenderer: %v", err)
	}

	const n = 20
	var wg sync.WaitGroup
	errCh := make(chan error, n*3)

	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			it := sampleItem(handoff.TypeTask)
			it.ID = fmt.Sprintf("hnd-20261129-0000%04d", idx)
			if _, err := r.RenderEnvelope(it, idx%2 == 0); err != nil {
				errCh <- err
			}
			if _, err := r.RenderBoardEntry(handoff.BoardEntry{Ticket: it, EventLabel: "TASK", Timestamp: it.CreatedAt}); err != nil {
				errCh <- err
			}
			if issues := r.Validate(); len(issues) != 0 {
				errCh <- fmt.Errorf("unexpected validate issues: %+v", issues)
			}
		}(i)
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Errorf("concurrent renderer error: %v", err)
	}
}
