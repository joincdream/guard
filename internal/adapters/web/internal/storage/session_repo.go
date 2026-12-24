package storage

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"strings"

	"guard/internal/adapters/web/contract"
	"guard/internal/adapters/web/contract/schema"
	"guard/internal/hub/handoff"
	"guard/internal/hub/session"
)

type sessionRepo struct {
	mgr           *session.Manager
	workspaceRoot string
}

var _ contract.SessionRepo = (*sessionRepo)(nil)

// NewSessionRepo creates a contract.SessionRepo backed by session.Manager.
// When workspaceRoot is non-empty, all reads and mutations are isolated to that workspace.
func NewSessionRepo(mgr *session.Manager, workspaceRoot string) contract.SessionRepo {
	return &sessionRepo{
		mgr:           mgr,
		workspaceRoot: session.NormalizeWorkspace(workspaceRoot),
	}
}

func (r *sessionRepo) ListActive(ctx context.Context) ([]schema.SessionView, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}
	if r.mgr == nil {
		return nil, fmt.Errorf("%w: session manager is nil", contract.ErrInvalidInput)
	}
	var (
		sessions []*session.Session
		err      error
	)
	if r.workspaceRoot == "" {
		sessions, _, err = r.mgr.CleanAndList()
	} else {
		sessions, _, err = r.mgr.CleanAndListByWorkspace(r.workspaceRoot)
	}
	if err != nil {
		return nil, err
	}
	out := make([]schema.SessionView, 0, len(sessions))
	for _, sess := range sessions {
		if sess == nil {
			continue
		}
		out = append(out, toSchemaSessionView(sess))
	}
	return out, nil
}

func (r *sessionRepo) Get(ctx context.Context, id string) (*schema.SessionView, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}
	if r.mgr == nil {
		return nil, fmt.Errorf("%w: session manager is nil", contract.ErrInvalidInput)
	}
	if strings.TrimSpace(id) == "" {
		return nil, fmt.Errorf("%w: session ID is required", contract.ErrInvalidInput)
	}
	sess, err := r.mgr.Get(id)
	if err != nil {
		return nil, mapSessionErr(err)
	}
	if sess == nil {
		return nil, fmt.Errorf("%w: %s", contract.ErrNotFound, id)
	}
	if r.workspaceRoot != "" && !session.SameWorkspace(sess.Workspace, r.workspaceRoot) {
		return nil, fmt.Errorf("%w: %s", contract.ErrNotFound, id)
	}
	view := toSchemaSessionView(sess)
	return &view, nil
}

func (r *sessionRepo) ResetViolations(ctx context.Context, id string) (schema.ResetViolationsResponse, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return schema.ResetViolationsResponse{}, err
		}
	}
	if r.mgr == nil {
		return schema.ResetViolationsResponse{}, fmt.Errorf("%w: session manager is nil", contract.ErrInvalidInput)
	}
	if strings.TrimSpace(id) == "" {
		return schema.ResetViolationsResponse{}, fmt.Errorf("%w: session ID is required", contract.ErrInvalidInput)
	}
	if r.workspaceRoot != "" {
		existing, getErr := r.mgr.Get(id)
		if getErr != nil {
			return schema.ResetViolationsResponse{}, mapSessionErr(getErr)
		}
		if existing == nil || !session.SameWorkspace(existing.Workspace, r.workspaceRoot) {
			return schema.ResetViolationsResponse{}, fmt.Errorf("%w: %s", contract.ErrNotFound, id)
		}
	}
	sess, err := r.mgr.ResetViolations(id)
	if err != nil {
		return schema.ResetViolationsResponse{}, mapSessionErr(err)
	}
	return schema.ResetViolationsResponse{
		SessionID:      sess.ID,
		ViolationCount: sess.ViolationCount,
	}, nil
}

func (r *sessionRepo) ensureWorkspaceSession(id string) (*session.Session, error) {
	if r.mgr == nil {
		return nil, fmt.Errorf("%w: session manager is nil", contract.ErrInvalidInput)
	}
	if strings.TrimSpace(id) == "" {
		return nil, fmt.Errorf("%w: session ID is required", contract.ErrInvalidInput)
	}
	existing, err := r.mgr.Get(id)
	if err != nil {
		return nil, mapSessionErr(err)
	}
	if existing == nil {
		return nil, fmt.Errorf("%w: %s", contract.ErrNotFound, id)
	}
	if r.workspaceRoot != "" && !session.SameWorkspace(existing.Workspace, r.workspaceRoot) {
		return nil, fmt.Errorf("%w: %s", contract.ErrNotFound, id)
	}
	return existing, nil
}

func (r *sessionRepo) UpdateMode(ctx context.Context, id, mode string) (schema.SessionView, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return schema.SessionView{}, err
		}
	}
	if _, err := r.ensureWorkspaceSession(id); err != nil {
		return schema.SessionView{}, err
	}
	sess, err := r.mgr.UpdateMode(id, mode)
	if err != nil {
		return schema.SessionView{}, mapSessionErr(err)
	}
	return toSchemaSessionView(sess), nil
}

func (r *sessionRepo) UpdateScope(ctx context.Context, id string, paths []string) (schema.SessionView, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return schema.SessionView{}, err
		}
	}
	if _, err := r.ensureWorkspaceSession(id); err != nil {
		return schema.SessionView{}, err
	}
	sess, err := r.mgr.SetManualScope(id, paths)
	if err != nil {
		return schema.SessionView{}, mapSessionErr(err)
	}
	return toSchemaSessionView(sess), nil
}

func (r *sessionRepo) SetPaused(ctx context.Context, id string, paused bool, reason string) (schema.SessionView, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return schema.SessionView{}, err
		}
	}
	if _, err := r.ensureWorkspaceSession(id); err != nil {
		return schema.SessionView{}, err
	}
	sess, err := r.mgr.SetPaused(id, paused, reason)
	if err != nil {
		return schema.SessionView{}, mapSessionErr(err)
	}
	return toSchemaSessionView(sess), nil
}

func (r *sessionRepo) PushResumePrompt(ctx context.Context, id string) (bool, string) {
	if ctx != nil && ctx.Err() != nil {
		return false, "context_cancelled"
	}
	sess, err := r.ensureWorkspaceSession(id)
	if err != nil {
		return false, "no_active_session"
	}
	prompt := "[GUARD RESUMED] 운영자가 세션 일시정지를 해제했습니다. 중단된 작업을 이어서 진행하세요."
	return handoff.PushRawPrompt(ctx, r.mgr, sess, prompt)
}

func (r *sessionRepo) ReadOutput(ctx context.Context, id string, lines int) (schema.SessionOutputResponse, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return schema.SessionOutputResponse{}, err
		}
	}
	sess, err := r.ensureWorkspaceSession(id)
	if err != nil {
		return schema.SessionOutputResponse{}, err
	}
	snap := handoff.ReadSessionOutput(ctx, r.mgr, sess, lines)
	linesOut := snap.Lines
	if linesOut == nil {
		linesOut = []string{}
	}
	return schema.SessionOutputResponse{
		SessionID: sess.ID,
		Available: snap.Available,
		Reason:    snap.Reason,
		Lines:     linesOut,
		UpdatedAt: snap.UpdatedAt,
		CanPrompt: snap.CanPrompt,
	}, nil
}

func (r *sessionRepo) PushPrompt(ctx context.Context, id, prompt string) (bool, string) {
	if ctx != nil && ctx.Err() != nil {
		return false, "context_cancelled"
	}
	sess, err := r.ensureWorkspaceSession(id)
	if err != nil {
		return false, "no_active_session"
	}
	return handoff.PushRawPrompt(ctx, r.mgr, sess, prompt)
}

func (r *sessionRepo) DialTerminal(ctx context.Context, id string) (net.Conn, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}
	sess, err := r.ensureWorkspaceSession(id)
	if err != nil {
		return nil, err
	}
	return handoff.DialControlSocket(ctx, r.mgr, sess)
}

func mapSessionErr(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("%w: %v", contract.ErrNotFound, err)
	}
	return err
}

func toSchemaSessionView(sess *session.Session) schema.SessionView {
	events := make([]schema.SessionEvent, 0, len(sess.Events))
	for _, ev := range sess.Events {
		events = append(events, schema.SessionEvent{
			Timestamp:  ev.Timestamp,
			ToolCallID: ev.ToolCallID,
			Decision:   ev.Decision,
			Tool:       ev.Tool,
			Target:     ev.Target,
			RuleName:   ev.RuleName,
			Reason:     ev.Reason,
		})
	}
	view := schema.SessionView{
		ID:                sess.ID,
		Mode:              sess.Mode,
		ActivityState:     schema.SessionActivityState(sess.ActivityState),
		CurrentTool:       sess.CurrentTool,
		PID:               sess.PID,
		Workspace:         sess.Workspace,
		ActiveHandoffID:   sess.ActiveHandoffID,
		AllowedWritePaths: cloneStrings(sess.AllowedWritePaths),
		ManualScopeLock:   sess.ManualScopeLock,
		Paused:            sess.Paused,
		PauseReason:       sess.PauseReason,
		ViolationCount:    sess.ViolationCount,
		CreatedAt:         sess.CreatedAt,
		UpdatedAt:         sess.UpdatedAt,
		Events:            events,
	}
	if !sess.LastActivityAt.IsZero() {
		ts := sess.LastActivityAt
		view.LastActivityAt = &ts
	}
	if !sess.PausedAt.IsZero() {
		ts := sess.PausedAt
		view.PausedAt = &ts
	}
	return view
}
