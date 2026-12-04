# OKF Context Navigation Rule

이 워크스페이스는 Google Open Knowledge Format(OKF v0.3) 지식 번들을 `doc/okf/`에 유지합니다.

## 규칙
1. **탐색 전 OKF 우선 조회**:
   - 코드베이스 구조를 찾거나 수정 대상을 파악할 때 전체 저장소 `find`/`grep`을 수행하기 전에 먼저 `doc/okf/index.md`를 읽고, 필요한 하위 문서(`doc/okf/routing-map.md`, `doc/okf/contracts-and-design.md` 등)만 선택적으로 열람합니다.
2. **노이즈 경로 참조 금지**:
   - 명시적 요청이 없는 한 `doc/okf/ignore-and-boundaries.md`에 등재된 생성물·의존성·대화 로그·과거 리포트 경로(`web/node_modules/`, `web/dist/`, `internal/adapters/web/dist/`, `.build/`, `.bin/`, `.guard/`, `.obsidian/`, `chat/`, `tutor/`, `doc/research/`, `doc/test/qa-*.md`, `*.pdf`)를 읽거나 검색하지 않습니다.
3. **번들 동기화**:
   - 주요 디렉토리 구조, 계약 파일 위치, 빌드 워크플로우가 변경되면 관련 `doc/okf/*.md` 파일과 `doc/okf/log.md`를 함께 갱신합니다.
