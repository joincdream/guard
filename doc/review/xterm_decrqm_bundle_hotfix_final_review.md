---
ticket: HOTFIX-XTERM-DECRQM
thread: hnd-20261226-c29b8938
review_target: final
verdict: APPROVED
p0: 0
p1: 0
p2: 1
gates: lint-frontend PASS · contract-check-frontend PASS · vitest xtermProductionBundle 14/14 PASS (전체 36 files / 352 tests PASS)
date: 2026-12-26
tags: [guard, final-review, hotfix, xterm, decrqm]
---

# [Hotfix] `xterm.js` 프로덕션 번들 DECRQM (`requestMode`) 크래시 수정 최종 리뷰 리포트

> [!success] 판정: APPROVED (P0: 0 · P1: 0 · P2: 1)
> **게이트**: `make lint-frontend` PASS · `make contract-check-frontend` PASS · `xtermProductionBundle.test.ts` 14/14 PASS (전체 프론트엔드 36 files / 352 tests PASS)
> **검토 대상**: [vite.config.ts](../../web/vite.config.ts), [xtermProductionBundle.test.ts](../../web/src/utils/xtermProductionBundle.test.ts), `web/dist/assets/xterm-*`, `internal/adapters/web/dist/assets/xterm-*`, `./guard-web`

---

## 1. 핵심 판정 요약

- **프로덕션 수정의 정당성**: [vite.config.ts](../../web/vite.config.ts#L7-L17)에서 정확 일치 정규식 `/^@xterm\/xterm$/`을 `@xterm/xterm/lib/xterm.js`(공식 CJS 번들)로 에일리어스해 Rollup의 `@xterm/xterm@6.0.0` ESM `requestMode()` 미선언 변수 버그(`(void 0 || (i = {}))`)를 원천 제거하면서도 `@xterm/xterm/css/xterm.css` 서브패스 임포트를 온전히 보존했습니다.
- **빌드·임베드 정합성**: `web/dist/assets/xterm-Db1-ICPL.js`(493,347B)·`xterm-6GBZ9nXN.css`(5,244B)와 `internal/adapters/web/dist/assets/`의 바이트 단위 일치 및 `./guard-web` 바이너리 임베드가 실제 테스트로 검증되었습니다.
- **테스트 품질 및 모범 사례 준수**: [xtermProductionBundle.test.ts](../../web/src/utils/xtermProductionBundle.test.ts) 14개 테스트가 모킹 없이 실제 프로덕션 번들 청크를 로드해 정상·상태 전이·경계·적대적 케이스를 철저히 검증하며, 에러 삼킴·하드코딩·거짓 통과 패턴이 없습니다.

---

## 2. 테스트 품질 · 경계 케이스 감사 결과

| 영역 | 검증 내용 | 감사 결과 |
| :--- | :--- | :---: |
| **정적 번들 무결성 & 임베드 동기화** | 단일 `xterm-*.js/css` 존재, `web/dist` ↔ `internal/adapters/web/dist` 바이트 단위 일치, CSS(`.xterm`, >1KB) 보존, 전 청크 Rollup 버그 패턴 0건, 타 청크의 static/dynamic import 심볼 실존 검증(`refCount > 0 && bindingChecked > 0`), `./guard-web` 바이너리 포함 확인 | **양호** (공허한 통과 방지 단언 포함) |
| **CJS/ESM 상호운용성** | Vitest/Vite 에일리어스 `@xterm/xterm` + `@xterm/addon-fit` 결합 및 DECRQM 응답/버퍼 렌더링 확인 | **양호** |
| **정상 및 상태 전이** | 실제 프로덕션 번들에서 `ESC[?2026$p` 정확한 `ESC[?2026;2$y` 응답, DEC Private 모드(`?2004`, `?1`, `?1049`) set/reset 전이, 25개 DEC Private 모드 전수 스윕, 표준 ANSI `IRM(4)` set/reset 및 미지원 모드(`9999 → ;0$y`), 기타 CSI 쿼리(`DA1`/`DA2`/`DSR`) 회귀 | **양호** (정확한 기대값 검증) |
| **예외 · 경계 · 적대적 케이스** | 13종 비정상/경계 시퀀스(`?0`, `?99999`, `INT32_MAX`, 오버플로우, 빈 파라미터, 다중 파라미터) 후 파서 복구 확인, 1바이트/1문자 분할 스트리밍(`string` & `Uint8Array`), 200회 대량 PTY Replay 버스트(AltScreen+TrueColor+한글/이모지), `reset()`/`clear()` 직후 DECRQM 및 `dispose()` 후 쓰기 안전성 | **양호** (`writeAndFlush` 5초 타임아웃으로 WriteBuffer 크래시/스톨 포착) |
| **에러 무시·하드코딩·임의 값 여부** | 에러 삼킴 `catch` 없음, 테스트 통과용 하드코딩·임의 `sleep` 없음, 타임아웃 시 즉시 실패(`reject`) | **양호** |

---

## 3. 참고 사항 (`P2` — 비차단)

- **P2-1 (`guard-web` 미빌드 환경에서의 조기 `return`)**: [xtermProductionBundle.test.ts:269-271](../../web/src/utils/xtermProductionBundle.test.ts#L269-L271)에서 `./guard-web` 파일이 없을 때 조기 `return`합니다. 현재 `./guard-web`(27,034,147B)이 존재해 실제로 실행·검증되었으므로 차단 사유는 아니며, 향후 리팩토링 시 `it.skipIf(!fs.existsSync(guardWebBinary))` 등으로 건너뜀이 리포트에 명시되게 하면 더욱 명확합니다.

---

## 4. 다음 액션

- `PLAN`으로 최종 승인 회신(`--to plan --type review --thread hnd-20261226-c29b8938`) 발행 → `PLAN`에서 최종 완료 보고서 작성 및 운영자 종료 승인 요청 진행.
