package contract

import (
	"context"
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
}

// SessionRepo abstracts active session queries and violation counter resets.
type SessionRepo interface {
	ListActive(ctx context.Context) ([]schema.SessionView, error)
	Get(ctx context.Context, id string) (*schema.SessionView, error)
	ResetViolations(ctx context.Context, id string) (schema.ResetViolationsResponse, error)
}

// PolicyRepo loads guardrail policy details for a workspace.
type PolicyRepo interface {
	LoadForWorkspace(workspaceRoot string) PolicySnapshot
}

// FileReader performs read-only, workspace-confined file reads.
type FileReader interface {
	ReadWorkspaceFile(ctx context.Context, relPath string) (schema.FileContentResponse, error)
}

// GitInspector retrieves uncommitted workspace diff summaries for approval review.
type GitInspector interface {
	DiffStat(ctx context.Context) schema.GitDiffStat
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

// NewFileReaderFunc is the constructor contract for storage.NewFileReader.
type NewFileReaderFunc func(workspaceRoot string) FileReader

// NewGitInspectorFunc is the constructor contract for storage.NewGitInspector.
type NewGitInspectorFunc func(workspaceRoot string) GitInspector

// NewPresetRepoFunc is the constructor contract for storage.NewPresetRepo.
type NewPresetRepoFunc func(filePath string) PresetRepo

// NewVaultRepoFunc is the constructor contract for storage.NewVaultRepo.
type NewVaultRepoFunc func(registryPath string) VaultRepo
