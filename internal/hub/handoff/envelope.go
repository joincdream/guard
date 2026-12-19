package handoff

import (
	"fmt"
	"strings"
	"sync"
)

var (
	defaultRendererOnce sync.Once
	defaultRenderer     TemplateRenderer
	defaultRendererErr  error
)

func getDefaultTemplateRenderer() (TemplateRenderer, error) {
	defaultRendererOnce.Do(func() {
		defaultRenderer, defaultRendererErr = NewTemplateRenderer(nil)
	})
	return defaultRenderer, defaultRendererErr
}

// FormatEnvelope renders a HandoffItem into the standard Markdown Envelope v2
// written to ~/.guard/sessions/<sessionID>.inbox or injected via Hook/Watch.
// It delegates to the built-in default TemplateRenderer for 100% backward compatibility.
func FormatEnvelope(item HandoffItem, scopeLocked bool) (string, error) {
	r, err := getDefaultTemplateRenderer()
	if err != nil {
		return "", err
	}
	return r.RenderEnvelope(item, scopeLocked)
}

func renderDetailsLines(d *HandoffDetails) []string {
	var lines []string
	if d.Escalation {
		lines = append(lines, "- **에스컬레이션**: Blocker / 운영자 판단 요청 (최종 완료 보고 아님)")
	}
	lines = appendTaskAndVerifyDetailLines(lines, d)
	lines = appendFixAndReviewDetailLines(lines, d)
	return lines
}

func appendTaskAndVerifyDetailLines(lines []string, d *HandoffDetails) []string {
	if strings.TrimSpace(d.Goal) != "" {
		lines = append(lines, fmt.Sprintf("- **목표**: %s", strings.TrimSpace(d.Goal)))
	}
	if len(d.AcceptanceCriteria) > 0 {
		lines = append(lines, fmt.Sprintf("- **완료 기준**: %s", strings.Join(d.AcceptanceCriteria, "; ")))
	}
	if len(d.OutOfScope) > 0 {
		lines = append(lines, fmt.Sprintf("- **제외 범위**: %s", strings.Join(d.OutOfScope, "; ")))
	}
	if strings.TrimSpace(d.ChangesSummary) != "" {
		lines = append(lines, fmt.Sprintf("- **변경 요약**: %s", strings.TrimSpace(d.ChangesSummary)))
	}
	if len(d.TestCommands) > 0 {
		lines = append(lines, fmt.Sprintf("- **테스트 명령**: `%s`", strings.Join(d.TestCommands, " && ")))
	}
	if len(d.VerificationFocus) > 0 {
		lines = append(lines, fmt.Sprintf("- **검증 포인트**: %s", strings.Join(d.VerificationFocus, "; ")))
	}
	return lines
}

func appendFixAndReviewDetailLines(lines []string, d *HandoffDetails) []string {
	if strings.TrimSpace(d.DefectID) != "" || strings.TrimSpace(d.Severity) != "" {
		if d.Severity != "" {
			lines = append(lines, fmt.Sprintf("- **Defect ID**: `%s` (`%s`)", strings.TrimSpace(d.DefectID), strings.TrimSpace(d.Severity)))
		} else {
			lines = append(lines, fmt.Sprintf("- **Defect ID**: `%s`", strings.TrimSpace(d.DefectID)))
		}
	}
	if len(d.ReproSteps) > 0 {
		lines = append(lines, fmt.Sprintf("- **재현 절차**: %s", strings.Join(d.ReproSteps, " -> ")))
	}
	if strings.TrimSpace(d.Expected) != "" {
		lines = append(lines, fmt.Sprintf("- **기대 동작**: %s", strings.TrimSpace(d.Expected)))
	}
	if strings.TrimSpace(d.Actual) != "" {
		lines = append(lines, fmt.Sprintf("- **실제 동작**: %s", strings.TrimSpace(d.Actual)))
	}
	if len(d.Questions) > 0 {
		lines = append(lines, fmt.Sprintf("- **질의 사항**: %s", strings.Join(d.Questions, "; ")))
	}
	if len(d.Options) > 0 {
		lines = append(lines, fmt.Sprintf("- **선택지**: %s", strings.Join(d.Options, " / ")))
	}
	return lines
}

func formatNodeLabel(n HandoffNode) string {
	mode := strings.ToUpper(strings.TrimSpace(n.Mode))
	sessID := strings.TrimSpace(n.SessionID)
	switch {
	case mode != "" && sessID != "":
		return fmt.Sprintf("%s(%s)", mode, sessID)
	case mode != "":
		return mode
	case sessID != "":
		return sessID
	default:
		return "UNKNOWN"
	}
}
