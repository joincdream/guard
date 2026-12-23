package service_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"guard/internal/adapters/web/contract"
	"guard/internal/adapters/web/contract/schema"
)

func makeDenyEvents(n int, ruleName string) []schema.SessionEvent {
	base := time.Date(2026, 12, 23, 7, 0, 0, 0, time.UTC)
	events := make([]schema.SessionEvent, 0, n)
	for i := 0; i < n; i++ {
		events = append(events, schema.SessionEvent{
			Timestamp: base.Add(time.Duration(i) * time.Second),
			Decision:  "DENY",
			Tool:      "edit_file",
			Target:    "web/src/contract/schema.ts",
			RuleName:  ruleName,
			Reason:    "PLAN owned contract file",
		})
	}
	return events
}

func findPolicyGuardrail(t *testing.T, checks []schema.StageGuardrailCheck) schema.StageGuardrailCheck {
	t.Helper()
	for _, c := range checks {
		if c.Category == "policy" {
			return c
		}
	}
	t.Fatalf("policy guardrail check not found in %+v", checks)
	return schema.StageGuardrailCheck{}
}

// TestAG22DenyDemotion_SingleAndConsecutiveDeniesNeverBlock verifies that neither
// single DENY, 10 consecutive trailing DENYs, nor SessionStateBlocked ever promotes
// a pipeline stage to blocked or a thread to AttentionBlocked.
func TestAG22DenyDemotion_SingleAndConsecutiveDeniesNeverBlock(t *testing.T) {
	now := time.Date(2026, 12, 23, 7, 10, 0, 0, time.UTC)

	msgs := []schema.Message{
		{
			ID: "m1", RootID: "r-deny-run", Type: "task", Status: "sent",
			From:    schema.NodeRef{Mode: "plan", SessionID: "plan-1"},
			To:      schema.NodeRef{Mode: "dev", SessionID: "dev-1"},
			Summary: "Implement feature", CreatedAt: now, UpdatedAt: now,
		},
	}

	// Active DEV session with SessionStateBlocked, ViolationCount=10, and 5 consecutive trailing DENYs
	sessRepo := &ag19MockSessionRepo{
		mockSessionRepo: mockSessionRepo{
			sessions: []schema.SessionView{
				{
					ID: "plan-1", Mode: "PLAN", State: schema.SessionStateBlocked,
					ActivityState: schema.ActivityStateIdle, Workspace: "/ws",
					ActiveRootID: "r-deny-run", ViolationCount: 2,
					Events: makeDenyEvents(2, "plan-no-prod"),
				},
				{
					ID: "dev-1", Mode: "DEV", State: schema.SessionStateBlocked,
					ActivityState: schema.ActivityStateWorking, CurrentTool: "edit_file",
					Workspace: "/ws", ActiveRootID: "r-deny-run", ViolationCount: 10,
					Events: makeDenyEvents(5, "dev-deny-contract"),
				},
			},
		},
	}
	policyRepo := &mockPolicyRepo{
		snap: contract.PolicySnapshot{
			Source: "guard-policy.yaml",
			Rules: []schema.PolicyRuleView{
				{Name: "dev-deny-contract", Mode: "DEV", Type: "write"},
				{Name: "dev-deny-tests", Mode: "DEV", Type: "read"},
				{Name: "plan-no-prod", Mode: "PLAN", Type: "write"},
			},
		},
	}

	det := getDetailOrFail(t, contract.VaultRepos{
		Handoffs: &ag19MockHandoffRepo{mockHandoffRepo: mockHandoffRepo{messages: msgs}},
		Sessions: sessRepo,
		Policies: policyRepo,
	}, "r-deny-run")

	p := det.Pipeline
	if p.AttentionLevel != schema.AttentionNone {
		t.Errorf("DENY-only running thread MUST stay AttentionNone, got %q (reason=%q)", p.AttentionLevel, p.AttentionReason)
	}
	if strings.Contains(p.AttentionReason, "DENY") {
		t.Errorf("AttentionReason MUST NOT mention DENY, got %q", p.AttentionReason)
	}
	if p.TotalDenyCount < 10 {
		t.Errorf("audit metadata TotalDenyCount must be preserved (>=10), got %d", p.TotalDenyCount)
	}

	devStage := findStage(t, p, "dev")
	if devStage.State != schema.PipelineStageRunning {
		t.Errorf("current DEV step with 10 DENYs must stay running, got %q (reason=%q)", devStage.State, devStage.Reason)
	}
	if devStage.DenyCount != 10 {
		t.Errorf("audit metadata devStage.DenyCount want 10, got %d", devStage.DenyCount)
	}

	// Policy sandbox guardrail MUST be applied (NOT violated), with exact detail and preserved RuleName
	polChk := findPolicyGuardrail(t, devStage.Guardrails)
	if polChk.Status != schema.GuardrailCheckApplied {
		t.Errorf("policy guardrail with DENY must stay applied, got %q", polChk.Status)
	}
	if polChk.Detail != "규칙 2건 활성 · 정책 차단 10건" {
		t.Errorf("policy guardrail detail mismatch: got %q", polChk.Detail)
	}
	if polChk.RuleName != "dev-deny-contract" {
		t.Errorf("policy guardrail RuleName must be preserved, got %q", polChk.RuleName)
	}
}

// TestAG22DenyDemotion_PausedAndPendingWithDeniesStayWaitAndPaused verifies that
// pending non-escalation approval + DENYs stays paused/AttentionWait, and paused session
// + DENYs stays paused (never blocked), while 0 DENYs formats detail accurately.
func TestAG22DenyDemotion_PausedAndPendingWithDeniesStayWaitAndPaused(t *testing.T) {
	now := time.Date(2026, 12, 23, 7, 20, 0, 0, time.UTC)

	// 1. Pending non-escalation approval + 6 DENYs -> stage paused, thread AttentionWait (NOT AttentionBlocked!)
	detPend := getDetailOrFail(t, contract.VaultRepos{
		Handoffs: &ag19MockHandoffRepo{mockHandoffRepo: mockHandoffRepo{messages: []schema.Message{{
			ID: "m1", RootID: "r-deny-pend", Type: "verify", Status: "pending_approval",
			From: schema.NodeRef{Mode: "dev", SessionID: "dev-p"}, To: schema.NodeRef{Mode: "test", SessionID: "test-p"},
			Summary: "Verify please", CreatedAt: now, UpdatedAt: now,
		}}}},
		Sessions: &ag19MockSessionRepo{mockSessionRepo: mockSessionRepo{sessions: []schema.SessionView{{
			ID: "test-p", Mode: "TEST", State: schema.SessionStateBlocked,
			Workspace: "/ws", ActiveRootID: "r-deny-pend", ViolationCount: 6,
			Events: makeDenyEvents(6, "test-deny-prod"),
		}}}},
	}, "r-deny-pend")

	if detPend.Pipeline.AttentionLevel != schema.AttentionWait {
		t.Errorf("pending non-escalation + DENY 6 want AttentionWait, got %q", detPend.Pipeline.AttentionLevel)
	}
	testStage := findStage(t, detPend.Pipeline, "test")
	if testStage.State != schema.PipelineStagePaused {
		t.Errorf("pending test step + DENY 6 want paused, got %q", testStage.State)
	}

	// 2. Zero DENY session -> policy guardrail detail "규칙 N건 활성 · 정책 차단 0건"
	detZero := getDetailOrFail(t, contract.VaultRepos{
		Handoffs: &ag19MockHandoffRepo{mockHandoffRepo: mockHandoffRepo{messages: []schema.Message{{
			ID: "m1", RootID: "r-zero", Type: "task", Status: "sent",
			From: schema.NodeRef{Mode: "plan"}, To: schema.NodeRef{Mode: "dev", SessionID: "dev-z"},
			Summary: "Clean task", CreatedAt: now, UpdatedAt: now,
		}}}},
		Sessions: &ag19MockSessionRepo{mockSessionRepo: mockSessionRepo{sessions: []schema.SessionView{{
			ID: "dev-z", Mode: "DEV", State: schema.SessionStateActive,
			Workspace: "/ws", ActiveRootID: "r-zero", ViolationCount: 0,
		}}}},
		Policies: &mockPolicyRepo{snap: contract.PolicySnapshot{
			Source: "guard-policy.yaml",
			Rules:  []schema.PolicyRuleView{{Name: "r1", Mode: "DEV", Type: "write"}},
		}},
	}, "r-zero")

	polZero := findPolicyGuardrail(t, findStage(t, detZero.Pipeline, "dev").Guardrails)
	if polZero.Status != schema.GuardrailCheckApplied || polZero.Detail != "규칙 1건 활성 · 정책 차단 0건" {
		t.Errorf("zero-DENY policy guardrail mismatch: %+v", polZero)
	}

	// 3. Switched session (active on OTHER thread) with ViolationCount=5 -> False Certainty Prevention: MUST remain unobserved!
	detSwitched := getDetailOrFail(t, contract.VaultRepos{
		Handoffs: &ag19MockHandoffRepo{mockHandoffRepo: mockHandoffRepo{messages: []schema.Message{{
			ID: "m1", RootID: "r-switched", Type: "task", Status: "sent",
			From: schema.NodeRef{Mode: "plan"}, To: schema.NodeRef{Mode: "dev", SessionID: "dev-sw"},
			Summary: "Switched session task", CreatedAt: now, UpdatedAt: now,
		}}}},
		Sessions: &ag19MockSessionRepo{mockSessionRepo: mockSessionRepo{sessions: []schema.SessionView{{
			ID: "dev-sw", Mode: "DEV", State: schema.SessionStateBlocked,
			Workspace: "/ws", ActiveRootID: "other-thread-999", ViolationCount: 5,
			Events: makeDenyEvents(5, "dev-deny-contract"),
		}}}},
	}, "r-switched")

	polSw := findPolicyGuardrail(t, findStage(t, detSwitched.Pipeline, "dev").Guardrails)
	if polSw.Status != schema.GuardrailCheckUnobserved {
		t.Errorf("switched session policy guardrail must stay unobserved, got %+v", polSw)
	}
}

// TestAG22DenyDemotion_TrueBlockedConditionsPreserved verifies that genuine operator-blocking
// conditions (Escalation pending approval & Unresolved rejection) STILL produce blocked +
// AttentionBlocked with exact reasons even when combined with DENYs, and that workflow_gate
// invalidation stays violated while policy stays applied.
func TestAG22DenyDemotion_TrueBlockedConditionsPreserved(t *testing.T) {
	now := time.Date(2026, 12, 23, 7, 30, 0, 0, time.UTC)

	// 1. Escalation + DENY 5 -> blocked / AttentionBlocked / AttentionReason="ESCALATION" (NOT "DENY 5")
	detEsc := getDetailOrFail(t, contract.VaultRepos{
		Handoffs: &ag19MockHandoffRepo{mockHandoffRepo: mockHandoffRepo{messages: []schema.Message{{
			ID: "m1", RootID: "r-esc-deny", Type: "review", Status: "pending_approval",
			From: schema.NodeRef{Mode: "dev", SessionID: "dev-e"}, To: schema.NodeRef{Mode: "human"},
			Details: &schema.MessageDetails{Escalation: true}, Summary: "Need decision",
			CreatedAt: now, UpdatedAt: now,
		}}}},
		Sessions: &ag19MockSessionRepo{mockSessionRepo: mockSessionRepo{sessions: []schema.SessionView{{
			ID: "dev-e", Mode: "DEV", State: schema.SessionStateBlocked,
			Workspace: "/ws", ActiveRootID: "r-esc-deny", ViolationCount: 5,
			Events: makeDenyEvents(5, "dev-deny-contract"),
		}}}},
	}, "r-esc-deny")

	if detEsc.Pipeline.AttentionLevel != schema.AttentionBlocked || !detEsc.Pipeline.HasEscalation || detEsc.Pipeline.AttentionReason != "ESCALATION" {
		t.Errorf("escalation + DENY 5 mismatch: %+v", detEsc.Pipeline)
	}
	humanStage := findStage(t, detEsc.Pipeline, "human")
	if humanStage.State != schema.PipelineStageBlocked || humanStage.Reason != "에스컬레이션 판단 대기" {
		t.Errorf("escalation stage mismatch: %+v", humanStage)
	}

	// 2. Unresolved rejection + DENY 4 -> blocked / AttentionBlocked / AttentionReason="반려됨" (NOT "DENY 4")
	detRej := getDetailOrFail(t, contract.VaultRepos{
		Handoffs: &ag19MockHandoffRepo{mockHandoffRepo: mockHandoffRepo{messages: []schema.Message{
			{
				ID: "m1", RootID: "r-rej-deny", Type: "task", Status: "sent",
				From: schema.NodeRef{Mode: "plan"}, To: schema.NodeRef{Mode: "dev", SessionID: "dev-r"},
				Summary: "Task", CreatedAt: now.Add(-time.Minute), UpdatedAt: now.Add(-time.Minute),
			},
			{
				ID: "m2", RootID: "r-rej-deny", Type: "verify", Status: "rejected",
				From: schema.NodeRef{Mode: "dev", SessionID: "dev-r"}, To: schema.NodeRef{Mode: "test"},
				Summary: "Verify", RejectReason: "누락", CreatedAt: now, UpdatedAt: now,
			},
		}}},
		Sessions: &ag19MockSessionRepo{mockSessionRepo: mockSessionRepo{sessions: []schema.SessionView{{
			ID: "dev-r", Mode: "DEV", State: schema.SessionStateBlocked,
			Workspace: "/ws", ActiveRootID: "r-rej-deny", ViolationCount: 4,
			Events: makeDenyEvents(4, "dev-deny-contract"),
		}}}},
	}, "r-rej-deny")

	if detRej.Pipeline.AttentionLevel != schema.AttentionBlocked || detRej.Pipeline.AttentionReason != "반려됨" {
		t.Errorf("unresolved rejection + DENY 4 mismatch: %+v", detRej.Pipeline)
	}
	rejStage := findStage(t, detRej.Pipeline, "dev")
	if rejStage.State != schema.PipelineStageBlocked || rejStage.Reason != "핸드오프 반려됨" {
		t.Errorf("rejected DEV stage mismatch: %+v", rejStage)
	}
	// Policy guardrail on rejected step stays applied, while trust_approval stays violated!
	if pol := findPolicyGuardrail(t, rejStage.Guardrails); pol.Status != schema.GuardrailCheckApplied {
		t.Errorf("policy guardrail on rejected step should stay applied, got %q", pol.Status)
	}
	if !hasGuardrailStatus(rejStage.Guardrails, "trust_approval", schema.GuardrailCheckViolated) {
		t.Errorf("trust_approval guardrail on rejected step MUST remain violated: %+v", rejStage.Guardrails)
	}
}

// TestAG22DenyDemotion_ListThreadsConsistency verifies DENY-only open threads keep
// AttentionNone in Level 1 ListThreads while preserving TotalDenyCount audit metadata.
func TestAG22DenyDemotion_ListThreadsConsistency(t *testing.T) {
	now := time.Date(2026, 12, 23, 7, 35, 0, 0, time.UTC)
	svc := newAG19Service(contract.VaultRepos{
		Handoffs: &ag19MockHandoffRepo{mockHandoffRepo: mockHandoffRepo{messages: []schema.Message{{
			ID: "m1", RootID: "r-list-deny", Type: "task", Status: "sent",
			From: schema.NodeRef{Mode: "plan"}, To: schema.NodeRef{Mode: "dev", SessionID: "dev-l"},
			Summary: "Autonomous with DENYs", CreatedAt: now, UpdatedAt: now,
		}}}},
		Sessions: &ag19MockSessionRepo{mockSessionRepo: mockSessionRepo{sessions: []schema.SessionView{{
			ID: "dev-l", Mode: "DEV", State: schema.SessionStateBlocked,
			Workspace: "/ws", ActiveRootID: "r-list-deny", ViolationCount: 7,
			Events: makeDenyEvents(7, "dev-deny-tests"),
		}}}},
	})
	listResp, err := svc.ListThreads(context.Background(), schema.ThreadFilter{Box: "open"})
	if err != nil || len(listResp.Threads) != 1 || listResp.Threads[0].Pipeline == nil {
		t.Fatalf("ListThreads failed: err=%v resp=%+v", err, listResp)
	}
	if listResp.Threads[0].Pipeline.AttentionLevel != schema.AttentionNone {
		t.Errorf("ListThreads DENY-only thread want AttentionNone, got %+v", listResp.Threads[0].Pipeline)
	}
	if listResp.Threads[0].Pipeline.TotalDenyCount != 7 {
		t.Errorf("ListThreads TotalDenyCount audit metadata want 7, got %d", listResp.Threads[0].Pipeline.TotalDenyCount)
	}
}

// TestAG22DenyDemotion_PausedSessionEmptyEventsAndLatestDenyRule covers 2nd-order backend edge cases:
// paused session + DENYs stays paused (never blocked), empty events with ViolationCount>0 never panics,
// and lastDenyRuleName picks the latest DENY rule rather than an intervening ALLOW rule.
func TestAG22DenyDemotion_PausedSessionEmptyEventsAndLatestDenyRule(t *testing.T) {
	now := time.Date(2026, 12, 23, 7, 40, 0, 0, time.UTC)

	// 1. Paused session + ViolationCount=5 + 5 trailing DENYs -> stage paused (NOT blocked), AttentionNone
	detPaused := getDetailOrFail(t, contract.VaultRepos{
		Handoffs: &ag19MockHandoffRepo{mockHandoffRepo: mockHandoffRepo{messages: []schema.Message{{
			ID: "m1", RootID: "r-paused-deny", Type: "task", Status: "sent",
			From: schema.NodeRef{Mode: "plan"}, To: schema.NodeRef{Mode: "dev", SessionID: "dev-paused"},
			Summary: "Paused task", CreatedAt: now, UpdatedAt: now,
		}}}},
		Sessions: &ag19MockSessionRepo{mockSessionRepo: mockSessionRepo{sessions: []schema.SessionView{{
			ID: "dev-paused", Mode: "DEV", State: schema.SessionStatePaused, Paused: true,
			PauseReason: "운영자 일시정지", Workspace: "/ws", ActiveRootID: "r-paused-deny",
			ViolationCount: 5, Events: makeDenyEvents(5, "dev-deny-contract"),
		}}}},
	}, "r-paused-deny")

	devPaused := findStage(t, detPaused.Pipeline, "dev")
	if devPaused.State != schema.PipelineStagePaused {
		t.Errorf("paused session + 5 DENYs want paused, got %q (reason=%q)", devPaused.State, devPaused.Reason)
	}
	if detPaused.Pipeline.AttentionLevel == schema.AttentionBlocked {
		t.Errorf("paused session + 5 DENYs must NOT promote to AttentionBlocked, got %+v", detPaused.Pipeline)
	}

	// 2. ViolationCount=3 with empty Events slice (truncated) -> applied, empty RuleName, no panic
	detEmptyEv := getDetailOrFail(t, contract.VaultRepos{
		Handoffs: &ag19MockHandoffRepo{mockHandoffRepo: mockHandoffRepo{messages: []schema.Message{{
			ID: "m1", RootID: "r-empty-ev", Type: "task", Status: "sent",
			From: schema.NodeRef{Mode: "plan"}, To: schema.NodeRef{Mode: "dev", SessionID: "dev-empty"},
			Summary: "Empty events", CreatedAt: now, UpdatedAt: now,
		}}}},
		Sessions: &ag19MockSessionRepo{mockSessionRepo: mockSessionRepo{sessions: []schema.SessionView{{
			ID: "dev-empty", Mode: "DEV", State: schema.SessionStateBlocked,
			Workspace: "/ws", ActiveRootID: "r-empty-ev", ViolationCount: 3, Events: nil,
		}}}},
	}, "r-empty-ev")

	polEmpty := findPolicyGuardrail(t, findStage(t, detEmptyEv.Pipeline, "dev").Guardrails)
	if polEmpty.Status != schema.GuardrailCheckApplied || polEmpty.RuleName != "" || polEmpty.Detail != "규칙 0건 활성 · 정책 차단 3건" {
		t.Errorf("empty-events DENY guardrail mismatch: %+v", polEmpty)
	}

	// 3. Mixed ALLOW/DENY events -> RuleName picks latest DENY rule (ignoring trailing ALLOW)
	mixedEvents := []schema.SessionEvent{
		{Timestamp: now.Add(-3 * time.Second), Decision: "deny", Tool: "edit_file", Target: "a.go", RuleName: "old-deny-rule"},
		{Timestamp: now.Add(-2 * time.Second), Decision: "DENY", Tool: "edit_file", Target: "b.go", RuleName: "latest-deny-rule"},
		{Timestamp: now.Add(-1 * time.Second), Decision: "allow", Tool: "read_file", Target: "c.go", RuleName: "allow-rule"},
	}
	detMixed := getDetailOrFail(t, contract.VaultRepos{
		Handoffs: &ag19MockHandoffRepo{mockHandoffRepo: mockHandoffRepo{messages: []schema.Message{{
			ID: "m1", RootID: "r-mixed-ev", Type: "task", Status: "sent",
			From: schema.NodeRef{Mode: "plan"}, To: schema.NodeRef{Mode: "dev", SessionID: "dev-mixed"},
			Summary: "Mixed events", CreatedAt: now, UpdatedAt: now,
		}}}},
		Sessions: &ag19MockSessionRepo{mockSessionRepo: mockSessionRepo{sessions: []schema.SessionView{{
			ID: "dev-mixed", Mode: "DEV", State: schema.SessionStateBlocked,
			Workspace: "/ws", ActiveRootID: "r-mixed-ev", ViolationCount: 2, Events: mixedEvents,
		}}}},
	}, "r-mixed-ev")

	polMixed := findPolicyGuardrail(t, findStage(t, detMixed.Pipeline, "dev").Guardrails)
	if polMixed.Status != schema.GuardrailCheckApplied || polMixed.RuleName != "latest-deny-rule" {
		t.Errorf("mixed events policy guardrail want applied & latest-deny-rule, got %+v", polMixed)
	}
}
