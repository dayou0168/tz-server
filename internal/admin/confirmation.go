package admin

import (
	"context"
	"fmt"
	"strings"

	"telesrv/internal/domain"
)

// ConfirmationFacts returns a body-free snapshot of the database facts that
// authorize a frozen Admin API preview. It is intentionally read-only and is
// re-evaluated immediately before execute to reject stale confirmations.
func (s *Service) ConfirmationFacts(ctx context.Context, action string, request any) (any, error) {
	switch action {
	case ActionCreateAccount:
		req, ok := request.(CreateAccountRequest)
		if !ok {
			return nil, fmt.Errorf("invalid account confirmation request")
		}
		phone := domain.NormalizePhone(req.Phone)
		username := strings.TrimSpace(strings.TrimPrefix(req.Username, "@"))
		_, phoneExists, err := s.accounts.ByPhone(ctx, phone)
		if err != nil {
			return nil, err
		}
		usernameExists := false
		if username != "" {
			_, usernameExists, err = s.accounts.ByUsername(ctx, username)
			if err != nil {
				return nil, err
			}
		}
		return map[string]any{"phone": phone, "username": username, "phone_exists": phoneExists, "username_exists": usernameExists}, nil
	case ActionResetAccountPassword:
		req, ok := request.(ResetAccountPasswordRequest)
		if !ok {
			return nil, fmt.Errorf("invalid password reset confirmation request")
		}
		_, userExists, err := s.accounts.ByID(ctx, req.UserID)
		if err != nil {
			return nil, err
		}
		version := int64(0)
		if userExists {
			if current, found, err := s.accounts.LoginPasswordByUserID(ctx, req.UserID); err != nil {
				return nil, err
			} else if found {
				version = current.Version
			}
		}
		return map[string]any{"user_id": req.UserID, "user_exists": userExists, "password_version": version}, nil
	case ActionDeletePrivateMessages:
		req, ok := request.(DeletePrivateMessagesRequest)
		if !ok {
			return nil, fmt.Errorf("invalid private message confirmation request")
		}
		list, err := s.messages.GetMessages(ctx, req.OwnerUserID, req.IDs)
		if err != nil {
			return nil, err
		}
		found, missing, err := validatePrivateMessageSelection(req.OwnerUserID, req.Peer, req.IDs, list.Messages)
		if err != nil {
			return nil, err
		}
		return map[string]any{"found_ids": found, "missing_ids": missing}, nil
	case ActionDeletePrivateHistory:
		req, ok := request.(DeletePrivateHistoryRequest)
		if !ok {
			return nil, fmt.Errorf("invalid private history confirmation request")
		}
		list, err := s.messages.GetHistory(ctx, req.OwnerUserID, domain.MessageFilter{HasPeer: true, Peer: req.Peer, MaxID: req.MaxID, Limit: 50, NeedTotalCount: true})
		if err != nil {
			return nil, err
		}
		return map[string]any{"preview_ids": messageIDs(list.Messages), "preview_count": len(list.Messages), "matched_count": list.Count}, nil
	case ActionDeleteChannelMessages:
		req, ok := request.(DeleteChannelMessagesRequest)
		if !ok {
			return nil, fmt.Errorf("invalid channel message confirmation request")
		}
		channels, ok := s.channels.(ChannelMessagesService)
		if !ok {
			return nil, fmt.Errorf("admin channel message dependency is not configured")
		}
		ch, err := s.channels.GetChannelByID(ctx, req.ChannelID)
		if err != nil {
			return nil, err
		}
		list, err := channels.GetMessages(ctx, ch.CreatorUserID, req.ChannelID, req.IDs)
		if err != nil {
			return nil, err
		}
		ids := make([]int, 0, len(list.Messages))
		for _, message := range list.Messages {
			ids = append(ids, message.ID)
		}
		return map[string]any{"found_ids": ids}, nil
	case ActionDeleteChannelHistory:
		req, ok := request.(DeleteChannelHistoryRequest)
		if !ok {
			return nil, fmt.Errorf("invalid channel history confirmation request")
		}
		channels, ok := s.channels.(ChannelMessagesService)
		if !ok {
			return nil, fmt.Errorf("admin channel message dependency is not configured")
		}
		ch, err := s.channels.GetChannelByID(ctx, req.ChannelID)
		if err != nil {
			return nil, err
		}
		list, err := channels.GetHistory(ctx, ch.CreatorUserID, domain.ChannelHistoryFilter{ChannelID: req.ChannelID, MaxID: req.MaxID, MinDate: req.MinDate, MaxDate: req.MaxDate, Limit: 100})
		if err != nil {
			return nil, err
		}
		ids := make([]int, 0, len(list.Messages))
		for _, message := range list.Messages {
			ids = append(ids, message.ID)
		}
		return map[string]any{"preview_ids": ids, "matched_count": list.Count}, nil
	case ActionPurgePrivateHistory:
		req, ok := request.(PurgePrivateHistoryRequest)
		if !ok {
			return nil, fmt.Errorf("invalid private purge confirmation request")
		}
		return s.records.PreviewPrivatePurge(ctx, req.OwnerUserID, req.PeerUserID)
	case ActionPurgeChannelHistory:
		req, ok := request.(PurgeChannelHistoryRequest)
		if !ok {
			return nil, fmt.Errorf("invalid channel purge confirmation request")
		}
		return s.records.PreviewChannelPurge(ctx, req.ChannelID)
	default:
		return nil, fmt.Errorf("unsupported confirmation action")
	}
}
