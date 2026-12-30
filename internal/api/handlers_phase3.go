// SPDX-License-Identifier: MIT
package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/StakoCP/stako/internal/agentproto"
	"github.com/StakoCP/stako/internal/catalog"
	"github.com/StakoCP/stako/internal/crypto"
	"github.com/StakoCP/stako/internal/render"
	"github.com/StakoCP/stako/internal/store"
)

// --- Docker Rootless Manager (7.4, SEC-S13, SEC-S14) ---

func validateContainerSecurity(image string, volumes []string, composeYAML string) error {
	if strings.ContainsAny(image, " \n\r;&|") || strings.TrimSpace(image) == "" {
		return fmt.Errorf("invalid image reference")
	}
	for _, v := range volumes {
		low := strings.ToLower(v)
		if strings.Contains(low, "docker.sock") || strings.HasPrefix(low, "/etc:") || strings.HasPrefix(low, "/var/run:") || strings.HasPrefix(low, "/:") {
			return fmt.Errorf("forbidden host bind mount (SEC-S14): %s", v)
		}
	}
	if composeYAML != "" {
		low := strings.ToLower(composeYAML)
		for _, forbidden := range []string{"privileged: true", "docker.sock", "network_mode: host", "pid: host"} {
			if strings.Contains(low, forbidden) {
				return fmt.Errorf("forbidden directive in compose (%s, SEC-S14)", forbidden)
			}
		}
	}
	return nil
}

func (s *Server) handleListContainers(w http.ResponseWriter, r *http.Request) {
	ac := GetAuth(r)
	limit, offset := parsePagination(r)
	var userFilter, resellerFilter *string
	switch ac.User.Role {
	case "admin":
	case "reseller":
		resellerFilter = &ac.User.ID
	default:
		userFilter = &ac.User.ID
	}
	items, total, err := s.store.ListContainers(r.Context(), userFilter, resellerFilter, limit, offset)
	if err != nil {
		handleStoreErr(w, err)
		return
	}
	if ac.User.Role != "readonly" {
		for i := range items {
			if items[i].EnvEnc != "" {
				items[i].Env, _ = s.decryptEnvMap(items[i].EnvEnc)
			}
		}
	}
	WriteJSON(w, http.StatusOK, map[string]any{"items": items, "total": total})
}

func validateGitHubRepoInput(repoURL, branch, dockerfile string) (string, string, string, error) {
	u := strings.TrimSpace(repoURL)
	if !strings.HasPrefix(u, "https://github.com/") || strings.ContainsAny(u, " \t\n\r;&|$`\\\"'<>") {
		return "", "", "", fmt.Errorf("repo_url must be a valid https://github.com/owner/repo URL")
	}
	parts := strings.Split(strings.TrimPrefix(strings.TrimSuffix(u, ".git"), "https://github.com/"), "/")
	if len(parts) < 2 || parts[0] == "" || parts[1] == "" {
		return "", "", "", fmt.Errorf("repo_url must include owner and repository")
	}
	b := strings.TrimSpace(branch)
	if b == "" {
		b = "main"
	}
	if strings.Contains(b, "..") || strings.ContainsAny(b, " \t\n\r;&|$`\\\"'<>") {
		return "", "", "", fmt.Errorf("invalid repo_branch")
	}
	df := strings.TrimSpace(dockerfile)
	if df == "" {
		df = "Dockerfile"
	}
	if strings.HasPrefix(df, "/") || strings.Contains(df, "..") || strings.ContainsAny(df, " \t\n\r;&|$`\\\"'<>") {
		return "", "", "", fmt.Errorf("invalid dockerfile path")
	}
	return u, b, df, nil
}

func (s *Server) handleCreateContainer(w http.ResponseWriter, r *http.Request) {
	ac := GetAuth(r)
	if ac.User.Role == "readonly" {
		WriteProblem(w, http.StatusForbidden, "forbidden", "Forbidden", "")
		return
	}
	var req struct {
		Name          string            `json:"name"`
		Image         string            `json:"image"`
		RepoURL       string            `json:"repo_url"`
		RepoBranch    string            `json:"repo_branch"`
		Dockerfile    string            `json:"dockerfile"`
		LocalPath     string            `json:"local_path"`
		UserID        *string           `json:"user_id"`
		DomainID      *string           `json:"domain_id"`
		ContainerPort int               `json:"container_port"`
		ProxyPath     string            `json:"proxy_path"`
		IssueSSL      bool              `json:"issue_ssl"`
		Ports         []string          `json:"ports"`
		Volumes       []string          `json:"volumes"`
		Env           map[string]string `json:"env"`
		CPULimit      string            `json:"cpu_limit"`
		MemoryMB      int               `json:"memory_mb"`
	}
	if err := DecodeJSON(r, &req); err != nil {
		WriteProblem(w, http.StatusBadRequest, "validation", "Invalid request", err.Error())
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" || strings.ContainsAny(req.Name, " \n\r/") {
		WriteProblem(w, http.StatusUnprocessableEntity, "validation", "Invalid container name", "")
		return
	}
	owner, ok := s.resolveTargetUser(r, ac, req.UserID)
	if !ok {
		WriteProblem(w, http.StatusForbidden, "forbidden", "Forbidden target user", "")
		return
	}
	var repoURL, repoBranch, dockerfile, localPath string
	if strings.TrimSpace(req.RepoURL) != "" {
		var err error
		repoURL, repoBranch, dockerfile, err = validateGitHubRepoInput(req.RepoURL, req.RepoBranch, req.Dockerfile)
		if err != nil {
			WriteProblem(w, http.StatusUnprocessableEntity, "validation", "Invalid GitHub repository", err.Error())
			return
		}
		if strings.TrimSpace(req.Image) == "" {
			req.Image = "stako-local/" + strings.ToLower(req.Name) + ":latest"
		}
	} else if lp := strings.TrimSpace(req.LocalPath); lp != "" {
		if strings.Contains(lp, "..") || strings.ContainsAny(lp, " \t\n\r;&|$`\\\"'<>") {
			WriteProblem(w, http.StatusUnprocessableEntity, "validation", "Invalid local_path", "")
			return
		}
		if !strings.HasPrefix(lp, "/home/") {
			lp = "/home/" + owner.Username + "/" + strings.TrimPrefix(lp, "/")
		} else if ac.User.Role != "admin" && !strings.HasPrefix(lp, "/home/"+owner.Username+"/") && lp != "/home/"+owner.Username {
			WriteProblem(w, http.StatusForbidden, "forbidden", "local_path must be inside user home directory", "")
			return
		}
		localPath = lp
		df := strings.TrimSpace(req.Dockerfile)
		if df == "" {
			df = "Dockerfile"
		}
		if strings.HasPrefix(df, "/") || strings.Contains(df, "..") || strings.ContainsAny(df, " \t\n\r;&|$`\\\"'<>") {
			WriteProblem(w, http.StatusUnprocessableEntity, "validation", "Invalid dockerfile path", "")
			return
		}
		dockerfile = df
		if strings.TrimSpace(req.Image) == "" {
			req.Image = "stako-local/" + strings.ToLower(req.Name) + ":latest"
		}
	}
	if err := validateContainerSecurity(req.Image, req.Volumes, ""); err != nil {
		WriteProblem(w, http.StatusForbidden, "forbidden", "Container security policy violation", err.Error())
		return
	}
	if err := validateContainerVolumes(req.Volumes, owner.Username, ac.User.Role == "admin"); err != nil {
		WriteProblem(w, http.StatusUnprocessableEntity, "validation", "Invalid volume mount", err.Error())
		return
	}
	if req.Ports == nil {
		req.Ports = []string{}
	}
	normalizedPorts, primaryHostPort, err := s.normalizeContainerPorts(r.Context(), req.Ports, req.ContainerPort)
	if err != nil {
		WriteProblem(w, http.StatusUnprocessableEntity, "validation", "Invalid port configuration", err.Error())
		return
	}
	req.Ports = normalizedPorts
	if req.Volumes == nil {
		req.Volumes = []string{}
	}
	if req.CPULimit == "" {
		req.CPULimit = "1.0"
	}
	if req.MemoryMB == 0 {
		req.MemoryMB = 512
	}
	_, envEnc := s.encryptEnvMap(req.Env)
	id, _ := crypto.RandomID("c")
	c := &store.Container{
		ID: id, UserID: owner.ID, DomainID: req.DomainID, Name: req.Name, Image: req.Image,
		RepoURL: repoURL, RepoBranch: repoBranch, Dockerfile: dockerfile, LocalPath: localPath,
		Ports: req.Ports, Volumes: req.Volumes, EnvEnc: envEnc, CPULimit: req.CPULimit,
		MemoryMB: req.MemoryMB, Status: "running",
	}
	if err := s.store.CreateContainer(r.Context(), c); err != nil {
		handleStoreErr(w, err)
		return
	}
	var jobID *string
	if j, err := s.jobs.Enqueue(r.Context(), "docker.run", ac.User.ID, map[string]any{
		"username":    owner.Username,
		"name":        c.Name,
		"image":       c.Image,
		"repo_url":    c.RepoURL,
		"repo_branch": c.RepoBranch,
		"dockerfile":  c.Dockerfile,
		"local_path":  c.LocalPath,
		"ports":       c.Ports,
		"volumes":     c.Volumes,
		"cpu_limit":   c.CPULimit,
		"memory_mb":   c.MemoryMB,
		"env":         req.Env,
	}); err == nil {
		jobID = &j.ID
	}
	var proxyJobID *string
	if req.DomainID != nil && strings.TrimSpace(*req.DomainID) != "" && primaryHostPort > 0 {
		if _, pJob, bindErr := s.bindContainerToDomain(r, ac, c, strings.TrimSpace(*req.DomainID), req.ContainerPort, req.ProxyPath, req.IssueSSL); bindErr == nil {
			proxyJobID = pJob
		}
	}
	s.audit(r, ac.User, "docker.create", "container", c.ID, "success", map[string]any{
		"name": c.Name, "image": c.Image, "repo_url": c.RepoURL, "local_path": c.LocalPath, "ports": c.Ports,
	})
	WriteJSON(w, http.StatusCreated, map[string]any{
		"container":    c,
		"job_id":       jobID,
		"proxy_job_id": proxyJobID,
		"host_port":    primaryHostPort,
	})
}

func parseHostAndContainerPort(spec string) (hostPort, containerPort int) {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return 0, 0
	}
	// Strip protocol suffix like /tcp or /udp
	if idx := strings.Index(spec, "/"); idx >= 0 {
		spec = spec[:idx]
	}
	parts := strings.Split(spec, ":")
	switch len(parts) {
	case 1:
		c, _ := strconv.Atoi(parts[0])
		return 0, c
	case 2:
		if strings.EqualFold(parts[0], "auto") {
			c, _ := strconv.Atoi(parts[1])
			return 0, c
		}
		h, _ := strconv.Atoi(parts[0])
		c, _ := strconv.Atoi(parts[1])
		return h, c
	case 3:
		h, _ := strconv.Atoi(parts[1])
		c, _ := strconv.Atoi(parts[2])
		return h, c
	}
	return 0, 0
}

func (s *Server) allocateDockerHostPort(ctx context.Context, used map[int]bool) int {
	if used == nil {
		used = map[int]bool{}
	}
	if containers, _, err := s.store.ListContainers(ctx, nil, nil, 1000, 0); err == nil {
		for _, c := range containers {
			for _, p := range c.Ports {
				if hp, _ := parseHostAndContainerPort(p); hp > 0 {
					used[hp] = true
				}
			}
		}
	}
	if apps, _, err := s.store.ListApps(ctx, nil, nil, 1000, 0); err == nil {
		for _, a := range apps {
			if a.Port > 0 {
				used[a.Port] = true
			}
		}
	}
	for port := 20001; port <= 29999; port++ {
		if used[port] {
			continue
		}
		if ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port)); err == nil {
			_ = ln.Close()
			used[port] = true
			return port
		}
	}
	return 0
}

func (s *Server) normalizeContainerPorts(ctx context.Context, rawPorts []string, containerPort int) ([]string, int, error) {
	used := map[int]bool{}
	out := make([]string, 0, len(rawPorts)+1)
	primaryHostPort := 0
	hasContainerPort := false

	for _, raw := range rawPorts {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		hp, cp := parseHostAndContainerPort(raw)
		if cp <= 0 || cp > 65535 {
			return nil, 0, fmt.Errorf("invalid container port in %q", raw)
		}
		if hp == 0 {
			hp = s.allocateDockerHostPort(ctx, used)
			if hp == 0 {
				return nil, 0, fmt.Errorf("no free host loopback port available")
			}
			out = append(out, fmt.Sprintf("127.0.0.1:%d:%d", hp, cp))
		} else {
			used[hp] = true
			out = append(out, raw)
		}
		if primaryHostPort == 0 || (containerPort > 0 && cp == containerPort) {
			primaryHostPort = hp
		}
		if containerPort > 0 && cp == containerPort {
			hasContainerPort = true
		}
	}

	if containerPort > 0 && !hasContainerPort {
		if containerPort > 65535 {
			return nil, 0, fmt.Errorf("invalid container_port %d", containerPort)
		}
		hp := s.allocateDockerHostPort(ctx, used)
		if hp == 0 {
			return nil, 0, fmt.Errorf("no free host loopback port available")
		}
		out = append(out, fmt.Sprintf("127.0.0.1:%d:%d", hp, containerPort))
		primaryHostPort = hp
	}
	return out, primaryHostPort, nil
}

func (s *Server) bindContainerToDomain(r *http.Request, ac *AuthContext, c *store.Container, domainID string, containerPort int, proxyPath string, issueSSL bool) (int, *string, error) {
	dom, err := s.store.GetDomain(r.Context(), domainID)
	if err != nil {
		return 0, nil, err
	}
	if !s.canAccessOwned(r, ac, dom.UserID) {
		return 0, nil, fmt.Errorf("forbidden domain")
	}
	domOwner, err := s.store.GetUserByID(r.Context(), dom.UserID)
	if err != nil {
		return 0, nil, err
	}
	var hostPort int
	for _, p := range c.Ports {
		hp, cp := parseHostAndContainerPort(p)
		if hp > 0 && (containerPort == 0 || cp == containerPort) {
			hostPort = hp
			break
		}
	}
	if hostPort == 0 {
		return 0, nil, fmt.Errorf("container has no mapped host loopback port for internal port %d", containerPort)
	}
	if proxyPath == "" {
		proxyPath = "/"
	}
	if !strings.HasPrefix(proxyPath, "/") {
		proxyPath = "/" + proxyPath
	}
	upstream := fmt.Sprintf("127.0.0.1:%d", hostPort)
	if proxyPath == "/" {
		dom.Template = "proxy"
		dom.ProxyTarget = upstream
		if rules, rErr := s.store.ListProxyRules(r.Context(), dom.ID); rErr == nil {
			for _, pr := range rules {
				if pr.Path == "/" {
					_ = s.store.DeleteProxyRule(r.Context(), dom.ID, pr.ID)
				}
			}
		}
	}
	if issueSSL {
		dom.SSLEnabled = true
		if dom.SSLMode == "" || dom.SSLMode == "none" {
			dom.SSLMode = "letsencrypt"
		}
	}
	if err := s.store.UpdateDomain(r.Context(), dom); err != nil {
		return 0, nil, err
	}
	if proxyPath != "/" {
		prID, _ := crypto.RandomID("pr")
		_ = s.store.CreateProxyRule(r.Context(), &store.ProxyRule{
			ID:        prID,
			DomainID:  dom.ID,
			Path:      proxyPath,
			Upstream:  upstream,
			WebSocket: true,
		})
	}
	_ = s.store.UpdateContainerDomainAndPorts(r.Context(), c.ID, &dom.ID, c.Ports)
	c.DomainID = &dom.ID
	jobID := s.enqueueDomainApply(r, ac.User.ID, dom, domOwner)
	if issueSSL {
		_, _ = s.jobs.Enqueue(r.Context(), "ssl.issue", ac.User.ID, map[string]any{"domain": dom.Domain})
	}
	return hostPort, jobID, nil
}

func (s *Server) handleConnectContainerDomain(w http.ResponseWriter, r *http.Request) {
	ac := GetAuth(r)
	if ac.User.Role == "readonly" {
		WriteProblem(w, http.StatusForbidden, "forbidden", "Forbidden", "")
		return
	}
	c, err := s.store.GetContainer(r.Context(), r.PathValue("id"))
	if err != nil {
		handleStoreErr(w, err)
		return
	}
	if !s.canAccessOwned(r, ac, c.UserID) {
		WriteProblem(w, http.StatusForbidden, "forbidden", "Forbidden", "")
		return
	}
	var req struct {
		DomainID      string `json:"domain_id"`
		ContainerPort int    `json:"container_port"`
		Path          string `json:"path"`
		IssueSSL      bool   `json:"issue_ssl"`
	}
	if err := DecodeJSON(r, &req); err != nil {
		WriteProblem(w, http.StatusBadRequest, "validation", "Invalid request", err.Error())
		return
	}
	req.DomainID = strings.TrimSpace(req.DomainID)
	if req.DomainID == "" {
		WriteProblem(w, http.StatusUnprocessableEntity, "validation", "domain_id is required", "")
		return
	}
	hostPort, jobID, err := s.bindContainerToDomain(r, ac, c, req.DomainID, req.ContainerPort, strings.TrimSpace(req.Path), req.IssueSSL)
	if err != nil {
		WriteProblem(w, http.StatusUnprocessableEntity, "validation", "Failed to connect container to domain", err.Error())
		return
	}
	s.audit(r, ac.User, "docker.proxy_bind", "container", c.ID, "success", map[string]any{
		"domain_id": req.DomainID, "host_port": hostPort, "container_port": req.ContainerPort,
	})
	WriteJSON(w, http.StatusOK, map[string]any{
		"container": c,
		"host_port": hostPort,
		"upstream":  fmt.Sprintf("127.0.0.1:%d", hostPort),
		"job_id":    jobID,
	})
}

func validateContainerVolumes(volumes []string, ownerUsername string, isAdmin bool) error {
	for _, v := range volumes {
		v = strings.TrimSpace(v)
		if v == "" {
			continue
		}
		if strings.Contains(v, "..") || strings.ContainsAny(v, " \t\n\r;&|$`\\\"'<>") {
			return fmt.Errorf("invalid characters in volume %q", v)
		}
		parts := strings.Split(v, ":")
		if len(parts) < 2 || len(parts) > 3 {
			return fmt.Errorf("volume %q must be host_or_name:container_path[:ro|rw]", v)
		}
		hostPart := strings.TrimSpace(parts[0])
		contPart := strings.TrimSpace(parts[1])
		if hostPart == "" || !strings.HasPrefix(contPart, "/") {
			return fmt.Errorf("volume %q requires non-empty host/volume and absolute container path", v)
		}
		if !isAdmin && strings.HasPrefix(hostPart, "/") {
			prefix := "/home/" + ownerUsername + "/"
			if !strings.HasPrefix(hostPart, prefix) && hostPart != "/home/"+ownerUsername {
				return fmt.Errorf("host volume path %q must be inside %s", hostPart, prefix)
			}
		}
	}
	return nil
}

func (s *Server) handleUpdateContainer(w http.ResponseWriter, r *http.Request) {
	ac := GetAuth(r)
	if ac.User.Role == "readonly" {
		WriteProblem(w, http.StatusForbidden, "forbidden", "Forbidden", "")
		return
	}
	c, err := s.store.GetContainer(r.Context(), r.PathValue("id"))
	if err != nil {
		handleStoreErr(w, err)
		return
	}
	if !s.canAccessOwned(r, ac, c.UserID) {
		WriteProblem(w, http.StatusForbidden, "forbidden", "Forbidden", "")
		return
	}
	owner, err := s.store.GetUserByID(r.Context(), c.UserID)
	if err != nil {
		handleStoreErr(w, err)
		return
	}
	var req struct {
		Ports    []string          `json:"ports"`
		Volumes  []string          `json:"volumes"`
		Env      map[string]string `json:"env"`
		CPULimit string            `json:"cpu_limit"`
		MemoryMB int               `json:"memory_mb"`
		Redeploy *bool             `json:"redeploy"`
	}
	if err := DecodeJSON(r, &req); err != nil {
		WriteProblem(w, http.StatusBadRequest, "validation", "Invalid request", err.Error())
		return
	}
	ports := c.Ports
	if req.Ports != nil {
		norm, _, err := s.normalizeContainerPorts(r.Context(), req.Ports, 0)
		if err != nil {
			WriteProblem(w, http.StatusUnprocessableEntity, "validation", "Invalid ports", err.Error())
			return
		}
		ports = norm
	}
	volumes := c.Volumes
	if req.Volumes != nil {
		if err := validateContainerSecurity(c.Image, req.Volumes, ""); err != nil {
			WriteProblem(w, http.StatusForbidden, "forbidden", "Container security policy violation", err.Error())
			return
		}
		if err := validateContainerVolumes(req.Volumes, owner.Username, ac.User.Role == "admin"); err != nil {
			WriteProblem(w, http.StatusUnprocessableEntity, "validation", "Invalid volume mount", err.Error())
			return
		}
		volumes = req.Volumes
	}
	envEnc := c.EnvEnc
	envMap, _ := s.decryptEnvMap(c.EnvEnc)
	if req.Env != nil {
		_, envEnc = s.encryptEnvMap(req.Env)
		envMap = req.Env
	}
	cpuLimit := c.CPULimit
	if strings.TrimSpace(req.CPULimit) != "" {
		cpuLimit = strings.TrimSpace(req.CPULimit)
	}
	memoryMB := c.MemoryMB
	if req.MemoryMB > 0 {
		memoryMB = req.MemoryMB
	}
	if err := s.store.UpdateContainerConfig(r.Context(), c.ID, ports, volumes, envEnc, cpuLimit, memoryMB); err != nil {
		handleStoreErr(w, err)
		return
	}
	c.Ports = ports
	c.Volumes = volumes
	c.Env = envMap
	c.CPULimit = cpuLimit
	c.MemoryMB = memoryMB

	var jobID *string
	redeploy := req.Redeploy == nil || *req.Redeploy
	if redeploy {
		if j, err := s.jobs.Enqueue(r.Context(), "docker.run", ac.User.ID, map[string]any{
			"username":    owner.Username,
			"name":        c.Name,
			"image":       c.Image,
			"repo_url":    c.RepoURL,
			"repo_branch": c.RepoBranch,
			"dockerfile":  c.Dockerfile,
			"local_path":  c.LocalPath,
			"ports":       c.Ports,
			"volumes":     c.Volumes,
			"cpu_limit":   c.CPULimit,
			"memory_mb":   c.MemoryMB,
			"env":         envMap,
		}); err == nil {
			jobID = &j.ID
		}
	}
	s.audit(r, ac.User, "docker.update", "container", c.ID, "success", map[string]any{"volumes": c.Volumes, "ports": c.Ports})
	WriteJSON(w, http.StatusOK, map[string]any{"container": c, "job_id": jobID})
}

func (s *Server) handleRebuildContainer(w http.ResponseWriter, r *http.Request) {
	ac := GetAuth(r)
	if ac.User.Role == "readonly" {
		WriteProblem(w, http.StatusForbidden, "forbidden", "Forbidden", "")
		return
	}
	c, err := s.store.GetContainer(r.Context(), r.PathValue("id"))
	if err != nil {
		handleStoreErr(w, err)
		return
	}
	if !s.canAccessOwned(r, ac, c.UserID) {
		WriteProblem(w, http.StatusForbidden, "forbidden", "Forbidden", "")
		return
	}
	if c.RepoURL == "" && c.LocalPath == "" {
		WriteProblem(w, http.StatusUnprocessableEntity, "validation", "Container is not linked to a GitHub repository or local path", "")
		return
	}
	owner, _ := s.store.GetUserByID(r.Context(), c.UserID)
	envMap, _ := s.decryptEnvMap(c.EnvEnc)

	// Check if eligible for Blue-Green zero-downtime rebuild:
	// running container with at least one 127.0.0.1:<hostPort>:<containerPort> mapping.
	var greenPorts []string
	portSwaps := map[string]string{} // "127.0.0.1:old" -> "127.0.0.1:new"
	var healthHostPort int
	if c.Status == "running" && len(c.Ports) > 0 {
		used := map[int]bool{}
		for _, p := range c.Ports {
			hp, cp := parseHostAndContainerPort(p)
			if hp > 0 {
				used[hp] = true
			}
			if hp > 0 && cp > 0 && strings.HasPrefix(strings.TrimSpace(p), "127.0.0.1:") {
				newHP := s.allocateDockerHostPort(r.Context(), used)
				if newHP > 0 {
					used[newHP] = true
					greenPorts = append(greenPorts, fmt.Sprintf("127.0.0.1:%d:%d", newHP, cp))
					portSwaps[fmt.Sprintf("127.0.0.1:%d", hp)] = fmt.Sprintf("127.0.0.1:%d", newHP)
					if healthHostPort == 0 {
						healthHostPort = newHP
					}
					continue
				}
			}
			greenPorts = append(greenPorts, p)
		}
	}

	var jobID *string
	if len(portSwaps) > 0 {
		if j, err := s.jobs.Enqueue(r.Context(), "docker.rebuild_bg", ac.User.ID, map[string]any{
			"container_id":     c.ID,
			"username":         owner.Username,
			"name":             c.Name,
			"green_name":       c.Name + "-green",
			"image":            c.Image,
			"repo_url":         c.RepoURL,
			"repo_branch":      c.RepoBranch,
			"dockerfile":       c.Dockerfile,
			"local_path":       c.LocalPath,
			"ports":            greenPorts,
			"port_swaps":       portSwaps,
			"health_host_port": healthHostPort,
			"volumes":          c.Volumes,
			"cpu_limit":        c.CPULimit,
			"memory_mb":        c.MemoryMB,
			"env":              envMap,
		}); err == nil {
			jobID = &j.ID
		}
	} else {
		if j, err := s.jobs.Enqueue(r.Context(), "docker.run", ac.User.ID, map[string]any{
			"username":    owner.Username,
			"name":        c.Name,
			"image":       c.Image,
			"repo_url":    c.RepoURL,
			"repo_branch": c.RepoBranch,
			"dockerfile":  c.Dockerfile,
			"local_path":  c.LocalPath,
			"ports":       c.Ports,
			"volumes":     c.Volumes,
			"cpu_limit":   c.CPULimit,
			"memory_mb":   c.MemoryMB,
			"env":         envMap,
		}); err == nil {
			jobID = &j.ID
		}
	}
	_ = s.store.UpdateContainerStatus(r.Context(), c.ID, "running")
	s.audit(r, ac.User, "docker.rebuild", "container", c.ID, "success", map[string]any{
		"repo_url":   c.RepoURL,
		"local_path": c.LocalPath,
		"blue_green": len(portSwaps) > 0,
	})
	WriteJSON(w, http.StatusAccepted, map[string]any{"job_id": jobID, "blue_green": len(portSwaps) > 0})
}

func (s *Server) applyDomainVhostSync(ctx context.Context, d *store.Domain) error {
	owner, err := s.store.GetUserByID(ctx, d.UserID)
	if err != nil {
		return err
	}
	rules, _ := s.store.ListProxyRules(ctx, d.ID)
	ruleData := make([]render.ProxyRuleData, len(rules))
	for i, pr := range rules {
		ruleData[i] = render.ProxyRuleData{
			Path: pr.Path, Upstream: pr.Upstream, WebSocket: pr.WebSocket, SSE: pr.SSE, GRPC: pr.GRPC,
		}
	}
	var v4, v6 string
	if d.IPv4ID != nil {
		if ip, err := s.store.GetIP(ctx, *d.IPv4ID); err == nil {
			v4 = ip.IP
		}
	}
	if d.IPv6ID != nil {
		if ip, err := s.store.GetIP(ctx, *d.IPv6ID); err == nil {
			v6 = ip.IP
		}
	}
	vData := render.DomainVhostData{
		Username: owner.Username, Domain: d.Domain, Aliases: d.Aliases,
		Stack: d.Stack, Template: d.Template, Docroot: d.Docroot,
		PHPVersion: d.PHPVersion, SSLEnabled: d.SSLEnabled,
		ForceHTTPS: d.ForceHTTPS, HSTS: d.HSTS,
		ListenIPv4: v4, ListenIPv6: v6, ProxyTarget: d.ProxyTarget, ProxyRules: ruleData,
	}
	var nginxConf, apacheConf, olsConf string
	if d.Stack == "nginx" || d.Stack == "nginx_apache" || d.Stack == "" {
		nginxConf, _ = render.RenderNginxVhost(vData)
	}
	if d.Stack == "apache" || d.Stack == "apache2" || d.Stack == "nginx_apache" {
		apacheConf, _ = render.RenderApacheVhost(vData)
	}
	if d.Stack == "openlitespeed" {
		olsConf, _ = render.RenderOLSVhost(vData)
	}
	resp, err := s.agent.Call(ctx, agentproto.CmdDomainApply, map[string]any{
		"username":    owner.Username,
		"domain":      d.Domain,
		"docroot":     d.Docroot,
		"stack":       d.Stack,
		"template":    d.Template,
		"php_version": d.PHPVersion,
		"aliases":     d.Aliases,
		"ssl_enabled": d.SSLEnabled,
		"nginx_conf":  nginxConf,
		"apache_conf": apacheConf,
		"ols_conf":    olsConf,
	})
	if err != nil {
		return err
	}
	if !resp.OK {
		return fmt.Errorf("domain apply failed: %s", resp.Error)
	}
	return nil
}

func (s *Server) runBlueGreenRebuildJob(ctx context.Context, _ *store.Job, payload map[string]any, logf func(string, ...any)) error {
	containerID, _ := payload["container_id"].(string)
	username, _ := payload["username"].(string)
	name, _ := payload["name"].(string)
	greenName, _ := payload["green_name"].(string)

	logf("building and starting green container %s while %s serves live traffic", greenName, name)
	resp, err := s.agent.Call(ctx, agentproto.CmdDockerRebuildGreen, payload)
	if err != nil {
		return err
	}
	if !resp.OK {
		if resp.Output != "" {
			logf("output:\n%s", resp.Output)
		}
		return fmt.Errorf("%s", resp.Error)
	}
	if resp.Output != "" {
		logf("%s", resp.Output)
	}

	// Update container ports in store
	c, err := s.store.GetContainer(ctx, containerID)
	if err == nil {
		var newPorts []string
		if rawPorts, ok := payload["ports"].([]any); ok {
			for _, p := range rawPorts {
				if ps, ok := p.(string); ok && ps != "" {
					newPorts = append(newPorts, ps)
				}
			}
		}
		if len(newPorts) > 0 {
			_ = s.store.UpdateContainerDomainAndPorts(ctx, c.ID, c.DomainID, newPorts)
		}
	}

	// Swap all matching domain proxy targets & proxy rules from old loopback port -> new green port
	swaps := map[string]string{}
	if rawSwaps, ok := payload["port_swaps"].(map[string]any); ok {
		for k, v := range rawSwaps {
			if vs, ok := v.(string); ok && vs != "" {
				swaps[k] = vs
			}
		}
	}
	replaceUpstream := func(cur string) (string, bool) {
		trimmed := strings.TrimSpace(cur)
		for oldAddr, newAddr := range swaps {
			if trimmed == oldAddr || trimmed == "http://"+oldAddr {
				if strings.HasPrefix(trimmed, "http://") {
					return "http://" + newAddr, true
				}
				return newAddr, true
			}
		}
		return cur, false
	}

	if len(swaps) > 0 {
		domains, _, _ := s.store.ListDomains(ctx, nil, nil, "", 500, 0)
		for i := range domains {
			d := domains[i]
			changed := false
			if next, ok := replaceUpstream(d.ProxyTarget); ok {
				d.ProxyTarget = next
				_ = s.store.UpdateDomain(ctx, &d)
				changed = true
			}
			rules, _ := s.store.ListProxyRules(ctx, d.ID)
			for _, pr := range rules {
				if next, ok := replaceUpstream(pr.Upstream); ok {
					_ = s.store.DeleteProxyRule(ctx, d.ID, pr.ID)
					_ = s.store.CreateProxyRule(ctx, &store.ProxyRule{
						ID:        pr.ID,
						DomainID:  pr.DomainID,
						Path:      pr.Path,
						Upstream:  next,
						WebSocket: pr.WebSocket,
						SSE:       pr.SSE,
						GRPC:      pr.GRPC,
					})
					changed = true
				}
			}
			if changed {
				logf("reloading nginx for %s onto green upstream", d.Domain)
				if err := s.applyDomainVhostSync(ctx, &d); err != nil {
					logf("warning: failed to reload nginx for %s: %v", d.Domain, err)
				}
			}
		}
	}

	logf("removing old container %s and promoting %s", name, greenName)
	cleanResp, cleanErr := s.agent.Call(ctx, agentproto.CmdDockerSwapCleanup, map[string]any{
		"username":   username,
		"name":       name,
		"green_name": greenName,
	})
	if cleanErr != nil {
		return cleanErr
	}
	if !cleanResp.OK {
		return fmt.Errorf("swap cleanup failed: %s", cleanResp.Error)
	}
	if cleanResp.Output != "" {
		logf("%s", cleanResp.Output)
	}
	return nil
}

func (s *Server) handleContainerAction(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ac := GetAuth(r)
		if ac.User.Role == "readonly" {
			WriteProblem(w, http.StatusForbidden, "forbidden", "Forbidden", "")
			return
		}
		c, err := s.store.GetContainer(r.Context(), r.PathValue("id"))
		if err != nil {
			handleStoreErr(w, err)
			return
		}
		if !s.canAccessOwned(r, ac, c.UserID) {
			WriteProblem(w, http.StatusForbidden, "forbidden", "Forbidden", "")
			return
		}
		st := "running"
		if action == "stop" {
			st = "stopped"
		}
		_ = s.store.UpdateContainerStatus(r.Context(), c.ID, st)
		owner, _ := s.store.GetUserByID(r.Context(), c.UserID)
		var jobID *string
		if j, err := s.jobs.Enqueue(r.Context(), "docker."+action, ac.User.ID, map[string]any{
			"username": owner.Username, "name": c.Name, "action": action,
		}); err == nil {
			jobID = &j.ID
		}
		s.audit(r, ac.User, "docker."+action, "container", c.ID, "success", nil)
		WriteJSON(w, http.StatusOK, map[string]any{"job_id": jobID})
	}
}

func (s *Server) handleDeleteContainer(w http.ResponseWriter, r *http.Request) {
	ac := GetAuth(r)
	if ac.User.Role == "readonly" {
		WriteProblem(w, http.StatusForbidden, "forbidden", "Forbidden", "")
		return
	}
	c, err := s.store.GetContainer(r.Context(), r.PathValue("id"))
	if err != nil {
		handleStoreErr(w, err)
		return
	}
	if !s.canAccessOwned(r, ac, c.UserID) {
		WriteProblem(w, http.StatusForbidden, "forbidden", "Forbidden", "")
		return
	}
	if err := s.store.DeleteContainer(r.Context(), c.ID); err != nil {
		handleStoreErr(w, err)
		return
	}
	owner, _ := s.store.GetUserByID(r.Context(), c.UserID)
	var jobID *string
	if j, err := s.jobs.Enqueue(r.Context(), "docker.delete", ac.User.ID, map[string]any{
		"username": owner.Username, "name": c.Name, "action": "delete",
	}); err == nil {
		jobID = &j.ID
	}
	s.audit(r, ac.User, "docker.delete", "container", c.ID, "success", nil)
	WriteJSON(w, http.StatusOK, map[string]any{"job_id": jobID})
}

func (s *Server) handleContainerLogs(w http.ResponseWriter, r *http.Request) {
	ac := GetAuth(r)
	c, err := s.store.GetContainer(r.Context(), r.PathValue("id"))
	if err != nil {
		handleStoreErr(w, err)
		return
	}
	if !s.canAccessOwned(r, ac, c.UserID) {
		WriteProblem(w, http.StatusForbidden, "forbidden", "Forbidden", "")
		return
	}
	owner, _ := s.store.GetUserByID(r.Context(), c.UserID)
	resp, err := s.agent.Call(r.Context(), agentproto.CmdDockerLogs, map[string]any{
		"username": owner.Username, "name": c.Name,
	})
	if err != nil {
		WriteJSON(w, http.StatusOK, map[string]any{"logs": err.Error()})
		return
	}
	WriteJSON(w, http.StatusOK, map[string]any{"logs": resp.Output})
}

func (s *Server) handleListComposeStacks(w http.ResponseWriter, r *http.Request) {
	ac := GetAuth(r)
	var userFilter, resellerFilter *string
	switch ac.User.Role {
	case "admin":
	case "reseller":
		resellerFilter = &ac.User.ID
	default:
		userFilter = &ac.User.ID
	}
	items, err := s.store.ListComposeStacks(r.Context(), userFilter, resellerFilter)
	if err != nil {
		handleStoreErr(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleCreateComposeStack(w http.ResponseWriter, r *http.Request) {
	ac := GetAuth(r)
	if ac.User.Role == "readonly" {
		WriteProblem(w, http.StatusForbidden, "forbidden", "Forbidden", "")
		return
	}
	var req struct {
		Name        string  `json:"name"`
		ComposeYAML string  `json:"compose_yaml"`
		UserID      *string `json:"user_id"`
	}
	if err := DecodeJSON(r, &req); err != nil {
		WriteProblem(w, http.StatusBadRequest, "validation", "Invalid request", err.Error())
		return
	}
	if strings.TrimSpace(req.Name) == "" || strings.TrimSpace(req.ComposeYAML) == "" {
		WriteProblem(w, http.StatusUnprocessableEntity, "validation", "Name and compose_yaml are required", "")
		return
	}
	if err := validateContainerSecurity("compose", nil, req.ComposeYAML); err != nil {
		WriteProblem(w, http.StatusForbidden, "forbidden", "Compose security policy violation", err.Error())
		return
	}
	owner, ok := s.resolveTargetUser(r, ac, req.UserID)
	if !ok {
		WriteProblem(w, http.StatusForbidden, "forbidden", "Forbidden target user", "")
		return
	}
	id, _ := crypto.RandomID("cs")
	st := &store.ComposeStack{
		ID: id, UserID: owner.ID, Name: strings.TrimSpace(req.Name), ComposeYAML: req.ComposeYAML, Status: "running",
	}
	if err := s.store.CreateComposeStack(r.Context(), st); err != nil {
		handleStoreErr(w, err)
		return
	}
	var jobID *string
	if j, err := s.jobs.Enqueue(r.Context(), "docker.compose", ac.User.ID, map[string]any{
		"username": owner.Username, "name": st.Name, "action": "up",
	}); err == nil {
		jobID = &j.ID
	}
	s.audit(r, ac.User, "docker.compose_up", "compose_stack", st.ID, "success", map[string]any{"name": st.Name})
	WriteJSON(w, http.StatusCreated, map[string]any{"stack": st, "job_id": jobID})
}

func (s *Server) handleDeleteComposeStack(w http.ResponseWriter, r *http.Request) {
	ac := GetAuth(r)
	if ac.User.Role == "readonly" {
		WriteProblem(w, http.StatusForbidden, "forbidden", "Forbidden", "")
		return
	}
	st, err := s.store.GetComposeStack(r.Context(), r.PathValue("id"))
	if err != nil {
		handleStoreErr(w, err)
		return
	}
	if !s.canAccessOwned(r, ac, st.UserID) {
		WriteProblem(w, http.StatusForbidden, "forbidden", "Forbidden", "")
		return
	}
	if err := s.store.DeleteComposeStack(r.Context(), st.ID); err != nil {
		handleStoreErr(w, err)
		return
	}
	owner, _ := s.store.GetUserByID(r.Context(), st.UserID)
	var jobID *string
	if j, err := s.jobs.Enqueue(r.Context(), "docker.compose", ac.User.ID, map[string]any{
		"username": owner.Username, "name": st.Name, "action": "down",
	}); err == nil {
		jobID = &j.ID
	}
	s.audit(r, ac.User, "docker.compose_down", "compose_stack", st.ID, "success", nil)
	WriteJSON(w, http.StatusOK, map[string]any{"job_id": jobID})
}

// --- App Installer Catalog (7.11) ---

func (s *Server) handleListCatalog(w http.ResponseWriter, r *http.Request) {
	s.syncPluginCatalog(r.Context())
	WriteJSON(w, http.StatusOK, map[string]any{"items": catalog.ListAll()})
}

func (s *Server) handleListAppInstalls(w http.ResponseWriter, r *http.Request) {
	ac := GetAuth(r)
	var userFilter, resellerFilter *string
	switch ac.User.Role {
	case "admin":
	case "reseller":
		resellerFilter = &ac.User.ID
	default:
		userFilter = &ac.User.ID
	}
	items, err := s.store.ListAppInstalls(r.Context(), userFilter, resellerFilter)
	if err != nil {
		handleStoreErr(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleInstallCatalogApp(w http.ResponseWriter, r *http.Request) {
	ac := GetAuth(r)
	if ac.User.Role == "readonly" {
		WriteProblem(w, http.StatusForbidden, "forbidden", "Forbidden", "")
		return
	}
	var req struct {
		AppSlug    string  `json:"app_slug"`
		DomainID   string  `json:"domain_id"`
		UserID     *string `json:"user_id"`
		AdminEmail string  `json:"admin_email"`
		SiteTitle  string  `json:"site_title"`
	}
	if err := DecodeJSON(r, &req); err != nil {
		WriteProblem(w, http.StatusBadRequest, "validation", "Invalid request", err.Error())
		return
	}
	appDef, ok := catalog.Find(req.AppSlug)
	if !ok {
		WriteProblem(w, http.StatusNotFound, "not-found", "App not found in catalog", "")
		return
	}
	dom, err := s.store.GetDomain(r.Context(), req.DomainID)
	if err != nil {
		handleStoreErr(w, err)
		return
	}
	if !s.canAccessOwned(r, ac, dom.UserID) {
		WriteProblem(w, http.StatusForbidden, "forbidden", "Forbidden domain", "")
		return
	}
	id, _ := crypto.RandomID("ai")
	ai := &store.AppInstall{
		ID: id, UserID: dom.UserID, DomainID: dom.ID, AppSlug: appDef.Slug, Status: "installed",
	}
	if err := s.store.CreateAppInstall(r.Context(), ai); err != nil {
		handleStoreErr(w, err)
		return
	}
	owner, _ := s.store.GetUserByID(r.Context(), dom.UserID)
	username := ac.User.Username
	if owner != nil {
		username = owner.Username
	}
	var jobID *string
	if j, err := s.jobs.Enqueue(r.Context(), "catalog.install", ac.User.ID, map[string]any{
		"app_slug":     appDef.Slug,
		"app_type":     appDef.Type,
		"image":        appDef.Image,
		"repo_url":     appDef.RepoURL,
		"cmd_args":     appDef.CmdArgs,
		"default_port": appDef.DefaultPort,
		"domain":       dom.Domain,
		"username":     username,
		"docroot":      dom.Docroot,
	}); err == nil {
		jobID = &j.ID
	}
	s.audit(r, ac.User, "catalog.install", "app_install", ai.ID, "success", map[string]any{"app": appDef.Slug, "domain": dom.Domain})
	WriteJSON(w, http.StatusCreated, map[string]any{"install": ai, "job_id": jobID})
}

func (s *Server) handleUpdateAppInstall(w http.ResponseWriter, r *http.Request) {
	ac := GetAuth(r)
	if ac.User.Role == "readonly" {
		WriteProblem(w, http.StatusForbidden, "forbidden", "Forbidden", "")
		return
	}
	ai, err := s.store.GetAppInstall(r.Context(), r.PathValue("id"))
	if err != nil {
		handleStoreErr(w, err)
		return
	}
	if !s.canAccessOwned(r, ac, ai.UserID) {
		WriteProblem(w, http.StatusForbidden, "forbidden", "Forbidden", "")
		return
	}
	var req struct {
		DomainID  string `json:"domain_id"`
		Reinstall bool   `json:"reinstall"`
	}
	if err := DecodeJSON(r, &req); err != nil {
		WriteProblem(w, http.StatusBadRequest, "validation", "Invalid request", err.Error())
		return
	}
	domID := ai.DomainID
	if strings.TrimSpace(req.DomainID) != "" {
		domID = strings.TrimSpace(req.DomainID)
	}
	dom, err := s.store.GetDomain(r.Context(), domID)
	if err != nil {
		handleStoreErr(w, err)
		return
	}
	if !s.canAccessOwned(r, ac, dom.UserID) {
		WriteProblem(w, http.StatusForbidden, "forbidden", "Forbidden domain", "")
		return
	}
	if err := s.store.UpdateAppInstall(r.Context(), ai.ID, dom.ID, "installed"); err != nil {
		handleStoreErr(w, err)
		return
	}
	var jobID *string
	if req.Reinstall || dom.ID != ai.DomainID {
		s.syncPluginCatalog(r.Context())
		appDef, _ := catalog.Find(ai.AppSlug)
		owner, _ := s.store.GetUserByID(r.Context(), dom.UserID)
		uname := ac.User.Username
		if owner != nil {
			uname = owner.Username
		}
		if j, err := s.jobs.Enqueue(r.Context(), "catalog.install", ac.User.ID, map[string]any{
			"app_slug":     ai.AppSlug,
			"app_type":     appDef.Type,
			"image":        appDef.Image,
			"repo_url":     appDef.RepoURL,
			"cmd_args":     appDef.CmdArgs,
			"default_port": appDef.DefaultPort,
			"domain":       dom.Domain,
			"username":     uname,
			"docroot":      dom.Docroot,
		}); err == nil {
			jobID = &j.ID
		}
	}
	ai.DomainID = dom.ID
	ai.Status = "installed"
	s.audit(r, ac.User, "catalog.update", "app_install", ai.ID, "success", map[string]any{"domain": dom.Domain, "reinstall": req.Reinstall})
	WriteJSON(w, http.StatusOK, map[string]any{"install": ai, "job_id": jobID})
}

func (s *Server) handleDeleteAppInstall(w http.ResponseWriter, r *http.Request) {
	ac := GetAuth(r)
	if ac.User.Role == "readonly" {
		WriteProblem(w, http.StatusForbidden, "forbidden", "Forbidden", "")
		return
	}
	ai, err := s.store.GetAppInstall(r.Context(), r.PathValue("id"))
	if err != nil {
		handleStoreErr(w, err)
		return
	}
	if !s.canAccessOwned(r, ac, ai.UserID) {
		WriteProblem(w, http.StatusForbidden, "forbidden", "Forbidden", "")
		return
	}
	s.syncPluginCatalog(r.Context())
	appDef, _ := catalog.Find(ai.AppSlug)
	domName := ai.DomainID
	if dom, err := s.store.GetDomain(r.Context(), ai.DomainID); err == nil {
		domName = dom.Domain
	}
	_, _ = s.jobs.Enqueue(r.Context(), "catalog.uninstall", ac.User.ID, map[string]any{
		"app_slug": ai.AppSlug,
		"app_type": appDef.Type,
		"domain":   domName,
	})
	if err := s.store.DeleteAppInstall(r.Context(), ai.ID); err != nil {
		handleStoreErr(w, err)
		return
	}
	s.audit(r, ac.User, "catalog.uninstall", "app_install", ai.ID, "success", map[string]any{"app": ai.AppSlug, "domain": domName})
	w.WriteHeader(http.StatusNoContent)
}

// --- Redis & RabbitMQ (7.9) ---

func (s *Server) handleListRedis(w http.ResponseWriter, r *http.Request) {
	ac := GetAuth(r)
	var userFilter, resellerFilter *string
	switch ac.User.Role {
	case "admin":
	case "reseller":
		resellerFilter = &ac.User.ID
	default:
		userFilter = &ac.User.ID
	}
	items, err := s.store.ListRedis(r.Context(), userFilter, resellerFilter)
	if err != nil {
		handleStoreErr(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleCreateRedis(w http.ResponseWriter, r *http.Request) {
	ac := GetAuth(r)
	if ac.User.Role == "readonly" {
		WriteProblem(w, http.StatusForbidden, "forbidden", "Forbidden", "")
		return
	}
	var req struct {
		Name       string  `json:"name"`
		UserID     *string `json:"user_id"`
		MemoryMB   int     `json:"memory_mb"`
		Persistent bool    `json:"persistent"`
	}
	if err := DecodeJSON(r, &req); err != nil {
		WriteProblem(w, http.StatusBadRequest, "validation", "Invalid request", err.Error())
		return
	}
	if strings.TrimSpace(req.Name) == "" {
		WriteProblem(w, http.StatusUnprocessableEntity, "validation", "Name required", "")
		return
	}
	owner, ok := s.resolveTargetUser(r, ac, req.UserID)
	if !ok {
		WriteProblem(w, http.StatusForbidden, "forbidden", "Forbidden", "")
		return
	}
	port, err := s.store.NextFreeRedisPort(r.Context())
	if err != nil {
		WriteProblem(w, http.StatusConflict, "conflict", "No free Redis port", "")
		return
	}
	if req.MemoryMB <= 0 {
		req.MemoryMB = 256
	}
	pass, _ := crypto.RandomHex(12)
	id, _ := crypto.RandomID("rd")
	inst := &store.RedisInstance{
		ID: id, UserID: owner.ID, Name: strings.TrimSpace(req.Name), Port: port,
		MemoryMB: req.MemoryMB, Persistent: req.Persistent, Status: "running",
	}
	if err := s.store.CreateRedis(r.Context(), inst); err != nil {
		handleStoreErr(w, err)
		return
	}
	var jobID *string
	if j, err := s.jobs.Enqueue(r.Context(), "redis.create", ac.User.ID, map[string]any{
		"name":       inst.Name,
		"port":       inst.Port,
		"password":   pass,
		"memory_mb":  inst.MemoryMB,
		"persistent": inst.Persistent,
	}); err == nil {
		jobID = &j.ID
	}
	s.audit(r, ac.User, "redis.create", "redis", inst.ID, "success", map[string]any{"name": inst.Name, "port": inst.Port})
	WriteJSON(w, http.StatusCreated, map[string]any{
		"instance":          inst,
		"connection_string": fmt.Sprintf("redis://:%s@127.0.0.1:%d", pass, inst.Port),
		"job_id":            jobID,
	})
}

func (s *Server) handleDeleteRedis(w http.ResponseWriter, r *http.Request) {
	ac := GetAuth(r)
	inst, err := s.store.GetRedis(r.Context(), r.PathValue("id"))
	if err != nil {
		handleStoreErr(w, err)
		return
	}
	if !s.canAccessOwned(r, ac, inst.UserID) || ac.User.Role == "readonly" {
		WriteProblem(w, http.StatusForbidden, "forbidden", "Forbidden", "")
		return
	}
	if err := s.store.DeleteRedis(r.Context(), inst.ID); err != nil {
		handleStoreErr(w, err)
		return
	}
	var jobID *string
	if j, err := s.jobs.Enqueue(r.Context(), "redis.delete", ac.User.ID, map[string]any{"name": inst.Name}); err == nil {
		jobID = &j.ID
	}
	s.audit(r, ac.User, "redis.delete", "redis", inst.ID, "success", nil)
	WriteJSON(w, http.StatusOK, map[string]any{"job_id": jobID})
}

func (s *Server) handleListRabbit(w http.ResponseWriter, r *http.Request) {
	ac := GetAuth(r)
	var userFilter, resellerFilter *string
	switch ac.User.Role {
	case "admin":
	case "reseller":
		resellerFilter = &ac.User.ID
	default:
		userFilter = &ac.User.ID
	}
	items, err := s.store.ListRabbitVhosts(r.Context(), userFilter, resellerFilter)
	if err != nil {
		handleStoreErr(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleCreateRabbit(w http.ResponseWriter, r *http.Request) {
	ac := GetAuth(r)
	if ac.User.Role == "readonly" {
		WriteProblem(w, http.StatusForbidden, "forbidden", "Forbidden", "")
		return
	}
	var req struct {
		Vhost    string  `json:"vhost"`
		Username string  `json:"username"`
		Password string  `json:"password"`
		UserID   *string `json:"user_id"`
	}
	if err := DecodeJSON(r, &req); err != nil {
		WriteProblem(w, http.StatusBadRequest, "validation", "Invalid request", err.Error())
		return
	}
	if strings.TrimSpace(req.Vhost) == "" || strings.TrimSpace(req.Username) == "" {
		WriteProblem(w, http.StatusUnprocessableEntity, "validation", "Vhost and username required", "")
		return
	}
	if err := crypto.ValidatePasswordStrength(req.Password); err != nil {
		WriteProblem(w, http.StatusUnprocessableEntity, "validation", "Weak password", err.Error())
		return
	}
	owner, ok := s.resolveTargetUser(r, ac, req.UserID)
	if !ok {
		WriteProblem(w, http.StatusForbidden, "forbidden", "Forbidden", "")
		return
	}
	id, _ := crypto.RandomID("rmq")
	rv := &store.RabbitVhost{
		ID: id, UserID: owner.ID, Vhost: strings.TrimSpace(req.Vhost), Username: strings.TrimSpace(req.Username), Status: "active",
	}
	if err := s.store.CreateRabbitVhost(r.Context(), rv); err != nil {
		handleStoreErr(w, err)
		return
	}
	var jobID *string
	if j, err := s.jobs.Enqueue(r.Context(), "rabbitmq.create", ac.User.ID, map[string]any{
		"vhost": rv.Vhost, "username": rv.Username, "password": req.Password,
	}); err == nil {
		jobID = &j.ID
	}
	s.audit(r, ac.User, "rabbitmq.create", "rabbitmq", rv.ID, "success", map[string]any{"vhost": rv.Vhost})
	WriteJSON(w, http.StatusCreated, map[string]any{
		"vhost":             rv,
		"connection_string": fmt.Sprintf("amqp://%s:%s@127.0.0.1:5672/%s", rv.Username, req.Password, strings.TrimPrefix(rv.Vhost, "/")),
		"job_id":            jobID,
	})
}

func (s *Server) handleDeleteRabbit(w http.ResponseWriter, r *http.Request) {
	ac := GetAuth(r)
	rv, err := s.store.GetRabbitVhost(r.Context(), r.PathValue("id"))
	if err != nil {
		handleStoreErr(w, err)
		return
	}
	if !s.canAccessOwned(r, ac, rv.UserID) || ac.User.Role == "readonly" {
		WriteProblem(w, http.StatusForbidden, "forbidden", "Forbidden", "")
		return
	}
	if err := s.store.DeleteRabbitVhost(r.Context(), rv.ID); err != nil {
		handleStoreErr(w, err)
		return
	}
	var jobID *string
	if j, err := s.jobs.Enqueue(r.Context(), "rabbitmq.delete", ac.User.ID, map[string]any{"vhost": rv.Vhost}); err == nil {
		jobID = &j.ID
	}
	s.audit(r, ac.User, "rabbitmq.delete", "rabbitmq", rv.ID, "success", nil)
	WriteJSON(w, http.StatusOK, map[string]any{"job_id": jobID})
}

// --- Docker Storage & Daily Auto-Maintenance ---

type dockerMaintenancePolicy struct {
	Enabled               bool   `json:"enabled"`
	ScheduleHour          int    `json:"schedule_hour"`
	PruneDanglingImages   bool   `json:"prune_dangling_images"`
	PruneAllUnusedImages  bool   `json:"prune_all_unused_images"`
	PruneStoppedContainers bool  `json:"prune_stopped_containers"`
	PruneBuildCache       bool   `json:"prune_build_cache"`
	PruneUnusedVolumes    bool   `json:"prune_unused_volumes"`
	OlderThanHours        int    `json:"older_than_hours"`
	LastRunAt             string `json:"last_run_at,omitempty"`
	LastResult            string `json:"last_result,omitempty"`
}

func (s *Server) loadDockerMaintenancePolicy(ctx context.Context) dockerMaintenancePolicy {
	pol := dockerMaintenancePolicy{
		Enabled:                true,
		ScheduleHour:           3,
		PruneDanglingImages:    true,
		PruneAllUnusedImages:   true,
		PruneStoppedContainers: true,
		PruneBuildCache:        true,
		PruneUnusedVolumes:     false,
		OlderThanHours:         24,
	}
	if raw, err := s.store.GetSetting(ctx, "docker_maintenance_policy"); err == nil && raw != "" {
		_ = json.Unmarshal([]byte(raw), &pol)
	}
	if pol.ScheduleHour < 0 || pol.ScheduleHour > 23 {
		pol.ScheduleHour = 3
	}
	if pol.OlderThanHours < 0 {
		pol.OlderThanHours = 24
	}
	return pol
}

func (s *Server) saveDockerMaintenancePolicy(ctx context.Context, pol dockerMaintenancePolicy) error {
	b, _ := json.Marshal(pol)
	return s.store.SetSetting(ctx, "docker_maintenance_policy", string(b))
}

func (pol dockerMaintenancePolicy) toPruneArgs() map[string]any {
	until := ""
	if pol.OlderThanHours > 0 {
		until = fmt.Sprintf("%dh", pol.OlderThanHours)
	}
	return map[string]any{
		"prune_dangling_images":    pol.PruneDanglingImages,
		"prune_all_unused_images":  pol.PruneAllUnusedImages,
		"prune_stopped_containers": pol.PruneStoppedContainers,
		"prune_build_cache":        pol.PruneBuildCache,
		"prune_unused_volumes":     pol.PruneUnusedVolumes,
		"until":                    until,
	}
}

func (s *Server) startDockerMaintenanceLoop() {
	ticker := time.NewTicker(15 * time.Minute)
	defer ticker.Stop()
	// Run initial check shortly after startup
	time.Sleep(30 * time.Second)
	for {
		s.checkAndRunDockerMaintenance(context.Background())
		<-ticker.C
	}
}

func (s *Server) checkAndRunDockerMaintenance(ctx context.Context) {
	if s.store == nil || s.jobs == nil {
		return
	}
	pol := s.loadDockerMaintenancePolicy(ctx)
	if !pol.Enabled {
		return
	}
	now := time.Now()
	today := now.Format("2006-01-02")
	if len(pol.LastRunAt) >= 10 && pol.LastRunAt[:10] == today {
		return
	}
	if now.Hour() < pol.ScheduleHour {
		return
	}
	j, err := s.jobs.Enqueue(ctx, "docker.prune", "system", pol.toPruneArgs())
	pol.LastRunAt = now.UTC().Format(time.RFC3339)
	if err != nil {
		pol.LastResult = "enqueue failed: " + err.Error()
	} else {
		pol.LastResult = "scheduled job " + j.ID
	}
	_ = s.saveDockerMaintenancePolicy(ctx, pol)
}

func (s *Server) handleGetDockerStorage(w http.ResponseWriter, r *http.Request) {
	ac := GetAuth(r)
	if ac.User.Role != "admin" {
		WriteProblem(w, http.StatusForbidden, "forbidden", "Admin only", "")
		return
	}
	pol := s.loadDockerMaintenancePolicy(r.Context())
	var df any = []any{}
	if s.agent != nil {
		if res, err := s.agent.Call(r.Context(), agentproto.CmdDockerSystemDF, map[string]any{}); err == nil && res.OK {
			if items, ok := res.Data["items"]; ok {
				df = items
			}
		}
	}
	WriteJSON(w, http.StatusOK, map[string]any{
		"items":  df,
		"policy": pol,
	})
}

func (s *Server) handleSetDockerMaintenance(w http.ResponseWriter, r *http.Request) {
	ac := GetAuth(r)
	if ac.User.Role != "admin" {
		WriteProblem(w, http.StatusForbidden, "forbidden", "Admin only", "")
		return
	}
	var req struct {
		Enabled                bool `json:"enabled"`
		ScheduleHour           int  `json:"schedule_hour"`
		PruneDanglingImages    bool `json:"prune_dangling_images"`
		PruneAllUnusedImages   bool `json:"prune_all_unused_images"`
		PruneStoppedContainers bool `json:"prune_stopped_containers"`
		PruneBuildCache        bool `json:"prune_build_cache"`
		PruneUnusedVolumes     bool `json:"prune_unused_volumes"`
		OlderThanHours         int  `json:"older_than_hours"`
	}
	if err := DecodeJSON(r, &req); err != nil {
		WriteProblem(w, http.StatusBadRequest, "validation", "Invalid request", err.Error())
		return
	}
	if req.ScheduleHour < 0 || req.ScheduleHour > 23 {
		WriteProblem(w, http.StatusUnprocessableEntity, "validation", "schedule_hour must be 0..23", "")
		return
	}
	if req.OlderThanHours < 0 {
		req.OlderThanHours = 0
	}
	prev := s.loadDockerMaintenancePolicy(r.Context())
	pol := dockerMaintenancePolicy{
		Enabled:                req.Enabled,
		ScheduleHour:           req.ScheduleHour,
		PruneDanglingImages:    req.PruneDanglingImages,
		PruneAllUnusedImages:   req.PruneAllUnusedImages,
		PruneStoppedContainers: req.PruneStoppedContainers,
		PruneBuildCache:        req.PruneBuildCache,
		PruneUnusedVolumes:     req.PruneUnusedVolumes,
		OlderThanHours:         req.OlderThanHours,
		LastRunAt:              prev.LastRunAt,
		LastResult:             prev.LastResult,
	}
	if err := s.saveDockerMaintenancePolicy(r.Context(), pol); err != nil {
		handleStoreErr(w, err)
		return
	}
	s.audit(r, ac.User, "docker.maintenance_update", "docker", "maintenance", "success", map[string]any{
		"enabled": pol.Enabled, "schedule_hour": pol.ScheduleHour,
	})
	WriteJSON(w, http.StatusOK, pol)
}

func (s *Server) handlePruneDocker(w http.ResponseWriter, r *http.Request) {
	ac := GetAuth(r)
	if ac.User.Role != "admin" {
		WriteProblem(w, http.StatusForbidden, "forbidden", "Admin only", "")
		return
	}
	pol := s.loadDockerMaintenancePolicy(r.Context())
	args := pol.toPruneArgs()
	// Manual "Clean Now" cleans immediately without waiting for older_than_hours
	args["until"] = ""
	var jobID *string
	if j, err := s.jobs.Enqueue(r.Context(), "docker.prune", ac.User.ID, args); err == nil {
		jobID = &j.ID
		pol.LastRunAt = time.Now().UTC().Format(time.RFC3339)
		pol.LastResult = "manual job " + j.ID
		_ = s.saveDockerMaintenancePolicy(r.Context(), pol)
	}
	s.audit(r, ac.User, "docker.prune", "docker", "system", "success", nil)
	WriteJSON(w, http.StatusOK, map[string]any{"job_id": jobID, "policy": pol})
}
