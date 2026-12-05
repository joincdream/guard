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
)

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
