package main

import (
	"context"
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

func (a *cliApp) openModeSemanticsClient(readOnly bool) (handoff.ModeSemanticsClient, func(), error) {
	if a.handoffStore != nil {
		client, err := handoff.NewLocalModeSemanticsClient(a.handoffStore, nil, a.workspaceRoot)
		return client, func() {}, err
	}

	dbPath := filepath.Join(a.workspaceRoot, ".guard", "state.db")
	if readOnly {
		if _, err := os.Stat(dbPath); errors.Is(err, os.ErrNotExist) {
			client, cErr := handoff.NewLocalModeSemanticsClient(nil, nil, a.workspaceRoot)
			return client, func() {}, cErr
		}
	}

	store, err := handoff.NewSQLiteStore(dbPath)
	if err != nil {
		return nil, func() {}, err
	}
	client, err := handoff.NewLocalModeSemanticsClient(store, nil, a.workspaceRoot)
	if err != nil {
		_ = store.Close()
		return nil, func() {}, err
	}
	return client, func() { _ = store.Close() }, nil
}

func (a *cliApp) runSemantics(args []string) int {
	if len(args) == 0 {
		a.printSemanticsHelp()
		return 1
	}

	sub := strings.ToLower(strings.TrimSpace(args[0]))
	switch sub {
	case "status":
		return a.runSemanticsStatus(args[1:])
	case "show":
		return a.runSemanticsShow(args[1:])
	case "preview":
		return a.runSemanticsPreview(args[1:])
	case "preset":
		return a.runSemanticsPreset(args[1:])
	case "history":
		return a.runSemanticsHistory(args[1:])
	case "rollback":
		return a.runSemanticsRollback(args[1:])
	case "import":
		return a.runSemanticsImport(args[1:])
	case "export":
		return a.runSemanticsExport(args[1:])
	case "reset":
		return a.runSemanticsReset(args[1:])
	case "help", "-h", "--help":
		a.printSemanticsHelp()
		return 0
	default:
		fmt.Fprintf(a.stderr, "unknown semantics subcommand: %s\n", sub)
		a.printSemanticsHelp()
		return 1
	}
}

func (a *cliApp) runSemanticsStatus(args []string) int {
	fs := flag.NewFlagSet("semantics status", flag.ContinueOnError)
	fs.SetOutput(a.stderr)
	var asJSON bool
	fs.BoolVar(&asJSON, "json", false, "Output as JSON")
	if err := fs.Parse(args); err != nil {
		return 1
	}

	client, cleanup, err := a.openModeSemanticsClient(true)
	if err != nil {
		fmt.Fprintf(a.stderr, "error: initialize mode semantics client: %v\n", err)
		return 1
	}
	defer cleanup()

	ctx := context.Background()
	conflicts, eff, err := client.CheckWorkflowConflicts(ctx, handoff.WorkflowPolicy{})
	if err != nil {
		fmt.Fprintf(a.stderr, "error: resolve mode semantics: %v\n", err)
		return 1
	}

	if asJSON {
		payload := struct {
			Effective handoff.EffectiveModeSemantics      `json:"effective"`
			Enabled   bool                                `json:"enabled"`
			Conflicts []handoff.SemanticsWorkflowConflict `json:"conflicts,omitempty"`
		}{
			Effective: eff,
			Enabled:   !eff.Policy.IsEmpty(),
			Conflicts: conflicts,
		}
		return a.writeJSON(payload)
	}

	stateLabel := "OFF (no-op)"
	if !eff.Policy.IsEmpty() {
		stateLabel = "ACTIVE"
	}
	fmt.Fprintf(a.stdout, "Mode Semantics: %s\n", stateLabel)
	fmt.Fprintf(a.stdout, "  Source:     %s\n", eff.Source)
	if eff.Version > 0 {
		fmt.Fprintf(a.stdout, "  Version:    v%d\n", eff.Version)
	}
	if eff.PresetID != "" {
		fmt.Fprintf(a.stdout, "  Preset:     %s\n", eff.PresetID)
	}
	fmt.Fprintf(a.stdout, "  Modes:      %d\n", len(eff.Policy.Modes))
	if eff.YAMLDrift {
		fmt.Fprintln(a.stdout, "  Warning:    guard-policy.yaml과 DB 모드 시맨틱 차이 있음 (use 'guard semantics import' or 'guard semantics export')")
	}
	if len(conflicts) > 0 {
		fmt.Fprintf(a.stdout, "  Conflicts:  %d warning(s) with active Workflow Guard:\n", len(conflicts))
		for _, c := range conflicts {
			fmt.Fprintf(a.stdout, "    - %s -> %s (%s): [%s] %s\n", c.FromMode, c.ToMode, c.HandoffType, c.ViolationCode, c.When)
		}
	}
	return 0
}

func (a *cliApp) runSemanticsShow(args []string) int {
	fs := flag.NewFlagSet("semantics show", flag.ContinueOnError)
	fs.SetOutput(a.stderr)
	var asJSON bool
	fs.BoolVar(&asJSON, "json", false, "Output as JSON")
	if err := fs.Parse(reorderPositionalFirst(args)); err != nil {
		return 1
	}
	if fs.NArg() != 1 || strings.TrimSpace(fs.Arg(0)) == "" {
		fmt.Fprintln(a.stderr, "usage: guard semantics show <mode> [--json]")
		return 1
	}
	mode := strings.ToLower(strings.TrimSpace(fs.Arg(0)))

	client, cleanup, err := a.openModeSemanticsClient(true)
	if err != nil {
		fmt.Fprintf(a.stderr, "error: initialize mode semantics client: %v\n", err)
		return 1
	}
	defer cleanup()

	eff, err := client.GetEffective(context.Background())
	if err != nil {
		fmt.Fprintf(a.stderr, "error: resolve mode semantics: %v\n", err)
		return 1
	}
	spec, ok := eff.Policy.Modes[mode]
	if !ok {
		fmt.Fprintf(a.stderr, "error: mode semantics not found for %q\n", mode)
		return 1
	}
	if asJSON {
		return a.writeJSON(spec)
	}

	pctx := handoff.BuildModeSemanticsPromptContext(eff.Policy, eff.Version, eff.Source, eff.PresetID, mode)
	fmt.Fprintln(a.stdout, handoff.RenderModeSemanticsBlock(pctx))
	return 0
}

func (a *cliApp) runSemanticsPreview(args []string) int {
	fs := flag.NewFlagSet("semantics preview", flag.ContinueOnError)
	fs.SetOutput(a.stderr)
	var (
		mode   string
		asJSON bool
	)
	fs.StringVar(&mode, "mode", "", "Recipient mode to preview")
	fs.BoolVar(&asJSON, "json", false, "Output as JSON")
	if err := fs.Parse(reorderPositionalFirst(args)); err != nil {
		return 1
	}
	if mode == "" && fs.NArg() == 1 {
		mode = fs.Arg(0)
	}
	mode = strings.ToLower(strings.TrimSpace(mode))
	if mode == "" {
		fmt.Fprintln(a.stderr, "usage: guard semantics preview --mode <mode> [--json]")
		return 1
	}

	client, cleanup, err := a.openModeSemanticsClient(true)
	if err != nil {
		fmt.Fprintf(a.stderr, "error: initialize mode semantics client: %v\n", err)
		return 1
	}
	defer cleanup()

	preview, err := client.PreviewPrompt(context.Background(), mode)
	if err != nil {
		fmt.Fprintf(a.stderr, "error: preview mode semantics: %v\n", err)
		return 1
	}
	if asJSON {
		return a.writeJSON(preview)
	}
	if !preview.Enabled {
		fmt.Fprintf(a.stdout, "Mode semantics disabled for %q (source=%s)\n", mode, preview.Source)
		return 0
	}
	fmt.Fprintf(a.stdout, "[Envelope Block]\n%s\n\n[Wakeup Summary]\n%s\n", preview.EnvelopeBlock, preview.WakeupSummary)
	return 0
}

func (a *cliApp) runSemanticsPreset(args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(a.stderr, "usage: guard semantics preset <list|apply> [args]")
		return 1
	}
	switch strings.ToLower(strings.TrimSpace(args[0])) {
	case "list":
		return a.runSemanticsPresetList(args[1:])
	case "apply":
		return a.runSemanticsPresetApply(args[1:])
	default:
		fmt.Fprintf(a.stderr, "unknown semantics preset subcommand: %s\n", args[0])
		fmt.Fprintln(a.stderr, "usage: guard semantics preset <list|apply> [args]")
		return 1
	}
}

func (a *cliApp) runSemanticsPresetList(args []string) int {
	fs := flag.NewFlagSet("semantics preset list", flag.ContinueOnError)
	fs.SetOutput(a.stderr)
	var asJSON bool
	fs.BoolVar(&asJSON, "json", false, "Output as JSON")
	if err := fs.Parse(args); err != nil {
		return 1
	}
	presets := handoff.BuiltinModeSemanticsPresets()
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

func (a *cliApp) runSemanticsPresetApply(args []string) int {
	fs := flag.NewFlagSet("semantics preset apply", flag.ContinueOnError)
	fs.SetOutput(a.stderr)
	var note string
	fs.StringVar(&note, "m", "", "Optional revision note")
	fs.StringVar(&note, "note", "", "Optional revision note")
	if err := fs.Parse(reorderPositionalFirst(args)); err != nil {
		return 1
	}
	if fs.NArg() != 1 || strings.TrimSpace(fs.Arg(0)) == "" {
		fmt.Fprintln(a.stderr, "usage: guard semantics preset apply <id> [-m \"<note>\"]")
		return 1
	}

	client, cleanup, err := a.openModeSemanticsClient(false)
	if err != nil {
		fmt.Fprintf(a.stderr, "error: initialize mode semantics client: %v\n", err)
		return 1
	}
	defer cleanup()

	rec, err := client.ApplyPreset(context.Background(), strings.TrimSpace(fs.Arg(0)), "user", note)
	if err != nil {
		fmt.Fprintf(a.stderr, "error: apply mode semantics preset: %v\n", err)
		return 1
	}
	fmt.Fprintf(a.stdout, "Mode semantics preset applied: %s (v%d)\n", rec.PresetID, rec.Version)
	return 0
}

func (a *cliApp) runSemanticsHistory(args []string) int {
	fs := flag.NewFlagSet("semantics history", flag.ContinueOnError)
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

	client, cleanup, err := a.openModeSemanticsClient(true)
	if err != nil {
		fmt.Fprintf(a.stderr, "error: initialize mode semantics client: %v\n", err)
		return 1
	}
	defer cleanup()

	revs, err := client.ListRevisions(context.Background(), limit)
	if err != nil {
		fmt.Fprintf(a.stderr, "error: list mode semantics history: %v\n", err)
		return 1
	}
	if asJSON {
		return a.writeJSON(revs)
	}
	if len(revs) == 0 {
		fmt.Fprintln(a.stdout, "No mode semantics revisions found.")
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

func (a *cliApp) runSemanticsRollback(args []string) int {
	fs := flag.NewFlagSet("semantics rollback", flag.ContinueOnError)
	fs.SetOutput(a.stderr)
	var note string
	fs.StringVar(&note, "m", "", "Optional rollback note")
	fs.StringVar(&note, "note", "", "Optional rollback note")
	if err := fs.Parse(reorderPositionalFirst(args)); err != nil {
		return 1
	}
	if fs.NArg() != 1 || strings.TrimSpace(fs.Arg(0)) == "" {
		fmt.Fprintln(a.stderr, "usage: guard semantics rollback <version> [-m \"<note>\"]")
		return 1
	}

	rawVer := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(fs.Arg(0))), "v")
	ver, err := strconv.Atoi(rawVer)
	if err != nil || ver <= 0 {
		fmt.Fprintf(a.stderr, "error: invalid version %q\n", fs.Arg(0))
		return 1
	}

	client, cleanup, err := a.openModeSemanticsClient(false)
	if err != nil {
		fmt.Fprintf(a.stderr, "error: initialize mode semantics client: %v\n", err)
		return 1
	}
	defer cleanup()

	rec, err := client.Rollback(context.Background(), ver, "user", note)
	if err != nil {
		fmt.Fprintf(a.stderr, "error: rollback mode semantics: %v\n", err)
		return 1
	}
	fmt.Fprintf(a.stdout, "Mode semantics rolled back to v%d -> active v%d (preset=%s)\n", ver, rec.Version, rec.PresetID)
	return 0
}

func (a *cliApp) runSemanticsImport(args []string) int {
	fs := flag.NewFlagSet("semantics import", flag.ContinueOnError)
	fs.SetOutput(a.stderr)
	var note string
	fs.StringVar(&note, "m", "", "Optional import note")
	fs.StringVar(&note, "note", "", "Optional import note")
	if err := fs.Parse(args); err != nil {
		return 1
	}

	client, cleanup, err := a.openModeSemanticsClient(false)
	if err != nil {
		fmt.Fprintf(a.stderr, "error: initialize mode semantics client: %v\n", err)
		return 1
	}
	defer cleanup()

	rec, err := client.ImportFromYAML(context.Background(), "user", note)
	if err != nil {
		fmt.Fprintf(a.stderr, "error: import mode semantics from guard-policy.yaml: %v\n", err)
		return 1
	}
	fmt.Fprintf(a.stdout, "Mode semantics imported from guard-policy.yaml: v%d (preset=%s)\n", rec.Version, rec.PresetID)
	return 0
}

func (a *cliApp) runSemanticsExport(args []string) int {
	fs := flag.NewFlagSet("semantics export", flag.ContinueOnError)
	fs.SetOutput(a.stderr)
	if err := fs.Parse(args); err != nil {
		return 1
	}

	client, cleanup, err := a.openModeSemanticsClient(true)
	if err != nil {
		fmt.Fprintf(a.stderr, "error: initialize mode semantics client: %v\n", err)
		return 1
	}
	defer cleanup()

	out, err := client.ExportYAML(context.Background())
	if err != nil {
		fmt.Fprintf(a.stderr, "error: export mode semantics yaml: %v\n", err)
		return 1
	}
	fmt.Fprint(a.stdout, out)
	return 0
}

func (a *cliApp) runSemanticsReset(args []string) int {
	fs := flag.NewFlagSet("semantics reset", flag.ContinueOnError)
	fs.SetOutput(a.stderr)
	if err := fs.Parse(args); err != nil {
		return 1
	}

	client, cleanup, err := a.openModeSemanticsClient(false)
	if err != nil {
		fmt.Fprintf(a.stderr, "error: initialize mode semantics client: %v\n", err)
		return 1
	}
	defer cleanup()

	eff, err := client.ResetToYAML(context.Background())
	if err != nil {
		fmt.Fprintf(a.stderr, "error: reset mode semantics config: %v\n", err)
		return 1
	}
	fmt.Fprintf(a.stdout, "Mode semantics DB override cleared (effective source=%s)\n", eff.Source)
	return 0
}

func (a *cliApp) printSemanticsHelp() {
	fmt.Fprintln(a.stdout, `Usage: guard semantics <subcommand> [flags]

Subcommands:
  status   [--json]
  show     <mode> [--json]
  preview  --mode <mode> [--json]
  preset   list [--json]
  preset   apply <off|standard-4mode> [-m "<note>"]
  history  [--limit N] [--json]
  rollback <version> [-m "<note>"]
  import   [-m "<note>"]
  export
  reset`)
}
