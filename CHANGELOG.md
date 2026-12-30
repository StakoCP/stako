# Changelog

## v0.8.4 (2026-12-31)

### Improvements
- **URL-Safe Database Password Generator & Connection URL Auto-Encoding (`web/src/views/DatabasesView.svelte`, `web/src/views/DockerView.svelte`):**
  - Updated `generatePassword()` in `DatabasesView.svelte` to use a URL-safe and `.env`-safe symbol set (`!*-_.~`), excluding `@`, `#`, `$`, `%`, `^`, and `&` while still guaranteeing upper/lower/digit/symbol complexity.
  - Added `normalizeConnectionURLPassword()` in `DockerView.svelte` so database/cache/broker connection URLs (`postgresql://`, `mysql://`, `redis://`, `mongodb://`, `amqp://`, etc.) automatically URL-encode reserved password characters on save without double-encoding.

## v0.8.3 (2026-12-31)

### Improvements
- **Automatic Docker Bridge `pg_hba.conf` Rule (`cmd/stako-agent/sysconfig_pg.go`, `cmd/stako-agent/main.go`):**
  - Automatically appended `host all all 172.16.0.0/12 scram-sha-256 # stako-docker-bridge` to `pg_hba.conf` (preserving `0640` and `postgres:postgres` ownership) when saving `postgresql.conf` with a non-localhost `listen_addresses` (such as `'*'`).

## v0.8.2 (2026-12-31)

### Fixes
- **System Service Config Path Resolution, Directive & Ownership Preservation (`cmd/stako-agent/sysconfig_pg.go`, `cmd/stako-agent/file_owner_unix.go`, `cmd/stako-agent/main.go`):**
  - Dynamically resolved installed config paths across PostgreSQL (`/etc/postgresql/*/main/postgresql.conf`), MariaDB/MySQL, and PHP-FPM (`/etc/php/*/fpm/php.ini`) when reading and applying system configs.
  - Preserved critical OS/cluster runtime directives (`data_directory`/`hba_file`/`unix_socket_directories` for PostgreSQL, `pid-file`/`socket`/`datadir` for MariaDB/MySQL, `supervised`/`pidfile`/`dir` for Redis, `include-dir` for PowerDNS) when saving presets or custom configs.
  - Preserved original file permissions and UID/GID ownership on write and added automatic rollback if `systemctl restart` / `reload-or-restart` fails.

## v0.8.1 (2026-12-31)

### Fixes
- **Docker Container List Missing Encrypted Env (`internal/store/store_phase3.go`):**
  - Selected `c.env_enc` in `ListContainers` so container `env` variables are properly returned by `GET /api/v1/docker/containers` and pre-populated when opening the Edit Container modal.

## v0.8.0 (2026-12-31)

### Improvements
- **Docker Container Environment Variables Editor (`internal/store/models.go`, `internal/api/handlers_phase3.go`, `web/src/views/DockerView.svelte`):**
  - Decrypted and returned container `env` in `GET /api/v1/docker/containers` (for non-`readonly` roles) and `PATCH /api/v1/docker/containers/{id}`.
  - Added the Environment Variables key/value editor to the Edit Container modal in `DockerView.svelte` so existing env vars can be viewed, added, edited, and removed.

## v0.7.2 (2026-12-28)

### Improvements
- **Backup Archive Filename Includes Owner Username (`cmd/stako-agent/backup_archive.go`, `internal/api/handlers_backup_cloud.go`, `internal/api/handlers_phase4.go`):**
  - Included the sanitized owner `username` in exported Google Drive and Telegram backup filenames (`stako-<username>-<kind>-<id>-<timestamp>.tar.gz`) and passed `username` when manually dispatching cloud backups.

## v0.7.1 (2026-12-28)

### Fixes
- **Google Drive OAuth2 Popup Status Sync (`internal/api/handlers_backup_cloud.go`, `web/src/views/BackupsView.svelte`):**
  - Added `BroadcastChannel('stako-gdrive-oauth')` alongside `window.opener.postMessage` and automatic popup close on success so OAuth2 completion updates the UI even when Google's `Cross-Origin-Opener-Policy` severs `window.opener`.
  - Reloaded Google Drive config automatically when the OAuth popup closes.

## v0.7.0 (2026-12-28)

### Features
- **1-Click Google Drive OAuth2 Connection (`internal/api/handlers_backup_cloud.go`, `internal/api/server.go`, `web/src/views/BackupsView.svelte`):**
  - Added `POST /api/v1/backups/gdrive/oauth/start` and `GET /api/v1/backups/gdrive/oauth/callback` so users can connect Google Drive via a popup OAuth2 login without manually obtaining a `refresh_token`.
  - Displayed the panel's Authorized Redirect URI with a one-click Copy button, live connection status badge, and collapsible manual Refresh Token fallback.

## v0.6.2 (2026-12-28)

### Fixes
- **Cloud Backup Upload Guard (`internal/api/handlers_backup_cloud.go`, `internal/jobs/queue.go`):**
  - Rejected manual Google Drive upload (`POST /api/v1/backups/{id}/gdrive`) with `422` when the backup status is `failed`.
  - Automatically skipped `backup.gdrive` and `backup.telegram` jobs when the initial `backup.run` job failed, preventing misleading `no snapshot found` errors.

## v0.6.1 (2026-12-28)

### Fixes
- **Automatic Scheduled Backups & Google Drive Auto-Upload (`internal/api/backup_scheduler.go`, `internal/api/server.go`, `internal/api/handlers_phase4.go`):**
  - Added `startBackupSchedulerLoop` to evaluate `schedule_cron` every minute, create scheduled `system_config` and per-user `user_data` backups, and automatically enqueue `backup.run`, `backup.telegram`, and `backup.gdrive` jobs.
- **Restic Cache & `$HOME` Environment under Systemd (`cmd/stako-agent/main.go`, `cmd/stako-agent/backup_archive.go`, `deploy/systemd/stako-agent.service`):**
  - Injected fallback `HOME=/root`, `XDG_CACHE_HOME`, and `RESTIC_CACHE_DIR` in `ensureResticRepo` and added `Environment=HOME=/root` + `CacheDirectory=stako` to `stako-agent.service` to fix `neither $XDG_CACHE_HOME nor $HOME are defined` errors.
  - Updated `backup.run` job completion in `internal/jobs/queue.go` and `internal/store/store_phase4.go` to accurately set backup status (`completed` or `failed`) instead of prematurely marking backups as `completed`.

## v0.6.0 (2026-12-28)

### Improvements
- **Extended Session & Re-authentication Durations (`internal/api/server.go`, `internal/api/handlers_auth.go`):**
  - Increased session idle timeout from `30m` to `8h` (`8 * time.Hour`) and absolute session lifetime from `12h` to `7d` (`7 * 24 * time.Hour`) so admins are not unexpectedly logged out while editing configurations.
  - Increased step-up re-authentication window (`SetSessionReauth`) from `5m` to `15m`.

## v0.5.2 (2026-12-27)

### Fixes
- **Firewall Port 25 Egress Block without Postfix (`cmd/stako-agent/main.go`):**
  - Checked `user.Lookup("postfix")` in `CmdFirewallApply` and omitted `skuid != postfix` from `/etc/nftables.d/stako.nft` when Postfix is not installed, preventing `nft` validation failures (`Error: User does not exist`).

## v0.5.1 (2026-12-27)

### Fixes
- **MariaDB / MySQL Config Validation & Service Restart (`internal/api/handlers_sysconfig.go`, `cmd/stako-agent/main.go`):**
  - Replaced `mariadbd --validate-config` with `mariadbd --help --verbose` so MariaDB configuration syntax is validated without locking `/var/lib/mysql/aria_log_control` or `ibdata1` on a running instance.
  - Updated `CmdSysConfigApply` to run `systemctl restart` for `mariadb`, `postgresql`, and `redis-server` (and `reload-or-restart` for other services) so tuning parameters apply reliably.

## v0.5.0 (2026-12-27)

### Features
- **Premade Traffic Configuration Presets (`internal/api/sysconfig_presets.go`, `SystemConfigsView.svelte`):**
  - Added Stako-crafted **Low Traffic**, **Medium Traffic**, and **High Traffic** configuration presets for **Nginx**, **Apache2**, **OpenLiteSpeed**, **PHP-FPM (8.4 & 8.6)**, **Redis**, **MariaDB / MySQL**, and **PostgreSQL**.
  - Selecting a preset in System Configs automatically loads the clean premade configuration into the editor (preserving any `# BEGIN STAKO OLS VHOSTS` block for OpenLiteSpeed) so admins can validate, save, and reload with one click.

## v0.4.3 (2026-12-27)

### Features
- **Multi-PHP 8.6 FPM Support (`handlers_sysservices.go`, `handlers_sysconfig.go`, `cmd/stako-agent/main.go`, `installer/install.sh`):**
  - Added `php8.6-fpm` to System Services (`GET /api/v1/system/php-versions`), Config Editor (`/etc/php/8.6/fpm/php.ini` with `php-fpm8.6 -t`), and automatic common PHP extensions (`cli`, `mysql`, `curl`, `mbstring`, `xml`, `zip`) installation on FPM setup.
  - Added `8.6` to the default `Standard` package, `PackagesView.svelte`, local FPM socket lookup, and `--with-multiphp` / `full` preset in `installer/install.sh`.

## v0.4.2 (2026-12-22)

### Fixes
- **File Manager Download & Upload (>750 KB) (`internal/agentclient/client.go`, `cmd/stako-agent/main.go`, `internal/api/handlers_phase5.go`):**
  - Raised the Unix socket `bufio.Scanner` buffer limit from `1 MiB` to `64 MiB` so files up to `32 MB` (Base64-encoded) download and upload without hitting `token too long` / `404 Not Found` / network errors.
  - Added `Content-Length` header on `serveAgentFile` and distinct `502` / `413` / `404` status responses.
- **phpPgAdmin / phpMyAdmin / Webmail Frame Loading (`internal/api/middleware.go`):**
  - Switched `X-Frame-Options` from `DENY` to `SAMEORIGIN` for `/phppgadmin`, `/phpmyadmin`, and `/webmail` so frameset-based database and webmail UIs load properly while keeping `DENY` on `/api/` and the panel.

## v0.4.1 (2026-12-22)

### Fixes
- **Panel Update Go Environment under Systemd (`installer/install.sh`, `cmd/stako-agent/main.go`):**
  - Exported `HOME`, `GOPATH`, `GOMODCACHE`, and `GOCACHE` before `go build` in `install.sh` and `CmdPanelUpdate` to fix `module cache not found: neither GOMODCACHE nor GOPATH is set` when updating from `stako-agent` under systemd.

## v0.4.0 (2026-12-17)

### Features
- **Global Panel Update & Restart Recovery Banner:**
  - Added reactive `panelStatus` monitor (`web/src/lib/panelStatus.svelte.ts`) hooked into `api.ts` (network errors, `502`/`503`/`504`) and `SecurityView.svelte` (`POST /api/v1/system/update`).
  - Displays a global warning banner in `Layout.svelte` whenever Stako is updating or restarting, polls `/api/v1/health` automatically every 3 seconds, and reloads the page cleanly once the server is back online.
- **Installer Panel Access & Credentials Summary Box:**
  - Updated `installer/install.sh` to capture `bootstrap-admin` output cleanly, detect the VPS public IPv4 (`detect_vps_ip`), and print a clear English summary box at the very end of installation with `https://<VPS_IP>:8083`, `Username`, and `Password`.
- **Telegram Bot API Backup Delivery (`cmd/stako-agent/telegram_backup.go`, `BackupsView.svelte`):**
  - Added Telegram Bot API backup delivery (`bot_token`, `chat_id`, optional `thread_id`, optional AES-256-CBC encryption) with automatic 45 MB multi-part splitting, 1-click "Send to Telegram" per completed backup, connection test (`POST /api/v1/backups/telegram/test`), and auto-send on backup creation.
- **Google Drive API Backup (Default) & Optional Admin Restic + Rclone (`cmd/stako-agent/gdrive_backup.go`, `cmd/stako-agent/rclone_backup.go`, `installer/install.sh`):**
  - Added per-user/reseller/admin Google Drive OAuth2 API backup delivery (`GET/PUT /api/v1/backups/gdrive/config`, `POST /api/v1/backups/gdrive/test`, `POST /api/v1/backups/{id}/gdrive`) with Resumable Upload, optional AES-256-CBC encryption, and auto-upload on backup creation.
  - Added optional Admin-only `rclone` target (`Restic + Rclone`) configurable from the dashboard, with automatic `rclone` detection/installation (`GET /api/v1/backups/rclone/status`, `POST /api/v1/backups/rclone/install`) and `--with-rclone` / interactive prompt in `installer/install.sh`.
- **Standalone OpenLiteSpeed + LSPHP Web Stack (`internal/render/ols.go`, `cmd/stako-agent/ols.go`, `DomainsView.svelte`, `installer/install.sh`):**
  - Added `openlitespeed` standalone domain stack with per-domain `vhconf.conf`, per-user LSPHP (`lsphp83` / `lsphp*`) or reverse proxy handlers, `.htaccess` autoloading, SSL (`vhssl` + `:443` listener), and automatic `openlitespeed` + `lsphp` installation & `httpd_config.conf` management.
  - Registered `lsws` in System Services (`handlers_sysservices.go`) and `/usr/local/lsws/conf/httpd_config.conf` in Config Editor (`handlers_sysconfig.go`), plus `--with-ols` flag in `installer/install.sh`.

### Security
- **Brute-Force Login Protection, Anti-Lockout DoS & Fail2Ban Auto-Ban (`internal/api/ratelimit.go`, `internal/api/handlers_auth.go`, `installer/install.sh`):**
  - Added progressive exponential lockout backoff (`5m → 15m → 1h → 24h`) with `Retry-After` headers on `429 Too Many Requests`.
  - Separated strict per-IP/IP+username rate limiting (`5` failures / `5m`) from higher-threshold distributed username throttling (`20` failures / `5m`) so an attacker from one IP cannot lock out a legitimate admin logging in from another IP.
  - Added `CmdFirewallBan` (`firewall.ban`) auto-triggered on repeated IP lockouts (`lockouts >= 2`) and configured Fail2Ban filter/jail `stako-auth` in `installer/install.sh`.
- **API Service Security Hardening (`internal/api/middleware.go`, `internal/api/ratelimit.go`, `cmd/stako-core/main.go`):**
  - Enforced Emergency Lockdown Mode (`403`) on non-admin API keys and required interactive step-up sessions for `requireReauth` endpoints.
  - Added API key brute-force rate limiting (`20` invalid attempts / `5m` per IP) and per-IP `/api/` flood protection (`300 req/min`) returning `429 Too Many Requests` with `Retry-After`.
  - Added `Cache-Control: no-store` on `/api/` responses, `X-Frame-Options: DENY`, `X-Permitted-Cross-Domain-Policies: none`, panic recovery middleware, and `MaxHeaderBytes: 1 MiB` on the HTTP server.

### Fixes
- **PHP Repository Migration (`installer/install.sh`):**
  - Replaced frozen `ppa:ondrej/php` with the official `https://packages.sury.org/php/` repository (`setup_php_repo`) using `debsuryorg-archive-keyring.deb` and deb822 `/etc/apt/sources.list.d/php.sources` for fresh installs (Ubuntu Jammy, Noble, Resolute).
  - Added automatic migration via `debsuryorg-repository-php` and `add-apt-repository --remove ppa:ondrej/php` when legacy `ondrej/php` sources are detected.

## v0.3.1 (2026-12-17)

### Fixes
- **Ubuntu 24.04 LTS Docker CE Installer & System Services:**
  - Hardened `setup_docker_repo()` and added `install_docker_stack()` in `installer/install.sh` to use `gpg --dearmor --yes`, handle `${UBUNTU_CODENAME:-${VERSION_CODENAME:-noble}}`, clean conflicting `.sources` files, and enable Docker/NodeSource repos even when using `--preset basic --with-docker` / `--with-nodejs`.
  - Added automatic fallback to Ubuntu's `docker.io` + `docker-compose-v2` if `docker-ce` is unreachable or missing from the apt cache during fresh installs or 1-click System Services installs (`cmd/stako-agent/main.go`).

## v0.3.0 (2026-12-04)

### Features
- **VPS Traffic & Bandwidth Analytics (`#/traffic`):**
  - Added `GET /api/v1/monitoring/traffic` and Admin Traffic Analytics view showing live Inbound RX / Outbound TX rates (`/proc/net/dev`), TCP socket states (`/proc/net/tcp`), per-domain HTTP traffic & status code breakdown, Top 10 client IPs, and optional 1-click `vnStat` 14-day / 6-month history charts.
- **Docker Zero-Downtime Blue-Green Rebuild, Live Indicator & Host Services Guide:**
  - Implemented **Blue-Green Zero-Downtime Rebuild** (`cmd/stako-agent/docker_bg.go`, `runBlueGreenRebuildJob`) so running containers with loopback proxy ports build into a `-green` container, pass a 60s TCP readiness check while the live container serves traffic, atomically reload Nginx, and clean up without downtime.
  - Added live rebuilding spinner badges, auto-polling job status every 2.5s, and completion/failure notifications directly on the Docker page (`DockerView.svelte`).
  - Added dedicated **Host Services Guide** tab in Docker explaining `host.docker.internal`, Compose `extra_hosts`, PostgreSQL, MariaDB, Redis, and RabbitMQ setup.
  - Auto-injected `--add-host=host.docker.internal:host-gateway` on managed containers.
- **Domains, PHP Error Log, App Installer & Docs:**
  - Separated per-domain PHP error logging to `/home/<user>/web/<domain>/logs/php-error.log` (with `/home/<user>/logs/php-error.log` fallback in PHP-FPM pools) and added a **PHP Error Log** tab (`GET /api/v1/domains/{id}/logs?type=php`) in `DomainsView.svelte`.
  - Added 4 new 1-click app installers: **Flarum**, **PrestaShop**, **OpenCart**, and **Moodle**.
  - Displayed copyable **Domain ID** with 1-click copy button in Domains table and Edit modal.
  - Added dedicated **Custom Domain & SaaS** tab in Docs (`DocsView.svelte`) and `docs/CUSTOM_DOMAIN_SAAS.md`.
  - Displayed active Stako version badge in the sidebar brand.
- **Bilingual Landing Page (`website/`):**
  - Added an `ID` / `EN` language switcher across all static landing pages (`website/i18n.js`) and added a cropped dashboard preview screenshot (`website/assets/dashboard-preview.jpg`).

### Fixes
- **Docker-to-Host Database, Redis & Mail Connectivity:**
  - Updated `nftables` (`renderNftables` + `fw_docker_db_v2_applied` startup sync) to allow local Docker bridges (`docker0` / `br-*`) to access host ports `587`, `3306`, `5432`, `5672`, and `6379-6499` while keeping them blocked from WAN.
  - Synced PostgreSQL `remote_hosts` to `pg_hba.conf` (auto-expanding `172.17.0.1` to `172.16.0.0/12`), MariaDB `remote_hosts` to `172.17.0.%` / `172.18.0.%`, and changed managed Redis instances to `bind 0.0.0.0 ::`.
- **Domains, GoAccess, Installer & Account UI:**
  - Allowed wildcard domain aliases (`*.domain.com`) in `ValidateDomainAlias`.
  - Stripped GoAccess `stderr` progress output and added `--no-progress` so Domain Analytics JSON renders cleanly (renamed tab to **Analytics**).
  - Fixed `update.sh` `--from-source` support to rebuild both frontend (`web/dist`) and Go binaries, and bypassed raw GitHub CDN cache in `install.sh`.
  - Fixed `TypeError: Cannot read properties of null (reading 'trim')` in `AccountView.svelte` when creating API keys.
- **Docker Rebuild Error Logs:**
  - Captured full `docker build` output and up to 100 lines of `-green` container startup logs into `job.log` on failure, and added a **View Rebuild Log** modal directly on the Docker page (`DockerView.svelte`) separate from live container logs.
- **Interrupted Background Jobs Recovery:**
  - Added `RecoverInterruptedJobs` on `Queue.Start` (`internal/jobs/queue.go`, `internal/store/store.go`) so any `queued`/`running` jobs interrupted by a Stako update or server restart are automatically marked as `failed` instead of staying stuck as `running`.

## v0.2.0 (2026-12-01)

### Features
- **Docker Multi-Container Proxy & Persistent Storage:**
  - Auto-allocate conflict-free loopback host ports (`127.0.0.1:20001+`) so multiple containers using identical internal ports (e.g. `8080`) run concurrently and bind to domains via `POST /api/v1/docker/containers/{id}/proxy` without modifying app ports.
  - Persistent volume bind mounts (`-v host:container`) on create, edit (`PATCH /api/v1/docker/containers/{id}`), and rebuild so uploaded media survives rebuilds and stays accessible in File Manager / FTP / SFTP.
  - Docker storage inspection (`docker system df`), manual prune (`POST /api/v1/docker/prune`), post-build image/cache cleanup (`docker image prune -a -f && docker builder prune -a -f`), container log rotation (`max-size=10m`, `max-file=3`), and daily automated maintenance scheduler (`PUT /api/v1/docker/maintenance`).
  - Local path Docker build support and distinct `rebuild` (hammer) vs `restart` icons.
- **Web Server, SSL, Databases & Mail:**
  - Apache2 vhost template (`vhost_apache.tmpl`), SSL DNS-01 (wildcard) & custom PEM certificate upload (`POST /api/v1/domains/{id}/ssl/custom`), and `Authorization` header forwarding in Nginx proxy blocks.
  - Per-database restore (`POST /api/v1/databases/{id}/restore`) and password rotation (`POST /api/v1/databases/{id}/rotate-password`).
  - Mail aliases, forwarders, catch-all (`POST /api/v1/mail/domains/{id}/aliases`), Postfix mail queue management (`GET /api/v1/mail/queue`), Roundcube `/webmail/` auto-install & Nginx proxy, and IMAP/DKIM info panel.
- **Security, Backups, FTP/SSH & Dashboard UX:**
  - Firewall IPv6 rules (`ip6 saddr`), ICMPv6 NDP, and outbound port 25 block toggle (`GET/PUT /api/v1/firewall/egress25`).
  - Remote backup targets (`S3`, `Cloudflare R2`, `Backblaze B2`, `SFTP`), encrypted credentials & retention prune (`GET/PUT /api/v1/backups/config`, `POST /api/v1/backups/prune`), and real `.tar.gz` archive export.
  - FTP/SFTP account update (`PATCH /api/v1/ftp/{id}`), per-user SSH keys (`GET/POST /api/v1/ssh-keys`), connection info modal, and password generator.
  - Dashboard Public Server IP card with copy button, clarified Reauth modal labels, `/api/v1/docs` Quick Start & per-endpoint cURL examples with dynamic Base URL, and static GitHub Pages landing site.

### Fixes
- **Docker & Firewall:** Preserved Docker `DOCKER` NAT chains during `nftables` applies, added bridge DNS (`docker0`/`br-*` port 53) and `--network=host` for `docker build`, added rootless socket detection with system Docker fallback, and increased `agentclient` deadline to 15m for long-running jobs.
- **FTP/ProFTPD & Permissions:** Synced Linux OS passwords (`chpasswd`) on user create/password change, configured ProFTPD (`PassivePorts 30000 30500`, `MasqueradeAddress`, `proftpd-mod-crypto` TLS, `ListOptions -a`, `Umask 022`, `pam_shells.so` bypass for `nologin`), and enforced `setgid` (`02750`) on domain directories so FTP/SFTP uploads inherit `www-data`.
- **Security Scan & Logs:** Fixed `UpsertSecurityFinding` SQL status updates (`open` -> `resolved`), improved `nftables`/`fail2ban`/`sshd -T` detection, and extracted timestamps for centralized logs.

## v0.1.0 (2026-11-25)

Initial implementation covering **Phase 0 through Phase 6**:
- **Phase 0 (Foundation):** `stako-core`, `stako-agent` (Unix socket + `SO_PEERCRED` + allowlist), `stako` CLI, SQLite WAL state store, Argon2id + TOTP 2FA, RBAC, tamper-evident audit log, job queue, OpenAPI 3.1, Astro + Svelte 5 strict-CSP Web UI.
- **Phase 1 (Core Web):** Nginx/Apache/PHP-FPM vhost & reverse proxy (WebSocket/SSE/gRPC), Let's Encrypt SSL, Node/Go/Python process manager with encrypted env, IPv4/IPv6 manager, hierarchical impersonation.
- **Phase 2 (Data & Access):** MariaDB/PostgreSQL, FTPS/SFTP (plain FTP disabled), nftables firewall & fail2ban unban, security posture & CVE scanner, apt update manager.
- **Phase 3 (Docker & Apps):** Rootless Docker & Compose (SEC-S14 policy enforcement), 10-app catalog installer, Redis & RabbitMQ per-tenant instances.
- **Phase 4 (Mail, Backup, Billing, Lockdown):** Postfix/Dovecot/Rspamd mail domains & DKIM/SPF/DMARC, user & system config backups, anti-SSRF webhooks, official WHMCS module, emergency lockdown mode.
- **Phase 5 (Enhancements):** PowerDNS/Cloudflare DNS zones, cron jobs, path-safe File Manager, monitoring & alerts, audited Web Terminal.
- **Phase 6 (Advanced):** Coraza/ModSecurity WAF, Git Deploy, Multi-Server nodes, HestiaCP/cPanel/VestaCP importer.
