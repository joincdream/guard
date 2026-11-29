package handoff

import (
	"bytes"
	"embed"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"text/template"
	"time"
)

//go:embed templates/*.md.tmpl
var embeddedTemplatesFS embed.FS

const (
	defaultEnvelopeTemplateName = "envelope.default.md.tmpl"
	defaultBoardTemplateName    = "board.default.md.tmpl"
)

type templateRenderer struct {
	searchDirs      []string
	defaultEnvelope *template.Template
	defaultBoard    *template.Template
}

var _ TemplateRenderer = (*templateRenderer)(nil)

// DefaultTemplateFiles returns a map of embedded default template filenames to their raw content.
func DefaultTemplateFiles() map[string]string {
	out := make(map[string]string)
	entries, err := fs.ReadDir(embeddedTemplatesFS, "templates")
	if err != nil {
		return out
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".md.tmpl") {
			continue
		}
		if data, readErr := embeddedTemplatesFS.ReadFile("templates/" + entry.Name()); readErr == nil {
			out[entry.Name()] = string(data)
		}
	}
	return out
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

	return &templateRenderer{
		searchDirs:      cleaned,
		defaultEnvelope: envTmpl,
		defaultBoard:    boardTmpl,
	}, nil
}

func (r *templateRenderer) RenderEnvelope(item HandoffItem, scopeLocked bool) (string, error) {
	if strings.TrimSpace(item.ID) == "" {
		return "", fmt.Errorf("%w: envelope requires non-empty id", ErrInvalidItem)
	}
	if !ValidType(item.Type) {
		return "", fmt.Errorf("%w: envelope requires valid type, got %q", ErrInvalidItem, item.Type)
	}
	if strings.TrimSpace(item.Summary) == "" {
		return "", fmt.Errorf("%w: envelope requires non-empty summary", ErrInvalidItem)
	}

	data := buildEnvelopeTemplateData(item, scopeLocked)
	body, err := r.renderWithFallback("envelope", string(item.Type), r.defaultEnvelope, data)
	if err != nil {
		return "", err
	}

	return wrapEnvelopeMarkers(item, body), nil
}

func (r *templateRenderer) RenderBoardEntry(entry BoardEntry) (string, error) {
	data := buildBoardTemplateData(entry)
	body, err := r.renderWithFallback("board", string(entry.Ticket.Type), r.defaultBoard, data)
	if err != nil {
		return "", err
	}

	trimmed := strings.TrimRight(body, "\n")
	if !strings.HasPrefix(trimmed, "\n") {
		trimmed = "\n" + trimmed
	}
	return trimmed + "\n", nil
}

func (r *templateRenderer) Validate() []TemplateIssue {
	var issues []TemplateIssue
	envDummy := buildEnvelopeTemplateData(dummyHandoffItem(), true)
	boardDummy := buildBoardTemplateData(BoardEntry{
		Ticket:     dummyHandoffItem(),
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
			fullPath := filepath.Join(dir, name)
			raw, readErr := os.ReadFile(fullPath)
			if readErr != nil {
				issues = append(issues, TemplateIssue{
					Path:    fullPath,
					Message: fmt.Sprintf("read error: %v", readErr),
				})
				continue
			}
			tmpl, parseErr := parseHandoffTemplate(name, string(raw))
			if parseErr != nil {
				issues = append(issues, TemplateIssue{
					Path:    fullPath,
					Message: fmt.Sprintf("parse error: %v", parseErr),
				})
				continue
			}
			var data any = envDummy
			if strings.HasPrefix(name, "board.") {
				data = boardDummy
			}
			var buf bytes.Buffer
			if execErr := tmpl.Execute(&buf, data); execErr != nil {
				issues = append(issues, TemplateIssue{
					Path:    fullPath,
					Message: fmt.Sprintf("execute error: %v", execErr),
				})
			}
		}
	}
	return issues
}

func (r *templateRenderer) renderWithFallback(kind, handoffType string, fallback *template.Template, data any) (string, error) {
	if tmplPath := r.findTemplatePath(kind, handoffType); tmplPath != "" {
		if raw, err := os.ReadFile(tmplPath); err == nil {
			if tmpl, parseErr := parseHandoffTemplate(filepath.Base(tmplPath), string(raw)); parseErr == nil {
				var buf bytes.Buffer
				if execErr := tmpl.Execute(&buf, data); execErr == nil {
					return buf.String(), nil
				} else {
					fmt.Fprintf(os.Stderr, "⚠️  [Handoff Template] execute failed (%s), falling back to built-in: %v\n", tmplPath, execErr)
				}
			} else {
				fmt.Fprintf(os.Stderr, "⚠️  [Handoff Template] parse failed (%s), falling back to built-in: %v\n", tmplPath, parseErr)
			}
		}
	}

	var buf bytes.Buffer
	if err := fallback.Execute(&buf, data); err != nil {
		return "", fmt.Errorf("execute built-in %s template: %w", kind, err)
	}
	return buf.String(), nil
}

func (r *templateRenderer) findTemplatePath(kind, handoffType string) string {
	normType := strings.ToLower(strings.TrimSpace(handoffType))
	candidates := make([]string, 0, 2)
	if normType != "" && ValidSafeID(normType) {
		candidates = append(candidates, fmt.Sprintf("%s.%s.md.tmpl", kind, normType))
	}
	candidates = append(candidates, fmt.Sprintf("%s.default.md.tmpl", kind))

	for _, dir := range r.searchDirs {
		for _, name := range candidates {
			p := filepath.Join(dir, name)
			if info, err := os.Stat(p); err == nil && !info.IsDir() {
				return p
			}
		}
	}
	return ""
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
	}
}

func buildEnvelopeTemplateData(item HandoffItem, scopeLocked bool) EnvelopeTemplateData {
	var detailLines []string
	if item.Details != nil {
		detailLines = renderDetailsLines(item.Details)
	}
	boardRef := ""
	if bp := strings.TrimSpace(item.BoardPath); bp != "" {
		if strings.HasPrefix(bp, "@") {
			boardRef = bp
		} else {
			boardRef = "@" + bp
		}
	}
	return EnvelopeTemplateData{
		Item:        item,
		ScopeLocked: scopeLocked,
		FromLabel:   formatNodeLabel(item.From),
		ToLabel:     formatNodeLabel(item.To),
		BoardRef:    boardRef,
		DetailLines: detailLines,
	}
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
		RejectReason: "none",
		CreatedAt:    now,
		UpdatedAt:    now,
	}
}
