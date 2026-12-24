package service

import (
	"context"
	"fmt"
	"net"
	"sort"
	"strings"
	"sync"
	"time"

	"guard/internal/adapters/web/contract"
	"guard/internal/adapters/web/contract/schema"
)

const (
	sessionIdleThreshold        = 5 * time.Minute
	workingStaleThreshold       = 10 * time.Minute
	consecutiveDenyBlockTrigger = 2
)

type sessionService struct {
	workspaceRoot string
	sessions      contract.SessionRepo
	handoffs      contract.HandoffRepo
	policies      contract.PolicyRepo
	events        contract.EventBroker

	warnMu          sync.Mutex
	emittedWarnings map[string]string
}

var _ contract.SessionService = (*sessionService)(nil)

// NewSessionService creates a contract.SessionService enriching sessions with derived HOTL state and policy details.
func NewSessionService(
	workspaceRoot string,
	sessions contract.SessionRepo,
	handoffs contract.HandoffRepo,
	policies contract.PolicyRepo,
	events contract.EventBroker,
) contract.SessionService {
	return &sessionService{
		workspaceRoot:   workspaceRoot,
		sessions:        sessions,
		handoffs:        handoffs,
		policies:        policies,
		events:          events,
		emittedWarnings: make(map[string]string),
	}
}

func (s *sessionService) ListSessions(ctx context.Context) (schema.SessionListResponse, error) {
	if s.sessions == nil {
		return schema.SessionListResponse{}, fmt.Errorf("%w: session repository is nil", contract.ErrInvalidInput)
	}
	list, err := s.sessions.ListActive(ctx)
	if err != nil {
		return schema.SessionListResponse{}, err
	}

	var (
		msgs         []schema.Message
		threadStates map[string]schema.ThreadStateResponse
	)
	if s.handoffs != nil {
		fetched, fetchErr := s.handoffs.List(ctx, "")
		if fetchErr != nil {
			return schema.SessionListResponse{}, fetchErr
		}
		msgs = fetched
		if states, stErr := s.handoffs.ListThreadStates(ctx); stErr == nil {
			threadStates = states
		}
	}
	openMsgs := filterOpenThreadMessages(msgs, threadStates)

	msgSummaryByID := make(map[string]string, len(msgs))
	msgRootByID := make(map[string]string, len(msgs))
	for _, msg := range msgs {
		msgSummaryByID[msg.ID] = msg.Summary
		msgRootByID[msg.ID] = effectiveRootID(msg)
	}

	now := time.Now()
	out := make([]schema.SessionView, 0, len(list))
	for _, sess := range list {
		eff, effTool := effectiveActivity(sess, now)
		sess.ActivityState = eff
		sess.CurrentTool = effTool
		sess.State = deriveSessionState(sess, openMsgs, now)
		if sess.ActiveHandoffID != "" {
			sess.ActiveTaskSummary = msgSummaryByID[sess.ActiveHandoffID]
			sess.ActiveRootID = msgRootByID[sess.ActiveHandoffID]
		}
		if sess.Events == nil {
			sess.Events = []schema.SessionEvent{}
		}
		out = append(out, sess)
	}

	return schema.SessionListResponse{Sessions: out}, nil
}

func (s *sessionService) GetSessionPolicy(ctx context.Context, sessionID string) (schema.SessionPolicyResponse, error) {
	if s.sessions == nil || s.policies == nil {
		return schema.SessionPolicyResponse{}, fmt.Errorf("%w: session service dependencies are not initialized", contract.ErrInvalidInput)
	}
	trimmedID := strings.TrimSpace(sessionID)
	if trimmedID == "" {
		return schema.SessionPolicyResponse{}, fmt.Errorf("%w: session_id is required", contract.ErrInvalidInput)
	}

	sess, err := s.sessions.Get(ctx, trimmedID)
	if err != nil {
		return schema.SessionPolicyResponse{}, err
	}

	ws := strings.TrimSpace(sess.Workspace)
	if ws == "" {
		ws = s.workspaceRoot
	}
	snap := s.policies.LoadForWorkspace(ws)
	s.emitPolicyWarningsIfChanged(ctx, ws, sess.ID, snap.Warnings)

	rules := make([]schema.PolicyRuleView, 0, len(snap.Rules))
	for _, rule := range snap.Rules {
		if ruleMatchesSessionMode(rule.Mode, sess.Mode) {
			rules = append(rules, rule)
		}
	}

	return schema.SessionPolicyResponse{
		SessionID:         sess.ID,
		Mode:              sess.Mode,
		PolicySource:      snap.Source,
		Warnings:          snap.Warnings,
		AllowedWritePaths: sess.AllowedWritePaths,
		Rules:             rules,
	}, nil
}

func (s *sessionService) GetWorkspacePolicies(ctx context.Context) (schema.WorkspacePoliciesResponse, error) {
	if s.policies == nil {
		return schema.WorkspacePoliciesResponse{}, fmt.Errorf("%w: policy repository is nil", contract.ErrInvalidInput)
	}

	ws := strings.TrimSpace(s.workspaceRoot)
	snap := s.policies.LoadForWorkspace(ws)
	s.emitPolicyWarningsIfChanged(ctx, ws, "", snap.Warnings)

	rules := make([]schema.PolicyRuleView, 0, len(snap.Rules))
	rules = append(rules, snap.Rules...)

	return schema.WorkspacePoliciesResponse{
		WorkspaceRoot: ws,
		PolicySource:  snap.Source,
		Warnings:      snap.Warnings,
		Rules:         rules,
	}, nil
}

func (s *sessionService) ResetViolations(ctx context.Context, sessionID string) (schema.ResetViolationsResponse, error) {
	if s.sessions == nil {
		return schema.ResetViolationsResponse{}, fmt.Errorf("%w: session repository is nil", contract.ErrInvalidInput)
	}
	trimmedID := strings.TrimSpace(sessionID)
	if trimmedID == "" {
		return schema.ResetViolationsResponse{}, fmt.Errorf("%w: session_id is required", contract.ErrInvalidInput)
	}

	res, err := s.sessions.ResetViolations(ctx, trimmedID)
	if err != nil {
		return schema.ResetViolationsResponse{}, err
	}
	if s.events != nil {
		s.events.Notify()
	}
	return res, nil
}

func (s *sessionService) UpdateMode(ctx context.Context, sessionID string, req schema.UpdateSessionModeRequest) (schema.SessionView, error) {
	if s.sessions == nil {
		return schema.SessionView{}, fmt.Errorf("%w: session repository is nil", contract.ErrInvalidInput)
	}
	trimmedID := strings.TrimSpace(sessionID)
	if trimmedID == "" {
		return schema.SessionView{}, fmt.Errorf("%w: session_id is required", contract.ErrInvalidInput)
	}
	if err := req.Validate(); err != nil {
		return schema.SessionView{}, fmt.Errorf("%w: %v", contract.ErrInvalidInput, err)
	}

	normMode := strings.ToUpper(strings.TrimSpace(req.Mode))
	if !s.isWorkspaceModeAllowed(normMode) {
		return schema.SessionView{}, fmt.Errorf("%w: unsupported mode %q for workspace policy", contract.ErrInvalidInput, req.Mode)
	}

	updated, err := s.sessions.UpdateMode(ctx, trimmedID, normMode)
	if err != nil {
		return schema.SessionView{}, err
	}

	if !updated.ManualScopeLock && s.handoffs != nil {
		if syncErr := s.handoffs.SyncSessionScope(ctx, updated.Mode, updated.ID); syncErr != nil {
			if s.events != nil {
				s.events.PublishSystemLog(schema.SystemLogEventData{
					Level:     schema.SystemLogWarning,
					Category:  schema.SystemLogCategorySession,
					Title:     "세션 모드 변경 후 Scope 동기화 실패",
					Detail:    fmt.Sprintf("세션 %s 모드는 %s로 변경되었으나 Scope 동기화에 실패했습니다: %v", updated.ID, updated.Mode, syncErr),
					RequestID: contract.RequestIDFromContext(ctx),
					Meta: map[string]any{
						"session_id": updated.ID,
						"mode":       updated.Mode,
						"error":      syncErr.Error(),
					},
					Timestamp: time.Now(),
				})
			}
		} else if refreshed, getErr := s.sessions.Get(ctx, updated.ID); getErr == nil && refreshed != nil {
			updated = *refreshed
		}
	}

	enriched := s.enrichSessionView(ctx, updated)
	if s.events != nil {
		s.events.Notify()
		s.events.PublishSystemLog(schema.SystemLogEventData{
			Level:     schema.SystemLogInfo,
			Category:  schema.SystemLogCategorySession,
			Title:     "세션 모드 변경",
			Detail:    fmt.Sprintf("세션 %s 모드가 %s로 변경되었습니다.", updated.ID, updated.Mode),
			RequestID: contract.RequestIDFromContext(ctx),
			Meta: map[string]any{
				"session_id": updated.ID,
				"mode":       updated.Mode,
			},
			Timestamp: time.Now(),
		})
	}
	return enriched, nil
}

func (s *sessionService) UpdateScope(ctx context.Context, sessionID string, req schema.UpdateSessionScopeRequest) (schema.SessionView, error) {
	if s.sessions == nil {
		return schema.SessionView{}, fmt.Errorf("%w: session repository is nil", contract.ErrInvalidInput)
	}
	trimmedID := strings.TrimSpace(sessionID)
	if trimmedID == "" {
		return schema.SessionView{}, fmt.Errorf("%w: session_id is required", contract.ErrInvalidInput)
	}
	if err := req.Validate(); err != nil {
		return schema.SessionView{}, fmt.Errorf("%w: %v", contract.ErrInvalidInput, err)
	}

	updated, err := s.sessions.UpdateScope(ctx, trimmedID, req.AllowedWritePaths)
	if err != nil {
		return schema.SessionView{}, err
	}

	enriched := s.enrichSessionView(ctx, updated)
	if s.events != nil {
		s.events.Notify()
		detail := fmt.Sprintf("세션 %s의 수동 Scope Lock이 해제되었습니다.", updated.ID)
		if updated.ManualScopeLock {
			detail = fmt.Sprintf("세션 %s의 수동 Scope Lock이 %d개 경로로 설정되었습니다.", updated.ID, len(updated.AllowedWritePaths))
		}
		s.events.PublishSystemLog(schema.SystemLogEventData{
			Level:     schema.SystemLogInfo,
			Category:  schema.SystemLogCategorySession,
			Title:     "세션 Scope Lock 변경",
			Detail:    detail,
			RequestID: contract.RequestIDFromContext(ctx),
			Meta: map[string]any{
				"session_id":        updated.ID,
				"manual_scope_lock": updated.ManualScopeLock,
				"path_count":        len(updated.AllowedWritePaths),
			},
			Timestamp: time.Now(),
		})
	}
	return enriched, nil
}

func (s *sessionService) PauseSession(ctx context.Context, sessionID string, req schema.PauseSessionRequest) (schema.SessionView, error) {
	if s.sessions == nil {
		return schema.SessionView{}, fmt.Errorf("%w: session repository is nil", contract.ErrInvalidInput)
	}
	trimmedID := strings.TrimSpace(sessionID)
	if trimmedID == "" {
		return schema.SessionView{}, fmt.Errorf("%w: session_id is required", contract.ErrInvalidInput)
	}
	if err := req.Validate(); err != nil {
		return schema.SessionView{}, fmt.Errorf("%w: %v", contract.ErrInvalidInput, err)
	}

	updated, err := s.sessions.SetPaused(ctx, trimmedID, true, strings.TrimSpace(req.Reason))
	if err != nil {
		return schema.SessionView{}, err
	}

	enriched := s.enrichSessionView(ctx, updated)
	if s.events != nil {
		s.events.Notify()
		s.events.PublishSystemLog(schema.SystemLogEventData{
			Level:     schema.SystemLogWarning,
			Category:  schema.SystemLogCategorySession,
			Title:     "세션 긴급 일시정지",
			Detail:    fmt.Sprintf("세션 %s이(가) 일시정지되었습니다.", updated.ID),
			RequestID: contract.RequestIDFromContext(ctx),
			Meta: map[string]any{
				"session_id":   updated.ID,
				"pause_reason": updated.PauseReason,
			},
			Timestamp: time.Now(),
		})
	}
	return enriched, nil
}

func (s *sessionService) ResumeSession(ctx context.Context, sessionID string, req schema.ResumeSessionRequest) (schema.ResumeSessionResponse, error) {
	if s.sessions == nil {
		return schema.ResumeSessionResponse{}, fmt.Errorf("%w: session repository is nil", contract.ErrInvalidInput)
	}
	trimmedID := strings.TrimSpace(sessionID)
	if trimmedID == "" {
		return schema.ResumeSessionResponse{}, fmt.Errorf("%w: session_id is required", contract.ErrInvalidInput)
	}

	updated, err := s.sessions.SetPaused(ctx, trimmedID, false, "")
	if err != nil {
		return schema.ResumeSessionResponse{}, err
	}

	var (
		pushed     bool
		pushReason string
	)
	if req.Notify {
		pushed, pushReason = s.sessions.PushResumePrompt(ctx, trimmedID)
	}

	enriched := s.enrichSessionView(ctx, updated)
	if s.events != nil {
		s.events.Notify()
		s.events.PublishSystemLog(schema.SystemLogEventData{
			Level:     schema.SystemLogInfo,
			Category:  schema.SystemLogCategorySession,
			Title:     "세션 일시정지 해제",
			Detail:    fmt.Sprintf("세션 %s의 일시정지가 해제되었습니다.", updated.ID),
			RequestID: contract.RequestIDFromContext(ctx),
			Meta: map[string]any{
				"session_id":  updated.ID,
				"notify":      req.Notify,
				"pushed":      pushed,
				"push_reason": pushReason,
			},
			Timestamp: time.Now(),
		})
	}
	return schema.ResumeSessionResponse{
		Session:    enriched,
		Pushed:     pushed,
		PushReason: pushReason,
	}, nil
}

func (s *sessionService) GetOutput(ctx context.Context, sessionID string, lines int) (schema.SessionOutputResponse, error) {
	if s.sessions == nil {
		return schema.SessionOutputResponse{}, fmt.Errorf("%w: session repository is nil", contract.ErrInvalidInput)
	}
	trimmedID := strings.TrimSpace(sessionID)
	if trimmedID == "" {
		return schema.SessionOutputResponse{}, fmt.Errorf("%w: session_id is required", contract.ErrInvalidInput)
	}
	if lines < 0 {
		return schema.SessionOutputResponse{}, fmt.Errorf("%w: lines must be positive", contract.ErrInvalidInput)
	}
	if lines == 0 {
		lines = 20
	}
	if lines > 100 {
		lines = 100
	}

	resp, err := s.sessions.ReadOutput(ctx, trimmedID, lines)
	if err != nil {
		return schema.SessionOutputResponse{}, err
	}
	if resp.Lines == nil {
		resp.Lines = []string{}
	}
	return resp, nil
}

func (s *sessionService) SendPrompt(ctx context.Context, sessionID string, req schema.SendSessionPromptRequest) (schema.SendSessionPromptResponse, error) {
	if s.sessions == nil {
		return schema.SendSessionPromptResponse{}, fmt.Errorf("%w: session repository is nil", contract.ErrInvalidInput)
	}
	trimmedID := strings.TrimSpace(sessionID)
	if trimmedID == "" {
		return schema.SendSessionPromptResponse{}, fmt.Errorf("%w: session_id is required", contract.ErrInvalidInput)
	}
	if err := req.Validate(); err != nil {
		return schema.SendSessionPromptResponse{}, fmt.Errorf("%w: %v", contract.ErrInvalidInput, err)
	}

	sess, err := s.sessions.Get(ctx, trimmedID)
	if err != nil {
		return schema.SendSessionPromptResponse{}, err
	}

	pushed, pushReason := s.sessions.PushPrompt(ctx, sess.ID, strings.TrimSpace(req.Text))
	if s.events != nil {
		s.events.Notify()
		level := schema.SystemLogInfo
		title := "세션 빠른 프롬프트 전송"
		detail := fmt.Sprintf("세션 %s으로 운영자 프롬프트를 전송했습니다.", sess.ID)
		if !pushed {
			level = schema.SystemLogWarning
			title = "세션 빠른 프롬프트 전송 실패"
			detail = fmt.Sprintf("세션 %s으로 프롬프트를 전송하지 못했습니다 (%s).", sess.ID, pushReason)
		}
		s.events.PublishSystemLog(schema.SystemLogEventData{
			Level:     level,
			Category:  schema.SystemLogCategorySession,
			Title:     title,
			Detail:    detail,
			RequestID: contract.RequestIDFromContext(ctx),
			Meta: map[string]any{
				"session_id":  sess.ID,
				"pushed":      pushed,
				"push_reason": pushReason,
			},
			Timestamp: time.Now(),
		})
	}

	return schema.SendSessionPromptResponse{
		SessionID:  sess.ID,
		Pushed:     pushed,
		PushReason: pushReason,
	}, nil
}

func (s *sessionService) DialTerminal(ctx context.Context, sessionID string) (net.Conn, error) {
	if s.sessions == nil {
		return nil, fmt.Errorf("%w: session repository is nil", contract.ErrInvalidInput)
	}
	trimmedID := strings.TrimSpace(sessionID)
	if trimmedID == "" {
		return nil, fmt.Errorf("%w: session_id is required", contract.ErrInvalidInput)
	}
	return s.sessions.DialTerminal(ctx, trimmedID)
}

func (s *sessionService) isWorkspaceModeAllowed(normMode string) bool {
	if normMode == "ALL" || normMode == "QA" {
		return true
	}
	if s.policies == nil {
		return false
	}
	snap := s.policies.LoadForWorkspace(strings.TrimSpace(s.workspaceRoot))
	for _, r := range snap.Rules {
		if strings.EqualFold(strings.TrimSpace(r.Mode), normMode) {
			return true
		}
	}
	return false
}

func (s *sessionService) enrichSessionView(ctx context.Context, sess schema.SessionView) schema.SessionView {
	var (
		msgs         []schema.Message
		threadStates map[string]schema.ThreadStateResponse
	)
	if s.handoffs != nil {
		if fetched, err := s.handoffs.List(ctx, ""); err == nil {
			msgs = fetched
		}
		if states, err := s.handoffs.ListThreadStates(ctx); err == nil {
			threadStates = states
		}
	}
	openMsgs := filterOpenThreadMessages(msgs, threadStates)
	now := time.Now()
	eff, effTool := effectiveActivity(sess, now)
	sess.ActivityState = eff
	sess.CurrentTool = effTool
	sess.State = deriveSessionState(sess, openMsgs, now)
	if sess.ActiveHandoffID != "" {
		for _, msg := range msgs {
			if msg.ID == sess.ActiveHandoffID {
				sess.ActiveTaskSummary = msg.Summary
				sess.ActiveRootID = effectiveRootID(msg)
				break
			}
		}
	}
	if sess.Events == nil {
		sess.Events = []schema.SessionEvent{}
	}
	return sess
}

func (s *sessionService) emitPolicyWarningsIfChanged(ctx context.Context, workspace, sessionID string, warnings []string) {
	if s.events == nil {
		return
	}
	if len(warnings) == 0 {
		s.warnMu.Lock()
		delete(s.emittedWarnings, workspace)
		s.warnMu.Unlock()
		return
	}
	digest := policyWarningsDigest(warnings)
	s.warnMu.Lock()
	prev, ok := s.emittedWarnings[workspace]
	if ok && prev == digest {
		s.warnMu.Unlock()
		return
	}
	s.emittedWarnings[workspace] = digest
	s.warnMu.Unlock()

	s.events.PublishSystemLog(schema.SystemLogEventData{
		Level:     schema.SystemLogWarning,
		Category:  schema.SystemLogCategorySession,
		Title:     "세션 정책 로드 경고",
		Detail:    strings.Join(warnings, "; "),
		RequestID: contract.RequestIDFromContext(ctx),
		Meta: map[string]any{
			"session_id":    sessionID,
			"warning_count": len(warnings),
		},
		Timestamp: time.Now(),
	})
}

func policyWarningsDigest(warnings []string) string {
	cp := make([]string, len(warnings))
	copy(cp, warnings)
	sort.Strings(cp)
	return strings.Join(cp, "\n")
}

func ruleMatchesSessionMode(ruleMode, sessionMode string) bool {
	rm := strings.TrimSpace(ruleMode)
	if rm == "" || strings.EqualFold(rm, "ALL") {
		return true
	}
	return strings.EqualFold(rm, strings.TrimSpace(sessionMode))
}

func effectiveActivityState(sess schema.SessionView, now time.Time) schema.SessionActivityState {
	switch sess.ActivityState {
	case schema.ActivityStateWorking:
		last := sessionActivityTimestamp(sess)
		if !last.IsZero() && now.Sub(last) <= workingStaleThreshold {
			return schema.ActivityStateWorking
		}
		return schema.ActivityStateIdle
	case schema.ActivityStateIdle:
		return schema.ActivityStateIdle
	default:
		// Backward compatibility for legacy session JSON without activityState.
		last := latestSessionActivity(sess)
		if !last.IsZero() && now.Sub(last) <= sessionIdleThreshold {
			return schema.ActivityStateWorking
		}
		return schema.ActivityStateIdle
	}
}

func effectiveActivity(sess schema.SessionView, now time.Time) (schema.SessionActivityState, string) {
	eff := effectiveActivityState(sess, now)
	if eff != schema.ActivityStateWorking {
		return eff, ""
	}
	return eff, sess.CurrentTool
}

func sessionActivityTimestamp(sess schema.SessionView) time.Time {
	if sess.LastActivityAt != nil && !sess.LastActivityAt.IsZero() {
		return *sess.LastActivityAt
	}
	return latestSessionActivity(sess)
}

func deriveSessionState(sess schema.SessionView, msgs []schema.Message, now time.Time) schema.SessionState {
	if sess.Paused {
		return schema.SessionStatePaused
	}
	if hasWaitingHandoff(sess, msgs) {
		return schema.SessionStateWait
	}
	if countTrailingDenies(sess.Events) >= consecutiveDenyBlockTrigger {
		return schema.SessionStateBlocked
	}
	if effectiveActivityState(sess, now) == schema.ActivityStateWorking {
		return schema.SessionStateActive
	}
	return schema.SessionStateIdle
}

func hasWaitingHandoff(sess schema.SessionView, msgs []schema.Message) bool {
	for _, msg := range msgs {
		if msg.Status != statusPendingApproval {
			continue
		}
		if msg.From.SessionID == sess.ID || msg.To.SessionID == sess.ID {
			return true
		}
		if sess.ActiveHandoffID != "" && msg.ID == sess.ActiveHandoffID {
			return true
		}
	}
	return false
}

func countTrailingDenies(events []schema.SessionEvent) int {
	count := 0
	for i := len(events) - 1; i >= 0; i-- {
		if strings.EqualFold(strings.TrimSpace(events[i].RuleName), "session-paused") {
			continue
		}
		if !strings.EqualFold(strings.TrimSpace(events[i].Decision), "deny") {
			break
		}
		count++
	}
	return count
}

func latestSessionActivity(sess schema.SessionView) time.Time {
	latest := sess.UpdatedAt
	if n := len(sess.Events); n > 0 {
		if ts := sess.Events[n-1].Timestamp; ts.After(latest) {
			latest = ts
		}
	}
	return latest
}
