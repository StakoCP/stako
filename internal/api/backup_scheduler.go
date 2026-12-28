// SPDX-License-Identifier: MIT
package api

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/StakoCP/stako/internal/crypto"
	"github.com/StakoCP/stako/internal/store"
)

func (s *Server) enqueueBackupJobs(ctx context.Context, actorID string, bk *store.Backup, username, gdriveOwnerID string) *string {
	repoURL, repoEnv := s.buildResticArgs(ctx, bk.Target)
	var jobID *string
	if j, err := s.jobs.Enqueue(ctx, "backup.run", actorID, map[string]any{
		"id": bk.ID, "kind": bk.Kind, "target": bk.Target, "username": username,
		"repo_url": repoURL, "repo_env": repoEnv,
	}); err == nil {
		jobID = &j.ID
	}
	if cfg := s.loadBackupConfig(ctx); cfg.TelegramEnabled && cfg.TelegramBotTokenEnc != "" && cfg.TelegramChatID != "" {
		botToken, err := s.enc.Decrypt(cfg.TelegramBotTokenEnc)
		var encryptPass string
		if cfg.TelegramEncryptPassEnc != "" {
			encryptPass, _ = s.enc.Decrypt(cfg.TelegramEncryptPassEnc)
		}
		if err == nil && botToken != "" {
			_, _ = s.jobs.Enqueue(ctx, "backup.telegram", actorID, map[string]any{
				"id": bk.ID, "kind": bk.Kind, "target": bk.Target, "username": username,
				"repo_url": repoURL, "repo_env": repoEnv,
				"bot_token": botToken, "chat_id": cfg.TelegramChatID, "thread_id": cfg.TelegramThreadID,
				"encrypt_password": encryptPass,
			})
		}
	}
	if gdriveOwnerID != "" {
		if gcfg := s.loadGDriveBackupConfig(ctx, gdriveOwnerID); gcfg.Enabled && gcfg.ClientID != "" && gcfg.ClientSecretEnc != "" && gcfg.RefreshTokenEnc != "" {
			clientSecret, csErr := s.enc.Decrypt(gcfg.ClientSecretEnc)
			refreshToken, rtErr := s.enc.Decrypt(gcfg.RefreshTokenEnc)
			var gdPass string
			if gcfg.EncryptPassEnc != "" {
				gdPass, _ = s.enc.Decrypt(gcfg.EncryptPassEnc)
			}
			if csErr == nil && rtErr == nil && clientSecret != "" && refreshToken != "" {
				_, _ = s.jobs.Enqueue(ctx, "backup.gdrive", actorID, map[string]any{
					"id": bk.ID, "kind": bk.Kind, "target": bk.Target, "username": username,
					"repo_url": repoURL, "repo_env": repoEnv,
					"client_id": gcfg.ClientID, "client_secret": clientSecret, "refresh_token": refreshToken,
					"folder_id": gcfg.FolderID, "encrypt_password": gdPass,
				})
			}
		}
	}
	return jobID
}

func (s *Server) startBackupSchedulerLoop() {
	ticker := time.NewTicker(1 * time.Minute)
	defer ticker.Stop()
	time.Sleep(30 * time.Second)
	for {
		s.checkAndRunScheduledBackups(context.Background(), time.Now())
		<-ticker.C
	}
}

func (s *Server) checkAndRunScheduledBackups(ctx context.Context, now time.Time) {
	if s.store == nil || s.jobs == nil {
		return
	}
	cfg := s.loadBackupConfig(ctx)
	cronExpr := strings.TrimSpace(cfg.ScheduleCron)
	if cronExpr == "" || !cronMatches(cronExpr, now) {
		return
	}
	slot := now.Format("2006-01-02T15:04")
	if last, err := s.store.GetSetting(ctx, "backup_last_scheduled_at"); err == nil && last == slot {
		return
	}
	_ = s.store.SetSetting(ctx, "backup_last_scheduled_at", slot)

	target := strings.TrimSpace(cfg.Target)
	if target == "" {
		target = "local"
	}

	users, _, _ := s.store.ListUsers(ctx, nil, "", 1000, 0)
	adminID := ""
	for _, u := range users {
		if u.Role == "admin" {
			adminID = u.ID
			break
		}
	}
	actorID := adminID
	if actorID == "" {
		actorID = "system"
	}

	// 1. Run system_config backup (plus Telegram / admin GDrive auto-upload if enabled)
	sysID, _ := crypto.RandomID("bk")
	sysBk := &store.Backup{
		ID:       sysID,
		Kind:     "system_config",
		Target:   target,
		Checksum: "sha256:" + crypto.SHA256Hex(sysID+"system_config"+target),
		Status:   "running",
	}
	if err := s.store.CreateBackup(ctx, sysBk); err == nil {
		s.enqueueBackupJobs(ctx, actorID, sysBk, "", adminID)
	}

	// 2. Run user_data backups for non-admin users who enabled GDrive auto-upload
	for _, u := range users {
		if u.ID == adminID {
			continue
		}
		gcfg := s.loadGDriveBackupConfig(ctx, u.ID)
		if !gcfg.Enabled || gcfg.ClientID == "" || gcfg.ClientSecretEnc == "" || gcfg.RefreshTokenEnc == "" {
			continue
		}
		uid := u.ID
		bkID, _ := crypto.RandomID("bk")
		bk := &store.Backup{
			ID:       bkID,
			UserID:   &uid,
			Kind:     "user_data",
			Target:   target,
			Checksum: "sha256:" + crypto.SHA256Hex(bkID+"user_data"+target),
			Status:   "running",
		}
		if err := s.store.CreateBackup(ctx, bk); err == nil {
			s.enqueueBackupJobs(ctx, u.ID, bk, u.Username, u.ID)
		}
	}
}

func cronMatches(expr string, t time.Time) bool {
	fields := strings.Fields(expr)
	if len(fields) != 5 {
		return false
	}
	return cronFieldMatches(fields[0], t.Minute(), 0, 59) &&
		cronFieldMatches(fields[1], t.Hour(), 0, 23) &&
		cronFieldMatches(fields[2], t.Day(), 1, 31) &&
		cronFieldMatches(fields[3], int(t.Month()), 1, 12) &&
		cronFieldMatches(fields[4], int(t.Weekday()), 0, 6)
}

func cronFieldMatches(field string, val, minVal, maxVal int) bool {
	for _, part := range strings.Split(field, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		step := 1
		if idx := strings.Index(part, "/"); idx != -1 {
			s, err := strconv.Atoi(part[idx+1:])
			if err != nil || s <= 0 {
				return false
			}
			step = s
			part = part[:idx]
		}
		if part == "*" {
			if (val-minVal)%step == 0 {
				return true
			}
			continue
		}
		if idx := strings.Index(part, "-"); idx != -1 {
			lo, err1 := strconv.Atoi(part[:idx])
			hi, err2 := strconv.Atoi(part[idx+1:])
			if err1 != nil || err2 != nil || lo > hi {
				return false
			}
			if val >= lo && val <= hi && (val-lo)%step == 0 {
				return true
			}
			continue
		}
		n, err := strconv.Atoi(part)
		if err != nil {
			return false
		}
		if n == 7 && minVal == 0 && maxVal == 6 {
			n = 0
		}
		if val == n {
			return true
		}
	}
	return false
}
