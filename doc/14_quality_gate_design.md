# [14_quality_gate_design.md] Makefile 기반 품질 게이트(Quality Gate) 설계서

> **상태**: Draft (상세 설계)  
> **기반 문서**: [02_architecture.md](./02_architecture.md), [05_qa_e2e_guide.md](./05_qa_e2e_guide.md), [07_refactoring_plan.md](./07_refactoring_plan.md)  
> **관련 코드**: `Makefile`, `go.mod`, `cmd/guard/`, `internal/{core,hub,adapters,i18n}/`, `test/e2e/`

---

## 1. 배경 및 현행(As-Is) 진단

### 1.1 현행 상태
현재 프로젝트의 `Makefile`은 `build`, `install`, `test`(`go test -v ./...`) 3개 타겟만 제공하고 있습니다.

- **언어/런타임**: Go `1.27.1`, 단일 바이너리(`./cmd/guard`)
- **패키지 계층**: `cmd/guard`, `internal/core`, `internal/hub`, `internal/adapters`, `internal/i18n`, `test/e2e`
- **주요 의존성**: `bubbletea`, `bubbles`, `lipgloss`, `gopkg.in/yaml.v3`

### 1.2 현행 품질 검증의 공백
1. **정적 품질 검증 부재**: 포맷팅(`gofmt`), 정적 분석(`go vet`, `golangci-lint`), 복잡도 기준이 자동화되어 있지 않아 코드 스타일과 잠재적 결함이 리뷰에 의존합니다.
2. **동시성 및 커버리지 검증 누락**: 파일 락/큐/TUI 이벤트 루프를 다루는 특성상 데이터 레이스 위험이 존재하나 `-race` 실행과 최소 커버리지 임계치가 강제되지 않습니다.
3. **보안 검증 부재**: 보안 가드레일 도구임에도 취약점 스캔(`govulncheck`), 정적 보안 분석(`gosec`), 시크릿 유출 차단(`gitleaks`)이 게이트에 포함되어 있지 않습니다.
4. **아키텍처 경계 보호 부재**: `internal/core`가 `internal/adapters`나 외부 UI 패키지(`bubbletea`)를 역참조하는 의존성 침범을 기계적으로 차단할 장치가 없습니다.

---

## 2. 설계 원칙 및 게이트 계층 (Gate Tiers)

실행 속도와 피드백 주기에 따라 품질 게이트를 **3단계 계층(Tier)**으로 분리합니다. 모든 게이트 타겟은 실패 시 즉시 `non-zero` 종료 코드를 반환합니다.

```mermaid
flowchart LR
    T1["Tier 1: make gate-fast<br/>(로컬 / 수시 실행, ~5s)"]
    T2["Tier 2: make gate<br/>(PR / 머지 필수 기준, ~30s)"]
    T3["Tier 3: make gate-full<br/>(릴리스 / 정기 검증, ~2m)"]

    T1 --> T2 --> T3
```

| 계층 | Make 타겟 | 실행 시점 | 포함 항목 | 목표 소요 시간 |
| :--- | :--- | :--- | :--- | :--- |
| **Tier 1 (Fast)** | `make gate-fast` | 로컬 개발 중 수시 / Pre-commit | `fmt-check`, `vet`, `lint`, `build` | 5~10초 이내 |
| **Tier 2 (Standard)** | `make gate` | PR 생성·머지 / `DEV → TEST` 핸드오프 전 | `gate-fast` + `mod-check`, `test-race`, `coverage`, `sec-vuln`, `sec-secrets` | 30초 이내 |
| **Tier 3 (Full)** | `make gate-full` | 릴리스 태깅 / 야간·정기 CI | `gate` + `e2e`, `duplication`, `config-lint` | 2분 이내 |

---

## 3. 품질 측정 카테고리별 상세 설계

### 3.1 포맷팅 (Formatting)
- **목적**: Go 표준 코드 스타일 및 import 정렬 일관성 유지
- **도구**: `gofmt` (표준 내장), `goimports` (선택)
- **게이트 기준**: `gofmt -l .` 출력이 1줄이라도 존재하면 실패
- **자동 수정 타겟**: `make fmt` (`gofmt -s -w .`)

### 3.2 정적 분석 및 린팅 (Static Analysis & Linting)
- **목적**: 잠재적 버그, 미처리 에러, 비효율 패턴, 코드 스멜 차단
- **도구**: `go vet` + `golangci-lint`
- **활성화 린터 세트 (`.golangci.yml` 기준)**:
  - **정확성/버그**: `govet`, `errcheck`, `staticcheck`, `ineffassign`, `bodyclose`, `nilerr`
  - **코드 품질/스타일**: `revive`, `unused`, `misspell`, `gocritic`, `unconvert`
  - **복잡도**: `gocyclo` (상한 15), `gocognit` (상한 20)
  - **보안(SAST)**: `gosec` (`golangci-lint` 내장 실행으로 별도 바이너리 관리 최소화)
  - **아키텍처 규칙**: `depguard`
- **게이트 기준**: Error/Warning 0건

### 3.3 빌드 및 모듈 무결성 (Build & Module Integrity)
- **목적**: 컴파일 오류, `go.mod`/`go.sum` 불일치 및 변조 차단
- **도구**: `go build`, `go mod verify`, `go mod tidy -diff`
- **게이트 기준**:
  - `go build ./...` 성공
  - `go mod verify` 성공
  - `go mod tidy -diff` 변경 사항 없음

### 3.4 테스트 및 동시성 안전성 (Testing & Race Detection)
- **목적**: 기능 회귀 및 고루틴 데이터 레이스 차단
- **도구**: `go test`
- **실행 구분**:
  - `test-race`: `go test -race -count=1 ./cmd/... ./internal/...` (캐시 비활성화)
  - `e2e`: `go test -v -count=1 ./test/e2e/...` (Tier 3 분리 실행)
- **게이트 기준**: 전체 테스트 100% 통과, Race Detector 경고 0건

### 3.5 테스트 커버리지 (Test Coverage)
- **목적**: 핵심 비즈니스 로직의 테스트 밀도 보장
- **도구**: `go test -coverprofile=coverage.out` + `go tool cover -func=coverage.out`
- **패키지별 임계치 정책 (단계적 상향)**:

| 대상 범위 | Phase 1 (도입 초기) | Phase 2 (안정화) | 비고 |
| :--- | :---: | :---: | :--- |
| `internal/core/...` | ≥ 70% | ≥ 80% | 정책 판정/도메인 핵심 |
| `internal/hub/...` | ≥ 65% | ≥ 75% | 핸드오프/세션 상태 관리 |
| 전체 평균 (`./internal/...`) | ≥ 55% | ≥ 65% | TUI 뷰 렌더링 코드 특성 고려 |

- **산출물**: `.build/coverage.out` (`.gitignore` 등록)

### 3.6 보안 분석 (Security: SAST / Secrets / SCA)
보안 가드레일 도구의 신뢰성을 보장하기 위해 3축으로 분리 검증합니다.

| 영역 | 도구 | 검증 대상 | 게이트 기준 |
| :--- | :--- | :--- | :--- |
| **SAST (정적 보안)** | `gosec` (`golangci-lint` 내장) | 명령어 주입, 경로 순회, 안전하지 않은 파일 권한 등 | High/Medium 이슈 0건 |
| **Secret Scanning** | `gitleaks` | 워킹 트리 및 커밋 내 API 키/토큰/시크릿 유출 | 탐지 0건 |
| **SCA (의존성 취약점)** | `govulncheck` | `go.mod` 직접·간접 의존성 중 실제 호출 경로(Reachable) CVE | Reachable 취약점 0건 |

### 3.7 아키텍처 의존성 규칙 (Architecture Boundary)
- **목적**: [02_architecture.md](./02_architecture.md)에 정의된 계층 간 의존 방향 강제
- **도구**: `golangci-lint`의 `depguard`
- **강제 규칙**:
  - `internal/core/**`: `internal/adapters/**`, `internal/hub/**`, `github.com/charmbracelet/**` import 금지
  - `internal/i18n/**`: `internal/adapters/**`, `internal/hub/**` import 금지
- **게이트 기준**: 위반 0건

### 3.8 코드 중복 및 설정 린트 (Tier 3)
- **코드 중복**: `dupl -t 100` (동일 토큰 시퀀스 100 이상 중복 경고/리포트)
- **설정 파일 린트**: `yamllint`로 `guard-policy.yaml` 및 `.golangci.yml` 문법 검증

---

## 4. 도구 버전 고정 및 환경 일관성 전략

로컬 개발 환경과 CI 환경 간의 도구 버전 차이로 인한 오탐(False Positive)을 방지하기 위해 **프로젝트 로컬 바이너리 디렉토리(`.bin/`)**에 버전을 명시해 설치합니다.

- **설치 경로**: `TOOLS_DIR := $(CURDIR)/.bin` (`.gitignore`에 `.bin/` 추가)
- **설치 타겟**: `make tools`
  - `golangci-lint`: 고정 버전 태그 (`v2.x.x`)
  - `govulncheck`: `golang.org/x/vuln/cmd/govulncheck@latest` (또는 고정 태그)
  - `gitleaks`: 시스템 설치 또는 릴리스 바이너리 체크
- **미설치 방어**: 각 타겟은 도구 부재 시 `make tools` 실행 안내와 함께 명확한 에러 메시지로 종료합니다.

---

## 5. 설정 파일 및 Makefile 설계안

### 5.1 `.golangci.yml` 초안

```yaml
version: "2"

run:
  timeout: 3m
  tests: true

linters:
  enable:
    - govet
    - errcheck
    - staticcheck
    - ineffassign
    - unused
    - revive
    - gocritic
    - misspell
    - unconvert
    - bodyclose
    - nilerr
    - gocyclo
    - gocognit
    - gosec
    - depguard

  settings:
    gocyclo:
      min-complexity: 15
    gocognit:
      min-complexity: 20
    gosec:
      excludes:
        - G304 # 의도된 동적 파일 경로 읽기는 개별 검증 후 필요 시 조정
    depguard:
      rules:
        core-isolation:
          files:
            - "**/internal/core/**"
          deny:
            - pkg: "guard/internal/adapters"
              desc: "internal/core must not depend on adapters"
            - pkg: "guard/internal/hub"
              desc: "internal/core must not depend on hub"
            - pkg: "github.com/charmbracelet"
              desc: "internal/core must not depend on TUI libraries"

issues:
  max-issues-per-linter: 0
  max-same-issues: 0
```

### 5.2 `Makefile` 타겟 설계안

```makefile
.PHONY: build install clean tools \
        fmt fmt-check vet lint mod-check \
        test test-race coverage e2e \
        sec-vuln sec-secrets duplication \
        gate-fast gate gate-full

BINARY          := guard
INSTALL_DIR     := $(HOME)/.local/bin
TOOLS_DIR       := $(CURDIR)/.bin
BUILD_DIR       := $(CURDIR)/.build
COV_FILE        := $(BUILD_DIR)/coverage.out
COV_MIN         := 55.0

GOLANGCI_LINT   := $(TOOLS_DIR)/golangci-lint
GOVULNCHECK     := $(TOOLS_DIR)/govulncheck
GITLEAKS        := $(shell command -v gitleaks 2>/dev/null)

# ==============================================================================
# Build & Install
# ==============================================================================
build:
	go build -o $(BINARY) ./cmd/guard

install:
	mkdir -p $(INSTALL_DIR)
	go build -o $(INSTALL_DIR)/$(BINARY) ./cmd/guard
	@echo "✅ Installed $(BINARY) to $(INSTALL_DIR)/$(BINARY)"

clean:
	rm -rf $(BINARY) $(BUILD_DIR)

# ==============================================================================
# Quality Gate Tiers
# ==============================================================================
gate-fast: fmt-check vet lint build
	@echo "✅ [Tier 1] gate-fast passed"

gate: gate-fast mod-check test-race coverage sec-vuln sec-secrets
	@echo "✅ [Tier 2] gate passed"

gate-full: gate e2e duplication
	@echo "✅ [Tier 3] gate-full passed"

# ==============================================================================
# Tooling Setup
# ==============================================================================
tools:
	@mkdir -p $(TOOLS_DIR)
	GOBIN=$(TOOLS_DIR) go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@latest
	GOBIN=$(TOOLS_DIR) go install golang.org/x/vuln/cmd/govulncheck@latest
	@echo "✅ Tools installed in $(TOOLS_DIR)"

# ==============================================================================
# Individual Gate Checks
# ==============================================================================
fmt:
	gofmt -s -w .

fmt-check:
	@unformatted=$$(gofmt -l .); \
	if [ -n "$$unformatted" ]; then \
		echo "❌ Unformatted files found (run 'make fmt'):"; \
		echo "$$unformatted"; \
		exit 1; \
	fi

vet:
	go vet ./...

lint:
	@test -x $(GOLANGCI_LINT) || (echo "❌ golangci-lint not found. Run 'make tools'." && exit 1)
	$(GOLANGCI_LINT) run ./...

mod-check:
	go mod verify
	@go mod tidy -diff || (echo "❌ go.mod/go.sum not tidy (run 'go mod tidy')." && exit 1)

test:
	go test -v ./...

test-race:
	go test -race -count=1 ./cmd/... ./internal/...

coverage:
	@mkdir -p $(BUILD_DIR)
	@go test -coverprofile=$(COV_FILE) ./internal/...
	@total=$$(go tool cover -func=$(COV_FILE) | awk '/^total:/ {gsub(/%/, "", $$3); print $$3}'); \
	echo "📊 Total coverage: $${total}% (threshold: $(COV_MIN)%)"; \
	awk -v cov="$$total" -v min="$(COV_MIN)" 'BEGIN { if (cov + 0 < min + 0) exit 1 }' \
		|| (echo "❌ Coverage $${total}% is below minimum $(COV_MIN)%" && exit 1)

e2e:
	go test -v -count=1 ./test/e2e/...

sec-vuln:
	@test -x $(GOVULNCHECK) || (echo "❌ govulncheck not found. Run 'make tools'." && exit 1)
	$(GOVULNCHECK) ./...

sec-secrets:
	@if [ -z "$(GITLEAKS)" ]; then \
		echo "⚠️  gitleaks not installed; skipping secret scan (install gitleaks for full enforcement)"; \
		exit 1; \
	fi
	$(GITLEAKS) detect --source . --no-git

duplication:
	@command -v dupl >/dev/null 2>&1 || (echo "⚠️  dupl not installed (go install github.com/mibk/dupl@latest)"; exit 0)
	dupl -t 100 ./internal/...
```

---

## 6. 통과/실패 기준 및 예외 처리 정책

### 6.1 게이트 기준 요약

| 카테고리 | 타겟 | Pass 조건 | Failure 시 동작 |
| :--- | :--- | :--- | :--- |
| 포맷팅 | `fmt-check` | `gofmt -l` 출력 없음 | 즉시 중단 (`make fmt` 안내) |
| 정적 분석/복잡도/SAST/아키텍처 | `lint` | `golangci-lint` 이슈 0건 | 즉시 중단 |
| 빌드 & 모듈 | `build`, `mod-check` | 컴파일 성공 및 `go.mod` tidy | 즉시 중단 |
| 동시성 테스트 | `test-race` | 실패 0건, 레이스 0건 | 즉시 중단 |
| 커버리지 | `coverage` | 임계치(`COV_MIN`) 이상 | 즉시 중단 |
| 취약점/시크릿 | `sec-vuln`, `sec-secrets` | 취약점/시크릿 0건 | 즉시 중단 |

### 6.2 린터 예외 허용(`nolint`) 원칙
- 포괄적 억제(`//nolint`)는 금지하며, 반드시 특정 린터명과 사유를 명시합니다.
  - 허용 예시: `//nolint:gosec // 사용자 지정 정책 파일 경로를 의도적으로 읽음`
- `nolintlint` 린터를 추후 활성화하여 사유 없는 `nolint` 주석을 차단할 수 있습니다.

---

## 7. 단계별 도입 로드맵

| 단계 | 범위 | 목표 산출물 |
| :--- | :--- | :--- |
| **Phase 1 (기반 구축)** | `Makefile` 확장, `.golangci.yml` 도입, `.gitignore`에 `.bin/`, `.build/` 추가 | `make gate-fast` 및 `make test-race` 정상 통과, 기존 코드 린트 위반 정리 |
| **Phase 2 (보안 & 커버리지)** | `coverage` 임계치 측정 및 설정, `govulncheck`, `gitleaks`, `depguard` 활성화 | `make gate` 전면 통과, CI 워크플로우(GitHub Actions 등) 연동 |
| **Phase 3 (워크플로우 통합)** | `make gate-full` 정비, `DEV → TEST` 핸드오프 전 `make gate` 실행을 표준 체크리스트로 통합 | 핸드오프/릴리스 파이프라인 자동 검증 체계 완성 |
