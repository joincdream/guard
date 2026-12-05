# [web_message_action_ux_plan.md] `guard-web` 메시지 액션 UX 개선 및 완료(`Resolve`) 처리 작업 계획서

- **작성일**: 2026-12-03
- **배경 문서**: [web_control_tower_dev_plan.md](./web_control_tower_dev_plan.md)
- **목적**: 터미널에서 `guard handoff resolve <id>`를 직접 입력해야 하는 불편을 해소하고, `guard-web`의 혼란스러운 메시지 액션(`답장`, `질문`, `취소`)을 **사람(운영자/관리자) 관점의 직관적인 용어와 동작**으로 정비한다.

---

## 1. 문제 정의 (현재 UX의 혼란 요소)

현재 `guard-web`은 에이전트 간 CLI 프로토콜(`reply`, `ask`, `cancel`)을 이메일 메타포로 그대로 노출하여 사용자 혼란을 유발하고 있다.

1. **`[답장]` 버튼의 의미 불일치 및 불필요한 필수 입력**
   - 실제 동작은 "발신 에이전트에게 답장 전송"이 아니라 **티켓을 `RESOLVED` 상태로 마감**하는 기능이다. (일반 루트 티켓에서는 아무 에이전트에게도 메시지가 전달되지 않으며, 하위 질문 티켓인 경우에만 부모 티켓 세션에 회신 알림이 간다.)
   - 그럼에도 버튼 이름이 `답장`으로 되어 있어 사용자는 완료 처리 기능의 존재를 인지하기 어렵고, 요약(`summary`) 입력이 필수로 강제되어 단순 완료 처리(`guard handoff resolve <id>`)가 번거롭다.
2. **`[질문]` 버튼의 역할 충돌 및 상태 오류**
   - `ask`는 작업 중인 에이전트가 다른 에이전트에게 하위 질문을 보내고 대기(`WAITING_RESPONSE`)로 전환하는 에이전트 전용 프로토콜이다. 사람이 세션에 질문할 때는 터미널에서 직접 입력하는 편이 훨씬 빠르다.
   - 또한 코어 규칙상 `IN_PROGRESS` 상태에서만 호출 가능한데, UI는 `DELIVERED` 및 `WAITING_RESPONSE` 상태에서도 `[질문]` 버튼을 노출하여 클릭 시 오류가 발생한다.
3. **`[취소]` 버튼의 모호함**
   - 삭제(`delete`)로 오해하기 쉬우나, 실제로는 이력을 보존한 채 작업을 중단(`CANCELLED`)하고 세션의 Scope Lock을 해제하는 기능이다.

---

## 2. 목표 UX 명세 (화면 및 동작)

`guard-web`을 **사람이 핸드오프를 승인·완료·중단하는 관제 화면**으로 명확히 정의한다.

### 2.1 상태별 버튼 구성

| 메시지 상태 | 기존 버튼 | 변경 후 버튼 | 비고 |
| :--- | :--- | :--- | :--- |
| **`PENDING_APPROVAL`** (승인 대기) | 승인, 반려, 취소 | **승인**, **반려**, **작업 취소** | 기존 승인/반려 유지 |
| **`QUEUED`** (대기열) | 취소 | **작업 취소** | 세션 연결 전 작업 중단 |
| **`DELIVERED`** (전달됨) | 답장, 질문, 취소 | **완료 처리** *(하위 질문이면 **완료 및 회신**)*, **작업 취소** | `[질문]` 제거, 요약 없이 완료 가능 |
| **`IN_PROGRESS`** (진행 중) | 답장, 질문, 취소 | **완료 처리** *(하위 질문이면 **완료 및 회신**)*, **작업 취소** | `[질문]` 제거, 요약 없이 완료 가능 |
| **`WAITING_RESPONSE`** (응답 대기) | 답장, 질문, 취소 | **작업 취소** | 코어 규칙상 직접 `RESOLVED` 불가(하위 티켓 완료 시 자동 해제) |
| **`RESOLVED` / `REJECTED` / `CANCELLED`** | 없음 | 없음 | 종료 상태 |

### 2.2 각 버튼의 사용자 경험(UX)

1. **`완료 처리` (또는 `완료 및 회신`)**
   - **표시 기준**: `parent_id`가 없는 일반 티켓은 **`완료 처리`**, 하위 질문 티켓(`parent_id` 존재)은 **`완료 및 회신`**으로 라벨을 구분하여 알림 전달 여부를 명확히 알린다.
   - **동작**:
     - 클릭 시 간결한 완료 확인 모달(결과 `outcome` 기본값 `completed`, 완료 메모 `summary` **선택 입력**)을 표시하거나, 메모를 비워둔 채 바로 완료 버튼을 누르면 즉시 `RESOLVED` 상태로 변경된다.
     - 하위 질문 티켓일 경우 모달 상단에 *"완료 시 대기 중인 상위 티켓에 회신 알림이 전달됩니다."* 안내를 표시한다.
     - 완료 직후 SSE 갱신을 통해 목록에서 "진행 중" 상태가 즉시 정리된다.
2. **`[질문]` 버튼 제거**
   - `MessageCard` 하단 액션 바에서 `[질문]` 버튼을 제거한다. (기존 백엔드 `POST /api/messages/{id}/ask` API는 에이전트/하위 호환성을 위해 유지한다.)
3. **`작업 취소`**
   - 기존 `취소` 라벨을 **`작업 취소`**로 변경한다.
   - 툴팁 또는 확인 문구에 *"메시지가 삭제되지 않고 `CANCELLED` 상태로 중단되며, 연결된 파일 수정 잠금(Scope Lock)이 해제됩니다."*를 명시한다.

---

## 3. 단계별 구현 계획

기존 역할 분리 정책(`guard-policy.yaml`)을 준수하여 **PLAN → DEV → TEST** 순서로 진행한다.

### Stage 1: 백엔드 계약 확장 (`PLAN`)
기존 `POST /api/messages/{id}/reply`의 계약(요약 필수 검증)을 깨지 않으면서, 선택적 요약으로 즉시 완료 처리할 수 있는 전용 엔드포인트 계약을 추가한다.

- **대상 파일**:
  - `internal/adapters/web/contract/schema/thread.go`
  - `internal/adapters/web/contract/storage.go`
  - `internal/adapters/web/contract/service.go`
- **작업 내용**:
  - `ResolveMessageRequest` (`outcome`, `summary`, `artifacts`, `next_recommended_action` 모두 optional) 및 `ResolveMessageResponse` (`resolved`, `woken_parent`) 정의.
  - `HandoffRepo.Resolve(ctx, id, req, actor)` 및 `ThreadService.ResolveMessage(ctx, id, req)` 인터페이스 메서드 추가.
- **완료 기준**: `go build ./internal/adapters/web/contract/...` 통과.

---

### Stage 2: 백엔드 `resolve` 엔드포인트 구현 (`DEV`)
- **Targets**: `internal/adapters/web/internal/storage/**`, `internal/adapters/web/internal/service/**`, `internal/adapters/web/internal/api/**`
- **작업 내용**:
  - `handoff_repo.go`: `coord.Resolve`를 호출하는 `Resolve` 구현 (빈 `outcome`은 코어 기본값 `completed` 적용).
  - `thread_service.go`: `ResolveMessage` 구현 및 성공 시 `s.notify()`로 SSE 브로드캐스트.
  - `thread_handler.go`: `POST /api/messages/{id}/resolve` 라우트 등록 및 빈 JSON 본문 허용(`allowEmpty=true`) 핸들러 구현.
- **완료 기준**: `make lint-web`, `make contract-check-web` 통과.

---

### Stage 3: 프론트엔드 UX 개선 및 바이너리 빌드 (`DEV`)
- **Targets**: `web/src/**`, `internal/adapters/web/dist/**`
- **작업 내용**:
  - **API & Store** (`web/src/contract/{schema,api,store}.ts`, `web/src/api/guardApi.ts`, `web/src/stores/useThreadStore.ts`):
    - `resolveMessage(id, req?)` API 클라이언트 및 스토어 액션 추가.
  - **메시지 카드** (`web/src/components/thread/MessageCard.vue`):
    - `canResolve`: `['delivered', 'in_progress'].includes(message.status)` 조건 추가.
    - `답장`/`질문` 버튼 제거 → `완료 처리` (하위 티켓은 `완료 및 회신`) 버튼 배치.
    - `취소` 버튼 라벨을 `작업 취소`로 변경 및 안내 툴팁 추가.
  - **완료 모달** (`web/src/components/thread/ReplyAskModal.vue` 또는 `ResolveModal.vue`, `ThreadDetailPane.vue`, `App.vue`):
    - 요약(`summary`) 필수 검증 제거(선택 입력), `outcome` 기본값 `completed`, 하위 티켓 여부에 따른 안내 문구 표시.
    - 제출 시 `resolveMessage` 호출.
  - **임베딩 빌드**: `make build-web-full` 실행으로 `internal/adapters/web/dist` 동기화 및 `./guard-web` 바이너리 갱신.
- **완료 기준**: `make lint-frontend`, `make build-web-full` 에러 0건.

---

### Stage 4: 통합 및 회귀 테스트 (`TEST`)
- **Targets**: `internal/adapters/web/**/*_test.go`, `web/src/**/*.test.ts`
- **작업 내용**:
  - **백엔드 테스트**:
    - `POST /api/messages/{id}/resolve` 빈 본문(`{}` 또는 body 없음) 및 선택적 `outcome`/`summary` 전달 시 `200 OK` + `status=resolved` 검증.
    - `delivered`, `in_progress` 상태 정상 전이 검증.
    - `pending_approval`, `waiting_response`, 이미 `resolved`인 상태 호출 시 `409 Conflict` 검증.
    - 하위 티켓 `resolve` 시 부모 티켓 `woken_parent` 반환 및 SSE 이벤트 발행 검증.
  - **프론트엔드 테스트**:
    - `DELIVERED` / `IN_PROGRESS` 메시지에서 `완료 처리`(하위 티켓은 `완료 및 회신`) 및 `작업 취소` 버튼만 노출되고 `질문` 버튼이 없는지 검증.
    - `WAITING_RESPONSE` 메시지에서 `작업 취소`만 노출되는지 검증.
    - 요약 입력 없이 완료 제출 시 `resolveMessage`가 정상 호출되는지 검증.
- **완료 기준**: `make review-web`, `make test-frontend` 전체 통과.

---

## 4. 최종 완료 기준 (Acceptance Criteria)

1. `guard-web`에서 `DELIVERED` 상태의 메시지(예: `hnd-20261202-0a92959c`)를 터미널 명령 없이 **`완료 처리`** 버튼으로 즉시 `RESOLVED` 상태로 변경할 수 있다.
2. 요약 문구를 입력하지 않아도 완료 처리가 성공하며, 필요 시 선택적으로 완료 메모와 `outcome`을 기록할 수 있다.
3. 메시지 카드에서 혼란을 주던 `[답장]`, `[질문]` 버튼이 제거되고, 상태별 허용 액션(`승인`/`반려`/`완료 처리`/`작업 취소`)만 정확히 표시된다.
4. `make review-web`, `make lint-frontend`, `make test-frontend`, `make build-web-full`이 모두 통과한다.
