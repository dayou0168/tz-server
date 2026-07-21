package memory

import (
	"context"
	"testing"

	"telesrv/internal/domain"
)

func TestResolvePublicInviteCollapsesTerminalStates(t *testing.T) {
	const hash = "test_invite_token"
	store := NewChannelStore()
	store.channels[1001] = domain.Channel{ID: 1001, Title: "Study Group", Megagroup: true}
	store.invites[hash] = domain.ChannelInvite{ChannelID: 1001, Hash: hash}

	channel, invite, found, err := store.ResolvePublicInvite(context.Background(), hash, 100)
	if err != nil || !found || channel.ID != 1001 || invite.ChannelID != 1001 {
		t.Fatalf("active invite = channel %+v invite %+v found=%v err=%v", channel, invite, found, err)
	}

	tests := []struct {
		name   string
		invite domain.ChannelInvite
	}{
		{name: "revoked", invite: domain.ChannelInvite{ChannelID: 1001, Hash: hash, Revoked: true}},
		{name: "expired", invite: domain.ChannelInvite{ChannelID: 1001, Hash: hash, ExpireDate: 100}},
		{name: "exhausted", invite: domain.ChannelInvite{ChannelID: 1001, Hash: hash, UsageLimit: 1, UsageCount: 1}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			store.invites[hash] = test.invite
			channel, invite, found, err := store.ResolvePublicInvite(context.Background(), hash, 100)
			if err != nil || found || channel.ID != 0 || invite.ChannelID != 0 {
				t.Fatalf("terminal invite = channel %+v invite %+v found=%v err=%v", channel, invite, found, err)
			}
		})
	}
	if channel, invite, found, err := store.ResolvePublicInvite(context.Background(), "missing_token", 100); err != nil || found || channel.ID != 0 || invite.ChannelID != 0 {
		t.Fatalf("missing invite = channel %+v invite %+v found=%v err=%v", channel, invite, found, err)
	}
}
