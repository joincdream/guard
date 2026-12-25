---
ticket: AG-25
thread: hnd-20261225-12c52cba
review_target: plan
verdict: APPROVED
p0: 0
p1: 0
p2: 1
gates: N/A (설계 전용 리뷰 — 1차 P1 3건 전량 해소 확인)
date: 2026-12-25
tags: [guard, hotl-review, AG-25]
---

# [AG-25] HOTL 사전 설계 리뷰 리포트 (PLAN)

> [!success] 판정: APPROVED (P0: 0 · P1: 0 · P2: 1)
> **게이트**: N/A (설계 전용 리뷰) · **범위 준수**: 적정 (프론트엔드 전용, Go 변경 없음, 계약 최소 확장) · **예상 검토 시간**: ~30초

## 1. 핵심 요약 (3줄 이내)
- 1차 사전 리뷰의 P1 3건(`fitToWeb` 1클릭 유도 및 `hostCols`/`hostRows` 복원, `controlMode` 영속화·타 Vault `watch` 강제 초기화·캔버스/버튼 명시 포커스, 컴팩트 2행 고정 헤더 및 `[✕]` 우상단 고정)이 [39_terminal_primary_workspace_ux_plan.md](../task/39_terminal_primary_workspace_ux_plan.md)에 전량 정합하게 반영되었습니다.
- 터미널 전용 다크 팔레트(`@theme --color-terminal-*`), 하단/우측 분할 및 4단계 비율 프리셋, 사이드바 재클릭 토글(`P2-1`), 비파괴적 Stage 0 계약 모두 브라우저 주력 워크스페이스 목표를 오버엔지니어링 없이 달성할 수 있는 수준으로 확정되어 **Stage 0 착수를 승인**합니다.

## 2. 운영자 판단 필요 (`P0 · P1`)
- 없음 — 바로 Stage 0 계약 동결 및 `DEV` 위임 진행 가능합니다.

## 3. 위험 경계 요약 (Risk Radar)
| 영역 | 상태 | 요약 |
| :--- | :---: | :--- |
| 계약 / 스키마 | 변경됨 (적정) | `TerminalDockPosition`, 선택적 Props(`terminalDock?`, `dockPosition?`), `changeDockPosition` 추가 및 `SidebarPaneEmits` 무변경 — 하위 호환·비파괴적 |
| 보안 / 격리 / 정책 | 통과 | 타 Vault 전환 시 `localStorage` 선호와 무관하게 `watch` 강제 초기화, 탭 전환 시 비자동 포커스로 `WORKING` 세션 오입력·`Esc` 중단 차단, 디자인 토큰 계약(`contract-check.mjs`) 100% 준수 |
| 범위 적정성 (PLAN) | 통과 | Go 백엔드 변경 없음, 기존 `localStorage` 키 하위 호환 유지, 컴팩트 2행 고정 헤더(~56px)로 우측 40~50% 분할 가용성 확보 |

## 4. 참고 사항 (`P2 이하 · 세부 정보`) — 클릭하여 펼치기

> [!info]- P2-1: §3 ASCII 와이어프레임의 `[✕]` 위치가 §2.2(3) 본문과 미세 불일치 (비차단)
> - §2.2(3) 본문에는 `[✕]` 닫기 버튼이 **1행 우상단 상시 고정**으로 명시되어 있으나, §3 ASCII 와이어프레임에는 2행 우측에 남아 있습니다. Stage 1 `DEV` 구현 시 정본인 §2.2(3) 기준으로 1행 우상단에 배치하면 되며, Stage 0 진행 시 와이어프레임만 1줄 맞춰두면 더욱 깔끔합니다.
> - 관련 문서: [39_terminal_primary_workspace_ux_plan.md:88-90 (IDE 열기)](vscode://file/mnt/data/mytask/kms/guard/doc/task/39_terminal_primary_workspace_ux_plan.md:88)

> [!note]- 1차 P1 3건 해소 대조 내역
> - **P1-1 해소**: §2.3에 `fitToWeb=false` 1행 `[창 맞춤]` 1클릭 유도 및 `hostCols`/`hostRows` 보관 후 해제 시 즉시 복원(추가 `resize` 프레임 미전송) 명시.
> - **P1-2 해소**: §2.3에 `guard-web-terminal-control-mode` 영속화, 타 Vault 전환 시 메모리 `watch` 강제 초기화, 드로어 오픈/탭 전환 시 자동 포커스 생략(캔버스 클릭 또는 `직접 제어` 명시 클릭 시에만 포커스) 명시.
> - **P1-3 해소**: §2.2(3)에 컴팩트 2행 고정 헤더(~56px), 긴 상태 배지 제거, 1행 세션 탭 스크롤 + `[✕]` 우상단 고정 및 2행 제어/도킹/프리셋 배치 명시.
> - **Stage 2 동기화**: §5에 신규 3대 요구사항 + 기존 `ag23`/`ag24` 테스트 동기화 범위 빠짐없이 반영 확인.

## 5. 다음 액션
- `PLAN`으로 사전 설계 승인 회신(`--to plan --type review --thread hnd-20261225-12c52cba --ref doc/review/ag25_terminal_primary_workspace_pre_review.md`) 발행 → Stage 0(`tokens.css`, `components.ts`) 동결 및 `DEV` 위임 진행.
