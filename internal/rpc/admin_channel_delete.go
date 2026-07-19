package rpc

import (
	"context"
	"github.com/iamxvbaba/td/tg"

	"telesrv/internal/domain"
)

// NotifyChannelMessagesDeleted projects an Admin API channel deletion through
// the same pts update fan-out used by channels.deleteMessages.
func (r *Router) NotifyChannelMessagesDeleted(ctx context.Context, originUserID int64, result domain.DeleteChannelMessagesResult) error {
	if r == nil || result.Event.Pts == 0 {
		return nil
	}
	r.enqueueChannelFanout(ctx, channelFanoutMembers, originUserID, result.Channel.ID, result.Event.Pts, result.Recipients, func(_ context.Context, viewerUserID int64) *tg.Updates {
		return r.channelDeleteMessagesUpdates(viewerUserID, result.Channel, result.Event)
	})
	for _, cascade := range result.DiscussionDeletes {
		cascade := cascade
		r.enqueueChannelFanout(ctx, channelFanoutMembers, originUserID, cascade.Channel.ID, cascade.Event.Pts, cascade.Recipients, func(_ context.Context, viewerUserID int64) *tg.Updates {
			return r.channelDeleteMessagesUpdates(viewerUserID, cascade.Channel, cascade.Event)
		})
	}
	return nil
}
