package e2e_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"testing"

	"guard/internal/hub/handoff"
	"guard/internal/hub/session"
)

var (
	cliBuildOnce sync.Once
	cliBinPath   string
	cliBuildErr  error
)

func buildGuardBinary(t *testing.T) string {
	t.Helper()
	cliBuildOnce.Do(func() {
		dir, err := os.MkdirTemp("", "guard-cli-e2e-bin-*")
		if err != nil {
			cliBuildErr = err
			return
		}
		bin := filepath.Join(dir, "guard")
		wd, err := os.Getwd()
		if err != nil {
			cliBuildErr = err
			return
		}
		moduleRoot := filepath.Clean(filepath.Join(wd, "..", ".."))
		cmd := exec.Command("go", "build", "-o", bin, "./cmd/guard")
		cmd.Dir = moduleRoot
		out, err := cmd.CombinedOutput()
		if err != nil {
			cliBuildErr = errors.New("go build ./cmd/guard failed: " + err.Error() + "\n" + string(out))
			return
		}
		cliBinPath = bin
	})
	if cliBuildErr != nil {
		t.Fatalf("%v", cliBuildErr)
	}
	return cliBinPath
}

type cliEnv struct {
	bin  string
	home string
	ws   string
}

func newIsolatedCLIEnv(t *testing.T) *cliEnv {
	t.Helper()
	return &cliEnv{
		bin:  buildGuardBinary(t),
		home: t.TempDir(),
		ws:   t.TempDir(),
	}
}

func (e *cliEnv) registerActiveSession(t *testing.T, id, mode string) {
	t.Helper()
	sessMgr := session.NewManager(filepath.Join(e.home, ".guard", "sessions"))
	if err := sessMgr.Create(&session.Session{
		ID:        id,
		Mode:      mode,
		PID:       os.Getpid(),
		Workspace: e.ws,
	}); err != nil {
		t.Fatalf("Create session(%s, %s) failed: %v", id, mode, err)
	}
}

func (e *cliEnv) run(stdin string, extraEnv []string, args ...string) (int, string, string) {
	cmd := exec.Command(e.bin, args...)
	cmd.Dir = e.ws

	// 격리된 최소 환경 구성 (실제 HOME/AGENT_MODE/GUARD_SESSION_ID 오염 방지)
	baseEnv := []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + e.home,
		"WORKSPACE_ROOT=" + e.ws,
	}
	cmd.Env = append(baseEnv, extraEnv...)

	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	exitCode := 0
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			exitCode = exitErr.ExitCode()
		} else {
			exitCode = -1
		}
	}
	return exitCode, stdout.String(), stderr.String()
}

var cliIDRegex = regexp.MustCompile(`hnd-\d{8}-[0-9a-f]{8}`)

func extractHandoffID(t *testing.T, output string) string {
	t.Helper()
	id := cliIDRegex.FindString(output)
	if id == "" {
		t.Fatalf("failed to find handoff ID in output: %q", output)
	}
	return id
}

// TC-CLI-01: guard handoff send 플래그 파싱 및 필수값 누락 거부
func TestHandoffCLI01_SendFlagsAndValidation(t *testing.T) {
	env := newIsolatedCLIEnv(t)

	// (1) 정상 send
	code, stdout, stderr := env.run("", []string{"AGENT_MODE=TEST"},
		"handoff", "send",
		"--to", "dev",
		"--type", "fix",
		"--ref", "a.md",
		"--ref", "b.md",
		"--targets", "x.go,y.go",
		"-m", "CLI 테스트",
	)
	if code != 0 {
		t.Fatalf("expected exit 0 for valid send, got %d; stdout=%q stderr=%q", code, stdout, stderr)
	}
	id := extractHandoffID(t, stdout)

	// inbox --all --json으로 파싱 결과 단언 (v3에서 기본 inbox는 sent만 반환)
	code, inboxOut, inboxErr := env.run("", nil, "handoff", "inbox", "--all", "--json")
	if code != 0 {
		t.Fatalf("expected exit 0 for inbox --json, got %d; stderr=%q", code, inboxErr)
	}
	var items []handoff.HandoffItem
	if err := json.Unmarshal([]byte(inboxOut), &items); err != nil {
		t.Fatalf("failed to unmarshal inbox JSON %q: %v", inboxOut, err)
	}
	if len(items) != 1 {
		t.Fatalf("expected 1 item in inbox, got %d", len(items))
	}
	got := items[0]
	if got.ID != id {
		t.Errorf("ID mismatch: want %q, got %q", id, got.ID)
	}
	if got.Status != handoff.StatusPendingApproval {
		t.Errorf("Status mismatch: want %q, got %q", handoff.StatusPendingApproval, got.Status)
	}
	if got.Type != handoff.TypeFix {
		t.Errorf("Type mismatch: want %q, got %q", handoff.TypeFix, got.Type)
	}
	if got.Summary != "CLI 테스트" {
		t.Errorf("Summary mismatch: want %q, got %q", "CLI 테스트", got.Summary)
	}
	if !reflect.DeepEqual(got.References, []string{"a.md", "b.md"}) {
		t.Errorf("References mismatch: want [a.md b.md], got %v", got.References)
	}
	if !reflect.DeepEqual(got.Targets, []string{"x.go", "y.go"}) {
		t.Errorf("Targets mismatch: want [x.go y.go], got %v", got.Targets)
	}

	// (2) 비정상 send 케이스
	invalidCases := []struct {
		name string
		args []string
	}{
		{"missing_summary", []string{"handoff", "send", "--to", "dev"}},
		{"missing_to", []string{"handoff", "send", "-m", "요약"}},
		{"path_traversal_to", []string{"handoff", "send", "--to", "../bad", "-m", "요약"}},
	}
	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			c, out, errOut := env.run("", nil, tc.args...)
			if c != 1 {
				t.Errorf("expected exit code 1, got %d (stdout=%q stderr=%q)", c, out, errOut)
			}
			if strings.TrimSpace(errOut) == "" {
				t.Errorf("expected non-empty stderr error message for %s", tc.name)
			}
		})
	}
}

// TC-CLI-02: guard handoff inbox 필터링 및 --all / --json 계약 (v3 3-상태 + 스레드 close/reopen/delete)
func TestHandoffCLI02_InboxFilteringAndJSON(t *testing.T) {
	env := newIsolatedCLIEnv(t)
	env.registerActiveSession(t, "sess-dev-cli02", "DEV")

	sendTicket := func(to, summary string, extra ...string) string {
		t.Helper()
		args := append([]string{"handoff", "send", "--to", to, "-m", summary}, extra...)
		c, out, errOut := env.run("", []string{"AGENT_MODE=PLAN"}, args...)
		if c != 0 {
			t.Fatalf("send(%s, %s) failed (exit %d): stdout=%q stderr=%q", to, summary, c, out, errOut)
		}
		return extractHandoffID(t, out)
	}

	pendingDevID := sendTicket("dev", "pending-dev")

	sentTestID := sendTicket("test", "sent-test")
	if c, out, errOut := env.run("", nil, "handoff", "approve", sentTestID); c != 0 {
		t.Fatalf("approve(%s) failed (exit %d): stdout=%q stderr=%q", sentTestID, c, out, errOut)
	}

	closedDevID := sendTicket("dev", "closed-dev")
	if c, out, errOut := env.run("", nil, "handoff", "approve", closedDevID); c != 0 {
		t.Fatalf("approve(%s) failed (exit %d): stdout=%q stderr=%q", closedDevID, c, out, errOut)
	}
	if c, out, errOut := env.run("", nil, "handoff", "close", closedDevID); c != 0 {
		t.Fatalf("close(%s) failed (exit %d): stdout=%q stderr=%q", closedDevID, c, out, errOut)
	}

	rejectedPlanID := sendTicket("plan", "rejected-plan")
	if c, out, errOut := env.run("", nil, "handoff", "reject", rejectedPlanID, "-m", "반려"); c != 0 {
		t.Fatalf("reject(%s) failed (exit %d): stdout=%q stderr=%q", rejectedPlanID, c, out, errOut)
	}

	queryJSON := func(args ...string) []handoff.HandoffItem {
		t.Helper()
		c, out, errOut := env.run("", nil, args...)
		if c != 0 {
			t.Fatalf("%v failed (exit %d): stderr=%q", args, c, errOut)
		}
		var list []handoff.HandoffItem
		if err := json.Unmarshal([]byte(out), &list); err != nil {
			t.Fatalf("%v invalid JSON %q: %v", args, out, err)
		}
		return list
	}

	// (1) guard handoff inbox --all --json -> 전체 4건
	all := queryJSON("handoff", "inbox", "--all", "--json")
	if len(all) != 4 {
		t.Fatalf("inbox --all --json: expected 4 items, got %d", len(all))
	}

	// (2) guard handoff inbox --mode test --json -> open 스레드의 최신 sent (sentTestID) 1건
	testOnly := queryJSON("handoff", "inbox", "--mode", "test", "--json")
	if len(testOnly) != 1 || testOnly[0].ID != sentTestID || testOnly[0].Status != handoff.StatusSent {
		t.Fatalf("inbox --mode test --json: expected only [%s(sent)], got %+v", sentTestID, testOnly)
	}

	// (3) guard handoff inbox --mode dev --json -> closed 스레드(closedDevID)와 pending(pendingDevID) 제외 -> 0건
	devOnly := queryJSON("handoff", "inbox", "--mode", "dev", "--json")
	if len(devOnly) != 0 {
		t.Fatalf("inbox --mode dev --json: expected 0 items (closed & pending excluded), got %+v", devOnly)
	}
	_ = pendingDevID
}

// TC-CLI-03: v3 CLI (send --thread, approve, reject, close, reopen, delete) 및 레거시 서브커맨드 제거
func TestHandoffCLI03_StatusTransitionsAndExitCodes(t *testing.T) {
	env := newIsolatedCLIEnv(t)
	env.registerActiveSession(t, "sess-dev-cli03", "DEV")

	// 티켓 A: pending_approval -> approve (sent) -> 중복 approve (1)
	c, outA, errA := env.run("", nil, "handoff", "send", "--to", "dev", "-m", "티켓 A")
	if c != 0 {
		t.Fatalf("send A failed: %d %q", c, errA)
	}
	idA := extractHandoffID(t, outA)

	if c, out, errOut := env.run("", nil, "handoff", "approve", idA); c != 0 {
		t.Fatalf("approve A expected exit 0, got %d (out=%q err=%q)", c, out, errOut)
	}
	if c, out, errOut := env.run("", nil, "handoff", "approve", idA); c != 1 {
		t.Errorf("duplicate approve A expected exit 1, got %d (out=%q err=%q)", c, out, errOut)
	}

	// send --thread + close + reopen + delete
	c, outChild, errChild := env.run("", nil, "handoff", "send", "--thread", idA, "--to", "test", "-m", "후속 검증")
	if c != 0 {
		t.Fatalf("send --thread failed: %d %q", c, errChild)
	}
	idChild := extractHandoffID(t, outChild)
	if c, out, errOut := env.run("", nil, "handoff", "close", idA); c != 0 {
		t.Fatalf("close A expected exit 0, got %d (out=%q err=%q)", c, out, errOut)
	}
	if c, out, errOut := env.run("", nil, "handoff", "reopen", idA); c != 0 {
		t.Fatalf("reopen A expected exit 0, got %d (out=%q err=%q)", c, out, errOut)
	}
	if c, out, errOut := env.run("", nil, "handoff", "delete", "--message", idChild); c != 0 {
		t.Fatalf("delete --message expected exit 0, got %d (out=%q err=%q)", c, out, errOut)
	}

	// 티켓 B: pending_approval -> reject (0) -> approve 금지 (1)
	c, outB, errB := env.run("", nil, "handoff", "send", "--to", "dev", "-m", "티켓 B")
	if c != 0 {
		t.Fatalf("send B failed: %d %q", c, errB)
	}
	idB := extractHandoffID(t, outB)
	if c, out, errOut := env.run("", nil, "handoff", "reject", idB, "-m", "스펙 변경"); c != 0 {
		t.Fatalf("reject B expected exit 0, got %d (out=%q err=%q)", c, out, errOut)
	}
	if c, out, errOut := env.run("", nil, "handoff", "approve", idB); c != 1 {
		t.Errorf("approve on rejected B expected exit 1, got %d (out=%q err=%q)", c, out, errOut)
	}

	// E2E-02: 제거된 레거시 서브커맨드(ack, start, resolve, cancel) 실행 시 exit 1
	for _, legacyCmd := range []string{"ack", "start", "resolve", "cancel"} {
		if c, _, _ := env.run("", nil, "handoff", legacyCmd, idA); c != 1 {
			t.Errorf("legacy subcommand %q expected exit 1, got %d", legacyCmd, c)
		}
	}

	// 미존재 ID: approve -> exit 1
	if c, out, errOut := env.run("", nil, "handoff", "approve", "hnd-00000000-00000000"); c != 1 {
		t.Errorf("approve non-existent ID expected exit 1, got %d (out=%q err=%q)", c, out, errOut)
	}

	// 최종 상태 영속화 확인
	c, allOut, allErr := env.run("", nil, "handoff", "inbox", "--all", "--json")
	if c != 0 {
		t.Fatalf("inbox --all --json failed: %d %q", c, allErr)
	}
	var all []handoff.HandoffItem
	if err := json.Unmarshal([]byte(allOut), &all); err != nil {
		t.Fatalf("unmarshal all failed: %v", err)
	}
	byID := map[string]handoff.HandoffItem{}
	for _, it := range all {
		byID[it.ID] = it
	}
	if byID[idA].Status != handoff.StatusSent {
		t.Errorf("ticket A final status: want %q, got %q", handoff.StatusSent, byID[idA].Status)
	}
	if byID[idB].Status != handoff.StatusRejected || byID[idB].RejectReason != "스펙 변경" {
		t.Errorf("ticket B final state mismatch: status=%q reason=%q", byID[idB].Status, byID[idB].RejectReason)
	}

	// 스레드 단위 삭제 확인
	if c, out, errOut := env.run("", nil, "handoff", "delete", "--thread", idA); c != 0 {
		t.Fatalf("delete --thread expected exit 0, got %d (out=%q err=%q)", c, out, errOut)
	}
}

// TC-CLI-04: guard hook 바이너리 파이프라인 자체 승인 차단
func TestHandoffCLI04_HookBinarySelfApproveBlock(t *testing.T) {
	env := newIsolatedCLIEnv(t)

	const inputJSON = `{"tool_name":"run_command","tool_input":{"command":"guard handoff approve hnd-1"}}`
	code, stdout, stderr := env.run(inputJSON, []string{"AGENT_MODE=ALL"}, "hook")
	if code != 0 {
		t.Fatalf("guard hook expected exit 0, got %d (stdout=%q stderr=%q)", code, stdout, stderr)
	}

	var parsed struct {
		Decision string `json:"decision"`
		Reason   string `json:"reason"`
	}
	if err := json.Unmarshal([]byte(stdout), &parsed); err != nil {
		t.Fatalf("failed to parse hook stdout JSON %q: %v", stdout, err)
	}
	if parsed.Decision != "deny" {
		t.Fatalf("expected decision=\"deny\", got %q (stdout=%q stderr=%q)", parsed.Decision, stdout, stderr)
	}
	if strings.TrimSpace(parsed.Reason) == "" {
		t.Errorf("expected non-empty reason in stdout JSON, got %q", stdout)
	}
	if strings.TrimSpace(stderr) == "" {
		t.Errorf("expected non-empty block reason in stderr")
	}
}
