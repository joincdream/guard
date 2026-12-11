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
	"time"

	"guard/internal/adapters/web/contract"
	"guard/internal/adapters/web/internal/api"
	"guard/internal/adapters/web/internal/middleware"
	"guard/internal/adapters/web/internal/service"
	"guard/internal/adapters/web/internal/storage"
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
	broker  contract.EventBroker
	handler http.Handler
}

var _ contract.Server = (*server)(nil)

// NewServer validates cfg and assembles the guard-web HTTP server.
func NewServer(cfg contract.ServerConfig) (contract.Server, error) {
	if cfg.SessionManager == nil {
		return nil, fmt.Errorf("%w: session manager is required", contract.ErrInvalidInput)
	}
	if cfg.Coordinator == nil {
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

	presetsPath := strings.TrimSpace(cfg.ApprovePresetsPath)
	if presetsPath == "" {
		home, err := os.UserHomeDir()
		if err != nil || strings.TrimSpace(home) == "" {
			return nil, fmt.Errorf("resolve home dir for approve presets: %w", err)
		}
		presetsPath = filepath.Join(home, ".guard", "approve-presets.json")
	}

	handoffRepo := storage.NewHandoffRepo(cfg.Coordinator)
	sessionRepo := storage.NewSessionRepo(cfg.SessionManager)
	policyRepo := storage.NewPolicyRepo()
	fileReader := storage.NewFileReader(wsRoot)
	gitInspector := storage.NewGitInspector(wsRoot)
	presetRepo := storage.NewPresetRepo(presetsPath)

	broker := service.NewEventBroker(handoffRepo, sessionRepo, pollInterval, logger)
	threadSvc := service.NewThreadService(wsRoot, handoffRepo, sessionRepo, fileReader, gitInspector, broker)
	sessionSvc := service.NewSessionService(wsRoot, sessionRepo, handoffRepo, policyRepo, broker)
	fileSvc := service.NewFileService(fileReader)
	presetSvc := service.NewPresetService(presetRepo)

	mws := middleware.NewMiddlewareSet(logger)
	handler := api.NewRouter(contract.RouterConfig{
		Threads:       threadSvc,
		Sessions:      sessionSvc,
		Files:         fileSvc,
		Presets:       presetSvc,
		Events:        broker,
		Middlewares:   mws,
		StaticHandler: newStaticHandler(),
	})

	return &server{
		addr:    addr,
		logger:  logger,
		broker:  broker,
		handler: handler,
	}, nil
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
		s.broker.Start(brokerCtx)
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
		return err
	case <-ctx.Done():
		cancelBroker()
		shutdownCtx, cancelShutdown := context.WithTimeout(context.Background(), serverShutdownTimeout)
		defer cancelShutdown()
		shutdownErr := httpSrv.Shutdown(shutdownCtx)
		<-brokerDone
		if sErr := <-serveErr; sErr != nil && shutdownErr == nil {
			shutdownErr = sErr
		}
		return shutdownErr
	}
}
