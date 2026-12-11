// Command guard-web launches the standalone local HOTL web dashboard for Guard.
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"gopkg.in/yaml.v3"

	"guard/internal/adapters/web"
	"guard/internal/adapters/web/contract"
	"guard/internal/core"
	"guard/internal/hub/handoff"
	"guard/internal/hub/policy"
	"guard/internal/hub/session"
)

const defaultAddr = "127.0.0.1:8787"

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	fs := flag.NewFlagSet("guard-web", flag.ContinueOnError)
	addr := fs.String("addr", defaultAddr, "HTTP listen address (default loopback only)")
	noOpen := fs.Bool("no-open", false, "do not automatically open the dashboard URL in a browser")
	workspace := fs.String("workspace", "", "workspace root directory (defaults to current working directory)")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))

	wsRoot, err := resolveWorkspaceRoot(*workspace)
	if err != nil {
		logger.Error("failed to resolve workspace root", "error", err)
		return 1
	}

	warnIfNonLoopback(*addr, logger)

	sessMgr := session.NewManager("")
	coord, closeStore, err := openCoordinator(wsRoot, sessMgr, logger)
	if err != nil {
		logger.Error("failed to initialize handoff coordinator", "error", err)
		return 1
	}
	defer closeStore()

	srv, err := web.NewServer(contract.ServerConfig{
		Addr:           *addr,
		SessionManager: sessMgr,
		Coordinator:    coord,
		WorkspaceRoot:  wsRoot,
		Logger:         logger,
	})
	if err != nil {
		logger.Error("failed to create web server", "error", err)
		return 1
	}

	if !*noOpen {
		logger.Info("dashboard url", "url", fmt.Sprintf("http://%s", *addr))
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	if err := srv.Start(ctx); err != nil {
		logger.Error("guard-web exited with error", "error", err)
		return 1
	}
	logger.Info("guard-web stopped cleanly")
	return 0
}

func resolveWorkspaceRoot(explicit string) (string, error) {
	target := strings.TrimSpace(explicit)
	if target == "" {
		cwd, err := os.Getwd()
		if err != nil {
			return "", err
		}
		target = cwd
	}
	abs, err := filepath.Abs(target)
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		return resolved, nil
	}
	return abs, nil
}

func warnIfNonLoopback(addr string, logger *slog.Logger) {
	host, _, err := net.SplitHostPort(strings.TrimSpace(addr))
	if err != nil {
		logger.Warn("could not parse listen address host; ensure it is restricted to loopback", "addr", addr)
		return
	}
	if !isLoopbackHost(host) {
		logger.Warn("guard-web is bound to a non-loopback address; local workspace data may be exposed on the network", "addr", addr)
	}
}

func isLoopbackHost(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	if h == "localhost" || h == "127.0.0.1" || h == "::1" {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

func openCoordinator(wsRoot string, sessMgr *session.Manager, logger *slog.Logger) (handoff.Coordinator, func(), error) {
	dbPath := filepath.Join(wsRoot, ".guard", "state.db")
	boardDir := filepath.Join(wsRoot, ".guard", "board")

	store, err := handoff.NewSQLiteStore(dbPath)
	if err != nil {
		return nil, func() {}, err
	}
	closeStore := func() {
		if cerr := store.Close(); cerr != nil {
			logger.Warn("failed to close handoff sqlite store", "error", cerr)
		}
	}

	polRes := policy.LoadDetailed(wsRoot)
	knownModes := core.ExtractModes(polRes.Policy)
	trust := loadTrustPolicy(wsRoot)

	searchDirs := handoff.DefaultTemplateSearchDirs(wsRoot, trust.TemplateDir, "")
	renderer, err := handoff.NewTemplateRenderer(searchDirs)
	if err != nil {
		logger.Warn("configured handoff template_dir is invalid; falling back to built-in templates", "error", err)
		renderer, err = handoff.NewTemplateRenderer(nil)
		if err != nil {
			closeStore()
			return nil, func() {}, err
		}
	}

	board, err := handoff.NewMarkdownBoardWriterWithRenderer(boardDir, renderer)
	if err != nil {
		closeStore()
		return nil, func() {}, err
	}

	coord, err := handoff.NewCoordinatorWithRenderer(store, board, sessMgr, wsRoot, knownModes, trust, renderer)
	if err != nil {
		closeStore()
		return nil, func() {}, err
	}
	return coord, closeStore, nil
}

func loadTrustPolicy(wsRoot string) handoff.TrustPolicy {
	candidates := trustPolicyCandidates(wsRoot)
	for _, p := range candidates {
		// #nosec G304 -- Candidate paths are derived from GUARD_POLICY_PATH, workspace root, or user config dir.
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var raw struct {
			Handoff *handoff.TrustPolicy `yaml:"handoff"`
		}
		if err := yaml.Unmarshal(data, &raw); err != nil || raw.Handoff == nil {
			continue
		}
		tp := *raw.Handoff
		if !strings.Contains(string(data), "require_manual_if_scope_lock") {
			tp.RequireManualIfScopeLock = true
		}
		return tp
	}
	return handoff.TrustPolicy{RequireManualIfScopeLock: true}
}

func trustPolicyCandidates(wsRoot string) []string {
	var out []string
	seen := make(map[string]bool)
	add := func(p string) {
		trimmed := strings.TrimSpace(p)
		if trimmed == "" {
			return
		}
		cleaned := filepath.Clean(trimmed)
		if !seen[cleaned] {
			seen[cleaned] = true
			out = append(out, cleaned)
		}
	}

	if envPath := os.Getenv(policy.EnvPolicyPath); envPath != "" {
		add(envPath)
	}
	if wsRoot != "" {
		add(filepath.Join(wsRoot, policy.PolicyFileName))
		add(filepath.Join(wsRoot, ".agents", policy.PolicyFileName))
	}
	if home, err := os.UserHomeDir(); err == nil && strings.TrimSpace(home) != "" {
		add(filepath.Join(home, ".config", "guard", policy.PolicyFileName))
	}
	return out
}
