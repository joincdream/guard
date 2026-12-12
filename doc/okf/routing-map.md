---
type: reference
title: Task-to-File Routing Map
description: Direct lookup table mapping common engineering tasks to exact source files in guard.
status: active
last_updated: 2026-12-12
tags: [routing, navigation, codebase-map]
---

# Task-to-File Routing Map

작업 주제에 해당하는 섹션의 파일만 직접 열람하십시오. 전체 디렉토리 탐색을 피하기 위한 최단 경로 테이블입니다.

## 1. Core Policy Engine

| 변경/조사 대상 | 핵심 파일 |
| :--- | :--- |
| 정책 평가 규칙(read/write/command) | `internal/core/evaluator.go`, `internal/core/matcher.go` |
| 셸 명령 우회 탐지 | `internal/core/command.go` |
| 경로 그룹 및 정규화 | `internal/core/groups.go`, `internal/core/path_normalizer.go` |
| 정책 YAML 로드·검증 | `internal/hub/policy/model.go`, `internal/hub/policy/loader.go` |
| 워크스페이스 정책 파일 | `guard-policy.yaml` |

## 2. Handoff Protocol & SQLite Store

| 변경/조사 대상 | 핵심 파일 |
| :--- | :--- |
| CLI 서브커맨드 (`guard handoff ...`) | `cmd/guard/handoff.go` |
| 계약 인터페이스 및 도메인 모델 (PLAN 소유) | `internal/hub/handoff/contract.go`, `internal/hub/handoff/model.go` |
| 상태 전이 규칙 및 코디네이터 | `internal/hub/handoff/rules.go`, `internal/hub/handoff/coordinator.go` |
| SQLite WAL 저장소 (`handoff_tickets`, `handoff_transitions`) | `internal/hub/handoff/sqlite_store.go` |
| 마크다운 보드 및 템플릿 렌더링 | `internal/hub/handoff/board_writer.go`, `internal/hub/handoff/template_renderer.go`, `internal/hub/handoff/templates/` |
| 라우팅·인박스·감시 | `internal/hub/handoff/router.go`, `internal/hub/handoff/envelope.go`, `internal/hub/handoff/watcher.go`, `internal/hub/handoff/queue.go` |

## 3. TUI Control Tower

| 변경/조사 대상 | 핵심 파일 |
| :--- | :--- |
| TUI 진입점 및 계약 | `internal/adapters/tui/control_tower.go`, `internal/adapters/tui/contract.go`, `internal/adapters/tui/app.go` |
| Bubble Tea 상태·업데이트·뷰 | `internal/adapters/tui/model.go`, `internal/adapters/tui/update.go`, `internal/adapters/tui/view.go` |
| 모달 및 스타일 | `internal/adapters/tui/modal.go`, `internal/adapters/tui/handoff_modal.go`, `internal/adapters/tui/styles.go` |

## 4. Web Control Tower Backend

| 변경/조사 대상 | 핵심 파일 |
| :--- | :--- |
| `guard-web` 바이너리 진입점 | `cmd/guard-web/main.go` |
| 공개 계약 및 컴파일 타임 계약 락 (PLAN 소유) | `internal/adapters/web/contract/` (`schema/vault.go` 포함), `internal/adapters/web/contract_check_test.go` |
| HTTP/SSE 서버 및 정적 에셋 임베딩 | `internal/adapters/web/server.go`, `internal/adapters/web/assets.go`, `internal/adapters/web/internal/` |
| 멀티 Vault 런타임 풀·저장소·CRUD API | `internal/adapters/web/internal/storage/vault_repo.go`, `internal/adapters/web/internal/service/vault_manager.go`, `internal/adapters/web/internal/api/vault_handler.go` |

## 5. Web Control Tower Frontend

| 변경/조사 대상 | 핵심 파일 |
| :--- | :--- |
| 글로벌 디자인 토큰 (Single Source of Truth) | `web/src/styles/tokens.css`, `web/src/style.css` |
| 프론트엔드 계약 타입 및 검사기 (PLAN 소유) | `web/src/contract/schema.ts`, `web/src/contract/api.ts`, `web/src/contract/store.ts`, `web/src/contract/components.ts`, `web/scripts/contract-check.mjs` |
| HTTP / SSE 클라이언트 | `web/src/api/httpClient.ts`, `web/src/api/guardApi.ts`, `web/src/api/sseClient.ts` |
| Pinia 스토어 및 SSE 동기화 | `web/src/stores/useVaultStore.ts`, `web/src/stores/useSessionStore.ts`, `web/src/stores/useThreadStore.ts`, `web/src/stores/useFileStore.ts`, `web/src/stores/useEventSync.ts`, `web/src/stores/registry.ts` |
| 레이아웃·Vault 스위처·세션·스레드·파일·공용 UI 컴포넌트 | `web/src/App.vue`, `web/src/components/layout/` (`VaultSwitcher.vue`, `AddVaultModal.vue`), `web/src/components/session/`, `web/src/components/thread/`, `web/src/components/file/`, `web/src/components/ui/` |

## 6. Hook, Launcher, Setup, Vault & i18n

| 변경/조사 대상 | 핵심 파일 |
| :--- | :--- |
| CLI 메인 디스패처 (`guard ...`) | `cmd/guard/main.go`, `cmd/guard/init.go`, `cmd/guard/doc.go`, `cmd/guard/template_doc.go` |
| `PreToolUse` 훅 어댑터 | `internal/adapters/hook/handler.go`, `internal/adapters/hook/payload.go`, `internal/adapters/hook/path_normalizer.go` |
| Zero-Config 런처 및 세션·Vault 허브 | `internal/adapters/launcher/launcher.go`, `internal/adapters/launcher/bootstrap.go`, `internal/hub/session/{manager.go,gc.go,workspace.go}`, `internal/hub/vault/{model.go,contract.go,registry.go}` |
| `guard init` / `guard doctor` | `internal/hub/setup/initializer.go`, `internal/hub/setup/detector.go`, `internal/hub/setup/doctor.go`, `internal/hub/setup/hooks_merge.go`, `internal/hub/setup/templates.go` |
| 다국어 메시지 (ko/en) | `internal/i18n/i18n.go`, `internal/i18n/locales/ko.json`, `internal/i18n/locales/en.json` |
| E2E 테스트 (TEST/REVIEW/ALL 모드) | `test/e2e/` |

## Related
- [ignore-and-boundaries.md](./ignore-and-boundaries.md)
- [architecture.md](./architecture.md)
- [contracts-and-design.md](./contracts-and-design.md)
