// SPDX-License-Identifier: MIT
package api

import (
	"context"
	"encoding/json"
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
