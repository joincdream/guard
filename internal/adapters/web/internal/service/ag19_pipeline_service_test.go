package service_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"guard/internal/adapters/web/contract"
	"guard/internal/adapters/web/contract/schema"
	"guard/internal/adapters/web/internal/service"
)

// =============================================================================
// Dedicated AG-19 Mocks (isolated to avoid colliding with service_test.go)
// =============================================================================

type ag19MockHandoffRepo struct {
	mockHandoffRepo
	getErrByID map[string]error
}

func (m *ag19MockHandoffRepo) Get(ctx context.Context, id string) (*schema.Message, error) {
	if err, ok := m.getErrByID[id]; ok {
		return nil, err
	}
	return m.mockHandoffRepo.Get(ctx, id)
}

type ag19MockSessionRepo struct {
	mockSessionRepo
	listErr error
}

func (m *ag19MockSessionRepo) ListActive(ctx context.Context) ([]schema.SessionView, error) {
	if m.listErr != nil {
		return nil, m.listErr
	}
	return m.mockSessionRepo.ListActive(ctx)
}

type ag19MockWorkflowRepo struct {
	policy schema.WorkflowPolicyResponse
	gates  map[string]*schema.ThreadGateStatusResponse
	err    error
}

func (m *ag19MockWorkflowRepo) Get(_ context.Context) (schema.WorkflowPolicyResponse, error) {
	if m.err != nil {
		return schema.WorkflowPolicyResponse{}, m.err
	}
	return m.policy, nil
}
func (m *ag19MockWorkflowRepo) Save(_ context.Context, _ schema.UpdateWorkflowPolicyRequest, _ string) (schema.WorkflowPolicyResponse, error) {
	return m.policy, nil
}
func (m *ag19MockWorkflowRepo) ApplyPreset(_ context.Context, _ schema.ApplyWorkflowPresetRequest, _ string) (schema.WorkflowPolicyResponse, error) {
	return m.policy, nil
}
func (m *ag19MockWorkflowRepo) ResetToYAML(_ context.Context) (schema.WorkflowPolicyResponse, error) {
	return m.policy, nil
}
func (m *ag19MockWorkflowRepo) ImportFromYAML(_ context.Context, _ schema.ImportWorkflowYAMLRequest, _ string) (schema.WorkflowPolicyResponse, error) {
	return m.policy, nil
}
func (m *ag19MockWorkflowRepo) ExportYAML(_ context.Context) (schema.WorkflowExportResponse, error) {
	return schema.WorkflowExportResponse{}, nil
}
func (m *ag19MockWorkflowRepo) Simulate(_ context.Context, _ schema.WorkflowSimulateRequest) (schema.WorkflowSimulateResponse, error) {
	return schema.WorkflowSimulateResponse{}, nil
}
func (m *ag19MockWorkflowRepo) EvaluateThreadGates(_ context.Context, rootID string) (*schema.ThreadGateStatusResponse, error) {
	if m.err != nil {
		return nil, m.err
	}
	if m.gates != nil {
		if g, ok := m.gates[rootID]; ok {
			return g, nil
		}
	}
	return nil, nil
}
func (m *ag19MockWorkflowRepo) OverviewBadge(_ context.Context) (*schema.WorkflowOverviewBadge, error) {
	return nil, nil
}
func (m *ag19MockWorkflowRepo) ListRevisions(_ context.Context, _ int) (schema.WorkflowRevisionsResponse, error) {
	return schema.WorkflowRevisionsResponse{}, nil
}
func (m *ag19MockWorkflowRepo) Rollback(_ context.Context, _ schema.RollbackWorkflowRequest, _ string) (schema.WorkflowPolicyResponse, error) {
	return m.policy, nil
}
func (m *ag19MockWorkflowRepo) ListAudits(_ context.Context, _ string, _ int) (schema.WorkflowAuditsResponse, error) {
	return schema.WorkflowAuditsResponse{}, nil
}
func (m *ag19MockWorkflowRepo) LatestAuditID(_ context.Context) (int64, error) {
	return 0, nil
}

type ag19MockSemanticsRepo struct {
	resp schema.ModeSemanticsResponse
	err  error
}

func (m *ag19MockSemanticsRepo) Get(_ context.Context) (schema.ModeSemanticsResponse, error) {
	if m.err != nil {
		return schema.ModeSemanticsResponse{}, m.err
	}
	return m.resp, nil
}
func (m *ag19MockSemanticsRepo) Save(_ context.Context, _ schema.UpdateModeSemanticsRequest, _ string) (schema.ModeSemanticsResponse, error) {
	return m.resp, nil
}
func (m *ag19MockSemanticsRepo) ApplyPreset(_ context.Context, _ schema.ApplyModeSemanticsPresetRequest, _ string) (schema.ModeSemanticsResponse, error) {
	return m.resp, nil
}
func (m *ag19MockSemanticsRepo) ResetToYAML(_ context.Context) (schema.ModeSemanticsResponse, error) {
	return m.resp, nil
}
func (m *ag19MockSemanticsRepo) ImportFromYAML(_ context.Context, _ schema.ImportModeSemanticsYAMLRequest, _ string) (schema.ModeSemanticsResponse, error) {
	return m.resp, nil
}
func (m *ag19MockSemanticsRepo) ExportYAML(_ context.Context) (schema.ModeSemanticsExportResponse, error) {
	return schema.ModeSemanticsExportResponse{}, nil
}
func (m *ag19MockSemanticsRepo) Preview(_ context.Context, _ string) (schema.ModeSemanticsPreviewResponse, error) {
	return schema.ModeSemanticsPreviewResponse{}, nil
}
func (m *ag19MockSemanticsRepo) ListRevisions(_ context.Context, _ int) (schema.ModeSemanticsRevisionsResponse, error) {
	return schema.ModeSemanticsRevisionsResponse{}, nil
}
func (m *ag19MockSemanticsRepo) Rollback(_ context.Context, _ schema.RollbackModeSemanticsRequest, _ string) (schema.ModeSemanticsResponse, error) {
	return m.resp, nil
}

func newAG19Service(repos contract.VaultRepos) contract.ThreadService {
	if repos.Sessions == nil {
		repos.Sessions = &ag19MockSessionRepo{}
	}
	if repos.Files == nil {
		repos.Files = &mockFileReader{}
	}
	if repos.Git == nil {
		repos.Git = &mockGitInspector{}
	}
	return service.NewThreadServiceWithRepos("/ws", repos, &spyEventBroker{})
}

func findStage(t *testing.T, p *schema.ThreadPipelineSummary, mode string) schema.PipelineStageNode {
	t.Helper()
	if p == nil {
		t.Fatalf("pipeline is nil while looking for stage %q", mode)
	}
	// AG-21: return the latest chronological step matching mode
	for i := len(p.Stages) - 1; i >= 0; i-- {
		if p.Stages[i].Mode == mode {
			return p.Stages[i]
		}
	}
	t.Fatalf("stage %q not found in pipeline stages: %+v", mode, p.Stages)
	return schema.PipelineStageNode{}
}

func findGuardrail(checks []schema.StageGuardrailCheck, category string) (schema.StageGuardrailCheck, bool) {
	for _, c := range checks {
		if c.Category == category {
			return c, true
		}
	}
	return schema.StageGuardrailCheck{}, false
}

// =============================================================================
// 1. Stage State Priority (blocked > invalidated > paused > running > passed > idle)
// =============================================================================

func TestAG19_PipelineStatePriority_AllLevels(t *testing.T) {
	now := time.Now().UTC()
	hRepo := &ag19MockHandoffRepo{
		mockHandoffRepo: mockHandoffRepo{
			messages: []schema.Message{
				{
					ID: "m1", RootID: "r-prio", Type: "task", Status: "sent",
					From:    schema.NodeRef{Mode: "plan", SessionID: "s-plan"},
					To:      schema.NodeRef{Mode: "dev", SessionID: "s-dev"},
					Summary: "Plan task", CreatedAt: now.Add(-6 * time.Minute), UpdatedAt: now.Add(-6 * time.Minute),
				},
				{
					ID: "m2", RootID: "r-prio", ParentID: "m1", Type: "verify", Status: "sent",
					From:    schema.NodeRef{Mode: "dev", SessionID: "s-dev"},
					To:      schema.NodeRef{Mode: "test", SessionID: "s-test"},
					Summary: "Dev verify", CreatedAt: now.Add(-5 * time.Minute), UpdatedAt: now.Add(-5 * time.Minute),
				},
				{
					ID: "m3", RootID: "r-prio", ParentID: "m2", Type: "review", Status: "sent",
					From:    schema.NodeRef{Mode: "review", SessionID: "s-rev"},
					To:      schema.NodeRef{Mode: "qa", SessionID: "s-qa"},
					Summary: "Review to QA", CreatedAt: now.Add(-4 * time.Minute), UpdatedAt: now.Add(-4 * time.Minute),
				},
				{
					ID: "m4", RootID: "r-prio", ParentID: "m3", Type: "task", Status: "sent",
					From:    schema.NodeRef{Mode: "qa", SessionID: "s-qa"},
					To:      schema.NodeRef{Mode: "review", SessionID: "s-rev"},
					Summary: "QA done", CreatedAt: now.Add(-3 * time.Minute), UpdatedAt: now.Add(-3 * time.Minute),
				},
				{
					ID: "m5", RootID: "r-prio", ParentID: "m4", Type: "verify", Status: "pending_approval",
					From:    schema.NodeRef{Mode: "dev", SessionID: "s-dev"},
					To:      schema.NodeRef{Mode: "test", SessionID: "s-test"},
					Summary: "Re-verify test", CreatedAt: now.Add(-2 * time.Minute), UpdatedAt: now.Add(-2 * time.Minute),
				},
				{
					ID: "m6", RootID: "r-prio", ParentID: "m5", Type: "review", Status: "pending_approval",
					From:    schema.NodeRef{Mode: "test", SessionID: "s-test"},
					To:      schema.NodeRef{Mode: "review", SessionID: "s-rev"},
					Summary: "Review pending", CreatedAt: now.Add(-1 * time.Minute), UpdatedAt: now.Add(-1 * time.Minute),
				},
			},
		},
	}

	sRepo := &ag19MockSessionRepo{
		mockSessionRepo: mockSessionRepo{
			sessions: []schema.SessionView{
				{
					ID: "s-dev", Mode: "DEV", State: schema.SessionStateBlocked,
					ActivityState: schema.ActivityStateWorking, CurrentTool: "edit_file",
					ActiveRootID: "r-prio", Paused: true, ViolationCount: 2, UpdatedAt: now,
				},
				{
					ID: "s-test", Mode: "TEST", State: schema.SessionStateActive,
					ActivityState: schema.ActivityStateWorking, CurrentTool: "run_command",
					ActiveRootID: "r-prio", UpdatedAt: now,
				},
				{
					ID: "s-rev", Mode: "REVIEW", State: schema.SessionStateActive,
					ActivityState: schema.ActivityStateWorking, CurrentTool: "read_file",
					ActiveRootID: "r-prio", UpdatedAt: now,
				},
				{
					ID: "s-qa", Mode: "QA", State: schema.SessionStateActive,
					ActivityState: schema.ActivityStateWorking, CurrentTool: "run_command",
					ActiveRootID: "r-prio", UpdatedAt: now,
				},
			},
		},
	}

	wfRepo := &ag19MockWorkflowRepo{
		gates: map[string]*schema.ThreadGateStatusResponse{
			"r-prio": {
				Enabled: true, Source: "db", Version: 1,
				Gates: []schema.WorkflowGateStatusView{
					{Name: "dev-gate", From: "dev", Applicable: true, Satisfied: false, Invalidated: true},
					{Name: "test-verify", From: "test", Applicable: true, Satisfied: false, Invalidated: true},
				},
			},
		},
	}

	svc := newAG19Service(contract.VaultRepos{
		Handoffs: hRepo, Sessions: sRepo, Workflow: wfRepo, Policies: &mockPolicyRepo{},
	})

	detail, err := svc.GetThread(context.Background(), "r-prio")
	if err != nil {
		t.Fatalf("GetThread failed: %v", err)
	}
	p := detail.Pipeline

	// AG-21: chronological step trail without unexecuted idle slots; live session binds only to current step.
	if p.TotalSteps != len(p.Stages) || len(p.Stages) == 0 {
		t.Fatalf("unexpected total_steps/stages: total=%d len=%d", p.TotalSteps, len(p.Stages))
	}
	for i, st := range p.Stages {
		if st.StepIndex != i+1 || st.StepID == "" {
			t.Errorf("step[%d] missing chronological index/id: %+v", i, st)
		}
		if st.State == schema.PipelineStageIdle {
			t.Errorf("AG-21 must not emit unexecuted idle slot: %+v", st)
		}
		if st.Mode == "human" {
			t.Errorf("AG-21 must not emit unexecuted human slot: %+v", st)
		}
		wantCurrent := i == len(p.Stages)-1
		if st.IsCurrent != wantCurrent {
			t.Errorf("step[%d] IsCurrent want %v, got %v", i, wantCurrent, st.IsCurrent)
		}
	}
	// Latest step is review receiving m6 (pending_approval) -> paused
	last := p.Stages[len(p.Stages)-1]
	if last.Mode != "review" || last.State != schema.PipelineStagePaused {
		t.Errorf("latest step want review/paused, got %+v", last)
	}
	if p.AttentionLevel != schema.AttentionWait {
		t.Errorf("want AttentionWait for pending review/test steps, got %+v", p)
	}
}

// =============================================================================
// 2. Intermediate Pending Approval vs Human Final Report & Escalation Lifecycle
// =============================================================================

func TestAG19_IntermediatePending_PausesReceiverNotHuman(t *testing.T) {
	now := time.Now().UTC()
	svc := newAG19Service(contract.VaultRepos{
		Handoffs: &ag19MockHandoffRepo{
			mockHandoffRepo: mockHandoffRepo{
				messages: []schema.Message{
					{
						ID: "m1", RootID: "r-mid", Type: "task", Status: "pending_approval",
						From: schema.NodeRef{Mode: "PLAN"}, To: schema.NodeRef{Mode: "Dev"},
						Summary: "Delegate to DEV", CreatedAt: now, UpdatedAt: now,
					},
				},
			},
		},
	})

	list, err := svc.ListThreads(context.Background(), schema.ThreadFilter{Box: "open"})
	if err != nil || len(list.Threads) != 1 {
		t.Fatalf("ListThreads: err=%v len=%d", err, len(list.Threads))
	}
	p := list.Threads[0].Pipeline
	if len(p.Stages) != 2 || p.TotalSteps != 2 {
		t.Fatalf("AG-21 want 2 steps [plan, dev], got total=%d stages=%+v", p.TotalSteps, p.Stages)
	}
	if st := findStage(t, p, "plan"); st.State != schema.PipelineStagePassed {
		t.Errorf("plan want passed, got %s", st.State)
	}
	if st := findStage(t, p, "dev"); st.State != schema.PipelineStagePaused {
		t.Errorf("dev want paused, got %s", st.State)
	}
	for _, st := range p.Stages {
		if st.Mode == "human" {
			t.Errorf("AG-21 must not synthesize unexecuted human stage for intermediate pending approval")
		}
	}
	if p.FocusStage != "dev" || p.FocusStepID != "step-2" || p.AttentionLevel != schema.AttentionWait || p.HasEscalation {
		t.Errorf("unexpected intermediate pipeline summary: %+v", p)
	}
}

func TestAG19_EscalationLifecycle_PendingVsResolved(t *testing.T) {
	now := time.Now().UTC()
	ctx := context.Background()

	// Resolved past escalation followed by normal final report -> HasEscalation=false, human=paused
	svcResolved := newAG19Service(contract.VaultRepos{
		Handoffs: &ag19MockHandoffRepo{
			mockHandoffRepo: mockHandoffRepo{
				messages: []schema.Message{
					{
						ID: "m1", RootID: "r-esc-resolved", Type: "review", Status: "sent",
						From: schema.NodeRef{Mode: "dev"}, To: schema.NodeRef{Mode: "human"},
						Details: &schema.MessageDetails{Escalation: true},
						Summary: "Past escalation", CreatedAt: now.Add(-10 * time.Minute), UpdatedAt: now.Add(-9 * time.Minute),
					},
					{
						ID: "m2", RootID: "r-esc-resolved", ParentID: "m1", Type: "review", Status: "pending_approval",
						From: schema.NodeRef{Mode: "plan"}, To: schema.NodeRef{Mode: "human"},
						Summary: "Normal final report", CreatedAt: now.Add(-1 * time.Minute), UpdatedAt: now.Add(-1 * time.Minute),
					},
				},
			},
		},
	})
	detResolved, err := svcResolved.GetThread(ctx, "r-esc-resolved")
	if err != nil {
		t.Fatalf("GetThread failed: %v", err)
	}
	if detResolved.Pipeline.HasEscalation || detResolved.Pipeline.AttentionLevel != schema.AttentionWait {
		t.Errorf("resolved past escalation leaked into normal final report: %+v", detResolved.Pipeline)
	}
	if st := findStage(t, detResolved.Pipeline, "human"); st.State != schema.PipelineStagePaused {
		t.Errorf("human want paused, got %s", st.State)
	}

	// Live pending escalation -> HasEscalation=true, AttentionBlocked, human=blocked
	svcLive := newAG19Service(contract.VaultRepos{
		Handoffs: &ag19MockHandoffRepo{
			mockHandoffRepo: mockHandoffRepo{
				messages: []schema.Message{
					{
						ID: "m1", RootID: "r-esc-live", Type: "review", Status: "pending_approval",
						From: schema.NodeRef{Mode: "dev"}, To: schema.NodeRef{Mode: "human"},
						Details: &schema.MessageDetails{Escalation: true},
						Summary: "Need human decision", CreatedAt: now, UpdatedAt: now,
					},
				},
			},
		},
	})
	detLive, err := svcLive.GetThread(ctx, "r-esc-live")
	if err != nil {
		t.Fatalf("GetThread failed: %v", err)
	}
	if !detLive.Pipeline.HasEscalation || detLive.Pipeline.AttentionLevel != schema.AttentionBlocked || detLive.Pipeline.FocusStage != "human" {
		t.Errorf("pending escalation summary unexpected: %+v", detLive.Pipeline)
	}
	if st := findStage(t, detLive.Pipeline, "human"); st.State != schema.PipelineStageBlocked {
		t.Errorf("human want blocked, got %s", st.State)
	}
}

// =============================================================================
// 3. Closed Thread & Rejected Stage Recovery Edge Cases
// =============================================================================

func TestAG19_ClosedThread_SuppressesLiveSessionBlockedPausedAndEscalation(t *testing.T) {
	now := time.Now().UTC()
	closedAt := now.Add(-1 * time.Minute)
	hRepo := &ag19MockHandoffRepo{
		mockHandoffRepo: mockHandoffRepo{
			messages: []schema.Message{
				{
					ID: "m1", RootID: "r-closed", Type: "task", Status: "sent",
					From: schema.NodeRef{Mode: "plan", SessionID: "s-plan"}, To: schema.NodeRef{Mode: "dev", SessionID: "s-dev"},
					Summary: "Plan", CreatedAt: now.Add(-10 * time.Minute), UpdatedAt: now.Add(-10 * time.Minute),
				},
				{
					ID: "m2", RootID: "r-closed", ParentID: "m1", Type: "verify", Status: "rejected",
					From: schema.NodeRef{Mode: "dev", SessionID: "s-dev"}, To: schema.NodeRef{Mode: "test"},
					Summary: "Rejected dev", CreatedAt: now.Add(-8 * time.Minute), UpdatedAt: now.Add(-8 * time.Minute),
				},
				{
					ID: "m3", RootID: "r-closed", ParentID: "m2", Type: "review", Status: "pending_approval",
					From: schema.NodeRef{Mode: "plan", SessionID: "s-plan"}, To: schema.NodeRef{Mode: "human"},
					Details:   &schema.MessageDetails{Escalation: true},
					Summary:   "Leftover pending escalation on closed thread",
					CreatedAt: now.Add(-5 * time.Minute), UpdatedAt: now.Add(-5 * time.Minute),
				},
			},
			threadStates: map[string]schema.ThreadStateResponse{
				"r-closed": {RootID: "r-closed", Status: "closed", ClosedBy: "human", ClosedAt: &closedAt, UpdatedAt: closedAt},
			},
		},
	}
	sRepo := &ag19MockSessionRepo{
		mockSessionRepo: mockSessionRepo{
			sessions: []schema.SessionView{
				{
					ID: "s-dev", Mode: "DEV", State: schema.SessionStateBlocked,
					ActivityState: schema.ActivityStateWorking, CurrentTool: "edit_file",
					ActiveRootID: "r-closed", Paused: true, ViolationCount: 4, UpdatedAt: now,
				},
			},
		},
	}
	pRepo := &mockPolicyRepo{
		snap: contract.PolicySnapshot{
			Source: "guard-policy.yaml",
			Rules:  []schema.PolicyRuleView{{Name: "dev-rule", Mode: "DEV", Type: "write"}},
		},
	}

	svc := newAG19Service(contract.VaultRepos{Handoffs: hRepo, Sessions: sRepo, Policies: pRepo})
	detail, err := svc.GetThread(context.Background(), "r-closed")
	if err != nil {
		t.Fatalf("GetThread(r-closed) failed: %v", err)
	}
	p := detail.Pipeline
	if p.AttentionLevel != schema.AttentionNone || p.TotalDenyCount != 0 {
		t.Errorf("closed thread leaked attention/deny: %+v", p)
	}
	// DEF-1: closed thread MUST also clear HasEscalation!
	if p.HasEscalation {
		t.Errorf("DEF-1 BUG: closed thread must have HasEscalation=false, got true")
	}
	for _, st := range p.Stages {
		if st.State == schema.PipelineStageBlocked || st.State == schema.PipelineStagePaused || st.State == schema.PipelineStageRunning {
			t.Errorf("closed thread stage %q has live/attention state %q", st.Mode, st.State)
		}
		if st.ActiveTool != "" || st.DenyCount != 0 {
			t.Errorf("closed thread stage %q leaked live session binding", st.Mode)
		}
	}
	devStage := findStage(t, p, "dev")
	if polCheck, ok := findGuardrail(devStage.Guardrails, "policy"); ok && polCheck.Status != schema.GuardrailCheckUnobserved {
		t.Errorf("closed thread DEV policy guardrail must be unobserved, got %q", polCheck.Status)
	}
}

func TestAG19_RejectedStage_RecoveryVsStuck(t *testing.T) {
	now := time.Now().UTC()
	ctx := context.Background()

	// Recovered: PLAN sends m3 to DEV after DEV's m2 was rejected
	svcRecovered := newAG19Service(contract.VaultRepos{
		Handoffs: &ag19MockHandoffRepo{
			mockHandoffRepo: mockHandoffRepo{
				messages: []schema.Message{
					{ID: "m1", RootID: "r-rej", Type: "task", Status: "sent", From: schema.NodeRef{Mode: "plan"}, To: schema.NodeRef{Mode: "dev"}, Summary: "Task", CreatedAt: now.Add(-10 * time.Minute), UpdatedAt: now.Add(-10 * time.Minute)},
					{ID: "m2", RootID: "r-rej", ParentID: "m1", Type: "verify", Status: "rejected", From: schema.NodeRef{Mode: "dev"}, To: schema.NodeRef{Mode: "test"}, Summary: "Rejected", RejectReason: "missing", CreatedAt: now.Add(-5 * time.Minute), UpdatedAt: now.Add(-5 * time.Minute)},
					{ID: "m3", RootID: "r-rej", ParentID: "m2", Type: "fix", Status: "sent", From: schema.NodeRef{Mode: "plan"}, To: schema.NodeRef{Mode: "dev"}, Summary: "Retry", CreatedAt: now.Add(-1 * time.Minute), UpdatedAt: now.Add(-1 * time.Minute)},
				},
			},
		},
	})
	detRec, err := svcRecovered.GetThread(ctx, "r-rej")
	if err != nil {
		t.Fatalf("GetThread(r-rej) failed: %v", err)
	}
	if st := findStage(t, detRec.Pipeline, "dev"); st.State != schema.PipelineStageRunning {
		t.Errorf("recovered DEV stage want running, got %s", st.State)
	}
	if detRec.Pipeline.AttentionLevel == schema.AttentionBlocked {
		t.Errorf("recovered thread must not remain AttentionBlocked")
	}

	// Unrecovered: DEV's m2 rejected is latest message
	svcStuck := newAG19Service(contract.VaultRepos{
		Handoffs: &ag19MockHandoffRepo{
			mockHandoffRepo: mockHandoffRepo{
				messages: []schema.Message{
					{ID: "m1", RootID: "r-stuck", Type: "task", Status: "sent", From: schema.NodeRef{Mode: "plan"}, To: schema.NodeRef{Mode: "dev"}, Summary: "Task", CreatedAt: now.Add(-5 * time.Minute), UpdatedAt: now.Add(-5 * time.Minute)},
					{ID: "m2", RootID: "r-stuck", ParentID: "m1", Type: "verify", Status: "rejected", From: schema.NodeRef{Mode: "dev"}, To: schema.NodeRef{Mode: "test"}, Summary: "Rejected", RejectReason: "broken", CreatedAt: now.Add(-1 * time.Minute), UpdatedAt: now.Add(-1 * time.Minute)},
				},
			},
		},
	})
	detStuck, err := svcStuck.GetThread(ctx, "r-stuck")
	if err != nil {
		t.Fatalf("GetThread(r-stuck) failed: %v", err)
	}
	if st := findStage(t, detStuck.Pipeline, "dev"); st.State != schema.PipelineStageBlocked {
		t.Errorf("unrecovered rejected DEV want blocked, got %s", st.State)
	}
	if detStuck.Pipeline.AttentionLevel != schema.AttentionBlocked {
		t.Errorf("unrecovered rejected thread want AttentionBlocked, got %s", detStuck.Pipeline.AttentionLevel)
	}
}

// =============================================================================
// 4. ListThreads Lightweight vs GetThread Detailed, Unobserved, AttemptCount, SensitiveBoundary
// =============================================================================

func buildAG19DetailFixtures(now time.Time) contract.VaultRepos {
	hRepo := &ag19MockHandoffRepo{
		mockHandoffRepo: mockHandoffRepo{
			messages: []schema.Message{
				{
					ID: "m1", RootID: "r-detail", Type: "task", Status: "sent", BoardPath: ".guard/board/r-detail.md",
					From: schema.NodeRef{Mode: "plan", SessionID: "s-plan-dead"}, To: schema.NodeRef{Mode: "dev", SessionID: "s-dev-switched"},
					Summary: "Plan spec", References: []string{"doc/task/28_ag19_hotl_pipeline_ui_plan.md"},
					Targets: []string{"internal/adapters/web/internal/service/**"}, ApproveComment: "Follow contract strictly",
					History:   []schema.StatusTransition{{From: "pending_approval", To: "sent", Actor: "human", Timestamp: now.Add(-20 * time.Minute)}},
					CreatedAt: now.Add(-25 * time.Minute), UpdatedAt: now.Add(-20 * time.Minute),
				},
				{
					ID: "m2", RootID: "r-detail", ParentID: "m1", Type: "verify", Status: "sent", BoardPath: ".guard/board/r-detail.md",
					From: schema.NodeRef{Mode: "dev", SessionID: "s-dev-switched"}, To: schema.NodeRef{Mode: "test", SessionID: "s-test-live"},
					Summary: "Dev attempt 1", CreatedAt: now.Add(-16 * time.Minute), UpdatedAt: now.Add(-15 * time.Minute),
				},
				{
					ID: "m3", RootID: "r-detail", ParentID: "m2", Type: "fix", Status: "sent", BoardPath: ".guard/board/r-detail.md",
					From: schema.NodeRef{Mode: "test", SessionID: "s-test-live"}, To: schema.NodeRef{Mode: "dev", SessionID: "s-dev-switched"},
					Summary: "Test found edge case", CreatedAt: now.Add(-10 * time.Minute), UpdatedAt: now.Add(-10 * time.Minute),
				},
				{
					ID: "m4", RootID: "r-detail", ParentID: "m3", Type: "verify", Status: "sent", BoardPath: ".guard/board/r-detail.md",
					From: schema.NodeRef{Mode: "dev", SessionID: "s-dev-switched"}, To: schema.NodeRef{Mode: "test", SessionID: "s-test-live"},
					Summary: "Dev attempt 2 fixed", Targets: []string{"web/src/styles/tokens.css"},
					History:   []schema.StatusTransition{{From: "pending_approval", To: "sent", Actor: "auto", Timestamp: now.Add(-5 * time.Minute)}},
					CreatedAt: now.Add(-6 * time.Minute), UpdatedAt: now.Add(-5 * time.Minute),
				},
				{
					ID: "other-m1", RootID: "r-other", Type: "task", Status: "sent",
					From: schema.NodeRef{Mode: "plan"}, To: schema.NodeRef{Mode: "dev", SessionID: "s-dev-switched"},
					Summary: "Other thread", CreatedAt: now.Add(-2 * time.Minute), UpdatedAt: now.Add(-2 * time.Minute),
				},
			},
		},
	}
	sRepo := &ag19MockSessionRepo{
		mockSessionRepo: mockSessionRepo{
			sessions: []schema.SessionView{
				{ID: "s-dev-switched", Mode: "DEV", State: schema.SessionStateBlocked, ActiveHandoffID: "other-m1", ViolationCount: 5, UpdatedAt: now},
				{
					ID: "s-test-live", Mode: "TEST", State: schema.SessionStateActive,
					ActivityState: schema.ActivityStateWorking, CurrentTool: "run_command",
					ActiveRootID: "r-detail", ViolationCount: 0, UpdatedAt: now,
					Events: []schema.SessionEvent{{Timestamp: now, Decision: "allow", Tool: "run_command", Target: "go test ./..."}},
				},
			},
		},
	}
	return contract.VaultRepos{
		Handoffs: hRepo,
		Sessions: sRepo,
		Policies: &mockPolicyRepo{
			snap: contract.PolicySnapshot{
				Source: "guard-policy.yaml",
				Rules: []schema.PolicyRuleView{
					{Name: "plan-no-write", Mode: "PLAN", Type: "write"},
					{Name: "dev-no-tests", Mode: "DEV", Type: "write"},
					{Name: "test-read-only", Mode: "TEST", Type: "read"},
				},
			},
		},
		Semantics: &ag19MockSemanticsRepo{
			resp: schema.ModeSemanticsResponse{
				Source: "db",
				Effective: schema.ModeSemanticsPolicyView{
					Modes: map[string]schema.ModeSemanticSpecView{
						"dev": {Title: "구현 담당자", Role: "Implement features", ExitCriteria: []string{"make lint-frontend 통과"}},
					},
				},
			},
		},
		Git: &mockGitInspector{
			stat: schema.GitDiffStat{
				Available: true,
				Summary:   "3 files changed",
				Files: []string{
					"internal/adapters/web/contract/schema/thread.go",
					"guard-policy.yaml",
					"internal/adapters/web/internal/service/pipeline_builder.go",
				},
			},
		},
	}
}

func TestAG19_ListThreads_OmitsDetailFields(t *testing.T) {
	svc := newAG19Service(buildAG19DetailFixtures(time.Now().UTC()))
	listResp, err := svc.ListThreads(context.Background(), schema.ThreadFilter{Box: "open"})
	if err != nil {
		t.Fatalf("ListThreads failed: %v", err)
	}
	for _, th := range listResp.Threads {
		for _, st := range th.Pipeline.Stages {
			if len(st.Guardrails) != 0 || st.Artifact != nil {
				t.Errorf("ListThreads(%s/%s) leaked detail fields", th.RootID, st.Mode)
			}
		}
	}
}

func assertPolicyGuardrailStatus(t *testing.T, st schema.PipelineStageNode, want schema.GuardrailCheckStatus) {
	t.Helper()
	pol, ok := findGuardrail(st.Guardrails, "policy")
	if !ok || pol.Status != want {
		t.Errorf("%s policy guardrail want %q, got ok=%v check=%+v", st.Mode, want, ok, pol)
	}
}

func TestAG19_GetThread_GuardrailsArtifactsAndSensitiveBoundary(t *testing.T) {
	svc := newAG19Service(buildAG19DetailFixtures(time.Now().UTC()))
	detail, err := svc.GetThread(context.Background(), "r-detail")
	if err != nil {
		t.Fatalf("GetThread failed: %v", err)
	}
	p := detail.Pipeline

	devSt := findStage(t, p, "dev")
	if devSt.DenyCount != 0 || p.TotalDenyCount != 0 {
		t.Errorf("switched session bled DenyCount into r-detail: dev=%d total=%d", devSt.DenyCount, p.TotalDenyCount)
	}
	assertPolicyGuardrailStatus(t, devSt, schema.GuardrailCheckUnobserved)
	// AG-21: each step binds 1:1 to its own message (m4 on latest dev step #4)
	if devSt.Artifact == nil || devSt.Artifact.MessageID != "m4" || devSt.Artifact.Direction != "outgoing" {
		t.Errorf("DEV artifact want m4 outgoing, got %+v", devSt.Artifact)
	}
	if semCheck, ok := findGuardrail(devSt.Guardrails, "mode_semantics"); !ok || semCheck.Kind != schema.GuardrailSemantic {
		t.Errorf("DEV missing semantic mode_semantics check")
	}

	planSt := findStage(t, p, "plan")
	assertPolicyGuardrailStatus(t, planSt, schema.GuardrailCheckUnobserved)
	if planSt.Artifact == nil || planSt.Artifact.ApproveComment != "Follow contract strictly" {
		t.Errorf("PLAN artifact unexpected: %+v", planSt.Artifact)
	}

	// Latest test step (#5, is_current=true) binds live session -> applied; earlier test step (#3) is past -> unobserved
	assertPolicyGuardrailStatus(t, findStage(t, p, "test"), schema.GuardrailCheckApplied)

	if sb := detail.SensitiveBoundary; sb == nil || sb.TouchedFilesCount != 3 || len(sb.BoundaryTags) < 3 {
		t.Errorf("SensitiveBoundary expected 3 files & contract/policy/tokens tags, got %+v", sb)
	}
}

// =============================================================================
// 5. Open Box Sorting & Error Propagation
// =============================================================================

func TestAG19_ListThreads_OpenSortingAndErrorPropagation(t *testing.T) {
	now := time.Now().UTC()
	ctx := context.Background()

	// Sorting: blocked > wait > none, tie-break UpdatedAt DESC
	sortSvc := newAG19Service(contract.VaultRepos{
		Handoffs: &ag19MockHandoffRepo{
			mockHandoffRepo: mockHandoffRepo{
				messages: []schema.Message{
					{ID: "mA", RootID: "r-none-new", Type: "task", Status: "sent", From: schema.NodeRef{Mode: "plan"}, To: schema.NodeRef{Mode: "dev"}, Summary: "A", CreatedAt: now.Add(30 * time.Minute), UpdatedAt: now.Add(30 * time.Minute)},
					{ID: "mB", RootID: "r-wait-old", Type: "task", Status: "pending_approval", From: schema.NodeRef{Mode: "plan"}, To: schema.NodeRef{Mode: "dev"}, Summary: "B", CreatedAt: now.Add(10 * time.Minute), UpdatedAt: now.Add(10 * time.Minute)},
					{ID: "mC", RootID: "r-blocked-old", Type: "verify", Status: "rejected", From: schema.NodeRef{Mode: "dev"}, To: schema.NodeRef{Mode: "test"}, Summary: "C", CreatedAt: now.Add(1 * time.Minute), UpdatedAt: now.Add(1 * time.Minute)},
					{ID: "mD", RootID: "r-wait-new", Type: "review", Status: "pending_approval", From: schema.NodeRef{Mode: "plan"}, To: schema.NodeRef{Mode: "human"}, Summary: "D", CreatedAt: now.Add(20 * time.Minute), UpdatedAt: now.Add(20 * time.Minute)},
					{ID: "mE", RootID: "r-blocked-new", Type: "review", Status: "pending_approval", From: schema.NodeRef{Mode: "dev"}, To: schema.NodeRef{Mode: "human"}, Details: &schema.MessageDetails{Escalation: true}, Summary: "E", CreatedAt: now.Add(5 * time.Minute), UpdatedAt: now.Add(5 * time.Minute)},
				},
			},
		},
	})
	resp, err := sortSvc.ListThreads(ctx, schema.ThreadFilter{Box: "open"})
	if err != nil {
		t.Fatalf("ListThreads failed: %v", err)
	}
	got := make([]string, len(resp.Threads))
	for i, th := range resp.Threads {
		got[i] = th.RootID
	}
	want := []string{"r-blocked-new", "r-blocked-old", "r-wait-new", "r-wait-old", "r-none-new"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("open sort order mismatch:\nwant: %v\ngot:  %v", want, got)
	}

	// Error propagation: sessions.ListActive & buildSessionMsgRootMap
	sessErr := errors.New("session store unavailable")
	dbErr := errors.New("sqlite locked")
	hRepo := &ag19MockHandoffRepo{
		mockHandoffRepo: mockHandoffRepo{
			messages: []schema.Message{
				{ID: "m1", RootID: "r1", Type: "task", Status: "sent", From: schema.NodeRef{Mode: "plan"}, To: schema.NodeRef{Mode: "dev"}, Summary: "s", CreatedAt: now, UpdatedAt: now},
			},
		},
		getErrByID: map[string]error{"deleted-msg": contract.ErrNotFound, "corrupt-msg": dbErr},
	}

	if _, err := newAG19Service(contract.VaultRepos{Handoffs: hRepo, Sessions: &ag19MockSessionRepo{listErr: sessErr}}).ListThreads(ctx, schema.ThreadFilter{Box: "open"}); !errors.Is(err, sessErr) {
		t.Errorf("ListThreads swallowed sessions.ListActive error: got %v", err)
	}
	if _, err := newAG19Service(contract.VaultRepos{
		Handoffs: hRepo,
		Sessions: &ag19MockSessionRepo{mockSessionRepo: mockSessionRepo{sessions: []schema.SessionView{{ID: "s1", Mode: "DEV", ActiveHandoffID: "deleted-msg", UpdatedAt: now}}}},
	}).GetThread(ctx, "r1"); err != nil {
		t.Errorf("ErrNotFound in buildSessionMsgRootMap must be ignored, got %v", err)
	}
	if _, err := newAG19Service(contract.VaultRepos{
		Handoffs: hRepo,
		Sessions: &ag19MockSessionRepo{mockSessionRepo: mockSessionRepo{sessions: []schema.SessionView{{ID: "s1", Mode: "DEV", ActiveHandoffID: "corrupt-msg", UpdatedAt: now}}}},
	}).GetThread(ctx, "r1"); !errors.Is(err, dbErr) {
		t.Errorf("GetThread swallowed non-NotFound handoffs.Get error: got %v", err)
	}
}

// =============================================================================
// 6. Adversarial QA Defect Probes (DEF-2, DEF-3, DEF-4, Custom Modes & False-Positive Paths)
// =============================================================================

func TestAG19_Adversarial_NonApplicableGateNotReportedFulfilled(t *testing.T) {
	now := time.Now().UTC()
	svc := newAG19Service(contract.VaultRepos{
		Handoffs: &ag19MockHandoffRepo{
			mockHandoffRepo: mockHandoffRepo{
				messages: []schema.Message{
					{ID: "m1", RootID: "r-doc", Type: "review", Status: "sent", From: schema.NodeRef{Mode: "plan"}, To: schema.NodeRef{Mode: "review"}, Summary: "Doc-only review", CreatedAt: now, UpdatedAt: now},
				},
			},
		},
		Workflow: &ag19MockWorkflowRepo{
			gates: map[string]*schema.ThreadGateStatusResponse{
				"r-doc": {
					Enabled: true, Source: "db", Version: 1,
					Gates: []schema.WorkflowGateStatusView{
						{Name: "test-verify", From: "test", Applicable: false, Satisfied: true, Invalidated: false},
					},
				},
			},
		},
	})

	detail, err := svc.GetThread(context.Background(), "r-doc")
	if err != nil {
		t.Fatalf("GetThread failed: %v", err)
	}
	// AG-21: unexecuted test stage must not appear at all, and no stage may falsely report non-applicable gate as fulfilled
	for _, st := range detail.Pipeline.Stages {
		if st.Mode == "test" {
			t.Errorf("unexecuted test stage should not exist in AG-21 trail: %+v", detail.Pipeline.Stages)
		}
		if wg, ok := findGuardrail(st.Guardrails, "workflow_gate"); ok {
			if wg.Status == schema.GuardrailCheckApplied && strings.Contains(wg.Detail, "충족") {
				t.Errorf("DEF-3 BUG (False Certainty): non-applicable gate falsely reported as %q: %q", wg.Status, wg.Detail)
			}
		}
	}
}

func TestAG19_Adversarial_PendingToAllAndSessionOnlySurfacesWait(t *testing.T) {
	now := time.Now().UTC()
	svc := newAG19Service(contract.VaultRepos{
		Handoffs: &ag19MockHandoffRepo{
			mockHandoffRepo: mockHandoffRepo{
				messages: []schema.Message{
					{ID: "m-all", RootID: "r-pend-all", Type: "task", Status: "pending_approval", From: schema.NodeRef{Mode: "plan"}, To: schema.NodeRef{Mode: "all"}, Summary: "Broadcast pending", CreatedAt: now, UpdatedAt: now},
					{ID: "m-sess", RootID: "r-pend-sess", Type: "task", Status: "pending_approval", From: schema.NodeRef{Mode: "plan"}, To: schema.NodeRef{SessionID: "dev-99"}, Summary: "Session-only pending", CreatedAt: now, UpdatedAt: now},
				},
			},
		},
	})

	list, err := svc.ListThreads(context.Background(), schema.ThreadFilter{Box: "open"})
	if err != nil || len(list.Threads) != 2 {
		t.Fatalf("ListThreads: err=%v len=%d", err, len(list.Threads))
	}
	for _, th := range list.Threads {
		if th.Pipeline == nil || th.Pipeline.AttentionLevel != schema.AttentionWait {
			t.Errorf("DEF-2 BUG: %s has pending_approval=true (to=%+v) but Pipeline.AttentionLevel=%v", th.RootID, th.LatestTo, th.Pipeline)
		}
	}
}

func TestAG19_Adversarial_UnboundSessionPriorDenyDoesNotBlockUnapproved(t *testing.T) {
	now := time.Now().UTC()
	svc := newAG19Service(contract.VaultRepos{
		Handoffs: &ag19MockHandoffRepo{
			mockHandoffRepo: mockHandoffRepo{
				messages: []schema.Message{
					{ID: "m1", RootID: "r-new", Type: "task", Status: "pending_approval", From: schema.NodeRef{Mode: "plan"}, To: schema.NodeRef{Mode: "dev", SessionID: "dev-1"}, Summary: "Brand new pending task", CreatedAt: now, UpdatedAt: now},
				},
			},
		},
		Sessions: &ag19MockSessionRepo{
			mockSessionRepo: mockSessionRepo{
				sessions: []schema.SessionView{
					{ID: "dev-1", Mode: "DEV", State: schema.SessionStateBlocked, ViolationCount: 2, UpdatedAt: now},
				},
			},
		},
	})

	detail, err := svc.GetThread(context.Background(), "r-new")
	if err != nil {
		t.Fatalf("GetThread failed: %v", err)
	}
	devSt := findStage(t, detail.Pipeline, "dev")
	if devSt.State != schema.PipelineStagePaused || devSt.DenyCount != 0 {
		t.Errorf("DEF-4 BUG: unbound session prior ViolationCount=2 bled into unapproved pending thread: state=%s deny=%d reason=%q", devSt.State, devSt.DenyCount, devSt.Reason)
	}
}

func TestAG19_CustomModesWildcardsAndSensitivePathBoundaries(t *testing.T) {
	now := time.Now().UTC()
	svc := newAG19Service(contract.VaultRepos{
		Handoffs: &ag19MockHandoffRepo{
			mockHandoffRepo: mockHandoffRepo{
				messages: []schema.Message{
					{ID: "m1", RootID: "r-wild", Type: "task", Status: "sent", From: schema.NodeRef{Mode: "PLAN"}, To: schema.NodeRef{Mode: "all"}, Summary: "Broadcast", CreatedAt: now.Add(-3 * time.Minute), UpdatedAt: now.Add(-3 * time.Minute)},
					{ID: "m2", RootID: "r-wild", ParentID: "m1", Type: "review", Status: "sent", From: schema.NodeRef{Mode: "SEC"}, To: schema.NodeRef{Mode: "plan"}, Summary: "Sec done", CreatedAt: now.Add(-1 * time.Minute), UpdatedAt: now.Add(-1 * time.Minute)},
				},
			},
		},
		Workflow: &ag19MockWorkflowRepo{
			policy: schema.WorkflowPolicyResponse{
				Source:         "db",
				AvailableModes: []string{"plan", "dev", "test", "review", "QA"},
				Effective: schema.WorkflowPolicyView{
					AllowedTransitions: []schema.WorkflowTransitionRuleView{{From: "*", To: []string{"all", "QA", "human"}}},
				},
			},
		},
		Semantics: &ag19MockSemanticsRepo{
			resp: schema.ModeSemanticsResponse{
				Source: "db",
				Effective: schema.ModeSemanticsPolicyView{
					Modes: map[string]schema.ModeSemanticSpecView{"sec": {Role: "Security"}, "human": {Role: "Reserved"}, "all": {Role: "Wildcard"}},
				},
			},
		},
		Git: &mockGitInspector{
			stat: schema.GitDiffStat{
				Available: true,
				Files:     []string{"internal/foo/my_model.go", "internal/foo/non_contract.go", "README.md"},
			},
		},
	})

	detail, err := svc.GetThread(context.Background(), "r-wild")
	if err != nil {
		t.Fatalf("GetThread(r-wild) failed: %v", err)
	}
	p := detail.Pipeline
	// AG-21: m1 (PLAN -> all) + m2 (SEC -> plan) produces chronological trail [plan, sec, plan];
	// wildcards/all and unexecuted qa/human must NOT be synthesized.
	gotModes := make([]string, len(p.Stages))
	for i, st := range p.Stages {
		if st.Mode == "all" || st.Mode == "*" || st.Mode == "" || st.Mode != strings.ToLower(st.Mode) {
			t.Errorf("invalid stage mode %q in %+v", st.Mode, p.Stages)
		}
		gotModes[i] = st.Mode
	}
	if strings.Join(gotModes, ",") != "plan,sec,plan" {
		t.Errorf("AG-21 chronological trail want [plan,sec,plan], got %v", gotModes)
	}
	if detail.SensitiveBoundary != nil && len(detail.SensitiveBoundary.BoundaryTags) > 0 {
		t.Errorf("false positive SensitiveBoundary on my_model.go / non_contract.go: %+v", detail.SensitiveBoundary)
	}
}

// =============================================================================
// 7. 2nd-Order Edge Cases & Fix Regression Probes
// =============================================================================

func TestAG19_SecondOrder_SessionTargetResolutionAndAllEscalation(t *testing.T) {
	now := time.Now().UTC()
	ctx := context.Background()

	hRepo := &ag19MockHandoffRepo{
		mockHandoffRepo: mockHandoffRepo{
			messages: []schema.Message{
				// 1. Session-only pending targeting active DEV session -> DEV should be paused & FocusStage=dev
				{
					ID: "m-dev-sess", RootID: "r-dev-sess", Type: "task", Status: "pending_approval",
					From: schema.NodeRef{Mode: "plan"}, To: schema.NodeRef{SessionID: "dev-99"},
					Summary: "Target DEV session directly", CreatedAt: now, UpdatedAt: now,
				},
				// 2. Session-only pending targeting active CUSTOM mode session (sec-99, Mode=SEC) not listed in workflow/semantics!
				{
					ID: "m-sec-sess", RootID: "r-sec-sess", Type: "review", Status: "pending_approval",
					From: schema.NodeRef{Mode: "plan"}, To: schema.NodeRef{SessionID: "sec-99"},
					Summary: "Target custom SEC session directly", CreatedAt: now, UpdatedAt: now,
				},
				// 3. To.Mode="all" pending WITH Escalation=true -> must be AttentionBlocked & HasEscalation=true
				{
					ID: "m-all-esc", RootID: "r-all-esc", Type: "review", Status: "pending_approval",
					From: schema.NodeRef{Mode: "dev"}, To: schema.NodeRef{Mode: "all"},
					Details: &schema.MessageDetails{Escalation: true},
					Summary: "Escalation to all", CreatedAt: now, UpdatedAt: now,
				},
			},
		},
	}
	sRepo := &ag19MockSessionRepo{
		mockSessionRepo: mockSessionRepo{
			sessions: []schema.SessionView{
				{ID: "dev-99", Mode: "DEV", State: schema.SessionStateActive, UpdatedAt: now},
				{ID: "sec-99", Mode: "SEC", State: schema.SessionStateActive, UpdatedAt: now},
			},
		},
	}
	svc := newAG19Service(contract.VaultRepos{Handoffs: hRepo, Sessions: sRepo})

	detDev, err := svc.GetThread(ctx, "r-dev-sess")
	if err != nil {
		t.Fatalf("GetThread(r-dev-sess): %v", err)
	}
	if st := findStage(t, detDev.Pipeline, "dev"); st.State != schema.PipelineStagePaused {
		t.Errorf("session-only target dev-99: want dev=paused, got %s", st.State)
	}
	if detDev.Pipeline.FocusStage != "dev" || detDev.Pipeline.AttentionLevel != schema.AttentionWait {
		t.Errorf("session-only target dev-99: want focus=dev & wait, got %+v", detDev.Pipeline)
	}

	detSec, err := svc.GetThread(ctx, "r-sec-sess")
	if err != nil {
		t.Fatalf("GetThread(r-sec-sess): %v", err)
	}
	if detSec.Pipeline.AttentionLevel != schema.AttentionWait {
		t.Errorf("session-only custom mode sec-99: want AttentionWait, got %+v", detSec.Pipeline)
	}
	secFound := false
	for _, st := range detSec.Pipeline.Stages {
		if st.Mode == "sec" {
			secFound = true
			if st.State != schema.PipelineStagePaused {
				t.Errorf("custom stage sec resolved from session: want paused, got %s", st.State)
			}
		}
	}
	if !secFound {
		t.Errorf("DEF-7 PROBE: custom mode 'sec' resolved from To.SessionID=sec-99 was NOT inserted into Pipeline.Stages: %+v", detSec.Pipeline.Stages)
	}

	detAllEsc, err := svc.GetThread(ctx, "r-all-esc")
	if err != nil {
		t.Fatalf("GetThread(r-all-esc): %v", err)
	}
	if detAllEsc.Pipeline.AttentionLevel != schema.AttentionBlocked || !detAllEsc.Pipeline.HasEscalation {
		t.Errorf("To.Mode=all pending escalation: want AttentionBlocked & HasEscalation=true, got %+v", detAllEsc.Pipeline)
	}
}

func TestAG19_SecondOrder_BoundReceiverAndSensitiveDeduplication(t *testing.T) {
	now := time.Now().UTC()
	ctx := context.Background()

	// 1. DEF-4 inverse regression check: bound receiver session (ActiveRootID == rootID) MUST still surface DenyCount & blocked
	hRepo := &ag19MockHandoffRepo{
		mockHandoffRepo: mockHandoffRepo{
			messages: []schema.Message{
				{
					ID: "m1", RootID: "r-bound", Type: "task", Status: "sent",
					From: schema.NodeRef{Mode: "plan"}, To: schema.NodeRef{Mode: "dev", SessionID: "dev-bound"},
					Targets: []string{"guard-policy.yaml", "internal/adapters/web/contract/**", "web/src/styles/tokens.css"},
					Summary: "Sent task", CreatedAt: now.Add(-5 * time.Minute), UpdatedAt: now.Add(-5 * time.Minute),
				},
				{
					ID: "m2", RootID: "r-bound", ParentID: "m1", Type: "verify", Status: "sent",
					From: schema.NodeRef{Mode: "dev", SessionID: "dev-bound"}, To: schema.NodeRef{Mode: "test"},
					Targets: []string{"guard-policy.yaml", "web/src/styles/tokens.css"},
					Summary: "Dup targets", CreatedAt: now.Add(-1 * time.Minute), UpdatedAt: now.Add(-1 * time.Minute),
				},
			},
		},
	}
	sRepo := &ag19MockSessionRepo{
		mockSessionRepo: mockSessionRepo{
			sessions: []schema.SessionView{
				{
					ID: "dev-bound", Mode: "DEV", State: schema.SessionStateBlocked,
					ActiveRootID: "r-bound", ViolationCount: 2, UpdatedAt: now,
				},
			},
		},
	}
	gitInsp := &mockGitInspector{
		stat: schema.GitDiffStat{
			Available: true,
			Files:     []string{"guard-policy.yaml", "./web/src/styles/tokens.css"},
		},
	}

	svc := newAG19Service(contract.VaultRepos{Handoffs: hRepo, Sessions: sRepo, Git: gitInsp})
	det, err := svc.GetThread(ctx, "r-bound")
	if err != nil {
		t.Fatalf("GetThread(r-bound): %v", err)
	}
	// AG-21: DEV already handed off to TEST (m2), so DEV (#2) is a past step and must NOT bleed live session DenyCount;
	// verify live session binding on a current DEV step separately below.
	devPast := findStage(t, det.Pipeline, "dev")
	if devPast.IsCurrent || devPast.DenyCount != 0 {
		t.Errorf("AG-21 past DEV step must not bind live session DenyCount: %+v", devPast)
	}

	// AG-22 DENY demotion: bound active session on CURRENT step (m1 PLAN->DEV only) keeps State=running while preserving audit DenyCount=2
	svcCurrent := newAG19Service(contract.VaultRepos{
		Handoffs: &ag19MockHandoffRepo{mockHandoffRepo: mockHandoffRepo{messages: hRepo.messages[:1]}},
		Sessions: sRepo,
		Git:      gitInsp,
	})
	detCur, err := svcCurrent.GetThread(ctx, "r-bound")
	if err != nil {
		t.Fatalf("GetThread(r-bound current): %v", err)
	}
	devCur := findStage(t, detCur.Pipeline, "dev")
	if !devCur.IsCurrent || devCur.State != schema.PipelineStageRunning || devCur.DenyCount != 2 {
		t.Errorf("bound active session on current step: want DEV running & DenyCount=2 (AG-22 demotion), got %+v", devCur)
	}

	// 2. DEF-5 deduplication check: no duplicate BoundaryTags or duplicate SensitivePaths
	sb := det.SensitiveBoundary
	if sb == nil {
		t.Fatalf("expected non-nil SensitiveBoundary")
	}
	seenTags := map[string]bool{}
	for _, tag := range sb.BoundaryTags {
		if seenTags[tag] {
			t.Errorf("duplicate BoundaryTag %q in %v", tag, sb.BoundaryTags)
		}
		seenTags[tag] = true
	}
	seenPaths := map[string]bool{}
	for _, p := range sb.SensitivePaths {
		norm := strings.TrimPrefix(p, "./")
		if seenPaths[norm] {
			t.Errorf("DEF-8 PROBE: duplicate SensitivePath after ./ normalization: %q in %v", p, sb.SensitivePaths)
		}
		seenPaths[norm] = true
	}
}
