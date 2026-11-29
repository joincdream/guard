package handoff

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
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
	if store == nil {
		return nil, fmt.Errorf("%w: store is required", ErrInvalidItem)
	}
	if board == nil {
		return nil, fmt.Errorf("%w: board writer is required", ErrInvalidItem)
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

	parentID := strings.TrimSpace(req.ParentID)
	rootID := id
	if parentID != "" {
		if !ValidSafeID(parentID) {
			return HandoffItem{}, fmt.Errorf("%w: invalid parent_id %q", ErrInvalidItem, parentID)
		}
		parent, err := c.store.Get(ctx, parentID)
		if err != nil {
			return HandoffItem{}, err
		}
		if parent.RootID != "" {
			rootID = parent.RootID
		} else {
			rootID = parent.ID
		}
	}

	boardPath, err := c.board.BoardPath(rootID)
	if err != nil {
		return HandoffItem{}, err
	}

	item := HandoffItem{
		ID:         id,
		RootID:     rootID,
		ParentID:   parentID,
		BoardPath:  boardPath,
		Type:       HandoffType(strings.ToLower(strings.TrimSpace(string(req.Type)))),
		From:       normalizeNode(req.From),
		To:         normalizeNode(req.To),
		Summary:    strings.TrimSpace(req.Summary),
		Details:    req.Details,
		References: cleanStringSlice(req.References),
		Targets:    cleanStringSlice(req.Targets),
		Payload:    strings.TrimSpace(req.Payload),
		Status:     StatusPendingApproval,
		CreatedAt:  now,
		UpdatedAt:  now,
	}
	if err := item.ValidateWithModes(c.knownModes); err != nil {
		return HandoffItem{}, err
	}

	actor := resolveActor(req.Actor, item.From)
	created, err := c.store.Create(ctx, item, StatusTransition{
		To:        StatusPendingApproval,
		Actor:     actor,
		Note:      "ticket created",
		Timestamp: now,
	})
	if err != nil {
		return HandoffItem{}, err
	}

	if _, err := c.board.Append(BoardEntry{
		Ticket:     created,
		EventLabel: strings.ToUpper(string(created.Type)),
		Timestamp:  now,
	}); err != nil {
		return HandoffItem{}, err
	}

	if c.shouldAutoApprove(created) {
		res, err := c.Approve(ctx, created.ID, "system(auto-approve)")
		if err != nil {
			return created, nil
		}
		return res.Item, nil
	}
	return created, nil
}

func (c *coordinator) Approve(ctx context.Context, id, actor string) (ApproveResult, error) {
	if !ValidSafeID(id) {
		return ApproveResult{}, fmt.Errorf("%w: invalid id %q", ErrInvalidItem, id)
	}
	it, err := c.store.Get(ctx, id)
	if err != nil {
		return ApproveResult{}, err
	}
	if it.Status != StatusPendingApproval && it.Status != StatusPending {
		return ApproveResult{}, fmt.Errorf("%w: ticket %s is in status %q", ErrInvalidTransition, id, it.Status)
	}

	now := c.now().UTC()
	if strings.TrimSpace(actor) == "" {
		actor = "user"
	}

	var targetSess *session.Session
	if c.sessMgr != nil {
		if it.To.SessionID != "" {
			sess, err := c.sessMgr.Get(it.To.SessionID)
			if err != nil {
				return ApproveResult{}, fmt.Errorf("resolve target session %s: %w", it.To.SessionID, err)
			}
			targetSess = sess
		} else if it.To.Mode != "" {
			sess, err := c.sessMgr.FindActiveByMode(it.To.Mode, c.workspaceRoot)
			if err != nil {
				if !errors.Is(err, session.ErrNoActiveSession) {
					return ApproveResult{}, fmt.Errorf("find active session for mode %s: %w", it.To.Mode, err)
				}
				// No active session for target mode -> offline buffer as queued.
				updated, trErr := c.store.Transition(ctx, id, StatusQueued, StatusTransition{
					From:      it.Status,
					To:        StatusQueued,
					Actor:     actor,
					Note:      "approved and queued (no active session)",
					Timestamp: now,
				}, nil)
				if trErr != nil {
					return ApproveResult{}, trErr
				}
				return ApproveResult{
					Item:     *updated,
					Buffered: true,
				}, nil
			}
			targetSess = sess
		}
	}

	// If no session manager is configured and no explicit session ID exists, buffer as queued.
	if targetSess == nil && it.To.SessionID == "" {
		updated, trErr := c.store.Transition(ctx, id, StatusQueued, StatusTransition{
			From:      it.Status,
			To:        StatusQueued,
			Actor:     actor,
			Note:      "approved and queued",
			Timestamp: now,
		}, nil)
		if trErr != nil {
			return ApproveResult{}, trErr
		}
		return ApproveResult{
			Item:     *updated,
			Buffered: true,
		}, nil
	}

	targetSessionID := it.To.SessionID
	targetMode := it.To.Mode
	if targetSess != nil {
		targetSessionID = targetSess.ID
		if strings.TrimSpace(targetMode) == "" {
			targetMode = strings.ToLower(strings.TrimSpace(targetSess.Mode))
		}
	}

	scopeLocked := ShouldApplyScopeLock(*it, targetMode, nil)
	if scopeLocked && c.sessMgr != nil && targetSessionID != "" {
		if _, err := c.sessMgr.UpdateScope(targetSessionID, it.Targets); err != nil {
			return ApproveResult{}, fmt.Errorf("apply scope lock to session %s: %w", targetSessionID, err)
		}
	}

	updated, err := c.store.Transition(ctx, id, StatusDelivered, StatusTransition{
		From:      it.Status,
		To:        StatusDelivered,
		Actor:     actor,
		Note:      fmt.Sprintf("approved and delivered to %s", targetSessionID),
		Timestamp: now,
	}, func(cur *HandoffItem) error {
		cur.To.SessionID = targetSessionID
		if strings.TrimSpace(cur.To.Mode) == "" && targetMode != "" {
			cur.To.Mode = targetMode
		}
		return nil
	})
	if err != nil {
		return ApproveResult{}, err
	}

	inboxPath, err := c.deliverToInbox(targetSessionID, *updated, scopeLocked)
	if err != nil {
		return ApproveResult{}, fmt.Errorf("deliver handoff to session %s: %w", targetSessionID, err)
	}

	return ApproveResult{
		Item:        *updated,
		SessionID:   targetSessionID,
		InboxPath:   inboxPath,
		ScopeLocked: scopeLocked,
		Buffered:    false,
	}, nil
}

func (c *coordinator) Reject(ctx context.Context, id, reason, actor string) (HandoffItem, error) {
	if !ValidSafeID(id) {
		return HandoffItem{}, fmt.Errorf("%w: invalid id %q", ErrInvalidItem, id)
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
		return HandoffItem{}, err
	}

	if _, err := c.board.Append(BoardEntry{
		Ticket:     *updated,
		EventLabel: "REJECTED",
		Note:       cleanReason,
		Timestamp:  now,
	}); err != nil {
		return HandoffItem{}, err
	}
	return *updated, nil
}

func (c *coordinator) Cancel(ctx context.Context, id, reason, actor string) (HandoffItem, error) {
	if !ValidSafeID(id) {
		return HandoffItem{}, fmt.Errorf("%w: invalid id %q", ErrInvalidItem, id)
	}
	now := c.now().UTC()
	if strings.TrimSpace(actor) == "" {
		actor = "user"
	}
	cleanReason := strings.TrimSpace(reason)

	updated, err := c.store.Transition(ctx, id, StatusCancelled, StatusTransition{
		To:        StatusCancelled,
		Actor:     actor,
		Note:      cleanReason,
		Timestamp: now,
	}, func(cur *HandoffItem) error {
		cur.RejectReason = cleanReason
		return nil
	})
	if err != nil {
		return HandoffItem{}, err
	}

	if updated.To.SessionID != "" {
		c.reconcileSessionScope(ctx, updated.To.SessionID, updated.To.Mode, updated.ID)
	}

	if _, err := c.board.Append(BoardEntry{
		Ticket:     *updated,
		EventLabel: "CANCELLED",
		Note:       cleanReason,
		Timestamp:  now,
	}); err != nil {
		return HandoffItem{}, err
	}
	return *updated, nil
}

func (c *coordinator) Start(ctx context.Context, id, sessionID, actor string) (HandoffItem, error) {
	if !ValidSafeID(id) {
		return HandoffItem{}, fmt.Errorf("%w: invalid id %q", ErrInvalidItem, id)
	}
	sid := strings.TrimSpace(sessionID)
	if sid != "" && !ValidSafeID(sid) {
		return HandoffItem{}, fmt.Errorf("%w: %q", ErrInvalidSessionID, sessionID)
	}

	existing, err := c.store.Get(ctx, id)
	if err != nil {
		return HandoffItem{}, err
	}
	if existing.To.SessionID != "" && sid != "" && existing.To.SessionID != sid {
		return HandoffItem{}, fmt.Errorf("%w: ticket %s is assigned to session %q, not %q",
			ErrInvalidSessionID, id, existing.To.SessionID, sid)
	}
	// Idempotent re-start by the same session if already in_progress (FR-5).
	if existing.Status == StatusInProgress && (sid == "" || existing.To.SessionID == sid) {
		return *existing, nil
	}

	now := c.now().UTC()
	if strings.TrimSpace(actor) == "" {
		if sid != "" {
			actor = sid
		} else {
			actor = "system"
		}
	}

	updated, err := c.store.Transition(ctx, id, StatusInProgress, StatusTransition{
		From:      existing.Status,
		To:        StatusInProgress,
		Actor:     actor,
		Note:      "started processing",
		Timestamp: now,
	}, func(cur *HandoffItem) error {
		if sid != "" && cur.To.SessionID == "" {
			cur.To.SessionID = sid
		}
		return nil
	})
	if err != nil {
		return HandoffItem{}, err
	}

	targetSID := updated.To.SessionID
	if targetSID == "" {
		targetSID = sid
	}
	if c.sessMgr != nil && targetSID != "" {
		_, _ = c.sessMgr.SetActiveHandoff(targetSID, updated.ID)
	}
	return *updated, nil
}

func (c *coordinator) Ask(ctx context.Context, req AskRequest) (AskResult, error) {
	parentID := strings.TrimSpace(req.ParentID)
	if !ValidSafeID(parentID) {
		return AskResult{}, fmt.Errorf("%w: invalid parent_id %q", ErrInvalidItem, req.ParentID)
	}

	parent, err := c.store.Get(ctx, parentID)
	if err != nil {
		return AskResult{}, err
	}
	if parent.Status != StatusInProgress {
		return AskResult{}, fmt.Errorf("%w: parent %s is in status %q", ErrParentNotActive, parentID, parent.Status)
	}

	now := c.now().UTC()
	childID, err := GenerateID(now)
	if err != nil {
		return AskResult{}, err
	}

	rootID := parent.RootID
	if rootID == "" {
		rootID = parent.ID
	}
	boardPath := parent.BoardPath
	if boardPath == "" {
		boardPath, err = c.board.BoardPath(rootID)
		if err != nil {
			return AskResult{}, err
		}
	}

	var details *HandoffDetails
	questions := cleanStringSlice(req.Questions)
	options := cleanStringSlice(req.Options)
	if len(questions) > 0 || len(options) > 0 {
		details = &HandoffDetails{
			Questions: questions,
			Options:   options,
		}
	}

	child := HandoffItem{
		ID:         childID,
		RootID:     rootID,
		ParentID:   parent.ID,
		BoardPath:  boardPath,
		Type:       TypeReview,
		From:       normalizeNode(req.From),
		To:         normalizeNode(req.To),
		Summary:    strings.TrimSpace(req.Summary),
		Details:    details,
		References: cleanStringSlice(req.References),
		Status:     StatusPendingApproval,
		CreatedAt:  now,
		UpdatedAt:  now,
	}
	if err := child.ValidateWithModes(c.knownModes); err != nil {
		return AskResult{}, err
	}

	actor := resolveActor(req.Actor, child.From)
	res, err := c.store.CreateChildAndWaitParent(
		ctx,
		parent.ID,
		child,
		StatusTransition{
			From:      StatusInProgress,
			To:        StatusWaitingResponse,
			Actor:     actor,
			Note:      fmt.Sprintf("waiting for child %s", child.ID),
			Timestamp: now,
		},
		StatusTransition{
			To:        StatusPendingApproval,
			Actor:     actor,
			Note:      "inquiry ticket created via ask",
			Timestamp: now,
		},
	)
	if err != nil {
		return AskResult{}, err
	}

	if _, err := c.board.Append(BoardEntry{
		Ticket:     res.Child,
		EventLabel: "REVIEW (ASK)",
		Timestamp:  now,
	}); err != nil {
		return AskResult{}, err
	}

	if c.shouldAutoApprove(res.Child) {
		if appRes, appErr := c.Approve(ctx, res.Child.ID, "system(auto-approve)"); appErr == nil {
			res.Child = appRes.Item
		}
	}
	return res, nil
}

func (c *coordinator) Resolve(ctx context.Context, req ResolveRequest) (ReplyResult, error) {
	ticketID := strings.TrimSpace(req.TicketID)
	if !ValidSafeID(ticketID) {
		return ReplyResult{}, fmt.Errorf("%w: invalid ticket_id %q", ErrInvalidItem, req.TicketID)
	}

	now := c.now().UTC()
	actor := strings.TrimSpace(req.Actor)
	if actor == "" {
		actor = "agent"
	}
	outcome := strings.TrimSpace(req.Outcome)
	if outcome == "" {
		outcome = "completed"
	}

	resolution := HandoffResolution{
		Outcome:               outcome,
		Summary:               strings.TrimSpace(req.Summary),
		Artifacts:             cleanStringSlice(req.Artifacts),
		NextRecommendedAction: strings.TrimSpace(req.NextRecommendedAction),
		ResolvedBy:            actor,
		ResolvedAt:            now,
	}

	resolved, wokenParent, err := c.store.ResolveAndWakeParent(
		ctx,
		ticketID,
		resolution,
		StatusTransition{
			To:        StatusResolved,
			Actor:     actor,
			Note:      resolution.Summary,
			Timestamp: now,
		},
		StatusTransition{
			From:      StatusWaitingResponse,
			To:        StatusDelivered,
			Actor:     "system",
			Note:      fmt.Sprintf("child %s resolved", ticketID),
			Timestamp: now,
		},
	)
	if err != nil {
		return ReplyResult{}, err
	}

	if resolved.To.SessionID != "" {
		c.reconcileSessionScope(ctx, resolved.To.SessionID, resolved.To.Mode, resolved.ID)
	}

	if _, err := c.board.Append(BoardEntry{
		Ticket:     resolved,
		EventLabel: "REPLY",
		Note:       resolution.Summary,
		Timestamp:  now,
	}); err != nil {
		return ReplyResult{}, err
	}

	if wokenParent != nil && wokenParent.To.SessionID != "" {
		replyEnvelopeItem := HandoffItem{
			ID:         wokenParent.ID,
			RootID:     wokenParent.RootID,
			ParentID:   resolved.ID,
			BoardPath:  wokenParent.BoardPath,
			Type:       TypeReply,
			From:       resolved.To,
			To:         wokenParent.To,
			Summary:    fmt.Sprintf("[회신 도착: %s] %s", resolved.ID, firstNonEmpty(resolution.Summary, resolved.Summary)),
			Resolution: &resolution,
			References: resolution.Artifacts,
			Status:     StatusDelivered,
		}
		_, _ = c.deliverToInbox(wokenParent.To.SessionID, replyEnvelopeItem, false)
	}

	return ReplyResult{
		Resolved:    resolved,
		WokenParent: wokenParent,
	}, nil
}

func (c *coordinator) Reply(ctx context.Context, req ReplyRequest) (ReplyResult, error) {
	res, err := c.Resolve(ctx, req.ResolveRequest)
	if err != nil {
		return ReplyResult{}, err
	}

	if req.ForwardTo != nil {
		fwdType := req.ForwardType
		if fwdType == "" {
			fwdType = TypeTask
		}
		fwdSummary := strings.TrimSpace(req.Summary)
		if fwdSummary == "" {
			fwdSummary = res.Resolved.Summary
		}
		forwarded, err := c.Send(ctx, SendRequest{
			ParentID:   res.Resolved.ID,
			Type:       fwdType,
			From:       res.Resolved.To,
			To:         *req.ForwardTo,
			Summary:    fwdSummary,
			Details:    req.ForwardDetails,
			References: req.Artifacts,
			Targets:    req.ForwardTargets,
			Actor:      req.Actor,
		})
		if err != nil {
			return res, err
		}
		res.Forwarded = &forwarded
	}

	return res, nil
}

func (c *coordinator) ConsumeQueuedForMode(ctx context.Context, mode, sessionID string) ([]HandoffItem, error) {
	normMode := strings.ToLower(strings.TrimSpace(mode))
	if !IsKnownMode(normMode, c.knownModes) {
		return nil, fmt.Errorf("%w: unsupported mode %q", ErrInvalidItem, mode)
	}
	if !ValidSafeID(sessionID) {
		return nil, fmt.Errorf("%w: %q", ErrInvalidSessionID, sessionID)
	}

	now := c.now().UTC()
	claimed, err := c.store.ClaimQueuedForMode(ctx, normMode, sessionID, StatusTransition{
		From:      StatusQueued,
		To:        StatusDelivered,
		Actor:     "system(launcher)",
		Note:      fmt.Sprintf("claimed by session %s", sessionID),
		Timestamp: now,
	})
	if err != nil {
		return nil, err
	}

	var scopePaths []string
	seen := make(map[string]bool)
	for _, it := range claimed {
		scopeLocked := ShouldApplyScopeLock(it, normMode, nil)
		if scopeLocked {
			for _, t := range it.Targets {
				if !seen[t] {
					seen[t] = true
					scopePaths = append(scopePaths, t)
				}
			}
		}
		if _, err := c.deliverToInbox(sessionID, it, scopeLocked); err != nil {
			return claimed, fmt.Errorf("deliver queued handoff %s: %w", it.ID, err)
		}
	}

	if len(scopePaths) > 0 && c.sessMgr != nil {
		_, _ = c.sessMgr.UpdateScope(sessionID, scopePaths)
	}

	return claimed, nil
}

func (c *coordinator) Get(ctx context.Context, id string) (*HandoffItem, error) {
	return c.store.Get(ctx, id)
}

func (c *coordinator) List(ctx context.Context, filter ListFilter) ([]HandoffItem, error) {
	return c.store.List(ctx, filter)
}

// --- Coordinator internal helpers ---

func (c *coordinator) shouldAutoApprove(item HandoffItem) bool {
	// RequireManualIfScopeLock defaults to true when AutoApproveRules/auto are configured
	// unless explicitly set false; if Scope Lock applies and RequireManualIfScopeLock is true,
	// force manual approval.
	if c.trust.RequireManualIfScopeLock && ShouldApplyScopeLock(item, item.To.Mode, nil) {
		return false
	}

	if strings.EqualFold(strings.TrimSpace(c.trust.DefaultApproval), "auto") {
		return true
	}

	for _, rule := range c.trust.AutoApproveRules {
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

func (c *coordinator) deliverToInbox(sessionID string, item HandoffItem, scopeLocked bool) (string, error) {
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

	envelope, err := c.renderer.RenderEnvelope(item, scopeLocked)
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

func (c *coordinator) reconcileSessionScope(ctx context.Context, sessionID, mode, completedTicketID string) {
	if c.sessMgr == nil || strings.TrimSpace(sessionID) == "" {
		return
	}
	sess, err := c.sessMgr.Get(sessionID)
	if err != nil || sess == nil {
		return
	}
	if sess.ActiveHandoffID == completedTicketID {
		_, _ = c.sessMgr.SetActiveHandoff(sessionID, "")
	}

	activeItems, err := c.store.List(ctx, ListFilter{
		ToSessionID: sessionID,
		OnlyActive:  true,
	})
	if err != nil {
		return
	}

	targetMode := mode
	if targetMode == "" {
		targetMode = sess.Mode
	}
	var remainingTargets []string
	seen := make(map[string]bool)
	for _, it := range activeItems {
		if it.ID == completedTicketID {
			continue
		}
		if it.Status != StatusDelivered && it.Status != StatusInProgress && it.Status != StatusWaitingResponse {
			continue
		}
		if !ShouldApplyScopeLock(it, targetMode, nil) {
			continue
		}
		for _, t := range it.Targets {
			if !seen[t] {
				seen[t] = true
				remainingTargets = append(remainingTargets, t)
			}
		}
	}
	_, _ = c.sessMgr.UpdateScope(sessionID, remainingTargets)
}

func normalizeNode(n HandoffNode) HandoffNode {
	return HandoffNode{
		Mode:      strings.ToLower(strings.TrimSpace(n.Mode)),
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

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if trimmed := strings.TrimSpace(v); trimmed != "" {
			return trimmed
		}
	}
	return ""
}
