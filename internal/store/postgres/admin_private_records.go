package postgres

import (
	"context"
	"fmt"
	"strings"
	"time"

	"telesrv/internal/admin"
)

func (s *AdminStore) PrivateOwnerSnapshot(ctx context.Context, ownerUserID int64) (int, error) {
	var snapshot int
	if err := s.db.QueryRow(ctx, `
SELECT COALESCE(MAX(box_id), 0)
FROM message_boxes
WHERE owner_user_id = $1 AND peer_type = 'user'`, ownerUserID).Scan(&snapshot); err != nil {
		return 0, fmt.Errorf("private owner snapshot: %w", err)
	}
	return snapshot, nil
}

func (s *AdminStore) ListPrivateConversations(ctx context.Context, query admin.PrivateConversationStoreQuery) ([]admin.PrivateConversation, bool, error) {
	rows, err := s.db.Query(ctx, `
WITH conversations AS (
	SELECT peer_id, MAX(message_date) AS last_message_date, COUNT(*) AS message_count
	FROM message_boxes
	WHERE owner_user_id = $1
	  AND peer_type = 'user'
	  AND peer_id <> $1
	  AND box_id <= $2
	  AND ($3::bigint = 0 OR message_date >= $3)
	  AND ($4::bigint = 0 OR message_date <= $4)
	GROUP BY peer_id
)
SELECT c.peer_id, COALESCE(u.username,''), COALESCE(u.first_name,''), COALESCE(u.last_name,''),
	c.last_message_date, c.message_count
FROM conversations c
LEFT JOIN users u ON u.id = c.peer_id
WHERE ($5::bigint = 0 OR (c.last_message_date, c.peer_id) < ($5::bigint, $6::bigint))
ORDER BY c.last_message_date DESC, c.peer_id DESC
LIMIT $7`, query.OwnerUserID, query.SnapshotBoxID, query.FromUnix, query.ToUnix,
		query.BeforeDate, query.BeforePeerID, query.Limit+1)
	if err != nil {
		return nil, false, fmt.Errorf("list private conversations: %w", err)
	}
	defer rows.Close()
	items := make([]admin.PrivateConversation, 0, query.Limit)
	for rows.Next() {
		var item admin.PrivateConversation
		var username, firstName, lastName string
		var lastMessageUnix int64
		if err := rows.Scan(&item.PeerUserID, &username, &firstName, &lastName, &lastMessageUnix, &item.MessageCount); err != nil {
			return nil, false, err
		}
		if len(items) == query.Limit {
			return items, true, nil
		}
		item.Peer = admin.PrivatePeerProfile{
			ID: item.PeerUserID, Username: username, FirstName: firstName,
			LastName: lastName, DisplayName: privatePeerDisplayName(item.PeerUserID, username, firstName, lastName),
		}
		item.LastMessageAt = time.Unix(lastMessageUnix, 0).UTC()
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, false, err
	}
	return items, false, nil
}

func (s *AdminStore) PrivateConversationExists(ctx context.Context, ownerUserID, peerUserID int64) (bool, error) {
	var exists bool
	if err := s.db.QueryRow(ctx, `
SELECT EXISTS (
	SELECT 1 FROM message_boxes
	WHERE owner_user_id = $1 AND peer_type = 'user' AND peer_id = $2
)`, ownerUserID, peerUserID).Scan(&exists); err != nil {
		return false, fmt.Errorf("private conversation exists: %w", err)
	}
	return exists, nil
}

func (s *AdminStore) ListPrivateMessageRecords(ctx context.Context, query admin.PrivateMessageStoreQuery) ([]admin.PrivateMessageRecord, bool, error) {
	rows, err := s.db.Query(ctx, `
SELECT b.owner_user_id, b.peer_id, b.box_id, b.message_sender_id, b.message_date,
	b.outgoing, b.deleted, b.body, COALESCE(b.media, '{}'::jsonb),
	COALESCE(sender.first_name,''),COALESCE(sender.last_name,''),COALESCE(sender.username,'')
FROM message_boxes b
LEFT JOIN users sender ON sender.id=b.message_sender_id
WHERE b.owner_user_id = $1
  AND b.peer_type = 'user'
  AND b.peer_id = $2
  AND b.box_id <= $3
  AND ($4::bigint = 0 OR b.message_date >= $4)
  AND ($5::bigint = 0 OR b.message_date <= $5)
  AND ($6::bigint = 0 OR (b.message_date, b.box_id) < ($6::bigint, $7::int))
ORDER BY b.message_date DESC, b.box_id DESC
LIMIT $8`, query.OwnerUserID, query.PeerUserID, query.SnapshotBoxID,
		query.FromUnix, query.ToUnix, query.BeforeDate, query.BeforeBoxID, query.Limit+1)
	if err != nil {
		return nil, false, fmt.Errorf("list private message records: %w", err)
	}
	defer rows.Close()
	items := make([]admin.PrivateMessageRecord, 0, query.Limit)
	for rows.Next() {
		var item admin.PrivateMessageRecord
		var sentUnix int64
		var body, senderFirstName, senderLastName, senderUsername string
		var media []byte
		if err := rows.Scan(&item.OwnerUserID, &item.PeerUserID, &item.MessageID, &item.SenderUserID,
			&sentUnix, &item.Outgoing, &item.Deleted, &body, &media,
			&senderFirstName, &senderLastName, &senderUsername); err != nil {
			return nil, false, err
		}
		if len(items) == query.Limit {
			return items, true, nil
		}
		item.SentAt = time.Unix(sentUnix, 0).UTC()
		item.Sender = admin.NewUserSummary(item.SenderUserID, senderFirstName, senderLastName, senderUsername)
		item.Content = body
		if placeholder := exportMediaPlaceholder(media); placeholder != "" {
			item.Content = placeholder
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, false, err
	}
	return items, false, nil
}

func privatePeerDisplayName(id int64, username, firstName, lastName string) string {
	if name := strings.TrimSpace(strings.TrimSpace(firstName) + " " + strings.TrimSpace(lastName)); name != "" {
		return name
	}
	if username = strings.TrimSpace(username); username != "" {
		return "@" + username
	}
	return fmt.Sprintf("User %d", id)
}
