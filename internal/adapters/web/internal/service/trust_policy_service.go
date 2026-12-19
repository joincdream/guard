package service

import (
	"context"
	"fmt"
	"time"

	"guard/internal/adapters/web/contract"
	"guard/internal/adapters/web/contract/schema"
)

type trustPolicyService struct {
	repo   contract.TrustPolicyRepo
	events contract.EventBroker
}

var _ contract.TrustPolicyService = (*trustPolicyService)(nil)

// NewTrustPolicyService creates a contract.TrustPolicyService managing dynamic HITL/HOTL overrides.
func NewTrustPolicyService(repo contract.TrustPolicyRepo, events contract.EventBroker) contract.TrustPolicyService {
	return &trustPolicyService{
		repo:   repo,
		events: events,
	}
}

func (s *trustPolicyService) GetTrustPolicy(ctx context.Context) (schema.TrustPolicyResponse, error) {
	if s.repo == nil {
		return schema.TrustPolicyResponse{}, fmt.Errorf("%w: trust policy repository is nil", contract.ErrInvalidInput)
	}
	return s.repo.Get(ctx)
}

func (s *trustPolicyService) UpdateTrustPolicy(ctx context.Context, req schema.UpdateTrustPolicyRequest) (schema.TrustPolicyResponse, error) {
	if s.repo == nil {
		return schema.TrustPolicyResponse{}, fmt.Errorf("%w: trust policy repository is nil", contract.ErrInvalidInput)
	}
	if err := req.Validate(); err != nil {
		return schema.TrustPolicyResponse{}, fmt.Errorf("%w: %v", contract.ErrInvalidInput, err)
	}

	resp, err := s.repo.Update(ctx, req, defaultWebActor)
	if err != nil {
		return schema.TrustPolicyResponse{}, err
	}

	if s.events != nil {
		s.events.Notify()
		modeLabel := "HOTL 규칙 활성"
		if resp.StrictHITL {
			modeLabel = "Strict HITL (전체 수동 승인)"
		} else if len(resp.Effective.AutoApproveRules) == 0 && resp.Effective.DefaultApproval != "auto" {
			modeLabel = "수동 승인"
		}
		s.events.PublishSystemLog(schema.SystemLogEventData{
			Level:     schema.SystemLogInfo,
			Category:  schema.SystemLogCategorySystem,
			Title:     "핸드오프 자동 승인 정책 변경",
			Detail:    fmt.Sprintf("현재 모드: %s (규칙 %d건, MaxAutoHops=%d)", modeLabel, len(resp.Effective.AutoApproveRules), resp.Effective.MaxAutoHops),
			RequestID: contract.RequestIDFromContext(ctx),
			Meta: map[string]any{
				"strict_hitl": resp.StrictHITL,
				"rule_count":  len(resp.Effective.AutoApproveRules),
				"max_hops":    resp.Effective.MaxAutoHops,
			},
			Timestamp: time.Now(),
		})
	}
	return resp, nil
}

func (s *trustPolicyService) ResetTrustPolicyOverride(ctx context.Context) (schema.TrustPolicyResponse, error) {
	if s.repo == nil {
		return schema.TrustPolicyResponse{}, fmt.Errorf("%w: trust policy repository is nil", contract.ErrInvalidInput)
	}
	resp, err := s.repo.ResetOverride(ctx)
	if err != nil {
		return schema.TrustPolicyResponse{}, err
	}
	if s.events != nil {
		s.events.Notify()
		s.events.PublishSystemLog(schema.SystemLogEventData{
			Level:     schema.SystemLogInfo,
			Category:  schema.SystemLogCategorySystem,
			Title:     "핸드오프 자동 승인 오버라이드 초기화",
			Detail:    "guard-policy.yaml 기본값으로 복원되었습니다.",
			RequestID: contract.RequestIDFromContext(ctx),
			Timestamp: time.Now(),
		})
	}
	return resp, nil
}
