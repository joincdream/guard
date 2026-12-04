---
okf_version: "0.3"
type: index
title: Guard (agy-guard) Knowledge Bundle
description: Progressive-disclosure codebase map and ignore boundaries for AI agents working on guard.
status: active
last_updated: 2026-12-04
---

# Guard (agy-guard) OKF Knowledge Index

> **AI 에이전트 필독 (Progressive Disclosure)**:
> 전체 저장소를 무작정 `find`/`grep`하지 말고, 이 인덱스에서 현재 작업에 해당하는 문서 1~2개만 선택한 뒤 지정된 소스 파일로 바로 이동하십시오.

## 1. Bundle Documents

| 문서 | 유형 (`type`) | 언제 읽는가 |
| :--- | :--- | :--- |
| [routing-map.md](./routing-map.md) | `reference` | **가장 먼저**: 기능/버그/리팩토링 작업 시 수정·조회할 정확한 파일 경로 찾기 |
| [ignore-and-boundaries.md](./ignore-and-boundaries.md) | `guardrail` | **필수 확인**: 읽지 말아야 할 노이즈·생성물 경로 및 `DEV`/`PLAN`/`TEST`/`REVIEW` 모드 경계 |
| [architecture.md](./architecture.md) | `architecture` | 3-Layer 백엔드 구조, SQLite/Board 저장소, Vue 3 웹 대시보드 아키텍처 파악 |
| [contracts-and-design.md](./contracts-and-design.md) | `reference` | PLAN 소유 계약 파일(`contract.go`, `model.go`, `contract/**`), 정본 스펙(`doc/spec`, `doc/contract`), 프론트엔드 디자인 토큰 |
| [workflows.md](./workflows.md) | `playbook` | `Makefile` 빌드·품질 게이트, Handoff 프로토콜, 쓰레드 초기화, REVIEW 절차 |
| [log.md](./log.md) | `log` | OKF 번들 변경 이력 |

## 2. Quick Start by Task

- **정책 평가 / 경로 정규화 / 커스텀 모드**: [routing-map.md#1-core-policy-engine](./routing-map.md#1-core-policy-engine)
- **Handoff CLI / SQLite / 마크다운 보드**: [routing-map.md#2-handoff-protocol--sqlite-store](./routing-map.md#2-handoff-protocol--sqlite-store)
- **TUI (`guard top`)**: [routing-map.md#3-tui-control-tower](./routing-map.md#3-tui-control-tower)
- **Web 대시보드 백엔드 (`guard-web`)**: [routing-map.md#4-web-control-tower-backend](./routing-map.md#4-web-control-tower-backend)
- **Web 대시보드 프론트엔드 (`web/src`)**: [routing-map.md#5-web-control-tower-frontend](./routing-map.md#5-web-control-tower-frontend)
- **초기화·진단 (`guard init` / `doctor`) 및 Hook/Launcher**: [routing-map.md#6-hook-launcher-setup--i18n](./routing-map.md#6-hook-launcher-setup--i18n)

## 3. Hard Ignore Summary (Never Scan)

아래 경로는 빌드 산출물, 외부 의존성, 대화 로그, 런타임 DB이므로 검색·탐색에서 항상 제외합니다(상세: [ignore-and-boundaries.md](./ignore-and-boundaries.md)):

- `web/node_modules/`, `web/dist/`, `internal/adapters/web/dist/`
- `.build/`, `.bin/`, `.guard/`, `.git/`, `.obsidian/`
- `chat/`, `tutor/`, `*.pdf`, `guard`, `guard-web` (로컬 바이너리)
- `doc/research/`, `doc/test/qa-*.md` (명시적 요청 시에만 참조)
