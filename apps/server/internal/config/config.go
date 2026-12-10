package config

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/EricChan-dev/aerotest/apps/server/internal/auth"
)

const (
	DefaultListen   = "127.0.0.1:8080"
	ModeAuto        = "auto"
	DefaultDBFile   = "aerotest.db"
	dockerEnvMarker = "/.dockerenv"
)

// Config holds runtime configuration for aerotest-server parsed from CLI flags and environment variables.
type Config struct {
	Listen         string
	Mode           string
	EmbedAgent     bool
	DataDir        string
	AgentToken     string
	TrustedProxies []string
	ADBAddr        string

	effectiveMode auth.Mode
}

// LoadFromOS parses process CLI flags (`os.Args[1:]`) with environment variable fallbacks (`os.Getenv`).
func LoadFromOS() (Config, error) {
	return Parse(os.Args[1:], os.Getenv)
}

// Parse parses args and env fallbacks into a validated Config.
func Parse(args []string, getenv func(string) string) (Config, error) {
	if getenv == nil {
		getenv = func(string) string { return "" }
	}
	return parseWithDeps(args, getenv, os.UserHomeDir, func(p string) bool {
		_, err := os.Stat(p)
		return err == nil
	})
}

func parseWithDeps(
	args []string,
	getenv func(string) string,
	homeDirFn func() (string, error),
	fileExistsFn func(string) bool,
) (Config, error) {
	defListen := envOrDefault(getenv, "AEROTEST_LISTEN", DefaultListen)
	defMode := strings.ToLower(envOrDefault(getenv, "AEROTEST_MODE", ModeAuto))

	defEmbed := true
	if rawEmbed := strings.TrimSpace(getenv("AEROTEST_EMBED_AGENT")); rawEmbed != "" {
		parsed, err := strconv.ParseBool(rawEmbed)
		if err != nil {
			return Config{}, fmt.Errorf("config: invalid AEROTEST_EMBED_AGENT %q: %w", rawEmbed, err)
		}
		defEmbed = parsed
	}

	homeDir := ""
	if homeDirFn != nil {
		if h, err := homeDirFn(); err == nil {
			homeDir = strings.TrimSpace(h)
		}
	}

	defDataDir := strings.TrimSpace(getenv("AEROTEST_DATA_DIR"))
	if defDataDir == "" {
		if fileExistsFn != nil && fileExistsFn(dockerEnvMarker) {
			defDataDir = "/data"
		} else if homeDir != "" {
			defDataDir = filepath.Join(homeDir, ".aerotest", "data")
		} else {
			defDataDir = filepath.Join(".", ".aerotest", "data")
		}
	}

	defAgentToken := strings.TrimSpace(getenv("AEROTEST_AGENT_TOKEN"))
	defTrustedProxies := strings.TrimSpace(getenv("AEROTEST_TRUSTED_PROXIES"))
	defADBAddr := strings.TrimSpace(getenv("AEROTEST_ADB_SERVER_ADDR"))

	fs := flag.NewFlagSet("aerotest-server", flag.ContinueOnError)
	fs.SetOutput(io.Discard)

	listenFlag := fs.String("listen", defListen, "HTTP/WS listen address (AEROTEST_LISTEN)")
	modeFlag := fs.String("mode", defMode, "Authentication mode: auto | local | server (AEROTEST_MODE)")
	embedFlag := fs.Bool("embed-agent", defEmbed, "Run embedded local Android Agent in-process (AEROTEST_EMBED_AGENT)")
	dataDirFlag := fs.String("data-dir", defDataDir, "Persistent data directory (AEROTEST_DATA_DIR)")
	agentTokenFlag := fs.String("agent-token", defAgentToken, "Shared bearer token for remote Agents (AEROTEST_AGENT_TOKEN)")
	trustedProxiesFlag := fs.String("trusted-proxies", defTrustedProxies, "Comma-separated trusted reverse proxy IPs/CIDRs (AEROTEST_TRUSTED_PROXIES)")
	adbAddrFlag := fs.String("adb-addr", defADBAddr, "ADB Smart Socket server address for embedded Agent (AEROTEST_ADB_SERVER_ADDR)")

	if err := fs.Parse(args); err != nil {
		return Config{}, err
	}

	listen := strings.TrimSpace(*listenFlag)
	if listen == "" {
		return Config{}, errors.New("config: --listen must not be empty")
	}

	rawMode := strings.ToLower(strings.TrimSpace(*modeFlag))
	if rawMode == "" {
		rawMode = ModeAuto
	}
	effMode, err := ResolveAuthMode(listen, rawMode)
	if err != nil {
		return Config{}, err
	}

	dataDir := expandHomePath(strings.TrimSpace(*dataDirFlag), homeDir)
	if dataDir == "" {
		return Config{}, errors.New("config: --data-dir must not be empty")
	}

	return Config{
		Listen:         listen,
		Mode:           rawMode,
		EmbedAgent:     *embedFlag,
		DataDir:        dataDir,
		AgentToken:     strings.TrimSpace(*agentTokenFlag),
		TrustedProxies: splitCSV(*trustedProxiesFlag),
		ADBAddr:        strings.TrimSpace(*adbAddrFlag),
		effectiveMode:  effMode,
	}, nil
}

// EffectiveAuthMode returns the resolved auth.Mode (`local` or `server`).
func (c Config) EffectiveAuthMode() auth.Mode {
	if c.effectiveMode != "" {
		return c.effectiveMode
	}
	m, err := ResolveAuthMode(c.Listen, c.Mode)
	if err != nil {
		return auth.ModeServer
	}
	return m
}

// SQLitePath returns the SQLite database file path inside DataDir.
func (c Config) SQLitePath() string {
	return filepath.Join(c.DataDir, DefaultDBFile)
}

// ResolveAuthMode resolves `auto`/`local`/`server` against listenAddr:
//   - If listenAddr binds a non-loopback interface (e.g. `0.0.0.0:8080`, `:8080`, LAN IP), it ALWAYS switches to `auth.ModeServer`.
//   - On loopback listenAddr (`127.0.0.1`, `localhost`, `::1`), `auto` and `local` resolve to `auth.ModeLocal`, while `server` resolves to `auth.ModeServer`.
func ResolveAuthMode(listenAddr, mode string) (auth.Mode, error) {
	m := strings.ToLower(strings.TrimSpace(mode))
	if m == "" {
		m = ModeAuto
	}
	switch m {
	case ModeAuto, string(auth.ModeLocal):
		if IsLoopbackListenAddr(listenAddr) {
			return auth.ModeLocal, nil
		}
		return auth.ModeServer, nil
	case string(auth.ModeServer):
		return auth.ModeServer, nil
	default:
		return "", fmt.Errorf("config: unsupported --mode %q (expected auto, local, or server)", mode)
	}
}

// IsLoopbackListenAddr reports whether listenAddr binds strictly to loopback (`127.0.0.1`, `::1`, or `localhost`).
func IsLoopbackListenAddr(listenAddr string) bool {
	trimmed := strings.TrimSpace(listenAddr)
	if trimmed == "" {
		return false
	}
	host, _, err := net.SplitHostPort(trimmed)
	if err != nil {
		host = strings.Trim(trimmed, "[]")
	} else {
		host = strings.Trim(host, "[]")
	}
	host = strings.TrimSpace(host)
	if host == "" {
		return false
	}
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func envOrDefault(getenv func(string) string, key, fallback string) string {
	if v := strings.TrimSpace(getenv(key)); v != "" {
		return v
	}
	return fallback
}

func expandHomePath(p, homeDir string) string {
	if p == "~" && homeDir != "" {
		return homeDir
	}
	if strings.HasPrefix(p, "~/") && homeDir != "" {
		return filepath.Join(homeDir, p[2:])
	}
	return p
}

func splitCSV(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, item := range parts {
		trimmed := strings.TrimSpace(item)
		if trimmed != "" {
			out = append(out, trimmed)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}
