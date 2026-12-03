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
	statusQueued           = "queued"
	statusDelivered        = "delivered"
	statusInProgress       = "in_progress"
	statusWaitingResponse  = "waiting_response"
	statusResolved         = "resolved"
	statusRejected         = "rejected"
	statusCancelled        = "cancelled"
	defaultBoardPathPrefix = ".guard/board/"
)

type threadService struct {
	workspaceRoot string
	handoffs      contract.HandoffRepo
	sessions      contract.SessionRepo
	files         contract.FileReader
	git           contract.GitInspector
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
	return &threadService{
		workspaceRoot: workspaceRoot,
		handoffs:      handoffs,
		sessions:      sessions,
		files:         files,
		git:           git,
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
	activeSessions, err := s.sessions.ListActive(ctx)
	if err != nil {
		return schema.OverviewResponse{}, err
	}

	statusCounts := newEmptyStatusCounts()
	activeRoots := make(map[string]struct{})
	for _, msg := range msgs {
		statusCounts[msg.Status]++
		if isActiveHandoffStatus(msg.Status) {
			activeRoots[effectiveRootID(msg)] = struct{}{}
		}
	}

	now := time.Now()
	blockedCount := 0
	for _, sess := range activeSessions {
		if deriveSessionState(sess, msgs, now) == schema.SessionStateBlocked {
			blockedCount++
		}
	}

	return schema.OverviewResponse{
		WorkspaceRoot:        s.workspaceRoot,
		ActiveSessions:       len(activeSessions),
		BlockedSessions:      blockedCount,
		PendingApprovalCount: statusCounts[statusPendingApproval],
		ActiveThreadsCount:   len(activeRoots),
		StatusCounts:         statusCounts,
	}, nil
}

func (s *threadService) ListThreads(ctx context.Context, filter schema.ThreadFilter) (schema.ThreadListResponse, error) {
	if s.handoffs == nil {
		return schema.ThreadListResponse{}, fmt.Errorf("%w: handoff repository is nil", contract.ErrInvalidInput)
	}
	box := strings.ToLower(strings.TrimSpace(filter.Box))
	if box != "" && box != "all" && box != statusPendingApproval && box != "active" {
		return schema.ThreadListResponse{}, fmt.Errorf("%w: invalid box filter %q", contract.ErrInvalidInput, filter.Box)
	}

	msgs, err := s.handoffs.List(ctx, "")
	if err != nil {
		return schema.ThreadListResponse{}, err
	}

	groups := groupMessagesByRoot(msgs)
	threads := make([]schema.ThreadSummary, 0, len(groups))
	for rootID, group := range groups {
		sortMessagesChronologically(group)
		summary, hasActive := buildThreadSummary(rootID, group)
		if !matchesThreadFilter(group, summary, hasActive, box, filter.ToMode, filter.SessionID) {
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
		BoardPath:        boardPath,
		BoardMarkdown:    boardMarkdown,
		GitDiffStat:      gitDiff,
		SenderViolations: senderViolations,
		Messages:         msgs,
	}, nil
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

func (s *threadService) AskMessage(ctx context.Context, parentID string, req schema.AskMessageRequest) (schema.AskMessageResponse, error) {
	if s.handoffs == nil {
		return schema.AskMessageResponse{}, fmt.Errorf("%w: handoff repository is nil", contract.ErrInvalidInput)
	}
	trimmedID := strings.TrimSpace(parentID)
	if trimmedID == "" {
		return schema.AskMessageResponse{}, fmt.Errorf("%w: parent_id is required", contract.ErrInvalidInput)
	}
	if err := req.Validate(); err != nil {
		return schema.AskMessageResponse{}, fmt.Errorf("%w: %v", contract.ErrInvalidInput, err)
	}
	res, err := s.handoffs.Ask(ctx, trimmedID, req, defaultWebActor)
	if err != nil {
		return schema.AskMessageResponse{}, err
	}
	s.notify()
	return res, nil
}

func (s *threadService) ReplyMessage(ctx context.Context, id string, req schema.ReplyMessageRequest) (schema.ReplyMessageResponse, error) {
	if s.handoffs == nil {
		return schema.ReplyMessageResponse{}, fmt.Errorf("%w: handoff repository is nil", contract.ErrInvalidInput)
	}
	trimmedID := strings.TrimSpace(id)
	if trimmedID == "" {
		return schema.ReplyMessageResponse{}, fmt.Errorf("%w: message id is required", contract.ErrInvalidInput)
	}
	if err := req.Validate(); err != nil {
		return schema.ReplyMessageResponse{}, fmt.Errorf("%w: %v", contract.ErrInvalidInput, err)
	}
	res, err := s.handoffs.Reply(ctx, trimmedID, req, defaultWebActor)
	if err != nil {
		return schema.ReplyMessageResponse{}, err
	}
	s.notify()
	return res, nil
}

func (s *threadService) ResolveMessage(ctx context.Context, id string, req schema.ResolveMessageRequest) (schema.ResolveMessageResponse, error) {
	if s.handoffs == nil {
		return schema.ResolveMessageResponse{}, fmt.Errorf("%w: handoff repository is nil", contract.ErrInvalidInput)
	}
	trimmedID := strings.TrimSpace(id)
	if trimmedID == "" {
		return schema.ResolveMessageResponse{}, fmt.Errorf("%w: message id is required", contract.ErrInvalidInput)
	}
	res, err := s.handoffs.Resolve(ctx, trimmedID, req, defaultWebActor)
	if err != nil {
		return schema.ResolveMessageResponse{}, err
	}
	s.notify()
	return res, nil
}

func (s *threadService) ApproveMessage(ctx context.Context, id string) (schema.ApproveMessageResponse, error) {
	if s.handoffs == nil {
		return schema.ApproveMessageResponse{}, fmt.Errorf("%w: handoff repository is nil", contract.ErrInvalidInput)
	}
	trimmedID := strings.TrimSpace(id)
	if trimmedID == "" {
		return schema.ApproveMessageResponse{}, fmt.Errorf("%w: message id is required", contract.ErrInvalidInput)
	}
	res, err := s.handoffs.Approve(ctx, trimmedID, defaultWebActor)
	if err != nil {
		return schema.ApproveMessageResponse{}, err
	}
	s.notify()
	return res, nil
}

func (s *threadService) RejectMessage(ctx context.Context, id string, req schema.RejectMessageRequest) (schema.Message, error) {
	if s.handoffs == nil {
		return schema.Message{}, fmt.Errorf("%w: handoff repository is nil", contract.ErrInvalidInput)
	}
	trimmedID := strings.TrimSpace(id)
	if trimmedID == "" {
		return schema.Message{}, fmt.Errorf("%w: message id is required", contract.ErrInvalidInput)
	}
	if err := req.Validate(); err != nil {
		return schema.Message{}, fmt.Errorf("%w: %v", contract.ErrInvalidInput, err)
	}
	msg, err := s.handoffs.Reject(ctx, trimmedID, req.Reason, defaultWebActor)
	if err != nil {
		return schema.Message{}, err
	}
	s.notify()
	return msg, nil
}

func (s *threadService) CancelMessage(ctx context.Context, id string, req schema.CancelMessageRequest) (schema.Message, error) {
	if s.handoffs == nil {
		return schema.Message{}, fmt.Errorf("%w: handoff repository is nil", contract.ErrInvalidInput)
	}
	trimmedID := strings.TrimSpace(id)
	if trimmedID == "" {
		return schema.Message{}, fmt.Errorf("%w: message id is required", contract.ErrInvalidInput)
	}
	msg, err := s.handoffs.Cancel(ctx, trimmedID, req.Reason, defaultWebActor)
	if err != nil {
		return schema.Message{}, err
	}
	s.notify()
	return msg, nil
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
		statusQueued:          0,
		statusDelivered:       0,
		statusInProgress:      0,
		statusWaitingResponse: 0,
		statusResolved:        0,
		statusRejected:        0,
		statusCancelled:       0,
	}
}

func isActiveHandoffStatus(status string) bool {
	switch status {
	case statusPendingApproval, statusQueued, statusDelivered, statusInProgress, statusWaitingResponse:
		return true
	default:
		return false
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

func findRootMessage(rootID string, sortedMsgs []schema.Message) schema.Message {
	for _, msg := range sortedMsgs {
		if msg.ID == rootID {
			return msg
		}
	}
	return sortedMsgs[0]
}

func buildThreadSummary(rootID string, sortedMsgs []schema.Message) (schema.ThreadSummary, bool) {
	rootMsg := findRootMessage(rootID, sortedMsgs)
	latest := sortedMsgs[len(sortedMsgs)-1]
	maxUpdated := latest.UpdatedAt
	hasPending := false
	hasWaiting := false
	hasActive := false

	for _, msg := range sortedMsgs {
		if msg.Status == statusPendingApproval {
			hasPending = true
		}
		if msg.Status == statusWaitingResponse {
			hasWaiting = true
		}
		if isActiveHandoffStatus(msg.Status) {
			hasActive = true
		}
		if msg.UpdatedAt.After(maxUpdated) {
			maxUpdated = msg.UpdatedAt
		}
	}

	return schema.ThreadSummary{
		RootID:             rootID,
		Subject:            rootMsg.Summary,
		LatestMessageID:    latest.ID,
		LatestType:         latest.Type,
		LatestStatus:       latest.Status,
		LatestFrom:         latest.From,
		LatestTo:           latest.To,
		HasPendingApproval: hasPending,
		HasWaitingResponse: hasWaiting,
		MessageCount:       len(sortedMsgs),
		UpdatedAt:          maxUpdated,
	}, hasActive
}

func matchesThreadFilter(
	group []schema.Message,
	summary schema.ThreadSummary,
	hasActive bool,
	box string,
	toMode string,
	sessionID string,
) bool {
	if box == statusPendingApproval && !summary.HasPendingApproval {
		return false
	}
	if box == "active" && !hasActive {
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
