# ddgg — Agent Relay MCP (v0)

Antigravity와 Claude Code 같은 개인 AI 에이전트끼리 **구조화된 요청·회신·승인 상태를 직접 주고받고**, 사람은 Teams 단방향 알림과 확인만 수행하도록 돕는 초경량 Remote MCP 서버입니다.

## 주요 특징
- **Stateless Streamable HTTP MCP** (`github.com/modelcontextprotocol/go-sdk`): `aks-dev` 파드 재시작에도 세션 끊김 없음
- **순수 중계 + SQLite(PVC)**: 서버에 LLM 없이 초경량 단일 Go 바이너리(~20MB distroless 이미지)
- **교체 가능한 인터페이스**: `Authenticator`, `PeerStore`, `Notifier` 분리 + 사용자 ID를 사내 이메일(UPN)로 통일해 추후 Entra ID / SMTP / A2A 확장 용이
- **시크릿 가드레일**: 시크릿 원문/키/토큰 패턴 감지 시 전송 차단

## 제공 MCP 툴 (4종)
- `list_peers`: 등록된 동료/팀 목록 조회
- `send_request`: 동료 AI 인박스로 요청 스레드 생성 + Teams 알림 발송
- `check_inbox`: 수신/발신 요청 목록 및 특정 스레드 전체 이력 조회
- `reply_request`: 추가질의·답변·승인(`approved`)·반려(`rejected`)·완료(`done`) 회신 + 상대방 Teams 알림

## 로컬 실행 & 테스트
```bash
# 테스트 실행
go test -v -race ./...

# 로컬 기동
PEERS_CONFIG_PATH=./peers.local.json DB_PATH=/tmp/relay.db go run ./cmd/agent-relay
```

## 문서 & 배포
- 설계 결정 기록 (ADR): `docs/design-decisions.md`
- 구현 계획서: `docs/implementation-plan.md`
- 구현 & 검증 Walkthrough: `docs/walkthrough.md`
- `aks-dev` 1차 배포 런북 (`kubectl apply` + `port-forward`): `docs/deploy-aks-dev.md`
- `aks-dev` 매니페스트: `deploy/k8s/`
- Antigravity / Claude Code 연결 가이드: `docs/client-setup.md`
