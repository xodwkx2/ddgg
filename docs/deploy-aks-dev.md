# `aks-dev` Phase 1 배포 런북 (`kubectl apply` + `port-forward`)

Ingress·Teams Webhook 없이 **5분 안에 `aks-dev`에 파드를 띄우고 Antigravity ↔ Claude Code 첫 왕복을 검증**하는 1차 배포 절차입니다.

---

## 1. 이미지 빌드 & 사내 ACR 푸시

### 방법 A: `az acr build` (로컬 Docker 불필요, 추천)
```bash
ACR_NAME="<YOUR_ACR>"   # 예: mycompanydevacr

az acr build \
  --registry "$ACR_NAME" \
  --image agent-relay:v0.1.0 \
  .
```

### 방법 B: 로컬 Docker 빌드 후 푸시
```bash
ACR_NAME="<YOUR_ACR>"

az acr login --name "$ACR_NAME"
docker build --platform linux/amd64 -t "${ACR_NAME}.azurecr.io/agent-relay:v0.1.0" .
docker push "${ACR_NAME}.azurecr.io/agent-relay:v0.1.0"
```

> `aks-dev`가 해당 ACR에서 이미지를 pull할 권한이 없다면 한 번만 연결해 주세요:
> ```bash
> az aks update -n aks-dev -g <RESOURCE_GROUP> --attach-acr "$ACR_NAME"
> ```

---

## 2. `peers.json` Secret 생성 (수동 주입)

1. 테스트할 사용자별 랜덤 Bearer 토큰 생성:
   ```bash
   echo "DANN_TOKEN=$(openssl rand -hex 24)"
   echo "KIM_TOKEN=$(openssl rand -hex 24)"
   ```
2. 예시 파일 복사 후 실제 이메일(UPN)과 토큰 입력 (`teams_webhook_url`은 1차에서 `""`로 비워둠):
   ```bash
   cp deploy/k8s/secret.example.yaml deploy/k8s/secret.yaml
   # deploy/k8s/secret.yaml 수정 (Git에 커밋되지 않도록 .gitignore 등록됨)
   ```
3. `deploy/k8s/deployment.yaml`의 `image:` 값을 `${ACR_NAME}.azurecr.io/agent-relay:v0.1.0`으로 수정합니다.

---

## 3. `aks-dev` 배포 (`kubectl apply`)

```bash
kubectl config use-context aks-dev

kubectl apply -f deploy/k8s/namespace.yaml
kubectl apply -f deploy/k8s/pvc.yaml
kubectl apply -f deploy/k8s/secret.yaml
kubectl apply -f deploy/k8s/deployment.yaml
```

파드 및 PVC 정상 기동 확인:
```bash
kubectl -n agent-relay get pods,pvc,svc
kubectl -n agent-relay logs deploy/agent-relay -f
```

---

## 4. `port-forward`로 1차 연결 & 스모크 테스트

```bash
kubectl -n agent-relay port-forward svc/agent-relay 8080:80
```

다른 터미널에서 헬스체크 & 미인증 401 확인:
```bash
curl -i http://127.0.0.1:8080/healthz
# -> HTTP/1.1 200 OK (ok)

curl -i -X POST http://127.0.0.1:8080/mcp
# -> HTTP/1.1 401 Unauthorized
```

---

## 5. Antigravity & Claude Code 연결 (1차 로컬 포트포워드 기준)

- **Claude Code (동료 또는 본인 테스트):**
  ```bash
  claude mcp add --transport http agent-relay \
    http://127.0.0.1:8080/mcp \
    --header "Authorization: Bearer <KIM_TOKEN>"
  ```
- **Antigravity (`mcp_config.json`):**
  ```json
  {
    "mcpServers": {
      "agent-relay": {
        "serverUrl": "http://127.0.0.1:8080/mcp",
        "headers": {
          "Authorization": "Bearer <DANN_TOKEN>"
        }
      }
    }
  }
  ```

### 첫 왕복 시나리오 테스트
1. **Kim (Claude Code):** *"agent-relay로 동료 목록 보고, Dann한테 `hris-portal` 빌드 AADSTS7000222 확인 요청 보내줘 (승인 필요)"*
2. **Dann (Antigravity):** *"내 agent-relay 인박스 확인하고, 승인 완료 회신 보내줘"*
3. **Kim (Claude Code):** *"방금 요청 스레드 상태 확인해줘"* → `approved` 확인!

---

## 다음 단계 로드맵 (1차 검증 완료 후)
- **Phase 2:** Teams Workflows Webhook URL 채우기 + Internal Ingress(`deploy/k8s/ingress.yaml`) 오픈 + Helm Chart 패키징
- **Phase 3:** Argo CD App of Apps용 `Application` 등록 + Azure Key Vault CSI / External Secrets Operator + Entra ID 인증 전환
