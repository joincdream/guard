package handoff

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type markdownBoardWriter struct {
	boardDir string
}

var _ BoardWriter = (*markdownBoardWriter)(nil)

// NewMarkdownBoardWriter creates an append-only Markdown shared work-log board writer under boardDir.
func NewMarkdownBoardWriter(boardDir string) (BoardWriter, error) {
	trimmed := strings.TrimSpace(boardDir)
	if trimmed == "" {
		return nil, fmt.Errorf("%w: boardDir is required", ErrInvalidItem)
	}
	return &markdownBoardWriter{boardDir: trimmed}, nil
}

func (w *markdownBoardWriter) BoardPath(rootID string) (string, error) {
	if !ValidSafeID(rootID) {
		return "", fmt.Errorf("%w: invalid root_id %q", ErrInvalidItem, rootID)
	}
	return filepath.Join(w.boardDir, rootID+".md"), nil
}

func (w *markdownBoardWriter) Append(entry BoardEntry) (string, error) {
	rootID := strings.TrimSpace(entry.Ticket.RootID)
	if rootID == "" {
		rootID = strings.TrimSpace(entry.Ticket.ID)
	}
	boardPath, err := w.BoardPath(rootID)
	if err != nil {
		return "", err
	}

	lockPath := filepath.Join(w.boardDir, "."+rootID+".md.lock")
	err = withFileLock(lockPath, func() error {
		if err := os.MkdirAll(w.boardDir, 0o755); err != nil {
			return fmt.Errorf("%w: create board dir: %v", ErrBoardWriteFailed, err)
		}

		f, err := os.OpenFile(boardPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
		if err != nil {
			return fmt.Errorf("%w: open board file: %v", ErrBoardWriteFailed, err)
		}
		defer func() { _ = f.Close() }()

		info, err := f.Stat()
		if err != nil {
			return fmt.Errorf("%w: stat board file: %v", ErrBoardWriteFailed, err)
		}

		var b strings.Builder
		if info.Size() == 0 {
			fmt.Fprintf(&b, "# Ticket Board: %s\n", rootID)
		}
		b.WriteString(formatBoardEntry(entry))

		if _, err := f.WriteString(b.String()); err != nil {
			return fmt.Errorf("%w: write board entry: %v", ErrBoardWriteFailed, err)
		}
		if err := f.Sync(); err != nil {
			return fmt.Errorf("%w: sync board file: %v", ErrBoardWriteFailed, err)
		}
		return nil
	})
	if err != nil {
		if !errors.Is(err, ErrBoardWriteFailed) {
			return "", fmt.Errorf("%w: %v", ErrBoardWriteFailed, err)
		}
		return "", err
	}
	return boardPath, nil
}

func formatBoardEntry(entry BoardEntry) string {
	ts := entry.Timestamp
	if ts.IsZero() {
		ts = time.Now().UTC()
	}
	label := strings.TrimSpace(entry.EventLabel)
	if label == "" {
		label = strings.ToUpper(string(entry.Ticket.Type))
	}

	fromLabel := formatNodeLabel(entry.Ticket.From)
	toLabel := formatNodeLabel(entry.Ticket.To)

	var meta []string
	if entry.Ticket.ID != "" {
		meta = append(meta, fmt.Sprintf("`%s`", entry.Ticket.ID))
	}
	if entry.Ticket.ParentID != "" {
		meta = append(meta, fmt.Sprintf("parent: `%s`", entry.Ticket.ParentID))
	}
	if entry.Ticket.Resolution != nil && entry.Ticket.Resolution.Outcome != "" {
		meta = append(meta, fmt.Sprintf("outcome: `%s`", entry.Ticket.Resolution.Outcome))
	}

	var b strings.Builder
	fmt.Fprintf(&b, "\n---\n## [%s] %s | %s -> %s (%s)\n",
		ts.UTC().Format("2006-01-02 15:04"),
		label,
		fromLabel,
		toLabel,
		strings.Join(meta, ", "),
	)

	if strings.TrimSpace(entry.Ticket.Summary) != "" {
		fmt.Fprintf(&b, "- **요약**: %s\n", strings.TrimSpace(entry.Ticket.Summary))
	}
	if entry.Ticket.Details != nil {
		for _, line := range renderDetailsLines(entry.Ticket.Details) {
			b.WriteString(line)
			b.WriteString("\n")
		}
	}
	if entry.Ticket.Resolution != nil {
		if strings.TrimSpace(entry.Ticket.Resolution.Summary) != "" {
			fmt.Fprintf(&b, "- **결정/결과**: %s\n", strings.TrimSpace(entry.Ticket.Resolution.Summary))
		}
		if len(entry.Ticket.Resolution.Artifacts) > 0 {
			fmt.Fprintf(&b, "- **산출물**: %s\n", strings.Join(entry.Ticket.Resolution.Artifacts, ", "))
		}
		if strings.TrimSpace(entry.Ticket.Resolution.NextRecommendedAction) != "" {
			fmt.Fprintf(&b, "- **다음 권장 액션**: %s\n", strings.TrimSpace(entry.Ticket.Resolution.NextRecommendedAction))
		}
	}
	if len(entry.Ticket.References) > 0 {
		refs := make([]string, 0, len(entry.Ticket.References))
		for _, r := range entry.Ticket.References {
			trimmed := strings.TrimSpace(r)
			if trimmed == "" {
				continue
			}
			if !strings.HasPrefix(trimmed, "@") {
				trimmed = "@" + trimmed
			}
			refs = append(refs, "`"+trimmed+"`")
		}
		if len(refs) > 0 {
			fmt.Fprintf(&b, "- **참조**: %s\n", strings.Join(refs, ", "))
		}
	}
	if len(entry.Ticket.Targets) > 0 {
		targets := make([]string, 0, len(entry.Ticket.Targets))
		for _, t := range entry.Ticket.Targets {
			if trimmed := strings.TrimSpace(t); trimmed != "" {
				targets = append(targets, "`"+trimmed+"`")
			}
		}
		if len(targets) > 0 {
			fmt.Fprintf(&b, "- **대상**: %s\n", strings.Join(targets, ", "))
		}
	}
	if strings.TrimSpace(entry.Ticket.RejectReason) != "" {
		fmt.Fprintf(&b, "- **사유**: %s\n", strings.TrimSpace(entry.Ticket.RejectReason))
	}
	if strings.TrimSpace(entry.Note) != "" {
		fmt.Fprintf(&b, "- **메모**: %s\n", strings.TrimSpace(entry.Note))
	}
	return b.String()
}
