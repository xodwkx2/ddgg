package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	_ "modernc.org/sqlite"
)

const schemaSQL = `
CREATE TABLE IF NOT EXISTS requests (
	id TEXT PRIMARY KEY,
	title TEXT NOT NULL,
	from_peer_id TEXT NOT NULL,
	to_peer_id TEXT NOT NULL,
	status TEXT NOT NULL,
	metadata_json TEXT NOT NULL DEFAULT '{}',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_requests_to_peer ON requests(to_peer_id, updated_at DESC);
CREATE INDEX IF NOT EXISTS idx_requests_from_peer ON requests(from_peer_id, updated_at DESC);

CREATE TABLE IF NOT EXISTS messages (
	id TEXT PRIMARY KEY,
	request_id TEXT NOT NULL,
	sender_peer_id TEXT NOT NULL,
	content TEXT NOT NULL,
	status_change TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	FOREIGN KEY(request_id) REFERENCES requests(id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_messages_request_id ON messages(request_id, created_at ASC);
`

type SQLiteStore struct {
	db *sql.DB
}

func OpenSQLite(dbPath string) (*SQLiteStore, error) {
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, fmt.Errorf("open sqlite %q: %w", dbPath, err)
	}
	// SQLite works best with a single writer connection in WAL mode.
	db.SetMaxOpenConns(1)

	pragmas := []string{
		"PRAGMA journal_mode=WAL;",
		"PRAGMA busy_timeout=5000;",
		"PRAGMA foreign_keys=ON;",
	}
	for _, p := range pragmas {
		if _, err := db.Exec(p); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("exec %q: %w", p, err)
		}
	}

	if _, err := db.Exec(schemaSQL); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("init schema: %w", err)
	}

	return &SQLiteStore{db: db}, nil
}

func (s *SQLiteStore) Close() error {
	return s.db.Close()
}

func (s *SQLiteStore) CreateRequest(ctx context.Context, in CreateRequestInput) (RequestDetail, error) {
	status := in.Status
	if status == "" {
		status = StatusOpen
	}
	if !IsValidStatus(status) {
		return RequestDetail{}, fmt.Errorf("%w: %q", ErrInvalidStatus, status)
	}

	metaJSON := "{}"
	if len(in.Metadata) > 0 {
		b, err := json.Marshal(in.Metadata)
		if err != nil {
			return RequestDetail{}, fmt.Errorf("marshal metadata: %w", err)
		}
		metaJSON = string(b)
	}

	now := time.Now().UTC()
	nowStr := now.Format(time.RFC3339Nano)
	reqID := "req_" + strings.ReplaceAll(uuid.NewString(), "-", "")[:12]
	msgID := "msg_" + strings.ReplaceAll(uuid.NewString(), "-", "")[:12]

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return RequestDetail{}, fmt.Errorf("begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	_, err = tx.ExecContext(ctx, `
		INSERT INTO requests (id, title, from_peer_id, to_peer_id, status, metadata_json, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		reqID, in.Title, in.FromPeerID, in.ToPeerID, status, metaJSON, nowStr, nowStr,
	)
	if err != nil {
		return RequestDetail{}, fmt.Errorf("insert request: %w", err)
	}

	_, err = tx.ExecContext(ctx, `
		INSERT INTO messages (id, request_id, sender_peer_id, content, status_change, created_at)
		VALUES (?, ?, ?, ?, ?, ?)`,
		msgID, reqID, in.FromPeerID, in.Content, status, nowStr,
	)
	if err != nil {
		return RequestDetail{}, fmt.Errorf("insert initial message: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return RequestDetail{}, fmt.Errorf("commit tx: %w", err)
	}

	return RequestDetail{
		Request: Request{
			ID:         reqID,
			Title:      in.Title,
			FromPeerID: in.FromPeerID,
			ToPeerID:   in.ToPeerID,
			Status:     status,
			Metadata:   in.Metadata,
			CreatedAt:  now,
			UpdatedAt:  now,
		},
		Messages: []Message{
			{
				ID:           msgID,
				RequestID:    reqID,
				SenderPeerID: in.FromPeerID,
				Content:      in.Content,
				StatusChange: status,
				CreatedAt:    now,
			},
		},
	}, nil
}

func (s *SQLiteStore) AddReply(ctx context.Context, in AddReplyInput) (RequestDetail, error) {
	if in.NewStatus != "" && !IsValidStatus(in.NewStatus) {
		return RequestDetail{}, fmt.Errorf("%w: %q", ErrInvalidStatus, in.NewStatus)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return RequestDetail{}, fmt.Errorf("begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	req, err := getRequestTx(ctx, tx, in.RequestID)
	if err != nil {
		return RequestDetail{}, err
	}

	if !isParticipant(req, in.SenderPeerID) {
		return RequestDetail{}, ErrForbidden
	}

	nextStatus := req.Status
	if in.NewStatus != "" {
		nextStatus = in.NewStatus
	}

	now := time.Now().UTC()
	nowStr := now.Format(time.RFC3339Nano)
	msgID := "msg_" + strings.ReplaceAll(uuid.NewString(), "-", "")[:12]

	_, err = tx.ExecContext(ctx, `
		INSERT INTO messages (id, request_id, sender_peer_id, content, status_change, created_at)
		VALUES (?, ?, ?, ?, ?, ?)`,
		msgID, req.ID, in.SenderPeerID, in.Content, in.NewStatus, nowStr,
	)
	if err != nil {
		return RequestDetail{}, fmt.Errorf("insert reply message: %w", err)
	}

	_, err = tx.ExecContext(ctx, `
		UPDATE requests SET status = ?, updated_at = ? WHERE id = ?`,
		nextStatus, nowStr, req.ID,
	)
	if err != nil {
		return RequestDetail{}, fmt.Errorf("update request status: %w", err)
	}

	req.Status = nextStatus
	req.UpdatedAt = now

	msgs, err := listMessagesTx(ctx, tx, req.ID)
	if err != nil {
		return RequestDetail{}, err
	}

	if err := tx.Commit(); err != nil {
		return RequestDetail{}, fmt.Errorf("commit tx: %w", err)
	}

	return RequestDetail{
		Request:  req,
		Messages: msgs,
	}, nil
}

func (s *SQLiteStore) ListRequests(ctx context.Context, filter ListFilter) ([]Request, error) {
	dir := strings.ToLower(strings.TrimSpace(filter.Direction))
	if dir == "" {
		dir = "received"
	}

	var where []string
	var args []any

	switch dir {
	case "received":
		where = append(where, "LOWER(to_peer_id) = LOWER(?)")
		args = append(args, filter.PeerID)
	case "sent":
		where = append(where, "LOWER(from_peer_id) = LOWER(?)")
		args = append(args, filter.PeerID)
	case "all":
		where = append(where, "(LOWER(to_peer_id) = LOWER(?) OR LOWER(from_peer_id) = LOWER(?))")
		args = append(args, filter.PeerID, filter.PeerID)
	default:
		return nil, fmt.Errorf("invalid direction %q (must be received, sent, or all)", filter.Direction)
	}

	if filter.Status != "" {
		if !IsValidStatus(filter.Status) {
			return nil, fmt.Errorf("%w: %q", ErrInvalidStatus, filter.Status)
		}
		where = append(where, "status = ?")
		args = append(args, filter.Status)
	}

	limit := filter.Limit
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	args = append(args, limit)

	query := fmt.Sprintf(`
		SELECT id, title, from_peer_id, to_peer_id, status, metadata_json, created_at, updated_at
		FROM requests
		WHERE %s
		ORDER BY updated_at DESC
		LIMIT ?`, strings.Join(where, " AND "))

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("query requests: %w", err)
	}
	defer rows.Close()

	out := make([]Request, 0)
	for rows.Next() {
		req, err := scanRequest(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, req)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate requests: %w", err)
	}
	return out, nil
}

func (s *SQLiteStore) GetRequestDetail(ctx context.Context, requestID string, callerPeerID string) (RequestDetail, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return RequestDetail{}, fmt.Errorf("begin read tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	req, err := getRequestTx(ctx, tx, requestID)
	if err != nil {
		return RequestDetail{}, err
	}
	if !isParticipant(req, callerPeerID) {
		return RequestDetail{}, ErrForbidden
	}

	msgs, err := listMessagesTx(ctx, tx, req.ID)
	if err != nil {
		return RequestDetail{}, err
	}

	return RequestDetail{
		Request:  req,
		Messages: msgs,
	}, nil
}

func isParticipant(req Request, peerID string) bool {
	p := strings.ToLower(strings.TrimSpace(peerID))
	return strings.ToLower(req.FromPeerID) == p || strings.ToLower(req.ToPeerID) == p
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanRequest(rs rowScanner) (Request, error) {
	var (
		req      Request
		metaJSON string
		created  string
		updated  string
	)
	if err := rs.Scan(
		&req.ID, &req.Title, &req.FromPeerID, &req.ToPeerID,
		&req.Status, &metaJSON, &created, &updated,
	); err != nil {
		return Request{}, err
	}
	if metaJSON != "" && metaJSON != "{}" {
		_ = json.Unmarshal([]byte(metaJSON), &req.Metadata)
	}
	req.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
	req.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updated)
	return req, nil
}

func getRequestTx(ctx context.Context, tx *sql.Tx, requestID string) (Request, error) {
	row := tx.QueryRowContext(ctx, `
		SELECT id, title, from_peer_id, to_peer_id, status, metadata_json, created_at, updated_at
		FROM requests WHERE id = ?`, requestID)
	req, err := scanRequest(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Request{}, ErrNotFound
	}
	if err != nil {
		return Request{}, fmt.Errorf("get request %q: %w", requestID, err)
	}
	return req, nil
}

func listMessagesTx(ctx context.Context, tx *sql.Tx, requestID string) ([]Message, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT id, request_id, sender_peer_id, content, status_change, created_at
		FROM messages WHERE request_id = ?
		ORDER BY created_at ASC`, requestID)
	if err != nil {
		return nil, fmt.Errorf("query messages: %w", err)
	}
	defer rows.Close()

	msgs := make([]Message, 0)
	for rows.Next() {
		var (
			m       Message
			created string
		)
		if err := rows.Scan(&m.ID, &m.RequestID, &m.SenderPeerID, &m.Content, &m.StatusChange, &created); err != nil {
			return nil, fmt.Errorf("scan message: %w", err)
		}
		m.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
		msgs = append(msgs, m)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate messages: %w", err)
	}
	return msgs, nil
}
