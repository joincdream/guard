package handoff

import (
	"context"
	"time"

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
	GetThreadState(ctx context.Context, rootID string) (*ThreadState, error)
	ListThreadStates(ctx context.Context) (map[string]ThreadState, error)
	SetThreadStatus(ctx context.Context, rootID string, status ThreadStatus, actor string, at time.Time) (ThreadState, error)
	DeleteThread(ctx context.Context, rootID string) error
	DeleteMessage(ctx context.Context, id string) (deletedRootID string, err error)
	Close() error
}

// BoardWriter defines the append-only Markdown shared work-log board contract (Data Plane).
// Concrete implementations must remain unexported.
type BoardWriter interface {
	BoardPath(rootID string) (string, error)
	Append(entry BoardEntry) (string, error)
	Delete(rootID string) error
}

// Coordinator defines the Single Writer gateway contract that atomically synchronizes
// State DB transitions, Append-Only Board logs, and Session/Scope Lock updates.
// Concrete implementations must remain unexported.
type Coordinator interface {
	Send(ctx context.Context, req SendRequest) (HandoffItem, error)
	Approve(ctx context.Context, id, comment, actor string) (ApproveResult, error)
	Reject(ctx context.Context, id, reason, actor string) (RejectResult, error)
	Inbox(ctx context.Context, mode, sessionID string) ([]HandoffItem, error)
	SyncSessionScope(ctx context.Context, mode, sessionID string) error
	CloseThread(ctx context.Context, rootID, actor string) (ThreadState, error)
	ReopenThread(ctx context.Context, rootID, actor string) (ThreadState, error)
	DeleteThread(ctx context.Context, rootID string) error
	DeleteMessage(ctx context.Context, id string) (deletedRootID string, err error)
	GetThreadState(ctx context.Context, rootID string) (*ThreadState, error)
	ListThreadStates(ctx context.Context) (map[string]ThreadState, error)
	Get(ctx context.Context, id string) (*HandoffItem, error)
	List(ctx context.Context, filter ListFilter) ([]HandoffItem, error)
}

// Watcher defines the Reactive Wakeup listener contract for delivered tickets.
// Concrete implementations must remain unexported.
type Watcher interface {
	Watch(ctx context.Context, opts WatchOptions) (HandoffItem, string, error)
}

// TemplateRenderer renders Handoff envelopes, wakeup prompts, and shared board entries using
// user-managed templates with built-in fallback. Concrete implementations must remain unexported.
type TemplateRenderer interface {
	RenderEnvelope(item HandoffItem, scopeLocked bool) (string, error)
	RenderBoardEntry(entry BoardEntry) (string, error)
	RenderWakeupPrompt(item HandoffItem, scopeLocked bool) (string, error)
	ResolveTemplate(kind string, item HandoffItem) TemplateResolution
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
	_ func() map[string]string                                       = PresetTemplateFiles
	_ func(string, string, string) []string                          = DefaultTemplateSearchDirs
)
