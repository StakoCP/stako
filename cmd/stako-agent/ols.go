// SPDX-License-Identifier: MIT
package main

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const (
	olsRootDir        = "/usr/local/lsws"
	olsBinPath        = "/usr/local/lsws/bin/lshttpd"
	olsCtrlPath       = "/usr/local/lsws/bin/lswsctrl"
	olsHttpdConfPath  = "/usr/local/lsws/conf/httpd_config.conf"
	olsVhostsDir      = "/usr/local/lsws/conf/vhosts"
	olsBlockBegin     = "# BEGIN STAKO OLS VHOSTS"
	olsBlockEnd       = "# END STAKO OLS VHOSTS"
)

type olsVhostMeta struct {
	Domain      string   `json:"domain"`
	Aliases     []string `json:"aliases,omitempty"`
	SSLEnabled  bool     `json:"ssl_enabled"`
	SSLCertPath string   `json:"ssl_cert_path,omitempty"`
	SSLKeyPath  string   `json:"ssl_key_path,omitempty"`
}

func isOLSInstalled() bool {
	_, err := os.Stat(olsBinPath)
	return err == nil
}

func setupOLSRepo() {
	_ = exec.Command("sh", "-c", `set -e
if ! apt-cache show openlitespeed >/dev/null 2>&1; then
  apt-get update -y >/dev/null 2>&1 || true
  apt-get install -y curl ca-certificates >/dev/null 2>&1 || true
  curl -fsSL https://repo.litespeedtech.com/debian/enable_lst_debian_repo.sh | bash
  apt-get update -y >/dev/null 2>&1 || true
fi`).Run()
}

func ensureOpenLiteSpeedInstalled(logger *slog.Logger) error {
	if isOLSInstalled() {
		return nil
	}
	logger.Info("openlitespeed not found, installing openlitespeed + lsphp83")
	setupOLSRepo()
	cmd := exec.Command("sh", "-c", "DEBIAN_FRONTEND=noninteractive apt-get install -y openlitespeed lsphp83")
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("install openlitespeed: %v: %s", err, strings.TrimSpace(string(out)))
	}
	_ = exec.Command("systemctl", "enable", "--now", "lsws").Run()
	return nil
}

func ensureLSPHPVersion(phpVer string, logger *slog.Logger) {
	digits := strings.ReplaceAll(strings.TrimSpace(phpVer), ".", "")
	if digits == "" {
		digits = "83"
	}
	bin := fmt.Sprintf("/usr/local/lsws/lsphp%s/bin/lsphp", digits)
	if _, err := os.Stat(bin); err == nil {
		return
	}
	pkg := "lsphp" + digits
	logger.Info("installing LSPHP package", "pkg", pkg)
	_ = exec.Command("sh", "-c", "DEBIAN_FRONTEND=noninteractive apt-get install -y "+pkg).Run()
}

func rebuildOLSHttpdConfig() error {
	raw, err := os.ReadFile(olsHttpdConfPath)
	if err != nil {
		return err
	}
	content := string(raw)

	// Strip previous managed block if present
	if idx := strings.Index(content, olsBlockBegin); idx >= 0 {
		if endIdx := strings.Index(content[idx:], olsBlockEnd); endIdx >= 0 {
			after := idx + endIdx + len(olsBlockEnd)
			content = strings.TrimRight(content[:idx], "\r\n") + "\n" + strings.TrimLeft(content[after:], "\r\n")
		}
	}

	entries, _ := os.ReadDir(olsVhostsDir)
	var metas []olsVhostMeta
	for _, ent := range entries {
		if !ent.IsDir() {
			continue
		}
		metaBytes, err := os.ReadFile(filepath.Join(olsVhostsDir, ent.Name(), "stako.meta.json"))
		if err != nil {
			continue
		}
		var m olsVhostMeta
		if json.Unmarshal(metaBytes, &m) == nil && m.Domain != "" {
			metas = append(metas, m)
		}
	}

	if len(metas) == 0 {
		return os.WriteFile(olsHttpdConfPath, []byte(strings.TrimRight(content, "\r\n")+"\n"), 0o644)
	}

	var sb strings.Builder
	sb.WriteString("\n")
	sb.WriteString(olsBlockBegin + "\n")
	for _, m := range metas {
		sb.WriteString(fmt.Sprintf(`virtualhost %s {
  vhRoot                  $SERVER_ROOT/conf/vhosts/%s
  configFile              $SERVER_ROOT/conf/vhosts/%s/vhconf.conf
  allowSymbolLink         1
  enableScript            1
  restrained              0
}

`, m.Domain, m.Domain, m.Domain))
	}

	sb.WriteString("listener StakoHTTP {\n  address                 *:80\n  secure                  0\n")
	for _, m := range metas {
		domains := append([]string{m.Domain, "www." + m.Domain}, m.Aliases...)
		sb.WriteString(fmt.Sprintf("  map                     %s %s\n", m.Domain, strings.Join(domains, ", ")))
	}
	sb.WriteString("}\n")

	var sslMetas []olsVhostMeta
	for _, m := range metas {
		if m.SSLEnabled {
			sslMetas = append(sslMetas, m)
		}
	}
	if len(sslMetas) > 0 {
		first := sslMetas[0]
		cert := first.SSLCertPath
		key := first.SSLKeyPath
		if cert == "" {
			cert = fmt.Sprintf("/etc/letsencrypt/live/%s/fullchain.pem", first.Domain)
		}
		if key == "" {
			key = fmt.Sprintf("/etc/letsencrypt/live/%s/privkey.pem", first.Domain)
		}
		sb.WriteString(fmt.Sprintf("\nlistener StakoHTTPS {\n  address                 *:443\n  secure                  1\n  keyFile                 %s\n  certFile                %s\n  certChain               1\n", key, cert))
		for _, m := range sslMetas {
			domains := append([]string{m.Domain, "www." + m.Domain}, m.Aliases...)
			sb.WriteString(fmt.Sprintf("  map                     %s %s\n", m.Domain, strings.Join(domains, ", ")))
		}
		sb.WriteString("}\n")
	}
	sb.WriteString(olsBlockEnd + "\n")

	final := strings.TrimRight(content, "\r\n") + "\n" + sb.String()
	return os.WriteFile(olsHttpdConfPath, []byte(final), 0o644)
}

func reloadOLS(logger *slog.Logger) error {
	if out, err := exec.Command(olsBinPath, "-t").CombinedOutput(); err != nil {
		return fmt.Errorf("lshttpd -t failed: %v: %s", err, strings.TrimSpace(string(out)))
	}
	if out, err := exec.Command(olsCtrlPath, "reload").CombinedOutput(); err != nil {
		logger.Warn("lswsctrl reload failed, trying systemctl", "err", err, "out", strings.TrimSpace(string(out)))
		if out2, err2 := exec.Command("systemctl", "reload-or-restart", "lsws").CombinedOutput(); err2 != nil {
			return fmt.Errorf("reload lsws failed: %v: %s", err2, strings.TrimSpace(string(out2)))
		}
	}
	return nil
}

func applyOLSVhost(domain, phpVer, olsConf string, aliases []string, sslEnabled bool, logger *slog.Logger) error {
	if err := ensureOpenLiteSpeedInstalled(logger); err != nil {
		return err
	}
	if phpVer != "" {
		ensureLSPHPVersion(phpVer, logger)
	}
	vhostDir := filepath.Join(olsVhostsDir, domain)
	if err := os.MkdirAll(vhostDir, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(vhostDir, "vhconf.conf"), []byte(olsConf), 0o644); err != nil {
		return err
	}
	meta := olsVhostMeta{
		Domain:     domain,
		Aliases:    aliases,
		SSLEnabled: sslEnabled,
	}
	metaBytes, _ := json.MarshalIndent(meta, "", "  ")
	if err := os.WriteFile(filepath.Join(vhostDir, "stako.meta.json"), metaBytes, 0o644); err != nil {
		return err
	}
	if err := rebuildOLSHttpdConfig(); err != nil {
		return err
	}
	return reloadOLS(logger)
}

func removeOLSVhost(domain string, logger *slog.Logger) {
	if !isOLSInstalled() {
		return
	}
	vhostDir := filepath.Join(olsVhostsDir, domain)
	if _, err := os.Stat(vhostDir); err == nil {
		_ = os.RemoveAll(vhostDir)
		_ = rebuildOLSHttpdConfig()
		_ = reloadOLS(logger)
	}
}
