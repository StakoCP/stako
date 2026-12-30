// SPDX-License-Identifier: MIT
package main

import (
	"strings"
	"testing"
)

func TestEnsurePostgresClusterDirectives_PreservesFromExisting(t *testing.T) {
	existing := `
data_directory = '/var/lib/postgresql/16/main'
hba_file = '/etc/postgresql/16/main/pg_hba.conf'
ident_file = '/etc/postgresql/16/main/pg_ident.conf'
external_pid_file = '/var/run/postgresql/16-main.pid'
unix_socket_directories = '/var/run/postgresql'
include_dir = 'conf.d'
listen_addresses = 'localhost'
`
	preset := `# Stako Premade PostgreSQL Configuration — Medium Traffic
listen_addresses = '*'
port = 5432
max_connections = 150
shared_buffers = 1GB
`
	out := ensurePostgresClusterDirectives("/etc/postgresql/16/main/postgresql.conf", preset, existing)
	for _, want := range []string{
		"data_directory = '/var/lib/postgresql/16/main'",
		"hba_file = '/etc/postgresql/16/main/pg_hba.conf'",
		"ident_file = '/etc/postgresql/16/main/pg_ident.conf'",
		"external_pid_file = '/var/run/postgresql/16-main.pid'",
		"unix_socket_directories = '/var/run/postgresql'",
		"include_dir = 'conf.d'",
		"listen_addresses = '*'",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("expected %q in output:\n%s", want, out)
		}
	}
}

func TestEnsurePostgresClusterDirectives_FallbackDefaultsByPathVersion(t *testing.T) {
	preset := "listen_addresses = '*'\nmax_connections = 150\n"
	out := ensurePostgresClusterDirectives("/etc/postgresql/15/main/postgresql.conf", preset, "")
	for _, want := range []string{
		"data_directory = '/var/lib/postgresql/15/main'",
		"hba_file = '/etc/postgresql/15/main/pg_hba.conf'",
		"unix_socket_directories = '/var/run/postgresql'",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("expected %q in output:\n%s", want, out)
		}
	}
}

func TestEnsureServiceClusterDirectives_RedisAndMySQL(t *testing.T) {
	redisOut := ensureServiceClusterDirectives("redis", "/etc/redis/redis.conf", "bind 127.0.0.1\nport 6379\n", "")
	for _, want := range []string{"supervised systemd", "pidfile /run/redis/redis-server.pid", "dir /var/lib/redis"} {
		if !strings.Contains(redisOut, want) {
			t.Errorf("expected %q in redis output:\n%s", want, redisOut)
		}
	}

	existingMySQL := "[mysqld]\npid-file = /run/mysqld/mysqld.pid\nsocket = /run/mysqld/mysqld.sock\ndatadir = /var/lib/mysql\n"
	mysqlPreset := "[mysqld]\nuser = mysql\nbind-address = 0.0.0.0\n"
	mysqlOut := ensureServiceClusterDirectives("mysql", "/etc/mysql/mariadb.conf.d/50-server.cnf", mysqlPreset, existingMySQL)
	for _, want := range []string{"pid-file = /run/mysqld/mysqld.pid", "socket = /run/mysqld/mysqld.sock", "datadir = /var/lib/mysql"} {
		if !strings.Contains(mysqlOut, want) {
			t.Errorf("expected %q in mysql output:\n%s", want, mysqlOut)
		}
	}
}
