# [web_message_action_ux_test_scenarios.md] `guard-web` 메시지 액션 UX 개선 Stage 4 상세 테스트 시나리오

- **작성일**: 2026-12-04
- **관련 티켓**: `hnd-20261203-95e68300` (root: `hnd-20261203-9a5ea67d`)
- **참조 계획서**: [web_message_action_ux_plan.md](./web_message_action_ux_plan.md)
- **수정 허용 대상 (`Targets`)**:
  - `internal/adapters/web/**/*_test.go`
  - `web/src/**/*.test.ts`

---

## 0. 선행 작업: 기존 테스트 Mock 갱신

신규 계약 메서드(`HandoffRepo.Resolve`, `ApiClient.resolveMessage`) 추가에 따라 컴파일·타입체크를 먼저 복구한다.

1. `internal/adapters/web/internal/service/service_test.go`: `mockHandoffRepo`에 `Resolve(ctx, id, req, actor) (schema.ResolveMessageResponse, error)` 추가
2. `web/src/App.test.ts`: `ApiClient` mock에 `resolveMessage` 추가
3. `web/src/stores/stores.test.ts`: `ApiClient` mock에 `resolveMessage` 추가

---

## 1. 백엔드 테스트 시나리오

### 1.1 Storage 레이어 (`internal/adapters/web/internal/storage/storage_test.go`)

| ID | 시나리오 | 입력 / 사전 조건 | 기대 결과 |
| :--- | :--- | :--- | :--- |
| **BE-ST-01** | 기본값 완료 처리 | `delivered` 티켓에 빈 `ResolveMessageRequest{}` 호출 | `resolved.Status == "resolved"`, `Resolution.Outcome == "completed"`, `Resolution.Summary == ""` |
| **BE-ST-02** | 선택 필드 포함 완료 처리 | `in_progress` 티켓에 `Outcome`, `Summary`, `Artifacts`, `NextRecommendedAction` 전달 | 전달한 필드가 `resolved.Resolution`에 그대로 저장됨 |
| **BE-ST-03** | 하위 질문 티켓 완료 시 부모 깨움 | 부모(`waiting_response`) + 하위(`delivered`/`in_progress`) 티켓에서 하위 티켓 `Resolve` | `resolved.Status == "resolved"`, `woken_parent != nil` 및 부모 상태 복구 |
| **BE-ST-04** | 허용되지 않은 상태 에러 매핑 | `pending_approval` / `waiting_response` / `resolved` 상태에서 `Resolve` 호출 | `contract.ErrConflict`로 래핑된 에러 반환 |

### 1.2 Service 레이어 (`internal/adapters/web/internal/service/service_test.go`)

| ID | 시나리오 | 입력 / 사전 조건 | 기대 결과 |
| :--- | :--- | :--- | :--- |
| **BE-SV-01** | Resolve 성공 시 SSE 알림 발행 | `mockHandoffRepo.Resolve`가 성공 응답 반환 | `ResolveMessage` 응답 반환 및 `EventBroker.Notify()` 1회 호출 |
| **BE-SV-02** | Resolve 실패 시 SSE 알림 미발행 | `mockHandoffRepo.Resolve`가 에러 반환 | 동일 에러 전파 및 `EventBroker.Notify()` 호출 안 됨 |

### 1.3 API 통합·계약 레이어 (`internal/adapters/web/api_contract_test.go`)

| ID | 시나리오 | 요청 / 사전 조건 | 기대 결과 |
| :--- | :--- | :--- | :--- |
| **BE-API-01** | 빈 본문(body 없음)으로 완료 | `delivered` 티켓에 `POST /api/messages/{id}/resolve` (body 없음) | `200 OK`, `resolved.status == "resolved"`, `resolution.outcome == "completed"` |
| **BE-API-02** | 빈 JSON(`{}`)으로 완료 | `in_progress` 티켓에 `POST /api/messages/{id}/resolve` (`{}`) | `200 OK`, `resolved.status == "resolved"` |
| **BE-API-03** | 선택적 `outcome`/`summary` 전달 | `POST /api/messages/{id}/resolve` (`{"outcome":"completed","summary":"수동 확인 완료"}`) | `200 OK`, `resolved.resolution.summary == "수동 확인 완료"` |
| **BE-API-04** | 잘못된 JSON 본문 | `POST /api/messages/{id}/resolve` (`{invalid`) | `400 Bad Request` |
| **BE-API-05** | 존재하지 않는 ID | `POST /api/messages/hnd-nonexistent/resolve` | `404 Not Found` |
| **BE-API-06** | 불가 상태 전이 거부 (`409`) | `pending_approval`, `waiting_response`, 이미 `resolved`인 티켓에 각각 `resolve` 호출 | 모두 `409 Conflict` |
| **BE-API-07** | 하위 티켓 `resolve` + `woken_parent` + SSE | SSE 구독 상태에서 하위 질문 티켓 `resolve` 호출 | `200 OK`, `woken_parent` 포함 반환, SSE 채널로 갱신 이벤트 수신 |
| **BE-API-08** | 하위 호환성 회귀 | 기존 `POST /api/messages/{id}/reply`(summary 빈 값 시 `400`) 및 `POST /api/messages/{id}/ask` | 기존 계약 동작 유지 |

---

## 2. 프론트엔드 테스트 시나리오

### 2.1 API 클라이언트 (`web/src/api/guardApi.test.ts`)

| ID | 시나리오 | 입력 | 기대 결과 |
| :--- | :--- | :--- | :--- |
| **FE-API-01** | 인자 없이 `resolveMessage(id)` 호출 | `api.resolveMessage('hnd-1')` | `POST /api/messages/hnd-1/resolve` 호출, `ResolveMessageResponse` 반환 |
| **FE-API-02** | 선택적 req 포함 호출 | `api.resolveMessage('hnd-1', { outcome: 'completed', summary: '완료' })` | JSON 직렬화 본문으로 `POST /api/messages/hnd-1/resolve` 호출 |
| **FE-API-03** | `409 Conflict` 에러 처리 | 서버가 `409` 에러 JSON 반환 | `ApiErrorShape` (`status: 409`, `code: 'CONFLICT'`)로 reject |

### 2.2 Pinia Store (`web/src/stores/stores.test.ts`)

| ID | 시나리오 | 입력 / 사전 조건 | 기대 결과 |
| :--- | :--- | :--- | :--- |
| **FE-ST-01** | `resolveMessage` 성공 흐름 | 선택된 스레드 존재 상태에서 `store.resolveMessage(id)` 호출 | `api.resolveMessage` 호출, 진행 중 `actionPendingId === id` → 완료 후 `null`, 스레드 목록·상세·개요 재조회 |
| **FE-ST-02** | `resolveMessage` 실패 흐름 | `api.resolveMessage`가 에러 reject | `store.error`에 에러 메시지 설정, `actionPendingId === null` 복구 |

### 2.3 UI 컴포넌트 & 앱 통합 (`web/src/App.test.ts`)

| ID | 시나리오 | 메시지 상태 / 조건 | 기대 결과 |
| :--- | :--- | :--- | :--- |
| **FE-UI-01** | `DELIVERED` 일반 티켓 액션 버튼 | `status: 'delivered'`, `parent_id` 없음 | `완료 처리`, `작업 취소`만 노출 (`답장`, `질문` 미노출) |
| **FE-UI-02** | `DELIVERED` 하위 질문 티켓 액션 버튼 | `status: 'delivered'`, `parent_id: 'hnd-root'` | `완료 및 회신`, `작업 취소`만 노출 (`질문` 미노출) |
| **FE-UI-03** | `IN_PROGRESS` 일반/하위 티켓 액션 버튼 | `status: 'in_progress'` (일반 / 하위 각각) | `완료 처리`(하위는 `완료 및 회신`), `작업 취소`만 노출 (`질문` 미노출) |
| **FE-UI-04** | `WAITING_RESPONSE` 액션 버튼 | `status: 'waiting_response'` | `작업 취소`만 노출 (`완료 처리`, `답장`, `질문` 모두 미노출) |
| **FE-UI-05** | `PENDING_APPROVAL` / `QUEUED` / 종료 상태 | 각 상태별 메시지 렌더링 | `pending_approval`: `승인`·`반려`·`작업 취소` / `queued`: `작업 취소` / `resolved`·`rejected`·`cancelled`: 버튼 없음 |
| **FE-UI-06** | `작업 취소` 안내 문구/툴팁 | `작업 취소` 버튼 속성 및 취소 모달 열기 | Scope Lock 해제 및 이력 보존(`CANCELLED`) 안내 문구 확인 |
| **FE-UI-07** | 요약 없이 완료 제출 | `완료 처리` 클릭 → `ResolveModal`에서 요약 비운 채 제출 | `resolveMessage(id, { outcome: 'completed', ... })` 정상 호출 및 모달 닫힘 |
| **FE-UI-08** | 선택적 요약·outcome 입력 제출 | `ResolveModal`에서 `outcome`/`summary` 입력 후 제출 | 입력값이 포함된 `ResolveMessageRequest`로 `resolveMessage` 호출 |
| **FE-UI-09** | 하위 티켓 모달 안내 배너 | `parent_id`가 있는 메시지의 `완료 및 회신` 클릭 | 모달 내 *"완료 시 대기 중인 상위 티켓에 회신 알림이 전달됩니다."* 안내 배너 노출 (일반 티켓에서는 미노출) |

---

## 3. 최종 검증 명령 (완료 기준)

- `make review-web` (백엔드 테스트·계약 체크·린트 일괄 검증)
- `make lint-frontend` (`eslint` + `vue-tsc --noEmit`)
- `make test-frontend` (Vitest 전체 통과)
