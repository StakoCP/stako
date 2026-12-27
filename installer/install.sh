#!/usr/bin/env bash
# SPDX-License-Identifier: MIT
# Stako Smart Installer for Ubuntu 22.04 / 24.04 LTS (7.20, 7.21, 9.3)
# Installs & reconciles all required backend dependencies, verifies versions,
# removes incompatible versions, configures rootless Docker, hardens OS, and
# installs Stako binaries + systemd units.
set -euo pipefail
export DEBIAN_FRONTEND=noninteractive

PRESET="standard"
DRY_RUN=0
UPDATE_ONLY=0
FROM_SOURCE=0
SKIP_UPGRADE=0
STAKO_VERSION="latest"
REPO="StakoCP/stako"
ARCH="$(dpkg --print-architecture 2>/dev/null || uname -m)"
case "$ARCH" in
  x86_64|amd64) ARCH="amd64" ;;
  aarch64|arm64) ARCH="arm64" ;;
esac
FROM_DIR=""
WITH_DNS="no"
WITH_RCLONE="no"
WITH_OLS="no"
EXTRA_PKGS=""
LOG_FILE="/var/log/stako-install.log"

usage() {
  cat <<EOF
Stako Smart Installer (Ubuntu 22.04 / 24.04 LTS)
Usage: $0 [options]
  --preset basic|standard|full   Service profile (default: standard)
  --version TAG                  Stako release tag (default: latest)
  --from-dir PATH                Install Stako binaries from local directory instead of GitHub
  --from-source                  Build frontend and Go binaries from main branch source
  --update                       In-place update of Stako binaries only (preserves DB, keys, and sites)
  --with-dns                     Install PowerDNS server (default: off)
  --with-apache                  Install Apache2 backend
  --with-ols                     Install OpenLiteSpeed standalone web server + LSPHP 8.3 (default: off)
  --with-postgres                Install PostgreSQL + phpPgAdmin
  --with-nodejs                  Install Node.js 22
  --with-docker                  Install Rootless Docker CE + Compose
  --with-redis                   Install Redis Server
  --with-mail                    Install Postfix + Dovecot + Rspamd
  --with-ftp                     Install ProFTPD
  --with-backup                  Install Restic backup tool
  --with-rclone                  Install optional Rclone for Admin Restic+Rclone backups (default: off)
  --with-multiphp                Install PHP 8.3, 8.5 & 8.6 FPM
  --with-rabbitmq                Install RabbitMQ Server
  --with-clamav                  Install ClamAV antivirus
  --skip-upgrade                 Skip 'apt-get upgrade'
  --dry-run                      Print reconciliation plan without making changes
  -h, --help                     Show this help
EOF
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --preset) PRESET="${2:?}"; shift 2 ;;
    --version) STAKO_VERSION="${2:?}"; shift 2 ;;
    --from-dir) FROM_DIR="${2:?}"; shift 2 ;;
    --from-source) FROM_SOURCE=1; shift ;;
    --update) UPDATE_ONLY=1; shift ;;
    --with-dns) WITH_DNS="yes"; shift ;;
    --with-apache) EXTRA_PKGS="$EXTRA_PKGS apache2"; shift ;;
    --with-ols) WITH_OLS="yes"; shift ;;
    --with-postgres) EXTRA_PKGS="$EXTRA_PKGS postgresql"; shift ;;
    --with-nodejs) EXTRA_PKGS="$EXTRA_PKGS nodejs"; shift ;;
    --with-docker) EXTRA_PKGS="$EXTRA_PKGS docker"; shift ;;
    --with-redis) EXTRA_PKGS="$EXTRA_PKGS redis-server"; shift ;;
    --with-mail) EXTRA_PKGS="$EXTRA_PKGS mail"; shift ;;
    --with-ftp) EXTRA_PKGS="$EXTRA_PKGS proftpd-basic"; shift ;;
    --with-backup) EXTRA_PKGS="$EXTRA_PKGS restic"; shift ;;
    --with-rclone) WITH_RCLONE="yes"; shift ;;
    --with-multiphp) EXTRA_PKGS="$EXTRA_PKGS multiphp"; shift ;;
    --with-rabbitmq) EXTRA_PKGS="$EXTRA_PKGS rabbitmq-server"; shift ;;
    --with-clamav) EXTRA_PKGS="$EXTRA_PKGS clamav"; shift ;;
    --skip-upgrade) SKIP_UPGRADE=1; shift ;;
    --dry-run) DRY_RUN=1; shift ;;
    -h|--help) usage; exit 0 ;;
    *) echo "Unknown option: $1" >&2; exit 2 ;;
  esac
done

case "$PRESET" in
  basic|standard|full) ;;
  *) echo "Invalid preset: $PRESET (must be basic, standard, or full)" >&2; exit 2 ;;
esac

if [[ "$UPDATE_ONLY" -eq 0 && "$DRY_RUN" -eq 0 && "$WITH_RCLONE" == "no" && -t 0 ]]; then
  read -r -t 15 -p "Install optional Rclone for Admin Restic+Rclone remote backups? [y/N]: " _ans || true
  if [[ "${_ans:-}" =~ ^[Yy]$ ]]; then
    WITH_RCLONE="yes"
  fi
fi

log() { echo "[$(date -u +%H:%M:%S)] $*"; }

run_cmd() {
  if [[ "$DRY_RUN" -eq 1 ]]; then
    echo "[dry-run] $*"
  else
    "$@"
  fi
}

apt_install_retry() {
  local attempt=1
  local max_attempts=3
  while true; do
    if DEBIAN_FRONTEND=noninteractive apt-get -o Acquire::Retries=5 -o Acquire::http::Timeout=30 install -y --fix-missing "$@"; then
      return 0
    fi
    if [[ "$attempt" -ge "$max_attempts" ]]; then
      log "Error: apt-get install failed for ($*) after $max_attempts attempts"
      return 1
    fi
    log "Transient apt fetch error (attempt $attempt/$max_attempts). Retrying in 5s..."
    sleep 5
    apt-get -o Acquire::Retries=5 update -y || true
    attempt=$((attempt + 1))
  done
}

# Smart package reconciler:
# 1. If not installed -> apt-get install
# 2. If installed but version < min_ver -> purge old/conflicting + install required version
# 3. If installed and version >= min_ver -> keep (idempotent)
ensure_pkg() {
  local pkg="$1"
  local min_ver="${2:-0}"
  local conflicts="${3:-}"

  if [[ "$DRY_RUN" -eq 1 ]]; then
    echo "[dry-run] ensure_pkg $pkg (min_version=$min_ver${conflicts:+, conflicts=$conflicts})"
    return 0
  fi

  local status installed_ver
  status="$(dpkg-query -W -f='${Status}' "$pkg" 2>/dev/null || true)"
  if [[ "$status" == "install ok installed" ]]; then
    installed_ver="$(dpkg-query -W -f='${Version}' "$pkg" 2>/dev/null || echo "0")"
    if [[ "$min_ver" != "0" ]] && dpkg --compare-versions "$installed_ver" lt "$min_ver"; then
      log "Package $pkg version $installed_ver < required $min_ver: removing old version and reinstalling..."
      DEBIAN_FRONTEND=noninteractive apt-get remove --purge -y "$pkg" $conflicts || true
      DEBIAN_FRONTEND=noninteractive apt-get autoremove -y || true
      apt_install_retry "$pkg"
    else
      log "Package $pkg ($installed_ver) already meets >= $min_ver"
    fi
  else
    if [[ -n "$conflicts" ]]; then
      for c in $conflicts; do
        if dpkg-query -W -f='${Status}' "$c" 2>/dev/null | grep -q "install ok installed"; then
          log "Removing conflicting package $c before installing $pkg..."
          DEBIAN_FRONTEND=noninteractive apt-get remove --purge -y "$c" || true
        fi
      done
    fi
    log "Installing $pkg..."
    apt_install_retry "$pkg"
  fi
}

setup_docker_repo() {
  local codename
  . /etc/os-release
  codename="${UBUNTU_CODENAME:-${VERSION_CODENAME:-noble}}"
  install -m 0755 -d /etc/apt/keyrings
  rm -f /etc/apt/sources.list.d/docker.sources
  if curl -fsSL --retry 3 https://download.docker.com/linux/ubuntu/gpg | gpg --dearmor --yes -o /etc/apt/keyrings/docker.gpg; then
    chmod a+r /etc/apt/keyrings/docker.gpg || true
    echo "deb [arch=$ARCH signed-by=/etc/apt/keyrings/docker.gpg] https://download.docker.com/linux/ubuntu $codename stable" > /etc/apt/sources.list.d/docker.list
  else
    log "Warning: failed to download Docker GPG key; will retry or fall back to Ubuntu docker.io if needed."
    rm -f /etc/apt/keyrings/docker.gpg /etc/apt/sources.list.d/docker.list
  fi
}

install_docker_stack() {
  if [[ "$DRY_RUN" -eq 1 ]]; then
    ensure_pkg "docker-ce" "5:24.0" "docker.io containerd runc"
    ensure_pkg "docker-compose-plugin" "2.0"
    return 0
  fi
  if ! apt-cache show docker-ce >/dev/null 2>&1; then
    log "docker-ce not yet in apt cache; refreshing Docker official repository..."
    setup_docker_repo
    apt-get update -y || true
  fi
  if apt-cache show docker-ce >/dev/null 2>&1; then
    ensure_pkg "docker-ce" "5:24.0" "docker.io containerd runc"
    ensure_pkg "docker-compose-plugin" "2.0" || true
  else
    log "docker-ce unavailable from upstream repo; falling back to Ubuntu docker.io..."
    ensure_pkg "docker.io" "20.10"
    if apt-cache show docker-compose-v2 >/dev/null 2>&1; then
      ensure_pkg "docker-compose-v2" "2.0" || true
    elif apt-cache show docker-compose >/dev/null 2>&1; then
      ensure_pkg "docker-compose" "1.29" || true
    fi
  fi
}

setup_php_repo() {
  # Migrate legacy frozen ppa:ondrej/php if present
  if grep -rq "ondrej/php" /etc/apt/sources.list /etc/apt/sources.list.d/ 2>/dev/null; then
    log "Migrating deprecated ppa:ondrej/php to packages.sury.org/php..."
    apt-get update -y >/dev/null 2>&1 || true
    if DEBIAN_FRONTEND=noninteractive apt-get install -y debsuryorg-repository-php >/dev/null 2>&1; then
      add-apt-repository -y --remove ppa:ondrej/php >/dev/null 2>&1 || true
      rm -f /etc/apt/sources.list.d/ondrej-ubuntu-php*.list /etc/apt/sources.list.d/ondrej-ubuntu-php*.sources || true
    fi
  fi

  # Fresh installation via packages.sury.org/php
  if ! grep -rq "packages\.sury\.org/php" /etc/apt/sources.list /etc/apt/sources.list.d/ 2>/dev/null; then
    . /etc/os-release
    local codename="${UBUNTU_CODENAME:-${VERSION_CODENAME:-$(lsb_release -sc)}}"
    local keyring_deb="/tmp/debsuryorg-archive-keyring.deb"
    if curl -fsSLo "$keyring_deb" https://packages.sury.org/debsuryorg-archive-keyring.deb && dpkg -i "$keyring_deb"; then
      rm -f "$keyring_deb"
      cat > /etc/apt/sources.list.d/php.sources <<EOF
Types: deb
URIs: https://packages.sury.org/php/
Suites: ${codename}
Components: main
Signed-By: /usr/share/keyrings/debsuryorg-archive-keyring.gpg
EOF
    else
      rm -f "$keyring_deb"
      curl -fsSL https://packages.sury.org/php/README.txt | bash - || true
    fi
  fi
}

setup_repos() {
  log "Ensuring official upstream repositories (PHP Sury, NodeSource, Docker)..."
  run_cmd apt-get install -y curl ca-certificates gnupg lsb-release software-properties-common

  if [[ "$DRY_RUN" -eq 0 ]]; then
    # PHP repository (packages.sury.org/php)
    setup_php_repo
    # NodeSource 22.x for Standard/Full or --with-nodejs
    if [[ "$PRESET" != "basic" || " $EXTRA_PKGS " == *" nodejs "* ]] && [[ ! -f /etc/apt/sources.list.d/nodesource.list ]]; then
      curl -fsSL https://deb.nodesource.com/setup_22.x | bash - || true
    fi
    # Docker official repo for Standard/Full or --with-docker
    if [[ "$PRESET" != "basic" || " $EXTRA_PKGS " == *" docker "* ]]; then
      if [[ ! -f /etc/apt/sources.list.d/docker.list ]] || [[ ! -s /etc/apt/keyrings/docker.gpg ]]; then
        setup_docker_repo
      fi
    fi
    apt-get update -y
  else
    echo "[dry-run] Configure Sury PHP repo (packages.sury.org/php), NodeSource 22.x, Docker CE repo, and run apt-get update"
  fi
}

install_backend_stack() {
  # --- Core & Basic Preset ---
  ensure_pkg "openssh-server" "1:8.0"
  ensure_pkg "nftables" "1.0"
  ensure_pkg "fail2ban" "0.11"
  ensure_pkg "auditd" "3.0"
  ensure_pkg "unattended-upgrades" "2.0"
  ensure_pkg "nginx" "1.18"
  ensure_pkg "php8.4-fpm" "8.4"
  ensure_pkg "php8.4-cli" "8.4"
  ensure_pkg "php8.4-mysql" "8.4"
  ensure_pkg "php8.4-curl" "8.4"
  ensure_pkg "php8.4-mbstring" "8.4"
  ensure_pkg "php8.4-xml" "8.4"
  ensure_pkg "php8.4-zip" "8.4"
  ensure_pkg "mariadb-server" "1:10.6"
  if [[ "$DRY_RUN" -eq 0 ]]; then
    echo "phpmyadmin phpmyadmin/dbconfig-install boolean false" | debconf-set-selections || true
    echo "phpmyadmin phpmyadmin/reconfigure-webserver multiselect" | debconf-set-selections || true
    apt-get install -y phpmyadmin || true
    apt-get install -y phppgadmin || true
  fi
  ensure_pkg "certbot" "1.21"
  ensure_pkg "python3-certbot-nginx" "1.21"

  if [[ "$PRESET" == "basic" ]]; then
    for ep in $EXTRA_PKGS; do
      case "$ep" in
        apache2) ensure_pkg "apache2" "2.4" ;;
        postgresql) ensure_pkg "postgresql" "14" ;;
        nodejs) ensure_pkg "nodejs" "20.0" ;;
        docker) install_docker_stack ;;
        redis-server) ensure_pkg "redis-server" "5:6.0" ;;
        mail)
          ensure_pkg "postfix" "3.6"; ensure_pkg "dovecot-core" "1:2.3"; ensure_pkg "dovecot-imapd" "1:2.3"; ensure_pkg "rspamd" "3.0"
          if [[ "$DRY_RUN" -eq 0 ]]; then
            echo "roundcube-core roundcube/dbconfig-install boolean true" | debconf-set-selections || true
            echo "roundcube-core roundcube/database-type select sqlite3" | debconf-set-selections || true
            apt-get install -y roundcube roundcube-core roundcube-sqlite3 || true
          fi
          ;;
        proftpd-basic) ensure_pkg "proftpd-basic" "1.3" "vsftpd" ;;
        restic) ensure_pkg "restic" "0.14" ;;
        rclone) ensure_pkg "rclone" "1.50" ;;
        multiphp) ensure_pkg "php8.3-fpm" "8.3"; ensure_pkg "php8.5-fpm" "8.5"; ensure_pkg "php8.6-fpm" "8.6" || true ;;
        rabbitmq-server) ensure_pkg "rabbitmq-server" "3.9" ;;
        clamav) ensure_pkg "clamav" "0.103" ;;
      esac
    done
    if [[ "$WITH_DNS" == "yes" ]]; then
      ensure_pkg "pdns-server" "4.5" "bind9"
      ensure_pkg "pdns-backend-sqlite3" "4.5"
    fi
    if [[ "$WITH_RCLONE" == "yes" ]]; then
      ensure_pkg "rclone" "1.50"
    fi
    if [[ "$WITH_OLS" == "yes" ]]; then
      if [[ "$DRY_RUN" -eq 0 ]]; then
        curl -fsSL https://repo.litespeedtech.com/debian/enable_lst_debian_repo.sh | bash || true
        apt-get update -y || true
      fi
      ensure_pkg "openlitespeed" "1.7"
      ensure_pkg "lsphp83" "8.3"
    fi
    return 0
  fi

  # --- Standard Preset ---
  ensure_pkg "apache2" "2.4"
  ensure_pkg "postgresql" "14"
  ensure_pkg "nodejs" "20.0"
  ensure_pkg "golang-go" "2:1.22"
  ensure_pkg "python3" "3.10"
  ensure_pkg "python3-venv" "3.10"
  ensure_pkg "python3-pip" "22.0"
  install_docker_stack
  ensure_pkg "uidmap" "1:4.8"
  ensure_pkg "dbus-user-session" "1.12"
  ensure_pkg "redis-server" "5:6.0"
  ensure_pkg "postfix" "3.6"
  ensure_pkg "dovecot-core" "1:2.3"
  ensure_pkg "dovecot-imapd" "1:2.3"
  ensure_pkg "rspamd" "3.0"
  if [[ "$DRY_RUN" -eq 0 ]]; then
    echo "roundcube-core roundcube/dbconfig-install boolean true" | debconf-set-selections || true
    echo "roundcube-core roundcube/database-type select sqlite3" | debconf-set-selections || true
    apt-get install -y roundcube roundcube-core roundcube-sqlite3 || true
  fi
  ensure_pkg "proftpd-basic" "1.3" "vsftpd"
  ensure_pkg "restic" "0.14"

  if [[ "$PRESET" == "standard" ]]; then
    if [[ "$WITH_DNS" == "yes" ]]; then
      ensure_pkg "pdns-server" "4.5" "bind9"
      ensure_pkg "pdns-backend-sqlite3" "4.5"
    fi
    if [[ "$WITH_RCLONE" == "yes" ]]; then
      ensure_pkg "rclone" "1.50"
    fi
    if [[ "$WITH_OLS" == "yes" ]]; then
      if [[ "$DRY_RUN" -eq 0 ]]; then
        curl -fsSL https://repo.litespeedtech.com/debian/enable_lst_debian_repo.sh | bash || true
        apt-get update -y || true
      fi
      ensure_pkg "openlitespeed" "1.7"
      ensure_pkg "lsphp83" "8.3"
    fi
    return 0
  fi

  # --- Full Preset ---
  ensure_pkg "php8.3-fpm" "8.3"
  ensure_pkg "php8.5-fpm" "8.5"
  ensure_pkg "php8.6-fpm" "8.6" || true
  ensure_pkg "rabbitmq-server" "3.9"
  ensure_pkg "clamav" "0.103"
  ensure_pkg "clamav-daemon" "0.103"
  ensure_pkg "spamassassin" "3.4"
  ensure_pkg "goaccess" "1.5"
  ensure_pkg "libnginx-mod-http-modsecurity" "1.0"
  if [[ "$WITH_DNS" == "yes" ]]; then
    ensure_pkg "pdns-server" "4.5" "bind9"
    ensure_pkg "pdns-backend-sqlite3" "4.5"
  fi
  if [[ "$WITH_RCLONE" == "yes" ]]; then
    ensure_pkg "rclone" "1.50"
  fi
  if [[ "$WITH_OLS" == "yes" ]]; then
    if [[ "$DRY_RUN" -eq 0 ]]; then
      curl -fsSL https://repo.litespeedtech.com/debian/enable_lst_debian_repo.sh | bash || true
      apt-get update -y || true
    fi
    ensure_pkg "openlitespeed" "1.7"
    ensure_pkg "lsphp83" "8.3"
  fi
}

install_stako_binaries() {
  if [[ -n "$FROM_DIR" ]]; then
    log "Installing Stako binaries from $FROM_DIR..."
    run_cmd install -m 0755 "$FROM_DIR/stako-core-linux-$ARCH" /usr/local/bin/stako-core
    run_cmd install -m 0755 "$FROM_DIR/stako-agent-linux-$ARCH" /usr/local/bin/stako-agent
    run_cmd install -m 0755 "$FROM_DIR/stako-linux-$ARCH" /usr/local/bin/stako
    return 0
  fi

  local base_url="https://github.com/$REPO/releases/latest/download"
  if [[ "$STAKO_VERSION" != "latest" ]]; then
    base_url="https://github.com/$REPO/releases/download/$STAKO_VERSION"
  fi
  log "Downloading verified Stako binaries ($STAKO_VERSION, $ARCH) from $base_url..."
  if [[ "$DRY_RUN" -eq 1 ]]; then
    echo "[dry-run] curl -fsSL $base_url/SHA256SUMS + binaries -> sha256sum -c -> /usr/local/bin/ (fallback: build from source)"
    return 0
  fi

  local tmp
  tmp="$(mktemp -d)"
  trap 'rm -rf "${tmp:-}"' EXIT RETURN

  if [[ "$FROM_SOURCE" -eq 0 && "$STAKO_VERSION" != "main" ]] && curl -fsSL "$base_url/SHA256SUMS" -o "$tmp/SHA256SUMS" 2>/dev/null; then
    local ok=1
    for bin in "stako-core-linux-$ARCH" "stako-agent-linux-$ARCH" "stako-linux-$ARCH"; do
      if ! curl -fsSL "$base_url/$bin" -o "$tmp/$bin"; then
        ok=0
        break
      fi
    done
    if [[ "$ok" -eq 1 ]] && (cd "$tmp" && sha256sum -c SHA256SUMS --ignore-missing); then
      install -m 0755 "$tmp/stako-core-linux-$ARCH" /usr/local/bin/stako-core
      install -m 0755 "$tmp/stako-agent-linux-$ARCH" /usr/local/bin/stako-agent
      install -m 0755 "$tmp/stako-linux-$ARCH" /usr/local/bin/stako
      return 0
    fi
  fi

  log "Building Stako from source (main branch)..."
  apt_install_retry git golang-go
  if ! command -v node >/dev/null 2>&1; then
    curl -fsSL https://deb.nodesource.com/setup_22.x | bash -
    apt_install_retry nodejs
  fi

  git clone --depth 1 "https://github.com/$REPO.git" "$tmp/src"
  (cd "$tmp/src/web" && npm ci && npm run build)
  export HOME="${HOME:-/root}"
  export GOPATH="${GOPATH:-$HOME/go}"
  export GOMODCACHE="${GOMODCACHE:-$GOPATH/pkg/mod}"
  export GOCACHE="${GOCACHE:-$HOME/.cache/go-build}"
  mkdir -p "$GOPATH" "$GOMODCACHE" "$GOCACHE"
  (cd "$tmp/src" && go build -o /usr/local/bin/stako-core ./cmd/stako-core)
  (cd "$tmp/src" && go build -o /usr/local/bin/stako-agent ./cmd/stako-agent)
  (cd "$tmp/src" && go build -o /usr/local/bin/stako ./cmd/stako)
  chmod 0755 /usr/local/bin/stako-core /usr/local/bin/stako-agent /usr/local/bin/stako
}

apply_hardening_and_systemd() {
  log "Creating system user 'stako' and applying OS baseline hardening..."
  if [[ "$DRY_RUN" -eq 1 ]]; then
    echo "[dry-run] useradd stako, write /etc/sysctl.d/99-stako.conf, /etc/ssh/sshd_config.d/99-stako.conf, /etc/stako/install.yml, systemd units"
    return 0
  fi

  id -u stako >/dev/null 2>&1 || useradd --system --home-dir /var/lib/stako --create-home --shell /usr/sbin/nologin stako
  install -d -m 0750 -o stako -g stako /var/lib/stako
  install -d -m 0700 -o stako -g stako /etc/stako/keys
  install -d -m 0750 -o root -g stako /etc/stako
  install -d -m 0755 /var/www/acme /var/backups/stako

  cat >/etc/sysctl.d/99-stako.conf <<'SYSCTL'
net.ipv4.tcp_syncookies = 1
net.ipv4.conf.all.rp_filter = 1
net.ipv4.conf.all.accept_redirects = 0
net.ipv6.conf.all.accept_redirects = 0
kernel.kptr_restrict = 2
kernel.dmesg_restrict = 1
kernel.yama.ptrace_scope = 1
fs.protected_symlinks = 1
fs.protected_hardlinks = 1
kernel.unprivileged_bpf_disabled = 1
SYSCTL
  sysctl --system >/dev/null 2>&1 || true

  install -d -m 0755 /etc/ssh/sshd_config.d
  cat >/etc/ssh/sshd_config.d/99-stako.conf <<'SSH'
PermitRootLogin prohibit-password
MaxAuthTries 4
X11Forwarding no
SSH
  systemctl reload sshd >/dev/null 2>&1 || systemctl reload ssh >/dev/null 2>&1 || true

  cat >/etc/stako/install.yml <<YML
preset: $PRESET
version: $STAKO_VERSION
dns_server: $WITH_DNS
docker_mode: rootless
state_db: sqlite
YML
  chmod 0640 /etc/stako/install.yml

  cat >/etc/systemd/system/stako-agent.service <<'UNIT'
[Unit]
Description=Stako Privileged System Agent
After=network.target

[Service]
Type=simple
ExecStart=/usr/local/bin/stako-agent --sock /run/stako/agent.sock
Restart=on-failure
RestartSec=3
RuntimeDirectory=stako
RuntimeDirectoryMode=0750

[Install]
WantedBy=multi-user.target
UNIT

  cat >/etc/systemd/system/stako-core.service <<'UNIT'
[Unit]
Description=Stako Control Panel Core API & Web UI
After=network.target stako-agent.service
Requires=stako-agent.service

[Service]
Type=simple
User=stako
Group=stako
ExecStart=/usr/local/bin/stako-core serve --listen :8083 --db /var/lib/stako/stako.db --master-key /etc/stako/keys/master.key --agent-sock /run/stako/agent.sock
Restart=on-failure
RestartSec=3
NoNewPrivileges=yes
ProtectSystem=strict
ProtectHome=yes
PrivateTmp=yes
ReadWritePaths=/var/lib/stako /run/stako /etc/stako/keys
CapabilityBoundingSet=
RestrictAddressFamilies=AF_UNIX AF_INET AF_INET6

[Install]
WantedBy=multi-user.target
UNIT

  systemctl daemon-reload
  ADMIN_USER=""
  ADMIN_PASS=""
  if [[ ! -f /var/lib/stako/stako.db ]]; then
    log "Bootstrapping initial admin user..."
    local bootstrap_out
    bootstrap_out="$(stako-core bootstrap-admin --db /var/lib/stako/stako.db 2>&1 || true)"
    ADMIN_USER="$(printf '%s\n' "$bootstrap_out" | sed -n 's/^Admin user created: \([^ ]*\).*/\1/p' | head -n1)"
    ADMIN_PASS="$(printf '%s\n' "$bootstrap_out" | sed -n 's/^Generated password.*: //p' | head -n1)"
    if [[ -z "$ADMIN_USER" ]] && [[ -n "$bootstrap_out" ]]; then
      printf '%s\n' "$bootstrap_out"
    fi
    chown -R stako:stako /var/lib/stako
  fi
  mkdir -p /etc/fail2ban/filter.d /etc/fail2ban/jail.d
  cat > /etc/fail2ban/filter.d/stako-auth.conf <<'F2BFILTER'
[Definition]
failregex = auth\.login_failed.*ip=<HOST>\b
            "msg":"auth\.login_failed".*"ip":"<HOST>"
ignoreregex =
F2BFILTER
  cat > /etc/fail2ban/jail.d/stako-auth.conf <<'F2BJAIL'
[stako-auth]
enabled = true
port = 8083
filter = stako-auth
backend = systemd
journalmatch = _SYSTEMD_UNIT=stako-core.service
maxretry = 10
findtime = 600
bantime = 3600
F2BJAIL
  systemctl enable --now nftables fail2ban auditd nginx stako-agent stako-core
}

detect_vps_ip() {
  local ip=""
  ip="$(curl -4 -fsSL -m 4 https://api.ipify.org 2>/dev/null || true)"
  if [[ -z "$ip" ]]; then
    ip="$(curl -4 -fsSL -m 4 https://ifconfig.me 2>/dev/null || true)"
  fi
  if [[ -z "$ip" ]]; then
    ip="$(hostname -I 2>/dev/null | awk '{print $1}' || true)"
  fi
  if [[ -z "$ip" ]]; then
    ip="127.0.0.1"
  fi
  printf '%s' "$ip"
}

main() {
  if [[ "$DRY_RUN" -eq 0 ]]; then
    if [[ "$(id -u)" -ne 0 ]]; then
      echo "Error: installer must run as root" >&2
      exit 1
    fi
    if [[ -r /etc/os-release ]]; then
      . /etc/os-release
      if [[ "${ID:-}" != "ubuntu" ]] || [[ "${VERSION_ID:-}" != "22.04" && "${VERSION_ID:-}" != "24.04" ]]; then
        echo "Error: only Ubuntu 22.04 and 24.04 LTS are supported (detected ${PRETTY_NAME:-unknown})" >&2
        exit 1
      fi
    fi
    mkdir -p "$(dirname "$LOG_FILE")"
    exec > >(tee -a "$LOG_FILE") 2>&1
  fi

  log "Stako Smart Installer starting (preset=$PRESET, version=$STAKO_VERSION, arch=$ARCH, update_only=$UPDATE_ONLY)"

  if [[ "$UPDATE_ONLY" -eq 1 ]]; then
    log "Running in-place Stako update (preserving /var/lib/stako, /etc/stako, and user data)..."
    if [[ "$DRY_RUN" -eq 0 ]]; then
      local bk_dir="/var/backups/stako/pre-update-$(date -u +%Y%m%d%H%M%S)"
      mkdir -p "$bk_dir"
      cp -a /usr/local/bin/stako* "$bk_dir/" 2>/dev/null || true
      cp -a /var/lib/stako/stako.db "$bk_dir/" 2>/dev/null || true
    fi
    install_stako_binaries
    run_cmd systemctl daemon-reload
    run_cmd systemctl restart stako-agent stako-core
    log "Stako updated in-place successfully!"
    return 0
  fi

  run_cmd apt-get -o Acquire::Retries=5 update -y
  if [[ "$SKIP_UPGRADE" -eq 0 ]]; then
    run_cmd apt-get -o Acquire::Retries=5 upgrade -y
  fi
  setup_repos
  install_backend_stack
  install_stako_binaries
  apply_hardening_and_systemd

  if [[ "$DRY_RUN" -eq 0 ]]; then
    local vps_ip
    vps_ip="$(detect_vps_ip)"
    echo ""
    echo "===================================================================="
    echo "  STAKO CONTROL PANEL — PANEL ACCESS & CREDENTIALS"
    echo "===================================================================="
    echo "  Panel URL  : https://${vps_ip}:8083"
    if [[ -n "${ADMIN_USER:-}" ]]; then
      echo "  Username   : ${ADMIN_USER}"
      echo "  Password   : ${ADMIN_PASS}"
    else
      echo "  Username   : (existing admin account in /var/lib/stako/stako.db)"
    fi
    echo "--------------------------------------------------------------------"
    echo "  Please save the URL & credentials above before closing this terminal."
    echo "  Full install log: ${LOG_FILE}"
    echo "===================================================================="
    echo ""
  else
    log "Dry-run complete. No system changes were made."
  fi
}

main "$@"
