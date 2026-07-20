package postgres

import (
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"strings"
	"testing"
	"time"

	"telesrv/internal/admin"
)

func TestAdminPrivateOwnerRecordsAndChunkedExport(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	stamp := time.Now().UnixNano()
	var ownerID, peerBID, peerCID int64
	for _, target := range []struct {
		name  string
		phone string
		id    *int64
	}{
		{name: "Owner", phone: fmt.Sprintf("971%d", stamp), id: &ownerID},
		{name: "Peer B", phone: fmt.Sprintf("972%d", stamp), id: &peerBID},
		{name: "Peer C", phone: fmt.Sprintf("973%d", stamp), id: &peerCID},
	} {
		parts := strings.SplitN(target.name, " ", 2)
		lastName := ""
		if len(parts) == 2 {
			lastName = parts[1]
		}
		if err := pool.QueryRow(ctx, `
INSERT INTO users(access_hash,phone,first_name,last_name,username)
VALUES ($1,$2,$3,$4,$5) RETURNING id`, stamp+int64(len(target.phone)), target.phone,
			parts[0], lastName, strings.ToLower(strings.ReplaceAll(target.name, " ", ""))+fmt.Sprint(stamp)).Scan(target.id); err != nil {
			t.Fatal(err)
		}
	}
	cleanupIDs := []int64{ownerID, peerBID, peerCID}
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, `DELETE FROM message_boxes WHERE owner_user_id=$1`, ownerID)
		_, _ = pool.Exec(ctx, `DELETE FROM private_messages WHERE sender_user_id=$1 OR recipient_user_id=$1`, ownerID)
		_, _ = pool.Exec(ctx, `DELETE FROM users WHERE id=ANY($1)`, cleanupIDs)
	})

	photoMedia := `{"kind":"photo","photo":{"id":1,"access_hash":1}}`
	insertOwnerBox := func(boxID int, peerID int64, sent int64, body, media string, deleted bool) {
		t.Helper()
		var privateID int64
		if err := pool.QueryRow(ctx, `
INSERT INTO private_messages(sender_user_id,recipient_user_id,message_date,body,media)
VALUES ($1,$2,$3,$4,$5::jsonb) RETURNING id`, ownerID, peerID, sent, body, media).Scan(&privateID); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `
INSERT INTO message_boxes(
	owner_user_id,box_id,private_message_id,message_sender_id,peer_type,peer_id,
	from_user_id,message_date,outgoing,body,media,pts,deleted
) VALUES ($1,$2,$3,$1,'user',$4,$1,$5,true,$6,$7::jsonb,$2,$8)`,
			ownerID, boxID, privateID, peerID, sent, body, media, deleted); err != nil {
			t.Fatal(err)
		}
	}
	insertOwnerBox(101, peerBID, 100, "first-b", `{}`, false)
	insertOwnerBox(102, peerCID, 200, "only-c", `{}`, true)
	insertOwnerBox(103, peerBID, 300, "photo-caption-must-not-leak", photoMedia, false)

	store := NewAdminStore(pool)
	snapshot, err := store.PrivateOwnerSnapshot(ctx, ownerID)
	if err != nil || snapshot != 103 {
		t.Fatalf("snapshot=%d err=%v", snapshot, err)
	}
	conversations, more, err := store.ListPrivateConversations(ctx, admin.PrivateConversationStoreQuery{
		OwnerUserID: ownerID, SnapshotBoxID: snapshot, Limit: 1,
	})
	if err != nil || !more || len(conversations) != 1 || conversations[0].PeerUserID != peerBID || conversations[0].MessageCount != 2 {
		t.Fatalf("conversations=%+v more=%v err=%v", conversations, more, err)
	}
	second, more, err := store.ListPrivateConversations(ctx, admin.PrivateConversationStoreQuery{
		OwnerUserID: ownerID, SnapshotBoxID: snapshot, BeforeDate: conversations[0].LastMessageAt.Unix(),
		BeforePeerID: conversations[0].PeerUserID, Limit: 1,
	})
	if err != nil || more || len(second) != 1 || second[0].PeerUserID != peerCID || second[0].MessageCount != 1 {
		t.Fatalf("second=%+v more=%v err=%v", second, more, err)
	}
	messages, more, err := store.ListPrivateMessageRecords(ctx, admin.PrivateMessageStoreQuery{
		OwnerUserID: ownerID, PeerUserID: peerBID, SnapshotBoxID: snapshot, Limit: 1,
	})
	if err != nil || !more || len(messages) != 1 || messages[0].Content != "[图片]" || strings.Contains(messages[0].Content, "caption") ||
		messages[0].Sender.ID != ownerID || messages[0].Sender.DisplayName != "Owner" || messages[0].Sender.Username == "" {
		t.Fatalf("messages=%+v more=%v err=%v", messages, more, err)
	}
	deletedMessages, _, err := store.ListPrivateMessageRecords(ctx, admin.PrivateMessageStoreQuery{
		OwnerUserID: ownerID, PeerUserID: peerCID, SnapshotBoxID: snapshot, Limit: 10,
	})
	if err != nil || len(deletedMessages) != 1 || !deletedMessages[0].Deleted || deletedMessages[0].Content != "only-c" || deletedMessages[0].Sender.DisplayName != "Owner" {
		t.Fatalf("deleted messages=%+v err=%v", deletedMessages, err)
	}
	service := admin.NewService(admin.Dependencies{Accounts: NewUserStore(pool), Records: store})
	firstPage, err := service.ListPrivateConversations(ctx, admin.PrivateRecordFilter{OwnerUserID: ownerID, Limit: 1})
	if err != nil || !firstPage.HasMore || firstPage.NextCursor == nil || len(firstPage.Items) != 1 {
		t.Fatalf("service first page=%+v err=%v", firstPage, err)
	}
	secondPage, err := service.ListPrivateConversations(ctx, admin.PrivateRecordFilter{OwnerUserID: ownerID, Limit: 1, Cursor: *firstPage.NextCursor})
	if err != nil || secondPage.HasMore || len(secondPage.Items) != 1 || secondPage.Items[0].PeerUserID != peerCID {
		t.Fatalf("service second page=%+v err=%v", secondPage, err)
	}
	messagePage, err := service.ListPrivateMessageRecords(ctx, admin.PrivateRecordFilter{OwnerUserID: ownerID, PeerUserID: peerBID, Limit: 1})
	if err != nil || !messagePage.HasMore || messagePage.NextCursor == nil || messagePage.Items[0].Content != "[图片]" {
		t.Fatalf("service message page=%+v err=%v", messagePage, err)
	}

	req := admin.ExportRequest{
		IdempotencyKey: fmt.Sprintf("owner-export-%d", stamp), Actor: "integration", Reason: "authorized test",
		ConversationType: "private_owner", OwnerUserID: ownerID, Format: "csv",
	}
	exported, err := service.CreateExport(ctx, req)
	if err != nil || exported.Status != "queued" {
		t.Fatalf("exported=%+v err=%v", exported, err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, `DELETE FROM admin_export_audit_logs WHERE export_id=$1`, exported.ExportID)
		_, _ = pool.Exec(ctx, `DELETE FROM admin_exports WHERE export_id=$1`, exported.ExportID)
	})
	for i := 0; i < 10; i++ {
		status, found, err := store.GetExport(ctx, exported.ExportID)
		if err != nil || !found {
			t.Fatalf("status found=%v err=%v", found, err)
		}
		if status.Status == "completed" {
			break
		}
		processed, err := store.ProcessNextExport(ctx)
		if err != nil || !processed {
			t.Fatalf("processed=%v err=%v status=%s", processed, err, status.Status)
		}
	}
	status, found, err := store.GetExport(ctx, exported.ExportID)
	if err != nil || !found || status.Status != "completed" || status.RowCount != 3 {
		t.Fatalf("final status=%+v found=%v err=%v", status, found, err)
	}
	var content bytes.Buffer
	if err := store.StreamExport(ctx, exported.ExportID, &content); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(content.String(), "photo-caption-must-not-leak") || !strings.Contains(content.String(), "[图片]") {
		t.Fatalf("owner export media redaction failed: %q", content.String())
	}
	rows, err := csv.NewReader(strings.NewReader(content.String())).ReadAll()
	if err != nil || len(rows) != 4 {
		t.Fatalf("csv rows=%v err=%v", rows, err)
	}
	if rows[0][0] != "owner_user_id" || rows[0][1] != "peer_user_id" || rows[0][2] != "conversation_id" {
		t.Fatalf("csv header=%v", rows[0])
	}
	if rows[1][1] != fmt.Sprint(peerBID) || rows[2][1] != fmt.Sprint(peerBID) || rows[3][1] != fmt.Sprint(peerCID) {
		t.Fatalf("csv order=%v", rows)
	}
	repeated, err := service.CreateExport(ctx, req)
	if err != nil || repeated.ExportID != exported.ExportID || repeated.Status != "completed" {
		t.Fatalf("repeated=%+v err=%v", repeated, err)
	}

	reclaimReq := req
	reclaimReq.IdempotencyKey += "-reclaim"
	reclaimed, err := service.CreateExport(ctx, reclaimReq)
	if err != nil || reclaimed.Status != "queued" {
		t.Fatalf("reclaim export=%+v err=%v", reclaimed, err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, `DELETE FROM admin_export_audit_logs WHERE export_id=$1`, reclaimed.ExportID)
		_, _ = pool.Exec(ctx, `DELETE FROM admin_exports WHERE export_id=$1`, reclaimed.ExportID)
	})
	if _, err := pool.Exec(ctx, `
UPDATE admin_exports
SET status='running',started_at=now(),updated_at=now(),lease_expires_at=now()+interval '1 hour'
WHERE export_id=$1`, reclaimed.ExportID); err != nil {
		t.Fatal(err)
	}
	processed, err := store.ProcessNextExport(ctx)
	if err != nil || processed {
		t.Fatalf("active lease processed=%v err=%v", processed, err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO admin_export_chunks(export_id,chunk_no,content,row_count) VALUES($1,0,'stale',0)`, reclaimed.ExportID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE admin_exports SET lease_expires_at=now()-interval '1 minute' WHERE export_id=$1`, reclaimed.ExportID); err != nil {
		t.Fatal(err)
	}
	processed, err = store.ProcessNextExport(ctx)
	if err != nil || !processed {
		t.Fatalf("expired lease processed=%v err=%v", processed, err)
	}
	status, found, err = store.GetExport(ctx, reclaimed.ExportID)
	if err != nil || !found || status.Status != "completed" || status.RowCount != 3 {
		t.Fatalf("reclaimed status=%+v found=%v err=%v", status, found, err)
	}
	content.Reset()
	if err := store.StreamExport(ctx, reclaimed.ExportID, &content); err != nil || strings.Contains(content.String(), "stale") {
		t.Fatalf("reclaimed stream err=%v content=%q", err, content.String())
	}
}
