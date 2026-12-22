package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/xodwkx2/ddgg/internal/auth"
	"github.com/xodwkx2/ddgg/internal/guardrail"
	"github.com/xodwkx2/ddgg/internal/notify"
	"github.com/xodwkx2/ddgg/internal/store"
)

const serverVersion = "0.1.0"

// RelayServer wires the MCP tools, persistence store, peer registry, and notifier.
type RelayServer struct {
	peers    auth.PeerStore
	store    store.Store
	notifier notify.Notifier
	logger   *slog.Logger
	mcpSrv   *mcp.Server
}

func New(peers auth.PeerStore, st store.Store, notifier notify.Notifier, logger *slog.Logger) *RelayServer {
	if notifier == nil {
		notifier = notify.NoopNotifier{}
	}
	if logger == nil {
		logger = slog.Default()
	}

	rs := &RelayServer{
		peers:    peers,
		store:    st,
		notifier: notifier,
		logger:   logger,
	}

	srv := mcp.NewServer(&mcp.Implementation{
		Name:    "agent-relay",
		Version: serverVersion,
	}, nil)

	rs.registerTools(srv)
	rs.mcpSrv = srv
	return rs
}

// HTTPHandler returns an http.Handler serving Stateless Streamable HTTP MCP protected by auth.Middleware.
func (rs *RelayServer) HTTPHandler(authenticator auth.Authenticator) http.Handler {
	mcpHandler := mcp.NewStreamableHTTPHandler(
		func(_ *http.Request) *mcp.Server {
			return rs.mcpSrv
		},
		&mcp.StreamableHTTPOptions{
			Stateless:                    true,
			Logger:                       rs.logger,
			PropagateRequestCancellation: true,
		},
	)
	return auth.Middleware(authenticator, mcpHandler)
}

// --- Tool Schemas ---

type ListPeersInput struct{}

type ListPeersOutput struct {
	Me    auth.PublicPeer   `json:"me"`
	Peers []auth.PublicPeer `json:"peers"`
}

type SendRequestInput struct {
	To            string            `json:"to" jsonschema:"Recipient peer ID (email), alias, or display name. Call list_peers first if unsure."`
	Title         string            `json:"title" jsonschema:"Short title summarizing the request."`
	Content       string            `json:"content" jsonschema:"Structured request details. NEVER include raw secrets, passwords, private keys, or API tokens; share identifiers and error codes only."`
	NeedsApproval bool              `json:"needs_approval,omitempty" jsonschema:"Set true if the recipient human must explicitly approve or reject before action."`
	Metadata      map[string]string `json:"metadata,omitempty" jsonschema:"Optional key-value metadata such as pipeline, build, error_code, or repo."`
}

type SendRequestOutput struct {
	Request         store.Request `json:"request"`
	Recipient       string        `json:"recipient"`
	Notified        bool          `json:"notified"`
	NotificationErr string        `json:"notification_error,omitempty"`
}

type CheckInboxInput struct {
	Direction string `json:"direction,omitempty" jsonschema:"Filter by direction: 'received' (default), 'sent', or 'all'."`
	Status    string `json:"status,omitempty" jsonschema:"Optional status filter: open, in_progress, needs_approval, approved, rejected, done."`
	RequestID string `json:"request_id,omitempty" jsonschema:"Optional specific request ID to fetch full message thread detail."`
	Limit     int    `json:"limit,omitempty" jsonschema:"Max number of requests to return when listing (default 20, max 100)."`
}

type CheckInboxOutput struct {
	Me       auth.PublicPeer      `json:"me"`
	Requests []store.Request      `json:"requests,omitempty"`
	Detail   *store.RequestDetail `json:"detail,omitempty"`
}

type ReplyRequestInput struct {
	RequestID string `json:"request_id" jsonschema:"The request ID to reply to."`
	Content   string `json:"content" jsonschema:"Reply message, follow-up question, approval decision note, or completion summary. NEVER include raw secrets, passwords, or tokens."`
	Status    string `json:"status,omitempty" jsonschema:"Optional new status: open, in_progress, needs_approval, approved, rejected, done."`
}

type ReplyRequestOutput struct {
	Detail          store.RequestDetail `json:"detail"`
	Notified        bool                `json:"notified"`
	NotificationErr string              `json:"notification_error,omitempty"`
}

func (rs *RelayServer) registerTools(srv *mcp.Server) {
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "list_peers",
		Description: "List registered colleagues/agents (ID, name, aliases, team, role) available to receive AI-to-AI requests.",
	}, rs.handleListPeers)

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "send_request",
		Description: "Send a structured request thread to another peer's AI inbox and notify them. NEVER include raw secrets, passwords, private keys, or API tokens—pass identifiers and error codes only.",
	}, rs.handleSendRequest)

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "check_inbox",
		Description: "Check incoming or outgoing AI-to-AI requests in your inbox, or inspect the full message thread for a specific request_id.",
	}, rs.handleCheckInbox)

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "reply_request",
		Description: "Reply to an existing request thread with follow-up info, approval/rejection decision, or completion report, and notify the counterpart. NEVER include raw secrets or tokens.",
	}, rs.handleReplyRequest)
}

func (rs *RelayServer) handleListPeers(ctx context.Context, _ *mcp.CallToolRequest, _ ListPeersInput) (*mcp.CallToolResult, ListPeersOutput, error) {
	caller, ok := auth.CallerFromContext(ctx)
	if !ok {
		return nil, ListPeersOutput{}, auth.ErrUnauthorized
	}

	peers, err := rs.peers.ListPeers(ctx)
	if err != nil {
		return nil, ListPeersOutput{}, fmt.Errorf("list peers: %w", err)
	}

	pub := make([]auth.PublicPeer, 0, len(peers))
	for _, p := range peers {
		pub = append(pub, p.Public())
	}

	return nil, ListPeersOutput{
		Me:    caller.Public(),
		Peers: pub,
	}, nil
}

func (rs *RelayServer) handleSendRequest(ctx context.Context, _ *mcp.CallToolRequest, in SendRequestInput) (*mcp.CallToolResult, SendRequestOutput, error) {
	caller, ok := auth.CallerFromContext(ctx)
	if !ok {
		return nil, SendRequestOutput{}, auth.ErrUnauthorized
	}

	title := strings.TrimSpace(in.Title)
	content := strings.TrimSpace(in.Content)
	if title == "" {
		return nil, SendRequestOutput{}, errors.New("title is required")
	}
	if content == "" {
		return nil, SendRequestOutput{}, errors.New("content is required")
	}

	if err := validatePayload(title, content, in.Metadata); err != nil {
		return nil, SendRequestOutput{}, err
	}

	recipient, err := rs.peers.ResolvePeer(ctx, in.To)
	if err != nil {
		return nil, SendRequestOutput{}, fmt.Errorf("resolve recipient %q: %w", in.To, err)
	}

	initialStatus := store.StatusOpen
	if in.NeedsApproval {
		initialStatus = store.StatusNeedsApproval
	}

	detail, err := rs.store.CreateRequest(ctx, store.CreateRequestInput{
		Title:      title,
		FromPeerID: caller.ID,
		ToPeerID:   recipient.ID,
		Content:    content,
		Status:     initialStatus,
		Metadata:   in.Metadata,
	})
	if err != nil {
		return nil, SendRequestOutput{}, fmt.Errorf("create request: %w", err)
	}

	notified, notifyErr := rs.sendNotification(ctx, notify.Event{
		Type:      notify.EventNewRequest,
		RequestID: detail.Request.ID,
		Title:     detail.Request.Title,
		Status:    detail.Request.Status,
		Summary:   content,
		From:      caller,
		To:        recipient,
	})

	return nil, SendRequestOutput{
		Request:         detail.Request,
		Recipient:       recipient.ID,
		Notified:        notified,
		NotificationErr: notifyErr,
	}, nil
}

func (rs *RelayServer) handleCheckInbox(ctx context.Context, _ *mcp.CallToolRequest, in CheckInboxInput) (*mcp.CallToolResult, CheckInboxOutput, error) {
	caller, ok := auth.CallerFromContext(ctx)
	if !ok {
		return nil, CheckInboxOutput{}, auth.ErrUnauthorized
	}

	if reqID := strings.TrimSpace(in.RequestID); reqID != "" {
		detail, err := rs.store.GetRequestDetail(ctx, reqID, caller.ID)
		if err != nil {
			return nil, CheckInboxOutput{}, err
		}
		return nil, CheckInboxOutput{
			Me:     caller.Public(),
			Detail: &detail,
		}, nil
	}

	reqs, err := rs.store.ListRequests(ctx, store.ListFilter{
		PeerID:    caller.ID,
		Direction: in.Direction,
		Status:    strings.TrimSpace(in.Status),
		Limit:     in.Limit,
	})
	if err != nil {
		return nil, CheckInboxOutput{}, err
	}

	return nil, CheckInboxOutput{
		Me:       caller.Public(),
		Requests: reqs,
	}, nil
}

func (rs *RelayServer) handleReplyRequest(ctx context.Context, _ *mcp.CallToolRequest, in ReplyRequestInput) (*mcp.CallToolResult, ReplyRequestOutput, error) {
	caller, ok := auth.CallerFromContext(ctx)
	if !ok {
		return nil, ReplyRequestOutput{}, auth.ErrUnauthorized
	}

	reqID := strings.TrimSpace(in.RequestID)
	content := strings.TrimSpace(in.Content)
	newStatus := strings.TrimSpace(in.Status)
	if reqID == "" {
		return nil, ReplyRequestOutput{}, errors.New("request_id is required")
	}
	if content == "" {
		return nil, ReplyRequestOutput{}, errors.New("content is required")
	}
	if err := guardrail.ValidateContent(content); err != nil {
		return nil, ReplyRequestOutput{}, err
	}

	detail, err := rs.store.AddReply(ctx, store.AddReplyInput{
		RequestID:    reqID,
		SenderPeerID: caller.ID,
		Content:      content,
		NewStatus:    newStatus,
	})
	if err != nil {
		return nil, ReplyRequestOutput{}, err
	}

	// Notify the counterpart participant
	counterpartID := detail.Request.ToPeerID
	if strings.EqualFold(caller.ID, detail.Request.ToPeerID) {
		counterpartID = detail.Request.FromPeerID
	}

	eventType := notify.EventReply
	if newStatus != "" {
		eventType = notify.EventStatusChanged
	}

	var notified bool
	var notifyErr string
	if counterpart, err := rs.peers.ResolvePeer(ctx, counterpartID); err == nil {
		notified, notifyErr = rs.sendNotification(ctx, notify.Event{
			Type:      eventType,
			RequestID: detail.Request.ID,
			Title:     detail.Request.Title,
			Status:    detail.Request.Status,
			Summary:   content,
			From:      caller,
			To:        counterpart,
		})
	}

	return nil, ReplyRequestOutput{
		Detail:          detail,
		Notified:        notified,
		NotificationErr: notifyErr,
	}, nil
}

func (rs *RelayServer) sendNotification(ctx context.Context, event notify.Event) (bool, string) {
	if err := rs.notifier.Notify(ctx, event); err != nil {
		rs.logger.Warn("notification delivery failed",
			"request_id", event.RequestID,
			"to", event.To.ID,
			"error", err.Error(),
		)
		return false, err.Error()
	}
	return true, ""
}

func validatePayload(title, content string, metadata map[string]string) error {
	texts := make([]string, 0, 2+len(metadata)*2)
	texts = append(texts, title, content)
	for k, v := range metadata {
		texts = append(texts, k, v)
	}
	return guardrail.ValidateContent(texts...)
}
