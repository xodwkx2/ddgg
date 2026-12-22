package store

import (
	"context"
	"errors"
	"time"
)

var (
	ErrNotFound      = errors.New("request not found")
	ErrForbidden     = errors.New("caller is not a participant of this request")
	ErrInvalidStatus = errors.New("invalid request status")
)

const (
	StatusOpen          = "open"
	StatusInProgress    = "in_progress"
	StatusNeedsApproval = "needs_approval"
	StatusApproved      = "approved"
	StatusRejected      = "rejected"
	StatusDone          = "done"
)

var validStatuses = map[string]struct{}{
	StatusOpen:          {},
	StatusInProgress:    {},
	StatusNeedsApproval: {},
	StatusApproved:      {},
	StatusRejected:      {},
	StatusDone:          {},
}

func IsValidStatus(status string) bool {
	_, ok := validStatuses[status]
	return ok
}

type Request struct {
	ID         string            `json:"id"`
	Title      string            `json:"title"`
	FromPeerID string            `json:"from_peer_id"`
	ToPeerID   string            `json:"to_peer_id"`
	Status     string            `json:"status"`
	Metadata   map[string]string `json:"metadata,omitempty"`
	CreatedAt  time.Time         `json:"created_at"`
	UpdatedAt  time.Time         `json:"updated_at"`
}

type Message struct {
	ID           string    `json:"id"`
	RequestID    string    `json:"request_id"`
	SenderPeerID string    `json:"sender_peer_id"`
	Content      string    `json:"content"`
	StatusChange string    `json:"status_change,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
}

type RequestDetail struct {
	Request  Request   `json:"request"`
	Messages []Message `json:"messages"`
}

type CreateRequestInput struct {
	Title      string
	FromPeerID string
	ToPeerID   string
	Content    string
	Status     string
	Metadata   map[string]string
}

type AddReplyInput struct {
	RequestID    string
	SenderPeerID string
	Content      string
	NewStatus    string // optional: empty string keeps existing status
}

type ListFilter struct {
	PeerID    string
	Direction string // "received" | "sent" | "all"
	Status    string // optional
	Limit     int
}

type Store interface {
	CreateRequest(ctx context.Context, in CreateRequestInput) (RequestDetail, error)
	AddReply(ctx context.Context, in AddReplyInput) (RequestDetail, error)
	ListRequests(ctx context.Context, filter ListFilter) ([]Request, error)
	GetRequestDetail(ctx context.Context, requestID string, callerPeerID string) (RequestDetail, error)
	Close() error
}
