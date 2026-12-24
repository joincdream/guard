package launcher

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/charmbracelet/x/term"
	"github.com/creack/pty"

	"guard/internal/core"
	"guard/internal/hub/handoff"
	"guard/internal/hub/policy"
	"guard/internal/hub/session"
	"guard/internal/i18n"
)

// Launcher spawns an agent command under an isolated guardrail session and manages its lifecycle.
type Launcher struct {
	sessionMgr *session.Manager
	handoffMgr *handoff.Manager
	stdout     io.Writer
	stderr     io.Writer
}

// New creates a new Launcher instance.
func New(sessionMgr *session.Manager, stdout, stderr io.Writer) *Launcher {
	if sessionMgr == nil {
		sessionMgr = session.NewManager("")
	}
	if stdout == nil {
		stdout = os.Stdout
	}
	if stderr == nil {
		stderr = os.Stderr
	}
	return &Launcher{
		sessionMgr: sessionMgr,
		stdout:     stdout,
		stderr:     stderr,
	}
}

// WithHandoffManager injects a custom handoff.Manager (useful for tests or custom paths).
func (l *Launcher) WithHandoffManager(m *handoff.Manager) *Launcher {
	l.handoffMgr = m
	return l
}

// Run performs stale session GC, prints the briefing banner, binds a new session to the spawned
// child process PID, and guarantees graceful session cleanup on exit. Returns the child exit code.
func (l *Launcher) Run(mode string, workspace string, cmdArgs []string) int {
	if len(cmdArgs) == 0 {
		fmt.Fprintln(l.stderr, i18n.T("launcher.err.no_cmd"))
		return 1
	}

	normalizedMode := core.NormalizeMode(mode)
	if normalizedMode == "" {
		normalizedMode = core.ModeDev
	}

	// Self-healing GC before launching a new session (FR-4.2), scoped to this workspace.
	_, _ = l.sessionMgr.CleanStaleSessionsByWorkspace(workspace)

	sessionID := generateSessionID()
	polRes := policy.LoadDetailed(workspace)

	// Bootstrap Antigravity Skill and PreToolUse hook before spawning the child process.
	homeDir, _ := os.UserHomeDir()
	skillPath, skillCreated, skillErr := EnsureAgentSkill(homeDir)
	if skillErr != nil {
		fmt.Fprintf(l.stderr, "⚠️  [Bootstrap] Skill registration warning: %v\n", skillErr)
	}

	var hookPath string
	var hookUpdated bool
	var rulePath string
	var ruleCreated bool
	if filepath.Base(cmdArgs[0]) == "agy" {
		var hookErr error
		hookPath, hookUpdated, hookErr = EnsureWorkspaceHook(workspace)
		if hookErr != nil {
			fmt.Fprintf(l.stderr, "⚠️  [Bootstrap] Hook registration warning: %v\n", hookErr)
		}
		var ruleErr error
		rulePath, ruleCreated, ruleErr = EnsureWorkflowRule(workspace)
		if ruleErr != nil {
			fmt.Fprintf(l.stderr, "⚠️  [Bootstrap] Workflow rule registration warning: %v\n", ruleErr)
		}
	}

	// Claim any buffered approved/queued handoffs targeting this mode and bind conditional Scope Lock.
	var (
		inboxPath         string
		deliveredHandoffs int
		initialScopePaths []string
		syncCoord         handoff.Coordinator
		bootstrapInbox    []handoff.HandoffItem
	)
	knownModes := core.ExtractModes(polRes.Policy)
	if l.handoffMgr != nil {
		l.handoffMgr.SetKnownModes(knownModes)
		var pathErr error
		inboxPath, pathErr = l.handoffMgr.InboxPath(sessionID)
		if pathErr != nil {
			fmt.Fprintf(l.stderr, "⚠️  [Handoff] Inbox path warning: %v\n", pathErr)
		}

		claimed, claimErr := l.handoffMgr.ConsumePendingForMode(normalizedMode, sessionID)
		if claimErr != nil {
			fmt.Fprintf(l.stderr, "⚠️  [Handoff] Offline queue delivery warning: %v\n", claimErr)
		} else if len(claimed) > 0 {
			deliveredHandoffs = len(claimed)
			seen := make(map[string]bool)
			for _, it := range claimed {
				if !handoff.ShouldApplyScopeLock(it, normalizedMode, nil) {
					continue
				}
				for _, target := range it.Targets {
					if !seen[target] {
						seen[target] = true
						initialScopePaths = append(initialScopePaths, target)
					}
				}
			}
		}
	} else {
		inboxPath = filepath.Join(l.sessionMgr.Dir(), sessionID+".inbox")
		dbPath := filepath.Join(workspace, ".guard", "state.db")
		boardDir := filepath.Join(workspace, ".guard", "board")
		if store, sErr := handoff.NewSQLiteStore(dbPath); sErr == nil {
			defer func() { _ = store.Close() }()
			if board, bErr := handoff.NewMarkdownBoardWriter(boardDir); bErr == nil {
				if coord, cErr := handoff.NewCoordinator(store, board, l.sessionMgr, workspace, knownModes, handoff.TrustPolicy{}); cErr == nil {
					syncCoord = coord
					inboxItems, inboxErr := coord.Inbox(context.Background(), normalizedMode, sessionID)
					if inboxErr != nil {
						fmt.Fprintf(l.stderr, "⚠️  [Handoff] Inbox sync warning: %v\n", inboxErr)
					} else if len(inboxItems) > 0 {
						bootstrapInbox = inboxItems
						deliveredHandoffs = len(inboxItems)
						seen := make(map[string]bool)
						for _, it := range inboxItems {
							if !handoff.ShouldApplyScopeLock(it, normalizedMode, nil) {
								continue
							}
							for _, target := range it.Targets {
								if !seen[target] {
									seen[target] = true
									initialScopePaths = append(initialScopePaths, target)
								}
							}
						}
					}
				}
			}
		}
	}

	PrintBanner(l.stdout, BannerInfo{
		Mode:              normalizedMode,
		SessionID:         sessionID,
		Workspace:         workspace,
		PolicySource:      polRes.Source,
		PolicyWarnings:    polRes.Warnings,
		CmdName:           cmdArgs[0],
		SkillPath:         skillPath,
		SkillCreated:      skillCreated,
		HookPath:          hookPath,
		HookUpdated:       hookUpdated,
		HasHook:           HasWorkspaceHook(workspace),
		RulePath:          rulePath,
		RuleCreated:       ruleCreated,
		DeliveredHandoffs: deliveredHandoffs,
		InboxPath:         inboxPath,
	})

	// Set terminal tab/window title to reflect the active guard mode
	setTerminalTitle(l.stdout, fmt.Sprintf("[%s] %s (%s)", normalizedMode, filepath.Base(cmdArgs[0]), sessionID))

	cmd := exec.Command(cmdArgs[0], cmdArgs[1:]...)
	envOverrides := map[string]string{
		"AGENT_MODE":       normalizedMode,
		"GUARD_SESSION_ID": sessionID,
	}
	if inboxPath != "" {
		envOverrides["GUARD_INBOX_PATH"] = inboxPath
	}
	cmd.Env = mergeEnv(os.Environ(), envOverrides)

	if len(bootstrapInbox) > 0 && inboxPath != "" {
		if writeErr := writeBootstrapInbox(inboxPath, bootstrapInbox, normalizedMode); writeErr != nil {
			fmt.Fprintf(l.stderr, "⚠️  [Handoff] Inbox write warning: %v\n", writeErr)
		}
	}

	// Pre-create session file before spawning the child process so fast child processes
	// always observe the session file even under -race scheduling overhead.
	sess := &session.Session{
		ID:                sessionID,
		Mode:              normalizedMode,
		PID:               os.Getpid(),
		Workspace:         workspace,
		AllowedWritePaths: initialScopePaths,
	}
	if err := l.sessionMgr.Create(sess); err != nil {
		fmt.Fprintf(l.stderr, "⚠️  [Session] Failed to persist session %s: %v\n", session.ShortID(sessionID), err)
	} else if syncCoord != nil {
		if syncErr := syncCoord.SyncSessionScope(context.Background(), normalizedMode, sessionID); syncErr != nil {
			fmt.Fprintf(l.stderr, "⚠️  [Handoff] Session scope sync warning: %v\n", syncErr)
		} else if refreshed, getErr := l.sessionMgr.Get(sessionID); getErr == nil && refreshed != nil {
			sess.AllowedWritePaths = refreshed.AllowedWritePaths
		}
	}

	usePTY := term.IsTerminal(os.Stdin.Fd()) && isTerminalWriter(l.stdout)

	var (
		ptmx           *os.File
		ctrlListener   net.Listener
		activeSockPath string
		oldTermState   *term.State
		stdinFd        uintptr
		outputDone     chan struct{}
		streamHub      *ptyStreamHub
	)

	// Cleanup order strictly enforced on exit (including panic or startup error):
	// streamHub.Close() -> listener.Close() -> .sock remove -> ptmx.Close() -> term.Restore() -> session/inbox cleanup.
	defer func() {
		if streamHub != nil {
			streamHub.Close("session_closed")
		}
		if ctrlListener != nil {
			_ = ctrlListener.Close()
		}
		if activeSockPath != "" {
			_ = os.Remove(activeSockPath)
		}
		if ptmx != nil {
			_ = ptmx.Close()
		}
		if oldTermState != nil {
			_ = term.Restore(stdinFd, oldTermState)
		}
		_ = l.sessionMgr.Delete(sessionID)
		if inboxPath != "" {
			if rmErr := os.Remove(inboxPath); rmErr != nil && !errors.Is(rmErr, os.ErrNotExist) {
				fmt.Fprintf(l.stderr, "⚠️  [Handoff] Failed to clean inbox %s: %v\n", inboxPath, rmErr)
			}
		}
	}()

	if usePTY {
		var ptyErr error
		ptmx, ptyErr = pty.Start(cmd)
		if ptyErr != nil {
			fmt.Fprint(l.stderr, i18n.T("launcher.err.start_failed", cmdArgs[0], ptyErr))
			return 1
		}

		pw := newPTYWriter(ptmx, promptSubmitDelay)
		outputBuf := newPTYOutputBuffer()

		stdinFd = os.Stdin.Fd()
		_ = pty.InheritSize(os.Stdin, ptmx)
		initCols, initRows := defaultPTYCols, defaultPTYRows
		if rows, cols, sizeErr := pty.Getsize(ptmx); sizeErr == nil && cols > 0 && rows > 0 {
			initCols, initRows = cols, rows
		}
		streamHub = newPTYStreamHub(initCols, initRows)

		sockPath := l.sessionMgr.SocketPath(sessionID)
		if ln, sockErr := startControlSocket(sockPath, controlSocketHandlers{
			onPrompt: pw.WritePrompt,
			onTail:   outputBuf.Tail,
			hub:      streamHub,
			onInput: func(data []byte) error {
				_, err := pw.WriteRaw(data)
				return err
			},
			onResize: func(cols, rows int) error {
				return pty.Setsize(ptmx, &pty.Winsize{
					Rows: uint16(rows),
					Cols: uint16(cols),
				})
			},
		}); sockErr != nil {
			fmt.Fprintf(l.stderr, "⚠️  [Control] Failed to bind control socket %s (continuing without push): %v\n", sockPath, sockErr)
		} else {
			ctrlListener = ln
			activeSockPath = sockPath
		}

		if st, rawErr := term.MakeRaw(stdinFd); rawErr != nil {
			fmt.Fprintf(l.stderr, "⚠️  [Terminal] Failed to enter raw mode: %v\n", rawErr)
		} else {
			oldTermState = st
		}

		// Relay host stdin -> PTY master (serialized with socket push writes).
		go func() {
			buf := make([]byte, 4096)
			for {
				n, readErr := os.Stdin.Read(buf)
				if n > 0 {
					if _, writeErr := pw.WriteRaw(buf[:n]); writeErr != nil {
						return
					}
				}
				if readErr != nil {
					return
				}
			}
		}()

		// Relay PTY master -> host stdout, sanitized output ring buffer, and live PTY hub.
		outputDone = make(chan struct{})
		go func() {
			defer close(outputDone)
			_, _ = io.Copy(io.MultiWriter(l.stdout, outputBuf, streamHub), ptmx)
		}()
	} else {
		cmd.Stdin = os.Stdin
		cmd.Stdout = l.stdout
		cmd.Stderr = l.stderr
		if err := cmd.Start(); err != nil {
			fmt.Fprint(l.stderr, i18n.T("launcher.err.start_failed", cmdArgs[0], err))
			return 1
		}
	}

	// Bind session file to the actual child process PID and optional control socket path.
	sess.PID = cmd.Process.Pid
	sess.ControlSocketPath = activeSockPath
	if err := l.sessionMgr.Save(sess); err != nil {
		fmt.Fprintf(l.stderr, "⚠️  [Session] Failed to update session PID %s: %v\n", session.ShortID(sessionID), err)
	}

	doneCh := make(chan struct{})

	// Forward termination signals to the child process so defer cleanup runs cleanly.
	sigCh := make(chan os.Signal, 2)
	if usePTY {
		// In raw mode, Ctrl+C is delivered as \x03 through the PTY; forward SIGTERM/SIGHUP.
		signal.Notify(sigCh, syscall.SIGTERM, syscall.SIGHUP)
	} else {
		signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	}
	defer signal.Stop(sigCh)

	go func() {
		for {
			select {
			case sig := <-sigCh:
				if cmd.Process != nil {
					_ = cmd.Process.Signal(sig)
				}
			case <-doneCh:
				return
			}
		}
	}()

	if usePTY {
		winchCh := make(chan os.Signal, 1)
		signal.Notify(winchCh, syscall.SIGWINCH)
		defer signal.Stop(winchCh)
		go func() {
			for {
				select {
				case <-winchCh:
					_ = pty.InheritSize(os.Stdin, ptmx)
					if streamHub != nil {
						if rows, cols, sizeErr := pty.Getsize(ptmx); sizeErr == nil && cols > 0 && rows > 0 {
							streamHub.NotifySize(cols, rows)
						}
					}
				case <-doneCh:
					return
				}
			}
		}()
	}

	// Watch session file for mode changes made via 'guard top' and update terminal title dynamically
	go func() {
		lastMode := normalizedMode
		ticker := time.NewTicker(1 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				sess, err := l.sessionMgr.Get(sessionID)
				if err == nil && sess.Mode != "" && sess.Mode != lastMode {
					lastMode = sess.Mode
					setTerminalTitle(l.stdout, fmt.Sprintf("[%s] %s (%s)", sess.Mode, filepath.Base(cmdArgs[0]), sessionID))
				}
			case <-doneCh:
				return
			}
		}
	}()

	err := cmd.Wait()
	close(doneCh)
	if outputDone != nil {
		select {
		case <-outputDone:
		case <-time.After(200 * time.Millisecond):
		}
	}
	if streamHub != nil {
		streamHub.Close("session_closed")
	}

	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return exitErr.ExitCode()
		}
		return 1
	}
	return 0
}

func generateSessionID() string {
	b := make([]byte, 4)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("pid%d", os.Getpid())
	}
	return hex.EncodeToString(b)
}

func mergeEnv(base []string, overrides map[string]string) []string {
	out := make([]string, 0, len(base)+len(overrides))
	for _, kv := range base {
		k, _, ok := strings.Cut(kv, "=")
		if ok {
			if _, replaced := overrides[k]; replaced {
				continue
			}
		}
		out = append(out, kv)
	}
	for k, v := range overrides {
		out = append(out, k+"="+v)
	}
	return out
}

func setTerminalTitle(w io.Writer, title string) {
	if isTerminalWriter(w) {
		// OSC 0 ; <title> BEL (sets terminal window and icon/tab title)
		fmt.Fprintf(w, "\033]0;%s\007", title)
	}
}

func isTerminalWriter(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok || f == nil {
		return false
	}
	return term.IsTerminal(f.Fd())
}

func writeBootstrapInbox(inboxPath string, items []handoff.HandoffItem, mode string) error {
	if err := os.MkdirAll(filepath.Dir(inboxPath), 0o700); err != nil {
		return err
	}
	var b strings.Builder
	for i, it := range items {
		scopeLocked := handoff.ShouldApplyScopeLock(it, mode, nil)
		env, err := handoff.FormatEnvelope(it, scopeLocked)
		if err != nil {
			return err
		}
		if i > 0 {
			b.WriteString("\n")
		}
		b.WriteString(env)
		if !strings.HasSuffix(env, "\n") {
			b.WriteString("\n")
		}
	}
	return os.WriteFile(inboxPath, []byte(b.String()), 0o600)
}
