package session

import "time"

// MaxEvents is the maximum number of recent tool-call events retained per session.
const MaxEvents = 50

// ActivityState represents the live execution state of an agent session.
type ActivityState string

const (
	// ActivityIdle indicates the agent session is waiting for input or between turns.
	ActivityIdle ActivityState = "idle"
	// ActivityWorking indicates the agent session is actively executing a turn or tool call.
	ActivityWorking ActivityState = "working"
)

// Event records a single guardrail evaluation result for a tool invocation.
type Event struct {
	Timestamp  time.Time `json:"timestamp"`
	ToolCallID string    `json:"toolCallId,omitempty"`
	Decision   string    `json:"decision"` // "allow" or "deny"
	Tool       string    `json:"tool"`
	Target     string    `json:"target"`
	RuleName   string    `json:"ruleName,omitempty"`
	Reason     string    `json:"reason,omitempty"`
}

// Session represents the persisted state of an active agent session stored under ~/.guard/sessions/<id>.json.
type Session struct {
	ID                  string        `json:"id"`
	Mode                string        `json:"mode"` // DEV, TEST, PLAN, ALL
	PID                 int           `json:"pid"`
	Workspace           string        `json:"workspace"`
	ControlSocketPath   string        `json:"controlSocketPath,omitempty"` // PTY push Unix domain socket (~/.guard/sessions/<id>.sock)
	ActivityState       ActivityState `json:"activityState,omitempty"`
	CurrentTool         string        `json:"currentTool,omitempty"`
	LastActivityAt      time.Time     `json:"lastActivityAt,omitzero"`
	AllowedWritePaths   []string      `json:"allowedWritePaths,omitempty"`
	ManualScopeLock     bool          `json:"manualScopeLock,omitempty"`
	Paused              bool          `json:"paused,omitempty"`
	PauseReason         string        `json:"pauseReason,omitempty"`
	PausedAt            time.Time     `json:"pausedAt,omitzero"`
	ActiveHandoffID     string        `json:"activeHandoffId,omitempty"`
	DeliveredHandoffIDs []string      `json:"deliveredHandoffIds,omitempty"`
	CreatedAt           time.Time     `json:"createdAt"`
	UpdatedAt           time.Time     `json:"updatedAt"`
	ViolationCount      int           `json:"violationCount"`
	Events              []Event       `json:"events"`
}
