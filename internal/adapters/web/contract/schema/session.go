package schema

import (
	"errors"
	"strings"
	"time"
)

// SessionState represents the derived HOTL attention state of an agent session.
type SessionState string

const (
	// SessionStatePaused indicates the session is explicitly paused by an operator.
	SessionStatePaused SessionState = "PAUSED"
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
	ManualScopeLock   bool                 `json:"manual_scope_lock,omitempty"`
	Paused            bool                 `json:"paused,omitempty"`
	PauseReason       string               `json:"pause_reason,omitempty"`
	PausedAt          *time.Time           `json:"paused_at,omitempty"`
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

// UpdateSessionModeRequest updates the guardrail mode of an active session.
type UpdateSessionModeRequest struct {
	Mode string `json:"mode"`
}

// Validate checks that the mode field is non-empty.
func (r UpdateSessionModeRequest) Validate() error {
	if strings.TrimSpace(r.Mode) == "" {
		return errors.New("mode is required")
	}
	return nil
}

// UpdateSessionScopeRequest updates or clears the manual Scope Lock write paths of an active session.
type UpdateSessionScopeRequest struct {
	AllowedWritePaths []string `json:"allowed_write_paths"`
}

// Validate checks that scope paths do not traverse outside the workspace and stay within bounds.
func (r UpdateSessionScopeRequest) Validate() error {
	if len(r.AllowedWritePaths) > 100 {
		return errors.New("allowed_write_paths must contain at most 100 entries")
	}
	for _, raw := range r.AllowedWritePaths {
		p := strings.TrimSpace(raw)
		if p == "" {
			continue
		}
		if len([]rune(p)) > 500 {
			return errors.New("scope path must be at most 500 characters")
		}
		norm := strings.ReplaceAll(p, "\\", "/")
		if strings.HasPrefix(norm, "/") {
			return errors.New("scope path must be workspace-relative")
		}
		for _, seg := range strings.Split(norm, "/") {
			if seg == ".." {
				return errors.New("scope path must not contain '..'")
			}
		}
	}
	return nil
}

// PauseSessionRequest pauses an active session with an optional operator reason.
type PauseSessionRequest struct {
	Reason string `json:"reason,omitempty"`
}

// Validate checks the pause reason length.
func (r PauseSessionRequest) Validate() error {
	if len([]rune(strings.TrimSpace(r.Reason))) > 300 {
		return errors.New("reason must be at most 300 characters")
	}
	return nil
}

// ResumeSessionRequest resumes a paused session, optionally pushing a resume prompt to PTY.
type ResumeSessionRequest struct {
	Notify bool `json:"notify,omitempty"`
}

// ResumeSessionResponse returns the resumed session view and optional PTY push outcome.
type ResumeSessionResponse struct {
	Session    SessionView `json:"session"`
	Pushed     bool        `json:"pushed"`
	PushReason string      `json:"push_reason,omitempty"`
}

// SessionOutputResponse returns the latest sanitized PTY terminal output lines for an active session.
type SessionOutputResponse struct {
	SessionID string     `json:"session_id"`
	Available bool       `json:"available"`
	Reason    string     `json:"reason,omitempty"`
	Lines     []string   `json:"lines"`
	UpdatedAt *time.Time `json:"updated_at,omitempty"`
	CanPrompt bool       `json:"can_prompt"`
}

// SendSessionPromptRequest sends an operator quick prompt to an active session's PTY control socket.
type SendSessionPromptRequest struct {
	Text string `json:"text"`
}

// Validate checks that the prompt text is non-empty and within length limits.
func (r SendSessionPromptRequest) Validate() error {
	trimmed := strings.TrimSpace(r.Text)
	if trimmed == "" {
		return errors.New("text is required")
	}
	if len([]rune(trimmed)) > 2000 {
		return errors.New("text must be at most 2000 characters")
	}
	return nil
}

// SendSessionPromptResponse reports the PTY push outcome of an operator quick prompt.
type SendSessionPromptResponse struct {
	SessionID  string `json:"session_id"`
	Pushed     bool   `json:"pushed"`
	PushReason string `json:"push_reason,omitempty"`
}
