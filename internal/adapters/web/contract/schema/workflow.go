package schema

import (
	"errors"
	"strings"
	"time"
)

// WorkflowTransitionRuleView represents a single allowed mode transition rule.
type WorkflowTransitionRuleView struct {
	From  string   `json:"from"`
	To    []string `json:"to"`
	Types []string `json:"types,omitempty"`
	Hint  string   `json:"hint,omitempty"`
}

// WorkflowGateRuleView represents a required prior milestone gate before final report.
type WorkflowGateRuleView struct {
	Name               string   `json:"name"`
	From               string   `json:"from"`
	To                 string   `json:"to,omitempty"`
	Types              []string `json:"types,omitempty"`
	WhenParticipated   []string `json:"when_participated,omitempty"`
	InvalidatedByTypes []string `json:"invalidated_by_types"`
	Hint               string   `json:"hint,omitempty"`
}

// WorkflowFinalReportPolicyView configures --to human completion permissions and required gates.
type WorkflowFinalReportPolicyView struct {
	AllowedFrom         []string               `json:"allowed_from,omitempty"`
	AllowEscalationFrom []string               `json:"allow_escalation_from,omitempty"`
	RequiredGates       []WorkflowGateRuleView `json:"required_gates,omitempty"`
}

// WorkflowPolicyView mirrors handoff.WorkflowPolicy for JSON transport.
type WorkflowPolicyView struct {
	StrictTransitions  bool                          `json:"strict_transitions"`
	AllowedTransitions []WorkflowTransitionRuleView  `json:"allowed_transitions"`
	FinalReport        WorkflowFinalReportPolicyView `json:"final_report"`
}

// WorkflowPresetView describes a built-in workflow preset selectable from guard-web or CLI.
type WorkflowPresetView struct {
	ID          string             `json:"id"`
	Name        string             `json:"name"`
	Description string             `json:"description"`
	Policy      WorkflowPolicyView `json:"policy"`
}

// WorkflowOverviewBadge summarizes active Workflow Guard status for the AppShell top bar.
type WorkflowOverviewBadge struct {
	Enabled         bool   `json:"enabled"`
	Source          string `json:"source"` // "db" | "yaml" | "none"
	PresetID        string `json:"preset_id,omitempty"`
	Version         int    `json:"version"`
	YAMLDrift       bool   `json:"yaml_drift"`
	RecentDenyCount int    `json:"recent_deny_count"`
}

// WorkflowGateStatusView reports the evaluated state of one required gate on a thread.
type WorkflowGateStatusView struct {
	Name                  string     `json:"name"`
	From                  string     `json:"from"`
	To                    string     `json:"to,omitempty"`
	Types                 []string   `json:"types,omitempty"`
	WhenParticipated      []string   `json:"when_participated,omitempty"`
	Hint                  string     `json:"hint,omitempty"`
	Applicable            bool       `json:"applicable"`
	Satisfied             bool       `json:"satisfied"`
	Invalidated           bool       `json:"invalidated"`
	SatisfiedByTicketID   string     `json:"satisfied_by_ticket_id,omitempty"`
	SatisfiedAt           *time.Time `json:"satisfied_at,omitempty"`
	InvalidatedByTicketID string     `json:"invalidated_by_ticket_id,omitempty"`
	InvalidatedAt         *time.Time `json:"invalidated_at,omitempty"`
}

// ThreadGateStatusResponse summarizes all required gate statuses for a specific thread.
type ThreadGateStatusResponse struct {
	Enabled          bool                     `json:"enabled"`
	Source           string                   `json:"source"`
	PresetID         string                   `json:"preset_id,omitempty"`
	Version          int                      `json:"version"`
	AllSatisfied     bool                     `json:"all_satisfied"`
	FinalReportModes []string                 `json:"final_report_modes,omitempty"`
	Gates            []WorkflowGateStatusView `json:"gates"`
}

// WorkflowPolicyResponse is returned by GET/PUT/DELETE /api/workflow and preset/import/rollback actions.
type WorkflowPolicyResponse struct {
	WorkspaceRoot   string               `json:"workspace_root"`
	Source          string               `json:"source"` // "db" | "yaml" | "none"
	Version         int                  `json:"version"`
	PresetID        string               `json:"preset_id,omitempty"`
	YAMLDrift       bool                 `json:"yaml_drift"`
	Effective       WorkflowPolicyView   `json:"effective"`
	HasYAMLBase     bool                 `json:"has_yaml_base"`
	YAMLBase        *WorkflowPolicyView  `json:"yaml_base,omitempty"`
	Presets         []WorkflowPresetView `json:"presets"`
	AvailableModes  []string             `json:"available_modes"`
	RecentDenyCount int                  `json:"recent_deny_count"`
	UpdatedBy       string               `json:"updated_by,omitempty"`
	Note            string               `json:"note,omitempty"`
	UpdatedAt       *time.Time           `json:"updated_at,omitempty"`
}

// UpdateWorkflowPolicyRequest saves a custom or modified WorkflowPolicy as a new DB revision.
type UpdateWorkflowPolicyRequest struct {
	PresetID string             `json:"preset_id,omitempty"`
	Policy   WorkflowPolicyView `json:"policy"`
	Note     string             `json:"note,omitempty"`
}

// Validate checks UpdateWorkflowPolicyRequest bounds and rule fields.
func (r UpdateWorkflowPolicyRequest) Validate() error {
	if len([]rune(strings.TrimSpace(r.Note))) > 500 {
		return errors.New("note must be at most 500 characters")
	}
	if len(r.Policy.AllowedTransitions) > 100 {
		return errors.New("allowed_transitions must contain at most 100 rules")
	}
	if len(r.Policy.FinalReport.RequiredGates) > 50 {
		return errors.New("required_gates must contain at most 50 rules")
	}
	for _, tr := range r.Policy.AllowedTransitions {
		if err := validateTransitionRuleView(tr); err != nil {
			return err
		}
	}
	return validateGateRuleViews(r.Policy.FinalReport.RequiredGates)
}

func validateTransitionRuleView(tr WorkflowTransitionRuleView) error {
	if strings.TrimSpace(tr.From) == "" {
		return errors.New("allowed_transitions entry requires from")
	}
	if len(tr.To) == 0 {
		return errors.New("allowed_transitions entry requires at least one target in to")
	}
	for _, typ := range tr.Types {
		if !isValidWorkflowHandoffType(typ) {
			return errors.New("allowed_transitions types must be one of task, verify, fix, review, reply")
		}
	}
	return nil
}

func validateGateRuleViews(gates []WorkflowGateRuleView) error {
	seen := make(map[string]bool, len(gates))
	for _, g := range gates {
		name := strings.ToLower(strings.TrimSpace(g.Name))
		if name == "" || strings.TrimSpace(g.From) == "" {
			return errors.New("required_gates entry requires name and from")
		}
		if seen[name] {
			return errors.New("required_gates contains duplicate gate name")
		}
		seen[name] = true
		if err := validateGateTypeSlices(g.Types, g.InvalidatedByTypes); err != nil {
			return err
		}
	}
	return nil
}

func validateGateTypeSlices(types, invalidators []string) error {
	for _, typ := range types {
		if !isValidWorkflowHandoffType(typ) {
			return errors.New("required_gates types must be one of task, verify, fix, review, reply")
		}
	}
	for _, typ := range invalidators {
		if !isValidWorkflowHandoffType(typ) {
			return errors.New("required_gates invalidated_by_types must be one of task, verify, fix, review, reply")
		}
	}
	return nil
}

func isValidWorkflowHandoffType(raw string) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "task", "verify", "fix", "review", "reply":
		return true
	default:
		return false
	}
}

// ApplyWorkflowPresetRequest applies a built-in workflow preset to SQLite DB.
type ApplyWorkflowPresetRequest struct {
	PresetID string `json:"preset_id"`
	Note     string `json:"note,omitempty"`
}

// Validate checks ApplyWorkflowPresetRequest fields.
func (r ApplyWorkflowPresetRequest) Validate() error {
	if strings.TrimSpace(r.PresetID) == "" {
		return errors.New("preset_id is required")
	}
	if len([]rune(strings.TrimSpace(r.Note))) > 500 {
		return errors.New("note must be at most 500 characters")
	}
	return nil
}

// ImportWorkflowYAMLRequest imports guard-policy.yaml workflow baseline into SQLite DB.
type ImportWorkflowYAMLRequest struct {
	Note string `json:"note,omitempty"`
}

// Validate checks ImportWorkflowYAMLRequest fields.
func (r ImportWorkflowYAMLRequest) Validate() error {
	if len([]rune(strings.TrimSpace(r.Note))) > 500 {
		return errors.New("note must be at most 500 characters")
	}
	return nil
}

// WorkflowExportResponse returns deterministic YAML text for the active workflow policy.
type WorkflowExportResponse struct {
	YAML     string `json:"yaml"`
	Source   string `json:"source"`
	Version  int    `json:"version"`
	PresetID string `json:"preset_id,omitempty"`
}

// WorkflowSimulateRequest runs a dry-run Workflow Guard evaluation without mutating state.
type WorkflowSimulateRequest struct {
	FromMode string `json:"from_mode"`
	ToMode   string `json:"to_mode"`
	Type     string `json:"type"`
	ThreadID string `json:"thread_id,omitempty"`
	Escalate bool   `json:"escalate,omitempty"`
}

// Validate checks WorkflowSimulateRequest fields.
func (r WorkflowSimulateRequest) Validate() error {
	if strings.TrimSpace(r.ToMode) == "" {
		return errors.New("to_mode is required")
	}
	if !isValidWorkflowHandoffType(r.Type) {
		return errors.New("type must be one of task, verify, fix, review, reply")
	}
	return nil
}

// WorkflowSimulateResponse returns the deterministic dry-run decision and gate details.
type WorkflowSimulateResponse struct {
	Allowed         bool                     `json:"allowed"`
	ViolationCode   string                   `json:"violation_code,omitempty"`
	Reason          string                   `json:"reason,omitempty"`
	SuggestedRoutes []string                 `json:"suggested_routes,omitempty"`
	Gates           []WorkflowGateStatusView `json:"gates,omitempty"`
	PolicySource    string                   `json:"policy_source"`
	PolicyVersion   int                      `json:"policy_version"`
	PresetID        string                   `json:"preset_id,omitempty"`
}

// WorkflowRevisionView represents a historical immutable workflow revision.
type WorkflowRevisionView struct {
	Version   int                `json:"version"`
	PresetID  string             `json:"preset_id"`
	Policy    WorkflowPolicyView `json:"policy"`
	Actor     string             `json:"actor"`
	Note      string             `json:"note,omitempty"`
	CreatedAt time.Time          `json:"created_at"`
}

// WorkflowRevisionsResponse wraps revision history entries.
type WorkflowRevisionsResponse struct {
	Revisions []WorkflowRevisionView `json:"revisions"`
}

// RollbackWorkflowRequest rolls back the active DB workflow policy to a prior revision.
type RollbackWorkflowRequest struct {
	Version int    `json:"version"`
	Note    string `json:"note,omitempty"`
}

// Validate checks RollbackWorkflowRequest fields.
func (r RollbackWorkflowRequest) Validate() error {
	if r.Version <= 0 {
		return errors.New("version must be a positive integer")
	}
	if len([]rune(strings.TrimSpace(r.Note))) > 500 {
		return errors.New("note must be at most 500 characters")
	}
	return nil
}

// WorkflowAuditView represents one recorded Workflow Guard enforcement or escalation entry.
type WorkflowAuditView struct {
	ID            int64     `json:"id"`
	ThreadID      string    `json:"thread_id,omitempty"`
	FromMode      string    `json:"from_mode"`
	ToMode        string    `json:"to_mode"`
	HandoffType   string    `json:"handoff_type"`
	Escalate      bool      `json:"escalate"`
	Decision      string    `json:"decision"`
	ViolationCode string    `json:"violation_code,omitempty"`
	Reason        string    `json:"reason,omitempty"`
	PolicyVersion int       `json:"policy_version"`
	PolicySource  string    `json:"policy_source"`
	CreatedAt     time.Time `json:"created_at"`
}

// WorkflowAuditsResponse wraps workflow audit entries and the recent 24h deny count.
type WorkflowAuditsResponse struct {
	Audits          []WorkflowAuditView `json:"audits"`
	RecentDenyCount int                 `json:"recent_deny_count"`
}
