---
ticket: AG-17
thread: hnd-20261219-6104c56d
review_target: plan
verdict: APPROVED
p0: 0
p1: 0
p2: 0
gates: N/A (사전 설계 재리뷰 통과)
date: 2026-12-19
tags: [guard, hotl-review, AG-17]
---

# [AG-17] HOTL 리뷰 리포트 (PLAN 사전 설계 재리뷰 · v2.2)

> [!success] 판정: APPROVED (P0: 0 · P1: 0 · P2: 0)
> **게이트**: N/A (설계 전용 리뷰) · **범위 준수**: 일치 (`doc/task/26_ag17_workflow_guard_plan.md` v2.2) · **예상 검토 시간**: ~30초

## 1. 핵심 요약 (3줄 이내)
- **비즈니스 목표 충족**: HOTL 자율 라우팅 이탈 차단, 단일 정본(SSoT) 기반 프롬프트·실행·UI 동기화, 운영자 기억 의존 제거라는 핵심 목표를 실제 사용자 시나리오에 부합하도록 합리적으로 설계함.
- **1차 리뷰 지적 전량 해소**: `P0` 1건(비코드 스레드 관문 교착), `P1` 2건(멀티 스테이지 `task` 우회·`REVIEW` 반려 오인, DB↔YAML 침묵 드리프트), `P2` 2건(24시간 차단 집계 창, `[ESCALATION]` 배지·실시간 차단 가시성)이 설계서 v2.2에 모두 일관되게 반영됨.
- **권고**: Stage 1 계약 동결(`internal/hub/handoff/{model,contract}.go`) 및 구현 착수 가능.

## 2. 운영자 판단 필요 (`P0 · P1`)
- 없음 — 바로 승인 가능합니다.

## 3. 위험 경계 요약 (Risk Radar)
| 영역 | 상태 | 요약 |
| :--- | :---: | :--- |
| 비즈니스 목표 / 사용자 시나리오 | 통과 | 비코드 스레드(`when_participated`), 멀티 스테이지(`task` 무효화), `REVIEW` 승인/반려 구분 모두 정합 |
| 정책 정본 / 운영 UX | 통과 | `YAMLDrift` 상시 경고 + Git working tree 보호(자동 덮어쓰기 제외) 균형 적정 |
| 보안 / 격리 / 하위 호환 | 통과 | HOTL 오버라이드 격리, Fail-Closed, Read-Only Vault 보호, 무중단 호환 유지 |
| 범위 적정성 (PLAN) | 통과 | 확정된 2단계 체크포인트 및 `AG-18` 포트 경계에 과도한 이탈 없음 |

## 4. 참고 사항 (1차 리뷰 `v2.1 → v2.2` 반영 확인) — 클릭하여 펼치기

> [!note]- 1차 리뷰 지적 사항 검증 결과 (전량 반영 확인)
> - **P0-1 해소**: `standard-4mode` `test-verify`에 `when_participated: ["dev"]` 추가 및 `Applicable` 분기 정의 (`PLAN → REVIEW → PLAN → human` 정상 마감 가능).
> - **P1-1 해소**: `standard-4mode` `invalidated_by_types: ["fix", "task"]` 확대 및 `review-approve` `types: ["review"]` 한정 + `.agents/rules/guard-review.md` 반려(`--type fix`) 규칙 동기화 명시.
> - **P1-2 해소**: `EffectiveWorkflowPolicy.YAMLDrift` 추가 및 CLI·상단 배지·관리 패널 상시 경고 정의.
> - **P2-1 / P2-2 해소**: `CountRecentDenies(24h)` 시간 창, `MessageCard` `[ESCALATION]` 배지, 기존 500ms SSE 스냅샷 다이제스트(`LatestAuditID`) 연동 반영.

## 5. 다음 액션
- `PLAN`으로 최종 승인 회신 (`guard handoff send --to plan --type review --thread hnd-20261219-6104c56d --ref doc/review/ag17_workflow_guard_plan_review.md`).
- `PLAN`에서 Stage 1 계약 동결 및 `DEV` 구현 위임 착수.
