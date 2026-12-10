package schema

import "time"

// SessionState represents the derived HOTL attention state of an agent session.
type SessionState string

const (
	// SessionStateWait indicates the session has a pending approval or waiting response.
	SessionStateWait SessionState = "WAIT"
	// SessionStateBlocked indicates the session recently hit consecutive policy denials.
	SessionStateBlocked SessionState = "BLOCKED"
	// SessionStateActive indicates the session is actively running without recent blocks.
	SessionStateActive SessionState = "ACTIVE"
	// SessionStateIdle indicates the session has had no recent events.
	SessionStateIdle SessionState = "IDLE"
)

// SessionEvent records a single guardrail allow/deny event on a session.
type SessionEvent struct {
	Timestamp  time.Time `json:"timestamp"`
	ToolCallID string    `json:"tool_call_id,omitempty"`
	Decision   string    `json:"decision"`
	Tool       string    `json:"tool"`
	Target     string    `json:"target"`
	RuleName   string    `json:"rule_name,omitempty"`
	Reason     string    `json:"reason,omitempty"`
}

// SessionActivityState represents the live hook-driven execution state of an agent session.
type SessionActivityState string

const (
	// ActivityStateWorking indicates the session is actively executing a turn or tool call.
	ActivityStateWorking SessionActivityState = "working"
	// ActivityStateIdle indicates the session is idle / waiting between turns.
	ActivityStateIdle SessionActivityState = "idle"
)

// SessionView describes an active agent session enriched with HOTL state and task summary.
type SessionView struct {
	ID                string               `json:"id"`
	Mode              string               `json:"mode"`
	State             SessionState         `json:"state"`
	ActivityState     SessionActivityState `json:"activity_state"`
	CurrentTool       string               `json:"current_tool,omitempty"`
	LastActivityAt    *time.Time           `json:"last_activity_at,omitempty"`
	PID               int                  `json:"pid"`
	Workspace         string               `json:"workspace"`
	ActiveHandoffID   string               `json:"active_handoff_id,omitempty"`
	ActiveRootID      string               `json:"active_root_id,omitempty"`
	ActiveTaskSummary string               `json:"active_task_summary,omitempty"`
	AllowedWritePaths []string             `json:"allowed_write_paths,omitempty"`
	ViolationCount    int                  `json:"violation_count"`
	CreatedAt         time.Time            `json:"created_at"`
	UpdatedAt         time.Time            `json:"updated_at"`
	Events            []SessionEvent       `json:"events"`
}

// SessionListResponse wraps the list of active sessions.
type SessionListResponse struct {
	Sessions []SessionView `json:"sessions"`
}

// PolicyRuleView describes a single guardrail rule active for a session mode.
type PolicyRuleView struct {
	Name            string   `json:"name"`
	Mode            string   `json:"mode"`
	Type            string   `json:"type"`
	Patterns        []string `json:"patterns,omitempty"`
	ExcludePatterns []string `json:"exclude_patterns,omitempty"`
	Message         string   `json:"message,omitempty"`
}

// SessionPolicyResponse returns the loaded guardrail policy and scope lock for a session.
type SessionPolicyResponse struct {
	SessionID         string           `json:"session_id"`
	Mode              string           `json:"mode"`
	PolicySource      string           `json:"policy_source"`
	Warnings          []string         `json:"warnings,omitempty"`
	AllowedWritePaths []string         `json:"allowed_write_paths,omitempty"`
	Rules             []PolicyRuleView `json:"rules"`
}

// WorkspacePoliciesResponse returns all loaded guardrail policy rules for the workspace.
type WorkspacePoliciesResponse struct {
	WorkspaceRoot string           `json:"workspace_root"`
	PolicySource  string           `json:"policy_source"`
	Warnings      []string         `json:"warnings,omitempty"`
	Rules         []PolicyRuleView `json:"rules"`
}

// ResetViolationsResponse confirms a session's violation counter was reset.
type ResetViolationsResponse struct {
	SessionID      string `json:"session_id"`
	ViolationCount int    `json:"violation_count"`
}
