package admin

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

const (
	privateConversationDefaultLimit = 50
	privateConversationMaxLimit     = 200
	privateMessageDefaultLimit      = 100
	privateMessageMaxLimit          = 500
)

var (
	ErrInvalidCursor       = errors.New("invalid private record cursor")
	ErrInvalidRecordFilter = errors.New("invalid private record filter")
	ErrAccountNotFound     = errors.New("admin account not found")
	ErrConversationMissing = errors.New("admin private conversation not found")
)

type PrivateRecordFilter struct {
	OwnerUserID int64     `json:"owner_user_id"`
	PeerUserID  int64     `json:"peer_user_id,omitempty"`
	From        time.Time `json:"from,omitempty"`
	To          time.Time `json:"to,omitempty"`
	Limit       int       `json:"limit,omitempty"`
	Cursor      string    `json:"cursor,omitempty"`
}

type PrivatePeerProfile struct {
	ID          int64  `json:"id"`
	Username    string `json:"username"`
	FirstName   string `json:"first_name"`
	LastName    string `json:"last_name"`
	DisplayName string `json:"display_name"`
}

type UserSummary struct {
	ID          int64  `json:"id"`
	DisplayName string `json:"display_name"`
	Username    string `json:"username"`
}

func NewUserSummary(id int64, firstName, lastName, username string) UserSummary {
	username = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(username), "@"))
	displayName := strings.TrimSpace(strings.TrimSpace(firstName) + " " + strings.TrimSpace(lastName))
	if displayName == "" {
		displayName = username
	}
	return UserSummary{ID: id, DisplayName: displayName, Username: username}
}

type PrivateConversation struct {
	PeerUserID    int64              `json:"peer_user_id"`
	Peer          PrivatePeerProfile `json:"peer"`
	LastMessageAt time.Time          `json:"last_message_at"`
	MessageCount  int64              `json:"message_count"`
}

type PrivateConversationPage struct {
	OwnerUserID   int64                 `json:"owner_user_id"`
	SnapshotBoxID int                   `json:"snapshot_box_id"`
	Items         []PrivateConversation `json:"items"`
	HasMore       bool                  `json:"has_more"`
	NextCursor    *string               `json:"next_cursor"`
}

type PrivateMessageRecord struct {
	OwnerUserID  int64       `json:"owner_user_id"`
	PeerUserID   int64       `json:"peer_user_id"`
	MessageID    int         `json:"message_id"`
	SenderUserID int64       `json:"sender_user_id"`
	Sender       UserSummary `json:"sender"`
	SentAt       time.Time   `json:"sent_at"`
	Outgoing     bool        `json:"outgoing"`
	Deleted      bool        `json:"deleted"`
	Content      string      `json:"content"`
}

type PrivateMessagePage struct {
	OwnerUserID   int64                  `json:"owner_user_id"`
	PeerUserID    int64                  `json:"peer_user_id"`
	SnapshotBoxID int                    `json:"snapshot_box_id"`
	Items         []PrivateMessageRecord `json:"items"`
	HasMore       bool                   `json:"has_more"`
	NextCursor    *string                `json:"next_cursor"`
}

type PrivateConversationStoreQuery struct {
	OwnerUserID   int64
	FromUnix      int64
	ToUnix        int64
	SnapshotBoxID int
	BeforeDate    int64
	BeforePeerID  int64
	Limit         int
}

type PrivateMessageStoreQuery struct {
	OwnerUserID   int64
	PeerUserID    int64
	FromUnix      int64
	ToUnix        int64
	SnapshotBoxID int
	BeforeDate    int64
	BeforeBoxID   int
	Limit         int
}

type PrivateRecordsStore interface {
	PrivateOwnerSnapshot(ctx context.Context, ownerUserID int64) (int, error)
	ListPrivateConversations(ctx context.Context, query PrivateConversationStoreQuery) ([]PrivateConversation, bool, error)
	PrivateConversationExists(ctx context.Context, ownerUserID, peerUserID int64) (bool, error)
	ListPrivateMessageRecords(ctx context.Context, query PrivateMessageStoreQuery) ([]PrivateMessageRecord, bool, error)
}

type privateRecordCursor struct {
	Version       int    `json:"v"`
	Kind          string `json:"kind"`
	OwnerUserID   int64  `json:"owner_user_id"`
	PeerUserID    int64  `json:"peer_user_id,omitempty"`
	FromUnix      int64  `json:"from"`
	ToUnix        int64  `json:"to"`
	SnapshotBoxID int    `json:"snapshot_box_id"`
	BeforeDate    int64  `json:"before_date"`
	BeforeID      int64  `json:"before_id"`
}

func (s *Service) ListPrivateConversations(ctx context.Context, filter PrivateRecordFilter) (PrivateConversationPage, error) {
	filter, err := normalizePrivateRecordFilter(filter, privateConversationDefaultLimit, privateConversationMaxLimit)
	if err != nil || filter.OwnerUserID <= 0 || filter.PeerUserID != 0 {
		return PrivateConversationPage{}, fmt.Errorf("%w: private conversation filter", ErrInvalidRecordFilter)
	}
	if err := s.requireAdminAccount(ctx, filter.OwnerUserID); err != nil {
		return PrivateConversationPage{}, err
	}
	store, ok := s.records.(PrivateRecordsStore)
	if !ok {
		return PrivateConversationPage{}, fmt.Errorf("private records store is not configured")
	}
	cursor, err := resolvePrivateRecordCursor(filter, "conversations")
	if err != nil {
		return PrivateConversationPage{}, err
	}
	if cursor.SnapshotBoxID == 0 {
		cursor.SnapshotBoxID, err = store.PrivateOwnerSnapshot(ctx, filter.OwnerUserID)
		if err != nil {
			return PrivateConversationPage{}, err
		}
	}
	items, hasMore, err := store.ListPrivateConversations(ctx, PrivateConversationStoreQuery{
		OwnerUserID: filter.OwnerUserID, FromUnix: cursor.FromUnix, ToUnix: cursor.ToUnix,
		SnapshotBoxID: cursor.SnapshotBoxID, BeforeDate: cursor.BeforeDate,
		BeforePeerID: cursor.BeforeID, Limit: filter.Limit,
	})
	if err != nil {
		return PrivateConversationPage{}, err
	}
	page := PrivateConversationPage{OwnerUserID: filter.OwnerUserID, SnapshotBoxID: cursor.SnapshotBoxID, Items: items, HasMore: hasMore}
	if hasMore && len(items) > 0 {
		last := items[len(items)-1]
		cursor.BeforeDate, cursor.BeforeID = last.LastMessageAt.Unix(), last.PeerUserID
		next, err := encodePrivateRecordCursor(cursor)
		if err != nil {
			return PrivateConversationPage{}, err
		}
		page.NextCursor = &next
	}
	return page, nil
}

func (s *Service) ListPrivateMessageRecords(ctx context.Context, filter PrivateRecordFilter) (PrivateMessagePage, error) {
	filter, err := normalizePrivateRecordFilter(filter, privateMessageDefaultLimit, privateMessageMaxLimit)
	if err != nil || filter.OwnerUserID <= 0 || filter.PeerUserID <= 0 || filter.OwnerUserID == filter.PeerUserID {
		return PrivateMessagePage{}, fmt.Errorf("%w: private message filter", ErrInvalidRecordFilter)
	}
	if err := s.requireAdminAccount(ctx, filter.OwnerUserID); err != nil {
		return PrivateMessagePage{}, err
	}
	store, ok := s.records.(PrivateRecordsStore)
	if !ok {
		return PrivateMessagePage{}, fmt.Errorf("private records store is not configured")
	}
	exists, err := store.PrivateConversationExists(ctx, filter.OwnerUserID, filter.PeerUserID)
	if err != nil {
		return PrivateMessagePage{}, err
	}
	if !exists {
		return PrivateMessagePage{}, ErrConversationMissing
	}
	cursor, err := resolvePrivateRecordCursor(filter, "messages")
	if err != nil {
		return PrivateMessagePage{}, err
	}
	if cursor.SnapshotBoxID == 0 {
		cursor.SnapshotBoxID, err = store.PrivateOwnerSnapshot(ctx, filter.OwnerUserID)
		if err != nil {
			return PrivateMessagePage{}, err
		}
	}
	items, hasMore, err := store.ListPrivateMessageRecords(ctx, PrivateMessageStoreQuery{
		OwnerUserID: filter.OwnerUserID, PeerUserID: filter.PeerUserID,
		FromUnix: cursor.FromUnix, ToUnix: cursor.ToUnix, SnapshotBoxID: cursor.SnapshotBoxID,
		BeforeDate: cursor.BeforeDate, BeforeBoxID: int(cursor.BeforeID), Limit: filter.Limit,
	})
	if err != nil {
		return PrivateMessagePage{}, err
	}
	page := PrivateMessagePage{OwnerUserID: filter.OwnerUserID, PeerUserID: filter.PeerUserID, SnapshotBoxID: cursor.SnapshotBoxID, Items: items, HasMore: hasMore}
	if hasMore && len(items) > 0 {
		last := items[len(items)-1]
		cursor.BeforeDate, cursor.BeforeID = last.SentAt.Unix(), int64(last.MessageID)
		next, err := encodePrivateRecordCursor(cursor)
		if err != nil {
			return PrivateMessagePage{}, err
		}
		page.NextCursor = &next
	}
	return page, nil
}

func normalizePrivateRecordFilter(filter PrivateRecordFilter, defaultLimit, maxLimit int) (PrivateRecordFilter, error) {
	filter.Cursor = strings.TrimSpace(filter.Cursor)
	filter.From = normalizeRecordTime(filter.From)
	filter.To = normalizeRecordTime(filter.To)
	if !filter.From.IsZero() && !filter.To.IsZero() && filter.From.After(filter.To) {
		return filter, fmt.Errorf("from must not exceed to")
	}
	if filter.Limit < 0 {
		return filter, fmt.Errorf("limit must not be negative")
	}
	if filter.Limit == 0 {
		filter.Limit = defaultLimit
	}
	if filter.Limit > maxLimit {
		filter.Limit = maxLimit
	}
	return filter, nil
}

func normalizeRecordTime(value time.Time) time.Time {
	if value.IsZero() {
		return time.Time{}
	}
	return value.UTC().Truncate(time.Second)
}

func resolvePrivateRecordCursor(filter PrivateRecordFilter, kind string) (privateRecordCursor, error) {
	fromUnix, toUnix := int64(0), int64(0)
	if !filter.From.IsZero() {
		fromUnix = filter.From.Unix()
	}
	if !filter.To.IsZero() {
		toUnix = filter.To.Unix()
	}
	want := privateRecordCursor{Version: 1, Kind: kind, OwnerUserID: filter.OwnerUserID, PeerUserID: filter.PeerUserID, FromUnix: fromUnix, ToUnix: toUnix}
	if filter.Cursor == "" {
		return want, nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(filter.Cursor)
	if err != nil {
		return privateRecordCursor{}, ErrInvalidCursor
	}
	var got privateRecordCursor
	if json.Unmarshal(raw, &got) != nil || got.Version != want.Version || got.Kind != want.Kind || got.OwnerUserID != want.OwnerUserID || got.PeerUserID != want.PeerUserID || got.FromUnix != want.FromUnix || got.ToUnix != want.ToUnix || got.SnapshotBoxID <= 0 || got.BeforeDate <= 0 || got.BeforeID <= 0 {
		return privateRecordCursor{}, ErrInvalidCursor
	}
	return got, nil
}

func encodePrivateRecordCursor(cursor privateRecordCursor) (string, error) {
	raw, err := json.Marshal(cursor)
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

func (s *Service) requireAdminAccount(ctx context.Context, userID int64) error {
	if s == nil || s.accounts == nil {
		return fmt.Errorf("admin account store is not configured")
	}
	_, found, err := s.accounts.ByID(ctx, userID)
	if err != nil {
		return err
	}
	if !found {
		return ErrAccountNotFound
	}
	return nil
}
