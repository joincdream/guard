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
	ModePlan = "plan"
	ModeDev  = "dev"
	ModeTest = "test"
	ModeAll  = "all"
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
	ID           string             `json:"id"`
	RootID       string             `json:"root_id"`
	ParentID     string             `json:"parent_id,omitempty"`
	WaitingForID string             `json:"waiting_for_id,omitempty"`
	BoardPath    string             `json:"board_path"`
	Type         HandoffType        `json:"type"`
	From         HandoffNode        `json:"from"`
	To           HandoffNode        `json:"to"`
	Summary      string             `json:"summary"`
	Details      *HandoffDetails    `json:"details,omitempty"`
	References   []string           `json:"references,omitempty"`
	Targets      []string           `json:"targets,omitempty"`
	Payload      string             `json:"payload,omitempty"`
	Status         HandoffStatus      `json:"status"`
	Resolution     *HandoffResolution `json:"resolution,omitempty"`
	ApproveComment string             `json:"approve_comment,omitempty"`
	RejectReason   string             `json:"reject_reason,omitempty"`
	History        []StatusTransition `json:"history,omitempty"`
	CreatedAt    time.Time          `json:"created_at"`
	UpdatedAt    time.Time          `json:"updated_at"`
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
	Buffered    bool // true when queued for offline mode buffering
	Pushed      bool // true when wakeup prompt was pushed to target session PTY socket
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
	From string      `yaml:"from,omitempty"`
	To   string      `yaml:"to,omitempty"`
	Type HandoffType `yaml:"type,omitempty"`
}

// TrustPolicy configures manual vs opt-in auto-approval behavior for Coordinator.
type TrustPolicy struct {
	DefaultApproval          string            `yaml:"default_approval,omitempty"` // "manual" (default) | "auto"
	AutoApproveRules         []AutoApproveRule `yaml:"auto_approve_rules,omitempty"`
	RequireManualIfScopeLock bool              `yaml:"require_manual_if_scope_lock,omitempty"`
	TemplateDir              string            `yaml:"template_dir,omitempty"` // Optional user template directory override
}

// EnvelopeTemplateData is the canonical read-only context passed to envelope templates.
type EnvelopeTemplateData struct {
	Item        HandoffItem
	RootID      string
	ScopeLocked bool
	FromLabel   string
	ToLabel     string
	BoardRef    string
	DetailLines []string
}

// WakeupTemplateData is the canonical read-only context passed to PTY wakeup prompt templates.
type WakeupTemplateData struct {
	Item        HandoffItem
	RootID      string
	ScopeLocked bool
	FromMode    string // normalized lowercase mode (e.g. "dev")
	ToMode      string // normalized lowercase mode (e.g. "review")
	FromLabel   string // e.g. "DEV(0413fbff)"
	ToLabel     string // e.g. "REVIEW(a1b2c3d4)"
	BoardRef    string // "@.guard/board/<root-id>.md" when BoardPath is set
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
