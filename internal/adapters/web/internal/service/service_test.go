package service_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"guard/internal/adapters/web/contract"
	"guard/internal/adapters/web/contract/schema"
	"guard/internal/adapters/web/internal/service"
)

type mockHandoffRepo struct {
	mu                sync.Mutex
	messages          []schema.Message
	threadStates      map[string]schema.ThreadStateResponse
	listErr           error
	getThreadStateErr error
	sendFn            func(ctx context.Context, req schema.SendMessageRequest, actor string) (schema.Message, error)
	apprFn            func(ctx context.Context, id, comment, actor string) (schema.ApproveMessageResponse, error)
	rejectFn          func(ctx context.Context, id, reason, actor string) (schema.RejectMessageResponse, error)
	closeFn           func(ctx context.Context, rootID, actor string) (schema.ThreadStateResponse, error)
	reopenFn          func(ctx context.Context, rootID, actor string) (schema.ThreadStateResponse, error)
	delThreadFn       func(ctx context.Context, rootID string) error
	delMsgFn          func(ctx context.Context, id string) (string, error)
}

func (m *mockHandoffRepo) setMessages(msgs []schema.Message) {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := make([]schema.Message, len(msgs))
	copy(cp, msgs)
	m.messages = cp
}

func (m *mockHandoffRepo) setListErr(err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.listErr = err
}

func (m *mockHandoffRepo) setThreadState(rootID string, st schema.ThreadStateResponse) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.threadStates == nil {
		m.threadStates = make(map[string]schema.ThreadStateResponse)
	}
	m.threadStates[rootID] = st
}

func (m *mockHandoffRepo) List(_ context.Context, rootID string) ([]schema.Message, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.listErr != nil {
		return nil, m.listErr
	}
	var out []schema.Message
	for _, msg := range m.messages {
		if rootID == "" || msg.RootID == rootID {
			out = append(out, msg)
		}
	}
	return out, nil
}

func (m *mockHandoffRepo) Get(_ context.Context, id string) (*schema.Message, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, msg := range m.messages {
		if msg.ID == id {
			cp := msg
			return &cp, nil
		}
	}
	return nil, contract.ErrNotFound
}

func (m *mockHandoffRepo) Send(ctx context.Context, req schema.SendMessageRequest, actor string) (schema.Message, error) {
	if m.sendFn != nil {
		return m.sendFn(ctx, req, actor)
	}
	return schema.Message{ID: "hnd-new", RootID: "hnd-new", Type: req.Type, Summary: req.Summary, Status: "pending_approval"}, nil
}

func (m *mockHandoffRepo) Approve(ctx context.Context, id, comment, actor string) (schema.ApproveMessageResponse, error) {
	if m.apprFn != nil {
		return m.apprFn(ctx, id, comment, actor)
	}
	return schema.ApproveMessageResponse{Message: schema.Message{ID: id, Status: "sent", ApproveComment: comment}}, nil
}

func (m *mockHandoffRepo) Reject(ctx context.Context, id, reason, actor string) (schema.RejectMessageResponse, error) {
	if m.rejectFn != nil {
		return m.rejectFn(ctx, id, reason, actor)
	}
	return schema.RejectMessageResponse{Message: schema.Message{ID: id, Status: "rejected", RejectReason: reason}}, nil
}

func (m *mockHandoffRepo) ListThreadStates(_ context.Context) (map[string]schema.ThreadStateResponse, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make(map[string]schema.ThreadStateResponse, len(m.threadStates))
	for k, v := range m.threadStates {
		out[k] = v
	}
	return out, nil
}

func (m *mockHandoffRepo) GetThreadState(_ context.Context, rootID string) (*schema.ThreadStateResponse, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.getThreadStateErr != nil {
		return nil, m.getThreadStateErr
	}
	if st, ok := m.threadStates[rootID]; ok {
		cp := st
		return &cp, nil
	}
	return nil, contract.ErrNotFound
}

func (m *mockHandoffRepo) CloseThread(ctx context.Context, rootID, actor string) (schema.ThreadStateResponse, error) {
	if m.closeFn != nil {
		return m.closeFn(ctx, rootID, actor)
	}
	now := time.Now().UTC()
	st := schema.ThreadStateResponse{RootID: rootID, Status: "closed", ClosedBy: actor, ClosedAt: &now, UpdatedAt: now}
	m.setThreadState(rootID, st)
	return st, nil
}

func (m *mockHandoffRepo) ReopenThread(ctx context.Context, rootID, actor string) (schema.ThreadStateResponse, error) {
	if m.reopenFn != nil {
		return m.reopenFn(ctx, rootID, actor)
	}
	now := time.Now().UTC()
	st := schema.ThreadStateResponse{RootID: rootID, Status: "open", UpdatedAt: now}
	m.setThreadState(rootID, st)
	return st, nil
}

func (m *mockHandoffRepo) DeleteThread(ctx context.Context, rootID string) error {
	if m.delThreadFn != nil {
		return m.delThreadFn(ctx, rootID)
	}
	return nil
}

func (m *mockHandoffRepo) DeleteMessage(ctx context.Context, id string) (string, error) {
	if m.delMsgFn != nil {
		return m.delMsgFn(ctx, id)
	}
	return "root-1", nil
}

func (m *mockHandoffRepo) SyncSessionScope(_ context.Context, _, _ string) error {
	return nil
}

type mockSessionRepo struct {
	mu             sync.Mutex
	sessions       []schema.SessionView
	readOutputFn   func(ctx context.Context, id string, lines int) (schema.SessionOutputResponse, error)
	pushPromptFn   func(ctx context.Context, id, prompt string) (bool, string)
	dialTerminalFn func(ctx context.Context, id string) (net.Conn, error)
}

func (m *mockSessionRepo) ListActive(_ context.Context) ([]schema.SessionView, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := make([]schema.SessionView, len(m.sessions))
	copy(cp, m.sessions)
	return cp, nil
}

func (m *mockSessionRepo) Get(_ context.Context, id string) (*schema.SessionView, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, s := range m.sessions {
		if s.ID == id {
			cp := s
			return &cp, nil
		}
	}
	return nil, contract.ErrNotFound
}

func (m *mockSessionRepo) ResetViolations(_ context.Context, id string) (schema.ResetViolationsResponse, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.sessions {
		if m.sessions[i].ID == id {
			m.sessions[i].ViolationCount = 0
			return schema.ResetViolationsResponse{SessionID: id, ViolationCount: 0}, nil
		}
	}
	return schema.ResetViolationsResponse{}, contract.ErrNotFound
}

func (m *mockSessionRepo) UpdateMode(_ context.Context, id, mode string) (schema.SessionView, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.sessions {
		if m.sessions[i].ID == id {
			m.sessions[i].Mode = mode
			return m.sessions[i], nil
		}
	}
	return schema.SessionView{}, contract.ErrNotFound
}

func (m *mockSessionRepo) UpdateScope(_ context.Context, id string, paths []string) (schema.SessionView, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.sessions {
		if m.sessions[i].ID == id {
			m.sessions[i].AllowedWritePaths = append([]string(nil), paths...)
			m.sessions[i].ManualScopeLock = len(paths) > 0
			return m.sessions[i], nil
		}
	}
	return schema.SessionView{}, contract.ErrNotFound
}

func (m *mockSessionRepo) SetPaused(_ context.Context, id string, paused bool, reason string) (schema.SessionView, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.sessions {
		if m.sessions[i].ID == id {
			m.sessions[i].Paused = paused
			m.sessions[i].PauseReason = reason
			if paused {
				m.sessions[i].State = schema.SessionStatePaused
			}
			return m.sessions[i], nil
		}
	}
	return schema.SessionView{}, contract.ErrNotFound
}

func (m *mockSessionRepo) PushResumePrompt(_ context.Context, id string) (bool, string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, s := range m.sessions {
		if s.ID == id {
			return false, "no_socket"
		}
	}
	return false, "not_found"
}

func (m *mockSessionRepo) ReadOutput(ctx context.Context, id string, lines int) (schema.SessionOutputResponse, error) {
	if m.readOutputFn != nil {
		return m.readOutputFn(ctx, id, lines)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, s := range m.sessions {
		if s.ID == id {
			return schema.SessionOutputResponse{
				SessionID: id,
				Available: false,
				Reason:    "socket_unavailable",
				Lines:     []string{},
				CanPrompt: false,
			}, nil
		}
	}
	return schema.SessionOutputResponse{}, contract.ErrNotFound
}

func (m *mockSessionRepo) PushPrompt(ctx context.Context, id, prompt string) (bool, string) {
	if m.pushPromptFn != nil {
		return m.pushPromptFn(ctx, id, prompt)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, s := range m.sessions {
		if s.ID == id {
			return false, "socket_unavailable"
		}
	}
	return false, "not_found"
}

func (m *mockSessionRepo) DialTerminal(ctx context.Context, id string) (net.Conn, error) {
	if m.dialTerminalFn != nil {
		return m.dialTerminalFn(ctx, id)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, s := range m.sessions {
		if s.ID == id {
			return nil, errors.New("socket unavailable")
		}
	}
	return nil, contract.ErrNotFound
}

type mockPolicyRepo struct {
	snap contract.PolicySnapshot
}

func (m *mockPolicyRepo) LoadForWorkspace(_ string) contract.PolicySnapshot {
	return m.snap
}

type mockFileReader struct {
	files map[string]schema.FileContentResponse
	err   error
}

func (m *mockFileReader) ReadWorkspaceFile(_ context.Context, relPath string) (schema.FileContentResponse, error) {
	if m.err != nil {
		return schema.FileContentResponse{}, m.err
	}
	if f, ok := m.files[relPath]; ok {
		return f, nil
	}
	return schema.FileContentResponse{}, contract.ErrNotFound
}

type mockGitInspector struct {
	stat       schema.GitDiffStat
	fileDiffFn func(ctx context.Context, relPath, baseRef string) (schema.GitFileDiffResponse, error)
}

func (m *mockGitInspector) DiffStat(_ context.Context) schema.GitDiffStat {
	return m.stat
}

func (m *mockGitInspector) FileDiff(ctx context.Context, relPath, baseRef string) (schema.GitFileDiffResponse, error) {
	if m.fileDiffFn != nil {
		return m.fileDiffFn(ctx, relPath, baseRef)
	}
	return schema.GitFileDiffResponse{Path: relPath, BaseRef: baseRef, Status: "unchanged"}, nil
}

type spyEventBroker struct {
	notified   atomic.Int64
	mu         sync.Mutex
	systemLogs []schema.SystemLogEventData
}

func (s *spyEventBroker) Start(_ context.Context) {}
func (s *spyEventBroker) Subscribe() (<-chan schema.SSEEvent, func()) {
	return make(chan schema.SSEEvent), func() {}
}
func (s *spyEventBroker) Snapshot(_ context.Context) schema.SnapshotEventData {
	return schema.SnapshotEventData{}
}
func (s *spyEventBroker) Notify() { s.notified.Add(1) }
func (s *spyEventBroker) PublishSystemLog(data schema.SystemLogEventData) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.systemLogs = append(s.systemLogs, data)
}
func (s *spyEventBroker) SystemLogs() []schema.SystemLogEventData {
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := make([]schema.SystemLogEventData, len(s.systemLogs))
	copy(cp, s.systemLogs)
	return cp
}

func newThreadFixtures(now time.Time) (*mockHandoffRepo, *mockSessionRepo) {
	closedAt := now.Add(-1 * time.Hour)
	hRepo := &mockHandoffRepo{
		messages: []schema.Message{
			{
				ID: "root-1", RootID: "root-1", Type: "task", Status: "sent",
				From:    schema.NodeRef{Mode: "plan", SessionID: "plan-1"},
				To:      schema.NodeRef{Mode: "dev", SessionID: "dev-1"},
				Summary: "Thread 1 subject", CreatedAt: now.Add(-30 * time.Minute), UpdatedAt: now.Add(-20 * time.Minute),
			},
			{
				ID: "child-1", RootID: "root-1", ParentID: "root-1", Type: "verify", Status: "pending_approval",
				From:    schema.NodeRef{Mode: "dev", SessionID: "dev-1"},
				To:      schema.NodeRef{Mode: "test"},
				Summary: "Verify thread 1", CreatedAt: now.Add(-5 * time.Minute), UpdatedAt: now.Add(-1 * time.Minute),
			},
			{
				ID: "root-2", RootID: "root-2", Type: "task", Status: "sent",
				From:    schema.NodeRef{Mode: "plan"},
				To:      schema.NodeRef{Mode: "dev"},
				Summary: "Closed thread 2", CreatedAt: now.Add(-2 * time.Hour), UpdatedAt: now.Add(-1 * time.Hour),
			},
			{
				ID: "root-3", RootID: "root-3", Type: "review", Status: "sent",
				From:    schema.NodeRef{Mode: "dev", SessionID: "dev-2"},
				To:      schema.NodeRef{Mode: "plan"},
				Summary: "Open thread 3", CreatedAt: now.Add(-10 * time.Minute), UpdatedAt: now.Add(-5 * time.Minute),
			},
		},
		threadStates: map[string]schema.ThreadStateResponse{
			"root-1": {RootID: "root-1", Status: "open", UpdatedAt: now.Add(-1 * time.Minute)},
			"root-2": {RootID: "root-2", Status: "closed", ClosedBy: "human", ClosedAt: &closedAt, UpdatedAt: closedAt},
			"root-3": {RootID: "root-3", Status: "open", UpdatedAt: now.Add(-5 * time.Minute)},
		},
	}
	sRepo := &mockSessionRepo{
		sessions: []schema.SessionView{
			{
				ID: "dev-1", Mode: "DEV", UpdatedAt: now,
				Events: []schema.SessionEvent{
					{Timestamp: now.Add(-3 * time.Second), Decision: "deny"},
					{Timestamp: now.Add(-2 * time.Second), Decision: "deny"},
					{Timestamp: now.Add(-1 * time.Second), Decision: "deny"},
				},
			},
			{
				ID: "plan-1", Mode: "PLAN", UpdatedAt: now,
				Events: []schema.SessionEvent{{Timestamp: now.Add(-1 * time.Second), Decision: "allow"}},
			},
		},
	}
	return hRepo, sRepo
}

func TestThreadService_Overview(t *testing.T) {
	hRepo, sRepo := newThreadFixtures(time.Now().UTC())
	svc := service.NewThreadService("/ws", hRepo, sRepo, &mockFileReader{}, &mockGitInspector{}, &spyEventBroker{})

	ov, err := svc.Overview(context.Background())
	if err != nil {
		t.Fatalf("Overview failed: %v", err)
	}
	if ov.WorkspaceRoot != "/ws" || ov.ActiveSessions != 2 || ov.PendingApprovalCount != 1 || ov.ActiveThreadsCount != 2 || ov.ClosedThreadsCount != 1 {
		t.Errorf("BE-SV-01 unexpected overview counts: %+v", ov)
	}
	if ov.StatusCounts["pending_approval"] != 1 || ov.StatusCounts["sent"] != 3 {
		t.Errorf("BE-SV-01 unexpected StatusCounts: %+v", ov.StatusCounts)
	}
}

func TestThreadService_ListThreadsGrouping(t *testing.T) {
	hRepo, sRepo := newThreadFixtures(time.Now().UTC())
	svc := service.NewThreadService("/ws", hRepo, sRepo, &mockFileReader{}, &mockGitInspector{}, &spyEventBroker{})

	openResp, err := svc.ListThreads(context.Background(), schema.ThreadFilter{Box: "open"})
	if err != nil || len(openResp.Threads) != 2 {
		t.Fatalf("ListThreads(open) failed: resp=%+v err=%v", openResp, err)
	}
	if openResp.Threads[0].RootID != "root-1" || openResp.Threads[1].RootID != "root-3" {
		t.Errorf("unexpected open thread order: %+v", openResp.Threads)
	}
	t0 := openResp.Threads[0]
	if t0.Subject != "Thread 1 subject" || t0.MessageCount != 2 || !t0.HasPendingApproval || t0.LatestMessageID != "child-1" || t0.ThreadStatus != "open" {
		t.Errorf("unexpected ThreadSummary for root-1: %+v", t0)
	}

	closedResp, err := svc.ListThreads(context.Background(), schema.ThreadFilter{Box: "closed"})
	if err != nil || len(closedResp.Threads) != 1 || closedResp.Threads[0].RootID != "root-2" || closedResp.Threads[0].ThreadStatus != "closed" {
		t.Fatalf("ListThreads(closed) failed: resp=%+v err=%v", closedResp, err)
	}
}

func assertThreadCount(t *testing.T, svc contract.ThreadService, name string, f schema.ThreadFilter, wantCount int, wantOnlyRoot string) {
	t.Helper()
	resp, err := svc.ListThreads(context.Background(), f)
	if err != nil {
		t.Fatalf("%s failed: %v", name, err)
	}
	if len(resp.Threads) != wantCount {
		t.Fatalf("%s: want %d threads, got %d (%+v)", name, wantCount, len(resp.Threads), resp.Threads)
	}
	if wantOnlyRoot != "" && resp.Threads[0].RootID != wantOnlyRoot {
		t.Errorf("%s: want root %q, got %q", name, wantOnlyRoot, resp.Threads[0].RootID)
	}
}

func TestThreadService_ListThreadsFilters(t *testing.T) {
	now := time.Now().UTC()
	hRepo, sRepo := newThreadFixtures(now)
	// BE-SV-02 (AG-20 개정): closed 스레드(root-2)에 pending_approval 잔존 시 box=pending_approval에서 제외
	hRepo.messages = append(hRepo.messages, schema.Message{
		ID: "child-closed-pend", RootID: "root-2", Type: "review", Status: "pending_approval",
		From: schema.NodeRef{Mode: "dev"}, To: schema.NodeRef{Mode: "plan"},
		Summary: "pending on closed", CreatedAt: now.Add(-30 * time.Second), UpdatedAt: now.Add(-30 * time.Second),
	})
	svc := service.NewThreadService("/ws", hRepo, sRepo, &mockFileReader{}, &mockGitInspector{}, &spyEventBroker{})

	assertThreadCount(t, svc, "box=pending_approval", schema.ThreadFilter{Box: "pending_approval"}, 1, "root-1")
	assertThreadCount(t, svc, "box=open", schema.ThreadFilter{Box: "open"}, 2, "")
	assertThreadCount(t, svc, "empty box", schema.ThreadFilter{}, 2, "")
	assertThreadCount(t, svc, "legacy box=active", schema.ThreadFilter{Box: "active"}, 2, "")
	assertThreadCount(t, svc, "box=open&to_mode=test", schema.ThreadFilter{Box: "open", ToMode: "test"}, 1, "root-1")
	assertThreadCount(t, svc, "session_id=dev-2", schema.ThreadFilter{Box: "open", SessionID: "dev-2"}, 1, "root-3")

	if _, err := svc.ListThreads(context.Background(), schema.ThreadFilter{Box: "invalid"}); !errors.Is(err, contract.ErrInvalidInput) {
		t.Errorf("BE-SV-02 box=invalid want ErrInvalidInput, got %v", err)
	}
}

func TestThreadService_GetThread_SuccessAndPartialDegradation(t *testing.T) {
	now := time.Now().UTC()
	hRepo := &mockHandoffRepo{
		messages: []schema.Message{
			{
				ID: "m2", RootID: "r1", ParentID: "r1", BoardPath: ".guard/board/r1.md",
				From: schema.NodeRef{Mode: "dev", SessionID: "dev-1"}, To: schema.NodeRef{Mode: "test"},
				Summary: "second", CreatedAt: now.Add(-1 * time.Minute), UpdatedAt: now,
			},
			{
				ID: "r1", RootID: "r1", BoardPath: ".guard/board/r1.md",
				From: schema.NodeRef{Mode: "plan", SessionID: "plan-1"}, To: schema.NodeRef{Mode: "dev"},
				Summary: "root subject", CreatedAt: now.Add(-10 * time.Minute), UpdatedAt: now.Add(-5 * time.Minute),
			},
		},
	}
	sRepo := &mockSessionRepo{
		sessions: []schema.SessionView{
			{ID: "dev-1", Mode: "DEV", ViolationCount: 3},
			{ID: "plan-1", Mode: "PLAN", ViolationCount: 0},
		},
	}
	fReader := &mockFileReader{
		files: map[string]schema.FileContentResponse{
			".guard/board/r1.md": {Path: ".guard/board/r1.md", Content: "# Board r1"},
		},
	}
	gInsp := &mockGitInspector{
		stat: schema.GitDiffStat{Available: true, Summary: "1 file changed", Files: []string{"a.go"}},
	}

	svc := service.NewThreadService("/ws", hRepo, sRepo, fReader, gInsp, &spyEventBroker{})
	detail, err := svc.GetThread(context.Background(), "r1")
	if err != nil {
		t.Fatalf("GetThread failed: %v", err)
	}
	if detail.RootID != "r1" || detail.Subject != "root subject" || detail.BoardMarkdown != "# Board r1" {
		t.Errorf("unexpected detail header: %+v", detail)
	}
	if len(detail.Messages) != 2 || detail.Messages[0].ID != "m2" || detail.Messages[1].ID != "r1" {
		t.Errorf("BE-SV-03 expected latest-first order [m2, r1], got %+v", detail.Messages)
	}
	if !detail.GitDiffStat.Available || detail.SenderViolations["dev-1"] != 3 {
		t.Errorf("unexpected diff/violations: %+v", detail)
	}

	svcDegraded := service.NewThreadService("/ws", hRepo, sRepo, &mockFileReader{}, &mockGitInspector{}, &spyEventBroker{})
	degraded, err := svcDegraded.GetThread(context.Background(), "r1")
	if err != nil || degraded.BoardMarkdown != "" || degraded.GitDiffStat.Available {
		t.Fatalf("unexpected degraded detail: %+v err=%v", degraded, err)
	}

	if _, err := svc.GetThread(context.Background(), "missing-root"); !errors.Is(err, contract.ErrNotFound) {
		t.Errorf("expected contract.ErrNotFound for missing rootID, got %v", err)
	}
}

func TestThreadService_GetThread_PropagatesThreadStateError(t *testing.T) {
	now := time.Now().UTC()
	dbErr := errors.New("db io error")
	baseMsgs := []schema.Message{
		{
			ID: "r1", RootID: "r1", Type: "task", Status: "sent",
			From: schema.NodeRef{Mode: "plan"}, To: schema.NodeRef{Mode: "dev"},
			Summary: "root", CreatedAt: now, UpdatedAt: now,
		},
	}

	// 1) 비-ErrNotFound 오류는 open으로 폴백하지 않고 그대로 전파
	errRepo := &mockHandoffRepo{messages: baseMsgs, getThreadStateErr: dbErr}
	errSvc := service.NewThreadService("/ws", errRepo, &mockSessionRepo{}, &mockFileReader{}, &mockGitInspector{}, &spyEventBroker{})
	if _, err := errSvc.GetThread(context.Background(), "r1"); !errors.Is(err, dbErr) {
		t.Fatalf("expected GetThreadState error %v propagated, got %v", dbErr, err)
	}

	// 2) ErrNotFound일 때만 기본 open 폴백 허용 (대조 검증)
	okRepo := &mockHandoffRepo{messages: baseMsgs}
	okSvc := service.NewThreadService("/ws", okRepo, &mockSessionRepo{}, &mockFileReader{}, &mockGitInspector{}, &spyEventBroker{})
	detail, err := okSvc.GetThread(context.Background(), "r1")
	if err != nil {
		t.Fatalf("expected ErrNotFound fallback to succeed, got %v", err)
	}
	if detail.ThreadStatus != "open" {
		t.Errorf("expected fallback thread_status=open, got %q", detail.ThreadStatus)
	}
}

func TestThreadService_MutationsValidationAndNotify(t *testing.T) {
	broker := &spyEventBroker{}
	svc := service.NewThreadService("/ws", &mockHandoffRepo{}, &mockSessionRepo{}, &mockFileReader{}, &mockGitInspector{}, broker)
	ctx := context.Background()

	if _, err := svc.SendMessage(ctx, schema.SendMessageRequest{}); !errors.Is(err, contract.ErrInvalidInput) {
		t.Errorf("SendMessage empty: expected ErrInvalidInput, got %v", err)
	}
	if _, err := svc.RejectMessage(ctx, "m1", schema.RejectMessageRequest{Reason: "   "}); !errors.Is(err, contract.ErrInvalidInput) {
		t.Errorf("RejectMessage blank reason: expected ErrInvalidInput, got %v", err)
	}
	if broker.notified.Load() != 0 {
		t.Errorf("expected 0 Notify calls on validation failures, got %d", broker.notified.Load())
	}

	if _, err := svc.SendMessage(ctx, schema.SendMessageRequest{Type: "task", To: schema.NodeRef{Mode: "dev"}, Summary: "go"}); err != nil {
		t.Fatalf("SendMessage failed: %v", err)
	}
	if _, err := svc.ApproveMessage(ctx, "m1", schema.ApproveMessageRequest{}); err != nil {
		t.Fatalf("ApproveMessage failed: %v", err)
	}
	if _, err := svc.RejectMessage(ctx, "m1", schema.RejectMessageRequest{Reason: "bad scope"}); err != nil {
		t.Fatalf("RejectMessage failed: %v", err)
	}
	if _, err := svc.CloseThread(ctx, "root-1"); err != nil {
		t.Fatalf("CloseThread failed: %v", err)
	}
	if _, err := svc.ReopenThread(ctx, "root-1"); err != nil {
		t.Fatalf("ReopenThread failed: %v", err)
	}
	if _, err := svc.DeleteThread(ctx, "root-1"); err != nil {
		t.Fatalf("DeleteThread failed: %v", err)
	}
	if _, err := svc.DeleteMessage(ctx, "m1"); err != nil {
		t.Fatalf("DeleteMessage failed: %v", err)
	}
	if broker.notified.Load() != 7 {
		t.Errorf("expected 7 Notify calls after 7 valid mutations, got %d", broker.notified.Load())
	}
}

func TestThreadService_CloseDeleteErrorDoesNotNotify(t *testing.T) {
	broker := &spyEventBroker{}
	hRepo := &mockHandoffRepo{
		closeFn: func(context.Context, string, string) (schema.ThreadStateResponse, error) {
			return schema.ThreadStateResponse{}, contract.ErrNotFound
		},
		reopenFn: func(context.Context, string, string) (schema.ThreadStateResponse, error) {
			return schema.ThreadStateResponse{}, contract.ErrNotFound
		},
		delThreadFn: func(context.Context, string) error { return contract.ErrNotFound },
		delMsgFn:    func(context.Context, string) (string, error) { return "", contract.ErrNotFound },
	}
	svc := service.NewThreadService("/ws", hRepo, &mockSessionRepo{}, &mockFileReader{}, &mockGitInspector{}, broker)
	ctx := context.Background()

	if _, err := svc.CloseThread(ctx, "missing"); !errors.Is(err, contract.ErrNotFound) {
		t.Errorf("CloseThread error: want ErrNotFound, got %v", err)
	}
	if _, err := svc.ReopenThread(ctx, "missing"); !errors.Is(err, contract.ErrNotFound) {
		t.Errorf("ReopenThread error: want ErrNotFound, got %v", err)
	}
	if _, err := svc.DeleteThread(ctx, "missing"); !errors.Is(err, contract.ErrNotFound) {
		t.Errorf("DeleteThread error: want ErrNotFound, got %v", err)
	}
	if _, err := svc.DeleteMessage(ctx, "missing"); !errors.Is(err, contract.ErrNotFound) {
		t.Errorf("DeleteMessage error: want ErrNotFound, got %v", err)
	}
	if broker.notified.Load() != 0 {
		t.Errorf("BE-SV-04 expected 0 Notify calls on errors, got %d", broker.notified.Load())
	}
}

func hasUpdatedRoot(ev schema.SSEEvent, wantRootID string) bool {
	if ev.Type != schema.SSEEventHandoffsUpdated {
		return false
	}
	data, ok := ev.Data.(schema.HandoffsUpdatedEventData)
	if !ok {
		return false
	}
	for _, rid := range data.UpdatedRootIDs {
		if rid == wantRootID {
			return true
		}
	}
	return false
}

func TestEventBroker_DetectsThreadStatusDiff(t *testing.T) {
	now := time.Now().UTC()
	hRepo := &mockHandoffRepo{
		messages: []schema.Message{
			{ID: "r1", RootID: "r1", Type: "task", Status: "sent", Summary: "s1", UpdatedAt: now},
		},
		threadStates: map[string]schema.ThreadStateResponse{
			"r1": {RootID: "r1", Status: "open", UpdatedAt: now},
		},
	}
	broker := service.NewEventBroker(hRepo, &mockSessionRepo{}, 20*time.Millisecond, slog.New(slog.NewTextHandler(io.Discard, nil)))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go broker.Start(ctx)

	ch, unsub := broker.Subscribe()
	defer unsub()

	time.Sleep(40 * time.Millisecond)
	closedAt := time.Now().UTC()
	hRepo.setThreadState("r1", schema.ThreadStateResponse{
		RootID: "r1", Status: "closed", ClosedBy: "human", ClosedAt: &closedAt, UpdatedAt: closedAt,
	})
	broker.Notify()

	deadline := time.After(2 * time.Second)
	for {
		select {
		case ev := <-ch:
			if hasUpdatedRoot(ev, "r1") {
				return
			}
		case <-deadline:
			t.Fatalf("BE-SV-05 timed out waiting for handoffs_updated on thread status diff")
		}
	}
}

func newSessionServiceFixture() (contract.SessionService, *spyEventBroker) {
	now := time.Now().UTC()
	hRepo := &mockHandoffRepo{
		messages: []schema.Message{
			{
				ID: "hnd-wait", RootID: "hnd-wait", Status: "pending_approval",
				From: schema.NodeRef{Mode: "dev", SessionID: "s-wait"}, To: schema.NodeRef{Mode: "test"},
				Summary: "waiting approval",
			},
			{
				ID: "hnd-act", RootID: "hnd-act", Status: "in_progress",
				From: schema.NodeRef{Mode: "plan"}, To: schema.NodeRef{Mode: "dev", SessionID: "s-active"},
				Summary: "active task",
			},
		},
	}
	sRepo := &mockSessionRepo{
		sessions: []schema.SessionView{
			{ID: "s-wait", Mode: "DEV", UpdatedAt: now, Events: []schema.SessionEvent{{Timestamp: now, Decision: "allow"}}},
			{
				ID: "s-blocked", Mode: "DEV", UpdatedAt: now, ViolationCount: 3,
				Events: []schema.SessionEvent{
					{Timestamp: now.Add(-3 * time.Second), Decision: "deny"},
					{Timestamp: now.Add(-2 * time.Second), Decision: "deny"},
					{Timestamp: now.Add(-1 * time.Second), Decision: "deny"},
				},
			},
			{
				ID: "s-active", Mode: "DEV", UpdatedAt: now, ActiveHandoffID: "hnd-act",
				AllowedWritePaths: []string{"internal/adapters/web/internal/service/**"},
				Events:            []schema.SessionEvent{{Timestamp: now.Add(-2 * time.Second), Decision: "allow"}},
			},
			{
				ID: "s-idle", Mode: "PLAN", UpdatedAt: now.Add(-2 * time.Hour),
				Events: []schema.SessionEvent{{Timestamp: now.Add(-2 * time.Hour), Decision: "allow"}},
			},
		},
	}
	pRepo := &mockPolicyRepo{
		snap: contract.PolicySnapshot{
			Source: "/ws/guard-policy.yaml",
			Rules: []schema.PolicyRuleView{
				{Name: "dev-rule", Mode: "DEV", Type: "write_deny"},
				{Name: "plan-rule", Mode: "PLAN", Type: "write_deny"},
				{Name: "global-rule", Mode: "ALL", Type: "exec_deny"},
			},
		},
	}
	broker := &spyEventBroker{}
	return service.NewSessionService("/ws", sRepo, hRepo, pRepo, broker), broker
}

func TestSessionService_DerivedStates(t *testing.T) {
	svc, _ := newSessionServiceFixture()
	listResp, err := svc.ListSessions(context.Background())
	if err != nil {
		t.Fatalf("ListSessions failed: %v", err)
	}
	states := make(map[string]schema.SessionView, len(listResp.Sessions))
	for _, s := range listResp.Sessions {
		states[s.ID] = s
	}

	want := map[string]schema.SessionState{
		"s-wait":    schema.SessionStateWait,
		"s-blocked": schema.SessionStateBlocked,
		"s-active":  schema.SessionStateActive,
		"s-idle":    schema.SessionStateIdle,
	}
	for id, wantState := range want {
		if states[id].State != wantState {
			t.Errorf("%s: expected %q, got %q", id, wantState, states[id].State)
		}
	}
	if states["s-active"].ActiveTaskSummary != "active task" {
		t.Errorf("s-active: expected ActiveTaskSummary 'active task', got %q", states["s-active"].ActiveTaskSummary)
	}
}

func TestSessionService_PolicyAndReset(t *testing.T) {
	svc, broker := newSessionServiceFixture()
	ctx := context.Background()

	pol, err := svc.GetSessionPolicy(ctx, "s-active")
	if err != nil {
		t.Fatalf("GetSessionPolicy failed: %v", err)
	}
	if pol.SessionID != "s-active" || pol.Mode != "DEV" || pol.PolicySource != "/ws/guard-policy.yaml" {
		t.Errorf("unexpected policy response header: %+v", pol)
	}
	if len(pol.AllowedWritePaths) != 1 || pol.AllowedWritePaths[0] != "internal/adapters/web/internal/service/**" {
		t.Errorf("unexpected AllowedWritePaths: %+v", pol.AllowedWritePaths)
	}
	for _, r := range pol.Rules {
		if r.Mode == "PLAN" {
			t.Errorf("DEV session policy should not include PLAN-only rule: %+v", r)
		}
	}

	if _, err := svc.GetSessionPolicy(ctx, "missing"); !errors.Is(err, contract.ErrNotFound) {
		t.Errorf("expected ErrNotFound for missing session policy, got %v", err)
	}

	res, err := svc.ResetViolations(ctx, "s-blocked")
	if err != nil || res.SessionID != "s-blocked" || res.ViolationCount != 0 {
		t.Fatalf("unexpected ResetViolations: res=%+v err=%v", res, err)
	}
	if broker.notified.Load() != 1 {
		t.Errorf("expected 1 Notify call after ResetViolations, got %d", broker.notified.Load())
	}
}

func TestFileService_DelegatesAndPropagatesErrors(t *testing.T) {
	okSvc := service.NewFileService(&mockFileReader{
		files: map[string]schema.FileContentResponse{
			"doc/a.md": {Path: "doc/a.md", SizeBytes: 4, ContentType: "text/markdown", Content: "test"},
		},
	})
	got, err := okSvc.ReadFile(context.Background(), "doc/a.md")
	if err != nil || got.Content != "test" {
		t.Fatalf("ReadFile failed: got=%+v err=%v", got, err)
	}

	for _, wantErr := range []error{contract.ErrPathOutsideWorkspace, contract.ErrFileTooLarge, contract.ErrNotFound} {
		errSvc := service.NewFileService(&mockFileReader{err: wantErr})
		if _, err := errSvc.ReadFile(context.Background(), "x"); !errors.Is(err, wantErr) {
			t.Errorf("expected %v, got %v", wantErr, err)
		}
	}
}

func waitForBrokerEvents(t *testing.T, ch <-chan schema.SSEEvent) {
	t.Helper()
	gotHandoffs := false
	gotApproval := false
	deadline := time.After(2 * time.Second)
	for !gotHandoffs || !gotApproval {
		select {
		case ev, ok := <-ch:
			if !ok {
				t.Fatalf("subscriber channel closed unexpectedly")
			}
			if ev.Type == schema.SSEEventHandoffsUpdated {
				gotHandoffs = true
			}
			if ev.Type == schema.SSEEventApprovalRequired {
				gotApproval = true
			}
		case <-deadline:
			t.Fatalf("timed out waiting for SSE events: gotHandoffs=%v gotApproval=%v", gotHandoffs, gotApproval)
		}
	}
}

func waitForChannelClose(t *testing.T, ch <-chan schema.SSEEvent) {
	t.Helper()
	deadline := time.After(1 * time.Second)
	for {
		select {
		case _, ok := <-ch:
			if !ok {
				return
			}
		case <-deadline:
			t.Fatalf("subscriber channel was not closed after EventBroker shutdown")
		}
	}
}

func TestEventBroker_ConcurrencyNonBlockingAndShutdown(t *testing.T) {
	hRepo := &mockHandoffRepo{}
	sRepo := &mockSessionRepo{}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	broker := service.NewEventBroker(hRepo, sRepo, 20*time.Millisecond, logger)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		broker.Start(ctx)
	}()

	fastCh, unsubFast := broker.Subscribe()
	defer unsubFast()
	_, unsubSlow := broker.Subscribe()
	defer unsubSlow()

	hRepo.setMessages([]schema.Message{
		{
			ID: "hnd-1", RootID: "hnd-1", Type: "task", Status: "pending_approval",
			From: schema.NodeRef{Mode: "plan"}, To: schema.NodeRef{Mode: "dev"},
			Summary: "new pending approval", UpdatedAt: time.Now().UTC(),
		},
	})

	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			broker.Notify()
		}()
	}
	wg.Wait()

	waitForBrokerEvents(t, fastCh)

	if snap := broker.Snapshot(context.Background()); snap.PendingApprovalCount != 1 {
		t.Errorf("expected Snapshot PendingApprovalCount=1, got %d", snap.PendingApprovalCount)
	}

	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatalf("EventBroker.Start did not return after ctx cancel")
	}

	waitForChannelClose(t, fastCh)
}

func (m *mockSessionRepo) setSessions(sessions []schema.SessionView) {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := make([]schema.SessionView, len(sessions))
	copy(cp, sessions)
	m.sessions = cp
}

func TestSessionService_AG4_StaleTimeoutLegacyFallbackAndHOTLPriority(t *testing.T) {
	now := time.Now().UTC()
	recent9m := now.Add(-9 * time.Minute)
	stale11m := now.Add(-11 * time.Minute)
	recent10s := now.Add(-10 * time.Second)

	hRepo := &mockHandoffRepo{
		messages: []schema.Message{
			{
				ID: "hnd-wait-ag4", RootID: "hnd-wait-ag4", Status: "pending_approval",
				From: schema.NodeRef{Mode: "dev", SessionID: "s-working-wait"}, To: schema.NodeRef{Mode: "test"},
				Summary: "pending while working",
			},
		},
	}
	sRepo := &mockSessionRepo{
		sessions: []schema.SessionView{
			{
				ID: "s-working-fresh", Mode: "DEV",
				ActivityState: schema.ActivityStateWorking, CurrentTool: "run_command",
				LastActivityAt: &recent9m, UpdatedAt: recent9m,
			},
			{
				ID: "s-working-stale", Mode: "DEV",
				ActivityState: schema.ActivityStateWorking, CurrentTool: "edit_file",
				LastActivityAt: &stale11m, UpdatedAt: stale11m,
			},
			{
				ID: "s-legacy-active", Mode: "PLAN",
				ActivityState: "", UpdatedAt: now.Add(-2 * time.Minute),
			},
			{
				ID: "s-legacy-idle", Mode: "PLAN",
				ActivityState: "", UpdatedAt: now.Add(-6 * time.Minute),
			},
			{
				ID: "s-working-wait", Mode: "DEV",
				ActivityState: schema.ActivityStateWorking, CurrentTool: "wakeup",
				LastActivityAt: &recent10s, UpdatedAt: recent10s,
			},
		},
	}
	svc := service.NewSessionService("/ws", sRepo, hRepo, &mockPolicyRepo{}, &spyEventBroker{})

	resp, err := svc.ListSessions(context.Background())
	if err != nil {
		t.Fatalf("ListSessions failed: %v", err)
	}
	byID := make(map[string]schema.SessionView, len(resp.Sessions))
	for _, s := range resp.Sessions {
		byID[s.ID] = s
	}

	cases := []struct {
		id           string
		wantActivity schema.SessionActivityState
		wantTool     string
		wantState    schema.SessionState
	}{
		{id: "s-working-fresh", wantActivity: schema.ActivityStateWorking, wantTool: "run_command", wantState: schema.SessionStateActive},
		{id: "s-working-stale", wantActivity: schema.ActivityStateIdle, wantTool: "", wantState: schema.SessionStateIdle},
		{id: "s-legacy-active", wantActivity: schema.ActivityStateWorking, wantTool: "", wantState: schema.SessionStateActive},
		{id: "s-legacy-idle", wantActivity: schema.ActivityStateIdle, wantTool: "", wantState: schema.SessionStateIdle},
		{id: "s-working-wait", wantActivity: schema.ActivityStateWorking, wantTool: "wakeup", wantState: schema.SessionStateWait},
	}
	for _, tc := range cases {
		got := byID[tc.id]
		if got.ActivityState != tc.wantActivity || got.CurrentTool != tc.wantTool || got.State != tc.wantState {
			t.Errorf("%s: got activity=%q tool=%q state=%q, want %q/%q/%q",
				tc.id, got.ActivityState, got.CurrentTool, got.State, tc.wantActivity, tc.wantTool, tc.wantState)
		}
	}
}

func sameStringSlice(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func waitForSessionsUpdatedWorking(t *testing.T, ch <-chan schema.SSEEvent, wantWorking []string) {
	t.Helper()
	deadline := time.After(2 * time.Second)
	for {
		select {
		case ev := <-ch:
			if ev.Type != schema.SSEEventSessionsUpdated {
				continue
			}
			data, ok := ev.Data.(schema.SessionsUpdatedEventData)
			if !ok {
				t.Fatalf("unexpected SessionsUpdatedEventData type: %T", ev.Data)
			}
			if sameStringSlice(data.WorkingSessionIDs, wantWorking) {
				return
			}
		case <-deadline:
			t.Fatalf("timed out waiting for sessions_updated with WorkingSessionIDs=%v", wantWorking)
		}
	}
}

func TestEventBroker_AG4_WorkingToIdleBroadcastWithUnchangedEventCount(t *testing.T) {
	now := time.Now().UTC()
	hRepo := &mockHandoffRepo{}
	sRepo := &mockSessionRepo{
		sessions: []schema.SessionView{
			{
				ID: "s-work", Mode: "DEV",
				ActivityState: schema.ActivityStateWorking, CurrentTool: "edit_file",
				LastActivityAt: &now, UpdatedAt: now,
				Events: []schema.SessionEvent{{Timestamp: now, Decision: "allow", Tool: "edit_file"}},
			},
		},
	}

	broker := service.NewEventBroker(hRepo, sRepo, 20*time.Millisecond, slog.New(slog.NewTextHandler(io.Discard, nil)))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go broker.Start(ctx)

	ch, unsub := broker.Subscribe()
	defer unsub()

	time.Sleep(50 * time.Millisecond)

	// 1. Transition working -> idle WITHOUT changing len(Events) (Stop hook behavior).
	stopTime := now.Add(2 * time.Second)
	sRepo.setSessions([]schema.SessionView{
		{
			ID: "s-work", Mode: "DEV",
			ActivityState: schema.ActivityStateIdle, CurrentTool: "",
			LastActivityAt: &stopTime, UpdatedAt: stopTime,
			Events: []schema.SessionEvent{{Timestamp: now, Decision: "allow", Tool: "edit_file"}},
		},
	})
	waitForSessionsUpdatedWorking(t, ch, nil)

	// 2. Transition idle -> working (e.g. PTY wakeup) with same event count -> WorkingSessionIDs contains "s-work".
	wakeTime := stopTime.Add(2 * time.Second)
	sRepo.setSessions([]schema.SessionView{
		{
			ID: "s-work", Mode: "DEV",
			ActivityState: schema.ActivityStateWorking, CurrentTool: "wakeup",
			LastActivityAt: &wakeTime, UpdatedAt: wakeTime,
			Events: []schema.SessionEvent{{Timestamp: now, Decision: "allow", Tool: "edit_file"}},
		},
	})
	waitForSessionsUpdatedWorking(t, ch, []string{"s-work"})
}

func assertFallbackSystemLog(t *testing.T, logs []schema.SystemLogEventData, wantCount int, msgID, wantReason, wantSessMeta string) {
	t.Helper()
	if len(logs) != wantCount {
		t.Fatalf("expected %d system logs, got %d (%+v)", wantCount, len(logs), logs)
	}
	if wantCount != 1 {
		return
	}
	lg := logs[0]
	if lg.Level != schema.SystemLogInfo || lg.Category != schema.SystemLogCategoryHandoff {
		t.Errorf("unexpected log level/category: %+v", lg)
	}
	if lg.Meta["message_id"] != msgID || lg.Meta["push_reason"] != wantReason {
		t.Errorf("unexpected log meta: %+v", lg.Meta)
	}
	if wantSessMeta != "" && lg.Meta["session_id"] != wantSessMeta {
		t.Errorf("expected meta.session_id=%q, got %+v", wantSessMeta, lg.Meta)
	}
}

// TC-BE-SV-01: ThreadService.ApproveMessage emits PublishSystemLog(info, handoff) only when !Pushed && !Buffered.
func TestThreadService_ApproveMessage_SystemLogOnFallback(t *testing.T) {
	cases := []struct {
		name         string
		resp         schema.ApproveMessageResponse
		wantLogCount int
		wantReason   string
		wantSessMeta string
	}{
		{
			name: "pushed true emits no fallback system log",
			resp: schema.ApproveMessageResponse{
				Message: schema.Message{ID: "m-1", Status: "sent"}, SessionID: "s-1", Pushed: true, Buffered: false, PushReason: "",
			},
			wantLogCount: 0,
		},
		{
			name: "offline buffered emits no fallback system log",
			resp: schema.ApproveMessageResponse{
				Message: schema.Message{ID: "m-2", Status: "sent"}, SessionID: "", Pushed: false, Buffered: true, PushReason: "offline_buffered",
			},
			wantLogCount: 0,
		},
		{
			name: "no active session emits info handoff system log",
			resp: schema.ApproveMessageResponse{
				Message: schema.Message{ID: "m-3", Status: "sent"}, SessionID: "", Pushed: false, Buffered: false, PushReason: "no_active_session",
			},
			wantLogCount: 1,
			wantReason:   "no_active_session",
		},
		{
			name: "socket unavailable emits info handoff system log with session_id meta",
			resp: schema.ApproveMessageResponse{
				Message: schema.Message{ID: "m-4", Status: "sent"}, SessionID: "s-4", Pushed: false, Buffered: false, PushReason: "socket_unavailable_or_failed",
			},
			wantLogCount: 1,
			wantReason:   "socket_unavailable_or_failed",
			wantSessMeta: "s-4",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			hRepo := &mockHandoffRepo{
				apprFn: func(_ context.Context, _, _, _ string) (schema.ApproveMessageResponse, error) {
					return tc.resp, nil
				},
			}
			broker := &spyEventBroker{}
			svc := service.NewThreadService("/ws", hRepo, &mockSessionRepo{}, &mockFileReader{}, &mockGitInspector{}, broker)

			got, err := svc.ApproveMessage(context.Background(), tc.resp.Message.ID, schema.ApproveMessageRequest{})
			if err != nil {
				t.Fatalf("ApproveMessage failed: %v", err)
			}
			if got.Pushed != tc.resp.Pushed || got.PushReason != tc.resp.PushReason {
				t.Errorf("unexpected response: got %+v, want %+v", got, tc.resp)
			}
			assertFallbackSystemLog(t, broker.SystemLogs(), tc.wantLogCount, tc.resp.Message.ID, tc.wantReason, tc.wantSessMeta)
		})
	}
}

// TC-BE-SV-02: EventBroker.PublishSystemLog fills defaults (info/system/timestamp) and does not block on saturated subscriber.
func TestEventBroker_PublishSystemLog_DefaultsAndNonBlocking(t *testing.T) {
	broker := service.NewEventBroker(&mockHandoffRepo{}, &mockSessionRepo{}, time.Hour, slog.New(slog.NewTextHandler(io.Discard, nil)))
	ch, unsub := broker.Subscribe()
	defer unsub()

	// 1. Empty Level/Category/Timestamp defaults to info/system/now.
	broker.PublishSystemLog(schema.SystemLogEventData{Title: "default check"})
	select {
	case ev := <-ch:
		if ev.Type != schema.SSEEventSystemLog {
			t.Fatalf("expected event type %q, got %q", schema.SSEEventSystemLog, ev.Type)
		}
		data, ok := ev.Data.(schema.SystemLogEventData)
		if !ok {
			t.Fatalf("unexpected data type %T", ev.Data)
		}
		if data.Level != schema.SystemLogInfo || data.Category != schema.SystemLogCategorySystem || data.Timestamp.IsZero() {
			t.Errorf("expected defaults info/system/non-zero time, got %+v", data)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for system_log event")
	}

	// 2. Slow subscriber with buffer saturation (>16 events) must not block PublishSystemLog.
	done := make(chan struct{})
	go func() {
		for i := 0; i < 25; i++ {
			broker.PublishSystemLog(schema.SystemLogEventData{
				Level:    schema.SystemLogWarning,
				Category: schema.SystemLogCategorySSE,
				Title:    "burst",
			})
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("PublishSystemLog blocked on saturated slow subscriber")
	}
}

// TC-BE-SV-03: EventBroker polling error emits 1 warning during cooldown and re-emits after recovery.
func TestEventBroker_PollErrorCooldownAndRecovery(t *testing.T) {
	hRepo := &mockHandoffRepo{listErr: errors.New("db locked")}
	sRepo := &mockSessionRepo{}
	broker := service.NewEventBroker(hRepo, sRepo, 20*time.Millisecond, slog.New(slog.NewTextHandler(io.Discard, nil)))

	ch, unsub := broker.Subscribe()
	defer unsub()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go broker.Start(ctx)

	countSystemLogs := func(wait time.Duration) int {
		deadline := time.After(wait)
		n := 0
		for {
			select {
			case ev := <-ch:
				if ev.Type == schema.SSEEventSystemLog {
					data, ok := ev.Data.(schema.SystemLogEventData)
					if !ok || data.Level != schema.SystemLogWarning || data.Category != schema.SystemLogCategorySSE {
						t.Errorf("unexpected polling error system_log: %+v", ev.Data)
					}
					n++
				}
			case <-deadline:
				return n
			}
		}
	}

	// Multiple failing polls within 30s cooldown -> exactly 1 warning emitted.
	if got := countSystemLogs(120 * time.Millisecond); got != 1 {
		t.Fatalf("expected exactly 1 system_log warning during cooldown, got %d", got)
	}

	// Recover -> state resets.
	hRepo.setListErr(nil)
	time.Sleep(80 * time.Millisecond)

	// Drain any non-system_log events.
	for len(ch) > 0 {
		<-ch
	}

	// Trigger error again -> must emit 1 new warning.
	hRepo.setListErr(errors.New("db locked"))
	if got := countSystemLogs(120 * time.Millisecond); got != 1 {
		t.Fatalf("expected 1 system_log warning after recovery + re-failure, got %d", got)
	}
}

// TC-BE-SV-04: SessionService.GetSessionPolicy deduplicates warnings by (workspace, sorted digest) and resets on clear.
func TestSessionService_GetSessionPolicy_WarningDedupeAndReset(t *testing.T) {
	now := time.Now().UTC()
	sRepo := &mockSessionRepo{
		sessions: []schema.SessionView{
			{ID: "sess-1", Mode: "DEV", Workspace: "/ws-a", UpdatedAt: now},
		},
	}
	pRepo := &mockPolicyRepo{
		snap: contract.PolicySnapshot{
			Source:   "guard-policy.yaml",
			Warnings: []string{"warn-b", "warn-a"},
		},
	}
	broker := &spyEventBroker{}
	svc := service.NewSessionService("/ws-a", sRepo, &mockHandoffRepo{}, pRepo, broker)
	ctx := context.Background()

	// 1. First call emits 1 warning.
	if _, err := svc.GetSessionPolicy(ctx, "sess-1"); err != nil {
		t.Fatalf("call 1 failed: %v", err)
	}
	if len(broker.SystemLogs()) != 1 {
		t.Fatalf("expected 1 log after call 1, got %d", len(broker.SystemLogs()))
	}

	// 2. Repeat with identical warnings -> suppressed.
	if _, err := svc.GetSessionPolicy(ctx, "sess-1"); err != nil {
		t.Fatalf("call 2 failed: %v", err)
	}
	if len(broker.SystemLogs()) != 1 {
		t.Fatalf("expected still 1 log after duplicate call 2, got %d", len(broker.SystemLogs()))
	}

	// 3. Reordered identical set -> suppressed by sorted digest.
	pRepo.snap.Warnings = []string{"warn-a", "warn-b"}
	if _, err := svc.GetSessionPolicy(ctx, "sess-1"); err != nil {
		t.Fatalf("call 3 failed: %v", err)
	}
	if len(broker.SystemLogs()) != 1 {
		t.Fatalf("expected still 1 log after reordered call 3, got %d", len(broker.SystemLogs()))
	}

	// 4. Changed warning set -> emits 2nd warning.
	pRepo.snap.Warnings = []string{"warn-a", "warn-b", "warn-c"}
	if _, err := svc.GetSessionPolicy(ctx, "sess-1"); err != nil {
		t.Fatalf("call 4 failed: %v", err)
	}
	if len(broker.SystemLogs()) != 2 {
		t.Fatalf("expected 2 logs after changed set call 4, got %d", len(broker.SystemLogs()))
	}

	// 5. Warnings cleared -> state deleted, no new log.
	pRepo.snap.Warnings = nil
	if _, err := svc.GetSessionPolicy(ctx, "sess-1"); err != nil {
		t.Fatalf("call 5 failed: %v", err)
	}
	if len(broker.SystemLogs()) != 2 {
		t.Fatalf("expected still 2 logs after clear call 5, got %d", len(broker.SystemLogs()))
	}

	// 6. Same warning set reappears -> emits 3rd warning.
	pRepo.snap.Warnings = []string{"warn-a", "warn-b", "warn-c"}
	if _, err := svc.GetSessionPolicy(ctx, "sess-1"); err != nil {
		t.Fatalf("call 6 failed: %v", err)
	}
	logs := broker.SystemLogs()
	if len(logs) != 3 {
		t.Fatalf("expected 3 logs after clear->reappear call 6, got %d", len(logs))
	}
	if logs[2].Level != schema.SystemLogWarning || logs[2].Category != schema.SystemLogCategorySession {
		t.Errorf("unexpected warning log level/category: %+v", logs[2])
	}
}

// AG-6: Bidirectional ThreadFilter.Mode matches either From.Mode or To.Mode across all boxes.
func TestThreadService_AG6_BidirectionalModeFilter(t *testing.T) {
	now := time.Now().UTC()
	hRepo := &mockHandoffRepo{
		messages: []schema.Message{
			{
				ID: "r-plan-to-dev", RootID: "r-plan-to-dev", Type: "task", Status: "pending_approval",
				From: schema.NodeRef{Mode: "plan", SessionID: "plan-1"}, To: schema.NodeRef{Mode: "dev"},
				Summary: "Plan to Dev pending", CreatedAt: now.Add(-10 * time.Minute), UpdatedAt: now.Add(-10 * time.Minute),
			},
			{
				ID: "r-dev-to-test", RootID: "r-dev-to-test", Type: "verify", Status: "sent",
				From: schema.NodeRef{Mode: "dev", SessionID: "dev-1"}, To: schema.NodeRef{Mode: "test"},
				Summary: "Dev to Test open", CreatedAt: now.Add(-5 * time.Minute), UpdatedAt: now.Add(-5 * time.Minute),
			},
			{
				ID: "r-test-to-review", RootID: "r-test-to-review", Type: "review", Status: "sent",
				From: schema.NodeRef{Mode: "test"}, To: schema.NodeRef{Mode: "review"},
				Summary: "Test to Review open", CreatedAt: now.Add(-2 * time.Minute), UpdatedAt: now.Add(-2 * time.Minute),
			},
		},
	}
	svc := service.NewThreadService("/ws", hRepo, &mockSessionRepo{}, &mockFileReader{}, &mockGitInspector{}, &spyEventBroker{})

	// Bidirectional mode=plan matches r-plan-to-dev even in pending_approval box (From.Mode == plan).
	assertThreadCount(t, svc, "pending_approval&mode=plan", schema.ThreadFilter{Box: "pending_approval", Mode: "plan"}, 1, "r-plan-to-dev")
	// Case-insensitive mode=DEV matches both r-plan-to-dev (To.Mode) and r-dev-to-test (From.Mode).
	assertThreadCount(t, svc, "open&mode=DEV", schema.ThreadFilter{Box: "open", Mode: "DEV"}, 2, "")
	// Bidirectional mode=test matches r-dev-to-test (To.Mode) and r-test-to-review (From.Mode).
	assertThreadCount(t, svc, "open&mode=test", schema.ThreadFilter{Box: "open", Mode: "test"}, 2, "")
	// Legacy unidirectional to_mode=plan does not match r-plan-to-dev (From.Mode=plan, To.Mode=dev).
	assertThreadCount(t, svc, "pending_approval&to_mode=plan", schema.ThreadFilter{Box: "pending_approval", ToMode: "plan"}, 0, "")
}

// AG-6: GetWorkspacePolicies returns all rules without session/mode filtering, guarantees non-nil slice, and emits deduped warnings.
func TestSessionService_AG6_GetWorkspacePolicies(t *testing.T) {
	ctx := context.Background()
	broker := &spyEventBroker{}
	pRepo := &mockPolicyRepo{
		snap: contract.PolicySnapshot{
			Source:   "/ws/guard-policy.yaml",
			Warnings: []string{"warn-1"},
			Rules: []schema.PolicyRuleView{
				{Name: "dev-rule", Mode: "DEV", Type: "write_deny"},
				{Name: "plan-rule", Mode: "PLAN", Type: "write_deny"},
				{Name: "global-rule", Mode: "ALL", Type: "exec_deny"},
			},
		},
	}
	// Works even with 0 active sessions.
	svc := service.NewSessionService("/ws", &mockSessionRepo{}, &mockHandoffRepo{}, pRepo, broker)

	got, err := svc.GetWorkspacePolicies(ctx)
	if err != nil {
		t.Fatalf("GetWorkspacePolicies failed: %v", err)
	}
	if got.WorkspaceRoot != "/ws" || got.PolicySource != "/ws/guard-policy.yaml" || len(got.Rules) != 3 {
		t.Fatalf("unexpected WorkspacePoliciesResponse: %+v", got)
	}
	if len(broker.SystemLogs()) != 1 {
		t.Errorf("expected 1 policy warning system log, got %d", len(broker.SystemLogs()))
	}
	// Duplicate call does not re-emit identical warning.
	if _, err := svc.GetWorkspacePolicies(ctx); err != nil {
		t.Fatalf("second GetWorkspacePolicies failed: %v", err)
	}
	if len(broker.SystemLogs()) != 1 {
		t.Errorf("expected deduped 1 warning log, got %d", len(broker.SystemLogs()))
	}

	// Empty rules must still be non-nil slice (so JSON serializes as []).
	emptySvc := service.NewSessionService("/ws", &mockSessionRepo{}, &mockHandoffRepo{}, &mockPolicyRepo{}, &spyEventBroker{})
	emptyResp, err := emptySvc.GetWorkspacePolicies(ctx)
	if err != nil {
		t.Fatalf("GetWorkspacePolicies empty failed: %v", err)
	}
	if emptyResp.Rules == nil || len(emptyResp.Rules) != 0 {
		t.Errorf("expected non-nil empty Rules slice, got %#v", emptyResp.Rules)
	}
}

// AG-6: ListSessions resolves ActiveRootID from child ActiveHandoffID to its thread RootID.
func TestSessionService_AG6_ActiveRootIDMapping(t *testing.T) {
	now := time.Now().UTC()
	hRepo := &mockHandoffRepo{
		messages: []schema.Message{
			{
				ID: "root-100", RootID: "root-100", Status: "sent",
				From: schema.NodeRef{Mode: "plan"}, To: schema.NodeRef{Mode: "dev"},
				Summary: "Root task",
			},
			{
				ID: "child-101", RootID: "root-100", ParentID: "root-100", Status: "sent",
				From: schema.NodeRef{Mode: "dev"}, To: schema.NodeRef{Mode: "test"},
				Summary: "Child verify task",
			},
		},
	}
	sRepo := &mockSessionRepo{
		sessions: []schema.SessionView{
			{ID: "s-child", Mode: "TEST", UpdatedAt: now, ActiveHandoffID: "child-101"},
			{ID: "s-missing", Mode: "DEV", UpdatedAt: now, ActiveHandoffID: "no-such-msg"},
			{ID: "s-none", Mode: "PLAN", UpdatedAt: now},
		},
	}
	svc := service.NewSessionService("/ws", sRepo, hRepo, &mockPolicyRepo{}, &spyEventBroker{})
	resp, err := svc.ListSessions(context.Background())
	if err != nil {
		t.Fatalf("ListSessions failed: %v", err)
	}
	byID := make(map[string]schema.SessionView, len(resp.Sessions))
	for _, s := range resp.Sessions {
		byID[s.ID] = s
	}
	if byID["s-child"].ActiveRootID != "root-100" || byID["s-child"].ActiveTaskSummary != "Child verify task" {
		t.Errorf("s-child unexpected mapping: root=%q summary=%q", byID["s-child"].ActiveRootID, byID["s-child"].ActiveTaskSummary)
	}
	if byID["s-missing"].ActiveRootID != "" {
		t.Errorf("s-missing expected empty ActiveRootID, got %q", byID["s-missing"].ActiveRootID)
	}
	if byID["s-none"].ActiveRootID != "" {
		t.Errorf("s-none expected empty ActiveRootID, got %q", byID["s-none"].ActiveRootID)
	}
}
