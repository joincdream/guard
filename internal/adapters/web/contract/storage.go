package contract

import (
	"context"
	"net"
	"time"

	"guard/internal/adapters/web/contract/schema"
	"guard/internal/hub/handoff"
	"guard/internal/hub/session"
)

// VaultEntry is the storage-layer representation of a persisted workspace vault.
type VaultEntry struct {
	ID           string
	Name         string
	Path         string
	Pinned       bool
	AddedAt      time.Time
	LastOpenedAt time.Time
}

// PolicySnapshot holds the loaded guardrail policy metadata and rules for a workspace.
type PolicySnapshot struct {
	Source   string
	Warnings []string
	Rules    []schema.PolicyRuleView
}

// HandoffRepo abstracts read/write operations against the handoff Coordinator.
type HandoffRepo interface {
	List(ctx context.Context, rootID string) ([]schema.Message, error)
	Get(ctx context.Context, id string) (*schema.Message, error)
	Send(ctx context.Context, req schema.SendMessageRequest, actor string) (schema.Message, error)
	Approve(ctx context.Context, id, comment, actor string) (schema.ApproveMessageResponse, error)
	Reject(ctx context.Context, id, reason, actor string) (schema.RejectMessageResponse, error)
	ListThreadStates(ctx context.Context) (map[string]schema.ThreadStateResponse, error)
	GetThreadState(ctx context.Context, rootID string) (*schema.ThreadStateResponse, error)
	CloseThread(ctx context.Context, rootID, actor string) (schema.ThreadStateResponse, error)
	ReopenThread(ctx context.Context, rootID, actor string) (schema.ThreadStateResponse, error)
	DeleteThread(ctx context.Context, rootID string) error
	DeleteMessage(ctx context.Context, id string) (deletedRootID string, err error)
	SyncSessionScope(ctx context.Context, mode, sessionID string) error
}

// SessionRepo abstracts active session queries, violation resets, and runtime session controls.
type SessionRepo interface {
	ListActive(ctx context.Context) ([]schema.SessionView, error)
	Get(ctx context.Context, id string) (*schema.SessionView, error)
	ResetViolations(ctx context.Context, id string) (schema.ResetViolationsResponse, error)
	UpdateMode(ctx context.Context, id, mode string) (schema.SessionView, error)
	UpdateScope(ctx context.Context, id string, paths []string) (schema.SessionView, error)
	SetPaused(ctx context.Context, id string, paused bool, reason string) (schema.SessionView, error)
	PushResumePrompt(ctx context.Context, id string) (pushed bool, pushReason string)
	ReadOutput(ctx context.Context, id string, lines int) (schema.SessionOutputResponse, error)
	PushPrompt(ctx context.Context, id, prompt string) (pushed bool, pushReason string)
	DialTerminal(ctx context.Context, id string) (net.Conn, error)
}

// TrustPolicyRepo reads and updates workspace-scoped handoff TrustPolicy runtime overrides.
type TrustPolicyRepo interface {
	Get(ctx context.Context) (schema.TrustPolicyResponse, error)
	Update(ctx context.Context, req schema.UpdateTrustPolicyRequest, actor string) (schema.TrustPolicyResponse, error)
	ResetOverride(ctx context.Context) (schema.TrustPolicyResponse, error)
}

// WorkflowRepo abstracts workspace-scoped Workflow Guard DB config, revisions, simulation,
// thread gate evaluation, and enforcement audit queries.
type WorkflowRepo interface {
	Get(ctx context.Context) (schema.WorkflowPolicyResponse, error)
	Save(ctx context.Context, req schema.UpdateWorkflowPolicyRequest, actor string) (schema.WorkflowPolicyResponse, error)
	ApplyPreset(ctx context.Context, req schema.ApplyWorkflowPresetRequest, actor string) (schema.WorkflowPolicyResponse, error)
	ResetToYAML(ctx context.Context) (schema.WorkflowPolicyResponse, error)
	ImportFromYAML(ctx context.Context, req schema.ImportWorkflowYAMLRequest, actor string) (schema.WorkflowPolicyResponse, error)
	ExportYAML(ctx context.Context) (schema.WorkflowExportResponse, error)
	Simulate(ctx context.Context, req schema.WorkflowSimulateRequest) (schema.WorkflowSimulateResponse, error)
	EvaluateThreadGates(ctx context.Context, rootID string) (*schema.ThreadGateStatusResponse, error)
	OverviewBadge(ctx context.Context) (*schema.WorkflowOverviewBadge, error)
	ListRevisions(ctx context.Context, limit int) (schema.WorkflowRevisionsResponse, error)
	Rollback(ctx context.Context, req schema.RollbackWorkflowRequest, actor string) (schema.WorkflowPolicyResponse, error)
	ListAudits(ctx context.Context, decision string, limit int) (schema.WorkflowAuditsResponse, error)
	LatestAuditID(ctx context.Context) (int64, error)
}

// SemanticsRepo abstracts workspace-scoped Mode Semantic Layer DB config, revisions,
// YAML sync, prompt preview, and AG-17 Workflow Guard conflict detection.
type SemanticsRepo interface {
	Get(ctx context.Context) (schema.ModeSemanticsResponse, error)
	Save(ctx context.Context, req schema.UpdateModeSemanticsRequest, actor string) (schema.ModeSemanticsResponse, error)
	ApplyPreset(ctx context.Context, req schema.ApplyModeSemanticsPresetRequest, actor string) (schema.ModeSemanticsResponse, error)
	ResetToYAML(ctx context.Context) (schema.ModeSemanticsResponse, error)
	ImportFromYAML(ctx context.Context, req schema.ImportModeSemanticsYAMLRequest, actor string) (schema.ModeSemanticsResponse, error)
	ExportYAML(ctx context.Context) (schema.ModeSemanticsExportResponse, error)
	Preview(ctx context.Context, mode string) (schema.ModeSemanticsPreviewResponse, error)
	ListRevisions(ctx context.Context, limit int) (schema.ModeSemanticsRevisionsResponse, error)
	Rollback(ctx context.Context, req schema.RollbackModeSemanticsRequest, actor string) (schema.ModeSemanticsResponse, error)
}

// PolicyRepo loads guardrail policy details for a workspace.
type PolicyRepo interface {
	LoadForWorkspace(workspaceRoot string) PolicySnapshot
}

// FileReader performs read-only, workspace-confined file reads.
type FileReader interface {
	ReadWorkspaceFile(ctx context.Context, relPath string) (schema.FileContentResponse, error)
}

// GitInspector retrieves workspace diff summaries and on-demand single-file unified diffs for approval review.
type GitInspector interface {
	DiffStat(ctx context.Context) schema.GitDiffStat
	FileDiff(ctx context.Context, relPath, baseRef string) (schema.GitFileDiffResponse, error)
}

// PresetRepo persists reusable route-scoped approve comment presets on local disk.
type PresetRepo interface {
	List(ctx context.Context) ([]schema.ApprovePreset, error)
	Save(ctx context.Context, req schema.SaveApprovePresetRequest) (schema.ApprovePreset, error)
	Delete(ctx context.Context, id string) (schema.DeleteResponse, error)
}

// VaultRepo abstracts the persistent vault registry and workspace path helpers
// so internal/adapters/web/internal/service stays isolated from internal/hub.
type VaultRepo interface {
	VaultID(path string) string
	NormalizePath(path string) string
	HasHandoffStore(workspaceRoot string) bool
	List(ctx context.Context) ([]VaultEntry, error)
	Get(ctx context.Context, id string) (*VaultEntry, error)
	Register(ctx context.Context, path, name string, pinned bool) (entry VaultEntry, created bool, err error)
	Update(ctx context.Context, id string, name *string, pinned *bool) (VaultEntry, error)
	Unregister(ctx context.Context, id string) (bool, error)
	Touch(ctx context.Context, id string) error
}

// NewHandoffRepoFunc is the constructor contract for storage.NewHandoffRepo.
type NewHandoffRepoFunc func(coord handoff.Coordinator) HandoffRepo

// NewSessionRepoFunc is the constructor contract for storage.NewSessionRepo.
type NewSessionRepoFunc func(mgr *session.Manager, workspaceRoot string) SessionRepo

// NewPolicyRepoFunc is the constructor contract for storage.NewPolicyRepo.
type NewPolicyRepoFunc func() PolicyRepo

// NewTrustPolicyRepoFunc is the constructor contract for storage.NewTrustPolicyRepo.
type NewTrustPolicyRepoFunc func(workspaceRoot string) TrustPolicyRepo

// NewWorkflowRepoFunc is the constructor contract for storage.NewWorkflowRepo.
type NewWorkflowRepoFunc func(workspaceRoot string) WorkflowRepo

// NewSemanticsRepoFunc is the constructor contract for storage.NewSemanticsRepo.
type NewSemanticsRepoFunc func(workspaceRoot string) SemanticsRepo

// NewFileReaderFunc is the constructor contract for storage.NewFileReader.
type NewFileReaderFunc func(workspaceRoot string) FileReader

// NewGitInspectorFunc is the constructor contract for storage.NewGitInspector.
type NewGitInspectorFunc func(workspaceRoot string) GitInspector

// NewPresetRepoFunc is the constructor contract for storage.NewPresetRepo.
type NewPresetRepoFunc func(filePath string) PresetRepo

// NewVaultRepoFunc is the constructor contract for storage.NewVaultRepo.
type NewVaultRepoFunc func(registryPath string) VaultRepo
