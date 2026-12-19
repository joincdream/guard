// Package service implements business orchestration, derived HOTL state calculation,
// and real-time SSE event broadcasting for guard-web.
package service

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"guard/internal/adapters/web/contract"
	"guard/internal/adapters/web/contract/schema"
)

const (
	defaultWebActor        = "human"
	statusPendingApproval  = "pending_approval"
	statusSent             = "sent"
	statusRejected         = "rejected"
	threadStatusOpen       = "open"
	threadStatusClosed     = "closed"
	defaultBoardPathPrefix = ".guard/board/"
)

type threadService struct {
	workspaceRoot string
	handoffs      contract.HandoffRepo
	sessions      contract.SessionRepo
	files         contract.FileReader
	git           contract.GitInspector
	workflow      contract.WorkflowRepo
	events        contract.EventBroker
}

var _ contract.ThreadService = (*threadService)(nil)

// NewThreadService creates a contract.ThreadService orchestrating email-style handoff threads.
func NewThreadService(
	workspaceRoot string,
	handoffs contract.HandoffRepo,
	sessions contract.SessionRepo,
	files contract.FileReader,
	git contract.GitInspector,
	events contract.EventBroker,
) contract.ThreadService {
	return NewThreadServiceWithWorkflow(workspaceRoot, handoffs, sessions, files, git, nil, events)
}

// NewThreadServiceWithWorkflow creates a contract.ThreadService enriched with Workflow Guard
// overview badge and per-thread gate evaluations.
func NewThreadServiceWithWorkflow(
	workspaceRoot string,
	handoffs contract.HandoffRepo,
	sessions contract.SessionRepo,
	files contract.FileReader,
	git contract.GitInspector,
	workflow contract.WorkflowRepo,
	events contract.EventBroker,
) contract.ThreadService {
	return &threadService{
		workspaceRoot: workspaceRoot,
		handoffs:      handoffs,
		sessions:      sessions,
		files:         files,
		git:           git,
		workflow:      workflow,
		events:        events,
	}
}

func (s *threadService) Overview(ctx context.Context) (schema.OverviewResponse, error) {
	if s.handoffs == nil || s.sessions == nil {
		return schema.OverviewResponse{}, fmt.Errorf("%w: thread service dependencies are not initialized", contract.ErrInvalidInput)
	}
	msgs, err := s.handoffs.List(ctx, "")
	if err != nil {
		return schema.OverviewResponse{}, err
	}
	threadStates, err := s.handoffs.ListThreadStates(ctx)
	if err != nil {
		return schema.OverviewResponse{}, err
	}
	activeSessions, err := s.sessions.ListActive(ctx)
	if err != nil {
		return schema.OverviewResponse{}, err
	}

	statusCounts := newEmptyStatusCounts()
	groups := groupMessagesByRoot(msgs)
	for _, msg := range msgs {
		statusCounts[msg.Status]++
	}

	openCount := 0
	closedCount := 0
	for rootID := range groups {
		if st, ok := threadStates[rootID]; ok && st.Status == threadStatusClosed {
			closedCount++
		} else {
			openCount++
		}
	}

	now := time.Now()
	blockedCount := 0
	for _, sess := range activeSessions {
		if deriveSessionState(sess, msgs, now) == schema.SessionStateBlocked {
			blockedCount++
		}
	}

	var wfBadge *schema.WorkflowOverviewBadge
	if s.workflow != nil {
		if badge, wfErr := s.workflow.OverviewBadge(ctx); wfErr == nil {
			wfBadge = badge
		}
	}

	return schema.OverviewResponse{
		WorkspaceRoot:        s.workspaceRoot,
		ActiveSessions:       len(activeSessions),
		BlockedSessions:      blockedCount,
		PendingApprovalCount: statusCounts[statusPendingApproval],
		ActiveThreadsCount:   openCount,
		ClosedThreadsCount:   closedCount,
		StatusCounts:         statusCounts,
		Workflow:             wfBadge,
	}, nil
}

func (s *threadService) ListThreads(ctx context.Context, filter schema.ThreadFilter) (schema.ThreadListResponse, error) {
	if s.handoffs == nil {
		return schema.ThreadListResponse{}, fmt.Errorf("%w: handoff repository is nil", contract.ErrInvalidInput)
	}
	box := strings.ToLower(strings.TrimSpace(filter.Box))
	switch box {
	case "", threadStatusOpen, "active":
		box = threadStatusOpen
	case statusPendingApproval, threadStatusClosed, "all":
	default:
		return schema.ThreadListResponse{}, fmt.Errorf("%w: invalid box filter %q", contract.ErrInvalidInput, filter.Box)
	}

	msgs, err := s.handoffs.List(ctx, "")
	if err != nil {
		return schema.ThreadListResponse{}, err
	}
	threadStates, err := s.handoffs.ListThreadStates(ctx)
	if err != nil {
		return schema.ThreadListResponse{}, err
	}

	groups := groupMessagesByRoot(msgs)
	threads := make([]schema.ThreadSummary, 0, len(groups))
	for rootID, group := range groups {
		sortMessagesChronologically(group)
		var st *schema.ThreadStateResponse
		if ts, ok := threadStates[rootID]; ok {
			tsCopy := ts
			st = &tsCopy
		}
		summary := buildThreadSummary(rootID, group, st)
		if !matchesThreadFilter(group, summary, box, filter.Mode, filter.ToMode, filter.SessionID) {
			continue
		}
		threads = append(threads, summary)
	}

	sort.Slice(threads, func(i, j int) bool {
		if threads[i].UpdatedAt.Equal(threads[j].UpdatedAt) {
			return threads[i].RootID < threads[j].RootID
		}
		return threads[i].UpdatedAt.After(threads[j].UpdatedAt)
	})

	return schema.ThreadListResponse{Threads: threads}, nil
}

func (s *threadService) GetThread(ctx context.Context, rootID string) (schema.ThreadDetailResponse, error) {
	if s.handoffs == nil {
		return schema.ThreadDetailResponse{}, fmt.Errorf("%w: handoff repository is nil", contract.ErrInvalidInput)
	}
	trimmedRoot := strings.TrimSpace(rootID)
	if trimmedRoot == "" {
		return schema.ThreadDetailResponse{}, fmt.Errorf("%w: root_id is required", contract.ErrInvalidInput)
	}

	msgs, err := s.handoffs.List(ctx, trimmedRoot)
	if err != nil {
		return schema.ThreadDetailResponse{}, err
	}
	if len(msgs) == 0 {
		return schema.ThreadDetailResponse{}, fmt.Errorf("%w: thread %s", contract.ErrNotFound, trimmedRoot)
	}

	sortMessagesChronologically(msgs)
	rootMsg := findRootMessage(trimmedRoot, msgs)
	boardPath := normalizeBoardPath(s.workspaceRoot, rootMsg.BoardPath, trimmedRoot)

	// Sort messages latest-first (created_at DESC) for the detail thread pane.
	sortMessagesLatestFirst(msgs)

	threadStatus := threadStatusOpen
	var closedBy string
	var closedAt *time.Time
	st, stErr := s.handoffs.GetThreadState(ctx, trimmedRoot)
	if stErr != nil {
		if !errors.Is(stErr, contract.ErrNotFound) {
			return schema.ThreadDetailResponse{}, stErr
		}
	} else if st != nil {
		if st.Status != "" {
			threadStatus = st.Status
		}
		closedBy = st.ClosedBy
		closedAt = st.ClosedAt
	}

	boardMarkdown := ""
	if s.files != nil {
		fc, readErr := s.files.ReadWorkspaceFile(ctx, boardPath)
		if readErr != nil {
			if !errors.Is(readErr, contract.ErrNotFound) {
				return schema.ThreadDetailResponse{}, readErr
			}
		} else {
			boardMarkdown = fc.Content
		}
	}

	gitDiff := schema.GitDiffStat{Available: false}
	if s.git != nil {
		gitDiff = s.git.DiffStat(ctx)
	}

	senderViolations, err := s.collectSenderViolations(ctx, msgs)
	if err != nil {
		return schema.ThreadDetailResponse{}, err
	}

	return schema.ThreadDetailResponse{
		RootID:           trimmedRoot,
		Subject:          rootMsg.Summary,
		ThreadStatus:     threadStatus,
		ClosedBy:         closedBy,
		ClosedAt:         closedAt,
		BoardPath:        boardPath,
		BoardMarkdown:    boardMarkdown,
		GitDiffStat:      gitDiff,
		SenderViolations: senderViolations,
		WorkflowGates:    s.evaluateWorkflowGates(ctx, trimmedRoot),
		Messages:         msgs,
	}, nil
}

func (s *threadService) evaluateWorkflowGates(ctx context.Context, rootID string) *schema.ThreadGateStatusResponse {
	if s.workflow == nil {
		return nil
	}
	gates, wfErr := s.workflow.EvaluateThreadGates(ctx, rootID)
	if wfErr != nil {
		return nil
	}
	return gates
}

func (s *threadService) SendMessage(ctx context.Context, req schema.SendMessageRequest) (schema.Message, error) {
	if s.handoffs == nil {
		return schema.Message{}, fmt.Errorf("%w: handoff repository is nil", contract.ErrInvalidInput)
	}
	if err := req.Validate(); err != nil {
		return schema.Message{}, fmt.Errorf("%w: %v", contract.ErrInvalidInput, err)
	}
	msg, err := s.handoffs.Send(ctx, req, defaultWebActor)
	if err != nil {
		return schema.Message{}, err
	}
	s.notify()
	return msg, nil
}

func (s *threadService) ApproveMessage(ctx context.Context, id string, req schema.ApproveMessageRequest) (schema.ApproveMessageResponse, error) {
	if s.handoffs == nil {
		return schema.ApproveMessageResponse{}, fmt.Errorf("%w: handoff repository is nil", contract.ErrInvalidInput)
	}
	trimmedID := strings.TrimSpace(id)
	if trimmedID == "" {
		return schema.ApproveMessageResponse{}, fmt.Errorf("%w: message id is required", contract.ErrInvalidInput)
	}
	if err := req.Validate(); err != nil {
		return schema.ApproveMessageResponse{}, fmt.Errorf("%w: %v", contract.ErrInvalidInput, err)
	}
	res, err := s.handoffs.Approve(ctx, trimmedID, strings.TrimSpace(req.Comment), defaultWebActor)
	if err != nil {
		return schema.ApproveMessageResponse{}, err
	}
	s.notify()
	if !res.Pushed && !res.Buffered && res.PushReason != "human_ack_only" && s.events != nil {
		meta := map[string]any{
			"message_id":  res.Message.ID,
			"push_reason": res.PushReason,
		}
		if sid := strings.TrimSpace(res.SessionID); sid != "" {
			meta["session_id"] = sid
		}
		s.events.PublishSystemLog(schema.SystemLogEventData{
			Level:     schema.SystemLogInfo,
			Category:  schema.SystemLogCategoryHandoff,
			Title:     "승인 완료 (실시간 Push 미전달)",
			Detail:    fmt.Sprintf("메시지 %s 승인 후 실시간 Push가 전달되지 않았습니다 (%s)", res.Message.ID, res.PushReason),
			RequestID: contract.RequestIDFromContext(ctx),
			Meta:      meta,
			Timestamp: time.Now(),
		})
	}
	return res, nil
}

func (s *threadService) RejectMessage(ctx context.Context, id string, req schema.RejectMessageRequest) (schema.RejectMessageResponse, error) {
	if s.handoffs == nil {
		return schema.RejectMessageResponse{}, fmt.Errorf("%w: handoff repository is nil", contract.ErrInvalidInput)
	}
	trimmedID := strings.TrimSpace(id)
	if trimmedID == "" {
		return schema.RejectMessageResponse{}, fmt.Errorf("%w: message id is required", contract.ErrInvalidInput)
	}
	if err := req.Validate(); err != nil {
		return schema.RejectMessageResponse{}, fmt.Errorf("%w: %v", contract.ErrInvalidInput, err)
	}
	res, err := s.handoffs.Reject(ctx, trimmedID, req.Reason, defaultWebActor)
	if err != nil {
		return schema.RejectMessageResponse{}, err
	}
	s.notify()
	if !res.Pushed && s.events != nil {
		meta := map[string]any{
			"message_id":  res.Message.ID,
			"push_reason": res.PushReason,
		}
		if sid := strings.TrimSpace(res.SessionID); sid != "" {
			meta["session_id"] = sid
		}
		s.events.PublishSystemLog(schema.SystemLogEventData{
			Level:     schema.SystemLogInfo,
			Category:  schema.SystemLogCategoryHandoff,
			Title:     "반려 완료 (실시간 Push 미전달)",
			Detail:    fmt.Sprintf("메시지 %s 반려 후 발신 세션 실시간 Push가 전달되지 않았습니다 (%s)", res.Message.ID, res.PushReason),
			RequestID: contract.RequestIDFromContext(ctx),
			Meta:      meta,
			Timestamp: time.Now(),
		})
	}
	return res, nil
}

func (s *threadService) CloseThread(ctx context.Context, rootID string) (schema.ThreadStateResponse, error) {
	if s.handoffs == nil {
		return schema.ThreadStateResponse{}, fmt.Errorf("%w: handoff repository is nil", contract.ErrInvalidInput)
	}
	trimmedRoot := strings.TrimSpace(rootID)
	if trimmedRoot == "" {
		return schema.ThreadStateResponse{}, fmt.Errorf("%w: root_id is required", contract.ErrInvalidInput)
	}
	res, err := s.handoffs.CloseThread(ctx, trimmedRoot, defaultWebActor)
	if err != nil {
		return schema.ThreadStateResponse{}, err
	}
	s.notify()
	return res, nil
}

func (s *threadService) ReopenThread(ctx context.Context, rootID string) (schema.ThreadStateResponse, error) {
	if s.handoffs == nil {
		return schema.ThreadStateResponse{}, fmt.Errorf("%w: handoff repository is nil", contract.ErrInvalidInput)
	}
	trimmedRoot := strings.TrimSpace(rootID)
	if trimmedRoot == "" {
		return schema.ThreadStateResponse{}, fmt.Errorf("%w: root_id is required", contract.ErrInvalidInput)
	}
	res, err := s.handoffs.ReopenThread(ctx, trimmedRoot, defaultWebActor)
	if err != nil {
		return schema.ThreadStateResponse{}, err
	}
	s.notify()
	return res, nil
}

func (s *threadService) DeleteThread(ctx context.Context, rootID string) (schema.DeleteResponse, error) {
	if s.handoffs == nil {
		return schema.DeleteResponse{}, fmt.Errorf("%w: handoff repository is nil", contract.ErrInvalidInput)
	}
	trimmedRoot := strings.TrimSpace(rootID)
	if trimmedRoot == "" {
		return schema.DeleteResponse{}, fmt.Errorf("%w: root_id is required", contract.ErrInvalidInput)
	}
	if err := s.handoffs.DeleteThread(ctx, trimmedRoot); err != nil {
		return schema.DeleteResponse{}, err
	}
	s.notify()
	return schema.DeleteResponse{
		DeletedID: trimmedRoot,
		RootID:    trimmedRoot,
	}, nil
}

func (s *threadService) DeleteMessage(ctx context.Context, id string) (schema.DeleteResponse, error) {
	if s.handoffs == nil {
		return schema.DeleteResponse{}, fmt.Errorf("%w: handoff repository is nil", contract.ErrInvalidInput)
	}
	trimmedID := strings.TrimSpace(id)
	if trimmedID == "" {
		return schema.DeleteResponse{}, fmt.Errorf("%w: message id is required", contract.ErrInvalidInput)
	}
	rootID, err := s.handoffs.DeleteMessage(ctx, trimmedID)
	if err != nil {
		return schema.DeleteResponse{}, err
	}
	s.notify()
	return schema.DeleteResponse{
		DeletedID: trimmedID,
		RootID:    rootID,
	}, nil
}

func (s *threadService) notify() {
	if s.events != nil {
		s.events.Notify()
	}
}

func (s *threadService) collectSenderViolations(ctx context.Context, msgs []schema.Message) (map[string]int, error) {
	violations := make(map[string]int)
	if s.sessions == nil {
		return violations, nil
	}
	senderIDs := make(map[string]struct{})
	for _, msg := range msgs {
		if sid := strings.TrimSpace(msg.From.SessionID); sid != "" {
			senderIDs[sid] = struct{}{}
		}
	}
	if len(senderIDs) == 0 {
		return violations, nil
	}
	active, err := s.sessions.ListActive(ctx)
	if err != nil {
		return nil, err
	}
	for _, sess := range active {
		if _, ok := senderIDs[sess.ID]; ok {
			violations[sess.ID] = sess.ViolationCount
		}
	}
	return violations, nil
}

func newEmptyStatusCounts() map[string]int {
	return map[string]int{
		statusPendingApproval: 0,
		statusSent:            0,
		statusRejected:        0,
	}
}

func effectiveRootID(msg schema.Message) string {
	if strings.TrimSpace(msg.RootID) != "" {
		return msg.RootID
	}
	return msg.ID
}

func groupMessagesByRoot(msgs []schema.Message) map[string][]schema.Message {
	groups := make(map[string][]schema.Message)
	for _, msg := range msgs {
		rid := effectiveRootID(msg)
		groups[rid] = append(groups[rid], msg)
	}
	return groups
}

func sortMessagesChronologically(msgs []schema.Message) {
	sort.Slice(msgs, func(i, j int) bool {
		if msgs[i].CreatedAt.Equal(msgs[j].CreatedAt) {
			return msgs[i].ID < msgs[j].ID
		}
		return msgs[i].CreatedAt.Before(msgs[j].CreatedAt)
	})
}

func sortMessagesLatestFirst(msgs []schema.Message) {
	sort.Slice(msgs, func(i, j int) bool {
		if msgs[i].CreatedAt.Equal(msgs[j].CreatedAt) {
			return msgs[i].ID > msgs[j].ID
		}
		return msgs[i].CreatedAt.After(msgs[j].CreatedAt)
	})
}

func findRootMessage(rootID string, sortedMsgs []schema.Message) schema.Message {
	for _, msg := range sortedMsgs {
		if msg.ID == rootID {
			return msg
		}
	}
	return sortedMsgs[0]
}

func buildThreadSummary(rootID string, sortedMsgs []schema.Message, st *schema.ThreadStateResponse) schema.ThreadSummary {
	rootMsg := findRootMessage(rootID, sortedMsgs)
	latest := sortedMsgs[len(sortedMsgs)-1]
	maxUpdated := latest.UpdatedAt
	hasPending := false

	for _, msg := range sortedMsgs {
		if msg.Status == statusPendingApproval {
			hasPending = true
		}
		if msg.UpdatedAt.After(maxUpdated) {
			maxUpdated = msg.UpdatedAt
		}
	}

	threadStatus := threadStatusOpen
	var closedBy string
	var closedAt *time.Time
	if st != nil {
		if st.Status != "" {
			threadStatus = st.Status
		}
		closedBy = st.ClosedBy
		closedAt = st.ClosedAt
		if st.UpdatedAt.After(maxUpdated) {
			maxUpdated = st.UpdatedAt
		}
	}

	return schema.ThreadSummary{
		RootID:             rootID,
		Subject:            rootMsg.Summary,
		ThreadStatus:       threadStatus,
		ClosedBy:           closedBy,
		ClosedAt:           closedAt,
		LatestMessageID:    latest.ID,
		LatestType:         latest.Type,
		LatestStatus:       latest.Status,
		LatestFrom:         latest.From,
		LatestTo:           latest.To,
		HasPendingApproval: hasPending,
		HasWaitingResponse: false,
		MessageCount:       len(sortedMsgs),
		UpdatedAt:          maxUpdated,
	}
}

func matchesThreadFilter(
	group []schema.Message,
	summary schema.ThreadSummary,
	box string,
	modeFilter string,
	toMode string,
	sessionID string,
) bool {
	switch box {
	case statusPendingApproval:
		if !summary.HasPendingApproval {
			return false
		}
	case threadStatusOpen:
		if summary.ThreadStatus != threadStatusOpen {
			return false
		}
	case threadStatusClosed:
		if summary.ThreadStatus != threadStatusClosed {
			return false
		}
	}
	if mode := strings.TrimSpace(modeFilter); mode != "" && !groupHasMode(group, mode) {
		return false
	}
	if mode := strings.TrimSpace(toMode); mode != "" && !groupHasToMode(group, mode) {
		return false
	}
	if sid := strings.TrimSpace(sessionID); sid != "" && !groupHasSession(group, sid) {
		return false
	}
	return true
}

func groupHasMode(group []schema.Message, mode string) bool {
	for _, msg := range group {
		if strings.EqualFold(msg.From.Mode, mode) || strings.EqualFold(msg.To.Mode, mode) {
			return true
		}
	}
	return false
}

func groupHasToMode(group []schema.Message, mode string) bool {
	for _, msg := range group {
		if strings.EqualFold(msg.To.Mode, mode) {
			return true
		}
	}
	return false
}

func groupHasSession(group []schema.Message, sessionID string) bool {
	for _, msg := range group {
		if msg.From.SessionID == sessionID || msg.To.SessionID == sessionID {
			return true
		}
	}
	return false
}

func normalizeBoardPath(workspaceRoot, rawBoardPath, rootID string) string {
	bp := strings.TrimSpace(rawBoardPath)
	if bp == "" {
		return defaultBoardPathPrefix + rootID + ".md"
	}
	if !filepath.IsAbs(bp) {
		return filepath.ToSlash(filepath.Clean(bp))
	}
	ws := strings.TrimSpace(workspaceRoot)
	if ws == "" {
		return bp
	}
	if rel, ok := relWithinRoot(ws, bp); ok {
		return rel
	}
	wsReal, wsErr := filepath.EvalSymlinks(ws)
	bpReal, bpErr := filepath.EvalSymlinks(bp)
	if wsErr == nil && bpErr == nil {
		if rel, ok := relWithinRoot(wsReal, bpReal); ok {
			return rel
		}
	}
	return bp
}

func relWithinRoot(root, target string) (string, bool) {
	rel, err := filepath.Rel(filepath.Clean(root), filepath.Clean(target))
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", false
	}
	return filepath.ToSlash(rel), true
}
