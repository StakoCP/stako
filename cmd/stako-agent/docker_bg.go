// SPDX-License-Identifier: MIT
package main

import (
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/StakoCP/stako/internal/agentproto"
)

func runDockerRebuildGreen(resp agentproto.Response, dryRun bool, logger *slog.Logger, args map[string]any) agentproto.Response {
	username, _ := args["username"].(string)
	greenName, _ := args["green_name"].(string)
	image, _ := args["image"].(string)
	repoURL, _ := args["repo_url"].(string)
	branch, _ := args["repo_branch"].(string)
	dockerfile, _ := args["dockerfile"].(string)
	localPath, _ := args["local_path"].(string)
	cpuLimit, _ := args["cpu_limit"].(string)
	if branch == "" {
		branch = "main"
	}
	if dockerfile == "" {
		dockerfile = "Dockerfile"
	}
	if greenName == "" {
		resp.Error = "green_name is required"
		return resp
	}

	var healthPort int
	if hpF, ok := args["health_host_port"].(float64); ok && hpF > 0 {
		healthPort = int(hpF)
	}

	if dryRun {
		resp.OK = true
		resp.Output = fmt.Sprintf("[dry-run] blue-green build+start %s image=%s health_port=%d", greenName, image, healthPort)
		return resp
	}

	// 1. Build new image while the live Blue container keeps serving traffic
	if localPath != "" {
		if _, err := os.Stat(localPath); err != nil {
			resp.Error = fmt.Sprintf("local_path not found: %v", err)
			return resp
		}
		dfPath := filepath.Join(localPath, dockerfile)
		if r := runDockerUser(resp, false, logger, username, "build", "--network=host", "-t", image, "-f", dfPath, localPath); !r.OK {
			return r
		}
	} else if repoURL != "" {
		baseName := strings.TrimSuffix(greenName, "-green")
		buildDir := fmt.Sprintf("/home/%s/.stako-docker/%s", username, baseName)
		_ = os.MkdirAll(filepath.Dir(buildDir), 0o750)
		_ = exec.Command("chown", username+":"+username, filepath.Dir(buildDir)).Run()
		if _, err := os.Stat(filepath.Join(buildDir, ".git")); err == nil {
			if r := runExec(resp, false, logger, "sudo", "-u", username, "git", "-C", buildDir, "fetch", "origin", branch); !r.OK {
				return r
			}
			if r := runExec(resp, false, logger, "sudo", "-u", username, "git", "-C", buildDir, "checkout", "-f", branch); !r.OK {
				return r
			}
			if r := runExec(resp, false, logger, "sudo", "-u", username, "git", "-C", buildDir, "reset", "--hard", "origin/"+branch); !r.OK {
				return r
			}
		} else {
			if r := runExec(resp, false, logger, "sudo", "-u", username, "git", "clone", "--depth", "1", "-b", branch, repoURL, buildDir); !r.OK {
				return r
			}
		}
		dfPath := filepath.Join(buildDir, dockerfile)
		if r := runDockerUser(resp, false, logger, username, "build", "--network=host", "-t", image, "-f", dfPath, buildDir); !r.OK {
			return r
		}
	}

	// Ensure Docker's NAT chain exists if system docker is active
	if out, err := exec.Command("systemctl", "is-active", "docker").Output(); err == nil && strings.TrimSpace(string(out)) == "active" {
		if exec.Command("iptables", "-t", "nat", "-L", "DOCKER", "-n").Run() != nil {
			_ = exec.Command("systemctl", "restart", "docker").Run()
		}
	}

	// Remove any stale -green container from a previously aborted attempt
	_ = runDockerUser(agentproto.Response{}, false, logger, username, "rm", "-f", greenName)

	runArgs := []string{
		"run", "-d", "--name", greenName,
		"--restart", "unless-stopped",
		"--add-host=host.docker.internal:host-gateway",
		"--security-opt", "no-new-privileges",
		"--cap-drop=ALL",
		"--log-driver", "json-file",
		"--log-opt", "max-size=10m",
		"--log-opt", "max-file=3",
	}
	if cpuLimit != "" {
		runArgs = append(runArgs, "--cpus", cpuLimit)
	}
	if memF, ok := args["memory_mb"].(float64); ok && memF > 0 {
		runArgs = append(runArgs, "--memory", fmt.Sprintf("%dm", int(memF)))
	}
	if portsRaw, ok := args["ports"].([]any); ok {
		for _, p := range portsRaw {
			if ps, ok := p.(string); ok && ps != "" {
				runArgs = append(runArgs, "-p", ps)
			}
		}
	}
	if volsRaw, ok := args["volumes"].([]any); ok {
		for _, v := range volsRaw {
			vs, _ := v.(string)
			vs = strings.TrimSpace(vs)
			if vs == "" {
				continue
			}
			parts := strings.SplitN(vs, ":", 3)
			if len(parts) >= 2 && strings.HasPrefix(parts[0], "/") {
				hostDir := filepath.Clean(parts[0])
				if _, err := os.Stat(hostDir); os.IsNotExist(err) {
					_ = os.MkdirAll(hostDir, 0o777)
					_ = os.Chmod(hostDir, 0o777)
					if username != "" && agentproto.ValidateLinuxUsername(username) == nil {
						_ = exec.Command("chown", username+":www-data", hostDir).Run()
					}
				}
			}
			runArgs = append(runArgs, "-v", vs)
		}
	}
	if envMap, ok := args["env"].(map[string]any); ok {
		for k, v := range envMap {
			if vs, ok := v.(string); ok {
				runArgs = append(runArgs, "-e", k+"="+vs)
			}
		}
	}
	runArgs = append(runArgs, image)

	r := runDockerUser(resp, false, logger, username, runArgs...)
	if !r.OK {
		return r
	}

	// 2. Wait for the new Green container to pass TCP readiness before swapping Nginx
	if healthPort > 0 {
		deadline := time.Now().Add(60 * time.Second)
		addr := fmt.Sprintf("127.0.0.1:%d", healthPort)
		ready := false
		for time.Now().Before(deadline) {
			stRes := runDockerUser(agentproto.Response{}, false, logger, username, "inspect", "-f", "{{.State.Running}}", greenName)
			if !stRes.OK || strings.TrimSpace(stRes.Output) != "true" {
				logRes := runDockerUser(agentproto.Response{}, false, logger, username, "logs", "--tail", "100", greenName)
				_ = runDockerUser(agentproto.Response{}, false, logger, username, "rm", "-f", greenName)
				resp.Output = strings.TrimSpace(logRes.Output)
				resp.Error = fmt.Sprintf("green container exited during startup; live container preserved. Logs: %s", strings.TrimSpace(logRes.Output))
				return resp
			}
			conn, err := net.DialTimeout("tcp", addr, 500*time.Millisecond)
			if err == nil {
				_ = conn.Close()
				time.Sleep(1 * time.Second)
				// Confirm container stayed alive 1s after binding
				st2 := runDockerUser(agentproto.Response{}, false, logger, username, "inspect", "-f", "{{.State.Running}}", greenName)
				if st2.OK && strings.TrimSpace(st2.Output) == "true" {
					ready = true
					break
				}
			}
			time.Sleep(500 * time.Millisecond)
		}
		if !ready {
			logRes := runDockerUser(agentproto.Response{}, false, logger, username, "logs", "--tail", "100", greenName)
			_ = runDockerUser(agentproto.Response{}, false, logger, username, "rm", "-f", greenName)
			resp.Output = strings.TrimSpace(logRes.Output)
			resp.Error = fmt.Sprintf("green container did not become ready on %s within 60s; live container preserved. Logs: %s", addr, strings.TrimSpace(logRes.Output))
			return resp
		}
	}

	resp.OK = true
	resp.Output = fmt.Sprintf("Green container %s ready on port %d", greenName, healthPort)
	return resp
}

func runDockerSwapCleanup(resp agentproto.Response, dryRun bool, logger *slog.Logger, args map[string]any) agentproto.Response {
	username, _ := args["username"].(string)
	name, _ := args["name"].(string)
	greenName, _ := args["green_name"].(string)
	if name == "" || greenName == "" {
		resp.Error = "name and green_name are required"
		return resp
	}
	if dryRun {
		resp.OK = true
		resp.Output = fmt.Sprintf("[dry-run] swap cleanup rm %s + rename %s -> %s", name, greenName, name)
		return resp
	}
	_ = runDockerUser(agentproto.Response{}, false, logger, username, "rm", "-f", name)
	r := runDockerUser(resp, false, logger, username, "rename", greenName, name)
	_ = runDockerUser(agentproto.Response{}, false, logger, username, "image", "prune", "-a", "-f")
	_ = runDockerUser(agentproto.Response{}, false, logger, username, "builder", "prune", "-a", "-f")
	if r.OK {
		r.Output = fmt.Sprintf("Blue-Green swap completed: %s is live", name)
	}
	return r
}
