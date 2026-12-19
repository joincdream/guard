package service

import (
	"context"
	"fmt"
	"time"

	"guard/internal/adapters/web/contract"
	"guard/internal/adapters/web/contract/schema"
)

type workflowService struct {
	repo   contract.WorkflowRepo
	events contract.EventBroker
}

var _ contract.WorkflowService = (*workflowService)(nil)

// NewWorkflowService creates a contract.WorkflowService managing Workflow Guard policies,
// presets, simulation, revisions, rollback, and audit logs.
func NewWorkflowService(repo contract.WorkflowRepo, events contract.EventBroker) contract.WorkflowService {
	return &workflowService{
		repo:   repo,
		events: events,
	}
}

func (s *workflowService) GetWorkflow(ctx context.Context) (schema.WorkflowPolicyResponse, error) {
	if s.repo == nil {
		return schema.WorkflowPolicyResponse{}, fmt.Errorf("%w: workflow repository is nil", contract.ErrInvalidInput)
	}
	return s.repo.Get(ctx)
}

func (s *workflowService) UpdateWorkflow(ctx context.Context, req schema.UpdateWorkflowPolicyRequest) (schema.WorkflowPolicyResponse, error) {
	if s.repo == nil {
		return schema.WorkflowPolicyResponse{}, fmt.Errorf("%w: workflow repository is nil", contract.ErrInvalidInput)
	}
	if err := req.Validate(); err != nil {
		return schema.WorkflowPolicyResponse{}, fmt.Errorf("%w: %v", contract.ErrInvalidInput, err)
	}
	resp, err := s.repo.Save(ctx, req, defaultWebActor)
	if err != nil {
		return schema.WorkflowPolicyResponse{}, err
	}
	s.publishChange(ctx, "워크플로우 가드 정책 저장", fmt.Sprintf("버전 v%d (preset=%s, 전이 규칙 %d개, 관문 %d개)",
		resp.Version, resp.PresetID, len(resp.Effective.AllowedTransitions), len(resp.Effective.FinalReport.RequiredGates)), resp)
	return resp, nil
}

func (s *workflowService) ApplyPreset(ctx context.Context, req schema.ApplyWorkflowPresetRequest) (schema.WorkflowPolicyResponse, error) {
	if s.repo == nil {
		return schema.WorkflowPolicyResponse{}, fmt.Errorf("%w: workflow repository is nil", contract.ErrInvalidInput)
	}
	if err := req.Validate(); err != nil {
		return schema.WorkflowPolicyResponse{}, fmt.Errorf("%w: %v", contract.ErrInvalidInput, err)
	}
	resp, err := s.repo.ApplyPreset(ctx, req, defaultWebActor)
	if err != nil {
		return schema.WorkflowPolicyResponse{}, err
	}
	s.publishChange(ctx, "워크플로우 가드 프리셋 적용", fmt.Sprintf("프리셋 '%s' 적용 완료 (v%d)", resp.PresetID, resp.Version), resp)
	return resp, nil
}

func (s *workflowService) ResetToYAML(ctx context.Context) (schema.WorkflowPolicyResponse, error) {
	if s.repo == nil {
		return schema.WorkflowPolicyResponse{}, fmt.Errorf("%w: workflow repository is nil", contract.ErrInvalidInput)
	}
	resp, err := s.repo.ResetToYAML(ctx)
	if err != nil {
		return schema.WorkflowPolicyResponse{}, err
	}
	s.publishChange(ctx, "워크플로우 가드 YAML 기본값 복원", fmt.Sprintf("DB 활성 설정을 해제했습니다 (source=%s).", resp.Source), resp)
	return resp, nil
}

func (s *workflowService) ImportFromYAML(ctx context.Context, req schema.ImportWorkflowYAMLRequest) (schema.WorkflowPolicyResponse, error) {
	if s.repo == nil {
		return schema.WorkflowPolicyResponse{}, fmt.Errorf("%w: workflow repository is nil", contract.ErrInvalidInput)
	}
	if err := req.Validate(); err != nil {
		return schema.WorkflowPolicyResponse{}, fmt.Errorf("%w: %v", contract.ErrInvalidInput, err)
	}
	resp, err := s.repo.ImportFromYAML(ctx, req, defaultWebActor)
	if err != nil {
		return schema.WorkflowPolicyResponse{}, err
	}
	s.publishChange(ctx, "워크플로우 가드 YAML 불러오기", fmt.Sprintf("guard-policy.yaml 기준선을 DB v%d로 가져왔습니다.", resp.Version), resp)
	return resp, nil
}

func (s *workflowService) ExportYAML(ctx context.Context) (schema.WorkflowExportResponse, error) {
	if s.repo == nil {
		return schema.WorkflowExportResponse{}, fmt.Errorf("%w: workflow repository is nil", contract.ErrInvalidInput)
	}
	return s.repo.ExportYAML(ctx)
}

func (s *workflowService) Simulate(ctx context.Context, req schema.WorkflowSimulateRequest) (schema.WorkflowSimulateResponse, error) {
	if s.repo == nil {
		return schema.WorkflowSimulateResponse{}, fmt.Errorf("%w: workflow repository is nil", contract.ErrInvalidInput)
	}
	if err := req.Validate(); err != nil {
		return schema.WorkflowSimulateResponse{}, fmt.Errorf("%w: %v", contract.ErrInvalidInput, err)
	}
	return s.repo.Simulate(ctx, req)
}

func (s *workflowService) ListRevisions(ctx context.Context, limit int) (schema.WorkflowRevisionsResponse, error) {
	if s.repo == nil {
		return schema.WorkflowRevisionsResponse{}, fmt.Errorf("%w: workflow repository is nil", contract.ErrInvalidInput)
	}
	return s.repo.ListRevisions(ctx, limit)
}

func (s *workflowService) Rollback(ctx context.Context, req schema.RollbackWorkflowRequest) (schema.WorkflowPolicyResponse, error) {
	if s.repo == nil {
		return schema.WorkflowPolicyResponse{}, fmt.Errorf("%w: workflow repository is nil", contract.ErrInvalidInput)
	}
	if err := req.Validate(); err != nil {
		return schema.WorkflowPolicyResponse{}, fmt.Errorf("%w: %v", contract.ErrInvalidInput, err)
	}
	resp, err := s.repo.Rollback(ctx, req, defaultWebActor)
	if err != nil {
		return schema.WorkflowPolicyResponse{}, err
	}
	s.publishChange(ctx, "워크플로우 가드 롤백 완료", fmt.Sprintf("v%d로 롤백하여 새 버전 v%d가 활성화되었습니다.", req.Version, resp.Version), resp)
	return resp, nil
}

func (s *workflowService) ListAudits(ctx context.Context, decision string, limit int) (schema.WorkflowAuditsResponse, error) {
	if s.repo == nil {
		return schema.WorkflowAuditsResponse{}, fmt.Errorf("%w: workflow repository is nil", contract.ErrInvalidInput)
	}
	return s.repo.ListAudits(ctx, decision, limit)
}

func (s *workflowService) publishChange(ctx context.Context, title, detail string, resp schema.WorkflowPolicyResponse) {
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
		},
		Timestamp: time.Now(),
	})
}
