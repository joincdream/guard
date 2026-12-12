package schema

import "time"

// SSEEventType identifies the event name emitted over GET /api/events.
type SSEEventType string

const (
	// SSEEventSnapshot is sent once immediately after a client connects.
	SSEEventSnapshot SSEEventType = "snapshot"
	// SSEEventHandoffsUpdated is sent when any handoff thread or message changes.
	SSEEventHandoffsUpdated SSEEventType = "handoffs_updated"
	// SSEEventApprovalRequired is sent when a new pending_approval message appears.
	SSEEventApprovalRequired SSEEventType = "approval_required"
	// SSEEventSessionsUpdated is sent when active sessions or their events change.
	SSEEventSessionsUpdated SSEEventType = "sessions_updated"
	// SSEEventSystemLog is sent when the backend emits a structured diagnostic log event.
	SSEEventSystemLog SSEEventType = "system_log"
	// SSEEventVaultsUpdated is sent when the registered/active vault summary list changes.
	SSEEventVaultsUpdated SSEEventType = "vaults_updated"
)

// AllSSEEventTypes returns the canonical list of SSE event types for Go <-> TS contract sync tests.
func AllSSEEventTypes() []SSEEventType {
	return []SSEEventType{
		SSEEventSnapshot,
		SSEEventHandoffsUpdated,
		SSEEventApprovalRequired,
		SSEEventSessionsUpdated,
		SSEEventSystemLog,
		SSEEventVaultsUpdated,
	}
}

// SSEEvent wraps a typed event name and its JSON-serializable payload.
type SSEEvent struct {
	Type SSEEventType `json:"type"`
	Data any          `json:"data"`
}

// SnapshotEventData is the payload for SSEEventSnapshot.
type SnapshotEventData struct {
	PendingApprovalCount int       `json:"pending_approval_count"`
	ActiveSessions       int       `json:"active_sessions"`
	Timestamp            time.Time `json:"timestamp"`
}

// HandoffsUpdatedEventData is the payload for SSEEventHandoffsUpdated.
type HandoffsUpdatedEventData struct {
	PendingApprovalCount int       `json:"pending_approval_count"`
	UpdatedRootIDs       []string  `json:"updated_root_ids"`
	Timestamp            time.Time `json:"timestamp"`
}

// ApprovalRequiredEventData is the payload for SSEEventApprovalRequired.
type ApprovalRequiredEventData struct {
	MessageID string    `json:"message_id"`
	RootID    string    `json:"root_id"`
	From      string    `json:"from"`
	To        string    `json:"to"`
	Type      string    `json:"type"`
	Summary   string    `json:"summary"`
	Timestamp time.Time `json:"timestamp"`
}

// SessionsUpdatedEventData is the payload for SSEEventSessionsUpdated.
type SessionsUpdatedEventData struct {
	ActiveSessions    int       `json:"active_sessions"`
	BlockedSessionIDs []string  `json:"blocked_session_ids"`
	WorkingSessionIDs []string  `json:"working_session_ids,omitempty"`
	Timestamp         time.Time `json:"timestamp"`
}

// SystemLogLevel identifies the severity of a backend-emitted SSE system log event.
type SystemLogLevel string

const (
	// SystemLogDebug represents a verbose diagnostic backend log event.
	SystemLogDebug SystemLogLevel = "debug"
	// SystemLogInfo represents an informational backend log event.
	SystemLogInfo SystemLogLevel = "info"
	// SystemLogWarning represents a non-fatal backend warning event.
	SystemLogWarning SystemLogLevel = "warning"
	// SystemLogError represents a backend error event.
	SystemLogError SystemLogLevel = "error"
)

// SystemLogCategory identifies the backend subsystem originating an SSE system log event.
type SystemLogCategory string

const (
	// SystemLogCategoryHandoff identifies events emitted by the handoff subsystem.
	SystemLogCategoryHandoff SystemLogCategory = "handoff"
	// SystemLogCategorySession identifies events emitted by the session/policy subsystem.
	SystemLogCategorySession SystemLogCategory = "session"
	// SystemLogCategorySSE identifies events emitted by the SSE event broker subsystem.
	SystemLogCategorySSE SystemLogCategory = "sse"
	// SystemLogCategorySystem identifies general backend system events.
	SystemLogCategorySystem SystemLogCategory = "system"
)

// SystemLogEventData is the payload for SSEEventSystemLog.
type SystemLogEventData struct {
	Level     SystemLogLevel    `json:"level"`
	Category  SystemLogCategory `json:"category"`
	Code      ErrorCode         `json:"code,omitempty"`
	Title     string            `json:"title"`
	Detail    string            `json:"detail,omitempty"`
	RequestID string            `json:"request_id,omitempty"`
	Meta      map[string]any    `json:"meta,omitempty"`
	Timestamp time.Time         `json:"timestamp"`
}
