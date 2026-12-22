package auth

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
)

var (
	ErrUnauthorized = errors.New("unauthorized")
	ErrPeerNotFound = errors.New("peer not found")
)

// Peer represents a registered user/agent identity.
// ID should use corporate email (UPN) so future Entra ID migration requires zero data migration.
type Peer struct {
	ID              string   `json:"id"`
	Name            string   `json:"name"`
	Aliases         []string `json:"aliases,omitempty"`
	Team            string   `json:"team"`
	Role            string   `json:"role,omitempty"`
	TeamsWebhookURL string   `json:"teams_webhook_url,omitempty"`
}

// PublicPeer is a sanitized view of Peer safe to return from list_peers (no secrets/webhooks).
type PublicPeer struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Aliases []string `json:"aliases,omitempty"`
	Team    string   `json:"team"`
	Role    string   `json:"role,omitempty"`
}

func (p Peer) Public() PublicPeer {
	return PublicPeer{
		ID:      p.ID,
		Name:    p.Name,
		Aliases: p.Aliases,
		Team:    p.Team,
		Role:    p.Role,
	}
}

// Authenticator validates an incoming HTTP request and returns the authenticated Peer.
// Swap this implementation (e.g., to Entra ID OAuth/JWT) without touching MCP tools or storage.
type Authenticator interface {
	Authenticate(r *http.Request) (Peer, error)
}

// PeerStore resolves and lists registered peers.
type PeerStore interface {
	ListPeers(ctx context.Context) ([]Peer, error)
	ResolvePeer(ctx context.Context, query string) (Peer, error)
}

type contextKey struct{}

// WithCaller stores the authenticated Peer in ctx.
func WithCaller(ctx context.Context, caller Peer) context.Context {
	return context.WithValue(ctx, contextKey{}, caller)
}

// CallerFromContext extracts the authenticated Peer from ctx.
func CallerFromContext(ctx context.Context) (Peer, bool) {
	caller, ok := ctx.Value(contextKey{}).(Peer)
	return caller, ok
}

// Middleware wraps an http.Handler with Authenticator enforcement.
// Intentionally omits WWW-Authenticate OAuth metadata headers so static Bearer clients
// (such as Claude Code) do not trigger OAuth discovery flows.
func Middleware(authenticator Authenticator, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		caller, err := authenticator.Authenticate(r)
		if err != nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]string{
				"error": "unauthorized: valid Authorization: Bearer <token> header is required",
			})
			return
		}
		next.ServeHTTP(w, r.WithContext(WithCaller(r.Context(), caller)))
	})
}
