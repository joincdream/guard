package handoff

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"guard/internal/hub/policy"
)

const (
	trustOverrideFileName = "trust-override.json"
	trustOverrideLockName = ".trust-override.lock"
)

// TrustOverridePath returns the workspace-scoped runtime override file path
// (<workspace>/.guard/trust-override.json).
func TrustOverridePath(workspaceRoot string) (string, error) {
	ws := strings.TrimSpace(workspaceRoot)
	if ws == "" {
		return "", fmt.Errorf("%w: workspace root is required", ErrInvalidItem)
	}
	return filepath.Join(ws, ".guard", trustOverrideFileName), nil
}

func trustOverrideLockPath(workspaceRoot string) (string, error) {
	ws := strings.TrimSpace(workspaceRoot)
	if ws == "" {
		return "", fmt.Errorf("%w: workspace root is required", ErrInvalidItem)
	}
	return filepath.Join(ws, ".guard", trustOverrideLockName), nil
}

// LoadTrustOverride reads <workspace>/.guard/trust-override.json if present.
// Returns (nil, nil) when workspaceRoot is empty or the override file does not exist.
func LoadTrustOverride(workspaceRoot string) (*TrustOverride, error) {
	if strings.TrimSpace(workspaceRoot) == "" {
		return nil, nil
	}
	path, err := TrustOverridePath(workspaceRoot)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("read trust override: %w", err)
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return nil, nil
	}
	var ov TrustOverride
	if err := json.Unmarshal(data, &ov); err != nil {
		return nil, fmt.Errorf("parse trust override: %w", err)
	}
	return &ov, nil
}

// SaveTrustOverride atomically persists a workspace-scoped TrustOverride under an exclusive file lock.
func SaveTrustOverride(workspaceRoot string, ov TrustOverride) (TrustOverride, error) {
	path, err := TrustOverridePath(workspaceRoot)
	if err != nil {
		return TrustOverride{}, err
	}
	lockPath, err := trustOverrideLockPath(workspaceRoot)
	if err != nil {
		return TrustOverride{}, err
	}

	normalized := normalizeTrustOverride(ov)
	if normalized.UpdatedAt.IsZero() {
		normalized.UpdatedAt = time.Now().UTC()
	}

	data, err := json.MarshalIndent(normalized, "", "  ")
	if err != nil {
		return TrustOverride{}, fmt.Errorf("marshal trust override: %w", err)
	}
	data = append(data, '\n')

	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return TrustOverride{}, fmt.Errorf("create guard dir: %w", err)
	}

	err = withFileLock(lockPath, func() error {
		return writeFileAtomic(path, data, 0o600)
	})
	if err != nil {
		return TrustOverride{}, err
	}
	return normalized, nil
}

// DeleteTrustOverride removes <workspace>/.guard/trust-override.json under an exclusive file lock.
// Missing files are treated as already deleted.
func DeleteTrustOverride(workspaceRoot string) error {
	path, err := TrustOverridePath(workspaceRoot)
	if err != nil {
		return err
	}
	lockPath, err := trustOverrideLockPath(workspaceRoot)
	if err != nil {
		return err
	}
	if _, statErr := os.Stat(filepath.Dir(path)); errors.Is(statErr, os.ErrNotExist) {
		return nil
	}
	return withFileLock(lockPath, func() error {
		if rmErr := os.Remove(path); rmErr != nil && !errors.Is(rmErr, os.ErrNotExist) {
			return fmt.Errorf("delete trust override: %w", rmErr)
		}
		return nil
	})
}

// ResolveEffectiveTrustPolicy overlays a runtime TrustOverride onto a baseline TrustPolicy.
// When ov is nil, the normalized baseline policy is returned.
// When ov.StrictHITL is true, manual approval is enforced across all routes.
func ResolveEffectiveTrustPolicy(base TrustPolicy, ov *TrustOverride) TrustPolicy {
	eff := normalizeTrustPolicy(base)
	if ov == nil {
		return eff
	}

	if ov.MaxAutoHops > 0 {
		eff.MaxAutoHops = ov.MaxAutoHops
	}

	if ov.StrictHITL {
		eff.DefaultApproval = "manual"
		eff.AutoApproveRules = nil
		eff.RequireManualIfScopeLock = true
		return eff
	}

	if da := strings.ToLower(strings.TrimSpace(ov.DefaultApproval)); da == "manual" || da == "auto" {
		eff.DefaultApproval = da
	}
	if ov.AutoApproveRules != nil {
		eff.AutoApproveRules = cleanAutoApproveRules(ov.AutoApproveRules)
	}
	if ov.RequireManualIfScopeLock != nil {
		eff.RequireManualIfScopeLock = *ov.RequireManualIfScopeLock
	}
	return eff
}

// LoadBaseTrustPolicy reads the baseline handoff TrustPolicy from guard-policy.yaml candidates
// for workspaceRoot, applying safe defaults (manual approval, RequireManualIfScopeLock=true,
// MaxAutoHops=DefaultMaxAutoHops).
func LoadBaseTrustPolicy(workspaceRoot string) TrustPolicy {
	candidates := baseTrustPolicyCandidates(workspaceRoot)
	for _, p := range candidates {
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var raw struct {
			Handoff *TrustPolicy `yaml:"handoff"`
		}
		if err := yaml.Unmarshal(data, &raw); err != nil || raw.Handoff == nil {
			continue
		}
		tp := *raw.Handoff
		if !strings.Contains(string(data), "require_manual_if_scope_lock") {
			tp.RequireManualIfScopeLock = true
		}
		return normalizeTrustPolicy(tp)
	}
	return normalizeTrustPolicy(TrustPolicy{RequireManualIfScopeLock: true})
}

func baseTrustPolicyCandidates(workspaceRoot string) []string {
	var out []string
	seen := make(map[string]bool)
	add := func(p string) {
		trimmed := strings.TrimSpace(p)
		if trimmed == "" {
			return
		}
		cleaned := filepath.Clean(trimmed)
		if !seen[cleaned] {
			seen[cleaned] = true
			out = append(out, cleaned)
		}
	}

	if envPath := os.Getenv(policy.EnvPolicyPath); envPath != "" {
		add(envPath)
	}
	if ws := strings.TrimSpace(workspaceRoot); ws != "" {
		add(filepath.Join(ws, policy.PolicyFileName))
		add(filepath.Join(ws, ".agents", policy.PolicyFileName))
	}
	if home, err := os.UserHomeDir(); err == nil && strings.TrimSpace(home) != "" {
		add(filepath.Join(home, ".config", "guard", policy.PolicyFileName))
	}
	return out
}

func normalizeTrustPolicy(tp TrustPolicy) TrustPolicy {
	out := tp
	da := strings.ToLower(strings.TrimSpace(out.DefaultApproval))
	if da != "auto" {
		da = "manual"
	}
	out.DefaultApproval = da
	out.AutoApproveRules = cleanAutoApproveRules(out.AutoApproveRules)
	if out.MaxAutoHops <= 0 {
		out.MaxAutoHops = DefaultMaxAutoHops
	}
	return out
}

func normalizeTrustOverride(ov TrustOverride) TrustOverride {
	out := ov
	da := strings.ToLower(strings.TrimSpace(out.DefaultApproval))
	if da != "manual" && da != "auto" {
		da = ""
	}
	out.DefaultApproval = da
	out.AutoApproveRules = cleanAutoApproveRules(out.AutoApproveRules)
	if out.AutoApproveRules == nil {
		out.AutoApproveRules = []AutoApproveRule{}
	}
	if out.MaxAutoHops < 0 {
		out.MaxAutoHops = 0
	}
	out.UpdatedBy = strings.TrimSpace(out.UpdatedBy)
	return out
}

func cleanAutoApproveRules(rules []AutoApproveRule) []AutoApproveRule {
	if len(rules) == 0 {
		return nil
	}
	out := make([]AutoApproveRule, 0, len(rules))
	for _, r := range rules {
		from := strings.ToLower(strings.TrimSpace(r.From))
		to := strings.ToLower(strings.TrimSpace(r.To))
		typ := HandoffType(strings.ToLower(strings.TrimSpace(string(r.Type))))
		if from == "" && to == "" && typ == "" {
			continue
		}
		if IsHumanTarget(to) {
			continue
		}
		out = append(out, AutoApproveRule{
			From: from,
			To:   to,
			Type: typ,
		})
	}
	return out
}
