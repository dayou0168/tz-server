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
	"telesrv/internal/officialgifts"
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

type gifCatalogReadService struct{ fakeService }

func (gifCatalogReadService) GifCatalog(context.Context) ([]domain.GifCatalogEntry, error) {
	return []domain.GifCatalogEntry{{
		ID: 9_007_199_254_740_993, Title: "Wave", DocumentID: 9_007_199_254_740_995, Enabled: true,
	}}, nil
}

func TestAdminAPIGifCatalogKeepsInt64IDsAsStrings(t *testing.T) {
	srv := &Server{token: "secret", svc: gifCatalogReadService{}}
	req := httptest.NewRequest(http.MethodGet, "/v1/gif-catalog", nil)
	req.Header.Set("Authorization", "Bearer secret")
	rec := httptest.NewRecorder()
	srv.routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if body := rec.Body.String(); !strings.Contains(body, `"ID":"9007199254740993"`) ||
		!strings.Contains(body, `"DocumentID":"9007199254740995"`) {
		t.Fatalf("int64 ids were not encoded as strings: %s", body)
	}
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

type premiumReadCaptureService struct {
	fakeService
	userID    int64
	limit     int
	paymentID int64
	plansRead bool
	planReq   admin.UpsertPremiumPlanRequest
}

func (s *premiumReadCaptureService) PremiumEntitlements(
	_ context.Context,
	userID int64,
	limit int,
) ([]domain.PremiumEntitlement, error) {
	s.userID, s.limit = userID, limit
	return []domain.PremiumEntitlement{{ID: 11, UserID: userID}}, nil
}

func (s *premiumReadCaptureService) PremiumPayment(
	_ context.Context,
	paymentIntentID int64,
) (domain.PremiumPaymentDetails, bool, error) {
	s.paymentID = paymentIntentID
	return domain.PremiumPaymentDetails{
		Intent: domain.PremiumPaymentIntent{ID: paymentIntentID, Currency: domain.PremiumCurrencyStars},
	}, true, nil
}

func (s *premiumReadCaptureService) PremiumPlans(
	context.Context,
) ([]domain.PremiumPlan, error) {
	s.plansRead = true
	return []domain.PremiumPlan{{
		Months: 3, DurationDays: 90, AmountStars: 750, Enabled: true,
		SortOrder: 10, Label: "3 months", ManagedBy: domain.PremiumPlanManagedByAdmin,
		Version: 4,
	}}, nil
}

func (s *premiumReadCaptureService) UpsertPremiumPlan(
	_ context.Context,
	req admin.UpsertPremiumPlanRequest,
) (admin.CommandResult, error) {
	s.planReq = req
	return admin.CommandResult{
		CommandID: req.CommandID, Action: admin.ActionUpsertPremiumPlan,
		Status: "completed", DryRun: req.DryRun,
	}, nil
}

func TestAdminAPIPremiumReadsRequirePremiumManage(t *testing.T) {
	svc := &premiumReadCaptureService{}
	srv := &Server{
		token: "master",
		scoped: []ScopedToken{
			{Name: "premium-ops", Token: "premium-token", Permissions: []string{PermissionPremiumManage}},
			{Name: "reviewer", Token: "review-token", Permissions: []string{PermissionVerificationReview}},
		},
		svc: svc,
	}
	entitlements := httptest.NewRequest(http.MethodGet, "/v1/premium/users/2002/entitlements?limit=25", nil)
	entitlements.Header.Set("Authorization", "Bearer premium-token")
	entitlementResponse := httptest.NewRecorder()
	srv.routes().ServeHTTP(entitlementResponse, entitlements)
	if entitlementResponse.Code != http.StatusOK || svc.userID != 2002 || svc.limit != 25 ||
		!strings.Contains(entitlementResponse.Body.String(), `"id":11`) {
		t.Fatalf("entitlements status=%d capture=%+v body=%s",
			entitlementResponse.Code, svc, entitlementResponse.Body.String())
	}

	payment := httptest.NewRequest(http.MethodGet, "/v1/premium/payments/44", nil)
	payment.Header.Set("Authorization", "Bearer premium-token")
	paymentResponse := httptest.NewRecorder()
	srv.routes().ServeHTTP(paymentResponse, payment)
	if paymentResponse.Code != http.StatusOK || svc.paymentID != 44 ||
		!strings.Contains(paymentResponse.Body.String(), `"id":44`) {
		t.Fatalf("payment status=%d capture=%+v body=%s",
			paymentResponse.Code, svc, paymentResponse.Body.String())
	}

	plans := httptest.NewRequest(http.MethodGet, "/v1/premium/plans", nil)
	plans.Header.Set("Authorization", "Bearer premium-token")
	plansResponse := httptest.NewRecorder()
	srv.routes().ServeHTTP(plansResponse, plans)
	if plansResponse.Code != http.StatusOK || !svc.plansRead ||
		!strings.Contains(plansResponse.Body.String(), `"AmountStars":750`) ||
		!strings.Contains(plansResponse.Body.String(), `"ManagedBy":"admin"`) {
		t.Fatalf("plans status=%d capture=%+v body=%s",
			plansResponse.Code, svc, plansResponse.Body.String())
	}

	upsert := httptest.NewRequest(http.MethodPost, "/v1/premium/plans/upsert", strings.NewReader(
		`{"command_id":"premium-plan-1","reason":"new price","months":3,"duration_days":90,"amount_stars":800,"enabled":true,"sort_order":10,"label":"Quarter","expected_version":4}`,
	))
	upsert.Header.Set("Authorization", "Bearer premium-token")
	upsertResponse := httptest.NewRecorder()
	srv.routes().ServeHTTP(upsertResponse, upsert)
	if upsertResponse.Code != http.StatusOK || svc.planReq.Months != 3 ||
		svc.planReq.AmountStars != 800 || svc.planReq.ExpectedVersion != 4 ||
		svc.planReq.Actor != "premium-ops" {
		t.Fatalf("upsert status=%d req=%+v body=%s",
			upsertResponse.Code, svc.planReq, upsertResponse.Body.String())
	}

	forbidden := httptest.NewRequest(http.MethodGet, "/v1/premium/plans", nil)
	forbidden.Header.Set("Authorization", "Bearer review-token")
	forbiddenResponse := httptest.NewRecorder()
	srv.routes().ServeHTTP(forbiddenResponse, forbidden)
	if forbiddenResponse.Code != http.StatusForbidden ||
		!strings.Contains(forbiddenResponse.Body.String(), PermissionPremiumManage) {
		t.Fatalf("forbidden status=%d body=%s", forbiddenResponse.Code, forbiddenResponse.Body.String())
	}
}

type captureModerationService struct {
	fakeService
	filter       domain.ModerationCaseFilter
	decision     domain.ModerationDecisionRequest
	appealReview domain.ModerationDecisionRequest
}

func (s *captureModerationService) ModerationCases(_ context.Context, filter domain.ModerationCaseFilter) ([]domain.ModerationCase, error) {
	s.filter = filter
	return []domain.ModerationCase{{ID: 7}}, nil
}

func (s *captureModerationService) DecideModerationCase(_ context.Context, request domain.ModerationDecisionRequest) (domain.ModerationCaseDetail, bool, error) {
	s.decision = request
	return domain.ModerationCaseDetail{Case: domain.ModerationCase{ID: request.CaseID}}, true, nil
}

func (s *captureModerationService) ReviewModerationAppeal(_ context.Context, request domain.ModerationDecisionRequest) (domain.ModerationCaseDetail, bool, error) {
	s.appealReview = request
	return domain.ModerationCaseDetail{Case: domain.ModerationCase{ID: request.CaseID}}, true, nil
}

func TestAdminAPIModerationQueueDecisionAndAppealReview(t *testing.T) {
	svc := &captureModerationService{}
	srv := &Server{token: "secret", svc: svc}
	listRequest := httptest.NewRequest(
		http.MethodGet,
		"/v1/moderation/cases?statuses=open,action_failed&assigned_to=alice&target_type=user&target_id=99&limit=25",
		nil,
	)
	listRequest.Header.Set("Authorization", "Bearer secret")
	list := httptest.NewRecorder()
	srv.routes().ServeHTTP(list, listRequest)
	if list.Code != http.StatusOK || !strings.Contains(list.Body.String(), `"ID":7`) {
		t.Fatalf("list status=%d body=%s", list.Code, list.Body.String())
	}
	if len(svc.filter.Statuses) != 2 ||
		svc.filter.Statuses[0] != domain.ModerationCaseOpen ||
		svc.filter.Statuses[1] != domain.ModerationCaseActionFailed ||
		svc.filter.AssignedTo != "alice" ||
		svc.filter.Target != (domain.Peer{Type: domain.PeerTypeUser, ID: 99}) ||
		svc.filter.Limit != 25 {
		t.Fatalf("filter=%+v", svc.filter)
	}

	decisionRequest := httptest.NewRequest(
		http.MethodPost, "/v1/moderation/cases/7/decide",
		strings.NewReader(`{"expected_version":3,"actor":"alice","reason":"confirmed","command_id":"decision-7","kind":"violation","actions":[{"kind":"mark_scam","payload":{}}]}`),
	)
	decisionRequest.Header.Set("Authorization", "Bearer secret")
	decision := httptest.NewRecorder()
	srv.routes().ServeHTTP(decision, decisionRequest)
	if decision.Code != http.StatusOK ||
		!strings.Contains(decision.Body.String(), `"created":true`) ||
		svc.decision.CaseID != 7 || svc.decision.ExpectedVersion != 3 ||
		svc.decision.Kind != domain.ModerationDecisionViolation ||
		len(svc.decision.Actions) != 1 ||
		svc.decision.Actions[0].Kind != domain.ModerationActionMarkScam {
		t.Fatalf("decision status=%d request=%+v body=%s",
			decision.Code, svc.decision, decision.Body.String())
	}

	reviewRequest := httptest.NewRequest(
		http.MethodPost, "/v1/moderation/cases/7/appeals/8/review",
		strings.NewReader(`{"expected_version":5,"actor":"bob","reason":"appeal accepted","command_id":"appeal-8","granted":true,"actions":[{"kind":"clear_peer_flags","payload":{}}]}`),
	)
	reviewRequest.Header.Set("Authorization", "Bearer secret")
	review := httptest.NewRecorder()
	srv.routes().ServeHTTP(review, reviewRequest)
	if review.Code != http.StatusOK ||
		svc.appealReview.CaseID != 7 || svc.appealReview.AppealID != 8 ||
		svc.appealReview.Kind != domain.ModerationDecisionAppealGrant ||
		len(svc.appealReview.Actions) != 1 ||
		svc.appealReview.Actions[0].Kind != domain.ModerationActionClearPeerFlags {
		t.Fatalf("review status=%d request=%+v body=%s",
			review.Code, svc.appealReview, review.Body.String())
	}
}

type emptyModerationCollectionsService struct {
	fakeService
}

func (emptyModerationCollectionsService) ModerationCases(
	context.Context,
	domain.ModerationCaseFilter,
) ([]domain.ModerationCase, error) {
	return nil, nil
}

func (emptyModerationCollectionsService) ModerationCase(
	_ context.Context,
	caseID int64,
) (domain.ModerationCaseDetail, bool, error) {
	return domain.ModerationCaseDetail{
		Case:      domain.ModerationCase{ID: caseID},
		ReportIDs: []int64{9},
	}, true, nil
}

func (emptyModerationCollectionsService) ModerationReport(
	_ context.Context,
	reportID int64,
) (domain.ModerationReport, bool, error) {
	return domain.ModerationReport{
		ID:    reportID,
		Items: []domain.ModerationReportItem{{ItemID: 10}},
	}, true, nil
}

func (emptyModerationCollectionsService) DecideModerationCase(
	_ context.Context,
	request domain.ModerationDecisionRequest,
) (domain.ModerationCaseDetail, bool, error) {
	return domain.ModerationCaseDetail{
		Case:      domain.ModerationCase{ID: request.CaseID},
		ReportIDs: []int64{9},
	}, true, nil
}

func (emptyModerationCollectionsService) ReviewModerationAppeal(
	_ context.Context,
	request domain.ModerationDecisionRequest,
) (domain.ModerationCaseDetail, bool, error) {
	return domain.ModerationCaseDetail{
		Case:      domain.ModerationCase{ID: request.CaseID},
		ReportIDs: []int64{9},
	}, true, nil
}

func TestAdminAPIModerationCollectionsAreJSONArrays(t *testing.T) {
	srv := &Server{token: "secret", svc: emptyModerationCollectionsService{}}
	tests := []struct {
		name         string
		method       string
		path         string
		body         string
		keys         []string
		nonEmptyKeys []string
		nested       string
	}{
		{
			name: "empty queue", method: http.MethodGet,
			path: "/v1/moderation/cases", keys: []string{"cases"},
		},
		{
			name: "fresh case", method: http.MethodGet,
			path:         "/v1/moderation/cases/7",
			keys:         []string{"Decisions", "Actions", "Appeals"},
			nonEmptyKeys: []string{"ReportIDs"},
		},
		{
			name: "report without media holds", method: http.MethodGet,
			path:         "/v1/moderation/reports/9",
			keys:         []string{"MediaHolds"},
			nonEmptyKeys: []string{"Items"},
		},
		{
			name: "decision response", method: http.MethodPost,
			path: "/v1/moderation/cases/7/decide", body: `{}`,
			nested:       "case",
			keys:         []string{"Decisions", "Actions", "Appeals"},
			nonEmptyKeys: []string{"ReportIDs"},
		},
		{
			name: "appeal review response", method: http.MethodPost,
			path: "/v1/moderation/cases/7/appeals/8/review", body: `{}`,
			nested:       "case",
			keys:         []string{"Decisions", "Actions", "Appeals"},
			nonEmptyKeys: []string{"ReportIDs"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(tt.method, tt.path, strings.NewReader(tt.body))
			req.Header.Set("Authorization", "Bearer secret")
			rec := httptest.NewRecorder()
			srv.routes().ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
			}
			var response map[string]any
			if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
				t.Fatalf("decode response: %v", err)
			}
			if tt.nested != "" {
				nestedValue := response[tt.nested]
				var ok bool
				response, ok = nestedValue.(map[string]any)
				if !ok {
					t.Fatalf("%s=%T, want object; body=%s",
						tt.nested, nestedValue, rec.Body.String())
				}
			}
			for _, key := range tt.keys {
				value, ok := response[key]
				if !ok {
					t.Fatalf("%s missing; body=%s", key, rec.Body.String())
				}
				items, ok := value.([]any)
				if !ok || len(items) != 0 {
					t.Fatalf("%s=%#v, want empty JSON array; body=%s",
						key, value, rec.Body.String())
				}
			}
			for _, key := range tt.nonEmptyKeys {
				value, ok := response[key]
				if !ok {
					t.Fatalf("%s missing; body=%s", key, rec.Body.String())
				}
				items, ok := value.([]any)
				if !ok || len(items) == 0 {
					t.Fatalf("%s=%#v, want non-empty JSON array; body=%s",
						key, value, rec.Body.String())
				}
			}
		})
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

type captureDebitStarsService struct {
	fakeService
	req admin.DebitStarsRequest
}

func (s *captureDebitStarsService) DebitStars(_ context.Context, req admin.DebitStarsRequest) (admin.CommandResult, error) {
	s.req = req
	return admin.CommandResult{CommandID: req.CommandID, Status: "completed", DryRun: req.DryRun}, nil
}

func TestAdminAPIDebitStars(t *testing.T) {
	svc := &captureDebitStarsService{}
	srv := &Server{token: "secret", svc: svc}
	req := httptest.NewRequest(http.MethodPost, "/v1/accounts/debit-stars", strings.NewReader(`{"command_id":"refund-1","actor":"bot","reason":"refund","user_id":1001,"amount":20}`))
	req.Header.Set("Authorization", "Bearer secret")
	rec := httptest.NewRecorder()
	srv.routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || svc.req.UserID != 1001 || svc.req.Amount != 20 || svc.req.CommandID != "refund-1" {
		t.Fatalf("status=%d request=%+v body=%s", rec.Code, svc.req, rec.Body.String())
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
	metadata := `{"command_id":"pool-1","actor":"ops","reason":"pool","dry_run":true,"upgrade_stars":125,"supply_total":100,"slug_prefix":"cake","models":[{"name":"Ruby","rarity_permille":500,"sort_order":0,"file_key":"model-0"},{"name":"Sapphire","rarity_permille":500,"sort_order":1,"file_key":"model-1"}],"patterns":[{"name":"Stars","rarity_permille":500,"sort_order":0,"file_key":"pattern-0"},{"name":"Moons","rarity_permille":500,"sort_order":1,"file_key":"pattern-1"}],"backdrops":[{"name":"Night","backdrop_id":1,"center_color":1122867,"edge_color":2241348,"pattern_color":3359829,"text_color":16777215,"rarity_permille":500,"sort_order":0},{"name":"Day","backdrop_id":2,"center_color":11189196,"edge_color":7833753,"pattern_color":14544639,"text_color":1118481,"rarity_permille":500,"sort_order":1}]}`
	if err := writer.WriteField("metadata", metadata); err != nil {
		t.Fatal(err)
	}
	for key, name := range map[string]string{
		"model-0": "ruby.lottie", "model-1": "sapphire.lottie",
		"pattern-0": "stars.tgs", "pattern-1": "moons.tgs",
	} {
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
	if svc.req.GiftID != 11 || len(svc.req.Models) != 2 || svc.req.Models[0].FileName != "ruby.lottie" ||
		string(svc.req.Patterns[0].Data) != "pattern-0" || len(svc.req.Backdrops) != 2 || svc.req.Backdrops[1].BackdropID != 2 {
		t.Fatalf("decoded collectible request = %+v", svc.req)
	}
}

func TestCollectiblePreviewResponsePreservesInt64AsDecimalStrings(t *testing.T) {
	const maxInt64 = int64(9223372036854775807)
	got := collectiblePreviewResponse(domain.StarGiftUpgradePreview{
		GiftID:       maxInt64,
		UpgradeStars: maxInt64,
		Models: []domain.StarGiftCollectibleAttribute{{
			ID:                 maxInt64,
			Kind:               domain.StarGiftCollectibleModel,
			Name:               "Exact",
			RarityKind:         domain.StarGiftRarityPermille,
			RarityPermille:     1000,
			OfficialDocumentID: maxInt64,
		}},
	})
	if got["gift_id"] != "9223372036854775807" || got["upgrade_stars"] != "9223372036854775807" {
		t.Fatalf("preview ids = %#v", got)
	}
	models, ok := got["models"].([]map[string]any)
	if !ok || len(models) != 1 {
		t.Fatalf("preview models = %#v", got["models"])
	}
	if models[0]["id"] != "9223372036854775807" || models[0]["official_document_id"] != "9223372036854775807" {
		t.Fatalf("preview model ids = %#v", models[0])
	}
}

func TestOfficialStarGiftListItemExposesExplicitCapabilities(t *testing.T) {
	item := officialStarGiftListItem(officialgifts.GiftSummary{
		ID: 9223372036854775807, Title: "Fresh Socks", Stars: 25, ConvertStars: 10, UpgradeStars: 50,
		UpgradeVariants: 6000, ModelCount: 10, PatternCount: 20, BackdropCount: 30, CraftedModelCount: 2,
	})
	if item["source_gift_id"] != "9223372036854775807" || item["title"] != "Fresh Socks" ||
		item["upgrade_variants"] != 6000 || item["can_upgrade"] != true || item["can_craft"] != true {
		t.Fatalf("official gift item = %#v", item)
	}
	item = officialStarGiftListItem(officialgifts.GiftSummary{
		ID: 1, UpgradeStars: 0, ModelCount: 1, PatternCount: 1, BackdropCount: 1, CraftedModelCount: 1,
	})
	if item["can_upgrade"] != false || item["can_craft"] != false {
		t.Fatalf("unavailable official gift capabilities = %#v", item)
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

func (fakeService) CreateBot(_ context.Context, req admin.CreateBotRequest) (admin.CommandResult, error) {
	return admin.CommandResult{CommandID: req.CommandID, Status: "completed", DryRun: req.DryRun}, nil
}

func (fakeService) DeleteBot(_ context.Context, req admin.DeleteBotRequest) (admin.CommandResult, error) {
	return admin.CommandResult{CommandID: req.CommandID, Status: "completed", DryRun: req.DryRun}, nil
}

func (fakeService) ExportBotToken(_ context.Context, req admin.ExportBotTokenRequest) (admin.CommandResult, error) {
	return admin.CommandResult{CommandID: req.CommandID, Status: "completed", DryRun: req.DryRun}, nil
}

func (fakeService) SetUserFlags(_ context.Context, req admin.SetUserFlagsRequest) (admin.CommandResult, error) {
	return admin.CommandResult{CommandID: req.CommandID, Status: "completed", DryRun: req.DryRun}, nil
}

func (fakeService) SetChannelFlags(_ context.Context, req admin.SetChannelFlagsRequest) (admin.CommandResult, error) {
	return admin.CommandResult{CommandID: req.CommandID, Status: "completed", DryRun: req.DryRun}, nil
}

func (fakeService) SetSupport(_ context.Context, req admin.SetSupportRequest) (admin.CommandResult, error) {
	return admin.CommandResult{CommandID: req.CommandID, Status: "completed", DryRun: req.DryRun}, nil
}

func (fakeService) GiveGift(_ context.Context, req admin.GiveGiftRequest) (admin.CommandResult, error) {
	return admin.CommandResult{CommandID: req.CommandID, Status: "completed", DryRun: req.DryRun}, nil
}

func (fakeService) SetUsername(_ context.Context, req admin.SetUsernameRequest) (admin.CommandResult, error) {
	return admin.CommandResult{CommandID: req.CommandID, Status: "completed", DryRun: req.DryRun}, nil
}

func (fakeService) SetProfile(_ context.Context, req admin.SetProfileRequest) (admin.CommandResult, error) {
	return admin.CommandResult{CommandID: req.CommandID, Status: "completed", DryRun: req.DryRun}, nil
}

func (fakeService) SetPhone(_ context.Context, req admin.SetPhoneRequest) (admin.CommandResult, error) {
	return admin.CommandResult{CommandID: req.CommandID, Status: "completed", DryRun: req.DryRun}, nil
}

func (fakeService) SetLoginEmail(_ context.Context, req admin.SetLoginEmailRequest) (admin.CommandResult, error) {
	return admin.CommandResult{CommandID: req.CommandID, Status: "completed", DryRun: req.DryRun}, nil
}

func (fakeService) AccountAvatar(context.Context, int64) ([]byte, string, bool, error) {
	return nil, "", false, nil
}

func (fakeService) SetAccountAvatar(_ context.Context, req admin.SetAccountAvatarRequest) (admin.CommandResult, error) {
	return admin.CommandResult{CommandID: req.CommandID, Status: "completed", DryRun: req.DryRun}, nil
}

func (fakeService) ChannelAvatar(context.Context, int64) ([]byte, string, bool, error) {
	return nil, "", false, nil
}

func (fakeService) SetChannelAvatar(_ context.Context, req admin.SetChannelAvatarRequest) (admin.CommandResult, error) {
	return admin.CommandResult{CommandID: req.CommandID, Status: "completed", DryRun: req.DryRun}, nil
}

func (fakeService) SetUserColor(_ context.Context, req admin.SetUserColorRequest) (admin.CommandResult, error) {
	return admin.CommandResult{CommandID: req.CommandID, Status: "completed", DryRun: req.DryRun}, nil
}

func (fakeService) SetUserEmojiStatus(_ context.Context, req admin.SetUserEmojiStatusRequest) (admin.CommandResult, error) {
	return admin.CommandResult{CommandID: req.CommandID, Status: "completed", DryRun: req.DryRun}, nil
}

func (fakeService) SetChannelSettings(_ context.Context, req admin.SetChannelSettingsRequest) (admin.CommandResult, error) {
	return admin.CommandResult{CommandID: req.CommandID, Status: "completed", DryRun: req.DryRun}, nil
}

func (fakeService) SetChannelUsername(_ context.Context, req admin.SetChannelUsernameRequest) (admin.CommandResult, error) {
	return admin.CommandResult{CommandID: req.CommandID, Status: "completed", DryRun: req.DryRun}, nil
}

func (fakeService) SetChannelColor(_ context.Context, req admin.SetChannelColorRequest) (admin.CommandResult, error) {
	return admin.CommandResult{CommandID: req.CommandID, Status: "completed", DryRun: req.DryRun}, nil
}

func (fakeService) SetChannelEmojiStatus(_ context.Context, req admin.SetChannelEmojiStatusRequest) (admin.CommandResult, error) {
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

func (fakeService) SetStickerSetArchived(_ context.Context, req admin.SetStickerSetArchivedRequest) (admin.CommandResult, error) {
	return admin.CommandResult{CommandID: req.CommandID, Status: "completed", DryRun: req.DryRun}, nil
}

func (fakeService) SetStickerSetSortOrder(_ context.Context, req admin.SetStickerSetSortOrderRequest) (admin.CommandResult, error) {
	return admin.CommandResult{CommandID: req.CommandID, Status: "completed", DryRun: req.DryRun}, nil
}

func (fakeService) RenameStickerSet(_ context.Context, req admin.RenameStickerSetRequest) (admin.CommandResult, error) {
	return admin.CommandResult{CommandID: req.CommandID, Status: "completed", DryRun: req.DryRun}, nil
}

func (fakeService) DeleteStickerSet(_ context.Context, req admin.DeleteStickerSetRequest) (admin.CommandResult, error) {
	return admin.CommandResult{CommandID: req.CommandID, Status: "completed", DryRun: req.DryRun}, nil
}

func (fakeService) CreateStickerSet(_ context.Context, req admin.CreateStickerSetRequest) (admin.CommandResult, error) {
	return admin.CommandResult{CommandID: req.CommandID, Status: "completed", DryRun: req.DryRun}, nil
}

func (fakeService) RemoveStickerFromSet(_ context.Context, req admin.RemoveStickerFromSetRequest) (admin.CommandResult, error) {
	return admin.CommandResult{CommandID: req.CommandID, Status: "completed", DryRun: req.DryRun}, nil
}

func (fakeService) StickerDocumentAnimation(context.Context, int64) ([]byte, string, bool, error) {
	return nil, "", false, nil
}

func (fakeService) ImportStarGift(_ context.Context, req admin.ImportStarGiftRequest) (admin.CommandResult, error) {
	return admin.CommandResult{CommandID: req.CommandID, Status: "completed", DryRun: req.DryRun}, nil
}

func (fakeService) ImportOfficialStarGift(_ context.Context, req admin.ImportOfficialStarGiftRequest) (admin.CommandResult, error) {
	return admin.CommandResult{CommandID: req.CommandID, Status: "completed", DryRun: req.DryRun}, nil
}

func (fakeService) OfficialStarGifts(context.Context) ([]officialgifts.GiftSummary, error) {
	return nil, nil
}

func (fakeService) OfficialStarGiftAnimation(context.Context, string) ([]byte, bool, error) {
	return []byte(`{"v":"5.7","w":512,"h":512}`), true, nil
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

func (fakeService) EmojiAnimation(context.Context, int64) ([]byte, bool, error) {
	return []byte(`{"v":"5.7","w":100,"h":100}`), true, nil
}

func (fakeService) GifCatalog(context.Context) ([]domain.GifCatalogEntry, error) { return nil, nil }
func (fakeService) CreateGifCatalogEntry(_ context.Context, req admin.CreateGifCatalogEntryRequest) (admin.CommandResult, error) {
	return admin.CommandResult{CommandID: req.CommandID, Status: "completed", DryRun: req.DryRun}, nil
}
func (fakeService) SetGifCatalogEnabled(_ context.Context, req admin.SetGifCatalogEnabledRequest) (admin.CommandResult, error) {
	return admin.CommandResult{CommandID: req.CommandID, Status: "completed", DryRun: req.DryRun}, nil
}
func (fakeService) SetGifCatalogSortOrder(_ context.Context, req admin.SetGifCatalogSortOrderRequest) (admin.CommandResult, error) {
	return admin.CommandResult{CommandID: req.CommandID, Status: "completed", DryRun: req.DryRun}, nil
}
func (fakeService) DeleteGifCatalogEntry(_ context.Context, req admin.DeleteGifCatalogEntryRequest) (admin.CommandResult, error) {
	return admin.CommandResult{CommandID: req.CommandID, Status: "completed", DryRun: req.DryRun}, nil
}
func (fakeService) GifCatalogDocumentPreview(context.Context, int64) ([]byte, string, bool, error) {
	return nil, "", false, nil
}

func (fakeService) StarGiftCollectibles(context.Context, int64) (domain.StarGiftUpgradePreview, bool, error) {
	return domain.StarGiftUpgradePreview{}, false, nil
}

func (fakeService) StarGiftCollectibleAnimation(context.Context, int64, domain.StarGiftCollectibleAttributeKind, int64) ([]byte, bool, error) {
	return []byte(`{"v":"5.7","w":512,"h":512}`), true, nil
}

func (fakeService) ModerationCases(context.Context, domain.ModerationCaseFilter) ([]domain.ModerationCase, error) {
	return nil, nil
}

func (fakeService) ModerationCase(context.Context, int64) (domain.ModerationCaseDetail, bool, error) {
	return domain.ModerationCaseDetail{}, false, nil
}

func (fakeService) ModerationReport(context.Context, int64) (domain.ModerationReport, bool, error) {
	return domain.ModerationReport{}, false, nil
}

func (fakeService) ClaimModerationCase(context.Context, int64, int64, string) (domain.ModerationCase, error) {
	return domain.ModerationCase{}, nil
}

func (fakeService) DecideModerationCase(context.Context, domain.ModerationDecisionRequest) (domain.ModerationCaseDetail, bool, error) {
	return domain.ModerationCaseDetail{}, true, nil
}

func (fakeService) SubmitModerationAppeal(context.Context, int64, int64, string) (domain.ModerationAppeal, bool, error) {
	return domain.ModerationAppeal{}, true, nil
}

func (fakeService) ReviewModerationAppeal(context.Context, domain.ModerationDecisionRequest) (domain.ModerationCaseDetail, bool, error) {
	return domain.ModerationCaseDetail{}, true, nil
}

type captureCollectibleUsernameService struct {
	fakeService
	mint     admin.MintCollectibleUsernameRequest
	transfer admin.TransferCollectibleUsernameRequest
	revoke   admin.RevokeCollectibleUsernameRequest
	del      admin.DeleteCollectibleUsernameRequest
	filter   domain.CollectibleUsernameFilter
	assetID  int64
}

func (s *captureCollectibleUsernameService) MintCollectibleUsername(_ context.Context, req admin.MintCollectibleUsernameRequest) (admin.CommandResult, error) {
	s.mint = req
	return admin.CommandResult{CommandID: req.CommandID, Status: "completed", DryRun: req.DryRun}, nil
}

func (s *captureCollectibleUsernameService) TransferCollectibleUsername(_ context.Context, req admin.TransferCollectibleUsernameRequest) (admin.CommandResult, error) {
	s.transfer = req
	return admin.CommandResult{CommandID: req.CommandID, Status: "completed", DryRun: req.DryRun}, nil
}

func (s *captureCollectibleUsernameService) RevokeCollectibleUsername(_ context.Context, req admin.RevokeCollectibleUsernameRequest) (admin.CommandResult, error) {
	s.revoke = req
	return admin.CommandResult{CommandID: req.CommandID, Status: "completed", DryRun: req.DryRun}, nil
}

func (s *captureCollectibleUsernameService) DeleteCollectibleUsername(_ context.Context, req admin.DeleteCollectibleUsernameRequest) (admin.CommandResult, error) {
	s.del = req
	return admin.CommandResult{CommandID: req.CommandID, Status: "completed", DryRun: req.DryRun}, nil
}

func (s *captureCollectibleUsernameService) CollectibleUsernames(_ context.Context, filter domain.CollectibleUsernameFilter) ([]domain.CollectibleUsername, error) {
	s.filter = filter
	return []domain.CollectibleUsername{maxInt64Collectible()}, nil
}

func (s *captureCollectibleUsernameService) CollectibleUsernameByID(_ context.Context, id int64) (domain.CollectibleUsername, error) {
	s.assetID = id
	asset := maxInt64Collectible()
	asset.ID = id
	return asset, nil
}

func (s *captureCollectibleUsernameService) CollectibleUsernameTransfers(_ context.Context, collectibleID int64, _ int) ([]domain.CollectibleUsernameTransfer, error) {
	return []domain.CollectibleUsernameTransfer{{
		ID:            9223372036854775807,
		CollectibleID: collectibleID,
		Kind:          domain.CollectibleUsernameKindMint,
		To:            domain.Peer{Type: domain.PeerTypeUser, ID: 1001},
		Currency:      domain.CollectibleCurrencyTON,
		Amount:        9223372036854775807,
		Actor:         "ops",
	}}, nil
}

func maxInt64Collectible() domain.CollectibleUsername {
	return domain.CollectibleUsername{
		ID:             9223372036854775807,
		Username:       "durov",
		Status:         domain.CollectibleUsernameStatusOwned,
		Owner:          domain.Peer{Type: domain.PeerTypeUser, ID: 1001},
		Currency:       domain.CollectibleCurrencyTON,
		Amount:         9223372036854775807,
		CryptoCurrency: domain.CollectibleCryptoCurrencyTON,
		CryptoAmount:   9223372036854775807,
		Version:        9223372036854775807,
	}
}

type captureAccountRatingService struct {
	fakeService
	recompute admin.RecomputeAccountRatingRequest
	adjust    admin.AdjustAccountRatingRequest
	filter    domain.AccountRatingFilter
}

func (s *captureAccountRatingService) RecomputeAccountRating(_ context.Context, req admin.RecomputeAccountRatingRequest) (admin.CommandResult, error) {
	s.recompute = req
	return admin.CommandResult{CommandID: req.CommandID, Status: "completed", DryRun: req.DryRun}, nil
}

func (s *captureAccountRatingService) AdjustAccountRating(_ context.Context, req admin.AdjustAccountRatingRequest) (admin.CommandResult, error) {
	s.adjust = req
	return admin.CommandResult{CommandID: req.CommandID, Status: "completed", DryRun: req.DryRun}, nil
}

func (s *captureAccountRatingService) AccountRatings(_ context.Context, filter domain.AccountRatingFilter) ([]domain.AccountRating, error) {
	s.filter = filter
	return []domain.AccountRating{maxInt64Rating()}, nil
}

func (s *captureAccountRatingService) AccountRating(_ context.Context, userID int64) (domain.AccountRating, error) {
	rating := maxInt64Rating()
	rating.UserID = userID
	return rating, nil
}

func (s *captureAccountRatingService) AccountRatingEvents(_ context.Context, userID int64, _ int) ([]domain.AccountRatingEvent, error) {
	return []domain.AccountRatingEvent{{
		ID: 9223372036854775807, UserID: userID,
		Kind: domain.AccountRatingEventManual, Amount: -9223372036854775807,
		Actor: "ops", Reason: "abuse",
	}}, nil
}

func maxInt64Rating() domain.AccountRating {
	return domain.AccountRating{
		UserID:            1001,
		Level:             7,
		Stars:             9223372036854775807,
		CurrentLevelStars: 4900,
		NextLevelStars:    6400,
		HasNextLevel:      true,
		StarsComponent:    9223372036854775807,
		ManualComponent:   -1500,
		Version:           9223372036854775807,
	}
}

func TestAdminAPICollectibleUsernameCommandsRequireToken(t *testing.T) {
	srv := &Server{token: "secret", svc: fakeService{}}
	for _, path := range []string{
		"/v1/collectible-usernames/mint",
		"/v1/collectible-usernames/transfer",
		"/v1/collectible-usernames/revoke",
		"/v1/account-ratings/recompute",
		"/v1/account-ratings/adjust",
	} {
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{}`))
		rec := httptest.NewRecorder()
		srv.routes().ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("%s status=%d, want 401", path, rec.Code)
		}
	}
	for _, path := range []string{
		"/v1/collectible-usernames",
		"/v1/collectible-usernames/7",
		"/v1/account-ratings",
		"/v1/account-ratings/7",
	} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		srv.routes().ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("%s status=%d, want 401", path, rec.Code)
		}
	}
}

func TestAdminAPIMintCollectibleUsernameForwardsExactInt64AndDryRun(t *testing.T) {
	const maxInt64 = int64(9223372036854775807)
	svc := &captureCollectibleUsernameService{}
	srv := &Server{token: "secret", svc: svc}
	req := httptest.NewRequest(http.MethodPost, "/v1/collectible-usernames/mint", strings.NewReader(`{
		"command_id":"mint-1","actor":"ops","reason":"fragment import","dry_run":true,
		"username":"durov","owner_user_id":"1001","currency":"TON","amount":"9223372036854775807",
		"crypto_currency":"TON","crypto_amount":"250000000000",
		"url":"https://fragment.example/durov","purchase_date":1700000000
	}`))
	req.Header.Set("Authorization", "Bearer secret")
	rec := httptest.NewRecorder()
	srv.routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"command_id":"mint-1"`) {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"dry_run":true`) {
		t.Fatalf("dry-run was not propagated: %s", rec.Body.String())
	}
	if svc.mint.Username != "durov" || svc.mint.OwnerUserID != 1001 || svc.mint.Amount != maxInt64 ||
		svc.mint.CryptoAmount != 250000000000 || svc.mint.PurchaseDate != 1700000000 || !svc.mint.DryRun {
		t.Fatalf("decoded mint request = %+v", svc.mint)
	}
}

func TestAdminAPITransferAndRevokeCollectibleUsername(t *testing.T) {
	svc := &captureCollectibleUsernameService{}
	srv := &Server{token: "secret", svc: svc}
	transfer := httptest.NewRequest(http.MethodPost, "/v1/collectible-usernames/transfer", strings.NewReader(
		`{"command_id":"t-1","actor":"ops","reason":"sold","username":"durov","to_channel_id":"2002"}`))
	transfer.Header.Set("Authorization", "Bearer secret")
	transferRec := httptest.NewRecorder()
	srv.routes().ServeHTTP(transferRec, transfer)
	if transferRec.Code != http.StatusOK || svc.transfer.ToChannelID != 2002 || svc.transfer.Username != "durov" {
		t.Fatalf("transfer status=%d request=%+v", transferRec.Code, svc.transfer)
	}

	revoke := httptest.NewRequest(http.MethodPost, "/v1/collectible-usernames/revoke", strings.NewReader(
		`{"command_id":"r-1","actor":"ops","reason":"fraud","username":"durov","burn":true}`))
	revoke.Header.Set("Authorization", "Bearer secret")
	revokeRec := httptest.NewRecorder()
	srv.routes().ServeHTTP(revokeRec, revoke)
	if revokeRec.Code != http.StatusOK || !svc.revoke.Burn || svc.revoke.CommandID != "r-1" {
		t.Fatalf("revoke status=%d request=%+v", revokeRec.Code, svc.revoke)
	}
}

func TestAdminAPIAccountRatingCommands(t *testing.T) {
	svc := &captureAccountRatingService{}
	srv := &Server{token: "secret", svc: svc}
	recompute := httptest.NewRequest(http.MethodPost, "/v1/account-ratings/recompute", strings.NewReader(
		`{"command_id":"rc-1","actor":"ops","reason":"support ticket","dry_run":true,"user_id":"1001"}`))
	recompute.Header.Set("Authorization", "Bearer secret")
	recomputeRec := httptest.NewRecorder()
	srv.routes().ServeHTTP(recomputeRec, recompute)
	if recomputeRec.Code != http.StatusOK || svc.recompute.UserID != 1001 || !svc.recompute.DryRun {
		t.Fatalf("recompute status=%d request=%+v body=%s", recomputeRec.Code, svc.recompute, recomputeRec.Body.String())
	}

	adjust := httptest.NewRequest(http.MethodPost, "/v1/account-ratings/adjust", strings.NewReader(
		`{"command_id":"adj-1","actor":"ops","reason":"manual penalty","user_id":"1001","amount":"-2500"}`))
	adjust.Header.Set("Authorization", "Bearer secret")
	adjustRec := httptest.NewRecorder()
	srv.routes().ServeHTTP(adjustRec, adjust)
	if adjustRec.Code != http.StatusOK || svc.adjust.Amount != -2500 || svc.adjust.DryRun {
		t.Fatalf("adjust status=%d request=%+v body=%s", adjustRec.Code, svc.adjust, adjustRec.Body.String())
	}
}

func TestAdminAPICollectibleUsernameReadsUseDecimalStrings(t *testing.T) {
	svc := &captureCollectibleUsernameService{}
	srv := &Server{token: "secret", svc: svc}
	list := httptest.NewRequest(http.MethodGet,
		"/v1/collectible-usernames?status=owned&owner_user_id=1001&q=%40Durov&limit=25&before_id=42", nil)
	list.Header.Set("Authorization", "Bearer secret")
	listRec := httptest.NewRecorder()
	srv.routes().ServeHTTP(listRec, list)
	if listRec.Code != http.StatusOK {
		t.Fatalf("list status=%d body=%s", listRec.Code, listRec.Body.String())
	}
	if svc.filter.Status != domain.CollectibleUsernameStatusOwned ||
		svc.filter.Owner != (domain.Peer{Type: domain.PeerTypeUser, ID: 1001}) ||
		svc.filter.Query != "@Durov" || svc.filter.Limit != 25 || svc.filter.BeforeID != 42 {
		t.Fatalf("collectible filter = %+v", svc.filter)
	}
	if !strings.Contains(listRec.Body.String(), `"id":"9223372036854775807"`) ||
		!strings.Contains(listRec.Body.String(), `"amount":"9223372036854775807"`) {
		t.Fatalf("list body lost int64 precision: %s", listRec.Body.String())
	}

	detail := httptest.NewRequest(http.MethodGet, "/v1/collectible-usernames/77", nil)
	detail.Header.Set("Authorization", "Bearer secret")
	detailRec := httptest.NewRecorder()
	srv.routes().ServeHTTP(detailRec, detail)
	if detailRec.Code != http.StatusOK || svc.assetID != 77 {
		t.Fatalf("detail status=%d assetID=%d body=%s", detailRec.Code, svc.assetID, detailRec.Body.String())
	}
	var payload struct {
		Asset     map[string]any   `json:"asset"`
		Transfers []map[string]any `json:"transfers"`
	}
	if err := json.Unmarshal(detailRec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode detail: %v", err)
	}
	if payload.Asset["id"] != "77" || len(payload.Transfers) != 1 ||
		payload.Transfers[0]["amount"] != "9223372036854775807" ||
		payload.Transfers[0]["collectible_id"] != "77" {
		t.Fatalf("detail payload = %+v", payload)
	}
}

func TestAdminAPIAccountRatingReadsUseDecimalStrings(t *testing.T) {
	svc := &captureAccountRatingService{}
	srv := &Server{token: "secret", svc: svc}
	list := httptest.NewRequest(http.MethodGet, "/v1/account-ratings?min_level=3&user_id=1001&limit=10&before_id=99", nil)
	list.Header.Set("Authorization", "Bearer secret")
	listRec := httptest.NewRecorder()
	srv.routes().ServeHTTP(listRec, list)
	if listRec.Code != http.StatusOK {
		t.Fatalf("list status=%d body=%s", listRec.Code, listRec.Body.String())
	}
	if svc.filter.MinLevel != 3 || svc.filter.UserID != 1001 || svc.filter.Limit != 10 || svc.filter.BeforeID != 99 {
		t.Fatalf("rating filter = %+v", svc.filter)
	}
	if !strings.Contains(listRec.Body.String(), `"stars":"9223372036854775807"`) {
		t.Fatalf("rating list lost int64 precision: %s", listRec.Body.String())
	}

	detail := httptest.NewRequest(http.MethodGet, "/v1/account-ratings/1001", nil)
	detail.Header.Set("Authorization", "Bearer secret")
	detailRec := httptest.NewRecorder()
	srv.routes().ServeHTTP(detailRec, detail)
	if detailRec.Code != http.StatusOK {
		t.Fatalf("detail status=%d body=%s", detailRec.Code, detailRec.Body.String())
	}
	var payload struct {
		Rating map[string]any   `json:"rating"`
		Events []map[string]any `json:"events"`
	}
	if err := json.Unmarshal(detailRec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode detail: %v", err)
	}
	if payload.Rating["user_id"] != "1001" || payload.Rating["stars"] != "9223372036854775807" ||
		len(payload.Events) != 1 || payload.Events[0]["amount"] != "-9223372036854775807" {
		t.Fatalf("rating detail payload = %+v", payload)
	}
}

func TestAdminAPIMissingCollectibleAndRatingReportCodedErrors(t *testing.T) {
	srv := &Server{token: "secret", svc: fakeService{}}
	asset := httptest.NewRequest(http.MethodGet, "/v1/collectible-usernames/5", nil)
	asset.Header.Set("Authorization", "Bearer secret")
	assetRec := httptest.NewRecorder()
	srv.routes().ServeHTTP(assetRec, asset)
	if assetRec.Code != http.StatusNotFound ||
		!strings.Contains(assetRec.Body.String(), `"code":"`+admin.CodeCollectibleNotFound+`"`) {
		t.Fatalf("missing asset status=%d body=%s", assetRec.Code, assetRec.Body.String())
	}

	rating := httptest.NewRequest(http.MethodGet, "/v1/account-ratings/5", nil)
	rating.Header.Set("Authorization", "Bearer secret")
	ratingRec := httptest.NewRecorder()
	srv.routes().ServeHTTP(ratingRec, rating)
	if ratingRec.Code != http.StatusNotFound ||
		!strings.Contains(ratingRec.Body.String(), `"code":"`+admin.CodeRatingNotFound+`"`) {
		t.Fatalf("missing rating status=%d body=%s", ratingRec.Code, ratingRec.Body.String())
	}
}

func (fakeService) MintCollectibleUsername(_ context.Context, req admin.MintCollectibleUsernameRequest) (admin.CommandResult, error) {
	return admin.CommandResult{CommandID: req.CommandID, Status: "completed", DryRun: req.DryRun}, nil
}

func (fakeService) TransferCollectibleUsername(_ context.Context, req admin.TransferCollectibleUsernameRequest) (admin.CommandResult, error) {
	return admin.CommandResult{CommandID: req.CommandID, Status: "completed", DryRun: req.DryRun}, nil
}

func (fakeService) RevokeCollectibleUsername(_ context.Context, req admin.RevokeCollectibleUsernameRequest) (admin.CommandResult, error) {
	return admin.CommandResult{CommandID: req.CommandID, Status: "completed", DryRun: req.DryRun}, nil
}

func (fakeService) DeleteCollectibleUsername(_ context.Context, req admin.DeleteCollectibleUsernameRequest) (admin.CommandResult, error) {
	return admin.CommandResult{CommandID: req.CommandID, Status: "completed", DryRun: req.DryRun}, nil
}

func (fakeService) CollectibleUsernames(context.Context, domain.CollectibleUsernameFilter) ([]domain.CollectibleUsername, error) {
	return nil, nil
}

func (fakeService) CollectibleUsernameByID(context.Context, int64) (domain.CollectibleUsername, error) {
	return domain.CollectibleUsername{}, domain.ErrCollectibleUsernameNotFound
}

func (fakeService) CollectibleUsernameTransfers(context.Context, int64, int) ([]domain.CollectibleUsernameTransfer, error) {
	return nil, nil
}

func (fakeService) RecomputeAccountRating(_ context.Context, req admin.RecomputeAccountRatingRequest) (admin.CommandResult, error) {
	return admin.CommandResult{CommandID: req.CommandID, Status: "completed", DryRun: req.DryRun}, nil
}

func (fakeService) AdjustAccountRating(_ context.Context, req admin.AdjustAccountRatingRequest) (admin.CommandResult, error) {
	return admin.CommandResult{CommandID: req.CommandID, Status: "completed", DryRun: req.DryRun}, nil
}

func (fakeService) AccountRating(context.Context, int64) (domain.AccountRating, error) {
	return domain.AccountRating{}, domain.ErrAccountRatingNotFound
}

func (fakeService) AccountRatings(context.Context, domain.AccountRatingFilter) ([]domain.AccountRating, error) {
	return nil, nil
}

func (fakeService) AccountRatingEvents(context.Context, int64, int) ([]domain.AccountRatingEvent, error) {
	return nil, nil
}
