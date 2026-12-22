package auth

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
)

type staticPeerRecord struct {
	ID              string   `json:"id"`
	Name            string   `json:"name"`
	Aliases         []string `json:"aliases,omitempty"`
	Team            string   `json:"team"`
	Role            string   `json:"role,omitempty"`
	Token           string   `json:"token"`
	TeamsWebhookURL string   `json:"teams_webhook_url,omitempty"`
}

type staticConfigFile struct {
	Peers []staticPeerRecord `json:"peers"`
}

// StaticRegistry implements both Authenticator and PeerStore from a static JSON file
// mounted via Kubernetes Secret/ConfigMap.
type StaticRegistry struct {
	entries []staticPeerRecord
}

// LoadStaticRegistry reads and validates a peers.json file.
func LoadStaticRegistry(path string) (*StaticRegistry, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read peers config %q: %w", path, err)
	}
	return ParseStaticRegistry(raw)
}

// ParseStaticRegistry parses peers JSON bytes.
func ParseStaticRegistry(raw []byte) (*StaticRegistry, error) {
	var cfg staticConfigFile
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return nil, fmt.Errorf("parse peers config: %w", err)
	}
	if len(cfg.Peers) == 0 {
		return nil, fmt.Errorf("peers config must contain at least one peer")
	}

	seenIDs := make(map[string]struct{}, len(cfg.Peers))
	for i, p := range cfg.Peers {
		id := strings.TrimSpace(strings.ToLower(p.ID))
		if id == "" {
			return nil, fmt.Errorf("peers[%d]: id is required", i)
		}
		if _, dup := seenIDs[id]; dup {
			return nil, fmt.Errorf("peers[%d]: duplicate id %q", i, p.ID)
		}
		seenIDs[id] = struct{}{}
		if strings.TrimSpace(p.Name) == "" {
			return nil, fmt.Errorf("peers[%d] (%s): name is required", i, p.ID)
		}
		if strings.TrimSpace(p.Token) == "" {
			return nil, fmt.Errorf("peers[%d] (%s): token is required", i, p.ID)
		}
	}

	return &StaticRegistry{entries: cfg.Peers}, nil
}

func (s *StaticRegistry) toPeer(r staticPeerRecord) Peer {
	aliases := make([]string, len(r.Aliases))
	copy(aliases, r.Aliases)
	return Peer{
		ID:              r.ID,
		Name:            r.Name,
		Aliases:         aliases,
		Team:            r.Team,
		Role:            r.Role,
		TeamsWebhookURL: r.TeamsWebhookURL,
	}
}

// Authenticate validates the Authorization: Bearer <token> header using constant-time comparison.
func (s *StaticRegistry) Authenticate(r *http.Request) (Peer, error) {
	header := strings.TrimSpace(r.Header.Get("Authorization"))
	if header == "" {
		return Peer{}, ErrUnauthorized
	}
	parts := strings.SplitN(header, " ", 2)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
		return Peer{}, ErrUnauthorized
	}
	token := strings.TrimSpace(parts[1])
	if token == "" {
		return Peer{}, ErrUnauthorized
	}

	var matched *staticPeerRecord
	tokenBytes := []byte(token)
	for i := range s.entries {
		cand := []byte(s.entries[i].Token)
		if subtle.ConstantTimeCompare(tokenBytes, cand) == 1 {
			matched = &s.entries[i]
		}
	}
	if matched == nil {
		return Peer{}, ErrUnauthorized
	}
	return s.toPeer(*matched), nil
}

// ListPeers returns all registered peers.
func (s *StaticRegistry) ListPeers(_ context.Context) ([]Peer, error) {
	out := make([]Peer, 0, len(s.entries))
	for _, e := range s.entries {
		out = append(out, s.toPeer(e))
	}
	return out, nil
}

// ResolvePeer matches a peer by exact ID (email), alias, or name (case-insensitive).
func (s *StaticRegistry) ResolvePeer(_ context.Context, query string) (Peer, error) {
	q := strings.TrimSpace(strings.ToLower(query))
	if q == "" {
		return Peer{}, ErrPeerNotFound
	}

	// 1. Exact ID match
	for _, e := range s.entries {
		if strings.ToLower(strings.TrimSpace(e.ID)) == q {
			return s.toPeer(e), nil
		}
	}
	// 2. Exact alias match
	for _, e := range s.entries {
		for _, a := range e.Aliases {
			if strings.ToLower(strings.TrimSpace(a)) == q {
				return s.toPeer(e), nil
			}
		}
	}
	// 3. Exact name match
	for _, e := range s.entries {
		if strings.ToLower(strings.TrimSpace(e.Name)) == q {
			return s.toPeer(e), nil
		}
	}

	return Peer{}, fmt.Errorf("%w: %q", ErrPeerNotFound, query)
}
