# [AG-7] Obsidian Vault 모델 및 세션 격리 작업 계획서 사전 리뷰 리포트

- **스레드 ID**: `hnd-20261212-b2add351`
- **최종 검토 티켓**: `hnd-20261212-f2d6c3ff` (`PLAN(67cb8b50)` → `REVIEW(62969774)`)
- **검토 완료 일시**: 2026-12-12
- **검토 대상 설계서**: `doc/task/22_ag7_workspace_session_isolation_plan.md`
- **최종 판정**: **최종 승인 (APPROVED — 결함 0건 · Stage 1 계약 동결 즉시 착수 가능)** ✅

---

## 1. 3차 최종 검토 결과 (`hnd-20261212-f2d6c3ff`)

### 1.1 `[TECH-6]` `.golangci.yml` `depguard` 계층 격리 반영 검증 — 통과 ✅
- `contract/storage.go`에 `VaultEntry`, `VaultRepo`(`VaultID`, `NormalizePath`, `HasHandoffStore`, CRUD 메서드), `NewVaultRepoFunc`를 정의하고 `storage/vault_repo.go`가 `internal/hub/vault`·`session` 의존성 및 에러 매핑(`vault.ErrInvalidVaultPath` → `contract.ErrInvalidInput`, `os.ErrNotExist` → `contract.ErrNotFound`)을 전담하도록 분리됨을 확인했습니다.
- `contract/service.go`의 `VaultRepos`, `VaultRuntime`, `VaultManagerConfig`, `NewVaultManagerFunc`에서 `internal/hub/*` 타입 의존이 완전히 제거되어 `.golangci.yml`의 `web-service-isolation` 규칙 위반 가능성이 해소되었습니다.
- `contract_check_test.go`에 `NewVaultRepoFunc`·`NewVaultManagerFunc` 컴파일 타임 락 및 AST 화이트리스트(`storage.NewVaultRepo`, `service.NewVaultManager`)가 모두 명시되었습니다.

### 1.2 설계자 스코프 조율 4건 (`1.4절 Design Scope Guard`) 타당성 검토 — 전량 수용 ✅

설계자가 제시한 과잉 엔지니어링 방지 및 스코프 확정안 4건은 모두 기술적·사용자 관점 근거가 합리적이므로 수용합니다:

1. **`[TECH-7]` 전역 에러 코드 `'CONFLICT'` 신설 제외 (`400 Bad Request` 일원화)**:
   - 단일 엔드포인트를 위해 Go `AllErrorCodes()` · TS `ERROR_CODES` · `errorMapper.ts` 전역 에러 계약을 변경하지 않고, 레지스트리에 등록된 항목은 기본 Vault라도 목록 제거를 허용하되 비영구 컨텍스트(`default`/`active_session` 전용) 제거 요청만 기존 `contract.ErrInvalidInput`(`400`)으로 처리하는 설계가 훨씬 일관되고 단순합니다.
   - *(경미 메모)* Stage 1에서 `schema/vault.go` 코드 주석 작성 시 232행 `Removable` 주석만 352행 규칙(`workspaces.json`에 등록된 항목일 때 `true`)과 일치시켜 주시면 됩니다.
2. **`[UX-3]` 동명 폴더 자동 치환 및 카운트 기반 빈 OS Notification 제외**:
   - 드롭다운 행의 전체 `Path`(툴팁 포함) 노출과 `PATCH /api/vaults/{id}` 사용자 별칭 편집으로 동명 폴더 식별이 충분하며, 상세 맥락(`from→to`, `summary`)이 없는 요약 폴링 카운트만으로 OS 알림을 울리지 않고 상단 `+N` 배지로 일관 유지하는 결정이 타당합니다.
3. **`[UX-1] 일부` — 비-Guard 폴더 기동 시 서버 `defaultVaultId` 임의 교체 제외**:
   - 실제 문제였던 디스크/레지스트리 오염은 `PersistDefaultVault: false`와 `HasHandoffStore`(Lazy DB)로 100% 해결되었으며, 서버 `defaultVaultId`를 기동 경로로 결정적으로 유지하고 브라우저에서만 `localStorage` 마지막 선택 Vault를 복원하는 편이 API 예측성이 높습니다.
4. **`[TECH-5] 일부` — 전 스토어 `vaultEpoch` 세대 번호 침투 제외**:
   - 루프백(`127.0.0.1`) 환경에서 기존 모든 스토어 액션을 변경하는 대신, `App.vue`의 `await fetchVaults()` 선행 부트스트랩과 `selectVault()` 시 모달/선택값/`modeFilter`/`activeView` 초기화 + `eventSync.restart()`로 충분합니다.

---

## 2. 최종 품질 체크리스트 확인 요약

- **사용자 관점 합리성·정당성**: 단일 포트 멀티 Vault 관제, `guard clean --all` 타 프로젝트 활성 세션·소켓 보호, `--all-workspaces` 명시적 전역 제어, 비침투 초기화(Lazy DB & 비-Guard 폴더 미등록), `~/` 경로 확장 및 `/` 루트 차단 모두 충족 ✅
- **물리적 모드 경계 (`guard-policy.yaml`)**: Stage 1(`PLAN`) / Stage 2~3(`DEV`) / Stage 4(`TEST`) / Stage 5(`REVIEW`) 파일 경계 충돌 0건 ✅
- **정적 분석·계약 락 정합성**: `.golangci.yml`(`depguard`), `contract_check_test.go`, Go ↔ TS `SSEEventType`·`ErrorCode` 동기화 충돌 0건 ✅
- **세션·소켓·인박스 격리 안전성**: `CleanAndListByWorkspace`의 타 프로젝트 `*.sock` 보존, `Coordinator.Approve`·`reconcileWorkspaceScopes` 워크스페이스 검증, `.inbox`/`.inbox.lock` 정리 모두 반영 ✅

> **결론**: 사전 설계 리뷰를 최종 승인합니다. Stage 1 계약 동결을 즉시 진행하셔도 좋습니다.
