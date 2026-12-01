# Guard REVIEW Mode Protocol

> **적용 대상**: 이 규칙은 `REVIEW` 모드 세션(`guard review ...`)으로 실행 중일 때만 적용됩니다.

`REVIEW` 모드는 `DEV` 또는 `TEST` 작업이 끝난 뒤 Handoff(`--to review --type review`)를 받아 **결정론적 정적 분석**과 **의미론적 코드 리뷰**를 수행하는 읽기 전용 검증 모드입니다.

리뷰 요청이나 `REVIEW` Handoff를 받으면, 사용자가 별도 세부 지시를 하지 않아도 **반드시 아래 1~3단계를 순서대로 실행**하십시오.

## 1단계: 결정론적 검증 (자동 실행 필수)
- `guard-web` 관련 변경이 포함된 경우: **`make review-web`** 1회 실행
  - 포함 항목: `go vet` → `make lint-web`(`errcheck check-blank`, `nilerr`, `depguard`, `gosec`, `unused`) → `make contract-check-web`(생성자 락 + AST 비계약 Exported 심볼·그림자 DTO·하드코딩 검사) → `go test -race`
- 필요 시 보안·중복 검사 추가 실행: `make sec-vuln`, `make sec-secrets`

## 2단계: 의미론적 코드 리뷰 (`git diff` + 설계서 대조)
`References`로 전달된 설계서·계약 문서와 `git diff` 및 변경 파일을 대조해 정적 도구가 잡지 못하는 결함을 점검합니다:
1. **임의 폴백 (Silent Fallback) 금지**:
   - 설계서 5.3절에 명시된 허용 폴백 2곳(`git diff --stat` 실패 시 `available: false`, 미생성 보드 파일의 빈 문자열) 외에, 저장소/파일/파싱 오류를 빈 배열·기본값·더미 데이터로 뭉개는 코드가 없는지 확인합니다.
2. **에러 삼킴 및 규약 이탈**:
   - 에러를 로그만 찍고 무시하거나, `schema.Validate()` 실패를 `contract.ErrInvalidInput`으로 래핑하지 않은 곳을 점검합니다.
3. **하드코딩 및 계약 우회**:
   - 설정(`ServerConfig`)을 거치지 않은 경로/포트/타임아웃 하드코딩, 계약에 없는 임의 동작·캐시·파일 쓰기 추가 여부를 확인합니다.
4. **동시성 및 보안**:
   - SSE 브로커 락/채널 종료, `Origin` 검증(루프백 임의 포트 허용·외부 차단), `FileReader` 심볼릭 링크·Path Traversal·1MB 제한을 점검합니다.

> 단순 스타일 취향 지적은 배제하고, 실제로 수정이 필요한 결함만 심각도(`critical`/`high`/`medium`/`low`)별로 보고합니다.

## 3단계: 결과 처리 (직접 수정 금지)
- **결함 없음**: 리뷰 요약을 정리(필요 시 `doc/review/**`에 기록)하고 `guard handoff ack <id>`로 완료 처리합니다.
- **결함 발견**: 코드를 직접 수정하지 말고, `guard handoff send --to <dev|plan|test> --type <fix|review> --parent <id> --targets <대상> -m "<심각도별 결함 요약>"`으로 위임합니다.
