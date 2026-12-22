package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

const samplePeersJSON = `{
  "peers": [
    {
      "id": "dann@company.com",
      "name": "Dann",
      "aliases": ["dann", "infra"],
      "team": "Infra",
      "role": "Azure / AKS / Entra ID",
      "token": "tok-dann-secret-123",
      "teams_webhook_url": "https://example.invalid/webhook/dann"
    },
    {
      "id": "kim@company.com",
      "name": "Kim",
      "aliases": ["kim", "hris-dev"],
      "team": "Dev",
      "role": "HRIS Portal Backend",
      "token": "tok-kim-secret-456"
    }
  ]
}`

func TestStaticRegistryAuthenticateAndResolve(t *testing.T) {
	reg, err := ParseStaticRegistry([]byte(samplePeersJSON))
	if err != nil {
		t.Fatalf("ParseStaticRegistry: %v", err)
	}

	// Valid Bearer token
	req := httptest.NewRequest(http.MethodPost, "/mcp", nil)
	req.Header.Set("Authorization", "Bearer tok-dann-secret-123")
	peer, err := reg.Authenticate(req)
	if err != nil {
		t.Fatalf("expected auth success, got error: %v", err)
	}
	if peer.ID != "dann@company.com" || peer.Team != "Infra" {
		t.Fatalf("unexpected peer: %+v", peer)
	}

	// Invalid token
	badReq := httptest.NewRequest(http.MethodPost, "/mcp", nil)
	badReq.Header.Set("Authorization", "Bearer wrong-token")
	if _, err := reg.Authenticate(badReq); err == nil {
		t.Fatal("expected auth failure for wrong token")
	}

	// ResolvePeer by email, alias, name (case-insensitive)
	for _, q := range []string{"kim@company.com", "HRIS-DEV", "kim"} {
		resolved, err := reg.ResolvePeer(context.Background(), q)
		if err != nil {
			t.Fatalf("ResolvePeer(%q) failed: %v", q, err)
		}
		if resolved.ID != "kim@company.com" {
			t.Fatalf("ResolvePeer(%q) = %q, want kim@company.com", q, resolved.ID)
		}
	}
}

func TestMiddlewareOmitsOAuthHeaderOn401(t *testing.T) {
	reg, err := ParseStaticRegistry([]byte(samplePeersJSON))
	if err != nil {
		t.Fatalf("ParseStaticRegistry: %v", err)
	}

	handler := Middleware(reg, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		caller, ok := CallerFromContext(r.Context())
		if !ok {
			t.Error("expected caller in context")
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(caller.ID))
	}))

	// Unauthenticated request -> 401 without WWW-Authenticate
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/mcp", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
	if got := rec.Header().Get("WWW-Authenticate"); got != "" {
		t.Fatalf("WWW-Authenticate should be empty, got %q", got)
	}

	// Authenticated request -> 200
	rec2 := httptest.NewRecorder()
	authedReq := httptest.NewRequest(http.MethodPost, "/mcp", nil)
	authedReq.Header.Set("Authorization", "Bearer tok-kim-secret-456")
	handler.ServeHTTP(rec2, authedReq)
	if rec2.Code != http.StatusOK || rec2.Body.String() != "kim@company.com" {
		t.Fatalf("unexpected response: status=%d body=%q", rec2.Code, rec2.Body.String())
	}
}
