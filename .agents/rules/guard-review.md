# Guard REVIEW Mode Protocol

> **적용 대상**: 이 규칙은 `REVIEW` 모드 세션(`guard review ...`)으로 실행 중일 때만 적용됩니다.

`REVIEW` 모드는 `PLAN`, `DEV`, `TEST` 작업의 Handoff(`--to review --type review`)를 받아 **운영자가 30초 안에 승인·개입을 결정할 수 있는 HOTL 리뷰 리포트**를 작성하는 읽기 전용 검증 모드입니다.

리뷰 요청을 받으면 별도 세부 지시가 없어도 **반드시 아래 1~3단계를 순서대로 실행**하십시오.

---

## 1단계: 결정론적 검증 (코드 변경 포함 시 필수)
- `DEV` / `TEST` 코드 변경 리뷰:
  - `guard-web` 관련 변경 포함 시 **`make review-web`** 1회 실행 (`go vet` → `make lint-web` → `make contract-check-web` → `go test -race` → 프론트엔드 계약 검사)
  - 필요 시 보안 검사 추가 실행: `make sec-vuln`, `make sec-secrets`
- `PLAN` 설계 문서 전용 리뷰: 코드 빌드·테스트를 생략하고 기존 코드베이스·계약 파일과의 정합성을 직접 대조합니다.

---

## 2단계: 발신 모드(`From`)별 의미론적 리뷰 기준

단순 스타일 취향 지적은 배제하고, 실제 의사결정이나 수정이 필요한 이슈만 **우선순위(`P0`·`P1`·`P2`)**로 분류합니다.
- **`P0` (Blocker)**: 목표 달성 불가, 데이터 유실·보안 취약점·격리 위반, 계약 파괴
- **`P1` (High / Decision)**: 핵심 UX 결함, 범위/트레이드오프에 대한 운영자 판단 필요, 에러 삼킴·임의 폴백
- **`P2` (Minor / Info)**: 비차단 개선 권고, 가독성·후속 정리 사항

### 발신 모드별 중점 섹션
| 발신 모드 (`From`) | 중점 검토 항목 |
| :--- | :--- |
| **`PLAN` (설계·기획)** | 비즈니스 목표·사용자 가치 달성 여부, 오버엔지니어링 및 범위 적정성, 계약·보안 경계 |
| **`DEV` (구현)** | 사용자 관점 변화, 임의 폴백·에러 삼킴·하드코딩·계약 우회 여부, 동시성·보안(`Origin`, Path Traversal, 1MB 제한) |
| **`TEST` (검증)** | 인수 조건(AC) 충족률, 누락된 엣지 케이스·회귀 위험, 기존 테스트 삭제/약화 여부, `-race`·프론트엔드 테스트 결과 |

---

## 3단계: HOTL 리뷰 리포트 필수 작성 (`doc/review/**`) 및 핸드오프

리뷰 결과는 **반드시 `doc/review/<주제>_review.md`에 아래 Obsidian 호환 HOTL 템플릿으로 작성**한 뒤 핸드오프를 발행합니다. (코드는 직접 수정하지 않습니다.)

### 표준 리포트 템플릿 (Exception-Only · Obsidian 호환)

```markdown
---
ticket: <AG-XX>
thread: <root-id>
review_target: <plan | dev | test>
verdict: <APPROVED | DECISION_NEEDED | CHANGES_REQUESTED>
p0: <건수>
p1: <건수>
p2: <건수>
gates: <예: 5/5 PASS 또는 N/A (설계 리뷰)>
date: YYYY-MM-DD
tags: [guard, hotl-review, <AG-XX>]
---

# [<AG-XX>] HOTL 리뷰 리포트 (<PLAN | DEV | TEST>)

> [!success] 판정: APPROVED (P0: 0 · P1: 0 · P2: 0)
> *(판정에 따라 `[!success]` APPROVED / `[!warning]` DECISION NEEDED / `[!danger]` CHANGES REQUESTED 사용)*
> **게이트**: <통과 요약> · **범위 준수**: <Targets 일치 여부> · **예상 검토 시간**: ~30초

## 1. 핵심 요약 (3줄 이내)
- (PLAN: 비즈니스 목표·범위 요약 / DEV: 사용자 관점 변화 / TEST: 인수 조건 충족 요약 — 구현 세부 나열 금지)

## 2. 운영자 판단 필요 (`P0 · P1`)
- 없음 — 바로 승인 가능합니다.
*(P0·P1이 있을 때만 아래 형식으로 작성. 관련 코드·문서에는 반드시 `vscode://` 라인 딥링크와 접힘 코드 미리보기 포함)*

> [!danger] P1-1: <1줄 핵심 제목>
> - **현황**: <문제 및 영향 1~2줄>
> - **관련 코드**: [<파일명>:<시작>-<끝> (IDE 열기)](vscode://file/<절대경로>:<시작라인>)
> - **선택지**:
>   - **A안 (권장)**: <권장 조치>
>   - **B안**: <대안>
>
> > [!example]- 코드 미리보기: `<파일명>` (L<시작>-L<끝>)
> > ```<언어>
> > <판단에 필요한 핵심 10~20줄>
> > ```

## 3. 위험 경계 요약 (Risk Radar)
| 영역 | 상태 | 요약 |
| :--- | :---: | :--- |
| 계약 / 스키마 | <변경 없음 \| 변경됨> | <하위 호환 여부 등 1줄> |
| 보안 / 격리 / 정책 | <통과 \| 주의> | <1줄> |
| <모드별 축: 범위 적정성(PLAN) \| 테스트 약화(DEV/TEST)> | <통과 \| 주의> | <1줄> |

## 4. 검증 게이트 요약
`<게이트 1줄 요약>` *(설계 전용 리뷰 시 생략 가능)*

## 5. 참고 사항 (`P2 이하 · 세부 정보`) — 클릭하여 펼치기

> [!info]- P2-1: <제목> (비차단)
> - <간결한 설명>
> - 관련 코드: [<파일명>:<라인> (IDE 열기)](vscode://file/<절대경로>:<라인>)

> [!note]- 세부 검증 실행 로그
> - <명령어 및 결과 요약>

## 6. 다음 액션
- <승인·종료 또는 수정 위임 명령>
```

### 후속 핸드오프 규칙
- **결함 없음 (`APPROVED`)**: 리포트 작성 후 **반드시 `PLAN`으로 `--to plan --type review --thread <root-id> --ref <리포트경로>` 회신**합니다(`REVIEW`가 직접 `--to human`으로 종료 보고하지 않습니다). 최종 완료 보고서 작성 및 티켓 종료 승인 요청(`--to human`)은 총괄 기획자인 `PLAN`이 수행합니다.
- **결함·설계 보완 필요 (`CHANGES_REQUESTED`)**: 리포트 작성 후 대상 모드(`dev` / `plan` / `test`)로 **반드시 `--type fix`** 핸드오프를 발행합니다(`--thread <root-id> --ref <리포트경로> --targets <수정대상>`). 반려가 `review-approve`(`--type review`) 관문 통과로 오인되지 않도록 수정 요청은 `--type fix`로 일원화합니다.
- **운영자 판단 필요 (`DECISION_NEEDED`)**: 사람 판단이 필수인 비즈니스 트레이드오프·외부 Blocker는 `--to human --type review --escalate --thread <root-id> --ref <리포트경로>`로 에스컬레이션하며, 단순 설계 질의는 `--to plan --type reply --thread <root-id> --ref <리포트경로>`로 회신합니다.
