package mcpserver

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/xodwkx2/ddgg/internal/auth"
	"github.com/xodwkx2/ddgg/internal/notify"
	"github.com/xodwkx2/ddgg/internal/store"
)

type recordingNotifier struct {
	mu     sync.Mutex
	events []notify.Event
}

func (r *recordingNotifier) Notify(_ context.Context, event notify.Event) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.events = append(r.events, event)
	return nil
}

type bearerRoundTripper struct {
	token string
	base  http.RoundTripper
}

func (b *bearerRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	clone.Header.Set("Authorization", "Bearer "+b.token)
	base := b.base
	if base == nil {
		base = http.DefaultTransport
	}
	return base.RoundTrip(clone)
}

func newTestClient(t *testing.T, endpoint, token string) *mcp.ClientSession {
	t.Helper()
	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "0.1.0"}, nil)
	transport := &mcp.StreamableClientTransport{
		Endpoint: endpoint,
		HTTPClient: &http.Client{
			Transport: &bearerRoundTripper{token: token},
		},
		DisableStandaloneSSE: true,
	}
	session, err := client.Connect(context.Background(), transport, nil)
	if err != nil {
		t.Fatalf("client.Connect(%s): %v", token, err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return session
}

func decodeToolJSON[T any](t *testing.T, res *mcp.CallToolResult) T {
	t.Helper()
	if res.IsError {
		t.Fatalf("unexpected tool error: %+v", res.Content)
	}
	if len(res.Content) == 0 {
		t.Fatal("empty tool result content")
	}
	tc, ok := res.Content[0].(*mcp.TextContent)
	if !ok {
		t.Fatalf("expected TextContent, got %T", res.Content[0])
	}
	var out T
	if err := json.Unmarshal([]byte(tc.Text), &out); err != nil {
		t.Fatalf("unmarshal tool JSON %q: %v", tc.Text, err)
	}
	return out
}

func TestEndToEndPeerRelayRoundTrip(t *testing.T) {
	peersJSON := []byte(`{
		"peers": [
			{"id": "dann@company.com", "name": "Dann", "aliases": ["dann"], "team": "Infra", "token": "tok-dann"},
			{"id": "kim@company.com", "name": "Kim", "aliases": ["kim"], "team": "Dev", "token": "tok-kim"}
		]
	}`)
	reg, err := auth.ParseStaticRegistry(peersJSON)
	if err != nil {
		t.Fatalf("ParseStaticRegistry: %v", err)
	}

	st, err := store.OpenSQLite(filepath.Join(t.TempDir(), "relay.db"))
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	defer st.Close()

	rec := &recordingNotifier{}
	relay := New(reg, st, rec, nil)

	mux := http.NewServeMux()
	mux.Handle("/mcp", relay.HTTPHandler(reg))
	ts := httptest.NewServer(mux)
	defer ts.Close()

	ctx := context.Background()
	kimSession := newTestClient(t, ts.URL+"/mcp", "tok-kim")
	dannSession := newTestClient(t, ts.URL+"/mcp", "tok-dann")

	// 1. Kim lists peers
	listRes, err := kimSession.CallTool(ctx, &mcp.CallToolParams{
		Name:      "list_peers",
		Arguments: map[string]any{},
	})
	if err != nil {
		t.Fatalf("list_peers: %v", err)
	}
	listed := decodeToolJSON[ListPeersOutput](t, listRes)
	if listed.Me.ID != "kim@company.com" || len(listed.Peers) != 2 {
		t.Fatalf("unexpected list_peers output: %+v", listed)
	}

	// 2. Kim sends HRIS request to Dann
	sendRes, err := kimSession.CallTool(ctx, &mcp.CallToolParams{
		Name: "send_request",
		Arguments: map[string]any{
			"to":             "dann",
			"title":          "hris-portal 빌드 실패 (AADSTS7000222)",
			"content":        "Docker Build 단계에서 Key Vault 서비스 연결 client secret 만료 오류 발생. 재발급 및 반영 요청드립니다.",
			"needs_approval": true,
			"metadata":       map[string]string{"pipeline": "hris-portal", "error_code": "AADSTS7000222"},
		},
	})
	if err != nil {
		t.Fatalf("send_request: %v", err)
	}
	sent := decodeToolJSON[SendRequestOutput](t, sendRes)
	if sent.Recipient != "dann@company.com" || sent.Request.Status != store.StatusNeedsApproval || !sent.Notified {
		t.Fatalf("unexpected send_request output: %+v", sent)
	}

	// 3. Secret guardrail blocks raw secret in send_request
	blockedRes, err := kimSession.CallTool(ctx, &mcp.CallToolParams{
		Name: "send_request",
		Arguments: map[string]any{
			"to":      "dann",
			"title":   "secret leak test",
			"content": "here is key sk-ant-api03-abcdefghijklmnopqrstuvwx",
		},
	})
	if err != nil {
		t.Fatalf("blocked send_request transport error: %v", err)
	}
	if !blockedRes.IsError {
		t.Fatalf("expected guardrail tool error, got success: %+v", blockedRes)
	}

	// 4. Dann checks inbox and sees Kim's request
	inboxRes, err := dannSession.CallTool(ctx, &mcp.CallToolParams{
		Name:      "check_inbox",
		Arguments: map[string]any{"direction": "received"},
	})
	if err != nil {
		t.Fatalf("check_inbox: %v", err)
	}
	inbox := decodeToolJSON[CheckInboxOutput](t, inboxRes)
	if len(inbox.Requests) != 1 || inbox.Requests[0].ID != sent.Request.ID {
		t.Fatalf("unexpected Dann inbox: %+v", inbox)
	}

	// 5. Dann replies and approves
	replyRes, err := dannSession.CallTool(ctx, &mcp.CallToolParams{
		Name: "reply_request",
		Arguments: map[string]any{
			"request_id": sent.Request.ID,
			"content":    "만료 확인 및 승인 완료. 새 secret 반영했으니 Rerun 진행해 주세요.",
			"status":     "approved",
		},
	})
	if err != nil {
		t.Fatalf("reply_request: %v", err)
	}
	replied := decodeToolJSON[ReplyRequestOutput](t, replyRes)
	if replied.Detail.Request.Status != store.StatusApproved || len(replied.Detail.Messages) != 2 {
		t.Fatalf("unexpected reply output: %+v", replied)
	}

	// 6. Kim inspects full thread
	detailRes, err := kimSession.CallTool(ctx, &mcp.CallToolParams{
		Name:      "check_inbox",
		Arguments: map[string]any{"request_id": sent.Request.ID},
	})
	if err != nil {
		t.Fatalf("check_inbox detail: %v", err)
	}
	detailOut := decodeToolJSON[CheckInboxOutput](t, detailRes)
	if detailOut.Detail == nil || detailOut.Detail.Request.Status != store.StatusApproved || len(detailOut.Detail.Messages) != 2 {
		t.Fatalf("unexpected thread detail: %+v", detailOut)
	}

	// Verify notifications were dispatched for both send and reply
	if len(rec.events) != 2 {
		t.Fatalf("expected 2 notifications, got %d", len(rec.events))
	}
	if rec.events[0].To.ID != "dann@company.com" || rec.events[1].To.ID != "kim@company.com" {
		t.Fatalf("unexpected notification targets: %+v", rec.events)
	}
}
