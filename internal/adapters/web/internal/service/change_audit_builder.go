package service

import (
	"path/filepath"
	"sort"
	"strings"

	"guard/internal/adapters/web/contract/schema"
	"guard/internal/core"
)

func buildChangeAudit(
	gitDiff schema.GitDiffStat,
	msgs []schema.Message,
	activeSessions []schema.SessionView,
) *schema.ChangeAuditSummary {
	if !gitDiff.Available {
		return &schema.ChangeAuditSummary{
			Available: false,
			Files:     []schema.ChangeAuditFile{},
		}
	}

	targetPatterns := collectThreadTargetPatterns(msgs)
	hasTargets := len(targetPatterns) > 0
	rawStats := resolveAuditFileStats(gitDiff)

	files := make([]schema.ChangeAuditFile, 0, len(rawStats))
	var unrelatedUntracked []schema.ChangeAuditFile
	riskSet := make(map[schema.ChangeAuditRiskTag]bool)
	var inTargetsCount, outOfTargetsCount, highRiskCount, totalAdd, totalDel int

	for _, st := range rawStats {
		af, ok := buildAuditFile(st, hasTargets, targetPatterns)
		if !ok {
			continue
		}
		if st.Status == "?" && (!hasTargets || !af.InTargets) {
			unrelatedUntracked = append(unrelatedUntracked, af)
			continue
		}
		for _, tag := range af.RiskTags {
			riskSet[tag] = true
		}
		switch af.Group {
		case schema.ChangeAuditGroupOutOfTargets:
			outOfTargetsCount++
		case schema.ChangeAuditGroupHighRisk:
			highRiskCount++
			inTargetsCount++
		default:
			inTargetsCount++
		}
		totalAdd += af.Additions
		totalDel += af.Deletions
		files = append(files, af)
	}

	sort.Slice(files, func(i, j int) bool {
		if ri, rj := auditGroupRank(files[i].Group), auditGroupRank(files[j].Group); ri != rj {
			return ri < rj
		}
		return files[i].Path < files[j].Path
	})
	sort.Slice(unrelatedUntracked, func(i, j int) bool {
		return unrelatedUntracked[i].Path < unrelatedUntracked[j].Path
	})

	return &schema.ChangeAuditSummary{
		Available:               true,
		HasTargets:              hasTargets,
		TargetPatterns:          targetPatterns,
		TotalFiles:              len(files),
		InTargetsCount:          inTargetsCount,
		OutOfTargetsCount:       outOfTargetsCount,
		HighRiskCount:           highRiskCount,
		TotalAdditions:          totalAdd,
		TotalDeletions:          totalDel,
		RiskTags:                orderedAuditRiskTags(riskSet),
		Files:                   files,
		UnrelatedUntrackedCount: len(unrelatedUntracked),
		UnrelatedUntrackedFiles: unrelatedUntracked,
		VerificationEvidence:    extractVerificationEvidence(msgs, activeSessions),
	}
}

func resolveAuditFileStats(gitDiff schema.GitDiffStat) []schema.GitDiffFileStat {
	if len(gitDiff.FileStats) > 0 {
		return gitDiff.FileStats
	}
	out := make([]schema.GitDiffFileStat, 0, len(gitDiff.Files))
	for _, p := range gitDiff.Files {
		trimmed := strings.TrimSpace(p)
		if trimmed == "" {
			continue
		}
		out = append(out, schema.GitDiffFileStat{
			Path:   filepath.ToSlash(trimmed),
			Status: "M",
		})
	}
	return out
}

func buildAuditFile(
	st schema.GitDiffFileStat,
	hasTargets bool,
	targetPatterns []string,
) (schema.ChangeAuditFile, bool) {
	cleanPath := strings.TrimPrefix(filepath.ToSlash(filepath.Clean(strings.TrimSpace(st.Path))), "./")
	if cleanPath == "" || cleanPath == "." {
		return schema.ChangeAuditFile{}, false
	}
	oldPath := strings.TrimSpace(st.OldPath)
	if oldPath != "" {
		oldPath = strings.TrimPrefix(filepath.ToSlash(filepath.Clean(oldPath)), "./")
	}

	inTargets := !hasTargets || matchesAnyTargetPattern(cleanPath, targetPatterns)
	riskTags := classifyAuditRiskTags(cleanPath, st.Status, st.Additions, st.Deletions)

	group := schema.ChangeAuditGroupInTargets
	switch {
	case hasTargets && !inTargets:
		group = schema.ChangeAuditGroupOutOfTargets
	case len(riskTags) > 0:
		group = schema.ChangeAuditGroupHighRisk
	}

	return schema.ChangeAuditFile{
		Path:      cleanPath,
		OldPath:   oldPath,
		Status:    st.Status,
		Additions: st.Additions,
		Deletions: st.Deletions,
		Binary:    st.Binary,
		InTargets: inTargets,
		Group:     group,
		Role:      classifyChangeRole(cleanPath),
		RiskTags:  riskTags,
	}, true
}

func orderedAuditRiskTags(riskSet map[schema.ChangeAuditRiskTag]bool) []schema.ChangeAuditRiskTag {
	ordered := make([]schema.ChangeAuditRiskTag, 0, len(riskSet))
	for _, candidate := range []schema.ChangeAuditRiskTag{
		schema.ChangeAuditRiskContract,
		schema.ChangeAuditRiskPolicy,
		schema.ChangeAuditRiskTokens,
		schema.ChangeAuditRiskDependency,
		schema.ChangeAuditRiskTestDeleted,
		schema.ChangeAuditRiskMassDeletion,
	} {
		if riskSet[candidate] {
			ordered = append(ordered, candidate)
		}
	}
	return ordered
}

func collectThreadTargetPatterns(msgs []schema.Message) []string {
	seen := make(map[string]bool)
	var out []string
	for _, msg := range msgs {
		for _, raw := range msg.Targets {
			p := strings.TrimSpace(raw)
			if p == "" || seen[p] {
				continue
			}
			seen[p] = true
			out = append(out, p)
		}
	}
	return out
}

func matchesAnyTargetPattern(cleanPath string, patterns []string) bool {
	for _, pat := range patterns {
		if core.MatchPattern(cleanPath, pat) {
			return true
		}
	}
	return false
}

func classifyAuditRiskTags(slashPath, status string, additions, deletions int) []schema.ChangeAuditRiskTag {
	lower := strings.ToLower(strings.TrimSpace(slashPath))
	base := filepath.Base(lower)
	isDeleted := strings.EqualFold(strings.TrimSpace(status), "D")
	var tags []schema.ChangeAuditRiskTag

	if isContractAuditPath(lower, base) {
		tags = append(tags, schema.ChangeAuditRiskContract)
	}
	if isPolicyAuditPath(lower, base) {
		tags = append(tags, schema.ChangeAuditRiskPolicy)
	}
	if strings.HasSuffix(lower, "web/src/styles/tokens.css") || base == "tokens.css" {
		tags = append(tags, schema.ChangeAuditRiskTokens)
	}
	if isDependencyAuditFile(base) {
		tags = append(tags, schema.ChangeAuditRiskDependency)
	}
	if isAuditTestFile(lower, base) && isDeleted {
		tags = append(tags, schema.ChangeAuditRiskTestDeleted)
	}
	if (deletions >= 100 && deletions > additions*2) || (isDeleted && deletions >= 50) {
		tags = append(tags, schema.ChangeAuditRiskMassDeletion)
	}
	return tags
}

func isContractAuditPath(lower, base string) bool {
	return strings.Contains(lower, "/contract/") ||
		strings.HasPrefix(lower, "contract/") ||
		strings.HasPrefix(lower, "web/src/contract/") ||
		base == "model.go" ||
		base == "contract.go" ||
		base == "contract_check_test.go"
}

func isPolicyAuditPath(lower, base string) bool {
	return base == "guard-policy.yaml" ||
		strings.HasPrefix(lower, ".agents/") ||
		strings.HasPrefix(lower, ".claude/") ||
		strings.HasPrefix(lower, ".gemini/")
}

func isDependencyAuditFile(base string) bool {
	switch base {
	case "go.mod", "go.sum", "package.json", "package-lock.json", "pnpm-lock.yaml", "yarn.lock":
		return true
	default:
		return false
	}
}

func isAuditTestFile(lowerPath, base string) bool {
	return strings.HasSuffix(base, "_test.go") ||
		strings.HasSuffix(base, ".test.ts") ||
		strings.HasSuffix(base, ".spec.ts") ||
		strings.HasSuffix(base, ".test.js") ||
		strings.HasSuffix(base, ".spec.js") ||
		strings.HasPrefix(lowerPath, "test/") ||
		strings.Contains(lowerPath, "/test/")
}

func classifyChangeRole(slashPath string) schema.ChangeAuditRole {
	lower := strings.ToLower(strings.TrimSpace(slashPath))
	base := filepath.Base(lower)

	if isAuditTestFile(lower, base) {
		return schema.ChangeAuditRoleTest
	}
	if strings.HasPrefix(lower, "doc/") ||
		strings.HasPrefix(lower, "docs/") ||
		strings.HasSuffix(base, ".md") ||
		base == "license" {
		return schema.ChangeAuditRoleDocs
	}
	switch {
	case strings.HasSuffix(base, ".yaml"),
		strings.HasSuffix(base, ".yml"),
		strings.HasSuffix(base, ".json"),
		strings.HasSuffix(base, ".toml"),
		base == "makefile",
		base == "go.mod",
		base == "go.sum",
		strings.HasPrefix(base, "eslint.config."),
		strings.HasPrefix(base, "vite.config."),
		strings.HasPrefix(base, "tsconfig."):
		return schema.ChangeAuditRoleConfig
	default:
		return schema.ChangeAuditRoleProduction
	}
}

func auditGroupRank(g schema.ChangeAuditGroup) int {
	switch g {
	case schema.ChangeAuditGroupOutOfTargets:
		return 0
	case schema.ChangeAuditGroupHighRisk:
		return 1
	default:
		return 2
	}
}

type evidenceRule struct {
	category string
	label    string
	keywords []string
}

var verificationEvidenceRules = []evidenceRule{
	{category: "build", label: "빌드", keywords: []string{"make build", "make build-web", "go build", "npm run build", "vite build"}},
	{category: "lint", label: "린트", keywords: []string{"make lint", "lint-frontend", "lint-web", "golangci-lint", "eslint", "vue-tsc", "go vet", "make vet"}},
	{category: "contract", label: "계약 검사", keywords: []string{"contract-check", "contract-check-frontend", "contract-check-web"}},
	{category: "test", label: "테스트", keywords: []string{"make test", "test-frontend", "go test", "vitest", "make review-web"}},
	{category: "gate", label: "품질 게이트", keywords: []string{"make gate", "gate-fast", "gate-full"}},
}

type evidenceKey struct {
	category string
	source   string
}

type evidenceRecorder func(category, label, cmd, status, source string)

func extractVerificationEvidence(
	msgs []schema.Message,
	activeSessions []schema.SessionView,
) []schema.VerificationEvidenceItem {
	found := make(map[evidenceKey]schema.VerificationEvidenceItem)
	record := func(category, label, cmd, status, source string) {
		k := evidenceKey{category: category, source: source}
		if prev, exists := found[k]; exists && (prev.Status == "passed" || status != "passed") {
			return
		}
		found[k] = schema.VerificationEvidenceItem{
			Category: category,
			Label:    label,
			Command:  truncateRunes(strings.TrimSpace(cmd), 120),
			Status:   status,
			Source:   source,
		}
	}

	collectSessionEvidence(activeSessions, record)
	collectHandoffEvidence(msgs, record)

	if len(found) == 0 {
		return nil
	}

	out := make([]schema.VerificationEvidenceItem, 0, len(found))
	for _, rule := range verificationEvidenceRules {
		for _, src := range []string{"session_log", "handoff_report"} {
			if item, ok := found[evidenceKey{category: rule.category, source: src}]; ok {
				out = append(out, item)
			}
		}
	}
	return out
}

func collectSessionEvidence(activeSessions []schema.SessionView, record evidenceRecorder) {
	for _, sess := range activeSessions {
		for _, ev := range sess.Events {
			if !strings.EqualFold(strings.TrimSpace(ev.Decision), "allow") {
				continue
			}
			lowerTarget := strings.ToLower(strings.TrimSpace(ev.Target))
			if lowerTarget == "" {
				continue
			}
			matchEvidenceRules(lowerTarget, ev.Target, "observed", "session_log", record)
		}
	}
}

func collectHandoffEvidence(msgs []schema.Message, record evidenceRecorder) {
	for _, msg := range msgs {
		msgType := strings.ToLower(strings.TrimSpace(msg.Type))
		if msgType != "verify" && msgType != "review" {
			continue
		}
		combinedLower := strings.ToLower(msg.Summary + "\n" + msg.Payload)
		status := detectReportStatus(combinedLower)

		if msg.Details != nil {
			for _, cmd := range msg.Details.TestCommands {
				lowerCmd := strings.ToLower(strings.TrimSpace(cmd))
				matchEvidenceRules(lowerCmd, cmd, status, "handoff_report", record)
			}
		}
		matchEvidenceRules(combinedLower, "", status, "handoff_report", record)
	}
}

func detectReportStatus(combinedLower string) string {
	if strings.Contains(combinedLower, "pass") ||
		strings.Contains(combinedLower, "통과") ||
		strings.Contains(combinedLower, "0 오류") ||
		strings.Contains(combinedLower, "0 issues") {
		return "passed"
	}
	return "observed"
}

func matchEvidenceRules(lowerText, rawCmd, status, source string, record evidenceRecorder) {
	for _, rule := range verificationEvidenceRules {
		if containsAnyKeyword(lowerText, rule.keywords) {
			record(rule.category, rule.label, rawCmd, status, source)
		}
	}
}

func containsAnyKeyword(lowerText string, keywords []string) bool {
	for _, kw := range keywords {
		if strings.Contains(lowerText, kw) {
			return true
		}
	}
	return false
}
