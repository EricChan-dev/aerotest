package main

import (
	"context"
	"flag"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/EricChan-dev/aerotest/apps/agent/internal/wsbridge"
	"github.com/EricChan-dev/aerotest/apps/agent/pkg/agentcore"
)

// version can be overridden at link time via -ldflags "-X main.version=0.3.0".
var version = agentcore.DefaultVersion

func main() {
	var (
		serverURL = flag.String("server", envOrDefault("AEROTEST_SERVER_URL", "ws://127.0.0.1:8080/api/v1/agent/control"), "AeroTest Server URL or control WebSocket endpoint")
		token     = flag.String("token", os.Getenv("AEROTEST_AGENT_TOKEN"), "Agent authentication bearer token (AEROTEST_AGENT_TOKEN)")
		agentID   = flag.String("id", os.Getenv("AEROTEST_AGENT_ID"), "Unique agent node identifier (default: agent-<hostname>)")
		agentName = flag.String("name", os.Getenv("AEROTEST_AGENT_NAME"), "Human-readable agent display name (default: hostname)")
		adbAddr   = flag.String("adb-addr", os.Getenv("AEROTEST_ADB_SERVER_ADDR"), "ADB Smart Socket server address (default: 127.0.0.1:5037)")
	)
	flag.Parse()

	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))

	bridge, err := wsbridge.NewBridge(wsbridge.Config{
		ServerURL: *serverURL,
		Token:     *token,
	})
	if err != nil {
		logger.Error("failed to initialize WebSocket bridge", "err", err)
		os.Exit(1)
	}

	rt, err := agentcore.NewRuntime(agentcore.Config{
		AgentID:   *agentID,
		AgentName: *agentName,
		ADBAddr:   *adbAddr,
		Version:   version,
		Embedded:  false,
		Bridge:    bridge,
	})
	if err != nil {
		logger.Error("failed to initialize agent runtime", "err", err)
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	info := rt.AgentInfo()
	logger.Info("starting aerotest-agent",
		"id", info.ID,
		"name", info.Name,
		"server", *serverURL,
		"os", info.OS,
		"arch", info.Arch,
		"version", info.Version,
	)

	if err := rt.Run(ctx); err != nil {
		logger.Error("aerotest-agent stopped with error", "err", err)
		os.Exit(1)
	}

	logger.Info("aerotest-agent shut down cleanly")
}

func envOrDefault(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}
