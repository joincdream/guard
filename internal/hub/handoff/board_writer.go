package handoff

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type markdownBoardWriter struct {
	boardDir string
	renderer TemplateRenderer
}

var _ BoardWriter = (*markdownBoardWriter)(nil)

// NewMarkdownBoardWriter creates an append-only Markdown shared work-log board writer under boardDir
// using the built-in default TemplateRenderer.
func NewMarkdownBoardWriter(boardDir string) (BoardWriter, error) {
	return NewMarkdownBoardWriterWithRenderer(boardDir, nil)
}

// NewMarkdownBoardWriterWithRenderer creates an append-only Markdown shared work-log board writer
// using the provided TemplateRenderer (falling back to the built-in default when renderer is nil).
func NewMarkdownBoardWriterWithRenderer(boardDir string, renderer TemplateRenderer) (BoardWriter, error) {
	trimmed := strings.TrimSpace(boardDir)
	if trimmed == "" {
		return nil, fmt.Errorf("%w: boardDir is required", ErrInvalidItem)
	}
	if renderer == nil {
		var err error
		renderer, err = getDefaultTemplateRenderer()
		if err != nil {
			return nil, err
		}
	}
	return &markdownBoardWriter{
		boardDir: trimmed,
		renderer: renderer,
	}, nil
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

	renderedEntry, err := w.renderer.RenderBoardEntry(entry)
	if err != nil {
		return "", fmt.Errorf("%w: render board entry: %v", ErrBoardWriteFailed, err)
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
		b.WriteString(renderedEntry)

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

func (w *markdownBoardWriter) Delete(rootID string) error {
	trimmed := strings.TrimSpace(rootID)
	boardPath, err := w.BoardPath(trimmed)
	if err != nil {
		return err
	}

	lockPath := filepath.Join(w.boardDir, "."+trimmed+".md.lock")
	if _, statErr := os.Stat(w.boardDir); errors.Is(statErr, os.ErrNotExist) {
		return nil
	}
	err = withFileLock(lockPath, func() error {
		if rmErr := os.Remove(boardPath); rmErr != nil && !errors.Is(rmErr, os.ErrNotExist) {
			return fmt.Errorf("%w: delete board file: %v", ErrBoardWriteFailed, rmErr)
		}
		return nil
	})
	if err != nil {
		if !errors.Is(err, ErrBoardWriteFailed) {
			return fmt.Errorf("%w: %v", ErrBoardWriteFailed, err)
		}
		return err
	}
	_ = os.Remove(lockPath)
	return nil
}
