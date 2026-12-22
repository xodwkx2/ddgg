package notify

import (
	"context"

	"github.com/xodwkx2/ddgg/internal/auth"
)

const (
	EventNewRequest    = "new_request"
	EventReply         = "reply"
	EventStatusChanged = "status_changed"
)

// Event describes a relay notification to deliver to a peer.
type Event struct {
	Type      string
	RequestID string
	Title     string
	Status    string
	Summary   string
	From      auth.Peer
	To        auth.Peer
}

// Notifier delivers one-way notifications to humans when their AI receives work.
// Implement additional adapters (e.g., SMTP/Graph email) behind this interface.
type Notifier interface {
	Notify(ctx context.Context, event Event) error
}

// NoopNotifier is used when notifications are disabled.
type NoopNotifier struct{}

func (NoopNotifier) Notify(context.Context, Event) error { return nil }
