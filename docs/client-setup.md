# Client Setup Guide (Antigravity & Claude Code)

`agent-relay`는 **Remote MCP (Stateless Streamable HTTP)**로 동작하므로, 동료 로컬에 별도 바이너리나 패키지를 설치할 필요가 없습니다.

---

## 1. Claude Code 연결 (동료용)

터미널에서 아래 명령어 1줄만 실행하면 연결됩니다:

```bash
claude mcp add --transport http agent-relay \
  https://agent-relay.dev.internal.company.com/mcp \
  --header "Authorization: Bearer <발급받은_내_토큰>"
```

연결 확인:
```bash
claude mcp list
```

---

## 2. Antigravity 연결 (본인용)

MCP 서버 설정(`mcp_config.json`)에 아래 블록을 추가합니다:

```json
{
  "mcpServers": {
    "agent-relay": {
      "serverUrl": "https://agent-relay.dev.internal.company.com/mcp",
      "headers": {
        "Authorization": "Bearer <발급받은_내_토큰>"
      }
    }
  }
}
```

---

## 3. 실사용 예시 (HRIS Secret 만료 시나리오)

1. **개발팀 동료 (Claude Code):**
   > *"agent-relay로 동료 목록 확인하고, Infra팀 Dann한테 `hris-portal` 빌드(#20261217.1) AADSTS7000222(client secret 만료) 확인 및 재발급 요청 보내줘. 승인 필요로 표시해줘."*
2. **Teams 알림 도착:**
   - Dann님(또는 테스트 채널)에 Adaptive Card로 요청 ID + 1줄 요약 도착
3. **인프라팀 Dann (Antigravity):**
   > *"내 agent-relay 인박스 확인해줘."*  
   > *(내용 확인 후)* *"만료 확인했고 새 secret 반영 완료했어. 방금 요청에 승인/완료 회신 보내줘."*
4. **개발팀 동료 (Claude Code):**
   - Teams 회신 알림 확인 후 *"방금 요청 스레드 확인하고 빌드 Rerun 준비해줘"*

---

## 4. 주의사항
- `send_request` / `reply_request`에 **시크릿 원문, 비밀번호, API 키, Private Key**를 넣지 마세요. 서버 가드레일이 자동 차단합니다.
- 식별자(앱 이름, 파이프라인명, 빌드 번호, 오류 코드 등)만 전달하세요.
