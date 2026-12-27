// SPDX-License-Identifier: MIT
package api

import "fmt"

type serviceConfigPreset struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Description string `json:"description"`
	Content     string `json:"content"`
}

func phpPresetContent(ver, memoryLimit, maxExec, postMax, uploadMax, opcacheMem, opcacheMaxFiles string) string {
	return fmt.Sprintf(`; Stako Premade PHP %s Configuration
[PHP]
engine = On
short_open_tag = Off
expose_php = Off
max_execution_time = %s
max_input_time = 60
max_input_vars = 3000
memory_limit = %s
error_reporting = E_ALL & ~E_DEPRECATED & ~E_STRICT
display_errors = Off
log_errors = On
post_max_size = %s
upload_max_filesize = %s
max_file_uploads = 20
allow_url_fopen = On
default_socket_timeout = 60

[Date]
date.timezone = UTC

[Session]
session.gc_maxlifetime = 1440
session.cookie_httponly = 1
session.use_strict_mode = 1

[opcache]
opcache.enable = 1
opcache.memory_consumption = %s
opcache.interned_strings_buffer = 16
opcache.max_accelerated_files = %s
opcache.revalidate_freq = 2
opcache.validate_timestamps = 1
`, ver, maxExec, memoryLimit, postMax, uploadMax, opcacheMem, opcacheMaxFiles)
}

func presetsForService(service string) []serviceConfigPreset {
	switch service {
	case "nginx":
		return []serviceConfigPreset{
			{
				ID:          "low_traffic",
				Label:       "Low Traffic",
				Description: "1-2 vCPU / 1-2 GB RAM (1024 worker connections, lightweight buffers)",
				Content: `# Stako Premade Nginx Configuration — Low Traffic
user www-data;
worker_processes auto;
pid /run/nginx.pid;
error_log /var/log/nginx/error.log warn;
include /etc/nginx/modules-enabled/*.conf;

events {
    worker_connections 1024;
    multi_accept off;
}

http {
    sendfile on;
    tcp_nopush on;
    tcp_nodelay on;
    keepalive_timeout 30;
    keepalive_requests 100;
    types_hash_max_size 2048;
    server_tokens off;
    client_max_body_size 32M;

    include /etc/nginx/mime.types;
    default_type application/octet-stream;

    gzip on;
    gzip_vary on;
    gzip_comp_level 4;
    gzip_types text/plain text/css application/json application/javascript text/xml application/xml image/svg+xml;

    access_log /var/log/nginx/access.log;
    include /etc/nginx/conf.d/*.conf;
    include /etc/nginx/sites-enabled/*;
}
`,
			},
			{
				ID:          "medium_traffic",
				Label:       "Medium Traffic",
				Description: "2-4 vCPU / 4-8 GB RAM (4096 worker connections, balanced keepalive & gzip)",
				Content: `# Stako Premade Nginx Configuration — Medium Traffic
user www-data;
worker_processes auto;
worker_rlimit_nofile 16384;
pid /run/nginx.pid;
error_log /var/log/nginx/error.log warn;
include /etc/nginx/modules-enabled/*.conf;

events {
    worker_connections 4096;
    multi_accept on;
    use epoll;
}

http {
    sendfile on;
    tcp_nopush on;
    tcp_nodelay on;
    keepalive_timeout 65;
    keepalive_requests 1000;
    types_hash_max_size 4096;
    server_tokens off;
    client_max_body_size 64M;

    open_file_cache max=5000 inactive=30s;
    open_file_cache_valid 60s;
    open_file_cache_min_uses 2;
    open_file_cache_errors on;

    include /etc/nginx/mime.types;
    default_type application/octet-stream;

    gzip on;
    gzip_vary on;
    gzip_proxied any;
    gzip_comp_level 5;
    gzip_min_length 256;
    gzip_types text/plain text/css application/json application/javascript text/xml application/xml application/xml+rss image/svg+xml;

    access_log /var/log/nginx/access.log;
    include /etc/nginx/conf.d/*.conf;
    include /etc/nginx/sites-enabled/*;
}
`,
			},
			{
				ID:          "high_traffic",
				Label:       "High Traffic",
				Description: "8+ vCPU / 16+ GB RAM (8192 worker connections, aggressive file cache & keepalive)",
				Content: `# Stako Premade Nginx Configuration — High Traffic
user www-data;
worker_processes auto;
worker_rlimit_nofile 65535;
pid /run/nginx.pid;
error_log /var/log/nginx/error.log error;
include /etc/nginx/modules-enabled/*.conf;

events {
    worker_connections 8192;
    multi_accept on;
    use epoll;
}

http {
    sendfile on;
    tcp_nopush on;
    tcp_nodelay on;
    keepalive_timeout 65;
    keepalive_requests 10000;
    reset_timedout_connection on;
    types_hash_max_size 4096;
    server_tokens off;
    client_max_body_size 128M;
    client_body_buffer_size 128k;

    open_file_cache max=20000 inactive=60s;
    open_file_cache_valid 120s;
    open_file_cache_min_uses 2;
    open_file_cache_errors on;

    include /etc/nginx/mime.types;
    default_type application/octet-stream;

    gzip on;
    gzip_vary on;
    gzip_proxied any;
    gzip_comp_level 6;
    gzip_min_length 256;
    gzip_types text/plain text/css application/json application/javascript text/xml application/xml application/xml+rss image/svg+xml font/woff2;

    access_log /var/log/nginx/access.log buffer=32k flush=5s;
    include /etc/nginx/conf.d/*.conf;
    include /etc/nginx/sites-enabled/*;
}
`,
			},
		}

	case "apache2":
		return []serviceConfigPreset{
			{
				ID:          "low_traffic",
				Label:       "Low Traffic",
				Description: "1-2 vCPU / 1-2 GB RAM (MaxRequestWorkers 75, low RAM footprint)",
				Content: `# Stako Premade Apache2 Configuration — Low Traffic
DefaultRuntimeDir ${APACHE_RUN_DIR}
PidFile ${APACHE_PID_FILE}
Timeout 60
KeepAlive On
MaxKeepAliveRequests 50
KeepAliveTimeout 3

User ${APACHE_RUN_USER}
Group ${APACHE_RUN_GROUP}
HostnameLookups Off
ErrorLog ${APACHE_LOG_DIR}/error.log
LogLevel warn

IncludeOptional mods-enabled/*.load
IncludeOptional mods-enabled/*.conf
Include ports.conf

<IfModule mpm_event_module>
    StartServers            2
    MinSpareThreads         15
    MaxSpareThreads         45
    ThreadLimit             64
    ThreadsPerChild         25
    MaxRequestWorkers       75
    MaxConnectionsPerChild  1000
</IfModule>

<Directory />
    Options FollowSymLinks
    AllowOverride None
    Require all denied
</Directory>

<Directory /home/>
    Options Indexes FollowSymLinks
    AllowOverride All
    Require all granted
</Directory>

AccessFileName .htaccess
ServerTokens Prod
ServerSignature Off

IncludeOptional conf-enabled/*.conf
IncludeOptional sites-enabled/*.conf
`,
			},
			{
				ID:          "medium_traffic",
				Label:       "Medium Traffic",
				Description: "2-4 vCPU / 4-8 GB RAM (MaxRequestWorkers 200, balanced MPM Event)",
				Content: `# Stako Premade Apache2 Configuration — Medium Traffic
DefaultRuntimeDir ${APACHE_RUN_DIR}
PidFile ${APACHE_PID_FILE}
Timeout 120
KeepAlive On
MaxKeepAliveRequests 200
KeepAliveTimeout 5

User ${APACHE_RUN_USER}
Group ${APACHE_RUN_GROUP}
HostnameLookups Off
ErrorLog ${APACHE_LOG_DIR}/error.log
LogLevel warn

IncludeOptional mods-enabled/*.load
IncludeOptional mods-enabled/*.conf
Include ports.conf

<IfModule mpm_event_module>
    StartServers            3
    MinSpareThreads         25
    MaxSpareThreads         100
    ThreadLimit             64
    ThreadsPerChild         25
    MaxRequestWorkers       200
    MaxConnectionsPerChild  5000
</IfModule>

<Directory />
    Options FollowSymLinks
    AllowOverride None
    Require all denied
</Directory>

<Directory /home/>
    Options Indexes FollowSymLinks
    AllowOverride All
    Require all granted
</Directory>

AccessFileName .htaccess
ServerTokens Prod
ServerSignature Off

IncludeOptional conf-enabled/*.conf
IncludeOptional sites-enabled/*.conf
`,
			},
			{
				ID:          "high_traffic",
				Label:       "High Traffic",
				Description: "8+ vCPU / 16+ GB RAM (MaxRequestWorkers 500, high concurrency MPM Event)",
				Content: `# Stako Premade Apache2 Configuration — High Traffic
DefaultRuntimeDir ${APACHE_RUN_DIR}
PidFile ${APACHE_PID_FILE}
Timeout 180
KeepAlive On
MaxKeepAliveRequests 500
KeepAliveTimeout 5

User ${APACHE_RUN_USER}
Group ${APACHE_RUN_GROUP}
HostnameLookups Off
ErrorLog ${APACHE_LOG_DIR}/error.log
LogLevel error

IncludeOptional mods-enabled/*.load
IncludeOptional mods-enabled/*.conf
Include ports.conf

<IfModule mpm_event_module>
    StartServers            6
    MinSpareThreads         50
    MaxSpareThreads         200
    ThreadLimit             128
    ThreadsPerChild         50
    MaxRequestWorkers       500
    MaxConnectionsPerChild  10000
</IfModule>

<Directory />
    Options FollowSymLinks
    AllowOverride None
    Require all denied
</Directory>

<Directory /home/>
    Options Indexes FollowSymLinks
    AllowOverride All
    Require all granted
</Directory>

AccessFileName .htaccess
ServerTokens Prod
ServerSignature Off

IncludeOptional conf-enabled/*.conf
IncludeOptional sites-enabled/*.conf
`,
			},
		}

	case "openlitespeed":
		return []serviceConfigPreset{
			{
				ID:          "low_traffic",
				Label:       "Low Traffic",
				Description: "1-2 vCPU / 1-2 GB RAM (maxConnections 500, conservative cache)",
				Content: `# Stako Premade OpenLiteSpeed Configuration — Low Traffic
serverName                Stako-OLS
user                      nobody
group                     nogroup
priority                  0
autoRestart               1
chrootPath                /
enableChroot              0
inMemBufSize              60M
swappingDir               /tmp/lshttpd/swap
autoFix503                1
gracefulRestartTimeout    300
mime                      conf/mime.properties
showVersionNumber         0
adminEmails               root@localhost

errorlog logs/error.log {
  logLevel                WARN
  rollingSize             10M
  keepDays                14
}

tuning {
  maxConnections          500
  maxSSLConnections       500
  connTimeout             60
  maxKeepAliveReq         200
  keepAliveTimeout        5
  sndBufSize              0
  rcvBufSize              0
  maxReqURLLen            8192
  maxReqHeaderSize        16380
  maxReqBodySize          64M
  maxDynRespHeaderSize    8192
  maxDynRespSize          64M
  enableGzipCompress      1
  enableBrCompress        4
  gzipCompressLevel       4
}
`,
			},
			{
				ID:          "medium_traffic",
				Label:       "Medium Traffic",
				Description: "2-4 vCPU / 4-8 GB RAM (maxConnections 2000, HTTP/3 + Brotli/Gzip)",
				Content: `# Stako Premade OpenLiteSpeed Configuration — Medium Traffic
serverName                Stako-OLS
user                      nobody
group                     nogroup
priority                  0
autoRestart               1
chrootPath                /
enableChroot              0
inMemBufSize              120M
swappingDir               /tmp/lshttpd/swap
autoFix503                1
gracefulRestartTimeout    300
mime                      conf/mime.properties
showVersionNumber         0
adminEmails               root@localhost

errorlog logs/error.log {
  logLevel                WARN
  rollingSize             20M
  keepDays                30
}

tuning {
  maxConnections          2000
  maxSSLConnections       2000
  connTimeout             120
  maxKeepAliveReq         1000
  keepAliveTimeout        10
  sndBufSize              0
  rcvBufSize              0
  maxReqURLLen            8192
  maxReqHeaderSize        32768
  maxReqBodySize          128M
  maxDynRespHeaderSize    16384
  maxDynRespSize          128M
  enableGzipCompress      1
  enableBrCompress        6
  gzipCompressLevel       5
  quicEnable              1
}
`,
			},
			{
				ID:          "high_traffic",
				Label:       "High Traffic",
				Description: "8+ vCPU / 16+ GB RAM (maxConnections 10000, HTTP/3 QUIC, 256MB buffer)",
				Content: `# Stako Premade OpenLiteSpeed Configuration — High Traffic
serverName                Stako-OLS
user                      nobody
group                     nogroup
priority                  0
autoRestart               1
chrootPath                /
enableChroot              0
inMemBufSize              256M
swappingDir               /tmp/lshttpd/swap
autoFix503                1
gracefulRestartTimeout    300
mime                      conf/mime.properties
showVersionNumber         0
adminEmails               root@localhost

errorlog logs/error.log {
  logLevel                ERROR
  rollingSize             50M
  keepDays                30
}

tuning {
  maxConnections          10000
  maxSSLConnections       10000
  connTimeout             180
  maxKeepAliveReq         10000
  keepAliveTimeout        15
  sndBufSize              0
  rcvBufSize              0
  maxReqURLLen            16380
  maxReqHeaderSize        32768
  maxReqBodySize          256M
  maxDynRespHeaderSize    32768
  maxDynRespSize          256M
  enableGzipCompress      1
  enableBrCompress        6
  gzipCompressLevel       6
  quicEnable              1
}
`,
			},
		}

	case "php", "php8.6":
		ver := "8.4"
		if service == "php8.6" {
			ver = "8.6"
		}
		return []serviceConfigPreset{
			{
				ID:          "low_traffic",
				Label:       "Low Traffic",
				Description: "1-2 GB RAM (memory_limit 128M, upload 32M, opcache 64M)",
				Content:     phpPresetContent(ver, "128M", "60", "32M", "32M", "64", "4000"),
			},
			{
				ID:          "medium_traffic",
				Label:       "Medium Traffic",
				Description: "4-8 GB RAM (memory_limit 256M, upload 64M, opcache 128M)",
				Content:     phpPresetContent(ver, "256M", "120", "64M", "64M", "128", "10000"),
			},
			{
				ID:          "high_traffic",
				Label:       "High Traffic",
				Description: "16+ GB RAM (memory_limit 512M, upload 128M, opcache 256M)",
				Content:     phpPresetContent(ver, "512M", "300", "128M", "128M", "256", "32531"),
			},
		}

	case "redis":
		return []serviceConfigPreset{
			{
				ID:          "low_traffic",
				Label:       "Low Traffic",
				Description: "maxmemory 128mb, allkeys-lru, standard RDB snapshots",
				Content: `# Stako Premade Redis Configuration — Low Traffic
bind 127.0.0.1 ::1
port 6379
protected-mode yes
timeout 300
tcp-keepalive 60
databases 16

maxmemory 128mb
maxmemory-policy allkeys-lru
maxclients 512

save 900 1
save 300 10
save 60 10000
appendonly no
loglevel notice
logfile /var/log/redis/redis-server.log
`,
			},
			{
				ID:          "medium_traffic",
				Label:       "Medium Traffic",
				Description: "maxmemory 512mb, allkeys-lru, AOF everysec persistence",
				Content: `# Stako Premade Redis Configuration — Medium Traffic
bind 127.0.0.1 ::1
port 6379
protected-mode yes
timeout 300
tcp-keepalive 60
tcp-backlog 511
databases 16

maxmemory 512mb
maxmemory-policy allkeys-lru
maxclients 2048

save 900 1
save 300 10
appendonly yes
appendfsync everysec
loglevel notice
logfile /var/log/redis/redis-server.log
`,
			},
			{
				ID:          "high_traffic",
				Label:       "High Traffic",
				Description: "maxmemory 2gb, I/O threads 4, high backlog & 10000 clients",
				Content: `# Stako Premade Redis Configuration — High Traffic
bind 127.0.0.1 ::1
port 6379
protected-mode yes
timeout 0
tcp-keepalive 300
tcp-backlog 2048
databases 16

io-threads 4
io-threads-do-reads yes
maxmemory 2gb
maxmemory-policy allkeys-lru
maxclients 10000

save ""
appendonly yes
appendfsync everysec
no-appendfsync-on-rewrite yes
loglevel notice
logfile /var/log/redis/redis-server.log
`,
			},
		}

	case "mysql":
		return []serviceConfigPreset{
			{
				ID:          "low_traffic",
				Label:       "Low Traffic",
				Description: "1-2 GB RAM (max_connections 75, innodb_buffer_pool_size 256M)",
				Content: `# Stako Premade MariaDB / MySQL Configuration — Low Traffic
[mysqld]
user = mysql
bind-address = 127.0.0.1
port = 3306
max_connections = 75
wait_timeout = 180
interactive_timeout = 180
max_allowed_packet = 32M

innodb_buffer_pool_size = 256M
innodb_log_file_size = 64M
innodb_flush_log_at_trx_commit = 1
innodb_flush_method = O_DIRECT

tmp_table_size = 32M
max_heap_table_size = 32M
table_open_cache = 400
thread_cache_size = 16
slow_query_log = 1
long_query_time = 2
`,
			},
			{
				ID:          "medium_traffic",
				Label:       "Medium Traffic",
				Description: "4-8 GB RAM (max_connections 200, innodb_buffer_pool_size 1G)",
				Content: `# Stako Premade MariaDB / MySQL Configuration — Medium Traffic
[mysqld]
user = mysql
bind-address = 127.0.0.1
port = 3306
max_connections = 200
wait_timeout = 300
interactive_timeout = 300
max_allowed_packet = 64M

innodb_buffer_pool_size = 1G
innodb_buffer_pool_instances = 2
innodb_log_file_size = 256M
innodb_flush_log_at_trx_commit = 2
innodb_flush_method = O_DIRECT

tmp_table_size = 64M
max_heap_table_size = 64M
table_open_cache = 2000
thread_cache_size = 64
slow_query_log = 1
long_query_time = 2
`,
			},
			{
				ID:          "high_traffic",
				Label:       "High Traffic",
				Description: "16+ GB RAM (max_connections 500, innodb_buffer_pool_size 4G)",
				Content: `# Stako Premade MariaDB / MySQL Configuration — High Traffic
[mysqld]
user = mysql
bind-address = 127.0.0.1
port = 3306
max_connections = 500
wait_timeout = 300
interactive_timeout = 300
max_allowed_packet = 128M

innodb_buffer_pool_size = 4G
innodb_buffer_pool_instances = 4
innodb_log_file_size = 512M
innodb_flush_log_at_trx_commit = 2
innodb_flush_method = O_DIRECT
innodb_io_capacity = 2000

tmp_table_size = 128M
max_heap_table_size = 128M
table_open_cache = 4000
thread_cache_size = 128
slow_query_log = 1
long_query_time = 1
`,
			},
		}

	case "postgresql":
		return []serviceConfigPreset{
			{
				ID:          "low_traffic",
				Label:       "Low Traffic",
				Description: "1-2 GB RAM (max_connections 50, shared_buffers 128MB, work_mem 4MB)",
				Content: `# Stako Premade PostgreSQL Configuration — Low Traffic
listen_addresses = 'localhost'
port = 5432
max_connections = 50

shared_buffers = 128MB
effective_cache_size = 512MB
maintenance_work_mem = 32MB
work_mem = 4MB
wal_buffers = 4MB
min_wal_size = 80MB
max_wal_size = 512MB
checkpoint_completion_target = 0.9
random_page_cost = 1.1
`,
			},
			{
				ID:          "medium_traffic",
				Label:       "Medium Traffic",
				Description: "4-8 GB RAM (max_connections 150, shared_buffers 1GB, work_mem 8MB)",
				Content: `# Stako Premade PostgreSQL Configuration — Medium Traffic
listen_addresses = 'localhost'
port = 5432
max_connections = 150

shared_buffers = 1GB
effective_cache_size = 3GB
maintenance_work_mem = 128MB
work_mem = 8MB
wal_buffers = 16MB
min_wal_size = 256MB
max_wal_size = 2GB
checkpoint_completion_target = 0.9
random_page_cost = 1.1
effective_io_concurrency = 200
`,
			},
			{
				ID:          "high_traffic",
				Label:       "High Traffic",
				Description: "16+ GB RAM (max_connections 300, shared_buffers 4GB, work_mem 16MB)",
				Content: `# Stako Premade PostgreSQL Configuration — High Traffic
listen_addresses = 'localhost'
port = 5432
max_connections = 300

shared_buffers = 4GB
effective_cache_size = 12GB
maintenance_work_mem = 512MB
work_mem = 16MB
wal_buffers = 32MB
min_wal_size = 1GB
max_wal_size = 4GB
checkpoint_completion_target = 0.9
random_page_cost = 1.1
effective_io_concurrency = 200
max_worker_processes = 8
max_parallel_workers_per_gather = 4
max_parallel_workers = 8
`,
			},
		}
	}
	return nil
}
