// Package storage implements read/write adapters over internal/hub domains,
// workspace-confined file reading, and git diff inspection for guard-web.
package storage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"guard/internal/adapters/web/contract"
	"guard/internal/adapters/web/contract/schema"
)

const maxWorkspaceFileBytes int64 = 1 << 20 // 1 MiB

type fileReader struct {
	workspaceRoot string
	maxBytes      int64
}

var _ contract.FileReader = (*fileReader)(nil)

// NewFileReader creates a workspace-confined, read-only contract.FileReader.
func NewFileReader(workspaceRoot string) contract.FileReader {
	return &fileReader{
		workspaceRoot: workspaceRoot,
		maxBytes:      maxWorkspaceFileBytes,
	}
}

func (r *fileReader) ReadWorkspaceFile(ctx context.Context, relPath string) (resp schema.FileContentResponse, err error) {
	if ctx != nil {
		if err = ctx.Err(); err != nil {
			return schema.FileContentResponse{}, err
		}
	}

	targetReal, rel, err := r.resolveWorkspacePath(relPath)
	if err != nil {
		return schema.FileContentResponse{}, err
	}

	info, err := os.Stat(targetReal)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return schema.FileContentResponse{}, fmt.Errorf("%w: %s", contract.ErrNotFound, relPath)
		}
		return schema.FileContentResponse{}, err
	}
	if !info.Mode().IsRegular() {
		return schema.FileContentResponse{}, fmt.Errorf("%w: %s is not a regular file", contract.ErrInvalidInput, relPath)
	}
	if info.Size() > r.maxBytes {
		return schema.FileContentResponse{}, fmt.Errorf("%w: %s (%d bytes)", contract.ErrFileTooLarge, relPath, info.Size())
	}

	// #nosec G304 -- targetReal is canonicalized via EvalSymlinks and verified within rootReal via filepath.Rel.
	f, err := os.Open(targetReal)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return schema.FileContentResponse{}, fmt.Errorf("%w: %s", contract.ErrNotFound, relPath)
		}
		return schema.FileContentResponse{}, err
	}
	defer func() {
		if cerr := f.Close(); cerr != nil && err == nil {
			err = cerr
		}
	}()

	data, err := io.ReadAll(io.LimitReader(f, r.maxBytes+1))
	if err != nil {
		return schema.FileContentResponse{}, err
	}
	if int64(len(data)) > r.maxBytes {
		return schema.FileContentResponse{}, fmt.Errorf("%w: %s exceeds %d bytes", contract.ErrFileTooLarge, relPath, r.maxBytes)
	}

	return schema.FileContentResponse{
		Path:        filepath.ToSlash(rel),
		SizeBytes:   int64(len(data)),
		ContentType: detectContentType(targetReal, data),
		Content:     string(data),
	}, nil
}

func (r *fileReader) resolveWorkspacePath(relPath string) (string, string, error) {
	if strings.TrimSpace(r.workspaceRoot) == "" {
		return "", "", fmt.Errorf("%w: workspace root is empty", contract.ErrInvalidInput)
	}

	raw := strings.TrimSpace(relPath)
	if raw == "" || strings.ContainsRune(raw, '\x00') {
		return "", "", fmt.Errorf("%w: path is required", contract.ErrInvalidInput)
	}
	if filepath.IsAbs(raw) {
		return "", "", fmt.Errorf("%w: %s", contract.ErrPathOutsideWorkspace, relPath)
	}

	cleaned := filepath.Clean(raw)
	if cleaned == "." || cleaned == "" {
		return "", "", fmt.Errorf("%w: path must reference a file", contract.ErrInvalidInput)
	}
	if isOutsideRel(cleaned) {
		return "", "", fmt.Errorf("%w: %s", contract.ErrPathOutsideWorkspace, relPath)
	}

	rootReal, err := canonicalPath(r.workspaceRoot)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", "", fmt.Errorf("%w: workspace root does not exist", contract.ErrNotFound)
		}
		return "", "", err
	}

	targetReal, err := canonicalPath(filepath.Join(rootReal, cleaned))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", "", fmt.Errorf("%w: %s", contract.ErrNotFound, relPath)
		}
		return "", "", err
	}

	rel, err := filepath.Rel(rootReal, targetReal)
	if err != nil || isOutsideRel(rel) {
		return "", "", fmt.Errorf("%w: %s", contract.ErrPathOutsideWorkspace, relPath)
	}
	return targetReal, rel, nil
}

func canonicalPath(p string) (string, error) {
	resolved, err := filepath.EvalSymlinks(p)
	if err != nil {
		return "", err
	}
	return filepath.Abs(resolved)
}

func isOutsideRel(rel string) bool {
	if filepath.IsAbs(rel) || rel == ".." {
		return true
	}
	return strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func detectContentType(path string, data []byte) string {
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".md", ".markdown":
		return "text/markdown"
	case ".json":
		return "application/json"
	case ".yaml", ".yml":
		return "application/yaml"
	case ".go", ".txt", ".sh", ".toml", ".ini", ".env", ".log":
		return "text/plain"
	}
	if ext != "" {
		if mt := mime.TypeByExtension(ext); mt != "" {
			if idx := strings.Index(mt, ";"); idx > 0 {
				return strings.TrimSpace(mt[:idx])
			}
			return mt
		}
	}
	if utf8.Valid(data) {
		return "text/plain"
	}
	return "application/octet-stream"
}
