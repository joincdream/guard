# AGENTS.md

`guard` (`agy-guard`) 저장소에서 작업하는 모든 AI 에이전트를 위한 최상위 가이드입니다.

## 1. Read OKF First (Progressive Disclosure)

전체 저장소를 `find`/`grep`으로 탐색하기 전에 **`doc/okf/index.md`** 를 먼저 읽고, 현재 작업에 필요한 문서만 선택적으로 열람하십시오.

- 진입점: [`doc/okf/index.md`](doc/okf/index.md)
- 태스크별 파일 라우팅: [`doc/okf/routing-map.md`](doc/okf/routing-map.md)
- 제외 경로 및 모드 경계: [`doc/okf/ignore-and-boundaries.md`](doc/okf/ignore-and-boundaries.md)
- 아키텍처 개요: [`doc/okf/architecture.md`](doc/okf/architecture.md)
- 계약·스펙·디자인 토큰: [`doc/okf/contracts-and-design.md`](doc/okf/contracts-and-design.md)
- 빌드·게이트·핸드오프: [`doc/okf/workflows.md`](doc/okf/workflows.md)

## 2. Do Not Scan (Noise & Generated Paths)

명시적 요청이 없는 한 아래 경로는 읽기·검색 대상에서 제외하십시오:

- `web/node_modules/`, `web/dist/`, `internal/adapters/web/dist/`
- `.build/`, `.bin/`, `.guard/`, `.git/`, `.obsidian/`
- `chat/`, `tutor/`, `*.pdf`, `guard`, `guard-web`
- `doc/research/`, `doc/dev/`, `doc/test/qa-*.md`

## 3. Architecture & Core Invariants

- **Go 3-Layer Backend**: `cmd/` & `internal/adapters/` (`hook`, `launcher`, `tui`, `web`) → `internal/hub/` (`policy`, `session`, `handoff`, `setup`) → `internal/core/` (순수 정책 엔진, I/O 없음).
- **Web Frontend (`web/src/`)**: Vue 3 + TypeScript + Pinia + Tailwind CSS v4.
  - 디자인 토큰 단일 정본: `web/src/styles/tokens.css` (`web/src/style.css`에서 로드).
  - 모든 Vue 컴포넌트는 `@theme` 시맨틱 토큰만 사용하며, 원시 색상(`#hex`, `rgb()`, `bg-slate-*`), 인라인 `style=`, 임의 대괄호 값(`[...]`), `<style>` 블록을 금지합니다.
- **Contract-First**: `**/model.go`, `**/contract.go`, `**/contract/**`, `**/contract_check_test.go`, `web/src/contract/**`는 PLAN 소유 계약 파일입니다. DEV/TEST 모드에서 임의 수정·우회하지 말고 PLAN에 핸드오프로 요청하십시오.

## 4. Guardrail Modes & Handoff Workflow

이 저장소는 `guard-policy.yaml`로 모드별 접근을 물리적으로 제어합니다:

- **DEV**: 테스트 파일(`*_test.go`, `*.test.ts`, `*.spec.ts`) 읽기/쓰기, 테스트 실행(`go test`, `make test`, `vitest`), 계약 파일 수정, `make install` 차단.
- **PLAN**: 계약 파일(`model.go`, `contract.go`, `contract/**`, `contract_check_test.go`) 외 프로덕션 구현 코드 수정 차단.
- **TEST**: `doc/**`, `test/**`, 테스트 파일, 계약 파일 외 열람/수정 차단.
- **REVIEW**: `doc/review/**` 외 모든 파일 수정 및 저장소 변경 명령 차단.

모드 간 작업 인계는 `.agents/rules/guard-workflow.md`를 따릅니다:
- 수신 확인: `guard handoff inbox` (또는 `$GUARD_INBOX_PATH`)
- 위임 발행: `guard handoff send --to <plan|dev|test|review|all|sessionId> --type <task|verify|fix|review> --thread <root-id> --ref <문서> --targets <대상> -m "<80자 이내 제목>" --payload "<마크다운 본문>"`
- `guard handoff approve` / `reject` / `close` / `reopen` / `delete`는 사용자 전용 명령입니다.

## 5. Key Commands

```bash
make build              # CLI 로컬 빌드 (./guard)
make build-web-full     # SPA 빌드·임베드 포함 웹 서버 빌드 (./guard-web)
make lint-frontend      # web/ vue-tsc + eslint
make contract-check-frontend  # web/ vue-tsc + 디자인 토큰·그림자 계약 검사
make review-web         # guard-web 전체 결정론적 리뷰 (vet + lint + contract-check + race + frontend contract-check)
make gate-fast          # Tier 1 품질 게이트 (fmt-check + vet + lint + build)
make clean-threads      # 핸드오프 스레드 전체 초기화 (단일 삭제: ROOT_ID=<id>)
```

## 6. Response Style

- 결론부터 간결하게 답한다.
- 의사결정에 방해가 되는 사족, 불필요한 부연 설명을 붙이지 않는다.
- 특히 기획·의사결정 단계에서는 자체적으로 해결 가능한 구현 세부사항을 미리 나열하지 않고, 실제 불가 사유(Blocker)나 사용자 판단이 필요한 사항만 보고한다.
