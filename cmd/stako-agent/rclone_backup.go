// SPDX-License-Identifier: MIT
package main

import (
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/StakoCP/stako/internal/agentproto"
)

const stakoRcloneConfigPath = "/etc/stako/rclone.conf"

func detectRclone() (installed bool, version string, configExists bool, remotes []string) {
	if _, err := exec.LookPath("rclone"); err == nil {
		installed = true
		if out, err := exec.Command("rclone", "version").Output(); err == nil {
			lines := strings.Split(strings.TrimSpace(string(out)), "\n")
			if len(lines) > 0 {
				version = strings.TrimSpace(lines[0])
			}
		}
	}
	if _, err := os.Stat(stakoRcloneConfigPath); err == nil {
		configExists = true
		if installed {
			if out, err := exec.Command("rclone", "listremotes", "--config", stakoRcloneConfigPath).Output(); err == nil {
				for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
					r := strings.TrimSuffix(strings.TrimSpace(line), ":")
					if r != "" {
						remotes = append(remotes, r)
					}
				}
			}
		}
	}
	return
}

func ensureRcloneInstalled(logger *slog.Logger) (string, error) {
	if _, err := exec.LookPath("rclone"); err == nil {
		_, ver, _, _ := detectRclone()
		return ver, nil
	}
	logger.Info("rclone not found, installing automatically")
	// Try apt-get first on Debian/Ubuntu, then fallback to official rclone install script
	if _, err := exec.LookPath("apt-get"); err == nil {
		aptCmd := exec.Command("sh", "-c", "DEBIAN_FRONTEND=noninteractive apt-get update -qq && DEBIAN_FRONTEND=noninteractive apt-get install -y -qq rclone")
		if out, err := aptCmd.CombinedOutput(); err == nil {
			if _, lookErr := exec.LookPath("rclone"); lookErr == nil {
				_, ver, _, _ := detectRclone()
				return ver, nil
			}
		} else {
			logger.Warn("apt-get rclone install failed, falling back to official installer", "err", err, "out", strings.TrimSpace(string(out)))
		}
	}
	instCmd := exec.Command("sh", "-c", "curl -fsSL https://rclone.org/install.sh | bash")
	if out, err := instCmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("failed to install rclone: %v: %s", err, strings.TrimSpace(string(out)))
	}
	_, ver, _, _ := detectRclone()
	return ver, nil
}

func runBackupRcloneStatus(resp agentproto.Response, dryRun bool) agentproto.Response {
	if dryRun {
		resp.OK = true
		resp.Output = "[dry-run] rclone status"
		resp.Data = map[string]any{
			"installed":     true,
			"version":       "rclone v1.68.0 (dry-run)",
			"config_exists": true,
			"config_path":   stakoRcloneConfigPath,
			"remotes":       []string{"gdrive"},
		}
		return resp
	}
	installed, version, configExists, remotes := detectRclone()
	resp.OK = true
	resp.Data = map[string]any{
		"installed":     installed,
		"version":       version,
		"config_exists": configExists,
		"config_path":   stakoRcloneConfigPath,
		"remotes":       remotes,
	}
	if installed {
		resp.Output = version
	} else {
		resp.Output = "rclone not installed"
	}
	return resp
}

func runBackupRcloneInstall(resp agentproto.Response, dryRun bool, logger *slog.Logger) agentproto.Response {
	if dryRun {
		resp.OK = true
		resp.Output = "[dry-run] rclone installed"
		return resp
	}
	ver, err := ensureRcloneInstalled(logger)
	if err != nil {
		resp.Error = err.Error()
		return resp
	}
	resp.OK = true
	resp.Output = "rclone ready: " + ver
	resp.Data = map[string]any{"installed": true, "version": ver}
	return resp
}

func runBackupRcloneConfig(resp agentproto.Response, dryRun bool, logger *slog.Logger, args map[string]any) agentproto.Response {
	confContent, _ := args["rclone_config"].(string)
	remoteName, _ := args["rclone_remote"].(string)
	remotePath, _ := args["rclone_path"].(string)
	confContent = strings.TrimSpace(confContent)
	remoteName = strings.TrimSpace(remoteName)
	remotePath = strings.TrimSpace(remotePath)

	if dryRun {
		resp.OK = true
		resp.Output = fmt.Sprintf("[dry-run] rclone configured remote=%s path=%s", remoteName, remotePath)
		return resp
	}

	ver, err := ensureRcloneInstalled(logger)
	if err != nil {
		resp.Error = err.Error()
		return resp
	}

	if confContent != "" {
		if err := os.MkdirAll(filepath.Dir(stakoRcloneConfigPath), 0o750); err != nil {
			resp.Error = err.Error()
			return resp
		}
		if err := os.WriteFile(stakoRcloneConfigPath, []byte(confContent+"\n"), 0o600); err != nil {
			resp.Error = fmt.Sprintf("write rclone config: %v", err)
			return resp
		}
	}

	resp.OK = true
	resp.Output = fmt.Sprintf("Rclone ready (%s); config synced to %s", ver, stakoRcloneConfigPath)
	resp.Data = map[string]any{"version": ver, "config_path": stakoRcloneConfigPath}
	return resp
}
