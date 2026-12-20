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

// WorkflowStore defines the persistent storage port for Workflow Guard config, immutable revisions,
// and enforcement audit logs. Concrete SQLiteStore implements both Store and WorkflowStore.
type WorkflowStore interface {
	GetWorkflowConfig(ctx context.Context) (*WorkflowConfigRecord, error)
	SaveWorkflowConfig(ctx context.Context, presetID string, wf WorkflowPolicy, actor, note string) (WorkflowConfigRecord, error)
	ClearWorkflowConfig(ctx context.Context) error
	ListWorkflowRevisions(ctx context.Context, limit int) ([]WorkflowRevision, error)
	RollbackWorkflowConfig(ctx context.Context, targetVersion int, actor, note string) (WorkflowConfigRecord, error)
	AppendWorkflowAudit(ctx context.Context, entry WorkflowAuditEntry) error
	ListWorkflowAudits(ctx context.Context, decision string, limit int) ([]WorkflowAuditEntry, error)
	CountWorkflowAuditsSince(ctx context.Context, decision string, since time.Time) (int, error)
	LatestWorkflowAuditID(ctx context.Context) (int64, error)
}

// WorkflowClient defines the high-level Control Plane port consumed by CLI and guard-web.
// Backed by LocalWorkflowClient (SQLite + YAML) today and designed for drop-in replacement
// with a RemoteWorkflowClient in AG-18 (guardd daemon).
type WorkflowClient interface {
	GetEffective(ctx context.Context) (EffectiveWorkflowPolicy, error)
	GetYAMLBaseline() (WorkflowPolicy, bool, error)
	Save(ctx context.Context, presetID string, wf WorkflowPolicy, actor, note string) (WorkflowConfigRecord, error)
	ApplyPreset(ctx context.Context, presetID, actor, note string) (WorkflowConfigRecord, error)
	ResetToYAML(ctx context.Context) (EffectiveWorkflowPolicy, error)
	ImportFromYAML(ctx context.Context, actor, note string) (WorkflowConfigRecord, error)
	ExportYAML(ctx context.Context) (string, error)
	Simulate(ctx context.Context, input WorkflowEvalInput) (WorkflowEvalResult, EffectiveWorkflowPolicy, error)
	EvaluateThreadGates(ctx context.Context, rootID string) ([]GateEvaluationStatus, EffectiveWorkflowPolicy, error)
	ListRevisions(ctx context.Context, limit int) ([]WorkflowRevision, error)
	Rollback(ctx context.Context, targetVersion int, actor, note string) (WorkflowConfigRecord, error)
	ListAudits(ctx context.Context, decision string, limit int) ([]WorkflowAuditEntry, error)
	CountRecentDenies(ctx context.Context, window time.Duration) (int, error)
	LatestAuditID(ctx context.Context) (int64, error)
}

// ModeSemanticsStore defines the persistent storage port for Mode Semantic Layer config
// and immutable revision history. Concrete SQLiteStore implements Store, WorkflowStore, and ModeSemanticsStore.
type ModeSemanticsStore interface {
	GetModeSemanticsConfig(ctx context.Context) (*ModeSemanticsConfigRecord, error)
	SaveModeSemanticsConfig(ctx context.Context, presetID string, pol ModeSemanticsPolicy, actor, note string) (ModeSemanticsConfigRecord, error)
	ClearModeSemanticsConfig(ctx context.Context) error
	ListModeSemanticsRevisions(ctx context.Context, limit int) ([]ModeSemanticsRevision, error)
	RollbackModeSemanticsConfig(ctx context.Context, targetVersion int, actor, note string) (ModeSemanticsConfigRecord, error)
}

// ModeSemanticsClient defines the high-level Control Plane port consumed by CLI and guard-web.
// Backed by LocalModeSemanticsClient (SQLite + YAML) today and designed for drop-in replacement
// with a RemoteModeSemanticsClient in AG-18 (guardd daemon).
type ModeSemanticsClient interface {
	GetEffective(ctx context.Context) (EffectiveModeSemantics, error)
	GetYAMLBaseline() (ModeSemanticsPolicy, bool, error)
	Save(ctx context.Context, presetID string, pol ModeSemanticsPolicy, actor, note string) (ModeSemanticsConfigRecord, error)
	ApplyPreset(ctx context.Context, presetID, actor, note string) (ModeSemanticsConfigRecord, error)
	ResetToYAML(ctx context.Context) (EffectiveModeSemantics, error)
	ImportFromYAML(ctx context.Context, actor, note string) (ModeSemanticsConfigRecord, error)
	ExportYAML(ctx context.Context) (string, error)
	CheckWorkflowConflicts(ctx context.Context, wf WorkflowPolicy) ([]SemanticsWorkflowConflict, EffectiveModeSemantics, error)
	PreviewPrompt(ctx context.Context, recipientMode string) (ModeSemanticsPreview, error)
	ListRevisions(ctx context.Context, limit int) ([]ModeSemanticsRevision, error)
	Rollback(ctx context.Context, targetVersion int, actor, note string) (ModeSemanticsConfigRecord, error)
}

// Compile-time constructor and pure-function contract locks (verified on go build).
var (
	// Constructor signature locks (must return interfaces; concrete structs stay unexported)
	_ func(string) (Store, error)                                                                                                       = NewSQLiteStore
	_ func(string) (BoardWriter, error)                                                                                                 = NewMarkdownBoardWriter
	_ func(string, TemplateRenderer) (BoardWriter, error)                                                                               = NewMarkdownBoardWriterWithRenderer
	_ func(Store, BoardWriter, *session.Manager, string, []string, TrustPolicy) (Coordinator, error)                                    = NewCoordinator
	_ func(Store, BoardWriter, *session.Manager, string, []string, TrustPolicy, TemplateRenderer) (Coordinator, error)                  = NewCoordinatorWithRenderer
	_ func(Store, BoardWriter, *session.Manager, string, []string, TrustPolicy, *WorkflowPolicy, TemplateRenderer) (Coordinator, error) = NewCoordinatorWithWorkflow
	_ func(Store, WorkflowStore, string) (WorkflowClient, error)                                                                        = NewLocalWorkflowClient
	_ func(Store, ModeSemanticsStore, string) (ModeSemanticsClient, error)                                                              = NewLocalModeSemanticsClient
	_ func(Coordinator, string) (Watcher, error)                                                                                        = NewWatcher
	_ func([]string) (TemplateRenderer, error)                                                                                          = NewTemplateRenderer

	// Package-level pure function signature locks
	_ func(HandoffStatus, HandoffStatus) error                                          = ValidateStatusTransition
	_ func(HandoffStatus, bool) HandoffStatus                                           = NormalizeLegacyStatus
	_ func(HandoffItem, bool) (string, error)                                           = FormatEnvelope
	_ func(HandoffItem, string, []string) bool                                          = ShouldApplyScopeLock
	_ func(context.Context, string, Store, BoardWriter) (int, error)                    = MigrateLegacyQueue
	_ func() map[string]string                                                          = DefaultTemplateFiles
	_ func() map[string]string                                                          = PresetTemplateFiles
	_ func(string, string, string) []string                                             = DefaultTemplateSearchDirs
	_ func() []WorkflowPresetInfo                                                       = BuiltinWorkflowPresets
	_ func(string) (WorkflowPresetInfo, bool)                                           = LookupWorkflowPreset
	_ func(string) (WorkflowPolicy, bool, error)                                        = LoadWorkflowPolicyFromYAML
	_ func(WorkflowPolicy) error                                                        = ValidateWorkflowPolicy
	_ func(WorkflowPolicy, WorkflowPolicy) bool                                         = WorkflowPoliciesEqual
	_ func(WorkflowPolicy) (string, error)                                              = FormatWorkflowPolicyYAML
	_ func(WorkflowPolicy, WorkflowEvalInput) WorkflowEvalResult                        = EvaluateWorkflowGuardDetailed
	_ func(WorkflowPolicy, []HandoffItem) []GateEvaluationStatus                        = EvaluateThreadGates
	_ func(WorkflowPolicy, int, string, string, string) WorkflowPromptContext           = BuildWorkflowPromptContext
	_ func() []ModeSemanticsPresetInfo                                                  = BuiltinModeSemanticsPresets
	_ func(string) (ModeSemanticsPresetInfo, bool)                                      = LookupModeSemanticsPreset
	_ func(string) (ModeSemanticsPolicy, bool, error)                                   = LoadModeSemanticsFromYAML
	_ func(ModeSemanticsPolicy) error                                                   = ValidateModeSemantics
	_ func(ModeSemanticsPolicy, ModeSemanticsPolicy) bool                               = ModeSemanticsEqual
	_ func(ModeSemanticsPolicy) (string, error)                                         = FormatModeSemanticsYAML
	_ func([]string, ModeSemanticsPolicy) []string                                      = MergeKnownModes
	_ func(context.Context, string, []string) []string                                  = ResolveKnownModes
	_ func(ModeSemanticsPolicy, WorkflowPolicy) []SemanticsWorkflowConflict             = CheckSemanticsWorkflowConflicts
	_ func(ModeSemanticsPolicy, int, string, string, string) ModeSemanticsPromptContext = BuildModeSemanticsPromptContext
	_ func(ModeSemanticsPromptContext) string                                           = RenderModeSemanticsBlock
)
