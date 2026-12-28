// SPDX-License-Identifier: MIT
package jobs

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/StakoCP/stako/internal/agentclient"
	"github.com/StakoCP/stako/internal/agentproto"
	"github.com/StakoCP/stako/internal/crypto"
	"github.com/StakoCP/stako/internal/store"
)

type JobHandler func(ctx context.Context, j *store.Job, payload map[string]any, logf func(string, ...any)) error

type Queue struct {
	store    *store.Store
	agent    *agentclient.Client
	ch       chan string
	wg       sync.WaitGroup
	mu       sync.RWMutex
	handlers map[string]JobHandler
}

func NewQueue(s *store.Store, a *agentclient.Client) *Queue {
	return &Queue{
		store:    s,
		agent:    a,
		ch:       make(chan string, 128),
		handlers: map[string]JobHandler{},
	}
}

func (q *Queue) RegisterHandler(jobType string, fn JobHandler) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.handlers[jobType] = fn
}

func (q *Queue) Start(ctx context.Context) {
	if q.store != nil {
		_, _ = q.store.RecoverInterruptedJobs(ctx)
	}
	q.wg.Add(1)
	go func() {
		defer q.wg.Done()
		for {
			select {
			case <-ctx.Done():
				return
			case id := <-q.ch:
				q.runOne(ctx, id)
			}
		}
	}()
}

func (q *Queue) Stop() {
	q.wg.Wait()
}

func (q *Queue) Enqueue(ctx context.Context, jobType, createdBy string, payload any) (*store.Job, error) {
	id, err := crypto.RandomID("j")
	if err != nil {
		return nil, err
	}
	raw, _ := json.Marshal(payload)
	j := &store.Job{
		ID:        id,
		Type:      jobType,
		Status:    "queued",
		CreatedBy: createdBy,
		Payload:   raw,
	}
	if err := q.store.CreateJob(ctx, j); err != nil {
		return nil, err
	}
	select {
	case q.ch <- id:
	default:
		// If channel is full, run in background goroutine so caller isn't blocked.
		go q.runOne(context.Background(), id)
	}
	return j, nil
}

func (q *Queue) runOne(ctx context.Context, id string) {
	j, err := q.store.GetJob(ctx, id)
	if err != nil {
		return
	}
	now := time.Now().UTC()
	j.Status = "running"
	j.StartedAt = &now
	_ = q.store.UpdateJob(ctx, j)

	var logs []string
	logf := func(format string, args ...any) {
		logs = append(logs, fmt.Sprintf("[%s] "+format, append([]any{time.Now().UTC().Format(time.RFC3339)}, args...)...))
	}

	var payload map[string]any
	_ = json.Unmarshal(j.Payload, &payload)

	q.mu.RLock()
	customFn := q.handlers[j.Type]
	q.mu.RUnlock()
	if customFn != nil {
		err := customFn(ctx, j, payload, logf)
		fin := time.Now().UTC()
		j.FinishedAt = &fin
		if err != nil {
			errMsg := err.Error()
			logf("error: %s", errMsg)
			j.Status = "failed"
			j.Error = &errMsg
		} else {
			logf("completed successfully")
			j.Status = "succeeded"
		}
		j.Log = strings.Join(logs, "\n")
		_ = q.store.UpdateJob(ctx, j)
		return
	}

	var cmd string
	switch j.Type {
	case "user.provision":
		cmd = agentproto.CmdUserCreate
	case "user.delete":
		cmd = agentproto.CmdUserDelete
	case "user.suspend":
		cmd = agentproto.CmdUserSuspend
	case "user.unsuspend":
		cmd = agentproto.CmdUserUnsuspend
	case "user.set_shell":
		cmd = agentproto.CmdUserSetShell
	case "user.set_password":
		cmd = agentproto.CmdUserSetPassword
	case "domain.apply":
		cmd = agentproto.CmdDomainApply
	case "domain.delete":
		cmd = agentproto.CmdDomainDelete
	case "ssl.issue":
		cmd = agentproto.CmdSSLIssue
	case "ssl.custom":
		cmd = agentproto.CmdSSLCustom
	case "app.deploy":
		cmd = agentproto.CmdAppDeploy
	case "app.start", "app.stop", "app.restart", "app.delete":
		cmd = agentproto.CmdAppAction
	case "db.create":
		cmd = agentproto.CmdDBCreate
	case "db.delete":
		cmd = agentproto.CmdDBDelete
	case "db.backup":
		cmd = agentproto.CmdDBBackup
	case "ftp.create":
		cmd = agentproto.CmdFTPCreate
	case "ftp.update":
		cmd = agentproto.CmdFTPUpdate
	case "ftp.delete":
		cmd = agentproto.CmdFTPDelete
	case "firewall.apply":
		cmd = agentproto.CmdFirewallApply
	case "firewall.unban":
		cmd = agentproto.CmdFirewallUnban
	case "updates.apply":
		cmd = agentproto.CmdUpdatesApply
	case "docker.run":
		cmd = agentproto.CmdDockerRun
	case "docker.start", "docker.stop", "docker.restart", "docker.delete":
		cmd = agentproto.CmdDockerAction
	case "docker.compose":
		cmd = agentproto.CmdDockerCompose
	case "docker.prune":
		cmd = agentproto.CmdDockerPrune
	case "catalog.install":
		cmd = agentproto.CmdCatalogInstall
	case "catalog.uninstall":
		cmd = agentproto.CmdCatalogUninstall
	case "redis.create":
		cmd = agentproto.CmdRedisCreate
	case "redis.delete":
		cmd = agentproto.CmdRedisDelete
	case "rabbitmq.create":
		cmd = agentproto.CmdRabbitCreate
	case "rabbitmq.delete":
		cmd = agentproto.CmdRabbitDelete
	case "mail.domain_add":
		cmd = agentproto.CmdMailDomainAdd
	case "mail.domain_del":
		cmd = agentproto.CmdMailDomainDel
	case "backup.run":
		cmd = agentproto.CmdBackupRun
	case "backup.restore":
		cmd = agentproto.CmdBackupRestore
	case "backup.prune":
		cmd = agentproto.CmdBackupPrune
	case "backup.telegram":
		cmd = agentproto.CmdBackupTelegram
	case "backup.gdrive":
		cmd = agentproto.CmdBackupGDrive
	case "backup.rclone.install":
		cmd = agentproto.CmdBackupRcloneInstall
	case "backup.rclone.config":
		cmd = agentproto.CmdBackupRcloneConfig
	case "waf.apply":
		cmd = agentproto.CmdWAFApply
	case "git.deploy":
		cmd = agentproto.CmdGitDeploy
	case "git.preview_deploy":
		cmd = agentproto.CmdGitPreviewDeploy
	case "git.preview_delete":
		cmd = agentproto.CmdGitPreviewDelete
	case "wp.update":
		cmd = agentproto.CmdWPUpdate
	case "wp.staging":
		cmd = agentproto.CmdWPStaging
	case "pg.pitr_basebackup", "pg.pitr_restore":
		cmd = agentproto.CmdPGPITRApply
	case "db.restore":
		cmd = agentproto.CmdDBRestore
	case "db.rotate_password":
		cmd = agentproto.CmdDBRotatePassword
	case "panel.import":
		cmd = agentproto.CmdPanelImport
	case "migration.export":
		cmd = agentproto.CmdMigrationExport
	case "migration.transfer":
		cmd = agentproto.CmdMigrationTransfer
	case "panel.update":
		cmd = agentproto.CmdPanelUpdate
	case "sysservice.install", "sysservice.uninstall":
		cmd = agentproto.CmdSysServicePkg
	default:
		errMsg := "unknown job type: " + j.Type
		logf("error: %s", errMsg)
		fin := time.Now().UTC()
		j.Status = "failed"
		j.Error = &errMsg
		j.Log = strings.Join(logs, "\n")
		j.FinishedAt = &fin
		_ = q.store.UpdateJob(ctx, j)
		return
	}

	if (j.Type == "backup.gdrive" || j.Type == "backup.telegram") && q.store != nil {
		if bkID, _ := payload["id"].(string); bkID != "" {
			if bk, err := q.store.GetBackup(ctx, bkID); err == nil && bk.Status == "failed" {
				errMsg := "initial backup.run failed; skipping cloud upload"
				logf("error: %s", errMsg)
				fin := time.Now().UTC()
				j.Status = "failed"
				j.Error = &errMsg
				j.Log = strings.Join(logs, "\n")
				j.FinishedAt = &fin
				_ = q.store.UpdateJob(ctx, j)
				return
			}
		}
	}

	logf("dispatching %s to stako-agent", cmd)
	resp, callErr := q.agent.Call(ctx, cmd, payload)
	fin := time.Now().UTC()
	j.FinishedAt = &fin
	if callErr != nil {
		errMsg := callErr.Error()
		logf("agent call failed: %s", errMsg)
		j.Status = "failed"
		j.Error = &errMsg
	} else if !resp.OK {
		errMsg := resp.Error
		if errMsg == "" {
			errMsg = "agent returned error"
		}
		logf("agent error: %s", errMsg)
		if resp.Output != "" {
			logf("output: %s", resp.Output)
		}
		j.Status = "failed"
		j.Error = &errMsg
	} else {
		if resp.Output != "" {
			logf("%s", resp.Output)
		}
		logf("completed successfully")
		j.Status = "succeeded"
	}
	j.Log = strings.Join(logs, "\n")
	_ = q.store.UpdateJob(ctx, j)
	if j.Type == "backup.run" && q.store != nil {
		if bkID, _ := payload["id"].(string); bkID != "" {
			bkStatus := "completed"
			if j.Status != "succeeded" {
				bkStatus = "failed"
			}
			_ = q.store.UpdateBackupStatus(ctx, bkID, bkStatus)
		}
	}
}
