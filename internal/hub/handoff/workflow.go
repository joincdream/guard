package handoff

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

type workflowGateRuleExplicitEmpty struct {
	Name               string   `yaml:"name" json:"name"`
	From               string   `yaml:"from" json:"from"`
	To                 string   `yaml:"to,omitempty" json:"to,omitempty"`
	Types              []string `yaml:"types,omitempty" json:"types,omitempty"`
	WhenParticipated   []string `yaml:"when_participated,omitempty" json:"when_participated,omitempty"`
	InvalidatedByTypes []string `yaml:"invalidated_by_types" json:"invalidated_by_types"`
	Hint               string   `yaml:"hint,omitempty" json:"hint,omitempty"`
}

// MarshalJSON preserves the semantic distinction between a nil InvalidatedByTypes
// (default ["fix", "task"]) and a non-nil empty slice []string{} (no invalidation).
func (g WorkflowGateRule) MarshalJSON() ([]byte, error) {
	if g.InvalidatedByTypes != nil && len(g.InvalidatedByTypes) == 0 {
		return json.Marshal(workflowGateRuleExplicitEmpty(g))
	}
	type alias WorkflowGateRule
	return json.Marshal(alias(g))
}

// MarshalYAML preserves the semantic distinction between a nil InvalidatedByTypes
// (default ["fix", "task"]) and a non-nil empty slice []string{} (no invalidation).
func (g WorkflowGateRule) MarshalYAML() (any, error) {
	if g.InvalidatedByTypes != nil && len(g.InvalidatedByTypes) == 0 {
		return workflowGateRuleExplicitEmpty(g), nil
	}
	type alias WorkflowGateRule
	return alias(g), nil
}

const (
	workflowDecisionAllow = "allow"
	workflowDecisionDeny  = "deny"
)

// BuiltinWorkflowPresets returns deep copies of the built-in selectable workflow presets.
func BuiltinWorkflowPresets() []WorkflowPresetInfo {
	standard := standard4ModePolicy()
	strict := strict4ModePolicy(standard)
	return []WorkflowPresetInfo{
		{
			ID:          WorkflowPresetOff,
			Name:        "Off",
			Description: "Disable workflow guard constraints and allow free routing across all modes.",
			Policy:      WorkflowPolicy{},
		},
		{
			ID:          WorkflowPresetStandard4Mode,
			Name:        "Standard 4-Mode",
			Description: "Recommended 4-mode workflow (PLAN/DEV/TEST/REVIEW): blocks TEST->PLAN, requires test-verify when DEV participated and review-approve before PLAN final report.",
			Policy:      standard,
		},
		{
			ID:          WorkflowPresetStrict4Mode,
			Name:        "Strict 4-Mode",
			Description: "Strict 4-mode workflow: denies unlisted sender modes and enforces both test-verify and review-approve gates on every final report.",
			Policy:      strict,
		},
	}
}

// LookupWorkflowPreset resolves a built-in workflow preset by case-insensitive ID.
func LookupWorkflowPreset(id string) (WorkflowPresetInfo, bool) {
	norm := strings.ToLower(strings.TrimSpace(id))
	for _, p := range BuiltinWorkflowPresets() {
		if p.ID == norm {
			return p, true
		}
	}
	return WorkflowPresetInfo{}, false
}

func standard4ModePolicy() WorkflowPolicy {
	return WorkflowPolicy{
		StrictTransitions: false,
		AllowedTransitions: []WorkflowTransitionRule{
			{
				From: "plan",
				To:   []string{"dev", "test", "review", "human"},
			},
			{
				From:  "dev",
				To:    []string{"test"},
				Types: []string{"verify", "reply"},
			},
			{
				From:  "dev",
				To:    []string{"plan", "review"},
				Types: []string{"review", "reply"},
			},
			{
				From:  "test",
				To:    []string{"review"},
				Types: []string{"review", "verify"},
				Hint:  "TEST 검증 통과 시 --to review --type review 로 REVIEW 모드에 넘기십시오.",
			},
			{
				From:  "test",
				To:    []string{"dev"},
				Types: []string{"fix", "review"},
			},
			{
				From:  "review",
				To:    []string{"plan"},
				Types: []string{"review", "reply", "fix"},
				Hint:  "REVIEW 최종 승인 시 --to plan --type review, 보완/수정 요청 시 --type fix, 단순 질의 시 --type reply 를 사용하십시오.",
			},
			{
				From:  "review",
				To:    []string{"dev", "test"},
				Types: []string{"fix", "review"},
			},
		},
		FinalReport: WorkflowFinalReportPolicy{
			AllowedFrom:         []string{"plan"},
			AllowEscalationFrom: []string{"*"},
			RequiredGates: []WorkflowGateRule{
				{
					Name:               "test-verify",
					From:               "test",
					To:                 "review",
					Types:              []string{"review", "verify"},
					WhenParticipated:   []string{"dev"},
					InvalidatedByTypes: []string{"fix", "task"},
					Hint:               "DEV 구현이 포함된 스레드에서는 TEST 검증 통과(test -> review) 이력이 필요합니다.",
				},
				{
					Name:               "review-approve",
					From:               "review",
					To:                 "plan",
					Types:              []string{"review"},
					InvalidatedByTypes: []string{"fix", "task"},
					Hint:               "REVIEW 최종 승인(review -> plan --type review) 이력이 필요합니다.",
				},
			},
		},
	}
}

func strict4ModePolicy(standard WorkflowPolicy) WorkflowPolicy {
	strict := cloneWorkflowPolicy(standard)
	strict.StrictTransitions = true
	for i := range strict.FinalReport.RequiredGates {
		strict.FinalReport.RequiredGates[i].WhenParticipated = nil
	}
	return strict
}

// ValidateWorkflowPolicy validates all transition, final-report, and gate rules.
func ValidateWorkflowPolicy(wf WorkflowPolicy) error {
	if err := validateTransitionRules(wf.AllowedTransitions); err != nil {
		return err
	}
	if err := validateModeList("final_report.allowed_from", wf.FinalReport.AllowedFrom); err != nil {
		return err
	}
	if err := validateModeList("final_report.allow_escalation_from", wf.FinalReport.AllowEscalationFrom); err != nil {
		return err
	}
	return validateGateRules(wf.FinalReport.RequiredGates)
}

func validateTransitionRules(rules []WorkflowTransitionRule) error {
	for i, r := range rules {
		if normalizeWorkflowMode(r.From) == "" {
			return fmt.Errorf("%w: allowed_transitions[%d].from is required", ErrInvalidItem, i)
		}
		if len(r.To) == 0 {
			return fmt.Errorf("%w: allowed_transitions[%d].to must have at least one target", ErrInvalidItem, i)
		}
		if err := validateModeList(fmt.Sprintf("allowed_transitions[%d].to", i), r.To); err != nil {
			return err
		}
		if err := validateTypeList(fmt.Sprintf("allowed_transitions[%d].types", i), r.Types); err != nil {
			return err
		}
	}
	return nil
}

func validateGateRules(gates []WorkflowGateRule) error {
	seenNames := make(map[string]struct{}, len(gates))
	for i, g := range gates {
		name := strings.TrimSpace(g.Name)
		if name == "" {
			return fmt.Errorf("%w: required_gates[%d].name is required", ErrInvalidItem, i)
		}
		key := strings.ToLower(name)
		if _, dup := seenNames[key]; dup {
			return fmt.Errorf("%w: duplicate required_gates name %q", ErrInvalidItem, name)
		}
		seenNames[key] = struct{}{}

		if normalizeWorkflowMode(g.From) == "" {
			return fmt.Errorf("%w: required_gates[%d].from is required", ErrInvalidItem, i)
		}
		if err := validateTypeList(fmt.Sprintf("required_gates[%d].types", i), g.Types); err != nil {
			return err
		}
		if err := validateModeList(fmt.Sprintf("required_gates[%d].when_participated", i), g.WhenParticipated); err != nil {
			return err
		}
		if err := validateTypeList(fmt.Sprintf("required_gates[%d].invalidated_by_types", i), g.InvalidatedByTypes); err != nil {
			return err
		}
	}
	return nil
}

func validateModeList(field string, modes []string) error {
	for i, m := range modes {
		if normalizeWorkflowMode(m) == "" {
			return fmt.Errorf("%w: %s[%d] must not be empty", ErrInvalidItem, field, i)
		}
	}
	return nil
}

func validateTypeList(field string, types []string) error {
	for i, raw := range types {
		t := HandoffType(strings.ToLower(strings.TrimSpace(raw)))
		if !ValidType(t) {
			return fmt.Errorf("%w: %s[%d] has unsupported handoff type %q", ErrInvalidItem, field, i, raw)
		}
	}
	return nil
}

// LoadWorkflowPolicyFromYAML loads and validates the top-level `workflow:` section from the
// first existing guard-policy.yaml candidate for workspaceRoot.
// Fails closed if an existing policy file cannot be read, parsed, or validated.
func LoadWorkflowPolicyFromYAML(workspaceRoot string) (WorkflowPolicy, bool, error) {
	candidates := baseTrustPolicyCandidates(workspaceRoot)
	for _, p := range candidates {
		data, err := os.ReadFile(p)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return WorkflowPolicy{}, false, fmt.Errorf("read workflow policy %s: %w", p, err)
		}

		var raw struct {
			Workflow *WorkflowPolicy `yaml:"workflow"`
		}
		if err := yaml.Unmarshal(data, &raw); err != nil {
			return WorkflowPolicy{}, false, fmt.Errorf("parse workflow policy %s: %w", p, err)
		}
		if raw.Workflow == nil {
			return WorkflowPolicy{}, false, nil
		}
		norm := normalizeWorkflowPolicy(*raw.Workflow)
		if err := ValidateWorkflowPolicy(norm); err != nil {
			return WorkflowPolicy{}, false, fmt.Errorf("invalid workflow policy in %s: %w", p, err)
		}
		return norm, true, nil
	}
	return WorkflowPolicy{}, false, nil
}

// FormatWorkflowPolicyYAML renders wf as a deterministic top-level `workflow:` YAML snippet.
func FormatWorkflowPolicyYAML(wf WorkflowPolicy) (string, error) {
	if err := ValidateWorkflowPolicy(wf); err != nil {
		return "", err
	}
	norm := normalizeWorkflowPolicy(wf)
	wrapper := struct {
		Workflow WorkflowPolicy `yaml:"workflow"`
	}{
		Workflow: norm,
	}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(wrapper); err != nil {
		_ = enc.Close()
		return "", fmt.Errorf("marshal workflow yaml: %w", err)
	}
	if err := enc.Close(); err != nil {
		return "", fmt.Errorf("close workflow yaml encoder: %w", err)
	}
	return buf.String(), nil
}

// WorkflowPoliciesEqual reports whether two WorkflowPolicy values are semantically equivalent
// after case/whitespace normalization and order-independent sorting.
func WorkflowPoliciesEqual(a, b WorkflowPolicy) bool {
	ca := canonicalizeWorkflowPolicy(a)
	cb := canonicalizeWorkflowPolicy(b)

	if ca.StrictTransitions != cb.StrictTransitions {
		return false
	}
	if !equalStringSlices(ca.FinalReport.AllowedFrom, cb.FinalReport.AllowedFrom) {
		return false
	}
	if !equalStringSlices(ca.FinalReport.AllowEscalationFrom, cb.FinalReport.AllowEscalationFrom) {
		return false
	}
	if !equalTransitionSlices(ca.AllowedTransitions, cb.AllowedTransitions) {
		return false
	}
	return equalGateSlices(ca.FinalReport.RequiredGates, cb.FinalReport.RequiredGates)
}

func equalTransitionSlices(a, b []WorkflowTransitionRule) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].From != b[i].From || a[i].Hint != b[i].Hint {
			return false
		}
		if !equalStringSlices(a[i].To, b[i].To) || !equalStringSlices(a[i].Types, b[i].Types) {
			return false
		}
	}
	return true
}

func equalGateSlices(a, b []WorkflowGateRule) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Name != b[i].Name || a[i].From != b[i].From || a[i].To != b[i].To || a[i].Hint != b[i].Hint {
			return false
		}
		if !equalStringSlices(a[i].Types, b[i].Types) ||
			!equalStringSlices(a[i].WhenParticipated, b[i].WhenParticipated) ||
			!equalStringSlices(a[i].InvalidatedByTypes, b[i].InvalidatedByTypes) {
			return false
		}
	}
	return true
}

func equalStringSlices(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// EvaluateWorkflowGuardDetailed performs pure deterministic Workflow Guard evaluation.
func EvaluateWorkflowGuardDetailed(wf WorkflowPolicy, input WorkflowEvalInput) WorkflowEvalResult {
	fromMode := normalizeWorkflowMode(input.FromMode)
	toMode := normalizeWorkflowMode(input.ToMode)
	handoffType := HandoffType(strings.ToLower(strings.TrimSpace(string(input.Type))))

	// Step 0: --escalate is only valid for human targets.
	if input.Escalate && !IsHumanTarget(toMode) {
		return WorkflowEvalResult{
			Allowed:       false,
			ViolationCode: ViolationInvalidEscalate,
			Reason:        "--escalate flag is only valid when targeting human (--to human)",
		}
	}

	// Step 1: Empty policy is a 100% backward-compatible no-op.
	if wf.IsEmpty() {
		return WorkflowEvalResult{Allowed: true}
	}

	// Step 2: Operator/bypass sender modes are always permitted.
	if isWorkflowBypassSender(fromMode) {
		return WorkflowEvalResult{Allowed: true}
	}

	// Step 3: Guard against empty sender mode under strict transitions.
	if fromMode == "" && wf.StrictTransitions {
		return WorkflowEvalResult{
			Allowed:       false,
			ViolationCode: ViolationSenderModeRequired,
			Reason:        "sender mode is required when strict_transitions is enabled",
		}
	}

	// Step 4: --to human (escalation vs final report).
	if IsHumanTarget(toMode) {
		return evaluateHumanTarget(wf, fromMode, handoffType, input)
	}

	// Step 5: Normal mode-to-mode transition check.
	return evaluateTransitionRules(wf, fromMode, toMode, handoffType)
}

func evaluateHumanTarget(wf WorkflowPolicy, fromMode string, handoffType HandoffType, input WorkflowEvalInput) WorkflowEvalResult {
	if input.Escalate {
		escAllowed := wf.FinalReport.AllowEscalationFrom
		if len(escAllowed) == 0 {
			escAllowed = []string{"*"}
		}
		if matchesModePattern(escAllowed, fromMode) {
			return WorkflowEvalResult{Allowed: true}
		}
		return WorkflowEvalResult{
			Allowed:       false,
			ViolationCode: ViolationEscalationForbidden,
			Reason:        fmt.Sprintf("mode %q is not allowed to send escalations to human (allowed: %s)", fromMode, strings.Join(escAllowed, ", ")),
		}
	}

	if len(wf.FinalReport.AllowedFrom) > 0 && !matchesModePattern(wf.FinalReport.AllowedFrom, fromMode) {
		routes := buildSuggestedRoutes(wf, fromMode)
		reason := fmt.Sprintf("mode %q cannot send final reports to human (allowed_from: %s). Use --to human --escalate for blocker/tradeoff escalations",
			fromMode, strings.Join(wf.FinalReport.AllowedFrom, ", "))
		if len(routes) > 0 {
			reason = fmt.Sprintf("%s, or hand off via: %s", reason, strings.Join(routes, "; "))
		}
		return WorkflowEvalResult{
			Allowed:         false,
			ViolationCode:   ViolationFinalReportForbidden,
			Reason:          reason,
			SuggestedRoutes: routes,
		}
	}

	if len(wf.AllowedTransitions) > 0 {
		trRes := evaluateTransitionRules(wf, fromMode, ModeHuman, handoffType)
		if !trRes.Allowed {
			return trRes
		}
	}

	gates := EvaluateThreadGates(wf, input.ThreadItems)
	missing := collectMissingGateDescriptions(gates)
	if len(missing) > 0 {
		return WorkflowEvalResult{
			Allowed:       false,
			ViolationCode: ViolationMissingRequiredGates,
			Reason:        fmt.Sprintf("final report to human blocked; unsatisfied required gates: %s", strings.Join(missing, "; ")),
			Gates:         gates,
		}
	}

	return WorkflowEvalResult{
		Allowed: true,
		Gates:   gates,
	}
}

func evaluateTransitionRules(wf WorkflowPolicy, fromMode, toMode string, handoffType HandoffType) WorkflowEvalResult {
	if len(wf.AllowedTransitions) == 0 {
		return WorkflowEvalResult{Allowed: true}
	}
	if toMode == "" {
		return WorkflowEvalResult{
			Allowed:       false,
			ViolationCode: ViolationUnresolvedTargetMode,
			Reason:        "target mode could not be resolved (fail-closed)",
		}
	}

	matched := matchingTransitionRules(wf.AllowedTransitions, fromMode)
	if len(matched) == 0 {
		if !wf.StrictTransitions {
			return WorkflowEvalResult{Allowed: true}
		}
		return WorkflowEvalResult{
			Allowed:       false,
			ViolationCode: ViolationTransitionDenied,
			Reason:        fmt.Sprintf("no allowed transitions defined for sender mode %q (strict_transitions=true)", fromMode),
		}
	}

	for _, r := range matched {
		if matchesModePattern(r.To, toMode) && matchesTypeList(r.Types, handoffType) {
			return WorkflowEvalResult{Allowed: true}
		}
	}

	routes := buildSuggestedRoutesFromRules(matched)
	hints := collectRuleHints(matched)
	reason := fmt.Sprintf("transition %s -> %s (type=%s) is denied by workflow guard", fromMode, toMode, handoffType)
	if len(routes) > 0 {
		reason = fmt.Sprintf("%s; allowed next: %s", reason, strings.Join(routes, ", "))
	}
	if len(hints) > 0 {
		reason = fmt.Sprintf("%s (%s)", reason, strings.Join(hints, " | "))
	}
	return WorkflowEvalResult{
		Allowed:         false,
		ViolationCode:   ViolationTransitionDenied,
		Reason:          reason,
		SuggestedRoutes: routes,
	}
}

// EvaluateThreadGates evaluates all required final-report gates against threadItems.
func EvaluateThreadGates(wf WorkflowPolicy, threadItems []HandoffItem) []GateEvaluationStatus {
	if len(wf.FinalReport.RequiredGates) == 0 {
		return nil
	}

	sentItems := filterAndSortSentItems(threadItems)
	participated := collectParticipatedModes(sentItems)

	out := make([]GateEvaluationStatus, 0, len(wf.FinalReport.RequiredGates))
	for _, gate := range wf.FinalReport.RequiredGates {
		out = append(out, evaluateSingleGate(gate, sentItems, participated))
	}
	return out
}

func evaluateSingleGate(gate WorkflowGateRule, sentItems []HandoffItem, participated map[string]struct{}) GateEvaluationStatus {
	st := GateEvaluationStatus{
		Name:             strings.TrimSpace(gate.Name),
		From:             normalizeWorkflowMode(gate.From),
		To:               normalizeWorkflowMode(gate.To),
		Types:            normalizeLowerSlice(gate.Types),
		WhenParticipated: normalizeModeSlice(gate.WhenParticipated),
		Hint:             strings.TrimSpace(gate.Hint),
	}

	if len(st.WhenParticipated) > 0 && !hasAnyMode(participated, st.WhenParticipated) {
		st.Applicable = false
		st.Satisfied = true
		return st
	}

	st.Applicable = true
	invalidators := effectiveGateInvalidators(gate)
	for _, item := range sentItems {
		itemType := strings.ToLower(strings.TrimSpace(string(item.Type)))
		if st.Satisfied && containsFold(invalidators, itemType) {
			st.Satisfied = false
			st.Invalidated = true
			st.InvalidatedByTicketID = item.ID
			ts := item.UpdatedAt.UTC()
			st.InvalidatedAt = &ts
		}
		if matchesGateTicket(st, item) {
			st.Satisfied = true
			st.Invalidated = false
			st.SatisfiedByTicketID = item.ID
			ts := item.UpdatedAt.UTC()
			st.SatisfiedAt = &ts
		}
	}
	return st
}

func filterAndSortSentItems(items []HandoffItem) []HandoffItem {
	sent := make([]HandoffItem, 0, len(items))
	for _, it := range items {
		if NormalizeLegacyStatus(it.Status, false) == StatusSent {
			sent = append(sent, it)
		}
	}
	sort.Slice(sent, func(i, j int) bool {
		if !sent[i].CreatedAt.Equal(sent[j].CreatedAt) {
			return sent[i].CreatedAt.Before(sent[j].CreatedAt)
		}
		return sent[i].ID < sent[j].ID
	})
	return sent
}

func collectParticipatedModes(sentItems []HandoffItem) map[string]struct{} {
	modes := make(map[string]struct{})
	for _, it := range sentItems {
		if fm := normalizeWorkflowMode(it.From.Mode); fm != "" {
			modes[fm] = struct{}{}
		}
		if tm := normalizeWorkflowMode(it.To.Mode); tm != "" {
			modes[tm] = struct{}{}
		}
	}
	return modes
}

func matchesGateTicket(gate GateEvaluationStatus, item HandoffItem) bool {
	if gate.From != "*" && normalizeWorkflowMode(item.From.Mode) != gate.From {
		return false
	}
	if gate.To != "" && gate.To != "*" && normalizeWorkflowMode(item.To.Mode) != gate.To {
		return false
	}
	if len(gate.Types) > 0 && !containsFold(gate.Types, string(item.Type)) {
		return false
	}
	return true
}

func effectiveGateInvalidators(gate WorkflowGateRule) []string {
	if gate.InvalidatedByTypes == nil {
		return []string{string(TypeFix), string(TypeTask)}
	}
	if len(gate.InvalidatedByTypes) == 0 {
		return nil
	}
	return normalizeLowerSlice(gate.InvalidatedByTypes)
}

// BuildWorkflowPromptContext builds compact recipient-scoped workflow guidance for Envelope and Wakeup templates.
// Parameter order: (wf, version, source, presetID, recipientMode).
func BuildWorkflowPromptContext(wf WorkflowPolicy, version int, source, presetID, recipientMode string) WorkflowPromptContext {
	if wf.IsEmpty() {
		return WorkflowPromptContext{}
	}
	normMode := normalizeWorkflowMode(recipientMode)
	if normMode == "" || IsHumanTarget(normMode) {
		return WorkflowPromptContext{}
	}

	matched := matchingTransitionRules(wf.AllowedTransitions, normMode)
	allowedNext := buildSuggestedRoutesFromRules(matched)
	finalModes := normalizeModeSlice(wf.FinalReport.AllowedFrom)
	canFinal := canModeFinalReport(wf, normMode, matched)
	escFrom := wf.FinalReport.AllowEscalationFrom
	if len(escFrom) == 0 {
		escFrom = []string{"*"}
	}
	canEscalate := matchesModePattern(escFrom, normMode)

	requiredGates := formatRequiredGatesSummary(wf.FinalReport.RequiredGates)
	hints := collectRuleHints(matched)
	if canFinal {
		hints = appendUniqueStrings(hints, collectGateHints(wf.FinalReport.RequiredGates)...)
	}

	ctx := WorkflowPromptContext{
		Enabled:          true,
		Version:          version,
		Source:           strings.TrimSpace(source),
		PresetID:         strings.TrimSpace(presetID),
		RecipientMode:    normMode,
		AllowedNext:      allowedNext,
		CanFinalReport:   canFinal,
		FinalReportModes: finalModes,
		CanEscalate:      canEscalate,
		RequiredGates:    requiredGates,
		Hints:            hints,
	}
	ctx.SummaryLine = buildWorkflowSummaryLine(ctx)
	return ctx
}

func canModeFinalReport(wf WorkflowPolicy, normMode string, matched []WorkflowTransitionRule) bool {
	if len(wf.FinalReport.AllowedFrom) > 0 && !matchesModePattern(wf.FinalReport.AllowedFrom, normMode) {
		return false
	}
	if len(wf.AllowedTransitions) == 0 {
		return true
	}
	if len(matched) == 0 {
		return !wf.StrictTransitions
	}
	for _, r := range matched {
		if matchesModePattern(r.To, ModeHuman) {
			return true
		}
	}
	return false
}

func buildWorkflowSummaryLine(ctx WorkflowPromptContext) string {
	var parts []string
	if len(ctx.AllowedNext) > 0 {
		parts = append(parts, fmt.Sprintf("next=%s", strings.Join(ctx.AllowedNext, ", ")))
	}
	if ctx.CanFinalReport {
		if len(ctx.RequiredGates) > 0 {
			parts = append(parts, fmt.Sprintf("final_report=allowed(gates:%d)", len(ctx.RequiredGates)))
		} else {
			parts = append(parts, "final_report=allowed")
		}
	} else if len(ctx.FinalReportModes) > 0 {
		parts = append(parts, fmt.Sprintf("final_report=%s only", strings.ToUpper(strings.Join(ctx.FinalReportModes, "/"))))
	}
	if ctx.CanEscalate {
		parts = append(parts, "escalate=--to human --escalate")
	}
	return strings.Join(parts, " | ")
}

func formatRequiredGatesSummary(gates []WorkflowGateRule) []string {
	if len(gates) == 0 {
		return nil
	}
	out := make([]string, 0, len(gates))
	for _, g := range gates {
		route := normalizeWorkflowMode(g.From)
		if to := normalizeWorkflowMode(g.To); to != "" {
			route = fmt.Sprintf("%s->%s", route, to)
		}
		meta := []string{route}
		if len(g.Types) > 0 {
			meta = append(meta, "types="+strings.Join(normalizeLowerSlice(g.Types), "|"))
		}
		if len(g.WhenParticipated) > 0 {
			meta = append(meta, "when="+strings.Join(normalizeModeSlice(g.WhenParticipated), "|"))
		}
		out = append(out, fmt.Sprintf("%s (%s)", strings.TrimSpace(g.Name), strings.Join(meta, ", ")))
	}
	return out
}

// --- LocalWorkflowClient (Daemon-Ready Port Implementation) ---

type localWorkflowClient struct {
	store         Store
	wfStore       WorkflowStore
	workspaceRoot string
	now           func() time.Time
}

var _ WorkflowClient = (*localWorkflowClient)(nil)

// NewLocalWorkflowClient constructs a local SQLite+YAML WorkflowClient.
// If wfStore is nil and store implements WorkflowStore, it is extracted automatically.
// Both store and wfStore may be nil for Read-Only YAML lookup and dry-run simulation (AG-7 Vault safety).
func NewLocalWorkflowClient(store Store, wfStore WorkflowStore, workspaceRoot string) (WorkflowClient, error) {
	if wfStore == nil && store != nil {
		if ws, ok := store.(WorkflowStore); ok {
			wfStore = ws
		}
	}
	return &localWorkflowClient{
		store:         store,
		wfStore:       wfStore,
		workspaceRoot: strings.TrimSpace(workspaceRoot),
		now:           time.Now,
	}, nil
}

func (c *localWorkflowClient) GetEffective(ctx context.Context) (EffectiveWorkflowPolicy, error) {
	return resolveEffectiveWorkflowPolicy(ctx, c.wfStore, c.workspaceRoot, true)
}

func resolveEffectiveWorkflowPolicy(ctx context.Context, wfStore WorkflowStore, workspaceRoot string, checkDrift bool) (EffectiveWorkflowPolicy, error) {
	if wfStore != nil {
		rec, err := wfStore.GetWorkflowConfig(ctx)
		if err != nil {
			return EffectiveWorkflowPolicy{}, err
		}
		if rec != nil {
			drift := false
			if checkDrift {
				drift = detectYAMLDrift(workspaceRoot, rec.Policy)
			}
			ts := rec.UpdatedAt.UTC()
			return EffectiveWorkflowPolicy{
				Source:    WorkflowSourceDB,
				Version:   rec.Version,
				PresetID:  rec.PresetID,
				Policy:    rec.Policy,
				YAMLDrift: drift,
				UpdatedBy: rec.UpdatedBy,
				Note:      rec.Note,
				UpdatedAt: &ts,
			}, nil
		}
	}

	yamlPol, found, err := LoadWorkflowPolicyFromYAML(workspaceRoot)
	if err != nil {
		return EffectiveWorkflowPolicy{}, err
	}
	if found {
		return EffectiveWorkflowPolicy{
			Source:   WorkflowSourceYAML,
			Version:  0,
			PresetID: detectMatchingPresetID(yamlPol),
			Policy:   yamlPol,
		}, nil
	}
	return EffectiveWorkflowPolicy{
		Source:  WorkflowSourceNone,
		Version: 0,
	}, nil
}

func detectYAMLDrift(workspaceRoot string, dbPolicy WorkflowPolicy) bool {
	yamlPol, found, err := LoadWorkflowPolicyFromYAML(workspaceRoot)
	if err != nil {
		return true
	}
	if !found {
		return false
	}
	return !WorkflowPoliciesEqual(dbPolicy, yamlPol)
}

func (c *localWorkflowClient) GetYAMLBaseline() (WorkflowPolicy, bool, error) {
	return LoadWorkflowPolicyFromYAML(c.workspaceRoot)
}

func (c *localWorkflowClient) Save(ctx context.Context, presetID string, wf WorkflowPolicy, actor, note string) (WorkflowConfigRecord, error) {
	if c.wfStore == nil {
		return WorkflowConfigRecord{}, fmt.Errorf("%w: workflow store is not initialized", ErrInvalidItem)
	}
	if err := ValidateWorkflowPolicy(wf); err != nil {
		return WorkflowConfigRecord{}, err
	}
	norm := normalizeWorkflowPolicy(wf)
	pid := strings.ToLower(strings.TrimSpace(presetID))
	if pid == "" {
		pid = WorkflowPresetCustom
	}
	cleanActor := strings.TrimSpace(actor)
	if cleanActor == "" {
		cleanActor = "user"
	}
	return c.wfStore.SaveWorkflowConfig(ctx, pid, norm, cleanActor, strings.TrimSpace(note))
}

func (c *localWorkflowClient) ApplyPreset(ctx context.Context, presetID, actor, note string) (WorkflowConfigRecord, error) {
	preset, ok := LookupWorkflowPreset(presetID)
	if !ok {
		return WorkflowConfigRecord{}, fmt.Errorf("%w: unknown workflow preset %q", ErrInvalidItem, presetID)
	}
	cleanNote := strings.TrimSpace(note)
	if cleanNote == "" {
		cleanNote = fmt.Sprintf("apply preset %s", preset.ID)
	}
	return c.Save(ctx, preset.ID, preset.Policy, actor, cleanNote)
}

func (c *localWorkflowClient) ResetToYAML(ctx context.Context) (EffectiveWorkflowPolicy, error) {
	if c.wfStore == nil {
		return EffectiveWorkflowPolicy{}, fmt.Errorf("%w: workflow store is not initialized", ErrInvalidItem)
	}
	if err := c.wfStore.ClearWorkflowConfig(ctx); err != nil {
		return EffectiveWorkflowPolicy{}, err
	}
	return c.GetEffective(ctx)
}

func (c *localWorkflowClient) ImportFromYAML(ctx context.Context, actor, note string) (WorkflowConfigRecord, error) {
	if c.wfStore == nil {
		return WorkflowConfigRecord{}, fmt.Errorf("%w: workflow store is not initialized", ErrInvalidItem)
	}
	yamlPol, found, err := LoadWorkflowPolicyFromYAML(c.workspaceRoot)
	if err != nil {
		return WorkflowConfigRecord{}, err
	}
	if !found {
		return WorkflowConfigRecord{}, fmt.Errorf("%w: no workflow section found in guard-policy.yaml", ErrNotFound)
	}
	presetID := detectMatchingPresetID(yamlPol)
	if presetID == "" {
		presetID = WorkflowPresetCustom
	}
	cleanNote := strings.TrimSpace(note)
	if cleanNote == "" {
		cleanNote = "import from guard-policy.yaml"
	}
	return c.Save(ctx, presetID, yamlPol, actor, cleanNote)
}

func (c *localWorkflowClient) ExportYAML(ctx context.Context) (string, error) {
	eff, err := c.GetEffective(ctx)
	if err != nil {
		return "", err
	}
	return FormatWorkflowPolicyYAML(eff.Policy)
}

func (c *localWorkflowClient) Simulate(ctx context.Context, input WorkflowEvalInput) (WorkflowEvalResult, EffectiveWorkflowPolicy, error) {
	eff, err := c.GetEffective(ctx)
	if err != nil {
		return WorkflowEvalResult{}, EffectiveWorkflowPolicy{}, err
	}
	if tid := strings.TrimSpace(input.ThreadID); tid != "" && len(input.ThreadItems) == 0 {
		items, loadErr := c.loadThreadForEvaluation(ctx, tid)
		if loadErr != nil {
			return WorkflowEvalResult{}, eff, loadErr
		}
		input.ThreadItems = items
	}
	res := EvaluateWorkflowGuardDetailed(eff.Policy, input)
	return res, eff, nil
}

func (c *localWorkflowClient) EvaluateThreadGates(ctx context.Context, rootID string) ([]GateEvaluationStatus, EffectiveWorkflowPolicy, error) {
	eff, err := c.GetEffective(ctx)
	if err != nil {
		return nil, EffectiveWorkflowPolicy{}, err
	}
	items, loadErr := c.loadThreadForEvaluation(ctx, rootID)
	if loadErr != nil {
		return nil, eff, loadErr
	}
	return EvaluateThreadGates(eff.Policy, items), eff, nil
}

func (c *localWorkflowClient) loadThreadForEvaluation(ctx context.Context, rootID string) ([]HandoffItem, error) {
	trimmed := strings.TrimSpace(rootID)
	if !ValidSafeID(trimmed) {
		return nil, fmt.Errorf("%w: invalid thread id %q", ErrInvalidItem, rootID)
	}
	if c.store == nil {
		return nil, fmt.Errorf("%w: thread %s", ErrNotFound, trimmed)
	}
	if _, err := c.store.GetThreadState(ctx, trimmed); err != nil {
		return nil, err
	}
	return c.store.ListThread(ctx, trimmed)
}

func (c *localWorkflowClient) ListRevisions(ctx context.Context, limit int) ([]WorkflowRevision, error) {
	if c.wfStore == nil {
		return []WorkflowRevision{}, nil
	}
	return c.wfStore.ListWorkflowRevisions(ctx, limit)
}

func (c *localWorkflowClient) Rollback(ctx context.Context, targetVersion int, actor, note string) (WorkflowConfigRecord, error) {
	if c.wfStore == nil {
		return WorkflowConfigRecord{}, fmt.Errorf("%w: workflow store is not initialized", ErrInvalidItem)
	}
	cleanActor := strings.TrimSpace(actor)
	if cleanActor == "" {
		cleanActor = "user"
	}
	return c.wfStore.RollbackWorkflowConfig(ctx, targetVersion, cleanActor, strings.TrimSpace(note))
}

func (c *localWorkflowClient) ListAudits(ctx context.Context, decision string, limit int) ([]WorkflowAuditEntry, error) {
	if c.wfStore == nil {
		return []WorkflowAuditEntry{}, nil
	}
	return c.wfStore.ListWorkflowAudits(ctx, decision, limit)
}

func (c *localWorkflowClient) CountRecentDenies(ctx context.Context, window time.Duration) (int, error) {
	if c.wfStore == nil {
		return 0, nil
	}
	if window <= 0 {
		window = DefaultWorkflowDenyWindow
	}
	since := c.now().UTC().Add(-window)
	return c.wfStore.CountWorkflowAuditsSince(ctx, workflowDecisionDeny, since)
}

func (c *localWorkflowClient) LatestAuditID(ctx context.Context) (int64, error) {
	if c.wfStore == nil {
		return 0, nil
	}
	return c.wfStore.LatestWorkflowAuditID(ctx)
}

// --- Internal Normalization & Matching Helpers ---

func detectMatchingPresetID(wf WorkflowPolicy) string {
	for _, preset := range BuiltinWorkflowPresets() {
		if WorkflowPoliciesEqual(wf, preset.Policy) {
			return preset.ID
		}
	}
	return ""
}

func cloneWorkflowPolicy(wf WorkflowPolicy) WorkflowPolicy {
	out := WorkflowPolicy{
		StrictTransitions: wf.StrictTransitions,
		FinalReport: WorkflowFinalReportPolicy{
			AllowedFrom:         cloneStringSlice(wf.FinalReport.AllowedFrom),
			AllowEscalationFrom: cloneStringSlice(wf.FinalReport.AllowEscalationFrom),
		},
	}
	if len(wf.AllowedTransitions) > 0 {
		out.AllowedTransitions = make([]WorkflowTransitionRule, len(wf.AllowedTransitions))
		for i, r := range wf.AllowedTransitions {
			out.AllowedTransitions[i] = WorkflowTransitionRule{
				From:  r.From,
				To:    cloneStringSlice(r.To),
				Types: cloneStringSlice(r.Types),
				Hint:  r.Hint,
			}
		}
	}
	if len(wf.FinalReport.RequiredGates) > 0 {
		out.FinalReport.RequiredGates = make([]WorkflowGateRule, len(wf.FinalReport.RequiredGates))
		for i, g := range wf.FinalReport.RequiredGates {
			var inv []string
			if g.InvalidatedByTypes != nil {
				inv = make([]string, len(g.InvalidatedByTypes))
				copy(inv, g.InvalidatedByTypes)
			}
			out.FinalReport.RequiredGates[i] = WorkflowGateRule{
				Name:               g.Name,
				From:               g.From,
				To:                 g.To,
				Types:              cloneStringSlice(g.Types),
				WhenParticipated:   cloneStringSlice(g.WhenParticipated),
				InvalidatedByTypes: inv,
				Hint:               g.Hint,
			}
		}
	}
	return out
}

func normalizeWorkflowPolicy(wf WorkflowPolicy) WorkflowPolicy {
	out := WorkflowPolicy{
		StrictTransitions: wf.StrictTransitions,
		FinalReport: WorkflowFinalReportPolicy{
			AllowedFrom:         normalizeModeSlice(wf.FinalReport.AllowedFrom),
			AllowEscalationFrom: normalizeModeSlice(wf.FinalReport.AllowEscalationFrom),
		},
	}
	if len(wf.AllowedTransitions) > 0 {
		out.AllowedTransitions = make([]WorkflowTransitionRule, len(wf.AllowedTransitions))
		for i, r := range wf.AllowedTransitions {
			out.AllowedTransitions[i] = WorkflowTransitionRule{
				From:  normalizeWorkflowMode(r.From),
				To:    normalizeModeSlice(r.To),
				Types: normalizeLowerSlice(r.Types),
				Hint:  strings.TrimSpace(r.Hint),
			}
		}
	}
	if len(wf.FinalReport.RequiredGates) > 0 {
		out.FinalReport.RequiredGates = make([]WorkflowGateRule, len(wf.FinalReport.RequiredGates))
		for i, g := range wf.FinalReport.RequiredGates {
			var inv []string
			if g.InvalidatedByTypes != nil {
				inv = normalizeLowerSlicePreserveEmpty(g.InvalidatedByTypes)
			}
			out.FinalReport.RequiredGates[i] = WorkflowGateRule{
				Name:               strings.TrimSpace(g.Name),
				From:               normalizeWorkflowMode(g.From),
				To:                 normalizeWorkflowMode(g.To),
				Types:              normalizeLowerSlice(g.Types),
				WhenParticipated:   normalizeModeSlice(g.WhenParticipated),
				InvalidatedByTypes: inv,
				Hint:               strings.TrimSpace(g.Hint),
			}
		}
	}
	return out
}

func canonicalizeWorkflowPolicy(wf WorkflowPolicy) WorkflowPolicy {
	out := normalizeWorkflowPolicy(wf)
	out.FinalReport.AllowedFrom = dedupeSorted(out.FinalReport.AllowedFrom)
	out.FinalReport.AllowEscalationFrom = dedupeSorted(out.FinalReport.AllowEscalationFrom)

	for i := range out.AllowedTransitions {
		out.AllowedTransitions[i].To = dedupeSorted(out.AllowedTransitions[i].To)
		out.AllowedTransitions[i].Types = dedupeSorted(out.AllowedTransitions[i].Types)
	}
	sort.Slice(out.AllowedTransitions, func(i, j int) bool {
		a, b := out.AllowedTransitions[i], out.AllowedTransitions[j]
		if a.From != b.From {
			return a.From < b.From
		}
		if ta, tb := strings.Join(a.To, ","), strings.Join(b.To, ","); ta != tb {
			return ta < tb
		}
		if tya, tyb := strings.Join(a.Types, ","), strings.Join(b.Types, ","); tya != tyb {
			return tya < tyb
		}
		return a.Hint < b.Hint
	})

	for i := range out.FinalReport.RequiredGates {
		out.FinalReport.RequiredGates[i].Types = dedupeSorted(out.FinalReport.RequiredGates[i].Types)
		out.FinalReport.RequiredGates[i].WhenParticipated = dedupeSorted(out.FinalReport.RequiredGates[i].WhenParticipated)
		out.FinalReport.RequiredGates[i].InvalidatedByTypes = dedupeSorted(effectiveGateInvalidators(out.FinalReport.RequiredGates[i]))
	}
	sort.Slice(out.FinalReport.RequiredGates, func(i, j int) bool {
		return out.FinalReport.RequiredGates[i].Name < out.FinalReport.RequiredGates[j].Name
	})
	return out
}

func normalizeWorkflowMode(raw string) string {
	norm := strings.ToLower(strings.TrimSpace(raw))
	if IsHumanTarget(norm) {
		return ModeHuman
	}
	return norm
}

func isWorkflowBypassSender(normMode string) bool {
	return normMode == ModeHuman || normMode == "user" || normMode == ModeAll || normMode == "qa"
}

func matchingTransitionRules(rules []WorkflowTransitionRule, fromMode string) []WorkflowTransitionRule {
	var matched []WorkflowTransitionRule
	for _, r := range rules {
		rf := normalizeWorkflowMode(r.From)
		if rf == fromMode || rf == "*" {
			matched = append(matched, r)
		}
	}
	return matched
}

func matchesModePattern(patterns []string, target string) bool {
	normTarget := normalizeWorkflowMode(target)
	for _, p := range patterns {
		np := normalizeWorkflowMode(p)
		if np == "*" || (normTarget != "" && np == normTarget) {
			return true
		}
	}
	return false
}

func matchesTypeList(allowed []string, t HandoffType) bool {
	if len(allowed) == 0 {
		return true
	}
	return containsFold(allowed, string(t))
}

func buildSuggestedRoutes(wf WorkflowPolicy, fromMode string) []string {
	return buildSuggestedRoutesFromRules(matchingTransitionRules(wf.AllowedTransitions, fromMode))
}

func buildSuggestedRoutesFromRules(rules []WorkflowTransitionRule) []string {
	var out []string
	for _, r := range rules {
		toList := normalizeModeSlice(r.To)
		if len(toList) == 0 {
			continue
		}
		types := normalizeLowerSlice(r.Types)
		for _, dest := range toList {
			entry := dest
			if len(types) > 0 {
				entry = fmt.Sprintf("%s (%s)", dest, strings.Join(types, "|"))
			}
			out = appendUniqueStrings(out, entry)
		}
	}
	return out
}

func collectRuleHints(rules []WorkflowTransitionRule) []string {
	var out []string
	for _, r := range rules {
		if h := strings.TrimSpace(r.Hint); h != "" {
			out = appendUniqueStrings(out, h)
		}
	}
	return out
}

func collectGateHints(gates []WorkflowGateRule) []string {
	var out []string
	for _, g := range gates {
		if h := strings.TrimSpace(g.Hint); h != "" {
			out = appendUniqueStrings(out, h)
		}
	}
	return out
}

func collectMissingGateDescriptions(gates []GateEvaluationStatus) []string {
	var missing []string
	for _, g := range gates {
		if !g.Applicable || g.Satisfied {
			continue
		}
		desc := g.Name
		if g.Invalidated {
			desc += " (invalidated)"
		}
		if g.Hint != "" {
			desc = fmt.Sprintf("%s: %s", desc, g.Hint)
		}
		missing = append(missing, desc)
	}
	return missing
}

func hasAnyMode(set map[string]struct{}, modes []string) bool {
	for _, m := range modes {
		if _, ok := set[normalizeWorkflowMode(m)]; ok {
			return true
		}
	}
	return false
}

func containsFold(slice []string, target string) bool {
	norm := strings.ToLower(strings.TrimSpace(target))
	for _, s := range slice {
		if strings.ToLower(strings.TrimSpace(s)) == norm {
			return true
		}
	}
	return false
}

func normalizeModeSlice(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	out := make([]string, 0, len(in))
	for _, s := range in {
		if norm := normalizeWorkflowMode(s); norm != "" {
			out = append(out, norm)
		}
	}
	return out
}

func normalizeLowerSlice(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	out := make([]string, 0, len(in))
	for _, s := range in {
		if norm := strings.ToLower(strings.TrimSpace(s)); norm != "" {
			out = append(out, norm)
		}
	}
	return out
}

func normalizeLowerSlicePreserveEmpty(in []string) []string {
	out := make([]string, 0, len(in))
	for _, s := range in {
		if norm := strings.ToLower(strings.TrimSpace(s)); norm != "" {
			out = append(out, norm)
		}
	}
	return out
}

func cloneStringSlice(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	out := make([]string, len(in))
	copy(out, in)
	return out
}

func dedupeSorted(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		if _, ok := seen[s]; ok {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}

func appendUniqueStrings(dst []string, items ...string) []string {
	for _, item := range items {
		exists := false
		for _, cur := range dst {
			if cur == item {
				exists = true
				break
			}
		}
		if !exists {
			dst = append(dst, item)
		}
	}
	return dst
}
