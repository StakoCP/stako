// SPDX-License-Identifier: MIT
package main

import (
	"os"
	"path/filepath"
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

func TestEnsurePostgresDockerHBA(t *testing.T) {
	dir := t.TempDir()
	pgConf := filepath.Join(dir, "postgresql.conf")
	hbaPath := filepath.Join(dir, "pg_hba.conf")
	if err := os.WriteFile(hbaPath, []byte("local all all peer\n"), 0o640); err != nil {
		t.Fatal(err)
	}

	// localhost should not add Docker bridge entry
	ensurePostgresDockerHBA(pgConf, "listen_addresses = 'localhost'\n")
	b, _ := os.ReadFile(hbaPath)
	if strings.Contains(string(b), "172.16.0.0/12") {
		t.Fatalf("did not expect docker bridge entry for localhost")
	}

	// '*' should add 172.16.0.0/12 once
	ensurePostgresDockerHBA(pgConf, "listen_addresses = '*'\n")
	ensurePostgresDockerHBA(pgConf, "listen_addresses = '*'\n")
	b, _ = os.ReadFile(hbaPath)
	if count := strings.Count(string(b), "172.16.0.0/12"); count != 1 {
		t.Fatalf("expected 1 docker bridge entry, got %d:\n%s", count, string(b))
	}
}
