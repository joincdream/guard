# [AG-1] Go PTY + Unix 소켓 Push 최종 리뷰 리포트 (Stage 3)

- **대상 핸드오프**: `hnd-20261205-7fbaac68` (`TEST` → `REVIEW`, Thread: `hnd-20261205-d644d3fb`)
- **검토일**: 2026-12-05
- **최종 판정**: **최종 승인 (APPROVED — 결함 0건)**

---

## 1. 결정론적 검증 결과

| 검증 항목 | 결과 | 비고 |
| :--- | :---: | :--- |
| `go vet ./...` | **PASS** | 경고·오류 없음 |
| `go test -race ./...` | **PASS** | 전 패키지(16개 테스트 패키지 + `test/e2e`) 통과, 데이터 레이스 0건 |
| PLAN 계약 파일 무결성 | **PASS** | `internal/hub/session/model.go`, `internal/hub/handoff/model.go` 임의 수정 없음 |

---

## 2. Stage 1 보완 사항(4건) 최종 확인

| 항목 | 상태 | 구현 및 회귀 테스트 근거 |
| :--- | :---: | :--- |
| **Medium-1**: `isTerminalWriter` `/dev/null` TTY 오판 방지 | **해소** | `launcher.go:442` (`term.IsTerminal(f.Fd())`) + `TestLauncher_DevNullStdoutFallsBackToNonTTY` |
| **Medium-2**: `WritePrompt` 동시 Push 겹침 방지 | **해소** | `pty_control.go:62-72` (단일 `p.mu.Lock()` 보호) + `TestLauncher_PTYPush_ConcurrentSerialization` |
| **Low-1**: `writeBootstrapInbox` 디렉토리 권한 `0o700` 통일 | **해소** | `launcher.go:446` (`0o700`) + `TestLauncher_BootstrapInboxCreatesSessionDir0700` |
| **Low-2**: `defer` 상단 배치 및 `gc.go` 주석 정합화 | **해소** | `launcher.go:239-260`, `gc.go:71-73` |

---

## 3. 신규 테스트(Stage 2) 의미론적 리뷰

1. **`internal/hub/session/socket_gc_test.go` (PASS)**
   - 세션 디렉토리 `0700` 권한, `Delete()`/`DeleteAll()` `.sock` 동시 삭제, `CleanAndList()`의 활성 소켓·리스닝 중 고아 소켓 보호 vs Dead PID·닫힌 고아 `.sock` 제거까지 4개 시나리오를 정확히 검증.
2. **`internal/hub/handoff/pty_push_test.go` (PASS)**
   - 정상 Push(`Pushed=true`, `StatusSent`, NDJSON, 제어 문자 새니타이징) 및 비차단 안전 폴백 8개 케이스(소켓 미설정, 파일 부재, Stale PID, 일반 파일 위장, 심볼릭 링크 탈출, 세션 디렉토리 외부 경로, 응답 지연 타임아웃/`ctx` 준수, `ok:false`)를 빠짐없이 검증.
3. **`internal/adapters/launcher/pty_control_test.go` (PASS)**
   - 실제 `creack/pty` 모의 호스트 TTY 환경에서 `0600` 소켓 권한, 제어 문자 새니타이징, `\r` submit, 3개 고루틴 동시 Push 직렬화, 종료 시 `.sock`/`.json` 정리, `/dev/null` 비-TTY 폴백, 부트스트랩 `0700` 권한을 종단간 검증.
   - `os.MkdirTemp("/tmp", ...)`로 POSIX `sun_path` 길이 제한 회피 처리도 적절함.

---

## 4. 완료 기준 및 잔여 수동 확인 항목

- 자동 검증 완료 기준(FR-01~FR-05, 보안 경계, 비차단 폴백, 리소스 정리, `go test -race ./...`) **모두 충족**.
- **운영자 수동 검증(최종 확인 권장)**:
  1. `guard <mode> agy` 실행 직후(미입력 상태) `guard-web` 승인 클릭 시 즉시 기상 및 작업 개시 확인.
  2. `ESC`로 작업 중단 후 후속 승인 시 즉시 재기상 확인.
