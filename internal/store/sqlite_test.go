package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
)

func TestSQLiteStoreLifecycle(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "relay.db")
	st, err := OpenSQLite(dbPath)
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	defer st.Close()

	ctx := context.Background()

	// 1. Create request
	created, err := st.CreateRequest(ctx, CreateRequestInput{
		Title:      "hris-portal 빌드 실패 (AADSTS7000222)",
		FromPeerID: "kim@company.com",
		ToPeerID:   "dann@company.com",
		Content:    "Docker Build 단계에서 client secret 만료 오류 발생",
		Status:     StatusNeedsApproval,
		Metadata:   map[string]string{"pipeline": "hris-portal", "error_code": "AADSTS7000222"},
	})
	if err != nil {
		t.Fatalf("CreateRequest: %v", err)
	}
	if created.Request.Status != StatusNeedsApproval || len(created.Messages) != 1 {
		t.Fatalf("unexpected created detail: %+v", created)
	}

	// 2. Non-participant cannot read or reply
	if _, err := st.GetRequestDetail(ctx, created.Request.ID, "other@company.com"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected ErrForbidden for outsider read, got %v", err)
	}
	if _, err := st.AddReply(ctx, AddReplyInput{
		RequestID:    created.Request.ID,
		SenderPeerID: "other@company.com",
		Content:      "sneaky",
	}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected ErrForbidden for outsider reply, got %v", err)
	}

	// 3. Recipient lists received inbox
	inbox, err := st.ListRequests(ctx, ListFilter{PeerID: "dann@company.com", Direction: "received"})
	if err != nil || len(inbox) != 1 || inbox[0].ID != created.Request.ID {
		t.Fatalf("unexpected inbox: %+v (err=%v)", inbox, err)
	}

	// 4. Recipient replies & approves
	updated, err := st.AddReply(ctx, AddReplyInput{
		RequestID:    created.Request.ID,
		SenderPeerID: "dann@company.com",
		Content:      "만료 확인 완료. 승인 후 secret 갱신 반영했습니다.",
		NewStatus:    StatusApproved,
	})
	if err != nil {
		t.Fatalf("AddReply: %v", err)
	}
	if updated.Request.Status != StatusApproved || len(updated.Messages) != 2 {
		t.Fatalf("unexpected updated detail: %+v", updated)
	}

	// 5. Filter by status
	approved, err := st.ListRequests(ctx, ListFilter{
		PeerID:    "kim@company.com",
		Direction: "sent",
		Status:    StatusApproved,
	})
	if err != nil || len(approved) != 1 {
		t.Fatalf("expected 1 approved sent request, got %+v (err=%v)", approved, err)
	}
}
