---
ticket: AG-16
thread: hnd-20261220-cf7ad8c2
review_target: plan
verdict: APPROVED
p0: 0
p1: 0
p2: 1
gates: N/A (사전 설계 재리뷰 통과)
date: 2026-12-20
tags: [guard, hotl-review, AG-16]
---

# [AG-16] HOTL 리뷰 리포트 (PLAN 사전 설계 재리뷰 · v1.2)

> [!success] 판정: APPROVED (P0: 0 · P1: 0 · P2: 1)
> **게이트**: N/A (설계 전용 리뷰) · **범위 준수**: 일치 (`doc/task/27_ag16_mode_semantic_layer_plan.md` v1.2) · **예상 검토 시간**: ~30초

## 1. 핵심 요약 (3줄 이내)
- **비즈니스 목표 충족**: `AG-17`(허용 전이 강제)과 `AG-16`(모드별 역할·상황별 라우팅 안내)이 단일 정본으로 일관되게 연동되어, 4모드 표준 흐름과 무코드 커스텀 모드(`SEC` 등) 시나리오를 모두 end-to-end로 달성할 수 있게 설계됨.
- **1차 리뷰 지적 전량 해소**: `P0` 1건(`ResolveKnownModes` 통합으로 커스텀 모드 런처·핸드오프·웹 매트릭스 단절 해소), `P1` 2건(`REVIEW → DEV` 중간 코드 리뷰 승인 분기 추가, `AG-16`/`AG-17` 활성 시 HOTL 하드코딩 중복·모순 제거), `P2` 2건(Cold-Start 범위 명시, REST API 9종 정합)이 모두 일관되게 반영됨.
- **권고**: 사전 설계 승인(`APPROVED`). Stage 1 계약 동결(`internal/hub/handoff/{model,contract}.go`) 및 구현 착수 가능.

## 2. 운영자 판단 필요 (`P0 · P1`)
- 없음 — 바로 승인 가능합니다.

## 3. 위험 경계 요약 (Risk Radar)
| 영역 | 상태 | 요약 |
| :--- | :---: | :--- |
| 비즈니스 목표 / 사용자 시나리오 | 통과 | 4모드(`DEV → REVIEW → DEV → TEST` 포함) 및 커스텀 모드(`SEC`) end-to-end 흐름 정합 |
| 프롬프트 정합성 / 자율 추론 품질 | 통과 | `Workflow`/`Semantics` 활성 시 HOTL 하드코딩 제거로 3중 중복·커스텀 모순 해소 |
| 보안 / 격리 / 하위 호환 | 통과 | 토큰 버짓 상한, 인젝션 이스케이프, `ResolveKnownModes` Read-Only DB 미생성(`AG-7`) 보장 |
| 범위 적정성 (PLAN) | 통과 | 2단계 체크포인트 및 `AG-18` 포트 경계 범위 합리적 |

## 4. 참고 사항 (`P2 이하 · 세부 정보`) — 클릭하여 펼치기

> [!info]- P2-1: 장기 상주 `guard-web` 코디네이터의 커스텀 모드 동적 인식 참고 (비차단)
> - `guard-web` 서버가 실행 중인 상태에서 UI로 신규 커스텀 모드(`sec`)를 추가한 직후 `POST /api/messages`로 즉시 `--to sec`를 발송하려면, 코디네이터 생성 시점 스냅샷(`c.knownModes`) 외에 `Send()` 검증 시점에도 활성 시맨틱 모드를 합집합으로 병합하면 재시작 없이 즉시 동작함. Stage 1/2 구현 시 참고 권장.
> - 관련 문서: [27_ag16_mode_semantic_layer_plan.md:166-171 (IDE 열기)](vscode://file//mnt/data/mytask/kms/guard/doc/task/27_ag16_mode_semantic_layer_plan.md:166)

> [!note]- 1차 리뷰 지적 사항 검증 결과 (`v1.1 → v1.2` 전량 반영 확인)
> - **P0-1 해소**: `handoff.ResolveKnownModes(workspaceRoot, ruleModes)`로 `guard <mode>` 런처, `guard handoff send`, `guard-web` 코디네이터 및 Workflow/Trust/Semantics UI `available_modes` 통합.
> - **P1-1 해소**: `standard-4mode` `review.routing_rules`에 `DEV` 요청 중간 승인(`--to dev --type review`) 및 `dev.routing_rules`에 선행 리뷰 요청(`--to review --type review`) 추가.
> - **P1-2 해소**: `.Workflow.Enabled || .Semantics.Enabled` 시 HOTL 블록에서 하드코딩된 4모드 라우팅 문구 제거, 비활성 시 기존 문구 100% 유지.
> - **P2-1 / P2-2 해소**: Cold-Start 첫 턴 범위 명시 및 REST API `9종` 수치 정합.

## 5. 다음 액션
- `PLAN`으로 최종 승인 회신 (`guard handoff send --to plan --type review --thread hnd-20261220-cf7ad8c2 --ref doc/review/ag16_mode_semantic_layer_plan_review.md`).
- `PLAN`에서 Stage 1 계약 동결 및 `DEV` 구현 위임 착수.
