package postgres

import (
	"context"
	"fmt"

	"telesrv/internal/domain"
	"telesrv/internal/store"
	"telesrv/internal/store/postgres/sqlcgen"
)

type MobilePushDeviceStore struct{ db sqlcgen.DBTX }

func NewMobilePushDeviceStore(db sqlcgen.DBTX) *MobilePushDeviceStore {
	return &MobilePushDeviceStore{db: db}
}

var _ store.MobilePushDeviceStore = (*MobilePushDeviceStore)(nil)

func (s *MobilePushDeviceStore) UpsertMobilePushDevice(ctx context.Context, device domain.MobilePushDevice) error {
	_, err := s.db.Exec(ctx, `
INSERT INTO mobile_push_devices (user_id, token_type, token, app_sandbox, secret)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (user_id, token_type, token) DO UPDATE SET
  app_sandbox = EXCLUDED.app_sandbox,
  secret = EXCLUDED.secret,
  updated_at = now()`, device.UserID, device.TokenType, device.Token, device.AppSandbox, device.Secret)
	if err != nil {
		return fmt.Errorf("upsert mobile push device: %w", err)
	}
	return nil
}

func (s *MobilePushDeviceStore) DeleteMobilePushDevice(ctx context.Context, userID int64, tokenType int, token string) error {
	_, err := s.db.Exec(ctx, `DELETE FROM mobile_push_devices WHERE user_id=$1 AND token_type=$2 AND token=$3`, userID, tokenType, token)
	if err != nil {
		return fmt.Errorf("delete mobile push device: %w", err)
	}
	return nil
}

func (s *MobilePushDeviceStore) DeleteMobilePushToken(ctx context.Context, tokenType int, token string) error {
	_, err := s.db.Exec(ctx, `DELETE FROM mobile_push_devices WHERE token_type=$1 AND token=$2`, tokenType, token)
	if err != nil {
		return fmt.Errorf("delete mobile push token: %w", err)
	}
	return nil
}

func (s *MobilePushDeviceStore) ListMobilePushDevices(ctx context.Context, userID int64) ([]domain.MobilePushDevice, error) {
	rows, err := s.db.Query(ctx, `
SELECT user_id, token_type, token, app_sandbox, secret, created_at, updated_at
FROM mobile_push_devices WHERE user_id=$1 ORDER BY updated_at DESC`, userID)
	if err != nil {
		return nil, fmt.Errorf("list mobile push devices: %w", err)
	}
	defer rows.Close()
	devices := make([]domain.MobilePushDevice, 0, 2)
	for rows.Next() {
		var device domain.MobilePushDevice
		if err := rows.Scan(&device.UserID, &device.TokenType, &device.Token, &device.AppSandbox,
			&device.Secret, &device.CreatedAt, &device.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scan mobile push device: %w", err)
		}
		devices = append(devices, device)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate mobile push devices: %w", err)
	}
	return devices, nil
}
