package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLoadFromConfigFile(t *testing.T) {
	tmpDir := t.TempDir()
	cfgFile := filepath.Join(tmpDir, "config.env")
	content := `APP_PORT=9090
DB_HOST=db.local
DB_PORT=5433
DB_USER=tester
DB_PASSWORD=secret
DB_NAME=wallets_test
DB_SSLMODE=require
DB_MAX_CONNS=40
DB_MIN_CONNS=5
DB_MAX_CONN_LIFETIME=20m
DB_MAX_CONN_IDLE_TIME=2m
DB_QUERY_TIMEOUT=8s
`
	if err := os.WriteFile(cfgFile, []byte(content), 0o600); err != nil {
		t.Fatalf("write temp config: %v", err)
	}

	for _, key := range []string{
		"APP_PORT", "DB_HOST", "DB_PORT", "DB_USER", "DB_PASSWORD",
		"DB_NAME", "DB_SSLMODE", "DB_MAX_CONNS", "DB_MIN_CONNS",
		"DB_MAX_CONN_LIFETIME", "DB_MAX_CONN_IDLE_TIME", "DB_QUERY_TIMEOUT",
	} {
		t.Setenv(key, "")
		_ = os.Unsetenv(key)
	}
	t.Setenv("CONFIG_PATH", cfgFile)

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}

	if cfg.AppPort != "9090" {
		t.Fatalf("expected AppPort 9090, got %s", cfg.AppPort)
	}
	if cfg.DBMaxConns != 40 || cfg.DBMinConns != 5 {
		t.Fatalf("unexpected pool conns: max=%d min=%d", cfg.DBMaxConns, cfg.DBMinConns)
	}
	if cfg.DBQueryTimeout != 8*time.Second {
		t.Fatalf("expected query timeout 8s, got %s", cfg.DBQueryTimeout)
	}

	wantDSN := "postgres://tester:secret@db.local:5433/wallets_test?sslmode=require"
	if got := cfg.DSN(); got != wantDSN {
		t.Fatalf("expected DSN %q, got %q", wantDSN, got)
	}
}

func TestLoadInvalidIntEnv(t *testing.T) {
	t.Setenv("CONFIG_PATH", filepath.Join(t.TempDir(), "missing.env"))
	t.Setenv("DB_MAX_CONNS", "not-a-number")

	if _, err := Load(); err == nil {
		t.Fatal("expected error for invalid DB_MAX_CONNS, got nil")
	}
}
