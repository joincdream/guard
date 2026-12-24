package contract

import (
	"context"
	"log/slog"
	"net"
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
	GetFileDiff(ctx context.Context, relPath, baseRef string) (schema.GitFileDiffResponse, error)
	SendMessage(ctx context.Context, req schema.SendMessageRequest) (schema.Message, error)
	ApproveMessage(ctx context.Context, id string, req schema.ApproveMessageRequest) (schema.ApproveMessageResponse, error)
	RejectMessage(ctx context.Context, id string, req schema.RejectMessageRequest) (schema.RejectMessageResponse, error)
	CloseThread(ctx context.Context, rootID string) (schema.ThreadStateResponse, error)
	ReopenThread(ctx context.Context, rootID string) (schema.ThreadStateResponse, error)
	DeleteThread(ctx context.Context, rootID string) (schema.DeleteResponse, error)
	DeleteMessage(ctx context.Context, id string) (schema.DeleteResponse, error)
}

// SessionService enriches active sessions with derived HOTL state, policy details, and runtime controls.
type SessionService interface {
	ListSessions(ctx context.Context) (schema.SessionListResponse, error)
	GetSessionPolicy(ctx context.Context, sessionID string) (schema.SessionPolicyResponse, error)
	GetWorkspacePolicies(ctx context.Context) (schema.WorkspacePoliciesResponse, error)
	ResetViolations(ctx context.Context, sessionID string) (schema.ResetViolationsResponse, error)
	UpdateMode(ctx context.Context, sessionID string, req schema.UpdateSessionModeRequest) (schema.SessionView, error)
	UpdateScope(ctx context.Context, sessionID string, req schema.UpdateSessionScopeRequest) (schema.SessionView, error)
	PauseSession(ctx context.Context, sessionID string, req schema.PauseSessionRequest) (schema.SessionView, error)
	ResumeSession(ctx context.Context, sessionID string, req schema.ResumeSessionRequest) (schema.ResumeSessionResponse, error)
	GetOutput(ctx context.Context, sessionID string, lines int) (schema.SessionOutputResponse, error)
	SendPrompt(ctx context.Context, sessionID string, req schema.SendSessionPromptRequest) (schema.SendSessionPromptResponse, error)
	DialTerminal(ctx context.Context, sessionID string) (net.Conn, error)
}

// TrustPolicyService manages dynamic HITL/HOTL handoff auto-approval overrides for a workspace.
type TrustPolicyService interface {
	GetTrustPolicy(ctx context.Context) (schema.TrustPolicyResponse, error)
	UpdateTrustPolicy(ctx context.Context, req schema.UpdateTrustPolicyRequest) (schema.TrustPolicyResponse, error)
	ResetTrustPolicyOverride(ctx context.Context) (schema.TrustPolicyResponse, error)
}

// WorkflowService manages workspace-scoped Workflow Guard policies, presets, simulation,
// revisions, rollback, and audit logs.
type WorkflowService interface {
	GetWorkflow(ctx context.Context) (schema.WorkflowPolicyResponse, error)
	UpdateWorkflow(ctx context.Context, req schema.UpdateWorkflowPolicyRequest) (schema.WorkflowPolicyResponse, error)
	ApplyPreset(ctx context.Context, req schema.ApplyWorkflowPresetRequest) (schema.WorkflowPolicyResponse, error)
	ResetToYAML(ctx context.Context) (schema.WorkflowPolicyResponse, error)
	ImportFromYAML(ctx context.Context, req schema.ImportWorkflowYAMLRequest) (schema.WorkflowPolicyResponse, error)
	ExportYAML(ctx context.Context) (schema.WorkflowExportResponse, error)
	Simulate(ctx context.Context, req schema.WorkflowSimulateRequest) (schema.WorkflowSimulateResponse, error)
	ListRevisions(ctx context.Context, limit int) (schema.WorkflowRevisionsResponse, error)
	Rollback(ctx context.Context, req schema.RollbackWorkflowRequest) (schema.WorkflowPolicyResponse, error)
	ListAudits(ctx context.Context, decision string, limit int) (schema.WorkflowAuditsResponse, error)
}

// SemanticsService manages workspace-scoped Mode Semantic Layer policies, presets,
// YAML sync, prompt previews, revisions, and rollback.
type SemanticsService interface {
	GetSemantics(ctx context.Context) (schema.ModeSemanticsResponse, error)
	UpdateSemantics(ctx context.Context, req schema.UpdateModeSemanticsRequest) (schema.ModeSemanticsResponse, error)
	ApplyPreset(ctx context.Context, req schema.ApplyModeSemanticsPresetRequest) (schema.ModeSemanticsResponse, error)
	ResetToYAML(ctx context.Context) (schema.ModeSemanticsResponse, error)
	ImportFromYAML(ctx context.Context, req schema.ImportModeSemanticsYAMLRequest) (schema.ModeSemanticsResponse, error)
	ExportYAML(ctx context.Context) (schema.ModeSemanticsExportResponse, error)
	Preview(ctx context.Context, mode string) (schema.ModeSemanticsPreviewResponse, error)
	ListRevisions(ctx context.Context, limit int) (schema.ModeSemanticsRevisionsResponse, error)
	Rollback(ctx context.Context, req schema.RollbackModeSemanticsRequest) (schema.ModeSemanticsResponse, error)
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

// VaultRepos bundles the workspace-scoped repository dependencies required to assemble a VaultRuntime.
type VaultRepos struct {
	Handoffs    HandoffRepo
	Sessions    SessionRepo
	Policies    PolicyRepo
	TrustPolicy TrustPolicyRepo
	Workflow    WorkflowRepo
	Semantics   SemanticsRepo
	Files       FileReader
	Git         GitInspector
}

// VaultRuntime represents an isolated runtime context for a single workspace vault.
type VaultRuntime interface {
	VaultID() string
	WorkspaceRoot() string
	Threads() ThreadService
	Sessions() SessionService
	TrustPolicy() TrustPolicyService
	Workflow() WorkflowService
	Semantics() SemanticsService
	Files() FileService
	Events() EventBroker
}

// VaultManagerConfig supplies pure contract dependencies for service.NewVaultManager,
// keeping internal/adapters/web/internal/service isolated from internal/hub and internal/storage.
type VaultManagerConfig struct {
	DefaultWorkspaceRoot string
	PersistDefaultVault  bool
	Vaults               VaultRepo
	GlobalSessions       SessionRepo
	OpenVaultRepos       func(workspaceRoot string) (VaultRepos, func(), error)
	PollInterval         time.Duration
	Logger               *slog.Logger
}

// VaultManager orchestrates multi-vault discovery, CRUD, runtime pooling, and summary broadcasts.
type VaultManager interface {
	DefaultVaultID() string
	ListVaults(ctx context.Context) (schema.VaultListResponse, error)
	GetVault(ctx context.Context, vaultID string) (schema.VaultSummary, error)
	RegisterVault(ctx context.Context, req schema.RegisterVaultRequest) (summary schema.VaultSummary, created bool, err error)
	UpdateVault(ctx context.Context, vaultID string, req schema.UpdateVaultRequest) (schema.VaultSummary, error)
	UnregisterVault(ctx context.Context, vaultID string) (schema.DeleteResponse, error)
	Resolve(ctx context.Context, vaultID string) (VaultRuntime, error)
	SubscribeVaultUpdates() (<-chan schema.SSEEvent, func())
	Start(ctx context.Context)
	Close()
}

// NewThreadServiceFunc is the constructor contract for service.NewThreadService.
type NewThreadServiceFunc func(workspaceRoot string, handoffs HandoffRepo, sessions SessionRepo, files FileReader, git GitInspector, events EventBroker) ThreadService

// NewThreadServiceWithWorkflowFunc constructs a ThreadService enriched with Workflow Guard overview & gate evaluations.
type NewThreadServiceWithWorkflowFunc func(workspaceRoot string, handoffs HandoffRepo, sessions SessionRepo, files FileReader, git GitInspector, workflow WorkflowRepo, events EventBroker) ThreadService

// NewThreadServiceWithReposFunc constructs a ThreadService with full VaultRepos (including Policies and Semantics)
// for assembling AG-19 pipeline summaries, stage guardrails, and handoff artifacts.
type NewThreadServiceWithReposFunc func(workspaceRoot string, repos VaultRepos, events EventBroker) ThreadService

// NewSessionServiceFunc is the constructor contract for service.NewSessionService.
type NewSessionServiceFunc func(workspaceRoot string, sessions SessionRepo, handoffs HandoffRepo, policies PolicyRepo, events EventBroker) SessionService

// NewTrustPolicyServiceFunc is the constructor contract for service.NewTrustPolicyService.
type NewTrustPolicyServiceFunc func(repo TrustPolicyRepo, events EventBroker) TrustPolicyService

// NewWorkflowServiceFunc is the constructor contract for service.NewWorkflowService.
type NewWorkflowServiceFunc func(repo WorkflowRepo, events EventBroker) WorkflowService

// NewSemanticsServiceFunc is the constructor contract for service.NewSemanticsService.
type NewSemanticsServiceFunc func(repo SemanticsRepo, events EventBroker) SemanticsService

// NewFileServiceFunc is the constructor contract for service.NewFileService.
type NewFileServiceFunc func(files FileReader) FileService

// NewEventBrokerFunc is the constructor contract for service.NewEventBroker.
type NewEventBrokerFunc func(handoffs HandoffRepo, sessions SessionRepo, pollInterval time.Duration, logger *slog.Logger) EventBroker

// NewEventBrokerWithWorkflowFunc constructs an EventBroker whose polling digest tracks Workflow Guard audit changes.
type NewEventBrokerWithWorkflowFunc func(handoffs HandoffRepo, sessions SessionRepo, workflow WorkflowRepo, pollInterval time.Duration, logger *slog.Logger) EventBroker

// NewPresetServiceFunc is the constructor contract for service.NewPresetService.
type NewPresetServiceFunc func(presets PresetRepo) PresetService

// NewVaultManagerFunc is the constructor contract for service.NewVaultManager.
type NewVaultManagerFunc func(cfg VaultManagerConfig) (VaultManager, error)
