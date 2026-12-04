---
type: architecture
title: Guard System Architecture Overview
description: High-level 3-layer Go backend architecture, storage model, and Vue 3 web control tower layout.
status: active
last_updated: 2026-12-04
tags: [architecture, backend, frontend, storage]
---

# Guard System Architecture Overview

`guard`는 AI 에이전트(`agy`)의 도구 호출(`PreToolUse`)을 가로채어 모드별 정책을 강제하고, 세션·핸드오프 워크플로우를 TUI(`guard top`)와 Web(`guard-web`)으로 관제하는 로컬 개발 도구입니다.

## 1. Go 3-Layer Architecture

1. **Adapters Layer (`cmd/`, `internal/adapters/`)**
   - `cmd/guard`: CLI 엔트리포인트 (`init`, `doctor`, `hook`, `handoff`, `dev/test/plan/all`, `top`, `status`, `clean`)
   - `cmd/guard-web`: 독립 로컬 HOTL 웹 대시보드 서버 (기본 `127.0.0.1:8787`)
   - `internal/adapters/hook`: `PreToolUse` stdin JSON 파싱, 경로 정규화, 차단 응답 출력
   - `internal/adapters/launcher`: `guard <mode> <cmd>` 프로세스 런처 및 세션 등록/정리
   - `internal/adapters/tui`: Bubble Tea 기반 `guard top` 콘솔
   - `internal/adapters/web`: REST API + SSE 실시간 이벤트 스트림 + 임베드된 SPA 서빙
2. **Core Engine (`internal/core/`)**
   - 외부 I/O 없는 순수 정책 평가 로직 (`evaluator.go`, `matcher.go`, `command.go`, `groups.go`, `path_normalizer.go`)
3. **State & Policy Hub (`internal/hub/`)**
   - `internal/hub/policy`: `guard-policy.yaml` 탐색 및 파싱
   - `internal/hub/session`: `~/.guard/sessions/<id>.json` 파일 기반 무상태 세션 관리 및 PID 기반 GC
   - `internal/hub/handoff`: SQLite WAL(`.guard/state.db`) + 마크다운 보드(`.guard/board/`) 기반 핸드오프 티켓/스레드 상태 머신
   - `internal/hub/setup`: 프로젝트 스택 감지, `guard init` 자동 구성, `guard doctor` 자가 진단

## 2. Runtime Storage Locations

- **세션 상태**: `~/.guard/sessions/<session-id>.json`
- **핸드오프 DB**: `<workspace>/.guard/state.db` (`handoff_tickets`, `handoff_transitions`, WAL 모드)
- **핸드오프 보드**: `<workspace>/.guard/board/` (마크다운 렌더링 출력)
- **레거시 마이그레이션 소스**: `~/.guard/handoff/queue.json` (`state.db`가 비어 있을 때 1회 자동 이관)

## 3. Web Frontend Architecture (`web/src/`)

- **스택**: Vue 3 + TypeScript + Pinia + Tailwind CSS v4 + Vite (`web/dist` → `internal/adapters/web/dist`로 동기화 후 Go `embed`)
- **단방향 데이터 흐름**: `contract/`(타입) → `api/`(HTTP/SSE) → `stores/`(Pinia 상태 + SSE 이벤트 동기화) → `components/`(UI)
- **스타일 시스템**: `web/src/styles/tokens.css`의 `@theme` 시맨틱 토큰만 사용 (하드코딩 색상/인라인 스타일 0건 유지)

## Related
- [routing-map.md](./routing-map.md)
- [contracts-and-design.md](./contracts-and-design.md)
