package store

import (
	"context"

	"telesrv/internal/domain"
)

type MobilePushDeviceStore interface {
	UpsertMobilePushDevice(ctx context.Context, device domain.MobilePushDevice) error
	DeleteMobilePushDevice(ctx context.Context, userID int64, tokenType int, token string) error
	DeleteMobilePushToken(ctx context.Context, tokenType int, token string) error
	ListMobilePushDevices(ctx context.Context, userID int64) ([]domain.MobilePushDevice, error)
}
