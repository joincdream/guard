package handoff

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

const (
	semanticsMaxModes            = 32
	semanticsMaxTitleRunes       = 80
	semanticsMaxRoleRunes        = 240
	semanticsMaxListItems        = 8
	semanticsMaxRoutingRules     = 10
	semanticsMaxEscalateItems    = 6
	semanticsMaxItemRunes        = 160
	semanticsMaxWakeupSummaryRun = 240
)

var modeSemanticsCloseTagRe = regexp.MustCompile(`(?i)</\s*mode_semantics\b[^>]*>`)

// BuiltinModeSemanticsPresets returns deep copies of the built-in selectable mode semantics presets.
func BuiltinModeSemanticsPresets() []ModeSemanticsPresetInfo {
	return []ModeSemanticsPresetInfo{
		{
			ID:          SemanticsPresetOff,
			Name:        "Off",
			Description: "Disable mode semantic layer injection.",
			Policy:      ModeSemanticsPolicy{},
		},
		{
			ID:          SemanticsPresetStandard4Mode,
			Name:        "Standard 4-Mode",
			Description: "Recommended 4-mode semantic specs (PLAN/DEV/TEST/REVIEW) aligned 1:1 with AG-17 standard-4mode.",
			Policy:      standard4ModeSemanticsPolicy(),
		},
	}
}

// LookupModeSemanticsPreset resolves a built-in mode semantics preset by case-insensitive ID.
func LookupModeSemanticsPreset(id string) (ModeSemanticsPresetInfo, bool) {
	norm := strings.ToLower(strings.TrimSpace(id))
	for _, p := range BuiltinModeSemanticsPresets() {
		if p.ID == norm {
			return p, true
		}
	}
	return ModeSemanticsPresetInfo{}, false
}

func standard4ModeSemanticsPolicy() ModeSemanticsPolicy {
	return ModeSemanticsPolicy{
		Modes: map[string]ModeSemanticSpec{
			"plan": {
				Title: "총괄 기획 · 계약 설계자",
				Role:  "요구사항 분석, 설계서 작성, PLAN 소유 계약(model.go/contract.go/contract/**) 동결, 최종 완료 보고 전담",
				Responsibilities: []string{
					"설계 문서 작성 및 사전 리뷰 조율",
					"계약 파일 동결 및 DEV 구현 위임",
					"REVIEW 최종 승인 수신 후 사용자(--to human) 최종 완료 보고",
				},
				ExitCriteria: []string{
					"설계서·계약 파일 동결 및 구문/포맷 검증 완료",
				},
				RoutingRules: []ModeRoutingGuidance{
					{When: "설계서 초안 또는 보완 완료 — 사전 설계 리뷰 필요", To: "review", Type: "review"},
					{When: "계약 동결 완료 — 프로덕션 구현 위임", To: "dev", Type: "task"},
					{When: "REVIEW 최종 승인 수신 완료 — 전 단계 최종 완료 보고", To: "human", Type: "review"},
				},
				EscalateToHumanWhen: []string{
					"비즈니스 요구사항 모호·아키텍처 트레이드오프 판단 필요",
					"단계별 커밋 체크포인트 승인 또는 외부 Blocker 발생",
				},
			},
			"dev": {
				Title: "클린룸 프로덕션 구현자",
				Role:  "동결된 계약과 설계서 기준으로 프로덕션 코드 구현 및 빌드·정적 검증 통과",
				Responsibilities: []string{
					"프로덕션 백엔드·프론트엔드·CLI 구현 (테스트·계약 파일 수정 금지)",
					"make build / make gate-fast / make lint-frontend 통과 확인",
				},
				ExitCriteria: []string{
					"빌드·린트·프론트엔드 계약 검사 0 오류",
				},
				RoutingRules: []ModeRoutingGuidance{
					{When: "구현 및 빌드·정적 검증 통과 — 단위·통합 테스트 검증 위임", To: "test", Type: "verify"},
					{When: "TEST 선행 중간 코드 리뷰 요청 필요", To: "review", Type: "review"},
					{When: "PLAN 소유 계약 파일 변경이 필요해 차단됨", To: "plan", Type: "review"},
					{When: "REVIEW의 코드 결함 수정 완료 또는 리뷰 질의 회신", To: "review", Type: "reply"},
				},
				EscalateToHumanWhen: []string{
					"외부 의존성 장애·권한 문제 등 구현 불가 Blocker 발생",
				},
			},
			"test": {
				Title: "블랙박스 품질 · 회귀 검증자",
				Role:  "설계서와 계약만 보고 정상·예외·경계·보안 테스트 작성 및 전체 테스트 게이트 실행",
				Responsibilities: []string{
					"블랙박스 단위·통합·E2E·동시성(-race) 테스트 작성 및 실행",
					"결함 발견 시 재현 절차·기대/실제 동작과 함께 DEV에 수정 요청",
				},
				ExitCriteria: []string{
					"신규 및 기존 회귀 테스트 100% 통과 (-race 포함)",
				},
				RoutingRules: []ModeRoutingGuidance{
					{When: "전체 테스트 및 품질 게이트 통과 — 최종 코드·테스트 리뷰 요청", To: "review", Type: "review"},
					{When: "구현 결함 또는 계약 불일치 발견 — 수정 요청", To: "dev", Type: "fix"},
				},
				EscalateToHumanWhen: []string{
					"테스트 실행 환경·인프라 자체의 외부 Blocker 발생",
				},
			},
			"review": {
				Title: "독립 아키텍처 · 보안 · 테스트 감사관",
				Role:  "설계서·계약·구현·테스트를 읽기 전용으로 감사하고 결정론적 게이트를 최종 판정",
				Responsibilities: []string{
					"P0/P1/P2 심각도 분류 리뷰 리포트 작성 (doc/review/**)",
					"억지 통과·계약 우회·보안/격리 위반·오버엔지니어링 감사",
				},
				ExitCriteria: []string{
					"리뷰 리포트 작성 및 전 결정론적 게이트 확인 완료",
				},
				RoutingRules: []ModeRoutingGuidance{
					{When: "DEV 요청 중간 코드 리뷰 승인(APPROVED) — TEST 진행을 위해 DEV로 회신", To: "dev", Type: "review"},
					{When: "TEST 포함 전 단계 최종 승인(APPROVED) — PLAN에 승인 회신 (직접 --to human 금지)", To: "plan", Type: "review"},
					{When: "설계서 보완·계약 수정 필요(CHANGES_REQUESTED)", To: "plan", Type: "fix"},
					{When: "프로덕션 코드 결함·린트/복잡도 위반 발견(CHANGES_REQUESTED)", To: "dev", Type: "fix"},
					{When: "테스트 누락·느슨한 단언·모범 사례 위반 발견(CHANGES_REQUESTED)", To: "test", Type: "fix"},
				},
				EscalateToHumanWhen: []string{
					"비즈니스 트레이드오프 또는 운영자 정책 판단 필요(DECISION_NEEDED)",
				},
			},
		},
	}
}

// ValidateModeSemantics validates mode names, token-budget bounds, and routing rule targets/types.
func ValidateModeSemantics(pol ModeSemanticsPolicy) error {
	if len(pol.Modes) > semanticsMaxModes {
		return fmt.Errorf("%w: modes count %d exceeds maximum %d", ErrInvalidItem, len(pol.Modes), semanticsMaxModes)
	}
	seen := make(map[string]string, len(pol.Modes))
	for rawMode, spec := range pol.Modes {
		mode := strings.ToLower(strings.TrimSpace(rawMode))
		if err := validateSemanticModeName(mode, rawMode); err != nil {
			return err
		}
		if prev, dup := seen[mode]; dup {
			return fmt.Errorf("%w: duplicate mode name %q (conflicts with %q)", ErrInvalidItem, rawMode, prev)
		}
		seen[mode] = rawMode
		if err := validateSingleModeSpec(mode, spec); err != nil {
			return err
		}
	}
	return nil
}

func validateSemanticModeName(mode, rawMode string) error {
	if mode == "" || !ValidSafeID(mode) {
		return fmt.Errorf("%w: invalid mode name %q", ErrInvalidItem, rawMode)
	}
	if mode == ModeAll || mode == "qa" || IsHumanTarget(mode) {
		return fmt.Errorf("%w: reserved mode name %q is not allowed in semantics", ErrInvalidItem, rawMode)
	}
	return nil
}

func validateSingleModeSpec(mode string, spec ModeSemanticSpec) error {
	if len([]rune(strings.TrimSpace(spec.Title))) > semanticsMaxTitleRunes {
		return fmt.Errorf("%w: modes.%s.title exceeds %d characters", ErrInvalidItem, mode, semanticsMaxTitleRunes)
	}
	role := strings.TrimSpace(spec.Role)
	if role == "" {
		return fmt.Errorf("%w: modes.%s.role is required", ErrInvalidItem, mode)
	}
	if len([]rune(role)) > semanticsMaxRoleRunes {
		return fmt.Errorf("%w: modes.%s.role exceeds %d characters", ErrInvalidItem, mode, semanticsMaxRoleRunes)
	}
	if err := validateBoundedStringList(mode, "responsibilities", spec.Responsibilities, semanticsMaxListItems); err != nil {
		return err
	}
	if err := validateBoundedStringList(mode, "exit_criteria", spec.ExitCriteria, semanticsMaxListItems); err != nil {
		return err
	}
	if err := validateBoundedStringList(mode, "escalate_to_human_when", spec.EscalateToHumanWhen, semanticsMaxEscalateItems); err != nil {
		return err
	}
	return validateRoutingGuidanceList(mode, spec.RoutingRules)
}

func validateBoundedStringList(mode, field string, items []string, maxCount int) error {
	if len(items) > maxCount {
		return fmt.Errorf("%w: modes.%s.%s count %d exceeds maximum %d", ErrInvalidItem, mode, field, len(items), maxCount)
	}
	for i, raw := range items {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			return fmt.Errorf("%w: modes.%s.%s[%d] must not be empty", ErrInvalidItem, mode, field, i)
		}
		if len([]rune(trimmed)) > semanticsMaxItemRunes {
			return fmt.Errorf("%w: modes.%s.%s[%d] exceeds %d characters", ErrInvalidItem, mode, field, i, semanticsMaxItemRunes)
		}
	}
	return nil
}

func validateRoutingGuidanceList(mode string, rules []ModeRoutingGuidance) error {
	if len(rules) > semanticsMaxRoutingRules {
		return fmt.Errorf("%w: modes.%s.routing_rules count %d exceeds maximum %d", ErrInvalidItem, mode, len(rules), semanticsMaxRoutingRules)
	}
	for i, r := range rules {
		when := strings.TrimSpace(r.When)
		if when == "" {
			return fmt.Errorf("%w: modes.%s.routing_rules[%d].when is required", ErrInvalidItem, mode, i)
		}
		if len([]rune(when)) > semanticsMaxItemRunes {
			return fmt.Errorf("%w: modes.%s.routing_rules[%d].when exceeds %d characters", ErrInvalidItem, mode, i, semanticsMaxItemRunes)
		}
		to := strings.ToLower(strings.TrimSpace(r.To))
		if to == "" || !ValidSafeID(to) {
			return fmt.Errorf("%w: modes.%s.routing_rules[%d].to %q is invalid", ErrInvalidItem, mode, i, r.To)
		}
		if rawType := strings.TrimSpace(r.Type); rawType != "" {
			if !ValidType(HandoffType(strings.ToLower(rawType))) {
				return fmt.Errorf("%w: modes.%s.routing_rules[%d].type %q is unsupported", ErrInvalidItem, mode, i, r.Type)
			}
		}
	}
	return nil
}

// LoadModeSemanticsFromYAML loads and validates the top-level `modes:` section from the
// first existing guard-policy.yaml candidate for workspaceRoot.
func LoadModeSemanticsFromYAML(workspaceRoot string) (ModeSemanticsPolicy, bool, error) {
	candidates := baseTrustPolicyCandidates(workspaceRoot)
	for _, p := range candidates {
		data, err := os.ReadFile(p)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return ModeSemanticsPolicy{}, false, fmt.Errorf("read mode semantics %s: %w", p, err)
		}
		var raw struct {
			Modes map[string]ModeSemanticSpec `yaml:"modes"`
		}
		if err := yaml.Unmarshal(data, &raw); err != nil {
			return ModeSemanticsPolicy{}, false, fmt.Errorf("parse mode semantics %s: %w", p, err)
		}
		if raw.Modes == nil {
			return ModeSemanticsPolicy{}, false, nil
		}
		pol := ModeSemanticsPolicy{Modes: raw.Modes}
		if err := ValidateModeSemantics(pol); err != nil {
			return ModeSemanticsPolicy{}, false, fmt.Errorf("invalid mode semantics in %s: %w", p, err)
		}
		return normalizeModeSemanticsPolicy(pol), true, nil
	}
	return ModeSemanticsPolicy{}, false, nil
}

// FormatModeSemanticsYAML renders pol as a deterministic top-level `modes:` YAML snippet.
func FormatModeSemanticsYAML(pol ModeSemanticsPolicy) (string, error) {
	if err := ValidateModeSemantics(pol); err != nil {
		return "", err
	}
	norm := normalizeModeSemanticsPolicy(pol)
	wrapper := struct {
		Modes map[string]ModeSemanticSpec `yaml:"modes,omitempty"`
	}{
		Modes: norm.Modes,
	}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(wrapper); err != nil {
		_ = enc.Close()
		return "", fmt.Errorf("marshal mode semantics yaml: %w", err)
	}
	if err := enc.Close(); err != nil {
		return "", fmt.Errorf("close mode semantics yaml encoder: %w", err)
	}
	return buf.String(), nil
}

// ModeSemanticsEqual reports whether two ModeSemanticsPolicy values are semantically equal.
func ModeSemanticsEqual(a, b ModeSemanticsPolicy) bool {
	na := normalizeModeSemanticsPolicy(a)
	nb := normalizeModeSemanticsPolicy(b)
	if len(na.Modes) != len(nb.Modes) {
		return false
	}
	for k, sa := range na.Modes {
		sb, ok := nb.Modes[k]
		if !ok || !modeSpecEqual(sa, sb) {
			return false
		}
	}
	return true
}

func modeSpecEqual(a, b ModeSemanticSpec) bool {
	if a.Title != b.Title || a.Role != b.Role {
		return false
	}
	if !equalStringSlices(a.Responsibilities, b.Responsibilities) ||
		!equalStringSlices(a.ExitCriteria, b.ExitCriteria) ||
		!equalStringSlices(a.EscalateToHumanWhen, b.EscalateToHumanWhen) {
		return false
	}
	if len(a.RoutingRules) != len(b.RoutingRules) {
		return false
	}
	for i := range a.RoutingRules {
		if a.RoutingRules[i] != b.RoutingRules[i] {
			return false
		}
	}
	return true
}

// MergeKnownModes returns the deduplicated union of ruleModes and modes declared in sem.
func MergeKnownModes(ruleModes []string, sem ModeSemanticsPolicy) []string {
	seen := make(map[string]struct{}, len(ruleModes)+len(sem.Modes))
	out := make([]string, 0, len(ruleModes)+len(sem.Modes))
	add := func(raw string) {
		norm := strings.ToLower(strings.TrimSpace(raw))
		if norm == "" || norm == ModeAll || norm == "qa" || IsHumanTarget(norm) {
			return
		}
		if _, ok := seen[norm]; ok {
			return
		}
		seen[norm] = struct{}{}
		out = append(out, norm)
	}
	for _, m := range ruleModes {
		add(m)
	}
	for _, m := range sortedModeKeys(sem.Modes) {
		add(m)
	}
	return out
}

// ResolveKnownModes merges ruleModes with active mode semantics for workspaceRoot without
// creating .guard/state.db when it does not already exist (AG-7 Read-Only Vault safety).
func ResolveKnownModes(ctx context.Context, workspaceRoot string, ruleModes []string) []string {
	ws := strings.TrimSpace(workspaceRoot)
	if ws == "" {
		return MergeKnownModes(ruleModes, ModeSemanticsPolicy{})
	}
	var semStore ModeSemanticsStore
	var closeFn func()
	dbPath := filepath.Join(ws, ".guard", "state.db")
	if info, err := os.Stat(dbPath); err == nil && !info.IsDir() {
		if store, openErr := NewSQLiteStore(dbPath); openErr == nil {
			if ms, ok := store.(ModeSemanticsStore); ok {
				semStore = ms
			}
			closeFn = func() { _ = store.Close() }
		}
	}
	if closeFn != nil {
		defer closeFn()
	}
	eff, err := resolveEffectiveModeSemantics(ctx, semStore, ws, false)
	if err != nil {
		return MergeKnownModes(ruleModes, ModeSemanticsPolicy{})
	}
	return MergeKnownModes(ruleModes, eff.Policy)
}

// CheckSemanticsWorkflowConflicts detects routing guidance rules in sem that are blocked by wf.
// For --to human routing rules, only allowed_from and allowed_transitions denials are reported
// (unsatisfied required_gates before thread execution are excluded to prevent false positives).
func CheckSemanticsWorkflowConflicts(sem ModeSemanticsPolicy, wf WorkflowPolicy) []SemanticsWorkflowConflict {
	if sem.IsEmpty() || wf.IsEmpty() {
		return nil
	}
	var conflicts []SemanticsWorkflowConflict
	for _, fromMode := range sortedModeKeys(sem.Modes) {
		spec := sem.Modes[fromMode]
		for _, r := range spec.RoutingRules {
			toMode := normalizeWorkflowMode(r.To)
			ht := HandoffType(strings.ToLower(strings.TrimSpace(r.Type)))
			if ht == "" {
				ht = TypeReview
			}
			res := EvaluateWorkflowGuardDetailed(wf, WorkflowEvalInput{
				FromMode: fromMode,
				ToMode:   toMode,
				Type:     ht,
			})
			if res.Allowed {
				continue
			}
			if IsHumanTarget(toMode) && res.ViolationCode == ViolationMissingRequiredGates {
				continue
			}
			conflicts = append(conflicts, SemanticsWorkflowConflict{
				FromMode:      fromMode,
				ToMode:        toMode,
				HandoffType:   string(ht),
				When:          strings.TrimSpace(r.When),
				ViolationCode: res.ViolationCode,
				Reason:        res.Reason,
			})
		}
	}
	return conflicts
}

// BuildModeSemanticsPromptContext builds recipient-scoped semantic context including peer mode summaries.
func BuildModeSemanticsPromptContext(pol ModeSemanticsPolicy, version int, source, presetID, recipientMode string) ModeSemanticsPromptContext {
	if pol.IsEmpty() {
		return ModeSemanticsPromptContext{}
	}
	normMode := normalizeWorkflowMode(recipientMode)
	if normMode == "" || IsHumanTarget(normMode) {
		return ModeSemanticsPromptContext{}
	}
	norm := normalizeModeSemanticsPolicy(pol)
	var current *ModeSemanticSpec
	if spec, ok := norm.Modes[normMode]; ok {
		copied := cloneModeSemanticSpec(spec)
		current = &copied
	}

	peers := make([]PeerModeSummary, 0, len(norm.Modes))
	for _, m := range sortedModeKeys(norm.Modes) {
		if m == normMode {
			continue
		}
		sp := norm.Modes[m]
		peers = append(peers, PeerModeSummary{
			Mode:  m,
			Title: sp.Title,
			Role:  sp.Role,
		})
	}
	if current == nil && len(peers) == 0 {
		return ModeSemanticsPromptContext{}
	}

	ctx := ModeSemanticsPromptContext{
		Enabled:       true,
		Version:       version,
		Source:        strings.TrimSpace(source),
		PresetID:      strings.TrimSpace(presetID),
		RecipientMode: normMode,
		CurrentSpec:   current,
		PeerModes:     peers,
	}
	ctx.SummaryLine = buildSemanticsSummaryLine(ctx)
	return ctx
}

func buildSemanticsSummaryLine(ctx ModeSemanticsPromptContext) string {
	if ctx.CurrentSpec == nil {
		return ""
	}
	head := strings.TrimSpace(ctx.CurrentSpec.Title)
	if head == "" {
		head = strings.TrimSpace(ctx.CurrentSpec.Role)
	}
	parts := []string{head}
	if len(ctx.CurrentSpec.RoutingRules) > 0 {
		routes := make([]string, 0, len(ctx.CurrentSpec.RoutingRules))
		for _, r := range ctx.CurrentSpec.RoutingRules {
			label := truncateRunes(strings.TrimSpace(r.When), 24)
			dest := r.To
			if r.Type != "" {
				dest = fmt.Sprintf("%s(%s)", r.To, r.Type)
			}
			routes = append(routes, fmt.Sprintf("%s->%s", label, dest))
			if len(routes) >= 4 {
				break
			}
		}
		parts = append(parts, "라우팅: "+strings.Join(routes, ", "))
	}
	raw := sanitizeTerminalPrompt(strings.Join(parts, " | "))
	return truncateRunes(raw, semanticsMaxWakeupSummaryRun)
}

// RenderModeSemanticsBlock renders the <mode_semantics ...> XML/Markdown block injected into Envelope templates.
func RenderModeSemanticsBlock(ctx ModeSemanticsPromptContext) string {
	if !ctx.Enabled {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "<mode_semantics source=\"%s\" version=\"v%d\" mode=\"%s\">\n",
		escapeSemanticsInline(ctx.Source), ctx.Version, escapeSemanticsInline(ctx.RecipientMode))
	if ctx.CurrentSpec != nil {
		writeCurrentSpecBlock(&b, *ctx.CurrentSpec)
	}
	if len(ctx.PeerModes) > 0 {
		b.WriteString("- 워크스페이스 타 모드 요약:\n")
		for _, p := range ctx.PeerModes {
			if p.Title != "" {
				fmt.Fprintf(&b, "  - `%s` (%s): %s\n", p.Mode, escapeSemanticsBody(p.Title), escapeSemanticsBody(p.Role))
			} else {
				fmt.Fprintf(&b, "  - `%s`: %s\n", p.Mode, escapeSemanticsBody(p.Role))
			}
		}
	}
	b.WriteString("</mode_semantics>")
	return b.String()
}

func writeCurrentSpecBlock(b *strings.Builder, spec ModeSemanticSpec) {
	if spec.Title != "" {
		fmt.Fprintf(b, "- 역할: %s — %s\n", escapeSemanticsBody(spec.Title), escapeSemanticsBody(spec.Role))
	} else {
		fmt.Fprintf(b, "- 역할: %s\n", escapeSemanticsBody(spec.Role))
	}
	writeSemanticsBulletSection(b, "책임", spec.Responsibilities)
	writeSemanticsBulletSection(b, "완료 조건", spec.ExitCriteria)
	if len(spec.RoutingRules) > 0 {
		b.WriteString("- 상황별 핸드오프 기준:\n")
		for _, r := range spec.RoutingRules {
			if r.Type != "" {
				fmt.Fprintf(b, "  - %s → `--to %s --type %s`\n", escapeSemanticsBody(r.When), escapeSemanticsInline(r.To), escapeSemanticsInline(r.Type))
			} else {
				fmt.Fprintf(b, "  - %s → `--to %s`\n", escapeSemanticsBody(r.When), escapeSemanticsInline(r.To))
			}
		}
	}
	writeSemanticsBulletSection(b, "사람 에스컬레이션(`--to human --escalate`) 기준", spec.EscalateToHumanWhen)
}

func writeSemanticsBulletSection(b *strings.Builder, heading string, items []string) {
	if len(items) == 0 {
		return
	}
	fmt.Fprintf(b, "- %s:\n", heading)
	for _, it := range items {
		fmt.Fprintf(b, "  - %s\n", escapeSemanticsBody(it))
	}
}

func escapeSemanticsBody(s string) string {
	escaped := modeSemanticsCloseTagRe.ReplaceAllString(s, "&lt;/mode_semantics&gt;")
	return envelopeMarkerRe.ReplaceAllString(escaped, "[GUARD_HANDOFF_ENVELOPE]:")
}

func escapeSemanticsInline(s string) string {
	return strings.ReplaceAll(sanitizeTerminalPrompt(escapeSemanticsBody(s)), `"`, `'`)
}

// --- LocalModeSemanticsClient (Daemon-Ready Port Implementation) ---

type localModeSemanticsClient struct {
	store         Store
	semStore      ModeSemanticsStore
	wfStore       WorkflowStore
	workspaceRoot string
}

var _ ModeSemanticsClient = (*localModeSemanticsClient)(nil)

// NewLocalModeSemanticsClient constructs a local SQLite+YAML ModeSemanticsClient.
// If semStore is nil and store implements ModeSemanticsStore, it is extracted automatically.
// Both store and semStore may be nil for Read-Only YAML lookup and preview (AG-7 Vault safety).
func NewLocalModeSemanticsClient(store Store, semStore ModeSemanticsStore, workspaceRoot string) (ModeSemanticsClient, error) {
	if semStore == nil && store != nil {
		if ms, ok := store.(ModeSemanticsStore); ok {
			semStore = ms
		}
	}
	var wfStore WorkflowStore
	if store != nil {
		if ws, ok := store.(WorkflowStore); ok {
			wfStore = ws
		}
	}
	if wfStore == nil && semStore != nil {
		if ws, ok := semStore.(WorkflowStore); ok {
			wfStore = ws
		}
	}
	return &localModeSemanticsClient{
		store:         store,
		semStore:      semStore,
		wfStore:       wfStore,
		workspaceRoot: strings.TrimSpace(workspaceRoot),
	}, nil
}

func (c *localModeSemanticsClient) GetEffective(ctx context.Context) (EffectiveModeSemantics, error) {
	return resolveEffectiveModeSemantics(ctx, c.semStore, c.workspaceRoot, true)
}

func resolveEffectiveModeSemantics(ctx context.Context, semStore ModeSemanticsStore, workspaceRoot string, checkDrift bool) (EffectiveModeSemantics, error) {
	if semStore != nil {
		rec, err := semStore.GetModeSemanticsConfig(ctx)
		if err != nil {
			return EffectiveModeSemantics{}, err
		}
		if rec != nil {
			drift := false
			if checkDrift {
				drift = detectSemanticsYAMLDrift(workspaceRoot, rec.Policy)
			}
			ts := rec.UpdatedAt.UTC()
			return EffectiveModeSemantics{
				Source:    SemanticsSourceDB,
				Version:   rec.Version,
				PresetID:  rec.PresetID,
				Policy:    normalizeModeSemanticsPolicy(rec.Policy),
				YAMLDrift: drift,
				UpdatedBy: rec.UpdatedBy,
				Note:      rec.Note,
				UpdatedAt: &ts,
			}, nil
		}
	}

	yamlPol, found, err := LoadModeSemanticsFromYAML(workspaceRoot)
	if err != nil {
		return EffectiveModeSemantics{}, err
	}
	if found {
		return EffectiveModeSemantics{
			Source:   SemanticsSourceYAML,
			Version:  0,
			PresetID: detectMatchingSemanticsPresetID(yamlPol),
			Policy:   yamlPol,
		}, nil
	}
	return EffectiveModeSemantics{
		Source:  SemanticsSourceNone,
		Version: 0,
	}, nil
}

func detectSemanticsYAMLDrift(workspaceRoot string, dbPol ModeSemanticsPolicy) bool {
	yamlPol, found, err := LoadModeSemanticsFromYAML(workspaceRoot)
	if err != nil {
		return true
	}
	if !found {
		return false
	}
	return !ModeSemanticsEqual(dbPol, yamlPol)
}

func (c *localModeSemanticsClient) GetYAMLBaseline() (ModeSemanticsPolicy, bool, error) {
	return LoadModeSemanticsFromYAML(c.workspaceRoot)
}

func (c *localModeSemanticsClient) Save(ctx context.Context, presetID string, pol ModeSemanticsPolicy, actor, note string) (ModeSemanticsConfigRecord, error) {
	if c.semStore == nil {
		return ModeSemanticsConfigRecord{}, fmt.Errorf("%w: mode semantics store is not initialized", ErrInvalidItem)
	}
	if err := ValidateModeSemantics(pol); err != nil {
		return ModeSemanticsConfigRecord{}, err
	}
	norm := normalizeModeSemanticsPolicy(pol)
	pid := strings.ToLower(strings.TrimSpace(presetID))
	if pid == "" {
		pid = SemanticsPresetCustom
	}
	cleanActor := strings.TrimSpace(actor)
	if cleanActor == "" {
		cleanActor = "user"
	}
	return c.semStore.SaveModeSemanticsConfig(ctx, pid, norm, cleanActor, strings.TrimSpace(note))
}

func (c *localModeSemanticsClient) ApplyPreset(ctx context.Context, presetID, actor, note string) (ModeSemanticsConfigRecord, error) {
	preset, ok := LookupModeSemanticsPreset(presetID)
	if !ok {
		return ModeSemanticsConfigRecord{}, fmt.Errorf("%w: unknown mode semantics preset %q", ErrInvalidItem, presetID)
	}
	cleanNote := strings.TrimSpace(note)
	if cleanNote == "" {
		cleanNote = fmt.Sprintf("apply preset %s", preset.ID)
	}
	return c.Save(ctx, preset.ID, preset.Policy, actor, cleanNote)
}

func (c *localModeSemanticsClient) ResetToYAML(ctx context.Context) (EffectiveModeSemantics, error) {
	if c.semStore == nil {
		return EffectiveModeSemantics{}, fmt.Errorf("%w: mode semantics store is not initialized", ErrInvalidItem)
	}
	if err := c.semStore.ClearModeSemanticsConfig(ctx); err != nil {
		return EffectiveModeSemantics{}, err
	}
	return c.GetEffective(ctx)
}

func (c *localModeSemanticsClient) ImportFromYAML(ctx context.Context, actor, note string) (ModeSemanticsConfigRecord, error) {
	if c.semStore == nil {
		return ModeSemanticsConfigRecord{}, fmt.Errorf("%w: mode semantics store is not initialized", ErrInvalidItem)
	}
	yamlPol, found, err := LoadModeSemanticsFromYAML(c.workspaceRoot)
	if err != nil {
		return ModeSemanticsConfigRecord{}, err
	}
	if !found {
		return ModeSemanticsConfigRecord{}, fmt.Errorf("%w: no modes section found in guard-policy.yaml", ErrNotFound)
	}
	presetID := detectMatchingSemanticsPresetID(yamlPol)
	if presetID == "" {
		presetID = SemanticsPresetCustom
	}
	cleanNote := strings.TrimSpace(note)
	if cleanNote == "" {
		cleanNote = "import from guard-policy.yaml"
	}
	return c.Save(ctx, presetID, yamlPol, actor, cleanNote)
}

func (c *localModeSemanticsClient) ExportYAML(ctx context.Context) (string, error) {
	eff, err := c.GetEffective(ctx)
	if err != nil {
		return "", err
	}
	return FormatModeSemanticsYAML(eff.Policy)
}

func (c *localModeSemanticsClient) CheckWorkflowConflicts(ctx context.Context, wf WorkflowPolicy) ([]SemanticsWorkflowConflict, EffectiveModeSemantics, error) {
	eff, err := c.GetEffective(ctx)
	if err != nil {
		return nil, EffectiveModeSemantics{}, err
	}
	if wf.IsEmpty() {
		if wfEff, wfErr := resolveEffectiveWorkflowPolicy(ctx, c.wfStore, c.workspaceRoot, false); wfErr == nil {
			wf = wfEff.Policy
		}
	}
	return CheckSemanticsWorkflowConflicts(eff.Policy, wf), eff, nil
}

func (c *localModeSemanticsClient) PreviewPrompt(ctx context.Context, recipientMode string) (ModeSemanticsPreview, error) {
	eff, err := c.GetEffective(ctx)
	if err != nil {
		return ModeSemanticsPreview{}, err
	}
	normMode := normalizeWorkflowMode(recipientMode)
	pctx := BuildModeSemanticsPromptContext(eff.Policy, eff.Version, eff.Source, eff.PresetID, normMode)
	return ModeSemanticsPreview{
		Mode:          normMode,
		Enabled:       pctx.Enabled,
		Source:        eff.Source,
		Version:       eff.Version,
		PresetID:      eff.PresetID,
		EnvelopeBlock: RenderModeSemanticsBlock(pctx),
		WakeupSummary: pctx.SummaryLine,
		PromptContext: pctx,
	}, nil
}

func (c *localModeSemanticsClient) ListRevisions(ctx context.Context, limit int) ([]ModeSemanticsRevision, error) {
	if c.semStore == nil {
		return []ModeSemanticsRevision{}, nil
	}
	return c.semStore.ListModeSemanticsRevisions(ctx, limit)
}

func (c *localModeSemanticsClient) Rollback(ctx context.Context, targetVersion int, actor, note string) (ModeSemanticsConfigRecord, error) {
	if c.semStore == nil {
		return ModeSemanticsConfigRecord{}, fmt.Errorf("%w: mode semantics store is not initialized", ErrInvalidItem)
	}
	cleanActor := strings.TrimSpace(actor)
	if cleanActor == "" {
		cleanActor = "user"
	}
	return c.semStore.RollbackModeSemanticsConfig(ctx, targetVersion, cleanActor, strings.TrimSpace(note))
}

// --- Internal normalization helpers ---

func detectMatchingSemanticsPresetID(pol ModeSemanticsPolicy) string {
	for _, preset := range BuiltinModeSemanticsPresets() {
		if ModeSemanticsEqual(pol, preset.Policy) {
			return preset.ID
		}
	}
	return ""
}

func normalizeModeSemanticsPolicy(pol ModeSemanticsPolicy) ModeSemanticsPolicy {
	if len(pol.Modes) == 0 {
		return ModeSemanticsPolicy{}
	}
	out := make(map[string]ModeSemanticSpec, len(pol.Modes))
	for rawMode, spec := range pol.Modes {
		mode := strings.ToLower(strings.TrimSpace(rawMode))
		if mode == "" {
			continue
		}
		out[mode] = normalizeModeSemanticSpec(spec)
	}
	if len(out) == 0 {
		return ModeSemanticsPolicy{}
	}
	return ModeSemanticsPolicy{Modes: out}
}

func normalizeModeSemanticSpec(spec ModeSemanticSpec) ModeSemanticSpec {
	var routes []ModeRoutingGuidance
	if len(spec.RoutingRules) > 0 {
		routes = make([]ModeRoutingGuidance, 0, len(spec.RoutingRules))
		for _, r := range spec.RoutingRules {
			routes = append(routes, ModeRoutingGuidance{
				When: strings.TrimSpace(r.When),
				To:   normalizeWorkflowMode(r.To),
				Type: strings.ToLower(strings.TrimSpace(r.Type)),
			})
		}
	}
	return ModeSemanticSpec{
		Title:               strings.TrimSpace(spec.Title),
		Role:                strings.TrimSpace(spec.Role),
		Responsibilities:    cleanStringSlice(spec.Responsibilities),
		ExitCriteria:        cleanStringSlice(spec.ExitCriteria),
		RoutingRules:        routes,
		EscalateToHumanWhen: cleanStringSlice(spec.EscalateToHumanWhen),
	}
}

func cloneModeSemanticSpec(spec ModeSemanticSpec) ModeSemanticSpec {
	var routes []ModeRoutingGuidance
	if len(spec.RoutingRules) > 0 {
		routes = make([]ModeRoutingGuidance, len(spec.RoutingRules))
		copy(routes, spec.RoutingRules)
	}
	return ModeSemanticSpec{
		Title:               spec.Title,
		Role:                spec.Role,
		Responsibilities:    cloneStringSlice(spec.Responsibilities),
		ExitCriteria:        cloneStringSlice(spec.ExitCriteria),
		RoutingRules:        routes,
		EscalateToHumanWhen: cloneStringSlice(spec.EscalateToHumanWhen),
	}
}

func sortedModeKeys(modes map[string]ModeSemanticSpec) []string {
	keys := make([]string, 0, len(modes))
	for k := range modes {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
