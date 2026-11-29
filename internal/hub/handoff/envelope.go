package handoff

import (
	"fmt"
	"strings"
)

// FormatEnvelope renders a HandoffItem into the standard Markdown Envelope v2
// written to ~/.guard/sessions/<sessionID>.inbox or injected via Hook/Watch.
func FormatEnvelope(item HandoffItem, scopeLocked bool) (string, error) {
	if strings.TrimSpace(item.ID) == "" {
		return "", fmt.Errorf("%w: envelope requires non-empty id", ErrInvalidItem)
	}
	if !ValidType(item.Type) {
		return "", fmt.Errorf("%w: envelope requires valid type, got %q", ErrInvalidItem, item.Type)
	}
	if strings.TrimSpace(item.Summary) == "" {
		return "", fmt.Errorf("%w: envelope requires non-empty summary", ErrInvalidItem)
	}

	var b strings.Builder

	statusStr := string(item.Status)
	if statusStr == "" {
		statusStr = string(StatusDelivered)
	}

	// Opening envelope marker with metadata
	if item.ParentID != "" {
		fmt.Fprintf(&b, "<!-- GUARD_HANDOFF_ENVELOPE: START (ID: %s, Type: %s, Status: %s, Parent: %s) -->\n",
			item.ID, item.Type, statusStr, item.ParentID)
	} else {
		fmt.Fprintf(&b, "<!-- GUARD_HANDOFF_ENVELOPE: START (ID: %s, Type: %s, Status: %s) -->\n",
			item.ID, item.Type, statusStr)
	}

	// Header line
	senderLabel := formatNodeLabel(item.From)
	receiverLabel := formatNodeLabel(item.To)
	if receiverLabel != "UNKNOWN" {
		fmt.Fprintf(&b, "### 🎫 [Ticket: %s] %s | %s → %s\n\n",
			item.ID, strings.ToUpper(string(item.Type)), senderLabel, receiverLabel)
	} else {
		fmt.Fprintf(&b, "### 🎫 [Ticket: %s] %s | from %s\n\n",
			item.ID, strings.ToUpper(string(item.Type)), senderLabel)
	}

	// Summary
	fmt.Fprintf(&b, "**요약**: %s\n", strings.TrimSpace(item.Summary))

	// Structured details (v2)
	if item.Details != nil {
		detailLines := renderDetailsLines(item.Details)
		if len(detailLines) > 0 {
			b.WriteString("\n**구조화 상세**:\n")
			for _, line := range detailLines {
				b.WriteString(line)
				b.WriteString("\n")
			}
		}
	}

	// Resolution (when replying/waking parent)
	if item.Resolution != nil {
		b.WriteString("\n**완료 결과**:\n")
		if item.Resolution.Outcome != "" {
			fmt.Fprintf(&b, "- **Outcome**: `%s`\n", item.Resolution.Outcome)
		}
		if strings.TrimSpace(item.Resolution.Summary) != "" {
			fmt.Fprintf(&b, "- **결과 요약**: %s\n", strings.TrimSpace(item.Resolution.Summary))
		}
		if len(item.Resolution.Artifacts) > 0 {
			fmt.Fprintf(&b, "- **산출물**: %s\n", strings.Join(item.Resolution.Artifacts, ", "))
		}
		if strings.TrimSpace(item.Resolution.NextRecommendedAction) != "" {
			fmt.Fprintf(&b, "- **다음 권장 액션**: %s\n", strings.TrimSpace(item.Resolution.NextRecommendedAction))
		}
	}

	// References (Read-Only context, including shared board pointer)
	hasBoard := strings.TrimSpace(item.BoardPath) != ""
	if hasBoard || len(item.References) > 0 {
		b.WriteString("\n**참조 문서 (Read-Only)**:\n")
		if hasBoard {
			bp := strings.TrimSpace(item.BoardPath)
			if !strings.HasPrefix(bp, "@") {
				bp = "@" + bp
			}
			fmt.Fprintf(&b, "- %s *(전체 핑퐁 작업 로그 보드)*\n", bp)
		}
		for _, ref := range item.References {
			trimmed := strings.TrimSpace(ref)
			if trimmed == "" {
				continue
			}
			if strings.HasPrefix(trimmed, "@") {
				fmt.Fprintf(&b, "- %s\n", trimmed)
			} else {
				fmt.Fprintf(&b, "- @%s\n", trimmed)
			}
		}
	}

	// Targets
	if len(item.Targets) > 0 {
		if scopeLocked {
			b.WriteString("\n**수정 허용 대상 (Scope Locked)**:\n")
		} else {
			b.WriteString("\n**작업 대상**:\n")
		}
		for _, target := range item.Targets {
			fmt.Fprintf(&b, "- `%s`\n", strings.TrimSpace(target))
		}
	}

	// Optional inline payload
	if payload := strings.TrimSpace(item.Payload); payload != "" {
		b.WriteString("\n")
		b.WriteString(payload)
		b.WriteString("\n")
	}

	// Next action hints & closing marker
	b.WriteString("\n> **다음 액션**:\n")
	fmt.Fprintf(&b, "> - 작업 착수: `guard handoff start %s` *(훅 자동 주입 시 생략)*\n", item.ID)
	fmt.Fprintf(&b, "> - 질의 필요 시: `guard handoff ask %s --to plan -m \"<질의>\"`\n", item.ID)
	fmt.Fprintf(&b, "> - 완료 및 회신: `guard handoff reply %s --outcome completed -m \"<요약>\"` (또는 `guard handoff resolve %s`)\n", item.ID, item.ID)
	b.WriteString("<!-- GUARD_HANDOFF_ENVELOPE: END -->\n")

	return b.String(), nil
}

func renderDetailsLines(d *HandoffDetails) []string {
	var lines []string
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
