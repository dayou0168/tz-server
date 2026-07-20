package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAllowedTZAdminProxyOnlyFrozenAdminRoutes(t *testing.T) {
	allowed := []struct {
		method string
		path   string
	}{
		{http.MethodPost, "/v1/private/messages/delete/preview"},
		{http.MethodPost, "/v1/accounts/create/preview"},
		{http.MethodPost, "/v1/accounts/create/execute"},
		{http.MethodPost, "/v1/accounts/password/reset/preview"},
		{http.MethodPost, "/v1/accounts/password/reset/execute"},
		{http.MethodGet, "/v1/registration-policy"},
		{http.MethodGet, "/v1/private/conversations"},
		{http.MethodGet, "/v1/private/messages"},
		{http.MethodPost, "/v1/private/messages/delete/execute"},
		{http.MethodPost, "/v1/channels/history/purge/preview"},
		{http.MethodPost, "/v1/exports"},
		{http.MethodGet, "/v1/exports/exp-1"},
		{http.MethodGet, "/v1/exports/exp-1/download"},
	}
	for _, test := range allowed {
		if !allowedTZAdminProxy(test.method, test.path) {
			t.Fatalf("expected %s %s to be allowed", test.method, test.path)
		}
	}

	denied := []struct {
		method string
		path   string
	}{
		{http.MethodDelete, "/v1/exports/exp-1"},
		{http.MethodPost, "/v1/messages/delete"},
		{http.MethodPost, "/v1/private/messages/delete"},
		{http.MethodGet, "/v1/exports/exp-1/other"},
		{http.MethodGet, "/v1/accounts"},
		{http.MethodGet, "/v1/private/conversations/1001"},
		{http.MethodGet, "/v1/private/messages/detail"},
		{http.MethodPost, "/v1/accounts/create"},
	}
	for _, test := range denied {
		if allowedTZAdminProxy(test.method, test.path) {
			t.Fatalf("expected %s %s to be denied", test.method, test.path)
		}
	}
}

func TestTZAdminProxyForwardsPrivateRecordQueryWithoutBrowserToken(t *testing.T) {
	var gotPath, gotQuery, gotAuthorization string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotQuery = r.URL.RawQuery
		gotAuthorization = r.Header.Get("Authorization")
		writeJSON(w, http.StatusOK, map[string]any{"items": []any{}})
	}))
	defer upstream.Close()

	s := &server{cfg: uiConfig{AdminAPIURL: upstream.URL, AdminAPIToken: "private-token"}}
	req := httptest.NewRequest(http.MethodGet, "/api/tz/v1/private/conversations?owner_user_id=1001&limit=25", nil)
	res := httptest.NewRecorder()
	s.handleTZAdminAPIProxy(res, req)

	if res.Code != http.StatusOK || gotPath != "/v1/private/conversations" || gotQuery != "owner_user_id=1001&limit=25" {
		t.Fatalf("status=%d path=%q query=%q body=%s", res.Code, gotPath, gotQuery, res.Body.String())
	}
	if gotAuthorization != "Bearer private-token" {
		t.Fatalf("authorization=%q", gotAuthorization)
	}
}

func TestTZAdminProxyForwardsPrivateReadCursorQuery(t *testing.T) {
	var gotPath, gotQuery, gotAuthorization string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotQuery = r.URL.RawQuery
		gotAuthorization = r.Header.Get("Authorization")
		writeJSON(w, http.StatusOK, map[string]any{
			"owner_user_id": 1001,
			"items":         []any{},
			"has_more":      false,
			"next_cursor":   "",
		})
	}))
	defer upstream.Close()

	s := &server{cfg: uiConfig{AdminAPIURL: upstream.URL, AdminAPIToken: "private-token"}}
	req := httptest.NewRequest(http.MethodGet, "/api/tz/v1/private/conversations?owner_user_id=1001&limit=50&cursor=opaque%2Bcursor", nil)
	res := httptest.NewRecorder()

	s.handleTZAdminAPIProxy(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("status = %d", res.Code)
	}
	if gotPath != "/v1/private/conversations" {
		t.Fatalf("upstream path = %q", gotPath)
	}
	if gotQuery != "owner_user_id=1001&limit=50&cursor=opaque%2Bcursor" {
		t.Fatalf("upstream query = %q", gotQuery)
	}
	if gotAuthorization != "Bearer private-token" {
		t.Fatalf("authorization = %q", gotAuthorization)
	}
}

func TestTZAdminProxyForwardsExcelExportFormatAndIdempotencyKey(t *testing.T) {
	var gotPath, gotAuthorization, gotIdempotencyKey string
	var gotBody map[string]any
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuthorization = r.Header.Get("Authorization")
		gotIdempotencyKey = r.Header.Get("Idempotency-Key")
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Fatalf("decode upstream body: %v", err)
		}
		writeJSON(w, http.StatusAccepted, map[string]any{
			"export_id": "exp-xlsx-1",
			"status":    "queued",
			"format":    "xlsx",
		})
	}))
	defer upstream.Close()

	s := &server{cfg: uiConfig{AdminAPIURL: upstream.URL, AdminAPIToken: "private-token"}}
	req := httptest.NewRequest(http.MethodPost, "/api/tz/v1/exports", strings.NewReader(`{"conversation_type":"private_owner","owner_user_id":1001,"reason":"archive","format":"xlsx"}`))
	req.Header.Set("Idempotency-Key", "export-xlsx-command-1")
	req = req.WithContext(context.WithValue(req.Context(), actorKey{}, "console-admin"))
	res := httptest.NewRecorder()

	s.handleTZAdminAPIProxy(res, req)
	if res.Code != http.StatusAccepted {
		t.Fatalf("status = %d body=%s", res.Code, res.Body.String())
	}
	if gotPath != "/v1/exports" || gotAuthorization != "Bearer private-token" {
		t.Fatalf("path=%q authorization=%q", gotPath, gotAuthorization)
	}
	if gotIdempotencyKey != "export-xlsx-command-1" {
		t.Fatalf("idempotency key = %q", gotIdempotencyKey)
	}
	if gotBody["format"] != "xlsx" || gotBody["actor"] != "console-admin" {
		t.Fatalf("forwarded body = %#v", gotBody)
	}
}

func TestTZAdminProxyInjectsAuthenticatedActorForAccountPreview(t *testing.T) {
	t.Helper()
	var gotPath, gotAuthorization string
	var gotBody map[string]any
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuthorization = r.Header.Get("Authorization")
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatalf("read upstream body: %v", err)
		}
		if err := json.Unmarshal(raw, &gotBody); err != nil {
			t.Fatalf("decode upstream body: %v", err)
		}
		writeJSON(w, http.StatusOK, map[string]any{"status": "previewed"})
	}))
	defer upstream.Close()

	s := &server{cfg: uiConfig{AdminAPIURL: upstream.URL, AdminAPIToken: "private-token"}}
	req := httptest.NewRequest(http.MethodPost, "/api/tz/v1/accounts/create/preview", strings.NewReader(`{"actor":"spoofed","command_id":"account-1","reason":"onboarding","phone":"8613800000000","first_name":"San","password":"synthetic-password"}`))
	req = req.WithContext(context.WithValue(req.Context(), actorKey{}, "console-admin"))
	res := httptest.NewRecorder()

	s.handleTZAdminAPIProxy(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", res.Code, res.Body.String())
	}
	if gotPath != "/v1/accounts/create/preview" {
		t.Fatalf("upstream path = %q", gotPath)
	}
	if gotAuthorization != "Bearer private-token" {
		t.Fatalf("authorization = %q", gotAuthorization)
	}
	if gotBody["actor"] != "console-admin" {
		t.Fatalf("actor = %#v, want authenticated actor", gotBody["actor"])
	}
	if _, ok := gotBody["password"]; !ok {
		t.Fatal("password field was not forwarded to the frozen account-create contract")
	}
}

func TestTZAdminProxyForwardsPasswordResetWithoutEchoingIt(t *testing.T) {
	const syntheticPassword = "synthetic-reset-password"
	var gotPath string
	var gotBody map[string]any
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Fatalf("decode upstream body: %v", err)
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"command_id":       "reset-1",
			"action":           "accounts.password.reset",
			"status":           "completed",
			"already_executed": false,
			"dry_run":          false,
			"message":          "password reset completed",
			"details": map[string]any{
				"user_id":             1001,
				"password_changed_at": "2026-07-19T02:00:00Z",
				"sessions_revoked":    false,
			},
		})
	}))
	defer upstream.Close()

	s := &server{cfg: uiConfig{AdminAPIURL: upstream.URL, AdminAPIToken: "private-token"}}
	req := httptest.NewRequest(
		http.MethodPost,
		"/api/tz/v1/accounts/password/reset/execute",
		strings.NewReader(`{"command_id":"reset-1","actor":"spoofed","reason":"support ticket","user_id":1001,"password":"`+syntheticPassword+`","dry_run":false,"confirmation_token":"confirmation-1"}`),
	)
	req = req.WithContext(context.WithValue(req.Context(), actorKey{}, "console-admin"))
	res := httptest.NewRecorder()

	s.handleTZAdminAPIProxy(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("status = %d", res.Code)
	}
	if gotPath != "/v1/accounts/password/reset/execute" {
		t.Fatalf("upstream path = %q", gotPath)
	}
	if gotBody["actor"] != "console-admin" {
		t.Fatal("authenticated actor was not injected")
	}
	if _, ok := gotBody["password"]; !ok {
		t.Fatal("password field was not forwarded to the frozen reset contract")
	}
	if strings.Contains(res.Body.String(), syntheticPassword) {
		t.Fatal("password was echoed in the BFF response")
	}
}
