package storage

import (
	"context"
	"fmt"
	"strings"
	"time"

	"guard/internal/adapters/web/contract"
	"guard/internal/adapters/web/contract/schema"
	"guard/internal/core"
	"guard/internal/hub/handoff"
	"guard/internal/hub/policy"
	"guard/internal/hub/session"
)

type trustPolicyRepo struct {
	workspaceRoot string
}

var _ contract.TrustPolicyRepo = (*trustPolicyRepo)(nil)

// NewTrustPolicyRepo creates a contract.TrustPolicyRepo scoped to workspaceRoot.
func NewTrustPolicyRepo(workspaceRoot string) contract.TrustPolicyRepo {
	return &trustPolicyRepo{
		workspaceRoot: session.NormalizeWorkspace(workspaceRoot),
	}
}

func (r *trustPolicyRepo) Get(ctx context.Context) (schema.TrustPolicyResponse, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return schema.TrustPolicyResponse{}, err
		}
	}
	if strings.TrimSpace(r.workspaceRoot) == "" {
		return schema.TrustPolicyResponse{}, fmt.Errorf("%w: workspace root is required", contract.ErrInvalidInput)
	}
	ov, err := handoff.LoadTrustOverride(r.workspaceRoot)
	if err != nil {
		return schema.TrustPolicyResponse{}, err
	}
	return r.buildResponse(ov), nil
}

func (r *trustPolicyRepo) Update(ctx context.Context, req schema.UpdateTrustPolicyRequest, actor string) (schema.TrustPolicyResponse, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return schema.TrustPolicyResponse{}, err
		}
	}
	if strings.TrimSpace(r.workspaceRoot) == "" {
		return schema.TrustPolicyResponse{}, fmt.Errorf("%w: workspace root is required", contract.ErrInvalidInput)
	}

	existingOv, loadErr := handoff.LoadTrustOverride(r.workspaceRoot)
	if loadErr != nil {
		existingOv = nil
	}

	reqManual := req.RequireManualIfScopeLock
	defaultApproval := strings.ToLower(strings.TrimSpace(req.DefaultApproval))
	rules := make([]handoff.AutoApproveRule, 0, len(req.AutoApproveRules))
	for _, item := range req.AutoApproveRules {
		rules = append(rules, handoff.AutoApproveRule{
			From: strings.ToLower(strings.TrimSpace(item.From)),
			To:   strings.ToLower(strings.TrimSpace(item.To)),
			Type: handoff.HandoffType(strings.ToLower(strings.TrimSpace(item.Type))),
		})
	}
	maxAutoHops := req.MaxAutoHops

	// When disabling Strict HITL via toggle without explicit rule/default replacement,
	// restore the previously saved non-strict runtime override settings instead of wiping them.
	if existingOv != nil && existingOv.StrictHITL && !req.StrictHITL && len(rules) == 0 && defaultApproval == "" {
		defaultApproval = existingOv.DefaultApproval
		rules = append([]handoff.AutoApproveRule(nil), existingOv.AutoApproveRules...)
		if existingOv.RequireManualIfScopeLock != nil {
			reqManual = *existingOv.RequireManualIfScopeLock
		}
		if maxAutoHops <= 0 {
			maxAutoHops = existingOv.MaxAutoHops
		}
	}

	saved, err := handoff.SaveTrustOverride(r.workspaceRoot, handoff.TrustOverride{
		StrictHITL:               req.StrictHITL,
		DefaultApproval:          defaultApproval,
		AutoApproveRules:         rules,
		RequireManualIfScopeLock: &reqManual,
		MaxAutoHops:              maxAutoHops,
		UpdatedAt:                time.Now().UTC(),
		UpdatedBy:                strings.TrimSpace(actor),
	})
	if err != nil {
		return schema.TrustPolicyResponse{}, err
	}
	return r.buildResponse(&saved), nil
}

func (r *trustPolicyRepo) ResetOverride(ctx context.Context) (schema.TrustPolicyResponse, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return schema.TrustPolicyResponse{}, err
		}
	}
	if strings.TrimSpace(r.workspaceRoot) == "" {
		return schema.TrustPolicyResponse{}, fmt.Errorf("%w: workspace root is required", contract.ErrInvalidInput)
	}
	if err := handoff.DeleteTrustOverride(r.workspaceRoot); err != nil {
		return schema.TrustPolicyResponse{}, err
	}
	return r.buildResponse(nil), nil
}

func (r *trustPolicyRepo) buildResponse(ov *handoff.TrustOverride) schema.TrustPolicyResponse {
	base := handoff.LoadBaseTrustPolicy(r.workspaceRoot)
	effective := handoff.ResolveEffectiveTrustPolicy(base, ov)

	polRes := policy.LoadDetailed(r.workspaceRoot)
	rawModes := core.ExtractModes(polRes.Policy)
	availableModes := make([]string, 0, len(rawModes))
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
		availableModes = append(availableModes, norm)
	}

	var updatedAt *time.Time
	strictHITL := false
	if ov != nil {
		strictHITL = ov.StrictHITL
		if !ov.UpdatedAt.IsZero() {
			ts := ov.UpdatedAt
			updatedAt = &ts
		}
	}

	return schema.TrustPolicyResponse{
		WorkspaceRoot:  r.workspaceRoot,
		StrictHITL:     strictHITL,
		HasOverride:    ov != nil,
		Effective:      toTrustPolicySnapshot(effective),
		Base:           toTrustPolicySnapshot(base),
		AvailableModes: availableModes,
		UpdatedAt:      updatedAt,
	}
}

func toTrustPolicySnapshot(tp handoff.TrustPolicy) schema.TrustPolicySnapshot {
	rules := make([]schema.AutoApproveRuleView, 0, len(tp.AutoApproveRules))
	for _, r := range tp.AutoApproveRules {
		rules = append(rules, schema.AutoApproveRuleView{
			From: r.From,
			To:   r.To,
			Type: string(r.Type),
		})
	}
	maxHops := tp.MaxAutoHops
	if maxHops <= 0 {
		maxHops = handoff.DefaultMaxAutoHops
	}
	da := strings.ToLower(strings.TrimSpace(tp.DefaultApproval))
	if da != "auto" {
		da = "manual"
	}
	return schema.TrustPolicySnapshot{
		DefaultApproval:          da,
		AutoApproveRules:         rules,
		RequireManualIfScopeLock: tp.RequireManualIfScopeLock,
		MaxAutoHops:              maxHops,
	}
}
