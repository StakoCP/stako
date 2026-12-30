// SPDX-License-Identifier: MIT
package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"
)

func TestCronMatches(t *testing.T) {
	ts := time.Date(2026, 12, 28, 2, 0, 0, 0, time.UTC) // Monday (1), 02:00
	cases := []struct {
		expr string
		want bool
	}{
		{"0 2 * * *", true},
		{"0 3 * * *", false},
		{"*/15 * * * *", true},
		{"0,30 1-3 * * 1-5", true},
		{"0 2 * * 0", false},
		{"0 2 28 12 1", true},
		{"invalid", false},
	}
	for _, tc := range cases {
		if got := cronMatches(tc.expr, ts); got != tc.want {
			t.Errorf("cronMatches(%q) = %v, want %v", tc.expr, got, tc.want)
		}
	}
	sun := time.Date(2026, 12, 27, 2, 0, 0, 0, time.UTC) // Sunday (0 or 7)
	if !cronMatches("0 2 * * 7", sun) {
		t.Errorf("expected weekday 7 to match Sunday")
	}
}

func TestCheckAndRunScheduledBackups(t *testing.T) {
	srv, st, h := setupTestServer(t)
	rec := doReq(t, h, "POST", "/api/v1/auth/login", map[string]string{
		"username": "admin", "password": "Admin-Strong-Password-123",
	}, nil, "")
	if rec.Code != 200 {
		t.Fatalf("login = %d", rec.Code)
	}
	cookies := rec.Result().Cookies()
	var loginResp struct {
		CSRFToken string `json:"csrf_token"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &loginResp)
	csrf := loginResp.CSRFToken

	// Configure backup schedule and enable GDrive auto-upload for admin
	rec = doReq(t, h, "PUT", "/api/v1/backups/config", map[string]any{
		"target":        "local",
		"schedule_cron": "0 2 * * *",
	}, cookies, csrf)
	if rec.Code != 200 {
		t.Fatalf("put backup config = %d: %s", rec.Code, rec.Body.String())
	}
	rec = doReq(t, h, "PUT", "/api/v1/backups/gdrive/config", map[string]any{
		"enabled":       true,
		"client_id":     "cid",
		"client_secret": "csec",
		"refresh_token": "rtok",
	}, cookies, csrf)
	if rec.Code != 200 {
		t.Fatalf("put gdrive config = %d: %s", rec.Code, rec.Body.String())
	}

	ctx := context.Background()
	// Non-matching time should not create a backup
	srv.checkAndRunScheduledBackups(ctx, time.Date(2026, 12, 28, 3, 0, 0, 0, time.UTC))
	bks, err := st.ListBackups(ctx, nil)
	if err != nil || len(bks) != 0 {
		t.Fatalf("expected 0 backups at 03:00, got %d (err=%v)", len(bks), err)
	}

	// Matching time (02:00) should create system_config backup and enqueue backup.run + backup.gdrive
	matchTime := time.Date(2026, 12, 28, 2, 0, 0, 0, time.UTC)
	srv.checkAndRunScheduledBackups(ctx, matchTime)
	bks, err = st.ListBackups(ctx, nil)
	if err != nil || len(bks) != 1 {
		t.Fatalf("expected 1 backup at 02:00, got %d (err=%v)", len(bks), err)
	}
	if bks[0].Kind != "system_config" || bks[0].Target != "local" {
		t.Fatalf("unexpected backup: %+v", bks[0])
	}

	// Calling again in the same minute should deduplicate
	srv.checkAndRunScheduledBackups(ctx, matchTime.Add(20*time.Second))
	bks, _ = st.ListBackups(ctx, nil)
	if len(bks) != 1 {
		t.Fatalf("expected deduplicated 1 backup in same minute, got %d", len(bks))
	}
}

func TestGDriveOAuthStartAndCallback(t *testing.T) {
	_, _, h := setupTestServer(t)
	rec := doReq(t, h, "POST", "/api/v1/auth/login", map[string]string{
		"username": "admin", "password": "Admin-Strong-Password-123",
	}, nil, "")
	if rec.Code != 200 {
		t.Fatalf("login = %d", rec.Code)
	}
	cookies := rec.Result().Cookies()
	var loginResp struct {
		CSRFToken string `json:"csrf_token"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &loginResp)
	csrf := loginResp.CSRFToken

	// Start OAuth flow with client_id and client_secret
	rec = doReq(t, h, "POST", "/api/v1/backups/gdrive/oauth/start", map[string]any{
		"client_id":     "gd-client-123",
		"client_secret": "gd-secret-456",
		"redirect_uri":  "https://panel.example.com/api/v1/backups/gdrive/oauth/callback",
	}, cookies, csrf)
	if rec.Code != 200 {
		t.Fatalf("oauth start = %d: %s", rec.Code, rec.Body.String())
	}
	var startResp struct {
		AuthURL     string `json:"auth_url"`
		RedirectURI string `json:"redirect_uri"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &startResp)
	parsed, err := url.Parse(startResp.AuthURL)
	if err != nil {
		t.Fatalf("parse auth_url: %v", err)
	}
	state := parsed.Query().Get("state")
	if state == "" || parsed.Query().Get("access_type") != "offline" {
		t.Fatalf("unexpected auth_url: %s", startResp.AuthURL)
	}

	// Mock Google OAuth token endpoint
	mockGoogle := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"access_token":"ya29.test","refresh_token":"1//0g-mock-refresh-token"}`))
	}))
	defer mockGoogle.Close()
	origURL := googleOAuthTokenURL
	googleOAuthTokenURL = mockGoogle.URL
	defer func() { googleOAuthTokenURL = origURL }()

	// Hit callback as Google redirect
	rec = doReq(t, h, "GET", "/api/v1/backups/gdrive/oauth/callback?code=authcode123&state="+url.QueryEscape(state), nil, nil, "")
	if rec.Code != 200 || !bytes.Contains(rec.Body.Bytes(), []byte("Google Drive Connected")) {
		t.Fatalf("oauth callback = %d: %s", rec.Code, rec.Body.String())
	}

	// Verify config now has refresh_token and is enabled
	rec = doReq(t, h, "GET", "/api/v1/backups/gdrive/config", nil, cookies, "")
	if rec.Code != 200 || !bytes.Contains(rec.Body.Bytes(), []byte(`"has_refresh_token":true`)) || !bytes.Contains(rec.Body.Bytes(), []byte(`"enabled":true`)) {
		t.Fatalf("get gdrive config after oauth = %d: %s", rec.Code, rec.Body.String())
	}
}

func TestContainerEnvRoundTrip(t *testing.T) {
	_, _, h := setupTestServer(t)
	rec := doReq(t, h, "POST", "/api/v1/auth/login", map[string]string{
		"username": "admin", "password": "Admin-Strong-Password-123",
	}, nil, "")
	if rec.Code != 200 {
		t.Fatalf("login = %d", rec.Code)
	}
	cookies := rec.Result().Cookies()
	var loginResp struct {
		CSRFToken string `json:"csrf_token"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &loginResp)
	csrf := loginResp.CSRFToken

	longDBURL := "postgresql://adservers_toko:5QPym&m_cpExtraLongSecret12345@host.docker.internal:5432/adservers_toko?sslmode=disable&connect_timeout=10"
	rec = doReq(t, h, "POST", "/api/v1/docker/containers", map[string]any{
		"name":      "tokoapp-env-test",
		"image":     "nginx:alpine",
		"memory_mb": 256,
		"env": map[string]string{
			"DATABASE_URL": longDBURL,
		},
	}, cookies, csrf)
	if rec.Code != 201 {
		t.Fatalf("create container = %d: %s", rec.Code, rec.Body.String())
	}
	var created struct {
		Container struct {
			ID string `json:"id"`
		} `json:"container"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &created)

	// List containers must include decrypted env intact
	rec = doReq(t, h, "GET", "/api/v1/docker/containers", nil, cookies, "")
	if rec.Code != 200 {
		t.Fatalf("list containers = %d: %s", rec.Code, rec.Body.String())
	}
	var listed struct {
		Items []struct {
			ID  string            `json:"id"`
			Env map[string]string `json:"env"`
		} `json:"items"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &listed)
	found := false
	for _, it := range listed.Items {
		if it.ID == created.Container.ID {
			found = true
			if it.Env["DATABASE_URL"] != longDBURL {
				t.Fatalf("listed DATABASE_URL = %q, want %q", it.Env["DATABASE_URL"], longDBURL)
			}
		}
	}
	if !found {
		t.Fatalf("created container %s not found in list", created.Container.ID)
	}
}
