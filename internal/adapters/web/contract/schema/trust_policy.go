package schema

import (
	"errors"
	"strings"
	"time"
)

// AutoApproveRuleView represents a single opt-in handoff auto-approval rule.
type AutoApproveRuleView struct {
	From string `json:"from,omitempty"`
	To   string `json:"to,omitempty"`
	Type string `json:"type,omitempty"`
}

// TrustPolicySnapshot captures a resolved or baseline handoff TrustPolicy configuration.
type TrustPolicySnapshot struct {
	DefaultApproval          string                `json:"default_approval"`
	AutoApproveRules         []AutoApproveRuleView `json:"auto_approve_rules"`
	RequireManualIfScopeLock bool                  `json:"require_manual_if_scope_lock"`
	MaxAutoHops              int                   `json:"max_auto_hops"`
}

// TrustPolicyResponse returns the effective and baseline handoff trust policies for the active vault.
type TrustPolicyResponse struct {
	WorkspaceRoot  string              `json:"workspace_root"`
	StrictHITL     bool                `json:"strict_hitl"`
	HasOverride    bool                `json:"has_override"`
	Effective      TrustPolicySnapshot `json:"effective"`
	Base           TrustPolicySnapshot `json:"base"`
	AvailableModes []string            `json:"available_modes"`
	UpdatedAt      *time.Time          `json:"updated_at,omitempty"`
}

// UpdateTrustPolicyRequest updates the workspace-scoped runtime TrustPolicy override.
type UpdateTrustPolicyRequest struct {
	StrictHITL               bool                  `json:"strict_hitl"`
	DefaultApproval          string                `json:"default_approval,omitempty"`
	AutoApproveRules         []AutoApproveRuleView `json:"auto_approve_rules"`
	RequireManualIfScopeLock bool                  `json:"require_manual_if_scope_lock"`
	MaxAutoHops              int                   `json:"max_auto_hops,omitempty"`
}

// Validate checks TrustPolicy override fields.
func (r UpdateTrustPolicyRequest) Validate() error {
	da := strings.ToLower(strings.TrimSpace(r.DefaultApproval))
	if da != "" && da != "manual" && da != "auto" {
		return errors.New("default_approval must be 'manual' or 'auto'")
	}
	if r.MaxAutoHops < 0 || r.MaxAutoHops > 100 {
		return errors.New("max_auto_hops must be between 0 and 100")
	}
	if len(r.AutoApproveRules) > 100 {
		return errors.New("auto_approve_rules must contain at most 100 rules")
	}
	for _, rule := range r.AutoApproveRules {
		if err := validateAutoApproveRule(rule); err != nil {
			return err
		}
	}
	return nil
}

func validateAutoApproveRule(rule AutoApproveRuleView) error {
	from := strings.ToLower(strings.TrimSpace(rule.From))
	to := strings.ToLower(strings.TrimSpace(rule.To))
	typ := strings.ToLower(strings.TrimSpace(rule.Type))
	if from == "" && to == "" && typ == "" {
		return errors.New("auto_approve_rules entry must specify at least one of from, to, or type")
	}
	if to == "human" || to == "user" {
		return errors.New("auto_approve_rules cannot target 'human'")
	}
	switch typ {
	case "", "task", "verify", "fix", "review", "reply":
		return nil
	default:
		return errors.New("auto_approve_rules type must be one of task, verify, fix, review, reply")
	}
}
