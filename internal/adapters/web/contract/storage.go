package contract

import (
	"context"

	"guard/internal/adapters/web/contract/schema"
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
