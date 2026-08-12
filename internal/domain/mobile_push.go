package domain

import "time"

// MobilePushDevice is one account's platform push subscription. Secret is
// retained for MTProto compatibility and future encrypted previews; TZ's FCM
// path currently sends only content-free sync markers.
type MobilePushDevice struct {
	UserID     int64
	TokenType  int
	Token      string
	AppSandbox bool
	Secret     []byte
	CreatedAt  time.Time
	UpdatedAt  time.Time
}
