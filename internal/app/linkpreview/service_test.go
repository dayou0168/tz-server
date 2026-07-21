package linkpreview

import (
	"context"
	"strings"
	"testing"

	privacyapp "telesrv/internal/app/privacy"
	"telesrv/internal/domain"
	"telesrv/internal/store/memory"
)

type testUsers map[string]domain.User

func (f testUsers) ByUsername(_ context.Context, username string) (domain.User, bool, error) {
	u, ok := f[strings.ToLower(strings.TrimPrefix(username, "@"))]
	return u, ok, nil
}

type testChannels struct {
	public  map[string]domain.Channel
	channel domain.Channel
	invite  domain.ChannelInvite
	found   bool
}

func (f *testChannels) ResolvePublicChannelUsername(_ context.Context, _ int64, username string) (domain.Channel, bool, error) {
	channel, ok := f.public[strings.ToLower(strings.TrimPrefix(username, "@"))]
	return channel, ok, nil
}

func (f *testChannels) ResolvePublicInvite(_ context.Context, _ string, _ int) (domain.Channel, domain.ChannelInvite, bool, error) {
	return f.channel, f.invite, f.found, nil
}

type testPhotos struct {
	profile map[int64]domain.Photo
	byID    map[int64]domain.Photo
}

func (f *testPhotos) CurrentProfilePhotoKind(_ context.Context, _ domain.PeerType, ownerID int64, kind domain.ProfilePhotoKind) (domain.Photo, bool, error) {
	if kind != domain.ProfilePhotoKindProfile {
		return domain.Photo{}, false, nil
	}
	photo, ok := f.profile[ownerID]
	return photo, ok, nil
}

func (f *testPhotos) GetPhoto(_ context.Context, id int64) (domain.Photo, bool, error) {
	photo, ok := f.byID[id]
	return photo, ok, nil
}

func TestUsernamePhotoPrivacyIsViewerSpecificAndUncached(t *testing.T) {
	ctx := context.Background()
	const ownerID, contactViewer, strangerViewer int64 = 1001, 2001, 2002
	contacts := memory.NewContactStore()
	privacy := privacyapp.NewService(memory.NewPrivacyStore(), contacts)
	if _, err := privacy.SetRules(ctx, ownerID, domain.PrivacyKeyProfilePhoto, []domain.PrivacyRule{{Kind: domain.PrivacyRuleAllowContacts}}); err != nil {
		t.Fatalf("set contacts-only photo privacy: %v", err)
	}
	if _, err := contacts.Upsert(ctx, ownerID, domain.ContactInput{ContactUserID: contactViewer}); err != nil {
		t.Fatalf("add contact viewer: %v", err)
	}
	service, err := New(Config{
		PublicBaseURL: "https://links.example.test",
		AppName:       "TZ",
		Users: testUsers{"alice": {
			ID: ownerID, Username: "Alice", FirstName: "Alice", LastName: "Example",
			About: "Public bio", Phone: "+15550001111", AccessHash: 987654321,
		}},
		Privacy: privacy,
		Blocks:  contacts,
		Photos: &testPhotos{profile: map[int64]domain.Photo{
			ownerID: {ID: 9001, Sizes: []domain.PhotoSize{{Type: "c", W: 320, H: 320}}},
		}},
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	contactPage, handled, err := service.Resolve(ctx, contactViewer, "https://links.example.test/Alice")
	if err != nil || !handled || contactPage.Photo == nil || contactPage.Type != "telegram_user" {
		t.Fatalf("contact preview = %+v handled=%v err=%v, want user photo", contactPage, handled, err)
	}
	strangerPage, handled, err := service.Resolve(ctx, strangerViewer, "https://links.example.test/Alice")
	if err != nil || !handled || strangerPage.Photo != nil {
		t.Fatalf("stranger preview = %+v handled=%v err=%v, want no photo", strangerPage, handled, err)
	}
	if contactPage.Hash == strangerPage.Hash {
		t.Fatal("viewer-specific photo results must not share a content hash")
	}
	if strings.Contains(contactPage.Description, "+15550001111") || strings.Contains(contactPage.Description, "987654321") {
		t.Fatalf("private account fields leaked into description: %q", contactPage.Description)
	}
}

func TestUsernamePhotoPrivacyExplicitRulesBlocklistAndPublicAbout(t *testing.T) {
	ctx := context.Background()
	const ownerID, deniedViewer, allowedViewer int64 = 3001, 4001, 4002
	contacts := memory.NewContactStore()
	privacy := privacyapp.NewService(memory.NewPrivacyStore(), contacts)
	service, err := New(Config{
		PublicBaseURL: "https://links.example.test",
		AppName:       "TZ",
		Users: testUsers{"alice": {
			ID: ownerID, Username: "Alice", FirstName: "Alice", About: "contacts-only biography",
		}},
		Privacy: privacy,
		Blocks:  contacts,
		Photos: &testPhotos{profile: map[int64]domain.Photo{
			ownerID: {ID: 9002, Sizes: []domain.PhotoSize{{Type: "c", W: 320, H: 320}}},
		}},
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if _, err := privacy.SetRules(ctx, ownerID, domain.PrivacyKeyAbout, []domain.PrivacyRule{{Kind: domain.PrivacyRuleAllowContacts}}); err != nil {
		t.Fatalf("set about privacy: %v", err)
	}
	if _, err := privacy.SetRules(ctx, ownerID, domain.PrivacyKeyProfilePhoto, []domain.PrivacyRule{
		{Kind: domain.PrivacyRuleDisallowUsers, UserIDs: []int64{deniedViewer}},
		{Kind: domain.PrivacyRuleAllowUsers, UserIDs: []int64{allowedViewer}},
		{Kind: domain.PrivacyRuleDisallowAll},
	}); err != nil {
		t.Fatalf("set explicit photo privacy: %v", err)
	}

	denied, _, err := service.Resolve(ctx, deniedViewer, "https://links.example.test/Alice")
	if err != nil || denied.Photo != nil {
		t.Fatalf("explicit deny preview = %+v err=%v", denied, err)
	}
	allowed, _, err := service.Resolve(ctx, allowedViewer, "https://links.example.test/Alice")
	if err != nil || allowed.Photo == nil {
		t.Fatalf("explicit allow preview = %+v err=%v", allowed, err)
	}
	if strings.Contains(allowed.Description, "contacts-only biography") {
		t.Fatalf("viewer-only about leaked into public preview body: %q", allowed.Description)
	}

	if _, err := privacy.SetRules(ctx, ownerID, domain.PrivacyKeyProfilePhoto, []domain.PrivacyRule{{Kind: domain.PrivacyRuleAllowAll}}); err != nil {
		t.Fatalf("set allow-all photo privacy: %v", err)
	}
	if _, err := contacts.Block(ctx, allowedViewer, ownerID, 1); err != nil {
		t.Fatalf("viewer block owner: %v", err)
	}
	blocked, _, err := service.Resolve(ctx, allowedViewer, "https://links.example.test/Alice")
	if err != nil || blocked.Photo != nil {
		t.Fatalf("viewer-blocked preview = %+v err=%v", blocked, err)
	}
	if _, err := contacts.Unblock(ctx, allowedViewer, ownerID); err != nil {
		t.Fatalf("viewer unblock owner: %v", err)
	}
	if _, err := contacts.Block(ctx, ownerID, allowedViewer, 2); err != nil {
		t.Fatalf("owner block viewer: %v", err)
	}
	blocked, _, err = service.Resolve(ctx, allowedViewer, "https://links.example.test/Alice")
	if err != nil || blocked.Photo != nil {
		t.Fatalf("owner-blocked preview = %+v err=%v", blocked, err)
	}
}

func TestInviteAndPublicChannelEntityTypesAndPhotos(t *testing.T) {
	ctx := context.Background()
	channels := &testChannels{
		public: map[string]domain.Channel{
			"newsroom": {ID: 7001, Username: "NewsRoom", Title: "News Room", About: "Public news", Broadcast: true, PhotoID: 9101},
		},
		channel: domain.Channel{ID: 7002, Title: "Study Group", About: "Welcome", Megagroup: true, PhotoID: 9102},
		invite:  domain.ChannelInvite{RequestNeeded: false},
		found:   true,
	}
	service, err := New(Config{
		PublicBaseURL: "https://links.example.test",
		AppName:       "TZ",
		Channels:      channels,
		Photos: &testPhotos{byID: map[int64]domain.Photo{
			9101: {ID: 9101, Sizes: []domain.PhotoSize{{Type: "c", W: 320, H: 320}}},
			9102: {ID: 9102, Sizes: []domain.PhotoSize{{Type: "c", W: 320, H: 320}}},
		}},
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	channelPage, handled, err := service.Resolve(ctx, 8001, "https://links.example.test/NewsRoom")
	if err != nil || !handled || channelPage.Type != "telegram_channel" || channelPage.Photo == nil {
		t.Fatalf("channel preview = %+v handled=%v err=%v", channelPage, handled, err)
	}
	invitePage, handled, err := service.Resolve(ctx, 8001, "https://links.example.test/+test_invite_token")
	if err != nil || !handled || invitePage.Type != "telegram_megagroup" || invitePage.Photo == nil || invitePage.SiteName != "TZ" {
		t.Fatalf("invite preview = %+v handled=%v err=%v", invitePage, handled, err)
	}
	channels.found = false
	invalid, handled, err := service.Resolve(ctx, 8001, "https://links.example.test/+test_invite_token")
	if err != nil || !handled || invalid.State != domain.MessageWebPageStateEmpty || invalid.Photo != nil {
		t.Fatalf("invalid invite preview = %+v handled=%v err=%v", invalid, handled, err)
	}
}
