package handoff

import (
	"bytes"
	"embed"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"text/template"
	"time"
)

//go:embed templates/*.md.tmpl
var embeddedTemplatesFS embed.FS

//go:embed templates/presets/*.md.tmpl
var embeddedPresetTemplatesFS embed.FS

const (
	defaultEnvelopeTemplateName = "envelope.default.md.tmpl"
	defaultBoardTemplateName    = "board.default.md.tmpl"
	defaultWakeupTemplateName   = "wakeup.default.md.tmpl"
)

type templateRenderer struct {
	searchDirs      []string
	defaultEnvelope *template.Template
	defaultBoard    *template.Template
	defaultWakeup   *template.Template
}

var _ TemplateRenderer = (*templateRenderer)(nil)

// DefaultTemplateFiles returns a map of embedded default template filenames to their raw content.
func DefaultTemplateFiles() map[string]string {
	return readEmbeddedTemplates(embeddedTemplatesFS, "templates")
}

// PresetTemplateFiles returns a map of embedded mode-transition preset filenames to their raw content.
func PresetTemplateFiles() map[string]string {
	return readEmbeddedTemplates(embeddedPresetTemplatesFS, "templates/presets")
}

func readEmbeddedTemplates(fsys embed.FS, dir string) map[string]string {
	out := make(map[string]string)
	entries, err := fs.ReadDir(fsys, dir)
	if err != nil {
		return out
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".md.tmpl") {
			continue
		}
		if data, readErr := fsys.ReadFile(dir + "/" + entry.Name()); readErr == nil {
			out[entry.Name()] = string(data)
		}
	}
	return out
}

// DefaultTemplateSearchDirs resolves the ordered, deduplicated template search directories:
// 1. overrideDir (CLI --dir), 2. policyTemplateDir (guard-policy.yaml),
// 3. <workspaceRoot>/.agents/templates/handoff, 4. ~/.guard/templates/handoff.
func DefaultTemplateSearchDirs(workspaceRoot, policyTemplateDir, overrideDir string) []string {
	var dirs []string
	seen := make(map[string]bool)
	ws := strings.TrimSpace(workspaceRoot)

	addDir := func(raw string) {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			return
		}
		resolved := trimmed
		if !filepath.IsAbs(resolved) && ws != "" {
			resolved = filepath.Join(ws, resolved)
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
	if strings.TrimSpace(policyTemplateDir) != "" {
		addDir(policyTemplateDir)
	}
	if ws != "" {
		addDir(filepath.Join(ws, ".agents", "templates", "handoff"))
	}
	if home, err := os.UserHomeDir(); err == nil && strings.TrimSpace(home) != "" {
		addDir(filepath.Join(home, ".guard", "templates", "handoff"))
	}
	return dirs
}

// NewTemplateRenderer constructs a TemplateRenderer that resolves templates in searchDirs
// with graceful fallback to embedded default templates.
func NewTemplateRenderer(searchDirs []string) (TemplateRenderer, error) {
	cleaned := make([]string, 0, len(searchDirs))
	for _, dir := range searchDirs {
		trimmed := strings.TrimSpace(dir)
		if trimmed == "" {
			continue
		}
		if hasPathTraversal(trimmed) {
			return nil, fmt.Errorf("%w: unsafe template directory %q", ErrInvalidItem, dir)
		}
		cleaned = append(cleaned, filepath.Clean(trimmed))
	}

	envRaw, err := embeddedTemplatesFS.ReadFile("templates/" + defaultEnvelopeTemplateName)
	if err != nil {
		return nil, fmt.Errorf("load embedded envelope template: %w", err)
	}
	envTmpl, err := parseHandoffTemplate(defaultEnvelopeTemplateName, string(envRaw))
	if err != nil {
		return nil, fmt.Errorf("parse embedded envelope template: %w", err)
	}

	boardRaw, err := embeddedTemplatesFS.ReadFile("templates/" + defaultBoardTemplateName)
	if err != nil {
		return nil, fmt.Errorf("load embedded board template: %w", err)
	}
	boardTmpl, err := parseHandoffTemplate(defaultBoardTemplateName, string(boardRaw))
	if err != nil {
		return nil, fmt.Errorf("parse embedded board template: %w", err)
	}

	wakeupRaw, err := embeddedTemplatesFS.ReadFile("templates/" + defaultWakeupTemplateName)
	if err != nil {
		return nil, fmt.Errorf("load embedded wakeup template: %w", err)
	}
	wakeupTmpl, err := parseHandoffTemplate(defaultWakeupTemplateName, string(wakeupRaw))
	if err != nil {
		return nil, fmt.Errorf("parse embedded wakeup template: %w", err)
	}

	return &templateRenderer{
		searchDirs:      cleaned,
		defaultEnvelope: envTmpl,
		defaultBoard:    boardTmpl,
		defaultWakeup:   wakeupTmpl,
	}, nil
}

func (r *templateRenderer) RenderEnvelope(item HandoffItem, scopeLocked bool) (string, error) {
	return r.renderEnvelopeWithModes(item, scopeLocked, nil)
}

func (r *templateRenderer) renderEnvelopeWithModes(item HandoffItem, scopeLocked bool, availableModes []string) (string, error) {
	return r.renderEnvelopeWithContext(item, scopeLocked, availableModes, WorkflowPromptContext{})
}

func (r *templateRenderer) renderEnvelopeWithContext(item HandoffItem, scopeLocked bool, availableModes []string, wfCtx WorkflowPromptContext) (string, error) {
	return r.renderEnvelopeWithAllContext(item, scopeLocked, availableModes, wfCtx, ModeSemanticsPromptContext{})
}

func (r *templateRenderer) renderEnvelopeWithAllContext(
	item HandoffItem,
	scopeLocked bool,
	availableModes []string,
	wfCtx WorkflowPromptContext,
	semCtx ModeSemanticsPromptContext,
) (string, error) {
	if strings.TrimSpace(item.ID) == "" {
		return "", fmt.Errorf("%w: envelope requires non-empty id", ErrInvalidItem)
	}
	if !ValidType(item.Type) {
		return "", fmt.Errorf("%w: envelope requires valid type, got %q", ErrInvalidItem, item.Type)
	}
	if strings.TrimSpace(item.Summary) == "" {
		return "", fmt.Errorf("%w: envelope requires non-empty summary", ErrInvalidItem)
	}

	data := buildEnvelopeTemplateData(item, scopeLocked, availableModes, wfCtx, semCtx)
	body, err := r.renderWithFallback("envelope", item, r.defaultEnvelope, data)
	if err != nil {
		return "", err
	}

	return wrapEnvelopeMarkers(item, body), nil
}

func (r *templateRenderer) RenderBoardEntry(entry BoardEntry) (string, error) {
	data := buildBoardTemplateData(entry)
	body, err := r.renderWithFallback("board", entry.Ticket, r.defaultBoard, data)
	if err != nil {
		return "", err
	}

	trimmed := strings.TrimRight(body, "\n")
	if !strings.HasPrefix(trimmed, "\n") {
		trimmed = "\n" + trimmed
	}
	return trimmed + "\n", nil
}

func (r *templateRenderer) RenderWakeupPrompt(item HandoffItem, scopeLocked bool) (string, error) {
	return r.renderWakeupPromptWithModes(item, scopeLocked, nil)
}

func (r *templateRenderer) renderWakeupPromptWithModes(item HandoffItem, scopeLocked bool, availableModes []string) (string, error) {
	return r.renderWakeupPromptWithContext(item, scopeLocked, availableModes, WorkflowPromptContext{})
}

func (r *templateRenderer) renderWakeupPromptWithContext(item HandoffItem, scopeLocked bool, availableModes []string, wfCtx WorkflowPromptContext) (string, error) {
	return r.renderWakeupPromptWithAllContext(item, scopeLocked, availableModes, wfCtx, ModeSemanticsPromptContext{})
}

func (r *templateRenderer) renderWakeupPromptWithAllContext(
	item HandoffItem,
	scopeLocked bool,
	availableModes []string,
	wfCtx WorkflowPromptContext,
	semCtx ModeSemanticsPromptContext,
) (string, error) {
	if strings.TrimSpace(item.ID) == "" {
		return "", fmt.Errorf("%w: wakeup prompt requires non-empty id", ErrInvalidItem)
	}
	if strings.TrimSpace(item.Summary) == "" {
		return "", fmt.Errorf("%w: wakeup prompt requires non-empty summary", ErrInvalidItem)
	}

	data := buildWakeupTemplateData(item, scopeLocked, availableModes, wfCtx, semCtx)
	res := r.ResolveTemplate("wakeup", item)
	if !res.Embedded {
		if raw, err := os.ReadFile(res.Path); err == nil {
			if tmpl, parseErr := parseHandoffTemplate(filepath.Base(res.Path), string(raw)); parseErr == nil {
				var buf bytes.Buffer
				if execErr := tmpl.Execute(&buf, data); execErr == nil {
					if sanitized := sanitizeTerminalPrompt(buf.String()); sanitized != "" {
						return sanitized, nil
					}
					fmt.Fprintf(os.Stderr, "⚠️  [Handoff Template] empty wakeup output (%s), falling back to built-in\n", res.Path)
				} else {
					fmt.Fprintf(os.Stderr, "⚠️  [Handoff Template] execute failed (%s), falling back to built-in: %v\n", res.Path, execErr)
				}
			} else {
				fmt.Fprintf(os.Stderr, "⚠️  [Handoff Template] parse failed (%s), falling back to built-in: %v\n", res.Path, parseErr)
			}
		}
	}

	var buf bytes.Buffer
	if err := r.defaultWakeup.Execute(&buf, data); err != nil {
		return "", fmt.Errorf("execute built-in wakeup template: %w", err)
	}
	return sanitizeTerminalPrompt(buf.String()), nil
}

func (r *templateRenderer) ResolveTemplate(kind string, item HandoffItem) TemplateResolution {
	normKind := strings.ToLower(strings.TrimSpace(kind))
	candidates := buildTemplateCandidates(normKind, item)
	for _, dir := range r.searchDirs {
		for _, name := range candidates {
			p := filepath.Join(dir, name)
			if info, err := os.Stat(p); err == nil && !info.IsDir() {
				return TemplateResolution{
					Kind:       normKind,
					Path:       p,
					Pattern:    name,
					Embedded:   false,
					Candidates: candidates,
				}
			}
		}
	}
	defaultName := fmt.Sprintf("%s.default.md.tmpl", normKind)
	return TemplateResolution{
		Kind:       normKind,
		Path:       defaultName,
		Pattern:    defaultName,
		Embedded:   true,
		Candidates: candidates,
	}
}

func (r *templateRenderer) Validate() []TemplateIssue {
	var issues []TemplateIssue
	sampleItem := dummyHandoffItem()
	envDummy := buildEnvelopeTemplateData(sampleItem, true, []string{ModePlan, ModeDev, ModeTest}, WorkflowPromptContext{}, ModeSemanticsPromptContext{})
	wakeupDummy := buildWakeupTemplateData(sampleItem, true, []string{ModePlan, ModeDev, ModeTest}, WorkflowPromptContext{}, ModeSemanticsPromptContext{})
	boardDummy := buildBoardTemplateData(BoardEntry{
		Ticket:     sampleItem,
		EventLabel: "TASK",
		Note:       "validation check",
		Timestamp:  time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC),
	})

	for _, dir := range r.searchDirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		var names []string
		for _, e := range entries {
			if !e.IsDir() && strings.HasSuffix(e.Name(), ".md.tmpl") {
				names = append(names, e.Name())
			}
		}
		sort.Strings(names)
		for _, name := range names {
			if issue := validateTemplateFile(filepath.Join(dir, name), name, wakeupDummy, envDummy, boardDummy); issue != nil {
				issues = append(issues, *issue)
			}
		}
	}
	return issues
}

func validateTemplateFile(
	fullPath, name string,
	wakeupDummy WakeupTemplateData,
	envDummy EnvelopeTemplateData,
	boardDummy BoardTemplateData,
) *TemplateIssue {
	var (
		kind string
		data any
	)
	switch {
	case strings.HasPrefix(name, "wakeup."):
		kind = "wakeup"
		data = wakeupDummy
	case strings.HasPrefix(name, "board."):
		kind = "board"
		data = boardDummy
	case strings.HasPrefix(name, "envelope."):
		kind = "envelope"
		data = envDummy
	default:
		return &TemplateIssue{
			Path:    fullPath,
			Message: fmt.Sprintf("unknown template prefix %q (expected wakeup., envelope., or board.)", name),
		}
	}

	raw, readErr := os.ReadFile(fullPath)
	if readErr != nil {
		return &TemplateIssue{Path: fullPath, Message: fmt.Sprintf("read error: %v", readErr)}
	}
	tmpl, parseErr := parseHandoffTemplate(name, string(raw))
	if parseErr != nil {
		return &TemplateIssue{Path: fullPath, Message: fmt.Sprintf("parse error: %v", parseErr)}
	}
	var buf bytes.Buffer
	if execErr := tmpl.Execute(&buf, data); execErr != nil {
		return &TemplateIssue{Path: fullPath, Message: fmt.Sprintf("execute error: %v", execErr)}
	}
	if kind == "wakeup" && sanitizeTerminalPrompt(buf.String()) == "" {
		return &TemplateIssue{
			Path:    fullPath,
			Message: "wakeup template rendered empty output after terminal sanitization",
		}
	}
	return nil
}

func (r *templateRenderer) renderWithFallback(kind string, item HandoffItem, fallback *template.Template, data any) (string, error) {
	if res := r.ResolveTemplate(kind, item); !res.Embedded {
		if raw, err := os.ReadFile(res.Path); err == nil {
			tmpl, parseErr := parseHandoffTemplate(filepath.Base(res.Path), string(raw))
			if parseErr != nil {
				fmt.Fprintf(os.Stderr, "⚠️  [Handoff Template] parse failed (%s), falling back to built-in: %v\n", res.Path, parseErr)
			} else {
				var buf bytes.Buffer
				execErr := tmpl.Execute(&buf, data)
				if execErr == nil {
					return buf.String(), nil
				}
				fmt.Fprintf(os.Stderr, "⚠️  [Handoff Template] execute failed (%s), falling back to built-in: %v\n", res.Path, execErr)
			}
		}
	}

	var buf bytes.Buffer
	if err := fallback.Execute(&buf, data); err != nil {
		return "", fmt.Errorf("execute built-in %s template: %w", kind, err)
	}
	return buf.String(), nil
}

func buildTemplateCandidates(kind string, item HandoffItem) []string {
	fromMode := strings.ToLower(strings.TrimSpace(item.From.Mode))
	toMode := strings.ToLower(strings.TrimSpace(item.To.Mode))
	normType := strings.ToLower(strings.TrimSpace(string(item.Type)))

	candidates := make([]string, 0, 4)
	if fromMode != "" && ValidSafeID(fromMode) && toMode != "" && ValidSafeID(toMode) {
		candidates = append(candidates, fmt.Sprintf("%s.%s_to_%s.md.tmpl", kind, fromMode, toMode))
	}
	if toMode != "" && ValidSafeID(toMode) {
		candidates = append(candidates, fmt.Sprintf("%s.to_%s.md.tmpl", kind, toMode))
	}
	if normType != "" && ValidSafeID(normType) {
		candidates = append(candidates, fmt.Sprintf("%s.%s.md.tmpl", kind, normType))
	}
	candidates = append(candidates, fmt.Sprintf("%s.default.md.tmpl", kind))
	return candidates
}

func parseHandoffTemplate(name, content string) (*template.Template, error) {
	return template.New(name).Funcs(templateFuncMap()).Option("missingkey=zero").Parse(content)
}

func templateFuncMap() template.FuncMap {
	return template.FuncMap{
		"upper":      strings.ToUpper,
		"lower":      strings.ToLower,
		"trim":       strings.TrimSpace,
		"join":       strings.Join,
		"formatNode": formatNodeLabel,
		"formatTime": func(t time.Time, layout string) string {
			if t.IsZero() {
				t = time.Now().UTC()
			}
			if strings.TrimSpace(layout) == "" {
				layout = "2006-01-02 15:04"
			}
			return t.UTC().Format(layout)
		},
		"atRef": func(p string) string {
			trimmed := strings.TrimSpace(p)
			if trimmed == "" || strings.HasPrefix(trimmed, "@") {
				return trimmed
			}
			return "@" + trimmed
		},
		"escapeDirectiveBody":     escapeDirectiveBody,
		"sanitizeDirectiveInline": sanitizeDirectiveInline,
		"truncate":                truncateRunes,
		"renderModeSemantics":     RenderModeSemanticsBlock,
	}
}

var (
	operatorDirectiveCloseRe = regexp.MustCompile(`(?i)</\s*operator_directive\b[^>]*>`)
	envelopeMarkerRe         = regexp.MustCompile(`(?i)GUARD_HANDOFF_ENVELOPE:`)
)

func escapeDirectiveBody(s string) string {
	escaped := operatorDirectiveCloseRe.ReplaceAllString(s, "&lt;/operator_directive&gt;")
	escaped = envelopeMarkerRe.ReplaceAllString(escaped, "[GUARD_HANDOFF_ENVELOPE]:")
	return escaped
}

func sanitizeDirectiveInline(s string) string {
	sanitized := sanitizeTerminalPrompt(s)
	return strings.ReplaceAll(sanitized, `"`, `'`)
}

func truncateRunes(s string, maxRunes int) string {
	if maxRunes <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	return string(runes[:maxRunes]) + "…"
}

func buildEnvelopeTemplateData(
	item HandoffItem,
	scopeLocked bool,
	availableModes []string,
	wfCtx WorkflowPromptContext,
	semCtx ModeSemanticsPromptContext,
) EnvelopeTemplateData {
	var detailLines []string
	if item.Details != nil {
		detailLines = renderDetailsLines(item.Details)
	}
	return EnvelopeTemplateData{
		Item:           item,
		RootID:         resolveRootID(item),
		ScopeLocked:    scopeLocked,
		AutoApproved:   IsAutoApprovedItem(item),
		AvailableModes: normalizeAvailableModes(availableModes),
		ToMode:         strings.ToLower(strings.TrimSpace(item.To.Mode)),
		FromLabel:      formatNodeLabel(item.From),
		ToLabel:        formatNodeLabel(item.To),
		BoardRef:       formatBoardRef(item.BoardPath),
		DetailLines:    detailLines,
		Workflow:       wfCtx,
		Semantics:      semCtx,
	}
}

func buildWakeupTemplateData(
	item HandoffItem,
	scopeLocked bool,
	availableModes []string,
	wfCtx WorkflowPromptContext,
	semCtx ModeSemanticsPromptContext,
) WakeupTemplateData {
	return WakeupTemplateData{
		Item:           item,
		RootID:         resolveRootID(item),
		ScopeLocked:    scopeLocked,
		AutoApproved:   IsAutoApprovedItem(item),
		AvailableModes: normalizeAvailableModes(availableModes),
		FromMode:       strings.ToLower(strings.TrimSpace(item.From.Mode)),
		ToMode:         strings.ToLower(strings.TrimSpace(item.To.Mode)),
		FromLabel:      formatNodeLabel(item.From),
		ToLabel:        formatNodeLabel(item.To),
		BoardRef:       formatBoardRef(item.BoardPath),
		Workflow:       wfCtx,
		Semantics:      semCtx,
	}
}

func normalizeAvailableModes(raw []string) []string {
	if len(raw) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, m := range raw {
		norm := strings.ToLower(strings.TrimSpace(m))
		if norm == "" || norm == ModeAll || norm == "qa" || IsHumanTarget(norm) {
			continue
		}
		if _, ok := seen[norm]; ok {
			continue
		}
		seen[norm] = struct{}{}
		out = append(out, norm)
	}
	return out
}

func resolveRootID(item HandoffItem) string {
	if r := strings.TrimSpace(item.RootID); r != "" {
		return r
	}
	return strings.TrimSpace(item.ID)
}

func formatBoardRef(boardPath string) string {
	bp := strings.TrimSpace(boardPath)
	if bp == "" {
		return ""
	}
	if strings.HasPrefix(bp, "@") {
		return bp
	}
	return "@" + bp
}

func buildBoardTemplateData(entry BoardEntry) BoardTemplateData {
	ts := entry.Timestamp
	if ts.IsZero() {
		ts = time.Now().UTC()
	}
	label := strings.TrimSpace(entry.EventLabel)
	if label == "" {
		label = strings.ToUpper(string(entry.Ticket.Type))
	}
	var detailLines []string
	if entry.Ticket.Details != nil {
		detailLines = renderDetailsLines(entry.Ticket.Details)
	}
	return BoardTemplateData{
		Item:        entry.Ticket,
		EventLabel:  label,
		FromLabel:   formatNodeLabel(entry.Ticket.From),
		ToLabel:     formatNodeLabel(entry.Ticket.To),
		Note:        strings.TrimSpace(entry.Note),
		Timestamp:   ts.UTC(),
		DetailLines: detailLines,
	}
}

func wrapEnvelopeMarkers(item HandoffItem, body string) string {
	statusStr := string(item.Status)
	if statusStr == "" {
		statusStr = string(StatusDelivered)
	}

	var b strings.Builder
	if item.ParentID != "" {
		fmt.Fprintf(&b, "<!-- GUARD_HANDOFF_ENVELOPE: START (ID: %s, Type: %s, Status: %s, Parent: %s) -->\n",
			item.ID, item.Type, statusStr, item.ParentID)
	} else {
		fmt.Fprintf(&b, "<!-- GUARD_HANDOFF_ENVELOPE: START (ID: %s, Type: %s, Status: %s) -->\n",
			item.ID, item.Type, statusStr)
	}

	cleanBody := strings.TrimRight(body, "\n")
	b.WriteString(cleanBody)
	b.WriteString("\n<!-- GUARD_HANDOFF_ENVELOPE: END -->\n")
	return b.String()
}

func hasPathTraversal(p string) bool {
	normalized := strings.ReplaceAll(p, "\\", "/")
	for _, seg := range strings.Split(normalized, "/") {
		if seg == ".." {
			return true
		}
	}
	return false
}

func dummyHandoffItem() HandoffItem {
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	return HandoffItem{
		ID:        "hnd-20261129-00000001",
		RootID:    "hnd-20261129-00000001",
		ParentID:  "hnd-20261129-00000000",
		BoardPath: ".guard/board/hnd-20261129-00000001.md",
		Type:      TypeTask,
		From:      HandoffNode{Mode: ModePlan, SessionID: "sess-plan"},
		To:        HandoffNode{Mode: ModeDev, SessionID: "sess-dev"},
		Summary:   "Validation sample ticket",
		Details: &HandoffDetails{
			Goal:               "Validate template",
			AcceptanceCriteria: []string{"go build ./..."},
			OutOfScope:         []string{"none"},
			ChangesSummary:     "sample change",
			TestCommands:       []string{"go test ./..."},
			VerificationFocus:  []string{"edge cases"},
			DefectID:           "DEF-001",
			Severity:           "high",
			ReproSteps:         []string{"step 1"},
			Expected:           "expected",
			Actual:             "actual",
			Questions:          []string{"question 1"},
			Options:            []string{"A", "B"},
		},
		References: []string{"doc/sample.md"},
		Targets:    []string{"internal/hub/handoff/template_renderer.go"},
		Payload:    "sample payload",
		Status:     StatusDelivered,
		Resolution: &HandoffResolution{
			Outcome:               "completed",
			Summary:               "done",
			Artifacts:             []string{"doc/sample.md"},
			NextRecommendedAction: "verify",
			ResolvedBy:            "dev",
			ResolvedAt:            now,
		},
		ApproveComment: "sample operator directive",
		RejectReason:   "none",
		CreatedAt:      now,
		UpdatedAt:      now,
	}
}
