// SPDX-License-Identifier: MIT
package main

import (
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// resolveSysConfigPath resolves the real config file path on disk across services
// (e.g. PostgreSQL versioned clusters, MySQL/MariaDB variants, or PHP-FPM versions).
func resolveSysConfigPath(service, requestedPath string) string {
	if _, err := os.Stat(requestedPath); err == nil {
		return requestedPath
	}
	switch {
	case service == "postgresql" || filepath.Base(requestedPath) == "postgresql.conf":
		if matches, err := filepath.Glob("/etc/postgresql/*/main/postgresql.conf"); err == nil && len(matches) > 0 {
			sort.Strings(matches)
			return matches[len(matches)-1]
		}
	case service == "mysql":
		for _, cand := range []string{
			"/etc/mysql/mariadb.conf.d/50-server.cnf",
			"/etc/mysql/mysql.conf.d/mysqld.cnf",
			"/etc/mysql/my.cnf",
			"/etc/my.cnf",
		} {
			if _, err := os.Stat(cand); err == nil {
				return cand
			}
		}
	case service == "php" || service == "php8.6":
		if matches, err := filepath.Glob("/etc/php/*/fpm/php.ini"); err == nil && len(matches) > 0 {
			sort.Strings(matches)
			return matches[len(matches)-1]
		}
	}
	return requestedPath
}

// ensureServiceClusterDirectives preserves critical OS/distro runtime directives
// (such as data_directory/hba_file for PostgreSQL, supervised/pidfile/dir for Redis,
// pid-file/socket/datadir for MariaDB/MySQL, and include-dir for PowerDNS) when
// applying presets or edited configurations.
func ensureServiceClusterDirectives(service, configPath, newContent, existingContent string) string {
	switch {
	case service == "postgresql" || filepath.Base(configPath) == "postgresql.conf":
		return ensurePostgresClusterDirectives(configPath, newContent, existingContent)
	case service == "redis" || filepath.Base(configPath) == "redis.conf":
		return ensureRedisDirectives(newContent, existingContent)
	case service == "mysql":
		return ensureMySQLDirectives(newContent, existingContent)
	case service == "powerdns" || filepath.Base(configPath) == "pdns.conf":
		return ensureLineDirectives(newContent, existingContent, []string{"include-dir"}, nil, "=")
	default:
		return newContent
	}
}

func ensureRedisDirectives(newContent, existingContent string) string {
	defaults := map[string]string{
		"supervised": "systemd",
		"pidfile":    "/run/redis/redis-server.pid",
		"dir":        "/var/lib/redis",
	}
	return ensureSpaceDirectives(newContent, existingContent, []string{"supervised", "pidfile", "dir"}, defaults)
}

func ensureMySQLDirectives(newContent, existingContent string) string {
	keys := []string{"pid-file", "socket", "basedir", "datadir"}
	existingMap := parseKeyValDirectives(existingContent, "=")
	newMap := parseKeyValDirectives(newContent, "=")
	var missing []string
	for _, k := range keys {
		if _, ok := newMap[k]; ok {
			continue
		}
		if v, ok := existingMap[k]; ok {
			missing = append(missing, fmt.Sprintf("%s = %s", k, v))
		}
	}
	if len(missing) == 0 {
		return newContent
	}
	block := strings.Join(missing, "\n")
	if idx := strings.Index(newContent, "[mysqld]"); idx != -1 {
		lineEnd := strings.Index(newContent[idx:], "\n")
		if lineEnd != -1 {
			pos := idx + lineEnd + 1
			return newContent[:pos] + block + "\n" + newContent[pos:]
		}
	}
	return "[mysqld]\n" + block + "\n\n" + strings.TrimLeft(newContent, "\r\n")
}

func ensureSpaceDirectives(newContent, existingContent string, keys []string, defaults map[string]string) string {
	existingMap := parseSpaceDirectives(existingContent)
	newMap := parseSpaceDirectives(newContent)
	var missing []string
	for _, k := range keys {
		if _, ok := newMap[k]; ok {
			continue
		}
		if v, ok := existingMap[k]; ok {
			missing = append(missing, k+" "+v)
		} else if def, ok := defaults[k]; ok {
			missing = append(missing, k+" "+def)
		}
	}
	if len(missing) == 0 {
		return newContent
	}
	return strings.Join(missing, "\n") + "\n\n" + strings.TrimLeft(newContent, "\r\n")
}

func ensureLineDirectives(newContent, existingContent string, keys []string, defaults map[string]string, sep string) string {
	existingMap := parseKeyValDirectives(existingContent, sep)
	newMap := parseKeyValDirectives(newContent, sep)
	var missing []string
	for _, k := range keys {
		if _, ok := newMap[k]; ok {
			continue
		}
		if v, ok := existingMap[k]; ok {
			missing = append(missing, fmt.Sprintf("%s%s%s", k, sep, v))
		} else if def, ok := defaults[k]; ok {
			missing = append(missing, fmt.Sprintf("%s%s%s", k, sep, def))
		}
	}
	if len(missing) == 0 {
		return newContent
	}
	return strings.Join(missing, "\n") + "\n\n" + strings.TrimLeft(newContent, "\r\n")
}

func parseSpaceDirectives(content string) map[string]string {
	out := map[string]string{}
	for _, line := range strings.Split(content, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		fields := strings.Fields(trimmed)
		if len(fields) >= 2 {
			out[strings.ToLower(fields[0])] = strings.Join(fields[1:], " ")
		}
	}
	return out
}

func parseKeyValDirectives(content, sep string) map[string]string {
	out := map[string]string{}
	for _, line := range strings.Split(content, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, ";") || strings.HasPrefix(trimmed, "[") {
			continue
		}
		idx := strings.Index(trimmed, sep)
		if idx <= 0 {
			continue
		}
		k := strings.ToLower(strings.TrimSpace(trimmed[:idx]))
		v := strings.TrimSpace(trimmed[idx+len(sep):])
		if k != "" && v != "" {
			out[k] = v
		}
	}
	return out
}

var pgClusterDirectives = []string{
	"data_directory",
	"hba_file",
	"ident_file",
	"external_pid_file",
	"unix_socket_directories",
	"include_dir",
}

// ensurePostgresClusterDirectives preserves essential Debian/Ubuntu PostgreSQL
// cluster directives (data_directory, hba_file, ident_file, external_pid_file,
// unix_socket_directories, include_dir) when replacing postgresql.conf with a
// tuning preset or custom snippet that omits them.
func ensurePostgresClusterDirectives(configPath, newContent, existingContent string) string {
	existingMap := parsePGDirectives(existingContent)
	newMap := parsePGDirectives(newContent)

	defaults := map[string]string{
		"unix_socket_directories": "'/var/run/postgresql'",
		"include_dir":             "'conf.d'",
	}
	if ver := extractPGVersionFromPath(configPath); ver != "" {
		defaults["data_directory"] = fmt.Sprintf("'/var/lib/postgresql/%s/main'", ver)
		defaults["hba_file"] = fmt.Sprintf("'/etc/postgresql/%s/main/pg_hba.conf'", ver)
		defaults["ident_file"] = fmt.Sprintf("'/etc/postgresql/%s/main/pg_ident.conf'", ver)
		defaults["external_pid_file"] = fmt.Sprintf("'/var/run/postgresql/%s-main.pid'", ver)
	}

	var missing []string
	for _, key := range pgClusterDirectives {
		if _, ok := newMap[key]; ok {
			continue
		}
		if val, ok := existingMap[key]; ok {
			missing = append(missing, fmt.Sprintf("%s = %s", key, val))
		} else if def, ok := defaults[key]; ok {
			missing = append(missing, fmt.Sprintf("%s = %s", key, def))
		}
	}
	if len(missing) == 0 {
		return newContent
	}
	header := "# Preserved PostgreSQL cluster directives (managed by Stako)\n" + strings.Join(missing, "\n") + "\n\n"
	return header + strings.TrimLeft(newContent, "\r\n")
}

func extractPGVersionFromPath(p string) string {
	// Expected: /etc/postgresql/<ver>/main/postgresql.conf
	clean := filepath.ToSlash(filepath.Clean(p))
	parts := strings.Split(clean, "/")
	for i := 0; i+2 < len(parts); i++ {
		if parts[i] == "postgresql" && parts[i+2] == "main" && parts[i+1] != "" {
			return parts[i+1]
		}
	}
	return ""
}

var pgDirectiveRe = regexp.MustCompile(`^\s*([a-zA-Z_][a-zA-Z0-9_]*)\s*=\s*(.+)$`)

func parsePGDirectives(content string) map[string]string {
	out := map[string]string{}
	for _, line := range strings.Split(content, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		m := pgDirectiveRe.FindStringSubmatch(trimmed)
		if len(m) != 3 {
			continue
		}
		key := strings.ToLower(m[1])
		val := strings.TrimSpace(m[2])
		// Strip trailing inline comment outside quotes if any
		if idx := strings.Index(val, "#"); idx != -1 {
			if !strings.HasPrefix(val, "'") || strings.Count(val[:idx], "'")%2 == 0 {
				val = strings.TrimSpace(val[:idx])
			}
		}
		if val != "" {
			out[key] = val
		}
	}
	return out
}

func chownPostgresIfPresent(p string) {
	u, err := user.Lookup("postgres")
	if err != nil {
		return
	}
	uid, err1 := strconv.Atoi(u.Uid)
	gid, err2 := strconv.Atoi(u.Gid)
	if err1 == nil && err2 == nil {
		_ = os.Chown(p, uid, gid)
	}
}

// ensurePostgresDockerHBA adds a scram-sha-256 rule for Docker bridge subnets
// (172.16.0.0/12) to pg_hba.conf when postgresql.conf has a non-localhost
// listen_addresses (such as '*').
func ensurePostgresDockerHBA(pgConfPath, pgConfContent string) {
	dirs := parsePGDirectives(pgConfContent)
	listen := strings.Trim(strings.TrimSpace(dirs["listen_addresses"]), "'\"")
	if listen == "" || listen == "localhost" || listen == "127.0.0.1" {
		return
	}
	hbaPath := filepath.Join(filepath.Dir(pgConfPath), "pg_hba.conf")
	b, err := os.ReadFile(hbaPath)
	if err != nil {
		return
	}
	const marker = "# stako-docker-bridge"
	content := string(b)
	if strings.Contains(content, marker) {
		return
	}
	own := captureFileOwnership(hbaPath)
	if len(content) > 0 && !strings.HasSuffix(content, "\n") {
		content += "\n"
	}
	content += fmt.Sprintf("host all all 172.16.0.0/12 scram-sha-256 %s\n", marker)
	if err := os.WriteFile(hbaPath, []byte(content), 0o640); err == nil {
		restoreFileOwnership(hbaPath, own)
		chownPostgresIfPresent(hbaPath)
	}
}
