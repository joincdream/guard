package service_test

import (
	"context"
	"testing"
	"time"

	"guard/internal/adapters/web/contract/schema"
	"guard/internal/adapters/web/internal/service"
)

func hasRiskTag(tags []schema.ChangeAuditRiskTag, want schema.ChangeAuditRiskTag) bool {
	for _, t := range tags {
		if t == want {
			return true
		}
	}
	return false
}

func findAuditFile(files []schema.ChangeAuditFile, path string) (schema.ChangeAuditFile, bool) {
	for _, f := range files {
		if f.Path == path {
			return f, true
		}
	}
	return schema.ChangeAuditFile{}, false
}

func assertAuditGroupOrder(t *testing.T, files []schema.ChangeAuditFile) {
	t.Helper()
	rank := map[schema.ChangeAuditGroup]int{
		schema.ChangeAuditGroupOutOfTargets: 0,
		schema.ChangeAuditGroupHighRisk:     1,
		schema.ChangeAuditGroupInTargets:    2,
	}
	for i := 1; i < len(files); i++ {
		if rank[files[i].Group] < rank[files[i-1].Group] {
			t.Errorf("files not ordered by group priority at index %d: %s before %s",
				i, files[i-1].Group, files[i].Group)
		}
	}
}

func assertAuditFileCheck(t *testing.T, files []schema.ChangeAuditFile, path string, wantIn bool, wantGroup schema.ChangeAuditGroup, wantRole schema.ChangeAuditRole, wantTags ...schema.ChangeAuditRiskTag) {
	t.Helper()
	f, ok := findAuditFile(files, path)
	if !ok {
		t.Fatalf("missing audit file %q", path)
	}
	if f.InTargets != wantIn || f.Group != wantGroup {
		t.Errorf("%s: got in=%v group=%q, want in=%v group=%q", path, f.InTargets, f.Group, wantIn, wantGroup)
	}
	if wantRole != "" && f.Role != wantRole {
		t.Errorf("%s: got role=%q, want %q", path, f.Role, wantRole)
	}
	for _, tag := range wantTags {
		if !hasRiskTag(f.RiskTags, tag) {
			t.Errorf("%s: missing expected risk tag %q (got %v)", path, tag, f.RiskTags)
		}
	}
}

func assertAuditEvidence(t *testing.T, items []schema.VerificationEvidenceItem) {
	t.Helper()
	cats := map[string]bool{}
	for _, ev := range items {
		cats[ev.Category] = true
		if ev.Source == "session_log" && ev.Category == "test" {
			t.Errorf("denied session event must NOT produce session_log test verification evidence: %+v", ev)
		}
	}
	for _, wantCat := range []string{"build", "lint", "contract", "test", "gate"} {
		if !cats[wantCat] {
			t.Errorf("VerificationEvidence missing category %q (got %+v)", wantCat, items)
		}
	}
}

func buildAG13AuditFixture(now time.Time) (*mockHandoffRepo, *mockSessionRepo, *mockGitInspector) {
	hRepo := &mockHandoffRepo{
		messages: []schema.Message{
			{
				ID: "m1", RootID: "r-ag13", Type: "task", Status: "sent",
				From: schema.NodeRef{Mode: "plan"}, To: schema.NodeRef{Mode: "dev", SessionID: "dev-ag13"},
				Summary:   "Implement feature",
				Targets:   []string{"internal/app/**", "web/src/**", "doc/**", "go.mod", "internal/app/**"},
				CreatedAt: now.Add(-10 * time.Minute), UpdatedAt: now.Add(-10 * time.Minute),
			},
			{
				ID: "m2", RootID: "r-ag13", ParentID: "m1", Type: "verify", Status: "pending_approval",
				From: schema.NodeRef{Mode: "dev", SessionID: "dev-ag13"}, To: schema.NodeRef{Mode: "test"},
				Summary: "Verify implementation — make build & make lint-frontend PASS",
				Details: &schema.MessageDetails{
					TestCommands: []string{"make contract-check-frontend", "go test -race ./..."},
				},
				CreatedAt: now.Add(-2 * time.Minute), UpdatedAt: now.Add(-2 * time.Minute),
			},
		},
	}
	sRepo := &mockSessionRepo{
		sessions: []schema.SessionView{
			{
				ID: "dev-ag13", Mode: "DEV", UpdatedAt: now,
				Events: []schema.SessionEvent{
					{Timestamp: now.Add(-5 * time.Minute), Decision: "allow", Tool: "run_command", Target: "make gate-fast"},
					{Timestamp: now.Add(-4 * time.Minute), Decision: "deny", Tool: "run_command", Target: "go test ./..."},
				},
			},
		},
	}
	gInsp := &mockGitInspector{
		stat: schema.GitDiffStat{
			Available: true,
			Summary:   "12 files changed",
			FileStats: []schema.GitDiffFileStat{
				{Path: "cmd/outside/main.go", Status: "M", Additions: 5, Deletions: 1},
				{Path: "outside/moved.go", OldPath: "internal/app/moved.go", Status: "R", Additions: 1, Deletions: 0},
				{Path: ".agents/guard-policy.yaml", Status: "M", Additions: 2, Deletions: 0},
				{Path: "web/src/contract/schema.ts", Status: "M", Additions: 10, Deletions: 0},
				{Path: "web/src/styles/tokens.css", Status: "M", Additions: 3, Deletions: 0},
				{Path: "go.mod", Status: "M", Additions: 1, Deletions: 0},
				{Path: "internal/app/legacy_test.go", Status: "D", Additions: 0, Deletions: 50},
				{Path: "internal/app/pruned.go", Status: "M", Additions: 49, Deletions: 100},
				{Path: "internal/app/refactored.go", Status: "M", Additions: 50, Deletions: 100},
				{Path: "internal/app/foo_test.go", Status: "M", Additions: 20, Deletions: 5},
				{Path: "doc/guide.md", Status: "A", Additions: 15, Deletions: 0},
				{Path: "web/src/config.json", Status: "M", Additions: 2, Deletions: 1},
			},
		},
	}
	return hRepo, sRepo, gInsp
}

// TestAG13_ChangeAudit_TargetsGlobRiskTagsGroupingRolesAndEvidence probes
// Targets glob matching, all 6 risk tags, 3-tier priority ordering, roles, and verification evidence.
func TestAG13_ChangeAudit_TargetsGlobRiskTagsGroupingRolesAndEvidence(t *testing.T) {
	hRepo, sRepo, gInsp := buildAG13AuditFixture(time.Now().UTC())
	svc := service.NewThreadService("/ws", hRepo, sRepo, &mockFileReader{}, gInsp, &spyEventBroker{})
	detail, err := svc.GetThread(context.Background(), "r-ag13")
	if err != nil {
		t.Fatalf("GetThread failed: %v", err)
	}
	audit := detail.ChangeAudit
	if audit == nil || !audit.Available {
		t.Fatalf("expected non-nil Available ChangeAudit, got %+v", audit)
	}
	if !audit.HasTargets || len(audit.TargetPatterns) != 4 {
		t.Errorf("expected HasTargets=true with 4 deduped patterns, got has=%v patterns=%v", audit.HasTargets, audit.TargetPatterns)
	}
	if audit.TotalFiles != 12 || audit.OutOfTargetsCount != 3 || audit.InTargetsCount != 9 {
		t.Errorf("counts mismatch: total=%d out=%d in=%d", audit.TotalFiles, audit.OutOfTargetsCount, audit.InTargetsCount)
	}

	assertAuditGroupOrder(t, audit.Files)
	assertAuditFileCheck(t, audit.Files, "cmd/outside/main.go", false, schema.ChangeAuditGroupOutOfTargets, schema.ChangeAuditRoleProduction)
	assertAuditFileCheck(t, audit.Files, "outside/moved.go", false, schema.ChangeAuditGroupOutOfTargets, schema.ChangeAuditRoleProduction)
	assertAuditFileCheck(t, audit.Files, ".agents/guard-policy.yaml", false, schema.ChangeAuditGroupOutOfTargets, schema.ChangeAuditRoleConfig, schema.ChangeAuditRiskPolicy)
	assertAuditFileCheck(t, audit.Files, "web/src/contract/schema.ts", true, schema.ChangeAuditGroupHighRisk, schema.ChangeAuditRoleProduction, schema.ChangeAuditRiskContract)
	assertAuditFileCheck(t, audit.Files, "web/src/styles/tokens.css", true, schema.ChangeAuditGroupHighRisk, "", schema.ChangeAuditRiskTokens)
	assertAuditFileCheck(t, audit.Files, "go.mod", true, schema.ChangeAuditGroupHighRisk, schema.ChangeAuditRoleConfig, schema.ChangeAuditRiskDependency)
	assertAuditFileCheck(t, audit.Files, "internal/app/legacy_test.go", true, schema.ChangeAuditGroupHighRisk, schema.ChangeAuditRoleTest, schema.ChangeAuditRiskTestDeleted, schema.ChangeAuditRiskMassDeletion)
	assertAuditFileCheck(t, audit.Files, "internal/app/pruned.go", true, schema.ChangeAuditGroupHighRisk, schema.ChangeAuditRoleProduction, schema.ChangeAuditRiskMassDeletion)
	assertAuditFileCheck(t, audit.Files, "internal/app/refactored.go", true, schema.ChangeAuditGroupInTargets, schema.ChangeAuditRoleProduction)
	assertAuditFileCheck(t, audit.Files, "internal/app/foo_test.go", true, schema.ChangeAuditGroupInTargets, schema.ChangeAuditRoleTest)
	assertAuditFileCheck(t, audit.Files, "doc/guide.md", true, schema.ChangeAuditGroupInTargets, schema.ChangeAuditRoleDocs)
	assertAuditFileCheck(t, audit.Files, "web/src/config.json", true, schema.ChangeAuditGroupInTargets, schema.ChangeAuditRoleConfig)

	if f, _ := findAuditFile(audit.Files, "internal/app/refactored.go"); len(f.RiskTags) != 0 {
		t.Errorf("refactored.go (100 del / 50 add) should NOT have mass_deletion tag, got %v", f.RiskTags)
	}
	if f, _ := findAuditFile(audit.Files, "internal/app/foo_test.go"); hasRiskTag(f.RiskTags, schema.ChangeAuditRiskTestDeleted) {
		t.Errorf("modified test file foo_test.go must NOT have test_deleted tag")
	}
	for _, want := range []schema.ChangeAuditRiskTag{
		schema.ChangeAuditRiskContract, schema.ChangeAuditRiskPolicy, schema.ChangeAuditRiskTokens,
		schema.ChangeAuditRiskDependency, schema.ChangeAuditRiskTestDeleted, schema.ChangeAuditRiskMassDeletion,
	} {
		if !hasRiskTag(audit.RiskTags, want) {
			t.Errorf("summary RiskTags missing %q (got %v)", want, audit.RiskTags)
		}
	}
	assertAuditEvidence(t, audit.VerificationEvidence)
}

func assertNoTargetsAudit(t *testing.T, rootID string, targets []string, gInsp *mockGitInspector) {
	t.Helper()
	now := time.Now().UTC()
	hRepo := &mockHandoffRepo{
		messages: []schema.Message{
			{
				ID: "m-" + rootID, RootID: rootID, Type: "task", Status: "sent",
				From: schema.NodeRef{Mode: "plan"}, To: schema.NodeRef{Mode: "dev"},
				Summary: "No targets", Targets: targets, CreatedAt: now, UpdatedAt: now,
			},
		},
	}
	svc := service.NewThreadService("/ws", hRepo, &mockSessionRepo{}, &mockFileReader{}, gInsp, &spyEventBroker{})
	detail, err := svc.GetThread(context.Background(), rootID)
	if err != nil {
		t.Fatalf("GetThread(%s): %v", rootID, err)
	}
	if detail.ChangeAudit == nil || detail.ChangeAudit.HasTargets || detail.ChangeAudit.OutOfTargetsCount != 0 || detail.ChangeAudit.InTargetsCount != 1 {
		t.Errorf("%s: expected HasTargets=false & OutOfTargetsCount=0, got %+v", rootID, detail.ChangeAudit)
	}
}

// TestAG13_ChangeAudit_NoTargetsPreventsFalseAlarmsAndUnavailableGitFallback verifies
// no-targets, whitespace-only targets, unavailable git fallback, and GetFileDiff delegation.
func TestAG13_ChangeAudit_NoTargetsPreventsFalseAlarmsAndUnavailableGitFallback(t *testing.T) {
	var gotPath, gotBase string
	gInsp := &mockGitInspector{
		stat: schema.GitDiffStat{
			Available: true,
			FileStats: []schema.GitDiffFileStat{
				{Path: "anything/anywhere.go", Status: "M", Additions: 3, Deletions: 1},
			},
		},
		fileDiffFn: func(_ context.Context, relPath, baseRef string) (schema.GitFileDiffResponse, error) {
			gotPath, gotBase = relPath, baseRef
			return schema.GitFileDiffResponse{Path: relPath, BaseRef: baseRef, Status: "M", Diff: "+hello"}, nil
		},
	}

	assertNoTargetsAudit(t, "r-notargets", nil, gInsp)
	assertNoTargetsAudit(t, "r-blank", []string{"", "   "}, gInsp)

	svc := service.NewThreadService("/ws", &mockHandoffRepo{}, &mockSessionRepo{}, &mockFileReader{}, gInsp, &spyEventBroker{})
	diffResp, err := svc.GetFileDiff(context.Background(), "anything/anywhere.go", "HEAD~1")
	if err != nil || gotPath != "anything/anywhere.go" || gotBase != "HEAD~1" || diffResp.Diff != "+hello" {
		t.Errorf("GetFileDiff delegation mismatch: path=%q base=%q resp=%+v err=%v", gotPath, gotBase, diffResp, err)
	}

	now := time.Now().UTC()
	hRepo := &mockHandoffRepo{
		messages: []schema.Message{{ID: "m1", RootID: "r-nogit", Type: "task", Status: "sent", Summary: "s", CreatedAt: now, UpdatedAt: now}},
	}
	svcNoGit := service.NewThreadService("/ws", hRepo, &mockSessionRepo{}, &mockFileReader{}, &mockGitInspector{}, &spyEventBroker{})
	detailNoGit, err := svcNoGit.GetThread(context.Background(), "r-nogit")
	if err != nil || (detailNoGit.ChangeAudit != nil && detailNoGit.ChangeAudit.Available) {
		t.Errorf("expected ChangeAudit.Available=false when git unavailable: err=%v audit=%+v", err, detailNoGit.ChangeAudit)
	}
}

func assertUnrelatedPathsSorted(t *testing.T, files []schema.ChangeAuditFile, wantPaths []string) {
	t.Helper()
	if len(files) != len(wantPaths) {
		t.Fatalf("UnrelatedUntrackedFiles len=%d want %d (%+v)", len(files), len(wantPaths), files)
	}
	for i, want := range wantPaths {
		if files[i].Path != want {
			t.Errorf("UnrelatedUntrackedFiles[%d].Path = %q, want %q", i, files[i].Path, want)
		}
	}
}

func assertAG13UntrackedWithTargets(t *testing.T, gMixed *mockGitInspector) {
	t.Helper()
	now := time.Now().UTC()
	hWithTargets := &mockHandoffRepo{
		messages: []schema.Message{
			{
				ID: "m1", RootID: "r-ut1", Type: "task", Status: "sent",
				From: schema.NodeRef{Mode: "plan"}, To: schema.NodeRef{Mode: "dev"},
				Summary: "With targets", Targets: []string{"internal/app/**", "web/src/contract/**"},
				CreatedAt: now, UpdatedAt: now,
			},
		},
	}
	svc := service.NewThreadService("/ws", hWithTargets, &mockSessionRepo{}, &mockFileReader{}, gMixed, &spyEventBroker{})
	d, err := svc.GetThread(context.Background(), "r-ut1")
	if err != nil {
		t.Fatalf("GetThread(r-ut1): %v", err)
	}
	a := d.ChangeAudit
	if a == nil || !a.Available {
		t.Fatalf("expected available audit, got %+v", a)
	}
	if a.TotalFiles != 4 || a.InTargetsCount != 3 || a.OutOfTargetsCount != 1 || a.HighRiskCount != 1 {
		t.Errorf("main counts mismatch: total=%d in=%d out=%d high=%d (want 4/3/1/1)",
			a.TotalFiles, a.InTargetsCount, a.OutOfTargetsCount, a.HighRiskCount)
	}
	if a.TotalAdditions != 25 || a.TotalDeletions != 1 {
		t.Errorf("totals must exclude unrelated untracked: got +%d/-%d, want +25/-1", a.TotalAdditions, a.TotalDeletions)
	}
	if hasRiskTag(a.RiskTags, schema.ChangeAuditRiskPolicy) || !hasRiskTag(a.RiskTags, schema.ChangeAuditRiskContract) {
		t.Errorf("unexpected summary RiskTags: %v", a.RiskTags)
	}
	if a.UnrelatedUntrackedCount != 3 {
		t.Errorf("UnrelatedUntrackedCount = %d, want 3", a.UnrelatedUntrackedCount)
	}
	assertUnrelatedPathsSorted(t, a.UnrelatedUntrackedFiles, []string{".agents/untracked_policy.yaml", "aaa_notes.md", "zzz_scratch.txt"})
}

func assertAG13UntrackedNoTargetsAndOnly(t *testing.T, gMixed *mockGitInspector) {
	t.Helper()
	now := time.Now().UTC()
	hNoTargets := &mockHandoffRepo{
		messages: []schema.Message{
			{
				ID: "m2", RootID: "r-ut2", Type: "task", Status: "sent",
				From: schema.NodeRef{Mode: "plan"}, To: schema.NodeRef{Mode: "dev"},
				Summary: "No targets", CreatedAt: now, UpdatedAt: now,
			},
		},
	}
	svc2 := service.NewThreadService("/ws", hNoTargets, &mockSessionRepo{}, &mockFileReader{}, gMixed, &spyEventBroker{})
	d2, err := svc2.GetThread(context.Background(), "r-ut2")
	if err != nil {
		t.Fatalf("GetThread(r-ut2): %v", err)
	}
	a2 := d2.ChangeAudit
	if a2.HasTargets || a2.TotalFiles != 2 || a2.OutOfTargetsCount != 0 || a2.UnrelatedUntrackedCount != 5 {
		t.Errorf("no-targets untracked separation mismatch: has=%v total=%d out=%d unrelated=%d",
			a2.HasTargets, a2.TotalFiles, a2.OutOfTargetsCount, a2.UnrelatedUntrackedCount)
	}

	gUntrackedOnly := &mockGitInspector{
		stat: schema.GitDiffStat{
			Available: true,
			FileStats: []schema.GitDiffFileStat{
				{Path: "b.tmp", Status: "?", Additions: 2},
				{Path: "a.tmp", Status: "?", Additions: 4},
			},
		},
	}
	svc3 := service.NewThreadService("/ws", hNoTargets, &mockSessionRepo{}, &mockFileReader{}, gUntrackedOnly, &spyEventBroker{})
	d3, err := svc3.GetThread(context.Background(), "r-ut2")
	if err != nil {
		t.Fatalf("GetThread(untracked-only): %v", err)
	}
	a3 := d3.ChangeAudit
	if !a3.Available || a3.TotalFiles != 0 || a3.TotalAdditions != 0 || a3.OutOfTargetsCount != 0 || a3.UnrelatedUntrackedCount != 2 {
		t.Errorf("untracked-only audit mismatch: %+v", a3)
	}
	assertUnrelatedPathsSorted(t, a3.UnrelatedUntrackedFiles, []string{"a.tmp", "b.tmp"})
}

// TestAG13_ChangeAudit_UntrackedSeparationWithAndWithoutTargets probes tracked vs untracked separation
// with targets, without targets, and in untracked-only workspaces.
func TestAG13_ChangeAudit_UntrackedSeparationWithAndWithoutTargets(t *testing.T) {
	gMixed := &mockGitInspector{
		stat: schema.GitDiffStat{
			Available: true,
			Files:     []string{"internal/app/tracked.go", "cmd/tracked_out.go"},
			FileStats: []schema.GitDiffFileStat{
				{Path: "internal/app/tracked.go", Status: "M", Additions: 5, Deletions: 1},
				{Path: "cmd/tracked_out.go", Status: "M", Additions: 2, Deletions: 0},
				{Path: "internal/app/new_in_target.go", Status: "?", Additions: 10, Deletions: 0},
				{Path: "web/src/contract/new_api.ts", Status: "?", Additions: 8, Deletions: 0},
				{Path: "zzz_scratch.txt", Status: "?", Additions: 500, Deletions: 0},
				{Path: ".agents/untracked_policy.yaml", Status: "?", Additions: 20, Deletions: 0},
				{Path: "aaa_notes.md", Status: "?", Additions: 30, Deletions: 0},
			},
		},
	}
	assertAG13UntrackedWithTargets(t, gMixed)
	assertAG13UntrackedNoTargetsAndOnly(t, gMixed)
}
