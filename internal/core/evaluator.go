package core

import (
	"fmt"
	"strings"
)

const (
	ModeDev  = "DEV"
	ModeTest = "TEST"
	ModePlan = "PLAN"
	ModeAll  = "ALL"
	ModeQA   = "QA"
)

const (
	RuleTypeRead    = "read"
	RuleTypeWrite   = "write"
	RuleTypeCommand = "command"
	RuleTypeExec    = "exec"
)

// NormalizeMode trims whitespace and converts a guardrail mode string to uppercase.
func NormalizeMode(mode string) string {
	return strings.ToUpper(strings.TrimSpace(mode))
}

// IsBypassMode reports whether the given mode disables all guardrail checks.
func IsBypassMode(mode string) bool {
	m := NormalizeMode(mode)
	return m == ModeAll || m == ModeQA
}

// ExtractModes returns the unique, normalized mode names defined in policy rules
// plus the built-in bypass mode (ALL), preserving first-seen order.
func ExtractModes(policy *Policy) []string {
	var modes []string
	seen := make(map[string]bool)
	add := func(m string) {
		norm := NormalizeMode(m)
		if norm == "" || seen[norm] {
			return
		}
		seen[norm] = true
		modes = append(modes, norm)
	}

	if policy != nil {
		for _, r := range policy.Rules {
			add(r.Mode)
		}
	}
	add(ModeAll)
	return modes
}

// HasMode reports whether mode is defined in policy rules or is a bypass mode (ALL/QA).
func HasMode(policy *Policy, mode string) bool {
	m := NormalizeMode(mode)
	if m == "" {
		return false
	}
	if IsBypassMode(m) {
		return true
	}
	if policy == nil {
		return false
	}
	for _, r := range policy.Rules {
		if NormalizeMode(r.Mode) == m {
			return true
		}
	}
	return false
}

// Rule defines a single guardrail policy rule.
type Rule struct {
	Name            string   `yaml:"name"`
	Mode            string   `yaml:"mode"` // DEV, PLAN, TEST, or empty for all modes
	Type            string   `yaml:"type"` // read, write, command (or exec)
	Patterns        []string `yaml:"patterns"`
	ExcludePatterns []string `yaml:"exclude_patterns"`
	Message         string   `yaml:"message"`
}

// HandoffAutoApproveRule defines an opt-in auto-approval match rule in guard-policy.yaml.
type HandoffAutoApproveRule struct {
	From string `yaml:"from,omitempty"`
	To   string `yaml:"to,omitempty"`
	Type string `yaml:"type,omitempty"`
}

// HandoffPolicy defines optional handoff trust settings in guard-policy.yaml.
type HandoffPolicy struct {
	DefaultApproval          string                   `yaml:"default_approval,omitempty"`
	AutoApproveRules         []HandoffAutoApproveRule `yaml:"auto_approve_rules,omitempty"`
	RequireManualIfScopeLock *bool                    `yaml:"require_manual_if_scope_lock,omitempty"`
	MaxAutoHops              int                      `yaml:"max_auto_hops,omitempty"`
}

// Policy defines the root policy ruleset.
type Policy struct {
	Version string              `yaml:"version"`
	Groups  map[string][]string `yaml:"groups,omitempty"`
	Rules   []Rule              `yaml:"rules"`
	Handoff HandoffPolicy       `yaml:"handoff,omitempty"`
}

// EvalRequest encapsulates all inputs required to evaluate a single tool invocation.
type EvalRequest struct {
	Mode              string
	ToolName          string
	TargetPath        string
	CommandLine       string
	AllowedWritePaths []string
	PathNormalizer    PathNormalizer // Optional: nil이면 기존 순수 문자열 normalizePath 동작 유지
}

// Decision represents the outcome of evaluating a tool invocation against a Policy.
type Decision struct {
	Allowed  bool
	RuleName string
	Reason   string
}

// Evaluate checks a tool invocation against the given mode and policy.
// It is a compatibility wrapper around EvaluateRequest.
func Evaluate(mode string, policy *Policy, toolName string, targetPath string, cmdLine string) Decision {
	return EvaluateRequest(policy, EvalRequest{
		Mode:        mode,
		ToolName:    toolName,
		TargetPath:  targetPath,
		CommandLine: cmdLine,
	})
}

// EvaluateRequest checks a tool invocation request against the given policy.
// It is a pure domain function with no filesystem or UI dependencies.
func EvaluateRequest(policy *Policy, req EvalRequest) Decision {
	// Trust boundary check: block agent self-approval commands regardless of mode or policy.
	if strings.TrimSpace(req.CommandLine) != "" {
		if ruleName, reason := evaluateProtectedGuardCommand(req.CommandLine); reason != "" {
			return Decision{
				Allowed:  false,
				RuleName: ruleName,
				Reason:   reason,
			}
		}
	}

	// Scope Lock check: enforced consistently across all modes (including ALL/QA) for file write tools.
	if dec, denied := evaluateScopeLock(req); denied {
		return dec
	}

	normalizedMode := NormalizeMode(req.Mode)

	// Mode ALL or QA bypasses all checks.
	if IsBypassMode(normalizedMode) {
		return Decision{Allowed: true}
	}

	if policy == nil || len(policy.Rules) == 0 {
		return Decision{Allowed: true}
	}

	// Check 1: Tool-level file path inspection.
	switch req.ToolName {
	case "read_file":
		if ruleName, reason := evaluatePathRules(policy, normalizedMode, "read", req.TargetPath, req.PathNormalizer); reason != "" {
			return Decision{
				Allowed:  false,
				RuleName: ruleName,
				Reason:   reason,
			}
		}
	case "write_file", "edit_file":
		if ruleName, reason := evaluatePathRules(policy, normalizedMode, "write", req.TargetPath, req.PathNormalizer); reason != "" {
			return Decision{
				Allowed:  false,
				RuleName: ruleName,
				Reason:   reason,
			}
		}
	}

	// Check 2: Shell command-line inspection.
	if strings.TrimSpace(req.CommandLine) != "" {
		if ruleName, reason := evaluateCommandRules(policy, normalizedMode, req.CommandLine, req.PathNormalizer); reason != "" {
			return Decision{
				Allowed:  false,
				RuleName: ruleName,
				Reason:   reason,
			}
		}
	}

	return Decision{Allowed: true}
}

func evaluateScopeLock(req EvalRequest) (Decision, bool) {
	if len(req.AllowedWritePaths) == 0 || strings.TrimSpace(req.TargetPath) == "" {
		return Decision{}, false
	}
	if req.ToolName != "write_file" && req.ToolName != "edit_file" {
		return Decision{}, false
	}

	allowed := make([]string, 0, len(req.AllowedWritePaths))
	for _, p := range req.AllowedWritePaths {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			allowed = append(allowed, trimmed)
		}
	}
	if len(allowed) == 0 {
		return Decision{}, false
	}

	effectiveTarget := req.TargetPath
	if req.PathNormalizer != nil {
		if normalized := strings.TrimSpace(req.PathNormalizer.Normalize(req.TargetPath).MatchTarget()); normalized != "" {
			effectiveTarget = normalized
		}
	}

	for _, pattern := range allowed {
		if MatchPattern(effectiveTarget, pattern) {
			return Decision{}, false
		}
	}

	return Decision{
		Allowed:  false,
		RuleName: "session-scope-lock",
		Reason: fmt.Sprintf(
			"[SCOPE LOCK] '%s' 경로는 현재 세션의 허용 쓰기 범위(%s) 밖입니다. 허용된 범위 내 파일만 수정하거나 운영자에게 Scope Lock 조정을 요청하세요.",
			effectiveTarget,
			strings.Join(allowed, ", "),
		),
	}, true
}
