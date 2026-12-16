package handoff_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"guard/internal/adapters/hook"
	"guard/internal/hub/handoff"
	"guard/internal/hub/session"
)

// --- Test Fixtures ---

type v2Env struct {
	ws        string
	dbPath    string
	boardDir  string
	sessDir   string
	store     handoff.Store
	board     handoff.BoardWriter
	sessMgr   *session.Manager
	coord     handoff.Coordinator
	knownMode []string
}

func newV2Env(t *testing.T, knownModes []string, trust handoff.TrustPolicy) *v2Env {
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

	board, err := handoff.NewMarkdownBoardWriter(boardDir)
	if err != nil {
		t.Fatalf("NewMarkdownBoardWriter failed: %v", err)
	}

	sessMgr := session.NewManager(sessDir)
	if knownModes == nil {
		knownModes = []string{"plan", "dev", "test", "all"}
	}

	coord, err := handoff.NewCoordinator(store, board, sessMgr, ws, knownModes, trust)
	if err != nil {
		t.Fatalf("NewCoordinator failed: %v", err)
	}

	return &v2Env{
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
}

func (e *v2Env) addSession(t *testing.T, id, mode string, pid int, ws string) {
	t.Helper()
	if ws == "" {
		ws = e.ws
	}
	if err := e.sessMgr.Create(&session.Session{
		ID:        id,
		Mode:      mode,
		PID:       pid,
		Workspace: ws,
	}); err != nil {
		t.Fatalf("Create session(%s, %s) failed: %v", id, mode, err)
	}
}

// =============================================================================
// 2.1 순수 함수 & 8단계 상태 머신 (TC-V2-PURE-01 ~ TC-V2-PURE-07)
// =============================================================================

func TestV2Pure01_ValidateStatusTransitionMatrix(t *testing.T) {
	allStatuses := []handoff.HandoffStatus{
		handoff.StatusPendingApproval,
		handoff.StatusSent,
		handoff.StatusRejected,
	}

	// v3 3-상태 기준 허용 전이 집합
	allowed := map[[2]handoff.HandoffStatus]bool{
		{handoff.StatusPendingApproval, handoff.StatusSent}:     true,
		{handoff.StatusPendingApproval, handoff.StatusRejected}: true,
	}

	for _, from := range allStatuses {
		for _, to := range allStatuses {
			name := fmt.Sprintf("%s->%s", from, to)
			t.Run(name, func(t *testing.T) {
				err := handoff.ValidateStatusTransition(from, to)
				if allowed[[2]handoff.HandoffStatus{from, to}] {
					if err != nil {
						t.Errorf("expected allowed transition %s to succeed, got %v", name, err)
					}
				} else {
					if !errors.Is(err, handoff.ErrInvalidTransition) {
						t.Errorf("expected ErrInvalidTransition for %s, got %v", name, err)
					}
				}
			})
		}
	}
}

func TestV2Pure02_ValidateStatusTransitionInvalidStrings(t *testing.T) {
	cases := [][2]handoff.HandoffStatus{
		{"", handoff.StatusQueued},
		{handoff.StatusPendingApproval, ""},
		{"unknown", handoff.StatusDelivered},
		{handoff.StatusQueued, "unknown"},
		{"QUEUED", handoff.StatusDelivered},
		{handoff.StatusPendingApproval, "QUEUED"},
	}
	for _, tc := range cases {
		err := handoff.ValidateStatusTransition(tc[0], tc[1])
		if !errors.Is(err, handoff.ErrInvalidTransition) {
			t.Errorf("ValidateStatusTransition(%q, %q): want ErrInvalidTransition, got %v", tc[0], tc[1], err)
		}
	}
}

func TestV2Pure03_NormalizeLegacyStatus(t *testing.T) {
	cases := []struct {
		raw        handoff.HandoffStatus
		hasSession bool
		want       handoff.HandoffStatus
	}{
		{handoff.StatusPending, false, handoff.StatusPendingApproval},
		{handoff.StatusPending, true, handoff.StatusPendingApproval},
		{handoff.StatusApproved, false, handoff.StatusSent},
		{handoff.StatusApproved, true, handoff.StatusSent},
		{handoff.StatusAcked, false, handoff.StatusSent},
		{handoff.StatusAcked, true, handoff.StatusSent},
		{handoff.StatusPendingApproval, false, handoff.StatusPendingApproval},
		{handoff.StatusSent, false, handoff.StatusSent},
		{handoff.StatusQueued, false, handoff.StatusSent},
		{handoff.StatusDelivered, true, handoff.StatusSent},
		{handoff.StatusInProgress, true, handoff.StatusSent},
		{handoff.StatusWaitingResponse, true, handoff.StatusSent},
		{handoff.StatusResolved, true, handoff.StatusSent},
		{handoff.StatusRejected, false, handoff.StatusRejected},
		{handoff.StatusCancelled, false, handoff.StatusSent},
	}

	for _, tc := range cases {
		got := handoff.NormalizeLegacyStatus(tc.raw, tc.hasSession)
		if got != tc.want {
			t.Errorf("NormalizeLegacyStatus(%q, %v): want %q, got %q", tc.raw, tc.hasSession, tc.want, got)
		}
	}
}

func TestV2Pure04_ShouldApplyScopeLockPositive(t *testing.T) {
	cases := []struct {
		name          string
		typ           handoff.HandoffType
		targets       []string
		targetMode    string
		writableModes []string
	}{
		{"task_DEV_default", handoff.TypeTask, []string{"a.go"}, "DEV", nil},
		{"fix_ALL_default", handoff.TypeFix, []string{"a.go", "b.go"}, "ALL", nil},
		{"task_dev_lowercase", handoff.TypeTask, []string{"a.go"}, "dev", nil},
		{"fix_custom_DOCS", handoff.TypeFix, []string{"doc/a.md"}, "DOCS", []string{"dev", "docs"}},
		{"task_custom_mixed_case", handoff.TypeTask, []string{"doc/a.md"}, "Docs", []string{"DOCS"}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			item := handoff.HandoffItem{Type: tc.typ, Targets: tc.targets}
			if !handoff.ShouldApplyScopeLock(item, tc.targetMode, tc.writableModes) {
				t.Errorf("expected true for %+v", tc)
			}
		})
	}
}

func TestV2Pure05_ShouldApplyScopeLockNegative(t *testing.T) {
	cases := []struct {
		name          string
		typ           handoff.HandoffType
		targets       []string
		targetMode    string
		writableModes []string
	}{
		{"verify_DEV", handoff.TypeVerify, []string{"a.go"}, "DEV", nil},
		{"review_DEV", handoff.TypeReview, []string{"a.go"}, "DEV", nil},
		{"reply_ALL", handoff.TypeReply, []string{"a.go"}, "ALL", nil},
		{"task_nil_targets", handoff.TypeTask, nil, "DEV", nil},
		{"task_empty_targets", handoff.TypeTask, []string{}, "DEV", nil},
		{"task_whitespace_targets", handoff.TypeTask, []string{"   ", ""}, "DEV", nil},
		{"fix_PLAN_readonly", handoff.TypeFix, []string{"a.go"}, "PLAN", nil},
		{"fix_TEST_readonly", handoff.TypeFix, []string{"a.go"}, "TEST", nil},
		{"fix_custom_REVIEW_not_writable", handoff.TypeFix, []string{"a.go"}, "REVIEW", []string{"dev", "docs"}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			item := handoff.HandoffItem{Type: tc.typ, Targets: tc.targets}
			if handoff.ShouldApplyScopeLock(item, tc.targetMode, tc.writableModes) {
				t.Errorf("expected false for %+v", tc)
			}
		})
	}
}

func TestV2Pure06_FormatEnvelopeStructuredTypes(t *testing.T) {
	cases := []struct {
		name        string
		item        handoff.HandoffItem
		scopeLocked bool
		mustContain []string
		mustForbid  []string
	}{
		{
			name: "task_locked",
			item: handoff.HandoffItem{
				ID:        "hnd-20261129-11111111",
				RootID:    "hnd-20261129-11111111",
				BoardPath: ".guard/board/hnd-20261129-11111111.md",
				Type:      handoff.TypeTask,
				Status:    handoff.StatusDelivered,
				From:      handoff.HandoffNode{Mode: "plan", SessionID: "s-plan"},
				To:        handoff.HandoffNode{Mode: "dev", SessionID: "s-dev"},
				Summary:   "신규 기능 구현",
				Targets:   []string{"internal/a.go"},
				Details: &handoff.HandoffDetails{
					Goal:               "목표 A",
					AcceptanceCriteria: []string{"go test ./... 통과"},
					OutOfScope:         []string{"UI 변경 제외"},
				},
			},
			scopeLocked: true,
			mustContain: []string{
				"hnd-20261129-11111111",
				".guard/board/hnd-20261129-11111111.md",
				"Scope Locked",
				"목표 A",
				"go test ./... 통과",
				"guard handoff",
			},
		},
		{
			name: "verify_unlocked",
			item: handoff.HandoffItem{
				ID:        "hnd-20261129-22222222",
				RootID:    "hnd-20261129-11111111",
				ParentID:  "hnd-20261129-11111111",
				BoardPath: ".guard/board/hnd-20261129-11111111.md",
				Type:      handoff.TypeVerify,
				Status:    handoff.StatusDelivered,
				Summary:   "검증 요청",
				Targets:   []string{"internal/a.go"},
				Details: &handoff.HandoffDetails{
					ChangesSummary:    "변경 요약 X",
					TestCommands:      []string{"go test ./..."},
					VerificationFocus: []string{"경계값 확인"},
				},
			},
			scopeLocked: false,
			mustContain: []string{
				"hnd-20261129-22222222",
				"변경 요약 X",
				"go test ./...",
				"경계값 확인",
			},
			mustForbid: []string{"Scope Locked"},
		},
		{
			name: "fix_locked",
			item: handoff.HandoffItem{
				ID:        "hnd-20261129-33333333",
				RootID:    "hnd-20261129-11111111",
				BoardPath: ".guard/board/hnd-20261129-11111111.md",
				Type:      handoff.TypeFix,
				Status:    handoff.StatusDelivered,
				Summary:   "결함 수정",
				Targets:   []string{"internal/b.go"},
				Details: &handoff.HandoffDetails{
					DefectID:   "DEF-009",
					Severity:   "high",
					ReproSteps: []string{"step 1"},
					Expected:   "기대값",
					Actual:     "실제값",
				},
			},
			scopeLocked: true,
			mustContain: []string{"DEF-009", "high", "step 1", "기대값", "실제값", "Scope Locked"},
		},
		{
			name: "review_unlocked",
			item: handoff.HandoffItem{
				ID:        "hnd-20261129-44444444",
				RootID:    "hnd-20261129-11111111",
				BoardPath: ".guard/board/hnd-20261129-11111111.md",
				Type:      handoff.TypeReview,
				Status:    handoff.StatusDelivered,
				Summary:   "설계 질의",
				Details: &handoff.HandoffDetails{
					Questions: []string{"질문 1"},
					Options:   []string{"옵션 A", "옵션 B"},
				},
			},
			scopeLocked: false,
			mustContain: []string{"질문 1", "옵션 A", "옵션 B"},
			mustForbid:  []string{"Scope Locked"},
		},
		{
			name: "reply_unlocked",
			item: handoff.HandoffItem{
				ID:        "hnd-20261129-55555555",
				RootID:    "hnd-20261129-11111111",
				BoardPath: ".guard/board/hnd-20261129-11111111.md",
				Type:      handoff.TypeReply,
				Status:    handoff.StatusResolved,
				Summary:   "회신 완료",
				Resolution: &handoff.HandoffResolution{
					Outcome: "answered",
					Summary: "옵션 B 확정",
				},
			},
			scopeLocked: false,
			mustContain: []string{"hnd-20261129-55555555", "회신 완료"},
			mustForbid:  []string{"Scope Locked"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env, err := handoff.FormatEnvelope(tc.item, tc.scopeLocked)
			if err != nil {
				t.Fatalf("FormatEnvelope failed: %v", err)
			}
			for _, sub := range tc.mustContain {
				if !strings.Contains(env, sub) {
					t.Errorf("envelope missing %q\n--- envelope ---\n%s", sub, env)
				}
			}
			for _, bad := range tc.mustForbid {
				if strings.Contains(env, bad) {
					t.Errorf("envelope must NOT contain %q\n--- envelope ---\n%s", bad, env)
				}
			}
		})
	}
}

func TestV2Pure07_FormatEnvelopeMissingRequired(t *testing.T) {
	cases := []handoff.HandoffItem{
		{ID: "", Type: handoff.TypeTask, Summary: "ok"},
		{ID: "hnd-20261129-11111111", Type: "", Summary: "ok"},
		{ID: "hnd-20261129-11111111", Type: handoff.TypeTask, Summary: ""},
		{ID: "hnd-20261129-11111111", Type: handoff.TypeTask, Summary: "   "},
	}
	for i, item := range cases {
		_, err := handoff.FormatEnvelope(item, false)
		if !errors.Is(err, handoff.ErrInvalidItem) {
			t.Errorf("case %d: want ErrInvalidItem, got %v", i, err)
		}
	}
}

// =============================================================================
// 2.2 SQLite WAL Store & 트랜잭션 원자성 (TC-V2-STORE-01 ~ TC-V2-STORE-09)
// =============================================================================

func TestV2Store01_CreateGetRoundTripAndWAL(t *testing.T) {
	env := newV2Env(t, nil, handoff.TrustPolicy{})
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)

	want := handoff.HandoffItem{
		ID:        "hnd-20261129-aa000001",
		RootID:    "hnd-20261129-aa000001",
		BoardPath: ".guard/board/hnd-20261129-aa000001.md",
		Type:      handoff.TypeFix,
		From:      handoff.HandoffNode{Mode: "test", SessionID: "sess-test"},
		To:        handoff.HandoffNode{Mode: "dev", SessionID: "sess-dev"},
		Summary:   "라운드트립 테스트",
		Details: &handoff.HandoffDetails{
			DefectID:   "DEF-101",
			Severity:   "critical",
			ReproSteps: []string{"repro-1", "repro-2"},
			Expected:   "exp",
			Actual:     "act",
		},
		References: []string{"doc/a.md", "doc/b.md"},
		Targets:    []string{"pkg/x.go"},
		Payload:    "extra payload",
		Status:     handoff.StatusPendingApproval,
		CreatedAt:  now,
		UpdatedAt:  now,
	}
	initTr := handoff.StatusTransition{
		To:        handoff.StatusPendingApproval,
		Actor:     "test(sess-test)",
		Note:      "created",
		Timestamp: now,
	}

	if _, err := env.store.Create(ctx, want, initTr); err != nil {
		t.Fatalf("Create failed: %v", err)
	}

	// WAL 모드 파일 존재 확인
	if _, err := os.Stat(env.dbPath + "-wal"); err != nil {
		t.Errorf("expected SQLite WAL file %q to exist, got err: %v", env.dbPath+"-wal", err)
	}

	got, err := env.store.Get(ctx, want.ID)
	if err != nil {
		t.Fatalf("Get failed: %v", err)
	}
	if got.ID != want.ID || got.RootID != want.RootID || got.BoardPath != want.BoardPath ||
		got.Type != want.Type || got.From != want.From || got.To != want.To ||
		got.Summary != want.Summary || got.Status != want.Status || got.Payload != want.Payload {
		t.Errorf("scalar fields mismatch:\ngot:  %+v\nwant: %+v", got, want)
	}
	if !reflect.DeepEqual(got.Details, want.Details) {
		t.Errorf("Details mismatch:\ngot:  %+v\nwant: %+v", got.Details, want.Details)
	}
	if !reflect.DeepEqual(got.References, want.References) {
		t.Errorf("References mismatch: got %v, want %v", got.References, want.References)
	}
	if !reflect.DeepEqual(got.Targets, want.Targets) {
		t.Errorf("Targets mismatch: got %v, want %v", got.Targets, want.Targets)
	}
	if len(got.History) != 1 || got.History[0].To != handoff.StatusPendingApproval || got.History[0].Actor != "test(sess-test)" {
		t.Errorf("History mismatch: %+v", got.History)
	}
}

func TestV2Store02_GetNotFoundAndDuplicateCreate(t *testing.T) {
	env := newV2Env(t, nil, handoff.TrustPolicy{})
	ctx := context.Background()

	if _, err := env.store.Get(ctx, "hnd-20261129-99999999"); !errors.Is(err, handoff.ErrNotFound) {
		t.Errorf("Get non-existent: want ErrNotFound, got %v", err)
	}

	item := handoff.HandoffItem{
		ID:        "hnd-20261129-aa000002",
		RootID:    "hnd-20261129-aa000002",
		BoardPath: ".guard/board/hnd-20261129-aa000002.md",
		Type:      handoff.TypeTask,
		Summary:   "first",
		Status:    handoff.StatusPendingApproval,
		CreatedAt: time.Now().UTC(),
		UpdatedAt: time.Now().UTC(),
	}
	tr := handoff.StatusTransition{To: handoff.StatusPendingApproval, Actor: "plan", Timestamp: time.Now().UTC()}
	if _, err := env.store.Create(ctx, item, tr); err != nil {
		t.Fatalf("first Create failed: %v", err)
	}

	dup := item
	dup.Summary = "second"
	if _, err := env.store.Create(ctx, dup, tr); err == nil {
		t.Fatalf("expected error on duplicate Create, got nil")
	}
	got, err := env.store.Get(ctx, item.ID)
	if err != nil {
		t.Fatalf("Get after duplicate Create failed: %v", err)
	}
	if got.Summary != "first" {
		t.Errorf("duplicate Create corrupted original record: got Summary=%q", got.Summary)
	}
}

func TestV2Store03_ListFilterAndListThread(t *testing.T) {
	env := newV2Env(t, nil, handoff.TrustPolicy{})
	ctx := context.Background()
	now := time.Now().UTC()

	seed := []handoff.HandoffItem{
		{ID: "hnd-20261129-00000001", RootID: "hnd-20261129-00000001", BoardPath: "b1.md", Type: handoff.TypeTask, To: handoff.HandoffNode{Mode: "dev", SessionID: "s1"}, Summary: "root1", Status: handoff.StatusSent, CreatedAt: now, UpdatedAt: now},
		{ID: "hnd-20261129-00000002", RootID: "hnd-20261129-00000001", ParentID: "hnd-20261129-00000001", BoardPath: "b1.md", Type: handoff.TypeReview, To: handoff.HandoffNode{Mode: "plan"}, Summary: "child1", Status: handoff.StatusPendingApproval, CreatedAt: now.Add(time.Second), UpdatedAt: now.Add(time.Second)},
		{ID: "hnd-20261129-00000003", RootID: "hnd-20261129-00000001", ParentID: "hnd-20261129-00000002", BoardPath: "b1.md", Type: handoff.TypeReply, To: handoff.HandoffNode{Mode: "dev", SessionID: "s1"}, Summary: "grandchild1", Status: handoff.StatusRejected, CreatedAt: now.Add(2 * time.Second), UpdatedAt: now.Add(2 * time.Second)},
		{ID: "hnd-20261129-00000004", RootID: "hnd-20261129-00000004", BoardPath: "b2.md", Type: handoff.TypeVerify, To: handoff.HandoffNode{Mode: "test"}, Summary: "root2-rejected", Status: handoff.StatusRejected, CreatedAt: now.Add(3 * time.Second), UpdatedAt: now.Add(3 * time.Second)},
	}
	for _, it := range seed {
		if _, err := env.store.Create(ctx, it, handoff.StatusTransition{To: it.Status, Actor: "sys", Timestamp: it.CreatedAt}); err != nil {
			t.Fatalf("seed Create(%s) failed: %v", it.ID, err)
		}
	}

	active, err := env.store.List(ctx, handoff.ListFilter{OnlyActive: true})
	if err != nil {
		t.Fatalf("List(OnlyActive) failed: %v", err)
	}
	if len(active) != 2 {
		t.Fatalf("OnlyActive: want 2, got %d (%+v)", len(active), active)
	}

	bySess, err := env.store.List(ctx, handoff.ListFilter{ToSessionID: "s1", OnlyActive: true})
	if err != nil {
		t.Fatalf("List(ToSessionID) failed: %v", err)
	}
	if len(bySess) != 1 || bySess[0].ID != "hnd-20261129-00000001" {
		t.Errorf("List(ToSessionID=s1, OnlyActive): unexpected %+v", bySess)
	}

	thread, err := env.store.ListThread(ctx, "hnd-20261129-00000001")
	if err != nil {
		t.Fatalf("ListThread failed: %v", err)
	}
	if len(thread) != 3 {
		t.Fatalf("ListThread(root1): want 3 items, got %d", len(thread))
	}
	for _, it := range thread {
		if it.RootID != "hnd-20261129-00000001" {
			t.Errorf("ListThread leaked foreign root item: %+v", it)
		}
	}
}

func TestV2Store04_TransitionErrorsAndRollback(t *testing.T) {
	env := newV2Env(t, nil, handoff.TrustPolicy{})
	ctx := context.Background()
	now := time.Now().UTC()

	item := handoff.HandoffItem{
		ID: "hnd-20261129-aa000004", RootID: "hnd-20261129-aa000004", BoardPath: "b.md",
		Type: handoff.TypeTask, Summary: "tr-test", Status: handoff.StatusPendingApproval,
		CreatedAt: now, UpdatedAt: now,
	}
	if _, err := env.store.Create(ctx, item, handoff.StatusTransition{To: handoff.StatusPendingApproval, Actor: "plan", Timestamp: now}); err != nil {
		t.Fatalf("Create failed: %v", err)
	}

	// (a) 금지 전이: pending_approval -> resolved
	_, err := env.store.Transition(ctx, item.ID, handoff.StatusResolved,
		handoff.StatusTransition{From: handoff.StatusPendingApproval, To: handoff.StatusResolved, Actor: "dev", Timestamp: now}, nil)
	if !errors.Is(err, handoff.ErrInvalidTransition) {
		t.Errorf("invalid transition: want ErrInvalidTransition, got %v", err)
	}

	// (b) mutate 콜백 에러 시 완전 롤백
	boom := errors.New("mutate boom")
	_, err = env.store.Transition(ctx, item.ID, handoff.StatusSent,
		handoff.StatusTransition{From: handoff.StatusPendingApproval, To: handoff.StatusSent, Actor: "user", Timestamp: now},
		func(it *handoff.HandoffItem) error {
			it.Summary = "mutated-should-rollback"
			return boom
		})
	if !errors.Is(err, boom) {
		t.Errorf("mutate error: want %v, got %v", boom, err)
	}

	got, err := env.store.Get(ctx, item.ID)
	if err != nil {
		t.Fatalf("Get after rollback failed: %v", err)
	}
	if got.Status != handoff.StatusPendingApproval || got.Summary != "tr-test" || len(got.History) != 1 {
		t.Errorf("rollback failed: status=%q summary=%q historyLen=%d", got.Status, got.Summary, len(got.History))
	}

	// (c) 미존재 ID
	_, err = env.store.Transition(ctx, "hnd-20261129-nonexist", handoff.StatusSent,
		handoff.StatusTransition{To: handoff.StatusSent, Actor: "user", Timestamp: now}, nil)
	if !errors.Is(err, handoff.ErrNotFound) {
		t.Errorf("non-existent Transition: want ErrNotFound, got %v", err)
	}
}

// =============================================================================
// 2.3 Append-Only Markdown BoardWriter (TC-V2-BOARD-01 ~ TC-V2-BOARD-04)
// =============================================================================

func TestV2Board01_AppendOnlyPrefixPreserved(t *testing.T) {
	boardDir := filepath.Join(t.TempDir(), "board")
	bw, err := handoff.NewMarkdownBoardWriter(boardDir)
	if err != nil {
		t.Fatalf("NewMarkdownBoardWriter failed: %v", err)
	}

	rootID := "hnd-20261129-12345678"
	var prev []byte
	for i := 1; i <= 3; i++ {
		path, err := bw.Append(handoff.BoardEntry{
			Ticket: handoff.HandoffItem{
				ID:      fmt.Sprintf("hnd-20261129-1234567%d", i),
				RootID:  rootID,
				Type:    handoff.TypeTask,
				From:    handoff.HandoffNode{Mode: "plan"},
				To:      handoff.HandoffNode{Mode: "dev"},
				Summary: fmt.Sprintf("round-%d", i),
			},
			EventLabel: "TASK",
			Note:       fmt.Sprintf("note-%d", i),
			Timestamp:  time.Now().UTC(),
		})
		if err != nil {
			t.Fatalf("Append round %d failed: %v", i, err)
		}
		cur, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("ReadFile(%q): %v", path, err)
		}
		if len(prev) > 0 && !bytes.HasPrefix(cur, prev) {
			t.Fatalf("Append-Only invariant violated at round %d: previous bytes were modified or truncated", i)
		}
		if len(cur) <= len(prev) {
			t.Fatalf("round %d did not grow board file", i)
		}
		prev = cur
	}
}

func TestV2Board02_PathTraversalRejected(t *testing.T) {
	base := t.TempDir()
	boardDir := filepath.Join(base, "board")
	bw, err := handoff.NewMarkdownBoardWriter(boardDir)
	if err != nil {
		t.Fatalf("NewMarkdownBoardWriter failed: %v", err)
	}

	badIDs := []string{"../escape", "/etc/passwd", "a/b", "", "   ", "..\\win"}
	for _, bad := range badIDs {
		if _, err := bw.BoardPath(bad); err == nil {
			t.Errorf("BoardPath(%q): expected error, got nil", bad)
		}
		if _, err := bw.Append(handoff.BoardEntry{
			Ticket:     handoff.HandoffItem{ID: bad, RootID: bad, Type: handoff.TypeTask, Summary: "evil"},
			EventLabel: "TASK",
			Timestamp:  time.Now().UTC(),
		}); err == nil {
			t.Errorf("Append(RootID=%q): expected error, got nil", bad)
		}
	}
	if _, err := os.Stat(filepath.Join(base, "escape.md")); err == nil {
		t.Fatalf("path traversal escaped boardDir and created escape.md")
	}
}

func TestV2Board03_ConcurrentAppendRace(t *testing.T) {
	boardDir := filepath.Join(t.TempDir(), "board")
	bw, err := handoff.NewMarkdownBoardWriter(boardDir)
	if err != nil {
		t.Fatalf("NewMarkdownBoardWriter failed: %v", err)
	}

	const n = 20
	rootID := "hnd-20261129-c0c0c0c0"
	var wg sync.WaitGroup
	errCh := make(chan error, n)
	var boardPath string
	var pathMu sync.Mutex

	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			p, err := bw.Append(handoff.BoardEntry{
				Ticket: handoff.HandoffItem{
					ID:      fmt.Sprintf("hnd-20261129-c0c0%04d", idx),
					RootID:  rootID,
					Type:    handoff.TypeTask,
					Summary: fmt.Sprintf("MARKER-%02d", idx),
				},
				EventLabel: "TASK",
				Note:       fmt.Sprintf("NOTE-%02d", idx),
				Timestamp:  time.Now().UTC(),
			})
			if err != nil {
				errCh <- err
				return
			}
			pathMu.Lock()
			boardPath = p
			pathMu.Unlock()
		}(i)
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Errorf("concurrent Append error: %v", err)
	}

	raw, err := os.ReadFile(boardPath)
	if err != nil {
		t.Fatalf("ReadFile(%q): %v", boardPath, err)
	}
	content := string(raw)
	for i := 0; i < n; i++ {
		marker := fmt.Sprintf("MARKER-%02d", i)
		if !strings.Contains(content, marker) {
			t.Errorf("board missing %q after concurrent appends", marker)
		}
	}
}

func TestV2Board04_ReadOnlyDirReturnsErrBoardWriteFailed(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("cannot test chmod 0500 write failure as root")
	}
	roDir := filepath.Join(t.TempDir(), "ro-board")
	if err := os.MkdirAll(roDir, 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	bw, err := handoff.NewMarkdownBoardWriter(roDir)
	if err != nil {
		t.Fatalf("NewMarkdownBoardWriter: %v", err)
	}
	if err := os.Chmod(roDir, 0o500); err != nil {
		t.Fatalf("Chmod: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(roDir, 0o755) })

	_, err = bw.Append(handoff.BoardEntry{
		Ticket:     handoff.HandoffItem{ID: "hnd-20261129-12340000", RootID: "hnd-20261129-12340000", Type: handoff.TypeTask, Summary: "fail"},
		EventLabel: "TASK",
		Timestamp:  time.Now().UTC(),
	})
	if !errors.Is(err, handoff.ErrBoardWriteFailed) {
		t.Errorf("read-only dir Append: want ErrBoardWriteFailed, got %v", err)
	}
}

// =============================================================================
// 2.4 Coordinator 라이프사이클, Scope Lock & 예외 (TC-V2-COORD-01 ~ TC-V2-COORD-15)
// =============================================================================

func TestV2Coord01_SendRootChildGrandchildInheritance(t *testing.T) {
	env := newV2Env(t, nil, handoff.TrustPolicy{})
	ctx := context.Background()

	root, err := env.coord.Send(ctx, handoff.SendRequest{
		Type:    handoff.TypeTask,
		From:    handoff.HandoffNode{Mode: "plan"},
		To:      handoff.HandoffNode{Mode: "dev"},
		Summary: "루트 작업",
		Actor:   "plan",
	})
	if err != nil {
		t.Fatalf("Send root failed: %v", err)
	}
	if root.RootID != root.ID {
		t.Fatalf("root.RootID(%q) != root.ID(%q)", root.RootID, root.ID)
	}

	child, err := env.coord.Send(ctx, handoff.SendRequest{
		ParentID: root.ID,
		Type:     handoff.TypeReview,
		From:     handoff.HandoffNode{Mode: "dev"},
		To:       handoff.HandoffNode{Mode: "plan"},
		Summary:  "자식 질의",
		Actor:    "dev",
	})
	if err != nil {
		t.Fatalf("Send child failed: %v", err)
	}
	if child.RootID != root.ID || child.BoardPath != root.BoardPath {
		t.Errorf("child did not inherit RootID/BoardPath: got (%q, %q), want (%q, %q)", child.RootID, child.BoardPath, root.ID, root.BoardPath)
	}

	grand, err := env.coord.Send(ctx, handoff.SendRequest{
		ParentID: child.ID,
		Type:     handoff.TypeVerify,
		From:     handoff.HandoffNode{Mode: "dev"},
		To:       handoff.HandoffNode{Mode: "test"},
		Summary:  "손자 검증",
		Actor:    "dev",
	})
	if err != nil {
		t.Fatalf("Send grandchild failed: %v", err)
	}
	if grand.RootID != root.ID || grand.BoardPath != root.BoardPath {
		t.Errorf("grandchild did not inherit RootID/BoardPath: got (%q, %q), want (%q, %q)", grand.RootID, grand.BoardPath, root.ID, root.BoardPath)
	}

	bp, err := env.board.BoardPath(root.ID)
	if err != nil {
		t.Fatalf("BoardPath: %v", err)
	}
	raw, err := os.ReadFile(bp)
	if err != nil {
		t.Fatalf("ReadFile board: %v", err)
	}
	for _, s := range []string{"루트 작업", "자식 질의", "손자 검증"} {
		if !strings.Contains(string(raw), s) {
			t.Errorf("board missing %q", s)
		}
	}
}

func TestV2Coord02_SendValidationErrors(t *testing.T) {
	env := newV2Env(t, nil, handoff.TrustPolicy{})
	ctx := context.Background()

	cases := []struct {
		name    string
		req     handoff.SendRequest
		wantErr error
	}{
		{"empty_summary", handoff.SendRequest{Type: handoff.TypeTask, To: handoff.HandoffNode{Mode: "dev"}, Summary: ""}, handoff.ErrInvalidItem},
		{"blank_summary", handoff.SendRequest{Type: handoff.TypeTask, To: handoff.HandoffNode{Mode: "dev"}, Summary: "   "}, handoff.ErrInvalidItem},
		{"invalid_type", handoff.SendRequest{Type: "bogus", To: handoff.HandoffNode{Mode: "dev"}, Summary: "ok"}, handoff.ErrInvalidItem},
		{"unknown_mode", handoff.SendRequest{Type: handoff.TypeTask, To: handoff.HandoffNode{Mode: "unknown_mode"}, Summary: "ok"}, handoff.ErrInvalidItem},
		{"unsafe_session_id", handoff.SendRequest{Type: handoff.TypeTask, To: handoff.HandoffNode{SessionID: "../evil"}, Summary: "ok"}, handoff.ErrInvalidItem},
		{"missing_parent", handoff.SendRequest{ParentID: "hnd-20261129-00000000", Type: handoff.TypeTask, To: handoff.HandoffNode{Mode: "dev"}, Summary: "ok"}, handoff.ErrNotFound},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := env.coord.Send(ctx, tc.req); !errors.Is(err, tc.wantErr) {
				t.Errorf("Send(%s): want %v, got %v", tc.name, tc.wantErr, err)
			}
		})
	}

	list, err := env.coord.List(ctx, handoff.ListFilter{})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(list) != 0 {
		t.Errorf("invalid Send requests leaked %d items into store", len(list))
	}
}

func TestV2Coord03_ApproveActiveVsQueued(t *testing.T) {
	env := newV2Env(t, nil, handoff.TrustPolicy{})
	ctx := context.Background()

	// (a) 활성 DEV 세션 존재 -> delivered + Scope Lock + .inbox
	env.addSession(t, "sess-dev-1", "DEV", os.Getpid(), env.ws)
	t1, err := env.coord.Send(ctx, handoff.SendRequest{
		Type: handoff.TypeFix, From: handoff.HandoffNode{Mode: "test"},
		To: handoff.HandoffNode{Mode: "dev"}, Summary: "fix a.go", Targets: []string{"a.go"},
	})
	if err != nil {
		t.Fatalf("Send t1: %v", err)
	}
	res1, err := env.coord.Approve(ctx, t1.ID, "", "user")
	if err != nil {
		t.Fatalf("Approve t1: %v", err)
	}
	if res1.Item.Status != handoff.StatusSent || res1.Buffered || !res1.ScopeLocked || res1.SessionID != "sess-dev-1" {
		t.Errorf("Approve active mismatch: %+v", res1)
	}
	if _, err := os.Stat(res1.InboxPath); err != nil {
		t.Errorf("expected inbox file %q: %v", res1.InboxPath, err)
	}
	sess, err := env.sessMgr.Get("sess-dev-1")
	if err != nil {
		t.Fatalf("Get session: %v", err)
	}
	if !reflect.DeepEqual(sess.AllowedWritePaths, []string{"a.go"}) {
		t.Errorf("Scope Lock not applied: got %v, want [a.go]", sess.AllowedWritePaths)
	}

	// (b) 활성 TEST 세션 없음(타 워크스페이스 세션만 존재) -> v3 즉시 sent (ScopeLocked=false)
	env.addSession(t, "sess-test-other-ws", "TEST", os.Getpid(), t.TempDir())
	t2, err := env.coord.Send(ctx, handoff.SendRequest{
		Type: handoff.TypeVerify, From: handoff.HandoffNode{Mode: "dev"},
		To: handoff.HandoffNode{Mode: "test"}, Summary: "verify offline",
	})
	if err != nil {
		t.Fatalf("Send t2: %v", err)
	}
	res2, err := env.coord.Approve(ctx, t2.ID, "", "user")
	if err != nil {
		t.Fatalf("Approve t2: %v", err)
	}
	if res2.Item.Status != handoff.StatusSent || res2.ScopeLocked {
		t.Errorf("Approve offline mismatch: %+v", res2)
	}
}

func TestV2Coord04_ApproveInvalidTransitionAndNotFound(t *testing.T) {
	env := newV2Env(t, nil, handoff.TrustPolicy{})
	ctx := context.Background()

	if _, err := env.coord.Approve(ctx, "hnd-20261129-99999999", "", "user"); !errors.Is(err, handoff.ErrNotFound) {
		t.Errorf("Approve non-existent: want ErrNotFound, got %v", err)
	}

	t1, _ := env.coord.Send(ctx, handoff.SendRequest{
		Type: handoff.TypeTask, To: handoff.HandoffNode{Mode: "dev"}, Summary: "dup approve",
	})
	if _, err := env.coord.Approve(ctx, t1.ID, "", "user"); err != nil {
		t.Fatalf("first Approve: %v", err)
	}
	if _, err := env.coord.Approve(ctx, t1.ID, "", "user"); !errors.Is(err, handoff.ErrInvalidTransition) {
		t.Errorf("second Approve on queued: want ErrInvalidTransition, got %v", err)
	}
}

func TestV2Coord14_RejectSuccessAndInvalidTransitions(t *testing.T) {
	env := newV2Env(t, nil, handoff.TrustPolicy{})
	ctx := context.Background()
	env.addSession(t, "sess-dev", "DEV", os.Getpid(), env.ws)

	// pending_approval -> rejected
	t1, _ := env.coord.Send(ctx, handoff.SendRequest{
		Type: handoff.TypeTask, To: handoff.HandoffNode{Mode: "dev"}, Summary: "r1",
	})
	rej1, err := env.coord.Reject(ctx, t1.ID, "스펙 변경", "user")
	if err != nil || rej1.Item.Status != handoff.StatusRejected || rej1.Item.RejectReason != "스펙 변경" {
		t.Errorf("Reject pending_approval failed: err=%v res=%+v", err, rej1)
	}

	// sent -> rejected 금지
	t2, _ := env.coord.Send(ctx, handoff.SendRequest{
		Type: handoff.TypeTask, To: handoff.HandoffNode{Mode: "dev"}, Summary: "r2",
	})
	if _, err := env.coord.Approve(ctx, t2.ID, "", "user"); err != nil {
		t.Fatalf("Approve r2: %v", err)
	}
	if _, err := env.coord.Reject(ctx, t2.ID, "no", "user"); !errors.Is(err, handoff.ErrInvalidTransition) {
		t.Errorf("Reject sent: want ErrInvalidTransition, got %v", err)
	}
}

// =============================================================================
// 2.5 TrustPolicy 자동 승인 & 보안 불변식 (TC-V2-TRUST-01 ~ TC-V2-TRUST-04)
// =============================================================================

func TestV2Trust01_DefaultManualApproval(t *testing.T) {
	env := newV2Env(t, nil, handoff.TrustPolicy{})
	ctx := context.Background()
	env.addSession(t, "sess-test", "TEST", os.Getpid(), env.ws)

	item, err := env.coord.Send(ctx, handoff.SendRequest{
		Type: handoff.TypeVerify, From: handoff.HandoffNode{Mode: "dev"},
		To: handoff.HandoffNode{Mode: "test"}, Summary: "manual default",
	})
	if err != nil {
		t.Fatalf("Send: %v", err)
	}
	if item.Status != handoff.StatusPendingApproval {
		t.Errorf("default TrustPolicy must stay pending_approval, got %q", item.Status)
	}
}

func TestV2Trust02_AutoApproveRuleMatching(t *testing.T) {
	trust := handoff.TrustPolicy{
		DefaultApproval: "manual",
		AutoApproveRules: []handoff.AutoApproveRule{
			{From: "dev", To: "test", Type: handoff.TypeVerify},
		},
		RequireManualIfScopeLock: true,
	}
	env := newV2Env(t, nil, trust)
	ctx := context.Background()
	env.addSession(t, "sess-test", "TEST", os.Getpid(), env.ws)

	// (a) 완전 일치 -> 자동 승인 -> sent
	matched, err := env.coord.Send(ctx, handoff.SendRequest{
		Type: handoff.TypeVerify, From: handoff.HandoffNode{Mode: "dev"},
		To: handoff.HandoffNode{Mode: "test"}, Summary: "auto ok",
	})
	if err != nil {
		t.Fatalf("Send matched: %v", err)
	}
	if matched.Status != handoff.StatusSent {
		t.Errorf("matched rule: want sent, got %q", matched.Status)
	}

	// (b) From 불일치 -> pending_approval
	missFrom, _ := env.coord.Send(ctx, handoff.SendRequest{
		Type: handoff.TypeVerify, From: handoff.HandoffNode{Mode: "plan"},
		To: handoff.HandoffNode{Mode: "test"}, Summary: "miss from",
	})
	if missFrom.Status != handoff.StatusPendingApproval {
		t.Errorf("mismatched From: want pending_approval, got %q", missFrom.Status)
	}

	// (c) Type 불일치 -> pending_approval
	missType, _ := env.coord.Send(ctx, handoff.SendRequest{
		Type: handoff.TypeTask, From: handoff.HandoffNode{Mode: "dev"},
		To: handoff.HandoffNode{Mode: "test"}, Summary: "miss type",
	})
	if missType.Status != handoff.StatusPendingApproval {
		t.Errorf("mismatched Type: want pending_approval, got %q", missType.Status)
	}
}

func TestV2Trust03_RequireManualIfScopeLockWithAutoDefault(t *testing.T) {
	trust := handoff.TrustPolicy{
		DefaultApproval:          "auto",
		RequireManualIfScopeLock: true,
	}
	env := newV2Env(t, nil, trust)
	ctx := context.Background()
	env.addSession(t, "sess-dev", "DEV", os.Getpid(), env.ws)
	env.addSession(t, "sess-test", "TEST", os.Getpid(), env.ws)

	// (a) Scope Lock 대상 -> 반드시 pending_approval 강제
	locked, err := env.coord.Send(ctx, handoff.SendRequest{
		Type: handoff.TypeFix, From: handoff.HandoffNode{Mode: "test"},
		To: handoff.HandoffNode{Mode: "dev"}, Summary: "locked fix", Targets: []string{"a.go"},
	})
	if err != nil {
		t.Fatalf("Send locked: %v", err)
	}
	if locked.Status != handoff.StatusPendingApproval {
		t.Errorf("SECURITY INVARIANT VIOLATION: Scope-Locked fix was auto-approved (status=%q)", locked.Status)
	}

	// (b) Targets 비어있음 -> Scope Lock 비대상 -> 자동 승인
	noTargets, _ := env.coord.Send(ctx, handoff.SendRequest{
		Type: handoff.TypeFix, From: handoff.HandoffNode{Mode: "test"},
		To: handoff.HandoffNode{Mode: "dev"}, Summary: "no targets",
	})
	if noTargets.Status != handoff.StatusSent {
		t.Errorf("non-locked fix without targets: want sent, got %q", noTargets.Status)
	}

	// (c) 읽기 전용 모드(TEST) verify + Targets -> Scope Lock 비대상 -> 자동 승인
	verifyItem, _ := env.coord.Send(ctx, handoff.SendRequest{
		Type: handoff.TypeVerify, From: handoff.HandoffNode{Mode: "dev"},
		To: handoff.HandoffNode{Mode: "test"}, Summary: "verify", Targets: []string{"a.go"},
	})
	if verifyItem.Status != handoff.StatusSent {
		t.Errorf("verify to TEST: want sent, got %q", verifyItem.Status)
	}
}

func TestV2Trust04_RequireManualIfScopeLockOverridesRule(t *testing.T) {
	trust := handoff.TrustPolicy{
		DefaultApproval: "manual",
		AutoApproveRules: []handoff.AutoApproveRule{
			{From: "plan", To: "dev", Type: handoff.TypeTask},
		},
		RequireManualIfScopeLock: true,
	}
	env := newV2Env(t, nil, trust)
	ctx := context.Background()
	env.addSession(t, "sess-dev", "DEV", os.Getpid(), env.ws)

	item, err := env.coord.Send(ctx, handoff.SendRequest{
		Type: handoff.TypeTask, From: handoff.HandoffNode{Mode: "plan"},
		To: handoff.HandoffNode{Mode: "dev"}, Summary: "rule vs invariant", Targets: []string{"x.go"},
	})
	if err != nil {
		t.Fatalf("Send: %v", err)
	}
	if item.Status != handoff.StatusPendingApproval {
		t.Errorf("SECURITY INVARIANT VIOLATION: RequireManualIfScopeLock must override AutoApproveRules (got %q)", item.Status)
	}
}

// =============================================================================
// 2.6 Hook 무프롬프트 수신 & Watcher (TC-V2-HOOK-01~04, TC-V2-WATCH-01~04)
// =============================================================================

type hookInjectOutput struct {
	InjectSteps []struct {
		SystemMessage string `json:"systemMessage"`
	} `json:"injectSteps"`
}

func TestV2Hook01_SessionStartAndPreInvocationInject(t *testing.T) {
	env := newV2Env(t, nil, handoff.TrustPolicy{})
	ctx := context.Background()
	t.Setenv("GUARD_SESSION_ID", "sess-dev-hook")
	t.Setenv("AGENT_MODE", "DEV")
	env.addSession(t, "sess-dev-hook", "DEV", os.Getpid(), env.ws)

	t1, _ := env.coord.Send(ctx, handoff.SendRequest{
		Type: handoff.TypeTask, From: handoff.HandoffNode{Mode: "plan"},
		To: handoff.HandoffNode{Mode: "dev"}, Summary: "훅 자동 주입 테스트",
	})
	if _, err := env.coord.Approve(ctx, t1.ID, "", "user"); err != nil {
		t.Fatalf("Approve: %v", err)
	}

	var stdout, stderr bytes.Buffer
	h := hook.NewHandler(env.sessMgr, env.ws, &stdout, &stderr)
	if err := h.HandleEvent("PreInvocation", strings.NewReader(`{"sessionId":"sess-dev-hook"}`)); err != nil {
		t.Fatalf("HandleEvent(PreInvocation) failed: %v", err)
	}

	var out hookInjectOutput
	if err := json.Unmarshal(stdout.Bytes(), &out); err != nil {
		t.Fatalf("unmarshal hook stdout %q: %v", stdout.String(), err)
	}
	if len(out.InjectSteps) != 1 || !strings.Contains(out.InjectSteps[0].SystemMessage, t1.ID) {
		t.Fatalf("expected 1 injectStep containing %s, got %+v (raw=%q)", t1.ID, out.InjectSteps, stdout.String())
	}

	gotTicket, _ := env.coord.Get(ctx, t1.ID)
	if gotTicket.Status != handoff.StatusSent {
		t.Errorf("ticket status after hook inject: want sent, got %q", gotTicket.Status)
	}
	sess, _ := env.sessMgr.Get("sess-dev-hook")
	foundDelivered := false
	for _, id := range sess.DeliveredHandoffIDs {
		if id == t1.ID {
			foundDelivered = true
		}
	}
	if !foundDelivered {
		t.Errorf("Session.DeliveredHandoffIDs missing %q: %v", t1.ID, sess.DeliveredHandoffIDs)
	}
}

func TestV2Hook02_PreInvocationNoDuplicateInject(t *testing.T) {
	env := newV2Env(t, nil, handoff.TrustPolicy{})
	ctx := context.Background()
	t.Setenv("GUARD_SESSION_ID", "sess-dev-dup")
	t.Setenv("AGENT_MODE", "DEV")
	env.addSession(t, "sess-dev-dup", "DEV", os.Getpid(), env.ws)

	t1, _ := env.coord.Send(ctx, handoff.SendRequest{
		Type: handoff.TypeTask, To: handoff.HandoffNode{Mode: "dev"}, Summary: "once only",
	})
	_, _ = env.coord.Approve(ctx, t1.ID, "", "user")

	var out1, err1 bytes.Buffer
	h1 := hook.NewHandler(env.sessMgr, env.ws, &out1, &err1)
	if err := h1.HandleEvent("SessionStart", strings.NewReader(`{"sessionId":"sess-dev-dup"}`)); err != nil {
		t.Fatalf("1st HandleEvent: %v", err)
	}

	var out2, err2 bytes.Buffer
	h2 := hook.NewHandler(env.sessMgr, env.ws, &out2, &err2)
	if err := h2.HandleEvent("PreInvocation", strings.NewReader(`{"sessionId":"sess-dev-dup"}`)); err != nil {
		t.Fatalf("2nd HandleEvent: %v", err)
	}

	if strings.TrimSpace(out2.String()) != "" {
		var parsed hookInjectOutput
		if err := json.Unmarshal(out2.Bytes(), &parsed); err != nil {
			t.Fatalf("2nd stdout invalid JSON %q: %v", out2.String(), err)
		}
		if len(parsed.InjectSteps) != 0 {
			t.Errorf("duplicate injection occurred: %+v", parsed.InjectSteps)
		}
	}
}

func TestV2Hook03_HookIgnoresUnapprovedAndForeignTickets(t *testing.T) {
	env := newV2Env(t, nil, handoff.TrustPolicy{})
	ctx := context.Background()
	t.Setenv("GUARD_SESSION_ID", "sess-dev-me")
	t.Setenv("AGENT_MODE", "DEV")
	env.addSession(t, "sess-dev-me", "DEV", os.Getpid(), env.ws)
	env.addSession(t, "sess-dev-other", "DEV", os.Getpid(), env.ws)

	// pending_approval
	tPend, _ := env.coord.Send(ctx, handoff.SendRequest{
		Type: handoff.TypeTask, To: handoff.HandoffNode{SessionID: "sess-dev-me"}, Summary: "unapproved",
	})
	// foreign delivered
	tForeign, _ := env.coord.Send(ctx, handoff.SendRequest{
		Type: handoff.TypeTask, To: handoff.HandoffNode{SessionID: "sess-dev-other"}, Summary: "foreign",
	})
	_, _ = env.coord.Approve(ctx, tForeign.ID, "", "user")

	var stdout, stderr bytes.Buffer
	h := hook.NewHandler(env.sessMgr, env.ws, &stdout, &stderr)
	if err := h.HandleEvent("PreInvocation", strings.NewReader(`{"sessionId":"sess-dev-me"}`)); err != nil {
		t.Fatalf("HandleEvent: %v", err)
	}
	if strings.TrimSpace(stdout.String()) != "" {
		var parsed hookInjectOutput
		if err := json.Unmarshal(stdout.Bytes(), &parsed); err == nil && len(parsed.InjectSteps) > 0 {
			t.Fatalf("hook must NOT inject unapproved/foreign tickets: %+v", parsed.InjectSteps)
		}
	}
	gotPend, _ := env.coord.Get(ctx, tPend.ID)
	if gotPend.Status != handoff.StatusPendingApproval {
		t.Errorf("pending ticket mutated to %q", gotPend.Status)
	}
	gotForeign, _ := env.coord.Get(ctx, tForeign.ID)
	if gotForeign.Status != handoff.StatusSent {
		t.Errorf("foreign ticket mutated to %q", gotForeign.Status)
	}
}

func TestV2Hook04_PreToolUseHotPathIsolatedFromCorruptDB(t *testing.T) {
	ws := t.TempDir()
	sessDir := t.TempDir()
	mgr := session.NewManager(sessDir)
	t.Setenv("GUARD_SESSION_ID", "")
	t.Setenv("AGENT_MODE", "")

	// 의도적으로 손상된 state.db 배치
	guardDir := filepath.Join(ws, ".guard")
	if err := os.MkdirAll(guardDir, 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	if err := os.WriteFile(filepath.Join(guardDir, "state.db"), []byte("corrupted-not-sqlite"), 0o600); err != nil {
		t.Fatalf("WriteFile corrupt db: %v", err)
	}

	if err := mgr.Create(&session.Session{ID: "sess-hot", Mode: "DEV", Workspace: ws}); err != nil {
		t.Fatalf("Create session: %v", err)
	}

	var stdout, stderr bytes.Buffer
	h := hook.NewHandler(mgr, ws, &stdout, &stderr)
	payload := `{"sessionId":"sess-hot","tool_name":"read_file","tool_args":{"Path":"pkg/auth_test.go"}}`
	if err := h.HandleEvent("PreToolUse", strings.NewReader(payload)); err != nil {
		t.Fatalf("PreToolUse hot path failed due to corrupt state.db: %v", err)
	}
	var out struct {
		Decision string `json:"decision"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &out); err != nil {
		t.Fatalf("unmarshal PreToolUse output: %v", err)
	}
	if out.Decision != "deny" {
		t.Errorf("expected deny on DEV reading *_test.go, got %q", out.Decision)
	}
}

func TestV2Watch01_ImmediateDeliveredTicket(t *testing.T) {
	env := newV2Env(t, nil, handoff.TrustPolicy{})
	ctx := context.Background()
	env.addSession(t, "sess-watch-1", "DEV", os.Getpid(), env.ws)

	t1, _ := env.coord.Send(ctx, handoff.SendRequest{
		Type: handoff.TypeTask, To: handoff.HandoffNode{Mode: "dev"}, Summary: "immediate watch",
	})
	_, _ = env.coord.Approve(ctx, t1.ID, "", "user")

	w, err := handoff.NewWatcher(env.coord, env.dbPath)
	if err != nil {
		t.Fatalf("NewWatcher: %v", err)
	}
	item, envelope, err := w.Watch(ctx, handoff.WatchOptions{
		SessionID:    "sess-watch-1",
		Mode:         "dev",
		Timeout:      2 * time.Second,
		PollInterval: 20 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("Watch failed: %v", err)
	}
	if item.ID != t1.ID || item.Status != handoff.StatusSent {
		t.Errorf("Watch item mismatch: %+v", item)
	}
	if !strings.Contains(envelope, t1.ID) {
		t.Errorf("Watch envelope missing ticket ID %s", t1.ID)
	}
}

func TestV2Watch02_AsyncApproveWakeup(t *testing.T) {
	env := newV2Env(t, nil, handoff.TrustPolicy{})
	ctx := context.Background()
	env.addSession(t, "sess-watch-2", "DEV", os.Getpid(), env.ws)

	t1, _ := env.coord.Send(ctx, handoff.SendRequest{
		Type: handoff.TypeTask, To: handoff.HandoffNode{Mode: "dev"}, Summary: "async wakeup",
	})

	w, err := handoff.NewWatcher(env.coord, env.dbPath)
	if err != nil {
		t.Fatalf("NewWatcher: %v", err)
	}

	go func() {
		time.Sleep(80 * time.Millisecond)
		_, _ = env.coord.Approve(context.Background(), t1.ID, "", "user")
	}()

	item, envelope, err := w.Watch(ctx, handoff.WatchOptions{
		SessionID:    "sess-watch-2",
		Mode:         "dev",
		Timeout:      2 * time.Second,
		PollInterval: 20 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("Watch async wakeup failed: %v", err)
	}
	if item.ID != t1.ID || item.Status != handoff.StatusSent || !strings.Contains(envelope, "async wakeup") {
		t.Errorf("unexpected wakeup result: item=%+v env=%q", item, envelope)
	}
}

func TestV2Watch03_IgnoresNonDeliveredAndTimesOut(t *testing.T) {
	env := newV2Env(t, nil, handoff.TrustPolicy{})
	ctx := context.Background()
	env.addSession(t, "sess-watch-3", "DEV", os.Getpid(), env.ws)
	env.addSession(t, "sess-watch-other", "DEV", os.Getpid(), env.ws)

	// pending_approval (must be ignored)
	_, _ = env.coord.Send(ctx, handoff.SendRequest{
		Type: handoff.TypeTask, To: handoff.HandoffNode{SessionID: "sess-watch-3"}, Summary: "unapproved",
	})
	// foreign delivered (must be ignored)
	tOther, _ := env.coord.Send(ctx, handoff.SendRequest{
		Type: handoff.TypeTask, To: handoff.HandoffNode{SessionID: "sess-watch-other"}, Summary: "foreign",
	})
	_, _ = env.coord.Approve(ctx, tOther.ID, "", "user")

	w, err := handoff.NewWatcher(env.coord, env.dbPath)
	if err != nil {
		t.Fatalf("NewWatcher: %v", err)
	}
	_, _, err = w.Watch(ctx, handoff.WatchOptions{
		SessionID:    "sess-watch-3",
		Mode:         "dev",
		Timeout:      150 * time.Millisecond,
		PollInterval: 20 * time.Millisecond,
	})
	if !errors.Is(err, handoff.ErrWatchTimeout) {
		t.Errorf("expected ErrWatchTimeout when only pending/foreign tickets exist, got %v", err)
	}
}

func TestV2Watch04_ContextCancelStopsImmediately(t *testing.T) {
	env := newV2Env(t, nil, handoff.TrustPolicy{})
	env.addSession(t, "sess-watch-4", "DEV", os.Getpid(), env.ws)

	w, err := handoff.NewWatcher(env.coord, env.dbPath)
	if err != nil {
		t.Fatalf("NewWatcher: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(80 * time.Millisecond)
		cancel()
	}()

	start := time.Now()
	_, _, err = w.Watch(ctx, handoff.WatchOptions{
		SessionID:    "sess-watch-4",
		Mode:         "dev",
		Timeout:      5 * time.Second,
		PollInterval: 20 * time.Millisecond,
	})
	elapsed := time.Since(start)
	if err == nil {
		t.Fatalf("expected error on context cancel, got nil")
	}
	if elapsed > 1*time.Second {
		t.Errorf("Watch did not stop promptly on context cancel (elapsed=%v)", elapsed)
	}
}

// =============================================================================
// 2.7 레거시 v1 마이그레이션 (TC-V2-MIGRATE-01 ~ TC-V2-MIGRATE-04)
// =============================================================================

func TestV2Migrate01_LegacyQueueFullMigrationAndIntactSource(t *testing.T) {
	legacyRoot := t.TempDir()
	legacyHandoffDir := filepath.Join(legacyRoot, "handoff")
	if err := os.MkdirAll(legacyHandoffDir, 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}

	now := time.Now().UTC().Truncate(time.Second)
	legacyItems := []handoff.HandoffItem{
		{ID: "hnd-20261129-10000001", Type: handoff.TypeTask, To: handoff.HandoffNode{Mode: "dev"}, Summary: "leg-pending", Status: handoff.StatusPending, CreatedAt: now, UpdatedAt: now},
		{ID: "hnd-20261129-10000002", Type: handoff.TypeTask, To: handoff.HandoffNode{Mode: "dev"}, Summary: "leg-approved-queued", Status: handoff.StatusApproved, CreatedAt: now, UpdatedAt: now},
		{ID: "hnd-20261129-10000003", Type: handoff.TypeTask, To: handoff.HandoffNode{Mode: "dev", SessionID: "sess-old"}, Summary: "leg-approved-delivered", Status: handoff.StatusApproved, CreatedAt: now, UpdatedAt: now},
		{ID: "hnd-20261129-10000004", Type: handoff.TypeTask, To: handoff.HandoffNode{Mode: "dev"}, Summary: "leg-acked", Status: handoff.StatusAcked, CreatedAt: now, UpdatedAt: now},
		{ID: "hnd-20261129-10000005", Type: handoff.TypeTask, To: handoff.HandoffNode{Mode: "dev"}, Summary: "leg-rejected", Status: handoff.StatusRejected, RejectReason: "old reject", CreatedAt: now, UpdatedAt: now},
	}
	queueBytes, err := json.MarshalIndent(legacyItems, "", "  ")
	if err != nil {
		t.Fatalf("MarshalIndent: %v", err)
	}
	queuePath := filepath.Join(legacyHandoffDir, "queue.json")
	if err := os.WriteFile(queuePath, queueBytes, 0o600); err != nil {
		t.Fatalf("WriteFile queue.json: %v", err)
	}
	beforeBytes, err := os.ReadFile(queuePath)
	if err != nil {
		t.Fatalf("ReadFile legacy queue.json: %v", err)
	}

	env := newV2Env(t, nil, handoff.TrustPolicy{})
	ctx := context.Background()
	n, err := handoff.MigrateLegacyQueue(ctx, queuePath, env.store, env.board)
	if err != nil {
		t.Fatalf("MigrateLegacyQueue failed: %v", err)
	}
	if n != 5 {
		t.Fatalf("expected 5 migrated items, got %d", n)
	}

	// 원본 queue.json 바이트 100% 무훼손 검증
	afterBytes, err := os.ReadFile(queuePath)
	if err != nil {
		t.Fatalf("ReadFile legacy queue.json after migrate: %v", err)
	}
	if !bytes.Equal(beforeBytes, afterBytes) {
		t.Errorf("legacy queue.json was modified during migration")
	}

	wantStatuses := map[string]handoff.HandoffStatus{
		"hnd-20261129-10000001": handoff.StatusPendingApproval,
		"hnd-20261129-10000002": handoff.StatusSent,
		"hnd-20261129-10000003": handoff.StatusSent,
		"hnd-20261129-10000004": handoff.StatusSent,
		"hnd-20261129-10000005": handoff.StatusRejected,
	}
	for id, wantSt := range wantStatuses {
		got, err := env.store.Get(ctx, id)
		if err != nil {
			t.Errorf("migrated item %s not found: %v", id, err)
			continue
		}
		if got.Status != wantSt {
			t.Errorf("migrated item %s status: want %q, got %q", id, wantSt, got.Status)
		}
		bp, _ := env.board.BoardPath(got.RootID)
		if _, err := os.Stat(bp); err != nil {
			t.Errorf("migrated item %s board file missing (%q): %v", id, bp, err)
		}
	}
}

func TestV2Migrate02_IdempotentSecondRun(t *testing.T) {
	legacyRoot := t.TempDir()
	legacyHandoffDir := filepath.Join(legacyRoot, "handoff")
	legacyMgr, _ := handoff.NewManager(legacyHandoffDir, filepath.Join(legacyRoot, "sessions"))
	_, _ = legacyMgr.Enqueue(handoff.HandoffItem{Type: handoff.TypeTask, To: handoff.HandoffNode{Mode: "dev"}, Summary: "once"})
	queuePath := filepath.Join(legacyHandoffDir, "queue.json")

	env := newV2Env(t, nil, handoff.TrustPolicy{})
	ctx := context.Background()

	n1, err := handoff.MigrateLegacyQueue(ctx, queuePath, env.store, env.board)
	if err != nil || n1 != 1 {
		t.Fatalf("1st migrate: want (1, nil), got (%d, %v)", n1, err)
	}
	n2, err := handoff.MigrateLegacyQueue(ctx, queuePath, env.store, env.board)
	if err != nil || n2 != 0 {
		t.Errorf("2nd migrate (non-empty store): want (0, nil), got (%d, %v)", n2, err)
	}
	all, _ := env.store.List(ctx, handoff.ListFilter{})
	if len(all) != 1 {
		t.Errorf("expected 1 item after idempotent 2nd run, got %d", len(all))
	}
}

func TestV2Migrate03_MissingQueueFileSkipsCleanly(t *testing.T) {
	env := newV2Env(t, nil, handoff.TrustPolicy{})
	n, err := handoff.MigrateLegacyQueue(context.Background(), filepath.Join(t.TempDir(), "does-not-exist.json"), env.store, env.board)
	if err != nil || n != 0 {
		t.Errorf("missing queue.json: want (0, nil), got (%d, %v)", n, err)
	}
}

func TestV2Migrate04_CorruptedJSONReturnsErrorAndIntactSource(t *testing.T) {
	queuePath := filepath.Join(t.TempDir(), "queue.json")
	corrupt := []byte("{broken json")
	if err := os.WriteFile(queuePath, corrupt, 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	env := newV2Env(t, nil, handoff.TrustPolicy{})
	ctx := context.Background()
	n, err := handoff.MigrateLegacyQueue(ctx, queuePath, env.store, env.board)
	if err == nil {
		t.Errorf("corrupted queue.json: expected error, got nil (n=%d)", n)
	}
	after, _ := os.ReadFile(queuePath)
	if !bytes.Equal(corrupt, after) {
		t.Errorf("corrupted queue.json was modified on error")
	}
	all, _ := env.store.List(ctx, handoff.ListFilter{})
	if len(all) != 0 {
		t.Errorf("expected 0 items in store after failed migration, got %d", len(all))
	}
}

type listThreadErrStore struct {
	handoff.Store
	listThreadErr error
}

func (s *listThreadErrStore) ListThread(ctx context.Context, rootID string) ([]handoff.HandoffItem, error) {
	if s.listThreadErr != nil {
		return nil, s.listThreadErr
	}
	return s.Store.ListThread(ctx, rootID)
}

func TestV3Coord_DeleteMessagePropagatesListThreadError(t *testing.T) {
	env := newV2Env(t, nil, handoff.TrustPolicy{})
	ctx := context.Background()

	listErr := errors.New("injected list thread io error")
	wrappedStore := &listThreadErrStore{Store: env.store}
	coord, err := handoff.NewCoordinator(wrappedStore, env.board, env.sessMgr, env.ws, env.knownMode, handoff.TrustPolicy{})
	if err != nil {
		t.Fatalf("NewCoordinator: %v", err)
	}

	msg, err := coord.Send(ctx, handoff.SendRequest{
		Type:    handoff.TypeTask,
		From:    handoff.HandoffNode{Mode: "plan"},
		To:      handoff.HandoffNode{Mode: "dev"},
		Summary: "delete error propagation",
	})
	if err != nil {
		t.Fatalf("Send: %v", err)
	}

	wrappedStore.listThreadErr = listErr
	if _, err := coord.DeleteMessage(ctx, msg.ID); !errors.Is(err, listErr) {
		t.Fatalf("Coordinator.DeleteMessage must propagate ListThread error %v, got %v", listErr, err)
	}
}
