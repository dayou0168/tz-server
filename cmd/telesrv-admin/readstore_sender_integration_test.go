package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	pgstore "telesrv/internal/store/postgres"
)

func TestAdminReadStoreSenderProfilesWithRetainedMessages(t *testing.T) {
	dsn := os.Getenv("TELESRV_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("set TELESRV_TEST_POSTGRES_DSN to run admin read store integration test")
	}
	config, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.ToLower(config.ConnConfig.Database), "test") {
		t.Fatalf("test database required, got %q", config.ConnConfig.Database)
	}
	if err := pgstore.Migrate(dsn); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.NewWithConfig(context.Background(), config)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	ctx := context.Background()
	stamp := time.Now().UnixNano()
	suffix := fmt.Sprint(stamp % 1_000_000_000)
	var ownerID, peerID int64
	if err := pool.QueryRow(ctx, `INSERT INTO users(access_hash,phone,first_name,last_name,username) VALUES($1,$2,'发送','用户',$3) RETURNING id`, stamp, "881"+suffix, "sender"+suffix).Scan(&ownerID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO users(access_hash,phone,first_name,last_name,username) VALUES($1,$2,'对端','用户',$3) RETURNING id`, stamp+1, "882"+suffix, "peer"+suffix).Scan(&peerID); err != nil {
		t.Fatal(err)
	}
	channelID := int64(40_000_000_000 + stamp%1_000_000_000)
	if _, err := pool.Exec(ctx, `INSERT INTO channels(id,access_hash,creator_user_id,title,megagroup,date) VALUES($1,$2,$3,'Sender Join Group',true,$4)`, channelID, stamp+2, ownerID, 100); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, `DELETE FROM message_boxes WHERE owner_user_id=$1`, ownerID)
		_, _ = pool.Exec(ctx, `DELETE FROM private_messages WHERE sender_user_id=$1 OR recipient_user_id=$1`, ownerID)
		_, _ = pool.Exec(ctx, `DELETE FROM channel_messages WHERE channel_id=$1`, channelID)
		_, _ = pool.Exec(ctx, `DELETE FROM channels WHERE id=$1`, channelID)
		_, _ = pool.Exec(ctx, `DELETE FROM users WHERE id=ANY($1)`, []int64{ownerID, peerID})
	})
	var privateID int64
	if err := pool.QueryRow(ctx, `INSERT INTO private_messages(sender_user_id,recipient_user_id,message_date,body) VALUES($1,$2,100,'retained') RETURNING id`, ownerID, peerID).Scan(&privateID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
INSERT INTO message_boxes(owner_user_id,box_id,private_message_id,message_sender_id,peer_type,peer_id,from_user_id,message_date,outgoing,body,pts,deleted)
VALUES($1,701,$3,$1,'user',$2,$1,100,true,'retained',1,true)`, ownerID, peerID, privateID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
INSERT INTO channel_messages(channel_id,id,sender_user_id,from_peer_type,from_peer_id,message_date,body,pts,deleted)
VALUES($1,801,$2,'user',$2,101,'active',1,false),($1,802,$2,'user',$2,102,'retained',2,true)`, channelID, ownerID); err != nil {
		t.Fatal(err)
	}

	read := newReadStore(pool)
	privateRows, err := read.ListMessages(ctx, ownerID, peerID, 0, 0, 10)
	if err != nil || len(privateRows) != 1 || !privateRows[0].Deleted || privateRows[0].Sender.ID != ownerID || privateRows[0].Sender.DisplayName != "发送 用户" || privateRows[0].Sender.Username != "sender"+suffix {
		t.Fatalf("private rows=%+v err=%v", privateRows, err)
	}
	groupRows, err := read.ListGroupMessages(ctx, channelID, 0, 0, 10)
	if err != nil || len(groupRows) != 1 || groupRows[0].Sender.ID != ownerID || groupRows[0].Sender.DisplayName != "发送 用户" || groupRows[0].Sender.Username != "sender"+suffix {
		t.Fatalf("group rows=%+v err=%v", groupRows, err)
	}
	retained, err := read.GroupMessageDetail(ctx, channelID, 802)
	if err != nil || !retained.Message.Deleted || retained.Message.Sender.ID != ownerID || retained.Message.Sender.DisplayName != "发送 用户" {
		t.Fatalf("retained detail=%+v err=%v", retained, err)
	}
	raw, err := json.Marshal(groupRows[0])
	if err != nil || !strings.Contains(string(raw), `"sender":{"id":`) || !strings.Contains(string(raw), `"display_name":"发送 用户"`) {
		t.Fatalf("group sender json=%s err=%v", raw, err)
	}
}

func TestAdminReadStoreListsAccountsBeforeFirstLogin(t *testing.T) {
	dsn := os.Getenv("TELESRV_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("set TELESRV_TEST_POSTGRES_DSN to run admin read store integration test")
	}
	config, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.ToLower(config.ConnConfig.Database), "test") {
		t.Fatalf("test database required, got %q", config.ConnConfig.Database)
	}
	if err := pgstore.Migrate(dsn); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.NewWithConfig(context.Background(), config)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	ctx := context.Background()
	stamp := time.Now().UnixNano()
	phone := fmt.Sprintf("889%d", stamp%1_000_000_000)
	var userID int64
	if err := pool.QueryRow(ctx, `INSERT INTO users(access_hash,phone,first_name) VALUES($1,$2,'Prelogin') RETURNING id`, stamp, phone).Scan(&userID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, `DELETE FROM users WHERE id=$1`, userID)
	})

	rows, _, err := newReadStore(pool).ListAccounts(ctx, 0, 0, accountListMaxLimit)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if row.ID == userID {
			if row.DeviceCount != 0 || !row.LastActiveAt.IsZero() {
				t.Fatalf("pre-login account = %+v, want zero devices and zero activity", row)
			}
			return
		}
	}
	t.Fatalf("pre-login account %d missing from account list", userID)
}
