package admin

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"telesrv/internal/domain"
)

const (
	ActionPurgePrivateHistory = "messages.purge_private_history"
	ActionPurgeChannelHistory = "messages.purge_channel_history"
)

type ExportRequest struct {
	IdempotencyKey   string    `json:"-"`
	Actor            string    `json:"actor"`
	Reason           string    `json:"reason"`
	ConversationType string    `json:"conversation_type"`
	OwnerUserID      int64     `json:"owner_user_id,omitempty"`
	PeerUserID       int64     `json:"peer_user_id,omitempty"`
	ChannelID        int64     `json:"channel_id,omitempty"`
	From             time.Time `json:"from,omitempty"`
	To               time.Time `json:"to,omitempty"`
	Format           string    `json:"format"`
}

type ExportResult struct {
	ExportID         string     `json:"export_id"`
	Status           string     `json:"status"`
	ConversationType string     `json:"conversation_type"`
	Format           string     `json:"format"`
	RowCount         int        `json:"row_count"`
	CreatedAt        time.Time  `json:"created_at"`
	CompletedAt      *time.Time `json:"completed_at"`
	ExpiresAt        time.Time  `json:"expires_at"`
	DownloadURL      *string    `json:"download_url"`
	ErrorCode        *string    `json:"error_code"`
}

type PurgeCounts struct {
	MessageRows       int64       `json:"message_rows"`
	UpdateRows        int64       `json:"update_difference_rows"`
	DispatchRows      int64       `json:"dispatch_outbox_rows"`
	ReactionRows      int64       `json:"reaction_rows"`
	ReplyForwardRows  int64       `json:"reply_forward_rows"`
	MediaReferences   int64       `json:"media_references"`
	SearchReadIndexes int64       `json:"search_read_index_rows"`
	AuditLogRows      int64       `json:"audit_message_rows"`
	BotIndexRows      int64       `json:"bot_index_rows"`
	OrphanBlobRows    int64       `json:"orphan_blob_rows"`
	BlobPurges        []BlobPurge `json:"-"`
}

type BlobPurge struct {
	ID        int64
	Backend   string
	ObjectKey string
}

type BlobPurger interface {
	DeleteBlobObject(ctx context.Context, backend, objectKey string) error
}

func (c PurgeCounts) Affected() int64 { return c.MessageRows }

type RecordsStore interface {
	CreateExport(ctx context.Context, req ExportRequest) (ExportResult, error)
	GetExport(ctx context.Context, exportID string) (ExportResult, bool, error)
	DownloadExport(ctx context.Context, exportID string) ([]byte, ExportResult, bool, error)
	PreviewPrivatePurge(ctx context.Context, ownerUserID, peerUserID int64) (PurgeCounts, error)
	PurgePrivateHistory(ctx context.Context, ownerUserID, peerUserID int64) (PurgeCounts, error)
	PreviewChannelPurge(ctx context.Context, channelID int64) (PurgeCounts, error)
	PurgeChannelHistory(ctx context.Context, channelID int64) (PurgeCounts, error)
	PendingBlobPurges(ctx context.Context, limit int) ([]BlobPurge, error)
	CompleteBlobPurge(ctx context.Context, id int64, purgeErr error) error
}

type ExportWorkerStore interface {
	ProcessNextExport(ctx context.Context) (bool, error)
	StreamExport(ctx context.Context, exportID string, dst io.Writer) error
}

type PurgePrivateHistoryRequest struct {
	CommandMeta
	OwnerUserID int64  `json:"owner_user_id"`
	PeerUserID  int64  `json:"peer_user_id"`
	ConfirmText string `json:"confirm_text"`
}

type PurgeChannelHistoryRequest struct {
	CommandMeta
	ChannelID   int64  `json:"channel_id"`
	ConfirmText string `json:"confirm_text"`
}

func (s *Service) CreateExport(ctx context.Context, req ExportRequest) (ExportResult, error) {
	req.IdempotencyKey = strings.TrimSpace(req.IdempotencyKey)
	req.Actor = strings.TrimSpace(req.Actor)
	req.Reason = strings.TrimSpace(req.Reason)
	req.Format = strings.ToLower(strings.TrimSpace(req.Format))
	if req.Format == "" {
		req.Format = "xlsx"
	}
	if req.IdempotencyKey == "" || len(req.IdempotencyKey) > maxCommandIDLength || req.Actor == "" || req.Reason == "" || (req.Format != "csv" && req.Format != "xlsx") {
		return ExportResult{}, fmt.Errorf("invalid export request")
	}
	if req.ConversationType == "private" {
		if req.OwnerUserID <= 0 || req.PeerUserID <= 0 || req.ChannelID != 0 || req.OwnerUserID == req.PeerUserID {
			return ExportResult{}, fmt.Errorf("invalid private export target")
		}
	} else if req.ConversationType == "private_owner" {
		if req.OwnerUserID <= 0 || req.PeerUserID != 0 || req.ChannelID != 0 {
			return ExportResult{}, fmt.Errorf("invalid private owner export target")
		}
	} else if req.ConversationType == "channel" {
		if req.ChannelID <= 0 || req.OwnerUserID != 0 || req.PeerUserID != 0 {
			return ExportResult{}, fmt.Errorf("invalid channel export target")
		}
	} else {
		return ExportResult{}, fmt.Errorf("invalid conversation_type")
	}
	if req.ConversationType == "private_owner" {
		if err := s.requireAdminAccount(ctx, req.OwnerUserID); err != nil {
			return ExportResult{}, err
		}
	}
	if !req.From.IsZero() && !req.To.IsZero() && req.From.After(req.To) {
		return ExportResult{}, fmt.Errorf("from must not exceed to")
	}
	if s == nil || s.records == nil {
		return ExportResult{}, fmt.Errorf("admin records store is not configured")
	}
	return s.records.CreateExport(ctx, req)
}

func (s *Service) GetExport(ctx context.Context, exportID string) (ExportResult, bool, error) {
	if s == nil || s.records == nil {
		return ExportResult{}, false, fmt.Errorf("admin records store is not configured")
	}
	return s.records.GetExport(ctx, strings.TrimSpace(exportID))
}

func (s *Service) DownloadExport(ctx context.Context, exportID string) ([]byte, ExportResult, bool, error) {
	if s == nil || s.records == nil {
		return nil, ExportResult{}, false, fmt.Errorf("admin records store is not configured")
	}
	return s.records.DownloadExport(ctx, strings.TrimSpace(exportID))
}

func (s *Service) StreamExport(ctx context.Context, exportID string, dst io.Writer) error {
	store, ok := s.records.(ExportWorkerStore)
	if !ok {
		return fmt.Errorf("admin export streaming is not configured")
	}
	return store.StreamExport(ctx, strings.TrimSpace(exportID), dst)
}

func (s *Service) RunExportWorker(ctx context.Context, interval time.Duration) {
	store, ok := s.records.(ExportWorkerStore)
	if !ok {
		return
	}
	if interval <= 0 {
		interval = time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		for {
			processed, err := store.ProcessNextExport(ctx)
			if err != nil || !processed {
				break
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *Service) PurgePrivateHistory(ctx context.Context, req PurgePrivateHistoryRequest) (CommandResult, error) {
	if req.OwnerUserID <= 0 || req.PeerUserID <= 0 || req.OwnerUserID == req.PeerUserID || s == nil || s.records == nil {
		return CommandResult{}, fmt.Errorf("invalid private purge target")
	}
	if !req.DryRun && req.ConfirmText != "PURGE PRIVATE HISTORY" {
		return CommandResult{}, fmt.Errorf("confirmation phrase is invalid")
	}
	target := domain.Peer{Type: domain.PeerTypeUser, ID: req.PeerUserID}
	return s.runCommand(ctx, req.CommandMeta, ActionPurgePrivateHistory, req.OwnerUserID, target, req, func() (CommandResult, error) {
		var counts PurgeCounts
		var err error
		if req.DryRun {
			counts, err = s.records.PreviewPrivatePurge(ctx, req.OwnerUserID, req.PeerUserID)
		} else {
			counts, err = s.records.PurgePrivateHistory(ctx, req.OwnerUserID, req.PeerUserID)
		}
		if err != nil {
			return CommandResult{}, err
		}
		if !req.DryRun {
			if err := s.processBlobPurges(ctx, counts.BlobPurges); err != nil {
				return CommandResult{}, err
			}
		}
		return CommandResult{Message: "private retained history purged", Details: map[string]any{"affected": counts.Affected(), "counts": counts}}, nil
	})
}

func (s *Service) PurgeChannelHistory(ctx context.Context, req PurgeChannelHistoryRequest) (CommandResult, error) {
	if req.ChannelID <= 0 || s == nil || s.records == nil {
		return CommandResult{}, fmt.Errorf("invalid channel purge target")
	}
	if !req.DryRun && req.ConfirmText != "PURGE CHANNEL HISTORY" {
		return CommandResult{}, fmt.Errorf("confirmation phrase is invalid")
	}
	target := domain.Peer{Type: domain.PeerTypeChannel, ID: req.ChannelID}
	return s.runCommand(ctx, req.CommandMeta, ActionPurgeChannelHistory, 0, target, req, func() (CommandResult, error) {
		var counts PurgeCounts
		var err error
		if req.DryRun {
			counts, err = s.records.PreviewChannelPurge(ctx, req.ChannelID)
		} else {
			counts, err = s.records.PurgeChannelHistory(ctx, req.ChannelID)
		}
		if err != nil {
			return CommandResult{}, err
		}
		if !req.DryRun {
			if err := s.processBlobPurges(ctx, counts.BlobPurges); err != nil {
				return CommandResult{}, err
			}
		}
		return CommandResult{Message: "channel retained history purged", Details: map[string]any{"affected": counts.Affected(), "counts": counts}}, nil
	})
}

func (s *Service) processBlobPurges(ctx context.Context, purges []BlobPurge) error {
	if len(purges) == 0 {
		return nil
	}
	if s.blobPurger == nil {
		return fmt.Errorf("admin blob purger is not configured")
	}
	for _, purge := range purges {
		err := s.blobPurger.DeleteBlobObject(ctx, purge.Backend, purge.ObjectKey)
		if finishErr := s.records.CompleteBlobPurge(ctx, purge.ID, err); finishErr != nil {
			return finishErr
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) RunBlobPurgeWorker(ctx context.Context, interval time.Duration) {
	if s == nil || s.records == nil || s.blobPurger == nil {
		return
	}
	if interval <= 0 {
		interval = time.Minute
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		purges, err := s.records.PendingBlobPurges(ctx, 100)
		if err == nil {
			_ = s.processBlobPurges(ctx, purges)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
