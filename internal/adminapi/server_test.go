package adminapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"go.uber.org/zap"

	"telesrv/internal/admin"
	"telesrv/internal/domain"
)

func TestAdminAPIRequiresBearerToken(t *testing.T) {
	srv := &Server{token: "secret", svc: fakeService{}}
	req := httptest.NewRequest(http.MethodPost, "/v1/accounts/set-frozen", strings.NewReader(`{}`))
	rec := httptest.NewRecorder()
	srv.routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status=%d, want 401", rec.Code)
	}
}

func TestAdminAPIPasswordResetPreviewExecuteDoesNotEchoSecret(t *testing.T) {
	svc := &capturePasswordResetService{}
	srv := &Server{token: "admin-api-test-token", svc: svc}
	password := "test-only-reset-password"
	previewBody := `{"command_id":"reset-1","actor":"ops","reason":"recovery","user_id":1001,"password":"` + password + `"}`
	preview := httptest.NewRequest(http.MethodPost, "/v1/accounts/password/reset/preview", strings.NewReader(previewBody))
	preview.Header.Set("Authorization", "Bearer admin-api-test-token")
	previewRec := httptest.NewRecorder()
	srv.routes().ServeHTTP(previewRec, preview)
	if previewRec.Code != http.StatusOK {
		t.Fatalf("preview status=%d body=%s", previewRec.Code, previewRec.Body.String())
	}
	if strings.Contains(previewRec.Body.String(), password) {
		t.Fatal("preview response echoed password")
	}
	var previewResult map[string]any
	if err := json.Unmarshal(previewRec.Body.Bytes(), &previewResult); err != nil {
		t.Fatal(err)
	}
	token, _ := previewResult["confirmation_token"].(string)
	if token == "" {
		t.Fatal("preview did not return confirmation token")
	}
	executeBody, _ := json.Marshal(map[string]any{
		"command_id": "reset-1", "actor": "ops", "reason": "recovery", "user_id": 1001,
		"password": password, "confirmation_token": token,
	})
	execute := httptest.NewRequest(http.MethodPost, "/v1/accounts/password/reset/execute", bytes.NewReader(executeBody))
	execute.Header.Set("Authorization", "Bearer admin-api-test-token")
	executeRec := httptest.NewRecorder()
	srv.routes().ServeHTTP(executeRec, execute)
	if executeRec.Code != http.StatusOK {
		t.Fatalf("execute status=%d body=%s", executeRec.Code, executeRec.Body.String())
	}
	if strings.Contains(executeRec.Body.String(), password) || len(svc.requests) != 2 {
		t.Fatalf("execute secret exposure or calls=%d", len(svc.requests))
	}
	if svc.requests[0].PasswordFingerprint == "" || svc.requests[0].PasswordFingerprint != svc.requests[1].PasswordFingerprint {
		t.Fatal("password fingerprint was missing or unstable between preview and execute")
	}
}

type capturePasswordResetService struct {
	fakeService
	requests []admin.ResetAccountPasswordRequest
}

func (s *capturePasswordResetService) ResetAccountPassword(_ context.Context, req admin.ResetAccountPasswordRequest) (admin.CommandResult, error) {
	s.requests = append(s.requests, req)
	return admin.CommandResult{
		CommandID: req.CommandID, Action: admin.ActionResetAccountPassword, Status: string(domain.AdminCommandCompleted),
		DryRun: req.DryRun, Details: map[string]any{"user_id": req.UserID, "sessions_revoked": false, "affected": 1},
	}, nil
}

func TestAdminAPISetAccountFrozen(t *testing.T) {
	svc := &captureFreezeService{}
	srv := &Server{token: "secret", svc: svc}
	req := httptest.NewRequest(http.MethodPost, "/v1/accounts/set-frozen", strings.NewReader(`{"command_id":"c1","actor":"ops","reason":"test","dry_run":true,"user_id":1001,"frozen":true,"freeze_until":"2030-01-02T00:00:00Z","freeze_appeal_url":"https://appeals.example.test"}`))
	req.Header.Set("Authorization", "Bearer secret")
	rec := httptest.NewRecorder()
	srv.routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"command_id":"c1"`) {
		t.Fatalf("body=%s", rec.Body.String())
	}
	if svc.req.UserID != 1001 || !svc.req.Frozen || svc.req.Until.IsZero() || svc.req.AppealURL != "https://appeals.example.test" {
		t.Fatalf("decoded freeze request = %+v", svc.req)
	}
}

func TestAdminAPISetVerified(t *testing.T) {
	srv := &Server{token: "secret", svc: fakeService{}}
	req := httptest.NewRequest(http.MethodPost, "/v1/accounts/set-verified", strings.NewReader(`{"command_id":"c2","actor":"ops","reason":"official","dry_run":true,"user_id":1001,"verified":true}`))
	req.Header.Set("Authorization", "Bearer secret")
	rec := httptest.NewRecorder()
	srv.routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"command_id":"c2"`) {
		t.Fatalf("body=%s", rec.Body.String())
	}
}

func TestAdminAPIGrantStars(t *testing.T) {
	srv := &Server{token: "secret", svc: fakeService{}}
	req := httptest.NewRequest(http.MethodPost, "/v1/accounts/grant-stars", strings.NewReader(`{"command_id":"c-stars","actor":"ops","reason":"manual grant","dry_run":true,"user_id":1001,"amount":500}`))
	req.Header.Set("Authorization", "Bearer secret")
	rec := httptest.NewRecorder()
	srv.routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"command_id":"c-stars"`) {
		t.Fatalf("body=%s", rec.Body.String())
	}
}

func TestAdminAPIPrivateHistoryReplayUsesCanonicalBatchDefault(t *testing.T) {
	svc := &captureHistoryReplayService{}
	srv := &Server{token: "secret", svc: svc}
	req := httptest.NewRequest(http.MethodPost, "/v1/private/history/delete/execute", strings.NewReader(`{"command_id":"history-replay","actor":"ops","reason":"retry","owner_user_id":1001,"peer_user_id":1002,"max_message_id":42,"revoke":false}`))
	req.Header.Set("Authorization", "Bearer secret")
	rec := httptest.NewRecorder()
	srv.routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if svc.replayRequest.MaxBatches != defaultPrivateHistoryMaxBatches {
		t.Fatalf("replay max_batches=%d, want %d", svc.replayRequest.MaxBatches, defaultPrivateHistoryMaxBatches)
	}
}

func TestAdminAPISetChannelVerified(t *testing.T) {
	srv := &Server{token: "secret", svc: fakeService{}}
	req := httptest.NewRequest(http.MethodPost, "/v1/channels/set-verified", strings.NewReader(`{"command_id":"c3","actor":"ops","reason":"official","dry_run":true,"channel_id":2001,"verified":true}`))
	req.Header.Set("Authorization", "Bearer secret")
	rec := httptest.NewRecorder()
	srv.routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"command_id":"c3"`) {
		t.Fatalf("body=%s", rec.Body.String())
	}
}

func TestAdminAPIImportStarGiftMultipart(t *testing.T) {
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	if err := writer.WriteField("metadata", `{"command_id":"gift-1","actor":"ops","reason":"catalog","dry_run":true,"title":"Gift","stars":50,"convert_stars":25,"enabled":true,"sort_order":3}`); err != nil {
		t.Fatal(err)
	}
	part, err := writer.CreateFormFile("file", "gift.lottie")
	if err != nil {
		t.Fatal(err)
	}
	animation := []byte(`{"v":"5.7","w":512,"h":512,"fr":30,"ip":0,"op":30,"layers":[{}]}`)
	if _, err := part.Write(animation); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}

	svc := &captureGiftService{}
	srv := &Server{token: "secret", svc: svc}
	req := httptest.NewRequest(http.MethodPost, "/v1/gifts/import", &body)
	req.Header.Set("Authorization", "Bearer secret")
	req.Header.Set("Content-Type", writer.FormDataContentType())
	rec := httptest.NewRecorder()
	srv.routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if svc.req.CommandID != "gift-1" || svc.req.FileName != "gift.lottie" || !bytes.Equal(svc.req.Data, animation) || svc.req.Stars != 50 || svc.req.ConvertStars != 25 {
		t.Fatalf("decoded gift request = %+v", svc.req)
	}
}

func TestAdminAPIPublishStarGiftCollectiblesMultipart(t *testing.T) {
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	metadata := `{"command_id":"pool-1","actor":"ops","reason":"pool","dry_run":true,"upgrade_stars":125,"supply_total":100,"slug_prefix":"cake","models":[{"name":"Ruby","rarity_permille":1000,"sort_order":0,"file_key":"model-0"}],"patterns":[{"name":"Stars","rarity_permille":1000,"sort_order":0,"file_key":"pattern-0"}],"backdrops":[{"name":"Night","backdrop_id":1,"center_color":1122867,"edge_color":2241348,"pattern_color":3359829,"text_color":16777215,"rarity_permille":1000,"sort_order":0}]}`
	if err := writer.WriteField("metadata", metadata); err != nil {
		t.Fatal(err)
	}
	for key, name := range map[string]string{"model-0": "ruby.lottie", "pattern-0": "stars.tgs"} {
		part, err := writer.CreateFormFile(key, name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write([]byte(key)); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	svc := &captureCollectibleService{}
	srv := &Server{token: "secret", svc: svc}
	req := httptest.NewRequest(http.MethodPost, "/v1/gifts/11/collectibles/publish", &body)
	req.Header.Set("Authorization", "Bearer secret")
	req.Header.Set("Content-Type", writer.FormDataContentType())
	rec := httptest.NewRecorder()
	srv.routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if svc.req.GiftID != 11 || len(svc.req.Models) != 1 || svc.req.Models[0].FileName != "ruby.lottie" ||
		string(svc.req.Patterns[0].Data) != "pattern-0" || len(svc.req.Backdrops) != 1 {
		t.Fatalf("decoded collectible request = %+v", svc.req)
	}
}

type fakeService struct{}

type capturePrivateRecordsService struct {
	fakeService
	conversationFilter admin.PrivateRecordFilter
	messageFilter      admin.PrivateRecordFilter
}

func (s *capturePrivateRecordsService) ListPrivateConversations(_ context.Context, filter admin.PrivateRecordFilter) (admin.PrivateConversationPage, error) {
	s.conversationFilter = filter
	return admin.PrivateConversationPage{OwnerUserID: filter.OwnerUserID, SnapshotBoxID: 77, Items: []admin.PrivateConversation{{
		PeerUserID: 1002, Peer: admin.PrivatePeerProfile{ID: 1002, DisplayName: "Peer"},
		LastMessageAt: time.Unix(100, 0).UTC(), MessageCount: 3,
	}}}, nil
}

func (s *capturePrivateRecordsService) ListPrivateMessageRecords(_ context.Context, filter admin.PrivateRecordFilter) (admin.PrivateMessagePage, error) {
	s.messageFilter = filter
	return admin.PrivateMessagePage{OwnerUserID: filter.OwnerUserID, PeerUserID: filter.PeerUserID, SnapshotBoxID: 77, Items: []admin.PrivateMessageRecord{{
		OwnerUserID: filter.OwnerUserID, PeerUserID: filter.PeerUserID, MessageID: 7,
		SenderUserID: filter.OwnerUserID, Sender: admin.UserSummary{ID: filter.OwnerUserID, DisplayName: "Owner", Username: "owner"},
		SentAt: time.Unix(100, 0).UTC(), Content: "[图片]",
	}}}, nil
}

func TestAdminAPIPrivateOwnerRecordQueries(t *testing.T) {
	svc := &capturePrivateRecordsService{}
	srv := &Server{token: "secret", svc: svc}

	req := httptest.NewRequest(http.MethodGet, "/v1/private/conversations?owner_user_id=1001&from=2026-07-01T00%3A00%3A00Z&limit=25", nil)
	req.Header.Set("Authorization", "Bearer secret")
	rec := httptest.NewRecorder()
	srv.routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"message_count":3`) || strings.Contains(rec.Body.String(), `"content"`) {
		t.Fatalf("conversations status=%d body=%s", rec.Code, rec.Body.String())
	}
	if svc.conversationFilter.OwnerUserID != 1001 || svc.conversationFilter.Limit != 25 || svc.conversationFilter.From.IsZero() {
		t.Fatalf("conversation filter=%+v", svc.conversationFilter)
	}

	req = httptest.NewRequest(http.MethodGet, "/v1/private/messages?owner_user_id=1001&peer_user_id=1002&limit=80", nil)
	req.Header.Set("Authorization", "Bearer secret")
	rec = httptest.NewRecorder()
	srv.routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"content":"[图片]"`) || !strings.Contains(rec.Body.String(), `"sender":{"id":1001,"display_name":"Owner","username":"owner"}`) {
		t.Fatalf("messages status=%d body=%s", rec.Code, rec.Body.String())
	}
	if svc.messageFilter.OwnerUserID != 1001 || svc.messageFilter.PeerUserID != 1002 || svc.messageFilter.Limit != 80 {
		t.Fatalf("message filter=%+v", svc.messageFilter)
	}
}

func TestAdminAPIPrivateRecordQueryValidation(t *testing.T) {
	srv := &Server{token: "secret", svc: fakeService{}}
	for _, target := range []string{
		"/v1/private/conversations",
		"/v1/private/messages?owner_user_id=1",
		"/v1/private/conversations?owner_user_id=1&from=bad",
	} {
		req := httptest.NewRequest(http.MethodGet, target, nil)
		req.Header.Set("Authorization", "Bearer secret")
		rec := httptest.NewRecorder()
		srv.routes().ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "invalid_request") {
			t.Fatalf("target=%s status=%d body=%s", target, rec.Code, rec.Body.String())
		}
	}
}

type invalidCursorService struct{ fakeService }

func (invalidCursorService) ListPrivateConversations(context.Context, admin.PrivateRecordFilter) (admin.PrivateConversationPage, error) {
	return admin.PrivateConversationPage{}, admin.ErrInvalidCursor
}

func TestAdminAPIPrivateRecordInvalidCursorCode(t *testing.T) {
	srv := &Server{token: "secret", svc: invalidCursorService{}}
	req := httptest.NewRequest(http.MethodGet, "/v1/private/conversations?owner_user_id=1&cursor=bad", nil)
	req.Header.Set("Authorization", "Bearer secret")
	rec := httptest.NewRecorder()
	srv.routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "invalid_cursor") {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
}

type captureOwnerExportService struct {
	fakeService
	req      admin.ExportRequest
	streamed bool
}

func (s *captureOwnerExportService) CreateExport(_ context.Context, req admin.ExportRequest) (admin.ExportResult, error) {
	s.req = req
	return admin.ExportResult{ExportID: "exp-owner", Status: "queued", ConversationType: "private_owner", CreatedAt: time.Unix(100, 0).UTC(), ExpiresAt: time.Unix(200, 0).UTC()}, nil
}

func (s *captureOwnerExportService) GetExport(context.Context, string) (admin.ExportResult, bool, error) {
	now := time.Now().UTC()
	return admin.ExportResult{ExportID: "exp-owner", Status: "completed", ConversationType: "private_owner", CompletedAt: &now, ExpiresAt: now.Add(time.Hour)}, true, nil
}

func (s *captureOwnerExportService) StreamExport(_ context.Context, _ string, dst io.Writer) error {
	s.streamed = true
	_, err := io.WriteString(dst, "owner_user_id,peer_user_id\n1,2\n")
	return err
}

func TestAdminAPIOwnerExportContractAndStreaming(t *testing.T) {
	svc := &captureOwnerExportService{}
	srv := &Server{token: "secret", svc: svc, log: zap.NewNop()}
	req := httptest.NewRequest(http.MethodPost, "/v1/exports", strings.NewReader(`{"actor":"ops","reason":"archive","conversation_type":"private_owner","owner_user_id":1001,"format":"csv"}`))
	req.Header.Set("Authorization", "Bearer secret")
	req.Header.Set("Idempotency-Key", "owner-export-1")
	rec := httptest.NewRecorder()
	srv.routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusAccepted || svc.req.ConversationType != "private_owner" || svc.req.OwnerUserID != 1001 || svc.req.IdempotencyKey != "owner-export-1" {
		t.Fatalf("status=%d req=%+v body=%s", rec.Code, svc.req, rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/v1/exports/exp-owner/download", nil)
	req.Header.Set("Authorization", "Bearer secret")
	rec = httptest.NewRecorder()
	srv.routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !svc.streamed || !strings.Contains(rec.Body.String(), "owner_user_id,peer_user_id") {
		t.Fatalf("status=%d streamed=%v body=%s", rec.Code, svc.streamed, rec.Body.String())
	}
}

type xlsxDownloadService struct{ captureOwnerExportService }

func (s *xlsxDownloadService) GetExport(context.Context, string) (admin.ExportResult, bool, error) {
	now := time.Now().UTC()
	return admin.ExportResult{ExportID: "exp-xlsx", Status: "completed", ConversationType: "channel", Format: "xlsx", CompletedAt: &now, ExpiresAt: now.Add(time.Hour)}, true, nil
}

func (s *xlsxDownloadService) StreamExport(_ context.Context, _ string, dst io.Writer) error {
	_, err := dst.Write([]byte{'P', 'K', 3, 4})
	return err
}

func TestAdminAPIXLSXDownloadHeaders(t *testing.T) {
	svc := &xlsxDownloadService{}
	srv := &Server{token: "secret", svc: svc, log: zap.NewNop()}
	req := httptest.NewRequest(http.MethodGet, "/v1/exports/exp-xlsx/download", nil)
	req.Header.Set("Authorization", "Bearer secret")
	rec := httptest.NewRecorder()
	srv.routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet" || !strings.Contains(rec.Header().Get("Content-Disposition"), "channel-exp-xlsx.xlsx") || !bytes.Equal(rec.Body.Bytes(), []byte{'P', 'K', 3, 4}) {
		t.Fatalf("status=%d type=%q disposition=%q body=%v", rec.Code, rec.Header().Get("Content-Type"), rec.Header().Get("Content-Disposition"), rec.Body.Bytes())
	}
}

func (fakeService) CreateAccount(_ context.Context, req admin.CreateAccountRequest) (admin.CommandResult, error) {
	return admin.CommandResult{CommandID: req.CommandID, Action: admin.ActionCreateAccount, Status: "completed", DryRun: req.DryRun, Details: map[string]any{"phone": req.Phone}}, nil
}

func TestAdminAPICreateAccountRequiresMatchingPreview(t *testing.T) {
	srv := &Server{token: "secret", svc: fakeService{}}
	previewBody := `{"command_id":"account-1","actor":"ops","reason":"onboarding","phone":"8613800000000","first_name":"San","username":"zhangsan"}`
	preview := httptest.NewRequest(http.MethodPost, "/v1/accounts/create/preview", strings.NewReader(previewBody))
	preview.Header.Set("Authorization", "Bearer secret")
	previewRec := httptest.NewRecorder()
	srv.routes().ServeHTTP(previewRec, preview)
	if previewRec.Code != http.StatusOK {
		t.Fatalf("preview status=%d body=%s", previewRec.Code, previewRec.Body.String())
	}
	var envelope struct {
		ConfirmationToken string `json:"confirmation_token"`
	}
	if err := json.Unmarshal(previewRec.Body.Bytes(), &envelope); err != nil || envelope.ConfirmationToken == "" {
		t.Fatalf("preview token=%q err=%v body=%s", envelope.ConfirmationToken, err, previewRec.Body.String())
	}
	executeBody := `{"command_id":"account-1","actor":"ops","reason":"onboarding","phone":"8613800000000","first_name":"San","username":"zhangsan","confirmation_token":"` + envelope.ConfirmationToken + `"}`
	execute := httptest.NewRequest(http.MethodPost, "/v1/accounts/create/execute", strings.NewReader(executeBody))
	execute.Header.Set("Authorization", "Bearer secret")
	executeRec := httptest.NewRecorder()
	srv.routes().ServeHTTP(executeRec, execute)
	if executeRec.Code != http.StatusOK {
		t.Fatalf("execute status=%d body=%s", executeRec.Code, executeRec.Body.String())
	}

	tampered := httptest.NewRequest(http.MethodPost, "/v1/accounts/create/execute", strings.NewReader(strings.Replace(executeBody, "8613800000000", "8613800000001", 1)))
	tampered.Header.Set("Authorization", "Bearer secret")
	tamperedRec := httptest.NewRecorder()
	srv.routes().ServeHTTP(tamperedRec, tampered)
	if tamperedRec.Code != http.StatusUnprocessableEntity || !strings.Contains(tamperedRec.Body.String(), "confirmation_invalid") {
		t.Fatalf("tampered status=%d body=%s", tamperedRec.Code, tamperedRec.Body.String())
	}
}

func TestAdminAPIChannelDeletePreviewExecuteContract(t *testing.T) {
	srv := &Server{token: "secret", svc: fakeService{}}
	body := `{"command_id":"channel-delete-1","actor":"ops","reason":"moderation","channel_id":2001,"message_ids":[11,12],"revoke":true}`
	preview := httptest.NewRequest(http.MethodPost, "/v1/channels/messages/delete/preview", strings.NewReader(body))
	preview.Header.Set("Authorization", "Bearer secret")
	rec := httptest.NewRecorder()
	srv.routes().ServeHTTP(rec, preview)
	if rec.Code != http.StatusOK {
		t.Fatalf("preview status=%d body=%s", rec.Code, rec.Body.String())
	}
	var envelope struct {
		ConfirmationToken string `json:"confirmation_token"`
		Affected          int    `json:"affected"`
		Action            string `json:"action"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	if envelope.ConfirmationToken == "" || envelope.Affected != 2 || envelope.Action != "messages.channel.batch_delete" {
		t.Fatalf("preview=%+v body=%s", envelope, rec.Body.String())
	}
	executeBody := strings.TrimSuffix(body, "}") + `,"confirmation_token":"` + envelope.ConfirmationToken + `"}`
	execute := httptest.NewRequest(http.MethodPost, "/v1/channels/messages/delete/execute", strings.NewReader(executeBody))
	execute.Header.Set("Authorization", "Bearer secret")
	execRec := httptest.NewRecorder()
	srv.routes().ServeHTTP(execRec, execute)
	if execRec.Code != http.StatusOK || !strings.Contains(execRec.Body.String(), `"affected":2`) {
		t.Fatalf("execute status=%d body=%s", execRec.Code, execRec.Body.String())
	}
	missing := httptest.NewRequest(http.MethodPost, "/v1/channels/messages/delete/execute", strings.NewReader(body))
	missing.Header.Set("Authorization", "Bearer secret")
	missingRec := httptest.NewRecorder()
	srv.routes().ServeHTTP(missingRec, missing)
	if missingRec.Code != http.StatusUnprocessableEntity || !strings.Contains(missingRec.Body.String(), "confirmation_required") {
		t.Fatalf("missing status=%d body=%s", missingRec.Code, missingRec.Body.String())
	}
}

func TestAdminAPIPurgeRequiresExactPhrase(t *testing.T) {
	srv := &Server{token: "secret", svc: fakeService{}}
	req := httptest.NewRequest(http.MethodPost, "/v1/private/history/purge/preview", strings.NewReader(`{"command_id":"purge-1","actor":"ops","reason":"ticket","owner_user_id":1,"peer_user_id":2,"confirm_text":"purge"}`))
	req.Header.Set("Authorization", "Bearer secret")
	rec := httptest.NewRecorder()
	srv.routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "confirmation_required") {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
}

type replayService struct {
	fakeService
	status string
}

func (s replayService) ReplayCommand(_ context.Context, commandID, action string, _ any) (admin.CommandResult, bool, error) {
	return admin.CommandResult{CommandID: commandID, Action: action, Status: s.status, AlreadyExecuted: true, Details: map[string]any{"affected": 2}}, true, nil
}

func TestAdminAPICompletedReplayDoesNotRequireLiveToken(t *testing.T) {
	srv := &Server{token: "secret", svc: replayService{status: "completed"}}
	req := httptest.NewRequest(http.MethodPost, "/v1/channels/messages/delete/execute", strings.NewReader(`{"command_id":"done-1","actor":"ops","reason":"moderation","channel_id":2001,"message_ids":[11,12],"revoke":true}`))
	req.Header.Set("Authorization", "Bearer secret")
	rec := httptest.NewRecorder()
	srv.routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"already_executed":true`) {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	srv.svc = replayService{status: "running"}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/v1/channels/messages/delete/execute", strings.NewReader(`{"command_id":"running-1","actor":"ops","reason":"moderation","channel_id":2001,"message_ids":[11,12],"revoke":true}`))
	req.Header.Set("Authorization", "Bearer secret")
	srv.routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "command_in_progress") {
		t.Fatalf("running status=%d body=%s", rec.Code, rec.Body.String())
	}
}

type mutableFactsService struct {
	fakeService
	version int
}

func (s *mutableFactsService) ConfirmationFacts(context.Context, string, any) (any, error) {
	return map[string]any{"version": s.version}, nil
}

func TestAdminAPIRejectsStaleConfirmationFacts(t *testing.T) {
	svc := &mutableFactsService{version: 1}
	srv := &Server{token: "secret", svc: svc}
	body := `{"command_id":"stale-1","actor":"ops","reason":"moderation","channel_id":2001,"message_ids":[11],"revoke":true}`
	preview := httptest.NewRequest(http.MethodPost, "/v1/channels/messages/delete/preview", strings.NewReader(body))
	preview.Header.Set("Authorization", "Bearer secret")
	rec := httptest.NewRecorder()
	srv.routes().ServeHTTP(rec, preview)
	var envelope struct {
		Token string `json:"confirmation_token"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil || envelope.Token == "" {
		t.Fatalf("preview status=%d err=%v body=%s", rec.Code, err, rec.Body.String())
	}
	svc.version = 2
	executeBody := strings.TrimSuffix(body, "}") + `,"confirmation_token":"` + envelope.Token + `"}`
	execute := httptest.NewRequest(http.MethodPost, "/v1/channels/messages/delete/execute", strings.NewReader(executeBody))
	execute.Header.Set("Authorization", "Bearer secret")
	execRec := httptest.NewRecorder()
	srv.routes().ServeHTTP(execRec, execute)
	if execRec.Code != http.StatusConflict || !strings.Contains(execRec.Body.String(), "confirmation_stale") {
		t.Fatalf("status=%d body=%s", execRec.Code, execRec.Body.String())
	}
}

type captureFreezeService struct {
	fakeService
	req admin.SetAccountFrozenRequest
}

type captureGiftService struct {
	fakeService
	req admin.ImportStarGiftRequest
}

type captureCollectibleService struct {
	fakeService
	req admin.PublishStarGiftCollectiblesRequest
}

type captureHistoryReplayService struct {
	fakeService
	replayRequest admin.DeletePrivateHistoryRequest
}

func (s *captureHistoryReplayService) ReplayCommand(_ context.Context, _ string, _ string, request any) (admin.CommandResult, bool, error) {
	s.replayRequest = request.(admin.DeletePrivateHistoryRequest)
	return admin.CommandResult{CommandID: "history-replay", Action: admin.ActionDeletePrivateHistory, Status: "completed", AlreadyExecuted: true}, true, nil
}

func (s *captureFreezeService) SetAccountFrozen(_ context.Context, req admin.SetAccountFrozenRequest) (admin.CommandResult, error) {
	s.req = req
	return admin.CommandResult{CommandID: req.CommandID, Status: "completed", DryRun: req.DryRun}, nil
}

func (s *captureGiftService) ImportStarGift(_ context.Context, req admin.ImportStarGiftRequest) (admin.CommandResult, error) {
	s.req = req
	return admin.CommandResult{CommandID: req.CommandID, Status: "completed", DryRun: req.DryRun}, nil
}

func (s *captureCollectibleService) PublishStarGiftCollectibles(_ context.Context, req admin.PublishStarGiftCollectiblesRequest) (admin.CommandResult, error) {
	s.req = req
	return admin.CommandResult{CommandID: req.CommandID, Status: "completed", DryRun: req.DryRun}, nil
}

func (fakeService) SetAccountFrozen(_ context.Context, req admin.SetAccountFrozenRequest) (admin.CommandResult, error) {
	return admin.CommandResult{CommandID: req.CommandID, Status: "completed", DryRun: req.DryRun}, nil
}

func (fakeService) GrantPremium(_ context.Context, req admin.GrantPremiumRequest) (admin.CommandResult, error) {
	return admin.CommandResult{CommandID: req.CommandID, Status: "completed", DryRun: req.DryRun}, nil
}

func (fakeService) GrantStars(_ context.Context, req admin.GrantStarsRequest) (admin.CommandResult, error) {
	return admin.CommandResult{CommandID: req.CommandID, Status: "completed", DryRun: req.DryRun}, nil
}

func (fakeService) SetVerified(_ context.Context, req admin.SetVerifiedRequest) (admin.CommandResult, error) {
	return admin.CommandResult{CommandID: req.CommandID, Status: "completed", DryRun: req.DryRun}, nil
}

func (fakeService) SetChannelVerified(_ context.Context, req admin.SetChannelVerifiedRequest) (admin.CommandResult, error) {
	return admin.CommandResult{CommandID: req.CommandID, Status: "completed", DryRun: req.DryRun}, nil
}

func (fakeService) RevokeSessions(context.Context, admin.RevokeSessionsRequest) (admin.CommandResult, error) {
	return admin.CommandResult{}, nil
}

func (fakeService) DeletePrivateMessages(context.Context, admin.DeletePrivateMessagesRequest) (admin.CommandResult, error) {
	return admin.CommandResult{}, nil
}

func (fakeService) DeletePrivateHistory(context.Context, admin.DeletePrivateHistoryRequest) (admin.CommandResult, error) {
	return admin.CommandResult{}, nil
}

func (fakeService) DeleteChannelMessages(_ context.Context, req admin.DeleteChannelMessagesRequest) (admin.CommandResult, error) {
	return admin.CommandResult{CommandID: req.CommandID, Action: admin.ActionDeleteChannelMessages, Status: "completed", DryRun: req.DryRun, Details: map[string]any{"found_ids": req.IDs}}, nil
}

func (fakeService) DeleteChannelHistory(_ context.Context, req admin.DeleteChannelHistoryRequest) (admin.CommandResult, error) {
	return admin.CommandResult{CommandID: req.CommandID, Action: admin.ActionDeleteChannelHistory, Status: "completed", DryRun: req.DryRun, Details: map[string]any{"matched_count": 2}}, nil
}

func (fakeService) ListPrivateConversations(context.Context, admin.PrivateRecordFilter) (admin.PrivateConversationPage, error) {
	return admin.PrivateConversationPage{}, nil
}

func (fakeService) ListPrivateMessageRecords(context.Context, admin.PrivateRecordFilter) (admin.PrivateMessagePage, error) {
	return admin.PrivateMessagePage{}, nil
}

func (fakeService) CreateExport(context.Context, admin.ExportRequest) (admin.ExportResult, error) {
	return admin.ExportResult{}, nil
}

func (fakeService) GetExport(context.Context, string) (admin.ExportResult, bool, error) {
	return admin.ExportResult{}, false, nil
}

func (fakeService) DownloadExport(context.Context, string) ([]byte, admin.ExportResult, bool, error) {
	return nil, admin.ExportResult{}, false, nil
}

func (fakeService) PurgePrivateHistory(_ context.Context, req admin.PurgePrivateHistoryRequest) (admin.CommandResult, error) {
	return admin.CommandResult{CommandID: req.CommandID, Action: admin.ActionPurgePrivateHistory, Status: "completed", DryRun: req.DryRun}, nil
}

func (fakeService) PurgeChannelHistory(_ context.Context, req admin.PurgeChannelHistoryRequest) (admin.CommandResult, error) {
	return admin.CommandResult{CommandID: req.CommandID, Action: admin.ActionPurgeChannelHistory, Status: "completed", DryRun: req.DryRun}, nil
}

func (fakeService) ImportStarGift(_ context.Context, req admin.ImportStarGiftRequest) (admin.CommandResult, error) {
	return admin.CommandResult{CommandID: req.CommandID, Status: "completed", DryRun: req.DryRun}, nil
}

func (fakeService) PublishStarGiftCollectibles(_ context.Context, req admin.PublishStarGiftCollectiblesRequest) (admin.CommandResult, error) {
	return admin.CommandResult{CommandID: req.CommandID, Status: "completed", DryRun: req.DryRun}, nil
}

func (fakeService) SetStarGiftEnabled(_ context.Context, req admin.SetStarGiftEnabledRequest) (admin.CommandResult, error) {
	return admin.CommandResult{CommandID: req.CommandID, Status: "completed", DryRun: req.DryRun}, nil
}

func (fakeService) SetStarGiftSortOrder(_ context.Context, req admin.SetStarGiftSortOrderRequest) (admin.CommandResult, error) {
	return admin.CommandResult{CommandID: req.CommandID, Status: "completed", DryRun: req.DryRun}, nil
}

func (fakeService) StarGiftAnimation(context.Context, int64) ([]byte, bool, error) {
	return []byte(`{"v":"5.7","w":512,"h":512}`), true, nil
}

func (fakeService) StarGiftCollectibles(context.Context, int64) (domain.StarGiftUpgradePreview, bool, error) {
	return domain.StarGiftUpgradePreview{}, false, nil
}

func (fakeService) StarGiftCollectibleAnimation(context.Context, int64, domain.StarGiftCollectibleAttributeKind, int64) ([]byte, bool, error) {
	return []byte(`{"v":"5.7","w":512,"h":512}`), true, nil
}
