# Agent Relay MCP (v0) 구현 완료 Walkthrough

Go 기반 초경량 Remote MCP 서버(`agent-relay`)와 Kubernetes 배포 매니페스트, 클라이언트 연결 가이드를 구현하고 테스트 검증을 완료했습니다.

---

## 1. 구현된 구성 요소

### 핵심 서버 코드 (Go 1.26 · `modelcontextprotocol/go-sdk v1.9.1`)
- **엔트리포인트:** [`cmd/agent-relay/main.go`](../cmd/agent-relay/main.go) — `/healthz` + 인증 보호 `/mcp`, `slog` JSON 로깅, Graceful Shutdown
- **인증 & 동료 레지스트리:**
  - [`internal/auth/auth.go`](../internal/auth/auth.go) — `Authenticator`, `PeerStore` 인터페이스, `Middleware` (OAuth 자동 탐색을 유발하지 않도록 `WWW-Authenticate` 생략)
  - [`internal/auth/static.go`](../internal/auth/static.go) — `peers.json` 기반 Constant-Time Bearer 검증 및 이메일/별칭/이름 매칭 (`ResolvePeer`)
- **영속 저장소 (Pure-Go SQLite):**
  - [`internal/store/store.go`](../internal/store/store.go), [`internal/store/sqlite.go`](../internal/store/sqlite.go) — `modernc.org/sqlite` WAL 모드, `requests` + `messages` 스레드 테이블, 참여자 권한 검증
- **시크릿 가드레일:**
  - [`internal/guardrail/secret.go`](../internal/guardrail/secret.go) — PEM Private Key, AWS/GitHub/LLM 키, Azure AccountKey/SAS, `client_secret`/`password` 할당 패턴 차단
- **알림 어댑터:**
  - [`internal/notify/notify.go`](../internal/notify/notify.go), [`internal/notify/teams.go`](../internal/notify/teams.go) — `Notifier` 인터페이스 + Teams Workflows Adaptive Card 발송 (개인 Webhook → 공용 채널 폴백)
- **MCP 서버 & 툴 4종:**
  - [`internal/mcpserver/server.go`](../internal/mcpserver/server.go) — Stateless Streamable HTTP (`Stateless: true`) 기반 `list_peers`, `send_request`, `check_inbox`, `reply_request`

### 배포 및 문서
- **컨테이너:** [`Dockerfile`](../Dockerfile) (`golang:1.26-alpine` → `distroless/static-debian12:nonroot`, `CGO_ENABLED=0`)
- **Kubernetes 매니페스트:**
  - [`deploy/k8s/namespace.yaml`](../deploy/k8s/namespace.yaml)
  - [`deploy/k8s/pvc.yaml`](../deploy/k8s/pvc.yaml)
  - [`deploy/k8s/secret.example.yaml`](../deploy/k8s/secret.example.yaml)
  - [`deploy/k8s/deployment.yaml`](../deploy/k8s/deployment.yaml) (`strategy: Recreate`, non-root, `readOnlyRootFilesystem`, probes)
  - [`deploy/k8s/ingress.yaml`](../deploy/k8s/ingress.yaml)
- **문서:**
  - [`docs/design-decisions.md`](./design-decisions.md)
  - [`docs/deploy-aks-dev.md`](./deploy-aks-dev.md)
  - [`docs/client-setup.md`](./client-setup.md)

---

## 2. 검증 결과

### 자동화 테스트 (`go test -v -race ./...`)
모든 패키지 테스트 통과 (Race detector 포함):
- `internal/auth` — `TestStaticRegistryAuthenticateAndResolve`, `TestMiddlewareOmitsOAuthHeaderOn401` (**PASS**)
- `internal/guardrail` — `TestValidateContent` (정상 오류코드 통과 + 6종 시크릿 패턴 차단) (**PASS**)
- `internal/store` — `TestSQLiteStoreLifecycle` (스레드 생성·권한 차단·회신·상태 필터) (**PASS**)
- `internal/notify` — `TestTeamsWebhookNotifierPersonalAndFallback` (**PASS**)
- `internal/mcpserver` — `TestEndToEndPeerRelayRoundTrip` (공식 MCP Go Client 2대로 요청·가드레일 차단·인박스 조회·승인 회신·알림 발송 전체 E2E 왕복) (**PASS**)

### 빌드 & 바이너리 스모크 테스트
- `CGO_ENABLED=0 go build ./cmd/agent-relay` → 정적 바이너리 **19MB** 빌드 성공
- 실제 바이너리 기동 후 HTTP 확인:
  - `GET /healthz` → `200 OK`
  - `POST /mcp` (미인증) → `401 Unauthorized`
