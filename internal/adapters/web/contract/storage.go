package contract

import (
	"context"

	"guard/internal/adapters/web/contract/schema"
	"guard/internal/hub/handoff"
	"guard/internal/hub/session"
)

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
	Reject(ctx context.Context, id, reason, actor string) (schema.Message, error)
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

// NewHandoffRepoFunc is the constructor contract for storage.NewHandoffRepo.
type NewHandoffRepoFunc func(coord handoff.Coordinator) HandoffRepo

// NewSessionRepoFunc is the constructor contract for storage.NewSessionRepo.
type NewSessionRepoFunc func(mgr *session.Manager) SessionRepo

// NewPolicyRepoFunc is the constructor contract for storage.NewPolicyRepo.
type NewPolicyRepoFunc func() PolicyRepo

// NewFileReaderFunc is the constructor contract for storage.NewFileReader.
type NewFileReaderFunc func(workspaceRoot string) FileReader

// NewGitInspectorFunc is the constructor contract for storage.NewGitInspector.
type NewGitInspectorFunc func(workspaceRoot string) GitInspector

// NewPresetRepoFunc is the constructor contract for storage.NewPresetRepo.
type NewPresetRepoFunc func(filePath string) PresetRepo
