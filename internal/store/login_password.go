package store

import (
	"context"
	"time"

	"telesrv/internal/domain"
)

type LoginPasswordStore interface {
	LoginPasswordByUserID(ctx context.Context, userID int64) (domain.LoginPassword, bool, error)
	SetLoginPassword(ctx context.Context, userID int64, passwordHash string, changedAt time.Time) (domain.LoginPassword, bool, error)
}
