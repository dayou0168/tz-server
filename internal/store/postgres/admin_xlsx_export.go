package postgres

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"telesrv/internal/admin"
)

const xlsxExportPageSize = 1000

var exportShanghaiLocation = time.FixedZone("Asia/Shanghai", 8*60*60)

type exportUserProfile struct {
	ID          int64
	DisplayName string
	Username    string
	Phone       string
}

type exportChannelProfile struct {
	ID       int64
	Title    string
	Username string
}

var exportSummaryColumns = []xlsxColumn{
	{Header: "会话类型", Width: 12},
	{Header: "账号显示名称", Width: 22},
	{Header: "账号用户名", Width: 18},
	{Header: "账号手机号", Width: 18},
	{Header: "账号内部ID", Width: 18},
	{Header: "对端/群聊显示名称", Width: 26},
	{Header: "对端/群聊用户名", Width: 20},
	{Header: "对端手机号", Width: 18},
	{Header: "对端/群聊内部ID", Width: 20},
	{Header: "消息数", Width: 12},
	{Header: "最后消息时间", Width: 21},
}

var exportMessageColumns = []xlsxColumn{
	{Header: "会话", Width: 28},
	{Header: "对端/群聊显示名称", Width: 26},
	{Header: "对端/群聊用户名", Width: 20},
	{Header: "对端/群聊手机号", Width: 18},
	{Header: "对端/群聊内部ID", Width: 20},
	{Header: "发送人显示名称", Width: 22},
	{Header: "发送人用户名", Width: 18},
	{Header: "发送人手机号", Width: 18},
	{Header: "发送人内部ID", Width: 18},
	{Header: "发送时间", Width: 21},
	{Header: "消息内容", Width: 60},
	{Header: "消息ID", Width: 18},
}

func (s *AdminStore) buildExportXLSX(ctx context.Context, job adminExportJob) (string, int, error) {
	workbook := newXLSXWorkbook(excelWorksheetMaxRows - 1)
	defer workbook.Close()
	summary, err := workbook.newTable("会话汇总", exportSummaryColumns)
	if err != nil {
		return "", 0, err
	}
	messages, err := workbook.newTable("聊天记录", exportMessageColumns)
	if err != nil {
		return "", 0, err
	}
	var rowCount int
	switch job.ConversationType {
	case "private_owner":
		if err := s.writePrivateOwnerSummary(ctx, job, summary); err != nil {
			return "", 0, err
		}
		rowCount, err = s.writePrivateOwnerMessages(ctx, job, messages)
	case "private":
		if err := s.writePrivateSummary(ctx, job, summary); err != nil {
			return "", 0, err
		}
		rowCount, err = s.writePrivateMessages(ctx, job, messages)
	case "channel":
		if err := s.writeChannelSummary(ctx, job, summary); err != nil {
			return "", 0, err
		}
		rowCount, err = s.writeChannelMessages(ctx, job, messages)
	default:
		err = fmt.Errorf("unsupported XLSX conversation type")
	}
	if err != nil {
		return "", 0, err
	}
	path, err := workbook.WriteTempFile()
	if err != nil {
		return "", 0, err
	}
	return path, rowCount, nil
}

func (s *AdminStore) userExportProfile(ctx context.Context, userID int64) (exportUserProfile, error) {
	profile := exportUserProfile{ID: userID}
	var firstName, lastName string
	err := s.db.QueryRow(ctx, `
SELECT COALESCE(first_name,''),COALESCE(last_name,''),COALESCE(username,''),COALESCE(phone,'')
FROM users WHERE id=$1`, userID).Scan(&firstName, &lastName, &profile.Username, &profile.Phone)
	if errors.Is(err, pgx.ErrNoRows) {
		// Retained message rows may outlive an account row. Preserve the ID and
		// leave optional presentation fields empty rather than failing export.
		return profile, nil
	}
	if err != nil {
		return profile, err
	}
	profile.DisplayName = readableUserDisplayName(firstName, lastName, profile.Username)
	return profile, nil
}

func (s *AdminStore) channelExportProfile(ctx context.Context, channelID int64) (exportChannelProfile, error) {
	profile := exportChannelProfile{ID: channelID}
	err := s.db.QueryRow(ctx, `SELECT COALESCE(title,''),COALESCE(username,'') FROM channels WHERE id=$1`, channelID).Scan(&profile.Title, &profile.Username)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return profile, err
	}
	return profile, nil
}

func readableUserDisplayName(firstName, lastName, username string) string {
	return admin.NewUserSummary(0, firstName, lastName, username).DisplayName
}

func formatExportTime(unix int64) string {
	if unix <= 0 {
		return ""
	}
	return time.Unix(unix, 0).In(exportShanghaiLocation).Format("2006-01-02 15:04:05")
}

func privateConversationLabel(peer exportUserProfile) string {
	if peer.DisplayName != "" {
		return "私聊 · " + peer.DisplayName
	}
	return "私聊"
}

func channelConversationLabel(channel exportChannelProfile) string {
	if channel.Title != "" {
		return "群聊 · " + channel.Title
	}
	return "群聊"
}

func summaryRow(kind string, owner exportUserProfile, name, username, phone string, targetID, count, lastUnix int64) []string {
	return []string{
		kind, owner.DisplayName, owner.Username, owner.Phone, idText(owner.ID),
		name, username, phone, idText(targetID), strconv.FormatInt(count, 10), formatExportTime(lastUnix),
	}
}

func messageRow(label, name, username, phone string, targetID int64, sender exportUserProfile, sentUnix int64, content string, messageID int64) []string {
	return []string{
		label, name, username, phone, idText(targetID), sender.DisplayName, sender.Username,
		sender.Phone, idText(sender.ID), formatExportTime(sentUnix), content, strconv.FormatInt(messageID, 10),
	}
}

func idText(value int64) string {
	if value == 0 {
		return ""
	}
	return strconv.FormatInt(value, 10)
}

func (s *AdminStore) writePrivateOwnerSummary(ctx context.Context, job adminExportJob, table *xlsxTableWriter) error {
	owner, err := s.userExportProfile(ctx, job.OwnerUserID)
	if err != nil {
		return err
	}
	var afterPeer int64
	for {
		rows, err := s.db.Query(ctx, `
SELECT b.peer_id,COALESCE(u.first_name,''),COALESCE(u.last_name,''),COALESCE(u.username,''),COALESCE(u.phone,''),
	COUNT(*),MAX(b.message_date)
FROM message_boxes b
LEFT JOIN users u ON u.id=b.peer_id
WHERE b.owner_user_id=$1 AND b.peer_type='user' AND b.peer_id<>$1 AND b.box_id<=$2
  AND ($3::bigint=0 OR b.message_date >= $3) AND ($4::bigint=0 OR b.message_date <= $4)
  AND b.peer_id>$5
GROUP BY b.peer_id,u.first_name,u.last_name,u.username,u.phone
ORDER BY b.peer_id
LIMIT $6`, job.OwnerUserID, job.SnapshotMessageID, job.FromUnix, job.ToUnix, afterPeer, xlsxExportPageSize)
		if err != nil {
			return err
		}
		pageRows := 0
		for rows.Next() {
			var peer exportUserProfile
			var first, last string
			var count, lastUnix int64
			if err := rows.Scan(&peer.ID, &first, &last, &peer.Username, &peer.Phone, &count, &lastUnix); err != nil {
				rows.Close()
				return err
			}
			peer.DisplayName = readableUserDisplayName(first, last, peer.Username)
			if err := table.Write(summaryRow("私聊", owner, peer.DisplayName, peer.Username, peer.Phone, peer.ID, count, lastUnix)); err != nil {
				rows.Close()
				return err
			}
			afterPeer = peer.ID
			pageRows++
		}
		rowsErr := rows.Err()
		rows.Close()
		if rowsErr != nil {
			return rowsErr
		}
		if err := s.touchExportLease(ctx, job.ExportID); err != nil {
			return err
		}
		if pageRows < xlsxExportPageSize {
			return nil
		}
	}
}

func (s *AdminStore) writePrivateSummary(ctx context.Context, job adminExportJob, table *xlsxTableWriter) error {
	owner, _ := s.userExportProfile(ctx, job.OwnerUserID)
	peer, _ := s.userExportProfile(ctx, job.PeerUserID)
	var count, lastUnix int64
	if err := s.db.QueryRow(ctx, `
SELECT COUNT(*),COALESCE(MAX(message_date),0)
FROM message_boxes
WHERE owner_user_id=$1 AND peer_type='user' AND peer_id=$2 AND box_id<=$3
  AND ($4::bigint=0 OR message_date >= $4) AND ($5::bigint=0 OR message_date <= $5)`,
		job.OwnerUserID, job.PeerUserID, job.SnapshotMessageID, job.FromUnix, job.ToUnix).Scan(&count, &lastUnix); err != nil {
		return err
	}
	return table.Write(summaryRow("私聊", owner, peer.DisplayName, peer.Username, peer.Phone, peer.ID, count, lastUnix))
}

func (s *AdminStore) writeChannelSummary(ctx context.Context, job adminExportJob, table *xlsxTableWriter) error {
	channel, _ := s.channelExportProfile(ctx, job.ChannelID)
	var count, lastUnix int64
	if err := s.db.QueryRow(ctx, `
SELECT COUNT(*),COALESCE(MAX(message_date),0)
FROM channel_messages
WHERE channel_id=$1 AND id<=$2
  AND ($3::bigint=0 OR message_date >= $3) AND ($4::bigint=0 OR message_date <= $4)`,
		job.ChannelID, job.SnapshotMessageID, job.FromUnix, job.ToUnix).Scan(&count, &lastUnix); err != nil {
		return err
	}
	return table.Write(summaryRow("群聊", exportUserProfile{}, channel.Title, channel.Username, "", channel.ID, count, lastUnix))
}

func (s *AdminStore) writePrivateOwnerMessages(ctx context.Context, job adminExportJob, table *xlsxTableWriter) (int, error) {
	var afterPeer, afterDate int64
	var afterID int
	rowCount := 0
	for {
		rows, err := s.db.Query(ctx, `
SELECT b.peer_id,COALESCE(p.first_name,''),COALESCE(p.last_name,''),COALESCE(p.username,''),COALESCE(p.phone,''),
	b.message_sender_id,COALESCE(sender.first_name,''),COALESCE(sender.last_name,''),COALESCE(sender.username,''),COALESCE(sender.phone,''),
	b.message_date,b.box_id,b.body,COALESCE(b.media,'{}'::jsonb)
FROM message_boxes b
LEFT JOIN users p ON p.id=b.peer_id
LEFT JOIN users sender ON sender.id=b.message_sender_id
WHERE b.owner_user_id=$1 AND b.peer_type='user' AND b.peer_id<>$1 AND b.box_id<=$2
  AND ($3::bigint=0 OR b.message_date >= $3) AND ($4::bigint=0 OR b.message_date <= $4)
  AND (b.peer_id,b.message_date,b.box_id)>($5::bigint,$6::bigint,$7::int)
ORDER BY b.peer_id,b.message_date,b.box_id
LIMIT $8`, job.OwnerUserID, job.SnapshotMessageID, job.FromUnix, job.ToUnix,
			afterPeer, afterDate, afterID, xlsxExportPageSize)
		if err != nil {
			return 0, err
		}
		pageRows := 0
		for rows.Next() {
			var peer, sender exportUserProfile
			var peerFirst, peerLast, senderFirst, senderLast, body string
			var sentUnix int64
			var messageID int
			var media []byte
			if err := rows.Scan(&peer.ID, &peerFirst, &peerLast, &peer.Username, &peer.Phone,
				&sender.ID, &senderFirst, &senderLast, &sender.Username, &sender.Phone,
				&sentUnix, &messageID, &body, &media); err != nil {
				rows.Close()
				return 0, err
			}
			peer.DisplayName = readableUserDisplayName(peerFirst, peerLast, peer.Username)
			sender.DisplayName = readableUserDisplayName(senderFirst, senderLast, sender.Username)
			content := body
			if placeholder := exportMediaPlaceholder(media); placeholder != "" {
				content = placeholder
			}
			if err := table.Write(messageRow(privateConversationLabel(peer), peer.DisplayName, peer.Username, peer.Phone, peer.ID, sender, sentUnix, content, int64(messageID))); err != nil {
				rows.Close()
				return 0, err
			}
			afterPeer, afterDate, afterID = peer.ID, sentUnix, messageID
			pageRows++
			rowCount++
		}
		rowsErr := rows.Err()
		rows.Close()
		if rowsErr != nil {
			return 0, rowsErr
		}
		if err := s.touchExportLease(ctx, job.ExportID); err != nil {
			return 0, err
		}
		if pageRows < xlsxExportPageSize {
			return rowCount, nil
		}
	}
}

func (s *AdminStore) writePrivateMessages(ctx context.Context, job adminExportJob, table *xlsxTableWriter) (int, error) {
	peer, _ := s.userExportProfile(ctx, job.PeerUserID)
	var afterDate int64
	var afterID int
	rowCount := 0
	for {
		rows, err := s.db.Query(ctx, `
SELECT b.message_sender_id,COALESCE(sender.first_name,''),COALESCE(sender.last_name,''),COALESCE(sender.username,''),COALESCE(sender.phone,''),
	b.message_date,b.box_id,b.body,COALESCE(b.media,'{}'::jsonb)
FROM message_boxes b
LEFT JOIN users sender ON sender.id=b.message_sender_id
WHERE b.owner_user_id=$1 AND b.peer_type='user' AND b.peer_id=$2 AND b.box_id<=$3
  AND ($4::bigint=0 OR b.message_date >= $4) AND ($5::bigint=0 OR b.message_date <= $5)
  AND (b.message_date,b.box_id)>($6::bigint,$7::int)
ORDER BY b.message_date,b.box_id
LIMIT $8`, job.OwnerUserID, job.PeerUserID, job.SnapshotMessageID, job.FromUnix, job.ToUnix,
			afterDate, afterID, xlsxExportPageSize)
		if err != nil {
			return 0, err
		}
		pageRows := 0
		for rows.Next() {
			var sender exportUserProfile
			var first, last, body string
			var sentUnix int64
			var messageID int
			var media []byte
			if err := rows.Scan(&sender.ID, &first, &last, &sender.Username, &sender.Phone, &sentUnix, &messageID, &body, &media); err != nil {
				rows.Close()
				return 0, err
			}
			sender.DisplayName = readableUserDisplayName(first, last, sender.Username)
			content := body
			if placeholder := exportMediaPlaceholder(media); placeholder != "" {
				content = placeholder
			}
			if err := table.Write(messageRow(privateConversationLabel(peer), peer.DisplayName, peer.Username, peer.Phone, peer.ID, sender, sentUnix, content, int64(messageID))); err != nil {
				rows.Close()
				return 0, err
			}
			afterDate, afterID = sentUnix, messageID
			pageRows++
			rowCount++
		}
		rowsErr := rows.Err()
		rows.Close()
		if rowsErr != nil {
			return 0, rowsErr
		}
		if err := s.touchExportLease(ctx, job.ExportID); err != nil {
			return 0, err
		}
		if pageRows < xlsxExportPageSize {
			return rowCount, nil
		}
	}
}

func (s *AdminStore) writeChannelMessages(ctx context.Context, job adminExportJob, table *xlsxTableWriter) (int, error) {
	channel, _ := s.channelExportProfile(ctx, job.ChannelID)
	var afterDate int64
	var afterID int
	rowCount := 0
	for {
		rows, err := s.db.Query(ctx, `
SELECT m.sender_user_id,COALESCE(sender.first_name,''),COALESCE(sender.last_name,''),COALESCE(sender.username,''),COALESCE(sender.phone,''),
	m.message_date,m.id,m.body,COALESCE(m.media,'{}'::jsonb)
FROM channel_messages m
LEFT JOIN users sender ON sender.id=m.sender_user_id
WHERE m.channel_id=$1 AND m.id<=$2
  AND ($3::bigint=0 OR m.message_date >= $3) AND ($4::bigint=0 OR m.message_date <= $4)
  AND (m.message_date,m.id)>($5::bigint,$6::int)
ORDER BY m.message_date,m.id
LIMIT $7`, job.ChannelID, job.SnapshotMessageID, job.FromUnix, job.ToUnix,
			afterDate, afterID, xlsxExportPageSize)
		if err != nil {
			return 0, err
		}
		pageRows := 0
		for rows.Next() {
			var sender exportUserProfile
			var first, last, body string
			var sentUnix int64
			var messageID int
			var media []byte
			if err := rows.Scan(&sender.ID, &first, &last, &sender.Username, &sender.Phone, &sentUnix, &messageID, &body, &media); err != nil {
				rows.Close()
				return 0, err
			}
			sender.DisplayName = readableUserDisplayName(first, last, sender.Username)
			content := body
			if placeholder := exportMediaPlaceholder(media); placeholder != "" {
				content = placeholder
			}
			if err := table.Write(messageRow(channelConversationLabel(channel), channel.Title, channel.Username, "", channel.ID, sender, sentUnix, content, int64(messageID))); err != nil {
				rows.Close()
				return 0, err
			}
			afterDate, afterID = sentUnix, messageID
			pageRows++
			rowCount++
		}
		rowsErr := rows.Err()
		rows.Close()
		if rowsErr != nil {
			return 0, rowsErr
		}
		if err := s.touchExportLease(ctx, job.ExportID); err != nil {
			return 0, err
		}
		if pageRows < xlsxExportPageSize {
			return rowCount, nil
		}
	}
}
