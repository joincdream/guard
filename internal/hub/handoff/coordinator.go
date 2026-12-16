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

	threadID := strings.TrimSpace(req.ThreadID)
	parentID := strings.TrimSpace(req.ParentID)
	rootID := id
	if threadID != "" {
		if !ValidSafeID(threadID) {
			return HandoffItem{}, fmt.Errorf("%w: invalid thread_id %q", ErrInvalidItem, threadID)
		}
		if _, err := c.store.GetThreadState(ctx, threadID); err != nil {
			return HandoffItem{}, err
		}
		rootID = threadID
	} else if parentID != "" {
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
		res, err := c.Approve(ctx, created.ID, "", "system(auto-approve)")
		if err != nil {
			return created, nil
		}
		return res.Item, nil
	}
	return created, nil
}

func (c *coordinator) Approve(ctx context.Context, id, comment, actor string) (ApproveResult, error) {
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

	var targetSess *session.Session
	crossWorkspaceTarget := false
	if c.sessMgr != nil {
		if it.To.SessionID != "" {
			sess, getErr := c.sessMgr.Get(it.To.SessionID)
			if getErr == nil && sess != nil {
				if strings.TrimSpace(c.workspaceRoot) == "" || session.SameWorkspace(sess.Workspace, c.workspaceRoot) {
					targetSess = sess
				} else {
					crossWorkspaceTarget = true
				}
			}
		} else if it.To.Mode != "" {
			sess, findErr := c.sessMgr.FindActiveByMode(it.To.Mode, c.workspaceRoot)
			if findErr != nil && !errors.Is(findErr, session.ErrNoActiveSession) {
				return ApproveResult{}, fmt.Errorf("find active session for mode %s: %w", it.To.Mode, findErr)
			}
			targetSess = sess
		}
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

	note := "approved and sent"
	if targetSessionID != "" {
		note = fmt.Sprintf("approved and sent to %s", targetSessionID)
	}
	if cleanComment != "" {
		note = fmt.Sprintf("%s — %s", note, cleanComment)
	}

	updated, err := c.store.Transition(ctx, id, StatusSent, StatusTransition{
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
	var inboxPath string
	buffered := targetSess == nil && targetSessionID == ""
	if targetSess != nil {
		inboxPath, err = c.deliverToInbox(targetSess.ID, *updated, scopeLocked)
		if err != nil {
			return ApproveResult{}, fmt.Errorf("deliver handoff to session %s: %w", targetSess.ID, err)
		}
	} else if targetSessionID != "" {
		inboxPath, _ = c.deliverToInbox(targetSessionID, *updated, scopeLocked)
	}

	// Reconcile scopes across active workspace sessions (binds target session and releases previous mode if thread moved).
	c.reconcileWorkspaceScopes(ctx)

	// Best-effort wakeup push to target session PTY control socket (non-blocking fallback on failure).
	pushed := pushWakeupPrompt(ctx, c.sessMgr, targetSess, *updated, scopeLocked, c.renderer)
	if pushed && c.sessMgr != nil && targetSess != nil {
		_, _ = c.sessMgr.SetActivity(targetSess.ID, session.ActivityWorking, "wakeup")
	}

	return ApproveResult{
		Item:        *updated,
		SessionID:   targetSessionID,
		InboxPath:   inboxPath,
		ScopeLocked: scopeLocked && targetSess != nil,
		Buffered:    buffered,
		Pushed:      pushed,
	}, nil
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
		if matchesRecipient(it.To, normMode, sid) {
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
	if normMode == "" {
		if sess, err := c.sessMgr.Get(sid); err == nil && sess != nil {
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
	if !ValidSafeID(strings.TrimSpace(rootID)) {
		return ThreadState{}, fmt.Errorf("%w: invalid root_id %q", ErrInvalidItem, rootID)
	}
	st, err := c.store.SetThreadStatus(ctx, strings.TrimSpace(rootID), ThreadClosed, actor, c.now().UTC())
	if err != nil {
		return ThreadState{}, err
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
