package postgres

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"telesrv/internal/domain"
	"telesrv/internal/store/postgres/sqlcgen"
)

func (s *UserStore) LoginPasswordByUserID(ctx context.Context, userID int64) (domain.LoginPassword, bool, error) {
	var p domain.LoginPassword
	err := s.db.QueryRow(ctx, `
SELECT id, login_password_hash, login_password_changed_at, login_password_version
FROM users
WHERE id = $1 AND login_password_hash IS NOT NULL`, userID).Scan(&p.UserID, &p.Hash, &p.ChangedAt, &p.Version)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.LoginPassword{}, false, nil
	}
	if err != nil {
		return domain.LoginPassword{}, false, fmt.Errorf("get login password: %w", err)
	}
	return p, true, nil
}

func (s *UserStore) SetLoginPassword(ctx context.Context, userID int64, passwordHash string, changedAt time.Time) (domain.LoginPassword, bool, error) {
	var p domain.LoginPassword
	err := s.db.QueryRow(ctx, `
UPDATE users
SET login_password_hash = $2,
    login_password_changed_at = $3,
    login_password_version = login_password_version + 1,
    updated_at = now()
WHERE id = $1
RETURNING id, login_password_hash, login_password_changed_at, login_password_version`, userID, passwordHash, changedAt.UTC()).
		Scan(&p.UserID, &p.Hash, &p.ChangedAt, &p.Version)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.LoginPassword{}, false, nil
	}
	if err != nil {
		return domain.LoginPassword{}, false, fmt.Errorf("set login password: %w", err)
	}
	return p, true, nil
}

func (s *UserStore) CreateWithLoginPassword(ctx context.Context, u domain.User, passwordHash string, changedAt time.Time) (domain.User, error) {
	u.Username = strings.TrimSpace(strings.TrimPrefix(u.Username, "@"))
	beginner, ok := s.db.(txBeginner)
	if !ok {
		return domain.User{}, fmt.Errorf("create user with login password: db does not support transactions")
	}
	tx, err := beginner.Begin(ctx)
	if err != nil {
		return domain.User{}, fmt.Errorf("begin create user with login password: %w", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback(ctx)
		}
	}()
	qtx := sqlcgen.New(tx)
	row, err := qtx.CreateUser(ctx, sqlcgen.CreateUserParams{
		AccessHash: u.AccessHash, Phone: u.Phone, FirstName: u.FirstName, LastName: u.LastName,
		Username: u.Username, CountryCode: u.CountryCode, PremiumExpiresAt: premiumUntilToModel(u.PremiumUntil),
	})
	if err != nil {
		if isUniqueConstraint(err, "users_username_lower_unique_idx") {
			return domain.User{}, domain.ErrUsernameOccupied
		}
		return domain.User{}, fmt.Errorf("create user with login password: %w", err)
	}
	if _, err := tx.Exec(ctx, `
UPDATE users
SET login_password_hash = $2, login_password_changed_at = $3, login_password_version = 1, updated_at = now()
WHERE id = $1`, row.ID, passwordHash, changedAt.UTC()); err != nil {
		return domain.User{}, fmt.Errorf("set initial login password: %w", err)
	}
	if usernameLower := strings.ToLower(row.Username); usernameLower != "" {
		if err := replacePeerUsernameTx(ctx, tx, peerUsernameTypeUser, row.ID, row.Username, usernameLower); err != nil {
			return domain.User{}, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.User{}, fmt.Errorf("commit create user with login password: %w", err)
	}
	committed = true
	return userFromModel(row), nil
}
