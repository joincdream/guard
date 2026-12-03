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
	Ask(ctx context.Context, parentID string, req schema.AskMessageRequest, actor string) (schema.AskMessageResponse, error)
	Reply(ctx context.Context, id string, req schema.ReplyMessageRequest, actor string) (schema.ReplyMessageResponse, error)
	Resolve(ctx context.Context, id string, req schema.ResolveMessageRequest, actor string) (schema.ResolveMessageResponse, error)
	Approve(ctx context.Context, id, actor string) (schema.ApproveMessageResponse, error)
	Reject(ctx context.Context, id, reason, actor string) (schema.Message, error)
	Cancel(ctx context.Context, id, reason, actor string) (schema.Message, error)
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
