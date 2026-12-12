package contract

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"guard/internal/hub/handoff"
	"guard/internal/hub/session"
)

// ServerConfig configures the local HOTL guard-web dashboard server.
type ServerConfig struct {
	Addr               string                                                          // Default: "127.0.0.1:8787"
	SessionManager     *session.Manager                                                // Required
	Coordinator        handoff.Coordinator                                             // Required (default workspace coordinator)
	WorkspaceRoot      string                                                          // Required (default workspace path)
	HasValidWorkspace  bool                                                            // Optional; when true, registers WorkspaceRoot in workspaces.json
	VaultRegistryPath  string                                                          // Optional; defaults to <home>/.guard/workspaces.json
	CoordinatorFactory func(workspaceRoot string) (handoff.Coordinator, func(), error) // Optional; opens dynamic per-vault handoff coordinators
	ApprovePresetsPath string                                                          // Optional; defaults to <home>/.guard/approve-presets.json
	PollInterval       time.Duration                                                   // Default: 500ms
	Logger             *slog.Logger                                                    // Optional; defaults to slog.Default()
}

// Server defines the lifecycle and HTTP handler contract for guard-web.
type Server interface {
	// Start binds the listener and blocks until ctx is cancelled or a fatal error occurs.
	Start(ctx context.Context) error
	// Handler returns the root http.Handler for httptest unit/integration testing.
	Handler() http.Handler
}

// NewServerFunc is the constructor contract for internal/adapters/web.NewServer.
type NewServerFunc func(cfg ServerConfig) (Server, error)
