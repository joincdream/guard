package hook

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"guard/internal/core"
	"guard/internal/hub/handoff"
	"guard/internal/hub/policy"
	"guard/internal/hub/session"
)

// Handler bridges Antigravity PreToolUse stdin/stdout JSON with Core Evaluator and Session/Policy Hubs.
type Handler struct {
	sessionMgr    *session.Manager
	workspaceRoot string
	stdout        io.Writer
	stderr        io.Writer
}

// NewHandler creates a Hook Adapter handler.
func NewHandler(sessionMgr *session.Manager, workspaceRoot string, stdout, stderr io.Writer) *Handler {
	if sessionMgr == nil {
		sessionMgr = session.NewManager("")
	}
	if stdout == nil {
		stdout = os.Stdout
	}
	if stderr == nil {
		stderr = os.Stderr
	}
	return &Handler{
		sessionMgr:    sessionMgr,
		workspaceRoot: workspaceRoot,
		stdout:        stdout,
		stderr:        stderr,
	}
}

// HandleEvent dispatches Antigravity hook lifecycle events.
// "PreToolUse" (default) preserves the low-latency policy evaluation hot path without touching SQLite.
// "Stop" transitions the session activity state back to idle (always fail-open).
// "SessionStart" and "PreInvocation" inspect delivered handoff tickets and return injectSteps.
func (h *Handler) HandleEvent(event string, r io.Reader) error {
	ev := strings.TrimSpace(event)
	if ev == "" || strings.EqualFold(ev, "PreToolUse") {
		return h.Handle(r)
	}
	if strings.EqualFold(ev, "Stop") {
		return h.handleStop(r)
	}
	if strings.EqualFold(ev, "SessionStart") || strings.EqualFold(ev, "PreInvocation") {
		return h.handleHandoffInjection(ev, r)
	}
	return h.writeDecision(Output{Decision: "allow"})
}

func (h *Handler) handleStop(r io.Reader) error {
	var input Input
	if r != nil {
		if raw, err := io.ReadAll(r); err == nil && len(strings.TrimSpace(string(raw))) > 0 {
			_ = json.Unmarshal(raw, &input)
		}
	}

	effectiveWorkspace := h.workspaceRoot
	if payloadCWD := input.ExtractCWD(); payloadCWD != "" {
		effectiveWorkspace = payloadCWD
	}

	sessionID, _, hasSession := h.resolveSessionAndMode(&input, effectiveWorkspace)
	if hasSession && strings.TrimSpace(sessionID) != "" {
		if _, err := h.sessionMgr.SetActivity(sessionID, session.ActivityIdle, ""); err != nil {
			h.debugf("set session activity idle failed (%s): %v", sessionID, err)
		}
	}
	return h.writeDecision(Output{Decision: "allow"})
}

func (h *Handler) handleHandoffInjection(event string, r io.Reader) error {
	var input Input
	if r != nil {
		if raw, err := io.ReadAll(r); err == nil && len(strings.TrimSpace(string(raw))) > 0 {
			_ = json.Unmarshal(raw, &input)
		}
	}

	effectiveWorkspace := h.workspaceRoot
	if payloadCWD := input.ExtractCWD(); payloadCWD != "" {
		effectiveWorkspace = payloadCWD
	}

	sessionID, _, hasSession := h.resolveSessionAndMode(&input, effectiveWorkspace)
	if !hasSession || strings.TrimSpace(sessionID) == "" {
		return h.writeDecision(Output{Decision: "allow"})
	}

	if strings.EqualFold(event, "PreInvocation") {
		if _, actErr := h.sessionMgr.SetActivity(sessionID, session.ActivityWorking, ""); actErr != nil {
			h.debugf("set session activity working failed (%s): %v", sessionID, actErr)
		}
	}

	if strings.TrimSpace(effectiveWorkspace) == "" {
		return h.writeDecision(Output{Decision: "allow"})
	}

	sess, err := h.sessionMgr.Get(sessionID)
	if err != nil || sess == nil {
		return h.writeDecision(Output{Decision: "allow"})
	}

	dbPath := filepath.Join(effectiveWorkspace, ".guard", "state.db")
	if _, statErr := os.Stat(dbPath); statErr != nil {
		return h.writeDecision(Output{Decision: "allow"})
	}

	store, err := handoff.NewSQLiteStore(dbPath)
	if err != nil {
		h.debugf("open handoff store failed: %v", err)
		return h.writeDecision(Output{Decision: "allow"})
	}
	defer func() { _ = store.Close() }()

	board, err := handoff.NewMarkdownBoardWriter(filepath.Join(effectiveWorkspace, ".guard", "board"))
	if err != nil {
		h.debugf("open handoff board failed: %v", err)
		return h.writeDecision(Output{Decision: "allow"})
	}

	polRes := policy.LoadDetailed(effectiveWorkspace)
	coord, err := handoff.NewCoordinator(store, board, h.sessionMgr, effectiveWorkspace, core.ExtractModes(polRes.Policy), handoff.TrustPolicy{})
	if err != nil {
		h.debugf("init handoff coordinator failed: %v", err)
		return h.writeDecision(Output{Decision: "allow"})
	}

	ctx := context.Background()
	items, err := coord.Inbox(ctx, sess.Mode, sessionID)
	if err != nil || len(items) == 0 {
		return h.writeDecision(Output{Decision: "allow"})
	}

	deliveredSet := make(map[string]bool, len(sess.DeliveredHandoffIDs))
	for _, id := range sess.DeliveredHandoffIDs {
		deliveredSet[id] = true
	}

	var steps []InjectStep
	for _, it := range items {
		if deliveredSet[it.ID] {
			continue
		}
		targetMode := it.To.Mode
		if targetMode == "" {
			targetMode = sess.Mode
		}
		scopeLocked := handoff.ShouldApplyScopeLock(it, targetMode, nil)
		env, envErr := handoff.FormatEnvelope(it, scopeLocked)
		if envErr != nil {
			h.debugf("format envelope %s failed: %v", it.ID, envErr)
			continue
		}
		steps = append(steps, InjectStep{SystemMessage: env})
		_, _ = h.sessionMgr.MarkHandoffDelivered(sessionID, it.ID)
	}

	return h.writeDecision(Output{
		Decision:    "allow",
		InjectSteps: steps,
	})
}

// Handle reads a PreToolUse JSON payload from r, evaluates guardrail policy, records the event,
// and writes the decision JSON to stdout.
func (h *Handler) Handle(r io.Reader) error {
	raw, err := io.ReadAll(r)
	if err != nil || len(strings.TrimSpace(string(raw))) == 0 {
		return h.writeDecision(Output{Decision: "allow"})
	}

	var input Input
	if err := json.Unmarshal(raw, &input); err != nil {
		// Fail-open on malformed JSON to avoid crashing the agent runtime (NFR-4).
		h.debugf("malformed hook JSON payload: %v", err)
		return h.writeDecision(Output{Decision: "allow"})
	}

	toolName := input.ExtractToolName()
	targetPath := input.ExtractTargetPath()
	cmdLine := input.ExtractCommandLine()

	effectiveWorkspace := h.workspaceRoot
	if payloadCWD := input.ExtractCWD(); payloadCWD != "" {
		effectiveWorkspace = payloadCWD
	}
	effectiveCWD := effectiveWorkspace
	if strings.TrimSpace(effectiveCWD) == "" {
		effectiveCWD, _ = os.Getwd()
	}

	sessionID, mode, hasSession := h.resolveSessionAndMode(&input, effectiveWorkspace)

	var activeSess *session.Session
	if sessionID != "" && hasSession {
		if s, getErr := h.sessionMgr.Get(sessionID); getErr == nil && s != nil {
			activeSess = s
		}
	}

	// Highest-priority pause check before any policy evaluation (including ALL/QA modes).
	if activeSess != nil && activeSess.Paused {
		target := targetPath
		if target == "" {
			target = cmdLine
		}
		reason := buildPauseDenyReason(activeSess.PauseReason)
		if _, evErr := h.sessionMgr.AppendEvent(sessionID, session.Event{
			Timestamp:  time.Now(),
			ToolCallID: input.ExtractToolCallID(),
			Decision:   "deny",
			Tool:       toolName,
			Target:     target,
			RuleName:   "session-paused",
			Reason:     reason,
		}); evErr != nil {
			h.debugf("append pause event failed (%s): %v", sessionID, evErr)
		}
		_, _ = fmt.Fprintln(h.stderr, reason)
		return h.writeDecision(Output{
			Decision: "deny",
			Reason:   reason,
		})
	}

	var allowedWritePaths []string
	if activeSess != nil && len(activeSess.AllowedWritePaths) > 0 {
		allowedWritePaths = activeSess.AllowedWritePaths
	}

	homeDir, _ := os.UserHomeDir()
	polRes := policy.LoadDetailedWithOptions(policy.LoadOptions{
		EnvPath:       os.Getenv(policy.EnvPolicyPath),
		CWD:           effectiveCWD,
		WorkspaceRoot: effectiveWorkspace,
		HomeDir:       homeDir,
	})
	for _, w := range polRes.Warnings {
		h.debugf("policy warning: %s", w)
	}
	normalizer := NewFSPathNormalizer(effectiveWorkspace)
	dec := core.EvaluateRequest(polRes.Policy, core.EvalRequest{
		Mode:              mode,
		ToolName:          toolName,
		TargetPath:        targetPath,
		CommandLine:       cmdLine,
		AllowedWritePaths: allowedWritePaths,
		PathNormalizer:    normalizer,
	})
	h.debugf("evaluated mode=%s source=%s tool=%s allowed=%v", mode, polRes.Source, toolName, dec.Allowed)

	// Record event into session hub only when a tracked session exists.
	if sessionID != "" && hasSession {
		target := targetPath
		if target == "" {
			target = cmdLine
		}
		decisionStr := "allow"
		if !dec.Allowed {
			decisionStr = "deny"
		}
		if _, err := h.sessionMgr.AppendEvent(sessionID, session.Event{
			Timestamp:  time.Now(),
			ToolCallID: input.ExtractToolCallID(),
			Decision:   decisionStr,
			Tool:       toolName,
			Target:     target,
			RuleName:   dec.RuleName,
			Reason:     dec.Reason,
		}); err != nil {
			h.debugf("append session event failed (%s): %v", sessionID, err)
		}
	}

	if !dec.Allowed {
		_, _ = fmt.Fprintln(h.stderr, dec.Reason)
		return h.writeDecision(Output{
			Decision: "deny",
			Reason:   dec.Reason,
		})
	}

	return h.writeDecision(Output{Decision: "allow"})
}

func (h *Handler) resolveSessionAndMode(input *Input, workspaceRoot string) (string, string, bool) {
	candidates := candidateSessionIDs(input)

	// 1. Highest priority: first candidate ID that exists in the active session store.
	// Checking all candidates prevents an outer GUARD_SESSION_ID (e.g. during nested tests)
	// from masking a valid session present in the payload.
	for _, id := range candidates {
		if sess, err := h.sessionMgr.Get(id); err == nil {
			if m := core.NormalizeMode(sess.Mode); m != "" {
				return id, m, true
			}
		}
	}

	fallbackID := ""
	if len(candidates) > 0 {
		fallbackID = candidates[0]
	}

	// 2. Fallback: environment variables -> workspace .agents/current_mode -> DEV
	return fallbackID, policy.ResolveWorkspaceMode(workspaceRoot), false
}

func (h *Handler) debugf(format string, args ...any) {
	if strings.TrimSpace(os.Getenv("GUARD_DEBUG")) == "1" && h.stderr != nil {
		_, _ = fmt.Fprintf(h.stderr, "[guard:debug] "+format+"\n", args...)
	}
}

func candidateSessionIDs(input *Input) []string {
	raw := []string{
		os.Getenv("GUARD_SESSION_ID"),
		input.ExtractSessionID(),
		os.Getenv("SESSION_ID"),
		os.Getenv("CONVERSATION_ID"),
	}
	var out []string
	seen := make(map[string]bool, len(raw))
	for _, v := range raw {
		id := strings.TrimSpace(v)
		if id != "" && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

func buildPauseDenyReason(pauseReason string) string {
	trimmed := strings.TrimSpace(pauseReason)
	if trimmed != "" {
		return fmt.Sprintf(
			"[GUARD PAUSED] 운영자에 의해 현재 세션이 일시정지되었습니다 (사유: %s). 재시도·우회하지 말고 즉시 현재 턴을 종료하고 운영자의 재개 안내를 대기하세요.",
			trimmed,
		)
	}
	return "[GUARD PAUSED] 운영자에 의해 현재 세션이 일시정지되었습니다. 재시도·우회하지 말고 즉시 현재 턴을 종료하고 운영자의 재개 안내를 대기하세요."
}

func (h *Handler) writeDecision(out Output) error {
	b, err := json.Marshal(out)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(h.stdout, string(b))
	return err
}
