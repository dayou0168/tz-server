package postgres

import (
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"telesrv/internal/admin"
)

const (
	ownerExportPageSize   = 1000
	ownerExportChunkBytes = 512 << 10
	ownerExportLease      = 5 * time.Minute
)

type privateOwnerExportJob struct {
	ExportID          string
	OwnerUserID       int64
	FromUnix          int64
	ToUnix            int64
	SnapshotMessageID int
}

func (s *AdminStore) queuePrivateOwnerExport(ctx context.Context, req admin.ExportRequest, requestHash []byte) (admin.ExportResult, error) {
	snapshot, err := s.PrivateOwnerSnapshot(ctx, req.OwnerUserID)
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
INSERT INTO admin_exports (
	export_id,idempotency_key,actor,reason,conversation_type,owner_user_id,
	peer_user_id,channel_id,from_at,to_at,format,request_hash,status,row_count,
	content,created_at,expires_at,snapshot_message_id,updated_at
)
VALUES ($1,$2,$3,$4,'private_owner',$5,0,0,$6,$7,'csv',$8,'queued',0,'\x',$9,$10,$11,$9)
ON CONFLICT (idempotency_key) DO NOTHING
RETURNING export_id,status,conversation_type,row_count,created_at,completed_at,expires_at,error_code,request_hash`,
		exportID, req.IdempotencyKey, req.Actor, req.Reason, req.OwnerUserID,
		nullTime(req.From), nullTime(req.To), requestHash, now, expires, snapshot))
	if err == nil {
		if _, err = tx.Exec(ctx, `
INSERT INTO admin_export_audit_logs (
	export_id,actor,reason,conversation_type,owner_user_id,peer_user_id,
	channel_id,from_at,to_at,format,row_count,status,created_at
) VALUES ($1,$2,$3,'private_owner',$4,0,0,$5,$6,'csv',0,'queued',$7)`,
			exportID, req.Actor, req.Reason, req.OwnerUserID, nullTime(req.From), nullTime(req.To), now); err != nil {
			return admin.ExportResult{}, fmt.Errorf("insert owner export audit: %w", err)
		}
		if err = tx.Commit(ctx); err != nil {
			return admin.ExportResult{}, err
		}
		return result, nil
	}
	if err != pgx.ErrNoRows {
		return admin.ExportResult{}, fmt.Errorf("insert owner export: %w", err)
	}
	_ = tx.Rollback(ctx)
	existing, found, err := s.exportByKey(ctx, req.IdempotencyKey)
	if err != nil || !found {
		return admin.ExportResult{}, err
	}
	if !bytes.Equal(existing.requestHash, requestHash) {
		return admin.ExportResult{}, fmt.Errorf("IDEMPOTENCY_CONFLICT")
	}
	return existing.result, nil
}

func (s *AdminStore) ProcessNextExport(ctx context.Context) (bool, error) {
	job, found, err := s.claimPrivateOwnerExport(ctx)
	if err != nil || !found {
		return found, err
	}
	if err := s.generatePrivateOwnerExport(ctx, job); err != nil {
		if ctx.Err() != nil {
			// Leave the running lease intact. A replacement process safely clears
			// partial chunks and resumes the job after the lease expires.
			return true, err
		}
		_ = s.failPrivateOwnerExport(context.WithoutCancel(ctx), job.ExportID)
		return true, err
	}
	return true, nil
}

func (s *AdminStore) claimPrivateOwnerExport(ctx context.Context) (privateOwnerExportJob, bool, error) {
	beginner, ok := s.db.(txBeginner)
	if !ok {
		return privateOwnerExportJob{}, false, fmt.Errorf("admin export worker requires transaction-capable database")
	}
	tx, err := beginner.Begin(ctx)
	if err != nil {
		return privateOwnerExportJob{}, false, err
	}
	defer tx.Rollback(ctx)
	var job privateOwnerExportJob
	var from, to pgtype.Timestamptz
	err = tx.QueryRow(ctx, `
SELECT export_id,owner_user_id,from_at,to_at,snapshot_message_id
FROM admin_exports
WHERE conversation_type='private_owner'
  AND (status='queued' OR (status='running' AND lease_expires_at < now()))
ORDER BY created_at,export_id
FOR UPDATE SKIP LOCKED
LIMIT 1`).Scan(&job.ExportID, &job.OwnerUserID, &from, &to, &job.SnapshotMessageID)
	if err == pgx.ErrNoRows {
		return privateOwnerExportJob{}, false, nil
	}
	if err != nil {
		return privateOwnerExportJob{}, false, fmt.Errorf("claim owner export: %w", err)
	}
	if from.Valid {
		job.FromUnix = from.Time.Unix()
	}
	if to.Valid {
		job.ToUnix = to.Time.Unix()
	}
	if _, err = tx.Exec(ctx, `DELETE FROM admin_export_chunks WHERE export_id=$1`, job.ExportID); err != nil {
		return privateOwnerExportJob{}, false, err
	}
	if _, err = tx.Exec(ctx, `
UPDATE admin_exports
SET status='running',started_at=COALESCE(started_at,now()),updated_at=now(),
	lease_expires_at=now()+$2::interval,error_code='',row_count=0,completed_at=NULL
WHERE export_id=$1`, job.ExportID, ownerExportLease.String()); err != nil {
		return privateOwnerExportJob{}, false, err
	}
	if _, err = tx.Exec(ctx, `UPDATE admin_export_audit_logs SET status='running',row_count=0 WHERE export_id=$1`, job.ExportID); err != nil {
		return privateOwnerExportJob{}, false, err
	}
	if err = tx.Commit(ctx); err != nil {
		return privateOwnerExportJob{}, false, err
	}
	return job, true, nil
}

func (s *AdminStore) generatePrivateOwnerExport(ctx context.Context, job privateOwnerExportJob) error {
	chunkNo := 0
	rowCount := 0
	if err := s.writeOwnerExportChunk(ctx, job.ExportID, chunkNo,
		[]byte("owner_user_id,peer_user_id,conversation_id,sent_at,sender_user_id,message_id,content\n"), 0); err != nil {
		return err
	}
	chunkNo++
	var afterPeer int64
	var afterDate int64
	var afterBox int
	for {
		rows, err := s.db.Query(ctx, `
SELECT peer_id,message_date,box_id,message_sender_id,body,COALESCE(media,'{}'::jsonb)
FROM message_boxes
WHERE owner_user_id=$1
  AND peer_type='user'
	  AND peer_id <> $1
  AND box_id <= $2
  AND ($3::bigint=0 OR message_date >= $3)
  AND ($4::bigint=0 OR message_date <= $4)
  AND (peer_id,message_date,box_id) > ($5::bigint,$6::bigint,$7::int)
ORDER BY peer_id ASC,message_date ASC,box_id ASC
LIMIT $8`, job.OwnerUserID, job.SnapshotMessageID, job.FromUnix, job.ToUnix,
			afterPeer, afterDate, afterBox, ownerExportPageSize)
		if err != nil {
			return fmt.Errorf("read owner export page: %w", err)
		}
		pageRows := 0
		chunkRows := 0
		var buffer bytes.Buffer
		writer := csv.NewWriter(&buffer)
		for rows.Next() {
			var peerID, senderID int64
			var sentUnix int64
			var boxID int
			var body string
			var media []byte
			if err := rows.Scan(&peerID, &sentUnix, &boxID, &senderID, &body, &media); err != nil {
				rows.Close()
				return err
			}
			content := body
			if placeholder := exportMediaPlaceholder(media); placeholder != "" {
				content = placeholder
			}
			if err := writer.Write([]string{
				strconv.FormatInt(job.OwnerUserID, 10), strconv.FormatInt(peerID, 10),
				fmt.Sprintf("private:%d:%d", job.OwnerUserID, peerID),
				time.Unix(sentUnix, 0).UTC().Format(time.RFC3339), strconv.FormatInt(senderID, 10),
				strconv.Itoa(boxID), content,
			}); err != nil {
				rows.Close()
				return err
			}
			pageRows++
			chunkRows++
			rowCount++
			afterPeer, afterDate, afterBox = peerID, sentUnix, boxID
			writer.Flush()
			if err := writer.Error(); err != nil {
				rows.Close()
				return err
			}
			if buffer.Len() >= ownerExportChunkBytes {
				if err := s.writeOwnerExportChunk(ctx, job.ExportID, chunkNo, append([]byte(nil), buffer.Bytes()...), chunkRows); err != nil {
					rows.Close()
					return err
				}
				chunkNo++
				chunkRows = 0
				buffer.Reset()
				writer = csv.NewWriter(&buffer)
			}
		}
		rowsErr := rows.Err()
		rows.Close()
		if rowsErr != nil {
			return rowsErr
		}
		writer.Flush()
		if err := writer.Error(); err != nil {
			return err
		}
		if buffer.Len() > 0 {
			if err := s.writeOwnerExportChunk(ctx, job.ExportID, chunkNo, buffer.Bytes(), chunkRows); err != nil {
				return err
			}
			chunkNo++
		}
		if pageRows < ownerExportPageSize {
			break
		}
	}
	result, err := s.db.Exec(ctx, `
UPDATE admin_exports
SET status='completed',row_count=$2,completed_at=now(),updated_at=now(),lease_expires_at=NULL,error_code=''
WHERE export_id=$1 AND status='running'`, job.ExportID, rowCount)
	if err != nil {
		return err
	}
	if result.RowsAffected() != 1 {
		return fmt.Errorf("owner export lease was lost")
	}
	_, err = s.db.Exec(ctx, `UPDATE admin_export_audit_logs SET status='completed',row_count=$2 WHERE export_id=$1`, job.ExportID, rowCount)
	return err
}

func (s *AdminStore) writeOwnerExportChunk(ctx context.Context, exportID string, chunkNo int, content []byte, rows int) error {
	if _, err := s.db.Exec(ctx, `
INSERT INTO admin_export_chunks(export_id,chunk_no,content,row_count)
VALUES ($1,$2,$3,$4)`, exportID, chunkNo, content, rows); err != nil {
		return fmt.Errorf("write owner export chunk: %w", err)
	}
	_, err := s.db.Exec(ctx, `
UPDATE admin_exports
SET updated_at=now(),lease_expires_at=now()+$2::interval
WHERE export_id=$1 AND status='running'`, exportID, ownerExportLease.String())
	return err
}

func (s *AdminStore) failPrivateOwnerExport(ctx context.Context, exportID string) error {
	if _, err := s.db.Exec(ctx, `
UPDATE admin_exports
SET status='failed',error_code='generation_failed',updated_at=now(),lease_expires_at=NULL
WHERE export_id=$1 AND status='running'`, exportID); err != nil {
		return err
	}
	_, err := s.db.Exec(ctx, `UPDATE admin_export_audit_logs SET status='failed' WHERE export_id=$1`, exportID)
	return err
}

func (s *AdminStore) StreamExport(ctx context.Context, exportID string, dst io.Writer) error {
	var status, conversationType string
	var legacy []byte
	if err := s.db.QueryRow(ctx, `
SELECT status,conversation_type,content FROM admin_exports WHERE export_id=$1`, exportID).Scan(&status, &conversationType, &legacy); err != nil {
		return err
	}
	if status != "completed" {
		return fmt.Errorf("export is not completed")
	}
	if conversationType != "private_owner" {
		n, err := dst.Write(legacy)
		if err == nil && n != len(legacy) {
			err = io.ErrShortWrite
		}
		return err
	}
	rows, err := s.db.Query(ctx, `
SELECT content FROM admin_export_chunks WHERE export_id=$1 ORDER BY chunk_no`, exportID)
	if err != nil {
		return err
	}
	defer rows.Close()
	wroteChunk := false
	for rows.Next() {
		var content []byte
		if err := rows.Scan(&content); err != nil {
			return err
		}
		wroteChunk = true
		n, err := dst.Write(content)
		if err != nil {
			return err
		}
		if n != len(content) {
			return io.ErrShortWrite
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if wroteChunk {
		return nil
	}
	return fmt.Errorf("completed private owner export has no chunks")
}
