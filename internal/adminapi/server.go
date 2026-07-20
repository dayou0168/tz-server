package adminapi

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"go.uber.org/zap"

	"telesrv/internal/admin"
	"telesrv/internal/domain"
)

type Config struct {
	Addr  string
	Token string
}

type Service interface {
	CreateAccount(ctx context.Context, req admin.CreateAccountRequest) (admin.CommandResult, error)
	SetAccountFrozen(ctx context.Context, req admin.SetAccountFrozenRequest) (admin.CommandResult, error)
	GrantPremium(ctx context.Context, req admin.GrantPremiumRequest) (admin.CommandResult, error)
	GrantStars(ctx context.Context, req admin.GrantStarsRequest) (admin.CommandResult, error)
	SetVerified(ctx context.Context, req admin.SetVerifiedRequest) (admin.CommandResult, error)
	SetChannelVerified(ctx context.Context, req admin.SetChannelVerifiedRequest) (admin.CommandResult, error)
	RevokeSessions(ctx context.Context, req admin.RevokeSessionsRequest) (admin.CommandResult, error)
	DeletePrivateMessages(ctx context.Context, req admin.DeletePrivateMessagesRequest) (admin.CommandResult, error)
	DeletePrivateHistory(ctx context.Context, req admin.DeletePrivateHistoryRequest) (admin.CommandResult, error)
	DeleteChannelMessages(ctx context.Context, req admin.DeleteChannelMessagesRequest) (admin.CommandResult, error)
	DeleteChannelHistory(ctx context.Context, req admin.DeleteChannelHistoryRequest) (admin.CommandResult, error)
	ListPrivateConversations(ctx context.Context, filter admin.PrivateRecordFilter) (admin.PrivateConversationPage, error)
	ListPrivateMessageRecords(ctx context.Context, filter admin.PrivateRecordFilter) (admin.PrivateMessagePage, error)
	CreateExport(ctx context.Context, req admin.ExportRequest) (admin.ExportResult, error)
	GetExport(ctx context.Context, exportID string) (admin.ExportResult, bool, error)
	DownloadExport(ctx context.Context, exportID string) ([]byte, admin.ExportResult, bool, error)
	PurgePrivateHistory(ctx context.Context, req admin.PurgePrivateHistoryRequest) (admin.CommandResult, error)
	PurgeChannelHistory(ctx context.Context, req admin.PurgeChannelHistoryRequest) (admin.CommandResult, error)
	ImportStarGift(ctx context.Context, req admin.ImportStarGiftRequest) (admin.CommandResult, error)
	PublishStarGiftCollectibles(ctx context.Context, req admin.PublishStarGiftCollectiblesRequest) (admin.CommandResult, error)
	SetStarGiftEnabled(ctx context.Context, req admin.SetStarGiftEnabledRequest) (admin.CommandResult, error)
	SetStarGiftSortOrder(ctx context.Context, req admin.SetStarGiftSortOrderRequest) (admin.CommandResult, error)
	StarGiftAnimation(ctx context.Context, giftID int64) ([]byte, bool, error)
	StarGiftCollectibles(ctx context.Context, giftID int64) (domain.StarGiftUpgradePreview, bool, error)
	StarGiftCollectibleAnimation(ctx context.Context, giftID int64, kind domain.StarGiftCollectibleAttributeKind, attributeID int64) ([]byte, bool, error)
}

type accountPasswordService interface {
	ResetAccountPassword(ctx context.Context, req admin.ResetAccountPasswordRequest) (admin.CommandResult, error)
}

func Start(ctx context.Context, cfg Config, svc Service, log *zap.Logger) (*http.Server, error) {
	cfg.Addr = strings.TrimSpace(cfg.Addr)
	if cfg.Addr == "" {
		return nil, nil
	}
	if strings.TrimSpace(cfg.Token) == "" {
		return nil, fmt.Errorf("TELESRV_ADMIN_API_TOKEN is required when TELESRV_ADMIN_API_ADDR is set")
	}
	if svc == nil {
		return nil, fmt.Errorf("admin api service is nil")
	}
	if log == nil {
		log = zap.NewNop()
	}
	server := &Server{token: cfg.Token, svc: svc, log: log}
	httpServer := &http.Server{
		Addr:              cfg.Addr,
		Handler:           server.routes(),
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() {
		log.Info("Admin API 已启用", zap.String("addr", cfg.Addr))
		if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Warn("Admin API 退出", zap.Error(err))
		}
	}()
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = httpServer.Shutdown(shutdownCtx)
	}()
	return httpServer, nil
}

type Server struct {
	token string
	svc   Service
	log   *zap.Logger
}

type commandReplayService interface {
	ReplayCommand(ctx context.Context, commandID, action string, request any) (admin.CommandResult, bool, error)
}

type confirmationFactsService interface {
	ConfirmationFacts(ctx context.Context, action string, request any) (any, error)
}

func (s *Server) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("POST /v1/accounts/set-frozen", s.authenticated(s.handleSetAccountFrozen))
	mux.HandleFunc("POST /v1/accounts/create/preview", s.authenticated(s.handleCreateAccountPreview))
	mux.HandleFunc("POST /v1/accounts/create/execute", s.authenticated(s.handleCreateAccountExecute))
	mux.HandleFunc("POST /v1/accounts/password/reset/preview", s.authenticated(s.handleResetAccountPasswordPreview))
	mux.HandleFunc("POST /v1/accounts/password/reset/execute", s.authenticated(s.handleResetAccountPasswordExecute))
	mux.HandleFunc("GET /v1/registration-policy", s.authenticated(s.handleRegistrationPolicy))
	mux.HandleFunc("POST /v1/accounts/grant-premium", s.authenticated(s.handleGrantPremium))
	mux.HandleFunc("POST /v1/accounts/grant-stars", s.authenticated(s.handleGrantStars))
	mux.HandleFunc("POST /v1/accounts/set-verified", s.authenticated(s.handleSetVerified))
	mux.HandleFunc("POST /v1/accounts/revoke-sessions", s.authenticated(s.handleRevokeSessions))
	mux.HandleFunc("POST /v1/channels/set-verified", s.authenticated(s.handleSetChannelVerified))
	mux.HandleFunc("POST /v1/messages/delete", s.authenticated(s.handleDeleteMessages))
	mux.HandleFunc("POST /v1/messages/delete-history", s.authenticated(s.handleDeleteHistory))
	mux.HandleFunc("POST /v1/private/messages/delete/preview", s.authenticated(s.handlePrivateMessagesDeletePreview))
	mux.HandleFunc("POST /v1/private/messages/delete/execute", s.authenticated(s.handlePrivateMessagesDeleteExecute))
	mux.HandleFunc("POST /v1/private/history/delete/preview", s.authenticated(s.handlePrivateHistoryDeletePreview))
	mux.HandleFunc("POST /v1/private/history/delete/execute", s.authenticated(s.handlePrivateHistoryDeleteExecute))
	mux.HandleFunc("POST /v1/channels/messages/delete/preview", s.authenticated(s.handleChannelMessagesDeletePreview))
	mux.HandleFunc("POST /v1/channels/messages/delete/execute", s.authenticated(s.handleChannelMessagesDeleteExecute))
	mux.HandleFunc("POST /v1/channels/history/delete/preview", s.authenticated(s.handleChannelHistoryDeletePreview))
	mux.HandleFunc("POST /v1/channels/history/delete/execute", s.authenticated(s.handleChannelHistoryDeleteExecute))
	mux.HandleFunc("GET /v1/private/conversations", s.authenticated(s.handlePrivateConversations))
	mux.HandleFunc("GET /v1/private/messages", s.authenticated(s.handlePrivateMessageRecords))
	mux.HandleFunc("POST /v1/exports", s.authenticated(s.handleCreateExport))
	mux.HandleFunc("GET /v1/exports/{export_id}", s.authenticated(s.handleGetExport))
	mux.HandleFunc("GET /v1/exports/{export_id}/download", s.authenticated(s.handleDownloadExport))
	mux.HandleFunc("POST /v1/private/history/purge/preview", s.authenticated(s.handlePrivatePurgePreview))
	mux.HandleFunc("POST /v1/private/history/purge/execute", s.authenticated(s.handlePrivatePurgeExecute))
	mux.HandleFunc("POST /v1/channels/history/purge/preview", s.authenticated(s.handleChannelPurgePreview))
	mux.HandleFunc("POST /v1/channels/history/purge/execute", s.authenticated(s.handleChannelPurgeExecute))
	mux.HandleFunc("POST /v1/gifts/import", s.authenticated(s.handleImportStarGift))
	mux.HandleFunc("POST /v1/gifts/{id}/collectibles/publish", s.authenticated(s.handlePublishStarGiftCollectibles))
	mux.HandleFunc("POST /v1/gifts/set-enabled", s.authenticated(s.handleSetStarGiftEnabled))
	mux.HandleFunc("POST /v1/gifts/set-sort-order", s.authenticated(s.handleSetStarGiftSortOrder))
	mux.HandleFunc("GET /v1/gifts/{id}/animation", s.authenticated(s.handleStarGiftAnimation))
	mux.HandleFunc("GET /v1/gifts/{id}/collectibles", s.authenticated(s.handleStarGiftCollectibles))
	mux.HandleFunc("GET /v1/gifts/{id}/collectibles/{kind}/{attribute_id}/animation", s.authenticated(s.handleStarGiftCollectibleAnimation))
	return mux
}

type createAccountAPIRequest struct {
	admin.CreateAccountRequest
	Password          string `json:"password"`
	ConfirmationToken string `json:"confirmation_token,omitempty"`
}

func (s *Server) handleCreateAccountPreview(w http.ResponseWriter, r *http.Request) {
	var req createAccountAPIRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.ConfirmationToken) != "" {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "confirmation_token is forbidden on preview", false)
		return
	}
	originalCommandID := req.CommandID
	req.CreateAccountRequest.Password = req.Password
	req.CreateAccountRequest.PasswordFingerprint = s.passwordFingerprint("account.create", 0, req.Password)
	req.DryRun = true
	req.CommandID = previewCommandID(originalCommandID)
	result, err := s.svc.CreateAccount(r.Context(), req.CreateAccountRequest)
	if err != nil {
		writeFrozenCommandResult(w, result, err)
		return
	}
	result.CommandID = originalCommandID
	confirmationRequest := req.CreateAccountRequest
	confirmationRequest.CommandID = originalCommandID
	confirmationRequest.DryRun = false
	var facts any
	if provider, ok := s.svc.(confirmationFactsService); ok {
		facts, err = provider.ConfirmationFacts(r.Context(), admin.ActionCreateAccount, confirmationRequest)
		if err != nil {
			writeAPIError(w, http.StatusConflict, "confirmation_stale", "account facts changed while previewing", true)
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"command_id": result.CommandID, "action": result.Action, "status": "previewed",
		"already_executed": result.AlreadyExecuted, "dry_run": true, "affected": 1,
		"message": result.Message, "details": result.Details,
		"confirmation_token":      s.signConfirmation("account.create", originalCommandID, req.Actor, confirmationRequest, facts),
		"confirmation_expires_at": time.Now().UTC().Add(10 * time.Minute).Format(time.RFC3339),
	})
}

func (s *Server) handleCreateAccountExecute(w http.ResponseWriter, r *http.Request) {
	var req createAccountAPIRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	req.CreateAccountRequest.Password = req.Password
	req.CreateAccountRequest.PasswordFingerprint = s.passwordFingerprint("account.create", 0, req.Password)
	if s.replayOrRequireConfirmation(w, r.Context(), req.ConfirmationToken, "account.create", admin.ActionCreateAccount, req.CommandID, req.Actor, req.CreateAccountRequest, req.CreateAccountRequest) {
		return
	}
	req.DryRun = false
	result, err := s.svc.CreateAccount(r.Context(), req.CreateAccountRequest)
	writeFrozenCommandResult(w, result, err)
}

type resetAccountPasswordAPIRequest struct {
	admin.CommandMeta
	UserID            int64  `json:"user_id"`
	Password          string `json:"password"`
	ConfirmationToken string `json:"confirmation_token,omitempty"`
}

func (s *Server) resetAccountPasswordRequest(req resetAccountPasswordAPIRequest) admin.ResetAccountPasswordRequest {
	return admin.ResetAccountPasswordRequest{
		CommandMeta: req.CommandMeta, UserID: req.UserID, Password: req.Password,
		PasswordFingerprint: s.passwordFingerprint("accounts.password.reset", req.UserID, req.Password),
	}
}

func (s *Server) handleResetAccountPasswordPreview(w http.ResponseWriter, r *http.Request) {
	var api resetAccountPasswordAPIRequest
	if !decodeJSON(w, r, &api) || !previewTokenForbidden(w, api.ConfirmationToken) {
		return
	}
	original := preparePreview(&api.CommandMeta)
	stored := s.resetAccountPasswordRequest(api)
	passwords, ok := s.svc.(accountPasswordService)
	if !ok {
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "account password service is not configured", true)
		return
	}
	result, err := passwords.ResetAccountPassword(r.Context(), stored)
	if err != nil {
		writeFrozenCommandResult(w, result, err)
		return
	}
	api.CommandID, api.DryRun = original, false
	stored = s.resetAccountPasswordRequest(api)
	s.writePreview(r.Context(), w, "accounts.password.reset", admin.ActionResetAccountPassword, original, api.Actor, stored, stored, result)
}

func (s *Server) handleResetAccountPasswordExecute(w http.ResponseWriter, r *http.Request) {
	var api resetAccountPasswordAPIRequest
	if !decodeJSON(w, r, &api) {
		return
	}
	token := api.ConfirmationToken
	api.ConfirmationToken = ""
	api.DryRun = false
	stored := s.resetAccountPasswordRequest(api)
	if s.replayOrRequireConfirmation(w, r.Context(), token, "accounts.password.reset", admin.ActionResetAccountPassword, api.CommandID, api.Actor, stored, stored) {
		return
	}
	passwords, ok := s.svc.(accountPasswordService)
	if !ok {
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "account password service is not configured", true)
		return
	}
	result, err := passwords.ResetAccountPassword(r.Context(), stored)
	writeFrozenCommandResult(w, result, err)
}

func (s *Server) passwordFingerprint(action string, userID int64, password string) string {
	mac := hmac.New(sha256.New, []byte(s.token))
	_, _ = fmt.Fprintf(mac, "%s\x00%d\x00", action, userID)
	_, _ = mac.Write([]byte(password))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func (s *Server) handleRegistrationPolicy(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"mode": "precreated_only", "free_registration": false, "precreated_accounts_can_login": true,
	})
}

type privateMessagesDeleteAPIRequest struct {
	admin.CommandMeta
	OwnerUserID       int64  `json:"owner_user_id"`
	PeerUserID        int64  `json:"peer_user_id"`
	MessageIDs        []int  `json:"message_ids"`
	Revoke            bool   `json:"revoke"`
	ConfirmationToken string `json:"confirmation_token,omitempty"`
}

type privateHistoryDeleteAPIRequest struct {
	admin.CommandMeta
	OwnerUserID       int64  `json:"owner_user_id"`
	PeerUserID        int64  `json:"peer_user_id"`
	MaxMessageID      int    `json:"max_message_id,omitempty"`
	MinDate           int    `json:"min_date,omitempty"`
	MaxDate           int    `json:"max_date,omitempty"`
	Revoke            bool   `json:"revoke"`
	ConfirmationToken string `json:"confirmation_token,omitempty"`
}

const defaultPrivateHistoryMaxBatches = 10

type channelMessagesDeleteAPIRequest struct {
	admin.CommandMeta
	ChannelID         int64  `json:"channel_id"`
	MessageIDs        []int  `json:"message_ids"`
	Revoke            bool   `json:"revoke"`
	ConfirmationToken string `json:"confirmation_token,omitempty"`
}

type channelHistoryDeleteAPIRequest struct {
	admin.CommandMeta
	ChannelID         int64  `json:"channel_id"`
	MaxMessageID      int    `json:"max_message_id,omitempty"`
	MinDate           int    `json:"min_date,omitempty"`
	MaxDate           int    `json:"max_date,omitempty"`
	ConfirmationToken string `json:"confirmation_token,omitempty"`
}

func (s *Server) writePreview(ctx context.Context, w http.ResponseWriter, action, internalAction, originalCommandID, actor string, request, storedRequest any, result admin.CommandResult) {
	var facts any
	if provider, ok := s.svc.(confirmationFactsService); ok {
		var err error
		facts, err = provider.ConfirmationFacts(ctx, internalAction, storedRequest)
		if err != nil {
			writeAPIError(w, http.StatusConflict, "confirmation_stale", "preview target changed while it was being evaluated", true)
			return
		}
	}
	affected := 0
	if result.Details != nil {
		switch value := result.Details["matched_count"].(type) {
		case int:
			affected = value
		case float64:
			affected = int(value)
		}
		switch value := result.Details["affected"].(type) {
		case int:
			affected = value
		case int64:
			affected = int(value)
		case float64:
			affected = int(value)
		}
		if ids, ok := result.Details["found_ids"].([]int); ok {
			affected = len(ids)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"command_id": originalCommandID, "action": action, "status": "previewed", "already_executed": result.AlreadyExecuted,
		"dry_run": true, "affected": affected, "message": result.Message, "details": result.Details,
		"confirmation_token":      s.signConfirmation(action, originalCommandID, actor, request, facts),
		"confirmation_expires_at": time.Now().UTC().Add(10 * time.Minute).Format(time.RFC3339),
	})
}

func preparePreview(meta *admin.CommandMeta) string {
	original := meta.CommandID
	meta.CommandID = previewCommandID(original)
	meta.DryRun = true
	return original
}

func (s *Server) handlePrivateMessagesDeletePreview(w http.ResponseWriter, r *http.Request) {
	var api privateMessagesDeleteAPIRequest
	if !decodeJSON(w, r, &api) || !previewTokenForbidden(w, api.ConfirmationToken) {
		return
	}
	original := preparePreview(&api.CommandMeta)
	req := admin.DeletePrivateMessagesRequest{CommandMeta: api.CommandMeta, OwnerUserID: api.OwnerUserID, Peer: domain.Peer{Type: domain.PeerTypeUser, ID: api.PeerUserID}, IDs: api.MessageIDs, Revoke: api.Revoke}
	result, err := s.svc.DeletePrivateMessages(r.Context(), req)
	if err != nil {
		writeFrozenCommandResult(w, result, err)
		return
	}
	api.CommandID, api.DryRun = original, false
	req.CommandMeta = api.CommandMeta
	s.writePreview(r.Context(), w, "messages.private.batch_delete", admin.ActionDeletePrivateMessages, original, api.Actor, api, req, result)
}

func (s *Server) handlePrivateMessagesDeleteExecute(w http.ResponseWriter, r *http.Request) {
	var api privateMessagesDeleteAPIRequest
	if !decodeJSON(w, r, &api) {
		return
	}
	token := api.ConfirmationToken
	api.ConfirmationToken = ""
	api.DryRun = false
	req := admin.DeletePrivateMessagesRequest{CommandMeta: api.CommandMeta, OwnerUserID: api.OwnerUserID, Peer: domain.Peer{Type: domain.PeerTypeUser, ID: api.PeerUserID}, IDs: api.MessageIDs, Revoke: api.Revoke}
	if s.replayOrRequireConfirmation(w, r.Context(), token, "messages.private.batch_delete", admin.ActionDeletePrivateMessages, api.CommandID, api.Actor, api, req) {
		return
	}
	result, err := s.svc.DeletePrivateMessages(r.Context(), req)
	writeFrozenCommandResult(w, result, err)
}

func (s *Server) handlePrivateHistoryDeletePreview(w http.ResponseWriter, r *http.Request) {
	var api privateHistoryDeleteAPIRequest
	if !decodeJSON(w, r, &api) || !previewTokenForbidden(w, api.ConfirmationToken) {
		return
	}
	original := preparePreview(&api.CommandMeta)
	req := admin.DeletePrivateHistoryRequest{CommandMeta: api.CommandMeta, OwnerUserID: api.OwnerUserID, Peer: domain.Peer{Type: domain.PeerTypeUser, ID: api.PeerUserID}, MaxID: api.MaxMessageID, MinDate: api.MinDate, MaxDate: api.MaxDate, Revoke: api.Revoke, MaxBatches: defaultPrivateHistoryMaxBatches}
	result, err := s.svc.DeletePrivateHistory(r.Context(), req)
	if err != nil {
		writeFrozenCommandResult(w, result, err)
		return
	}
	api.CommandID, api.DryRun = original, false
	req.CommandMeta = api.CommandMeta
	s.writePreview(r.Context(), w, "messages.private.history_delete", admin.ActionDeletePrivateHistory, original, api.Actor, api, req, result)
}

func (s *Server) handlePrivateHistoryDeleteExecute(w http.ResponseWriter, r *http.Request) {
	var api privateHistoryDeleteAPIRequest
	if !decodeJSON(w, r, &api) {
		return
	}
	token := api.ConfirmationToken
	api.ConfirmationToken = ""
	api.DryRun = false
	req := admin.DeletePrivateHistoryRequest{CommandMeta: api.CommandMeta, OwnerUserID: api.OwnerUserID, Peer: domain.Peer{Type: domain.PeerTypeUser, ID: api.PeerUserID}, MaxID: api.MaxMessageID, MinDate: api.MinDate, MaxDate: api.MaxDate, Revoke: api.Revoke, MaxBatches: defaultPrivateHistoryMaxBatches}
	if s.replayOrRequireConfirmation(w, r.Context(), token, "messages.private.history_delete", admin.ActionDeletePrivateHistory, api.CommandID, api.Actor, api, req) {
		return
	}
	result, err := s.svc.DeletePrivateHistory(r.Context(), req)
	writeFrozenCommandResult(w, result, err)
}

func (s *Server) handleChannelMessagesDeletePreview(w http.ResponseWriter, r *http.Request) {
	var api channelMessagesDeleteAPIRequest
	if !decodeJSON(w, r, &api) || !previewTokenForbidden(w, api.ConfirmationToken) {
		return
	}
	original := preparePreview(&api.CommandMeta)
	req := admin.DeleteChannelMessagesRequest{CommandMeta: api.CommandMeta, ChannelID: api.ChannelID, IDs: api.MessageIDs, Revoke: api.Revoke}
	result, err := s.svc.DeleteChannelMessages(r.Context(), req)
	if err != nil {
		writeFrozenCommandResult(w, result, err)
		return
	}
	api.CommandID, api.DryRun = original, false
	req.CommandMeta = api.CommandMeta
	s.writePreview(r.Context(), w, "messages.channel.batch_delete", admin.ActionDeleteChannelMessages, original, api.Actor, api, req, result)
}

func (s *Server) handleChannelMessagesDeleteExecute(w http.ResponseWriter, r *http.Request) {
	var api channelMessagesDeleteAPIRequest
	if !decodeJSON(w, r, &api) {
		return
	}
	token := api.ConfirmationToken
	api.ConfirmationToken = ""
	api.DryRun = false
	req := admin.DeleteChannelMessagesRequest{CommandMeta: api.CommandMeta, ChannelID: api.ChannelID, IDs: api.MessageIDs, Revoke: api.Revoke}
	if s.replayOrRequireConfirmation(w, r.Context(), token, "messages.channel.batch_delete", admin.ActionDeleteChannelMessages, api.CommandID, api.Actor, api, req) {
		return
	}
	result, err := s.svc.DeleteChannelMessages(r.Context(), req)
	writeFrozenCommandResult(w, result, err)
}

func (s *Server) handleChannelHistoryDeletePreview(w http.ResponseWriter, r *http.Request) {
	var api channelHistoryDeleteAPIRequest
	if !decodeJSON(w, r, &api) || !previewTokenForbidden(w, api.ConfirmationToken) {
		return
	}
	original := preparePreview(&api.CommandMeta)
	req := admin.DeleteChannelHistoryRequest{CommandMeta: api.CommandMeta, ChannelID: api.ChannelID, MaxID: api.MaxMessageID, MinDate: api.MinDate, MaxDate: api.MaxDate}
	result, err := s.svc.DeleteChannelHistory(r.Context(), req)
	if err != nil {
		writeFrozenCommandResult(w, result, err)
		return
	}
	api.CommandID, api.DryRun = original, false
	req.CommandMeta = api.CommandMeta
	s.writePreview(r.Context(), w, "messages.channel.history_delete", admin.ActionDeleteChannelHistory, original, api.Actor, api, req, result)
}

func (s *Server) handleChannelHistoryDeleteExecute(w http.ResponseWriter, r *http.Request) {
	var api channelHistoryDeleteAPIRequest
	if !decodeJSON(w, r, &api) {
		return
	}
	token := api.ConfirmationToken
	api.ConfirmationToken = ""
	api.DryRun = false
	req := admin.DeleteChannelHistoryRequest{CommandMeta: api.CommandMeta, ChannelID: api.ChannelID, MaxID: api.MaxMessageID, MinDate: api.MinDate, MaxDate: api.MaxDate}
	if s.replayOrRequireConfirmation(w, r.Context(), token, "messages.channel.history_delete", admin.ActionDeleteChannelHistory, api.CommandID, api.Actor, api, req) {
		return
	}
	result, err := s.svc.DeleteChannelHistory(r.Context(), req)
	writeFrozenCommandResult(w, result, err)
}

func previewTokenForbidden(w http.ResponseWriter, token string) bool {
	if strings.TrimSpace(token) == "" {
		return true
	}
	writeAPIError(w, http.StatusBadRequest, "invalid_request", "confirmation_token is forbidden on preview", false)
	return false
}

type privatePurgeAPIRequest struct {
	admin.CommandMeta
	OwnerUserID       int64  `json:"owner_user_id"`
	PeerUserID        int64  `json:"peer_user_id"`
	ConfirmText       string `json:"confirm_text"`
	ConfirmationToken string `json:"confirmation_token,omitempty"`
}

type channelPurgeAPIRequest struct {
	admin.CommandMeta
	ChannelID         int64  `json:"channel_id"`
	ConfirmText       string `json:"confirm_text"`
	ConfirmationToken string `json:"confirmation_token,omitempty"`
}

type exportStreamService interface {
	StreamExport(ctx context.Context, exportID string, dst io.Writer) error
}

func (s *Server) handlePrivateConversations(w http.ResponseWriter, r *http.Request) {
	filter, ok := parsePrivateRecordFilter(w, r, false)
	if !ok {
		return
	}
	page, err := s.svc.ListPrivateConversations(r.Context(), filter)
	if writePrivateRecordError(w, err) {
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func (s *Server) handlePrivateMessageRecords(w http.ResponseWriter, r *http.Request) {
	filter, ok := parsePrivateRecordFilter(w, r, true)
	if !ok {
		return
	}
	page, err := s.svc.ListPrivateMessageRecords(r.Context(), filter)
	if writePrivateRecordError(w, err) {
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func parsePrivateRecordFilter(w http.ResponseWriter, r *http.Request, requirePeer bool) (admin.PrivateRecordFilter, bool) {
	query := r.URL.Query()
	owner, err := strconv.ParseInt(strings.TrimSpace(query.Get("owner_user_id")), 10, 64)
	if err != nil || owner <= 0 {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "owner_user_id is required", false)
		return admin.PrivateRecordFilter{}, false
	}
	filter := admin.PrivateRecordFilter{OwnerUserID: owner, Cursor: strings.TrimSpace(query.Get("cursor"))}
	if requirePeer {
		filter.PeerUserID, err = strconv.ParseInt(strings.TrimSpace(query.Get("peer_user_id")), 10, 64)
		if err != nil || filter.PeerUserID <= 0 {
			writeAPIError(w, http.StatusBadRequest, "invalid_request", "peer_user_id is required", false)
			return admin.PrivateRecordFilter{}, false
		}
	}
	if value := strings.TrimSpace(query.Get("limit")); value != "" {
		filter.Limit, err = strconv.Atoi(value)
		if err != nil || filter.Limit < 0 {
			writeAPIError(w, http.StatusBadRequest, "invalid_request", "limit is invalid", false)
			return admin.PrivateRecordFilter{}, false
		}
	}
	if value := strings.TrimSpace(query.Get("from")); value != "" {
		filter.From, err = time.Parse(time.RFC3339, value)
		if err != nil {
			writeAPIError(w, http.StatusBadRequest, "invalid_request", "from must be RFC3339", false)
			return admin.PrivateRecordFilter{}, false
		}
	}
	if value := strings.TrimSpace(query.Get("to")); value != "" {
		filter.To, err = time.Parse(time.RFC3339, value)
		if err != nil {
			writeAPIError(w, http.StatusBadRequest, "invalid_request", "to must be RFC3339", false)
			return admin.PrivateRecordFilter{}, false
		}
	}
	return filter, true
}

func writePrivateRecordError(w http.ResponseWriter, err error) bool {
	if err == nil {
		return false
	}
	switch {
	case errors.Is(err, admin.ErrInvalidCursor):
		writeAPIError(w, http.StatusBadRequest, "invalid_cursor", "cursor does not match this record query", false)
	case errors.Is(err, admin.ErrInvalidRecordFilter):
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "private record query is invalid", false)
	case errors.Is(err, admin.ErrAccountNotFound):
		writeAPIError(w, http.StatusNotFound, "account_not_found", "account was not found", false)
	case errors.Is(err, admin.ErrConversationMissing):
		writeAPIError(w, http.StatusNotFound, "conversation_not_found", "private conversation was not found", false)
	default:
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "private record query failed", true)
	}
	return true
}

func (s *Server) handleCreateExport(w http.ResponseWriter, r *http.Request) {
	var req admin.ExportRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	req.IdempotencyKey = strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	result, err := s.svc.CreateExport(r.Context(), req)
	if err != nil {
		if strings.Contains(err.Error(), "IDEMPOTENCY_CONFLICT") {
			writeAPIError(w, http.StatusConflict, "idempotency_conflict", "idempotency key is bound to another export", false)
			return
		}
		if errors.Is(err, admin.ErrAccountNotFound) {
			writeAPIError(w, http.StatusNotFound, "account_not_found", "account was not found", false)
			return
		}
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "export request is invalid", false)
		return
	}
	writeJSON(w, http.StatusAccepted, result)
}

func (s *Server) handleGetExport(w http.ResponseWriter, r *http.Request) {
	result, found, err := s.svc.GetExport(r.Context(), r.PathValue("export_id"))
	if err != nil {
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "export lookup failed", true)
		return
	}
	if !found {
		writeAPIError(w, http.StatusNotFound, "conversation_not_found", "export was not found", false)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleDownloadExport(w http.ResponseWriter, r *http.Request) {
	exportID := r.PathValue("export_id")
	result, found, err := s.svc.GetExport(r.Context(), exportID)
	if err != nil {
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "export download failed", true)
		return
	}
	if !found {
		writeAPIError(w, http.StatusNotFound, "conversation_not_found", "export was not found", false)
		return
	}
	if result.Status == "expired" {
		writeAPIError(w, http.StatusGone, "export_expired", "export has expired", false)
		return
	}
	if result.Status != "completed" {
		writeAPIError(w, http.StatusConflict, "export_not_ready", "export is not completed", true)
		return
	}
	contentType := "text/csv; charset=utf-8"
	extension := ".csv"
	if result.Format == "xlsx" {
		contentType = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
		extension = ".xlsx"
	}
	filename := cleanExportDownloadComponent(result.ConversationType) + "-" + cleanExportDownloadComponent(result.ExportID) + extension
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filename))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	if streamer, ok := s.svc.(exportStreamService); ok {
		if err := streamer.StreamExport(r.Context(), exportID, w); err != nil {
			if s.log != nil {
				s.log.Warn("admin export stream failed", zap.String("export_id", exportID), zap.Error(err))
			}
		}
		return
	}
	content, _, _, err := s.svc.DownloadExport(r.Context(), exportID)
	if err != nil {
		if s.log != nil {
			s.log.Warn("admin export buffered download failed", zap.String("export_id", exportID), zap.Error(err))
		}
		return
	}
	_, _ = w.Write(content)
}

func cleanExportDownloadComponent(value string) string {
	value = strings.TrimSpace(value)
	value = strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' {
			return r
		}
		return '_'
	}, value)
	if value == "" {
		return "export"
	}
	runes := []rune(value)
	if len(runes) > 96 {
		value = string(runes[:96])
	}
	return value
}

func (s *Server) handlePrivatePurgePreview(w http.ResponseWriter, r *http.Request) {
	var api privatePurgeAPIRequest
	if !decodeJSON(w, r, &api) || !previewTokenForbidden(w, api.ConfirmationToken) {
		return
	}
	if api.ConfirmText != "PURGE PRIVATE HISTORY" {
		writeAPIError(w, http.StatusUnprocessableEntity, "confirmation_required", "exact confirm_text is required", false)
		return
	}
	original := preparePreview(&api.CommandMeta)
	result, err := s.svc.PurgePrivateHistory(r.Context(), admin.PurgePrivateHistoryRequest{CommandMeta: api.CommandMeta, OwnerUserID: api.OwnerUserID, PeerUserID: api.PeerUserID, ConfirmText: api.ConfirmText})
	if err != nil {
		writeFrozenCommandResult(w, result, err)
		return
	}
	api.CommandID, api.DryRun = original, false
	stored := admin.PurgePrivateHistoryRequest{CommandMeta: api.CommandMeta, OwnerUserID: api.OwnerUserID, PeerUserID: api.PeerUserID, ConfirmText: api.ConfirmText}
	s.writePreview(r.Context(), w, "messages.private.history_purge", admin.ActionPurgePrivateHistory, original, api.Actor, api, stored, result)
}

func (s *Server) handlePrivatePurgeExecute(w http.ResponseWriter, r *http.Request) {
	var api privatePurgeAPIRequest
	if !decodeJSON(w, r, &api) {
		return
	}
	token := api.ConfirmationToken
	api.ConfirmationToken = ""
	api.DryRun = false
	if api.ConfirmText != "PURGE PRIVATE HISTORY" {
		writeAPIError(w, http.StatusUnprocessableEntity, "confirmation_required", "exact confirm_text is required", false)
		return
	}
	stored := admin.PurgePrivateHistoryRequest{CommandMeta: api.CommandMeta, OwnerUserID: api.OwnerUserID, PeerUserID: api.PeerUserID, ConfirmText: api.ConfirmText}
	if s.replayOrRequireConfirmation(w, r.Context(), token, "messages.private.history_purge", admin.ActionPurgePrivateHistory, api.CommandID, api.Actor, api, stored) {
		return
	}
	result, err := s.svc.PurgePrivateHistory(r.Context(), stored)
	writeFrozenCommandResult(w, result, err)
}

func (s *Server) handleChannelPurgePreview(w http.ResponseWriter, r *http.Request) {
	var api channelPurgeAPIRequest
	if !decodeJSON(w, r, &api) || !previewTokenForbidden(w, api.ConfirmationToken) {
		return
	}
	if api.ConfirmText != "PURGE CHANNEL HISTORY" {
		writeAPIError(w, http.StatusUnprocessableEntity, "confirmation_required", "exact confirm_text is required", false)
		return
	}
	original := preparePreview(&api.CommandMeta)
	result, err := s.svc.PurgeChannelHistory(r.Context(), admin.PurgeChannelHistoryRequest{CommandMeta: api.CommandMeta, ChannelID: api.ChannelID, ConfirmText: api.ConfirmText})
	if err != nil {
		writeFrozenCommandResult(w, result, err)
		return
	}
	api.CommandID, api.DryRun = original, false
	stored := admin.PurgeChannelHistoryRequest{CommandMeta: api.CommandMeta, ChannelID: api.ChannelID, ConfirmText: api.ConfirmText}
	s.writePreview(r.Context(), w, "messages.channel.history_purge", admin.ActionPurgeChannelHistory, original, api.Actor, api, stored, result)
}

func (s *Server) handleChannelPurgeExecute(w http.ResponseWriter, r *http.Request) {
	var api channelPurgeAPIRequest
	if !decodeJSON(w, r, &api) {
		return
	}
	token := api.ConfirmationToken
	api.ConfirmationToken = ""
	api.DryRun = false
	if api.ConfirmText != "PURGE CHANNEL HISTORY" {
		writeAPIError(w, http.StatusUnprocessableEntity, "confirmation_required", "exact confirm_text is required", false)
		return
	}
	stored := admin.PurgeChannelHistoryRequest{CommandMeta: api.CommandMeta, ChannelID: api.ChannelID, ConfirmText: api.ConfirmText}
	if s.replayOrRequireConfirmation(w, r.Context(), token, "messages.channel.history_purge", admin.ActionPurgeChannelHistory, api.CommandID, api.Actor, api, stored) {
		return
	}
	result, err := s.svc.PurgeChannelHistory(r.Context(), stored)
	writeFrozenCommandResult(w, result, err)
}

func previewCommandID(commandID string) string {
	var nonce [8]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		sum := sha256.Sum256([]byte(fmt.Sprintf("%s:%d", commandID, time.Now().UnixNano())))
		copy(nonce[:], sum[:8])
	}
	suffix := ":preview:" + base64.RawURLEncoding.EncodeToString(nonce[:])
	if len(commandID)+len(suffix) <= 128 {
		return commandID + suffix
	}
	sum := sha256.Sum256(append([]byte(commandID), nonce[:]...))
	return "preview:" + base64.RawURLEncoding.EncodeToString(sum[:])
}

func (s *Server) signConfirmation(action, commandID, actor string, request, facts any) string {
	expires := time.Now().UTC().Add(10 * time.Minute).Unix()
	requestJSON, _ := json.Marshal(request)
	factsJSON, _ := json.Marshal(facts)
	payload := fmt.Sprintf("%d\n%s\n%s\n%s\n%x\n%x", expires, action, commandID, strings.TrimSpace(actor), sha256.Sum256(requestJSON), sha256.Sum256(factsJSON))
	mac := hmac.New(sha256.New, []byte(s.token))
	_, _ = mac.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString([]byte(payload)) + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func (s *Server) verifyConfirmation(token, action, commandID, actor string, request, facts any) bool {
	return s.confirmationError(token, action, commandID, actor, request, facts) == ""
}

func (s *Server) requireConfirmation(w http.ResponseWriter, token, action, commandID, actor string, request, facts any) bool {
	code := s.confirmationError(token, action, commandID, actor, request, facts)
	if code == "" {
		return true
	}
	status := http.StatusUnprocessableEntity
	message := "confirmation token does not match request"
	if code == "confirmation_required" {
		message = "confirmation token is required"
	} else if code == "confirmation_expired" {
		status = http.StatusGone
		message = "confirmation token has expired"
	} else if code == "confirmation_stale" {
		status = http.StatusConflict
		message = "preview no longer matches current data"
	}
	writeAPIError(w, status, code, message, code == "confirmation_expired")
	return false
}

func (s *Server) replayOrRequireConfirmation(w http.ResponseWriter, ctx context.Context, token, publicAction, internalAction, commandID, actor string, confirmationRequest, storedRequest any) bool {
	if replayer, ok := s.svc.(commandReplayService); ok {
		result, found, err := replayer.ReplayCommand(ctx, commandID, internalAction, storedRequest)
		if err != nil {
			writeFrozenCommandResult(w, result, err)
			return true
		}
		if found {
			if result.Status == string(domain.AdminCommandRunning) {
				writeAPIError(w, http.StatusConflict, "command_in_progress", "command is currently executing", true)
			} else {
				writeFrozenCommandResult(w, result, nil)
			}
			return true
		}
	}
	var facts any
	if provider, ok := s.svc.(confirmationFactsService); ok {
		var err error
		facts, err = provider.ConfirmationFacts(ctx, internalAction, storedRequest)
		if err != nil {
			writeAPIError(w, http.StatusConflict, "confirmation_stale", "preview no longer matches current data", true)
			return true
		}
	}
	return !s.requireConfirmation(w, token, publicAction, commandID, actor, confirmationRequest, facts)
}

func (s *Server) confirmationError(token, action, commandID, actor string, request, facts any) string {
	if strings.TrimSpace(token) == "" {
		return "confirmation_required"
	}
	parts := strings.Split(token, ".")
	if len(parts) != 2 {
		return "confirmation_invalid"
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return "confirmation_invalid"
	}
	signature, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return "confirmation_invalid"
	}
	mac := hmac.New(sha256.New, []byte(s.token))
	_, _ = mac.Write(payload)
	if !hmac.Equal(signature, mac.Sum(nil)) {
		return "confirmation_invalid"
	}
	fields := strings.Split(string(payload), "\n")
	if len(fields) != 6 {
		return "confirmation_invalid"
	}
	expires, err := strconv.ParseInt(fields[0], 10, 64)
	if err != nil {
		return "confirmation_invalid"
	}
	if time.Now().UTC().Unix() > expires {
		return "confirmation_expired"
	}
	requestJSON, _ := json.Marshal(request)
	wantHash := fmt.Sprintf("%x", sha256.Sum256(requestJSON))
	factsJSON, _ := json.Marshal(facts)
	wantFactsHash := fmt.Sprintf("%x", sha256.Sum256(factsJSON))
	if fields[1] != action || fields[2] != commandID || fields[3] != strings.TrimSpace(actor) || fields[4] != wantHash {
		return "confirmation_invalid"
	}
	if fields[5] != wantFactsHash {
		return "confirmation_stale"
	}
	return ""
}

func (s *Server) authenticated(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		got := strings.TrimSpace(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
		if subtle.ConstantTimeCompare([]byte(got), []byte(s.token)) != 1 {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		next(w, r)
	}
}

func (s *Server) handleSetAccountFrozen(w http.ResponseWriter, r *http.Request) {
	var req admin.SetAccountFrozenRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	result, err := s.svc.SetAccountFrozen(r.Context(), req)
	writeCommandResult(w, result, err)
}

func (s *Server) handleGrantPremium(w http.ResponseWriter, r *http.Request) {
	var req admin.GrantPremiumRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	result, err := s.svc.GrantPremium(r.Context(), req)
	writeCommandResult(w, result, err)
}

func (s *Server) handleGrantStars(w http.ResponseWriter, r *http.Request) {
	var req admin.GrantStarsRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	result, err := s.svc.GrantStars(r.Context(), req)
	writeCommandResult(w, result, err)
}

func (s *Server) handleSetVerified(w http.ResponseWriter, r *http.Request) {
	var req admin.SetVerifiedRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	result, err := s.svc.SetVerified(r.Context(), req)
	writeCommandResult(w, result, err)
}

func (s *Server) handleSetChannelVerified(w http.ResponseWriter, r *http.Request) {
	var req admin.SetChannelVerifiedRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	result, err := s.svc.SetChannelVerified(r.Context(), req)
	writeCommandResult(w, result, err)
}

func (s *Server) handleRevokeSessions(w http.ResponseWriter, r *http.Request) {
	var req admin.RevokeSessionsRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	result, err := s.svc.RevokeSessions(r.Context(), req)
	writeCommandResult(w, result, err)
}

func (s *Server) handleDeleteMessages(w http.ResponseWriter, r *http.Request) {
	var req admin.DeletePrivateMessagesRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	result, err := s.svc.DeletePrivateMessages(r.Context(), req)
	writeCommandResult(w, result, err)
}

func (s *Server) handleDeleteHistory(w http.ResponseWriter, r *http.Request) {
	var req admin.DeletePrivateHistoryRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	result, err := s.svc.DeletePrivateHistory(r.Context(), req)
	writeCommandResult(w, result, err)
}

func (s *Server) handleImportStarGift(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()
	r.Body = http.MaxBytesReader(w, r.Body, 5<<20)
	if err := r.ParseMultipartForm(1 << 20); err != nil {
		writeError(w, http.StatusBadRequest, "invalid multipart form: "+err.Error())
		return
	}
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}
	var req admin.ImportStarGiftRequest
	dec := json.NewDecoder(strings.NewReader(r.FormValue("metadata")))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid metadata: "+err.Error())
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "animation file is required")
		return
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, (4<<20)+1))
	if err != nil || len(data) == 0 || len(data) > 4<<20 {
		writeError(w, http.StatusBadRequest, "animation file is empty or too large")
		return
	}
	req.FileName = header.Filename
	req.Data = data
	result, err := s.svc.ImportStarGift(r.Context(), req)
	writeCommandResult(w, result, err)
}

func (s *Server) handlePublishStarGiftCollectibles(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()
	giftID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || giftID <= 0 {
		writeError(w, http.StatusBadRequest, "invalid gift id")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 64<<20)
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		writeError(w, http.StatusBadRequest, "invalid collectible multipart form: "+err.Error())
		return
	}
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}
	var req admin.PublishStarGiftCollectiblesRequest
	dec := json.NewDecoder(strings.NewReader(r.FormValue("metadata")))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid metadata: "+err.Error())
		return
	}
	req.GiftID = giftID
	seen := make(map[string]struct{}, len(req.Models)+len(req.Patterns))
	if len(req.Models)+len(req.Patterns) > 128 {
		writeError(w, http.StatusBadRequest, "too many collectible animation files")
		return
	}
	load := func(upload *admin.StarGiftCollectibleAnimationUpload) error {
		upload.FileKey = strings.TrimSpace(upload.FileKey)
		if upload.FileKey == "" {
			return fmt.Errorf("animation file key is required")
		}
		if _, ok := seen[upload.FileKey]; ok {
			return fmt.Errorf("duplicate animation file key %q", upload.FileKey)
		}
		seen[upload.FileKey] = struct{}{}
		file, header, err := r.FormFile(upload.FileKey)
		if err != nil {
			return fmt.Errorf("animation file %q is required", upload.FileKey)
		}
		defer file.Close()
		data, err := io.ReadAll(io.LimitReader(file, (4<<20)+1))
		if err != nil || len(data) == 0 || len(data) > 4<<20 {
			return fmt.Errorf("animation file %q is empty or too large", upload.FileKey)
		}
		upload.FileName = header.Filename
		upload.Data = data
		return nil
	}
	for i := range req.Models {
		if err := load(&req.Models[i]); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	for i := range req.Patterns {
		if err := load(&req.Patterns[i]); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	result, err := s.svc.PublishStarGiftCollectibles(r.Context(), req)
	writeCommandResult(w, result, err)
}

func (s *Server) handleSetStarGiftEnabled(w http.ResponseWriter, r *http.Request) {
	var req admin.SetStarGiftEnabledRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	result, err := s.svc.SetStarGiftEnabled(r.Context(), req)
	writeCommandResult(w, result, err)
}

func (s *Server) handleSetStarGiftSortOrder(w http.ResponseWriter, r *http.Request) {
	var req admin.SetStarGiftSortOrderRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	result, err := s.svc.SetStarGiftSortOrder(r.Context(), req)
	writeCommandResult(w, result, err)
}

func (s *Server) handleStarGiftAnimation(w http.ResponseWriter, r *http.Request) {
	giftID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || giftID <= 0 {
		writeError(w, http.StatusBadRequest, "invalid gift id")
		return
	}
	raw, found, err := s.svc.StarGiftAnimation(r.Context(), giftID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !found {
		writeError(w, http.StatusNotFound, "gift animation not found")
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "private, max-age=60")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(raw)
}

func (s *Server) handleStarGiftCollectibles(w http.ResponseWriter, r *http.Request) {
	giftID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || giftID <= 0 {
		writeError(w, http.StatusBadRequest, "invalid gift id")
		return
	}
	preview, found, err := s.svc.StarGiftCollectibles(r.Context(), giftID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !found {
		writeJSON(w, http.StatusOK, map[string]any{"found": false, "gift_id": giftID})
		return
	}
	writeJSON(w, http.StatusOK, collectiblePreviewResponse(preview))
}

func collectiblePreviewResponse(preview domain.StarGiftUpgradePreview) map[string]any {
	attribute := func(value domain.StarGiftCollectibleAttribute) map[string]any {
		result := map[string]any{
			"id": value.ID, "name": value.Name, "rarity_permille": value.RarityPermille,
			"sort_order": value.SortOrder, "kind": value.Kind,
		}
		if value.Animation != nil {
			result["source_name"] = value.Animation.SourceName
			result["source_format"] = value.Animation.SourceFormat
		}
		if value.Kind == domain.StarGiftCollectibleBackdrop {
			result["backdrop_id"] = value.BackdropID
			result["center_color"] = value.CenterColor
			result["edge_color"] = value.EdgeColor
			result["pattern_color"] = value.PatternColor
			result["text_color"] = value.TextColor
		}
		return result
	}
	mapAttributes := func(values []domain.StarGiftCollectibleAttribute) []map[string]any {
		result := make([]map[string]any, 0, len(values))
		for _, value := range values {
			result = append(result, attribute(value))
		}
		return result
	}
	return map[string]any{
		"found": true, "gift_id": preview.GiftID, "revision": preview.Revision, "upgrade_stars": preview.UpgradeStars,
		"supply_total": preview.SupplyTotal, "issued": preview.Issued,
		"slug_prefix": preview.SlugPrefix,
		"models":      mapAttributes(preview.Models), "patterns": mapAttributes(preview.Patterns),
		"backdrops": mapAttributes(preview.Backdrops),
	}
}

func (s *Server) handleStarGiftCollectibleAnimation(w http.ResponseWriter, r *http.Request) {
	giftID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	attributeID, attrErr := strconv.ParseInt(r.PathValue("attribute_id"), 10, 64)
	kind := domain.StarGiftCollectibleAttributeKind(r.PathValue("kind"))
	if err != nil || giftID <= 0 || attrErr != nil || attributeID <= 0 ||
		(kind != domain.StarGiftCollectibleModel && kind != domain.StarGiftCollectiblePattern) {
		writeError(w, http.StatusBadRequest, "invalid collectible animation")
		return
	}
	raw, found, err := s.svc.StarGiftCollectibleAnimation(r.Context(), giftID, kind, attributeID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !found {
		writeError(w, http.StatusNotFound, "collectible animation not found")
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "private, max-age=60")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(raw)
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	defer r.Body.Close()
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return false
	}
	return true
}

func writeCommandResult(w http.ResponseWriter, result admin.CommandResult, err error) {
	status := http.StatusOK
	if err != nil {
		status = http.StatusBadRequest
		if result.CommandID == "" {
			result = admin.CommandResult{Status: "failed", Message: "command failed", Error: err.Error()}
		}
	}
	writeJSON(w, status, result)
}

func writeFrozenCommandResult(w http.ResponseWriter, result admin.CommandResult, err error) {
	if err == nil && result.Status == string(domain.AdminCommandFailed) && result.Error != "" {
		err = fmt.Errorf("%s", result.Error)
	}
	if err != nil {
		code, status, retryable := "invalid_request", http.StatusBadRequest, false
		upper := strings.ToUpper(err.Error())
		switch {
		case strings.Contains(upper, "PASSWORD TOO SHORT"):
			code, status = "password_too_short", http.StatusUnprocessableEntity
		case strings.Contains(upper, "ACCOUNT_EXISTS"):
			code, status = "account_exists", http.StatusConflict
		case strings.Contains(upper, "ACCOUNT_NOT_FOUND"):
			code, status = "account_not_found", http.StatusNotFound
		case strings.Contains(upper, "COMMAND_ID_CONFLICT") || strings.Contains(upper, "IDEMPOTENCY_CONFLICT"):
			code, status = "idempotency_conflict", http.StatusConflict
		case strings.Contains(upper, "NOT FOUND"):
			code, status, retryable = "confirmation_stale", http.StatusConflict, true
		case strings.Contains(upper, "NOT CONFIGURED") || strings.Contains(upper, "TRANSACTION"):
			code, status, retryable = "internal_error", http.StatusInternalServerError, true
		}
		if code == "invalid_request" && result.CommandID != "" {
			code, status, retryable = "internal_error", http.StatusInternalServerError, true
		}
		writeAPIError(w, status, code, frozenErrorMessage(code), retryable)
		return
	}
	action := mapFrozenAction(result.Action)
	affected := commandAffected(result.Details)
	writeJSON(w, http.StatusOK, map[string]any{
		"command_id": result.CommandID, "action": action, "status": result.Status,
		"already_executed": result.AlreadyExecuted, "dry_run": result.DryRun,
		"affected": affected, "message": result.Message, "details": result.Details,
	})
}

func frozenErrorMessage(code string) string {
	switch code {
	case "account_exists":
		return "phone or username is already assigned"
	case "password_too_short":
		return "password must contain at least 8 characters"
	case "account_not_found":
		return "account was not found"
	case "idempotency_conflict":
		return "command_id is bound to another request"
	case "confirmation_stale":
		return "preview no longer matches current data"
	case "internal_error":
		return "internal administrative operation failed"
	default:
		return "request is invalid"
	}
}

func mapFrozenAction(action string) string {
	switch action {
	case admin.ActionDeletePrivateMessages:
		return "messages.private.batch_delete"
	case admin.ActionDeletePrivateHistory:
		return "messages.private.history_delete"
	case admin.ActionDeleteChannelMessages:
		return "messages.channel.batch_delete"
	case admin.ActionDeleteChannelHistory:
		return "messages.channel.history_delete"
	case admin.ActionPurgePrivateHistory:
		return "messages.private.history_purge"
	case admin.ActionPurgeChannelHistory:
		return "messages.channel.history_purge"
	case admin.ActionResetAccountPassword:
		return "accounts.password.reset"
	default:
		return action
	}
}

func commandAffected(details map[string]any) int {
	if details == nil {
		return 0
	}
	for _, key := range []string{"affected", "deleted_count", "matched_count"} {
		switch value := details[key].(type) {
		case int:
			return value
		case int64:
			return int(value)
		case float64:
			return int(value)
		}
	}
	if ids, ok := details["found_ids"].([]int); ok {
		return len(ids)
	}
	return 0
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func writeAPIError(w http.ResponseWriter, status int, code, message string, retryable bool) {
	writeJSON(w, status, map[string]any{"error": map[string]any{"code": code, "message": message, "retryable": retryable, "details": map[string]any{}}})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
