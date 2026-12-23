package service_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"guard/internal/adapters/web/contract"
	"guard/internal/adapters/web/contract/schema"
)

// =============================================================================
// AG-21 Stage 1: Chronological Execution Step Trail — Blackbox & Edge-Case QA
// =============================================================================

func getDetailOrFail(t *testing.T, repos contract.VaultRepos, rootID string) schema.ThreadDetailResponse {
	t.Helper()
	det, err := newAG19Service(repos).GetThread(context.Background(), rootID)
	if err != nil {
		t.Fatalf("GetThread(%s) failed: %v", rootID, err)
	}
	if det.Pipeline == nil {
		t.Fatalf("GetThread(%s) returned nil pipeline", rootID)
	}
	return det
}

func assertStepMeta(t *testing.T, st schema.PipelineStageNode, idx int, wantMode string, isLast bool) {
	t.Helper()
	if st.Mode != wantMode {
		t.Errorf("step[%d] mode want %q, got %q", idx, wantMode, st.Mode)
	}
	if st.StepIndex != idx+1 || st.StepID != fmt.Sprintf("step-%d", idx+1) {
		t.Errorf("step[%d] index/id mismatch: index=%d id=%q", idx, st.StepIndex, st.StepID)
	}
	if st.IsCurrent != isLast {
		t.Errorf("step[%d] is_current want %v, got %v", idx, isLast, st.IsCurrent)
	}
}

func assertPingPongStepArtifact(t *testing.T, st schema.PipelineStageNode, idx int, isLast bool) {
	t.Helper()
	if !isLast {
		if st.State != schema.PipelineStagePassed {
			t.Errorf("past step[%d] (%s) want passed, got %s", idx, st.Mode, st.State)
		}
		if st.Artifact == nil || st.Artifact.Direction != "outgoing" {
			t.Errorf("past step[%d] want outgoing artifact, got %+v", idx, st.Artifact)
		}
		return
	}
	if st.State != schema.PipelineStagePaused {
		t.Errorf("last human step want paused, got %s", st.State)
	}
	if st.Artifact == nil || st.Artifact.Direction != "incoming" || st.Artifact.MessageID != "m11" {
		t.Errorf("last human step want incoming artifact m11, got %+v", st.Artifact)
	}
}

func TestAG21_PingPongLoop_StepSequenceMergingAndTieBreakOrder(t *testing.T) {
	base := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	hops := []struct {
		id, from, to, typ, status string
		offset                    time.Duration
	}{
		{"m01", "plan", "review", "review", "sent", 0},
		{"m02", "review", "plan", "review", "sent", 0}, // tie CreatedAt -> ID ASC
		{"m03", "plan", "dev", "task", "sent", 2 * time.Minute},
		{"m04", "dev", "review", "review", "sent", 3 * time.Minute},
		{"m05", "review", "dev", "fix", "sent", 4 * time.Minute},
		{"m06", "dev", "test", "verify", "sent", 5 * time.Minute},
		{"m07", "test", "dev", "fix", "sent", 6 * time.Minute},
		{"m08", "dev", "test", "verify", "sent", 7 * time.Minute},
		{"m09", "test", "review", "review", "sent", 8 * time.Minute},
		{"m10", "review", "plan", "review", "sent", 9 * time.Minute},
		{"m11", "plan", "human", "review", "pending_approval", 10 * time.Minute},
	}

	msgs := make([]schema.Message, 0, len(hops))
	for i := len(hops) - 1; i >= 0; i-- {
		h := hops[i]
		ts := base.Add(h.offset)
		msgs = append(msgs, schema.Message{
			ID: h.id, RootID: "r-pingpong", Type: h.typ, Status: h.status,
			From: schema.NodeRef{Mode: h.from}, To: schema.NodeRef{Mode: h.to},
			Summary: fmt.Sprintf("%s -> %s (%s)", h.from, h.to, h.id), CreatedAt: ts, UpdatedAt: ts,
		})
	}

	p := getDetailOrFail(t, contract.VaultRepos{
		Handoffs: &ag19MockHandoffRepo{mockHandoffRepo: mockHandoffRepo{messages: msgs}},
	}, "r-pingpong").Pipeline

	wantModes := []string{"plan", "review", "plan", "dev", "review", "dev", "test", "dev", "test", "review", "plan", "human"}
	if p.TotalSteps != len(wantModes) || len(p.Stages) != len(wantModes) {
		t.Fatalf("want %d steps, got total=%d len=%d", len(wantModes), p.TotalSteps, len(p.Stages))
	}
	for i, wantMode := range wantModes {
		isLast := i == len(wantModes)-1
		assertStepMeta(t, p.Stages[i], i, wantMode, isLast)
		assertPingPongStepArtifact(t, p.Stages[i], i, isLast)
	}
	if p.FocusStepID != "step-12" || p.FocusStage != "human" || p.AttentionLevel != schema.AttentionWait {
		t.Errorf("unexpected focus/attention: %+v", p)
	}
}

func TestAG21_BroadcastModes_PendingEscalationAndSent(t *testing.T) {
	now := time.Now().UTC()

	// 1. PLAN -> ALL [pending_approval] -> 1 step paused, AttentionWait
	pPend := getDetailOrFail(t, contract.VaultRepos{
		Handoffs: &ag19MockHandoffRepo{mockHandoffRepo: mockHandoffRepo{messages: []schema.Message{{
			ID: "m1", RootID: "r-bcast-pend", Type: "task", Status: "pending_approval",
			From: schema.NodeRef{Mode: "plan"}, To: schema.NodeRef{Mode: "ALL"},
			Targets: []string{"web/src/**"}, Summary: "Broadcast task", CreatedAt: now, UpdatedAt: now,
		}}}},
	}, "r-bcast-pend").Pipeline
	if len(pPend.Stages) != 1 || pPend.Stages[0].State != schema.PipelineStagePaused || pPend.AttentionLevel != schema.AttentionWait {
		t.Errorf("broadcast pending unexpected: %+v", pPend)
	}

	// 2. DEV -> "" [pending_approval, Escalation=true] -> 1 step blocked, HasEscalation=true
	pEsc := getDetailOrFail(t, contract.VaultRepos{
		Handoffs: &ag19MockHandoffRepo{mockHandoffRepo: mockHandoffRepo{messages: []schema.Message{{
			ID: "m1", RootID: "r-bcast-esc", Type: "review", Status: "pending_approval",
			From: schema.NodeRef{Mode: "dev"}, To: schema.NodeRef{Mode: ""},
			Details: &schema.MessageDetails{Escalation: true}, Summary: "Broadcast escalation", CreatedAt: now, UpdatedAt: now,
		}}}},
	}, "r-bcast-esc").Pipeline
	if len(pEsc.Stages) != 1 || pEsc.Stages[0].State != schema.PipelineStageBlocked || !pEsc.HasEscalation || pEsc.AttentionLevel != schema.AttentionBlocked {
		t.Errorf("broadcast escalation unexpected: %+v", pEsc)
	}

	// 3. PLAN -> all [sent] -> 1 step passed, AttentionNone
	pSent := getDetailOrFail(t, contract.VaultRepos{
		Handoffs: &ag19MockHandoffRepo{mockHandoffRepo: mockHandoffRepo{messages: []schema.Message{{
			ID: "m1", RootID: "r-bcast-sent", Type: "task", Status: "sent",
			From: schema.NodeRef{Mode: "plan"}, To: schema.NodeRef{Mode: "all"},
			Summary: "Broadcast done", CreatedAt: now, UpdatedAt: now,
		}}}},
	}, "r-bcast-sent").Pipeline
	if len(pSent.Stages) != 1 || pSent.Stages[0].State != schema.PipelineStagePassed || pSent.AttentionLevel != schema.AttentionNone {
		t.Errorf("broadcast sent unexpected: %+v", pSent)
	}
}

func TestAG21_BroadcastModes_PastUnapprovedStaysPausedAndFocused(t *testing.T) {
	now := time.Now().UTC()
	p := getDetailOrFail(t, contract.VaultRepos{
		Handoffs: &ag19MockHandoffRepo{mockHandoffRepo: mockHandoffRepo{messages: []schema.Message{
			{
				ID: "m1", RootID: "r-bcast-past", Type: "task", Status: "pending_approval",
				From: schema.NodeRef{Mode: "plan"}, To: schema.NodeRef{Mode: "all"},
				Summary: "Pending broadcast", CreatedAt: now.Add(-5 * time.Minute), UpdatedAt: now.Add(-5 * time.Minute),
			},
			{
				ID: "m2", RootID: "r-bcast-past", Type: "verify", Status: "sent",
				From: schema.NodeRef{Mode: "dev"}, To: schema.NodeRef{Mode: "test"},
				Summary: "Other progress", CreatedAt: now, UpdatedAt: now,
			},
		}}},
	}, "r-bcast-past").Pipeline

	if len(p.Stages) != 3 || p.Stages[0].State != schema.PipelineStagePaused {
		t.Fatalf("past pending broadcast step[0] want paused in 3-step trail, got %+v", p.Stages)
	}
	if p.AttentionLevel != schema.AttentionWait || p.FocusStepID != "step-1" {
		t.Errorf("past pending broadcast should focus step-1 with AttentionWait, got %+v", p)
	}
}

func TestAG21_RejectionLifecycle_UnrecoveredAndRetried(t *testing.T) {
	now := time.Now().UTC()

	// 1. Unrecovered rejection -> blocked + RejectReason + no receiver step
	p1 := getDetailOrFail(t, contract.VaultRepos{
		Handoffs: &ag19MockHandoffRepo{mockHandoffRepo: mockHandoffRepo{messages: []schema.Message{
			{ID: "m1", RootID: "r-rej-1", Type: "task", Status: "sent", From: schema.NodeRef{Mode: "plan"}, To: schema.NodeRef{Mode: "dev"}, Summary: "Task", CreatedAt: now.Add(-5 * time.Minute), UpdatedAt: now.Add(-5 * time.Minute)},
			{ID: "m2", RootID: "r-rej-1", Type: "verify", Status: "rejected", From: schema.NodeRef{Mode: "dev"}, To: schema.NodeRef{Mode: "test"}, Summary: "Verify", RejectReason: "누락된 경계 테스트", CreatedAt: now, UpdatedAt: now},
		}}},
	}, "r-rej-1").Pipeline
	if len(p1.Stages) != 2 || p1.Stages[1].State != schema.PipelineStageBlocked || p1.AttentionLevel != schema.AttentionBlocked {
		t.Fatalf("unrecovered rejected DEV unexpected: %+v", p1)
	}
	if art := p1.Stages[1].Artifact; art == nil || art.RejectReason != "누락된 경계 테스트" || art.Direction != "outgoing" {
		t.Errorf("rejected DEV artifact missing reject_reason: %+v", art)
	}

	// 2. Retried by same mode -> past rejected becomes invalidated ("반려 후 재시도됨")
	p2 := getDetailOrFail(t, contract.VaultRepos{
		Handoffs: &ag19MockHandoffRepo{mockHandoffRepo: mockHandoffRepo{messages: []schema.Message{
			{ID: "m1", RootID: "r-rej-2", Type: "task", Status: "sent", From: schema.NodeRef{Mode: "plan"}, To: schema.NodeRef{Mode: "dev"}, Summary: "Task", CreatedAt: now.Add(-10 * time.Minute), UpdatedAt: now.Add(-10 * time.Minute)},
			{ID: "m2", RootID: "r-rej-2", Type: "verify", Status: "rejected", From: schema.NodeRef{Mode: "dev"}, To: schema.NodeRef{Mode: "test"}, Summary: "Try 1", RejectReason: "실패 1", CreatedAt: now.Add(-5 * time.Minute), UpdatedAt: now.Add(-5 * time.Minute)},
			{ID: "m3", RootID: "r-rej-2", Type: "verify", Status: "sent", From: schema.NodeRef{Mode: "dev"}, To: schema.NodeRef{Mode: "test"}, Summary: "Try 2", CreatedAt: now, UpdatedAt: now},
		}}},
	}, "r-rej-2").Pipeline
	if len(p2.Stages) != 4 || p2.Stages[1].State != schema.PipelineStageInvalidated || p2.Stages[1].Reason != "반려 후 재시도됨" {
		t.Errorf("retried rejected step unexpected: %+v", p2.Stages)
	}
	if p2.AttentionLevel != schema.AttentionNone {
		t.Errorf("retried thread must not stay AttentionBlocked, got %s", p2.AttentionLevel)
	}
}

func TestAG21_RejectionLifecycle_OtherModeFollowupAndClosed(t *testing.T) {
	now := time.Now().UTC()

	// 3. Follow-up by different mode -> "반려됨 (후속 진행)"
	p3 := getDetailOrFail(t, contract.VaultRepos{
		Handoffs: &ag19MockHandoffRepo{mockHandoffRepo: mockHandoffRepo{messages: []schema.Message{
			{ID: "m1", RootID: "r-rej-3", Type: "task", Status: "sent", From: schema.NodeRef{Mode: "plan"}, To: schema.NodeRef{Mode: "dev"}, Summary: "Task", CreatedAt: now.Add(-10 * time.Minute), UpdatedAt: now.Add(-10 * time.Minute)},
			{ID: "m2", RootID: "r-rej-3", Type: "verify", Status: "rejected", From: schema.NodeRef{Mode: "dev"}, To: schema.NodeRef{Mode: "test"}, Summary: "Rejected", RejectReason: "범위 변경", CreatedAt: now.Add(-5 * time.Minute), UpdatedAt: now.Add(-5 * time.Minute)},
			{ID: "m3", RootID: "r-rej-3", Type: "review", Status: "sent", From: schema.NodeRef{Mode: "plan"}, To: schema.NodeRef{Mode: "review"}, Summary: "Re-scope", CreatedAt: now, UpdatedAt: now},
		}}},
	}, "r-rej-3").Pipeline
	if p3.Stages[1].State != schema.PipelineStageInvalidated || p3.Stages[1].Reason != "반려됨 (후속 진행)" {
		t.Errorf("other-mode followup rejected step unexpected: %+v", p3.Stages[1])
	}

	// 4. Closed thread after rejection -> "반려됨 (종료)", AttentionNone
	closedAt := now
	p4 := getDetailOrFail(t, contract.VaultRepos{
		Handoffs: &ag19MockHandoffRepo{mockHandoffRepo: mockHandoffRepo{
			messages: []schema.Message{
				{ID: "m1", RootID: "r-rej-4", Type: "task", Status: "sent", From: schema.NodeRef{Mode: "plan"}, To: schema.NodeRef{Mode: "dev"}, Summary: "Task", CreatedAt: now.Add(-5 * time.Minute), UpdatedAt: now.Add(-5 * time.Minute)},
				{ID: "m2", RootID: "r-rej-4", Type: "verify", Status: "rejected", From: schema.NodeRef{Mode: "dev"}, To: schema.NodeRef{Mode: "test"}, Summary: "Rejected", RejectReason: "취소", CreatedAt: now, UpdatedAt: now},
			},
			threadStates: map[string]schema.ThreadStateResponse{
				"r-rej-4": {RootID: "r-rej-4", Status: "closed", ClosedBy: "human", ClosedAt: &closedAt, UpdatedAt: closedAt},
			},
		}},
	}, "r-rej-4").Pipeline
	if p4.Stages[1].State != schema.PipelineStageInvalidated || p4.Stages[1].Reason != "반려됨 (종료)" || p4.AttentionLevel != schema.AttentionNone {
		t.Errorf("closed rejected step unexpected: %+v", p4)
	}
}

func hasGuardrailStatus(checks []schema.StageGuardrailCheck, category string, status schema.GuardrailCheckStatus) bool {
	for _, c := range checks {
		if c.Category == category && c.Status == status {
			return true
		}
	}
	return false
}

func assertCurrentDevBound(t *testing.T, cur schema.PipelineStageNode) {
	t.Helper()
	// AG-22 DENY demotion: active working session with ViolationCount=3 keeps State=running while preserving DenyCount=3 & ActiveTool
	if !cur.IsCurrent || cur.State != schema.PipelineStageRunning || cur.DenyCount != 3 || cur.ActiveTool != "edit_file" {
		t.Errorf("current DEV live session mismatch (AG-22 demotion): %+v", cur)
	}
	if cur.Artifact == nil || cur.Artifact.Direction != "incoming" || cur.Artifact.MessageID != "m4" || cur.Artifact.ApproveComment != "리뷰 반영 필수" {
		t.Errorf("current DEV want incoming artifact from m4, got %+v", cur.Artifact)
	}
}

func TestAG21_PastVsCurrentGuardrails_IncomingArtifactAndTicketGateAttribution(t *testing.T) {
	now := time.Now().UTC()
	repos := contract.VaultRepos{
		Handoffs: &ag19MockHandoffRepo{mockHandoffRepo: mockHandoffRepo{messages: []schema.Message{
			{ID: "m1", RootID: "r-guard", Type: "task", Status: "sent", From: schema.NodeRef{Mode: "plan"}, To: schema.NodeRef{Mode: "dev", SessionID: "s-dev"}, Summary: "Initial", CreatedAt: now.Add(-10 * time.Minute), UpdatedAt: now.Add(-10 * time.Minute)},
			{ID: "m2", RootID: "r-guard", Type: "verify", Status: "sent", From: schema.NodeRef{Mode: "dev", SessionID: "s-dev"}, To: schema.NodeRef{Mode: "test"}, Summary: "Dev done", CreatedAt: now.Add(-8 * time.Minute), UpdatedAt: now.Add(-8 * time.Minute)},
			{ID: "m3", RootID: "r-guard", Type: "review", Status: "sent", From: schema.NodeRef{Mode: "test"}, To: schema.NodeRef{Mode: "review"}, Summary: "Test verified", CreatedAt: now.Add(-6 * time.Minute), UpdatedAt: now.Add(-6 * time.Minute)},
			{ID: "m4", RootID: "r-guard", Type: "fix", Status: "sent", From: schema.NodeRef{Mode: "review"}, To: schema.NodeRef{Mode: "dev", SessionID: "s-dev"}, Summary: "Fix review", ApproveComment: "리뷰 반영 필수", CreatedAt: now.Add(-2 * time.Minute), UpdatedAt: now.Add(-2 * time.Minute)},
		}}},
		Sessions: &ag19MockSessionRepo{mockSessionRepo: mockSessionRepo{sessions: []schema.SessionView{{
			ID: "s-dev", Mode: "DEV", State: schema.SessionStateBlocked,
			ActivityState: schema.ActivityStateWorking, CurrentTool: "edit_file",
			ActiveRootID: "r-guard", ViolationCount: 3, UpdatedAt: now,
		}}}},
		Workflow: &ag19MockWorkflowRepo{gates: map[string]*schema.ThreadGateStatusResponse{
			"r-guard": {
				Enabled: true, Source: "db", Version: 1,
				Gates: []schema.WorkflowGateStatusView{
					{Name: "test-verify", From: "test", Applicable: true, Satisfied: false, Invalidated: true, SatisfiedByTicketID: "m3", InvalidatedByTicketID: "m4"},
					// Non-applicable gate matching m2 MUST NOT falsely emit violated/applied
					{Name: "ignored-gate", From: "dev", Applicable: false, Satisfied: false, Invalidated: true, InvalidatedByTicketID: "m2"},
				},
			},
		}},
		Policies: &mockPolicyRepo{},
	}

	stages := getDetailOrFail(t, repos, "r-guard").Pipeline.Stages
	if len(stages) != 5 {
		t.Fatalf("want 5 steps, got %d", len(stages))
	}

	// Past DEV (#2): no live session bleed, policy unobserved, non-applicable gate ignored
	if stages[1].IsCurrent || stages[1].DenyCount != 0 || stages[1].ActiveTool != "" {
		t.Errorf("past DEV leaked live session: %+v", stages[1])
	}
	assertPolicyGuardrailStatus(t, stages[1], schema.GuardrailCheckUnobserved)
	if hasGuardrailStatus(stages[1].Guardrails, "workflow_gate", schema.GuardrailCheckViolated) {
		t.Errorf("non-applicable gate falsely marked violated on m2: %+v", stages[1].Guardrails)
	}

	// TEST (#3, m3): satisfied gate -> applied; REVIEW (#4, m4): cross-mode invalidated gate -> violated
	if !hasGuardrailStatus(stages[2].Guardrails, "workflow_gate", schema.GuardrailCheckApplied) {
		t.Errorf("TEST step (m3) want workflow_gate applied: %+v", stages[2].Guardrails)
	}
	if !hasGuardrailStatus(stages[3].Guardrails, "workflow_gate", schema.GuardrailCheckViolated) {
		t.Errorf("REVIEW step (m4) want workflow_gate violated for InvalidatedByTicketID=m4: %+v", stages[3].Guardrails)
	}

	assertCurrentDevBound(t, stages[4])
}

func makeAlternatingMessages(rootID string, totalSteps int, base time.Time) []schema.Message {
	modes := []string{"plan", "dev"}
	msgs := make([]schema.Message, 0, totalSteps-1)
	for i := 0; i < totalSteps-1; i++ {
		ts := base.Add(time.Duration(i) * time.Minute)
		msgs = append(msgs, schema.Message{
			ID: fmt.Sprintf("%s-m%02d", rootID, i+1), RootID: rootID, Type: "task", Status: "sent",
			From: schema.NodeRef{Mode: modes[i%2]}, To: schema.NodeRef{Mode: modes[(i+1)%2]},
			Summary: fmt.Sprintf("hop %d", i+1), CreatedAt: ts, UpdatedAt: ts,
		})
	}
	return msgs
}

func assertWindowBounds(t *testing.T, p *schema.ThreadPipelineSummary, wantTotal, wantLen, wantFirst, wantLast int) {
	t.Helper()
	if p.TotalSteps != wantTotal || len(p.Stages) != wantLen {
		t.Fatalf("window count mismatch: want total=%d len=%d, got total=%d len=%d", wantTotal, wantLen, p.TotalSteps, len(p.Stages))
	}
	first, last := p.Stages[0], p.Stages[len(p.Stages)-1]
	if first.StepIndex != wantFirst || last.StepIndex != wantLast || !last.IsCurrent {
		t.Errorf("window bounds mismatch: want [%d..%d], got [%d..%d] is_current=%v", wantFirst, wantLast, first.StepIndex, last.StepIndex, last.IsCurrent)
	}
}

func TestAG21_ListThreads_20StepWindowingBoundariesVsGetThreadFull(t *testing.T) {
	now := time.Now().UTC()
	ctx := context.Background()

	var allMsgs []schema.Message
	allMsgs = append(allMsgs, makeAlternatingMessages("r-20", 20, now)...)
	allMsgs = append(allMsgs, makeAlternatingMessages("r-21", 21, now)...)
	allMsgs = append(allMsgs, makeAlternatingMessages("r-25", 25, now)...)

	svc := newAG19Service(contract.VaultRepos{
		Handoffs: &ag19MockHandoffRepo{mockHandoffRepo: mockHandoffRepo{messages: allMsgs}},
	})
	listResp, err := svc.ListThreads(ctx, schema.ThreadFilter{Box: "open"})
	if err != nil {
		t.Fatalf("ListThreads failed: %v", err)
	}
	byRoot := map[string]schema.ThreadSummary{}
	for _, th := range listResp.Threads {
		byRoot[th.RootID] = th
	}

	assertWindowBounds(t, byRoot["r-20"].Pipeline, 20, 20, 1, 20)
	assertWindowBounds(t, byRoot["r-21"].Pipeline, 21, 20, 2, 21)
	assertWindowBounds(t, byRoot["r-25"].Pipeline, 25, 20, 6, 25)
	for _, st := range byRoot["r-25"].Pipeline.Stages {
		if len(st.Guardrails) != 0 || st.Artifact != nil {
			t.Errorf("ListThreads leaked detail on %s", st.StepID)
		}
	}

	det25, err := svc.GetThread(ctx, "r-25")
	if err != nil {
		t.Fatalf("GetThread(r-25) failed: %v", err)
	}
	assertWindowBounds(t, det25.Pipeline, 25, 25, 1, 25)
	if det25.Pipeline.Stages[0].Artifact == nil || det25.Pipeline.Stages[24].Artifact == nil {
		t.Errorf("GetThread(r-25) missing artifacts on first/last step")
	}
}

func TestAG21_EdgeCases_ReopenAfterHumanAndUnknownSenderMode(t *testing.T) {
	now := time.Now().UTC()

	pReopen := getDetailOrFail(t, contract.VaultRepos{
		Handoffs: &ag19MockHandoffRepo{mockHandoffRepo: mockHandoffRepo{messages: []schema.Message{
			{ID: "m1", RootID: "r-reopen", Type: "review", Status: "sent", From: schema.NodeRef{Mode: "plan"}, To: schema.NodeRef{Mode: "human"}, Summary: "Final v1", CreatedAt: now.Add(-5 * time.Minute), UpdatedAt: now.Add(-5 * time.Minute)},
			{ID: "m2", RootID: "r-reopen", Type: "task", Status: "sent", From: schema.NodeRef{Mode: "plan"}, To: schema.NodeRef{Mode: "dev"}, Summary: "Reopen task", CreatedAt: now, UpdatedAt: now},
		}}},
	}, "r-reopen").Pipeline
	gotModes := make([]string, len(pReopen.Stages))
	for i, s := range pReopen.Stages {
		gotModes[i] = s.Mode
	}
	if strings.Join(gotModes, ",") != "plan,human,plan,dev" {
		t.Errorf("reopen trail want [plan,human,plan,dev], got %v", gotModes)
	}
	if pReopen.Stages[1].State != schema.PipelineStagePassed || pReopen.Stages[3].State != schema.PipelineStageRunning {
		t.Errorf("reopen states unexpected: human=%s dev=%s", pReopen.Stages[1].State, pReopen.Stages[3].State)
	}

	pUnk := getDetailOrFail(t, contract.VaultRepos{
		Handoffs: &ag19MockHandoffRepo{mockHandoffRepo: mockHandoffRepo{messages: []schema.Message{{
			ID: "m1", RootID: "r-unk", Type: "task", Status: "sent",
			From: schema.NodeRef{SessionID: "ghost-sess"}, To: schema.NodeRef{Mode: "dev"},
			Summary: "Unknown sender", CreatedAt: now, UpdatedAt: now,
		}}}},
	}, "r-unk").Pipeline
	if len(pUnk.Stages) != 2 || pUnk.Stages[0].Mode != "unknown" {
		t.Errorf("unknown sender want step[0].mode='unknown', got %+v", pUnk.Stages)
	}
}
