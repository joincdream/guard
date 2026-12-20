package schema

import (
	"errors"
	"strings"
	"time"
)

const (
	maxSemanticsModes            = 32
	maxSemanticsTitleRunes       = 80
	maxSemanticsRoleRunes        = 240
	maxSemanticsListItemRunes    = 160
	maxSemanticsResponsibilities = 8
	maxSemanticsExitCriteria     = 8
	maxSemanticsRoutingRules     = 10
	maxSemanticsEscalations      = 6
)

// ModeRoutingGuidanceView represents a conditional "when -> to (type)" handoff rule.
type ModeRoutingGuidanceView struct {
	When string `json:"when"`
	To   string `json:"to"`
	Type string `json:"type,omitempty"`
}

// ModeSemanticSpecView mirrors handoff.ModeSemanticSpec for JSON transport.
type ModeSemanticSpecView struct {
	Title               string                    `json:"title,omitempty"`
	Role                string                    `json:"role"`
	Responsibilities    []string                  `json:"responsibilities,omitempty"`
	ExitCriteria        []string                  `json:"exit_criteria,omitempty"`
	RoutingRules        []ModeRoutingGuidanceView `json:"routing_rules,omitempty"`
	EscalateToHumanWhen []string                  `json:"escalate_to_human_when,omitempty"`
}

// ModeSemanticsPolicyView mirrors handoff.ModeSemanticsPolicy for JSON transport.
type ModeSemanticsPolicyView struct {
	Modes map[string]ModeSemanticSpecView `json:"modes"`
}

// ModeSemanticsPresetView describes a selectable built-in mode semantics preset.
type ModeSemanticsPresetView struct {
	ID          string                  `json:"id"`
	Name        string                  `json:"name"`
	Description string                  `json:"description"`
	Policy      ModeSemanticsPolicyView `json:"policy"`
}

// SemanticsWorkflowConflictView reports a semantic routing rule blocked by active Workflow Guard.
type SemanticsWorkflowConflictView struct {
	FromMode      string `json:"from_mode"`
	ToMode        string `json:"to_mode"`
	HandoffType   string `json:"handoff_type"`
	When          string `json:"when"`
	ViolationCode string `json:"violation_code"`
	Reason        string `json:"reason"`
}

// ModeSemanticsResponse is returned by GET/PUT/DELETE /api/semantics and preset/import/rollback actions.
type ModeSemanticsResponse struct {
	WorkspaceRoot     string                          `json:"workspace_root"`
	Source            string                          `json:"source"` // "db" | "yaml" | "none"
	Version           int                             `json:"version"`
	PresetID          string                          `json:"preset_id,omitempty"`
	YAMLDrift         bool                            `json:"yaml_drift"`
	Effective         ModeSemanticsPolicyView         `json:"effective"`
	HasYAMLBase       bool                            `json:"has_yaml_base"`
	YAMLBase          *ModeSemanticsPolicyView        `json:"yaml_base,omitempty"`
	Presets           []ModeSemanticsPresetView       `json:"presets"`
	AvailableModes    []string                        `json:"available_modes"`
	WorkflowConflicts []SemanticsWorkflowConflictView `json:"workflow_conflicts"`
	UpdatedBy         string                          `json:"updated_by,omitempty"`
	Note              string                          `json:"note,omitempty"`
	UpdatedAt         *time.Time                      `json:"updated_at,omitempty"`
}

// UpdateModeSemanticsRequest saves a custom or modified ModeSemanticsPolicy as a new DB revision.
type UpdateModeSemanticsRequest struct {
	PresetID string                  `json:"preset_id,omitempty"`
	Policy   ModeSemanticsPolicyView `json:"policy"`
	Note     string                  `json:"note,omitempty"`
}

// Validate checks UpdateModeSemanticsRequest bounds and mode spec invariants.
func (r UpdateModeSemanticsRequest) Validate() error {
	if len([]rune(strings.TrimSpace(r.Note))) > 500 {
		return errors.New("note must be at most 500 characters")
	}
	if len(r.Policy.Modes) > maxSemanticsModes {
		return errors.New("modes must contain at most 32 entries")
	}
	seen := make(map[string]bool, len(r.Policy.Modes))
	for rawMode, spec := range r.Policy.Modes {
		if err := validateModeSemanticsEntry(rawMode, spec, seen); err != nil {
			return err
		}
	}
	return nil
}

func validateModeSemanticsEntry(rawMode string, spec ModeSemanticSpecView, seen map[string]bool) error {
	norm := strings.ToLower(strings.TrimSpace(rawMode))
	if norm == "" || isReservedSemanticMode(norm) {
		return errors.New("mode key must be non-empty and cannot use reserved mode names (all, qa, human, user)")
	}
	if seen[norm] {
		return errors.New("modes contains duplicate normalized mode key")
	}
	seen[norm] = true
	if len([]rune(strings.TrimSpace(spec.Title))) > maxSemanticsTitleRunes {
		return errors.New("mode title must be at most 80 characters")
	}
	role := strings.TrimSpace(spec.Role)
	if role == "" || len([]rune(role)) > maxSemanticsRoleRunes {
		return errors.New("mode role is required and must be at most 240 characters")
	}
	if err := validateSemanticStringList(spec.Responsibilities, maxSemanticsResponsibilities, "responsibilities"); err != nil {
		return err
	}
	if err := validateSemanticStringList(spec.ExitCriteria, maxSemanticsExitCriteria, "exit_criteria"); err != nil {
		return err
	}
	if err := validateSemanticStringList(spec.EscalateToHumanWhen, maxSemanticsEscalations, "escalate_to_human_when"); err != nil {
		return err
	}
	return validateSemanticRoutingRules(spec.RoutingRules)
}

func isReservedSemanticMode(norm string) bool {
	switch norm {
	case "all", "qa", "human", "user":
		return true
	default:
		return false
	}
}

func validateSemanticStringList(items []string, maxCount int, field string) error {
	if len(items) > maxCount {
		return errors.New(field + " exceeds maximum allowed item count")
	}
	for _, it := range items {
		trimmed := strings.TrimSpace(it)
		if trimmed == "" {
			return errors.New(field + " entries must not be empty")
		}
		if len([]rune(trimmed)) > maxSemanticsListItemRunes {
			return errors.New(field + " entry exceeds 160 characters")
		}
	}
	return nil
}

func validateSemanticRoutingRules(rules []ModeRoutingGuidanceView) error {
	if len(rules) > maxSemanticsRoutingRules {
		return errors.New("routing_rules must contain at most 10 rules")
	}
	for _, rule := range rules {
		when := strings.TrimSpace(rule.When)
		if when == "" || len([]rune(when)) > maxSemanticsListItemRunes {
			return errors.New("routing_rules entry requires when (at most 160 characters)")
		}
		if strings.TrimSpace(rule.To) == "" {
			return errors.New("routing_rules entry requires to")
		}
		if strings.TrimSpace(rule.Type) != "" && !isValidWorkflowHandoffType(rule.Type) {
			return errors.New("routing_rules type must be one of task, verify, fix, review, reply")
		}
	}
	return nil
}

// ApplyModeSemanticsPresetRequest applies a built-in mode semantics preset to SQLite DB.
type ApplyModeSemanticsPresetRequest struct {
	PresetID string `json:"preset_id"`
	Note     string `json:"note,omitempty"`
}

// Validate checks ApplyModeSemanticsPresetRequest fields.
func (r ApplyModeSemanticsPresetRequest) Validate() error {
	if strings.TrimSpace(r.PresetID) == "" {
		return errors.New("preset_id is required")
	}
	if len([]rune(strings.TrimSpace(r.Note))) > 500 {
		return errors.New("note must be at most 500 characters")
	}
	return nil
}

// ImportModeSemanticsYAMLRequest imports guard-policy.yaml modes baseline into SQLite DB.
type ImportModeSemanticsYAMLRequest struct {
	Note string `json:"note,omitempty"`
}

// Validate checks ImportModeSemanticsYAMLRequest fields.
func (r ImportModeSemanticsYAMLRequest) Validate() error {
	if len([]rune(strings.TrimSpace(r.Note))) > 500 {
		return errors.New("note must be at most 500 characters")
	}
	return nil
}

// ModeSemanticsExportResponse returns deterministic YAML text for the active mode semantics policy.
type ModeSemanticsExportResponse struct {
	YAML     string `json:"yaml"`
	Source   string `json:"source"`
	Version  int    `json:"version"`
	PresetID string `json:"preset_id,omitempty"`
}

// ModeSemanticsPreviewResponse returns the exact rendered Envelope XML block and Wakeup summary for a mode.
type ModeSemanticsPreviewResponse struct {
	Mode          string `json:"mode"`
	Enabled       bool   `json:"enabled"`
	Source        string `json:"source"`
	Version       int    `json:"version"`
	PresetID      string `json:"preset_id,omitempty"`
	EnvelopeBlock string `json:"envelope_block"`
	WakeupSummary string `json:"wakeup_summary"`
}

// ModeSemanticsRevisionView represents one immutable historical mode semantics revision.
type ModeSemanticsRevisionView struct {
	Version   int                     `json:"version"`
	PresetID  string                  `json:"preset_id"`
	Policy    ModeSemanticsPolicyView `json:"policy"`
	Actor     string                  `json:"actor"`
	Note      string                  `json:"note,omitempty"`
	CreatedAt time.Time               `json:"created_at"`
}

// ModeSemanticsRevisionsResponse wraps mode semantics revision history entries.
type ModeSemanticsRevisionsResponse struct {
	Revisions []ModeSemanticsRevisionView `json:"revisions"`
}

// RollbackModeSemanticsRequest rolls back the active DB mode semantics policy to a prior revision.
type RollbackModeSemanticsRequest struct {
	Version int    `json:"version"`
	Note    string `json:"note,omitempty"`
}

// Validate checks RollbackModeSemanticsRequest fields.
func (r RollbackModeSemanticsRequest) Validate() error {
	if r.Version <= 0 {
		return errors.New("version must be a positive integer")
	}
	if len([]rune(strings.TrimSpace(r.Note))) > 500 {
		return errors.New("note must be at most 500 characters")
	}
	return nil
}
