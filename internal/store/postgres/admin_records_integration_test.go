package postgres

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"testing"
	"time"

	"telesrv/internal/admin"
)

func TestAdminRecordsExportAndPhysicalPurge(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	stamp := time.Now().UnixNano()
	var userA, userB int64
	if err := pool.QueryRow(ctx, `INSERT INTO users(access_hash,phone,first_name) VALUES ($1,$2,'A') RETURNING id`, stamp, fmt.Sprintf("991%d", stamp)).Scan(&userA); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO users(access_hash,phone,first_name) VALUES ($1,$2,'B') RETURNING id`, stamp+1, fmt.Sprintf("992%d", stamp)).Scan(&userB); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(ctx, `DELETE FROM users WHERE id=ANY($1)`, []int64{userA, userB}) })

	documentID := stamp%1_000_000_000 + 20_000_000_000
	media := fmt.Sprintf(`{"kind":"document","document":{"id":%d,"access_hash":1,"mime_type":"application/pdf","attributes":[{"kind":"filename","file_name":"report.pdf"}]}}`, documentID)
	objectHash := sha256.Sum256([]byte(fmt.Sprintf("blob-%d", stamp)))
	objectKey := hex.EncodeToString(objectHash[:])
	if _, err := pool.Exec(ctx, `INSERT INTO documents(id,access_hash,mime_type) VALUES($1,1,'application/pdf')`, documentID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO file_blobs(location_key,backend,object_key,size) VALUES($1,'localfs',$2,10)`, fmt.Sprintf("doc:%d", documentID), objectKey); err != nil {
		t.Fatal(err)
	}
	var privateID int64
	if err := pool.QueryRow(ctx, `INSERT INTO private_messages(sender_user_id,recipient_user_id,message_date,body,media) VALUES ($1,$2,$3,'caption',$4::jsonb) RETURNING id`, userA, userB, int(time.Now().Unix()), media).Scan(&privateID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO message_boxes(owner_user_id,box_id,private_message_id,message_sender_id,peer_type,peer_id,from_user_id,message_date,outgoing,body,media,pts) VALUES ($1,41,$3,$1,'user',$2,$1,$4,true,'caption',$5::jsonb,1),($2,51,$3,$1,'user',$1,$1,$4,false,'caption',$5::jsonb,1)`, userA, userB, privateID, int(time.Now().Unix()), media); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO message_box_media(owner_user_id,box_id,peer_id,category,message_date) VALUES ($1,41,$2,4,$3),($2,51,$1,4,$3)`, userA, userB, int(time.Now().Unix())); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO private_message_reactions(message_sender_id,private_message_id,user_id,reaction_type,reaction_value,reaction_date) VALUES ($1,$2,$3,'emoji','x',1)`, userA, privateID, userB); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO user_update_events(user_id,pts,date,event_type,message_box_id,peer_type,peer_id) VALUES ($1,1,1,'new_message',41,'user',$2)`, userA, userB); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO dispatch_outbox(target_user_id,pts,event_type) VALUES ($1,1,'new_message')`, userA); err != nil {
		t.Fatal(err)
	}

	store := NewAdminStore(pool)
	exportReq := admin.ExportRequest{IdempotencyKey: fmt.Sprintf("export-%d", stamp), Actor: "integration", Reason: "test", ConversationType: "private", OwnerUserID: userA, PeerUserID: userB, Format: "csv"}
	exported, err := store.CreateExport(ctx, exportReq)
	if err != nil {
		t.Fatal(err)
	}
	content, status, found, err := store.DownloadExport(ctx, exported.ExportID)
	if err != nil || !found || status.Status != "completed" {
		t.Fatalf("download found=%v status=%s err=%v", found, status.Status, err)
	}
	text := string(content)
	if !strings.Contains(text, "[report.pdf]") || strings.Contains(text, "caption") {
		t.Fatalf("media export did not redact caption or filename placeholder missing: %q", text)
	}
	repeated, err := store.CreateExport(ctx, exportReq)
	if err != nil || repeated.ExportID != exported.ExportID {
		t.Fatalf("repeated=%+v err=%v", repeated, err)
	}
	changed := exportReq
	changed.Reason = "changed"
	if _, err := store.CreateExport(ctx, changed); err == nil || !strings.Contains(err.Error(), "IDEMPOTENCY_CONFLICT") {
		t.Fatalf("changed export err=%v", err)
	}
	var exportAuditCount int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM admin_export_audit_logs WHERE export_id=$1`, exported.ExportID).Scan(&exportAuditCount); err != nil || exportAuditCount != 1 {
		t.Fatalf("export_audit_count=%d err=%v", exportAuditCount, err)
	}

	preview, err := store.PreviewPrivatePurge(ctx, userA, userB)
	if err != nil || preview.MessageRows != 1 || preview.ReactionRows != 1 || preview.UpdateRows == 0 || preview.DispatchRows == 0 {
		t.Fatalf("preview=%+v err=%v", preview, err)
	}
	blobs := &testBlobPurger{}
	svc := admin.NewService(admin.Dependencies{Commands: store, Records: store, BlobPurger: blobs})
	purgeReq := admin.PurgePrivateHistoryRequest{CommandMeta: admin.CommandMeta{CommandID: fmt.Sprintf("purge-%d", stamp), Actor: "integration", Reason: "approved test", DryRun: false}, OwnerUserID: userA, PeerUserID: userB, ConfirmText: "PURGE PRIVATE HISTORY"}
	deleted, err := svc.PurgePrivateHistory(ctx, purgeReq)
	if err != nil || deleted.Status != "completed" {
		t.Fatalf("deleted=%+v err=%v", deleted, err)
	}
	if len(blobs.keys) != 1 || blobs.keys[0] != objectKey {
		t.Fatalf("purged blob keys=%v", blobs.keys)
	}
	var documentRows, blobRows, queueCompleted int
	if err := pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM documents WHERE id=$1),(SELECT count(*) FROM file_blobs WHERE object_key=$2),(SELECT count(*) FROM admin_blob_purge_queue WHERE object_key=$2 AND status='completed')`, documentID, objectKey).Scan(&documentRows, &blobRows, &queueCompleted); err != nil {
		t.Fatal(err)
	}
	if documentRows != 0 || blobRows != 0 || queueCompleted != 1 {
		t.Fatalf("document=%d blob=%d queue=%d", documentRows, blobRows, queueCompleted)
	}
	replayed, err := svc.PurgePrivateHistory(ctx, purgeReq)
	if err != nil || !replayed.AlreadyExecuted {
		t.Fatalf("replayed=%+v err=%v", replayed, err)
	}
	var auditCount int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM admin_audit_logs WHERE command_id=$1`, purgeReq.CommandID).Scan(&auditCount); err != nil || auditCount != 1 {
		t.Fatalf("audit_count=%d err=%v", auditCount, err)
	}
	empty, err := store.PurgePrivateHistory(ctx, userA, userB)
	if err != nil || empty.MessageRows != 0 || empty.UpdateRows != 0 {
		t.Fatalf("idempotent purge=%+v err=%v", empty, err)
	}
}

type testBlobPurger struct{ keys []string }

func (p *testBlobPurger) DeleteBlobObject(_ context.Context, _ string, key string) error {
	p.keys = append(p.keys, key)
	return nil
}

func TestAdminRecordsChannelPhysicalPurge(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	stamp := time.Now().UnixNano()
	var userID int64
	if err := pool.QueryRow(ctx, `INSERT INTO users(access_hash,phone,first_name) VALUES ($1,$2,'C') RETURNING id`, stamp, fmt.Sprintf("993%d", stamp)).Scan(&userID); err != nil {
		t.Fatal(err)
	}
	channelID := stamp%1_000_000_000 + 9_000_000_000
	photoID := stamp%1_000_000_000 + 30_000_000_000
	photoHash := sha256.Sum256([]byte(fmt.Sprintf("photo-%d", stamp)))
	photoKey := hex.EncodeToString(photoHash[:])
	if _, err := pool.Exec(ctx, `INSERT INTO channels(id,access_hash,creator_user_id,title,megagroup,date,top_message_id,pinned_message_id) VALUES ($1,$2,$3,'purge-test',true,$4,7,7)`, channelID, stamp, userID, int(time.Now().Unix())); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO photos(id,access_hash) VALUES($1,1)`, photoID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO file_blobs(location_key,backend,object_key,size) VALUES($1,'localfs',$2,10)`, fmt.Sprintf("photo:%d:x", photoID), photoKey); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, `DELETE FROM channels WHERE id=$1`, channelID)
		_, _ = pool.Exec(ctx, `DELETE FROM users WHERE id=$1`, userID)
	})
	if _, err := pool.Exec(ctx, `INSERT INTO channel_messages(channel_id,id,sender_user_id,from_peer_id,message_date,body,media,pts) VALUES ($1,7,$2,$2,$3,'retained',$4::jsonb,1)`, channelID, userID, int(time.Now().Unix()), fmt.Sprintf(`{"kind":"photo","photo":{"id":%d,"access_hash":1}}`, photoID)); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO channel_message_reactions(channel_id,message_id,reacted_user_id,sender_user_id,reaction_type,reaction_value,reaction_date) VALUES ($1,7,$2,$2,'emoji','x',1)`, channelID, userID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO channel_message_paid_reactions(channel_id,message_id,reactor_user_id,stars) VALUES ($1,7,$2,10)`, channelID, userID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO channel_admin_log_events(channel_id,id,actor_user_id,event_date,event_type,message) VALUES ($1,1,$2,1,'send_message','{"id":7,"body":"retained"}'::jsonb)`, channelID, userID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO channel_message_media(channel_id,id,category,message_date) VALUES ($1,7,1,1)`, channelID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO channel_message_viewers(channel_id,message_id,viewer_user_id) VALUES ($1,7,$2)`, channelID, userID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO channel_update_events(channel_id,pts,date,event_type,message_id) VALUES ($1,1,1,'new_channel_message',7)`, channelID); err != nil {
		t.Fatal(err)
	}
	store := NewAdminStore(pool)
	preview, err := store.PreviewChannelPurge(ctx, channelID)
	if err != nil || preview.MessageRows != 1 || preview.ReactionRows != 2 || preview.AuditLogRows != 1 {
		t.Fatalf("preview=%+v err=%v", preview, err)
	}
	deleted, err := store.PurgeChannelHistory(ctx, channelID)
	if err != nil || deleted.MessageRows != 1 || len(deleted.BlobPurges) != 1 || deleted.BlobPurges[0].ObjectKey != photoKey {
		t.Fatalf("deleted=%+v err=%v", deleted, err)
	}
	var messages, top, pinned int
	if err := pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM channel_messages WHERE channel_id=$1),top_message_id,pinned_message_id FROM channels WHERE id=$1`, channelID).Scan(&messages, &top, &pinned); err != nil {
		t.Fatal(err)
	}
	if messages != 0 || top != 0 || pinned != 0 {
		t.Fatalf("messages=%d top=%d pinned=%d", messages, top, pinned)
	}
	var paid, audit int
	if err := pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM channel_message_paid_reactions WHERE channel_id=$1),(SELECT count(*) FROM channel_admin_log_events WHERE channel_id=$1 AND message<>'{}'::jsonb)`, channelID).Scan(&paid, &audit); err != nil {
		t.Fatal(err)
	}
	if paid != 0 || audit != 0 {
		t.Fatalf("paid=%d audit=%d", paid, audit)
	}
	var photoRows, blobRows int
	if err := pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM photos WHERE id=$1),(SELECT count(*) FROM file_blobs WHERE object_key=$2)`, photoID, photoKey).Scan(&photoRows, &blobRows); err != nil {
		t.Fatal(err)
	}
	if photoRows != 0 || blobRows != 0 {
		t.Fatalf("photo=%d blob=%d", photoRows, blobRows)
	}
}
