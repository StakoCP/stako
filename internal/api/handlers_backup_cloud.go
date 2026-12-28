// SPDX-License-Identifier: MIT
package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/StakoCP/stako/internal/agentproto"
)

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
	var jobID *string
	if j, err := s.jobs.Enqueue(r.Context(), "backup.gdrive", ac.User.ID, map[string]any{
		"id":               bk.ID,
		"kind":             bk.Kind,
		"target":           bk.Target,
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
