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
	policies      contract.PolicyRepo
	files         contract.FileReader
	git           contract.GitInspector
	workflow      contract.WorkflowRepo
	semantics     contract.SemanticsRepo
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
	return NewThreadServiceWithRepos(workspaceRoot, contract.VaultRepos{
		Handoffs: handoffs,
		Sessions: sessions,
		Files:    files,
		Git:      git,
		Workflow: workflow,
	}, events)
}

// NewThreadServiceWithRepos creates a contract.ThreadService with full VaultRepos
// for AG-19 pipeline summaries, stage guardrails, and handoff artifacts.
func NewThreadServiceWithRepos(
	workspaceRoot string,
	repos contract.VaultRepos,
	events contract.EventBroker,
) contract.ThreadService {
	return &threadService{
		workspaceRoot: workspaceRoot,
		handoffs:      repos.Handoffs,
		sessions:      repos.Sessions,
		policies:      repos.Policies,
		files:         repos.Files,
		git:           repos.Git,
		workflow:      repos.Workflow,
		semantics:     repos.Semantics,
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
	openMsgs := filterOpenThreadMessages(msgs, threadStates)
	pendingApprovalCount := 0
	for _, msg := range openMsgs {
		if msg.Status == statusPendingApproval {
			pendingApprovalCount++
		}
	}

	openCount := 0
	closedCount := 0
	for rootID := range groups {
		if isThreadClosed(rootID, threadStates) {
			closedCount++
		} else {
			openCount++
		}
	}

	now := time.Now()
	blockedCount := 0
	for _, sess := range activeSessions {
		if deriveSessionState(sess, openMsgs, now) == schema.SessionStateBlocked {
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
		PendingApprovalCount: pendingApprovalCount,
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

	var activeSessions []schema.SessionView
	if s.sessions != nil {
		list, sessErr := s.sessions.ListActive(ctx)
		if sessErr != nil {
			return schema.ThreadListResponse{}, sessErr
		}
		activeSessions = list
	}
	semPolicy := s.loadSemanticsPolicy(ctx)
	msgRootByID := indexMsgRootByID(msgs)

	now := time.Now()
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
		summary.Pipeline = buildThreadPipeline(pipelineBuildInput{
			RootID:         rootID,
			ThreadStatus:   summary.ThreadStatus,
			Messages:       group,
			ActiveSessions: activeSessions,
			MsgRootByID:    msgRootByID,
			WorkflowGates:  s.evaluateWorkflowGates(ctx, rootID),
			Semantics:      semPolicy,
			IncludeDetail:  false,
			Now:            now,
		})
		threads = append(threads, summary)
	}

	sortThreadSummaries(threads, box)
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
	chronologicalMsgs := make([]schema.Message, len(msgs))
	copy(chronologicalMsgs, msgs)

	rootMsg := findRootMessage(trimmedRoot, msgs)
	boardPath := normalizeBoardPath(s.workspaceRoot, rootMsg.BoardPath, trimmedRoot)

	// Sort messages latest-first (created_at DESC) for the detail thread pane.
	sortMessagesLatestFirst(msgs)

	threadStatus, closedBy, closedAt, err := s.loadThreadState(ctx, trimmedRoot)
	if err != nil {
		return schema.ThreadDetailResponse{}, err
	}

	boardMarkdown, err := s.loadBoardMarkdown(ctx, boardPath)
	if err != nil {
		return schema.ThreadDetailResponse{}, err
	}

	gitDiff := schema.GitDiffStat{Available: false}
	if s.git != nil {
		gitDiff = s.git.DiffStat(ctx)
	}

	var activeSessions []schema.SessionView
	if s.sessions != nil {
		list, sessErr := s.sessions.ListActive(ctx)
		if sessErr != nil {
			return schema.ThreadDetailResponse{}, sessErr
		}
		activeSessions = list
	}

	msgRootByID, err := s.buildSessionMsgRootMap(ctx, chronologicalMsgs, activeSessions)
	if err != nil {
		return schema.ThreadDetailResponse{}, err
	}

	senderViolations := collectSenderViolationsFromSessions(msgs, activeSessions)
	wfGates := s.evaluateWorkflowGates(ctx, trimmedRoot)
	pipeline := buildThreadPipeline(pipelineBuildInput{
		RootID:         trimmedRoot,
		ThreadStatus:   threadStatus,
		Messages:       chronologicalMsgs,
		ActiveSessions: activeSessions,
		MsgRootByID:    msgRootByID,
		WorkflowGates:  wfGates,
		Semantics:      s.loadSemanticsPolicy(ctx),
		PolicySnapshot: s.loadPolicySnapshot(),
		IncludeDetail:  true,
		Now:            time.Now(),
	})

	return schema.ThreadDetailResponse{
		RootID:            trimmedRoot,
		Subject:           rootMsg.Summary,
		ThreadStatus:      threadStatus,
		ClosedBy:          closedBy,
		ClosedAt:          closedAt,
		BoardPath:         boardPath,
		BoardMarkdown:     boardMarkdown,
		GitDiffStat:       gitDiff,
		ChangeAudit:       buildChangeAudit(gitDiff, chronologicalMsgs, activeSessions),
		SenderViolations:  senderViolations,
		WorkflowGates:     wfGates,
		Pipeline:          pipeline,
		SensitiveBoundary: buildSensitiveBoundary(gitDiff, chronologicalMsgs),
		Messages:          msgs,
	}, nil
}

func (s *threadService) GetFileDiff(ctx context.Context, relPath, baseRef string) (schema.GitFileDiffResponse, error) {
	if s.git == nil {
		return schema.GitFileDiffResponse{}, fmt.Errorf("%w: git inspector is not initialized", contract.ErrInvalidInput)
	}
	if strings.TrimSpace(relPath) == "" {
		return schema.GitFileDiffResponse{}, fmt.Errorf("%w: path is required", contract.ErrInvalidInput)
	}
	return s.git.FileDiff(ctx, relPath, baseRef)
}

func (s *threadService) loadThreadState(ctx context.Context, rootID string) (string, string, *time.Time, error) {
	st, err := s.handoffs.GetThreadState(ctx, rootID)
	if err != nil {
		if errors.Is(err, contract.ErrNotFound) {
			return threadStatusOpen, "", nil, nil
		}
		return "", "", nil, err
	}
	if st == nil {
		return threadStatusOpen, "", nil, nil
	}
	status := st.Status
	if status == "" {
		status = threadStatusOpen
	}
	return status, st.ClosedBy, st.ClosedAt, nil
}

func (s *threadService) loadBoardMarkdown(ctx context.Context, boardPath string) (string, error) {
	if s.files == nil {
		return "", nil
	}
	fc, err := s.files.ReadWorkspaceFile(ctx, boardPath)
	if err != nil {
		if errors.Is(err, contract.ErrNotFound) {
			return "", nil
		}
		return "", err
	}
	return fc.Content, nil
}

func indexMsgRootByID(msgs []schema.Message) map[string]string {
	m := make(map[string]string, len(msgs))
	for _, msg := range msgs {
		m[msg.ID] = effectiveRootID(msg)
	}
	return m
}

func sortThreadSummaries(threads []schema.ThreadSummary, box string) {
	sort.Slice(threads, func(i, j int) bool {
		if box == threadStatusOpen {
			ri := schema.AttentionNone
			if threads[i].Pipeline != nil {
				ri = threads[i].Pipeline.AttentionLevel
			}
			rj := schema.AttentionNone
			if threads[j].Pipeline != nil {
				rj = threads[j].Pipeline.AttentionLevel
			}
			if rankI, rankJ := attentionSortRank(ri), attentionSortRank(rj); rankI != rankJ {
				return rankI < rankJ
			}
		}
		if threads[i].UpdatedAt.Equal(threads[j].UpdatedAt) {
			return threads[i].RootID < threads[j].RootID
		}
		return threads[i].UpdatedAt.After(threads[j].UpdatedAt)
	})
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

func (s *threadService) loadSemanticsPolicy(ctx context.Context) *schema.ModeSemanticsResponse {
	if s.semantics == nil {
		return nil
	}
	sem, err := s.semantics.Get(ctx)
	if err != nil {
		return nil
	}
	return &sem
}

func (s *threadService) loadPolicySnapshot() *contract.PolicySnapshot {
	if s.policies == nil {
		return nil
	}
	snap := s.policies.LoadForWorkspace(strings.TrimSpace(s.workspaceRoot))
	return &snap
}

func (s *threadService) buildSessionMsgRootMap(
	ctx context.Context,
	threadMsgs []schema.Message,
	activeSessions []schema.SessionView,
) (map[string]string, error) {
	m := make(map[string]string, len(threadMsgs)+len(activeSessions))
	for _, msg := range threadMsgs {
		m[msg.ID] = effectiveRootID(msg)
	}
	if s.handoffs == nil {
		return m, nil
	}
	for _, sess := range activeSessions {
		hid := strings.TrimSpace(sess.ActiveHandoffID)
		if hid == "" || strings.TrimSpace(sess.ActiveRootID) != "" {
			continue
		}
		if _, exists := m[hid]; exists {
			continue
		}
		fetched, err := s.handoffs.Get(ctx, hid)
		if err != nil {
			if errors.Is(err, contract.ErrNotFound) {
				continue
			}
			return nil, err
		}
		if fetched != nil {
			m[hid] = effectiveRootID(*fetched)
		}
	}
	return m, nil
}

func collectSenderViolationsFromSessions(msgs []schema.Message, activeSessions []schema.SessionView) map[string]int {
	violations := make(map[string]int)
	if len(activeSessions) == 0 {
		return violations
	}
	senderIDs := make(map[string]struct{})
	for _, msg := range msgs {
		if sid := strings.TrimSpace(msg.From.SessionID); sid != "" {
			senderIDs[sid] = struct{}{}
		}
	}
	if len(senderIDs) == 0 {
		return violations
	}
	for _, sess := range activeSessions {
		if _, ok := senderIDs[sess.ID]; ok {
			violations[sess.ID] = sess.ViolationCount
		}
	}
	return violations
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

func isThreadClosed(rootID string, states map[string]schema.ThreadStateResponse) bool {
	if len(states) == 0 {
		return false
	}
	st, ok := states[rootID]
	return ok && st.Status == threadStatusClosed
}

func filterOpenThreadMessages(msgs []schema.Message, states map[string]schema.ThreadStateResponse) []schema.Message {
	if len(msgs) == 0 || len(states) == 0 {
		return msgs
	}
	out := make([]schema.Message, 0, len(msgs))
	for _, msg := range msgs {
		if isThreadClosed(effectiveRootID(msg), states) {
			continue
		}
		out = append(out, msg)
	}
	return out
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

	hasPending := false
	for _, msg := range sortedMsgs {
		if threadStatus != threadStatusClosed && msg.Status == statusPendingApproval {
			hasPending = true
		}
		if msg.UpdatedAt.After(maxUpdated) {
			maxUpdated = msg.UpdatedAt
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
		if summary.ThreadStatus == threadStatusClosed || !summary.HasPendingApproval {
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
