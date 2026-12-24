package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"guard/internal/adapters/web/contract"
	"guard/internal/adapters/web/contract/schema"
)

const (
	defaultVaultPollInterval = 500 * time.Millisecond
	vaultSubBufferSize       = 16
)

type vaultRuntime struct {
	id            string
	workspaceRoot string
	handoffs      contract.HandoffRepo
	threads       contract.ThreadService
	sessions      contract.SessionService
	trustPolicy   contract.TrustPolicyService
	workflow      contract.WorkflowService
	semantics     contract.SemanticsService
	files         contract.FileService
	events        contract.EventBroker

	brokerCancel context.CancelFunc
	brokerDone   chan struct{}
	closeRepos   func()
	closeOnce    sync.Once
}

var _ contract.VaultRuntime = (*vaultRuntime)(nil)

func (rt *vaultRuntime) VaultID() string                          { return rt.id }
func (rt *vaultRuntime) WorkspaceRoot() string                    { return rt.workspaceRoot }
func (rt *vaultRuntime) Threads() contract.ThreadService          { return rt.threads }
func (rt *vaultRuntime) Sessions() contract.SessionService        { return rt.sessions }
func (rt *vaultRuntime) TrustPolicy() contract.TrustPolicyService { return rt.trustPolicy }
func (rt *vaultRuntime) Workflow() contract.WorkflowService       { return rt.workflow }
func (rt *vaultRuntime) Semantics() contract.SemanticsService     { return rt.semantics }
func (rt *vaultRuntime) Files() contract.FileService              { return rt.files }
func (rt *vaultRuntime) Events() contract.EventBroker             { return rt.events }

func (rt *vaultRuntime) startBroker(baseCtx context.Context) {
	if rt.brokerCancel != nil {
		return
	}
	brokerCtx, brokerCancel := context.WithCancel(baseCtx)
	brokerDone := make(chan struct{})
	rt.brokerCancel = brokerCancel
	rt.brokerDone = brokerDone
	go func() {
		defer close(brokerDone)
		rt.events.Start(brokerCtx)
	}()
}

func (rt *vaultRuntime) close() {
	rt.closeOnce.Do(func() {
		if rt.brokerCancel != nil {
			rt.brokerCancel()
		}
		if rt.brokerDone != nil {
			<-rt.brokerDone
		}
		if rt.closeRepos != nil {
			rt.closeRepos()
		}
	})
}

type vaultManager struct {
	defaultRoot    string
	defaultID      string
	vaults         contract.VaultRepo
	globalSessions contract.SessionRepo
	openVaultRepos func(workspaceRoot string) (contract.VaultRepos, func(), error)
	pollInterval   time.Duration
	logger         *slog.Logger

	mu       sync.Mutex
	runtimes map[string]*vaultRuntime
	baseCtx  context.Context
	started  bool
	closed   bool

	subMu       sync.Mutex
	subscribers map[uint64]chan schema.SSEEvent
	subClosed   bool
	nextSubID   uint64
	lastDigest  string
}

var _ contract.VaultManager = (*vaultManager)(nil)

// NewVaultManager creates a contract.VaultManager using pure contract dependencies.
func NewVaultManager(cfg contract.VaultManagerConfig) (contract.VaultManager, error) {
	if cfg.Vaults == nil {
		return nil, fmt.Errorf("%w: vault repo is required", contract.ErrInvalidInput)
	}
	if cfg.OpenVaultRepos == nil {
		return nil, fmt.Errorf("%w: open vault repos callback is required", contract.ErrInvalidInput)
	}
	defaultRoot := cfg.Vaults.NormalizePath(cfg.DefaultWorkspaceRoot)
	if defaultRoot == "" {
		return nil, fmt.Errorf("%w: default workspace root is required", contract.ErrInvalidInput)
	}
	defaultID := cfg.Vaults.VaultID(defaultRoot)
	if defaultID == "" {
		return nil, fmt.Errorf("%w: invalid default workspace root", contract.ErrInvalidInput)
	}

	pollInterval := cfg.PollInterval
	if pollInterval <= 0 {
		pollInterval = defaultVaultPollInterval
	}
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}

	if cfg.PersistDefaultVault {
		ctx := context.Background()
		if _, err := cfg.Vaults.Get(ctx, defaultID); errors.Is(err, contract.ErrNotFound) {
			if _, _, regErr := cfg.Vaults.Register(ctx, defaultRoot, "", false); regErr != nil {
				logger.Warn("failed to auto-register default vault", "workspace", defaultRoot, "error", regErr)
			}
		}
	}

	return &vaultManager{
		defaultRoot:    defaultRoot,
		defaultID:      defaultID,
		vaults:         cfg.Vaults,
		globalSessions: cfg.GlobalSessions,
		openVaultRepos: cfg.OpenVaultRepos,
		pollInterval:   pollInterval,
		logger:         logger,
		runtimes:       make(map[string]*vaultRuntime),
		baseCtx:        context.Background(),
		subscribers:    make(map[uint64]chan schema.SSEEvent),
	}, nil
}

func (m *vaultManager) DefaultVaultID() string {
	return m.defaultID
}

func (m *vaultManager) ListVaults(ctx context.Context) (schema.VaultListResponse, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	entries, err := m.vaults.List(ctx)
	if err != nil {
		return schema.VaultListResponse{}, err
	}

	byID := make(map[string]*schema.VaultSummary, len(entries)+2)
	for _, entry := range entries {
		var lastOpened *time.Time
		if !entry.LastOpenedAt.IsZero() {
			ts := entry.LastOpenedAt
			lastOpened = &ts
		}
		byID[entry.ID] = &schema.VaultSummary{
			ID:           entry.ID,
			Name:         entry.Name,
			Path:         entry.Path,
			Source:       schema.VaultSourceRegistered,
			Pinned:       entry.Pinned,
			IsDefault:    entry.ID == m.defaultID,
			Removable:    true,
			LastOpenedAt: lastOpened,
		}
	}

	m.mergeActiveSessions(ctx, byID)

	if def, exists := byID[m.defaultID]; exists {
		def.IsDefault = true
	} else {
		byID[m.defaultID] = &schema.VaultSummary{
			ID:        m.defaultID,
			Name:      filepath.Base(m.defaultRoot),
			Path:      m.defaultRoot,
			Source:    schema.VaultSourceDefault,
			IsDefault: true,
			Removable: false,
		}
	}

	vaults := make([]schema.VaultSummary, 0, len(byID))
	for _, item := range byID {
		item.PendingApprovalCount = m.countPendingApprovals(ctx, item.ID, item.Path)
		vaults = append(vaults, *item)
	}

	sortVaultSummaries(vaults)

	return schema.VaultListResponse{
		DefaultVaultID: m.defaultID,
		Vaults:         vaults,
	}, nil
}

func (m *vaultManager) mergeActiveSessions(ctx context.Context, byID map[string]*schema.VaultSummary) {
	if m.globalSessions == nil {
		return
	}
	activeSessions, sessErr := m.globalSessions.ListActive(ctx)
	if sessErr != nil {
		m.logger.Warn("failed to list global sessions for vault summary", "error", sessErr)
		return
	}
	for _, sess := range activeSessions {
		canonical := m.vaults.NormalizePath(sess.Workspace)
		if canonical == "" {
			continue
		}
		vid := m.vaults.VaultID(canonical)
		if vid == "" {
			continue
		}
		item, exists := byID[vid]
		if !exists {
			item = &schema.VaultSummary{
				ID:        vid,
				Name:      filepath.Base(canonical),
				Path:      canonical,
				Source:    schema.VaultSourceActiveSession,
				IsDefault: vid == m.defaultID,
				Removable: false,
			}
			byID[vid] = item
		}
		item.ActiveSessions++
		if sess.ViolationCount > 0 {
			item.BlockedSessions++
		}
	}
}

func (m *vaultManager) GetVault(ctx context.Context, vaultID string) (schema.VaultSummary, error) {
	target := strings.TrimSpace(vaultID)
	if target == "" {
		return schema.VaultSummary{}, fmt.Errorf("%w: vault id is required", contract.ErrInvalidInput)
	}
	list, err := m.ListVaults(ctx)
	if err != nil {
		return schema.VaultSummary{}, err
	}
	for _, v := range list.Vaults {
		if v.ID == target {
			return v, nil
		}
	}
	return schema.VaultSummary{}, fmt.Errorf("%w: vault %s", contract.ErrNotFound, target)
}

func (m *vaultManager) RegisterVault(ctx context.Context, req schema.RegisterVaultRequest) (schema.VaultSummary, bool, error) {
	if err := req.Validate(); err != nil {
		return schema.VaultSummary{}, false, fmt.Errorf("%w: %v", contract.ErrInvalidInput, err)
	}
	entry, created, err := m.vaults.Register(ctx, req.Path, req.Name, req.Pinned)
	if err != nil {
		return schema.VaultSummary{}, false, err
	}
	summary, err := m.GetVault(ctx, entry.ID)
	if err != nil {
		return schema.VaultSummary{}, created, err
	}
	m.broadcastCurrentVaults(ctx)
	return summary, created, nil
}

func (m *vaultManager) UpdateVault(ctx context.Context, vaultID string, req schema.UpdateVaultRequest) (schema.VaultSummary, error) {
	if err := req.Validate(); err != nil {
		return schema.VaultSummary{}, fmt.Errorf("%w: %v", contract.ErrInvalidInput, err)
	}
	target := strings.TrimSpace(vaultID)
	if target == "" {
		return schema.VaultSummary{}, fmt.Errorf("%w: vault id is required", contract.ErrInvalidInput)
	}

	_, err := m.vaults.Update(ctx, target, req.Name, req.Pinned)
	if err != nil {
		if !errors.Is(err, contract.ErrNotFound) {
			return schema.VaultSummary{}, err
		}
		// Promote an active_session or default vault into the persistent registry on update.
		existing, findErr := m.GetVault(ctx, target)
		if findErr != nil {
			return schema.VaultSummary{}, findErr
		}
		name := existing.Name
		if req.Name != nil {
			name = *req.Name
		}
		pinned := existing.Pinned
		if req.Pinned != nil {
			pinned = *req.Pinned
		}
		if _, _, regErr := m.vaults.Register(ctx, existing.Path, name, pinned); regErr != nil {
			return schema.VaultSummary{}, regErr
		}
	}

	summary, err := m.GetVault(ctx, target)
	if err != nil {
		return schema.VaultSummary{}, err
	}
	m.broadcastCurrentVaults(ctx)
	return summary, nil
}

func (m *vaultManager) UnregisterVault(ctx context.Context, vaultID string) (schema.DeleteResponse, error) {
	target := strings.TrimSpace(vaultID)
	if target == "" {
		return schema.DeleteResponse{}, fmt.Errorf("%w: vault id is required", contract.ErrInvalidInput)
	}

	removed, err := m.vaults.Unregister(ctx, target)
	if err != nil {
		return schema.DeleteResponse{}, err
	}
	if !removed {
		if _, findErr := m.GetVault(ctx, target); findErr == nil {
			return schema.DeleteResponse{}, fmt.Errorf("%w: vault %s is not removable", contract.ErrInvalidInput, target)
		}
		return schema.DeleteResponse{}, fmt.Errorf("%w: vault %s", contract.ErrNotFound, target)
	}

	if target != m.defaultID {
		m.closeRuntime(target)
	}

	m.broadcastCurrentVaults(ctx)
	return schema.DeleteResponse{DeletedID: target}, nil
}

func (m *vaultManager) Resolve(ctx context.Context, vaultID string) (contract.VaultRuntime, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	target := strings.TrimSpace(vaultID)
	if target == "" {
		target = m.defaultID
	}

	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return nil, fmt.Errorf("%w: vault manager closed", contract.ErrInvalidInput)
	}
	if rt, ok := m.runtimes[target]; ok {
		m.mu.Unlock()
		return rt, nil
	}
	m.mu.Unlock()

	wsPath, err := m.lookupVaultPath(ctx, target)
	if err != nil {
		return nil, err
	}

	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return nil, fmt.Errorf("%w: vault manager closed", contract.ErrInvalidInput)
	}
	if rt, ok := m.runtimes[target]; ok {
		m.mu.Unlock()
		return rt, nil
	}

	repos, closeRepos, err := m.openVaultRepos(wsPath)
	if err != nil {
		m.mu.Unlock()
		return nil, err
	}

	broker := NewEventBrokerWithWorkflow(repos.Handoffs, repos.Sessions, repos.Workflow, m.pollInterval, m.logger)
	threads := NewThreadServiceWithRepos(wsPath, repos, broker)
	sessions := NewSessionService(wsPath, repos.Sessions, repos.Handoffs, repos.Policies, broker)
	trustPolicy := NewTrustPolicyService(repos.TrustPolicy, broker)
	workflow := NewWorkflowService(repos.Workflow, broker)
	semantics := NewSemanticsService(repos.Semantics, broker)
	files := NewFileService(repos.Files)

	rt := &vaultRuntime{
		id:            target,
		workspaceRoot: wsPath,
		handoffs:      repos.Handoffs,
		threads:       threads,
		sessions:      sessions,
		trustPolicy:   trustPolicy,
		workflow:      workflow,
		semantics:     semantics,
		files:         files,
		events:        broker,
		closeRepos:    closeRepos,
	}
	if m.started {
		rt.startBroker(m.baseCtx)
	}
	m.runtimes[target] = rt
	m.mu.Unlock()

	if touchErr := m.vaults.Touch(ctx, target); touchErr != nil && !errors.Is(touchErr, contract.ErrNotFound) {
		m.logger.Warn("failed to touch vault timestamp", "vault_id", target, "error", touchErr)
	}
	return rt, nil
}

func (m *vaultManager) SubscribeVaultUpdates() (<-chan schema.SSEEvent, func()) {
	m.subMu.Lock()
	if m.subClosed {
		m.subMu.Unlock()
		ch := make(chan schema.SSEEvent)
		close(ch)
		return ch, func() {}
	}
	ch := make(chan schema.SSEEvent, vaultSubBufferSize)
	m.nextSubID++
	id := m.nextSubID
	m.subscribers[id] = ch
	m.subMu.Unlock()

	unsub := func() {
		m.subMu.Lock()
		if existing, ok := m.subscribers[id]; ok {
			delete(m.subscribers, id)
			close(existing)
		}
		m.subMu.Unlock()
	}
	return ch, unsub
}

func (m *vaultManager) Start(ctx context.Context) {
	if ctx == nil {
		ctx = context.Background()
	}
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	m.started = true
	m.baseCtx = ctx
	for _, rt := range m.runtimes {
		rt.startBroker(m.baseCtx)
	}
	m.mu.Unlock()

	m.pollOnce(ctx)

	ticker := time.NewTicker(m.pollInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			m.closeSubscribers()
			return
		case <-ticker.C:
			m.pollOnce(ctx)
		}
	}
}

func (m *vaultManager) Close() {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	m.closed = true
	toClose := make([]*vaultRuntime, 0, len(m.runtimes))
	for id, rt := range m.runtimes {
		toClose = append(toClose, rt)
		delete(m.runtimes, id)
	}
	m.mu.Unlock()

	for _, rt := range toClose {
		rt.close()
	}
	m.closeSubscribers()
}

func (m *vaultManager) pollOnce(ctx context.Context) {
	resp, err := m.ListVaults(ctx)
	if err != nil {
		return
	}
	m.pruneInactiveRuntimes(resp.Vaults)
	m.publishIfChanged(resp)
}

func (m *vaultManager) broadcastCurrentVaults(ctx context.Context) {
	resp, err := m.ListVaults(ctx)
	if err != nil {
		return
	}
	m.publishIfChanged(resp)
}

func (m *vaultManager) publishIfChanged(resp schema.VaultListResponse) {
	raw, err := json.Marshal(resp)
	if err != nil {
		return
	}
	digest := string(raw)

	m.subMu.Lock()
	if digest == m.lastDigest {
		m.subMu.Unlock()
		return
	}
	m.lastDigest = digest
	ev := schema.SSEEvent{
		Type: schema.SSEEventVaultsUpdated,
		Data: resp,
	}
	for _, ch := range m.subscribers {
		select {
		case ch <- ev:
		default:
		}
	}
	m.subMu.Unlock()
}

func (m *vaultManager) closeSubscribers() {
	m.subMu.Lock()
	m.subClosed = true
	for id, ch := range m.subscribers {
		delete(m.subscribers, id)
		close(ch)
	}
	m.subMu.Unlock()
}

func (m *vaultManager) closeRuntime(vaultID string) {
	m.mu.Lock()
	rt, ok := m.runtimes[vaultID]
	if ok {
		delete(m.runtimes, vaultID)
	}
	m.mu.Unlock()
	if ok && rt != nil {
		rt.close()
	}
}

func (m *vaultManager) pruneInactiveRuntimes(liveVaults []schema.VaultSummary) {
	liveSet := make(map[string]struct{}, len(liveVaults))
	for _, v := range liveVaults {
		liveSet[v.ID] = struct{}{}
	}

	var stale []*vaultRuntime
	m.mu.Lock()
	for id, rt := range m.runtimes {
		if id == m.defaultID {
			continue
		}
		if _, ok := liveSet[id]; !ok {
			stale = append(stale, rt)
			delete(m.runtimes, id)
		}
	}
	m.mu.Unlock()

	for _, rt := range stale {
		rt.close()
	}
}

func (m *vaultManager) lookupVaultPath(ctx context.Context, vaultID string) (string, error) {
	if vaultID == m.defaultID {
		return m.defaultRoot, nil
	}
	if entry, err := m.vaults.Get(ctx, vaultID); err == nil && entry != nil {
		return entry.Path, nil
	}
	if m.globalSessions != nil {
		sessions, err := m.globalSessions.ListActive(ctx)
		if err == nil {
			for _, sess := range sessions {
				canonical := m.vaults.NormalizePath(sess.Workspace)
				if canonical != "" && m.vaults.VaultID(canonical) == vaultID {
					return canonical, nil
				}
			}
		}
	}
	return "", fmt.Errorf("%w: vault %s", contract.ErrNotFound, vaultID)
}

func (m *vaultManager) countPendingApprovals(ctx context.Context, vaultID, wsPath string) int {
	m.mu.Lock()
	rt := m.runtimes[vaultID]
	m.mu.Unlock()

	if rt != nil && rt.handoffs != nil {
		return countPendingInRepo(ctx, rt.handoffs)
	}

	// Lazy DB guard: never open/create .guard/state.db when the store file does not exist.
	if !m.vaults.HasHandoffStore(wsPath) {
		return 0
	}

	repos, closeRepos, err := m.openVaultRepos(wsPath)
	if err != nil {
		return 0
	}
	defer func() {
		if closeRepos != nil {
			closeRepos()
		}
	}()
	return countPendingInRepo(ctx, repos.Handoffs)
}

func countPendingInRepo(ctx context.Context, repo contract.HandoffRepo) int {
	if repo == nil {
		return 0
	}
	msgs, err := repo.List(ctx, "")
	if err != nil {
		return 0
	}
	states, err := repo.ListThreadStates(ctx)
	if err != nil {
		states = nil
	}
	count := 0
	for _, msg := range filterOpenThreadMessages(msgs, states) {
		if msg.Status == statusPendingApproval {
			count++
		}
	}
	return count
}

func sortVaultSummaries(vaults []schema.VaultSummary) {
	sort.Slice(vaults, func(i, j int) bool {
		if vaults[i].Pinned != vaults[j].Pinned {
			return vaults[i].Pinned
		}
		ti := time.Time{}
		if vaults[i].LastOpenedAt != nil {
			ti = *vaults[i].LastOpenedAt
		}
		tj := time.Time{}
		if vaults[j].LastOpenedAt != nil {
			tj = *vaults[j].LastOpenedAt
		}
		if !ti.Equal(tj) {
			return ti.After(tj)
		}
		if vaults[i].IsDefault != vaults[j].IsDefault {
			return vaults[i].IsDefault
		}
		if vaults[i].Name != vaults[j].Name {
			return vaults[i].Name < vaults[j].Name
		}
		return vaults[i].ID < vaults[j].ID
	})
}
