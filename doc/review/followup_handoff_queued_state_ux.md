# [임시 기록] Handoff `queued` 상태 전이 차단 및 메일 UX 개선 과제

- **작성일**: 2026-12-04
- **작성 모드**: `REVIEW` (쓰기 경계로 인해 `doc/review/`에 임시 기록 — 현재 진행 중인 Gmail UX 수정 완료 후 `PLAN`에서 `doc/task/`로 이관 예정)
- **선행 작업**: `doc/task/web_gmail_navigation_ux_plan.md` (Gmail 스타일 메일함·라벨 내비게이션 UX 수정)

---

## 1. 관찰된 현상 (재현 데이터)

1. `PLAN`에서 발행한 티켓(`hnd-20261204-2fb2cee8`, `hnd-20261204-4aefe8d1`)을 사용자가 승인(`approve`)했을 때, 수신 모드(`REVIEW`)의 활성 세션이 없어 상태가 `queued`로 전이됨:
   - 히스토리: `pending_approval -> queued by human (approved and queued (no active session))`
   - 당시 REVIEW 세션의 `$GUARD_INBOX_PATH`(`/home/yundream/.guard/sessions/a363ec6d.inbox`) 파일도 미생성 상태.
2. 이후 REVIEW 세션에서 `guard handoff inbox`로 해당 티켓을 확인하고 처리하려 했으나, 상태 전이 오류로 차단됨:
   - `guard handoff start <id>` → `error: start handoff: invalid handoff status transition: cannot transition from "queued" to "in_progress"`
   - `guard handoff ack <id>` → `error: resolve handoff: invalid handoff status transition: cannot transition from "queued" to "resolved"`

---

## 2. 메일 UX 관점의 문제

- 일반 메일 UX에서는 발송(승인)된 메시지가 수신자 편지함에 도착해 있으면, 승인 시점에 수신자 세션이 실행 중이었는지 여부와 무관하게 수신자가 열어 확인하고 바로 처리(시작·답장·완료)할 수 있어야 함.
- 현재는 내부 배달 구현 상태인 `queued` vs `delivered`가 사용자에게 그대로 노출되며, `queued` 상태의 티켓에 대해 수신자가 직접 `start`/`ack`를 실행하는 것까지 차단되어 사용자 입장에서 이유를 이해하기 어렵고 워크플로우가 막힘.

---

## 3. 후속 설계·개선 검토 항목 (`PLAN` 이관 시)

1. **상태 전이 규칙 완화 검토**:
   - `queued` 상태에서도 수신자가 `start` (`in_progress`), `ack`/`resolve` (`resolved`), `reply`를 직접 수행할 수 있도록 허용할지 검토.
   - 또는 새 세션 시작 / `guard handoff inbox` 조회 시 해당 모드의 `queued` 티켓을 자동으로 `delivered`로 전환(드레인)하는 메커니즘 점검.
2. **웹/TUI 메일 UX 단순화**:
   - 사용자 화면에서 `queued` / `delivered`라는 내부 배달 상태 구분을 노출할 필요가 있는지 재검토하고, 메일 UX에 맞는 상태 표현(미확인 / 진행 중 / 완료 등)으로 정리.
3. **관련 소스 및 계약 확인 대상** (`doc/okf/routing-map.md` 기준):
   - `internal/hub/handoff/model.go`, `internal/hub/handoff/contract.go` (PLAN 소유 계약)
   - `internal/hub/handoff/rules.go`, `internal/hub/handoff/coordinator.go`, `internal/hub/handoff/router.go`
   - `doc/spec/05_handoff_protocol_contract.md`, `doc/contract/03_handoff_v2_contract.md`
