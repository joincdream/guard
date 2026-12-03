package storage

import (
	"context"
	"errors"
	"fmt"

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
	})
	if err != nil {
		return schema.Message{}, mapHandoffErr(err)
	}
	return toSchemaMessage(item), nil
}

func (r *handoffRepo) Ask(ctx context.Context, parentID string, req schema.AskMessageRequest, actor string) (schema.AskMessageResponse, error) {
	if r.coord == nil {
		return schema.AskMessageResponse{}, fmt.Errorf("%w: handoff coordinator is nil", contract.ErrInvalidInput)
	}
	res, err := r.coord.Ask(ctx, handoff.AskRequest{
		ParentID:   parentID,
		From:       toHandoffNode(req.From),
		To:         toHandoffNode(req.To),
		Summary:    req.Summary,
		Questions:  cloneStrings(req.Questions),
		Options:    cloneStrings(req.Options),
		References: cloneStrings(req.References),
		Actor:      actor,
	})
	if err != nil {
		return schema.AskMessageResponse{}, mapHandoffErr(err)
	}
	return schema.AskMessageResponse{
		Parent: toSchemaMessage(res.Parent),
		Child:  toSchemaMessage(res.Child),
	}, nil
}

func (r *handoffRepo) Reply(ctx context.Context, id string, req schema.ReplyMessageRequest, actor string) (schema.ReplyMessageResponse, error) {
	if r.coord == nil {
		return schema.ReplyMessageResponse{}, fmt.Errorf("%w: handoff coordinator is nil", contract.ErrInvalidInput)
	}
	replyReq := handoff.ReplyRequest{
		ResolveRequest: handoff.ResolveRequest{
			TicketID:              id,
			Outcome:               req.Outcome,
			Summary:               req.Summary,
			Artifacts:             cloneStrings(req.Artifacts),
			NextRecommendedAction: req.NextRecommendedAction,
			Actor:                 actor,
		},
		ForwardType:    handoff.HandoffType(req.ForwardType),
		ForwardTargets: cloneStrings(req.ForwardTargets),
		ForwardDetails: toHandoffDetails(req.ForwardDetails),
	}
	if req.ForwardTo != nil {
		n := toHandoffNode(*req.ForwardTo)
		replyReq.ForwardTo = &n
	}
	res, err := r.coord.Reply(ctx, replyReq)
	if err != nil {
		return schema.ReplyMessageResponse{}, mapHandoffErr(err)
	}
	out := schema.ReplyMessageResponse{
		Resolved: toSchemaMessage(res.Resolved),
	}
	if res.WokenParent != nil {
		wp := toSchemaMessage(*res.WokenParent)
		out.WokenParent = &wp
	}
	if res.Forwarded != nil {
		fw := toSchemaMessage(*res.Forwarded)
		out.Forwarded = &fw
	}
	return out, nil
}

func (r *handoffRepo) Resolve(ctx context.Context, id string, req schema.ResolveMessageRequest, actor string) (schema.ResolveMessageResponse, error) {
	if r.coord == nil {
		return schema.ResolveMessageResponse{}, fmt.Errorf("%w: handoff coordinator is nil", contract.ErrInvalidInput)
	}
	res, err := r.coord.Resolve(ctx, handoff.ResolveRequest{
		TicketID:              id,
		Outcome:               req.Outcome,
		Summary:               req.Summary,
		Artifacts:             cloneStrings(req.Artifacts),
		NextRecommendedAction: req.NextRecommendedAction,
		Actor:                 actor,
	})
	if err != nil {
		return schema.ResolveMessageResponse{}, mapHandoffErr(err)
	}
	out := schema.ResolveMessageResponse{
		Resolved: toSchemaMessage(res.Resolved),
	}
	if res.WokenParent != nil {
		wp := toSchemaMessage(*res.WokenParent)
		out.WokenParent = &wp
	}
	return out, nil
}

func (r *handoffRepo) Approve(ctx context.Context, id, actor string) (schema.ApproveMessageResponse, error) {
	if r.coord == nil {
		return schema.ApproveMessageResponse{}, fmt.Errorf("%w: handoff coordinator is nil", contract.ErrInvalidInput)
	}
	res, err := r.coord.Approve(ctx, id, actor)
	if err != nil {
		return schema.ApproveMessageResponse{}, mapHandoffErr(err)
	}
	return schema.ApproveMessageResponse{
		Message:     toSchemaMessage(res.Item),
		SessionID:   res.SessionID,
		ScopeLocked: res.ScopeLocked,
		Buffered:    res.Buffered,
	}, nil
}

func (r *handoffRepo) Reject(ctx context.Context, id, reason, actor string) (schema.Message, error) {
	if r.coord == nil {
		return schema.Message{}, fmt.Errorf("%w: handoff coordinator is nil", contract.ErrInvalidInput)
	}
	item, err := r.coord.Reject(ctx, id, reason, actor)
	if err != nil {
		return schema.Message{}, mapHandoffErr(err)
	}
	return toSchemaMessage(item), nil
}

func (r *handoffRepo) Cancel(ctx context.Context, id, reason, actor string) (schema.Message, error) {
	if r.coord == nil {
		return schema.Message{}, fmt.Errorf("%w: handoff coordinator is nil", contract.ErrInvalidInput)
	}
	item, err := r.coord.Cancel(ctx, id, reason, actor)
	if err != nil {
		return schema.Message{}, mapHandoffErr(err)
	}
	return toSchemaMessage(item), nil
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
	case errors.Is(err, handoff.ErrInvalidTransition), errors.Is(err, handoff.ErrParentNotActive):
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
		ID:           item.ID,
		RootID:       item.RootID,
		ParentID:     item.ParentID,
		WaitingForID: item.WaitingForID,
		BoardPath:    item.BoardPath,
		Type:         string(item.Type),
		From:         toSchemaNode(item.From),
		To:           toSchemaNode(item.To),
		Summary:      item.Summary,
		Details:      toSchemaDetails(item.Details),
		References:   cloneStrings(item.References),
		Targets:      cloneStrings(item.Targets),
		Payload:      item.Payload,
		Status:       string(item.Status),
		Resolution:   toSchemaResolution(item.Resolution),
		RejectReason: item.RejectReason,
		History:      toSchemaHistory(item.History),
		CreatedAt:    item.CreatedAt,
		UpdatedAt:    item.UpdatedAt,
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
