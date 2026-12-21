package service

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"guard/internal/adapters/web/contract"
	"guard/internal/adapters/web/contract/schema"
)

var defaultBasePipelineModes = []string{"plan", "dev", "test", "review"}

type pipelineBuildInput struct {
	RootID         string
	ThreadStatus   string
	Messages       []schema.Message // chronological order (oldest -> newest)
	ActiveSessions []schema.SessionView
	MsgRootByID    map[string]string
	WorkflowGates  *schema.ThreadGateStatusResponse
	WorkflowPolicy *schema.WorkflowPolicyResponse
	Semantics      *schema.ModeSemanticsResponse
	PolicySnapshot *contract.PolicySnapshot
	IncludeDetail  bool
	Now            time.Time
}

type indexedThreadMessages struct {
	sentByMode           map[string][]schema.Message
	recvByMode           map[string][]schema.Message
	latestMsgByMode      map[string]schema.Message
	pendingToMode        map[string]schema.Message
	latestPendingMsg     *schema.Message
	latestThreadMsg      *schema.Message
	hasPendingEscalation bool
}

type stageTracker struct {
	totalDenyCount        int
	firstBlockedStage     string
	firstPausedStage      string
	firstRunningStage     string
	firstInvalidatedStage string
	latestPassedStage     string
}

func buildThreadPipeline(in pipelineBuildInput) *schema.ThreadPipelineSummary {
	now := in.Now
	if now.IsZero() {
		now = time.Now()
	}

	sessModeByID := buildSessionModeIndex(in.ActiveSessions)
	orderedModes := collectOrderedPipelineModes(in.Messages, sessModeByID, in.WorkflowPolicy, in.Semantics)
	idx := indexThreadMessages(in.Messages, sessModeByID, len(orderedModes))
	gateByMode := indexGatesByMode(in.WorkflowGates)

	stages := make([]schema.PipelineStageNode, 0, len(orderedModes))
	var tracker stageTracker

	for _, mode := range orderedModes {
		node := buildPipelineStageNode(mode, in, idx, gateByMode, now)
		tracker.record(node)
		stages = append(stages, node)
	}

	attentionLevel, attentionReason, focusStage := derivePipelineAttention(in.ThreadStatus, idx, tracker, orderedModes)

	return &schema.ThreadPipelineSummary{
		AttentionLevel:  attentionLevel,
		AttentionReason: attentionReason,
		HasEscalation:   in.ThreadStatus != threadStatusClosed && idx.hasPendingEscalation,
		TotalDenyCount:  tracker.totalDenyCount,
		FocusStage:      focusStage,
		Stages:          stages,
	}
}

func indexThreadMessages(msgs []schema.Message, sessModeByID map[string]string, capHint int) indexedThreadMessages {
	res := indexedThreadMessages{
		sentByMode:      make(map[string][]schema.Message, capHint),
		recvByMode:      make(map[string][]schema.Message, capHint),
		latestMsgByMode: make(map[string]schema.Message, capHint),
		pendingToMode:   make(map[string]schema.Message),
	}
	for _, msg := range msgs {
		fromMode := resolveTargetMode(msg.From, sessModeByID)
		toMode := resolveTargetMode(msg.To, sessModeByID)
		if fromMode != "" {
			res.sentByMode[fromMode] = append(res.sentByMode[fromMode], msg)
			res.latestMsgByMode[fromMode] = msg
		}
		if toMode != "" {
			res.recvByMode[toMode] = append(res.recvByMode[toMode], msg)
			res.latestMsgByMode[toMode] = msg
		}
		if msg.Status == statusPendingApproval {
			mCopy := msg
			res.latestPendingMsg = &mCopy
			if toMode != "" {
				res.pendingToMode[toMode] = msg
			}
			if msg.Details != nil && msg.Details.Escalation {
				res.hasPendingEscalation = true
			}
		}
	}
	if len(msgs) > 0 {
		last := msgs[len(msgs)-1]
		res.latestThreadMsg = &last
	}
	return res
}

func buildSessionModeIndex(activeSessions []schema.SessionView) map[string]string {
	m := make(map[string]string, len(activeSessions))
	for _, s := range activeSessions {
		if mode := normalizePipelineMode(s.Mode); mode != "" {
			m[s.ID] = mode
		}
	}
	return m
}

func resolveTargetMode(to schema.NodeRef, sessModeByID map[string]string) string {
	if mode := normalizePipelineMode(to.Mode); mode != "" {
		return mode
	}
	if sid := strings.TrimSpace(to.SessionID); sid != "" {
		return sessModeByID[sid]
	}
	return ""
}

func indexGatesByMode(wfGates *schema.ThreadGateStatusResponse) map[string]schema.WorkflowGateStatusView {
	gateByMode := make(map[string]schema.WorkflowGateStatusView)
	if wfGates == nil || !wfGates.Enabled {
		return gateByMode
	}
	for _, g := range wfGates.Gates {
		if gm := normalizePipelineMode(g.From); gm != "" {
			gateByMode[gm] = g
		}
	}
	return gateByMode
}

func buildPipelineStageNode(
	mode string,
	in pipelineBuildInput,
	idx indexedThreadMessages,
	gateByMode map[string]schema.WorkflowGateStatusView,
	now time.Time,
) schema.PipelineStageNode {
	node := schema.PipelineStageNode{
		Mode:  mode,
		State: schema.PipelineStageIdle,
	}
	if lm, ok := idx.latestMsgByMode[mode]; ok {
		node.LatestMessageID = lm.ID
	}

	gate, hasGate := gateByMode[mode]
	if hasGate {
		node.GateName = gate.Name
		node.GateInvalidated = gate.Invalidated
	}

	var (
		boundSess    *schema.SessionView
		sessSwitched bool
	)
	if in.ThreadStatus != threadStatusClosed {
		boundSess, sessSwitched = findBoundSessionForStage(mode, in.RootID, idx.sentByMode[mode], idx.recvByMode[mode], in.ActiveSessions, in.MsgRootByID)
		if boundSess != nil {
			node.SessionID = boundSess.ID
			effAct, effTool := effectiveActivity(*boundSess, now)
			if effAct == schema.ActivityStateWorking {
				node.ActiveTool = effTool
			}
			if boundSess.ViolationCount > 0 {
				node.DenyCount = boundSess.ViolationCount
			}
		}
	}

	var latestModeMsg *schema.Message
	if lm, ok := idx.latestMsgByMode[mode]; ok {
		lmCopy := lm
		latestModeMsg = &lmCopy
	}

	pendingMsg, hasPendingForMode := idx.pendingToMode[mode]
	node.State, node.Reason = deriveStageState(stageStateContext{
		Mode:              mode,
		ThreadStatus:      in.ThreadStatus,
		SentMsgs:          idx.sentByMode[mode],
		RecvMsgs:          idx.recvByMode[mode],
		LatestModeMsg:     latestModeMsg,
		LatestThreadMsg:   idx.latestThreadMsg,
		HasPendingForMode: hasPendingForMode,
		PendingMsg:        pendingMsg,
		HasGate:           hasGate,
		Gate:              gate,
		BoundSession:      boundSess,
		Now:               now,
	})

	if in.IncludeDetail {
		node.Guardrails = buildStageGuardrails(stageGuardrailInput{
			Mode:            mode,
			ThreadStatus:    in.ThreadStatus,
			SentMsgs:        idx.sentByMode[mode],
			RecvMsgs:        idx.recvByMode[mode],
			HasGate:         hasGate,
			Gate:            gate,
			WorkflowGates:   in.WorkflowGates,
			BoundSession:    boundSess,
			SessionSwitched: sessSwitched,
			PolicySnapshot:  in.PolicySnapshot,
			Semantics:       in.Semantics,
		})
		node.Artifact = buildStageArtifact(idx.sentByMode[mode])
	}
	return node
}

func (t *stageTracker) record(node schema.PipelineStageNode) {
	t.totalDenyCount += node.DenyCount
	switch node.State {
	case schema.PipelineStageBlocked:
		if t.firstBlockedStage == "" || (t.firstBlockedStage == "human" && node.Mode != "human") {
			t.firstBlockedStage = node.Mode
		}
	case schema.PipelineStagePaused:
		if t.firstPausedStage == "" {
			t.firstPausedStage = node.Mode
		}
	case schema.PipelineStageRunning:
		if t.firstRunningStage == "" {
			t.firstRunningStage = node.Mode
		}
	case schema.PipelineStageInvalidated:
		if t.firstInvalidatedStage == "" {
			t.firstInvalidatedStage = node.Mode
		}
	case schema.PipelineStagePassed:
		t.latestPassedStage = node.Mode
	}
}

func derivePipelineAttention(
	threadStatus string,
	idx indexedThreadMessages,
	tracker stageTracker,
	orderedModes []string,
) (schema.AttentionLevel, string, string) {
	level := schema.AttentionNone
	reason := ""
	focusStage := ""

	if threadStatus != threadStatusClosed {
		switch {
		case tracker.firstBlockedStage != "" || idx.hasPendingEscalation || tracker.totalDenyCount > 0:
			level = schema.AttentionBlocked
			reason = blockedAttentionReason(idx.hasPendingEscalation, tracker.totalDenyCount)
			focusStage = tracker.firstBlockedStage
			if focusStage == "" && idx.hasPendingEscalation {
				focusStage = "human"
			}
		case tracker.firstPausedStage != "":
			level = schema.AttentionWait
			reason = pausedAttentionReason(tracker.firstPausedStage, idx.pendingToMode)
			focusStage = tracker.firstPausedStage
		case idx.latestPendingMsg != nil:
			level = schema.AttentionWait
			if len(idx.latestPendingMsg.Targets) > 0 {
				reason = "승인 대기 · Scope Lock"
			} else {
				reason = "승인 대기"
			}
		}
	}

	if focusStage == "" {
		focusStage = fallbackFocusStage(tracker, orderedModes)
	}
	return level, reason, focusStage
}

func blockedAttentionReason(hasPendingEscalation bool, totalDenyCount int) string {
	switch {
	case hasPendingEscalation:
		return "ESCALATION"
	case totalDenyCount > 0:
		return fmt.Sprintf("DENY %d", totalDenyCount)
	default:
		return "반려됨"
	}
}

func pausedAttentionReason(pausedStage string, pendingToMode map[string]schema.Message) string {
	pMsg, ok := pendingToMode[pausedStage]
	if !ok {
		return "세션 일시정지"
	}
	switch {
	case pausedStage == "human":
		return "최종 보고"
	case len(pMsg.Targets) > 0:
		return "승인 대기 · Scope Lock"
	default:
		return "승인 대기"
	}
}

func fallbackFocusStage(tracker stageTracker, orderedModes []string) string {
	switch {
	case tracker.firstRunningStage != "":
		return tracker.firstRunningStage
	case tracker.firstInvalidatedStage != "":
		return tracker.firstInvalidatedStage
	case tracker.latestPassedStage != "":
		return tracker.latestPassedStage
	case len(orderedModes) > 0:
		return orderedModes[0]
	default:
		return ""
	}
}

type stageStateContext struct {
	Mode              string
	ThreadStatus      string
	SentMsgs          []schema.Message
	RecvMsgs          []schema.Message
	LatestModeMsg     *schema.Message
	LatestThreadMsg   *schema.Message
	HasPendingForMode bool
	PendingMsg        schema.Message
	HasGate           bool
	Gate              schema.WorkflowGateStatusView
	BoundSession      *schema.SessionView
	Now               time.Time
}

// deriveStageState applies strict state priority:
// blocked > invalidated > paused > running > passed > idle.
func deriveStageState(ctx stageStateContext) (schema.PipelineStageState, string) {
	if reason, ok := deriveBlockedReason(ctx); ok {
		return schema.PipelineStageBlocked, reason
	}
	if ctx.HasGate && ctx.Gate.Applicable && ctx.Gate.Invalidated && !ctx.Gate.Satisfied {
		return schema.PipelineStageInvalidated, fmt.Sprintf("관문 %s 무효화됨", ctx.Gate.Name)
	}
	if reason, ok := derivePausedReason(ctx); ok {
		return schema.PipelineStagePaused, reason
	}
	if reason, ok := deriveRunningReason(ctx); ok {
		return schema.PipelineStageRunning, reason
	}
	if reason, ok := derivePassedReason(ctx); ok {
		return schema.PipelineStagePassed, reason
	}
	return schema.PipelineStageIdle, ""
}

func deriveBlockedReason(ctx stageStateContext) (string, bool) {
	if ctx.ThreadStatus == threadStatusClosed {
		return "", false
	}
	if ctx.Mode == "human" {
		if ctx.HasPendingForMode && ctx.PendingMsg.Details != nil && ctx.PendingMsg.Details.Escalation {
			return "에스컬레이션 판단 대기", true
		}
		return "", false
	}
	if ctx.BoundSession != nil {
		if ctx.BoundSession.ViolationCount > 0 {
			return fmt.Sprintf("정책 위반 DENY %d건", ctx.BoundSession.ViolationCount), true
		}
		if countTrailingDenies(ctx.BoundSession.Events) >= consecutiveDenyBlockTrigger {
			return "연속 정책 차단(DENY)", true
		}
	}
	if len(ctx.SentMsgs) > 0 {
		lastSent := ctx.SentMsgs[len(ctx.SentMsgs)-1]
		if lastSent.Status == statusRejected &&
			(ctx.LatestModeMsg == nil || ctx.LatestModeMsg.ID == lastSent.ID) {
			return "핸드오프 반려됨", true
		}
	}
	return "", false
}

func derivePausedReason(ctx stageStateContext) (string, bool) {
	if ctx.ThreadStatus == threadStatusClosed {
		return "", false
	}
	if ctx.HasPendingForMode {
		switch {
		case ctx.Mode == "human":
			return "최종 보고 확인 대기", true
		case len(ctx.PendingMsg.Targets) > 0:
			return "승인 대기 · Scope Lock", true
		default:
			return "전달 승인 대기", true
		}
	}
	if ctx.BoundSession != nil && ctx.BoundSession.Paused {
		if reason := strings.TrimSpace(ctx.BoundSession.PauseReason); reason != "" {
			return reason, true
		}
		return "세션 일시정지", true
	}
	return "", false
}

func deriveRunningReason(ctx stageStateContext) (string, bool) {
	if ctx.ThreadStatus == threadStatusClosed || ctx.Mode == "human" {
		return "", false
	}
	if ctx.BoundSession != nil && effectiveActivityState(*ctx.BoundSession, ctx.Now) == schema.ActivityStateWorking {
		if ctx.BoundSession.CurrentTool != "" {
			return fmt.Sprintf("도구 실행 중 (%s)", ctx.BoundSession.CurrentTool), true
		}
		return "작업 수행 중", true
	}
	if ctx.LatestThreadMsg != nil &&
		ctx.LatestThreadMsg.Status == statusSent &&
		normalizePipelineMode(ctx.LatestThreadMsg.To.Mode) == ctx.Mode {
		return "작업 수신 및 진행 중", true
	}
	return "", false
}

func derivePassedReason(ctx stageStateContext) (string, bool) {
	if ctx.Mode == "human" {
		if ctx.ThreadStatus == threadStatusClosed {
			return "종료 완료", true
		}
		for _, m := range ctx.RecvMsgs {
			if m.Status == statusSent {
				return "운영자 확인 완료", true
			}
		}
		return "", false
	}
	if ctx.HasGate && ctx.Gate.Applicable && ctx.Gate.Satisfied && !ctx.Gate.Invalidated {
		return fmt.Sprintf("관문 %s 통과", ctx.Gate.Name), true
	}
	for _, m := range ctx.SentMsgs {
		if m.Status == statusSent || m.Status == statusPendingApproval {
			return "단계 전달 완료", true
		}
	}
	return "", false
}

type stageGuardrailInput struct {
	Mode            string
	ThreadStatus    string
	SentMsgs        []schema.Message
	RecvMsgs        []schema.Message
	HasGate         bool
	Gate            schema.WorkflowGateStatusView
	WorkflowGates   *schema.ThreadGateStatusResponse
	BoundSession    *schema.SessionView
	SessionSwitched bool
	PolicySnapshot  *contract.PolicySnapshot
	Semantics       *schema.ModeSemanticsResponse
}

func buildStageGuardrails(in stageGuardrailInput) []schema.StageGuardrailCheck {
	checks := make([]schema.StageGuardrailCheck, 0, 8)
	if g, ok := buildWorkflowGateGuardrail(in); ok {
		checks = append(checks, g)
	}
	if g, ok := buildApprovalGuardrail(in); ok {
		checks = append(checks, g)
	}
	if g, ok := buildScopeLockGuardrail(in); ok {
		checks = append(checks, g)
	}
	checks = append(checks, buildPolicyGuardrails(in)...)
	checks = append(checks, buildSemanticGuardrails(in)...)
	return checks
}

func buildWorkflowGateGuardrail(in stageGuardrailInput) (schema.StageGuardrailCheck, bool) {
	if in.WorkflowGates == nil || !in.WorkflowGates.Enabled {
		return schema.StageGuardrailCheck{}, false
	}
	if !in.HasGate {
		if len(in.SentMsgs) == 0 {
			return schema.StageGuardrailCheck{}, false
		}
		return schema.StageGuardrailCheck{
			Kind:     schema.GuardrailDeterministic,
			Category: "workflow_gate",
			Label:    "워크플로우 전이 (AG-17)",
			Status:   schema.GuardrailCheckApplied,
			Detail:   fmt.Sprintf("v%d 전이 규칙 검증 통과", in.WorkflowGates.Version),
		}, true
	}
	switch {
	case !in.Gate.Applicable:
		return schema.StageGuardrailCheck{}, false
	case in.Gate.Invalidated && !in.Gate.Satisfied:
		return schema.StageGuardrailCheck{
			Kind:     schema.GuardrailDeterministic,
			Category: "workflow_gate",
			Label:    "워크플로우 관문 (AG-17)",
			Status:   schema.GuardrailCheckViolated,
			Detail:   fmt.Sprintf("관문 '%s' 무효화됨 — 재검증 필요", in.Gate.Name),
		}, true
	case in.Gate.Satisfied:
		return schema.StageGuardrailCheck{
			Kind:     schema.GuardrailDeterministic,
			Category: "workflow_gate",
			Label:    "워크플로우 관문 (AG-17)",
			Status:   schema.GuardrailCheckApplied,
			Detail:   fmt.Sprintf("관문 '%s' 충족 (SQLite 영속)", in.Gate.Name),
		}, true
	default:
		return schema.StageGuardrailCheck{
			Kind:     schema.GuardrailDeterministic,
			Category: "workflow_gate",
			Label:    "워크플로우 관문 (AG-17)",
			Status:   schema.GuardrailCheckPending,
			Detail:   fmt.Sprintf("관문 '%s' 미충족 (대기 중)", in.Gate.Name),
		}, true
	}
}

func buildApprovalGuardrail(in stageGuardrailInput) (schema.StageGuardrailCheck, bool) {
	var refMsg *schema.Message
	if in.Mode == "human" && len(in.RecvMsgs) > 0 {
		m := in.RecvMsgs[len(in.RecvMsgs)-1]
		refMsg = &m
	} else if len(in.SentMsgs) > 0 {
		m := in.SentMsgs[len(in.SentMsgs)-1]
		refMsg = &m
	}
	if refMsg == nil {
		return schema.StageGuardrailCheck{}, false
	}

	switch deriveApprovalMode(*refMsg) {
	case "pending":
		return schema.StageGuardrailCheck{
			Kind:     schema.GuardrailDeterministic,
			Category: "trust_approval",
			Label:    "승인 게이트 (AG-11)",
			Status:   schema.GuardrailCheckPending,
			Detail:   "운영자 수동 승인 대기 중",
		}, true
	case "rejected":
		return schema.StageGuardrailCheck{
			Kind:     schema.GuardrailDeterministic,
			Category: "trust_approval",
			Label:    "승인 게이트 (AG-11)",
			Status:   schema.GuardrailCheckViolated,
			Detail:   "운영자 반려 처리됨",
		}, true
	case "auto":
		return schema.StageGuardrailCheck{
			Kind:     schema.GuardrailDeterministic,
			Category: "trust_approval",
			Label:    "승인 게이트 (AG-11)",
			Status:   schema.GuardrailCheckApplied,
			Detail:   "HOTL 자동 승인 규칙 통과",
		}, true
	default:
		return schema.StageGuardrailCheck{
			Kind:     schema.GuardrailDeterministic,
			Category: "trust_approval",
			Label:    "승인 게이트 (AG-11)",
			Status:   schema.GuardrailCheckApplied,
			Detail:   "운영자 수동 승인 통과",
		}, true
	}
}

func buildScopeLockGuardrail(in stageGuardrailInput) (schema.StageGuardrailCheck, bool) {
	var scopePaths []string
	if in.BoundSession != nil && len(in.BoundSession.AllowedWritePaths) > 0 {
		scopePaths = in.BoundSession.AllowedWritePaths
	} else if len(in.RecvMsgs) > 0 {
		if targets := in.RecvMsgs[len(in.RecvMsgs)-1].Targets; len(targets) > 0 {
			scopePaths = targets
		}
	}
	if len(scopePaths) == 0 {
		return schema.StageGuardrailCheck{}, false
	}
	return schema.StageGuardrailCheck{
		Kind:     schema.GuardrailDeterministic,
		Category: "scope_lock",
		Label:    "Scope Lock 대상",
		Status:   schema.GuardrailCheckApplied,
		Detail:   fmt.Sprintf("허용 쓰기 경로 %d건 지정", len(scopePaths)),
	}, true
}

func buildPolicyGuardrails(in stageGuardrailInput) []schema.StageGuardrailCheck {
	if in.Mode == "human" {
		return nil
	}
	out := make([]schema.StageGuardrailCheck, 0, 2)
	ruleCount := countPolicyRulesForMode(in.PolicySnapshot, in.Mode)

	switch {
	case in.ThreadStatus == threadStatusClosed:
		out = append(out, schema.StageGuardrailCheck{
			Kind:     schema.GuardrailDeterministic,
			Category: "policy",
			Label:    "정책 샌드박스 (guard-policy.yaml)",
			Status:   schema.GuardrailCheckUnobserved,
			Detail:   fmt.Sprintf("현재 워크스페이스 정책 기준 (규칙 %d건) · 실시간 세션 종료", ruleCount),
		})
	case in.BoundSession != nil && !in.SessionSwitched:
		if in.BoundSession.ViolationCount > 0 {
			out = append(out, schema.StageGuardrailCheck{
				Kind:     schema.GuardrailDeterministic,
				Category: "policy",
				Label:    "정책 샌드박스 (guard-policy.yaml)",
				Status:   schema.GuardrailCheckViolated,
				Detail:   fmt.Sprintf("규칙 %d건 활성 · DENY %d건 발생", ruleCount, in.BoundSession.ViolationCount),
				RuleName: lastDenyRuleName(in.BoundSession.Events),
			})
		} else {
			out = append(out, schema.StageGuardrailCheck{
				Kind:     schema.GuardrailDeterministic,
				Category: "policy",
				Label:    "정책 샌드박스 (guard-policy.yaml)",
				Status:   schema.GuardrailCheckApplied,
				Detail:   fmt.Sprintf("규칙 %d건 활성 · DENY 0건", ruleCount),
			})
		}
	case len(in.SentMsgs) > 0 || len(in.RecvMsgs) > 0:
		reason := "세션 종료"
		if in.SessionSwitched {
			reason = "타 스레드 전환"
		}
		out = append(out, schema.StageGuardrailCheck{
			Kind:     schema.GuardrailDeterministic,
			Category: "policy",
			Label:    "정책 샌드박스 (guard-policy.yaml)",
			Status:   schema.GuardrailCheckUnobserved,
			Detail:   fmt.Sprintf("미관측 (%s — 실시간 기록 미보존 · 규칙 %d건)", reason, ruleCount),
		})
	}

	if in.ThreadStatus != threadStatusClosed && in.BoundSession != nil && !in.SessionSwitched && len(in.BoundSession.Events) > 0 {
		out = append(out, schema.StageGuardrailCheck{
			Kind:     schema.GuardrailDeterministic,
			Category: "tool_exec_hint",
			Label:    "최근 도구 호출 참고",
			Status:   schema.GuardrailCheckApplied,
			Detail:   fmt.Sprintf("활성 세션 최근 %d건 관측 (링버퍼 참고)", len(in.BoundSession.Events)),
		})
	}
	return out
}

func buildSemanticGuardrails(in stageGuardrailInput) []schema.StageGuardrailCheck {
	out := make([]schema.StageGuardrailCheck, 0, 3)

	if in.Mode != "human" && in.Semantics != nil {
		if spec, ok := lookupModeSemantics(in.Semantics.Effective.Modes, in.Mode); ok {
			label := "모드 시맨틱 (AG-16)"
			if title := strings.TrimSpace(spec.Title); title != "" {
				label = fmt.Sprintf("모드 시맨틱 · %s", title)
			}
			detail := strings.TrimSpace(spec.Role)
			if len(spec.ExitCriteria) > 0 {
				detail = strings.Join(spec.ExitCriteria, " · ")
			}
			out = append(out, schema.StageGuardrailCheck{
				Kind:     schema.GuardrailSemantic,
				Category: "mode_semantics",
				Label:    label,
				Status:   schema.GuardrailCheckApplied,
				Detail:   truncateRunes(detail, 180),
			})
		}
	}

	if directive := latestApproveComment(in.RecvMsgs, in.SentMsgs); directive != "" {
		out = append(out, schema.StageGuardrailCheck{
			Kind:     schema.GuardrailSemantic,
			Category: "directive",
			Label:    "운영자 지시어 (AG-14)",
			Status:   schema.GuardrailCheckApplied,
			Detail:   truncateRunes(directive, 180),
		})
	}

	if len(in.SentMsgs) > 0 {
		latestSent := in.SentMsgs[len(in.SentMsgs)-1]
		out = append(out, schema.StageGuardrailCheck{
			Kind:     schema.GuardrailSemantic,
			Category: "ai_report",
			Label:    "AI 단계 보고 요약",
			Status:   schema.GuardrailCheckApplied,
			Detail:   truncateRunes(strings.TrimSpace(latestSent.Summary), 180),
		})
	}
	return out
}

func buildStageArtifact(sentMsgs []schema.Message) *schema.StageArtifact {
	if len(sentMsgs) == 0 {
		return nil
	}
	latest := sentMsgs[len(sentMsgs)-1]
	return &schema.StageArtifact{
		MessageID:      latest.ID,
		FromMode:       normalizePipelineMode(latest.From.Mode),
		ToMode:         normalizePipelineMode(latest.To.Mode),
		HandoffType:    latest.Type,
		Status:         latest.Status,
		AttemptCount:   len(sentMsgs),
		Description:    strings.TrimSpace(latest.Summary),
		DetailsSummary: extractArtifactDetailsSummary(latest),
		References:     cloneStrings(latest.References),
		Targets:        cloneStrings(latest.Targets),
		ApproveComment: strings.TrimSpace(latest.ApproveComment),
		ApprovalMode:   deriveApprovalMode(latest),
		BoardPath:      latest.BoardPath,
	}
}

func buildSensitiveBoundary(gitDiff schema.GitDiffStat, msgs []schema.Message) *schema.SensitiveBoundarySummary {
	tagSet := make(map[string]bool)
	pathSet := make(map[string]bool)
	var sensitivePaths []string

	checkPath := func(raw string) {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			return
		}
		p := strings.TrimPrefix(filepath.ToSlash(filepath.Clean(trimmed)), "./")
		if p == "" || p == "." {
			return
		}
		tags := classifySensitivePath(p)
		if len(tags) == 0 {
			return
		}
		for _, t := range tags {
			tagSet[t] = true
		}
		if !pathSet[p] {
			pathSet[p] = true
			sensitivePaths = append(sensitivePaths, p)
		}
	}

	for _, f := range gitDiff.Files {
		checkPath(f)
	}
	for _, msg := range msgs {
		for _, t := range msg.Targets {
			checkPath(t)
		}
	}

	orderedTags := make([]string, 0, len(tagSet))
	for _, candidate := range []string{"contract", "policy", "tokens"} {
		if tagSet[candidate] {
			orderedTags = append(orderedTags, candidate)
		}
	}
	sort.Strings(sensitivePaths)

	return &schema.SensitiveBoundarySummary{
		TouchedFilesCount: len(gitDiff.Files),
		BoundaryTags:      orderedTags,
		SensitivePaths:    sensitivePaths,
	}
}

func classifySensitivePath(slashPath string) []string {
	lower := strings.ToLower(strings.TrimSpace(slashPath))
	base := filepath.Base(lower)
	var tags []string

	isContract := strings.Contains(lower, "/contract/") ||
		strings.HasPrefix(lower, "contract/") ||
		strings.HasPrefix(lower, "web/src/contract/") ||
		base == "model.go" ||
		base == "contract.go" ||
		base == "contract_check_test.go"
	if isContract {
		tags = append(tags, "contract")
	}
	if base == "guard-policy.yaml" {
		tags = append(tags, "policy")
	}
	if strings.HasSuffix(lower, "web/src/styles/tokens.css") || base == "tokens.css" {
		tags = append(tags, "tokens")
	}
	return tags
}

func collectOrderedPipelineModes(
	msgs []schema.Message,
	sessModeByID map[string]string,
	wf *schema.WorkflowPolicyResponse,
	sem *schema.ModeSemanticsResponse,
) []string {
	seen := make(map[string]bool, 8)
	out := make([]string, 0, 8)

	addMode := func(raw string) {
		m := normalizePipelineMode(raw)
		if m == "" || m == "all" || m == "human" || m == "user" || seen[m] {
			return
		}
		seen[m] = true
		out = append(out, m)
	}

	for _, base := range defaultBasePipelineModes {
		addMode(base)
	}
	if wf != nil {
		for _, m := range wf.AvailableModes {
			addMode(m)
		}
	}
	if sem != nil {
		for _, m := range sem.AvailableModes {
			addMode(m)
		}
	}
	for _, msg := range msgs {
		addMode(resolveTargetMode(msg.From, sessModeByID))
		addMode(resolveTargetMode(msg.To, sessModeByID))
	}

	out = append(out, "human")
	return out
}

func normalizePipelineMode(raw string) string {
	return strings.ToLower(strings.TrimSpace(raw))
}

// findBoundSessionForStage returns an active session bound to this thread & stage,
// or (nil, true) if the stage's known session has switched to a different thread.
func findBoundSessionForStage(
	mode string,
	rootID string,
	sentMsgs []schema.Message,
	recvMsgs []schema.Message,
	activeSessions []schema.SessionView,
	msgRootByID map[string]string,
) (bound *schema.SessionView, switched bool) {
	if mode == "human" || len(activeSessions) == 0 {
		return nil, false
	}

	byID := make(map[string]schema.SessionView, len(activeSessions))
	for _, s := range activeSessions {
		byID[s.ID] = s
	}

	if sess, sw, found := matchSessionFromMessages(sentMsgs, true, rootID, byID, msgRootByID); found {
		return sess, sw
	}
	if sess, sw, found := matchSessionFromMessages(recvMsgs, false, rootID, byID, msgRootByID); found {
		return sess, sw
	}

	for _, sess := range activeSessions {
		if normalizePipelineMode(sess.Mode) == mode && resolveSessionActiveRoot(sess, msgRootByID) == rootID {
			cp := sess
			return &cp, false
		}
	}
	return nil, false
}

func matchSessionFromMessages(
	msgs []schema.Message,
	useFrom bool,
	rootID string,
	byID map[string]schema.SessionView,
	msgRootByID map[string]string,
) (*schema.SessionView, bool, bool) {
	for i := len(msgs) - 1; i >= 0; i-- {
		sid := strings.TrimSpace(msgs[i].To.SessionID)
		if useFrom {
			sid = strings.TrimSpace(msgs[i].From.SessionID)
		}
		if sid == "" {
			continue
		}
		sess, ok := byID[sid]
		if !ok {
			continue
		}
		activeRoot := resolveSessionActiveRoot(sess, msgRootByID)
		if activeRoot != "" && activeRoot != rootID {
			return nil, true, true
		}
		if !useFrom && activeRoot != rootID {
			continue
		}
		cp := sess
		return &cp, false, true
	}
	return nil, false, false
}

func resolveSessionActiveRoot(sess schema.SessionView, msgRootByID map[string]string) string {
	if strings.TrimSpace(sess.ActiveRootID) != "" {
		return strings.TrimSpace(sess.ActiveRootID)
	}
	if sess.ActiveHandoffID != "" && msgRootByID != nil {
		return msgRootByID[sess.ActiveHandoffID]
	}
	return ""
}

func countPolicyRulesForMode(snap *contract.PolicySnapshot, mode string) int {
	if snap == nil {
		return 0
	}
	count := 0
	for _, rule := range snap.Rules {
		if ruleMatchesSessionMode(rule.Mode, mode) {
			count++
		}
	}
	return count
}

func lastDenyRuleName(events []schema.SessionEvent) string {
	for i := len(events) - 1; i >= 0; i-- {
		if strings.EqualFold(strings.TrimSpace(events[i].Decision), "deny") &&
			strings.TrimSpace(events[i].RuleName) != "" {
			return strings.TrimSpace(events[i].RuleName)
		}
	}
	return ""
}

func lookupModeSemantics(modes map[string]schema.ModeSemanticSpecView, target string) (schema.ModeSemanticSpecView, bool) {
	for k, v := range modes {
		if normalizePipelineMode(k) == target {
			return v, true
		}
	}
	return schema.ModeSemanticSpecView{}, false
}

func latestApproveComment(recvMsgs, sentMsgs []schema.Message) string {
	for i := len(recvMsgs) - 1; i >= 0; i-- {
		if c := strings.TrimSpace(recvMsgs[i].ApproveComment); c != "" {
			return c
		}
	}
	for i := len(sentMsgs) - 1; i >= 0; i-- {
		if c := strings.TrimSpace(sentMsgs[i].ApproveComment); c != "" {
			return c
		}
	}
	return ""
}

func deriveApprovalMode(msg schema.Message) string {
	switch msg.Status {
	case statusPendingApproval:
		return "pending"
	case statusRejected:
		return "rejected"
	}
	for _, tr := range msg.History {
		if tr.To != statusSent {
			continue
		}
		actor := strings.ToLower(strings.TrimSpace(tr.Actor))
		note := strings.ToLower(strings.TrimSpace(tr.Note))
		if strings.Contains(actor, "auto") || strings.Contains(actor, "hotl") || strings.Contains(note, "auto-approved") || strings.Contains(note, "auto approve") {
			return "auto"
		}
		return "manual"
	}
	return "manual"
}

func extractArtifactDetailsSummary(msg schema.Message) string {
	if msg.Details != nil {
		switch {
		case strings.TrimSpace(msg.Details.Goal) != "":
			return truncateRunes(strings.TrimSpace(msg.Details.Goal), 180)
		case strings.TrimSpace(msg.Details.ChangesSummary) != "":
			return truncateRunes(strings.TrimSpace(msg.Details.ChangesSummary), 180)
		case strings.TrimSpace(msg.Details.Expected) != "":
			return truncateRunes(strings.TrimSpace(msg.Details.Expected), 180)
		}
	}
	for _, line := range strings.Split(msg.Payload, "\n") {
		trimmed := strings.TrimSpace(strings.TrimLeft(line, "#-* "))
		if trimmed != "" {
			return truncateRunes(trimmed, 180)
		}
	}
	return ""
}

func truncateRunes(s string, maxLen int) string {
	runes := []rune(s)
	if len(runes) <= maxLen {
		return s
	}
	return string(runes[:maxLen-1]) + "…"
}

func cloneStrings(src []string) []string {
	if len(src) == 0 {
		return nil
	}
	cp := make([]string, len(src))
	copy(cp, src)
	return cp
}

func attentionSortRank(level schema.AttentionLevel) int {
	switch level {
	case schema.AttentionBlocked:
		return 0
	case schema.AttentionWait:
		return 1
	default:
		return 2
	}
}
