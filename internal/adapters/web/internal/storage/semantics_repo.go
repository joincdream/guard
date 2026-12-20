package storage

import (
	"context"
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

type semanticsRepo struct {
	workspaceRoot string
}

var _ contract.SemanticsRepo = (*semanticsRepo)(nil)

// NewSemanticsRepo creates a contract.SemanticsRepo scoped to workspaceRoot.
// Read operations never create .guard/state.db when absent (AG-7 Vault safety).
func NewSemanticsRepo(workspaceRoot string) contract.SemanticsRepo {
	return &semanticsRepo{
		workspaceRoot: session.NormalizeWorkspace(workspaceRoot),
	}
}

func (r *semanticsRepo) stateDBPath() string {
	return filepath.Join(r.workspaceRoot, ".guard", "state.db")
}

func (r *semanticsRepo) hasStateDB() bool {
	if strings.TrimSpace(r.workspaceRoot) == "" {
		return false
	}
	info, err := os.Stat(r.stateDBPath())
	return err == nil && !info.IsDir()
}

func (r *semanticsRepo) openClient(readOnly bool) (handoff.ModeSemanticsClient, func(), error) {
	if strings.TrimSpace(r.workspaceRoot) == "" {
		return nil, func() {}, fmt.Errorf("%w: workspace root is required", contract.ErrInvalidInput)
	}
	if readOnly && !r.hasStateDB() {
		client, err := handoff.NewLocalModeSemanticsClient(nil, nil, r.workspaceRoot)
		return client, func() {}, err
	}
	store, err := handoff.NewSQLiteStore(r.stateDBPath())
	if err != nil {
		return nil, func() {}, err
	}
	client, err := handoff.NewLocalModeSemanticsClient(store, nil, r.workspaceRoot)
	if err != nil {
		closeStoreSilently(store)
		return nil, func() {}, err
	}
	return client, func() { closeStoreSilently(store) }, nil
}

func (r *semanticsRepo) Get(ctx context.Context) (schema.ModeSemanticsResponse, error) {
	client, cleanup, err := r.openClient(true)
	if err != nil {
		return schema.ModeSemanticsResponse{}, mapWorkflowErr(err)
	}
	defer cleanup()
	return r.buildResponse(ctx, client)
}

func (r *semanticsRepo) Save(ctx context.Context, req schema.UpdateModeSemanticsRequest, actor string) (schema.ModeSemanticsResponse, error) {
	client, cleanup, err := r.openClient(false)
	if err != nil {
		return schema.ModeSemanticsResponse{}, mapWorkflowErr(err)
	}
	defer cleanup()

	if _, err := client.Save(ctx, req.PresetID, toHandoffModeSemanticsPolicy(req.Policy), actor, req.Note); err != nil {
		return schema.ModeSemanticsResponse{}, mapWorkflowErr(err)
	}
	return r.buildResponse(ctx, client)
}

func (r *semanticsRepo) ApplyPreset(ctx context.Context, req schema.ApplyModeSemanticsPresetRequest, actor string) (schema.ModeSemanticsResponse, error) {
	client, cleanup, err := r.openClient(false)
	if err != nil {
		return schema.ModeSemanticsResponse{}, mapWorkflowErr(err)
	}
	defer cleanup()

	if _, err := client.ApplyPreset(ctx, req.PresetID, actor, req.Note); err != nil {
		return schema.ModeSemanticsResponse{}, mapWorkflowErr(err)
	}
	return r.buildResponse(ctx, client)
}

func (r *semanticsRepo) ResetToYAML(ctx context.Context) (schema.ModeSemanticsResponse, error) {
	client, cleanup, err := r.openClient(false)
	if err != nil {
		return schema.ModeSemanticsResponse{}, mapWorkflowErr(err)
	}
	defer cleanup()

	if _, err := client.ResetToYAML(ctx); err != nil {
		return schema.ModeSemanticsResponse{}, mapWorkflowErr(err)
	}
	return r.buildResponse(ctx, client)
}

func (r *semanticsRepo) ImportFromYAML(ctx context.Context, req schema.ImportModeSemanticsYAMLRequest, actor string) (schema.ModeSemanticsResponse, error) {
	client, cleanup, err := r.openClient(false)
	if err != nil {
		return schema.ModeSemanticsResponse{}, mapWorkflowErr(err)
	}
	defer cleanup()

	if _, err := client.ImportFromYAML(ctx, actor, req.Note); err != nil {
		return schema.ModeSemanticsResponse{}, mapWorkflowErr(err)
	}
	return r.buildResponse(ctx, client)
}

func (r *semanticsRepo) ExportYAML(ctx context.Context) (schema.ModeSemanticsExportResponse, error) {
	client, cleanup, err := r.openClient(true)
	if err != nil {
		return schema.ModeSemanticsExportResponse{}, mapWorkflowErr(err)
	}
	defer cleanup()

	eff, err := client.GetEffective(ctx)
	if err != nil {
		return schema.ModeSemanticsExportResponse{}, mapWorkflowErr(err)
	}
	yamlText, err := client.ExportYAML(ctx)
	if err != nil {
		return schema.ModeSemanticsExportResponse{}, mapWorkflowErr(err)
	}
	return schema.ModeSemanticsExportResponse{
		YAML:     yamlText,
		Source:   eff.Source,
		Version:  eff.Version,
		PresetID: eff.PresetID,
	}, nil
}

func (r *semanticsRepo) Preview(ctx context.Context, mode string) (schema.ModeSemanticsPreviewResponse, error) {
	client, cleanup, err := r.openClient(true)
	if err != nil {
		return schema.ModeSemanticsPreviewResponse{}, mapWorkflowErr(err)
	}
	defer cleanup()

	p, err := client.PreviewPrompt(ctx, mode)
	if err != nil {
		return schema.ModeSemanticsPreviewResponse{}, mapWorkflowErr(err)
	}
	return schema.ModeSemanticsPreviewResponse{
		Mode:          p.Mode,
		Enabled:       p.Enabled,
		Source:        p.Source,
		Version:       p.Version,
		PresetID:      p.PresetID,
		EnvelopeBlock: p.EnvelopeBlock,
		WakeupSummary: p.WakeupSummary,
	}, nil
}

func (r *semanticsRepo) ListRevisions(ctx context.Context, limit int) (schema.ModeSemanticsRevisionsResponse, error) {
	client, cleanup, err := r.openClient(true)
	if err != nil {
		return schema.ModeSemanticsRevisionsResponse{}, mapWorkflowErr(err)
	}
	defer cleanup()

	revs, err := client.ListRevisions(ctx, limit)
	if err != nil {
		return schema.ModeSemanticsRevisionsResponse{}, mapWorkflowErr(err)
	}
	out := make([]schema.ModeSemanticsRevisionView, 0, len(revs))
	for _, rev := range revs {
		out = append(out, schema.ModeSemanticsRevisionView{
			Version:   rev.Version,
			PresetID:  rev.PresetID,
			Policy:    toSchemaModeSemanticsPolicy(rev.Policy),
			Actor:     rev.Actor,
			Note:      rev.Note,
			CreatedAt: rev.CreatedAt,
		})
	}
	return schema.ModeSemanticsRevisionsResponse{Revisions: out}, nil
}

func (r *semanticsRepo) Rollback(ctx context.Context, req schema.RollbackModeSemanticsRequest, actor string) (schema.ModeSemanticsResponse, error) {
	client, cleanup, err := r.openClient(false)
	if err != nil {
		return schema.ModeSemanticsResponse{}, mapWorkflowErr(err)
	}
	defer cleanup()

	if _, err := client.Rollback(ctx, req.Version, actor, req.Note); err != nil {
		return schema.ModeSemanticsResponse{}, mapWorkflowErr(err)
	}
	return r.buildResponse(ctx, client)
}

func (r *semanticsRepo) buildResponse(ctx context.Context, client handoff.ModeSemanticsClient) (schema.ModeSemanticsResponse, error) {
	conflicts, eff, err := client.CheckWorkflowConflicts(ctx, handoff.WorkflowPolicy{})
	if err != nil {
		return schema.ModeSemanticsResponse{}, mapWorkflowErr(err)
	}

	var yamlBasePtr *schema.ModeSemanticsPolicyView
	yamlPol, hasYAML, yamlErr := client.GetYAMLBaseline()
	if yamlErr == nil && hasYAML {
		converted := toSchemaModeSemanticsPolicy(yamlPol)
		yamlBasePtr = &converted
	}

	rawPresets := handoff.BuiltinModeSemanticsPresets()
	presetViews := make([]schema.ModeSemanticsPresetView, 0, len(rawPresets))
	for _, p := range rawPresets {
		presetViews = append(presetViews, schema.ModeSemanticsPresetView{
			ID:          p.ID,
			Name:        p.Name,
			Description: p.Description,
			Policy:      toSchemaModeSemanticsPolicy(p.Policy),
		})
	}

	conflictViews := make([]schema.SemanticsWorkflowConflictView, 0, len(conflicts))
	for _, c := range conflicts {
		conflictViews = append(conflictViews, schema.SemanticsWorkflowConflictView{
			FromMode:      c.FromMode,
			ToMode:        c.ToMode,
			HandoffType:   c.HandoffType,
			When:          c.When,
			ViolationCode: c.ViolationCode,
			Reason:        c.Reason,
		})
	}

	polRes := policy.LoadDetailed(r.workspaceRoot)
	availableModes := handoff.ResolveKnownModes(ctx, r.workspaceRoot, core.ExtractModes(polRes.Policy))

	return schema.ModeSemanticsResponse{
		WorkspaceRoot:     r.workspaceRoot,
		Source:            eff.Source,
		Version:           eff.Version,
		PresetID:          eff.PresetID,
		YAMLDrift:         eff.YAMLDrift,
		Effective:         toSchemaModeSemanticsPolicy(eff.Policy),
		HasYAMLBase:       hasYAML && yamlErr == nil,
		YAMLBase:          yamlBasePtr,
		Presets:           presetViews,
		AvailableModes:    availableModes,
		WorkflowConflicts: conflictViews,
		UpdatedBy:         eff.UpdatedBy,
		Note:              eff.Note,
		UpdatedAt:         eff.UpdatedAt,
	}, nil
}

func toSchemaModeSemanticsPolicy(pol handoff.ModeSemanticsPolicy) schema.ModeSemanticsPolicyView {
	modes := make(map[string]schema.ModeSemanticSpecView, len(pol.Modes))
	for k, spec := range pol.Modes {
		var routes []schema.ModeRoutingGuidanceView
		if len(spec.RoutingRules) > 0 {
			routes = make([]schema.ModeRoutingGuidanceView, 0, len(spec.RoutingRules))
			for _, r := range spec.RoutingRules {
				routes = append(routes, schema.ModeRoutingGuidanceView{
					When: r.When,
					To:   r.To,
					Type: r.Type,
				})
			}
		}
		modes[k] = schema.ModeSemanticSpecView{
			Title:               spec.Title,
			Role:                spec.Role,
			Responsibilities:    cloneStrings(spec.Responsibilities),
			ExitCriteria:        cloneStrings(spec.ExitCriteria),
			RoutingRules:        routes,
			EscalateToHumanWhen: cloneStrings(spec.EscalateToHumanWhen),
		}
	}
	return schema.ModeSemanticsPolicyView{Modes: modes}
}

func toHandoffModeSemanticsPolicy(view schema.ModeSemanticsPolicyView) handoff.ModeSemanticsPolicy {
	if len(view.Modes) == 0 {
		return handoff.ModeSemanticsPolicy{}
	}
	modes := make(map[string]handoff.ModeSemanticSpec, len(view.Modes))
	for k, spec := range view.Modes {
		var routes []handoff.ModeRoutingGuidance
		if len(spec.RoutingRules) > 0 {
			routes = make([]handoff.ModeRoutingGuidance, 0, len(spec.RoutingRules))
			for _, r := range spec.RoutingRules {
				routes = append(routes, handoff.ModeRoutingGuidance{
					When: r.When,
					To:   r.To,
					Type: r.Type,
				})
			}
		}
		modes[k] = handoff.ModeSemanticSpec{
			Title:               spec.Title,
			Role:                spec.Role,
			Responsibilities:    cloneStrings(spec.Responsibilities),
			ExitCriteria:        cloneStrings(spec.ExitCriteria),
			RoutingRules:        routes,
			EscalateToHumanWhen: cloneStrings(spec.EscalateToHumanWhen),
		}
	}
	return handoff.ModeSemanticsPolicy{Modes: modes}
}
