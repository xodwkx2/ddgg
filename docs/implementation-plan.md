# Agent Relay MCP (v0) 구현 계획

## Goal Description

서로 다른 AI 클라이언트(Antigravity, Claude Code 등) 간에 사람을 거치는 장문의 텍스트 릴레이(`LLM ↔ 인간 ↔ LLM`)를 없애고, **AI끼리 구조화된 요청·회신·승인 상태를 직접 주고받고 사람은 알림·확인만 수행**하는 초경량 Remote MCP 서버(`agent-relay`)를 구축합니다.

- **핵심 전략 (Small Win):** 서버에 LLM을 두지 않는 순수 중계 + 상태 저장 구조로 개발 클러스터에서 빠르게 실사용 검증이 가능하도록 설계합니다.
- **확장성 장치:** 인증(`Authenticator`), 동료 목록(`PeerStore`), 알림(`Notifier`)을 모두 얇은 Go 인터페이스로 분리하고, 사용자 ID를 처음부터 **사내 이메일(UPN)**로 통일하여 추후 Entra ID / SMTP / A2A 확장 시 기존 데이터와 툴 로직을 그대로 유지합니다.

```mermaid
flowchart LR
    A["Client A (Antigravity)"] <-->|"Remote MCP\n(Streamable HTTP + Bearer)"| S["agent-relay\n(Go · Internal K8s)"]
    B["Client B (Claude Code)"] <-->|"Remote MCP\n(Streamable HTTP + Bearer)"| S
    S --- DB[("SQLite\n(K8s PVC)")]
    S -->|"Notifier 인터페이스\n(v0: Teams Workflows Webhook)"| T["Teams 단방향 알림\n(개별 Webhook → 공용 채널 폴백)"]
```

---

## 디렉터리 구조

```text
ddgg/
├── cmd/agent-relay/main.go          # 엔트리포인트, 의존성 조립, Graceful Shutdown
├── internal/
│   ├── auth/
│   │   ├── auth.go                  # Peer/PublicPeer 모델, Context 헬퍼, Authenticator/PeerStore 인터페이스
│   │   └── static.go                # Secret JSON 기반 정적 인증 + PeerStore 구현
│   ├── store/
│   │   ├── store.go                 # Request/Message 모델, Store 인터페이스
│   │   └── sqlite.go                # modernc.org/sqlite (pure-Go, WAL 모드) 구현
│   ├── notify/
│   │   ├── notify.go                # Notifier 인터페이스 & Event 모델
│   │   └── teams.go                 # Teams Workflows(Adaptive Card) Webhook 발송 + 폴백
│   ├── guardrail/
│   │   └── secret.go                # 시크릿 원문/API Key 패턴 검사기
│   └── mcpserver/
│       └── server.go                # MCP 툴 4종 등록 + Stateless Streamable HTTP 핸들러
├── deploy/k8s/
│   ├── namespace.yaml               # 전용 네임스페이스
│   ├── pvc.yaml                     # SQLite용 PersistentVolumeClaim (1Gi)
│   ├── secret.example.yaml          # peers.json (토큰/Teams Webhook) 예시 Secret
│   ├── deployment.yaml              # Deployment (1 replica, Recreate, non-root, probes) + ClusterIP Service
│   └── ingress.yaml                 # 사내망 Internal Ingress 템플릿
├── docs/
│   ├── design-decisions.md          # 설계 결정 기록 (ADR)
│   ├── implementation-plan.md       # 구현 계획서
│   ├── walkthrough.md               # 구현 및 검증 결과 요약
│   ├── deploy-aks-dev.md            # Phase 1 배포 런북
│   └── client-setup.md              # Antigravity & Claude Code 연결 가이드
├── Dockerfile                       # 멀티스테이지 빌드 (distroless/static, ~20MB)
├── go.mod
└── README.md
```

---

## 컴포넌트 설계 요약

### 1. Auth & Peer Registry (`internal/auth`)
- `Authenticator`: HTTP 요청에서 `Authorization: Bearer <token>`을 constant-time 비교로 검증해 `Peer`를 `context.Context`에 주입.
- `PeerStore`: `id`(이메일) → `aliases` → `name` 순으로 대소문자 무시 매칭(`ResolvePeer`).
- `PublicPeer`: `list_peers` 응답 시 토큰과 Webhook URL을 제외한 안전한 필드만 노출.

### 2. Persistence (`internal/store`)
- Pure-Go SQLite (`modernc.org/sqlite`), `WAL` 모드, `busy_timeout=5000`, `foreign_keys=ON`.
- `requests` + `messages` 2개 테이블로 스레드 대화 및 상태 전이(`open`, `in_progress`, `needs_approval`, `approved`, `rejected`, `done`) 관리.
- 참여자(`from_peer_id`, `to_peer_id`) 외에는 조회·회신 차단(`ErrForbidden`).

### 3. Guardrail (`internal/guardrail`)
- PEM Private Key, AWS Access Key, GitHub PAT, LLM API Key, Azure AccountKey/SAS, `client_secret`/`password` 할당 패턴 감지 시 요청 거부 (오류 메시지에 원문 미노출).

### 4. Notification (`internal/notify`)
- `Notifier` 인터페이스 분리.
- v0 `TeamsWebhookNotifier`: 수신자 개인 Webhook 우선 발송 → 미설정 시 `DEFAULT_TEAMS_WEBHOOK_URL` 폴백 → 모두 비어 있으면 no-op.
- 5초 타임아웃 적용; 알림 실패 시에도 요청 저장은 유지하고 `notified: false` + 경고만 반환.

### 5. MCP Server (`internal/mcpserver`)
- 공식 Go SDK (`github.com/modelcontextprotocol/go-sdk/mcp`) + `StreamableHTTPOptions{Stateless: true}`.
- 제공 툴 4종: `list_peers`, `send_request`, `check_inbox`, `reply_request`.

---

## Verification Plan

```bash
# 1. 유닛 및 E2E 통합 테스트 (Race detector 포함)
go test -v -race ./...

# 2. 정적 바이너리 빌드 검증
CGO_ENABLED=0 go build -o /tmp/agent-relay ./cmd/agent-relay

# 3. 컨테이너 이미지 빌드 검증
docker build -t agent-relay:v0 .
```
