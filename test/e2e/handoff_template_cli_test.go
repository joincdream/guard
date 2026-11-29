package e2e_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TC-TMPL-CLI-01: guard handoff templates init 기본 경로 추출
func TestTmplCLI01_TemplatesInitDefaultDir(t *testing.T) {
	env := newIsolatedCLIEnv(t)

	code, stdout, stderr := env.run("", nil, "handoff", "templates", "init")
	if code != 0 {
		t.Fatalf("templates init failed (exit %d): stdout=%q stderr=%q", code, stdout, stderr)
	}

	baseDir := filepath.Join(env.ws, ".agents", "templates", "handoff")
	for _, name := range []string{"envelope.default.md.tmpl", "board.default.md.tmpl"} {
		p := filepath.Join(baseDir, name)
		raw, err := os.ReadFile(p)
		if err != nil {
			t.Errorf("expected generated template %q: %v", p, err)
			continue
		}
		if strings.TrimSpace(string(raw)) == "" {
			t.Errorf("generated template %q is empty", p)
		}
	}
}

// TC-TMPL-CLI-02: guard handoff templates init 덮어쓰기 보호 및 --force
func TestTmplCLI02_TemplatesInitNoOverwriteAndForce(t *testing.T) {
	env := newIsolatedCLIEnv(t)

	if code, out, errOut := env.run("", nil, "handoff", "templates", "init"); code != 0 {
		t.Fatalf("1st init failed: %d out=%q err=%q", code, out, errOut)
	}

	target := filepath.Join(env.ws, ".agents", "templates", "handoff", "envelope.default.md.tmpl")
	const customBody = "CUSTOM-USER-TEMPLATE"
	if err := os.WriteFile(target, []byte(customBody), 0o644); err != nil {
		t.Fatalf("WriteFile custom: %v", err)
	}

	// (a) --force 없이 재실행 -> 기존 파일 보존
	if code, out, errOut := env.run("", nil, "handoff", "templates", "init"); code != 0 {
		t.Fatalf("2nd init (no force) failed: %d out=%q err=%q", code, out, errOut)
	}
	afterNoForce, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("ReadFile after no-force: %v", err)
	}
	if string(afterNoForce) != customBody {
		t.Errorf("init without --force overwrote existing template: got %q, want %q", string(afterNoForce), customBody)
	}

	// (b) --force 포함 재실행 -> 내장 기본 템플릿으로 덮어쓰기
	if code, out, errOut := env.run("", nil, "handoff", "templates", "init", "--force"); code != 0 {
		t.Fatalf("3rd init (--force) failed: %d out=%q err=%q", code, out, errOut)
	}
	afterForce, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("ReadFile after force: %v", err)
	}
	if string(afterForce) == customBody || strings.TrimSpace(string(afterForce)) == "" {
		t.Errorf("init --force did not restore default template: got %q", string(afterForce))
	}
}

// TC-TMPL-CLI-03: guard handoff templates init --dir <custom>
func TestTmplCLI03_TemplatesInitCustomDir(t *testing.T) {
	env := newIsolatedCLIEnv(t)
	customDir := filepath.Join(env.ws, "my-custom-templates")

	if code, out, errOut := env.run("", nil, "handoff", "templates", "init", "--dir", customDir); code != 0 {
		t.Fatalf("init --dir failed: %d out=%q err=%q", code, out, errOut)
	}
	if _, err := os.Stat(filepath.Join(customDir, "envelope.default.md.tmpl")); err != nil {
		t.Errorf("expected template in customDir: %v", err)
	}
	if _, err := os.Stat(filepath.Join(env.ws, ".agents", "templates", "handoff")); err == nil {
		t.Errorf("default .agents/templates/handoff should not be created when --dir is specified")
	}
}

// TC-TMPL-CLI-04: guard handoff templates list 출처 우선순위 출력
func TestTmplCLI04_TemplatesListPrioritySources(t *testing.T) {
	env := newIsolatedCLIEnv(t)

	// policy template_dir 설정
	policyDir := filepath.Join(env.ws, "policy-tmpls")
	if err := os.MkdirAll(policyDir, 0o755); err != nil {
		t.Fatalf("MkdirAll policyDir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(policyDir, "envelope.fix.md.tmpl"), []byte("POLICY-FIX"), 0o644); err != nil {
		t.Fatalf("WriteFile policy fix: %v", err)
	}
	policyYAML := "handoff:\n  template_dir: \"policy-tmpls\"\n"
	if err := os.WriteFile(filepath.Join(env.ws, "guard-policy.yaml"), []byte(policyYAML), 0o644); err != nil {
		t.Fatalf("WriteFile guard-policy.yaml: %v", err)
	}

	// workspace (.agents/templates/handoff/)
	wsDir := filepath.Join(env.ws, ".agents", "templates", "handoff")
	if err := os.MkdirAll(wsDir, 0o755); err != nil {
		t.Fatalf("MkdirAll wsDir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(wsDir, "envelope.task.md.tmpl"), []byte("WS-TASK"), 0o644); err != nil {
		t.Fatalf("WriteFile ws task: %v", err)
	}

	// global (~/.guard/templates/handoff/)
	globalDir := filepath.Join(env.home, ".guard", "templates", "handoff")
	if err := os.MkdirAll(globalDir, 0o755); err != nil {
		t.Fatalf("MkdirAll globalDir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(globalDir, "envelope.verify.md.tmpl"), []byte("GLOBAL-VERIFY"), 0o644); err != nil {
		t.Fatalf("WriteFile global verify: %v", err)
	}

	code, stdout, stderr := env.run("", nil, "handoff", "templates", "list")
	if code != 0 {
		t.Fatalf("templates list failed (exit %d): stdout=%q stderr=%q", code, stdout, stderr)
	}
	for _, want := range []string{"policy", "workspace", "global", "embedded"} {
		if !strings.Contains(strings.ToLower(stdout), want) {
			t.Errorf("templates list output missing source %q:\n%s", want, stdout)
		}
	}
}

// TC-TMPL-CLI-05: guard handoff templates validate 정상(0) 및 오류(exit 1)
func TestTmplCLI05_TemplatesValidateExitCodes(t *testing.T) {
	env := newIsolatedCLIEnv(t)

	// (a) init 직후 정상 검증 -> exit 0
	if code, out, errOut := env.run("", nil, "handoff", "templates", "init"); code != 0 {
		t.Fatalf("init failed: %d out=%q err=%q", code, out, errOut)
	}
	if code, out, errOut := env.run("", nil, "handoff", "templates", "validate"); code != 0 {
		t.Fatalf("validate on valid templates expected exit 0, got %d (out=%q err=%q)", code, out, errOut)
	}

	// (b) 구문 오류 템플릿 추가 -> exit 1 + 파일명 보고
	badPath := filepath.Join(env.ws, ".agents", "templates", "handoff", "envelope.fix.md.tmpl")
	if err := os.WriteFile(badPath, []byte("BROKEN {{ .Item.ID "), 0o644); err != nil {
		t.Fatalf("WriteFile broken: %v", err)
	}
	code, out, errOut := env.run("", nil, "handoff", "templates", "validate")
	if code == 0 {
		t.Fatalf("validate on broken template expected non-zero exit code, got 0 (out=%q err=%q)", out, errOut)
	}
	combined := out + "\n" + errOut
	if !strings.Contains(combined, "envelope.fix.md.tmpl") {
		t.Errorf("validate error output should mention broken filename, got:\n%s", combined)
	}
}

// TC-TMPL-CLI-06: guard doc --templates AI 레퍼런스 출력
func TestTmplCLI06_DocTemplatesOutput(t *testing.T) {
	env := newIsolatedCLIEnv(t)

	code, stdout, stderr := env.run("", nil, "doc", "--templates")
	if code != 0 {
		t.Fatalf("guard doc --templates failed (exit %d): stdout=%q stderr=%q", code, stdout, stderr)
	}

	requiredTokens := []string{
		"EnvelopeTemplateData",
		"BoardTemplateData",
		"upper",
		"lower",
		"trim",
		"join",
		"formatNode",
		"formatTime",
		"atRef",
		"envelope.<type>.md.tmpl",
		"board.<type>.md.tmpl",
	}
	for _, tok := range requiredTokens {
		if !strings.Contains(stdout, tok) {
			t.Errorf("guard doc --templates missing required token %q", tok)
		}
	}
}
