package storage

import (
	"context"
	"os/exec"
	"strings"
	"time"

	"guard/internal/adapters/web/contract"
	"guard/internal/adapters/web/contract/schema"
)

const defaultGitDiffTimeout = 2 * time.Second

type gitInspector struct {
	workspaceRoot string
	timeout       time.Duration
}

var _ contract.GitInspector = (*gitInspector)(nil)

// NewGitInspector creates a contract.GitInspector that runs git diff --stat without a shell.
func NewGitInspector(workspaceRoot string) contract.GitInspector {
	return &gitInspector{
		workspaceRoot: workspaceRoot,
		timeout:       defaultGitDiffTimeout,
	}
}

func (g *gitInspector) DiffStat(ctx context.Context) schema.GitDiffStat {
	root := strings.TrimSpace(g.workspaceRoot)
	if root == "" {
		return schema.GitDiffStat{Available: false}
	}
	if ctx == nil {
		ctx = context.Background()
	}

	runCtx, cancel := context.WithTimeout(ctx, g.timeout)
	defer cancel()

	// #nosec G204 -- Fixed git binary and static subcommand flags; workspaceRoot is passed as a single argument without a shell.
	cmd := exec.CommandContext(runCtx, "git", "-C", root, "diff", "--stat")
	out, err := cmd.Output()
	if err != nil {
		return schema.GitDiffStat{Available: false}
	}

	return parseGitDiffStat(string(out))
}

func parseGitDiffStat(raw string) schema.GitDiffStat {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return schema.GitDiffStat{
			Available: true,
			Summary:   "",
			Files:     []string{},
		}
	}

	lines := strings.Split(trimmed, "\n")
	files := make([]string, 0, len(lines))
	summary := ""
	for i, line := range lines {
		l := strings.TrimSpace(line)
		if l == "" {
			continue
		}
		if idx := strings.Index(l, "|"); idx >= 0 {
			filePath := strings.TrimSpace(l[:idx])
			if filePath != "" {
				files = append(files, filePath)
			}
			continue
		}
		if i == len(lines)-1 {
			summary = l
		}
	}

	return schema.GitDiffStat{
		Available: true,
		Summary:   summary,
		Files:     files,
	}
}
