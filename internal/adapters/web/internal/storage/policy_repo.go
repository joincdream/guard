package storage

import (
	"guard/internal/adapters/web/contract"
	"guard/internal/adapters/web/contract/schema"
	"guard/internal/hub/policy"
)

type policyRepo struct{}

var _ contract.PolicyRepo = (*policyRepo)(nil)

// NewPolicyRepo creates a contract.PolicyRepo backed by policy.LoadDetailed.
func NewPolicyRepo() contract.PolicyRepo {
	return &policyRepo{}
}

func (r *policyRepo) LoadForWorkspace(workspaceRoot string) contract.PolicySnapshot {
	res := policy.LoadDetailed(workspaceRoot)
	rules := make([]schema.PolicyRuleView, 0)
	if res.Policy != nil {
		rules = make([]schema.PolicyRuleView, 0, len(res.Policy.Rules))
		for _, rule := range res.Policy.Rules {
			rules = append(rules, schema.PolicyRuleView{
				Name:            rule.Name,
				Mode:            rule.Mode,
				Type:            rule.Type,
				Patterns:        cloneStrings(rule.Patterns),
				ExcludePatterns: cloneStrings(rule.ExcludePatterns),
				Message:         rule.Message,
			})
		}
	}
	return contract.PolicySnapshot{
		Source:   res.Source,
		Warnings: cloneStrings(res.Warnings),
		Rules:    rules,
	}
}
