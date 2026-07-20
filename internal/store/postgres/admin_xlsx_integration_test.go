package postgres

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"telesrv/internal/admin"
)

func TestAdminXLSXExportsUseReadableProfilesAndStreamedChunks(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	stamp := time.Now().UnixNano()
	usernameSuffix := fmt.Sprint(stamp % 1_000_000_000)
	var ownerID, peerID int64
	if err := pool.QueryRow(ctx, `
INSERT INTO users(access_hash,phone,first_name,last_name,username)
VALUES($1,$2,'张','三',$3) RETURNING id`, stamp, "861"+usernameSuffix, "owner"+usernameSuffix).Scan(&ownerID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `
INSERT INTO users(access_hash,phone,first_name,last_name,username)
VALUES($1,$2,'李','四',$3) RETURNING id`, stamp+1, "862"+usernameSuffix, "peer"+usernameSuffix).Scan(&peerID); err != nil {
		t.Fatal(err)
	}
	channelID := int64(30_000_000_000 + stamp%1_000_000_000)
	if _, err := pool.Exec(ctx, `
INSERT INTO channels(id,access_hash,creator_user_id,title,username,megagroup,date)
VALUES($1,$2,$3,'测试群聊',$4,true,$5)`, channelID, stamp+2, ownerID, "group"+usernameSuffix, 1_800_000_000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, `DELETE FROM message_boxes WHERE owner_user_id=$1`, ownerID)
		_, _ = pool.Exec(ctx, `DELETE FROM private_messages WHERE sender_user_id=$1 OR recipient_user_id=$1`, ownerID)
		_, _ = pool.Exec(ctx, `DELETE FROM channel_messages WHERE channel_id=$1`, channelID)
		_, _ = pool.Exec(ctx, `DELETE FROM channels WHERE id=$1`, channelID)
		_, _ = pool.Exec(ctx, `DELETE FROM users WHERE id=ANY($1)`, []int64{ownerID, peerID})
	})

	sent1, sent2 := int64(1_800_000_000), int64(1_800_000_100)
	var privateID1, privateID2 int64
	if err := pool.QueryRow(ctx, `INSERT INTO private_messages(sender_user_id,recipient_user_id,message_date,body) VALUES($1,$2,$3,$4) RETURNING id`, ownerID, peerID, sent1, `=HYPERLINK("https://invalid")`).Scan(&privateID1); err != nil {
		t.Fatal(err)
	}
	photo := `{"kind":"photo","photo":{"id":1,"access_hash":1}}`
	if err := pool.QueryRow(ctx, `INSERT INTO private_messages(sender_user_id,recipient_user_id,message_date,body,media) VALUES($1,$2,$3,'private-caption',$4::jsonb) RETURNING id`, peerID, ownerID, sent2, photo).Scan(&privateID2); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
INSERT INTO message_boxes(owner_user_id,box_id,private_message_id,message_sender_id,peer_type,peer_id,from_user_id,message_date,outgoing,body,media,pts,deleted)
VALUES
($1,301,$3,$1,'user',$2,$1,$5,true,$6,'{}'::jsonb,1,false),
($1,302,$4,$2,'user',$2,$2,$7,false,'private-caption',$8::jsonb,2,true)`,
		ownerID, peerID, privateID1, privateID2, sent1, `=HYPERLINK("https://invalid")`, sent2, photo); err != nil {
		t.Fatal(err)
	}
	gif := `{"kind":"document","document":{"id":2,"access_hash":1,"mime_type":"video/mp4","attributes":[{"kind":"animated"}]}}`
	if _, err := pool.Exec(ctx, `
INSERT INTO channel_messages(channel_id,id,sender_user_id,from_peer_type,from_peer_id,message_date,body,media,pts,deleted)
VALUES($1,401,$2,'user',$2,$3,'channel-caption',$4::jsonb,1,true)`, channelID, ownerID, sent2, gif); err != nil {
		t.Fatal(err)
	}

	store := NewAdminStore(pool)
	service := admin.NewService(admin.Dependencies{Accounts: NewUserStore(pool), Records: store})
	requests := []admin.ExportRequest{
		{IdempotencyKey: "xlsx-owner-" + usernameSuffix, Actor: "integration", Reason: "readability", ConversationType: "private_owner", OwnerUserID: ownerID},
		{IdempotencyKey: "xlsx-private-" + usernameSuffix, Actor: "integration", Reason: "readability", ConversationType: "private", OwnerUserID: ownerID, PeerUserID: peerID, Format: "xlsx"},
		{IdempotencyKey: "xlsx-channel-" + usernameSuffix, Actor: "integration", Reason: "readability", ConversationType: "channel", ChannelID: channelID, Format: "xlsx"},
	}
	exports := make([]admin.ExportResult, 0, len(requests))
	for _, request := range requests {
		exported, err := service.CreateExport(ctx, request)
		if err != nil || exported.Status != "queued" || exported.Format != "xlsx" {
			t.Fatalf("create export request=%+v result=%+v err=%v", request, exported, err)
		}
		exports = append(exports, exported)
		exportID := exported.ExportID
		t.Cleanup(func() {
			_, _ = pool.Exec(ctx, `DELETE FROM admin_export_audit_logs WHERE export_id=$1`, exportID)
			_, _ = pool.Exec(ctx, `DELETE FROM admin_exports WHERE export_id=$1`, exportID)
		})
	}

	for attempt := 0; attempt < 20; attempt++ {
		allCompleted := true
		for _, exported := range exports {
			status, found, err := store.GetExport(ctx, exported.ExportID)
			if err != nil || !found {
				t.Fatalf("lookup export=%s found=%v err=%v", exported.ExportID, found, err)
			}
			allCompleted = allCompleted && status.Status == "completed"
		}
		if allCompleted {
			break
		}
		processed, err := store.ProcessNextExport(ctx)
		if err != nil || !processed {
			t.Fatalf("process export attempt=%d processed=%v err=%v", attempt, processed, err)
		}
	}

	for index, exported := range exports {
		status, found, err := store.GetExport(ctx, exported.ExportID)
		if err != nil || !found || status.Status != "completed" || status.Format != "xlsx" {
			t.Fatalf("completed export=%+v found=%v err=%v", status, found, err)
		}
		var chunkCount int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM admin_export_chunks WHERE export_id=$1`, exported.ExportID).Scan(&chunkCount); err != nil || chunkCount == 0 {
			t.Fatalf("export=%s chunks=%d err=%v", exported.ExportID, chunkCount, err)
		}
		var content bytes.Buffer
		if err := store.StreamExport(ctx, exported.ExportID, &content); err != nil {
			t.Fatal(err)
		}
		parts := readXLSXArchive(t, content.Bytes())
		if !strings.Contains(parts["xl/workbook.xml"], `name="会话汇总"`) || !strings.Contains(parts["xl/workbook.xml"], `name="聊天记录"`) {
			t.Fatalf("export=%s workbook=%s", exported.ExportID, parts["xl/workbook.xml"])
		}
		summary := parts["xl/worksheets/sheet1.xml"]
		messages := parts["xl/worksheets/sheet2.xml"]
		if !strings.Contains(summary, "最后消息时间") || !strings.Contains(messages, "发送人显示名称") || !strings.Contains(messages, "消息ID") || strings.Contains(messages, "<f>") {
			t.Fatalf("export=%s summary=%s messages=%s", exported.ExportID, summary, messages)
		}
		if !strings.Contains(messages, formatExportTime(sent2)) {
			t.Fatalf("export=%s missing Shanghai time %s", exported.ExportID, formatExportTime(sent2))
		}
		switch index {
		case 0, 1:
			if !strings.Contains(summary, "张 三") || !strings.Contains(summary, "李 四") || !strings.Contains(messages, "owner"+usernameSuffix) || !strings.Contains(messages, "peer"+usernameSuffix) || !strings.Contains(messages, "[图片]") || strings.Contains(messages, "private-caption") {
				t.Fatalf("private export readability/redaction failed: summary=%s messages=%s", summary, messages)
			}
			if strings.Index(messages, ">301<") >= strings.Index(messages, ">302<") {
				t.Fatalf("private messages are not stably ordered: %s", messages)
			}
		case 2:
			if !strings.Contains(summary, "测试群聊") || !strings.Contains(messages, "group"+usernameSuffix) || !strings.Contains(messages, "张 三") || !strings.Contains(messages, "[GIF]") || strings.Contains(messages, "channel-caption") {
				t.Fatalf("channel export readability/redaction failed: summary=%s messages=%s", summary, messages)
			}
		}
	}

	repeated, err := service.CreateExport(ctx, requests[0])
	if err != nil || repeated.ExportID != exports[0].ExportID || repeated.Status != "completed" {
		t.Fatalf("idempotent xlsx repeat=%+v err=%v", repeated, err)
	}
}

func readXLSXArchive(t *testing.T, raw []byte) map[string]string {
	t.Helper()
	reader, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatalf("open xlsx archive: %v", err)
	}
	parts := make(map[string]string, len(reader.File))
	for _, file := range reader.File {
		source, err := file.Open()
		if err != nil {
			t.Fatal(err)
		}
		content, err := io.ReadAll(source)
		_ = source.Close()
		if err != nil {
			t.Fatal(err)
		}
		parts[file.Name] = string(content)
	}
	return parts
}
