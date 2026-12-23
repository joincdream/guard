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

const (
	listThreadsMaxVisibleSteps = 20
	maxArtifactPayloadRunes    = 16000
)

type pipelineBuildInput struct {
	RootID         string
	ThreadStatus   string
	Messages       []schema.Message // chronological order (oldest -> newest)
	ActiveSessions []schema.SessionView
	MsgRootByID    map[string]string
	WorkflowGates  *schema.ThreadGateStatusResponse
	Semantics      *schema.ModeSemanticsResponse
	PolicySnapshot *contract.PolicySnapshot
	IncludeDetail  bool
	Now            time.Time
}

type stepDraft struct {
	stepIndex         int
	stepID            string
	mode              string
	incomingMsg       *schema.Message
	outgoingMsg       *schema.Message
	outgoingHasTarget bool
}

type stepTracker struct {
	totalDenyCount       int
	hasPendingEscalation bool
	blockedStep          *schema.PipelineStageNode
	pausedStep           *schema.PipelineStageNode
	pausedPendingMsg     *schema.Message
}

func buildThreadPipeline(in pipelineBuildInput) *schema.ThreadPipelineSummary {
	now := in.Now
	if now.IsZero() {
		now = time.Now()
	}

	sessModeByID := buildSessionModeIndex(in.ActiveSessions)
	steps := deriveExecutionSteps(in.Messages, sessModeByID)
	if len(steps) == 0 {
		return &schema.ThreadPipelineSummary{
			AttentionLevel: schema.AttentionNone,
			TotalSteps:     0,
			Stages:         []schema.PipelineStageNode{},
		}
	}

	gateByMode := indexGatesByMode(in.WorkflowGates)
	allStages := make([]schema.PipelineStageNode, 0, len(steps))
	var tracker stepTracker

	for i := range steps {
		isCurrent := i == len(steps)-1
		node, pendingMsg := buildExecutionStepNode(steps, i, isCurrent, in, sessModeByID, gateByMode, now)
		tracker.record(node, pendingMsg, in.ThreadStatus)
		allStages = append(allStages, node)
	}

	attentionLevel, attentionReason, focusStepID, focusStage := deriveExecutionTrailAttention(in.ThreadStatus, allStages, tracker)

	visibleStages := allStages
	if !in.IncludeDetail && len(allStages) > listThreadsMaxVisibleSteps {
		visibleStages = allStages[len(allStages)-listThreadsMaxVisibleSteps:]
	}

	return &schema.ThreadPipelineSummary{
		AttentionLevel:  attentionLevel,
		AttentionReason: attentionReason,
		HasEscalation:   in.ThreadStatus != threadStatusClosed && tracker.hasPendingEscalation,
		TotalDenyCount:  tracker.totalDenyCount,
		FocusStage:      focusStage,
		FocusStepID:     focusStepID,
		TotalSteps:      len(allStages),
		Stages:          visibleStages,
	}
}

func deriveExecutionSteps(msgs []schema.Message, sessModeByID map[string]string) []stepDraft {
	if len(msgs) == 0 {
		return nil
	}
	steps := make([]stepDraft, 0, len(msgs)+1)
	for i := range msgs {
		msg := msgs[i]
		fromMode := resolveTargetMode(msg.From, sessModeByID)
		if fromMode == "" {
			fromMode = "unknown"
		}
		toMode := resolveTargetMode(msg.To, sessModeByID)

		msgCopy := msg
		if len(steps) > 0 && steps[len(steps)-1].outgoingMsg == nil && steps[len(steps)-1].mode == fromMode {
			steps[len(steps)-1].outgoingMsg = &msgCopy
		} else {
			steps = append(steps, stepDraft{
				mode:        fromMode,
				outgoingMsg: &msgCopy,
			})
		}
		senderIdx := len(steps) - 1

		if msg.Status == statusRejected {
			continue
		}
		if (msg.Status == statusSent || msg.Status == statusPendingApproval) && toMode != "" && toMode != "all" {
			steps[senderIdx].outgoingHasTarget = true
			steps = append(steps, stepDraft{
				mode:        toMode,
				incomingMsg: &msgCopy,
			})
		}
	}

	for i := range steps {
		steps[i].stepIndex = i + 1
		steps[i].stepID = fmt.Sprintf("step-%d", i+1)
	}
	return steps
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

func stepPrimaryMessage(step stepDraft) *schema.Message {
	if step.outgoingMsg != nil {
		return step.outgoingMsg
	}
	return step.incomingMsg
}

func stepPendingMessage(step stepDraft) *schema.Message {
	if step.outgoingMsg != nil && !step.outgoingHasTarget && step.outgoingMsg.Status == statusPendingApproval {
		return step.outgoingMsg
	}
	if step.incomingMsg != nil && step.incomingMsg.Status == statusPendingApproval {
		return step.incomingMsg
	}
	return nil
}

func isBroadcastPending(step stepDraft, pendingMsg *schema.Message) bool {
	return pendingMsg != nil && step.outgoingMsg != nil && !step.outgoingHasTarget && pendingMsg.ID == step.outgoingMsg.ID
}

func isEscalationMessage(msg *schema.Message) bool {
	return msg != nil && msg.Status == statusPendingApproval && msg.Details != nil && msg.Details.Escalation
}

func hasLaterRetryBySameMode(steps []stepDraft, idx int, mode string) bool {
	for j := idx + 1; j < len(steps); j++ {
		if steps[j].mode == mode && steps[j].outgoingMsg != nil {
			return true
		}
	}
	return false
}

func buildExecutionStepNode(
	steps []stepDraft,
	idx int,
	isCurrent bool,
	in pipelineBuildInput,
	sessModeByID map[string]string,
	gateByMode map[string]schema.WorkflowGateStatusView,
	now time.Time,
) (schema.PipelineStageNode, *schema.Message) {
	step := steps[idx]
	primaryMsg := stepPrimaryMessage(step)
	pendingMsg := stepPendingMessage(step)

	node := schema.PipelineStageNode{
		StepID:    step.stepID,
		StepIndex: step.stepIndex,
		Mode:      step.mode,
		State:     schema.PipelineStagePassed,
		IsCurrent: isCurrent,
	}
	if primaryMsg != nil {
		node.LatestMessageID = primaryMsg.ID
		node.HandoffType = primaryMsg.Type
	}

	gate, hasGate := gateByMode[step.mode]
	applyStepGateMetadata(&node, gate, hasGate, in.WorkflowGates, isCurrent)

	var (
		boundSess    *schema.SessionView
		sessSwitched bool
	)
	if isCurrent && in.ThreadStatus != threadStatusClosed {
		boundSess, sessSwitched = bindCurrentStepSession(&node, step, in, now)
	}

	node.State, node.Reason = deriveStepState(stepStateContext{
		Steps:        steps,
		Index:        idx,
		Step:         step,
		IsCurrent:    isCurrent,
		ThreadStatus: in.ThreadStatus,
		PendingMsg:   pendingMsg,
		HasGate:      hasGate,
		Gate:         gate,
		BoundSession: boundSess,
		Now:          now,
	})

	if in.IncludeDetail {
		node.Guardrails = buildStepGuardrails(stepGuardrailInput{
			Step:            step,
			IsCurrent:       isCurrent,
			ThreadStatus:    in.ThreadStatus,
			HasGate:         hasGate,
			Gate:            gate,
			WorkflowGates:   in.WorkflowGates,
			BoundSession:    boundSess,
			SessionSwitched: sessSwitched,
			PolicySnapshot:  in.PolicySnapshot,
			Semantics:       in.Semantics,
		})
		node.IncomingArtifact = buildArtifactFromMessage(step.incomingMsg, "incoming", sessModeByID)
		node.OutgoingArtifact = buildArtifactFromMessage(step.outgoingMsg, "outgoing", sessModeByID)
		if node.OutgoingArtifact != nil {
			node.Artifact = node.OutgoingArtifact
		} else {
			node.Artifact = node.IncomingArtifact
		}
	}

	return node, pendingMsg
}

func applyStepGateMetadata(
	node *schema.PipelineStageNode,
	gate schema.WorkflowGateStatusView,
	hasGate bool,
	wfGates *schema.ThreadGateStatusResponse,
	isCurrent bool,
) {
	if matched, invalidated, ok := findGateMatchedByTicket(wfGates, node.LatestMessageID); ok {
		node.GateName = matched.Name
		if invalidated {
			node.GateInvalidated = true
		}
		return
	}
	if !hasGate || !isCurrent {
		return
	}
	node.GateName = gate.Name
	if gate.Applicable && gate.Invalidated && !gate.Satisfied {
		node.GateInvalidated = true
	}
}

func findGateMatchedByTicket(
	wfGates *schema.ThreadGateStatusResponse,
	stepMsgID string,
) (gate schema.WorkflowGateStatusView, invalidated bool, ok bool) {
	if wfGates == nil || !wfGates.Enabled || stepMsgID == "" {
		return schema.WorkflowGateStatusView{}, false, false
	}
	for _, g := range wfGates.Gates {
		if g.Applicable && g.InvalidatedByTicketID == stepMsgID {
			return g, true, true
		}
	}
	for _, g := range wfGates.Gates {
		if g.Applicable && g.SatisfiedByTicketID == stepMsgID {
			return g, false, true
		}
	}
	return schema.WorkflowGateStatusView{}, false, false
}

func bindCurrentStepSession(
	node *schema.PipelineStageNode,
	step stepDraft,
	in pipelineBuildInput,
	now time.Time,
) (*schema.SessionView, bool) {
	boundSess, sessSwitched := findBoundSessionForStep(step, in.RootID, in.ActiveSessions, in.MsgRootByID)
	if boundSess == nil {
		return nil, sessSwitched
	}
	node.SessionID = boundSess.ID
	effAct, effTool := effectiveActivity(*boundSess, now)
	if effAct == schema.ActivityStateWorking {
		node.ActiveTool = effTool
	}
	if boundSess.ViolationCount > 0 {
		node.DenyCount = boundSess.ViolationCount
	}
	return boundSess, sessSwitched
}

func (t *stepTracker) record(node schema.PipelineStageNode, pendingMsg *schema.Message, threadStatus string) {
	t.totalDenyCount += node.DenyCount
	if threadStatus != threadStatusClosed && isEscalationMessage(pendingMsg) {
		t.hasPendingEscalation = true
	}
	nodeCopy := node
	switch node.State {
	case schema.PipelineStageBlocked:
		if t.blockedStep == nil || (t.blockedStep.Mode == "human" && node.Mode != "human") || node.IsCurrent {
			t.blockedStep = &nodeCopy
		}
	case schema.PipelineStagePaused:
		t.pausedStep = &nodeCopy
		if pendingMsg != nil {
			mCopy := *pendingMsg
			t.pausedPendingMsg = &mCopy
		} else {
			t.pausedPendingMsg = nil
		}
	}
}

func deriveExecutionTrailAttention(
	threadStatus string,
	allStages []schema.PipelineStageNode,
	tracker stepTracker,
) (schema.AttentionLevel, string, string, string) {
	level := schema.AttentionNone
	reason := ""
	var focusNode *schema.PipelineStageNode

	if threadStatus != threadStatusClosed {
		switch {
		case tracker.blockedStep != nil || tracker.hasPendingEscalation || tracker.totalDenyCount > 0:
			level = schema.AttentionBlocked
			reason = blockedAttentionReason(tracker.hasPendingEscalation, tracker.totalDenyCount)
			focusNode = tracker.blockedStep
		case tracker.pausedStep != nil:
			level = schema.AttentionWait
			reason = pausedStepAttentionReason(tracker.pausedStep.Mode, tracker.pausedPendingMsg)
			focusNode = tracker.pausedStep
		}
	}

	if focusNode == nil && len(allStages) > 0 {
		last := allStages[len(allStages)-1]
		focusNode = &last
	}
	if focusNode == nil {
		return level, reason, "", ""
	}
	return level, reason, focusNode.StepID, focusNode.Mode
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

func pausedStepAttentionReason(mode string, pendingMsg *schema.Message) string {
	if pendingMsg == nil {
		return "세션 일시정지"
	}
	switch {
	case mode == "human":
		return "최종 보고"
	case len(pendingMsg.Targets) > 0:
		return "승인 대기 · Scope Lock"
	default:
		return "승인 대기"
	}
}

type stepStateContext struct {
	Steps        []stepDraft
	Index        int
	Step         stepDraft
	IsCurrent    bool
	ThreadStatus string
	PendingMsg   *schema.Message
	HasGate      bool
	Gate         schema.WorkflowGateStatusView
	BoundSession *schema.SessionView
	Now          time.Time
}

func deriveStepState(ctx stepStateContext) (schema.PipelineStageState, string) {
	if !ctx.IsCurrent {
		return derivePastStepState(ctx)
	}
	return deriveCurrentStepState(ctx)
}

func derivePastStepState(ctx stepStateContext) (schema.PipelineStageState, string) {
	if ctx.PendingMsg != nil && ctx.ThreadStatus != threadStatusClosed {
		if isEscalationMessage(ctx.PendingMsg) {
			return schema.PipelineStageBlocked, "에스컬레이션 판단 대기"
		}
		return schema.PipelineStagePaused, pendingReasonForStep(ctx.Step, ctx.PendingMsg)
	}
	if ctx.Step.outgoingMsg != nil && ctx.Step.outgoingMsg.Status == statusRejected {
		switch {
		case hasLaterRetryBySameMode(ctx.Steps, ctx.Index, ctx.Step.mode):
			return schema.PipelineStageInvalidated, "반려 후 재시도됨"
		case ctx.ThreadStatus == threadStatusClosed:
			return schema.PipelineStageInvalidated, "반려됨 (종료)"
		default:
			return schema.PipelineStageInvalidated, "반려됨 (후속 진행)"
		}
	}
	if ctx.Step.mode == "human" {
		return schema.PipelineStagePassed, "운영자 확인 완료"
	}
	return schema.PipelineStagePassed, "단계 전달 완료"
}

// deriveCurrentStepState applies strict priority for the active tail step:
// blocked > invalidated > paused > running > passed > idle.
func deriveCurrentStepState(ctx stepStateContext) (schema.PipelineStageState, string) {
	if ctx.ThreadStatus == threadStatusClosed {
		return deriveClosedCurrentStepState(ctx.Step)
	}
	if reason, ok := deriveCurrentBlockedReason(ctx); ok {
		return schema.PipelineStageBlocked, reason
	}
	if ctx.HasGate && ctx.Gate.Applicable && ctx.Gate.Invalidated && !ctx.Gate.Satisfied {
		return schema.PipelineStageInvalidated, fmt.Sprintf("관문 %s 무효화됨", ctx.Gate.Name)
	}
	if reason, ok := deriveCurrentPausedReason(ctx); ok {
		return schema.PipelineStagePaused, reason
	}
	if reason, ok := deriveCurrentRunningReason(ctx); ok {
		return schema.PipelineStageRunning, reason
	}
	return schema.PipelineStagePassed, deriveCurrentPassedReason(ctx.Step)
}

func deriveClosedCurrentStepState(step stepDraft) (schema.PipelineStageState, string) {
	if step.outgoingMsg != nil && step.outgoingMsg.Status == statusRejected {
		return schema.PipelineStageInvalidated, "반려됨 (종료)"
	}
	if step.mode == "human" {
		return schema.PipelineStagePassed, "종료 완료"
	}
	return schema.PipelineStagePassed, "단계 전달 완료"
}

func deriveCurrentPassedReason(step stepDraft) string {
	if step.mode == "human" && step.incomingMsg != nil && step.incomingMsg.Status == statusSent {
		return "운영자 확인 완료"
	}
	return "단계 전달 완료"
}

func deriveCurrentBlockedReason(ctx stepStateContext) (string, bool) {
	if isEscalationMessage(ctx.PendingMsg) {
		return "에스컬레이션 판단 대기", true
	}
	if ctx.Step.mode != "human" && ctx.BoundSession != nil {
		if ctx.BoundSession.ViolationCount > 0 {
			return fmt.Sprintf("정책 위반 DENY %d건", ctx.BoundSession.ViolationCount), true
		}
		if countTrailingDenies(ctx.BoundSession.Events) >= consecutiveDenyBlockTrigger {
			return "연속 정책 차단(DENY)", true
		}
	}
	if ctx.Step.outgoingMsg != nil && ctx.Step.outgoingMsg.Status == statusRejected {
		return "핸드오프 반려됨", true
	}
	return "", false
}

func deriveCurrentPausedReason(ctx stepStateContext) (string, bool) {
	if ctx.PendingMsg != nil {
		return pendingReasonForStep(ctx.Step, ctx.PendingMsg), true
	}
	if ctx.BoundSession != nil && ctx.BoundSession.Paused {
		if reason := strings.TrimSpace(ctx.BoundSession.PauseReason); reason != "" {
			return reason, true
		}
		return "세션 일시정지", true
	}
	return "", false
}

func pendingReasonForStep(step stepDraft, pendingMsg *schema.Message) string {
	if isBroadcastPending(step, pendingMsg) {
		if len(pendingMsg.Targets) > 0 {
			return "승인 대기 · Scope Lock"
		}
		return "전체 전달 승인 대기"
	}
	switch {
	case step.mode == "human":
		return "최종 보고 확인 대기"
	case len(pendingMsg.Targets) > 0:
		return "승인 대기 · Scope Lock"
	default:
		return "전달 승인 대기"
	}
}

func deriveCurrentRunningReason(ctx stepStateContext) (string, bool) {
	if ctx.Step.mode == "human" {
		return "", false
	}
	if ctx.BoundSession != nil && effectiveActivityState(*ctx.BoundSession, ctx.Now) == schema.ActivityStateWorking {
		if ctx.BoundSession.CurrentTool != "" {
			return fmt.Sprintf("도구 실행 중 (%s)", ctx.BoundSession.CurrentTool), true
		}
		return "작업 수행 중", true
	}
	if ctx.Step.incomingMsg != nil && ctx.Step.incomingMsg.Status == statusSent && ctx.Step.outgoingMsg == nil {
		return "작업 수신 및 진행 중", true
	}
	return "", false
}

type stepGuardrailInput struct {
	Step            stepDraft
	IsCurrent       bool
	ThreadStatus    string
	HasGate         bool
	Gate            schema.WorkflowGateStatusView
	WorkflowGates   *schema.ThreadGateStatusResponse
	BoundSession    *schema.SessionView
	SessionSwitched bool
	PolicySnapshot  *contract.PolicySnapshot
	Semantics       *schema.ModeSemanticsResponse
}

func buildStepGuardrails(in stepGuardrailInput) []schema.StageGuardrailCheck {
	checks := make([]schema.StageGuardrailCheck, 0, 8)
	if g, ok := buildStepWorkflowGateGuardrail(in); ok {
		checks = append(checks, g)
	}
	if g, ok := buildStepApprovalGuardrail(in); ok {
		checks = append(checks, g)
	}
	if g, ok := buildStepScopeLockGuardrail(in); ok {
		checks = append(checks, g)
	}
	checks = append(checks, buildStepPolicyGuardrails(in)...)
	checks = append(checks, buildStepSemanticGuardrails(in)...)
	return checks
}

func buildStepWorkflowGateGuardrail(in stepGuardrailInput) (schema.StageGuardrailCheck, bool) {
	if in.WorkflowGates == nil || !in.WorkflowGates.Enabled {
		return schema.StageGuardrailCheck{}, false
	}

	stepMsgID := ""
	if primary := stepPrimaryMessage(in.Step); primary != nil {
		stepMsgID = primary.ID
	}

	if matched, invalidated, ok := findGateMatchedByTicket(in.WorkflowGates, stepMsgID); ok {
		if invalidated {
			return schema.StageGuardrailCheck{
				Kind:     schema.GuardrailDeterministic,
				Category: "workflow_gate",
				Label:    "워크플로우 관문 (AG-17)",
				Status:   schema.GuardrailCheckViolated,
				Detail:   fmt.Sprintf("관문 '%s' 무효화됨 — 재검증 필요", matched.Name),
			}, true
		}
		return schema.StageGuardrailCheck{
			Kind:     schema.GuardrailDeterministic,
			Category: "workflow_gate",
			Label:    "워크플로우 관문 (AG-17)",
			Status:   schema.GuardrailCheckApplied,
			Detail:   fmt.Sprintf("관문 '%s' 충족 (SQLite 영속)", matched.Name),
		}, true
	}

	if in.IsCurrent && in.HasGate && in.Gate.Applicable {
		switch {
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

	if in.Step.outgoingMsg == nil {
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

func buildStepApprovalGuardrail(in stepGuardrailInput) (schema.StageGuardrailCheck, bool) {
	refMsg := stepPrimaryMessage(in.Step)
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

func buildStepScopeLockGuardrail(in stepGuardrailInput) (schema.StageGuardrailCheck, bool) {
	var scopePaths []string
	if in.IsCurrent && in.BoundSession != nil && len(in.BoundSession.AllowedWritePaths) > 0 {
		scopePaths = in.BoundSession.AllowedWritePaths
	} else if in.Step.incomingMsg != nil && len(in.Step.incomingMsg.Targets) > 0 {
		scopePaths = in.Step.incomingMsg.Targets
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

func buildStepPolicyGuardrails(in stepGuardrailInput) []schema.StageGuardrailCheck {
	if in.Step.mode == "human" {
		return nil
	}
	out := make([]schema.StageGuardrailCheck, 0, 2)
	ruleCount := countPolicyRulesForMode(in.PolicySnapshot, in.Step.mode)

	if !in.IsCurrent {
		out = append(out, schema.StageGuardrailCheck{
			Kind:     schema.GuardrailDeterministic,
			Category: "policy",
			Label:    "정책 샌드박스 (guard-policy.yaml)",
			Status:   schema.GuardrailCheckUnobserved,
			Detail:   fmt.Sprintf("과거 완료 단계 · 실시간 세션 로그 미보존 (규칙 %d건)", ruleCount),
		})
		return out
	}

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
	default:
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

func buildStepSemanticGuardrails(in stepGuardrailInput) []schema.StageGuardrailCheck {
	out := make([]schema.StageGuardrailCheck, 0, 3)

	if in.Step.mode != "human" && in.Semantics != nil {
		if spec, ok := lookupModeSemantics(in.Semantics.Effective.Modes, in.Step.mode); ok {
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

	if in.Step.incomingMsg != nil {
		if directive := strings.TrimSpace(in.Step.incomingMsg.ApproveComment); directive != "" {
			out = append(out, schema.StageGuardrailCheck{
				Kind:     schema.GuardrailSemantic,
				Category: "directive",
				Label:    "운영자 지시어 (AG-14)",
				Status:   schema.GuardrailCheckApplied,
				Detail:   truncateRunes(directive, 180),
			})
		}
	}

	if in.Step.outgoingMsg != nil {
		out = append(out, schema.StageGuardrailCheck{
			Kind:     schema.GuardrailSemantic,
			Category: "ai_report",
			Label:    "AI 단계 보고 요약",
			Status:   schema.GuardrailCheckApplied,
			Detail:   truncateRunes(strings.TrimSpace(in.Step.outgoingMsg.Summary), 180),
		})
	}
	return out
}

func buildArtifactFromMessage(msg *schema.Message, direction string, sessModeByID map[string]string) *schema.StageArtifact {
	if msg == nil {
		return nil
	}

	fromMode := resolveTargetMode(msg.From, sessModeByID)
	if fromMode == "" {
		fromMode = normalizePipelineMode(msg.From.Mode)
	}
	toMode := resolveTargetMode(msg.To, sessModeByID)
	if toMode == "" {
		toMode = normalizePipelineMode(msg.To.Mode)
	}

	var createdAt *time.Time
	if !msg.CreatedAt.IsZero() {
		ts := msg.CreatedAt
		createdAt = &ts
	}

	return &schema.StageArtifact{
		Direction:      direction,
		MessageID:      msg.ID,
		FromMode:       fromMode,
		ToMode:         toMode,
		HandoffType:    msg.Type,
		Status:         msg.Status,
		AttemptCount:   1,
		Description:    strings.TrimSpace(msg.Summary),
		DetailsSummary: extractArtifactDetailsSummary(*msg),
		Details:        cloneMessageDetails(msg.Details),
		Payload:        truncateRunes(strings.TrimSpace(msg.Payload), maxArtifactPayloadRunes),
		References:     cloneStrings(msg.References),
		Targets:        cloneStrings(msg.Targets),
		ApproveComment: strings.TrimSpace(msg.ApproveComment),
		RejectReason:   strings.TrimSpace(msg.RejectReason),
		ApprovalMode:   deriveApprovalMode(*msg),
		BoardPath:      msg.BoardPath,
		CreatedAt:      createdAt,
	}
}

func cloneMessageDetails(src *schema.MessageDetails) *schema.MessageDetails {
	if src == nil {
		return nil
	}
	return &schema.MessageDetails{
		Goal:               src.Goal,
		AcceptanceCriteria: cloneStrings(src.AcceptanceCriteria),
		OutOfScope:         cloneStrings(src.OutOfScope),
		ChangesSummary:     src.ChangesSummary,
		TestCommands:       cloneStrings(src.TestCommands),
		VerificationFocus:  cloneStrings(src.VerificationFocus),
		DefectID:           src.DefectID,
		Severity:           src.Severity,
		ReproSteps:         cloneStrings(src.ReproSteps),
		Expected:           src.Expected,
		Actual:             src.Actual,
		Questions:          cloneStrings(src.Questions),
		Options:            cloneStrings(src.Options),
		Escalation:         src.Escalation,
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

func normalizePipelineMode(raw string) string {
	return strings.ToLower(strings.TrimSpace(raw))
}

// findBoundSessionForStep returns an active session bound to this thread & current step,
// or (nil, true) if the step's known session has switched to a different thread.
func findBoundSessionForStep(
	step stepDraft,
	rootID string,
	activeSessions []schema.SessionView,
	msgRootByID map[string]string,
) (bound *schema.SessionView, switched bool) {
	if step.mode == "human" || len(activeSessions) == 0 {
		return nil, false
	}

	byID := make(map[string]schema.SessionView, len(activeSessions))
	for _, s := range activeSessions {
		byID[s.ID] = s
	}

	if step.outgoingMsg != nil {
		if sess, sw, found := matchSessionByID(step.outgoingMsg.From.SessionID, true, rootID, byID, msgRootByID); found {
			return sess, sw
		}
	}
	if step.incomingMsg != nil {
		if sess, sw, found := matchSessionByID(step.incomingMsg.To.SessionID, false, rootID, byID, msgRootByID); found {
			return sess, sw
		}
	}

	for _, sess := range activeSessions {
		if normalizePipelineMode(sess.Mode) == step.mode && resolveSessionActiveRoot(sess, msgRootByID) == rootID {
			cp := sess
			return &cp, false
		}
	}
	return nil, false
}

func matchSessionByID(
	rawSID string,
	useFrom bool,
	rootID string,
	byID map[string]schema.SessionView,
	msgRootByID map[string]string,
) (*schema.SessionView, bool, bool) {
	sid := strings.TrimSpace(rawSID)
	if sid == "" {
		return nil, false, false
	}
	sess, ok := byID[sid]
	if !ok {
		return nil, false, false
	}
	activeRoot := resolveSessionActiveRoot(sess, msgRootByID)
	if activeRoot != "" && activeRoot != rootID {
		return nil, true, true
	}
	if !useFrom && activeRoot != rootID {
		return nil, false, false
	}
	cp := sess
	return &cp, false, true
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
