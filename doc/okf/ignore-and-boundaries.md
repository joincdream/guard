---
type: guardrail
title: Ignore Paths & Mode Access Boundaries
description: Noise directories to exclude from AI context and physical guardrail boundaries defined by guard-policy.yaml.
status: active
last_updated: 2026-12-04
tags: [ignore, boundaries, guard-policy, token-efficiency]
---

# Ignore Paths & Mode Access Boundaries

불필요한 토큰 소모와 정책 위반(`POLICY VIOLATION` / `CONTRACT LOCK`)을 방지하기 위한 경계 문서입니다.

## 1. Do Not Read / Exclude from Search (Noise & Generated)

명시적 요청이 없는 한 아래 경로는 `read_file`, `grep`, `find` 대상에서 제외합니다:

| 경로 | 제외 사유 |
| :--- | :--- |
| `web/node_modules/` | 외부 npm 패키지 (수만 개 파일) |
| `web/dist/`, `internal/adapters/web/dist/` | Vite 빌드 산출물 및 Go 임베드용 복사본 (원본은 `web/src/`) |
| `.build/`, `.bin/` | 커버리지 산출물 및 로컬 린터 바이너리 |
| `.guard/` | 런타임 SQLite DB(`state.db*`) 및 생성된 마크다운 보드(`board/`) |
| `guard`, `guard-web` | 루트에 빌드된 바이너리 실행 파일 |
| `.obsidian/`, `.git/` | 에디터 메타데이터 및 Git 내부 오브젝트 |
| `chat/`, `tutor/`, `*.pdf` | 대화 미러링 로그 및 외부 참고 PDF (`an71_*.pdf`) |
| `doc/research/` | 과거 벤치마크·리서치 메모 (현재 구현 스펙 아님) |
| `doc/test/qa-*.md` | 과거 Phase별 완료 QA 리포트 (최신 계약은 `doc/spec/`, `doc/contract/`) |
| `doc/dev/` | 완료된 초기 개발 계획서 (현재 코드는 `internal/` 및 `doc/spec/`이 정본) |

## 2. Mode-Based Physical Guardrails (`guard-policy.yaml`)

현재 세션 모드에 따라 아래 접근이 물리적으로 차단됩니다. 차단 경로는 탐색·수정하지 말고 핸드오프로 위임하십시오.

| 모드 | 읽기 제한 | 쓰기 제한 | 명령 제한 |
| :--- | :--- | :--- | :--- |
| **DEV** | `*_test.go`, `*.test.ts`, `*.spec.ts` 차단 | 테스트 파일 + 계약 파일(`**/model.go`, `**/contract.go`, `**/contract/**`, `web/src/styles/tokens.css`, `web/scripts/contract-check.mjs`) 차단 | `go test*`, `make test*`, `npm test*`, `vitest`, `make install*` 차단 |
| **PLAN** | 제한 없음 | 계약 파일(`model.go`, `contract.go`, `contract/**`, `contract_check_test.go`) 외 프로덕션 구현 코드(`internal/`, `cmd/`, `web/src/`) 수정 차단 | 제한 없음 |
| **TEST** | `doc/**`, `test/**`, 테스트 파일, 계약 파일(`model.go`, `contract.go`, `contract/**`), `web/src/styles/tokens.css`, `web/{package,tsconfig,vitest.config}.*` **외 모두 차단** | `doc/**`, `test/**`, 테스트 파일 **외 모두 차단** (`contract_check_test.go` 수정 차단) | `git diff/show/log -p`, `rg`, `grep`, `awk`, `sed` 차단 |
| **REVIEW** | 제한 없음 | `doc/review/**` 외 모든 파일 수정 차단 | `git commit/push/reset/checkout/clean`, `make install/fmt`, `rm`, `mv` 차단 |

> **참고**: 이 OKF 번들은 `doc/okf/` 아래에 위치하므로 `DEV`, `PLAN`, `TEST`, `REVIEW`, `ALL` 모든 모드에서 차단 없이 읽을 수 있습니다.

## Related
- [index.md](./index.md)
- [contracts-and-design.md](./contracts-and-design.md)
