package handoff

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"guard/internal/hub/session"
)

type coordinator struct {
	store         Store
	board         BoardWriter
	sessMgr       *session.Manager
	workspaceRoot string
	knownModes    []string
	trust         TrustPolicy
	workflow      *WorkflowPolicy
	renderer      TemplateRenderer
	now           func() time.Time
}

var _ Coordinator = (*coordinator)(nil)

// NewCoordinator constructs the Single Writer Handoff Coordinator using the built-in default TemplateRenderer.
func NewCoordinator(
	store Store,
	board BoardWriter,
	sessMgr *session.Manager,
	workspaceRoot string,
	knownModes []string,
	trust TrustPolicy,
) (Coordinator, error) {
	return NewCoordinatorWithRenderer(store, board, sessMgr, workspaceRoot, knownModes, trust, nil)
}

// NewCoordinatorWithRenderer constructs the Single Writer Handoff Coordinator with an explicit TemplateRenderer
// (falling back to the built-in default when renderer is nil).
func NewCoordinatorWithRenderer(
	store Store,
	board BoardWriter,
	sessMgr *session.Manager,
	workspaceRoot string,
	knownModes []string,
	trust TrustPolicy,
	renderer TemplateRenderer,
) (Coordinator, error) {
	return NewCoordinatorWithWorkflow(store, board, sessMgr, workspaceRoot, knownModes, trust, nil, renderer)
}

// NewCoordinatorWithWorkflow constructs the Single Writer Handoff Coordinator with an optional
// explicit WorkflowPolicy override and TemplateRenderer. When workflow is nil, effective workflow
// policy is resolved dynamically (SQLite WorkflowStore > guard-policy.yaml > none).
func NewCoordinatorWithWorkflow(
	store Store,
	board BoardWriter,
	sessMgr *session.Manager,
	workspaceRoot string,
	knownModes []string,
	trust TrustPolicy,
	workflow *WorkflowPolicy,
	renderer TemplateRenderer,
) (Coordinator, error) {
	if store == nil {
		return nil, fmt.Errorf("%w: store is required", ErrInvalidItem)
	}
	if board == nil {
		return nil, fmt.Errorf("%w: board writer is required", ErrInvalidItem)
	}
	var wfCopy *WorkflowPolicy
	if workflow != nil {
		if err := ValidateWorkflowPolicy(*workflow); err != nil {
			return nil, err
		}
		norm := normalizeWorkflowPolicy(*workflow)
		wfCopy = &norm
	}
	if renderer == nil {
		var err error
		renderer, err = getDefaultTemplateRenderer()
		if err != nil {
			return nil, err
		}
	}
	return &coordinator{
		store:         store,
		board:         board,
		sessMgr:       sessMgr,
		workspaceRoot: strings.TrimSpace(workspaceRoot),
		knownModes:    append([]string(nil), knownModes...),
		trust:         trust,
		workflow:      wfCopy,
		renderer:      renderer,
		now:           time.Now,
	}, nil
}

func (c *coordinator) Send(ctx context.Context, req SendRequest) (HandoffItem, error) {
	now := c.now().UTC()
	id, err := GenerateID(now)
	if err != nil {
		return HandoffItem{}, err
	}

	rootID, parentID, err := c.resolveSendRootID(ctx, id, req.ThreadID, req.ParentID)
	if err != nil {
		return HandoffItem{}, err
	}

	boardPath, err := c.board.BoardPath(rootID)
	if err != nil {
		return HandoffItem{}, err
	}

	details, escalate := applyEscalationDetails(req.Details, req.Escalate)
	item := HandoffItem{
		ID:         id,
		RootID:     rootID,
		ParentID:   parentID,
		BoardPath:  boardPath,
		Type:       HandoffType(strings.ToLower(strings.TrimSpace(string(req.Type)))),
		From:       normalizeNode(req.From),
		To:         normalizeNode(req.To),
		Summary:    strings.TrimSpace(req.Summary),
		Details:    details,
		References: cleanStringSlice(req.References),
		Targets:    cleanStringSlice(req.Targets),
		Payload:    strings.TrimSpace(req.Payload),
		Status:     StatusPendingApproval,
		CreatedAt:  now,
		UpdatedAt:  now,
	}
	if err := item.ValidateWithModes(c.effectiveKnownModes(ctx)); err != nil {
		return HandoffItem{}, err
	}
	if err := c.enforceWorkflowGuard(ctx, item, escalate, now); err != nil {
		return HandoffItem{}, err
	}

	effectiveTrust, viaOverride, trustErrReason := c.effectiveTrustPolicy()
	autoApproveEligible, autoApproveHoldReason := c.evaluateAutoApprove(ctx, effectiveTrust, trustErrReason, item)

	initNote := "ticket created"
	if autoApproveHoldReason != "" {
		initNote = fmt.Sprintf("ticket created (%s)", autoApproveHoldReason)
	}

	actor := resolveActor(req.Actor, item.From)
	created, err := c.store.Create(ctx, item, StatusTransition{
		To:        StatusPendingApproval,
		Actor:     actor,
		Note:      initNote,
		Timestamp: now,
	})
	if err != nil {
		return HandoffItem{}, err
	}

	// Reopen a closed thread automatically once a follow-up ticket is persisted.
	if rootID != created.ID {
		st, stErr := c.store.GetThreadState(ctx, rootID)
		if stErr != nil && !errors.Is(stErr, ErrNotFound) {
			return HandoffItem{}, stErr
		}
		if st != nil && st.Status == ThreadClosed {
			if _, openErr := c.store.SetThreadStatus(ctx, rootID, ThreadOpen, actor, now); openErr != nil {
				return HandoffItem{}, openErr
			}
		}
	}

	if _, err := c.board.Append(BoardEntry{
		Ticket:     created,
		EventLabel: boardSendEventLabel(created),
		Timestamp:  now,
	}); err != nil {
		return HandoffItem{}, err
	}

	if autoApproveEligible {
		res, err := c.approveInternal(ctx, created.ID, "", "system(auto-approve)", viaOverride)
		if err != nil {
			return created, nil
		}
		return res.Item, nil
	}
	return created, nil
}

func (c *coordinator) Approve(ctx context.Context, id, comment, actor string) (ApproveResult, error) {
	return c.approveInternal(ctx, id, comment, actor, false)
}

func (c *coordinator) approveInternal(ctx context.Context, id, comment, actor string, viaOverride bool) (ApproveResult, error) {
	if !ValidSafeID(id) {
		return ApproveResult{}, fmt.Errorf("%w: invalid id %q", ErrInvalidItem, id)
	}
	cleanComment := strings.TrimSpace(comment)
	if len([]rune(cleanComment)) > 2000 {
		return ApproveResult{}, fmt.Errorf("%w: approve_comment must be at most 2000 characters", ErrInvalidItem)
	}
	it, err := c.store.Get(ctx, id)
	if err != nil {
		return ApproveResult{}, err
	}
	if NormalizeLegacyStatus(it.Status, false) != StatusPendingApproval {
		return ApproveResult{}, fmt.Errorf("%w: ticket %s is in status %q", ErrInvalidTransition, id, it.Status)
	}

	now := c.now().UTC()
	if strings.TrimSpace(actor) == "" {
		actor = "user"
	}

	if IsHumanTarget(it.To.Mode) {
		return c.approveHumanTarget(ctx, it, cleanComment, actor, now)
	}
	return c.approveAgentTarget(ctx, it, cleanComment, actor, viaOverride, now)
}

func (c *coordinator) approveHumanTarget(
	ctx context.Context,
	it *HandoffItem,
	cleanComment string,
	actor string,
	now time.Time,
) (ApproveResult, error) {
	if cleanComment == "" {
		updated, err := c.store.Transition(ctx, it.ID, StatusSent, StatusTransition{
			From:      it.Status,
			To:        StatusSent,
			Actor:     actor,
			Note:      "approved (human ack)",
			Timestamp: now,
		}, func(cur *HandoffItem) error {
			cur.ApproveComment = ""
			cur.To.Mode = ModeHuman
			return nil
		})
		if err != nil {
			return ApproveResult{}, err
		}
		c.reconcileWorkspaceScopes(ctx)
		return ApproveResult{
			Item:       *updated,
			Pushed:     false,
			PushReason: "human_ack_only",
		}, nil
	}

	senderSess, senderSessionID := c.resolveSenderSession(it.From)
	noteTarget := senderSessionID
	if noteTarget == "" {
		noteTarget = strings.ToUpper(strings.TrimSpace(it.From.Mode))
	}
	note := fmt.Sprintf("approved and replied to %s — %s", noteTarget, cleanComment)
	if noteTarget == "" {
		note = fmt.Sprintf("approved and replied — %s", cleanComment)
	}

	updated, err := c.store.Transition(ctx, it.ID, StatusSent, StatusTransition{
		From:      it.Status,
		To:        StatusSent,
		Actor:     actor,
		Note:      note,
		Timestamp: now,
	}, func(cur *HandoffItem) error {
		cur.ApproveComment = cleanComment
		cur.To.Mode = ModeHuman
		return nil
	})
	if err != nil {
		return ApproveResult{}, err
	}

	if _, err := c.board.Append(BoardEntry{
		Ticket:     *updated,
		EventLabel: "APPROVED",
		Note:       "",
		Timestamp:  now,
	}); err != nil {
		return ApproveResult{}, err
	}

	var (
		inboxPath  string
		buffered   bool
		pushed     bool
		pushReason string
	)
	if senderSess != nil {
		wfCtx := c.resolvePromptWorkflowContext(ctx, senderSess.Mode)
		semCtx := c.resolvePromptSemanticsContext(ctx, senderSess.Mode)
		effModes := c.effectiveKnownModes(ctx)
		inboxPath, err = c.deliverToInbox(senderSess.ID, *updated, false, effModes, wfCtx, semCtx)
		if err != nil {
			return ApproveResult{}, fmt.Errorf("deliver human reply to sender session %s: %w", senderSess.ID, err)
		}
		if senderSess.Paused {
			pushReason = "session_paused"
		} else {
			pushed = pushWakeupPromptWithContext(ctx, c.sessMgr, senderSess, *updated, false, c.renderer, effModes, wfCtx, semCtx)
			if pushed && c.sessMgr != nil {
				_, _ = c.sessMgr.SetActivity(senderSess.ID, session.ActivityWorking, "wakeup")
			}
			if !pushed {
				pushReason = "socket_unavailable_or_failed"
			}
		}
	} else {
		buffered = true
		pushReason = "offline_buffered"
	}

	c.reconcileWorkspaceScopes(ctx)

	return ApproveResult{
		Item:        *updated,
		SessionID:   senderSessionID,
		InboxPath:   inboxPath,
		ScopeLocked: false,
		Buffered:    buffered,
		Pushed:      pushed,
		PushReason:  pushReason,
	}, nil
}

func (c *coordinator) approveAgentTarget(
	ctx context.Context,
	it *HandoffItem,
	cleanComment string,
	actor string,
	viaOverride bool,
	now time.Time,
) (ApproveResult, error) {
	targetSess, crossWorkspaceTarget, err := c.resolveTargetSession(it.To)
	if err != nil {
		return ApproveResult{}, err
	}

	targetSessionID := it.To.SessionID
	if crossWorkspaceTarget {
		targetSessionID = ""
	}
	targetMode := it.To.Mode
	if targetSess != nil {
		targetSessionID = targetSess.ID
		if strings.TrimSpace(targetMode) == "" {
			targetMode = strings.ToLower(strings.TrimSpace(targetSess.Mode))
		}
	}

	note := buildApproveTransitionNote(actor, viaOverride, targetSessionID, cleanComment)

	updated, err := c.store.Transition(ctx, it.ID, StatusSent, StatusTransition{
		From:      it.Status,
		To:        StatusSent,
		Actor:     actor,
		Note:      note,
		Timestamp: now,
	}, func(cur *HandoffItem) error {
		cur.ApproveComment = cleanComment
		if targetSessionID != "" {
			cur.To.SessionID = targetSessionID
		}
		if strings.TrimSpace(cur.To.Mode) == "" && targetMode != "" {
			cur.To.Mode = targetMode
		}
		return nil
	})
	if err != nil {
		return ApproveResult{}, err
	}

	if cleanComment != "" {
		if _, err := c.board.Append(BoardEntry{
			Ticket:     *updated,
			EventLabel: "APPROVED",
			Note:       "",
			Timestamp:  now,
		}); err != nil {
			return ApproveResult{}, err
		}
	}

	scopeLocked := ShouldApplyScopeLock(*updated, targetMode, nil)
	wfCtx := c.resolvePromptWorkflowContext(ctx, targetMode)
	semCtx := c.resolvePromptSemanticsContext(ctx, targetMode)
	effModes := c.effectiveKnownModes(ctx)
	var inboxPath string
	buffered := targetSess == nil && targetSessionID == ""
	if targetSess != nil {
		inboxPath, err = c.deliverToInbox(targetSess.ID, *updated, scopeLocked, effModes, wfCtx, semCtx)
		if err != nil {
			return ApproveResult{}, fmt.Errorf("deliver handoff to session %s: %w", targetSess.ID, err)
		}
	} else if targetSessionID != "" {
		inboxPath, _ = c.deliverToInbox(targetSessionID, *updated, scopeLocked, effModes, wfCtx, semCtx)
	}

	// Reconcile scopes across active workspace sessions (binds target session and releases previous mode if thread moved).
	c.reconcileWorkspaceScopes(ctx)

	var (
		pushed     bool
		pushReason string
	)
	if targetSess != nil && targetSess.Paused {
		pushReason = "session_paused"
	} else {
		// Best-effort wakeup push to target session PTY control socket (non-blocking fallback on failure).
		pushed = pushWakeupPromptWithContext(ctx, c.sessMgr, targetSess, *updated, scopeLocked, c.renderer, effModes, wfCtx, semCtx)
		if pushed && c.sessMgr != nil && targetSess != nil {
			_, _ = c.sessMgr.SetActivity(targetSess.ID, session.ActivityWorking, "wakeup")
		}
		if !pushed {
			switch {
			case buffered:
				pushReason = "offline_buffered"
			case strings.TrimSpace(targetSessionID) == "":
				pushReason = "no_active_session"
			default:
				pushReason = "socket_unavailable_or_failed"
			}
		}
	}

	return ApproveResult{
		Item:        *updated,
		SessionID:   targetSessionID,
		InboxPath:   inboxPath,
		ScopeLocked: scopeLocked && targetSess != nil,
		Buffered:    buffered,
		Pushed:      pushed,
		PushReason:  pushReason,
	}, nil
}

func (c *coordinator) resolveTargetSession(to HandoffNode) (*session.Session, bool, error) {
	if c.sessMgr == nil {
		return nil, false, nil
	}
	if to.SessionID != "" {
		sess, getErr := c.sessMgr.Get(to.SessionID)
		if getErr == nil && sess != nil {
			if strings.TrimSpace(c.workspaceRoot) == "" || session.SameWorkspace(sess.Workspace, c.workspaceRoot) {
				return sess, false, nil
			}
			return nil, true, nil
		}
		return nil, false, nil
	}
	if to.Mode != "" {
		sess, findErr := c.sessMgr.FindActiveByMode(to.Mode, c.workspaceRoot)
		if findErr != nil && !errors.Is(findErr, session.ErrNoActiveSession) {
			return nil, false, fmt.Errorf("find active session for mode %s: %w", to.Mode, findErr)
		}
		return sess, false, nil
	}
	return nil, false, nil
}

func buildApproveTransitionNote(actor string, viaOverride bool, targetSessionID, cleanComment string) string {
	var note string
	if strings.EqualFold(strings.TrimSpace(actor), "system(auto-approve)") {
		if viaOverride {
			note = "auto-approved via runtime override"
		} else {
			note = "auto-approved via policy"
		}
		if targetSessionID != "" {
			note = fmt.Sprintf("%s (sent to %s)", note, targetSessionID)
		}
		return note
	}
	note = "approved and sent"
	if targetSessionID != "" {
		note = fmt.Sprintf("approved and sent to %s", targetSessionID)
	}
	if cleanComment != "" {
		note = fmt.Sprintf("%s — %s", note, cleanComment)
	}
	return note
}

func (c *coordinator) Reject(ctx context.Context, id, reason, actor string) (RejectResult, error) {
	if !ValidSafeID(id) {
		return RejectResult{}, fmt.Errorf("%w: invalid id %q", ErrInvalidItem, id)
	}
	now := c.now().UTC()
	if strings.TrimSpace(actor) == "" {
		actor = "user"
	}
	cleanReason := strings.TrimSpace(reason)

	updated, err := c.store.Transition(ctx, id, StatusRejected, StatusTransition{
		To:        StatusRejected,
		Actor:     actor,
		Note:      cleanReason,
		Timestamp: now,
	}, func(cur *HandoffItem) error {
		cur.RejectReason = cleanReason
		return nil
	})
	if err != nil {
		return RejectResult{}, err
	}

	if _, err := c.board.Append(BoardEntry{
		Ticket:     *updated,
		EventLabel: "REJECTED",
		Note:       cleanReason,
		Timestamp:  now,
	}); err != nil {
		return RejectResult{}, err
	}

	// Best-effort wakeup push to sender session PTY control socket (non-blocking fallback on failure).
	senderSess, senderSessionID := c.resolveSenderSession(updated.From)
	pushed := pushRejectPrompt(ctx, c.sessMgr, senderSess, *updated)
	if pushed && c.sessMgr != nil && senderSess != nil {
		_, _ = c.sessMgr.SetActivity(senderSess.ID, session.ActivityWorking, "wakeup")
	}

	return RejectResult{
		Item:      *updated,
		SessionID: senderSessionID,
		Pushed:    pushed,
	}, nil
}

func (c *coordinator) resolveSenderSession(from HandoffNode) (*session.Session, string) {
	if c.sessMgr == nil {
		return nil, ""
	}
	var senderSess *session.Session
	crossWorkspaceSender := false
	wsRoot := strings.TrimSpace(c.workspaceRoot)

	if sid := strings.TrimSpace(from.SessionID); sid != "" {
		if sess, err := c.sessMgr.Get(sid); err == nil && sess != nil {
			if wsRoot != "" && !session.SameWorkspace(sess.Workspace, wsRoot) {
				crossWorkspaceSender = true
			} else if sess.PID > 0 && session.IsProcessAlive(sess.PID) {
				senderSess = sess
			}
		}
	}

	if senderSess == nil && !crossWorkspaceSender {
		fromMode := strings.ToLower(strings.TrimSpace(from.Mode))
		if fromMode != "" && fromMode != ModeAll && fromMode != "user" {
			if sess, err := c.sessMgr.FindActiveByMode(fromMode, c.workspaceRoot); err == nil && sess != nil {
				senderSess = sess
			}
		}
	}

	if senderSess == nil {
		return nil, ""
	}
	return senderSess, senderSess.ID
}

func (c *coordinator) Inbox(ctx context.Context, mode, sessionID string) ([]HandoffItem, error) {
	states, err := c.store.ListThreadStates(ctx)
	if err != nil {
		return nil, err
	}
	sentItems, err := c.store.List(ctx, ListFilter{Status: StatusSent})
	if err != nil {
		return nil, err
	}

	// Pick the latest sent message per open thread.
	latestByRoot := make(map[string]HandoffItem)
	for _, it := range sentItems {
		rootID := it.RootID
		if rootID == "" {
			rootID = it.ID
		}
		if st, ok := states[rootID]; ok && st.Status == ThreadClosed {
			continue
		}
		prev, exists := latestByRoot[rootID]
		if !exists || it.CreatedAt.After(prev.CreatedAt) || (it.CreatedAt.Equal(prev.CreatedAt) && it.ID > prev.ID) {
			latestByRoot[rootID] = it
		}
	}

	normMode := strings.ToLower(strings.TrimSpace(mode))
	sid := strings.TrimSpace(sessionID)

	out := make([]HandoffItem, 0, len(latestByRoot))
	for _, it := range latestByRoot {
		if matchesInboxItem(it, normMode, sid) {
			out = append(out, it)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.After(out[j].CreatedAt)
		}
		return out[i].ID > out[j].ID
	})
	return out, nil
}

func (c *coordinator) SyncSessionScope(ctx context.Context, mode, sessionID string) error {
	if c.sessMgr == nil {
		return nil
	}
	sid := strings.TrimSpace(sessionID)
	if !ValidSafeID(sid) {
		return fmt.Errorf("%w: %q", ErrInvalidSessionID, sessionID)
	}
	normMode := strings.ToLower(strings.TrimSpace(mode))
	if sess, err := c.sessMgr.Get(sid); err == nil && sess != nil {
		// Preserve operator-locked manual Scope Lock across handoff events.
		if sess.ManualScopeLock {
			return nil
		}
		if normMode == "" {
			normMode = strings.ToLower(strings.TrimSpace(sess.Mode))
		}
	}

	inboxItems, err := c.Inbox(ctx, normMode, sid)
	if err != nil {
		return err
	}

	var scopePaths []string
	seen := make(map[string]bool)
	for _, it := range inboxItems {
		if !ShouldApplyScopeLock(it, normMode, nil) {
			continue
		}
		for _, t := range it.Targets {
			if !seen[t] {
				seen[t] = true
				scopePaths = append(scopePaths, t)
			}
		}
	}
	_, err = c.sessMgr.UpdateScope(sid, scopePaths)
	return err
}

func (c *coordinator) CloseThread(ctx context.Context, rootID, actor string) (ThreadState, error) {
	trimmedRoot := strings.TrimSpace(rootID)
	if !ValidSafeID(trimmedRoot) {
		return ThreadState{}, fmt.Errorf("%w: invalid root_id %q", ErrInvalidItem, rootID)
	}
	now := c.now().UTC()
	st, err := c.store.SetThreadStatus(ctx, trimmedRoot, ThreadClosed, actor, now)
	if err != nil {
		return ThreadState{}, err
	}

	effectiveActor := strings.TrimSpace(actor)
	if effectiveActor == "" {
		effectiveActor = "user"
	}
	items, listErr := c.store.List(ctx, ListFilter{RootID: trimmedRoot})
	if listErr != nil {
		return ThreadState{}, listErr
	}
	for _, it := range items {
		if NormalizeLegacyStatus(it.Status, false) != StatusPendingApproval || !IsHumanTarget(it.To.Mode) {
			continue
		}
		if _, trErr := c.store.Transition(ctx, it.ID, StatusSent, StatusTransition{
			From:      it.Status,
			To:        StatusSent,
			Actor:     effectiveActor,
			Note:      "closed with thread (human ack)",
			Timestamp: now,
		}, func(cur *HandoffItem) error {
			cur.To.Mode = ModeHuman
			return nil
		}); trErr != nil {
			return ThreadState{}, trErr
		}
	}

	c.reconcileWorkspaceScopes(ctx)
	return st, nil
}

func (c *coordinator) ReopenThread(ctx context.Context, rootID, actor string) (ThreadState, error) {
	if !ValidSafeID(strings.TrimSpace(rootID)) {
		return ThreadState{}, fmt.Errorf("%w: invalid root_id %q", ErrInvalidItem, rootID)
	}
	st, err := c.store.SetThreadStatus(ctx, strings.TrimSpace(rootID), ThreadOpen, actor, c.now().UTC())
	if err != nil {
		return ThreadState{}, err
	}
	c.reconcileWorkspaceScopes(ctx)
	return st, nil
}

func (c *coordinator) DeleteThread(ctx context.Context, rootID string) error {
	trimmed := strings.TrimSpace(rootID)
	if !ValidSafeID(trimmed) {
		return fmt.Errorf("%w: invalid root_id %q", ErrInvalidItem, rootID)
	}
	if err := c.store.DeleteThread(ctx, trimmed); err != nil {
		return err
	}
	if c.board != nil {
		if err := c.board.Delete(trimmed); err != nil {
			return err
		}
	}
	c.reconcileWorkspaceScopes(ctx)
	return nil
}

func (c *coordinator) DeleteMessage(ctx context.Context, id string) (string, error) {
	trimmed := strings.TrimSpace(id)
	if !ValidSafeID(trimmed) {
		return "", fmt.Errorf("%w: invalid id %q", ErrInvalidItem, id)
	}
	rootID, err := c.store.DeleteMessage(ctx, trimmed)
	if err != nil {
		return "", err
	}
	if c.board != nil && rootID != "" {
		remaining, listErr := c.store.ListThread(ctx, rootID)
		if listErr != nil {
			c.reconcileWorkspaceScopes(ctx)
			return rootID, listErr
		}
		if len(remaining) == 0 {
			if delErr := c.board.Delete(rootID); delErr != nil {
				c.reconcileWorkspaceScopes(ctx)
				return rootID, delErr
			}
		}
	}
	c.reconcileWorkspaceScopes(ctx)
	return rootID, nil
}

func (c *coordinator) GetThreadState(ctx context.Context, rootID string) (*ThreadState, error) {
	return c.store.GetThreadState(ctx, rootID)
}

func (c *coordinator) ListThreadStates(ctx context.Context) (map[string]ThreadState, error) {
	return c.store.ListThreadStates(ctx)
}

func (c *coordinator) Get(ctx context.Context, id string) (*HandoffItem, error) {
	return c.store.Get(ctx, id)
}

func (c *coordinator) List(ctx context.Context, filter ListFilter) ([]HandoffItem, error) {
	return c.store.List(ctx, filter)
}

// --- Coordinator internal helpers ---

func (c *coordinator) effectiveTrustPolicy() (TrustPolicy, bool, string) {
	if strings.TrimSpace(c.workspaceRoot) != "" {
		ov, err := LoadTrustOverride(c.workspaceRoot)
		if err != nil {
			// Fail-Closed: if the runtime override file is unreadable or corrupted,
			// force manual approval so a broken file can never disable Strict HITL.
			return TrustPolicy{
				DefaultApproval:          "manual",
				AutoApproveRules:         nil,
				RequireManualIfScopeLock: true,
				MaxAutoHops:              DefaultMaxAutoHops,
			}, false, fmt.Sprintf("trust override load failed: %v", err)
		}
		if ov != nil {
			return ResolveEffectiveTrustPolicy(c.trust, ov), true, ""
		}
	}
	return ResolveEffectiveTrustPolicy(c.trust, nil), false, ""
}

func (c *coordinator) evaluateAutoApprove(ctx context.Context, trust TrustPolicy, failClosedReason string, item HandoffItem) (eligible bool, holdReason string) {
	// --to human tickets always bypass HOTL and remain pending_approval.
	if IsHumanTarget(item.To.Mode) {
		return false, ""
	}
	if failClosedReason != "" {
		return false, failClosedReason
	}
	if !shouldAutoApproveWithPolicy(trust, item) {
		return false, ""
	}

	maxHops := trust.MaxAutoHops
	if maxHops <= 0 {
		maxHops = DefaultMaxAutoHops
	}

	// Count consecutive auto-approved sent tickets since the last manual approval in this thread.
	if item.RootID != "" && item.RootID != item.ID {
		threadItems, err := c.store.ListThread(ctx, item.RootID)
		if err != nil {
			// Fail-Closed: never bypass circuit breaker when thread history cannot be read.
			return false, fmt.Sprintf("auto-approve thread lookup failed: %v", err)
		}
		if countTrailingAutoHops(threadItems) >= maxHops {
			return false, "auto-approve hop limit reached"
		}
	}
	return true, ""
}

func countTrailingAutoHops(threadItems []HandoffItem) int {
	if len(threadItems) == 0 {
		return 0
	}
	sorted := make([]HandoffItem, len(threadItems))
	copy(sorted, threadItems)
	sort.Slice(sorted, func(i, j int) bool {
		if !sorted[i].CreatedAt.Equal(sorted[j].CreatedAt) {
			return sorted[i].CreatedAt.Before(sorted[j].CreatedAt)
		}
		return sorted[i].ID < sorted[j].ID
	})

	hops := 0
	for i := len(sorted) - 1; i >= 0; i-- {
		st := NormalizeLegacyStatus(sorted[i].Status, false)
		if st != StatusSent {
			continue
		}
		if IsAutoApprovedItem(sorted[i]) {
			hops++
			continue
		}
		// Reached a manual human approval boundary; reset consecutive hop count.
		break
	}
	return hops
}

func shouldAutoApproveWithPolicy(trust TrustPolicy, item HandoffItem) bool {
	if IsHumanTarget(item.To.Mode) {
		return false
	}
	// RequireManualIfScopeLock defaults to true when AutoApproveRules/auto are configured
	// unless explicitly set false; if Scope Lock applies and RequireManualIfScopeLock is true,
	// force manual approval.
	if trust.RequireManualIfScopeLock && ShouldApplyScopeLock(item, item.To.Mode, nil) {
		return false
	}

	if strings.EqualFold(strings.TrimSpace(trust.DefaultApproval), "auto") {
		return true
	}

	for _, rule := range trust.AutoApproveRules {
		if rule.Type != "" && rule.Type != item.Type {
			continue
		}
		if strings.TrimSpace(rule.From) != "" && !strings.EqualFold(strings.TrimSpace(rule.From), item.From.Mode) {
			continue
		}
		if strings.TrimSpace(rule.To) != "" && !strings.EqualFold(strings.TrimSpace(rule.To), item.To.Mode) {
			continue
		}
		return true
	}
	return false
}

func (c *coordinator) deliverToInbox(
	sessionID string,
	item HandoffItem,
	scopeLocked bool,
	availableModes []string,
	wfCtx WorkflowPromptContext,
	semCtx ModeSemanticsPromptContext,
) (string, error) {
	if !ValidSafeID(sessionID) {
		return "", fmt.Errorf("%w: %q", ErrInvalidSessionID, sessionID)
	}
	sessionDir := ""
	if c.sessMgr != nil {
		sessionDir = c.sessMgr.Dir()
	}
	if strings.TrimSpace(sessionDir) == "" {
		var err error
		sessionDir, err = DefaultSessionDir()
		if err != nil {
			return "", err
		}
	}

	inboxPath := filepath.Join(sessionDir, sessionID+".inbox")
	lockPath := filepath.Join(sessionDir, "."+sessionID+".inbox.lock")

	var (
		envelope string
		err      error
	)
	if tr, ok := c.renderer.(*templateRenderer); ok {
		envelope, err = tr.renderEnvelopeWithAllContext(item, scopeLocked, availableModes, wfCtx, semCtx)
	} else {
		envelope, err = c.renderer.RenderEnvelope(item, scopeLocked)
	}
	if err != nil {
		return "", err
	}

	err = withFileLock(lockPath, func() error {
		existing, readErr := os.ReadFile(inboxPath)
		if readErr != nil && !errors.Is(readErr, os.ErrNotExist) {
			return fmt.Errorf("read session inbox: %w", readErr)
		}

		var b strings.Builder
		if len(existing) > 0 {
			b.Write(existing)
			if !strings.HasSuffix(string(existing), "\n") {
				b.WriteString("\n")
			}
			b.WriteString("\n")
		}
		b.WriteString(envelope)
		return writeFileAtomic(inboxPath, []byte(b.String()), 0o600)
	})
	if err != nil {
		return "", err
	}
	return inboxPath, nil
}

func (c *coordinator) reconcileWorkspaceScopes(ctx context.Context) {
	if c.sessMgr == nil {
		return
	}
	sessions, _, err := c.sessMgr.CleanAndListByWorkspace(c.workspaceRoot)
	if err != nil {
		return
	}
	wsRoot := strings.TrimSpace(c.workspaceRoot)
	for _, sess := range sessions {
		if sess == nil || sess.ID == "" {
			continue
		}
		if wsRoot != "" && strings.TrimSpace(sess.Workspace) != "" {
			if !session.SameWorkspace(sess.Workspace, wsRoot) {
				continue
			}
		}
		_ = c.SyncSessionScope(ctx, sess.Mode, sess.ID)
	}
}

func matchesInboxItem(it HandoffItem, normMode, sessionID string) bool {
	if IsHumanTarget(it.To.Mode) {
		// Human ack-only tickets have no agent recipient; human replies with an operator
		// directive route back to the originating sender (or next session of the sender's mode).
		if strings.TrimSpace(it.ApproveComment) == "" {
			return false
		}
		if normMode == "" && sessionID == "" {
			return true
		}
		if sessionID != "" && strings.TrimSpace(it.From.SessionID) == sessionID {
			return true
		}
		if normMode != "" && strings.EqualFold(strings.TrimSpace(it.From.Mode), normMode) {
			return true
		}
		return false
	}
	return matchesRecipient(it.To, normMode, sessionID)
}

func matchesRecipient(to HandoffNode, normMode, sessionID string) bool {
	if normMode == "" && sessionID == "" {
		return true
	}
	targetSID := strings.TrimSpace(to.SessionID)
	if targetSID != "" {
		return sessionID != "" && targetSID == sessionID
	}
	if normMode != "" {
		toMode := strings.ToLower(strings.TrimSpace(to.Mode))
		if toMode == normMode || toMode == ModeAll {
			return true
		}
	}
	return false
}

func normalizeNode(n HandoffNode) HandoffNode {
	mode := strings.ToLower(strings.TrimSpace(n.Mode))
	if IsHumanTarget(mode) {
		mode = ModeHuman
	}
	return HandoffNode{
		Mode:      mode,
		SessionID: strings.TrimSpace(n.SessionID),
	}
}

func cleanStringSlice(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	out := make([]string, 0, len(in))
	for _, s := range in {
		if trimmed := strings.TrimSpace(s); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func resolveActor(actor string, from HandoffNode) string {
	if a := strings.TrimSpace(actor); a != "" {
		return a
	}
	label := formatNodeLabel(from)
	if label != "UNKNOWN" {
		return label
	}
	return "agent"
}

func (c *coordinator) resolveSendRootID(ctx context.Context, newID, rawThreadID, rawParentID string) (string, string, error) {
	threadID := strings.TrimSpace(rawThreadID)
	parentID := strings.TrimSpace(rawParentID)
	if threadID != "" {
		if !ValidSafeID(threadID) {
			return "", "", fmt.Errorf("%w: invalid thread_id %q", ErrInvalidItem, threadID)
		}
		if _, err := c.store.GetThreadState(ctx, threadID); err != nil {
			return "", "", err
		}
		return threadID, parentID, nil
	}
	if parentID == "" {
		return newID, "", nil
	}
	if !ValidSafeID(parentID) {
		return "", "", fmt.Errorf("%w: invalid parent_id %q", ErrInvalidItem, parentID)
	}
	parent, err := c.store.Get(ctx, parentID)
	if err != nil {
		return "", "", err
	}
	if parent.RootID != "" {
		return parent.RootID, parentID, nil
	}
	return parent.ID, parentID, nil
}

func applyEscalationDetails(details *HandoffDetails, escalateFlag bool) (*HandoffDetails, bool) {
	escalate := escalateFlag || (details != nil && details.Escalation)
	if !escalate {
		return details, false
	}
	if details == nil {
		return &HandoffDetails{Escalation: true}, true
	}
	copied := *details
	copied.Escalation = true
	return &copied, true
}

func boardSendEventLabel(item HandoffItem) string {
	label := strings.ToUpper(string(item.Type))
	if item.Details != nil && item.Details.Escalation {
		return label + " (ESCALATION)"
	}
	return label
}

func (c *coordinator) enforceWorkflowGuard(ctx context.Context, item HandoffItem, escalate bool, now time.Time) error {
	fromMode := c.resolveEffectiveNodeMode(item.From)
	toMode := c.resolveEffectiveNodeMode(item.To)

	eff, err := c.effectiveWorkflowPolicy(ctx)
	if err != nil {
		c.recordWorkflowAudit(ctx, WorkflowAuditEntry{
			ThreadID:      item.RootID,
			FromMode:      fromMode,
			ToMode:        toMode,
			HandoffType:   string(item.Type),
			Escalate:      escalate,
			Decision:      workflowDecisionDeny,
			ViolationCode: ViolationPolicyError,
			Reason:        err.Error(),
			PolicySource:  WorkflowSourceYAML,
			CreatedAt:     now,
		})
		return fmt.Errorf("%w [%s]: %v", ErrWorkflowViolation, ViolationPolicyError, err)
	}

	evalInput := WorkflowEvalInput{
		FromMode: fromMode,
		ToMode:   toMode,
		Type:     item.Type,
		ThreadID: item.RootID,
		Escalate: escalate,
		Actor:    resolveActor("", item.From),
	}

	if needsGateHistory(eff.Policy, toMode, escalate, item) {
		threadItems, listErr := c.store.ListThread(ctx, item.RootID)
		if listErr != nil {
			reason := fmt.Sprintf("load thread %s history for gate evaluation: %v", item.RootID, listErr)
			c.recordWorkflowAudit(ctx, WorkflowAuditEntry{
				ThreadID:      item.RootID,
				FromMode:      fromMode,
				ToMode:        toMode,
				HandoffType:   string(item.Type),
				Escalate:      escalate,
				Decision:      workflowDecisionDeny,
				ViolationCode: ViolationPolicyError,
				Reason:        reason,
				PolicyVersion: eff.Version,
				PolicySource:  eff.Source,
				CreatedAt:     now,
			})
			return fmt.Errorf("%w [%s]: %s", ErrWorkflowViolation, ViolationPolicyError, reason)
		}
		evalInput.ThreadItems = threadItems
	}

	res := EvaluateWorkflowGuardDetailed(eff.Policy, evalInput)
	if !res.Allowed {
		c.recordWorkflowAudit(ctx, WorkflowAuditEntry{
			ThreadID:      item.RootID,
			FromMode:      fromMode,
			ToMode:        toMode,
			HandoffType:   string(item.Type),
			Escalate:      escalate,
			Decision:      workflowDecisionDeny,
			ViolationCode: res.ViolationCode,
			Reason:        res.Reason,
			PolicyVersion: eff.Version,
			PolicySource:  eff.Source,
			CreatedAt:     now,
		})
		return fmt.Errorf("%w [%s]: %s", ErrWorkflowViolation, res.ViolationCode, res.Reason)
	}

	if IsHumanTarget(toMode) && (!eff.Policy.IsEmpty() || escalate) {
		c.recordWorkflowAudit(ctx, WorkflowAuditEntry{
			ThreadID:      item.RootID,
			FromMode:      fromMode,
			ToMode:        toMode,
			HandoffType:   string(item.Type),
			Escalate:      escalate,
			Decision:      workflowDecisionAllow,
			PolicyVersion: eff.Version,
			PolicySource:  eff.Source,
			CreatedAt:     now,
		})
	}
	return nil
}

func needsGateHistory(wf WorkflowPolicy, toMode string, escalate bool, item HandoffItem) bool {
	return !wf.IsEmpty() &&
		IsHumanTarget(toMode) &&
		!escalate &&
		len(wf.FinalReport.RequiredGates) > 0 &&
		item.RootID != "" &&
		item.RootID != item.ID
}

func (c *coordinator) effectiveWorkflowPolicy(ctx context.Context) (EffectiveWorkflowPolicy, error) {
	if c.workflow != nil {
		if c.workflow.IsEmpty() {
			return EffectiveWorkflowPolicy{Source: WorkflowSourceNone}, nil
		}
		return EffectiveWorkflowPolicy{
			Source:   WorkflowSourceYAML,
			Version:  0,
			PresetID: detectMatchingPresetID(*c.workflow),
			Policy:   *c.workflow,
		}, nil
	}
	wfStore, _ := c.store.(WorkflowStore)
	return resolveEffectiveWorkflowPolicy(ctx, wfStore, c.workspaceRoot, false)
}

func (c *coordinator) resolvePromptWorkflowContext(ctx context.Context, recipientMode string) WorkflowPromptContext {
	eff, err := c.effectiveWorkflowPolicy(ctx)
	if err != nil || eff.Policy.IsEmpty() {
		return WorkflowPromptContext{}
	}
	return BuildWorkflowPromptContext(eff.Policy, eff.Version, eff.Source, eff.PresetID, recipientMode)
}

func (c *coordinator) effectiveModeSemantics(ctx context.Context) (EffectiveModeSemantics, error) {
	semStore, _ := c.store.(ModeSemanticsStore)
	return resolveEffectiveModeSemantics(ctx, semStore, c.workspaceRoot, false)
}

func (c *coordinator) effectiveKnownModes(ctx context.Context) []string {
	eff, err := c.effectiveModeSemantics(ctx)
	if err != nil || eff.Policy.IsEmpty() {
		return c.knownModes
	}
	return MergeKnownModes(c.knownModes, eff.Policy)
}

func (c *coordinator) resolvePromptSemanticsContext(ctx context.Context, recipientMode string) ModeSemanticsPromptContext {
	eff, err := c.effectiveModeSemantics(ctx)
	if err != nil || eff.Policy.IsEmpty() {
		return ModeSemanticsPromptContext{}
	}
	return BuildModeSemanticsPromptContext(eff.Policy, eff.Version, eff.Source, eff.PresetID, recipientMode)
}

func (c *coordinator) resolveEffectiveNodeMode(n HandoffNode) string {
	sid := strings.TrimSpace(n.SessionID)
	if sid != "" && c.sessMgr != nil {
		if sess, err := c.sessMgr.Get(sid); err == nil && sess != nil {
			wsRoot := strings.TrimSpace(c.workspaceRoot)
			if wsRoot == "" || session.SameWorkspace(sess.Workspace, wsRoot) {
				if m := normalizeWorkflowMode(sess.Mode); m != "" {
					return m
				}
			}
		}
	}
	return normalizeWorkflowMode(n.Mode)
}

func (c *coordinator) recordWorkflowAudit(ctx context.Context, entry WorkflowAuditEntry) {
	wfStore, ok := c.store.(WorkflowStore)
	if !ok || wfStore == nil {
		return
	}
	_ = wfStore.AppendWorkflowAudit(ctx, entry)
}
