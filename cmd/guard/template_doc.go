package main

import (
	"fmt"
	"sort"
	"strings"

	"guard/internal/hub/handoff"
)

// TemplateDoc returns the AI reference specification for Handoff v3 user-managed templates
// (context variables, FuncMap helpers, mode-transition filename resolution rules, and built-in samples).
func TemplateDoc() string {
	var b strings.Builder
	b.WriteString(`# Guard Handoff Template Reference (guard doc --templates)

## 1. Template Resolution Priority
Templates are resolved from the first matching directory in this order:
  1. CLI --dir override (when passed to templates list/validate/preview)
  2. guard-policy.yaml -> handoff.template_dir (relative to workspace or absolute)
  3. <workspace>/.agents/templates/handoff/  (recommended, Git-tracked)
  4. ~/.guard/templates/handoff/             (user global)
  5. Built-in embedded templates             (Zero-Config fallback)

Within each directory, filename patterns are checked from most specific to most general before descending to the next directory.

## 2. Filename Matching Rules (wakeup | envelope | board)
For each kind (` + "`wakeup`" + `, ` + "`envelope`" + `, ` + "`board`" + `), Guard selects the first existing file in this order:
  1. <kind>.<from>_to_<to>.md.tmpl   (e.g. wakeup.dev_to_review.md.tmpl, wakeup.plan_to_dev.md.tmpl)
  2. <kind>.to_<to>.md.tmpl          (e.g. wakeup.to_review.md.tmpl)
  3. <kind>.<type>.md.tmpl           (type: task | verify | fix | review | reply)
  4. <kind>.default.md.tmpl
  5. Built-in <kind>.default.md.tmpl (embedded fallback)

Safety & Protocol Invariants:
- wakeup.* (PTY auto-wakeup prompt):
  - Multi-line templates are allowed for readability; Guard always applies terminal sanitization
    (replacing \r, \n, and ASCII control characters 0x00-0x1f / 0x7f with single spaces) before PTY injection.
  - On parse/execute error, empty sanitized output, or >64KB NDJSON payload overflow, Guard logs a warning to stderr
    and falls back to the built-in wakeup.default.md.tmpl so handoff approval never fails.
- envelope.* (inbox & hook injection):
  - Protocol markers (<!-- GUARD_HANDOFF_ENVELOPE: START/END -->) are always wrapped automatically by Guard.
- board.* (shared work board .guard/board/<root-id>.md):
  - The top-level board header (# Ticket Board: <root-id>) is always written automatically by BoardWriter.
- v3 Fire-and-Forget CLI Commands:
  - Inspect ticket: guard handoff show {{ .Item.ID }}
  - Reply / forward in thread: guard handoff send --to <mode|sessionId> --type <task|verify|fix|review> --thread {{ .RootID }} -m "<1-line summary>" --payload "<markdown>"
  - Do NOT reference legacy v2 commands (start / ask / reply / resolve).

## 3. Context Data Structs (Go text/template, missingkey=zero)
- WakeupTemplateData (for wakeup.*.md.tmpl):
  - .Item         (HandoffItem: ID, RootID, ParentID, Type, Status, From, To, Summary, Details, References, Targets, Payload, BoardPath)
  - .RootID       (string, falls back to .Item.ID when empty)
  - .ScopeLocked  (bool)
  - .FromMode     (string, normalized lowercase sender mode, e.g. "dev")
  - .ToMode       (string, normalized lowercase target mode, e.g. "review")
  - .FromLabel    (string, e.g. "DEV(0413fbff)")
  - .ToLabel      (string, e.g. "REVIEW(a1b2c3d4)")
  - .BoardRef     (string, e.g. "@.guard/board/<root-id>.md")

- EnvelopeTemplateData (for envelope.*.md.tmpl):
  - .Item         (HandoffItem)
  - .RootID       (string, falls back to .Item.ID when empty)
  - .ScopeLocked  (bool)
  - .FromLabel    (string, e.g. "PLAN(dcb83434)")
  - .ToLabel      (string, e.g. "DEV(0413fbff)")
  - .BoardRef     (string, e.g. "@.guard/board/<root-id>.md")
  - .DetailLines  ([]string, pre-formatted HandoffDetails lines)

- BoardTemplateData (for board.*.md.tmpl):
  - .Item         (HandoffItem)
  - .EventLabel   (string, e.g. "TASK", "REVIEW", "REJECTED")
  - .FromLabel    (string)
  - .ToLabel      (string)
  - .Note         (string)
  - .Timestamp    (time.Time, UTC)
  - .DetailLines  ([]string)

## 4. Available Helper Functions (FuncMap)
- upper      : func(string) string
- lower      : func(string) string
- trim       : func(string) string
- join       : func([]string, string) string
- formatNode : func(HandoffNode) string
- formatTime : func(time.Time, string) string  (empty layout defaults to "2006-01-02 15:04" UTC)
- atRef      : func(string) string             (normalizes leading "@")

## 5. CLI Commands
- guard handoff templates init     [--dir <path>] [--presets] [--force]
- guard handoff templates list     [--dir <path>]
- guard handoff templates validate [--dir <path>]
- guard handoff templates preview  --from <mode> --to <mode> [--type <type>] [--kind wakeup|envelope|board] [--summary <text>] [--dir <path>]

## 6. Built-in Default Templates (Few-Shot Samples)
`)

	defaults := handoff.DefaultTemplateFiles()
	names := make([]string, 0, len(defaults))
	for name := range defaults {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		fmt.Fprintf(&b, "\n### `%s`\n```gotemplate\n%s```\n", name, defaults[name])
	}

	b.WriteString("\n## 7. Built-in Mode-Transition Presets (`init --presets`)\n")
	presets := handoff.PresetTemplateFiles()
	presetNames := make([]string, 0, len(presets))
	for name := range presets {
		presetNames = append(presetNames, name)
	}
	sort.Strings(presetNames)
	for _, name := range presetNames {
		fmt.Fprintf(&b, "\n### `%s`\n```gotemplate\n%s```\n", name, presets[name])
	}

	return b.String()
}
