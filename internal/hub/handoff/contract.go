package handoff

import (
	"context"

	"guard/internal/hub/session"
)

// Store defines the SQLite(WAL)-backed Control Plane storage contract for ticket state
// and audit transition history. Concrete implementations must remain unexported.
type Store interface {
	Create(ctx context.Context, item HandoffItem, initTransition StatusTransition) (HandoffItem, error)
	Get(ctx context.Context, id string) (*HandoffItem, error)
	List(ctx context.Context, filter ListFilter) ([]HandoffItem, error)
	ListThread(ctx context.Context, rootID string) ([]HandoffItem, error)
	Transition(ctx context.Context, id string, to HandoffStatus, tr StatusTransition, mutate func(*HandoffItem) error) (*HandoffItem, error)
	CreateChildAndWaitParent(ctx context.Context, parentID string, child HandoffItem, parentTr, childTr StatusTransition) (AskResult, error)
	ResolveAndWakeParent(ctx context.Context, id string, res HandoffResolution, childTr, parentTr StatusTransition) (resolved HandoffItem, wokenParent *HandoffItem, err error)
	ClaimQueuedForMode(ctx context.Context, mode, sessionID string, tr StatusTransition) ([]HandoffItem, error)
	Close() error
}

// BoardWriter defines the append-only Markdown shared work-log board contract (Data Plane).
// Concrete implementations must remain unexported.
type BoardWriter interface {
	BoardPath(rootID string) (string, error)
	Append(entry BoardEntry) (string, error)
}

// Coordinator defines the Single Writer gateway contract that atomically synchronizes
// State DB transitions, Append-Only Board logs, and Session/Scope Lock updates.
// Concrete implementations must remain unexported.
type Coordinator interface {
	Send(ctx context.Context, req SendRequest) (HandoffItem, error)
	Approve(ctx context.Context, id, actor string) (ApproveResult, error)
	Reject(ctx context.Context, id, reason, actor string) (HandoffItem, error)
	Cancel(ctx context.Context, id, reason, actor string) (HandoffItem, error)
	Start(ctx context.Context, id, sessionID, actor string) (HandoffItem, error)
	Ask(ctx context.Context, req AskRequest) (AskResult, error)
	Resolve(ctx context.Context, req ResolveRequest) (ReplyResult, error)
	Reply(ctx context.Context, req ReplyRequest) (ReplyResult, error)
	ConsumeQueuedForMode(ctx context.Context, mode, sessionID string) ([]HandoffItem, error)
	Get(ctx context.Context, id string) (*HandoffItem, error)
	List(ctx context.Context, filter ListFilter) ([]HandoffItem, error)
}

// Watcher defines the Reactive Wakeup listener contract for delivered tickets.
// Concrete implementations must remain unexported.
type Watcher interface {
	Watch(ctx context.Context, opts WatchOptions) (HandoffItem, string, error)
}

// TemplateRenderer renders Handoff envelopes and shared board entries using
// user-managed templates with built-in fallback. Concrete implementations must remain unexported.
type TemplateRenderer interface {
	RenderEnvelope(item HandoffItem, scopeLocked bool) (string, error)
	RenderBoardEntry(entry BoardEntry) (string, error)
	Validate() []TemplateIssue
}

// Compile-time constructor and pure-function contract locks (verified on go build).
var (
	// Constructor signature locks (must return interfaces; concrete structs stay unexported)
	_ func(string) (Store, error)                                                                                      = NewSQLiteStore
	_ func(string) (BoardWriter, error)                                                                                = NewMarkdownBoardWriter
	_ func(string, TemplateRenderer) (BoardWriter, error)                                                              = NewMarkdownBoardWriterWithRenderer
	_ func(Store, BoardWriter, *session.Manager, string, []string, TrustPolicy) (Coordinator, error)                   = NewCoordinator
	_ func(Store, BoardWriter, *session.Manager, string, []string, TrustPolicy, TemplateRenderer) (Coordinator, error) = NewCoordinatorWithRenderer
	_ func(Coordinator, string) (Watcher, error)                                                                       = NewWatcher
	_ func([]string) (TemplateRenderer, error)                                                                         = NewTemplateRenderer

	// Package-level pure function signature locks
	_ func(HandoffStatus, HandoffStatus) error                       = ValidateStatusTransition
	_ func(HandoffStatus, bool) HandoffStatus                        = NormalizeLegacyStatus
	_ func(HandoffItem, bool) (string, error)                        = FormatEnvelope
	_ func(HandoffItem, string, []string) bool                       = ShouldApplyScopeLock
	_ func(context.Context, string, Store, BoardWriter) (int, error) = MigrateLegacyQueue
	_ func() map[string]string                                       = DefaultTemplateFiles
)
