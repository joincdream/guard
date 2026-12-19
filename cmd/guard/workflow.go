package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"guard/internal/hub/handoff"
)

func (a *cliApp) openWorkflowClient(readOnly bool) (handoff.WorkflowClient, func(), error) {
	if a.handoffStore != nil {
		client, err := handoff.NewLocalWorkflowClient(a.handoffStore, nil, a.workspaceRoot)
		return client, func() {}, err
	}

	dbPath := filepath.Join(a.workspaceRoot, ".guard", "state.db")
	if readOnly {
		if _, err := os.Stat(dbPath); errors.Is(err, os.ErrNotExist) {
			client, cErr := handoff.NewLocalWorkflowClient(nil, nil, a.workspaceRoot)
			return client, func() {}, cErr
		}
	}

	store, err := handoff.NewSQLiteStore(dbPath)
	if err != nil {
		return nil, func() {}, err
	}
	client, err := handoff.NewLocalWorkflowClient(store, nil, a.workspaceRoot)
	if err != nil {
		_ = store.Close()
		return nil, func() {}, err
	}
	return client, func() { _ = store.Close() }, nil
}

func (a *cliApp) runWorkflow(args []string) int {
	if len(args) == 0 {
		a.printWorkflowHelp()
		return 1
	}

	sub := strings.ToLower(strings.TrimSpace(args[0]))
	switch sub {
	case "status":
		return a.runWorkflowStatus(args[1:])
	case "preset":
		return a.runWorkflowPreset(args[1:])
	case "check":
		return a.runWorkflowCheck(args[1:])
	case "gates":
		return a.runWorkflowGates(args[1:])
	case "history":
		return a.runWorkflowHistory(args[1:])
	case "rollback":
		return a.runWorkflowRollback(args[1:])
	case "audit":
		return a.runWorkflowAudit(args[1:])
	case "import":
		return a.runWorkflowImport(args[1:])
	case "export":
		return a.runWorkflowExport(args[1:])
	case "reset":
		return a.runWorkflowReset(args[1:])
	case "help", "-h", "--help":
		a.printWorkflowHelp()
		return 0
	default:
		fmt.Fprintf(a.stderr, "unknown workflow subcommand: %s\n", sub)
		a.printWorkflowHelp()
		return 1
	}
}

func (a *cliApp) runWorkflowStatus(args []string) int {
	fs := flag.NewFlagSet("workflow status", flag.ContinueOnError)
	fs.SetOutput(a.stderr)
	var asJSON bool
	fs.BoolVar(&asJSON, "json", false, "Output as JSON")
	if err := fs.Parse(args); err != nil {
		return 1
	}

	client, cleanup, err := a.openWorkflowClient(true)
	if err != nil {
		fmt.Fprintf(a.stderr, "error: initialize workflow client: %v\n", err)
		return 1
	}
	defer cleanup()

	ctx := context.Background()
	eff, err := client.GetEffective(ctx)
	if err != nil {
		fmt.Fprintf(a.stderr, "error: resolve workflow policy: %v\n", err)
		return 1
	}
	recentDenies, err := client.CountRecentDenies(ctx, handoff.DefaultWorkflowDenyWindow)
	if err != nil {
		fmt.Fprintf(a.stderr, "error: count recent denies: %v\n", err)
		return 1
	}

	if asJSON {
		payload := struct {
			Effective       handoff.EffectiveWorkflowPolicy `json:"effective"`
			Enabled         bool                            `json:"enabled"`
			RecentDenyCount int                             `json:"recent_deny_count"`
		}{
			Effective:       eff,
			Enabled:         !eff.Policy.IsEmpty(),
			RecentDenyCount: recentDenies,
		}
		return a.writeJSON(payload)
	}

	stateLabel := "OFF (no-op)"
	if !eff.Policy.IsEmpty() {
		stateLabel = "ACTIVE"
	}
	fmt.Fprintf(a.stdout, "Workflow Guard: %s\n", stateLabel)
	fmt.Fprintf(a.stdout, "  Source:        %s\n", eff.Source)
	if eff.Version > 0 {
		fmt.Fprintf(a.stdout, "  Version:       v%d\n", eff.Version)
	}
	if eff.PresetID != "" {
		fmt.Fprintf(a.stdout, "  Preset:        %s\n", eff.PresetID)
	}
	if eff.UpdatedBy != "" {
		fmt.Fprintf(a.stdout, "  Updated By:    %s\n", eff.UpdatedBy)
	}
	if eff.Note != "" {
		fmt.Fprintf(a.stdout, "  Note:          %s\n", eff.Note)
	}
	fmt.Fprintf(a.stdout, "  Transitions:   %d rule(s) (strict=%v)\n", len(eff.Policy.AllowedTransitions), eff.Policy.StrictTransitions)
	fmt.Fprintf(a.stdout, "  RequiredGates: %d gate(s)\n", len(eff.Policy.FinalReport.RequiredGates))
	fmt.Fprintf(a.stdout, "  Recent Denies: %d (last 24h)\n", recentDenies)
	if eff.YAMLDrift {
		fmt.Fprintln(a.stdout, "  Warning:       guard-policy.yaml과 DB 정책 차이 있음 (use 'guard workflow import' or 'guard workflow export')")
	}
	return 0
}

func (a *cliApp) runWorkflowPreset(args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(a.stderr, "usage: guard workflow preset <list|apply> [args]")
		return 1
	}
	switch strings.ToLower(strings.TrimSpace(args[0])) {
	case "list":
		return a.runWorkflowPresetList(args[1:])
	case "apply":
		return a.runWorkflowPresetApply(args[1:])
	default:
		fmt.Fprintf(a.stderr, "unknown workflow preset subcommand: %s\n", args[0])
		fmt.Fprintln(a.stderr, "usage: guard workflow preset <list|apply> [args]")
		return 1
	}
}

func (a *cliApp) runWorkflowPresetList(args []string) int {
	fs := flag.NewFlagSet("workflow preset list", flag.ContinueOnError)
	fs.SetOutput(a.stderr)
	var asJSON bool
	fs.BoolVar(&asJSON, "json", false, "Output as JSON")
	if err := fs.Parse(args); err != nil {
		return 1
	}

	presets := handoff.BuiltinWorkflowPresets()
	if asJSON {
		return a.writeJSON(presets)
	}

	fmt.Fprintf(a.stdout, "%-16s %-18s %s\n", "ID", "NAME", "DESCRIPTION")
	fmt.Fprintln(a.stdout, strings.Repeat("-", 96))
	for _, p := range presets {
		fmt.Fprintf(a.stdout, "%-16s %-18s %s\n", p.ID, p.Name, p.Description)
	}
	return 0
}

func (a *cliApp) runWorkflowPresetApply(args []string) int {
	fs := flag.NewFlagSet("workflow preset apply", flag.ContinueOnError)
	fs.SetOutput(a.stderr)
	var note string
	fs.StringVar(&note, "m", "", "Optional revision note")
	fs.StringVar(&note, "note", "", "Optional revision note")
	if err := fs.Parse(reorderPositionalFirst(args)); err != nil {
		return 1
	}
	if fs.NArg() != 1 || strings.TrimSpace(fs.Arg(0)) == "" {
		fmt.Fprintln(a.stderr, "usage: guard workflow preset apply <id> [-m \"<note>\"]")
		return 1
	}

	client, cleanup, err := a.openWorkflowClient(false)
	if err != nil {
		fmt.Fprintf(a.stderr, "error: initialize workflow client: %v\n", err)
		return 1
	}
	defer cleanup()

	rec, err := client.ApplyPreset(context.Background(), strings.TrimSpace(fs.Arg(0)), "user", note)
	if err != nil {
		fmt.Fprintf(a.stderr, "error: apply workflow preset: %v\n", err)
		return 1
	}
	fmt.Fprintf(a.stdout, "Workflow preset applied: %s (v%d)\n", rec.PresetID, rec.Version)
	return 0
}

func (a *cliApp) runWorkflowCheck(args []string) int {
	fs := flag.NewFlagSet("workflow check", flag.ContinueOnError)
	fs.SetOutput(a.stderr)

	var (
		fromMode string
		toMode   string
		typeRaw  string
		threadID string
		escalate bool
		asJSON   bool
	)
	fs.StringVar(&fromMode, "from", "", "Sender mode")
	fs.StringVar(&toMode, "to", "", "Target mode (or 'human')")
	fs.StringVar(&typeRaw, "type", string(handoff.TypeTask), "Handoff type (task|verify|fix|review|reply)")
	fs.StringVar(&threadID, "thread", "", "Optional thread root ID for gate evaluation")
	fs.BoolVar(&escalate, "escalate", false, "Simulate --escalate flag")
	fs.BoolVar(&asJSON, "json", false, "Output as JSON")
	if err := fs.Parse(args); err != nil {
		return 1
	}

	if strings.TrimSpace(toMode) == "" {
		fmt.Fprintln(a.stderr, "usage: guard workflow check --from <mode> --to <mode|human> --type <type> [--thread <root-id>] [--escalate] [--json]")
		return 1
	}
	ht := handoff.HandoffType(strings.ToLower(strings.TrimSpace(typeRaw)))
	if !handoff.ValidType(ht) {
		fmt.Fprintf(a.stderr, "error: unsupported handoff type %q\n", typeRaw)
		return 1
	}

	client, cleanup, err := a.openWorkflowClient(true)
	if err != nil {
		fmt.Fprintf(a.stderr, "error: initialize workflow client: %v\n", err)
		return 1
	}
	defer cleanup()

	res, eff, err := client.Simulate(context.Background(), handoff.WorkflowEvalInput{
		FromMode: strings.TrimSpace(fromMode),
		ToMode:   strings.TrimSpace(toMode),
		Type:     ht,
		ThreadID: strings.TrimSpace(threadID),
		Escalate: escalate,
	})
	if err != nil {
		fmt.Fprintf(a.stderr, "error: simulate workflow check: %v\n", err)
		return 1
	}

	if asJSON {
		payload := struct {
			Result handoff.WorkflowEvalResult      `json:"result"`
			Policy handoff.EffectiveWorkflowPolicy `json:"effective"`
		}{
			Result: res,
			Policy: eff,
		}
		if code := a.writeJSON(payload); code != 0 {
			return code
		}
		if !res.Allowed {
			return 1
		}
		return 0
	}

	if res.Allowed {
		fmt.Fprintf(a.stdout, "ALLOW: %s -> %s (type=%s, escalate=%v) [source=%s v%d]\n",
			fromMode, toMode, ht, escalate, eff.Source, eff.Version)
		return 0
	}

	fmt.Fprintf(a.stdout, "DENY [%s]: %s\n", res.ViolationCode, res.Reason)
	if len(res.SuggestedRoutes) > 0 {
		fmt.Fprintf(a.stdout, "  Suggested routes: %s\n", strings.Join(res.SuggestedRoutes, ", "))
	}
	return 1
}

func (a *cliApp) runWorkflowGates(args []string) int {
	fs := flag.NewFlagSet("workflow gates", flag.ContinueOnError)
	fs.SetOutput(a.stderr)
	var asJSON bool
	fs.BoolVar(&asJSON, "json", false, "Output as JSON")
	if err := fs.Parse(reorderPositionalFirst(args)); err != nil {
		return 1
	}
	if fs.NArg() != 1 || strings.TrimSpace(fs.Arg(0)) == "" {
		fmt.Fprintln(a.stderr, "usage: guard workflow gates <root-id> [--json]")
		return 1
	}
	rootID := strings.TrimSpace(fs.Arg(0))

	client, cleanup, err := a.openWorkflowClient(true)
	if err != nil {
		fmt.Fprintf(a.stderr, "error: initialize workflow client: %v\n", err)
		return 1
	}
	defer cleanup()

	gates, eff, err := client.EvaluateThreadGates(context.Background(), rootID)
	if err != nil {
		fmt.Fprintf(a.stderr, "error: evaluate thread gates: %v\n", err)
		return 1
	}

	if asJSON {
		payload := struct {
			RootID  string                         `json:"root_id"`
			Source  string                         `json:"source"`
			Version int                            `json:"version"`
			Gates   []handoff.GateEvaluationStatus `json:"gates"`
		}{
			RootID:  rootID,
			Source:  eff.Source,
			Version: eff.Version,
			Gates:   gates,
		}
		return a.writeJSON(payload)
	}

	fmt.Fprintf(a.stdout, "Thread %s Gates [source=%s v%d]:\n", rootID, eff.Source, eff.Version)
	if len(gates) == 0 {
		fmt.Fprintln(a.stdout, "  (no required gates configured)")
		return 0
	}
	for _, g := range gates {
		fmt.Fprintf(a.stdout, "  - %-16s %s\n", g.Name, formatGateStatusLine(g))
	}
	return 0
}

func formatGateStatusLine(g handoff.GateEvaluationStatus) string {
	switch {
	case !g.Applicable:
		return "N/A (not applicable)"
	case g.Satisfied:
		return fmt.Sprintf("SATISFIED (ticket=%s)", g.SatisfiedByTicketID)
	case g.Invalidated:
		return fmt.Sprintf("INVALIDATED (by=%s)", g.InvalidatedByTicketID)
	default:
		return "PENDING"
	}
}

func (a *cliApp) runWorkflowHistory(args []string) int {
	fs := flag.NewFlagSet("workflow history", flag.ContinueOnError)
	fs.SetOutput(a.stderr)
	var (
		limit  int
		asJSON bool
	)
	fs.IntVar(&limit, "limit", 20, "Maximum revisions to display")
	fs.BoolVar(&asJSON, "json", false, "Output as JSON")
	if err := fs.Parse(args); err != nil {
		return 1
	}

	client, cleanup, err := a.openWorkflowClient(true)
	if err != nil {
		fmt.Fprintf(a.stderr, "error: initialize workflow client: %v\n", err)
		return 1
	}
	defer cleanup()

	revs, err := client.ListRevisions(context.Background(), limit)
	if err != nil {
		fmt.Fprintf(a.stderr, "error: list workflow history: %v\n", err)
		return 1
	}
	if asJSON {
		return a.writeJSON(revs)
	}
	if len(revs) == 0 {
		fmt.Fprintln(a.stdout, "No workflow revisions found.")
		return 0
	}

	fmt.Fprintf(a.stdout, "%-8s %-16s %-12s %-20s %s\n", "VERSION", "PRESET", "ACTOR", "CREATED", "NOTE")
	fmt.Fprintln(a.stdout, strings.Repeat("-", 90))
	for _, r := range revs {
		fmt.Fprintf(a.stdout, "v%-7d %-16s %-12s %-20s %s\n",
			r.Version, r.PresetID, r.Actor, r.CreatedAt.UTC().Format(time.RFC3339), r.Note)
	}
	return 0
}

func (a *cliApp) runWorkflowRollback(args []string) int {
	fs := flag.NewFlagSet("workflow rollback", flag.ContinueOnError)
	fs.SetOutput(a.stderr)
	var note string
	fs.StringVar(&note, "m", "", "Optional rollback note")
	fs.StringVar(&note, "note", "", "Optional rollback note")
	if err := fs.Parse(reorderPositionalFirst(args)); err != nil {
		return 1
	}
	if fs.NArg() != 1 || strings.TrimSpace(fs.Arg(0)) == "" {
		fmt.Fprintln(a.stderr, "usage: guard workflow rollback <version> [-m \"<note>\"]")
		return 1
	}

	rawVer := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(fs.Arg(0))), "v")
	ver, err := strconv.Atoi(rawVer)
	if err != nil || ver <= 0 {
		fmt.Fprintf(a.stderr, "error: invalid version %q\n", fs.Arg(0))
		return 1
	}

	client, cleanup, err := a.openWorkflowClient(false)
	if err != nil {
		fmt.Fprintf(a.stderr, "error: initialize workflow client: %v\n", err)
		return 1
	}
	defer cleanup()

	rec, err := client.Rollback(context.Background(), ver, "user", note)
	if err != nil {
		fmt.Fprintf(a.stderr, "error: rollback workflow policy: %v\n", err)
		return 1
	}
	fmt.Fprintf(a.stdout, "Workflow rolled back to v%d -> active v%d (preset=%s)\n", ver, rec.Version, rec.PresetID)
	return 0
}

func (a *cliApp) runWorkflowAudit(args []string) int {
	fs := flag.NewFlagSet("workflow audit", flag.ContinueOnError)
	fs.SetOutput(a.stderr)
	var (
		decision string
		limit    int
		asJSON   bool
	)
	fs.StringVar(&decision, "decision", "", "Filter by decision (deny|allow)")
	fs.IntVar(&limit, "limit", 50, "Maximum audit entries to display")
	fs.BoolVar(&asJSON, "json", false, "Output as JSON")
	if err := fs.Parse(args); err != nil {
		return 1
	}

	client, cleanup, err := a.openWorkflowClient(true)
	if err != nil {
		fmt.Fprintf(a.stderr, "error: initialize workflow client: %v\n", err)
		return 1
	}
	defer cleanup()

	audits, err := client.ListAudits(context.Background(), decision, limit)
	if err != nil {
		fmt.Fprintf(a.stderr, "error: list workflow audits: %v\n", err)
		return 1
	}
	if asJSON {
		return a.writeJSON(audits)
	}
	if len(audits) == 0 {
		fmt.Fprintln(a.stdout, "No workflow audit entries found.")
		return 0
	}

	fmt.Fprintf(a.stdout, "%-6s %-6s %-18s %-8s %-24s %s\n", "ID", "DEC", "ROUTE", "TYPE", "CODE", "TIME")
	fmt.Fprintln(a.stdout, strings.Repeat("-", 96))
	for _, e := range audits {
		route := fmt.Sprintf("%s -> %s", e.FromMode, e.ToMode)
		if e.Escalate {
			route += " (ESC)"
		}
		fmt.Fprintf(a.stdout, "%-6d %-6s %-18s %-8s %-24s %s\n",
			e.ID, strings.ToUpper(e.Decision), route, e.HandoffType, e.ViolationCode, e.CreatedAt.UTC().Format(time.RFC3339))
	}
	return 0
}

func (a *cliApp) runWorkflowImport(args []string) int {
	fs := flag.NewFlagSet("workflow import", flag.ContinueOnError)
	fs.SetOutput(a.stderr)
	var note string
	fs.StringVar(&note, "m", "", "Optional import note")
	fs.StringVar(&note, "note", "", "Optional import note")
	if err := fs.Parse(args); err != nil {
		return 1
	}

	client, cleanup, err := a.openWorkflowClient(false)
	if err != nil {
		fmt.Fprintf(a.stderr, "error: initialize workflow client: %v\n", err)
		return 1
	}
	defer cleanup()

	rec, err := client.ImportFromYAML(context.Background(), "user", note)
	if err != nil {
		fmt.Fprintf(a.stderr, "error: import workflow from guard-policy.yaml: %v\n", err)
		return 1
	}
	fmt.Fprintf(a.stdout, "Workflow imported from guard-policy.yaml: v%d (preset=%s)\n", rec.Version, rec.PresetID)
	return 0
}

func (a *cliApp) runWorkflowExport(args []string) int {
	fs := flag.NewFlagSet("workflow export", flag.ContinueOnError)
	fs.SetOutput(a.stderr)
	if err := fs.Parse(args); err != nil {
		return 1
	}

	client, cleanup, err := a.openWorkflowClient(true)
	if err != nil {
		fmt.Fprintf(a.stderr, "error: initialize workflow client: %v\n", err)
		return 1
	}
	defer cleanup()

	out, err := client.ExportYAML(context.Background())
	if err != nil {
		fmt.Fprintf(a.stderr, "error: export workflow yaml: %v\n", err)
		return 1
	}
	fmt.Fprint(a.stdout, out)
	return 0
}

func (a *cliApp) runWorkflowReset(args []string) int {
	fs := flag.NewFlagSet("workflow reset", flag.ContinueOnError)
	fs.SetOutput(a.stderr)
	if err := fs.Parse(args); err != nil {
		return 1
	}

	client, cleanup, err := a.openWorkflowClient(false)
	if err != nil {
		fmt.Fprintf(a.stderr, "error: initialize workflow client: %v\n", err)
		return 1
	}
	defer cleanup()

	eff, err := client.ResetToYAML(context.Background())
	if err != nil {
		fmt.Fprintf(a.stderr, "error: reset workflow config: %v\n", err)
		return 1
	}
	fmt.Fprintf(a.stdout, "Workflow DB override cleared (effective source=%s)\n", eff.Source)
	return 0
}

func (a *cliApp) writeJSON(v any) int {
	out, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		fmt.Fprintf(a.stderr, "error: marshal json: %v\n", err)
		return 1
	}
	fmt.Fprintln(a.stdout, string(out))
	return 0
}

func (a *cliApp) printWorkflowHelp() {
	fmt.Fprintln(a.stdout, `Usage: guard workflow <subcommand> [flags]

Subcommands:
  status   [--json]
  preset   list [--json]
  preset   apply <off|standard-4mode|strict-4mode> [-m "<note>"]
  check    --from <mode> --to <mode|human> --type <type> [--thread <root-id>] [--escalate] [--json]
  gates    <root-id> [--json]
  history  [--limit N] [--json]
  rollback <version> [-m "<note>"]
  audit    [--decision deny|allow] [--limit N] [--json]
  import   [-m "<note>"]
  export
  reset`)
}
