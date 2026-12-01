package contract

import (
	"context"

	"guard/internal/adapters/web/contract/schema"
)

// ThreadService orchestrates email-thread views and handoff message actions.
// Implementations validating schema requests via Validate() must wrap validation
// failures with ErrInvalidInput (e.g. fmt.Errorf("%w: %v", ErrInvalidInput, err))
// so API handlers consistently map them to HTTP 400.
type ThreadService interface {
	Overview(ctx context.Context) (schema.OverviewResponse, error)
	ListThreads(ctx context.Context, filter schema.ThreadFilter) (schema.ThreadListResponse, error)
	GetThread(ctx context.Context, rootID string) (schema.ThreadDetailResponse, error)
	SendMessage(ctx context.Context, req schema.SendMessageRequest) (schema.Message, error)
	AskMessage(ctx context.Context, parentID string, req schema.AskMessageRequest) (schema.AskMessageResponse, error)
	ReplyMessage(ctx context.Context, id string, req schema.ReplyMessageRequest) (schema.ReplyMessageResponse, error)
	ApproveMessage(ctx context.Context, id string) (schema.ApproveMessageResponse, error)
	RejectMessage(ctx context.Context, id string, req schema.RejectMessageRequest) (schema.Message, error)
	CancelMessage(ctx context.Context, id string, req schema.CancelMessageRequest) (schema.Message, error)
}

// SessionService enriches active sessions with derived HOTL state and policy details.
type SessionService interface {
	ListSessions(ctx context.Context) (schema.SessionListResponse, error)
	GetSessionPolicy(ctx context.Context, sessionID string) (schema.SessionPolicyResponse, error)
	ResetViolations(ctx context.Context, sessionID string) (schema.ResetViolationsResponse, error)
}

// FileService exposes safe read-only access to workspace reference files.
type FileService interface {
	ReadFile(ctx context.Context, relPath string) (schema.FileContentResponse, error)
}

// EventBroker manages SSE subscriptions and broadcasts workspace state updates.
type EventBroker interface {
	// Start runs the background polling/broadcast loop and blocks until ctx is
	// cancelled, closing all active subscriber channels before returning.
	// Callers (such as web/server.go) must invoke Start in its own goroutine.
	Start(ctx context.Context)
	Subscribe() (<-chan schema.SSEEvent, func())
	Snapshot(ctx context.Context) schema.SnapshotEventData
	Notify()
}
