package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"guard/internal/core"
	"guard/internal/hub/handoff"
	"guard/internal/hub/policy"
	"guard/internal/hub/session"
	"guard/internal/i18n"
)

type multiStringFlag []string

func (m *multiStringFlag) String() string {
	return strings.Join(*m, ",")
}

func (m *multiStringFlag) Set(val string) error {
	for _, part := range strings.Split(val, ",") {
		trimmed := strings.TrimSpace(part)
		if trimmed != "" {
			*m = append(*m, trimmed)
		}
	}
	return nil
}

func (a *cliApp) knownModes() []string {
	polRes := policy.LoadDetailed(a.workspaceRoot)
	return core.ExtractModes(polRes.Policy)
}

func (a *cliApp) loadTrustPolicy() handoff.TrustPolicy {
	candidates := a.policyCandidatePaths()
	for _, p := range candidates {
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var raw struct {
			Handoff *handoff.TrustPolicy `yaml:"handoff"`
		}
		if err := yaml.Unmarshal(data, &raw); err != nil || raw.Handoff == nil {
			continue
		}
		tp := *raw.Handoff
		if !strings.Contains(string(data), "require_manual_if_scope_lock") {
			tp.RequireManualIfScopeLock = true
		}
		return tp
	}
	return handoff.TrustPolicy{RequireManualIfScopeLock: true}
}

func (a *cliApp) policyCandidatePaths() []string {
	var out []string
	seen := make(map[string]bool)
	add := func(p string) {
		trimmed := strings.TrimSpace(p)
		if trimmed == "" {
			return
		}
		cleaned := filepath.Clean(trimmed)
		if !seen[cleaned] {
			seen[cleaned] = true
			out = append(out, cleaned)
		}
	}

	if envPath := os.Getenv(policy.EnvPolicyPath); envPath != "" {
		add(envPath)
	}
	if ws := strings.TrimSpace(a.workspaceRoot); ws != "" {
		add(filepath.Join(ws, policy.PolicyFileName))
		add(filepath.Join(ws, ".agents", policy.PolicyFileName))
	}
	if cwd, err := os.Getwd(); err == nil && strings.TrimSpace(cwd) != "" {
		add(filepath.Join(cwd, policy.PolicyFileName))
	}
	if home, err := os.UserHomeDir(); err == nil && strings.TrimSpace(home) != "" {
		add(filepath.Join(home, ".config", "guard", policy.PolicyFileName))
	}
	return out
}

func (a *cliApp) ensureHandoffManager() (*handoff.Manager, error) {
	if a.handoffMgr != nil {
		return a.handoffMgr, nil
	}
	mgr, err := handoff.NewManager("", a.sessMgr.Dir())
	if err != nil {
		return nil, err
	}
	mgr.SetKnownModes(a.knownModes())
	a.handoffMgr = mgr
	return mgr, nil
}

func (a *cliApp) resolveTemplateSearchDirs(overrideDir string) []string {
	tp := a.loadTrustPolicy()
	return handoff.DefaultTemplateSearchDirs(a.workspaceRoot, tp.TemplateDir, overrideDir)
}

func (a *cliApp) openHandoffCoordinator() (handoff.Coordinator, func(), error) {
	if a.handoffCoord != nil {
		return a.handoffCoord, func() {}, nil
	}
	dbPath := filepath.Join(a.workspaceRoot, ".guard", "state.db")
	boardDir := filepath.Join(a.workspaceRoot, ".guard", "board")

	store, err := handoff.NewSQLiteStore(dbPath)
	if err != nil {
		return nil, func() {}, err
	}
	trust := a.loadTrustPolicy()
	renderer, err := handoff.NewTemplateRenderer(a.resolveTemplateSearchDirs(""))
	if err != nil {
		// Fall back to built-in renderer if configured template_dir is invalid
		renderer, err = handoff.NewTemplateRenderer(nil)
		if err != nil {
			_ = store.Close()
			return nil, func() {}, err
		}
	}
	board, err := handoff.NewMarkdownBoardWriterWithRenderer(boardDir, renderer)
	if err != nil {
		_ = store.Close()
		return nil, func() {}, err
	}

	// Best-effort one-time legacy queue.json migration when state.db is empty (FR-10).
	if legacyDir, err := handoff.DefaultHandoffDir(); err == nil {
		legacyPath := filepath.Join(legacyDir, "queue.json")
		_, _ = handoff.MigrateLegacyQueue(context.Background(), legacyPath, store, board)
	}

	coord, err := handoff.NewCoordinatorWithRenderer(store, board, a.sessMgr, a.workspaceRoot, a.knownModes(), trust, renderer)
	if err != nil {
		_ = store.Close()
		return nil, func() {}, err
	}
	return coord, func() { _ = store.Close() }, nil
}

func (a *cliApp) runHandoff(args []string) int {
	if len(args) == 0 {
		a.printHandoffHelp()
		return 1
	}

	sub := strings.ToLower(strings.TrimSpace(args[0]))
	switch sub {
	case "send":
		return a.runHandoffSend(args[1:])
	case "approve":
		return a.runHandoffApprove(args[1:])
	case "reject":
		return a.runHandoffReject(args[1:])
	case "close":
		return a.runHandoffClose(args[1:])
	case "reopen":
		return a.runHandoffReopen(args[1:])
	case "delete":
		return a.runHandoffDelete(args[1:])
	case "inbox":
		return a.runHandoffInbox(args[1:])
	case "show":
		return a.runHandoffShow(args[1:])
	case "watch":
		return a.runHandoffWatch(args[1:])
	case "templates":
		return a.runHandoffTemplates(args[1:])
	case "help", "-h", "--help":
		a.printHandoffHelp()
		return 0
	default:
		fmt.Fprintf(a.stderr, "unknown handoff subcommand: %s\n", sub)
		a.printHandoffHelp()
		return 1
	}
}

func (a *cliApp) runHandoffSend(args []string) int {
	fs := flag.NewFlagSet("handoff send", flag.ContinueOnError)
	fs.SetOutput(a.stderr)

	var (
		toRaw          string
		typeRaw        string
		threadID       string
		parentID       string
		summary        string
		payload        string
		goal           string
		defectID       string
		severity       string
		targetsFromGit bool
		refs           multiStringFlag
		targets        multiStringFlag
		criteria       multiStringFlag
		testCmds       multiStringFlag
		questions      multiStringFlag
	)

	fs.StringVar(&toRaw, "to", "", "Target mode or session ID")
	fs.StringVar(&typeRaw, "type", string(handoff.TypeTask), "Handoff type (task|verify|fix|review)")
	fs.StringVar(&threadID, "thread", "", "Target thread root ID")
	fs.StringVar(&parentID, "parent", "", "Legacy alias: parent message ID (resolved to its thread)")
	fs.StringVar(&summary, "m", "", "Short summary message (required)")
	fs.StringVar(&summary, "summary", "", "Short summary message (required)")
	fs.StringVar(&payload, "payload", "", "Optional inline instructions")
	fs.StringVar(&goal, "goal", "", "Goal for task ticket")
	fs.StringVar(&defectID, "defect", "", "Defect ID for fix ticket")
	fs.StringVar(&severity, "severity", "", "Severity (critical|high|medium|low) for fix ticket")
	fs.BoolVar(&targetsFromGit, "targets-from-git", false, "Auto-populate targets from git diff --name-only")
	fs.Var(&refs, "ref", "Reference document path (repeatable or comma-separated)")
	fs.Var(&targets, "targets", "Target file/glob path (repeatable or comma-separated)")
	fs.Var(&criteria, "criteria", "Acceptance criteria (repeatable)")
	fs.Var(&testCmds, "test-cmd", "Test command for verify ticket (repeatable)")
	fs.Var(&questions, "question", "Question for review ticket (repeatable)")

	if err := fs.Parse(args); err != nil {
		return 1
	}

	for _, pos := range fs.Args() {
		trimmed := strings.TrimSpace(pos)
		if trimmed != "" {
			refs = append(refs, trimmed)
		}
	}

	if targetsFromGit {
		gitTargets, err := gitModifiedFiles(a.workspaceRoot)
		if err != nil {
			fmt.Fprintf(a.stderr, "error: collect targets from git: %v\n", err)
			return 1
		}
		targets = append(targets, gitTargets...)
	}

	knownModes := a.knownModes()
	toNode, err := handoff.ParseTargetWithModes(toRaw, knownModes)
	if err != nil {
		fmt.Fprintf(a.stderr, "error: %v\n", err)
		return 1
	}

	var details *handoff.HandoffDetails
	if goal != "" || len(criteria) > 0 || len(testCmds) > 0 || defectID != "" || severity != "" || len(questions) > 0 {
		details = &handoff.HandoffDetails{
			Goal:               strings.TrimSpace(goal),
			AcceptanceCriteria: []string(criteria),
			TestCommands:       []string(testCmds),
			DefectID:           strings.TrimSpace(defectID),
			Severity:           strings.TrimSpace(severity),
			Questions:          []string(questions),
		}
	}

	fromNode := a.resolveSenderNode(knownModes)

	// Legacy injected v1 Manager path (for backward-compatible tests)
	if a.handoffMgr != nil {
		item := handoff.HandoffItem{
			ParentID:   strings.TrimSpace(parentID),
			Type:       handoff.HandoffType(strings.ToLower(strings.TrimSpace(typeRaw))),
			From:       fromNode,
			To:         toNode,
			Summary:    strings.TrimSpace(summary),
			Details:    details,
			References: []string(refs),
			Targets:    []string(targets),
			Payload:    strings.TrimSpace(payload),
		}
		enqueued, err := a.handoffMgr.Enqueue(item)
		if err != nil {
			fmt.Fprintf(a.stderr, "error: enqueue handoff: %v\n", err)
			return 1
		}
		fmt.Fprintf(a.stdout, "Handoff queued: %s [%s] -> %s (%s)\n",
			enqueued.ID, strings.ToUpper(string(enqueued.Type)), formatHandoffNode(enqueued.To), enqueued.Summary)
		return 0
	}

	coord, cleanup, err := a.openHandoffCoordinator()
	if err != nil {
		fmt.Fprintf(a.stderr, "error: initialize handoff coordinator: %v\n", err)
		return 1
	}
	defer cleanup()

	created, err := coord.Send(context.Background(), handoff.SendRequest{
		ThreadID:   strings.TrimSpace(threadID),
		ParentID:   strings.TrimSpace(parentID),
		Type:       handoff.HandoffType(strings.ToLower(strings.TrimSpace(typeRaw))),
		From:       fromNode,
		To:         toNode,
		Summary:    strings.TrimSpace(summary),
		Details:    details,
		References: []string(refs),
		Targets:    []string(targets),
		Payload:    strings.TrimSpace(payload),
	})
	if err != nil {
		fmt.Fprintf(a.stderr, "error: send handoff: %v\n", err)
		return 1
	}

	fmt.Fprintf(a.stdout, "Handoff queued: %s [%s] -> %s (%s) [status=%s]\n",
		created.ID,
		strings.ToUpper(string(created.Type)),
		formatHandoffNode(created.To),
		created.Summary,
		created.Status,
	)
	return 0
}

func (a *cliApp) runHandoffClose(args []string) int {
	if len(args) != 1 || strings.TrimSpace(args[0]) == "" {
		fmt.Fprintln(a.stderr, "usage: guard handoff close <root-id>")
		return 1
	}
	coord, cleanup, err := a.openHandoffCoordinator()
	if err != nil {
		fmt.Fprintf(a.stderr, "error: initialize handoff coordinator: %v\n", err)
		return 1
	}
	defer cleanup()

	st, err := coord.CloseThread(context.Background(), strings.TrimSpace(args[0]), "user")
	if err != nil {
		fmt.Fprintf(a.stderr, "error: close thread: %v\n", err)
		return 1
	}
	fmt.Fprintf(a.stdout, "Thread closed: %s [status=%s]\n", st.RootID, st.Status)
	return 0
}

func (a *cliApp) runHandoffReopen(args []string) int {
	if len(args) != 1 || strings.TrimSpace(args[0]) == "" {
		fmt.Fprintln(a.stderr, "usage: guard handoff reopen <root-id>")
		return 1
	}
	coord, cleanup, err := a.openHandoffCoordinator()
	if err != nil {
		fmt.Fprintf(a.stderr, "error: initialize handoff coordinator: %v\n", err)
		return 1
	}
	defer cleanup()

	st, err := coord.ReopenThread(context.Background(), strings.TrimSpace(args[0]), "user")
	if err != nil {
		fmt.Fprintf(a.stderr, "error: reopen thread: %v\n", err)
		return 1
	}
	fmt.Fprintf(a.stdout, "Thread reopened: %s [status=%s]\n", st.RootID, st.Status)
	return 0
}

func (a *cliApp) runHandoffDelete(args []string) int {
	fs := flag.NewFlagSet("handoff delete", flag.ContinueOnError)
	fs.SetOutput(a.stderr)

	var (
		threadID  string
		messageID string
	)
	fs.StringVar(&threadID, "thread", "", "Delete entire thread and its board by root ID")
	fs.StringVar(&messageID, "message", "", "Delete a single message by ID")

	if err := fs.Parse(args); err != nil {
		return 1
	}
	threadID = strings.TrimSpace(threadID)
	messageID = strings.TrimSpace(messageID)
	if (threadID == "" && messageID == "") || (threadID != "" && messageID != "") {
		fmt.Fprintln(a.stderr, "usage: guard handoff delete (--thread <root-id> | --message <message-id>)")
		return 1
	}

	coord, cleanup, err := a.openHandoffCoordinator()
	if err != nil {
		fmt.Fprintf(a.stderr, "error: initialize handoff coordinator: %v\n", err)
		return 1
	}
	defer cleanup()

	if threadID != "" {
		if err := coord.DeleteThread(context.Background(), threadID); err != nil {
			fmt.Fprintf(a.stderr, "error: delete thread: %v\n", err)
			return 1
		}
		fmt.Fprintf(a.stdout, "Thread deleted: %s\n", threadID)
		return 0
	}

	rootID, err := coord.DeleteMessage(context.Background(), messageID)
	if err != nil {
		fmt.Fprintf(a.stderr, "error: delete message: %v\n", err)
		return 1
	}
	fmt.Fprintf(a.stdout, "Message deleted: %s (thread=%s)\n", messageID, rootID)
	return 0
}

func (a *cliApp) runHandoffInbox(args []string) int {
	fs := flag.NewFlagSet("handoff inbox", flag.ContinueOnError)
	fs.SetOutput(a.stderr)

	var (
		showAll   bool
		statusRaw string
		mode      string
		sessionID string
		asJSON    bool
	)

	fs.BoolVar(&showAll, "all", false, "Include all messages across open and closed threads")
	fs.StringVar(&statusRaw, "status", "", "Filter by status (pending_approval|sent|rejected)")
	fs.StringVar(&mode, "mode", "", "Filter by target mode")
	fs.StringVar(&sessionID, "session", "", "Filter by target session ID")
	fs.BoolVar(&asJSON, "json", false, "Output as JSON")

	if err := fs.Parse(args); err != nil {
		return 1
	}

	var (
		items []handoff.HandoffItem
		err   error
	)
	if a.handoffMgr != nil {
		filter := handoff.ListFilter{
			Status:      handoff.HandoffStatus(strings.ToLower(strings.TrimSpace(statusRaw))),
			ToMode:      mode,
			ToSessionID: sessionID,
			OnlyActive:  !showAll && statusRaw == "",
		}
		items, err = a.handoffMgr.List(filter)
	} else {
		coord, cleanup, cErr := a.openHandoffCoordinator()
		if cErr != nil {
			fmt.Fprintf(a.stderr, "error: initialize handoff coordinator: %v\n", cErr)
			return 1
		}
		defer cleanup()

		if showAll || strings.TrimSpace(statusRaw) != "" {
			filter := handoff.ListFilter{
				Status:      handoff.HandoffStatus(strings.ToLower(strings.TrimSpace(statusRaw))),
				ToMode:      mode,
				ToSessionID: sessionID,
			}
			items, err = coord.List(context.Background(), filter)
		} else {
			queryMode := strings.TrimSpace(mode)
			querySession := strings.TrimSpace(sessionID)
			if queryMode == "" && querySession == "" {
				sender := a.resolveSenderNode(a.knownModes())
				queryMode = sender.Mode
				querySession = sender.SessionID
			}
			items, err = coord.Inbox(context.Background(), queryMode, querySession)
		}
	}
	if err != nil {
		fmt.Fprintf(a.stderr, "error: list handoff queue: %v\n", err)
		return 1
	}

	if asJSON {
		out, err := json.MarshalIndent(items, "", "  ")
		if err != nil {
			fmt.Fprintf(a.stderr, "error: marshal handoff items: %v\n", err)
			return 1
		}
		fmt.Fprintln(a.stdout, string(out))
		return 0
	}

	if len(items) == 0 {
		fmt.Fprintln(a.stdout, "No handoff tickets found.")
		return 0
	}

	fmt.Fprintf(a.stdout, "%-22s %-7s %-18s %-17s %-10s %s\n", "ID", "TYPE", "ROUTE", "STATUS", "UPDATED", "SUMMARY")
	fmt.Fprintln(a.stdout, strings.Repeat("-", 100))
	for _, it := range items {
		route := fmt.Sprintf("%s -> %s", formatHandoffNode(it.From), formatHandoffNode(it.To))
		fmt.Fprintf(a.stdout, "%-22s %-7s %-18s %-17s %-10s %s\n",
			it.ID,
			strings.ToUpper(string(it.Type)),
			route,
			string(it.Status),
			i18n.RelativeTime(it.UpdatedAt),
			it.Summary,
		)
	}
	return 0
}

func (a *cliApp) runHandoffShow(args []string) int {
	fs := flag.NewFlagSet("handoff show", flag.ContinueOnError)
	fs.SetOutput(a.stderr)

	var asJSON bool
	fs.BoolVar(&asJSON, "json", false, "Output as JSON")
	if err := fs.Parse(reorderPositionalFirst(args)); err != nil {
		return 1
	}
	if fs.NArg() != 1 || strings.TrimSpace(fs.Arg(0)) == "" {
		fmt.Fprintln(a.stderr, "usage: guard handoff show <id> [--json]")
		return 1
	}

	coord, cleanup, err := a.openHandoffCoordinator()
	if err != nil {
		fmt.Fprintf(a.stderr, "error: initialize handoff coordinator: %v\n", err)
		return 1
	}
	defer cleanup()

	it, err := coord.Get(context.Background(), strings.TrimSpace(fs.Arg(0)))
	if err != nil {
		fmt.Fprintf(a.stderr, "error: get handoff: %v\n", err)
		return 1
	}

	if asJSON {
		out, err := json.MarshalIndent(it, "", "  ")
		if err != nil {
			fmt.Fprintf(a.stderr, "error: marshal handoff item: %v\n", err)
			return 1
		}
		fmt.Fprintln(a.stdout, string(out))
		return 0
	}

	fmt.Fprintf(a.stdout, "Ticket:  %s (root=%s, parent=%s)\n", it.ID, it.RootID, it.ParentID)
	fmt.Fprintf(a.stdout, "Type:    %s | Status: %s\n", strings.ToUpper(string(it.Type)), it.Status)
	fmt.Fprintf(a.stdout, "Route:   %s -> %s\n", formatHandoffNode(it.From), formatHandoffNode(it.To))
	fmt.Fprintf(a.stdout, "Summary: %s\n", it.Summary)
	if it.BoardPath != "" {
		fmt.Fprintf(a.stdout, "Board:   %s\n", it.BoardPath)
	}
	if it.Resolution != nil {
		fmt.Fprintf(a.stdout, "Outcome: %s (%s)\n", it.Resolution.Outcome, it.Resolution.Summary)
	}
	if it.ApproveComment != "" {
		fmt.Fprintf(a.stdout, "Approve: %s\n", it.ApproveComment)
	}
	if it.RejectReason != "" {
		fmt.Fprintf(a.stdout, "Reject:  %s\n", it.RejectReason)
	}
	if len(it.History) > 0 {
		fmt.Fprintln(a.stdout, "History:")
		for _, h := range it.History {
			fmt.Fprintf(a.stdout, "  - [%s] %s -> %s by %s (%s)\n",
				h.Timestamp.Format(time.RFC3339), h.From, h.To, h.Actor, h.Note)
		}
	}
	return 0
}

func (a *cliApp) runHandoffWatch(args []string) int {
	fs := flag.NewFlagSet("handoff watch", flag.ContinueOnError)
	fs.SetOutput(a.stderr)

	var (
		sessionID string
		mode      string
		timeout   time.Duration
	)
	fs.StringVar(&sessionID, "session", os.Getenv("GUARD_SESSION_ID"), "Session ID to watch")
	fs.StringVar(&mode, "mode", "", "Mode to watch")
	fs.DurationVar(&timeout, "timeout", 0, "Watch timeout (e.g. 5m, 30s; 0 = no timeout)")

	if err := fs.Parse(args); err != nil {
		return 1
	}

	coord, cleanup, err := a.openHandoffCoordinator()
	if err != nil {
		fmt.Fprintf(a.stderr, "error: initialize handoff coordinator: %v\n", err)
		return 1
	}
	defer cleanup()

	dbPath := filepath.Join(a.workspaceRoot, ".guard", "state.db")
	w, err := handoff.NewWatcher(coord, dbPath)
	if err != nil {
		fmt.Fprintf(a.stderr, "error: initialize watcher: %v\n", err)
		return 1
	}

	_, env, err := w.Watch(context.Background(), handoff.WatchOptions{
		SessionID: strings.TrimSpace(sessionID),
		Mode:      strings.TrimSpace(mode),
		Timeout:   timeout,
	})
	if err != nil {
		if errors.Is(err, handoff.ErrWatchTimeout) {
			fmt.Fprintf(a.stderr, "watch timed out\n")
			return 2
		}
		fmt.Fprintf(a.stderr, "error: watch handoff: %v\n", err)
		return 1
	}

	fmt.Fprint(a.stdout, env)
	return 0
}

func (a *cliApp) runHandoffApprove(args []string) int {
	fs := flag.NewFlagSet("handoff approve", flag.ContinueOnError)
	fs.SetOutput(a.stderr)

	var comment string
	fs.StringVar(&comment, "m", "", "Optional operator comment/directive attached to approval")
	fs.StringVar(&comment, "comment", "", "Optional operator comment/directive attached to approval")

	if err := fs.Parse(reorderPositionalFirst(args)); err != nil {
		return 1
	}
	if fs.NArg() != 1 || strings.TrimSpace(fs.Arg(0)) == "" {
		fmt.Fprintln(a.stderr, "usage: guard handoff approve <id> [-m \"<comment>\" | --comment \"<comment>\"]")
		return 1
	}

	id := strings.TrimSpace(fs.Arg(0))
	cleanComment := strings.TrimSpace(comment)

	var (
		res handoff.ApproveResult
		err error
	)
	if a.handoffMgr != nil {
		res, err = handoff.ApproveAndRoute(a.handoffMgr, a.sessMgr, a.workspaceRoot, id)
	} else {
		coord, cleanup, cErr := a.openHandoffCoordinator()
		if cErr != nil {
			fmt.Fprintf(a.stderr, "error: initialize handoff coordinator: %v\n", cErr)
			return 1
		}
		defer cleanup()
		res, err = coord.Approve(context.Background(), id, cleanComment, "user")
	}
	if err != nil {
		fmt.Fprintf(a.stderr, "error: approve handoff: %v\n", err)
		return 1
	}

	commentNote := ""
	if cleanComment != "" {
		commentNote = " [Comment attached]"
	}

	if res.Buffered {
		fmt.Fprintf(a.stdout, "Handoff approved (buffered): %s -> mode %s (will deliver on next session start)%s\n",
			res.Item.ID, strings.ToUpper(res.Item.To.Mode), commentNote)
		return 0
	}

	scopeNote := ""
	if res.ScopeLocked {
		scopeNote = fmt.Sprintf(" [Scope Locked: %s]", strings.Join(res.Item.Targets, ", "))
	}
	pushNote := ""
	if res.Pushed {
		pushNote = " [Pushed]"
	}
	fmt.Fprintf(a.stdout, "Handoff approved and delivered: %s -> session %s (%s)%s%s%s\n",
		res.Item.ID, session.ShortID(res.SessionID), res.InboxPath, scopeNote, pushNote, commentNote)
	return 0
}

func (a *cliApp) runHandoffReject(args []string) int {
	fs := flag.NewFlagSet("handoff reject", flag.ContinueOnError)
	fs.SetOutput(a.stderr)

	var reason string
	fs.StringVar(&reason, "m", "", "Rejection reason")
	fs.StringVar(&reason, "reason", "", "Rejection reason")

	if err := fs.Parse(reorderPositionalFirst(args)); err != nil {
		return 1
	}
	if fs.NArg() != 1 || strings.TrimSpace(fs.Arg(0)) == "" {
		fmt.Fprintln(a.stderr, "usage: guard handoff reject <id> [-m \"reason\"]")
		return 1
	}

	id := strings.TrimSpace(fs.Arg(0))
	if a.handoffMgr != nil {
		updated, err := a.handoffMgr.UpdateStatus(id, handoff.StatusRejected, reason)
		if err != nil {
			fmt.Fprintf(a.stderr, "error: reject handoff: %v\n", err)
			return 1
		}
		fmt.Fprintf(a.stdout, "Handoff rejected: %s\n", updated.ID)
		return 0
	}

	coord, cleanup, err := a.openHandoffCoordinator()
	if err != nil {
		fmt.Fprintf(a.stderr, "error: initialize handoff coordinator: %v\n", err)
		return 1
	}
	defer cleanup()

	res, err := coord.Reject(context.Background(), id, reason, "user")
	if err != nil {
		fmt.Fprintf(a.stderr, "error: reject handoff: %v\n", err)
		return 1
	}
	switch {
	case res.Pushed:
		fmt.Fprintf(a.stdout, "Handoff rejected: %s -> notified session %s [Pushed]\n",
			res.Item.ID, session.ShortID(res.SessionID))
	case res.SessionID != "":
		fmt.Fprintf(a.stdout, "Handoff rejected: %s (sender session %s push unavailable)\n",
			res.Item.ID, session.ShortID(res.SessionID))
	default:
		fmt.Fprintf(a.stdout, "Handoff rejected: %s\n", res.Item.ID)
	}
	return 0
}

// reorderPositionalFirst moves flags placed after positional arguments to the front
// so Go's flag.FlagSet parses both `<id> -m "msg"` and `-m "msg" <id>`.
func reorderPositionalFirst(args []string) []string {
	var flags []string
	var positionals []string
	boolFlags := map[string]bool{
		"json": true, "all": true, "targets-from-git": true,
	}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			positionals = append(positionals, args[i:]...)
			break
		}
		if strings.HasPrefix(arg, "-") && arg != "-" {
			flags = append(flags, arg)
			name := strings.TrimLeft(arg, "-")
			if !strings.Contains(arg, "=") && !boolFlags[name] && i+1 < len(args) {
				i++
				flags = append(flags, args[i])
			}
			continue
		}
		positionals = append(positionals, arg)
	}
	return append(flags, positionals...)
}

func gitModifiedFiles(workspaceRoot string) ([]string, error) {
	cmd := exec.Command("git", "diff", "--name-only")
	if strings.TrimSpace(workspaceRoot) != "" {
		cmd.Dir = workspaceRoot
	}
	out, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	var files []string
	for _, line := range strings.Split(string(out), "\n") {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			files = append(files, trimmed)
		}
	}
	return files, nil
}

func (a *cliApp) resolveSenderNode(knownModes []string) handoff.HandoffNode {
	var node handoff.HandoffNode
	for _, envKey := range []string{"GUARD_SESSION_ID", "SESSION_ID", "CONVERSATION_ID"} {
		if sid := strings.TrimSpace(os.Getenv(envKey)); sid != "" && handoff.ValidSafeID(sid) {
			node.SessionID = sid
			if sess, err := a.sessMgr.Get(sid); err == nil && sess != nil {
				m := strings.ToLower(strings.TrimSpace(sess.Mode))
				if handoff.IsKnownMode(m, knownModes) {
					node.Mode = m
				}
			}
			break
		}
	}
	if node.Mode == "" {
		m := strings.ToLower(strings.TrimSpace(os.Getenv("AGENT_MODE")))
		if handoff.IsKnownMode(m, knownModes) {
			node.Mode = m
		}
	}
	return node
}

func formatHandoffNode(n handoff.HandoffNode) string {
	mode := strings.ToUpper(strings.TrimSpace(n.Mode))
	sid := strings.TrimSpace(n.SessionID)
	switch {
	case mode != "" && sid != "":
		return fmt.Sprintf("%s(%s)", mode, session.ShortID(sid))
	case mode != "":
		return mode
	case sid != "":
		return session.ShortID(sid)
	default:
		return "-"
	}
}

func (a *cliApp) runHandoffTemplates(args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(a.stderr, "usage: guard handoff templates <init|list|validate|preview> [flags]")
		return 1
	}
	switch strings.ToLower(strings.TrimSpace(args[0])) {
	case "init":
		return a.runHandoffTemplatesInit(args[1:])
	case "list":
		return a.runHandoffTemplatesList(args[1:])
	case "validate":
		return a.runHandoffTemplatesValidate(args[1:])
	case "preview":
		return a.runHandoffTemplatesPreview(args[1:])
	default:
		fmt.Fprintf(a.stderr, "unknown templates subcommand: %s\n", args[0])
		fmt.Fprintln(a.stderr, "usage: guard handoff templates <init|list|validate|preview> [flags]")
		return 1
	}
}

func (a *cliApp) runHandoffTemplatesInit(args []string) int {
	fs := flag.NewFlagSet("handoff templates init", flag.ContinueOnError)
	fs.SetOutput(a.stderr)

	var (
		dir     string
		force   bool
		presets bool
	)
	fs.StringVar(&dir, "dir", "", "Target template directory (default: .agents/templates/handoff)")
	fs.BoolVar(&force, "force", false, "Overwrite existing template files")
	fs.BoolVar(&presets, "presets", false, "Also scaffold mode-transition wakeup presets")
	if err := fs.Parse(args); err != nil {
		return 1
	}

	targetDir := strings.TrimSpace(dir)
	if targetDir == "" {
		targetDir = filepath.Join(a.workspaceRoot, ".agents", "templates", "handoff")
	} else if !filepath.IsAbs(targetDir) && strings.TrimSpace(a.workspaceRoot) != "" {
		targetDir = filepath.Join(a.workspaceRoot, targetDir)
	}

	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		fmt.Fprintf(a.stderr, "error: create template dir %s: %v\n", targetDir, err)
		return 1
	}

	files := handoff.DefaultTemplateFiles()
	if presets {
		for name, content := range handoff.PresetTemplateFiles() {
			files[name] = content
		}
	}
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sortStrings(names)

	created := 0
	skipped := 0
	for _, name := range names {
		dst := filepath.Join(targetDir, name)
		if !force {
			if _, err := os.Stat(dst); err == nil {
				fmt.Fprintf(a.stdout, "Skipped (exists): %s\n", dst)
				skipped++
				continue
			}
		}
		if err := os.WriteFile(dst, []byte(files[name]), 0o644); err != nil {
			fmt.Fprintf(a.stderr, "error: write template %s: %v\n", dst, err)
			return 1
		}
		fmt.Fprintf(a.stdout, "Created: %s\n", dst)
		created++
	}
	fmt.Fprintf(a.stdout, "Templates initialized in %s (created=%d, skipped=%d)\n", targetDir, created, skipped)
	return 0
}

func (a *cliApp) runHandoffTemplatesList(args []string) int {
	fs := flag.NewFlagSet("handoff templates list", flag.ContinueOnError)
	fs.SetOutput(a.stderr)

	var dir string
	fs.StringVar(&dir, "dir", "", "Override template directory")
	if err := fs.Parse(args); err != nil {
		return 1
	}

	searchDirs := a.resolveTemplateSearchDirs(dir)
	homeDir, _ := os.UserHomeDir()
	wsDir := filepath.Clean(filepath.Join(a.workspaceRoot, ".agents", "templates", "handoff"))
	globalDir := ""
	if homeDir != "" {
		globalDir = filepath.Clean(filepath.Join(homeDir, ".guard", "templates", "handoff"))
	}

	classifySource := func(d string) string {
		cleaned := filepath.Clean(d)
		if cleaned == wsDir {
			return "workspace"
		}
		if globalDir != "" && cleaned == globalDir {
			return "global"
		}
		return "policy"
	}

	fmt.Fprintf(a.stdout, "%-10s %-12s %-10s %s\n", "KIND", "SCOPE", "SOURCE", "PATH")
	fmt.Fprintln(a.stdout, strings.Repeat("-", 80))

	for _, d := range searchDirs {
		entries, err := os.ReadDir(d)
		if err != nil {
			continue
		}
		var names []string
		for _, e := range entries {
			if !e.IsDir() && strings.HasSuffix(e.Name(), ".md.tmpl") {
				names = append(names, e.Name())
			}
		}
		sortStrings(names)
		src := classifySource(d)
		for _, name := range names {
			kind, scope := classifyTemplateFile(name)
			fmt.Fprintf(a.stdout, "%-10s %-12s %-10s %s\n", kind, scope, src, filepath.Join(d, name))
		}
	}

	defaults := handoff.DefaultTemplateFiles()
	defaultNames := make([]string, 0, len(defaults))
	for name := range defaults {
		defaultNames = append(defaultNames, name)
	}
	sortStrings(defaultNames)
	for _, name := range defaultNames {
		kind, scope := classifyTemplateFile(name)
		fmt.Fprintf(a.stdout, "%-10s %-12s %-10s %s\n", kind, scope, "embedded", name+" (embedded)")
	}
	return 0
}

func classifyTemplateFile(name string) (string, string) {
	trimmed := strings.TrimSuffix(name, ".md.tmpl")
	idx := strings.IndexByte(trimmed, '.')
	if idx <= 0 || idx == len(trimmed)-1 {
		return "unknown", "unknown"
	}
	kind := strings.ToLower(trimmed[:idx])
	rest := strings.ToLower(trimmed[idx+1:])
	if kind != "wakeup" && kind != "envelope" && kind != "board" {
		return "unknown", "unknown"
	}
	switch {
	case rest == "default":
		return kind, "default"
	case strings.HasPrefix(rest, "to_"):
		return kind, "to_mode"
	case strings.Contains(rest, "_to_"):
		return kind, "from_to_to"
	default:
		return kind, "type"
	}
}

func (a *cliApp) runHandoffTemplatesPreview(args []string) int {
	fs := flag.NewFlagSet("handoff templates preview", flag.ContinueOnError)
	fs.SetOutput(a.stderr)

	var (
		fromMode string
		toMode   string
		typeRaw  string
		kindRaw  string
		summary  string
		dir      string
	)
	fs.StringVar(&fromMode, "from", "", "Source mode (e.g. dev)")
	fs.StringVar(&toMode, "to", "", "Target mode (e.g. review)")
	fs.StringVar(&typeRaw, "type", string(handoff.TypeTask), "Handoff type (task|verify|fix|review)")
	fs.StringVar(&kindRaw, "kind", "wakeup", "Template kind (wakeup|envelope|board)")
	fs.StringVar(&summary, "summary", "Preview handoff summary", "Sample summary text")
	fs.StringVar(&dir, "dir", "", "Override template directory")
	if err := fs.Parse(args); err != nil {
		return 1
	}

	normFrom := strings.ToLower(strings.TrimSpace(fromMode))
	normTo := strings.ToLower(strings.TrimSpace(toMode))
	if normTo == "" {
		fmt.Fprintln(a.stderr, "usage: guard handoff templates preview --from <mode> --to <mode> [--type <type>] [--kind wakeup|envelope|board] [--summary <text>] [--dir <path>]")
		return 1
	}

	kind := strings.ToLower(strings.TrimSpace(kindRaw))
	if kind != "wakeup" && kind != "envelope" && kind != "board" {
		fmt.Fprintf(a.stderr, "error: invalid --kind %q (expected wakeup, envelope, or board)\n", kindRaw)
		return 1
	}

	handoffType := handoff.HandoffType(strings.ToLower(strings.TrimSpace(typeRaw)))
	if !handoff.ValidType(handoffType) {
		fmt.Fprintf(a.stderr, "error: invalid --type %q (expected task, verify, fix, review, or reply)\n", typeRaw)
		return 1
	}

	renderer, err := handoff.NewTemplateRenderer(a.resolveTemplateSearchDirs(dir))
	if err != nil {
		fmt.Fprintf(a.stderr, "error: initialize template renderer: %v\n", err)
		return 1
	}

	now := time.Now().UTC()
	fromNode := handoff.HandoffNode{Mode: normFrom}
	if normFrom != "" {
		fromNode.SessionID = "preview"
	}
	item := handoff.HandoffItem{
		ID:        "hnd-preview-0001",
		RootID:    "hnd-preview-0001",
		BoardPath: ".guard/board/hnd-preview-0001.md",
		Type:      handoffType,
		From:      fromNode,
		To:        handoff.HandoffNode{Mode: normTo, SessionID: "preview"},
		Summary:   strings.TrimSpace(summary),
		Status:    handoff.StatusSent,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if item.Summary == "" {
		item.Summary = "Preview handoff summary"
	}

	res := renderer.ResolveTemplate(kind, item)
	sourceTag := "file"
	if res.Embedded {
		sourceTag = "embedded"
	}

	var (
		rendered string
		header   string
	)
	switch kind {
	case "wakeup":
		header = "[Rendered Prompt (PTY 1-line sanitized)]"
		rendered, err = renderer.RenderWakeupPrompt(item, false)
	case "envelope":
		header = "[Rendered Envelope]"
		rendered, err = renderer.RenderEnvelope(item, false)
	case "board":
		header = "[Rendered Board Entry]"
		rendered, err = renderer.RenderBoardEntry(handoff.BoardEntry{
			Ticket:     item,
			EventLabel: strings.ToUpper(string(item.Type)),
			Timestamp:  now,
		})
	}
	if err != nil {
		fmt.Fprintf(a.stderr, "error: render %s preview: %v\n", kind, err)
		return 1
	}

	fmt.Fprintf(a.stdout, "[Resolution]\n  Kind     : %s\n  Matched  : %s (%s)\n  Pattern  : %s\n\n%s\n%s\n",
		res.Kind, res.Path, sourceTag, res.Pattern, header, strings.TrimRight(rendered, "\n"))
	return 0
}

func (a *cliApp) runHandoffTemplatesValidate(args []string) int {
	fs := flag.NewFlagSet("handoff templates validate", flag.ContinueOnError)
	fs.SetOutput(a.stderr)

	var dir string
	fs.StringVar(&dir, "dir", "", "Override template directory")
	if err := fs.Parse(args); err != nil {
		return 1
	}

	searchDirs := a.resolveTemplateSearchDirs(dir)
	renderer, err := handoff.NewTemplateRenderer(searchDirs)
	if err != nil {
		fmt.Fprintf(a.stderr, "error: initialize template renderer: %v\n", err)
		return 1
	}

	issues := renderer.Validate()
	if len(issues) == 0 {
		fmt.Fprintln(a.stdout, "All handoff templates are valid.")
		return 0
	}

	fmt.Fprintf(a.stderr, "Found %d template validation error(s):\n", len(issues))
	for _, issue := range issues {
		fmt.Fprintf(a.stderr, "  - %s: %s\n", issue.Path, issue.Message)
	}
	return 1
}

func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j-1] > s[j]; j-- {
			s[j-1], s[j] = s[j], s[j-1]
		}
	}
}

func (a *cliApp) printHandoffHelp() {
	fmt.Fprintln(a.stdout, `Usage: guard handoff <subcommand> [flags]

Subcommands:
  send      --to <mode|sessionId> [--type <task|verify|fix|review>] -m "<summary>"
            [--thread <root-id>] [--parent <msg-id>] [--ref <file>...] [--targets <glob>...] [--targets-from-git]
  approve   <id> [-m "<comment>" | --comment "<comment>"]
  reject    <id> [-m "<reason>"]
  close     <root-id>
  reopen    <root-id>
  delete    (--thread <root-id> | --message <message-id>)
  inbox     [--all] [--status <pending_approval|sent|rejected>] [--mode <mode>] [--session <id>] [--json]
  show      <id> [--json]
  watch     [--session <id>] [--mode <mode>] [--timeout <dur>]
  templates <init|list|validate|preview> [--dir <path>] [--presets] [--force]`)
}
