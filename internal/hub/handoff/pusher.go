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

// pushWakeupPrompt sends a best-effort wakeup prompt to the target session's PTY Unix control socket.
// Any validation, liveness, dial, or protocol failure returns false without blocking or failing Approve().
func pushWakeupPrompt(ctx context.Context, sessMgr *session.Manager, targetSess *session.Session, item HandoffItem) bool {
	realSock, ok := resolveLiveControlSocket(sessMgr, targetSess)
	if !ok {
		return false
	}

	payload, ok := marshalPromptPayload(buildWakeupPrompt(item))
	if !ok {
		return false
	}

	return sendPromptOverSocket(ctx, realSock, payload)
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

	raw := fmt.Sprintf(
		"[GUARD HANDOFF %s | Thread: %s] %s -> %s: %s. `guard handoff show %s`와 인박스를 확인하고 즉시 작업을 진행하세요.",
		item.ID, rootID, fromLabel, toLabel, summary, item.ID,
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
