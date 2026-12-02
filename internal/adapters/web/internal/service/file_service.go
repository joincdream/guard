package service

import (
	"context"
	"fmt"
	"strings"

	"guard/internal/adapters/web/contract"
	"guard/internal/adapters/web/contract/schema"
)

type fileService struct {
	files contract.FileReader
}

var _ contract.FileService = (*fileService)(nil)

// NewFileService creates a contract.FileService delegating workspace-confined reads to contract.FileReader.
func NewFileService(files contract.FileReader) contract.FileService {
	return &fileService{files: files}
}

func (s *fileService) ReadFile(ctx context.Context, relPath string) (schema.FileContentResponse, error) {
	if s.files == nil {
		return schema.FileContentResponse{}, fmt.Errorf("%w: file reader is nil", contract.ErrInvalidInput)
	}
	trimmed := strings.TrimSpace(relPath)
	if trimmed == "" {
		return schema.FileContentResponse{}, fmt.Errorf("%w: path is required", contract.ErrInvalidInput)
	}
	return s.files.ReadWorkspaceFile(ctx, trimmed)
}
