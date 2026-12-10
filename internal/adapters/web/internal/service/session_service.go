package service

import (
	"context"
	"fmt"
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

	var msgs []schema.Message
	if s.handoffs != nil {
		fetched, fetchErr := s.handoffs.List(ctx, "")
		if fetchErr != nil {
			return schema.SessionListResponse{}, fetchErr
		}
		msgs = fetched
	}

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
		sess.State = deriveSessionState(sess, msgs, now)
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
