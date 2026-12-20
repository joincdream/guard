// Package web wires the storage, service, middleware, and API layers
// into the local HOTL guard-web HTTP server.
package web

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"guard/internal/adapters/web/contract"
	"guard/internal/adapters/web/internal/api"
	"guard/internal/adapters/web/internal/middleware"
	"guard/internal/adapters/web/internal/service"
	"guard/internal/adapters/web/internal/storage"
	"guard/internal/hub/handoff"
)

const (
	defaultListenAddr       = "127.0.0.1:8787"
	defaultPollInterval     = 500 * time.Millisecond
	serverReadHeaderTimeout = 5 * time.Second
	serverIdleTimeout       = 60 * time.Second
	serverMaxHeaderBytes    = 1 << 20 // 1 MiB
	serverShutdownTimeout   = 5 * time.Second
)

type server struct {
	addr    string
	logger  *slog.Logger
	vaults  contract.VaultManager
	handler http.Handler
}

var _ contract.Server = (*server)(nil)

// NewServer validates cfg and assembles the guard-web HTTP server.
func NewServer(cfg contract.ServerConfig) (contract.Server, error) {
	if cfg.SessionManager == nil {
		return nil, fmt.Errorf("%w: session manager is required", contract.ErrInvalidInput)
	}
	if cfg.Coordinator == nil && cfg.CoordinatorFactory == nil {
		return nil, fmt.Errorf("%w: handoff coordinator is required", contract.ErrInvalidInput)
	}
	wsRoot := strings.TrimSpace(cfg.WorkspaceRoot)
	if wsRoot == "" {
		return nil, fmt.Errorf("%w: workspace root is required", contract.ErrInvalidInput)
	}

	addr := strings.TrimSpace(cfg.Addr)
	if addr == "" {
		addr = defaultListenAddr
	}
	pollInterval := cfg.PollInterval
	if pollInterval <= 0 {
		pollInterval = defaultPollInterval
	}
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}

	presetsPath, err := resolvePresetsPath(cfg.ApprovePresetsPath)
	if err != nil {
		return nil, err
	}

	vaultRepo := storage.NewVaultRepo(cfg.VaultRegistryPath)
	defaultRoot := vaultRepo.NormalizePath(wsRoot)
	globalSessions := storage.NewSessionRepo(cfg.SessionManager, "")
	presetSvc := service.NewPresetService(storage.NewPresetRepo(presetsPath))

	vaultMgr, err := service.NewVaultManager(contract.VaultManagerConfig{
		DefaultWorkspaceRoot: defaultRoot,
		PersistDefaultVault:  cfg.HasValidWorkspace,
		Vaults:               vaultRepo,
		GlobalSessions:       globalSessions,
		OpenVaultRepos:       buildOpenVaultReposFunc(cfg, vaultRepo, defaultRoot),
		PollInterval:         pollInterval,
		Logger:               logger,
	})
	if err != nil {
		return nil, err
	}

	mws := middleware.NewMiddlewareSet(logger)
	handler := api.NewRouter(contract.RouterConfig{
		Vaults:        vaultMgr,
		Presets:       presetSvc,
		Middlewares:   mws,
		StaticHandler: newStaticHandler(),
	})

	return &server{
		addr:    addr,
		logger:  logger,
		vaults:  vaultMgr,
		handler: handler,
	}, nil
}

func resolvePresetsPath(explicit string) (string, error) {
	if presetsPath := strings.TrimSpace(explicit); presetsPath != "" {
		return presetsPath, nil
	}
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return "", fmt.Errorf("resolve home dir for approve presets: %w", err)
	}
	return filepath.Join(home, ".guard", "approve-presets.json"), nil
}

func buildOpenVaultReposFunc(
	cfg contract.ServerConfig,
	vaultRepo contract.VaultRepo,
	defaultRoot string,
) func(workspaceRoot string) (contract.VaultRepos, func(), error) {
	return func(targetRoot string) (contract.VaultRepos, func(), error) {
		normalized := vaultRepo.NormalizePath(targetRoot)
		if normalized == "" {
			return contract.VaultRepos{}, nil, fmt.Errorf("%w: invalid workspace path", contract.ErrInvalidInput)
		}

		var (
			coord   handoff.Coordinator
			cleanup func()
			err     error
		)
		switch {
		case normalized == defaultRoot && cfg.Coordinator != nil:
			coord = cfg.Coordinator
			cleanup = func() {}
		case cfg.CoordinatorFactory != nil:
			if vaultRepo.HasHandoffStore(normalized) {
				coord, cleanup, err = cfg.CoordinatorFactory(normalized)
				if err != nil {
					return contract.VaultRepos{}, nil, err
				}
			} else {
				lazy := newLazyCoordinator(normalized, vaultRepo, cfg.CoordinatorFactory)
				coord = lazy
				cleanup = lazy.close
			}
		default:
			return contract.VaultRepos{}, nil, fmt.Errorf("%w: dynamic vault coordinator factory is not configured", contract.ErrInvalidInput)
		}

		return contract.VaultRepos{
			Handoffs:    storage.NewHandoffRepo(coord),
			Sessions:    storage.NewSessionRepo(cfg.SessionManager, normalized),
			Policies:    storage.NewPolicyRepo(),
			TrustPolicy: storage.NewTrustPolicyRepo(normalized),
			Workflow:    storage.NewWorkflowRepo(normalized),
			Semantics:   storage.NewSemanticsRepo(normalized),
			Files:       storage.NewFileReader(normalized),
			Git:         storage.NewGitInspector(normalized),
		}, cleanup, nil
	}
}

type lazyCoordinator struct {
	wsRoot    string
	vaultRepo contract.VaultRepo
	factory   func(string) (handoff.Coordinator, func(), error)

	mu      sync.Mutex
	coord   handoff.Coordinator
	cleanup func()
	closed  bool
}

var _ handoff.Coordinator = (*lazyCoordinator)(nil)

func newLazyCoordinator(
	wsRoot string,
	vaultRepo contract.VaultRepo,
	factory func(string) (handoff.Coordinator, func(), error),
) *lazyCoordinator {
	return &lazyCoordinator{
		wsRoot:    wsRoot,
		vaultRepo: vaultRepo,
		factory:   factory,
	}
}

func (c *lazyCoordinator) getForRead() (handoff.Coordinator, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return nil, fmt.Errorf("%w: vault coordinator closed", contract.ErrInvalidInput)
	}
	if c.coord != nil {
		return c.coord, nil
	}
	if !c.vaultRepo.HasHandoffStore(c.wsRoot) {
		return nil, nil
	}
	coord, cleanup, err := c.factory(c.wsRoot)
	if err != nil {
		return nil, err
	}
	c.coord = coord
	c.cleanup = cleanup
	return coord, nil
}

func (c *lazyCoordinator) getForWrite() (handoff.Coordinator, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return nil, fmt.Errorf("%w: vault coordinator closed", contract.ErrInvalidInput)
	}
	if c.coord != nil {
		return c.coord, nil
	}
	coord, cleanup, err := c.factory(c.wsRoot)
	if err != nil {
		return nil, err
	}
	c.coord = coord
	c.cleanup = cleanup
	return coord, nil
}

func (c *lazyCoordinator) close() {
	c.mu.Lock()
	c.closed = true
	fn := c.cleanup
	c.coord = nil
	c.cleanup = nil
	c.mu.Unlock()
	if fn != nil {
		fn()
	}
}

func (c *lazyCoordinator) Send(ctx context.Context, req handoff.SendRequest) (handoff.HandoffItem, error) {
	coord, err := c.getForWrite()
	if err != nil {
		return handoff.HandoffItem{}, err
	}
	return coord.Send(ctx, req)
}

func (c *lazyCoordinator) Approve(ctx context.Context, id, comment, actor string) (handoff.ApproveResult, error) {
	coord, err := c.getForWrite()
	if err != nil {
		return handoff.ApproveResult{}, err
	}
	return coord.Approve(ctx, id, comment, actor)
}

func (c *lazyCoordinator) Reject(ctx context.Context, id, reason, actor string) (handoff.RejectResult, error) {
	coord, err := c.getForWrite()
	if err != nil {
		return handoff.RejectResult{}, err
	}
	return coord.Reject(ctx, id, reason, actor)
}

func (c *lazyCoordinator) Inbox(ctx context.Context, mode, sessionID string) ([]handoff.HandoffItem, error) {
	coord, err := c.getForRead()
	if err != nil || coord == nil {
		return []handoff.HandoffItem{}, err
	}
	return coord.Inbox(ctx, mode, sessionID)
}

func (c *lazyCoordinator) SyncSessionScope(ctx context.Context, mode, sessionID string) error {
	coord, err := c.getForWrite()
	if err != nil {
		return err
	}
	return coord.SyncSessionScope(ctx, mode, sessionID)
}

func (c *lazyCoordinator) CloseThread(ctx context.Context, rootID, actor string) (handoff.ThreadState, error) {
	coord, err := c.getForWrite()
	if err != nil {
		return handoff.ThreadState{}, err
	}
	return coord.CloseThread(ctx, rootID, actor)
}

func (c *lazyCoordinator) ReopenThread(ctx context.Context, rootID, actor string) (handoff.ThreadState, error) {
	coord, err := c.getForWrite()
	if err != nil {
		return handoff.ThreadState{}, err
	}
	return coord.ReopenThread(ctx, rootID, actor)
}

func (c *lazyCoordinator) DeleteThread(ctx context.Context, rootID string) error {
	coord, err := c.getForWrite()
	if err != nil {
		return err
	}
	return coord.DeleteThread(ctx, rootID)
}

func (c *lazyCoordinator) DeleteMessage(ctx context.Context, id string) (string, error) {
	coord, err := c.getForWrite()
	if err != nil {
		return "", err
	}
	return coord.DeleteMessage(ctx, id)
}

func (c *lazyCoordinator) GetThreadState(ctx context.Context, rootID string) (*handoff.ThreadState, error) {
	coord, err := c.getForRead()
	if err != nil {
		return nil, err
	}
	if coord == nil {
		return nil, handoff.ErrNotFound
	}
	return coord.GetThreadState(ctx, rootID)
}

func (c *lazyCoordinator) ListThreadStates(ctx context.Context) (map[string]handoff.ThreadState, error) {
	coord, err := c.getForRead()
	if err != nil || coord == nil {
		return map[string]handoff.ThreadState{}, err
	}
	return coord.ListThreadStates(ctx)
}

func (c *lazyCoordinator) Get(ctx context.Context, id string) (*handoff.HandoffItem, error) {
	coord, err := c.getForRead()
	if err != nil {
		return nil, err
	}
	if coord == nil {
		return nil, handoff.ErrNotFound
	}
	return coord.Get(ctx, id)
}

func (c *lazyCoordinator) List(ctx context.Context, filter handoff.ListFilter) ([]handoff.HandoffItem, error) {
	coord, err := c.getForRead()
	if err != nil || coord == nil {
		return []handoff.HandoffItem{}, err
	}
	return coord.List(ctx, filter)
}

func (s *server) Handler() http.Handler {
	return s.handler
}

func (s *server) Start(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}

	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp", s.addr)
	if err != nil {
		return fmt.Errorf("listen %s: %w", s.addr, err)
	}

	brokerCtx, cancelBroker := context.WithCancel(ctx)
	brokerDone := make(chan struct{})
	go func() {
		defer close(brokerDone)
		s.vaults.Start(brokerCtx)
	}()

	httpSrv := &http.Server{
		Handler:           s.handler,
		ReadHeaderTimeout: serverReadHeaderTimeout,
		IdleTimeout:       serverIdleTimeout,
		MaxHeaderBytes:    serverMaxHeaderBytes,
		// WriteTimeout is intentionally 0 to support long-lived SSE streams;
		// non-SSE handlers enforce per-request context timeouts.
	}

	serveErr := make(chan error, 1)
	go func() {
		if err := httpSrv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serveErr <- err
		}
		close(serveErr)
	}()

	s.logger.Info("guard-web listening", "addr", ln.Addr().String())

	select {
	case err := <-serveErr:
		cancelBroker()
		<-brokerDone
		s.vaults.Close()
		return err
	case <-ctx.Done():
		cancelBroker()
		shutdownCtx, cancelShutdown := context.WithTimeout(context.Background(), serverShutdownTimeout)
		defer cancelShutdown()
		shutdownErr := httpSrv.Shutdown(shutdownCtx)
		<-brokerDone
		s.vaults.Close()
		if sErr := <-serveErr; sErr != nil && shutdownErr == nil {
			shutdownErr = sErr
		}
		return shutdownErr
	}
}
