package storage

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"guard/internal/adapters/web/contract"
	"guard/internal/adapters/web/contract/schema"
	"guard/internal/hub/handoff"
)

type handoffRepo struct {
	coord handoff.Coordinator
}

var _ contract.HandoffRepo = (*handoffRepo)(nil)

// NewHandoffRepo creates a contract.HandoffRepo backed by handoff.Coordinator.
func NewHandoffRepo(coord handoff.Coordinator) contract.HandoffRepo {
	return &handoffRepo{coord: coord}
}

func (r *handoffRepo) List(ctx context.Context, rootID string) ([]schema.Message, error) {
	if r.coord == nil {
		return nil, fmt.Errorf("%w: handoff coordinator is nil", contract.ErrInvalidInput)
	}
	items, err := r.coord.List(ctx, handoff.ListFilter{RootID: rootID})
	if err != nil {
		return nil, mapHandoffErr(err)
	}
	msgs := make([]schema.Message, 0, len(items))
	for _, item := range items {
		msgs = append(msgs, toSchemaMessage(item))
	}
	return msgs, nil
}

func (r *handoffRepo) Get(ctx context.Context, id string) (*schema.Message, error) {
	if r.coord == nil {
		return nil, fmt.Errorf("%w: handoff coordinator is nil", contract.ErrInvalidInput)
	}
	item, err := r.coord.Get(ctx, id)
	if err != nil {
		return nil, mapHandoffErr(err)
	}
	if item == nil {
		return nil, fmt.Errorf("%w: %s", contract.ErrNotFound, id)
	}
	msg := toSchemaMessage(*item)
	return &msg, nil
}

func (r *handoffRepo) Send(ctx context.Context, req schema.SendMessageRequest, actor string) (schema.Message, error) {
	if r.coord == nil {
		return schema.Message{}, fmt.Errorf("%w: handoff coordinator is nil", contract.ErrInvalidInput)
	}
	item, err := r.coord.Send(ctx, handoff.SendRequest{
		ThreadID:   req.ThreadID,
		ParentID:   req.ParentID,
		Type:       handoff.HandoffType(req.Type),
		From:       toHandoffNode(req.From),
		To:         toHandoffNode(req.To),
		Summary:    req.Summary,
		Details:    toHandoffDetails(req.Details),
		References: cloneStrings(req.References),
		Targets:    cloneStrings(req.Targets),
		Payload:    req.Payload,
		Actor:      actor,
		Escalate:   req.Details != nil && req.Details.Escalation,
	})
	if err != nil {
		return schema.Message{}, mapHandoffErr(err)
	}
	return toSchemaMessage(item), nil
}

func (r *handoffRepo) Approve(ctx context.Context, id, comment, actor string) (schema.ApproveMessageResponse, error) {
	if r.coord == nil {
		return schema.ApproveMessageResponse{}, fmt.Errorf("%w: handoff coordinator is nil", contract.ErrInvalidInput)
	}
	res, err := r.coord.Approve(ctx, id, comment, actor)
	if err != nil {
		return schema.ApproveMessageResponse{}, mapHandoffErr(err)
	}
	return schema.ApproveMessageResponse{
		Message:     toSchemaMessage(res.Item),
		SessionID:   res.SessionID,
		ScopeLocked: res.ScopeLocked,
		Buffered:    res.Buffered,
		Pushed:      res.Pushed,
		PushReason:  derivePushReason(res),
	}, nil
}

func derivePushReason(res handoff.ApproveResult) string {
	if res.Pushed {
		return ""
	}
	if reason := strings.TrimSpace(res.PushReason); reason != "" {
		return reason
	}
	if res.Buffered {
		return "offline_buffered"
	}
	if strings.TrimSpace(res.SessionID) == "" {
		return "no_active_session"
	}
	return "socket_unavailable_or_failed"
}

func (r *handoffRepo) Reject(ctx context.Context, id, reason, actor string) (schema.RejectMessageResponse, error) {
	if r.coord == nil {
		return schema.RejectMessageResponse{}, fmt.Errorf("%w: handoff coordinator is nil", contract.ErrInvalidInput)
	}
	res, err := r.coord.Reject(ctx, id, reason, actor)
	if err != nil {
		return schema.RejectMessageResponse{}, mapHandoffErr(err)
	}
	return schema.RejectMessageResponse{
		Message:    toSchemaMessage(res.Item),
		SessionID:  res.SessionID,
		Pushed:     res.Pushed,
		PushReason: deriveRejectPushReason(res),
	}, nil
}

func deriveRejectPushReason(res handoff.RejectResult) string {
	if res.Pushed {
		return ""
	}
	if strings.TrimSpace(res.SessionID) == "" {
		return "no_active_session"
	}
	return "socket_unavailable_or_failed"
}

func (r *handoffRepo) ListThreadStates(ctx context.Context) (map[string]schema.ThreadStateResponse, error) {
	if r.coord == nil {
		return nil, fmt.Errorf("%w: handoff coordinator is nil", contract.ErrInvalidInput)
	}
	states, err := r.coord.ListThreadStates(ctx)
	if err != nil {
		return nil, mapHandoffErr(err)
	}
	out := make(map[string]schema.ThreadStateResponse, len(states))
	for rootID, st := range states {
		out[rootID] = toSchemaThreadState(st)
	}
	return out, nil
}

func (r *handoffRepo) GetThreadState(ctx context.Context, rootID string) (*schema.ThreadStateResponse, error) {
	if r.coord == nil {
		return nil, fmt.Errorf("%w: handoff coordinator is nil", contract.ErrInvalidInput)
	}
	st, err := r.coord.GetThreadState(ctx, rootID)
	if err != nil {
		return nil, mapHandoffErr(err)
	}
	if st == nil {
		return nil, fmt.Errorf("%w: thread %s", contract.ErrNotFound, rootID)
	}
	res := toSchemaThreadState(*st)
	return &res, nil
}

func (r *handoffRepo) CloseThread(ctx context.Context, rootID, actor string) (schema.ThreadStateResponse, error) {
	if r.coord == nil {
		return schema.ThreadStateResponse{}, fmt.Errorf("%w: handoff coordinator is nil", contract.ErrInvalidInput)
	}
	st, err := r.coord.CloseThread(ctx, rootID, actor)
	if err != nil {
		return schema.ThreadStateResponse{}, mapHandoffErr(err)
	}
	return toSchemaThreadState(st), nil
}

func (r *handoffRepo) ReopenThread(ctx context.Context, rootID, actor string) (schema.ThreadStateResponse, error) {
	if r.coord == nil {
		return schema.ThreadStateResponse{}, fmt.Errorf("%w: handoff coordinator is nil", contract.ErrInvalidInput)
	}
	st, err := r.coord.ReopenThread(ctx, rootID, actor)
	if err != nil {
		return schema.ThreadStateResponse{}, mapHandoffErr(err)
	}
	return toSchemaThreadState(st), nil
}

func (r *handoffRepo) DeleteThread(ctx context.Context, rootID string) error {
	if r.coord == nil {
		return fmt.Errorf("%w: handoff coordinator is nil", contract.ErrInvalidInput)
	}
	if err := r.coord.DeleteThread(ctx, rootID); err != nil {
		return mapHandoffErr(err)
	}
	return nil
}

func (r *handoffRepo) DeleteMessage(ctx context.Context, id string) (string, error) {
	if r.coord == nil {
		return "", fmt.Errorf("%w: handoff coordinator is nil", contract.ErrInvalidInput)
	}
	rootID, err := r.coord.DeleteMessage(ctx, id)
	if err != nil {
		return "", mapHandoffErr(err)
	}
	return rootID, nil
}

func (r *handoffRepo) SyncSessionScope(ctx context.Context, mode, sessionID string) error {
	if r.coord == nil {
		return fmt.Errorf("%w: handoff coordinator is nil", contract.ErrInvalidInput)
	}
	if err := r.coord.SyncSessionScope(ctx, mode, sessionID); err != nil {
		return mapHandoffErr(err)
	}
	return nil
}

func toSchemaThreadState(st handoff.ThreadState) schema.ThreadStateResponse {
	return schema.ThreadStateResponse{
		RootID:    st.RootID,
		Status:    string(st.Status),
		ClosedBy:  st.ClosedBy,
		ClosedAt:  st.ClosedAt,
		UpdatedAt: st.UpdatedAt,
	}
}

func mapHandoffErr(err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, handoff.ErrNotFound):
		return fmt.Errorf("%w: %v", contract.ErrNotFound, err)
	case errors.Is(err, handoff.ErrInvalidItem), errors.Is(err, handoff.ErrInvalidSessionID):
		return fmt.Errorf("%w: %v", contract.ErrInvalidInput, err)
	case errors.Is(err, handoff.ErrInvalidTransition),
		errors.Is(err, handoff.ErrParentNotActive),
		errors.Is(err, handoff.ErrWorkflowViolation):
		return fmt.Errorf("%w: %v", contract.ErrInvalidTransition, err)
	default:
		return err
	}
}

func toHandoffNode(n schema.NodeRef) handoff.HandoffNode {
	return handoff.HandoffNode{
		Mode:      n.Mode,
		SessionID: n.SessionID,
	}
}

func toSchemaNode(n handoff.HandoffNode) schema.NodeRef {
	return schema.NodeRef{
		Mode:      n.Mode,
		SessionID: n.SessionID,
	}
}

func toHandoffDetails(d *schema.MessageDetails) *handoff.HandoffDetails {
	if d == nil {
		return nil
	}
	return &handoff.HandoffDetails{
		Goal:               d.Goal,
		AcceptanceCriteria: cloneStrings(d.AcceptanceCriteria),
		OutOfScope:         cloneStrings(d.OutOfScope),
		ChangesSummary:     d.ChangesSummary,
		TestCommands:       cloneStrings(d.TestCommands),
		VerificationFocus:  cloneStrings(d.VerificationFocus),
		DefectID:           d.DefectID,
		Severity:           d.Severity,
		ReproSteps:         cloneStrings(d.ReproSteps),
		Expected:           d.Expected,
		Actual:             d.Actual,
		Questions:          cloneStrings(d.Questions),
		Options:            cloneStrings(d.Options),
		Escalation:         d.Escalation,
	}
}

func toSchemaDetails(d *handoff.HandoffDetails) *schema.MessageDetails {
	if d == nil {
		return nil
	}
	return &schema.MessageDetails{
		Goal:               d.Goal,
		AcceptanceCriteria: cloneStrings(d.AcceptanceCriteria),
		OutOfScope:         cloneStrings(d.OutOfScope),
		ChangesSummary:     d.ChangesSummary,
		TestCommands:       cloneStrings(d.TestCommands),
		VerificationFocus:  cloneStrings(d.VerificationFocus),
		DefectID:           d.DefectID,
		Severity:           d.Severity,
		ReproSteps:         cloneStrings(d.ReproSteps),
		Expected:           d.Expected,
		Actual:             d.Actual,
		Questions:          cloneStrings(d.Questions),
		Options:            cloneStrings(d.Options),
		Escalation:         d.Escalation,
	}
}

func toSchemaResolution(res *handoff.HandoffResolution) *schema.MessageResolution {
	if res == nil {
		return nil
	}
	return &schema.MessageResolution{
		Outcome:               res.Outcome,
		Summary:               res.Summary,
		Artifacts:             cloneStrings(res.Artifacts),
		NextRecommendedAction: res.NextRecommendedAction,
		ResolvedBy:            res.ResolvedBy,
		ResolvedAt:            res.ResolvedAt,
	}
}

func toSchemaHistory(history []handoff.StatusTransition) []schema.StatusTransition {
	if len(history) == 0 {
		return nil
	}
	out := make([]schema.StatusTransition, 0, len(history))
	for _, tr := range history {
		out = append(out, schema.StatusTransition{
			From:      string(tr.From),
			To:        string(tr.To),
			Actor:     tr.Actor,
			Note:      tr.Note,
			Timestamp: tr.Timestamp,
		})
	}
	return out
}

func toSchemaMessage(item handoff.HandoffItem) schema.Message {
	return schema.Message{
		ID:             item.ID,
		RootID:         item.RootID,
		ParentID:       item.ParentID,
		WaitingForID:   item.WaitingForID,
		BoardPath:      item.BoardPath,
		Type:           string(item.Type),
		From:           toSchemaNode(item.From),
		To:             toSchemaNode(item.To),
		Summary:        item.Summary,
		Details:        toSchemaDetails(item.Details),
		References:     cloneStrings(item.References),
		Targets:        cloneStrings(item.Targets),
		Payload:        item.Payload,
		Status:         string(item.Status),
		Resolution:     toSchemaResolution(item.Resolution),
		ApproveComment: item.ApproveComment,
		RejectReason:   item.RejectReason,
		History:        toSchemaHistory(item.History),
		CreatedAt:      item.CreatedAt,
		UpdatedAt:      item.UpdatedAt,
	}
}

func cloneStrings(src []string) []string {
	if len(src) == 0 {
		return nil
	}
	dst := make([]string, len(src))
	copy(dst, src)
	return dst
}
