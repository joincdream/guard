package storage

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"guard/internal/adapters/web/contract"
	"guard/internal/adapters/web/contract/schema"
	"guard/internal/core"
	"guard/internal/hub/handoff"
	"guard/internal/hub/policy"
	"guard/internal/hub/session"
)

type workflowRepo struct {
	workspaceRoot string
}

var _ contract.WorkflowRepo = (*workflowRepo)(nil)

// NewWorkflowRepo creates a contract.WorkflowRepo scoped to workspaceRoot.
// Read operations never create .guard/state.db when absent (AG-7 Vault safety).
func NewWorkflowRepo(workspaceRoot string) contract.WorkflowRepo {
	return &workflowRepo{
		workspaceRoot: session.NormalizeWorkspace(workspaceRoot),
	}
}

func (r *workflowRepo) stateDBPath() string {
	return filepath.Join(r.workspaceRoot, ".guard", "state.db")
}

func (r *workflowRepo) hasStateDB() bool {
	if strings.TrimSpace(r.workspaceRoot) == "" {
		return false
	}
	info, err := os.Stat(r.stateDBPath())
	return err == nil && !info.IsDir()
}

func (r *workflowRepo) openClient(readOnly bool) (handoff.WorkflowClient, func(), error) {
	if strings.TrimSpace(r.workspaceRoot) == "" {
		return nil, func() {}, fmt.Errorf("%w: workspace root is required", contract.ErrInvalidInput)
	}
	if readOnly && !r.hasStateDB() {
		client, err := handoff.NewLocalWorkflowClient(nil, nil, r.workspaceRoot)
		return client, func() {}, err
	}
	store, err := handoff.NewSQLiteStore(r.stateDBPath())
	if err != nil {
		return nil, func() {}, err
	}
	client, err := handoff.NewLocalWorkflowClient(store, nil, r.workspaceRoot)
	if err != nil {
		closeStoreSilently(store)
		return nil, func() {}, err
	}
	return client, func() { closeStoreSilently(store) }, nil
}

func closeStoreSilently(store handoff.Store) {
	if err := store.Close(); err != nil {
		// Best-effort close on read/write workflow repo scope exit.
		return
	}
}

func (r *workflowRepo) Get(ctx context.Context) (schema.WorkflowPolicyResponse, error) {
	client, cleanup, err := r.openClient(true)
	if err != nil {
		return schema.WorkflowPolicyResponse{}, mapWorkflowErr(err)
	}
	defer cleanup()
	return r.buildPolicyResponse(ctx, client)
}

func (r *workflowRepo) Save(ctx context.Context, req schema.UpdateWorkflowPolicyRequest, actor string) (schema.WorkflowPolicyResponse, error) {
	client, cleanup, err := r.openClient(false)
	if err != nil {
		return schema.WorkflowPolicyResponse{}, mapWorkflowErr(err)
	}
	defer cleanup()

	if _, err := client.Save(ctx, req.PresetID, toHandoffWorkflowPolicy(req.Policy), actor, req.Note); err != nil {
		return schema.WorkflowPolicyResponse{}, mapWorkflowErr(err)
	}
	return r.buildPolicyResponse(ctx, client)
}

func (r *workflowRepo) ApplyPreset(ctx context.Context, req schema.ApplyWorkflowPresetRequest, actor string) (schema.WorkflowPolicyResponse, error) {
	client, cleanup, err := r.openClient(false)
	if err != nil {
		return schema.WorkflowPolicyResponse{}, mapWorkflowErr(err)
	}
	defer cleanup()

	if _, err := client.ApplyPreset(ctx, req.PresetID, actor, req.Note); err != nil {
		return schema.WorkflowPolicyResponse{}, mapWorkflowErr(err)
	}
	return r.buildPolicyResponse(ctx, client)
}

func (r *workflowRepo) ResetToYAML(ctx context.Context) (schema.WorkflowPolicyResponse, error) {
	client, cleanup, err := r.openClient(false)
	if err != nil {
		return schema.WorkflowPolicyResponse{}, mapWorkflowErr(err)
	}
	defer cleanup()

	if _, err := client.ResetToYAML(ctx); err != nil {
		return schema.WorkflowPolicyResponse{}, mapWorkflowErr(err)
	}
	return r.buildPolicyResponse(ctx, client)
}

func (r *workflowRepo) ImportFromYAML(ctx context.Context, req schema.ImportWorkflowYAMLRequest, actor string) (schema.WorkflowPolicyResponse, error) {
	client, cleanup, err := r.openClient(false)
	if err != nil {
		return schema.WorkflowPolicyResponse{}, mapWorkflowErr(err)
	}
	defer cleanup()

	if _, err := client.ImportFromYAML(ctx, actor, req.Note); err != nil {
		return schema.WorkflowPolicyResponse{}, mapWorkflowErr(err)
	}
	return r.buildPolicyResponse(ctx, client)
}

func (r *workflowRepo) ExportYAML(ctx context.Context) (schema.WorkflowExportResponse, error) {
	client, cleanup, err := r.openClient(true)
	if err != nil {
		return schema.WorkflowExportResponse{}, mapWorkflowErr(err)
	}
	defer cleanup()

	eff, err := client.GetEffective(ctx)
	if err != nil {
		return schema.WorkflowExportResponse{}, mapWorkflowErr(err)
	}
	yamlText, err := client.ExportYAML(ctx)
	if err != nil {
		return schema.WorkflowExportResponse{}, mapWorkflowErr(err)
	}
	return schema.WorkflowExportResponse{
		YAML:     yamlText,
		Source:   eff.Source,
		Version:  eff.Version,
		PresetID: eff.PresetID,
	}, nil
}

func (r *workflowRepo) Simulate(ctx context.Context, req schema.WorkflowSimulateRequest) (schema.WorkflowSimulateResponse, error) {
	client, cleanup, err := r.openClient(true)
	if err != nil {
		return schema.WorkflowSimulateResponse{}, mapWorkflowErr(err)
	}
	defer cleanup()

	res, eff, err := client.Simulate(ctx, handoff.WorkflowEvalInput{
		FromMode: strings.TrimSpace(req.FromMode),
		ToMode:   strings.TrimSpace(req.ToMode),
		Type:     handoff.HandoffType(strings.ToLower(strings.TrimSpace(req.Type))),
		ThreadID: strings.TrimSpace(req.ThreadID),
		Escalate: req.Escalate,
	})
	if err != nil {
		return schema.WorkflowSimulateResponse{}, mapWorkflowErr(err)
	}
	return schema.WorkflowSimulateResponse{
		Allowed:         res.Allowed,
		ViolationCode:   res.ViolationCode,
		Reason:          res.Reason,
		SuggestedRoutes: cloneStrings(res.SuggestedRoutes),
		Gates:           toSchemaGateStatuses(res.Gates),
		PolicySource:    eff.Source,
		PolicyVersion:   eff.Version,
		PresetID:        eff.PresetID,
	}, nil
}

func (r *workflowRepo) EvaluateThreadGates(ctx context.Context, rootID string) (*schema.ThreadGateStatusResponse, error) {
	client, cleanup, err := r.openClient(true)
	if err != nil {
		return nil, mapWorkflowErr(err)
	}
	defer cleanup()

	eff, err := client.GetEffective(ctx)
	if err != nil {
		return nil, mapWorkflowErr(err)
	}
	if eff.Policy.IsEmpty() {
		return &schema.ThreadGateStatusResponse{
			Enabled:      false,
			Source:       eff.Source,
			PresetID:     eff.PresetID,
			Version:      eff.Version,
			AllSatisfied: true,
			Gates:        []schema.WorkflowGateStatusView{},
		}, nil
	}

	gates, _, err := client.EvaluateThreadGates(ctx, rootID)
	if err != nil {
		if errors.Is(err, handoff.ErrNotFound) {
			return &schema.ThreadGateStatusResponse{
				Enabled:          true,
				Source:           eff.Source,
				PresetID:         eff.PresetID,
				Version:          eff.Version,
				AllSatisfied:     len(eff.Policy.FinalReport.RequiredGates) == 0,
				FinalReportModes: cloneStrings(eff.Policy.FinalReport.AllowedFrom),
				Gates:            []schema.WorkflowGateStatusView{},
			}, nil
		}
		return nil, mapWorkflowErr(err)
	}

	gateViews := toSchemaGateStatuses(gates)
	allSatisfied := true
	for _, g := range gateViews {
		if g.Applicable && !g.Satisfied {
			allSatisfied = false
			break
		}
	}
	return &schema.ThreadGateStatusResponse{
		Enabled:          true,
		Source:           eff.Source,
		PresetID:         eff.PresetID,
		Version:          eff.Version,
		AllSatisfied:     allSatisfied,
		FinalReportModes: cloneStrings(eff.Policy.FinalReport.AllowedFrom),
		Gates:            gateViews,
	}, nil
}

func (r *workflowRepo) OverviewBadge(ctx context.Context) (*schema.WorkflowOverviewBadge, error) {
	client, cleanup, err := r.openClient(true)
	if err != nil {
		return nil, mapWorkflowErr(err)
	}
	defer cleanup()

	eff, err := client.GetEffective(ctx)
	if err != nil {
		return nil, mapWorkflowErr(err)
	}
	denyCount, err := client.CountRecentDenies(ctx, handoff.DefaultWorkflowDenyWindow)
	if err != nil {
		return nil, mapWorkflowErr(err)
	}
	return &schema.WorkflowOverviewBadge{
		Enabled:         !eff.Policy.IsEmpty(),
		Source:          eff.Source,
		PresetID:        eff.PresetID,
		Version:         eff.Version,
		YAMLDrift:       eff.YAMLDrift,
		RecentDenyCount: denyCount,
	}, nil
}

func (r *workflowRepo) ListRevisions(ctx context.Context, limit int) (schema.WorkflowRevisionsResponse, error) {
	client, cleanup, err := r.openClient(true)
	if err != nil {
		return schema.WorkflowRevisionsResponse{}, mapWorkflowErr(err)
	}
	defer cleanup()

	revs, err := client.ListRevisions(ctx, limit)
	if err != nil {
		return schema.WorkflowRevisionsResponse{}, mapWorkflowErr(err)
	}
	out := make([]schema.WorkflowRevisionView, 0, len(revs))
	for _, rev := range revs {
		out = append(out, schema.WorkflowRevisionView{
			Version:   rev.Version,
			PresetID:  rev.PresetID,
			Policy:    toSchemaWorkflowPolicy(rev.Policy),
			Actor:     rev.Actor,
			Note:      rev.Note,
			CreatedAt: rev.CreatedAt,
		})
	}
	return schema.WorkflowRevisionsResponse{Revisions: out}, nil
}

func (r *workflowRepo) Rollback(ctx context.Context, req schema.RollbackWorkflowRequest, actor string) (schema.WorkflowPolicyResponse, error) {
	client, cleanup, err := r.openClient(false)
	if err != nil {
		return schema.WorkflowPolicyResponse{}, mapWorkflowErr(err)
	}
	defer cleanup()

	if _, err := client.Rollback(ctx, req.Version, actor, req.Note); err != nil {
		return schema.WorkflowPolicyResponse{}, mapWorkflowErr(err)
	}
	return r.buildPolicyResponse(ctx, client)
}

func (r *workflowRepo) ListAudits(ctx context.Context, decision string, limit int) (schema.WorkflowAuditsResponse, error) {
	client, cleanup, err := r.openClient(true)
	if err != nil {
		return schema.WorkflowAuditsResponse{}, mapWorkflowErr(err)
	}
	defer cleanup()

	audits, err := client.ListAudits(ctx, decision, limit)
	if err != nil {
		return schema.WorkflowAuditsResponse{}, mapWorkflowErr(err)
	}
	denyCount, err := client.CountRecentDenies(ctx, handoff.DefaultWorkflowDenyWindow)
	if err != nil {
		return schema.WorkflowAuditsResponse{}, mapWorkflowErr(err)
	}

	out := make([]schema.WorkflowAuditView, 0, len(audits))
	for _, a := range audits {
		out = append(out, schema.WorkflowAuditView{
			ID:            a.ID,
			ThreadID:      a.ThreadID,
			FromMode:      a.FromMode,
			ToMode:        a.ToMode,
			HandoffType:   a.HandoffType,
			Escalate:      a.Escalate,
			Decision:      a.Decision,
			ViolationCode: a.ViolationCode,
			Reason:        a.Reason,
			PolicyVersion: a.PolicyVersion,
			PolicySource:  a.PolicySource,
			CreatedAt:     a.CreatedAt,
		})
	}
	return schema.WorkflowAuditsResponse{
		Audits:          out,
		RecentDenyCount: denyCount,
	}, nil
}

func (r *workflowRepo) LatestAuditID(ctx context.Context) (int64, error) {
	if !r.hasStateDB() {
		return 0, nil
	}
	client, cleanup, err := r.openClient(true)
	if err != nil {
		return 0, mapWorkflowErr(err)
	}
	defer cleanup()

	id, err := client.LatestAuditID(ctx)
	if err != nil {
		return 0, mapWorkflowErr(err)
	}
	return id, nil
}

func (r *workflowRepo) buildPolicyResponse(ctx context.Context, client handoff.WorkflowClient) (schema.WorkflowPolicyResponse, error) {
	eff, err := client.GetEffective(ctx)
	if err != nil {
		return schema.WorkflowPolicyResponse{}, mapWorkflowErr(err)
	}
	denyCount, err := client.CountRecentDenies(ctx, handoff.DefaultWorkflowDenyWindow)
	if err != nil {
		return schema.WorkflowPolicyResponse{}, mapWorkflowErr(err)
	}

	var yamlBasePtr *schema.WorkflowPolicyView
	yamlPol, hasYAML, yamlErr := client.GetYAMLBaseline()
	if yamlErr == nil && hasYAML {
		converted := toSchemaWorkflowPolicy(yamlPol)
		yamlBasePtr = &converted
	}

	rawPresets := handoff.BuiltinWorkflowPresets()
	presetViews := make([]schema.WorkflowPresetView, 0, len(rawPresets))
	for _, p := range rawPresets {
		presetViews = append(presetViews, schema.WorkflowPresetView{
			ID:          p.ID,
			Name:        p.Name,
			Description: p.Description,
			Policy:      toSchemaWorkflowPolicy(p.Policy),
		})
	}

	return schema.WorkflowPolicyResponse{
		WorkspaceRoot:   r.workspaceRoot,
		Source:          eff.Source,
		Version:         eff.Version,
		PresetID:        eff.PresetID,
		YAMLDrift:       eff.YAMLDrift,
		Effective:       toSchemaWorkflowPolicy(eff.Policy),
		HasYAMLBase:     hasYAML && yamlErr == nil,
		YAMLBase:        yamlBasePtr,
		Presets:         presetViews,
		AvailableModes:  r.extractAvailableModes(),
		RecentDenyCount: denyCount,
		UpdatedBy:       eff.UpdatedBy,
		Note:            eff.Note,
		UpdatedAt:       eff.UpdatedAt,
	}, nil
}

func (r *workflowRepo) extractAvailableModes() []string {
	polRes := policy.LoadDetailed(r.workspaceRoot)
	rawModes := core.ExtractModes(polRes.Policy)
	available := make([]string, 0, len(rawModes))
	seen := make(map[string]struct{}, len(rawModes))
	for _, m := range rawModes {
		norm := strings.ToLower(strings.TrimSpace(m))
		if norm == "" || norm == handoff.ModeAll || norm == "qa" || handoff.IsHumanTarget(norm) {
			continue
		}
		if _, ok := seen[norm]; ok {
			continue
		}
		seen[norm] = struct{}{}
		available = append(available, norm)
	}
	return available
}

func mapWorkflowErr(err error) error {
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

func toSchemaWorkflowPolicy(wf handoff.WorkflowPolicy) schema.WorkflowPolicyView {
	transitions := make([]schema.WorkflowTransitionRuleView, 0, len(wf.AllowedTransitions))
	for _, tr := range wf.AllowedTransitions {
		transitions = append(transitions, schema.WorkflowTransitionRuleView{
			From:  tr.From,
			To:    cloneStrings(tr.To),
			Types: cloneStrings(tr.Types),
			Hint:  tr.Hint,
		})
	}
	gates := make([]schema.WorkflowGateRuleView, 0, len(wf.FinalReport.RequiredGates))
	for _, g := range wf.FinalReport.RequiredGates {
		inv := g.InvalidatedByTypes
		if inv != nil && len(inv) == 0 {
			inv = []string{}
		} else {
			inv = cloneStrings(inv)
		}
		gates = append(gates, schema.WorkflowGateRuleView{
			Name:               g.Name,
			From:               g.From,
			To:                 g.To,
			Types:              cloneStrings(g.Types),
			WhenParticipated:   cloneStrings(g.WhenParticipated),
			InvalidatedByTypes: inv,
			Hint:               g.Hint,
		})
	}
	return schema.WorkflowPolicyView{
		StrictTransitions:  wf.StrictTransitions,
		AllowedTransitions: transitions,
		FinalReport: schema.WorkflowFinalReportPolicyView{
			AllowedFrom:         cloneStrings(wf.FinalReport.AllowedFrom),
			AllowEscalationFrom: cloneStrings(wf.FinalReport.AllowEscalationFrom),
			RequiredGates:       gates,
		},
	}
}

func toHandoffWorkflowPolicy(v schema.WorkflowPolicyView) handoff.WorkflowPolicy {
	transitions := make([]handoff.WorkflowTransitionRule, 0, len(v.AllowedTransitions))
	for _, tr := range v.AllowedTransitions {
		transitions = append(transitions, handoff.WorkflowTransitionRule{
			From:  tr.From,
			To:    cloneStrings(tr.To),
			Types: cloneStrings(tr.Types),
			Hint:  tr.Hint,
		})
	}
	gates := make([]handoff.WorkflowGateRule, 0, len(v.FinalReport.RequiredGates))
	for _, g := range v.FinalReport.RequiredGates {
		var inv []string
		if g.InvalidatedByTypes != nil {
			inv = make([]string, len(g.InvalidatedByTypes))
			copy(inv, g.InvalidatedByTypes)
		}
		gates = append(gates, handoff.WorkflowGateRule{
			Name:               g.Name,
			From:               g.From,
			To:                 g.To,
			Types:              cloneStrings(g.Types),
			WhenParticipated:   cloneStrings(g.WhenParticipated),
			InvalidatedByTypes: inv,
			Hint:               g.Hint,
		})
	}
	return handoff.WorkflowPolicy{
		StrictTransitions:  v.StrictTransitions,
		AllowedTransitions: transitions,
		FinalReport: handoff.WorkflowFinalReportPolicy{
			AllowedFrom:         cloneStrings(v.FinalReport.AllowedFrom),
			AllowEscalationFrom: cloneStrings(v.FinalReport.AllowEscalationFrom),
			RequiredGates:       gates,
		},
	}
}

func toSchemaGateStatuses(gates []handoff.GateEvaluationStatus) []schema.WorkflowGateStatusView {
	if len(gates) == 0 {
		return []schema.WorkflowGateStatusView{}
	}
	out := make([]schema.WorkflowGateStatusView, 0, len(gates))
	for _, g := range gates {
		out = append(out, schema.WorkflowGateStatusView{
			Name:                  g.Name,
			From:                  g.From,
			To:                    g.To,
			Types:                 cloneStrings(g.Types),
			WhenParticipated:      cloneStrings(g.WhenParticipated),
			Hint:                  g.Hint,
			Applicable:            g.Applicable,
			Satisfied:             g.Satisfied,
			Invalidated:           g.Invalidated,
			SatisfiedByTicketID:   g.SatisfiedByTicketID,
			SatisfiedAt:           g.SatisfiedAt,
			InvalidatedByTicketID: g.InvalidatedByTicketID,
			InvalidatedAt:         g.InvalidatedAt,
		})
	}
	return out
}
