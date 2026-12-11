package e2e_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"guard/internal/hub/handoff"
	"guard/internal/hub/session"
)

// TC-SCOPE-01 ~ TC-SCOPE-07: 조건부 Scope Lock 매트릭스 전수 검증
func TestHandoffScope01To07_Matrix(t *testing.T) {
	cases := []struct {
		id              string
		handoffType     handoff.HandoffType
		targets         []string
		sessionMode     string // "DEV", "ALL", "TEST", "PLAN"
		toMode          string // "dev", "all", "test", "plan"
		wantScopeLocked bool
		wantScopePaths  []string
		wantHeader      string
		forbidSubstrs   []string
	}{
		{
			id:              "TC-SCOPE-01/fix_targets_DEV",
			handoffType:     handoff.TypeFix,
			targets:         []string{"pkg/a.go"},
			sessionMode:     "DEV",
			toMode:          handoff.ModeDev,
			wantScopeLocked: true,
			wantScopePaths:  []string{"pkg/a.go"},
			wantHeader:      "수정 허용 대상 (Scope Locked)",
		},
		{
			id:              "TC-SCOPE-02/task_targets_ALL",
			handoffType:     handoff.TypeTask,
			targets:         []string{"pkg/b.go", "pkg/c.go"},
			sessionMode:     "ALL",
			toMode:          handoff.ModeAll,
			wantScopeLocked: true,
			wantScopePaths:  []string{"pkg/b.go", "pkg/c.go"},
			wantHeader:      "수정 허용 대상 (Scope Locked)",
		},
		{
			id:              "TC-SCOPE-03/verify_targets_TEST",
			handoffType:     handoff.TypeVerify,
			targets:         []string{"pkg/a.go"},
			sessionMode:     "TEST",
			toMode:          handoff.ModeTest,
			wantScopeLocked: false,
			wantScopePaths:  nil,
			wantHeader:      "작업 대상",
			forbidSubstrs:   []string{"Scope Locked"},
		},
		{
			id:              "TC-SCOPE-04/review_targets_PLAN",
			handoffType:     handoff.TypeReview,
			targets:         []string{"doc/a.md"},
			sessionMode:     "PLAN",
			toMode:          handoff.ModePlan,
			wantScopeLocked: false,
			wantScopePaths:  nil,
			wantHeader:      "작업 대상",
			forbidSubstrs:   []string{"Scope Locked"},
		},
		{
			id:              "TC-SCOPE-05/fix_empty_targets_DEV",
			handoffType:     handoff.TypeFix,
			targets:         []string{},
			sessionMode:     "DEV",
			toMode:          handoff.ModeDev,
			wantScopeLocked: false,
			wantScopePaths:  nil,
			wantHeader:      "",
			forbidSubstrs:   []string{"작업 대상", "Scope Locked"},
		},
		{
			id:              "TC-SCOPE-06/fix_targets_TEST",
			handoffType:     handoff.TypeFix,
			targets:         []string{"pkg/a.go"},
			sessionMode:     "TEST",
			toMode:          handoff.ModeTest,
			wantScopeLocked: false,
			wantScopePaths:  nil,
			wantHeader:      "작업 대상",
			forbidSubstrs:   []string{"Scope Locked"},
		},
		{
			id:              "TC-SCOPE-07/task_targets_PLAN",
			handoffType:     handoff.TypeTask,
			targets:         []string{"pkg/a.go"},
			sessionMode:     "PLAN",
			toMode:          handoff.ModePlan,
			wantScopeLocked: false,
			wantScopePaths:  nil,
			wantHeader:      "작업 대상",
			forbidSubstrs:   []string{"Scope Locked"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.id, func(t *testing.T) {
			sessDir := t.TempDir()
			sessMgr := session.NewManager(sessDir)
			ws := t.TempDir()

			store, err := handoff.NewSQLiteStore(filepath.Join(ws, ".guard", "state.db"))
			if err != nil {
				t.Fatalf("NewSQLiteStore: %v", err)
			}
			t.Cleanup(func() { _ = store.Close() })
			board, err := handoff.NewMarkdownBoardWriter(filepath.Join(ws, ".guard", "board"))
			if err != nil {
				t.Fatalf("NewMarkdownBoardWriter: %v", err)
			}
			coord, err := handoff.NewCoordinator(store, board, sessMgr, ws, []string{"plan", "dev", "test", "all"}, handoff.TrustPolicy{})
			if err != nil {
				t.Fatalf("NewCoordinator: %v", err)
			}

			sessID := "sess-scope-" + tc.toMode
			if err := sessMgr.Create(&session.Session{
				ID:        sessID,
				Mode:      tc.sessionMode,
				PID:       os.Getpid(),
				Workspace: ws,
			}); err != nil {
				t.Fatalf("Create session failed: %v", err)
			}

			ctx := context.Background()
			item, err := coord.Send(ctx, handoff.SendRequest{
				Type:    tc.handoffType,
				From:    handoff.HandoffNode{Mode: handoff.ModePlan},
				To:      handoff.HandoffNode{Mode: tc.toMode},
				Summary: "scope lock matrix test: " + tc.id,
				Targets: tc.targets,
			})
			if err != nil {
				t.Fatalf("Send failed: %v", err)
			}

			// ShouldApplyScopeLock 직접 검증
			if got := handoff.ShouldApplyScopeLock(item, tc.sessionMode, nil); got != tc.wantScopeLocked {
				t.Errorf("ShouldApplyScopeLock(mode=%s): want %v, got %v", tc.sessionMode, tc.wantScopeLocked, got)
			}

			// v3 Coordinator.Approve 실행
			res, err := coord.Approve(ctx, item.ID, "", "human")
			if err != nil {
				t.Fatalf("Approve failed: %v", err)
			}
			if res.Item.Status != handoff.StatusSent {
				t.Fatalf("expected StatusSent, got %q", res.Item.Status)
			}
			if res.SessionID != sessID {
				t.Fatalf("expected SessionID=%q, got %q", sessID, res.SessionID)
			}
			if res.ScopeLocked != tc.wantScopeLocked {
				t.Fatalf("ApproveResult.ScopeLocked: want %v, got %v", tc.wantScopeLocked, res.ScopeLocked)
			}

			// 세션 AllowedWritePaths 검증
			sess, err := sessMgr.Get(sessID)
			if err != nil {
				t.Fatalf("sessMgr.Get failed: %v", err)
			}
			if len(tc.wantScopePaths) == 0 {
				if len(sess.AllowedWritePaths) != 0 {
					t.Fatalf("Session.AllowedWritePaths: want empty, got %v", sess.AllowedWritePaths)
				}
			} else if !reflect.DeepEqual(sess.AllowedWritePaths, tc.wantScopePaths) {
				t.Fatalf("Session.AllowedWritePaths: want %v, got %v", tc.wantScopePaths, sess.AllowedWritePaths)
			}

			// .inbox Envelope 내용 검증
			rawInbox, err := os.ReadFile(res.InboxPath)
			if err != nil {
				t.Fatalf("ReadFile(%q) failed: %v", res.InboxPath, err)
			}
			envelope := string(rawInbox)
			if tc.wantHeader != "" && !strings.Contains(envelope, tc.wantHeader) {
				t.Errorf("envelope missing expected header %q\n--- envelope ---\n%s", tc.wantHeader, envelope)
			}
			for _, forbid := range tc.forbidSubstrs {
				if strings.Contains(envelope, forbid) {
					t.Errorf("envelope must NOT contain %q\n--- envelope ---\n%s", forbid, envelope)
				}
			}
		})
	}
}

// TC-SCOPE-08: FormatEnvelope 필수 필드 누락 방어
func TestHandoffScope08_FormatEnvelopeMissingRequiredFields(t *testing.T) {
	cases := []struct {
		name string
		item handoff.HandoffItem
	}{
		{
			name: "missing_ID",
			item: handoff.HandoffItem{
				ID:      "",
				Type:    handoff.TypeFix,
				Summary: "요약 있음",
			},
		},
		{
			name: "missing_Type",
			item: handoff.HandoffItem{
				ID:      "hnd-20261121-12345678",
				Type:    "",
				Summary: "요약 있음",
			},
		},
		{
			name: "missing_Summary",
			item: handoff.HandoffItem{
				ID:      "hnd-20261121-12345678",
				Type:    handoff.TypeFix,
				Summary: "",
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for _, locked := range []bool{true, false} {
				_, err := handoff.FormatEnvelope(tc.item, locked)
				if !errors.Is(err, handoff.ErrInvalidItem) {
					t.Errorf("FormatEnvelope(scopeLocked=%v): expected ErrInvalidItem, got %v", locked, err)
				}
			}
		})
	}
}
