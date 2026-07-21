// Package linkpreview resolves telesrv-owned public links without crossing the
// public HTTP boundary. Results are deliberately uncached because invite state,
// username ownership, privacy rules, contacts, and blocklists can all change.
package linkpreview

import (
	"context"
	"fmt"
	"hash/fnv"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"telesrv/internal/domain"
	"telesrv/internal/links"
)

type UserResolver interface {
	ByUsername(ctx context.Context, username string) (domain.User, bool, error)
}

type ChannelResolver interface {
	ResolvePublicChannelUsername(ctx context.Context, viewerUserID int64, username string) (domain.Channel, bool, error)
	ResolvePublicInvite(ctx context.Context, hash string, date int) (domain.Channel, domain.ChannelInvite, bool, error)
}

type PrivacyEvaluator interface {
	CanSee(ctx context.Context, ownerUserID, viewerUserID int64, key domain.PrivacyKey) (bool, error)
	CanSeeAnonymous(ctx context.Context, ownerUserID int64, key domain.PrivacyKey) (bool, error)
}

type BlockChecker interface {
	IsBlocked(ctx context.Context, userID, blockedUserID int64) (bool, error)
}

type PhotoResolver interface {
	CurrentProfilePhotoKind(ctx context.Context, ownerType domain.PeerType, ownerID int64, kind domain.ProfilePhotoKind) (domain.Photo, bool, error)
	GetPhoto(ctx context.Context, id int64) (domain.Photo, bool, error)
}

type Config struct {
	PublicBaseURL string
	AppName       string
	Users         UserResolver
	Channels      ChannelResolver
	Privacy       PrivacyEvaluator
	Blocks        BlockChecker
	Photos        PhotoResolver
}

type Service struct {
	baseURL  *url.URL
	appName  string
	users    UserResolver
	channels ChannelResolver
	privacy  PrivacyEvaluator
	blocks   BlockChecker
	photos   PhotoResolver
}

func New(cfg Config) (*Service, error) {
	base, err := links.ValidateBaseURL(cfg.PublicBaseURL)
	if err != nil {
		return nil, fmt.Errorf("public base URL: %w", err)
	}
	appName, err := links.ValidateAppName(cfg.AppName)
	if err != nil {
		return nil, fmt.Errorf("app name: %w", err)
	}
	u, err := url.Parse(base)
	if err != nil {
		return nil, fmt.Errorf("parse public base URL: %w", err)
	}
	return &Service{
		baseURL:  u,
		appName:  appName,
		users:    cfg.Users,
		channels: cfg.Channels,
		privacy:  cfg.Privacy,
		blocks:   cfg.Blocks,
		photos:   cfg.Photos,
	}, nil
}

// Resolve returns handled=false only when rawURL is not a supported first-party
// public link. A supported but invalid/private link is handled as an empty page,
// preventing fallback to a generic Nginx landing page.
func (s *Service) Resolve(ctx context.Context, viewerUserID int64, rawURL string) (domain.MessageWebPage, bool, error) {
	normalized, ok := domain.NormalizeWebPageURL(rawURL)
	if !ok || s == nil || s.baseURL == nil {
		return domain.MessageWebPage{}, false, nil
	}
	u, err := url.Parse(normalized)
	if err != nil || !sameOrigin(u, s.baseURL) {
		return domain.MessageWebPage{}, false, nil
	}
	relative, ok := relativePublicPath(u, s.baseURL)
	if !ok {
		return domain.MessageWebPage{}, false, nil
	}
	urlHash := domain.WebPageURLHash(normalized)
	if strings.HasPrefix(relative, "+") {
		if u.RawQuery != "" || strings.Contains(relative, "/") {
			return emptyPage(normalized, urlHash), true, nil
		}
		return s.resolveInvite(ctx, normalized, urlHash, strings.TrimPrefix(relative, "+"))
	}
	if strings.Contains(relative, "/") || !validUsername(relative) {
		return domain.MessageWebPage{}, false, nil
	}
	return s.resolveUsername(ctx, viewerUserID, normalized, urlHash, relative)
}

func (s *Service) resolveInvite(ctx context.Context, normalized string, urlHash int64, hash string) (domain.MessageWebPage, bool, error) {
	if s.channels == nil || !validInviteHash(hash) {
		return emptyPage(normalized, urlHash), true, nil
	}
	channel, invite, found, err := s.channels.ResolvePublicInvite(ctx, hash, 0)
	if err != nil {
		return domain.MessageWebPage{}, true, err
	}
	if !found || !validChannel(channel) {
		return emptyPage(normalized, urlHash), true, nil
	}
	description := inviteDescription(s.appName, channel)
	page := donePage(normalized, urlHash, inviteType(channel, invite), s.appName, strings.TrimSpace(channel.Title), description)
	if s.photos != nil && channel.PhotoID != 0 {
		photo, found, err := s.photos.GetPhoto(ctx, channel.PhotoID)
		if err != nil {
			return domain.MessageWebPage{}, true, err
		}
		if found && photo.ID == channel.PhotoID {
			page.Photo = domain.ClonePhotoPtr(&photo)
			page.HasLargeMedia = true
			page.Hash = contentHash(page)
		}
	}
	return page, true, nil
}

func (s *Service) resolveUsername(ctx context.Context, viewerUserID int64, normalized string, urlHash int64, username string) (domain.MessageWebPage, bool, error) {
	var user domain.User
	var channel domain.Channel
	var userFound, channelFound bool
	var err error
	if s.users != nil {
		user, userFound, err = s.users.ByUsername(ctx, username)
		if err != nil {
			return domain.MessageWebPage{}, true, err
		}
	}
	if s.channels != nil {
		channel, channelFound, err = s.channels.ResolvePublicChannelUsername(ctx, 0, username)
		if err != nil {
			return domain.MessageWebPage{}, true, err
		}
	}
	if userFound && channelFound {
		return domain.MessageWebPage{}, true, fmt.Errorf("public username has multiple owners")
	}
	if userFound {
		return s.userPage(ctx, viewerUserID, normalized, urlHash, username, user)
	}
	if channelFound {
		return s.channelPage(ctx, normalized, urlHash, username, channel)
	}
	return emptyPage(normalized, urlHash), true, nil
}

func (s *Service) userPage(ctx context.Context, viewerUserID int64, normalized string, urlHash int64, requested string, user domain.User) (domain.MessageWebPage, bool, error) {
	if user.ID == 0 || !strings.EqualFold(strings.TrimSpace(user.Username), requested) || !validUsername(user.Username) {
		return emptyPage(normalized, urlHash), true, nil
	}
	title := strings.TrimSpace(user.FirstName + " " + user.LastName)
	if title == "" {
		title = user.Username
	}
	if !validPublicText(title, user.About) {
		return emptyPage(normalized, urlHash), true, nil
	}
	about := ""
	if user.Bot {
		about = strings.TrimSpace(user.About)
	} else if s.privacy != nil {
		visible, err := s.privacy.CanSeeAnonymous(ctx, user.ID, domain.PrivacyKeyAbout)
		if err != nil {
			return domain.MessageWebPage{}, true, err
		}
		if visible {
			about = strings.TrimSpace(user.About)
		}
	}
	if about == "" {
		about = "Open " + s.appName + " to send a message to @" + user.Username + "."
	}
	pageType := "telegram_user"
	if user.Bot {
		pageType = "telegram_bot"
	}
	page := donePage(normalized, urlHash, pageType, s.appName, title, about)
	allowed, err := s.userPhotoAllowed(ctx, viewerUserID, user)
	if err != nil {
		return domain.MessageWebPage{}, true, err
	}
	if allowed && s.photos != nil {
		photo, found, err := s.photos.CurrentProfilePhotoKind(ctx, domain.PeerTypeUser, user.ID, domain.ProfilePhotoKindProfile)
		if err != nil {
			return domain.MessageWebPage{}, true, err
		}
		if found && photo.ID != 0 {
			page.Photo = domain.ClonePhotoPtr(&photo)
			page.HasLargeMedia = true
			page.Hash = contentHash(page)
		}
	}
	return page, true, nil
}

func (s *Service) userPhotoAllowed(ctx context.Context, viewerUserID int64, user domain.User) (bool, error) {
	if user.Bot {
		return true, nil
	}
	if s.privacy == nil {
		return false, nil
	}
	if viewerUserID == 0 {
		return s.privacy.CanSeeAnonymous(ctx, user.ID, domain.PrivacyKeyProfilePhoto)
	}
	if s.blocks == nil {
		return false, nil
	}
	blocked, err := s.blocks.IsBlocked(ctx, viewerUserID, user.ID)
	if err != nil || blocked {
		return false, err
	}
	blocked, err = s.blocks.IsBlocked(ctx, user.ID, viewerUserID)
	if err != nil || blocked {
		return false, err
	}
	return s.privacy.CanSee(ctx, user.ID, viewerUserID, domain.PrivacyKeyProfilePhoto)
}

func (s *Service) channelPage(ctx context.Context, normalized string, urlHash int64, requested string, channel domain.Channel) (domain.MessageWebPage, bool, error) {
	if !validChannel(channel) || !strings.EqualFold(strings.TrimSpace(channel.Username), requested) || !validUsername(channel.Username) || !validPublicText(channel.Title, channel.About) {
		return emptyPage(normalized, urlHash), true, nil
	}
	pageType := "telegram_channel"
	if channel.Megagroup {
		pageType = "telegram_megagroup"
	}
	description := strings.TrimSpace(channel.About)
	if description == "" {
		description = inviteDescription(s.appName, channel)
	}
	page := donePage(normalized, urlHash, pageType, s.appName, strings.TrimSpace(channel.Title), description)
	if s.photos != nil && channel.PhotoID != 0 {
		photo, found, err := s.photos.GetPhoto(ctx, channel.PhotoID)
		if err != nil {
			return domain.MessageWebPage{}, true, err
		}
		if found && photo.ID == channel.PhotoID {
			page.Photo = domain.ClonePhotoPtr(&photo)
			page.HasLargeMedia = true
			page.Hash = contentHash(page)
		}
	}
	return page, true, nil
}

func donePage(raw string, id int64, pageType, siteName, title, description string) domain.MessageWebPage {
	u, _ := url.Parse(raw)
	page := domain.MessageWebPage{
		State:       domain.MessageWebPageStateDone,
		ID:          id,
		URL:         raw,
		DisplayURL:  strings.TrimPrefix(u.Host, "www."),
		Type:        pageType,
		SiteName:    siteName,
		Title:       title,
		Description: description,
	}
	page.Hash = contentHash(page)
	return page
}

func emptyPage(raw string, id int64) domain.MessageWebPage {
	return domain.MessageWebPage{State: domain.MessageWebPageStateEmpty, ID: id, URL: raw}
}

func contentHash(page domain.MessageWebPage) int {
	h := fnv.New32a()
	for _, value := range []string{page.URL, page.Title, page.Description, page.SiteName, page.Author, page.Type} {
		_, _ = h.Write([]byte(value))
		_, _ = h.Write([]byte{0})
	}
	if page.Photo != nil {
		_, _ = h.Write([]byte(strconv.FormatInt(page.Photo.ID, 10)))
	}
	return int(h.Sum32() & 0x7fffffff)
}

func sameOrigin(a, b *url.URL) bool {
	return strings.EqualFold(a.Scheme, b.Scheme) && strings.EqualFold(a.Host, b.Host)
}

func relativePublicPath(u, base *url.URL) (string, bool) {
	basePath := strings.TrimRight(base.EscapedPath(), "/")
	path := u.EscapedPath()
	if basePath != "" {
		if !strings.HasPrefix(path, basePath+"/") {
			return "", false
		}
		path = strings.TrimPrefix(path, basePath)
	}
	path = strings.TrimPrefix(path, "/")
	decoded, err := url.PathUnescape(path)
	return decoded, err == nil && decoded != ""
}

func validUsername(username string) bool {
	if len(username) < 5 || len(username) > 32 {
		return false
	}
	for i, r := range username {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || r == '_' || (r >= '0' && r <= '9' && i > 0) {
			continue
		}
		return false
	}
	return true
}

func validInviteHash(hash string) bool {
	if hash == "" || len(hash) > 256 {
		return false
	}
	for _, r := range hash {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' || r == '.' {
			continue
		}
		return false
	}
	return true
}

func validChannel(channel domain.Channel) bool {
	return channel.ID != 0 && !channel.Deleted && channel.ParticipantsCount >= 0 && (channel.Broadcast || channel.Megagroup) && strings.TrimSpace(channel.Title) != ""
}

func validPublicText(title, about string) bool {
	return strings.TrimSpace(title) != "" && utf8.RuneCountInString(title) <= 256 && utf8.RuneCountInString(about) <= 4096
}

func inviteType(channel domain.Channel, invite domain.ChannelInvite) string {
	if channel.Broadcast && !channel.Megagroup {
		if invite.RequestNeeded {
			return "telegram_channel_request"
		}
		return "telegram_channel"
	}
	if invite.RequestNeeded {
		return "telegram_megagroup_request"
	}
	return "telegram_megagroup"
}

func inviteDescription(appName string, channel domain.Channel) string {
	kind := "group"
	if channel.Broadcast && !channel.Megagroup {
		kind = "channel"
	}
	description := "You are invited to join this " + kind + " on " + appName + "."
	if about := strings.TrimSpace(channel.About); about != "" {
		description += "\n\n" + about
	}
	return description
}
