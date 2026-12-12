package storage

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"guard/internal/adapters/web/contract"
	"guard/internal/adapters/web/contract/schema"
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
		ViolationCount:    sess.ViolationCount,
		CreatedAt:         sess.CreatedAt,
		UpdatedAt:         sess.UpdatedAt,
		Events:            events,
	}
	if !sess.LastActivityAt.IsZero() {
		ts := sess.LastActivityAt
		view.LastActivityAt = &ts
	}
	return view
}
