package handoff_test

import (
	"bufio"
	"context"
	"encoding/json"
	"net"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"guard/internal/hub/handoff"
	"guard/internal/hub/session"
)

func TestReject_PushToSenderSessionAndActivityWorking(t *testing.T) {
	env := newPushTestEnv(t)
	sockPath := env.sessMgr.SocketPath("dev-sender")

	received := make(chan pushWireReq, 1)
	startMockPushServer(t, sockPath, func(conn net.Conn) {
		_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
		line, err := bufio.NewReader(conn).ReadBytes('\n')
		if err != nil {
			return
		}
		var req pushWireReq
		if err := json.Unmarshal(line, &req); err != nil {
			return
		}
		received <- req
		_, _ = conn.Write([]byte("{\"ok\":true}\n"))
	})

	if err := env.sessMgr.Create(&session.Session{
		ID:                "dev-sender",
		Mode:              "DEV",
		PID:               os.Getpid(),
		Workspace:         env.ws,
		ControlSocketPath: sockPath,
	}); err != nil {
		t.Fatalf("Create sender session: %v", err)
	}

	ctx := context.Background()
	item, err := env.coord.Send(ctx, handoff.SendRequest{
		Type:    handoff.TypeVerify,
		From:    handoff.HandoffNode{Mode: "dev", SessionID: "dev-sender"},
		To:      handoff.HandoffNode{Mode: "test"},
		Summary: "Reject wakeup push target",
		Actor:   "DEV(dev-sender)",
	})
	if err != nil {
		t.Fatalf("Send: %v", err)
	}

	const reason = "테스트 커버리지 부족"
	res, err := env.coord.Reject(ctx, item.ID, reason, "human")
	if err != nil {
		t.Fatalf("Reject: %v", err)
	}
	if res.Item.Status != handoff.StatusRejected {
		t.Fatalf("expected StatusRejected, got %s", res.Item.Status)
	}
	if res.Item.RejectReason != reason {
		t.Errorf("expected RejectReason %q, got %q", reason, res.Item.RejectReason)
	}
	if res.SessionID != "dev-sender" || !res.Pushed {
		t.Fatalf("expected SessionID=dev-sender Pushed=true, got %+v", res)
	}

	select {
	case req := <-received:
		if req.Type != "prompt" {
			t.Errorf("expected push type=prompt, got %q", req.Type)
		}
		for _, want := range []string{
			"GUARD HANDOFF REJECTED",
			item.ID,
			item.RootID,
			`[REJECT REASON: "테스트 커버리지 부족"]`,
			"guard handoff show " + item.ID,
		} {
			if !strings.Contains(req.Text, want) {
				t.Errorf("pushed prompt missing %q:\n%s", want, req.Text)
			}
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for reject push on mock unix socket")
	}

	// Verify sender session ActivityState transitioned to working ("wakeup")
	sess, err := env.sessMgr.Get("dev-sender")
	if err != nil {
		t.Fatalf("Get sender session: %v", err)
	}
	if sess.ActivityState != session.ActivityWorking || sess.CurrentTool != "wakeup" {
		t.Errorf("expected sender session ActivityState=%q CurrentTool=\"wakeup\", got ActivityState=%q CurrentTool=%q",
			session.ActivityWorking, sess.ActivityState, sess.CurrentTool)
	}

	// Verify rejected ticket does not pollute Inbox
	inboxDev, err := env.coord.Inbox(ctx, "dev", "dev-sender")
	if err != nil {
		t.Fatalf("Inbox dev: %v", err)
	}
	if len(inboxDev) != 0 {
		t.Errorf("rejected ticket must not appear in sender inbox, got %d items", len(inboxDev))
	}
	inboxTest, err := env.coord.Inbox(ctx, "test", "")
	if err != nil {
		t.Fatalf("Inbox test: %v", err)
	}
	if len(inboxTest) != 0 {
		t.Errorf("rejected ticket must not appear in receiver inbox, got %d items", len(inboxTest))
	}
}

func TestReject_FallbackToActiveFromModeWhenSenderExited(t *testing.T) {
	env := newPushTestEnv(t)

	// Dead sender session PID
	cmd := exec.Command("true")
	if err := cmd.Run(); err != nil {
		t.Fatalf("spawn helper: %v", err)
	}
	deadPID := cmd.Process.Pid

	deadSock := env.sessMgr.SocketPath("dev-dead")
	var deadDialed atomic.Bool
	startMockPushServer(t, deadSock, func(conn net.Conn) {
		deadDialed.Store(true)
		_, _ = conn.Write([]byte("{\"ok\":true}\n"))
	})
	if err := env.sessMgr.Create(&session.Session{
		ID:                "dev-dead",
		Mode:              "DEV",
		PID:               deadPID,
		Workspace:         env.ws,
		ControlSocketPath: deadSock,
	}); err != nil {
		t.Fatalf("Create dead session: %v", err)
	}

	// Live fallback session with same From.Mode in same workspace
	liveSock := env.sessMgr.SocketPath("dev-fallback")
	received := make(chan pushWireReq, 1)
	startMockPushServer(t, liveSock, func(conn net.Conn) {
		_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
		line, err := bufio.NewReader(conn).ReadBytes('\n')
		if err != nil {
			return
		}
		var req pushWireReq
		if err := json.Unmarshal(line, &req); err == nil {
			received <- req
		}
		_, _ = conn.Write([]byte("{\"ok\":true}\n"))
	})
	if err := env.sessMgr.Create(&session.Session{
		ID:                "dev-fallback",
		Mode:              "DEV",
		PID:               os.Getpid(),
		Workspace:         env.ws,
		ControlSocketPath: liveSock,
	}); err != nil {
		t.Fatalf("Create fallback session: %v", err)
	}

	ctx := context.Background()
	item, err := env.coord.Send(ctx, handoff.SendRequest{
		Type:    handoff.TypeVerify,
		From:    handoff.HandoffNode{Mode: "dev", SessionID: "dev-dead"},
		To:      handoff.HandoffNode{Mode: "test"},
		Summary: "Fallback to active From.Mode",
	})
	if err != nil {
		t.Fatalf("Send: %v", err)
	}

	res, err := env.coord.Reject(ctx, item.ID, "재작업 필요", "human")
	if err != nil {
		t.Fatalf("Reject: %v", err)
	}
	if !res.Pushed || res.SessionID != "dev-fallback" {
		t.Fatalf("expected fallback push to dev-fallback, got %+v", res)
	}
	if deadDialed.Load() {
		t.Errorf("must not dial dead sender session socket")
	}

	select {
	case req := <-received:
		if !strings.Contains(req.Text, "GUARD HANDOFF REJECTED") || !strings.Contains(req.Text, item.ID) {
			t.Errorf("unexpected fallback push prompt: %q", req.Text)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for fallback push on mock unix socket")
	}
}

func TestReject_CrossWorkspaceSenderBlocked(t *testing.T) {
	env := newPushTestEnv(t)
	otherWS := t.TempDir()

	// Cross-workspace sender session
	otherSock := env.sessMgr.SocketPath("dev-other-ws")
	var otherDialed atomic.Bool
	startMockPushServer(t, otherSock, func(conn net.Conn) {
		otherDialed.Store(true)
		_, _ = conn.Write([]byte("{\"ok\":true}\n"))
	})
	if err := env.sessMgr.Create(&session.Session{
		ID:                "dev-other-ws",
		Mode:              "DEV",
		PID:               os.Getpid(),
		Workspace:         otherWS,
		ControlSocketPath: otherSock,
	}); err != nil {
		t.Fatalf("Create other-ws session: %v", err)
	}

	// Same-workspace DEV session (must NOT be used as fallback when From.SessionID is cross-workspace)
	sameSock := env.sessMgr.SocketPath("dev-same-ws")
	var sameDialed atomic.Bool
	startMockPushServer(t, sameSock, func(conn net.Conn) {
		sameDialed.Store(true)
		_, _ = conn.Write([]byte("{\"ok\":true}\n"))
	})
	if err := env.sessMgr.Create(&session.Session{
		ID:                "dev-same-ws",
		Mode:              "DEV",
		PID:               os.Getpid(),
		Workspace:         env.ws,
		ControlSocketPath: sameSock,
	}); err != nil {
		t.Fatalf("Create same-ws session: %v", err)
	}

	ctx := context.Background()
	item, err := env.coord.Send(ctx, handoff.SendRequest{
		Type:    handoff.TypeVerify,
		From:    handoff.HandoffNode{Mode: "dev", SessionID: "dev-other-ws"},
		To:      handoff.HandoffNode{Mode: "test"},
		Summary: "Cross-workspace sender isolation test",
	})
	if err != nil {
		t.Fatalf("Send: %v", err)
	}

	res, err := env.coord.Reject(ctx, item.ID, "격리 테스트", "human")
	if err != nil {
		t.Fatalf("Reject should succeed despite cross-workspace sender: %v", err)
	}
	if res.Item.Status != handoff.StatusRejected {
		t.Fatalf("expected StatusRejected, got %s", res.Item.Status)
	}
	if res.Pushed || res.SessionID != "" {
		t.Errorf("expected Pushed=false SessionID=\"\" for cross-workspace sender, got %+v", res)
	}
	if otherDialed.Load() {
		t.Errorf("must not push to cross-workspace sender session")
	}
	if sameDialed.Load() {
		t.Errorf("must not fallback-push to same-workspace session when sender session is cross-workspace")
	}
}

func TestReject_BestEffortFallbacks(t *testing.T) {
	t.Run("no_active_session_and_non_agent_sender", func(t *testing.T) {
		env := newPushTestEnv(t)
		ctx := context.Background()

		item, err := env.coord.Send(ctx, handoff.SendRequest{
			Type:    handoff.TypeTask,
			From:    handoff.HandoffNode{},
			To:      handoff.HandoffNode{Mode: "dev"},
			Summary: "Non-agent handoff",
		})
		if err != nil {
			t.Fatalf("Send: %v", err)
		}
		res, err := env.coord.Reject(ctx, item.ID, "취소", "human")
		if err != nil {
			t.Fatalf("Reject failed: %v", err)
		}
		if res.Item.Status != handoff.StatusRejected || res.Pushed || res.SessionID != "" {
			t.Errorf("expected StatusRejected, Pushed=false, SessionID=\"\", got %+v", res)
		}
	})

	t.Run("sender_session_without_socket", func(t *testing.T) {
		env := newPushTestEnv(t)
		if err := env.sessMgr.Create(&session.Session{
			ID:        "dev-nosock",
			Mode:      "DEV",
			PID:       os.Getpid(),
			Workspace: env.ws,
		}); err != nil {
			t.Fatalf("Create session: %v", err)
		}

		ctx := context.Background()
		item, err := env.coord.Send(ctx, handoff.SendRequest{
			Type:    handoff.TypeVerify,
			From:    handoff.HandoffNode{Mode: "dev", SessionID: "dev-nosock"},
			To:      handoff.HandoffNode{Mode: "test"},
			Summary: "No control socket",
		})
		if err != nil {
			t.Fatalf("Send: %v", err)
		}
		res, err := env.coord.Reject(ctx, item.ID, "소켓 없음", "human")
		if err != nil {
			t.Fatalf("Reject failed: %v", err)
		}
		if res.Item.Status != handoff.StatusRejected || res.Pushed || res.SessionID != "dev-nosock" {
			t.Errorf("expected StatusRejected, Pushed=false, SessionID=dev-nosock, got %+v", res)
		}
	})
}

func TestReject_SanitizeControlCharsAndTruncateReason(t *testing.T) {
	env := newPushTestEnv(t)
	sockPath := env.sessMgr.SocketPath("dev-sanitize")

	received := make(chan pushWireReq, 1)
	startMockPushServer(t, sockPath, func(conn net.Conn) {
		_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
		line, err := bufio.NewReader(conn).ReadBytes('\n')
		if err != nil {
			return
		}
		var req pushWireReq
		if err := json.Unmarshal(line, &req); err == nil {
			received <- req
		}
		_, _ = conn.Write([]byte("{\"ok\":true}\n"))
	})

	if err := env.sessMgr.Create(&session.Session{
		ID:                "dev-sanitize",
		Mode:              "DEV",
		PID:               os.Getpid(),
		Workspace:         env.ws,
		ControlSocketPath: sockPath,
	}); err != nil {
		t.Fatalf("Create session: %v", err)
	}

	ctx := context.Background()
	item, err := env.coord.Send(ctx, handoff.SendRequest{
		Type:    handoff.TypeVerify,
		From:    handoff.HandoffNode{Mode: "dev", SessionID: "dev-sanitize"},
		To:      handoff.HandoffNode{Mode: "test"},
		Summary: "제어문자\r\n요약\x1b[31m\x07\x7f끝",
	})
	if err != nil {
		t.Fatalf("Send: %v", err)
	}

	longReason := "사유시작\r\n\x1b[31m\x07\x7f" + strings.Repeat("가", 220) + "TAIL_MARKER_SHOULD_BE_TRUNCATED"
	res, err := env.coord.Reject(ctx, item.ID, longReason, "human")
	if err != nil {
		t.Fatalf("Reject: %v", err)
	}
	if !res.Pushed {
		t.Fatalf("expected Pushed=true, got false")
	}

	select {
	case req := <-received:
		for _, r := range req.Text {
			if r <= 0x1f || r == 0x7f {
				t.Errorf("unsanitized control character 0x%02x found in reject prompt: %q", r, req.Text)
			}
		}
		if strings.Contains(req.Text, "TAIL_MARKER_SHOULD_BE_TRUNCATED") {
			t.Errorf("expected long RejectReason to be truncated to 200 runes, got: %q", req.Text)
		}
		const prefix = `[REJECT REASON: "`
		idx := strings.Index(req.Text, prefix)
		if idx < 0 {
			t.Fatalf("missing [REJECT REASON: ...] segment in prompt: %q", req.Text)
		}
		rest := req.Text[idx+len(prefix):]
		endIdx := strings.Index(rest, `"]`)
		if endIdx < 0 {
			t.Fatalf("unterminated [REJECT REASON: ...] segment in prompt: %q", req.Text)
		}
		reasonExcerpt := rest[:endIdx]
		// truncateRunes(s, 200) keeps at most 200 runes (or 200 + ellipsis depending on implementation)
		if rc := utf8.RuneCountInString(reasonExcerpt); rc > 205 {
			t.Errorf("expected truncated reason excerpt <= 205 runes, got %d (%q)", rc, reasonExcerpt)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for sanitized reject prompt")
	}
}
