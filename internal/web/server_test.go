package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"

	"telesrv/internal/domain"
)

func TestHandlerServesAndroidAssetLinks(t *testing.T) {
	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/.well-known/assetlinks.json", nil)

	newTestHandler(t, fakeResolver{}, "https://tg.tianze8.cc").ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rr.Code, rr.Body.String())
	}
	if got := rr.Header().Get("Content-Type"); got != "application/json; charset=utf-8" {
		t.Fatalf("Content-Type = %q", got)
	}
	if got := rr.Header().Get("Cache-Control"); got != "public, max-age=3600" {
		t.Fatalf("Cache-Control = %q", got)
	}
	var statements []struct {
		Relation []string `json:"relation"`
		Target   struct {
			Namespace   string   `json:"namespace"`
			PackageName string   `json:"package_name"`
			Fingerprints []string `json:"sha256_cert_fingerprints"`
		} `json:"target"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &statements); err != nil {
		t.Fatalf("invalid assetlinks JSON: %v", err)
	}
	if len(statements) != 1 ||
		len(statements[0].Relation) != 1 ||
		statements[0].Relation[0] != "delegate_permission/common.handle_all_urls" ||
		statements[0].Target.Namespace != "android_app" ||
		statements[0].Target.PackageName != "com.tianze.tz" ||
		len(statements[0].Target.Fingerprints) != 1 ||
		statements[0].Target.Fingerprints[0] != "F7:7C:34:D2:85:28:09:74:BA:8D:19:55:F2:BB:94:74:3A:0A:AC:24:61:6D:97:DF:8B:A6:09:43:78:E0:11:16" {
		t.Fatalf("unexpected assetlinks statement: %+v", statements)
	}
}

func newTestHandler(t *testing.T, resolver StickerSetResolver, publicBaseURL string) http.Handler {
	t.Helper()
	h, err := NewHandler(Config{StickerSets: resolver, PublicBaseURL: publicBaseURL})
	if err != nil {
		t.Fatalf("NewHandler: %v", err)
	}
	return h
}

func newTestHandlerWithPublicPeers(
	t *testing.T,
	resolver StickerSetResolver,
	users UsernameResolver,
	channels PublicChannelResolver,
	privacy AnonymousPrivacyResolver,
	photos ProfilePhotoResolver,
	publicBaseURL string,
) http.Handler {
	t.Helper()
	if privacy == nil {
		privacy = fakeAnonymousPrivacy{}
	}
	h, err := NewHandler(Config{
		StickerSets:   resolver,
		Users:         users,
		Channels:      channels,
		Privacy:       privacy,
		Photos:        photos,
		PublicBaseURL: publicBaseURL,
	})
	if err != nil {
		t.Fatalf("NewHandler: %v", err)
	}
	return h
}

func TestDevStarsCheckoutEmitsFormBoundTelegramCredentials(t *testing.T) {
	h := newTestHandler(t, fakeResolver{}, "https://links.example.test")
	for _, target := range []string{
		"/payments/dev-stars",
		"/payments/dev-stars?form_id=0",
		"/payments/dev-stars?form_id=01",
		"/payments/dev-stars?form_id=not-a-number",
	} {
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, target, nil))
		if rr.Code != http.StatusNotFound {
			t.Fatalf("GET %s status = %d, want 404", target, rr.Code)
		}
	}

	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/payments/dev-stars?form_id=-70001", nil))
	body := rr.Body.String()
	if rr.Code != http.StatusOK || rr.Header().Get("Cache-Control") != "no-store" ||
		!strings.Contains(body, "payment_form_submit") ||
		!strings.Contains(body, "type:'telesrv_dev',form_id:'-70001'") ||
		!strings.Contains(body, "No card, Google Play, App Store, or external payment provider will be charged") {
		t.Fatalf("dev checkout status=%d headers=%v body=%q", rr.Code, rr.Header(), body)
	}
}

type fakeGiftWithdrawals struct {
	value         domain.StarGiftWithdrawal
	found         bool
	completeCalls int
}

type fakeUniqueGifts struct {
	bySlug map[string]domain.UniqueStarGift
	err    error
	calls  int
}

type fakeModerationAppeals struct {
	link        domain.ModerationAppealLink
	found       bool
	resolveErr  error
	appeal      domain.ModerationAppeal
	submitErr   error
	submitCalls int
	submitText  string
}

func (f *fakeModerationAppeals) ResolveAppealLink(_ context.Context, _ string, _ time.Time) (domain.ModerationAppealLink, bool, error) {
	return f.link, f.found, f.resolveErr
}

func (f *fakeModerationAppeals) Appeal(_ context.Context, appealID int64) (domain.ModerationAppeal, bool, error) {
	if f.appeal.ID != appealID {
		return domain.ModerationAppeal{}, false, nil
	}
	return f.appeal, true, nil
}

func (f *fakeModerationAppeals) SubmitAppealLink(_ context.Context, _ string, text string, _ time.Time) (domain.ModerationAppeal, bool, error) {
	f.submitCalls++
	f.submitText = text
	return f.appeal, true, f.submitErr
}

func TestHandlerModerationAppealGetAndIdempotentPost(t *testing.T) {
	now := time.Now().UTC()
	resolver := &fakeModerationAppeals{
		found: true,
		link: domain.ModerationAppealLink{
			ID: 1, CaseID: 2, AppellantUserID: 3,
			TokenHash: [32]byte{1}, ExpiresAt: now.Add(time.Hour),
			CreatedAt: now,
		},
		appeal: domain.ModerationAppeal{
			ID: 4, CaseID: 2, Status: domain.ModerationAppealPending,
		},
	}
	handler, err := NewHandler(Config{
		StickerSets:       fakeResolver{},
		ModerationAppeals: resolver,
		PublicBaseURL:     "https://telesrv.example",
		AppName:           "Telesrv",
	})
	if err != nil {
		t.Fatal(err)
	}
	get := httptest.NewRecorder()
	handler.ServeHTTP(get, httptest.NewRequest(
		http.MethodGet, "/appeal/valid-token", nil,
	))
	if get.Code != http.StatusOK ||
		!strings.Contains(get.Body.String(), "Case #2") ||
		!strings.Contains(get.Body.String(), "Do not include passwords") {
		t.Fatalf("GET status=%d body=%s", get.Code, get.Body.String())
	}
	if got := get.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control=%q", got)
	}
	if got := get.Header().Get("Referrer-Policy"); got != "no-referrer" {
		t.Fatalf("Referrer-Policy=%q", got)
	}

	post := httptest.NewRecorder()
	postRequest := httptest.NewRequest(
		http.MethodPost, "/appeal/valid-token",
		strings.NewReader("appeal_text=+Please+review+this.+"),
	)
	postRequest.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	handler.ServeHTTP(post, postRequest)
	if post.Code != http.StatusOK ||
		!strings.Contains(post.Body.String(), "appeal #4") ||
		resolver.submitCalls != 1 || resolver.submitText != "Please review this." {
		t.Fatalf("POST status=%d calls=%d text=%q body=%s",
			post.Code, resolver.submitCalls, resolver.submitText, post.Body.String())
	}

	resolver.link.AppealID = 4
	retry := httptest.NewRecorder()
	retryRequest := httptest.NewRequest(
		http.MethodPost, "/appeal/valid-token",
		strings.NewReader("appeal_text=must+not+resubmit"),
	)
	retryRequest.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	handler.ServeHTTP(retry, retryRequest)
	if retry.Code != http.StatusOK || resolver.submitCalls != 1 ||
		!strings.Contains(retry.Body.String(), "appeal #4") {
		t.Fatalf("retry status=%d calls=%d body=%s",
			retry.Code, resolver.submitCalls, retry.Body.String())
	}

	resolver.appeal.Status = domain.ModerationAppealGranted
	granted := httptest.NewRecorder()
	handler.ServeHTTP(granted, httptest.NewRequest(
		http.MethodGet, "/appeal/valid-token", nil,
	))
	if granted.Code != http.StatusOK ||
		!strings.Contains(granted.Body.String(), "was granted") {
		t.Fatalf("granted status=%d body=%s", granted.Code, granted.Body.String())
	}
}

func TestHandlerModerationAppealFailsClosed(t *testing.T) {
	resolver := &fakeModerationAppeals{}
	handler, err := NewHandler(Config{
		StickerSets: fakeResolver{}, ModerationAppeals: resolver,
		PublicBaseURL: "https://telesrv.example",
	})
	if err != nil {
		t.Fatal(err)
	}
	missing := httptest.NewRecorder()
	handler.ServeHTTP(missing, httptest.NewRequest(
		http.MethodGet, "/appeal/invalid", nil,
	))
	if missing.Code != http.StatusNotFound {
		t.Fatalf("missing status=%d", missing.Code)
	}

	now := time.Now().UTC()
	resolver.found = true
	resolver.link = domain.ModerationAppealLink{
		ID: 1, CaseID: 2, AppellantUserID: 3,
		TokenHash: [32]byte{1}, ExpiresAt: now.Add(time.Hour), CreatedAt: now,
	}
	resolver.submitErr = domain.ErrModerationCaseConflict
	conflict := httptest.NewRecorder()
	conflictRequest := httptest.NewRequest(
		http.MethodPost, "/appeal/valid",
		strings.NewReader("appeal_text=still+finalizing"),
	)
	conflictRequest.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	handler.ServeHTTP(conflict, conflictRequest)
	if conflict.Code != http.StatusConflict ||
		!strings.Contains(conflict.Body.String(), "still being finalized") {
		t.Fatalf("conflict status=%d body=%s", conflict.Code, conflict.Body.String())
	}
}

func (f *fakeUniqueGifts) UniqueBySlug(_ context.Context, slug string) (domain.UniqueStarGift, bool, error) {
	f.calls++
	if f.err != nil {
		return domain.UniqueStarGift{}, false, f.err
	}
	value, ok := f.bySlug[strings.ToLower(slug)]
	return value, ok, nil
}

func TestHandlerServesUniqueGiftLandingPage(t *testing.T) {
	const slug = "official-5895603153683874485-7"
	resolver := &fakeUniqueGifts{bySlug: map[string]domain.UniqueStarGift{
		slug: {
			ID: 7001, GiftID: 5895603153683874485, Title: "Official Gift", Slug: slug, Num: 7,
			AvailabilityIssued: 7, AvailabilityTotal: 1000,
		},
	}}
	handler, err := NewHandler(Config{
		StickerSets: fakeResolver{}, UniqueGifts: resolver, PublicBaseURL: "http://127.0.0.1:2401",
	})
	if err != nil {
		t.Fatalf("NewHandler: %v", err)
	}
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/nft/"+slug, nil))
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rr.Code, rr.Body.String())
	}
	for _, want := range []string{
		"Official Gift", "Collectible #7", "7/1 000 issued",
		"http://127.0.0.1:2401/nft/" + slug,
		"telesrv://nft?slug=" + slug,
		"tg://nft?slug=" + slug,
		"Open it in the app to view its current details.",
	} {
		if !strings.Contains(rr.Body.String(), want) {
			t.Fatalf("body missing %q:\n%s", want, rr.Body.String())
		}
	}
	if strings.Contains(rr.Body.String(), `window.location.href = "tg://`) {
		t.Fatalf("landing page must not auto-open tg:// and steal official Telegram:\n%s", rr.Body.String())
	}
	if got := rr.Header().Get("Cache-Control"); got != "public, max-age=60, must-revalidate" {
		t.Fatalf("Cache-Control = %q", got)
	}
}

func TestHandlerCanonicalizesUniqueGiftSlug(t *testing.T) {
	const canonical = "Official-Gift-7"
	resolver := &fakeUniqueGifts{bySlug: map[string]domain.UniqueStarGift{
		strings.ToLower(canonical): {ID: 7, GiftID: 70, Slug: canonical, Num: 7},
	}}
	handler, err := NewHandler(Config{
		StickerSets: fakeResolver{}, UniqueGifts: resolver, PublicBaseURL: "https://telesrv.net",
	})
	if err != nil {
		t.Fatalf("NewHandler: %v", err)
	}
	for _, path := range []string{"/nft/official-gift-7", "/nft/" + canonical + "/"} {
		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, path, nil))
		if rr.Code != http.StatusPermanentRedirect || rr.Header().Get("Location") != "https://telesrv.net/nft/"+canonical {
			t.Fatalf("%s status=%d location=%q", path, rr.Code, rr.Header().Get("Location"))
		}
	}
}

func TestHandlerRejectsInvalidMissingAndBrokenUniqueGift(t *testing.T) {
	resolver := &fakeUniqueGifts{bySlug: map[string]domain.UniqueStarGift{
		"broken-1": {ID: 1, GiftID: 2, Slug: "other-1", Num: 1},
	}}
	handler, err := NewHandler(Config{
		StickerSets: fakeResolver{}, UniqueGifts: resolver, PublicBaseURL: "https://telesrv.net",
	})
	if err != nil {
		t.Fatalf("NewHandler: %v", err)
	}
	for _, path := range []string{
		"/nft/missing-1", "/nft/bad!slug", "/nft/%E4%B8%AD%E6%96%87", "/nft/" + strings.Repeat("x", domain.MaxStarGiftSlugBytes+1),
	} {
		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, path, nil))
		if rr.Code != http.StatusNotFound {
			t.Fatalf("%s status=%d, want 404", path, rr.Code)
		}
	}
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/nft/broken-1", nil))
	if rr.Code != http.StatusInternalServerError {
		t.Fatalf("broken aggregate status=%d, want 500", rr.Code)
	}

	resolver.err = errors.New("lookup failed")
	rr = httptest.NewRecorder()
	handler.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/nft/error-1", nil))
	if rr.Code != http.StatusInternalServerError {
		t.Fatalf("lookup error status=%d, want 500", rr.Code)
	}
}

func (f *fakeGiftWithdrawals) ResolveWithdrawal(context.Context, string) (domain.StarGiftWithdrawal, bool, error) {
	return f.value, f.found, nil
}

func (f *fakeGiftWithdrawals) CompleteWithdrawal(_ context.Context, _ string, _ int) (domain.StarGiftWithdrawal, error) {
	f.completeCalls++
	f.value.Status = "completed"
	f.value.Gift.OwnerAddress = "telesrv-owner:test"
	f.value.Gift.GiftAddress = "telesrv-gift:test"
	return f.value, nil
}

func TestHandlerCompletesLocalStarGiftWithdrawal(t *testing.T) {
	resolver := &fakeGiftWithdrawals{found: true, value: domain.StarGiftWithdrawal{
		ProviderRequestID: "safe-token", Status: "pending", ExpiresAt: int(time.Now().Add(time.Minute).Unix()),
		Gift: domain.UniqueStarGift{Title: `<script>alert("x")</script>`, Slug: "gift-1"},
	}}
	handler, err := NewHandler(Config{StickerSets: fakeResolver{}, GiftWithdrawals: resolver,
		PublicBaseURL: "https://telesrv.net", AppName: "telesrv"})
	if err != nil {
		t.Fatalf("NewHandler: %v", err)
	}
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/gift-withdrawal/safe-token", nil))
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), "Complete local export") ||
		strings.Contains(rr.Body.String(), `<script>alert("x")</script>`) {
		t.Fatalf("withdrawal GET status=%d body=%s", rr.Code, rr.Body.String())
	}
	if csp := rr.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "form-action 'self'") {
		t.Fatalf("withdrawal CSP does not allow its same-origin POST form: %q", csp)
	}

	rr = httptest.NewRecorder()
	handler.ServeHTTP(rr, httptest.NewRequest(http.MethodPost, "/gift-withdrawal/safe-token", strings.NewReader("")))
	if rr.Code != http.StatusOK || resolver.completeCalls != 1 || !strings.Contains(rr.Body.String(), "Status: completed") ||
		!strings.Contains(rr.Body.String(), "telesrv-owner:test") || !strings.Contains(rr.Body.String(), "telesrv-gift:test") {
		t.Fatalf("withdrawal POST calls=%d status=%d body=%s", resolver.completeCalls, rr.Code, rr.Body.String())
	}
}

func TestHandlerServesStickerSetLandingPage(t *testing.T) {
	resolver := fakeResolver{
		"fresh_pack": {
			ID:        10,
			ShortName: "fresh_pack",
			Title:     "Fresh Pack",
			Count:     2,
			Kind:      domain.StickerSetKindStickers,
		},
	}
	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/addstickers/fresh_pack", nil)

	newTestHandler(t, resolver, "https://telesrv.net/").ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rr.Code, rr.Body.String())
	}
	body := rr.Body.String()
	for _, want := range []string{
		"Fresh Pack",
		"https://telesrv.net/addstickers/fresh_pack",
		"telesrv://addstickers?set=fresh_pack",
		"tg://addstickers?set=fresh_pack",
		"Files are still fetched by the app through MTProto.",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("body missing %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, `window.location.href = "tg://`) {
		t.Fatalf("landing page must not auto-open tg:// and steal official Telegram:\n%s", body)
	}
	if strings.Contains(body, "/upload/getFile") {
		t.Fatalf("landing page should not expose media download paths:\n%s", body)
	}
}

func TestHandlerServesEmojiLandingPage(t *testing.T) {
	resolver := fakeResolver{
		"emoji_pack": {
			ID:        11,
			ShortName: "emoji_pack",
			Title:     "Emoji Pack",
			Count:     1,
			Kind:      domain.StickerSetKindEmoji,
			Emojis:    true,
		},
	}
	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/addemoji/emoji_pack", nil)

	newTestHandler(t, resolver, "https://example.test/base").ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rr.Code, rr.Body.String())
	}
	body := rr.Body.String()
	for _, want := range []string{
		"custom emoji set",
		"https://example.test/base/addemoji/emoji_pack",
		"telesrv://addemoji?set=emoji_pack",
		"tg://addemoji?set=emoji_pack",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("body missing %q:\n%s", want, body)
		}
	}
}

func TestHandlerServesChatlistLandingPage(t *testing.T) {
	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/addlist/zNhytIbwRwjaC2GH", nil)

	newTestHandler(t, fakeResolver{}, "http://127.0.0.1:2401").ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rr.Code, rr.Body.String())
	}
	body := rr.Body.String()
	for _, want := range []string{
		"Shared Folder",
		"http://127.0.0.1:2401/addlist/zNhytIbwRwjaC2GH",
		"telesrv://addlist?slug=zNhytIbwRwjaC2GH",
		"tg://addlist?slug=zNhytIbwRwjaC2GH",
		"preview and add this shared folder",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("body missing %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, `window.location.href = "tg://`) {
		t.Fatalf("landing page must not auto-open tg:// and steal official Telegram:\n%s", body)
	}
}

func TestHandlerServesBotUsernameLandingPage(t *testing.T) {
	users := fakeUsers{
		"tetrisbot": {
			ID:        1001,
			Username:  "TetrisBot",
			FirstName: "Tetris Bot",
			Bot:       true,
		},
	}
	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/TetrisBot", nil)

	newTestHandlerWithPublicPeers(t, fakeResolver{}, users, nil, nil, nil, "http://127.0.0.1:2401").ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rr.Code, rr.Body.String())
	}
	body := rr.Body.String()
	for _, want := range []string{
		"Tetris Bot",
		"bot",
		"@TetrisBot",
		"http://127.0.0.1:2401/TetrisBot",
		"telesrv://resolve?domain=TetrisBot",
		"tg://resolve?domain=TetrisBot",
		"Start Bot",
		"Open Telesrv to start a chat with this bot.",
		`property="og:title" content="Tetris Bot"`,
		`property="al:android:url" content="telesrv://resolve?domain=TetrisBot"`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("body missing %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, `window.location.href = "tg://`) {
		t.Fatalf("landing page must not auto-open tg:// and steal official Telegram:\n%s", body)
	}
}

func TestHandlerUsesConfiguredClientLinksAndBrand(t *testing.T) {
	h, err := NewHandler(Config{
		StickerSets: fakeResolver{
			"stickers_pack": {ShortName: "stickers_pack", Title: "Stickers", Kind: domain.StickerSetKindStickers},
			"emoji_pack":    {ShortName: "emoji_pack", Title: "Emoji", Kind: domain.StickerSetKindEmoji, Emojis: true},
		},
		Users: fakeUsers{"alice": {ID: 2001, Username: "Alice", FirstName: "Alice"}},
		UniqueGifts: &fakeUniqueGifts{bySlug: map[string]domain.UniqueStarGift{
			"gift-1": {ID: 1, GiftID: 10, Slug: "gift-1", Num: 1},
		}},
		PublicBaseURL: "https://links.example.test",
		AppScheme:     "example-chat",
		AppLinkBase:   "owpg://tenant.example.test",
		WebBaseURL:    "https://web.example.test/client/",
		AppName:       "Example Chat",
	})
	if err != nil {
		t.Fatalf("NewHandler: %v", err)
	}
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/Alice?start=hello", nil))
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rr.Code, rr.Body.String())
	}
	body := rr.Body.String()
	for _, want := range []string{
		"owpg://tenant.example.test/Alice?start=hello",
		"https://web.example.test/client/#?tgaddr=",
		"Example Chat",
		"Open Example Chat to send a message to @Alice.",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("body missing %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "telesrv://") || strings.Contains(body, "https://weba.telesrv.net") {
		t.Fatalf("body contains stale default client link:\n%s", body)
	}
	for _, tc := range []struct {
		path string
		want string
	}{
		{path: "/addstickers/stickers_pack", want: "owpg://tenant.example.test/addstickers?set=stickers_pack"},
		{path: "/addemoji/emoji_pack", want: "owpg://tenant.example.test/addemoji?set=emoji_pack"},
		{path: "/addlist/shared-folder", want: "owpg://tenant.example.test/addlist?slug=shared-folder"},
		{path: "/nft/gift-1", want: "owpg://tenant.example.test/nft?slug=gift-1"},
	} {
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, tc.path, nil))
		if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), tc.want) || !strings.Contains(rr.Body.String(), "Example Chat") {
			t.Fatalf("%s response = %d %q, want configured link %q and brand", tc.path, rr.Code, rr.Body.String(), tc.want)
		}
	}
}

func TestNewHandlerRejectsInvalidClientLinkConfig(t *testing.T) {
	for _, tc := range []struct {
		name string
		cfg  Config
	}{
		{name: "missing sticker resolver", cfg: Config{}},
		{name: "official scheme", cfg: Config{StickerSets: fakeResolver{}, AppScheme: "tg"}},
		{name: "official app link base", cfg: Config{StickerSets: fakeResolver{}, AppLinkBase: "tg://links.example.test"}},
		{name: "app link base path", cfg: Config{StickerSets: fakeResolver{}, AppLinkBase: "owpg://links.example.test/root"}},
		{name: "invalid Web base URL", cfg: Config{StickerSets: fakeResolver{}, WebBaseURL: "file:///tmp/web"}},
		{name: "invalid app name", cfg: Config{StickerSets: fakeResolver{}, AppName: "bad\nname"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := NewHandler(tc.cfg); err == nil {
				t.Fatal("NewHandler succeeded, want error")
			}
		})
	}
}

func TestHandlerServesUserChannelAndSupergroupLandingPages(t *testing.T) {
	users := fakeUsers{
		"alice": {
			ID:         2001,
			AccessHash: 987654321,
			Phone:      "+15551234567",
			Username:   "Alice",
			FirstName:  "Alice",
			LastName:   "Example",
			About:      "Public bio",
			Verified:   true,
			LastSeenAt: 1700000000,
		},
	}
	channels := fakeChannels{
		"newsroom": {
			ID:                3001,
			Username:          "NewsRoom",
			Title:             "News Room",
			About:             "Public channel description",
			Broadcast:         true,
			ParticipantsCount: 12001,
			Verified:          true,
			PhotoID:           301,
		},
		"studygroup": {
			ID:                3002,
			Username:          "StudyGroup",
			Title:             "Study Group",
			About:             "A public supergroup",
			Megagroup:         true,
			ParticipantsCount: 1,
		},
	}
	photos := &fakePhotos{byID: map[int64]domain.Photo{
		301: {ID: 301, Sizes: []domain.PhotoSize{{Kind: domain.PhotoSizeKindDefault, Type: "c", W: 640, H: 640, Size: 12}}},
	}}
	handler := newTestHandlerWithPublicPeers(t, fakeResolver{}, users, channels, nil, photos, "https://telesrv.net")

	for _, tc := range []struct {
		path  string
		wants []string
	}{
		{
			path: "/aLiCe/",
			wants: []string{
				"Alice Example", "Public bio", "@Alice", "Send Message", "Verified",
				"https://telesrv.net/Alice", "telesrv://resolve?domain=Alice", `content="telegram_user"`,
			},
		},
		{
			path: "/NewsRoom",
			wants: []string{
				"News Room", "Public channel description", "12 001 subscribers", "View Channel",
				"https://telesrv.net/NewsRoom", "telesrv://resolve?domain=NewsRoom",
				"/_public/avatar/NewsRoom", `content="telegram_channel"`,
			},
		},
		{
			path: "/StudyGroup",
			wants: []string{
				"Study Group", "A public supergroup", "1 member", "View Group", `content="telegram_megagroup"`,
			},
		},
	} {
		t.Run(tc.path, func(t *testing.T) {
			rr := httptest.NewRecorder()
			handler.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, tc.path, nil))
			if rr.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200; body=%s", rr.Code, rr.Body.String())
			}
			for _, want := range tc.wants {
				if !strings.Contains(rr.Body.String(), want) {
					t.Fatalf("body missing %q:\n%s", want, rr.Body.String())
				}
			}
			if tc.path == "/aLiCe/" && strings.Count(rr.Body.String(), `<p class="username">@Alice</p>`) != 1 {
				t.Fatalf("ordinary user username rendered more than once:\n%s", rr.Body.String())
			}
			if strings.Contains(rr.Body.String(), "+15551234567") || strings.Contains(rr.Body.String(), "987654321") || strings.Contains(rr.Body.String(), "1700000000") {
				t.Fatalf("private protocol fields leaked into page:\n%s", rr.Body.String())
			}
		})
	}
}

func TestHandlerPreservesBoundedResolveQueryAndOverridesDomain(t *testing.T) {
	handler := newTestHandlerWithPublicPeers(t, fakeResolver{}, fakeUsers{
		"tetrisbot": {ID: 2001, Username: "TetrisBot", FirstName: "Tetris", Bot: true},
	}, nil, nil, nil, "https://telesrv.net")
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/TetrisBot?start=hello&ref=campaign&domain=EvilBot", nil))
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rr.Code, rr.Body.String())
	}
	body := rr.Body.String()
	for _, want := range []string{
		"telesrv://resolve?domain=TetrisBot&amp;ref=campaign&amp;start=hello",
		"tg://resolve?domain=TetrisBot&amp;ref=campaign&amp;start=hello",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("body missing sanitized query %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "EvilBot") {
		t.Fatalf("caller-controlled domain leaked into page:\n%s", body)
	}

	for _, target := range []string{
		"/TetrisBot?bad-key=value",
		"/TetrisBot?start=" + strings.Repeat("a", maxPublicLinkValueLen+1),
		"/TetrisBot?" + strings.Repeat("a", maxPublicLinkRawQuery+1),
	} {
		rr = httptest.NewRecorder()
		handler.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, target, nil))
		if rr.Code != http.StatusRequestURITooLong {
			t.Fatalf("%s status = %d, want 414", target, rr.Code)
		}
	}
}

func TestHandlerHonorsAnonymousAboutAndPhotoPrivacy(t *testing.T) {
	const userID int64 = 2001
	photos := &fakePhotos{
		photos: map[photoLookupKey]domain.Photo{
			{ownerType: domain.PeerTypeUser, ownerID: userID, kind: domain.ProfilePhotoKindProfile}: {
				ID: 10, Sizes: []domain.PhotoSize{{Kind: domain.PhotoSizeKindDefault, Type: "c", W: 640, H: 640, Size: 12}},
			},
			{ownerType: domain.PeerTypeUser, ownerID: userID, kind: domain.ProfilePhotoKindFallback}: {
				ID: 11, Sizes: []domain.PhotoSize{{Kind: domain.PhotoSizeKindDefault, Type: "c", W: 640, H: 640, Size: 12}},
			},
		},
	}
	privacy := fakeAnonymousPrivacy{
		domain.PrivacyKeyAbout:        false,
		domain.PrivacyKeyProfilePhoto: false,
	}
	handler := newTestHandlerWithPublicPeers(t, fakeResolver{}, fakeUsers{
		"alice": {ID: userID, Username: "Alice", FirstName: "Alice", About: "private biography"},
	}, nil, privacy, photos, "https://telesrv.net")
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/Alice", nil))
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rr.Code, rr.Body.String())
	}
	body := rr.Body.String()
	if strings.Contains(body, "private biography") || strings.Contains(body, "/10") {
		t.Fatalf("private about or main photo leaked:\n%s", body)
	}
	if strings.Contains(body, "/_public/avatar/Alice") {
		t.Fatalf("privacy-hidden photo leaked through public avatar URL:\n%s", body)
	}
	rr = httptest.NewRecorder()
	handler.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/_public/avatar/Alice", nil))
	if rr.Code != http.StatusNotFound {
		t.Fatalf("guessed privacy-hidden avatar status=%d, want 404", rr.Code)
	}
}

func TestHandlerServesBoundedCurrentAvatarWithETag(t *testing.T) {
	const userID int64 = 2001
	jpeg := []byte{0xff, 0xd8, 0xff, 0xe0, 0x00, 0x10, 'J', 'F', 'I', 'F', 0x00, 0x01}
	photos := &fakePhotos{
		photos: map[photoLookupKey]domain.Photo{
			{ownerType: domain.PeerTypeUser, ownerID: userID, kind: domain.ProfilePhotoKindProfile}: {
				ID: 99, Date: 1700000000,
				Sizes: []domain.PhotoSize{{Kind: domain.PhotoSizeKindDefault, Type: "c", W: 640, H: 640, Size: len(jpeg)}},
			},
		},
		files: map[string]domain.FileChunk{
			"photo:99:c": {Bytes: jpeg, MimeType: "image/jpeg", Total: int64(len(jpeg))},
		},
	}
	handler := newTestHandlerWithPublicPeers(t, fakeResolver{}, fakeUsers{
		"alice": {ID: userID, Username: "Alice", FirstName: "Alice"},
	}, nil, nil, photos, "https://telesrv.net")

	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/_public/avatar/Alice", nil))
	if rr.Code != http.StatusOK || rr.Header().Get("Content-Type") != "image/jpeg" || rr.Body.String() != string(jpeg) {
		t.Fatalf("avatar response status=%d type=%q body=%x", rr.Code, rr.Header().Get("Content-Type"), rr.Body.Bytes())
	}
	if rr.Header().Get("ETag") == "" || rr.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("avatar headers = %+v", rr.Header())
	}
	etag := rr.Header().Get("ETag")
	req := httptest.NewRequest(http.MethodGet, "/_public/avatar/Alice", nil)
	req.Header.Set("If-None-Match", etag)
	rr = httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusNotModified || rr.Body.Len() != 0 {
		t.Fatalf("conditional avatar status=%d body=%x", rr.Code, rr.Body.Bytes())
	}

	for _, path := range []string{"/_public/avatar/Missing", "/_public/avatar/bad-name"} {
		rr = httptest.NewRecorder()
		handler.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, path, nil))
		if rr.Code != http.StatusNotFound {
			t.Fatalf("%s status = %d, want 404", path, rr.Code)
		}
	}
}

func TestHandlerFailsFastForAmbiguousUsernameOwner(t *testing.T) {
	handler := newTestHandlerWithPublicPeers(t, fakeResolver{}, fakeUsers{
		"sharedname": {ID: 2001, Username: "SharedName", FirstName: "User"},
	}, fakeChannels{
		"sharedname": {ID: 3001, Username: "SharedName", Title: "Channel", Broadcast: true},
	}, nil, nil, "https://telesrv.net")
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/SharedName", nil))
	if rr.Code != http.StatusInternalServerError {
		t.Fatalf("ambiguous owner status = %d, want 500", rr.Code)
	}
}

func TestHandlerReturnsTrustedUsernameNotFoundPage(t *testing.T) {
	handler := newTestHandlerWithPublicPeers(t, fakeResolver{}, fakeUsers{}, fakeChannels{}, nil, nil, "https://telesrv.net")
	for _, path := range []string{"/MissingName", "/bad-name", "/Nope"} {
		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, path, nil))
		if rr.Code != http.StatusNotFound || !strings.Contains(rr.Body.String(), "Username not found") || !strings.Contains(rr.Body.String(), "noindex,nofollow") {
			t.Fatalf("%s status=%d body=%s", path, rr.Code, rr.Body.String())
		}
		if strings.Contains(rr.Body.String(), "telesrv://resolve") {
			t.Fatalf("not-found page contains a fabricated app link: %s", rr.Body.String())
		}
		if rr.Header().Get("Content-Security-Policy") == "" || rr.Header().Get("X-Frame-Options") != "DENY" {
			t.Fatalf("not-found security headers = %+v", rr.Header())
		}
	}
}

func TestHandlerServesPrivateInviteRichPreviewAndControlledAvatar(t *testing.T) {
	const hash = "test_invite_token"
	jpeg := []byte{0xff, 0xd8, 0xff, 0xdb, 0x00, 0x43, 0x00, 0xff, 0xd9}
	invites := &fakeInvites{entries: map[string]fakeInviteEntry{
		hash: {
			channel: domain.Channel{
				ID: 5101, Title: `Study <script>alert("x")</script>`, About: "Welcome to the study group",
				Megagroup: true, ParticipantsCount: 8, PhotoID: 6101,
			},
			invite: domain.ChannelInvite{},
		},
	}}
	photos := &fakePhotos{
		byID: map[int64]domain.Photo{
			6101: {ID: 6101, Sizes: []domain.PhotoSize{{Kind: domain.PhotoSizeKindDefault, Type: "c", W: 640, H: 640, Size: len(jpeg)}}},
		},
		files: map[string]domain.FileChunk{
			"photo:6101:c": {Bytes: jpeg, MimeType: "image/jpeg", Total: int64(len(jpeg))},
		},
	}
	handler, err := NewHandler(Config{
		StickerSets: fakeResolver{}, PublicBaseURL: "https://tg.example.test", AppScheme: "tz", AppName: "TZ",
		Invites: invites, Photos: photos,
	})
	if err != nil {
		t.Fatalf("NewHandler: %v", err)
	}

	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/+"+hash, nil))
	if rr.Code != http.StatusOK || rr.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatalf("invite page status=%d cache=%q body=%s", rr.Code, rr.Header().Get("Cache-Control"), rr.Body.String())
	}
	body := rr.Body.String()
	for _, want := range []string{`content="telegram_megagroup"`, `content="TZ"`, "Welcome to the study group", "View Group", `content="?preview=avatar"`, "&lt;script&gt;"} {
		if !strings.Contains(body, want) {
			t.Fatalf("invite page missing %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, hash) || strings.Contains(body, `<script>alert("x")</script>`) || strings.Contains(body, "6101") {
		t.Fatalf("invite credential, raw HTML, or internal id leaked into body:\n%s", body)
	}

	rr = httptest.NewRecorder()
	handler.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/+"+hash+"?preview=avatar", nil))
	if rr.Code != http.StatusOK || rr.Header().Get("Content-Type") != "image/jpeg" || rr.Header().Get("Cache-Control") != "private, no-store" || rr.Body.String() != string(jpeg) {
		t.Fatalf("invite avatar status=%d type=%q cache=%q body=%x", rr.Code, rr.Header().Get("Content-Type"), rr.Header().Get("Cache-Control"), rr.Body.Bytes())
	}
	photoCalls := photos.getPhotoCalls
	delete(invites.entries, hash)
	rr = httptest.NewRecorder()
	handler.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/+"+hash+"?preview=avatar", nil))
	if rr.Code != http.StatusNotFound || photos.getPhotoCalls != photoCalls || strings.Contains(rr.Body.String(), hash) {
		t.Fatalf("revoked avatar status=%d photoCalls=%d/%d body=%q", rr.Code, photos.getPhotoCalls, photoCalls, rr.Body.String())
	}
}

func TestHandlerInviteWithoutPhotoAndUnsafeMime(t *testing.T) {
	const hash = "test_invite_token"
	invites := &fakeInvites{entries: map[string]fakeInviteEntry{
		hash: {channel: domain.Channel{ID: 5201, Title: "No Photo Group", Megagroup: true}},
	}}
	photos := &fakePhotos{}
	handler, err := NewHandler(Config{StickerSets: fakeResolver{}, PublicBaseURL: "https://tg.example.test", AppScheme: "tz", AppName: "TZ", Invites: invites, Photos: photos})
	if err != nil {
		t.Fatalf("NewHandler: %v", err)
	}
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/+"+hash, nil))
	if rr.Code != http.StatusOK || strings.Contains(rr.Body.String(), "og:image") {
		t.Fatalf("no-photo invite status=%d body=%s", rr.Code, rr.Body.String())
	}
	rr = httptest.NewRecorder()
	handler.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/+"+hash+"?preview=avatar", nil))
	if rr.Code != http.StatusNotFound {
		t.Fatalf("no-photo avatar status=%d, want 404", rr.Code)
	}

	invites.entries[hash] = fakeInviteEntry{channel: domain.Channel{ID: 5202, Title: "Unsafe Photo Group", Megagroup: true, PhotoID: 6202}}
	unsafe := []byte("<html>not image")
	photos.byID = map[int64]domain.Photo{6202: {ID: 6202, Sizes: []domain.PhotoSize{{Type: "c", W: 64, H: 64, Size: 18}}}}
	photos.files = map[string]domain.FileChunk{"photo:6202:c": {Bytes: unsafe, MimeType: "text/html", Total: int64(len(unsafe))}}
	rr = httptest.NewRecorder()
	handler.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/+"+hash+"?preview=avatar", nil))
	if rr.Code != http.StatusNotFound || strings.Contains(rr.Body.String(), hash) {
		t.Fatalf("unsafe avatar status=%d body=%q", rr.Code, rr.Body.String())
	}
}

func TestHandlerNeverLogsInviteCredential(t *testing.T) {
	const hash = "test_invite_token"
	core, logs := observer.New(zapcore.DebugLevel)
	handler, err := newHandler(Config{
		StickerSets: fakeResolver{}, PublicBaseURL: "https://tg.example.test", AppScheme: "tz", AppName: "TZ",
		Invites: errorInvites{},
	}, zap.New(core))
	if err != nil {
		t.Fatalf("newHandler: %v", err)
	}
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/+"+hash, nil))
	if rr.Code != http.StatusInternalServerError {
		t.Fatalf("status=%d, want 500", rr.Code)
	}
	for _, entry := range logs.All() {
		if strings.Contains(entry.Message, hash) || strings.Contains(fmt.Sprint(entry.ContextMap()["error"]), hash) {
			t.Fatalf("invite credential leaked into log entry: %+v", entry)
		}
	}
}

func TestPublicAvatarRejectsOversizedOrUnsafeBlob(t *testing.T) {
	const userID int64 = 2001
	photo := domain.Photo{
		ID:    99,
		Sizes: []domain.PhotoSize{{Kind: domain.PhotoSizeKindDefault, Type: "c", W: 640, H: 640, Size: 12}},
	}
	for _, tc := range []struct {
		name  string
		chunk domain.FileChunk
	}{
		{name: "oversized", chunk: domain.FileChunk{Bytes: []byte("x"), MimeType: "image/jpeg", Total: maxPublicAvatarBytes + 1}},
		{name: "unsafe mime", chunk: domain.FileChunk{Bytes: []byte("<svg></svg>"), MimeType: "image/svg+xml", Total: int64(len("<svg></svg>"))}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			photos := &fakePhotos{
				photos: map[photoLookupKey]domain.Photo{
					{ownerType: domain.PeerTypeUser, ownerID: userID, kind: domain.ProfilePhotoKindProfile}: photo,
				},
				files: map[string]domain.FileChunk{"photo:99:c": tc.chunk},
			}
			handler := newTestHandlerWithPublicPeers(t, fakeResolver{}, fakeUsers{
				"alice": {ID: userID, Username: "Alice", FirstName: "Alice"},
			}, nil, nil, photos, "https://telesrv.net")
			rr := httptest.NewRecorder()
			handler.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/_public/avatar/Alice", nil))
			if rr.Code != http.StatusNotFound {
				t.Fatalf("status = %d, want 404; body=%s", rr.Code, rr.Body.String())
			}
		})
	}
}

func TestHandlerRedirectsMismatchedKindToCanonicalURL(t *testing.T) {
	resolver := fakeResolver{
		"emoji_pack": {
			ID:        11,
			ShortName: "emoji_pack",
			Title:     "Emoji Pack",
			Kind:      domain.StickerSetKindEmoji,
			Emojis:    true,
		},
	}
	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/addstickers/emoji_pack", nil)

	newTestHandler(t, resolver, "https://telesrv.net").ServeHTTP(rr, req)

	if rr.Code != http.StatusPermanentRedirect {
		t.Fatalf("status = %d, want 308; body=%s", rr.Code, rr.Body.String())
	}
	if got, want := rr.Header().Get("Location"), "https://telesrv.net/addemoji/emoji_pack"; got != want {
		t.Fatalf("Location = %q, want %q", got, want)
	}
}

func TestHandlerNotFoundForMissingOrInvalidShortName(t *testing.T) {
	handler := newTestHandlerWithPublicPeers(t, fakeResolver{}, fakeUsers{
		"alice": {
			ID:        2001,
			Username:  "Alice",
			FirstName: "Alice",
		},
	}, nil, nil, nil, "https://telesrv.net")
	for _, path := range []string{
		"/addstickers/missing_pack",
		"/addstickers/bad-name",
		"/addemoji/%E4%B8%AD%E6%96%87",
		"/addlist/bad!slug",
		"/addlist/%E4%B8%AD%E6%96%87",
		"/MissingBot",
		"/bad-name-bot",
		"/1stBot",
	} {
		rr := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, path, nil)
		handler.ServeHTTP(rr, req)
		if rr.Code != http.StatusNotFound {
			t.Fatalf("%s status = %d, want 404", path, rr.Code)
		}
	}
}

func TestHandlerLookupErrorIsInternalServerError(t *testing.T) {
	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/addstickers/fresh_pack", nil)

	newTestHandler(t, errorResolver{}, "https://telesrv.net").ServeHTTP(rr, req)

	if rr.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rr.Code)
	}
}

type fakeResolver map[string]domain.StickerSet

func (f fakeResolver) ResolveStickerSet(_ context.Context, ref domain.StickerSetRef) (domain.StickerSet, []domain.Document, bool, error) {
	set, ok := f[ref.ShortName]
	if !ok {
		return domain.StickerSet{}, nil, false, nil
	}
	docs := make([]domain.Document, set.Count)
	return set, docs, true, nil
}

type errorResolver struct{}

func (errorResolver) ResolveStickerSet(context.Context, domain.StickerSetRef) (domain.StickerSet, []domain.Document, bool, error) {
	return domain.StickerSet{}, nil, false, errors.New("boom")
}

type fakeUsers map[string]domain.User

func (f fakeUsers) ByUsername(_ context.Context, username string) (domain.User, bool, error) {
	u, ok := f[strings.ToLower(strings.TrimPrefix(username, "@"))]
	return u, ok, nil
}

type fakeChannels map[string]domain.Channel

func (f fakeChannels) ResolvePublicChannelUsername(_ context.Context, _ int64, username string) (domain.Channel, bool, error) {
	ch, ok := f[strings.ToLower(strings.TrimPrefix(username, "@"))]
	return ch, ok, nil
}

type fakeInviteEntry struct {
	channel domain.Channel
	invite  domain.ChannelInvite
}

type fakeInvites struct {
	entries map[string]fakeInviteEntry
}

type errorInvites struct{}

func (errorInvites) ResolvePublicInvite(_ context.Context, hash string, _ int) (domain.Channel, domain.ChannelInvite, bool, error) {
	return domain.Channel{}, domain.ChannelInvite{}, false, errors.New("lookup unavailable for " + hash)
}

func (f *fakeInvites) ResolvePublicInvite(_ context.Context, hash string, _ int) (domain.Channel, domain.ChannelInvite, bool, error) {
	entry, ok := f.entries[hash]
	return entry.channel, entry.invite, ok, nil
}

type fakeAnonymousPrivacy map[domain.PrivacyKey]bool

func (f fakeAnonymousPrivacy) CanSeeAnonymous(_ context.Context, _ int64, key domain.PrivacyKey) (bool, error) {
	visible, ok := f[key]
	if !ok {
		return true, nil
	}
	return visible, nil
}

type photoLookupKey struct {
	ownerType domain.PeerType
	ownerID   int64
	kind      domain.ProfilePhotoKind
}

type fakePhotos struct {
	photos        map[photoLookupKey]domain.Photo
	byID          map[int64]domain.Photo
	files         map[string]domain.FileChunk
	getPhotoCalls int
}

func (f *fakePhotos) CurrentProfilePhotoKind(_ context.Context, ownerType domain.PeerType, ownerID int64, kind domain.ProfilePhotoKind) (domain.Photo, bool, error) {
	photo, ok := f.photos[photoLookupKey{ownerType: ownerType, ownerID: ownerID, kind: kind}]
	return photo, ok, nil
}

func (f *fakePhotos) GetPhoto(_ context.Context, id int64) (domain.Photo, bool, error) {
	f.getPhotoCalls++
	photo, ok := f.byID[id]
	return photo, ok, nil
}

func (f *fakePhotos) GetFile(_ context.Context, req domain.FileDownloadRequest) (domain.FileChunk, bool, error) {
	chunk, ok := f.files[req.LocationKey]
	return chunk, ok, nil
}
