// SPDX-License-Identifier: MIT
package api

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/StakoCP/stako/internal/agentproto"
	"github.com/StakoCP/stako/internal/crypto"
	"github.com/StakoCP/stako/internal/store"
)

var googleOAuthTokenURL = "https://oauth2.googleapis.com/token"

type gdriveBackupConfig struct {
	Enabled         bool   `json:"enabled"`
	ClientID        string `json:"client_id,omitempty"`
	ClientSecretEnc string `json:"client_secret_enc,omitempty"`
	RefreshTokenEnc string `json:"refresh_token_enc,omitempty"`
	FolderID        string `json:"folder_id,omitempty"`
	EncryptPassEnc  string `json:"encrypt_pass_enc,omitempty"`
}

func (s *Server) loadGDriveBackupConfig(ctx context.Context, userID string) gdriveBackupConfig {
	var cfg gdriveBackupConfig
	if userID == "" {
		return cfg
	}
	if raw, err := s.store.GetSetting(ctx, "gdrive_backup_config:"+userID); err == nil && raw != "" {
		_ = json.Unmarshal([]byte(raw), &cfg)
	}
	return cfg
}

func (s *Server) handleGetGDriveBackupConfig(w http.ResponseWriter, r *http.Request) {
	ac := GetAuth(r)
	cfg := s.loadGDriveBackupConfig(r.Context(), ac.User.ID)
	WriteJSON(w, http.StatusOK, map[string]any{
		"enabled":              cfg.Enabled,
		"client_id":            cfg.ClientID,
		"folder_id":            cfg.FolderID,
		"has_client_secret":    cfg.ClientSecretEnc != "",
		"has_refresh_token":    cfg.RefreshTokenEnc != "",
		"has_encrypt_password": cfg.EncryptPassEnc != "",
	})
}

func (s *Server) handleSetGDriveBackupConfig(w http.ResponseWriter, r *http.Request) {
	ac := GetAuth(r)
	var req struct {
		Enabled         bool   `json:"enabled"`
		ClientID        string `json:"client_id"`
		ClientSecret    string `json:"client_secret"`
		RefreshToken    string `json:"refresh_token"`
		FolderID        string `json:"folder_id"`
		EncryptPassword string `json:"encrypt_password"`
	}
	if err := DecodeJSON(r, &req); err != nil {
		WriteProblem(w, http.StatusBadRequest, "validation", "Invalid request", err.Error())
		return
	}

	prev := s.loadGDriveBackupConfig(r.Context(), ac.User.ID)
	secretEnc := prev.ClientSecretEnc
	if strings.TrimSpace(req.ClientSecret) != "" {
		enc, err := s.enc.Encrypt(strings.TrimSpace(req.ClientSecret))
		if err != nil {
			WriteProblem(w, http.StatusInternalServerError, "internal", "Encryption failed", err.Error())
			return
		}
		secretEnc = enc
	}
	refreshEnc := prev.RefreshTokenEnc
	if strings.TrimSpace(req.RefreshToken) != "" {
		enc, err := s.enc.Encrypt(strings.TrimSpace(req.RefreshToken))
		if err != nil {
			WriteProblem(w, http.StatusInternalServerError, "internal", "Encryption failed", err.Error())
			return
		}
		refreshEnc = enc
	}
	passEnc := prev.EncryptPassEnc
	if strings.TrimSpace(req.EncryptPassword) != "" {
		enc, err := s.enc.Encrypt(strings.TrimSpace(req.EncryptPassword))
		if err != nil {
			WriteProblem(w, http.StatusInternalServerError, "internal", "Encryption failed", err.Error())
			return
		}
		passEnc = enc
	}

	cfg := gdriveBackupConfig{
		Enabled:         req.Enabled,
		ClientID:        strings.TrimSpace(req.ClientID),
		ClientSecretEnc: secretEnc,
		RefreshTokenEnc: refreshEnc,
		FolderID:        strings.TrimSpace(req.FolderID),
		EncryptPassEnc:  passEnc,
	}
	raw, _ := json.Marshal(cfg)
	if err := s.store.SetSetting(r.Context(), "gdrive_backup_config:"+ac.User.ID, string(raw)); err != nil {
		handleStoreErr(w, err)
		return
	}
	s.audit(r, ac.User, "backup.gdrive_config_update", "backup", "gdrive", "success", map[string]any{"enabled": cfg.Enabled})
	WriteJSON(w, http.StatusOK, map[string]any{"status": "saved", "enabled": cfg.Enabled})
}

func (s *Server) handleTestGDriveBackup(w http.ResponseWriter, r *http.Request) {
	ac := GetAuth(r)
	var req struct {
		ClientID     string `json:"client_id"`
		ClientSecret string `json:"client_secret"`
		RefreshToken string `json:"refresh_token"`
		FolderID     string `json:"folder_id"`
	}
	_ = DecodeJSON(r, &req)

	cfg := s.loadGDriveBackupConfig(r.Context(), ac.User.ID)
	clientID := strings.TrimSpace(req.ClientID)
	if clientID == "" {
		clientID = cfg.ClientID
	}
	clientSecret := strings.TrimSpace(req.ClientSecret)
	if clientSecret == "" && cfg.ClientSecretEnc != "" {
		clientSecret, _ = s.enc.Decrypt(cfg.ClientSecretEnc)
	}
	refreshToken := strings.TrimSpace(req.RefreshToken)
	if refreshToken == "" && cfg.RefreshTokenEnc != "" {
		refreshToken, _ = s.enc.Decrypt(cfg.RefreshTokenEnc)
	}
	folderID := strings.TrimSpace(req.FolderID)
	if folderID == "" {
		folderID = cfg.FolderID
	}

	if clientID == "" || clientSecret == "" || refreshToken == "" {
		WriteProblem(w, http.StatusUnprocessableEntity, "validation", "Google Drive OAuth2 credentials are required", "")
		return
	}

	res, err := s.agent.Call(r.Context(), agentproto.CmdBackupGDrive, map[string]any{
		"client_id":     clientID,
		"client_secret": clientSecret,
		"refresh_token": refreshToken,
		"folder_id":     folderID,
		"test_only":     true,
	})
	if err != nil {
		WriteProblem(w, http.StatusBadGateway, "agent_error", "Agent call failed", err.Error())
		return
	}
	if !res.OK {
		WriteProblem(w, http.StatusBadGateway, "gdrive_error", "Google Drive test failed", res.Error)
		return
	}
	WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "message": res.Output})
}

func (s *Server) handleSendBackupGDrive(w http.ResponseWriter, r *http.Request) {
	ac := GetAuth(r)
	bk, err := s.store.GetBackup(r.Context(), r.PathValue("id"))
	if err != nil {
		handleStoreErr(w, err)
		return
	}
	if ac.User.Role != "admin" && (bk.UserID == nil || *bk.UserID != ac.User.ID) {
		WriteProblem(w, http.StatusForbidden, "forbidden", "Forbidden", "")
		return
	}
	if bk.Status == "failed" {
		WriteProblem(w, http.StatusUnprocessableEntity, "validation", "Backup failed; no snapshot available to upload", "")
		return
	}

	cfg := s.loadGDriveBackupConfig(r.Context(), ac.User.ID)
	if cfg.ClientID == "" || cfg.ClientSecretEnc == "" || cfg.RefreshTokenEnc == "" {
		WriteProblem(w, http.StatusUnprocessableEntity, "validation", "Google Drive backup is not configured", "")
		return
	}
	clientSecret, err := s.enc.Decrypt(cfg.ClientSecretEnc)
	if err != nil || clientSecret == "" {
		WriteProblem(w, http.StatusInternalServerError, "internal", "Failed to decrypt Google Drive client secret", "")
		return
	}
	refreshToken, err := s.enc.Decrypt(cfg.RefreshTokenEnc)
	if err != nil || refreshToken == "" {
		WriteProblem(w, http.StatusInternalServerError, "internal", "Failed to decrypt Google Drive refresh token", "")
		return
	}
	var encPass string
	if cfg.EncryptPassEnc != "" {
		encPass, _ = s.enc.Decrypt(cfg.EncryptPassEnc)
	}

	repoURL, repoEnv := s.buildResticArgs(r.Context(), bk.Target)
	username := s.resolveBackupOwnerUsername(r.Context(), bk)
	var jobID *string
	if j, err := s.jobs.Enqueue(r.Context(), "backup.gdrive", ac.User.ID, map[string]any{
		"id":               bk.ID,
		"kind":             bk.Kind,
		"target":           bk.Target,
		"username":         username,
		"repo_url":         repoURL,
		"repo_env":         repoEnv,
		"client_id":        cfg.ClientID,
		"client_secret":    clientSecret,
		"refresh_token":    refreshToken,
		"folder_id":        cfg.FolderID,
		"encrypt_password": encPass,
	}); err == nil {
		jobID = &j.ID
	}
	s.audit(r, ac.User, "backup.gdrive", "backup", bk.ID, "success", nil)
	WriteJSON(w, http.StatusAccepted, map[string]any{"job_id": jobID})
}

func (s *Server) resolveBackupOwnerUsername(ctx context.Context, bk *store.Backup) string {
	if bk != nil && bk.UserID != nil && *bk.UserID != "" {
		if u, err := s.store.GetUserByID(ctx, *bk.UserID); err == nil && u.Username != "" {
			return u.Username
		}
	}
	return ""
}

func (s *Server) handleRcloneStatus(w http.ResponseWriter, r *http.Request) {
	ac := GetAuth(r)
	if ac.User.Role != "admin" {
		WriteProblem(w, http.StatusForbidden, "forbidden", "Admin only", "")
		return
	}
	res, err := s.agent.Call(r.Context(), agentproto.CmdBackupRcloneStatus, nil)
	if err != nil {
		WriteProblem(w, http.StatusBadGateway, "agent_error", "Agent call failed", err.Error())
		return
	}
	if !res.OK {
		WriteProblem(w, http.StatusBadGateway, "rclone_error", "Failed to check rclone status", res.Error)
		return
	}
	if res.DryRun {
		if _, ok := res.Data["installed"]; !ok {
			WriteJSON(w, http.StatusOK, map[string]any{
				"installed":     true,
				"version":       "rclone (dry-run)",
				"config_exists": false,
				"config_path":   "/etc/stako/rclone.conf",
				"remotes":       []string{},
				"dry_run":       true,
			})
			return
		}
	}
	WriteJSON(w, http.StatusOK, res.Data)
}

func (s *Server) handleRcloneInstall(w http.ResponseWriter, r *http.Request) {
	ac := GetAuth(r)
	if ac.User.Role != "admin" {
		WriteProblem(w, http.StatusForbidden, "forbidden", "Admin only", "")
		return
	}
	var jobID *string
	if j, err := s.jobs.Enqueue(r.Context(), "backup.rclone.install", ac.User.ID, map[string]any{}); err == nil {
		jobID = &j.ID
	}
	s.audit(r, ac.User, "backup.rclone_install", "backup", "rclone", "success", nil)
	WriteJSON(w, http.StatusAccepted, map[string]any{"job_id": jobID})
}

type gdriveOAuthState struct {
	UserID      string `json:"user_id"`
	RedirectURI string `json:"redirect_uri"`
	ExpiresAt   int64  `json:"expires_at"`
}

func (s *Server) handleGDriveOAuthStart(w http.ResponseWriter, r *http.Request) {
	ac := GetAuth(r)
	var req struct {
		ClientID     string `json:"client_id"`
		ClientSecret string `json:"client_secret"`
		RedirectURI  string `json:"redirect_uri"`
	}
	_ = DecodeJSON(r, &req)

	cfg := s.loadGDriveBackupConfig(r.Context(), ac.User.ID)
	clientID := strings.TrimSpace(req.ClientID)
	if clientID == "" {
		clientID = cfg.ClientID
	}
	clientSecret := strings.TrimSpace(req.ClientSecret)
	if clientSecret == "" && cfg.ClientSecretEnc != "" {
		clientSecret, _ = s.enc.Decrypt(cfg.ClientSecretEnc)
	}
	if clientID == "" || clientSecret == "" {
		WriteProblem(w, http.StatusUnprocessableEntity, "validation", "Google OAuth2 Client ID and Client Secret are required", "")
		return
	}

	// Persist client_id / client_secret so the callback can exchange the code without requiring a separate Save click.
	changed := false
	if clientID != cfg.ClientID {
		cfg.ClientID = clientID
		changed = true
	}
	if strings.TrimSpace(req.ClientSecret) != "" {
		enc, err := s.enc.Encrypt(clientSecret)
		if err != nil {
			WriteProblem(w, http.StatusInternalServerError, "internal", "Encryption failed", err.Error())
			return
		}
		cfg.ClientSecretEnc = enc
		changed = true
	}
	if changed {
		rawCfg, _ := json.Marshal(cfg)
		if err := s.store.SetSetting(r.Context(), "gdrive_backup_config:"+ac.User.ID, string(rawCfg)); err != nil {
			handleStoreErr(w, err)
			return
		}
	}

	redirectURI := strings.TrimSpace(req.RedirectURI)
	if redirectURI == "" {
		scheme := "https"
		if r.TLS == nil && !strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
			scheme = "http"
		}
		redirectURI = fmt.Sprintf("%s://%s/api/v1/backups/gdrive/oauth/callback", scheme, r.Host)
	}
	if !strings.HasPrefix(redirectURI, "http://") && !strings.HasPrefix(redirectURI, "https://") {
		WriteProblem(w, http.StatusUnprocessableEntity, "validation", "Invalid redirect_uri", "")
		return
	}

	state, err := crypto.RandomID("gdstate")
	if err != nil {
		WriteProblem(w, http.StatusInternalServerError, "internal", "Failed to generate OAuth state", err.Error())
		return
	}
	stPayload, _ := json.Marshal(gdriveOAuthState{
		UserID:      ac.User.ID,
		RedirectURI: redirectURI,
		ExpiresAt:   time.Now().Add(10 * time.Minute).Unix(),
	})
	if err := s.store.SetSetting(r.Context(), "gdrive_oauth_state:"+state, string(stPayload)); err != nil {
		handleStoreErr(w, err)
		return
	}

	q := url.Values{}
	q.Set("client_id", clientID)
	q.Set("redirect_uri", redirectURI)
	q.Set("response_type", "code")
	q.Set("scope", "https://www.googleapis.com/auth/drive.file")
	q.Set("access_type", "offline")
	q.Set("prompt", "consent")
	q.Set("include_granted_scopes", "true")
	q.Set("state", state)

	authURL := "https://accounts.google.com/o/oauth2/v2/auth?" + q.Encode()
	WriteJSON(w, http.StatusOK, map[string]any{
		"auth_url":     authURL,
		"redirect_uri": redirectURI,
	})
}

func (s *Server) handleGDriveOAuthCallback(w http.ResponseWriter, r *http.Request) {
	state := strings.TrimSpace(r.URL.Query().Get("state"))
	code := strings.TrimSpace(r.URL.Query().Get("code"))
	oauthErr := strings.TrimSpace(r.URL.Query().Get("error"))

	if state == "" {
		writeGDriveOAuthHTML(w, http.StatusBadRequest, false, "Missing OAuth2 state parameter.")
		return
	}
	rawState, err := s.store.GetSetting(r.Context(), "gdrive_oauth_state:"+state)
	// Single-use state: clear immediately.
	_ = s.store.SetSetting(r.Context(), "gdrive_oauth_state:"+state, "")
	if err != nil || rawState == "" {
		writeGDriveOAuthHTML(w, http.StatusBadRequest, false, "Invalid or expired OAuth2 session. Please try again from Stako Backups.")
		return
	}
	var st gdriveOAuthState
	if err := json.Unmarshal([]byte(rawState), &st); err != nil || st.UserID == "" || time.Now().Unix() > st.ExpiresAt {
		writeGDriveOAuthHTML(w, http.StatusBadRequest, false, "OAuth2 session expired. Please try again.")
		return
	}
	if oauthErr != "" {
		writeGDriveOAuthHTML(w, http.StatusBadRequest, false, "Google authorization failed: "+oauthErr)
		return
	}
	if code == "" {
		writeGDriveOAuthHTML(w, http.StatusBadRequest, false, "Missing authorization code from Google.")
		return
	}

	cfg := s.loadGDriveBackupConfig(r.Context(), st.UserID)
	clientSecret := ""
	if cfg.ClientSecretEnc != "" {
		clientSecret, _ = s.enc.Decrypt(cfg.ClientSecretEnc)
	}
	if cfg.ClientID == "" || clientSecret == "" {
		writeGDriveOAuthHTML(w, http.StatusBadRequest, false, "Google Drive Client ID or Client Secret is not configured.")
		return
	}

	form := url.Values{}
	form.Set("code", code)
	form.Set("client_id", cfg.ClientID)
	form.Set("client_secret", clientSecret)
	form.Set("redirect_uri", st.RedirectURI)
	form.Set("grant_type", "authorization_code")

	httpClient := &http.Client{Timeout: 20 * time.Second}
	res, err := httpClient.PostForm(googleOAuthTokenURL, form)
	if err != nil {
		writeGDriveOAuthHTML(w, http.StatusBadGateway, false, "Failed to contact Google OAuth2 server: "+err.Error())
		return
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(res.Body, 8192))
	if res.StatusCode >= 300 {
		writeGDriveOAuthHTML(w, http.StatusBadGateway, false, fmt.Sprintf("Google token exchange HTTP %d: %s", res.StatusCode, strings.TrimSpace(string(body))))
		return
	}
	var tok struct {
		RefreshToken string `json:"refresh_token"`
		AccessToken  string `json:"access_token"`
		Error        string `json:"error"`
		ErrorDesc    string `json:"error_description"`
	}
	if err := json.Unmarshal(body, &tok); err != nil {
		writeGDriveOAuthHTML(w, http.StatusBadGateway, false, "Failed to parse Google OAuth2 response.")
		return
	}
	if tok.RefreshToken == "" {
		msg := "Google did not return a refresh_token. Please remove Stako's access in your Google Account permissions and try connecting again."
		if tok.Error != "" {
			msg = fmt.Sprintf("Google OAuth2 error: %s %s", tok.Error, tok.ErrorDesc)
		}
		writeGDriveOAuthHTML(w, http.StatusBadGateway, false, msg)
		return
	}

	encRefresh, err := s.enc.Encrypt(tok.RefreshToken)
	if err != nil {
		writeGDriveOAuthHTML(w, http.StatusInternalServerError, false, "Failed to encrypt refresh token.")
		return
	}
	cfg.RefreshTokenEnc = encRefresh
	cfg.Enabled = true
	rawCfg, _ := json.Marshal(cfg)
	if err := s.store.SetSetting(r.Context(), "gdrive_backup_config:"+st.UserID, string(rawCfg)); err != nil {
		writeGDriveOAuthHTML(w, http.StatusInternalServerError, false, "Failed to save Google Drive configuration.")
		return
	}

	writeGDriveOAuthHTML(w, http.StatusOK, true, "Google Drive connected successfully! You can close this window.")
}

func writeGDriveOAuthHTML(w http.ResponseWriter, status int, ok bool, message string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	okStr := "false"
	if ok {
		okStr = "true"
	}
	msgJSON, _ := json.Marshal(message)
	_, _ = fmt.Fprintf(w, `<!doctype html>
<html><head><meta charset="utf-8"><title>Stako Google Drive</title>
<style>body{font-family:system-ui,-apple-system,sans-serif;display:flex;align-items:center;justify-content:center;min-height:100vh;margin:0;background:#0f172a;color:#e2e8f0}
.box{max-width:440px;padding:24px;border-radius:12px;background:#1e293b;border:1px solid #334155;text-align:center}
h2{margin:0 0 12px;font-size:18px;color:%s}p{margin:0 0 16px;font-size:14px;line-height:1.5;color:#cbd5e1}
a,button{display:inline-block;padding:8px 16px;border-radius:8px;background:#3b82f6;color:#fff;text-decoration:none;border:0;cursor:pointer;font-size:14px}</style>
</head><body><div class="box"><h2>%s</h2><p>%s</p><button onclick="window.close()">Close</button></div>
<script>
(function() {
  var payload = { type: 'stako-gdrive-oauth', ok: %s, message: %s };
  try {
    if (typeof BroadcastChannel !== 'undefined') {
      var bc = new BroadcastChannel('stako-gdrive-oauth');
      bc.postMessage(payload);
      bc.close();
    }
  } catch (e) {}
  try {
    if (window.opener) {
      window.opener.postMessage(payload, window.location.origin);
    }
  } catch (e) {}
  if (%s) {
    setTimeout(function() { window.close(); }, 1000);
  }
})();
</script></body></html>`,
		map[bool]string{true: "#4ade80", false: "#f87171"}[ok],
		map[bool]string{true: "Google Drive Connected", false: "Connection Failed"}[ok],
		html.EscapeString(message),
		okStr,
		string(msgJSON),
		okStr,
	)
}
