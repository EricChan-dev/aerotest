package config

import (
	"path/filepath"
	"reflect"
	"testing"

	"github.com/EricChan-dev/aerotest/apps/server/internal/auth"
)

func TestParse_DefaultsAndLoopbackAutoMode(t *testing.T) {
	cfg, err := parseWithDeps(nil, func(string) string { return "" }, func() (string, error) {
		return "/Users/tester", nil
	}, func(string) bool { return false })
	if err != nil {
		t.Fatalf("parseWithDeps() error: %v", err)
	}

	if cfg.Listen != "127.0.0.1:8080" {
		t.Fatalf("Listen = %q, want 127.0.0.1:8080", cfg.Listen)
	}
	if cfg.Mode != "auto" {
		t.Fatalf("Mode = %q, want auto", cfg.Mode)
	}
	if cfg.EffectiveAuthMode() != auth.ModeLocal {
		t.Fatalf("EffectiveAuthMode() = %q, want %q", cfg.EffectiveAuthMode(), auth.ModeLocal)
	}
	if !cfg.EmbedAgent {
		t.Fatal("EmbedAgent = false, want true by default")
	}
	wantDataDir := filepath.Join("/Users/tester", ".aerotest", "data")
	if cfg.DataDir != wantDataDir {
		t.Fatalf("DataDir = %q, want %q", cfg.DataDir, wantDataDir)
	}
	wantDB := filepath.Join(wantDataDir, "aerotest.db")
	if cfg.SQLitePath() != wantDB {
		t.Fatalf("SQLitePath() = %q, want %q", cfg.SQLitePath(), wantDB)
	}
}

func TestParse_DockerDefaultDataDirAndNonLoopbackAutoServerMode(t *testing.T) {
	env := map[string]string{
		"AEROTEST_LISTEN":          "0.0.0.0:9090",
		"AEROTEST_EMBED_AGENT":     "false",
		"AEROTEST_AGENT_TOKEN":     "agt_team_secret",
		"AEROTEST_TRUSTED_PROXIES": "10.0.0.0/8, 172.16.0.1 , ",
	}
	cfg, err := parseWithDeps(nil, func(k string) string { return env[k] }, func() (string, error) {
		return "/root", nil
	}, func(p string) bool { return p == "/.dockerenv" })
	if err != nil {
		t.Fatalf("parseWithDeps() error: %v", err)
	}

	if cfg.Listen != "0.0.0.0:9090" {
		t.Fatalf("Listen = %q, want 0.0.0.0:9090", cfg.Listen)
	}
	if cfg.EffectiveAuthMode() != auth.ModeServer {
		t.Fatalf("EffectiveAuthMode() on 0.0.0.0 = %q, want %q", cfg.EffectiveAuthMode(), auth.ModeServer)
	}
	if cfg.EmbedAgent {
		t.Fatal("EmbedAgent = true, want false from AEROTEST_EMBED_AGENT")
	}
	if cfg.DataDir != "/data" {
		t.Fatalf("Docker DataDir = %q, want /data", cfg.DataDir)
	}
	if cfg.AgentToken != "agt_team_secret" {
		t.Fatalf("AgentToken = %q, want agt_team_secret", cfg.AgentToken)
	}
	wantProxies := []string{"10.0.0.0/8", "172.16.0.1"}
	if !reflect.DeepEqual(cfg.TrustedProxies, wantProxies) {
		t.Fatalf("TrustedProxies = %v, want %v", cfg.TrustedProxies, wantProxies)
	}
}

func TestParse_CLIFlagsOverrideEnvAndModeResolution(t *testing.T) {
	env := map[string]string{
		"AEROTEST_LISTEN":          "127.0.0.1:8080",
		"AEROTEST_MODE":            "local",
		"AEROTEST_EMBED_AGENT":     "true",
		"AEROTEST_DATA_DIR":        "/env/data",
		"AEROTEST_AGENT_TOKEN":     "env_token",
		"AEROTEST_TRUSTED_PROXIES": "127.0.0.1",
	}
	args := []string{
		"--listen=127.0.0.1:18080",
		"--mode=server",
		"--embed-agent=false",
		"--data-dir=~/custom-data",
		"--agent-token=cli_token",
		"--trusted-proxies=192.168.1.0/24,10.10.0.1",
	}
	cfg, err := parseWithDeps(args, func(k string) string { return env[k] }, func() (string, error) {
		return "/Users/alice", nil
	}, func(string) bool { return false })
	if err != nil {
		t.Fatalf("parseWithDeps() error: %v", err)
	}

	if cfg.Listen != "127.0.0.1:18080" {
		t.Fatalf("Listen = %q, want 127.0.0.1:18080", cfg.Listen)
	}
	if cfg.EffectiveAuthMode() != auth.ModeServer {
		t.Fatalf("EffectiveAuthMode() with --mode=server = %q, want server", cfg.EffectiveAuthMode())
	}
	if cfg.EmbedAgent {
		t.Fatal("EmbedAgent = true, want false")
	}
	if want := filepath.Join("/Users/alice", "custom-data"); cfg.DataDir != want {
		t.Fatalf("DataDir = %q, want %q", cfg.DataDir, want)
	}
	if cfg.AgentToken != "cli_token" {
		t.Fatalf("AgentToken = %q, want cli_token", cfg.AgentToken)
	}
	if want := []string{"192.168.1.0/24", "10.10.0.1"}; !reflect.DeepEqual(cfg.TrustedProxies, want) {
		t.Fatalf("TrustedProxies = %v, want %v", cfg.TrustedProxies, want)
	}

	// Verify loopback detection across IPv4, IPv6, localhost, and wildcard addresses.
	cases := []struct {
		listen   string
		mode     string
		wantMode auth.Mode
	}{
		{"127.0.0.1:8080", "auto", auth.ModeLocal},
		{"localhost:8080", "auto", auth.ModeLocal},
		{"[::1]:8080", "auto", auth.ModeLocal},
		{"127.0.0.1:8080", "server", auth.ModeServer},
		{"0.0.0.0:8080", "auto", auth.ModeServer},
		{"0.0.0.0:8080", "local", auth.ModeServer}, // non-loopback always enforces server mode
		{":8080", "auto", auth.ModeServer},
		{"[::]:8080", "auto", auth.ModeServer},
		{"192.168.1.20:8080", "auto", auth.ModeServer},
	}
	for _, tc := range cases {
		c, err := parseWithDeps([]string{"--listen=" + tc.listen, "--mode=" + tc.mode}, func(string) string { return "" }, func() (string, error) {
			return "/tmp", nil
		}, func(string) bool { return false })
		if err != nil {
			t.Fatalf("parse(%s, %s) unexpected error: %v", tc.listen, tc.mode, err)
		}
		if got := c.EffectiveAuthMode(); got != tc.wantMode {
			t.Fatalf("listen=%q mode=%q -> EffectiveAuthMode()=%q, want %q", tc.listen, tc.mode, got, tc.wantMode)
		}
	}

	// Invalid --mode rejected
	if _, err := parseWithDeps([]string{"--mode=invalid"}, func(string) string { return "" }, osUserHomeDirFallback, func(string) bool { return false }); err == nil {
		t.Fatal("expected error for --mode=invalid, got nil")
	}
}

func osUserHomeDirFallback() (string, error) { return "/tmp", nil }

func TestParse_HAClusterDatabaseRedisJWTFlagsAndURLRedaction(t *testing.T) {
	env := map[string]string{
		"AEROTEST_DATABASE_URL": "postgres://aerotest:pg_env_secret_123@pg.internal:5432/aerotest?sslmode=disable",
		"AEROTEST_REDIS_URL":    "redis://:redis_env_secret_456@redis.internal:6379/0",
		"AEROTEST_JWT_SECRET":   "jwt_shared_cluster_secret",
	}

	cfgFromEnv, err := parseWithDeps(nil, func(k string) string { return env[k] }, osUserHomeDirFallback, func(string) bool { return false })
	if err != nil {
		t.Fatalf("parseWithDeps(env) error: %v", err)
	}
	if cfgFromEnv.DatabaseURL != env["AEROTEST_DATABASE_URL"] {
		t.Fatalf("DatabaseURL = %q, want %q", cfgFromEnv.DatabaseURL, env["AEROTEST_DATABASE_URL"])
	}
	if cfgFromEnv.RedisURL != env["AEROTEST_REDIS_URL"] {
		t.Fatalf("RedisURL = %q, want %q", cfgFromEnv.RedisURL, env["AEROTEST_REDIS_URL"])
	}
	if cfgFromEnv.JWTSecret != "jwt_shared_cluster_secret" {
		t.Fatalf("JWTSecret = %q, want jwt_shared_cluster_secret", cfgFromEnv.JWTSecret)
	}

	redactedPG := cfgFromEnv.RedactedDatabaseURL()
	if redactedPG == "" || containsAny(redactedPG, "pg_env_secret_123") {
		t.Fatalf("RedactedDatabaseURL() leaked secret: %q", redactedPG)
	}
	redactedRedis := cfgFromEnv.RedactedRedisURL()
	if redactedRedis == "" || containsAny(redactedRedis, "redis_env_secret_456") {
		t.Fatalf("RedactedRedisURL() leaked secret: %q", redactedRedis)
	}

	// CLI flags override env
	cfgCLI, err := parseWithDeps([]string{
		"--database-url=postgresql://dbadmin:cli_pg_pass@10.0.0.5:5432/ha_db",
		"--redis-url=rediss://default:cli_redis_pass@10.0.0.6:6380/1",
		"--jwt-secret=cli_jwt_secret",
	}, func(k string) string { return env[k] }, osUserHomeDirFallback, func(string) bool { return false })
	if err != nil {
		t.Fatalf("parseWithDeps(cli) error: %v", err)
	}
	if cfgCLI.JWTSecret != "cli_jwt_secret" {
		t.Fatalf("CLI JWTSecret = %q, want cli_jwt_secret", cfgCLI.JWTSecret)
	}
	if containsAny(cfgCLI.RedactedDatabaseURL(), "cli_pg_pass") || containsAny(cfgCLI.RedactedRedisURL(), "cli_redis_pass") {
		t.Fatalf("CLI redacted URLs leaked secret: db=%q redis=%q", cfgCLI.RedactedDatabaseURL(), cfgCLI.RedactedRedisURL())
	}

	// Malformed '%' escapes in URL passwords and query params must also be scrubbed
	malformedPG := RedactEndpointURL("postgres://u:MySecret%2Pass@127.0.0.1:5432/db?token=MyToken%2X")
	if containsAny(malformedPG, "MySecret", "MyToken") {
		t.Fatalf("RedactEndpointURL(malformed postgres) leaked secret: %q", malformedPG)
	}
	malformedRedis := RedactEndpointURL("redis://:MySecret%2Pass@127.0.0.1:6379/0")
	if containsAny(malformedRedis, "MySecret") {
		t.Fatalf("RedactEndpointURL(malformed redis) leaked secret: %q", malformedRedis)
	}
}

func containsAny(s string, needles ...string) bool {
	for _, n := range needles {
		if len(n) > 0 && len(s) >= len(n) {
			for i := 0; i+len(n) <= len(s); i++ {
				if s[i:i+len(n)] == n {
					return true
				}
			}
		}
	}
	return false
}
