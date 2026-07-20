package admin

import (
	"context"
	"testing"
)

type captureExportStore struct{ req ExportRequest }

func (s *captureExportStore) CreateExport(_ context.Context, req ExportRequest) (ExportResult, error) {
	s.req = req
	return ExportResult{ExportID: "exp", Status: "queued", ConversationType: req.ConversationType, Format: req.Format}, nil
}
func (*captureExportStore) GetExport(context.Context, string) (ExportResult, bool, error) {
	return ExportResult{}, false, nil
}
func (*captureExportStore) DownloadExport(context.Context, string) ([]byte, ExportResult, bool, error) {
	return nil, ExportResult{}, false, nil
}
func (*captureExportStore) PreviewPrivatePurge(context.Context, int64, int64) (PurgeCounts, error) {
	return PurgeCounts{}, nil
}
func (*captureExportStore) PurgePrivateHistory(context.Context, int64, int64) (PurgeCounts, error) {
	return PurgeCounts{}, nil
}
func (*captureExportStore) PreviewChannelPurge(context.Context, int64) (PurgeCounts, error) {
	return PurgeCounts{}, nil
}
func (*captureExportStore) PurgeChannelHistory(context.Context, int64) (PurgeCounts, error) {
	return PurgeCounts{}, nil
}
func (*captureExportStore) PendingBlobPurges(context.Context, int) ([]BlobPurge, error) {
	return nil, nil
}
func (*captureExportStore) CompleteBlobPurge(context.Context, int64, error) error { return nil }

func TestCreateExportDefaultsToXLSXAndKeepsCSV(t *testing.T) {
	store := &captureExportStore{}
	service := NewService(Dependencies{Records: store})
	base := ExportRequest{IdempotencyKey: "export-1", Actor: "ops", Reason: "archive", ConversationType: "private", OwnerUserID: 1, PeerUserID: 2}
	result, err := service.CreateExport(context.Background(), base)
	if err != nil || store.req.Format != "xlsx" || result.Format != "xlsx" {
		t.Fatalf("default result=%+v req=%+v err=%v", result, store.req, err)
	}
	base.IdempotencyKey = "export-2"
	base.Format = "CSV"
	result, err = service.CreateExport(context.Background(), base)
	if err != nil || store.req.Format != "csv" || result.Format != "csv" {
		t.Fatalf("csv result=%+v req=%+v err=%v", result, store.req, err)
	}
	base.IdempotencyKey = "export-3"
	base.Format = "pdf"
	if _, err := service.CreateExport(context.Background(), base); err == nil {
		t.Fatal("unsupported export format was accepted")
	}
}

func TestNewUserSummaryReadableAndMissing(t *testing.T) {
	got := NewUserSummary(7, " 张 ", " 三 ", "@zhangsan")
	if got.ID != 7 || got.DisplayName != "张 三" || got.Username != "zhangsan" {
		t.Fatalf("summary=%+v", got)
	}
	missing := NewUserSummary(8, "", "", "")
	if missing.ID != 8 || missing.DisplayName != "" || missing.Username != "" {
		t.Fatalf("missing=%+v", missing)
	}
}
