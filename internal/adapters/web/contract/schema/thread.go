package schema

import (
	"errors"
	"strings"
	"time"
)

// NodeRef identifies the sender or receiver mode/session of a handoff message.
type NodeRef struct {
	Mode      string `json:"mode,omitempty"`
	SessionID string `json:"session_id,omitempty"`
}

// StatusTransition records a single lifecycle transition in a message history.
type StatusTransition struct {
	From      string    `json:"from,omitempty"`
	To        string    `json:"to"`
	Actor     string    `json:"actor"`
	Note      string    `json:"note,omitempty"`
	Timestamp time.Time `json:"timestamp"`
}

// MessageDetails holds structured, type-specific fields attached to a message.
type MessageDetails struct {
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
	Severity   string   `json:"severity,omitempty"`
	ReproSteps []string `json:"repro_steps,omitempty"`
	Expected   string   `json:"expected,omitempty"`
	Actual     string   `json:"actual,omitempty"`
	// review
	Questions []string `json:"questions,omitempty"`
	Options   []string `json:"options,omitempty"`
	// escalation
	Escalation bool `json:"escalation,omitempty"`
}

// MessageResolution holds the outcome recorded when a message is resolved.
type MessageResolution struct {
	Outcome               string    `json:"outcome"`
	Summary               string    `json:"summary"`
	Artifacts             []string  `json:"artifacts,omitempty"`
	NextRecommendedAction string    `json:"next_recommended_action,omitempty"`
	ResolvedBy            string    `json:"resolved_by,omitempty"`
	ResolvedAt            time.Time `json:"resolved_at"`
}

// Message represents a single email-style handoff message inside a thread.
type Message struct {
	ID             string             `json:"id"`
	RootID         string             `json:"root_id"`
	ParentID       string             `json:"parent_id,omitempty"`
	WaitingForID   string             `json:"waiting_for_id,omitempty"`
	BoardPath      string             `json:"board_path"`
	Type           string             `json:"type"`
	From           NodeRef            `json:"from"`
	To             NodeRef            `json:"to"`
	Summary        string             `json:"summary"`
	Details        *MessageDetails    `json:"details,omitempty"`
	References     []string           `json:"references,omitempty"`
	Targets        []string           `json:"targets,omitempty"`
	Payload        string             `json:"payload,omitempty"`
	Status         string             `json:"status"`
	Resolution     *MessageResolution `json:"resolution,omitempty"`
	ApproveComment string             `json:"approve_comment,omitempty"`
	RejectReason   string             `json:"reject_reason,omitempty"`
	History        []StatusTransition `json:"history,omitempty"`
	CreatedAt      time.Time          `json:"created_at"`
	UpdatedAt      time.Time          `json:"updated_at"`
}

// OverviewResponse summarizes workspace sessions and mailbox counts for the dashboard header.
type OverviewResponse struct {
	WorkspaceRoot        string                 `json:"workspace_root"`
	ActiveSessions       int                    `json:"active_sessions"`
	BlockedSessions      int                    `json:"blocked_sessions"`
	PendingApprovalCount int                    `json:"pending_approval_count"`
	ActiveThreadsCount   int                    `json:"active_threads_count"` // Count of open threads in v3
	ClosedThreadsCount   int                    `json:"closed_threads_count"` // Count of closed threads in v3
	StatusCounts         map[string]int         `json:"status_counts"`
	Workflow             *WorkflowOverviewBadge `json:"workflow,omitempty"`
}

// ThreadFilter narrows the mailbox thread listing.
type ThreadFilter struct {
	Box       string // "open" | "pending_approval" | "closed" (default: "open"; legacy "active"/"all" accepted)
	Mode      string // Bidirectional mode match (From.Mode or To.Mode)
	ToMode    string // Legacy unidirectional receiver mode match (To.Mode)
	SessionID string
}

// PipelineStageState represents the visual execution state of one stage in a thread pipeline.
type PipelineStageState string

// Canonical pipeline stage visual states ordered by visual priority in the board.
const (
	PipelineStagePassed      PipelineStageState = "passed"
	PipelineStageRunning     PipelineStageState = "running"
	PipelineStagePaused      PipelineStageState = "paused"
	PipelineStageInvalidated PipelineStageState = "invalidated"
	PipelineStageBlocked     PipelineStageState = "blocked"
	PipelineStageIdle        PipelineStageState = "idle"
)

// AttentionLevel classifies whether a thread requires operator intervention.
type AttentionLevel string

// Canonical operator attention levels for grouping threads on the Level 1 board.
const (
	AttentionNone    AttentionLevel = "none"
	AttentionWait    AttentionLevel = "wait"
	AttentionBlocked AttentionLevel = "blocked"
)

// GuardrailKind distinguishes deterministic engine-enforced guardrails from semantic/AI signals.
type GuardrailKind string

// Canonical guardrail track kinds shown in the Stage Inspector.
const (
	GuardrailDeterministic GuardrailKind = "deterministic"
	GuardrailSemantic      GuardrailKind = "semantic"
)

// GuardrailCheckStatus indicates whether a stage guardrail was applied, violated, pending, or unobserved.
type GuardrailCheckStatus string

// Canonical stage guardrail check evaluation statuses.
const (
	GuardrailCheckApplied    GuardrailCheckStatus = "applied"
	GuardrailCheckViolated   GuardrailCheckStatus = "violated"
	GuardrailCheckPending    GuardrailCheckStatus = "pending"
	GuardrailCheckUnobserved GuardrailCheckStatus = "unobserved"
)

// StageGuardrailCheck represents one deterministic or semantic guardrail applied in a pipeline stage.
type StageGuardrailCheck struct {
	Kind     GuardrailKind        `json:"kind"`
	Category string               `json:"category"`
	Label    string               `json:"label"`
	Status   GuardrailCheckStatus `json:"status"`
	Detail   string               `json:"detail,omitempty"`
	RuleName string               `json:"rule_name,omitempty"`
}

// StageArtifact represents the handoff context produced or received by a step.
type StageArtifact struct {
	Direction      string          `json:"direction,omitempty"` // "outgoing" | "incoming"
	MessageID      string          `json:"message_id"`
	FromMode       string          `json:"from_mode"`
	ToMode         string          `json:"to_mode"`
	HandoffType    string          `json:"handoff_type"`
	Status         string          `json:"status"`
	AttemptCount   int             `json:"attempt_count,omitempty"`
	Description    string          `json:"description"`
	DetailsSummary string          `json:"details_summary,omitempty"`
	Details        *MessageDetails `json:"details,omitempty"`
	Payload        string          `json:"payload,omitempty"`
	References     []string        `json:"references,omitempty"`
	Targets        []string        `json:"targets,omitempty"`
	ApproveComment string          `json:"approve_comment,omitempty"`
	RejectReason   string          `json:"reject_reason,omitempty"`
	ApprovalMode   string          `json:"approval_mode,omitempty"`
	BoardPath      string          `json:"board_path,omitempty"`
	CreatedAt      *time.Time      `json:"created_at,omitempty"`
}

// PipelineStageNode describes a single chronological step node along a thread's execution trail.
type PipelineStageNode struct {
	StepID           string                `json:"step_id,omitempty"`
	StepIndex        int                   `json:"step_index,omitempty"`
	Mode             string                `json:"mode"`
	State            PipelineStageState    `json:"state"`
	IsCurrent        bool                  `json:"is_current,omitempty"`
	HandoffType      string                `json:"handoff_type,omitempty"`
	SessionID        string                `json:"session_id,omitempty"`
	ActiveTool       string                `json:"active_tool,omitempty"`
	GateName         string                `json:"gate_name,omitempty"`
	GateInvalidated  bool                  `json:"gate_invalidated,omitempty"`
	DenyCount        int                   `json:"deny_count,omitempty"`
	LatestMessageID  string                `json:"latest_message_id,omitempty"`
	Reason           string                `json:"reason,omitempty"`
	Guardrails       []StageGuardrailCheck `json:"guardrails,omitempty"`
	Artifact         *StageArtifact        `json:"artifact,omitempty"`
	IncomingArtifact *StageArtifact        `json:"incoming_artifact,omitempty"`
	OutgoingArtifact *StageArtifact        `json:"outgoing_artifact,omitempty"`
}

// ThreadPipelineSummary aggregates execution trail step states and operator attention signals for a thread.
type ThreadPipelineSummary struct {
	AttentionLevel  AttentionLevel      `json:"attention_level"`
	AttentionReason string              `json:"attention_reason,omitempty"`
	HasEscalation   bool                `json:"has_escalation,omitempty"`
	TotalDenyCount  int                 `json:"total_deny_count,omitempty"`
	FocusStage      string              `json:"focus_stage,omitempty"`
	FocusStepID     string              `json:"focus_step_id,omitempty"`
	TotalSteps      int                 `json:"total_steps,omitempty"`
	Stages          []PipelineStageNode `json:"stages"`
}

// SensitiveBoundarySummary reports whether workspace uncommitted changes or targets touch sensitive contract/policy paths.
type SensitiveBoundarySummary struct {
	TouchedFilesCount int      `json:"touched_files_count"`
	BoundaryTags      []string `json:"boundary_tags,omitempty"`
	SensitivePaths    []string `json:"sensitive_paths,omitempty"`
}

// ThreadSummary represents one email thread grouped by RootID in the thread list.
type ThreadSummary struct {
	RootID             string                 `json:"root_id"`
	Subject            string                 `json:"subject"`
	ThreadStatus       string                 `json:"thread_status"` // "open" | "closed"
	ClosedBy           string                 `json:"closed_by,omitempty"`
	ClosedAt           *time.Time             `json:"closed_at,omitempty"`
	LatestMessageID    string                 `json:"latest_message_id"`
	LatestType         string                 `json:"latest_type"`
	LatestStatus       string                 `json:"latest_status"`
	LatestFrom         NodeRef                `json:"latest_from"`
	LatestTo           NodeRef                `json:"latest_to"`
	HasPendingApproval bool                   `json:"has_pending_approval"`
	HasWaitingResponse bool                   `json:"has_waiting_response"` // Deprecated: always false in v3 Fire-and-Forget model
	MessageCount       int                    `json:"message_count"`
	UpdatedAt          time.Time              `json:"updated_at"`
	Pipeline           *ThreadPipelineSummary `json:"pipeline,omitempty"`
}

// ThreadListResponse wraps a list of thread summaries.
type ThreadListResponse struct {
	Threads []ThreadSummary `json:"threads"`
}

// GitDiffFileStat describes per-file status and line-delta statistics for workspace changes.
type GitDiffFileStat struct {
	Path      string `json:"path"`
	OldPath   string `json:"old_path,omitempty"`
	Status    string `json:"status"` // "A" | "M" | "D" | "R" | "?"
	Additions int    `json:"additions"`
	Deletions int    `json:"deletions"`
	Binary    bool   `json:"binary,omitempty"`
}

// GitDiffStat summarizes uncommitted workspace changes for human approval review.
type GitDiffStat struct {
	Available bool              `json:"available"`
	Summary   string            `json:"summary,omitempty"`
	Files     []string          `json:"files,omitempty"`
	FileStats []GitDiffFileStat `json:"file_stats,omitempty"`
}

// ChangeAuditRiskTag classifies high-risk boundaries touched by a workspace change.
type ChangeAuditRiskTag string

// Canonical AG-13 change audit risk tags.
const (
	ChangeAuditRiskContract     ChangeAuditRiskTag = "contract"
	ChangeAuditRiskPolicy       ChangeAuditRiskTag = "policy"
	ChangeAuditRiskTokens       ChangeAuditRiskTag = "tokens"
	ChangeAuditRiskDependency   ChangeAuditRiskTag = "dependency"
	ChangeAuditRiskTestDeleted  ChangeAuditRiskTag = "test_deleted"
	ChangeAuditRiskMassDeletion ChangeAuditRiskTag = "mass_deletion"
)

// ChangeAuditGroup orders changed files by HITL/HOTL review risk priority.
type ChangeAuditGroup string

// Canonical AG-13 change audit file groups.
const (
	ChangeAuditGroupOutOfTargets ChangeAuditGroup = "out_of_targets"
	ChangeAuditGroupHighRisk     ChangeAuditGroup = "high_risk"
	ChangeAuditGroupInTargets    ChangeAuditGroup = "in_targets"
)

// ChangeAuditRole classifies the engineering role of a changed file.
type ChangeAuditRole string

// Canonical AG-13 change audit file roles.
const (
	ChangeAuditRoleProduction ChangeAuditRole = "production"
	ChangeAuditRoleTest       ChangeAuditRole = "test"
	ChangeAuditRoleDocs       ChangeAuditRole = "docs"
	ChangeAuditRoleConfig     ChangeAuditRole = "config"
)

// ChangeAuditFile represents a single changed file enriched with target-scope and risk-boundary audit metadata.
type ChangeAuditFile struct {
	Path      string               `json:"path"`
	OldPath   string               `json:"old_path,omitempty"`
	Status    string               `json:"status"` // "A" | "M" | "D" | "R" | "?"
	Additions int                  `json:"additions"`
	Deletions int                  `json:"deletions"`
	Binary    bool                 `json:"binary,omitempty"`
	InTargets bool                 `json:"in_targets"`
	Group     ChangeAuditGroup     `json:"group"`
	Role      ChangeAuditRole      `json:"role"`
	RiskTags  []ChangeAuditRiskTag `json:"risk_tags,omitempty"`
}

// VerificationEvidenceItem summarizes an observed or reported quality gate check for the thread.
type VerificationEvidenceItem struct {
	Category string `json:"category"` // "build" | "lint" | "contract" | "test" | "gate"
	Label    string `json:"label"`
	Command  string `json:"command,omitempty"`
	Status   string `json:"status"` // "passed" | "failed" | "observed"
	Source   string `json:"source"` // "session_log" | "handoff_report"
}

// ChangeAuditSummary aggregates deterministic Targets comparison, sensitive boundary risks, and verification evidence.
type ChangeAuditSummary struct {
	Available               bool                       `json:"available"`
	HasTargets              bool                       `json:"has_targets"`
	TargetPatterns          []string                   `json:"target_patterns,omitempty"`
	TotalFiles              int                        `json:"total_files"`
	InTargetsCount          int                        `json:"in_targets_count"`
	OutOfTargetsCount       int                        `json:"out_of_targets_count"`
	HighRiskCount           int                        `json:"high_risk_count"`
	TotalAdditions          int                        `json:"total_additions"`
	TotalDeletions          int                        `json:"total_deletions"`
	RiskTags                []ChangeAuditRiskTag       `json:"risk_tags,omitempty"`
	Files                   []ChangeAuditFile          `json:"files"`
	UnrelatedUntrackedCount int                        `json:"unrelated_untracked_count,omitempty"`
	UnrelatedUntrackedFiles []ChangeAuditFile          `json:"unrelated_untracked_files,omitempty"`
	VerificationEvidence    []VerificationEvidenceItem `json:"verification_evidence,omitempty"`
}

// GitFileDiffResponse returns an on-demand unified diff for a single workspace-confined file.
type GitFileDiffResponse struct {
	Path      string `json:"path"`
	BaseRef   string `json:"base_ref,omitempty"`
	Status    string `json:"status"` // "A" | "M" | "D" | "R" | "?" | "unchanged"
	Additions int    `json:"additions"`
	Deletions int    `json:"deletions"`
	Binary    bool   `json:"binary,omitempty"`
	Truncated bool   `json:"truncated,omitempty"`
	Diff      string `json:"diff"`
}

// ThreadDetailResponse returns all messages in a thread together with review context.
type ThreadDetailResponse struct {
	RootID            string                    `json:"root_id"`
	Subject           string                    `json:"subject"`
	ThreadStatus      string                    `json:"thread_status"` // "open" | "closed"
	ClosedBy          string                    `json:"closed_by,omitempty"`
	ClosedAt          *time.Time                `json:"closed_at,omitempty"`
	BoardPath         string                    `json:"board_path"`
	BoardMarkdown     string                    `json:"board_markdown"`
	GitDiffStat       GitDiffStat               `json:"git_diff_stat"`
	ChangeAudit       *ChangeAuditSummary       `json:"change_audit,omitempty"`
	SenderViolations  map[string]int            `json:"sender_violations"`
	WorkflowGates     *ThreadGateStatusResponse `json:"workflow_gates,omitempty"`
	Pipeline          *ThreadPipelineSummary    `json:"pipeline,omitempty"`
	SensitiveBoundary *SensitiveBoundarySummary `json:"sensitive_boundary,omitempty"`
	Messages          []Message                 `json:"messages"`
}

// ThreadStateResponse is returned when toggling a thread's open/closed state.
type ThreadStateResponse struct {
	RootID    string     `json:"root_id"`
	Status    string     `json:"status"` // "open" | "closed"
	ClosedBy  string     `json:"closed_by,omitempty"`
	ClosedAt  *time.Time `json:"closed_at,omitempty"`
	UpdatedAt time.Time  `json:"updated_at"`
}

// DeleteResponse is returned after deleting a thread or an individual message.
type DeleteResponse struct {
	DeletedID string `json:"deleted_id"`
	RootID    string `json:"root_id,omitempty"`
}

// SendMessageRequest is the payload for POST /api/messages.
// When both ThreadID and ParentID are provided, ThreadID takes precedence.
// A non-existent ThreadID or ParentID is rejected with ErrNotFound (HTTP 404).
type SendMessageRequest struct {
	ThreadID   string          `json:"thread_id,omitempty"`
	ParentID   string          `json:"parent_id,omitempty"`
	Type       string          `json:"type"`
	From       NodeRef         `json:"from"`
	To         NodeRef         `json:"to"`
	Summary    string          `json:"summary"`
	Details    *MessageDetails `json:"details,omitempty"`
	References []string        `json:"references,omitempty"`
	Targets    []string        `json:"targets,omitempty"`
	Payload    string          `json:"payload,omitempty"`
}

// Validate checks required fields on SendMessageRequest.
func (r SendMessageRequest) Validate() error {
	if strings.TrimSpace(r.Type) == "" {
		return errors.New("type is required")
	}
	if strings.TrimSpace(r.To.Mode) == "" && strings.TrimSpace(r.To.SessionID) == "" {
		return errors.New("to.mode or to.session_id is required")
	}
	if strings.TrimSpace(r.Summary) == "" {
		return errors.New("summary is required")
	}
	return nil
}

// AskMessageRequest is the payload for POST /api/messages/{id}/ask.
type AskMessageRequest struct {
	From       NodeRef  `json:"from"`
	To         NodeRef  `json:"to"`
	Summary    string   `json:"summary"`
	Questions  []string `json:"questions,omitempty"`
	Options    []string `json:"options,omitempty"`
	References []string `json:"references,omitempty"`
}

// Validate checks required fields on AskMessageRequest.
func (r AskMessageRequest) Validate() error {
	if strings.TrimSpace(r.To.Mode) == "" && strings.TrimSpace(r.To.SessionID) == "" {
		return errors.New("to.mode or to.session_id is required")
	}
	if strings.TrimSpace(r.Summary) == "" {
		return errors.New("summary is required")
	}
	return nil
}

// AskMessageResponse is the response for POST /api/messages/{id}/ask.
type AskMessageResponse struct {
	Parent Message `json:"parent"`
	Child  Message `json:"child"`
}

// ReplyMessageRequest is the payload for POST /api/messages/{id}/reply.
type ReplyMessageRequest struct {
	Outcome               string          `json:"outcome"`
	Summary               string          `json:"summary"`
	Artifacts             []string        `json:"artifacts,omitempty"`
	NextRecommendedAction string          `json:"next_recommended_action,omitempty"`
	ForwardTo             *NodeRef        `json:"forward_to,omitempty"`
	ForwardType           string          `json:"forward_type,omitempty"`
	ForwardTargets        []string        `json:"forward_targets,omitempty"`
	ForwardDetails        *MessageDetails `json:"forward_details,omitempty"`
}

// Validate checks required fields on ReplyMessageRequest.
func (r ReplyMessageRequest) Validate() error {
	if strings.TrimSpace(r.Summary) == "" {
		return errors.New("summary is required")
	}
	return nil
}

// ReplyMessageResponse is the response for POST /api/messages/{id}/reply.
type ReplyMessageResponse struct {
	Resolved    Message  `json:"resolved"`
	WokenParent *Message `json:"woken_parent,omitempty"`
	Forwarded   *Message `json:"forwarded,omitempty"`
}

// ResolveMessageRequest is the optional payload for POST /api/messages/{id}/resolve.
type ResolveMessageRequest struct {
	Outcome               string   `json:"outcome,omitempty"`
	Summary               string   `json:"summary,omitempty"`
	Artifacts             []string `json:"artifacts,omitempty"`
	NextRecommendedAction string   `json:"next_recommended_action,omitempty"`
}

// ResolveMessageResponse is the response for POST /api/messages/{id}/resolve.
type ResolveMessageResponse struct {
	Resolved    Message  `json:"resolved"`
	WokenParent *Message `json:"woken_parent,omitempty"`
}

// ApproveMessageRequest is the optional payload for POST /api/messages/{id}/approve.
type ApproveMessageRequest struct {
	Comment string `json:"comment,omitempty"`
}

// Validate checks optional comment constraints on ApproveMessageRequest.
func (r ApproveMessageRequest) Validate() error {
	if len([]rune(strings.TrimSpace(r.Comment))) > 2000 {
		return errors.New("comment must be at most 2000 characters")
	}
	return nil
}

// ApproveMessageResponse is the response for POST /api/messages/{id}/approve.
type ApproveMessageResponse struct {
	Message     Message `json:"message"`
	SessionID   string  `json:"session_id,omitempty"`
	ScopeLocked bool    `json:"scope_locked"`
	Buffered    bool    `json:"buffered"`
	Pushed      bool    `json:"pushed"`
	PushReason  string  `json:"push_reason,omitempty"`
}

// RejectMessageRequest is the payload for POST /api/messages/{id}/reject.
type RejectMessageRequest struct {
	Reason string `json:"reason"`
}

// Validate checks that a non-empty rejection reason is provided.
func (r RejectMessageRequest) Validate() error {
	if strings.TrimSpace(r.Reason) == "" {
		return errors.New("reason is required")
	}
	return nil
}

// RejectMessageResponse is the response for POST /api/messages/{id}/reject.
type RejectMessageResponse struct {
	Message    Message `json:"message"`
	SessionID  string  `json:"session_id,omitempty"`
	Pushed     bool    `json:"pushed"`
	PushReason string  `json:"push_reason,omitempty"`
}

// CancelMessageRequest is the payload for POST /api/messages/{id}/cancel.
type CancelMessageRequest struct {
	Reason string `json:"reason,omitempty"`
}
