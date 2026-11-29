package main

import (
	"fmt"
	"sort"
	"strings"

	"guard/internal/hub/handoff"
)

// TemplateDoc returns the AI reference specification for Handoff v2 user-managed templates
// (context variables, FuncMap helpers, filename resolution rules, and built-in samples).
func TemplateDoc() string {
	var b strings.Builder
	b.WriteString(`# Guard Handoff v2 Template Reference (guard doc --templates)

## 1. Template Resolution Priority
Templates are resolved from the first matching directory in this order:
  1. guard-policy.yaml -> handoff.template_dir (relative to workspace or absolute)
  2. <workspace>/.agents/templates/handoff/  (recommended, Git-tracked)
  3. ~/.guard/templates/handoff/             (user global)
  4. Built-in embedded templates             (Zero-Config fallback)

## 2. Filename Matching Rules
- Envelope (inbox & hook injection prompt):
  1. envelope.<type>.md.tmpl   (type: task | verify | fix | review | reply)
  2. envelope.default.md.tmpl
  3. Built-in envelope.default.md.tmpl
- Shared Work Board entry (.guard/board/<root-id>.md):
  1. board.<type>.md.tmpl
  2. board.default.md.tmpl
  3. Built-in board.default.md.tmpl

Note:
- Protocol markers (<!-- GUARD_HANDOFF_ENVELOPE: START/END -->) are always wrapped automatically by Guard.
- The top-level board header (# Ticket Board: <root-id>) is always written automatically by BoardWriter.

## 3. Context Data Structs (Go text/template, missingkey=zero)
- EnvelopeTemplateData:
  - .Item         (HandoffItem: ID, RootID, ParentID, Type, Status, From, To, Summary, Details, References, Targets, Payload, Resolution, BoardPath)
  - .ScopeLocked  (bool)
  - .FromLabel    (string, e.g. "PLAN(dcb83434)")
  - .ToLabel      (string, e.g. "DEV(0413fbff)")
  - .BoardRef     (string, e.g. "@.guard/board/<root-id>.md")
  - .DetailLines  ([]string, pre-formatted HandoffDetails lines)

- BoardTemplateData:
  - .Item         (HandoffItem)
  - .EventLabel   (string, e.g. "TASK", "REVIEW (ASK)", "REPLY")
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
- guard handoff templates init     [--dir <path>] [--force]
- guard handoff templates list     [--dir <path>]
- guard handoff templates validate [--dir <path>]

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
	return b.String()
}
