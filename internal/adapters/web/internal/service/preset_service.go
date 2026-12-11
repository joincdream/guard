package service

import (
	"context"
	"fmt"
	"strings"

	"guard/internal/adapters/web/contract"
	"guard/internal/adapters/web/contract/schema"
)

type presetService struct {
	presets contract.PresetRepo
}

var _ contract.PresetService = (*presetService)(nil)

// NewPresetService constructs a contract.PresetService backed by a PresetRepo.
func NewPresetService(presets contract.PresetRepo) contract.PresetService {
	return &presetService{presets: presets}
}

func (s *presetService) ListPresets(ctx context.Context) (schema.ApprovePresetListResponse, error) {
	if s.presets == nil {
		return schema.ApprovePresetListResponse{}, fmt.Errorf("%w: preset repository is nil", contract.ErrInvalidInput)
	}
	items, err := s.presets.List(ctx)
	if err != nil {
		return schema.ApprovePresetListResponse{}, err
	}
	if items == nil {
		items = []schema.ApprovePreset{}
	}
	return schema.ApprovePresetListResponse{Presets: items}, nil
}

func (s *presetService) SavePreset(ctx context.Context, req schema.SaveApprovePresetRequest) (schema.ApprovePreset, error) {
	if s.presets == nil {
		return schema.ApprovePreset{}, fmt.Errorf("%w: preset repository is nil", contract.ErrInvalidInput)
	}
	if err := req.Validate(); err != nil {
		return schema.ApprovePreset{}, fmt.Errorf("%w: %v", contract.ErrInvalidInput, err)
	}
	return s.presets.Save(ctx, req)
}

func (s *presetService) DeletePreset(ctx context.Context, id string) (schema.DeleteResponse, error) {
	if s.presets == nil {
		return schema.DeleteResponse{}, fmt.Errorf("%w: preset repository is nil", contract.ErrInvalidInput)
	}
	trimmed := strings.TrimSpace(id)
	if trimmed == "" {
		return schema.DeleteResponse{}, fmt.Errorf("%w: preset id is required", contract.ErrInvalidInput)
	}
	return s.presets.Delete(ctx, trimmed)
}
