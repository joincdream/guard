package contract

import (
	"context"
	"log/slog"
	"time"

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
	ApproveMessage(ctx context.Context, id string, req schema.ApproveMessageRequest) (schema.ApproveMessageResponse, error)
	RejectMessage(ctx context.Context, id string, req schema.RejectMessageRequest) (schema.Message, error)
	CloseThread(ctx context.Context, rootID string) (schema.ThreadStateResponse, error)
	ReopenThread(ctx context.Context, rootID string) (schema.ThreadStateResponse, error)
	DeleteThread(ctx context.Context, rootID string) (schema.DeleteResponse, error)
	DeleteMessage(ctx context.Context, id string) (schema.DeleteResponse, error)
}

// SessionService enriches active sessions with derived HOTL state and policy details.
type SessionService interface {
	ListSessions(ctx context.Context) (schema.SessionListResponse, error)
	GetSessionPolicy(ctx context.Context, sessionID string) (schema.SessionPolicyResponse, error)
	GetWorkspacePolicies(ctx context.Context) (schema.WorkspacePoliciesResponse, error)
	ResetViolations(ctx context.Context, sessionID string) (schema.ResetViolationsResponse, error)
}

// FileService exposes safe read-only access to workspace reference files.
type FileService interface {
	ReadFile(ctx context.Context, relPath string) (schema.FileContentResponse, error)
}

// PresetService manages route-scoped reusable approve comment presets.
type PresetService interface {
	ListPresets(ctx context.Context) (schema.ApprovePresetListResponse, error)
	SavePreset(ctx context.Context, req schema.SaveApprovePresetRequest) (schema.ApprovePreset, error)
	DeletePreset(ctx context.Context, id string) (schema.DeleteResponse, error)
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
	PublishSystemLog(data schema.SystemLogEventData)
}

// NewThreadServiceFunc is the constructor contract for service.NewThreadService.
type NewThreadServiceFunc func(workspaceRoot string, handoffs HandoffRepo, sessions SessionRepo, files FileReader, git GitInspector, events EventBroker) ThreadService

// NewSessionServiceFunc is the constructor contract for service.NewSessionService.
type NewSessionServiceFunc func(workspaceRoot string, sessions SessionRepo, handoffs HandoffRepo, policies PolicyRepo, events EventBroker) SessionService

// NewFileServiceFunc is the constructor contract for service.NewFileService.
type NewFileServiceFunc func(files FileReader) FileService

// NewEventBrokerFunc is the constructor contract for service.NewEventBroker.
type NewEventBrokerFunc func(handoffs HandoffRepo, sessions SessionRepo, pollInterval time.Duration, logger *slog.Logger) EventBroker

// NewPresetServiceFunc is the constructor contract for service.NewPresetService.
type NewPresetServiceFunc func(presets PresetRepo) PresetService
