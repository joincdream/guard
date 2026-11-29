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
	var dirs []string
	seen := make(map[string]bool)
	addDir := func(raw string) {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			return
		}
		resolved := trimmed
		if !filepath.IsAbs(resolved) && strings.TrimSpace(a.workspaceRoot) != "" {
			resolved = filepath.Join(a.workspaceRoot, resolved)
		}
		cleaned := filepath.Clean(resolved)
		if !seen[cleaned] {
			seen[cleaned] = true
			dirs = append(dirs, cleaned)
		}
	}

	if strings.TrimSpace(overrideDir) != "" {
		addDir(overrideDir)
	}
	if tp := a.loadTrustPolicy(); strings.TrimSpace(tp.TemplateDir) != "" {
		addDir(tp.TemplateDir)
	}
	if strings.TrimSpace(a.workspaceRoot) != "" {
		addDir(filepath.Join(a.workspaceRoot, ".agents", "templates", "handoff"))
	}
	if home, err := os.UserHomeDir(); err == nil && strings.TrimSpace(home) != "" {
		addDir(filepath.Join(home, ".guard", "templates", "handoff"))
	}
	return dirs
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
	case "start":
		return a.runHandoffStart(args[1:])
	case "ask":
		return a.runHandoffAsk(args[1:])
	case "reply":
		return a.runHandoffReply(args[1:])
	case "resolve":
		return a.runHandoffResolve(args[1:])
	case "ack":
		return a.runHandoffAck(args[1:])
	case "cancel":
		return a.runHandoffCancel(args[1:])
	case "approve":
		return a.runHandoffApprove(args[1:])
	case "reject":
		return a.runHandoffReject(args[1:])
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
	fs.StringVar(&typeRaw, "type", string(handoff.TypeTask), "Handoff type (task|verify|fix|review|reply)")
	fs.StringVar(&parentID, "parent", "", "Parent handoff ID for thread tracking")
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

func (a *cliApp) runHandoffStart(args []string) int {
	if len(args) != 1 || strings.TrimSpace(args[0]) == "" {
		fmt.Fprintln(a.stderr, "usage: guard handoff start <id>")
		return 1
	}
	coord, cleanup, err := a.openHandoffCoordinator()
	if err != nil {
		fmt.Fprintf(a.stderr, "error: initialize handoff coordinator: %v\n", err)
		return 1
	}
	defer cleanup()

	sender := a.resolveSenderNode(a.knownModes())
	started, err := coord.Start(context.Background(), strings.TrimSpace(args[0]), sender.SessionID, formatHandoffNode(sender))
	if err != nil {
		fmt.Fprintf(a.stderr, "error: start handoff: %v\n", err)
		return 1
	}
	fmt.Fprintf(a.stdout, "Handoff started: %s [status=%s]\n", started.ID, started.Status)
	return 0
}

func (a *cliApp) runHandoffAsk(args []string) int {
	fs := flag.NewFlagSet("handoff ask", flag.ContinueOnError)
	fs.SetOutput(a.stderr)

	var (
		toRaw     string
		summary   string
		questions multiStringFlag
		options   multiStringFlag
		refs      multiStringFlag
	)
	fs.StringVar(&toRaw, "to", "", "Target mode or session ID (required)")
	fs.StringVar(&summary, "m", "", "Inquiry summary (required)")
	fs.StringVar(&summary, "summary", "", "Inquiry summary (required)")
	fs.Var(&questions, "question", "Question text (repeatable)")
	fs.Var(&questions, "q", "Question text (repeatable)")
	fs.Var(&options, "option", "Option text (repeatable)")
	fs.Var(&refs, "ref", "Reference document path (repeatable)")

	if err := fs.Parse(reorderPositionalFirst(args)); err != nil {
		return 1
	}
	if fs.NArg() != 1 || strings.TrimSpace(fs.Arg(0)) == "" {
		fmt.Fprintln(a.stderr, "usage: guard handoff ask <parent-id> --to <mode|sessionId> -m \"<summary>\" [--question \"...\"]")
		return 1
	}

	knownModes := a.knownModes()
	toNode, err := handoff.ParseTargetWithModes(toRaw, knownModes)
	if err != nil {
		fmt.Fprintf(a.stderr, "error: %v\n", err)
		return 1
	}

	coord, cleanup, err := a.openHandoffCoordinator()
	if err != nil {
		fmt.Fprintf(a.stderr, "error: initialize handoff coordinator: %v\n", err)
		return 1
	}
	defer cleanup()

	fromNode := a.resolveSenderNode(knownModes)
	res, err := coord.Ask(context.Background(), handoff.AskRequest{
		ParentID:   strings.TrimSpace(fs.Arg(0)),
		From:       fromNode,
		To:         toNode,
		Summary:    strings.TrimSpace(summary),
		Questions:  []string(questions),
		Options:    []string(options),
		References: []string(refs),
		Actor:      formatHandoffNode(fromNode),
	})
	if err != nil {
		fmt.Fprintf(a.stderr, "error: ask handoff: %v\n", err)
		return 1
	}
	fmt.Fprintf(a.stdout, "Handoff ask created: %s (parent %s -> %s)\n",
		res.Child.ID, res.Parent.ID, res.Parent.Status)
	return 0
}

func (a *cliApp) runHandoffResolve(args []string) int {
	fs := flag.NewFlagSet("handoff resolve", flag.ContinueOnError)
	fs.SetOutput(a.stderr)

	var (
		outcome   string
		summary   string
		nextAct   string
		artifacts multiStringFlag
	)
	fs.StringVar(&outcome, "outcome", "completed", "Outcome (completed|answered|fixed|verified_pass|verified_fail|blocked)")
	fs.StringVar(&summary, "m", "", "Resolution summary")
	fs.StringVar(&summary, "summary", "", "Resolution summary")
	fs.StringVar(&nextAct, "next", "", "Next recommended action")
	fs.Var(&artifacts, "ref", "Artifact/reference path (repeatable)")

	if err := fs.Parse(reorderPositionalFirst(args)); err != nil {
		return 1
	}
	if fs.NArg() != 1 || strings.TrimSpace(fs.Arg(0)) == "" {
		fmt.Fprintln(a.stderr, "usage: guard handoff resolve <id> [--outcome <outcome>] [-m \"<summary>\"] [--ref <file>...]")
		return 1
	}

	coord, cleanup, err := a.openHandoffCoordinator()
	if err != nil {
		fmt.Fprintf(a.stderr, "error: initialize handoff coordinator: %v\n", err)
		return 1
	}
	defer cleanup()

	sender := a.resolveSenderNode(a.knownModes())
	res, err := coord.Resolve(context.Background(), handoff.ResolveRequest{
		TicketID:              strings.TrimSpace(fs.Arg(0)),
		Outcome:               strings.TrimSpace(outcome),
		Summary:               strings.TrimSpace(summary),
		Artifacts:             []string(artifacts),
		NextRecommendedAction: strings.TrimSpace(nextAct),
		Actor:                 formatHandoffNode(sender),
	})
	if err != nil {
		fmt.Fprintf(a.stderr, "error: resolve handoff: %v\n", err)
		return 1
	}
	fmt.Fprintf(a.stdout, "Handoff resolved: %s [outcome=%s]\n", res.Resolved.ID, outcome)
	if res.WokenParent != nil {
		fmt.Fprintf(a.stdout, "Parent ticket woken: %s [status=%s]\n", res.WokenParent.ID, res.WokenParent.Status)
	}
	return 0
}

func (a *cliApp) runHandoffReply(args []string) int {
	fs := flag.NewFlagSet("handoff reply", flag.ContinueOnError)
	fs.SetOutput(a.stderr)

	var (
		outcome        string
		summary        string
		nextAct        string
		forwardToRaw   string
		forwardTypeRaw string
		artifacts      multiStringFlag
		forwardTargets multiStringFlag
	)
	fs.StringVar(&outcome, "outcome", "answered", "Outcome (completed|answered|fixed|verified_pass|verified_fail|blocked)")
	fs.StringVar(&summary, "m", "", "Reply summary")
	fs.StringVar(&summary, "summary", "", "Reply summary")
	fs.StringVar(&nextAct, "next", "", "Next recommended action")
	fs.StringVar(&forwardToRaw, "forward-to", "", "Optional target mode/session to forward next ticket")
	fs.StringVar(&forwardToRaw, "to", "", "Alias for --forward-to")
	fs.StringVar(&forwardTypeRaw, "type", string(handoff.TypeVerify), "Forward ticket type")
	fs.Var(&artifacts, "ref", "Artifact/reference path (repeatable)")
	fs.Var(&forwardTargets, "targets", "Target paths for forwarded ticket (repeatable)")

	if err := fs.Parse(reorderPositionalFirst(args)); err != nil {
		return 1
	}
	if fs.NArg() != 1 || strings.TrimSpace(fs.Arg(0)) == "" {
		fmt.Fprintln(a.stderr, "usage: guard handoff reply <id> [--outcome <outcome>] -m \"<summary>\" [--forward-to <mode> --type <type>]")
		return 1
	}

	knownModes := a.knownModes()
	var forwardNode *handoff.HandoffNode
	if strings.TrimSpace(forwardToRaw) != "" {
		n, err := handoff.ParseTargetWithModes(forwardToRaw, knownModes)
		if err != nil {
			fmt.Fprintf(a.stderr, "error: %v\n", err)
			return 1
		}
		forwardNode = &n
	}

	coord, cleanup, err := a.openHandoffCoordinator()
	if err != nil {
		fmt.Fprintf(a.stderr, "error: initialize handoff coordinator: %v\n", err)
		return 1
	}
	defer cleanup()

	sender := a.resolveSenderNode(knownModes)
	res, err := coord.Reply(context.Background(), handoff.ReplyRequest{
		ResolveRequest: handoff.ResolveRequest{
			TicketID:              strings.TrimSpace(fs.Arg(0)),
			Outcome:               strings.TrimSpace(outcome),
			Summary:               strings.TrimSpace(summary),
			Artifacts:             []string(artifacts),
			NextRecommendedAction: strings.TrimSpace(nextAct),
			Actor:                 formatHandoffNode(sender),
		},
		ForwardTo:      forwardNode,
		ForwardType:    handoff.HandoffType(strings.ToLower(strings.TrimSpace(forwardTypeRaw))),
		ForwardTargets: []string(forwardTargets),
	})
	if err != nil {
		fmt.Fprintf(a.stderr, "error: reply handoff: %v\n", err)
		return 1
	}
	fmt.Fprintf(a.stdout, "Handoff replied: %s [outcome=%s]\n", res.Resolved.ID, outcome)
	if res.WokenParent != nil {
		fmt.Fprintf(a.stdout, "Parent ticket woken: %s [status=%s]\n", res.WokenParent.ID, res.WokenParent.Status)
	}
	if res.Forwarded != nil {
		fmt.Fprintf(a.stdout, "Forwarded ticket: %s [%s] -> %s\n",
			res.Forwarded.ID, strings.ToUpper(string(res.Forwarded.Type)), formatHandoffNode(res.Forwarded.To))
	}
	return 0
}

func (a *cliApp) runHandoffCancel(args []string) int {
	fs := flag.NewFlagSet("handoff cancel", flag.ContinueOnError)
	fs.SetOutput(a.stderr)

	var reason string
	fs.StringVar(&reason, "m", "", "Cancellation reason")
	fs.StringVar(&reason, "reason", "", "Cancellation reason")

	if err := fs.Parse(reorderPositionalFirst(args)); err != nil {
		return 1
	}
	if fs.NArg() != 1 || strings.TrimSpace(fs.Arg(0)) == "" {
		fmt.Fprintln(a.stderr, "usage: guard handoff cancel <id> [-m \"<reason>\"]")
		return 1
	}

	coord, cleanup, err := a.openHandoffCoordinator()
	if err != nil {
		fmt.Fprintf(a.stderr, "error: initialize handoff coordinator: %v\n", err)
		return 1
	}
	defer cleanup()

	sender := a.resolveSenderNode(a.knownModes())
	cancelled, err := coord.Cancel(context.Background(), strings.TrimSpace(fs.Arg(0)), reason, formatHandoffNode(sender))
	if err != nil {
		fmt.Fprintf(a.stderr, "error: cancel handoff: %v\n", err)
		return 1
	}
	fmt.Fprintf(a.stdout, "Handoff cancelled: %s\n", cancelled.ID)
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

	fs.BoolVar(&showAll, "all", false, "Include completed (resolved/rejected/cancelled) tickets")
	fs.StringVar(&statusRaw, "status", "", "Filter by status")
	fs.StringVar(&mode, "mode", "", "Filter by target mode")
	fs.StringVar(&sessionID, "session", "", "Filter by target session ID")
	fs.BoolVar(&asJSON, "json", false, "Output as JSON")

	if err := fs.Parse(args); err != nil {
		return 1
	}

	filter := handoff.ListFilter{
		Status:      handoff.HandoffStatus(strings.ToLower(strings.TrimSpace(statusRaw))),
		ToMode:      mode,
		ToSessionID: sessionID,
		OnlyActive:  !showAll && statusRaw == "",
	}

	var (
		items []handoff.HandoffItem
		err   error
	)
	if a.handoffMgr != nil {
		items, err = a.handoffMgr.List(filter)
	} else {
		coord, cleanup, cErr := a.openHandoffCoordinator()
		if cErr != nil {
			fmt.Fprintf(a.stderr, "error: initialize handoff coordinator: %v\n", cErr)
			return 1
		}
		defer cleanup()
		items, err = coord.List(context.Background(), filter)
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
	if len(args) != 1 || strings.TrimSpace(args[0]) == "" {
		fmt.Fprintln(a.stderr, "usage: guard handoff approve <id>")
		return 1
	}

	var (
		res handoff.ApproveResult
		err error
	)
	if a.handoffMgr != nil {
		res, err = handoff.ApproveAndRoute(a.handoffMgr, a.sessMgr, a.workspaceRoot, strings.TrimSpace(args[0]))
	} else {
		coord, cleanup, cErr := a.openHandoffCoordinator()
		if cErr != nil {
			fmt.Fprintf(a.stderr, "error: initialize handoff coordinator: %v\n", cErr)
			return 1
		}
		defer cleanup()
		res, err = coord.Approve(context.Background(), strings.TrimSpace(args[0]), "user")
	}
	if err != nil {
		fmt.Fprintf(a.stderr, "error: approve handoff: %v\n", err)
		return 1
	}

	if res.Buffered {
		fmt.Fprintf(a.stdout, "Handoff approved (buffered): %s -> mode %s (will deliver on next session start)\n",
			res.Item.ID, strings.ToUpper(res.Item.To.Mode))
		return 0
	}

	scopeNote := ""
	if res.ScopeLocked {
		scopeNote = fmt.Sprintf(" [Scope Locked: %s]", strings.Join(res.Item.Targets, ", "))
	}
	fmt.Fprintf(a.stdout, "Handoff approved and delivered: %s -> session %s (%s)%s\n",
		res.Item.ID, session.ShortID(res.SessionID), res.InboxPath, scopeNote)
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

	updated, err := coord.Reject(context.Background(), id, reason, "user")
	if err != nil {
		fmt.Fprintf(a.stderr, "error: reject handoff: %v\n", err)
		return 1
	}
	fmt.Fprintf(a.stdout, "Handoff rejected: %s\n", updated.ID)
	return 0
}

func (a *cliApp) runHandoffAck(args []string) int {
	if a.handoffMgr != nil {
		if len(args) != 1 || strings.TrimSpace(args[0]) == "" {
			fmt.Fprintln(a.stderr, "usage: guard handoff ack <id>")
			return 1
		}
		updated, err := a.handoffMgr.UpdateStatus(strings.TrimSpace(args[0]), handoff.StatusAcked, "")
		if err != nil {
			fmt.Fprintf(a.stderr, "error: ack handoff: %v\n", err)
			return 1
		}
		fmt.Fprintf(a.stdout, "Handoff acknowledged: %s\n", updated.ID)
		return 0
	}
	return a.runHandoffResolve(args)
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
		fmt.Fprintln(a.stderr, "usage: guard handoff templates <init|list|validate> [flags]")
		return 1
	}
	switch strings.ToLower(strings.TrimSpace(args[0])) {
	case "init":
		return a.runHandoffTemplatesInit(args[1:])
	case "list":
		return a.runHandoffTemplatesList(args[1:])
	case "validate":
		return a.runHandoffTemplatesValidate(args[1:])
	default:
		fmt.Fprintf(a.stderr, "unknown templates subcommand: %s\n", args[0])
		fmt.Fprintln(a.stderr, "usage: guard handoff templates <init|list|validate> [flags]")
		return 1
	}
}

func (a *cliApp) runHandoffTemplatesInit(args []string) int {
	fs := flag.NewFlagSet("handoff templates init", flag.ContinueOnError)
	fs.SetOutput(a.stderr)

	var (
		dir   string
		force bool
	)
	fs.StringVar(&dir, "dir", "", "Target template directory (default: .agents/templates/handoff)")
	fs.BoolVar(&force, "force", false, "Overwrite existing template files")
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

	defaults := handoff.DefaultTemplateFiles()
	names := make([]string, 0, len(defaults))
	for name := range defaults {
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
		if err := os.WriteFile(dst, []byte(defaults[name]), 0o644); err != nil {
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

	types := []handoff.HandoffType{
		handoff.TypeTask, handoff.TypeVerify, handoff.TypeFix, handoff.TypeReview, handoff.TypeReply,
	}
	kinds := []string{"envelope", "board"}

	fmt.Fprintf(a.stdout, "%-10s %-8s %-10s %s\n", "KIND", "TYPE", "SOURCE", "PATH")
	fmt.Fprintln(a.stdout, strings.Repeat("-", 76))
	for _, kind := range kinds {
		for _, t := range types {
			foundPath := "(embedded)"
			foundSource := "embedded"
			candidates := []string{
				fmt.Sprintf("%s.%s.md.tmpl", kind, t),
				fmt.Sprintf("%s.default.md.tmpl", kind),
			}
			for _, d := range searchDirs {
				matched := false
				for _, c := range candidates {
					p := filepath.Join(d, c)
					if info, err := os.Stat(p); err == nil && !info.IsDir() {
						foundPath = p
						foundSource = classifySource(d)
						matched = true
						break
					}
				}
				if matched {
					break
				}
			}
			fmt.Fprintf(a.stdout, "%-10s %-8s %-10s %s\n", kind, string(t), foundSource, foundPath)
		}
	}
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
            [--ref <file>...] [--targets <glob>...] [--targets-from-git] [--parent <id>]
  start     <id>
  ask       <parent-id> --to <mode|sessionId> -m "<summary>" [--question "<text>"...]
  reply     <id> [--outcome <outcome>] -m "<summary>" [--ref <file>...] [--forward-to <mode> --type <type>]
  resolve   <id> [--outcome <outcome>] [-m "<summary>"] [--ref <file>...]
  ack       <id>
  cancel    <id> [-m "<reason>"]
  approve   <id>
  reject    <id> [-m "<reason>"]
  inbox     [--all] [--status <status>] [--mode <mode>] [--session <id>] [--json]
  show      <id> [--json]
  watch     [--session <id>] [--mode <mode>] [--timeout <dur>]
  templates <init|list|validate> [--dir <path>] [--force]`)
}
