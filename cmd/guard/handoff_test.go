package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"guard/internal/hub/handoff"
)

func buildGuardBinaryForHandoffTest(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "guard-test-bin")
	cmd := exec.Command("go", "build", "-o", bin, ".")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("go build cmd/guard failed: %v\n%s", err, stderr.String())
	}
	return bin
}

func runGuardCLI(t *testing.T, bin, ws, home string, args ...string) (string, string, error) {
	t.Helper()
	cmd := exec.Command(bin, args...)
	cmd.Dir = ws
	cmd.Env = append(os.Environ(),
		"HOME="+home,
		"GUARD_SESSION_ID=",
		"AGENT_MODE=",
	)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	return stdout.String(), stderr.String(), err
}

func TestAG9_CLI_ApproveFlagsAndShowOutput(t *testing.T) {
	bin := buildGuardBinaryForHandoffTest(t)
	ws := t.TempDir()
	home := t.TempDir()

	// Helper to send a pending ticket and return its ID
	sendTicket := func(summary string) string {
		t.Helper()
		out, errOut, err := runGuardCLI(t, bin, ws, home,
			"handoff", "send", "--to", "dev", "--type", "task", "-m", summary,
		)
		if err != nil {
			t.Fatalf("handoff send failed: %v\nstdout=%s\nstderr=%s", err, out, errOut)
		}
		// Extract hnd-... ID from output
		for _, field := range strings.Fields(out) {
			trimmed := strings.Trim(field, "()[],:")
			if strings.HasPrefix(trimmed, "hnd-") {
				return trimmed
			}
		}
		t.Fatalf("could not extract ticket ID from send output: %q", out)
		return ""
	}

	// 1. approve <id> -m "메모"
	id1 := sendTicket("CLI -m 플래그 테스트")
	out1, errOut1, err := runGuardCLI(t, bin, ws, home, "handoff", "approve", id1, "-m", "단축 플래그 코멘트")
	if err != nil {
		t.Fatalf("approve <id> -m failed: %v\nstdout=%s\nstderr=%s", err, out1, errOut1)
	}
	show1, errOutShow1, err := runGuardCLI(t, bin, ws, home, "handoff", "show", id1)
	if err != nil {
		t.Fatalf("show id1 failed: %v\nstderr=%s", err, errOutShow1)
	}
	if !strings.Contains(show1, "Approve: 단축 플래그 코멘트") {
		t.Errorf("show output missing Approve line:\n%s", show1)
	}
	show1JSON, _, err := runGuardCLI(t, bin, ws, home, "handoff", "show", "-json", id1)
	if err != nil {
		t.Fatalf("show -json id1 failed: %v", err)
	}
	var item1 handoff.HandoffItem
	if err := json.Unmarshal([]byte(show1JSON), &item1); err != nil {
		t.Fatalf("unmarshal show -json: %v", err)
	}
	if item1.ApproveComment != "단축 플래그 코멘트" {
		t.Errorf("json approve_comment = %q, want %q", item1.ApproveComment, "단축 플래그 코멘트")
	}

	// 2. approve --comment "메모" <id> (플래그 선행 순서)
	id2 := sendTicket("CLI --comment 선행 플래그 테스트")
	out2, errOut2, err := runGuardCLI(t, bin, ws, home, "handoff", "approve", "--comment", "선행 플래그 코멘트", id2)
	if err != nil {
		t.Fatalf("approve --comment <id> failed: %v\nstdout=%s\nstderr=%s", err, out2, errOut2)
	}
	show2, _, err := runGuardCLI(t, bin, ws, home, "handoff", "show", id2)
	if err != nil {
		t.Fatalf("show id2 failed: %v", err)
	}
	if !strings.Contains(show2, "Approve: 선행 플래그 코멘트") {
		t.Errorf("show2 output missing Approve line:\n%s", show2)
	}

	// 3. approve <id> (코멘트 없는 기본 승인 하위 호환)
	id3 := sendTicket("CLI 코멘트 없는 승인 테스트")
	out3, errOut3, err := runGuardCLI(t, bin, ws, home, "handoff", "approve", id3)
	if err != nil {
		t.Fatalf("approve <id> without comment failed: %v\nstdout=%s\nstderr=%s", err, out3, errOut3)
	}
	show3, _, err := runGuardCLI(t, bin, ws, home, "handoff", "show", id3)
	if err != nil {
		t.Fatalf("show id3 failed: %v", err)
	}
	if strings.Contains(show3, "Approve:") {
		t.Errorf("show3 should not render Approve line when comment is empty:\n%s", show3)
	}
}

func TestCLI_RejectAndShowOutput(t *testing.T) {
	bin := buildGuardBinaryForHandoffTest(t)
	ws := t.TempDir()
	home := t.TempDir()

	outSend, errSend, err := runGuardCLI(t, bin, ws, home,
		"handoff", "send", "--to", "test", "--type", "verify", "-m", "CLI 반려 테스트",
	)
	if err != nil {
		t.Fatalf("handoff send failed: %v\nstdout=%s\nstderr=%s", err, outSend, errSend)
	}
	var ticketID string
	for _, field := range strings.Fields(outSend) {
		trimmed := strings.Trim(field, "()[],:")
		if strings.HasPrefix(trimmed, "hnd-") {
			ticketID = trimmed
			break
		}
	}
	if ticketID == "" {
		t.Fatalf("could not extract ticket ID from send output: %q", outSend)
	}

	const reason = "계약 검증 누락"
	outRej, errRej, err := runGuardCLI(t, bin, ws, home, "handoff", "reject", ticketID, "-m", reason)
	if err != nil {
		t.Fatalf("handoff reject failed: %v\nstdout=%s\nstderr=%s", err, outRej, errRej)
	}
	if !strings.Contains(outRej, "Handoff rejected: "+ticketID) {
		t.Errorf("unexpected reject output:\n%s", outRej)
	}

	showOut, errShow, err := runGuardCLI(t, bin, ws, home, "handoff", "show", ticketID)
	if err != nil {
		t.Fatalf("handoff show failed: %v\nstderr=%s", err, errShow)
	}
	if !strings.Contains(showOut, "Reject:  "+reason) {
		t.Errorf("show output missing Reject line:\n%s", showOut)
	}

	showJSON, errShowJSON, err := runGuardCLI(t, bin, ws, home, "handoff", "show", "-json", ticketID)
	if err != nil {
		t.Fatalf("handoff show -json failed: %v\nstderr=%s", err, errShowJSON)
	}
	var item handoff.HandoffItem
	if err := json.Unmarshal([]byte(showJSON), &item); err != nil {
		t.Fatalf("unmarshal show -json: %v", err)
	}
	if item.Status != handoff.StatusRejected || item.RejectReason != reason {
		t.Errorf("unexpected rejected item JSON: status=%q reject_reason=%q", item.Status, item.RejectReason)
	}
}
