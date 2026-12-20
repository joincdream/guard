package service

import (
	"context"
	"fmt"
	"strings"
	"time"

	"guard/internal/adapters/web/contract"
	"guard/internal/adapters/web/contract/schema"
)

type semanticsService struct {
	repo   contract.SemanticsRepo
	events contract.EventBroker
}

var _ contract.SemanticsService = (*semanticsService)(nil)

// NewSemanticsService creates a contract.SemanticsService managing Mode Semantic Layer policies,
// presets, YAML sync, prompt previews, revisions, and rollback.
func NewSemanticsService(repo contract.SemanticsRepo, events contract.EventBroker) contract.SemanticsService {
	return &semanticsService{
		repo:   repo,
		events: events,
	}
}

func (s *semanticsService) GetSemantics(ctx context.Context) (schema.ModeSemanticsResponse, error) {
	if s.repo == nil {
		return schema.ModeSemanticsResponse{}, fmt.Errorf("%w: semantics repository is nil", contract.ErrInvalidInput)
	}
	return s.repo.Get(ctx)
}

func (s *semanticsService) UpdateSemantics(ctx context.Context, req schema.UpdateModeSemanticsRequest) (schema.ModeSemanticsResponse, error) {
	if s.repo == nil {
		return schema.ModeSemanticsResponse{}, fmt.Errorf("%w: semantics repository is nil", contract.ErrInvalidInput)
	}
	if err := req.Validate(); err != nil {
		return schema.ModeSemanticsResponse{}, fmt.Errorf("%w: %v", contract.ErrInvalidInput, err)
	}
	resp, err := s.repo.Save(ctx, req, defaultWebActor)
	if err != nil {
		return schema.ModeSemanticsResponse{}, err
	}
	s.publishChange(ctx, "모드 시맨틱 레이어 저장", fmt.Sprintf("버전 v%d (preset=%s, 모드 %d개, 충돌 %d건)",
		resp.Version, resp.PresetID, len(resp.Effective.Modes), len(resp.WorkflowConflicts)), resp)
	return resp, nil
}

func (s *semanticsService) ApplyPreset(ctx context.Context, req schema.ApplyModeSemanticsPresetRequest) (schema.ModeSemanticsResponse, error) {
	if s.repo == nil {
		return schema.ModeSemanticsResponse{}, fmt.Errorf("%w: semantics repository is nil", contract.ErrInvalidInput)
	}
	if err := req.Validate(); err != nil {
		return schema.ModeSemanticsResponse{}, fmt.Errorf("%w: %v", contract.ErrInvalidInput, err)
	}
	resp, err := s.repo.ApplyPreset(ctx, req, defaultWebActor)
	if err != nil {
		return schema.ModeSemanticsResponse{}, err
	}
	s.publishChange(ctx, "모드 시맨틱 프리셋 적용", fmt.Sprintf("프리셋 '%s' 적용 완료 (v%d)", resp.PresetID, resp.Version), resp)
	return resp, nil
}

func (s *semanticsService) ResetToYAML(ctx context.Context) (schema.ModeSemanticsResponse, error) {
	if s.repo == nil {
		return schema.ModeSemanticsResponse{}, fmt.Errorf("%w: semantics repository is nil", contract.ErrInvalidInput)
	}
	resp, err := s.repo.ResetToYAML(ctx)
	if err != nil {
		return schema.ModeSemanticsResponse{}, err
	}
	s.publishChange(ctx, "모드 시맨틱 YAML 기본값 복원", fmt.Sprintf("DB 활성 설정을 해제했습니다 (source=%s).", resp.Source), resp)
	return resp, nil
}

func (s *semanticsService) ImportFromYAML(ctx context.Context, req schema.ImportModeSemanticsYAMLRequest) (schema.ModeSemanticsResponse, error) {
	if s.repo == nil {
		return schema.ModeSemanticsResponse{}, fmt.Errorf("%w: semantics repository is nil", contract.ErrInvalidInput)
	}
	if err := req.Validate(); err != nil {
		return schema.ModeSemanticsResponse{}, fmt.Errorf("%w: %v", contract.ErrInvalidInput, err)
	}
	resp, err := s.repo.ImportFromYAML(ctx, req, defaultWebActor)
	if err != nil {
		return schema.ModeSemanticsResponse{}, err
	}
	s.publishChange(ctx, "모드 시맨틱 YAML 불러오기", fmt.Sprintf("guard-policy.yaml 기준선을 DB v%d로 가져왔습니다.", resp.Version), resp)
	return resp, nil
}

func (s *semanticsService) ExportYAML(ctx context.Context) (schema.ModeSemanticsExportResponse, error) {
	if s.repo == nil {
		return schema.ModeSemanticsExportResponse{}, fmt.Errorf("%w: semantics repository is nil", contract.ErrInvalidInput)
	}
	return s.repo.ExportYAML(ctx)
}

func (s *semanticsService) Preview(ctx context.Context, mode string) (schema.ModeSemanticsPreviewResponse, error) {
	if s.repo == nil {
		return schema.ModeSemanticsPreviewResponse{}, fmt.Errorf("%w: semantics repository is nil", contract.ErrInvalidInput)
	}
	trimmed := strings.TrimSpace(mode)
	if trimmed == "" {
		return schema.ModeSemanticsPreviewResponse{}, fmt.Errorf("%w: mode is required", contract.ErrInvalidInput)
	}
	return s.repo.Preview(ctx, trimmed)
}

func (s *semanticsService) ListRevisions(ctx context.Context, limit int) (schema.ModeSemanticsRevisionsResponse, error) {
	if s.repo == nil {
		return schema.ModeSemanticsRevisionsResponse{}, fmt.Errorf("%w: semantics repository is nil", contract.ErrInvalidInput)
	}
	return s.repo.ListRevisions(ctx, limit)
}

func (s *semanticsService) Rollback(ctx context.Context, req schema.RollbackModeSemanticsRequest) (schema.ModeSemanticsResponse, error) {
	if s.repo == nil {
		return schema.ModeSemanticsResponse{}, fmt.Errorf("%w: semantics repository is nil", contract.ErrInvalidInput)
	}
	if err := req.Validate(); err != nil {
		return schema.ModeSemanticsResponse{}, fmt.Errorf("%w: %v", contract.ErrInvalidInput, err)
	}
	resp, err := s.repo.Rollback(ctx, req, defaultWebActor)
	if err != nil {
		return schema.ModeSemanticsResponse{}, err
	}
	s.publishChange(ctx, "모드 시맨틱 롤백 완료", fmt.Sprintf("v%d로 롤백하여 새 버전 v%d가 활성화되었습니다.", req.Version, resp.Version), resp)
	return resp, nil
}

func (s *semanticsService) publishChange(ctx context.Context, title, detail string, resp schema.ModeSemanticsResponse) {
	if s.events == nil {
		return
	}
	s.events.Notify()
	s.events.PublishSystemLog(schema.SystemLogEventData{
		Level:     schema.SystemLogInfo,
		Category:  schema.SystemLogCategorySystem,
		Title:     title,
		Detail:    detail,
		RequestID: contract.RequestIDFromContext(ctx),
		Meta: map[string]any{
			"source":     resp.Source,
			"version":    resp.Version,
			"preset_id":  resp.PresetID,
			"yaml_drift": resp.YAMLDrift,
			"conflicts":  len(resp.WorkflowConflicts),
		},
		Timestamp: time.Now(),
	})
}
