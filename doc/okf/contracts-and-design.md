---
type: reference
title: Contracts, Specifications & Design Tokens
description: Authoritative index of PLAN-owned contract files, spec documents, and frontend design tokens.
status: active
last_updated: 2026-12-12
tags: [contracts, spec, design-tokens, plan-owned]
---

# Contracts, Specifications & Design Tokens

구현이나 테스트 작성 전 **정본(Source of Truth)** 을 확인할 때 이 문서의 경로만 참조하십시오.

## 1. PLAN-Owned Contract Files (Locked in DEV Mode)

아래 파일은 `guard-policy.yaml`의 `guard-contract-files-write` 규칙으로 보호됩니다. 변경이 필요하면 DEV에서 우회하지 말고 PLAN에 요청하십시오.

- **Go 도메인/어댑터 계약**:
  - `internal/hub/policy/model.go`
  - `internal/hub/session/model.go`
  - `internal/hub/vault/model.go`, `internal/hub/vault/contract.go`
  - `internal/hub/handoff/model.go`, `internal/hub/handoff/contract.go`
  - `internal/adapters/tui/model.go`, `internal/adapters/tui/contract.go`
  - `internal/adapters/web/contract/` (Go 웹 API·DTO·Vault·에러 계약, `schema/vault.go` 포함)
  - `internal/adapters/web/contract_check_test.go` (컴파일 타임 생성자 락 + AST 계약 검사)
- **Frontend 계약 및 디자인 토큰 (DEV 수정 차단)**:
  - `web/src/contract/schema.ts`
  - `web/src/contract/api.ts`
  - `web/src/contract/store.ts`
  - `web/src/contract/components.ts` (컴포넌트 Props/Emits 계약)
  - `web/src/styles/tokens.css` (글로벌 CSS 디자인 토큰 단일 정본)

## 2. Authoritative Spec & Contract Docs

- **핵심 스펙 (`doc/spec/`)**:
  - `doc/spec/01_core_policy_contract.md` — 정책 매칭·평가 규칙
  - `doc/spec/02_session_hub_contract.md` — 세션 상태 및 GC 규약
  - `doc/spec/03_adapters_cli_contract.md` — CLI/Hook/Launcher 계약
  - `doc/spec/04_edge_cases_and_invariants.md` — 불변식 및 엣지 케이스
  - `doc/spec/05_handoff_protocol_contract.md` — 핸드오프 프로토콜 규약
  - `doc/spec/06_init_automation_contract.md` — `guard init` / `doctor` 계약
- **기능 계약 (`doc/contract/`)**:
  - `doc/contract/01_custom_mode_contract.md`
  - `doc/contract/02_tui_handoff_ux_contract.md`
  - `doc/contract/03_handoff_v2_contract.md`
- **최신 설계 문서 (`doc/`)**:
  - `doc/13_handoff_v2_ticket_design.md` — Handoff v2 스레드/SQLite/보드 설계
  - `doc/14_plan_dev_contract_boundary_design.md` — PLAN↔DEV 계약 경계
  - `doc/15_handoff_template_customization_design.md` — 핸드오프 템플릿 커스터마이징
  - `doc/16_web_control_tower_backend_design.md` — `guard-web` 백엔드 설계
  - `doc/17_web_control_tower_frontend_design.md` — `guard-web` 프론트엔드 설계
  - `doc/task/22_ag7_workspace_session_isolation_plan.md` — Obsidian Vault 모델 멀티 워크스페이스 격리 및 통합 관제 설계 (`AG-7`)

## 3. Global Design Tokens (`guard-web`)

- **단일 정의 파일**: `web/src/styles/tokens.css` (로드 진입점: `web/src/style.css`)
- **규칙**: 모든 Vue 컴포넌트(`web/src/**/*.vue`)는 `@theme` 시맨틱 토큰(`bg-canvas`, `bg-surface`, `text-fg-primary`, `text-status-*` 등)만 사용해야 하며, 원시 색상(`#hex`, `rgb()`, `bg-slate-*`), 인라인 `style=`, 임의 대괄호 값(`[...]`), `<style>` 블록을 금지합니다.

## Related
- [ignore-and-boundaries.md](./ignore-and-boundaries.md)
- [routing-map.md](./routing-map.md)
