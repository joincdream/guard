---
type: playbook
title: Build, Quality Gates & Handoff Workflows
description: Standard Makefile commands, thread reset procedures, and multi-mode handoff/review playbooks.
status: active
last_updated: 2026-12-04
tags: [workflow, makefile, quality-gate, handoff]
---

# Build, Quality Gates & Handoff Workflows

## 1. Common Makefile Commands (`Makefile`)

| 목적 | 명령어 | 비고 |
| :--- | :--- | :--- |
| CLI 로컬 빌드 | `make build` | `./guard` 생성 (`DEV` 모드에서 `make install` 금지) |
| Web 전체 빌드 (SPA 임베드 포함) | `make build-web-full` | `web/dist` → `internal/adapters/web/dist` 동기화 후 `./guard-web` 빌드 |
| Frontend 타입·린트 | `make lint-frontend` | `vue-tsc --noEmit` + `eslint` |
| Frontend 계약·토큰 검사 | `make contract-check-frontend` | `vue-tsc` + 디자인 토큰 위반 0건 + 그림자 계약 선언 검사 |
| Frontend 단위 테스트 | `make test-frontend` | `vitest --run` (`TEST`/`REVIEW`/`ALL` 모드) |
| Web 결정론적 리뷰 전체 | `make review-web` | `go vet` + `lint-web` + `contract-check-web` + `go test -race` |
| 품질 게이트 Tier 1 / 2 / 3 | `make gate-fast` / `make gate` / `make gate-full` | Tier 2는 커버리지(55%↑)·보안 스캔 포함 |
| 핸드오프 스레드 전체 초기화 | `make clean-threads` | `sqlite3` 있으면 `guard-web` 재시작 없이 테이블만 비움; `CLEAN_LEGACY=1`로 `~/.guard/handoff/queue.json`도 제거 |
| 특정 스레드만 삭제 | `make clean-threads ROOT_ID=<id>` | 해당 `root_id`의 보드 파일과 DB 레코드만 삭제 |

## 2. Multi-Mode Handoff Protocol (`.agents/rules/guard-workflow.md`)

- **수신 확인**: `guard handoff inbox` 또는 `$GUARD_INBOX_PATH`
- **완료 처리**: 작업 종료 후 반드시 `guard handoff ack <id>`
- **위임 발행**:
  ```bash
  guard handoff send --to <plan|dev|test|review|all|sessionId> \
    --type <task|verify|fix|review> \
    --ref <참조문서> --targets <수정대상> \
    -m "<80자 이내 1줄 제목>" --payload "<마크다운 본문>"
  ```
- **승인 경계**: `guard handoff approve`는 사용자 전용 명령 (에이전트 실행 금지)

## 3. REVIEW Mode Protocol (`.agents/rules/guard-review.md`)

1. 결정론적 검증: `guard-web` 변경 시 `make review-web` 실행
2. 의미론적 리뷰: `git diff`와 `References` 설계서 대조 (임의 폴백, 에러 삼킴, 계약 우회, 보안/동시성 점검)
3. 결과 처리: 직접 수정 금지 — 통과 시 `guard handoff ack <id>`, 결함 발견 시 `guard handoff send --to <dev|plan|test> --type fix`

## Related
- [index.md](./index.md)
- [ignore-and-boundaries.md](./ignore-and-boundaries.md)
