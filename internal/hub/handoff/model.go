package handoff

import (
	"errors"
	"time"
)

// HandoffType classifies the intent of a handoff ticket.
type HandoffType string

const (
	TypeTask   HandoffType = "task"   // New implementation or task delegation (e.g. PLAN -> DEV)
	TypeVerify HandoffType = "verify" // Verification request (e.g. DEV -> TEST)
	TypeFix    HandoffType = "fix"    // Defect fix request (e.g. TEST -> DEV)
	TypeReview HandoffType = "review" // Design review or inquiry (e.g. DEV -> PLAN)
	TypeReply  HandoffType = "reply"  // Formal reply or resolution back to parent node
)

// HandoffStatus represents the lifecycle state of a handoff ticket.
type HandoffStatus string

const (
	// v3 Fire-and-Forget 3-state message lifecycle (canonical)
	StatusPendingApproval HandoffStatus = "pending_approval"
	StatusSent            HandoffStatus = "sent"
	StatusRejected        HandoffStatus = "rejected"

	// v2 legacy status aliases (preserved for SQLite read-time normalization & backward compatibility)
	StatusQueued          HandoffStatus = "queued"
	StatusDelivered       HandoffStatus = "delivered"
	StatusInProgress      HandoffStatus = "in_progress"
	StatusWaitingResponse HandoffStatus = "waiting_response"
	StatusResolved        HandoffStatus = "resolved"
	StatusCancelled       HandoffStatus = "cancelled"

	// v1 legacy status aliases (preserved for JSON migration & backward compatibility)
	StatusPending  HandoffStatus = "pending"
	StatusApproved HandoffStatus = "approved"
	StatusAcked    HandoffStatus = "acked"
)

// ThreadStatus represents the human-controlled open/closed state of a thread container.
type ThreadStatus string

const (
	ThreadOpen   ThreadStatus = "open"
	ThreadClosed ThreadStatus = "closed"
)

// ThreadState persists thread-level metadata independent of individual messages.
type ThreadState struct {
	RootID    string       `json:"root_id"`
	Subject   string       `json:"subject"`
	Status    ThreadStatus `json:"status"`
	ClosedBy  string       `json:"closed_by,omitempty"`
	ClosedAt  *time.Time   `json:"closed_at,omitempty"`
	UpdatedAt time.Time    `json:"updated_at"`
}

// Normalized built-in mode values for HandoffNode.
const (
	ModePlan  = "plan"
	ModeDev   = "dev"
	ModeTest  = "test"
	ModeAll   = "all"
	ModeHuman = "human"
)

// DefaultMaxAutoHops is the default per-thread consecutive auto-approval circuit breaker limit.
const DefaultMaxAutoHops = 6

// DefaultWorkflowDenyWindow is the default lookback window for recent workflow deny counts.
const DefaultWorkflowDenyWindow = 24 * time.Hour

// Canonical violation codes produced by EvaluateWorkflowGuardDetailed and stored in workflow_audit_logs.
const (
	ViolationNone                 = ""
	ViolationInvalidEscalate      = "invalid_escalate_target"
	ViolationEscalationForbidden  = "escalation_forbidden"
	ViolationFinalReportForbidden = "final_report_forbidden"
	ViolationTransitionDenied     = "transition_denied"
	ViolationMissingRequiredGates = "missing_required_gates"
	ViolationUnresolvedTargetMode = "unresolved_target_mode"
	ViolationSenderModeRequired   = "sender_mode_required"
	ViolationPolicyError          = "policy_error"
)

// Canonical workflow policy source identifiers.
const (
	WorkflowSourceNone = "none"
	WorkflowSourceYAML = "yaml"
	WorkflowSourceDB   = "db"
)

// Canonical built-in workflow preset identifiers.
const (
	WorkflowPresetOff           = "off"
	WorkflowPresetStandard4Mode = "standard-4mode"
	WorkflowPresetStrict4Mode   = "strict-4mode"
	WorkflowPresetCustom        = "custom"
)

// Canonical mode semantics source identifiers.
const (
	SemanticsSourceNone = "none"
	SemanticsSourceYAML = "yaml"
	SemanticsSourceDB   = "db"
)

// Canonical built-in mode semantics preset identifiers.
const (
	SemanticsPresetOff           = "off"
	SemanticsPresetStandard4Mode = "standard-4mode"
	SemanticsPresetCustom        = "custom"
)

// Sentinel errors returned by handoff validation, storage, and coordinator operations.
var (
	ErrNotFound          = errors.New("handoff item not found")
	ErrInvalidItem       = errors.New("invalid handoff item")
	ErrInvalidTransition = errors.New("invalid handoff status transition")
	ErrInvalidSessionID  = errors.New("invalid session ID")
	ErrParentNotActive   = errors.New("parent handoff is not in progress")
	ErrBoardWriteFailed  = errors.New("append to handoff board failed")
	ErrWatchTimeout      = errors.New("handoff watch timed out")
	ErrWorkflowViolation = errors.New("workflow guard violation")
)

// HandoffNode identifies the sender or receiver of a handoff ticket.
type HandoffNode struct {
	Mode      string `json:"mode,omitempty"`
	SessionID string `json:"session_id,omitempty"`
}

// StatusTransition records a single lifecycle state change in a ticket's audit timeline.
type StatusTransition struct {
	From      HandoffStatus `json:"from,omitempty"`
	To        HandoffStatus `json:"to"`
	Actor     string        `json:"actor"`
	Note      string        `json:"note,omitempty"`
	Timestamp time.Time     `json:"timestamp"`
}

// HandoffDetails holds structured, type-specific payload fields for a handoff ticket.
type HandoffDetails struct {
	// task
	Goal               string   `json:"goal,omitempty"`
	AcceptanceCriteria []string `json:"acceptance_criteria,omitempty"`
	OutOfScope         []string `json:"out_of_scope,omitempty"`
	// verify
	ChangesSummary    string   `json:"changes_summary,omitempty"`
	TestCommands      []string `json:"test_commands,omitempty"`
	VerificationFocus []string `json:"verification_focus,omitempty"`
	// fix
	DefectID   string   `json:"defect_id,omitempty"`
	Severity   string   `json:"severity,omitempty"` // critical|high|medium|low
	ReproSteps []string `json:"repro_steps,omitempty"`
	Expected   string   `json:"expected,omitempty"`
	Actual     string   `json:"actual,omitempty"`
	// review
	Questions []string `json:"questions,omitempty"`
	Options   []string `json:"options,omitempty"`
	// escalation
	Escalation bool `json:"escalation,omitempty"` // true when --escalate blocker/tradeoff report to human
}

// HandoffResolution records the final outcome and artifacts when a ticket is resolved.
type HandoffResolution struct {
	Outcome               string    `json:"outcome"` // completed|answered|fixed|verified_pass|verified_fail|blocked
	Summary               string    `json:"summary"`
	Artifacts             []string  `json:"artifacts,omitempty"`
	NextRecommendedAction string    `json:"next_recommended_action,omitempty"`
	ResolvedBy            string    `json:"resolved_by,omitempty"`
	ResolvedAt            time.Time `json:"resolved_at"`
}

// HandoffItem is the canonical ticket persisted in the handoff store.
type HandoffItem struct {
	ID             string             `json:"id"`
	RootID         string             `json:"root_id"`
	ParentID       string             `json:"parent_id,omitempty"`
	WaitingForID   string             `json:"waiting_for_id,omitempty"`
	BoardPath      string             `json:"board_path"`
	Type           HandoffType        `json:"type"`
	From           HandoffNode        `json:"from"`
	To             HandoffNode        `json:"to"`
	Summary        string             `json:"summary"`
	Details        *HandoffDetails    `json:"details,omitempty"`
	References     []string           `json:"references,omitempty"`
	Targets        []string           `json:"targets,omitempty"`
	Payload        string             `json:"payload,omitempty"`
	Status         HandoffStatus      `json:"status"`
	Resolution     *HandoffResolution `json:"resolution,omitempty"`
	ApproveComment string             `json:"approve_comment,omitempty"`
	RejectReason   string             `json:"reject_reason,omitempty"`
	History        []StatusTransition `json:"history,omitempty"`
	CreatedAt      time.Time          `json:"created_at"`
	UpdatedAt      time.Time          `json:"updated_at"`
}

// ListFilter narrows results returned by Store.List and Coordinator.List.
type ListFilter struct {
	Status      HandoffStatus
	RootID      string
	ParentID    string
	ToMode      string
	ToSessionID string
	OnlyActive  bool // v3: pending_approval | sent (plus legacy non-terminal aliases for read compatibility)
}

// SendRequest is the input DTO for Coordinator.Send.
// ThreadID takes precedence when both ThreadID and ParentID are set;
// referencing a non-existent ThreadID or ParentID returns ErrNotFound.
type SendRequest struct {
	ThreadID   string // Target thread root_id (preferred in v3 container model)
	ParentID   string // Legacy alias: resolved to its thread's root_id when ThreadID is empty
	Type       HandoffType
	From       HandoffNode
	To         HandoffNode
	Summary    string
	Details    *HandoffDetails
	References []string
	Targets    []string
	Payload    string
	Actor      string
	Escalate   bool // true when sending a blocker/tradeoff escalation to human
}

// AskRequest is the input DTO for Coordinator.Ask.
type AskRequest struct {
	ParentID   string
	From       HandoffNode
	To         HandoffNode
	Summary    string
	Questions  []string
	Options    []string
	References []string
	Actor      string
}

// ResolveRequest is the input DTO for Coordinator.Resolve.
type ResolveRequest struct {
	TicketID              string
	Outcome               string
	Summary               string
	Artifacts             []string
	NextRecommendedAction string
	Actor                 string
}

// ReplyRequest is the input DTO for Coordinator.Reply.
type ReplyRequest struct {
	ResolveRequest
	ForwardTo      *HandoffNode
	ForwardType    HandoffType
	ForwardTargets []string
	ForwardDetails *HandoffDetails
}

// ApproveResult describes the outcome of Coordinator.Approve.
type ApproveResult struct {
	Item        HandoffItem
	SessionID   string
	InboxPath   string
	ScopeLocked bool
	Buffered    bool   // true when queued for offline mode buffering
	Pushed      bool   // true when wakeup prompt was pushed to target session PTY socket
	PushReason  string // optional reason when Pushed is false (e.g. "human_ack_only", "session_paused")
}

// RejectResult describes the outcome of Coordinator.Reject including sender wakeup push status.
type RejectResult struct {
	Item      HandoffItem
	SessionID string // resolved sender session ID (if any)
	Pushed    bool   // true when rejection wakeup prompt was pushed to sender session PTY socket
}

// AskResult describes the atomic outcome of Coordinator.Ask.
type AskResult struct {
	Parent HandoffItem
	Child  HandoffItem
}

// ReplyResult describes the outcome of Coordinator.Resolve or Coordinator.Reply.
type ReplyResult struct {
	Resolved    HandoffItem
	WokenParent *HandoffItem
	Forwarded   *HandoffItem
}

// WatchOptions configures Watcher.Watch behavior.
type WatchOptions struct {
	SessionID    string
	Mode         string
	Timeout      time.Duration
	PollInterval time.Duration // 0 uses default (300ms)
}

// BoardEntry represents a single append-only log entry written to a shared handoff board.
type BoardEntry struct {
	Ticket     HandoffItem
	EventLabel string
	Note       string
	Timestamp  time.Time
}

// AutoApproveRule matches tickets eligible for opt-in automatic approval.
type AutoApproveRule struct {
	From string      `yaml:"from,omitempty" json:"from,omitempty"`
	To   string      `yaml:"to,omitempty" json:"to,omitempty"`
	Type HandoffType `yaml:"type,omitempty" json:"type,omitempty"`
}

// TrustPolicy configures manual vs opt-in auto-approval behavior for Coordinator.
type TrustPolicy struct {
	DefaultApproval          string            `yaml:"default_approval,omitempty" json:"default_approval,omitempty"` // "manual" (default) | "auto"
	AutoApproveRules         []AutoApproveRule `yaml:"auto_approve_rules,omitempty" json:"auto_approve_rules,omitempty"`
	RequireManualIfScopeLock bool              `yaml:"require_manual_if_scope_lock,omitempty" json:"require_manual_if_scope_lock,omitempty"`
	MaxAutoHops              int               `yaml:"max_auto_hops,omitempty" json:"max_auto_hops,omitempty"` // 0 -> DefaultMaxAutoHops
	TemplateDir              string            `yaml:"template_dir,omitempty" json:"template_dir,omitempty"`   // Optional user template directory override
}

// TrustOverride stores workspace-scoped runtime overrides for handoff TrustPolicy
// persisted under <workspace>/.guard/trust-override.json.
type TrustOverride struct {
	StrictHITL               bool              `json:"strict_hitl"`
	DefaultApproval          string            `json:"default_approval,omitempty"` // "" | "manual" | "auto"
	AutoApproveRules         []AutoApproveRule `json:"auto_approve_rules"`
	RequireManualIfScopeLock *bool             `json:"require_manual_if_scope_lock,omitempty"`
	MaxAutoHops              int               `json:"max_auto_hops,omitempty"` // 0 -> DefaultMaxAutoHops
	UpdatedAt                time.Time         `json:"updated_at"`
	UpdatedBy                string            `json:"updated_by,omitempty"`
}

// WorkflowTransitionRule defines an allowed outgoing transition for a sender mode.
type WorkflowTransitionRule struct {
	From  string   `yaml:"from" json:"from"`
	To    []string `yaml:"to" json:"to"`
	Types []string `yaml:"types,omitempty" json:"types,omitempty"`
	Hint  string   `yaml:"hint,omitempty" json:"hint,omitempty"`
}

// WorkflowGateRule defines a mandatory prior milestone required in the thread
// before a non-escalation final report (--to human) can be sent.
type WorkflowGateRule struct {
	Name               string   `yaml:"name" json:"name"`
	From               string   `yaml:"from" json:"from"`
	To                 string   `yaml:"to,omitempty" json:"to,omitempty"`
	Types              []string `yaml:"types,omitempty" json:"types,omitempty"`
	WhenParticipated   []string `yaml:"when_participated,omitempty" json:"when_participated,omitempty"`
	InvalidatedByTypes []string `yaml:"invalidated_by_types,omitempty" json:"invalidated_by_types,omitempty"` // nil -> default ["fix", "task"]; empty slice -> no invalidation
	Hint               string   `yaml:"hint,omitempty" json:"hint,omitempty"`
}

// WorkflowFinalReportPolicy controls --to human completion permissions and mandatory gates.
type WorkflowFinalReportPolicy struct {
	AllowedFrom         []string           `yaml:"allowed_from,omitempty" json:"allowed_from,omitempty"`
	AllowEscalationFrom []string           `yaml:"allow_escalation_from,omitempty" json:"allow_escalation_from,omitempty"`
	RequiredGates       []WorkflowGateRule `yaml:"required_gates,omitempty" json:"required_gates,omitempty"`
}

// WorkflowPolicy defines the declarative lightweight workflow guard stored in SQLite or guard-policy.yaml.
type WorkflowPolicy struct {
	StrictTransitions  bool                      `yaml:"strict_transitions,omitempty" json:"strict_transitions,omitempty"`
	AllowedTransitions []WorkflowTransitionRule  `yaml:"allowed_transitions,omitempty" json:"allowed_transitions,omitempty"`
	FinalReport        WorkflowFinalReportPolicy `yaml:"final_report,omitempty" json:"final_report,omitempty"`
}

// IsEmpty reports whether the workflow policy defines no transition or final-report constraints.
func (p WorkflowPolicy) IsEmpty() bool {
	return !p.StrictTransitions &&
		len(p.AllowedTransitions) == 0 &&
		len(p.FinalReport.AllowedFrom) == 0 &&
		len(p.FinalReport.AllowEscalationFrom) == 0 &&
		len(p.FinalReport.RequiredGates) == 0
}

// WorkflowPresetInfo describes a built-in selectable workflow preset.
type WorkflowPresetInfo struct {
	ID          string         `json:"id"`
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Policy      WorkflowPolicy `json:"policy"`
}

// WorkflowConfigRecord is the active persisted workflow configuration in SQLite.
type WorkflowConfigRecord struct {
	PresetID  string         `json:"preset_id"`
	Version   int            `json:"version"`
	Policy    WorkflowPolicy `json:"policy"`
	UpdatedBy string         `json:"updated_by"`
	Note      string         `json:"note,omitempty"`
	UpdatedAt time.Time      `json:"updated_at"`
}

// WorkflowRevision is an immutable historical version stored in workflow_revisions.
type WorkflowRevision struct {
	Version   int            `json:"version"`
	PresetID  string         `json:"preset_id"`
	Policy    WorkflowPolicy `json:"policy"`
	Actor     string         `json:"actor"`
	Note      string         `json:"note,omitempty"`
	CreatedAt time.Time      `json:"created_at"`
}

// WorkflowAuditEntry records a single Workflow Guard enforcement or escalation event.
type WorkflowAuditEntry struct {
	ID            int64     `json:"id"`
	ThreadID      string    `json:"thread_id,omitempty"`
	FromMode      string    `json:"from_mode"`
	ToMode        string    `json:"to_mode"`
	HandoffType   string    `json:"handoff_type"`
	Escalate      bool      `json:"escalate"`
	Decision      string    `json:"decision"` // "allow" | "deny"
	ViolationCode string    `json:"violation_code,omitempty"`
	Reason        string    `json:"reason,omitempty"`
	PolicyVersion int       `json:"policy_version"`
	PolicySource  string    `json:"policy_source"` // "db" | "yaml" | "none"
	CreatedAt     time.Time `json:"created_at"`
}

// EffectiveWorkflowPolicy captures the resolved active policy along with provenance and YAML drift state.
type EffectiveWorkflowPolicy struct {
	Source    string         `json:"source"` // "db" | "yaml" | "none"
	Version   int            `json:"version"`
	PresetID  string         `json:"preset_id,omitempty"`
	Policy    WorkflowPolicy `json:"policy"`
	YAMLDrift bool           `json:"yaml_drift"`
	UpdatedBy string         `json:"updated_by,omitempty"`
	Note      string         `json:"note,omitempty"`
	UpdatedAt *time.Time     `json:"updated_at,omitempty"`
}

// GateEvaluationStatus reports the deterministic state of one required gate on a thread.
type GateEvaluationStatus struct {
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

// WorkflowEvalInput encapsulates normalized inputs for pure Workflow Guard evaluation.
type WorkflowEvalInput struct {
	FromMode    string
	ToMode      string
	Type        HandoffType
	ThreadID    string
	Escalate    bool
	Actor       string
	ThreadItems []HandoffItem
}

// WorkflowEvalResult is the structured result produced by EvaluateWorkflowGuardDetailed
// (consumed by Coordinator.Send, CLI workflow check, and Web simulator).
type WorkflowEvalResult struct {
	Allowed         bool                   `json:"allowed"`
	ViolationCode   string                 `json:"violation_code,omitempty"`
	Reason          string                 `json:"reason,omitempty"`
	SuggestedRoutes []string               `json:"suggested_routes,omitempty"`
	Gates           []GateEvaluationStatus `json:"gates,omitempty"`
}

// WorkflowPromptContext carries compact recipient-scoped workflow guidance for Envelope/Wakeup templates.
// Designed to coexist alongside AG-16 ModeSemantics in template data.
type WorkflowPromptContext struct {
	Enabled          bool
	Version          int
	Source           string
	PresetID         string
	RecipientMode    string
	AllowedNext      []string
	CanFinalReport   bool
	FinalReportModes []string
	CanEscalate      bool
	RequiredGates    []string
	Hints            []string
	SummaryLine      string
}

// ModeRoutingGuidance describes a conditional "when -> to (type)" handoff guideline.
type ModeRoutingGuidance struct {
	When string `yaml:"when" json:"when"`
	To   string `yaml:"to" json:"to"`
	Type string `yaml:"type,omitempty" json:"type,omitempty"`
}

// ModeSemanticSpec defines the structured semantic identity and routing criteria of a single mode.
type ModeSemanticSpec struct {
	Title               string                `yaml:"title,omitempty" json:"title,omitempty"`
	Role                string                `yaml:"role" json:"role"`
	Responsibilities    []string              `yaml:"responsibilities,omitempty" json:"responsibilities,omitempty"`
	ExitCriteria        []string              `yaml:"exit_criteria,omitempty" json:"exit_criteria,omitempty"`
	RoutingRules        []ModeRoutingGuidance `yaml:"routing_rules,omitempty" json:"routing_rules,omitempty"`
	EscalateToHumanWhen []string              `yaml:"escalate_to_human_when,omitempty" json:"escalate_to_human_when,omitempty"`
}

// ModeSemanticsPolicy maps normalized lowercase mode names (including custom modes) to their semantic specs.
type ModeSemanticsPolicy struct {
	Modes map[string]ModeSemanticSpec `yaml:"modes,omitempty" json:"modes,omitempty"`
}

// IsEmpty reports whether no mode semantic definitions are configured.
func (p ModeSemanticsPolicy) IsEmpty() bool {
	return len(p.Modes) == 0
}

// ModeSemanticsPresetInfo describes a built-in selectable mode semantics preset.
type ModeSemanticsPresetInfo struct {
	ID          string              `json:"id"`
	Name        string              `json:"name"`
	Description string              `json:"description"`
	Policy      ModeSemanticsPolicy `json:"policy"`
}

// ModeSemanticsConfigRecord is the active persisted mode semantics configuration in SQLite.
type ModeSemanticsConfigRecord struct {
	PresetID  string              `json:"preset_id"`
	Version   int                 `json:"version"`
	Policy    ModeSemanticsPolicy `json:"policy"`
	UpdatedBy string              `json:"updated_by"`
	Note      string              `json:"note,omitempty"`
	UpdatedAt time.Time           `json:"updated_at"`
}

// ModeSemanticsRevision is an immutable historical version stored in mode_semantics_revisions.
type ModeSemanticsRevision struct {
	Version   int                 `json:"version"`
	PresetID  string              `json:"preset_id"`
	Policy    ModeSemanticsPolicy `json:"policy"`
	Actor     string              `json:"actor"`
	Note      string              `json:"note,omitempty"`
	CreatedAt time.Time           `json:"created_at"`
}

// EffectiveModeSemantics captures the resolved active mode semantics along with provenance and YAML drift state.
type EffectiveModeSemantics struct {
	Source    string              `json:"source"` // "db" | "yaml" | "none"
	Version   int                 `json:"version"`
	PresetID  string              `json:"preset_id,omitempty"`
	Policy    ModeSemanticsPolicy `json:"policy"`
	YAMLDrift bool                `json:"yaml_drift"`
	UpdatedBy string              `json:"updated_by,omitempty"`
	Note      string              `json:"note,omitempty"`
	UpdatedAt *time.Time          `json:"updated_at,omitempty"`
}

// SemanticsWorkflowConflict reports a semantic routing rule that is blocked by the active Workflow Guard.
type SemanticsWorkflowConflict struct {
	FromMode      string `json:"from_mode"`
	ToMode        string `json:"to_mode"`
	HandoffType   string `json:"handoff_type"`
	When          string `json:"when"`
	ViolationCode string `json:"violation_code"`
	Reason        string `json:"reason"`
}

// PeerModeSummary provides a 1-line role summary of another workspace mode (including custom modes).
type PeerModeSummary struct {
	Mode  string `json:"mode"`
	Title string `json:"title,omitempty"`
	Role  string `json:"role"`
}

// ModeSemanticsPromptContext carries recipient-scoped semantic context injected into Envelope/Wakeup templates.
type ModeSemanticsPromptContext struct {
	Enabled       bool
	Version       int
	Source        string
	PresetID      string
	RecipientMode string
	CurrentSpec   *ModeSemanticSpec
	PeerModes     []PeerModeSummary
	SummaryLine   string
}

// ModeSemanticsPreview returns the exact rendered Envelope XML block and Wakeup summary for a mode.
type ModeSemanticsPreview struct {
	Mode          string                     `json:"mode"`
	Enabled       bool                       `json:"enabled"`
	Source        string                     `json:"source"`
	Version       int                        `json:"version"`
	PresetID      string                     `json:"preset_id,omitempty"`
	EnvelopeBlock string                     `json:"envelope_block"`
	WakeupSummary string                     `json:"wakeup_summary"`
	PromptContext ModeSemanticsPromptContext `json:"-"`
}

// EnvelopeTemplateData is the canonical read-only context passed to envelope templates.
type EnvelopeTemplateData struct {
	Item           HandoffItem
	RootID         string
	ScopeLocked    bool
	AutoApproved   bool
	AvailableModes []string
	ToMode         string
	FromLabel      string
	ToLabel        string
	BoardRef       string
	DetailLines    []string
	Workflow       WorkflowPromptContext
	Semantics      ModeSemanticsPromptContext
}

// WakeupTemplateData is the canonical read-only context passed to PTY wakeup prompt templates.
type WakeupTemplateData struct {
	Item           HandoffItem
	RootID         string
	ScopeLocked    bool
	AutoApproved   bool
	AvailableModes []string
	FromMode       string // normalized lowercase mode (e.g. "dev")
	ToMode         string // normalized lowercase mode (e.g. "review")
	FromLabel      string // e.g. "DEV(0413fbff)"
	ToLabel        string // e.g. "REVIEW(a1b2c3d4)"
	BoardRef       string // "@.guard/board/<root-id>.md" when BoardPath is set
	Workflow       WorkflowPromptContext
	Semantics      ModeSemanticsPromptContext
}

// TemplateResolution describes which template source was selected for a given kind and item.
type TemplateResolution struct {
	Kind       string // "wakeup" | "envelope" | "board"
	Path       string // filesystem path, or embedded template name when Embedded is true
	Pattern    string // matched filename (e.g. "wakeup.dev_to_review.md.tmpl")
	Embedded   bool   // true when built-in embedded fallback was selected
	Candidates []string
}

// BoardTemplateData is the canonical read-only context passed to board entry templates.
type BoardTemplateData struct {
	Item        HandoffItem
	EventLabel  string
	FromLabel   string
	ToLabel     string
	Note        string
	Timestamp   time.Time
	DetailLines []string
}

// TemplateIssue describes a parse or execution error detected during template validation.
type TemplateIssue struct {
	Path    string
	Message string
}
