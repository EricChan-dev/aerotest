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
