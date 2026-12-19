---
trigger: always_on
---

# Guard Handoff Workflow Rule

이 워크스페이스는 Guard 범용 핸드오프 프로토콜(`guard handoff`)을 사용합니다 (Fire-and-Forget 3-상태 메일 모델 + 스레드 수동 Close).

## 규칙
1. **수신 핸드오프 확인 (`inbox`)**:
   - 환경변수 `GUARD_INBOX_PATH`가 가리키는 인박스 파일 또는 `guard handoff inbox`로 전달된 `GUARD_HANDOFF_ENVELOPE` 메시지를 확인합니다.
   - `inbox`는 `open` 상태인 스레드 중 최신 `sent` 메시지가 내 모드/세션을 향한 항목만 표시합니다.
   - 참조 문서(`References`)를 근거로 작업하며, 수정 허용 대상(`Targets`)이 지정된 경우 해당 범위 안에서만 수정합니다.
2. **다른 세션으로 작업 위임 (`send`)**:
   - 작업을 완료했거나 다른 모드(`plan`, `dev`, `test`, `review`)로 넘겨야 할 때 이메일 형식(From → To · 1줄 제목 · 마크다운 본문)으로 티켓을 발행합니다:
     `guard handoff send --to <plan|dev|test|review|all|sessionId> --type <task|verify|fix|review> --thread <root-id> --ref <문서경로> --targets <대상경로> -m "<1줄 핵심 제목>" --payload "<마크다운 본문>"`
   - `-m` (`Summary`)은 목록·알림 가독성을 위해 **1줄 핵심 제목(80자 이내)**으로 작성하고, 상세 요구사항·체크리스트·검증 결과는 `--payload`에 **마크다운**(제목·목록·코드 블록)으로 분리 작성합니다.
   - 기존 스레드에 이어서 발송할 때는 `--thread <root-id>`를 전달합니다(`--parent <이전_id>`도 하위 호환으로 지원).
   - 별도의 `ack`/`resolve` 명령은 필요하지 않으며, 후속 `send`가 승인(`sent`)되면 인박스가 자동으로 정리됩니다.
   - **최종 완료 보고 흐름 (A안 표준)**: `REVIEW` 최종 승인 시 `PLAN`으로 회신(`--to plan --type review`)하며, 최종 완료 보고서 작성과 티켓 종료 승인 요청(`--to human --type review`)은 총괄 기획자인 `PLAN`이 전담합니다.
   - **Blocker / 트레이드오프 에스컬레이션 (`--escalate`)**: 어느 모드에서나 사람 판단이 필요한 비즈니스 트레이드오프·외부 Blocker가 발생한 경우 최종 완료 보고와 구분하여 반드시 `--escalate` 플래그를 명시해 발행합니다: `guard handoff send --to human --type review --escalate --thread <root-id> -m "<1줄 제목>" --payload "<판단 요청 내용>"` (`--escalate`는 `--to human` 대상에서만 허용됩니다).
3. **운영자 전용 권한 경계**:
   - `guard handoff approve`, `reject`, `close`, `reopen`, `delete`는 사용자(운영자) 전용 명령이므로 에이전트가 직접 실행하지 않습니다.
