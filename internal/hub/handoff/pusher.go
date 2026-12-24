package handoff

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"guard/internal/hub/session"
)

const (
	pushSocketTimeout  = 2 * time.Second
	pushMaxPayloadSize = 64 * 1024 // 64KB
)

type pushPromptRequest struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type pushPromptResponse struct {
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
}

type tailOutputRequest struct {
	Type  string `json:"type"`
	Lines int    `json:"lines"`
}

type tailOutputResponse struct {
	OK        bool       `json:"ok"`
	Error     string     `json:"error,omitempty"`
	Lines     []string   `json:"lines,omitempty"`
	UpdatedAt *time.Time `json:"updated_at,omitempty"`
}

// SessionOutputSnapshot holds sanitized PTY terminal output read from a live control socket.
type SessionOutputSnapshot struct {
	Available bool
	CanPrompt bool
	Reason    string
	Lines     []string
	UpdatedAt *time.Time
}

// pushWakeupPromptWithContext sends a best-effort wakeup prompt rendered via renderer (or the built-in
// default wakeup template when renderer is nil, fails, or exceeds pushMaxPayloadSize).
// Any validation, liveness, dial, or protocol failure returns false without blocking or failing Approve().
func pushWakeupPromptWithContext(
	ctx context.Context,
	sessMgr *session.Manager,
	targetSess *session.Session,
	item HandoffItem,
	scopeLocked bool,
	renderer TemplateRenderer,
	availableModes []string,
	wfCtx WorkflowPromptContext,
	semCtx ModeSemanticsPromptContext,
) bool {
	realSock, ok := resolveLiveControlSocket(sessMgr, targetSess)
	if !ok {
		return false
	}

	prompt := renderWakeupPromptForPush(renderer, item, scopeLocked, availableModes, wfCtx, semCtx)
	payload, ok := marshalPromptPayload(prompt)
	if !ok {
		fallbackPrompt := buildDefaultWakeupPrompt(item, scopeLocked, availableModes, wfCtx, semCtx)
		if fallbackPrompt != prompt {
			fmt.Fprintf(os.Stderr, "⚠️  [Handoff Template] wakeup payload exceeded %d bytes, falling back to built-in\n", pushMaxPayloadSize)
			payload, ok = marshalPromptPayload(fallbackPrompt)
		}
		if !ok {
			return false
		}
	}

	return sendPromptOverSocket(ctx, realSock, payload)
}

// PushRawPrompt sends a sanitized best-effort prompt to targetSess's PTY control socket.
// Returns (true, "") on success, or (false, reason) when the socket is unavailable or delivery fails.
func PushRawPrompt(
	ctx context.Context,
	sessMgr *session.Manager,
	targetSess *session.Session,
	prompt string,
) (bool, string) {
	if targetSess == nil {
		return false, "no_active_session"
	}
	realSock, ok := resolveLiveControlSocket(sessMgr, targetSess)
	if !ok {
		return false, "socket_unavailable"
	}
	cleanPrompt := sanitizeTerminalPrompt(prompt)
	payload, ok := marshalPromptPayload(cleanPrompt)
	if !ok {
		return false, "invalid_prompt"
	}
	if !sendPromptOverSocket(ctx, realSock, payload) {
		return false, "socket_send_failed"
	}
	return true, ""
}

// DialControlSocket validates targetSess's live PID and control socket path confinement,
// dials the Unix domain socket, and returns the connected net.Conn without a persistent deadline.
func DialControlSocket(
	ctx context.Context,
	sessMgr *session.Manager,
	targetSess *session.Session,
) (net.Conn, error) {
	if targetSess == nil {
		return nil, errors.New("no_active_session")
	}
	realSock, ok := resolveLiveControlSocket(sessMgr, targetSess)
	if !ok {
		return nil, errors.New("socket_unavailable")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	dialCtx, cancel := context.WithTimeout(ctx, pushSocketTimeout)
	defer cancel()

	var dialer net.Dialer
	conn, err := dialer.DialContext(dialCtx, "unix", realSock)
	if err != nil {
		return nil, fmt.Errorf("socket_unavailable: %w", err)
	}
	return conn, nil
}

// ReadSessionOutput reads the latest sanitized PTY output lines from targetSess's control socket.
// For legacy launcher sessions that only implement "prompt", it returns Available=false, CanPrompt=true,
// and Reason="unsupported_launcher" so callers can gracefully degrade to tool-event fallback.
func ReadSessionOutput(
	ctx context.Context,
	sessMgr *session.Manager,
	targetSess *session.Session,
	lines int,
) SessionOutputSnapshot {
	if targetSess == nil {
		return unavailableOutputSnapshot(false, "no_active_session")
	}
	realSock, ok := resolveLiveControlSocket(sessMgr, targetSess)
	if !ok {
		return unavailableOutputSnapshot(false, "socket_unavailable")
	}

	payload, err := marshalTailRequest(lines)
	if err != nil {
		return unavailableOutputSnapshot(true, "marshal_failed")
	}

	resp, reason := queryTailOverSocket(ctx, realSock, payload)
	if reason != "" {
		return unavailableOutputSnapshot(false, reason)
	}
	if !resp.OK {
		if strings.EqualFold(strings.TrimSpace(resp.Error), "unsupported type") {
			return unavailableOutputSnapshot(true, "unsupported_launcher")
		}
		return unavailableOutputSnapshot(true, "tail_failed")
	}

	linesOut := resp.Lines
	if linesOut == nil {
		linesOut = []string{}
	}
	return SessionOutputSnapshot{
		Available: true,
		CanPrompt: true,
		Lines:     linesOut,
		UpdatedAt: resp.UpdatedAt,
	}
}

func unavailableOutputSnapshot(canPrompt bool, reason string) SessionOutputSnapshot {
	return SessionOutputSnapshot{
		Available: false,
		CanPrompt: canPrompt,
		Reason:    reason,
		Lines:     []string{},
	}
}

func marshalTailRequest(lines int) ([]byte, error) {
	if lines <= 0 {
		lines = 20
	}
	if lines > 100 {
		lines = 100
	}
	payload, err := json.Marshal(tailOutputRequest{
		Type:  "tail",
		Lines: lines,
	})
	if err != nil {
		return nil, err
	}
	return append(payload, '\n'), nil
}

func queryTailOverSocket(ctx context.Context, realSock string, payload []byte) (tailOutputResponse, string) {
	if ctx == nil {
		ctx = context.Background()
	}
	dialCtx, cancel := context.WithTimeout(ctx, pushSocketTimeout)
	defer cancel()

	var dialer net.Dialer
	conn, err := dialer.DialContext(dialCtx, "unix", realSock)
	if err != nil {
		return tailOutputResponse{}, "socket_unavailable"
	}
	defer func() { _ = conn.Close() }()

	if deadline, hasDeadline := dialCtx.Deadline(); hasDeadline {
		_ = conn.SetDeadline(deadline)
	}
	if _, err := conn.Write(payload); err != nil {
		return tailOutputResponse{}, "socket_unavailable"
	}

	reader := bufio.NewReader(io.LimitReader(conn, pushMaxPayloadSize))
	line, err := reader.ReadBytes('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return tailOutputResponse{}, "socket_read_failed"
	}
	trimmed := strings.TrimSpace(string(line))
	if trimmed == "" {
		return tailOutputResponse{}, "socket_read_failed"
	}

	var resp tailOutputResponse
	if err := json.Unmarshal([]byte(trimmed), &resp); err != nil {
		return tailOutputResponse{}, "invalid_response"
	}
	return resp, ""
}

// pushRejectPrompt sends a best-effort rejection wakeup prompt to the sender session PTY control socket.
// Any validation, liveness, dial, or protocol failure returns false without blocking or failing Reject().
func pushRejectPrompt(
	ctx context.Context,
	sessMgr *session.Manager,
	senderSess *session.Session,
	item HandoffItem,
) bool {
	realSock, ok := resolveLiveControlSocket(sessMgr, senderSess)
	if !ok {
		return false
	}

	prompt := buildRejectPrompt(item)
	payload, ok := marshalPromptPayload(prompt)
	if !ok {
		return false
	}

	return sendPromptOverSocket(ctx, realSock, payload)
}

func renderWakeupPromptForPush(
	renderer TemplateRenderer,
	item HandoffItem,
	scopeLocked bool,
	availableModes []string,
	wfCtx WorkflowPromptContext,
	semCtx ModeSemanticsPromptContext,
) string {
	if renderer != nil {
		var (
			rendered string
			err      error
		)
		if tr, ok := renderer.(*templateRenderer); ok {
			rendered, err = tr.renderWakeupPromptWithAllContext(item, scopeLocked, availableModes, wfCtx, semCtx)
		} else {
			rendered, err = renderer.RenderWakeupPrompt(item, scopeLocked)
		}
		if err == nil && rendered != "" {
			return rendered
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "⚠️  [Handoff Template] render wakeup failed, falling back to built-in: %v\n", err)
		}
	}
	return buildDefaultWakeupPrompt(item, scopeLocked, availableModes, wfCtx, semCtx)
}

func buildDefaultWakeupPrompt(
	item HandoffItem,
	scopeLocked bool,
	availableModes []string,
	wfCtx WorkflowPromptContext,
	semCtx ModeSemanticsPromptContext,
) string {
	if defRenderer, err := getDefaultTemplateRenderer(); err == nil && defRenderer != nil {
		var (
			rendered string
			rErr     error
		)
		if tr, ok := defRenderer.(*templateRenderer); ok {
			rendered, rErr = tr.renderWakeupPromptWithAllContext(item, scopeLocked, availableModes, wfCtx, semCtx)
		} else {
			rendered, rErr = defRenderer.RenderWakeupPrompt(item, scopeLocked)
		}
		if rErr == nil && rendered != "" {
			return rendered
		}
	}
	return buildWakeupPrompt(item)
}

func resolveLiveControlSocket(sessMgr *session.Manager, targetSess *session.Session) (string, bool) {
	if targetSess == nil {
		return "", false
	}
	sockPath := strings.TrimSpace(targetSess.ControlSocketPath)
	if sockPath == "" || targetSess.PID <= 0 || !session.IsProcessAlive(targetSess.PID) {
		return "", false
	}

	sessDir := ""
	if sessMgr != nil {
		sessDir = sessMgr.Dir()
	}
	if strings.TrimSpace(sessDir) == "" {
		var err error
		sessDir, err = DefaultSessionDir()
		if err != nil {
			return "", false
		}
	}

	realSock, err := validateControlSocketPath(sessDir, sockPath)
	if err != nil {
		return "", false
	}
	return realSock, true
}

func marshalPromptPayload(prompt string) ([]byte, bool) {
	if prompt == "" {
		return nil, false
	}
	payload, err := json.Marshal(pushPromptRequest{
		Type: "prompt",
		Text: prompt,
	})
	if err != nil {
		return nil, false
	}
	payload = append(payload, '\n')
	if len(payload) > pushMaxPayloadSize {
		return nil, false
	}
	return payload, true
}

func sendPromptOverSocket(ctx context.Context, realSock string, payload []byte) bool {
	if ctx == nil {
		ctx = context.Background()
	}
	dialCtx, cancel := context.WithTimeout(ctx, pushSocketTimeout)
	defer cancel()

	var dialer net.Dialer
	conn, err := dialer.DialContext(dialCtx, "unix", realSock)
	if err != nil {
		return false
	}
	defer func() { _ = conn.Close() }()

	if deadline, ok := dialCtx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}
	if _, err := conn.Write(payload); err != nil {
		return false
	}

	reader := bufio.NewReader(io.LimitReader(conn, pushMaxPayloadSize))
	line, err := reader.ReadBytes('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return false
	}
	trimmed := strings.TrimSpace(string(line))
	if trimmed == "" {
		return false
	}

	var resp pushPromptResponse
	if err := json.Unmarshal([]byte(trimmed), &resp); err != nil {
		return false
	}
	return resp.OK
}

// validateControlSocketPath ensures sockPath is a real Unix domain socket (not a symlink)
// residing strictly inside the canonical session directory.
func validateControlSocketPath(sessDir, sockPath string) (string, error) {
	if strings.TrimSpace(sessDir) == "" || strings.TrimSpace(sockPath) == "" {
		return "", errors.New("session directory and socket path are required")
	}

	fi, err := os.Lstat(sockPath)
	if err != nil {
		return "", err
	}
	if fi.Mode()&os.ModeSocket == 0 {
		return "", errors.New("target path is not a unix domain socket")
	}

	realDir, err := filepath.EvalSymlinks(sessDir)
	if err != nil {
		return "", err
	}
	realSock, err := filepath.EvalSymlinks(sockPath)
	if err != nil {
		return "", err
	}

	rel, err := filepath.Rel(realDir, realSock)
	if err != nil {
		return "", err
	}
	if rel == "" || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", errors.New("control socket escapes session directory")
	}

	return realSock, nil
}

func buildWakeupPrompt(item HandoffItem) string {
	rootID := strings.TrimSpace(item.RootID)
	if rootID == "" {
		rootID = strings.TrimSpace(item.ID)
	}
	fromLabel := formatNodeLabel(item.From)
	toLabel := formatNodeLabel(item.To)
	summary := sanitizeTerminalPrompt(item.Summary)

	directive := ""
	if comment := strings.TrimSpace(item.ApproveComment); comment != "" {
		directive = fmt.Sprintf(` [OPERATOR DIRECTIVE: "%s"]`, truncateRunes(sanitizeDirectiveInline(comment), 200))
	}

	raw := fmt.Sprintf(
		"[GUARD HANDOFF %s | Thread: %s] %s -> %s: %s.%s `guard handoff show %s`와 인박스를 확인하고 즉시 작업을 진행하세요.",
		item.ID, rootID, fromLabel, toLabel, summary, directive, item.ID,
	)
	return sanitizeTerminalPrompt(raw)
}

func buildRejectPrompt(item HandoffItem) string {
	rootID := strings.TrimSpace(item.RootID)
	if rootID == "" {
		rootID = strings.TrimSpace(item.ID)
	}
	fromLabel := formatNodeLabel(item.From)
	toLabel := formatNodeLabel(item.To)
	summary := sanitizeTerminalPrompt(item.Summary)

	reasonClause := ""
	if reason := strings.TrimSpace(item.RejectReason); reason != "" {
		reasonClause = fmt.Sprintf(` [REJECT REASON: "%s"]`, truncateRunes(sanitizeDirectiveInline(reason), 200))
	}

	raw := fmt.Sprintf(
		"[GUARD HANDOFF REJECTED %s | Thread: %s] %s -> %s: %s.%s `guard handoff show %s`를 확인하고 반려 사유를 반영해 보완 후 다시 진행하세요.",
		item.ID, rootID, fromLabel, toLabel, summary, reasonClause, item.ID,
	)
	return sanitizeTerminalPrompt(raw)
}

// sanitizeTerminalPrompt strips ASCII control characters (\r, \n, 0x00-0x1f, 0x7f) to prevent
// terminal escape/control injection and collapses whitespace into single spaces.
func sanitizeTerminalPrompt(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if r == '\r' || r == '\n' || (r >= 0x00 && r <= 0x1f) || r == 0x7f {
			b.WriteByte(' ')
			continue
		}
		b.WriteRune(r)
	}
	return strings.Join(strings.Fields(b.String()), " ")
}
