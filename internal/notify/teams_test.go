package notify

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/xodwkx2/ddgg/internal/auth"
)

func TestTeamsWebhookNotifierPersonalAndFallback(t *testing.T) {
	var personalHits, fallbackHits int
	var lastPayload map[string]any

	personalSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		personalHits++
		_ = json.NewDecoder(r.Body).Decode(&lastPayload)
		w.WriteHeader(http.StatusAccepted)
	}))
	defer personalSrv.Close()

	fallbackSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fallbackHits++
		w.WriteHeader(http.StatusOK)
	}))
	defer fallbackSrv.Close()

	n := NewTeamsWebhookNotifier(fallbackSrv.URL)

	// 1. Personal webhook present -> hits personal only
	err := n.Notify(context.Background(), Event{
		Type:      EventNewRequest,
		RequestID: "req_123",
		Title:     "HRIS Secret 만료",
		Status:    "needs_approval",
		Summary:   "AADSTS7000222 확인 요청",
		From:      auth.Peer{ID: "kim@company.com", Name: "Kim", Team: "Dev"},
		To:        auth.Peer{ID: "dann@company.com", Name: "Dann", Team: "Infra", TeamsWebhookURL: personalSrv.URL},
	})
	if err != nil {
		t.Fatalf("Notify personal failed: %v", err)
	}
	if personalHits != 1 || fallbackHits != 0 {
		t.Fatalf("hits personal=%d fallback=%d, want 1/0", personalHits, fallbackHits)
	}
	if lastPayload["type"] != "message" {
		t.Fatalf("unexpected Teams payload: %+v", lastPayload)
	}

	// 2. Personal webhook empty -> falls back to default channel webhook
	err = n.Notify(context.Background(), Event{
		Type:      EventReply,
		RequestID: "req_123",
		Title:     "HRIS Secret 만료",
		Status:    "approved",
		Summary:   "갱신 완료",
		From:      auth.Peer{ID: "dann@company.com", Name: "Dann", Team: "Infra"},
		To:        auth.Peer{ID: "kim@company.com", Name: "Kim", Team: "Dev"},
	})
	if err != nil {
		t.Fatalf("Notify fallback failed: %v", err)
	}
	if personalHits != 1 || fallbackHits != 1 {
		t.Fatalf("hits personal=%d fallback=%d, want 1/1", personalHits, fallbackHits)
	}
}
