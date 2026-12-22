# Design Decisions (ADR) — Agent Relay MCP (v0)

이 문서는 `agent-relay` v0의 문제 정의, 생태계 비교, 아키텍처 및 배포 단계 결정 근거를 정리한 기록입니다.

---

## 1. 문제 정의 & 목표

### 기존 방식 (`LLM ↔ 인간 ↔ LLM` 릴레이)
1. 요청자(예: Dev)가 핵심만 AI에 던져 장문의 요청문을 생성 → 메일/메신저 전달
2. 수신자(예: Infra)가 장문의 글을 다시 AI에 넣어 요약/분석 → 확인·승인 후 작업 수행
3. 완료 후 다시 AI로 완료 보고 작성 → 회신

### 목표 구조 (`사람 → AI ↔ AI → 사람`)
- 중간 복붙·장문 번역 과정을 없애고 **양쪽 개인 AI(예: Antigravity ↔ Claude Code)가 구조화된 요청·회신·승인 상태를 직접 주고받음**
- 사람은 **① 들어온 작업 알림(Notification)**과 **② 권한/작업 허가(Human-in-the-Loop)**가 필요할 때만 개입
- 각 팀의 내부 도구·인증 정보는 상대방에게 노출하지 않는 블랙박스 경계 유지

---

## 2. 접근 방식 & 생태계 비교 (Build vs. Buy)

### 후보 검토 결과
| 분류 | 검토 대상 | 장점 | v0 미채택 사유 |
|---|---|---|---|
| **중앙 워크플로** | n8n (`Send and Wait`) | 정형 반복 업무 자동화 빠름 | 단일 중앙 오케스트레이션 구조로 `AI ↔ AI` 분산 협업 원형과 다름 |
| **승인 전용 레이어** | `withHuman`, `gotoHuman` | 툴 호출 승인 게이트/UI 제공 | 요청·회신·대화형 스레드 중계는 별도 구현 필요, Teams 기본 미지원 |
| **오픈소스 Agent Mail/Relay** | `mcp_agent_mail_rust`, `cloud1map/agent-relay`, `AgentWorkforce/relay` | FTS5 검색, 파일 잠금, 채널 등 풍부 | 툴 개수가 많고 사내망(Teams Webhook + 시크릿 차단 + UPN 매핑) 맞춤 시 포크·수정 비용 발생 |
| **외부 SaaS** | `AgentMail` 등 | 빠른 도입 | 사내 인프라/보안 요청을 외부 SaaS에 태우기 부담 |
| **직접 구현 (채택)** | **초경량 Go Remote MCP (`agent-relay`)** | **툴 4개, ~20MB 단일 바이너리, 사내 보안/알림 100% 통제** | 코어(MCP SDK, SQLite, HTTP)는 표준 라이브러리/SDK 활용, 도메인 중계 로직만 직접 작성 |

### 결론: "Small Win" 전략
- 처음부터 완전한 A2A 스펙·Entra OAuth·Teams 양방향 봇·자동 실행 권한까지 한 번에 구축하지 않고, **반나절 만에 동료와 실사용 검증이 가능한 최소 단위(v0)**로 시작
- 실제로 여러 번 돌려본 뒤 필요한 기능만 점진적으로 확장

---

## 3. 핵심 아키텍처 결정

### ADR-01: 서버에 LLM을 두지 않는 순수 중계 (Dumb Relay)
- **결정:** 서버는 메시지 저장·상태 전이·알림 발송만 담당하고 LLM을 호출하지 않음.
- **근거:** 요약·코드 분석·인프라 확인은 이미 각 사용자가 사용 중인 클라이언트 AI(Antigravity, Claude Code)가 각자의 로컬/클라우드 컨텍스트에서 수행하는 편이 보안 경계와 비용 면에서 유리.

### ADR-02: 기술 스택 — Go + 공식 MCP SDK + Pure-Go SQLite
- **결정:** `Go 1.26` + `github.com/modelcontextprotocol/go-sdk` + `modernc.org/sqlite` (CGO 미사용) + `distroless/static-debian12:nonroot`
- **근거:**
  - Kubernetes 환경에서 단일 정적 바이너리(~19MB), 낮은 메모리(~32Mi), 빠른 Docker 빌드
  - Rust 대비 초기 구현/반복 속도가 빠르며, 하루 수십~수백 건 수준의 사내 I/O 중계에 최적의 균형

### ADR-03: Stateless Streamable HTTP (`Stateless: true`)
- **결정:** `mcp.NewStreamableHTTPHandler`에 `Stateless: true` 적용.
- **근거:**
  - 최신 MCP(2026-07-28) 및 기존 세션 기반(2025-11-25) 클라이언트 모두 호환
  - Kubernetes 파드 재시작(Rollout) 시에도 클라이언트 세션이 끊기지 않음
  - 동료 로컬에 별도 바이너리/패키지 설치 없이 URL + Bearer 토큰 설정만으로 연결 가능

### ADR-04: 교체 가능한 인터페이스 & UPN 기반 사용자 ID
- **결정:**
  - `Authenticator`, `PeerStore`, `Notifier`를 각각 Go 인터페이스로 분리
  - v0는 K8s Secret의 정적 `peers.json` + Bearer Token을 사용하되, 사용자 `id`를 처음부터 **사내 이메일(UPN)**로 통일
  - `401 Unauthorized` 응답 시 OAuth `WWW-Authenticate` 메타데이터 헤더를 생략해 정적 토큰 클라이언트(Claude Code 등)의 불필요한 OAuth discovery 방지
- **근거:** 추후 Azure Entra ID(OAuth/JWT)나 SMTP/Graph 메일 알림으로 교체할 때 미들웨어/어댑터 파일만 교체하면 기존 SQLite 스레드 이력을 마이그레이션 없이 그대로 유지 가능.

### ADR-05: Thread 기반 상태 모델 & 시크릿 가드레일
- **결정:**
  - `requests` + `messages` 2개 테이블로 요청 1건 아래 추가질의·승인·반려·완료 회신을 누적 (`open` → `in_progress` / `needs_approval` → `approved` / `rejected` → `done`)
  - v0 승인은 별도 웹 UI 없이 대화창에서 사람 확인 후 AI가 `reply_request(status="approved")` 호출
  - MCP 툴 설명에 시크릿 원문 전달 금지 명시 + 서버 측 정규식 가드레일(`internal/guardrail`)로 Private Key, API Key, SAS/Connection String 등 자동 차단

---

## 4. 배포 단계 로드맵 (Kubernetes)

1. **Phase 1 (현재 — 즉시 검증):**
   - 사내 ACR 이미지 빌드(`az acr build` 또는 `docker build & push`)
   - `kubectl apply` (`namespace` → `pvc` → `secret` → `deployment`)
   - Ingress·Teams Webhook 없이 `ClusterIP` + `kubectl port-forward`로 MCP 왕복 1차 검증
2. **Phase 2 (팀 확산):**
   - Teams Workflows Webhook URL 연동 (개별 Webhook → 공용 채널 폴백)
   - 사내망 전용 Internal Ingress 오픈 + Helm Chart 패키징
3. **Phase 3 (운영 고도화):**
   - Argo CD App of Apps용 `Application` 편입
   - Azure Key Vault CSI Driver / External Secrets Operator 연동
   - Entra ID 인증 미들웨어 전환 및 필요 시 A2A(`Agent Card` / `Task`) 엔드포인트 확장
