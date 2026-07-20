package postgres

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"telesrv/internal/admin"
	"telesrv/internal/domain"
	"telesrv/internal/store/postgres/sqlcgen"
)

func (s *AdminStore) CreateExport(ctx context.Context, req admin.ExportRequest) (admin.ExportResult, error) {
	requestJSON, err := json.Marshal(req)
	if err != nil {
		return admin.ExportResult{}, err
	}
	requestHash := sha256.Sum256(requestJSON)
	if existing, found, err := s.exportByKey(ctx, req.IdempotencyKey); err != nil {
		return admin.ExportResult{}, err
	} else if found {
		if !bytes.Equal(existing.requestHash, requestHash[:]) {
			return admin.ExportResult{}, fmt.Errorf("IDEMPOTENCY_CONFLICT")
		}
		return existing.result, nil
	}
	if req.ConversationType == "private_owner" || req.Format == "xlsx" {
		return s.queueAsyncExport(ctx, req, requestHash[:])
	}
	content, rows, err := s.buildExportCSV(ctx, req)
	if err != nil {
		return admin.ExportResult{}, err
	}
	exportID, err := randomExportID()
	if err != nil {
		return admin.ExportResult{}, err
	}
	now := time.Now().UTC()
	expires := now.Add(24 * time.Hour)
	beginner, ok := s.db.(txBeginner)
	if !ok {
		return admin.ExportResult{}, fmt.Errorf("admin export requires transaction-capable database")
	}
	tx, err := beginner.Begin(ctx)
	if err != nil {
		return admin.ExportResult{}, err
	}
	defer tx.Rollback(ctx)
	result, _, err := scanAdminExport(tx.QueryRow(ctx, `
INSERT INTO admin_exports (export_id,idempotency_key,actor,reason,conversation_type,owner_user_id,peer_user_id,channel_id,from_at,to_at,format,request_hash,status,row_count,content,created_at,completed_at,expires_at)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,'completed',$13,$14,$15,$15,$16)
ON CONFLICT (idempotency_key) DO NOTHING
RETURNING export_id,status,conversation_type,format,row_count,created_at,completed_at,expires_at,error_code,request_hash`,
		exportID, req.IdempotencyKey, req.Actor, req.Reason, req.ConversationType, req.OwnerUserID, req.PeerUserID, req.ChannelID,
		nullTime(req.From), nullTime(req.To), req.Format, requestHash[:], rows, content, now, expires))
	if err == nil {
		if _, err = tx.Exec(ctx, `INSERT INTO admin_export_audit_logs(export_id,actor,reason,conversation_type,owner_user_id,peer_user_id,channel_id,from_at,to_at,format,row_count,status,created_at) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,'completed',$12)`, exportID, req.Actor, req.Reason, req.ConversationType, req.OwnerUserID, req.PeerUserID, req.ChannelID, nullTime(req.From), nullTime(req.To), req.Format, rows, now); err != nil {
			return admin.ExportResult{}, fmt.Errorf("insert admin export audit: %w", err)
		}
		if err = tx.Commit(ctx); err != nil {
			return admin.ExportResult{}, err
		}
		return result, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return admin.ExportResult{}, fmt.Errorf("insert admin export: %w", err)
	}
	_ = tx.Rollback(ctx)
	existing, found, err := s.exportByKey(ctx, req.IdempotencyKey)
	if err != nil || !found {
		return admin.ExportResult{}, err
	}
	if !bytes.Equal(existing.requestHash, requestHash[:]) {
		return admin.ExportResult{}, fmt.Errorf("IDEMPOTENCY_CONFLICT")
	}
	return existing.result, nil
}

type storedExport struct {
	result      admin.ExportResult
	requestHash []byte
}

func (s *AdminStore) exportByKey(ctx context.Context, key string) (storedExport, bool, error) {
	result, hash, err := scanAdminExport(s.db.QueryRow(ctx, `SELECT export_id,status,conversation_type,format,row_count,created_at,completed_at,expires_at,error_code,request_hash FROM admin_exports WHERE idempotency_key=$1`, key))
	if errors.Is(err, pgx.ErrNoRows) {
		return storedExport{}, false, nil
	}
	if err != nil {
		return storedExport{}, false, err
	}
	return storedExport{result: result, requestHash: hash}, true, nil
}

func (s *AdminStore) GetExport(ctx context.Context, exportID string) (admin.ExportResult, bool, error) {
	result, _, err := scanAdminExport(s.db.QueryRow(ctx, `SELECT export_id,status,conversation_type,format,row_count,created_at,completed_at,expires_at,error_code,request_hash FROM admin_exports WHERE export_id=$1`, exportID))
	if errors.Is(err, pgx.ErrNoRows) {
		return admin.ExportResult{}, false, nil
	}
	if err != nil {
		return admin.ExportResult{}, false, err
	}
	if time.Now().UTC().After(result.ExpiresAt) {
		result.Status = "expired"
		result.DownloadURL = nil
	}
	return result, true, nil
}

func (s *AdminStore) DownloadExport(ctx context.Context, exportID string) ([]byte, admin.ExportResult, bool, error) {
	var content []byte
	result, hash, err := scanAdminExport(s.db.QueryRow(ctx, `SELECT export_id,status,conversation_type,format,row_count,created_at,completed_at,expires_at,error_code,request_hash,content FROM admin_exports WHERE export_id=$1`, exportID), &content)
	_ = hash
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, admin.ExportResult{}, false, nil
	}
	if err != nil {
		return nil, admin.ExportResult{}, false, err
	}
	if time.Now().UTC().After(result.ExpiresAt) {
		result.Status = "expired"
		return nil, result, true, nil
	}
	if (result.ConversationType == "private_owner" || result.Format == "xlsx") && result.Status == "completed" {
		return nil, result, true, fmt.Errorf("chunked export requires streaming download")
	}
	return content, result, true, nil
}

func scanAdminExport(row pgx.Row, extra ...any) (admin.ExportResult, []byte, error) {
	var result admin.ExportResult
	var completed pgtype.Timestamptz
	var errorCode string
	var hash []byte
	dst := []any{&result.ExportID, &result.Status, &result.ConversationType, &result.Format, &result.RowCount, &result.CreatedAt, &completed, &result.ExpiresAt, &errorCode, &hash}
	dst = append(dst, extra...)
	if err := row.Scan(dst...); err != nil {
		return result, nil, err
	}
	if completed.Valid {
		value := completed.Time
		result.CompletedAt = &value
	}
	if errorCode != "" {
		result.ErrorCode = &errorCode
	}
	if result.Status == "completed" {
		url := "/v1/exports/" + result.ExportID + "/download"
		result.DownloadURL = &url
	}
	return result, hash, nil
}

func randomExportID() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return "exp_" + hex.EncodeToString(raw[:]), nil
}
func nullTime(value time.Time) any {
	if value.IsZero() {
		return nil
	}
	return value.UTC()
}

func (s *AdminStore) buildExportCSV(ctx context.Context, req admin.ExportRequest) ([]byte, int, error) {
	var rows pgx.Rows
	var err error
	from, to := int64(0), int64(0)
	if !req.From.IsZero() {
		from = req.From.Unix()
	}
	if !req.To.IsZero() {
		to = req.To.Unix()
	}
	if req.ConversationType == "private" {
		rows, err = s.db.Query(ctx, `SELECT message_date,message_sender_id,box_id,body,media FROM message_boxes WHERE owner_user_id=$1 AND peer_type='user' AND peer_id=$2 AND ($3=0 OR message_date >= $3) AND ($4=0 OR message_date <= $4) ORDER BY message_date,box_id`, req.OwnerUserID, req.PeerUserID, from, to)
	} else {
		rows, err = s.db.Query(ctx, `SELECT message_date,sender_user_id,id,body,media FROM channel_messages WHERE channel_id=$1 AND ($2=0 OR message_date >= $2) AND ($3=0 OR message_date <= $3) ORDER BY message_date,id`, req.ChannelID, from, to)
	}
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out bytes.Buffer
	writer := csv.NewWriter(&out)
	_ = writer.Write([]string{"sent_at", "sender_user_id", "message_id", "content"})
	count := 0
	for rows.Next() {
		var date int
		var sender int64
		var id int
		var body string
		var media []byte
		if err := rows.Scan(&date, &sender, &id, &body, &media); err != nil {
			return nil, 0, err
		}
		content := body
		if placeholder := exportMediaPlaceholder(media); placeholder != "" {
			content = placeholder
		}
		if err := writer.Write([]string{time.Unix(int64(date), 0).UTC().Format(time.RFC3339), strconv.FormatInt(sender, 10), strconv.Itoa(id), content}); err != nil {
			return nil, 0, err
		}
		count++
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		return nil, 0, err
	}
	return out.Bytes(), count, nil
}

func exportMediaPlaceholder(raw []byte) string {
	if len(raw) == 0 || string(raw) == "{}" {
		return ""
	}
	var media domain.MessageMedia
	if json.Unmarshal(raw, &media) != nil || media.IsZero() {
		return "[文件名]"
	}
	if media.Kind == domain.MessageMediaKindPhoto {
		return "[图片]"
	}
	if media.Voice {
		return "[音频]"
	}
	if media.Video || media.Round {
		return "[视频]"
	}
	if media.Document != nil {
		for _, attr := range media.Document.Attributes {
			if attr.Kind == domain.DocAttrSticker || attr.Kind == domain.DocAttrCustomEmoji {
				return "[贴纸]"
			}
		}
		for _, attr := range media.Document.Attributes {
			if attr.Kind == domain.DocAttrAnimated {
				return "[GIF]"
			}
		}
		for _, attr := range media.Document.Attributes {
			if attr.Kind == domain.DocAttrFilename && strings.TrimSpace(attr.FileName) != "" {
				return "[" + sanitizeExportFilename(attr.FileName) + "]"
			}
		}
	}
	return "[文件名]"
}

func sanitizeExportFilename(name string) string {
	name = strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(name, "[", "("), "]", ")"))
	name = strings.ReplaceAll(strings.ReplaceAll(name, "\r", " "), "\n", " ")
	if name == "" {
		return "文件"
	}
	r := []rune(name)
	if len(r) > 160 {
		name = string(r[:160])
	}
	return name
}

func (s *AdminStore) PreviewPrivatePurge(ctx context.Context, ownerUserID, peerUserID int64) (admin.PurgeCounts, error) {
	return privatePurgeCounts(ctx, s.db, ownerUserID, peerUserID)
}
func (s *AdminStore) PreviewChannelPurge(ctx context.Context, channelID int64) (admin.PurgeCounts, error) {
	return channelPurgeCounts(ctx, s.db, channelID)
}

func privatePurgeCounts(ctx context.Context, db sqlcgen.DBTX, a, b int64) (admin.PurgeCounts, error) {
	var c admin.PurgeCounts
	err := db.QueryRow(ctx, `SELECT
(SELECT count(*) FROM private_messages WHERE (sender_user_id=$1 AND recipient_user_id=$2) OR (sender_user_id=$2 AND recipient_user_id=$1)),
(SELECT count(*) FROM user_update_events WHERE (user_id=$1 AND peer_type='user' AND peer_id=$2) OR (user_id=$2 AND peer_type='user' AND peer_id=$1)),
(SELECT count(*) FROM dispatch_outbox o WHERE EXISTS (SELECT 1 FROM user_update_events u WHERE u.user_id=o.target_user_id AND u.pts=o.pts AND ((u.user_id=$1 AND u.peer_type='user' AND u.peer_id=$2) OR (u.user_id=$2 AND u.peer_type='user' AND u.peer_id=$1)))),
(SELECT count(*) FROM private_message_reactions r WHERE EXISTS (SELECT 1 FROM private_messages m WHERE m.id=r.private_message_id AND m.sender_user_id=r.message_sender_id AND ((m.sender_user_id=$1 AND m.recipient_user_id=$2) OR (m.sender_user_id=$2 AND m.recipient_user_id=$1)))),
(SELECT count(*) FROM private_messages WHERE ((sender_user_id=$1 AND recipient_user_id=$2) OR (sender_user_id=$2 AND recipient_user_id=$1)) AND (reply_to_msg_id<>0 OR fwd_from_peer_id<>0)),
(SELECT count(*) FROM private_messages WHERE ((sender_user_id=$1 AND recipient_user_id=$2) OR (sender_user_id=$2 AND recipient_user_id=$1)) AND media<>'{}'::jsonb),
(SELECT count(*) FROM message_boxes WHERE (owner_user_id=$1 AND peer_id=$2) OR (owner_user_id=$2 AND peer_id=$1)) + (SELECT count(*) FROM message_box_media WHERE (owner_user_id=$1 AND peer_id=$2) OR (owner_user_id=$2 AND peer_id=$1)),
0,
(SELECT count(*) FROM bot_api_updates WHERE peer_type='user' AND ((bot_user_id=$1 AND peer_id=$2) OR (bot_user_id=$2 AND peer_id=$1)))`, a, b).Scan(&c.MessageRows, &c.UpdateRows, &c.DispatchRows, &c.ReactionRows, &c.ReplyForwardRows, &c.MediaReferences, &c.SearchReadIndexes, &c.AuditLogRows, &c.BotIndexRows)
	return c, err
}

func channelPurgeCounts(ctx context.Context, db sqlcgen.DBTX, channelID int64) (admin.PurgeCounts, error) {
	var c admin.PurgeCounts
	err := db.QueryRow(ctx, `SELECT
(SELECT count(*) FROM channel_messages WHERE channel_id=$1),
(SELECT count(*) FROM channel_update_events WHERE channel_id=$1) + (SELECT count(*) FROM user_update_events WHERE peer_type='channel' AND peer_id=$1),
(SELECT count(*) FROM dispatch_outbox o WHERE EXISTS (SELECT 1 FROM user_update_events u WHERE u.user_id=o.target_user_id AND u.pts=o.pts AND u.peer_type='channel' AND u.peer_id=$1)),
(SELECT count(*) FROM channel_message_reactions WHERE channel_id=$1) + (SELECT count(*) FROM channel_message_paid_reactions WHERE channel_id=$1),
(SELECT count(*) FROM channel_messages WHERE channel_id=$1 AND (reply_to_msg_id<>0 OR fwd_from<>'{}'::jsonb)),
(SELECT count(*) FROM channel_messages WHERE channel_id=$1 AND media<>'{}'::jsonb),
(SELECT count(*) FROM channel_message_media WHERE channel_id=$1) + (SELECT count(*) FROM channel_message_viewers WHERE channel_id=$1) + (SELECT count(*) FROM channel_unread_mention_index WHERE channel_id=$1) + (SELECT count(*) FROM channel_unread_mentions WHERE channel_id=$1),
(SELECT count(*) FROM channel_admin_log_events WHERE channel_id=$1 AND (message<>'{}'::jsonb OR prev_message<>'{}'::jsonb OR new_message<>'{}'::jsonb)),
(SELECT count(*) FROM bot_api_updates WHERE peer_type='channel' AND peer_id=$1)`, channelID).Scan(&c.MessageRows, &c.UpdateRows, &c.DispatchRows, &c.ReactionRows, &c.ReplyForwardRows, &c.MediaReferences, &c.SearchReadIndexes, &c.AuditLogRows, &c.BotIndexRows)
	return c, err
}

func (s *AdminStore) PurgePrivateHistory(ctx context.Context, a, b int64) (admin.PurgeCounts, error) {
	beginner, ok := s.db.(txBeginner)
	if !ok {
		return admin.PurgeCounts{}, fmt.Errorf("admin purge requires transaction-capable database")
	}
	tx, err := beginner.Begin(ctx)
	if err != nil {
		return admin.PurgeCounts{}, err
	}
	defer tx.Rollback(ctx)
	counts, err := privatePurgeCounts(ctx, tx, a, b)
	if err != nil {
		return counts, err
	}
	documents, photos, err := privateMediaCandidates(ctx, tx, a, b)
	if err != nil {
		return counts, err
	}
	queries := []string{
		`DELETE FROM dispatch_outbox o WHERE EXISTS (SELECT 1 FROM user_update_events u WHERE u.user_id=o.target_user_id AND u.pts=o.pts AND ((u.user_id=$1 AND u.peer_type='user' AND u.peer_id=$2) OR (u.user_id=$2 AND u.peer_type='user' AND u.peer_id=$1)))`,
		`DELETE FROM user_update_events WHERE (user_id=$1 AND peer_type='user' AND peer_id=$2) OR (user_id=$2 AND peer_type='user' AND peer_id=$1)`,
		`DELETE FROM bot_api_updates WHERE peer_type='user' AND ((bot_user_id=$1 AND peer_id=$2) OR (bot_user_id=$2 AND peer_id=$1))`,
		`DELETE FROM business_automation_deliveries WHERE (owner_user_id=$1 AND peer_user_id=$2) OR (owner_user_id=$2 AND peer_user_id=$1)`,
		`DELETE FROM login_code_message_deliveries d WHERE EXISTS (SELECT 1 FROM message_boxes b WHERE b.owner_user_id=d.user_id AND b.box_id=d.message_box_id AND ((b.owner_user_id=$1 AND b.peer_id=$2) OR (b.owner_user_id=$2 AND b.peer_id=$1)))`,
		`DELETE FROM message_box_media WHERE (owner_user_id=$1 AND peer_id=$2) OR (owner_user_id=$2 AND peer_id=$1)`,
		`DELETE FROM private_media_category_counts WHERE (owner_user_id=$1 AND peer_id=$2) OR (owner_user_id=$2 AND peer_id=$1)`,
		`DELETE FROM dialogs WHERE (user_id=$1 AND peer_type='user' AND peer_id=$2) OR (user_id=$2 AND peer_type='user' AND peer_id=$1)`,
		`DELETE FROM private_messages WHERE (sender_user_id=$1 AND recipient_user_id=$2) OR (sender_user_id=$2 AND recipient_user_id=$1)`,
	}
	for _, q := range queries {
		if _, err = tx.Exec(ctx, q, a, b); err != nil {
			return counts, err
		}
	}
	counts.BlobPurges, err = queueOrphanMedia(ctx, tx, documents, photos)
	if err != nil {
		return counts, err
	}
	counts.OrphanBlobRows = int64(len(counts.BlobPurges))
	if err = tx.Commit(ctx); err != nil {
		return counts, err
	}
	return counts, nil
}

func (s *AdminStore) PurgeChannelHistory(ctx context.Context, channelID int64) (admin.PurgeCounts, error) {
	beginner, ok := s.db.(txBeginner)
	if !ok {
		return admin.PurgeCounts{}, fmt.Errorf("admin purge requires transaction-capable database")
	}
	tx, err := beginner.Begin(ctx)
	if err != nil {
		return admin.PurgeCounts{}, err
	}
	defer tx.Rollback(ctx)
	counts, err := channelPurgeCounts(ctx, tx, channelID)
	if err != nil {
		return counts, err
	}
	documents, photos, err := channelMediaCandidates(ctx, tx, channelID)
	if err != nil {
		return counts, err
	}
	queries := []string{
		`DELETE FROM dispatch_outbox o WHERE EXISTS (SELECT 1 FROM user_update_events u WHERE u.user_id=o.target_user_id AND u.pts=o.pts AND u.peer_type='channel' AND u.peer_id=$1)`,
		`DELETE FROM user_update_events WHERE peer_type='channel' AND peer_id=$1`,
		`DELETE FROM channel_update_events WHERE channel_id=$1`,
		`DELETE FROM bot_api_updates WHERE peer_type='channel' AND peer_id=$1`,
		`DELETE FROM channel_admin_log_events WHERE channel_id=$1 AND (message<>'{}'::jsonb OR prev_message<>'{}'::jsonb OR new_message<>'{}'::jsonb)`,
		`DELETE FROM channel_message_paid_reactions WHERE channel_id=$1`,
		`DELETE FROM channel_message_viewers WHERE channel_id=$1`,
		`DELETE FROM channel_topic_read WHERE channel_id=$1`,
		`DELETE FROM channel_forum_topics WHERE channel_id=$1`,
		`DELETE FROM channel_media_category_counts WHERE channel_id=$1`,
		`DELETE FROM channel_messages WHERE channel_id=$1`,
		`UPDATE channel_dialogs SET top_message_id=0,top_message_date=0,read_inbox_max_id=0,read_outbox_max_id=0,unread_count=0,unread_mentions_count=0,unread_reactions_count=0 WHERE channel_id=$1`,
		`UPDATE channel_members SET available_min_id=0,available_min_pts=0,read_inbox_max_id=0,read_inbox_date=0,read_outbox_max_id=0 WHERE channel_id=$1`,
		`UPDATE channels SET top_message_id=0,pinned_message_id=0 WHERE id=$1`,
	}
	for _, q := range queries {
		if _, err = tx.Exec(ctx, q, channelID); err != nil {
			return counts, err
		}
	}
	counts.BlobPurges, err = queueOrphanMedia(ctx, tx, documents, photos)
	if err != nil {
		return counts, err
	}
	counts.OrphanBlobRows = int64(len(counts.BlobPurges))
	if err = tx.Commit(ctx); err != nil {
		return counts, err
	}
	return counts, nil
}

func privateMediaCandidates(ctx context.Context, db sqlcgen.DBTX, a, b int64) ([]int64, []int64, error) {
	return scanMediaCandidates(db.QueryRow(ctx, `SELECT
COALESCE(array_agg(DISTINCT (media#>>'{document,id}')::bigint) FILTER (WHERE media#>>'{document,id}'<>''),'{}'::bigint[]),
COALESCE(array_agg(DISTINCT (media#>>'{photo,id}')::bigint) FILTER (WHERE media#>>'{photo,id}'<>''),'{}'::bigint[])
FROM private_messages WHERE (sender_user_id=$1 AND recipient_user_id=$2) OR (sender_user_id=$2 AND recipient_user_id=$1)`, a, b))
}

func channelMediaCandidates(ctx context.Context, db sqlcgen.DBTX, channelID int64) ([]int64, []int64, error) {
	return scanMediaCandidates(db.QueryRow(ctx, `SELECT
COALESCE(array_agg(DISTINCT (media#>>'{document,id}')::bigint) FILTER (WHERE media#>>'{document,id}'<>''),'{}'::bigint[]),
COALESCE(array_agg(DISTINCT (media#>>'{photo,id}')::bigint) FILTER (WHERE media#>>'{photo,id}'<>''),'{}'::bigint[])
FROM channel_messages WHERE channel_id=$1`, channelID))
}

func scanMediaCandidates(row pgx.Row) ([]int64, []int64, error) {
	var documents, photos []int64
	err := row.Scan(&documents, &photos)
	return documents, photos, err
}

func queueOrphanMedia(ctx context.Context, tx pgx.Tx, documents, photos []int64) ([]admin.BlobPurge, error) {
	locations := make([][2]string, 0)
	for _, id := range documents {
		var deleted int64
		err := tx.QueryRow(ctx, `DELETE FROM documents d WHERE d.id=$1
AND NOT EXISTS (SELECT 1 FROM private_messages WHERE media#>>'{document,id}'=$1::text)
AND NOT EXISTS (SELECT 1 FROM channel_messages WHERE media#>>'{document,id}'=$1::text)
AND NOT EXISTS (SELECT 1 FROM saved_music WHERE document_id=$1)
AND NOT EXISTS (SELECT 1 FROM user_sticker_collections WHERE document_id=$1)
AND NOT EXISTS (SELECT 1 FROM themes WHERE document_id=$1)
AND NOT EXISTS (SELECT 1 FROM bot_apps WHERE document_id=$1)
AND NOT EXISTS (SELECT 1 FROM bot_app_preview_media WHERE document_id=$1)
AND NOT EXISTS (SELECT 1 FROM star_gift_catalog_revisions WHERE document_id=$1)
AND NOT EXISTS (SELECT 1 FROM star_gift_collectible_models WHERE document_id=$1)
AND NOT EXISTS (SELECT 1 FROM star_gift_collectible_patterns WHERE document_id=$1)
AND NOT EXISTS (SELECT 1 FROM users WHERE emoji_status_document_id=$1)
AND NOT EXISTS (SELECT 1 FROM channels WHERE emoji_status_document_id=$1)
AND NOT EXISTS (SELECT 1 FROM sticker_sets WHERE thumb_document_id=$1 OR document_ids @> jsonb_build_array($1))
RETURNING id`, id).Scan(&deleted)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return nil, err
		}
		if deleted != 0 {
			locations = append(locations, [2]string{"doc", strconv.FormatInt(id, 10)})
		}
	}
	for _, id := range photos {
		var deleted int64
		err := tx.QueryRow(ctx, `DELETE FROM photos p WHERE p.id=$1
AND NOT EXISTS (SELECT 1 FROM private_messages WHERE media#>>'{photo,id}'=$1::text)
AND NOT EXISTS (SELECT 1 FROM channel_messages WHERE media#>>'{photo,id}'=$1::text)
AND NOT EXISTS (SELECT 1 FROM profile_photos WHERE photo_id=$1)
AND NOT EXISTS (SELECT 1 FROM channels WHERE photo_id=$1)
AND NOT EXISTS (SELECT 1 FROM contacts WHERE personal_photo_id=$1)
AND NOT EXISTS (SELECT 1 FROM bot_apps WHERE photo_id=$1)
AND NOT EXISTS (SELECT 1 FROM bot_app_preview_media WHERE photo_id=$1)
RETURNING id`, id).Scan(&deleted)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return nil, err
		}
		if deleted != 0 {
			locations = append(locations, [2]string{"photo", strconv.FormatInt(id, 10)})
		}
	}
	objects := make(map[string][2]string)
	for _, location := range locations {
		prefix := location[0] + ":" + location[1]
		rows, err := tx.Query(ctx, `DELETE FROM file_blobs WHERE location_key=$1 OR location_key LIKE $1||':%' RETURNING backend,object_key`, prefix)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var backend, key string
			if err := rows.Scan(&backend, &key); err != nil {
				rows.Close()
				return nil, err
			}
			objects[backend+"\x00"+key] = [2]string{backend, key}
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, err
		}
		rows.Close()
	}
	purges := make([]admin.BlobPurge, 0, len(objects))
	for _, object := range objects {
		var referenced bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM file_blobs WHERE backend=$1 AND object_key=$2)`, object[0], object[1]).Scan(&referenced); err != nil {
			return nil, err
		}
		if referenced {
			continue
		}
		var purge admin.BlobPurge
		if err := tx.QueryRow(ctx, `INSERT INTO admin_blob_purge_queue(backend,object_key,status,attempts,last_error) VALUES($1,$2,'pending',0,'') ON CONFLICT(backend,object_key) DO UPDATE SET status=CASE WHEN admin_blob_purge_queue.status='completed' THEN 'completed' ELSE 'pending' END RETURNING id,backend,object_key`, object[0], object[1]).Scan(&purge.ID, &purge.Backend, &purge.ObjectKey); err != nil {
			return nil, err
		}
		purges = append(purges, purge)
	}
	return purges, nil
}

func (s *AdminStore) PendingBlobPurges(ctx context.Context, limit int) ([]admin.BlobPurge, error) {
	if limit <= 0 || limit > 1000 {
		limit = 100
	}
	rows, err := s.db.Query(ctx, `SELECT id,backend,object_key FROM admin_blob_purge_queue WHERE status='pending' ORDER BY id LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]admin.BlobPurge, 0)
	for rows.Next() {
		var item admin.BlobPurge
		if err := rows.Scan(&item.ID, &item.Backend, &item.ObjectKey); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (s *AdminStore) CompleteBlobPurge(ctx context.Context, id int64, purgeErr error) error {
	if purgeErr == nil {
		_, err := s.db.Exec(ctx, `UPDATE admin_blob_purge_queue SET status='completed',attempts=attempts+1,last_error='',completed_at=now() WHERE id=$1`, id)
		return err
	}
	_, err := s.db.Exec(ctx, `UPDATE admin_blob_purge_queue SET attempts=attempts+1,last_error=$2 WHERE id=$1`, id, truncateAdminError(purgeErr.Error()))
	return err
}

func truncateAdminError(value string) string {
	if len(value) > 1000 {
		return value[:1000]
	}
	return value
}
