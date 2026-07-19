package domain

import "time"

// LoginPassword is the server-side password used by the pre-created account
// login flow. It is deliberately separate from Telegram's SRP/2FA settings.
type LoginPassword struct {
	UserID    int64
	Hash      string
	ChangedAt time.Time
	Version   int64
}
