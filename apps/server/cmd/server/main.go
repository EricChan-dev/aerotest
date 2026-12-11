package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"github.com/EricChan-dev/aerotest/apps/agent/pkg/agentcore"
	"github.com/EricChan-dev/aerotest/apps/server/internal/auth"
	"github.com/EricChan-dev/aerotest/apps/server/internal/config"
	"github.com/EricChan-dev/aerotest/apps/server/internal/diag"
	"github.com/EricChan-dev/aerotest/apps/server/internal/httpapi"
	"github.com/EricChan-dev/aerotest/apps/server/internal/hub"
	"github.com/EricChan-dev/aerotest/apps/server/internal/mcp"
	"github.com/EricChan-dev/aerotest/apps/server/internal/relay"
	"github.com/EricChan-dev/aerotest/apps/server/internal/store"
	"github.com/EricChan-dev/aerotest/apps/server/internal/webdist"
)

// version can be overridden at link time via -ldflags "-X main.version=0.3.0".
var version = httpapi.DefaultVersion

func main() {
	if len(os.Args) > 1 && os.Args[1] == "mcp" {
		if err := runMCPStdioProxy(os.Args[2:]); err != nil {
			_, _ = fmt.Fprintf(os.Stderr, "[aerotest-mcp] fatal: %v\n", err)
			os.Exit(1)
		}
		return
	}

	logBuf := diag.NewRingLogBuffer(256 * 1024)
	logger := slog.New(slog.NewTextHandler(io.MultiWriter(os.Stdout, logBuf), &slog.HandlerOptions{Level: slog.LevelInfo}))

	cfg, err := config.LoadFromOS()
	if err != nil {
		logger.Error("failed to parse server configuration", "err", err)
		os.Exit(1)
	}

	if err := runWithLogBuffer(cfg, logger, logBuf); err != nil {
		logger.Error("aerotest-server exited with error", "err", err)
		os.Exit(1)
	}
}

func runMCPStdioProxy(args []string) error {
	cfg, err := mcp.ParseStdioFlags(args, os.Stderr)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return mcp.RunStdioProxy(ctx, cfg, os.Stdin, os.Stdout, os.Stderr)
}

func run(cfg config.Config, logger *slog.Logger) error {
	return runWithLogBuffer(cfg, logger, nil)
}

func runWithLogBuffer(cfg config.Config, logger *slog.Logger, logBuf *diag.RingLogBuffer) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return runWithContextAndLogs(ctx, cfg, logger, logBuf, nil)
}

func runWithContext(ctx context.Context, cfg config.Config, logger *slog.Logger, onListening func(addr string)) error {
	return runWithContextAndLogs(ctx, cfg, logger, nil, onListening)
}

func runWithContextAndLogs(
	ctx context.Context,
	cfg config.Config,
	logger *slog.Logger,
	logBuf *diag.RingLogBuffer,
	onListening func(addr string),
) error {
	runCtx, stop := context.WithCancel(ctx)
	defer stop()

	st, storageDriver, err := store.Open(runCtx, store.OpenConfig{
		DatabaseURL: cfg.DatabaseURL,
		SQLitePath:  cfg.SQLitePath(),
	})
	if err != nil {
		return err
	}
	defer st.Close()

	effMode := cfg.EffectiveAuthMode()
	authProv, err := auth.NewDefaultProvider(runCtx, auth.Config{
		Store:          st,
		Mode:           effMode,
		JWTSecret:      cfg.JWTSecret,
		AgentToken:     cfg.AgentToken,
		TrustedProxies: cfg.TrustedProxies,
	})
	if err != nil {
		return err
	}

	var (
		coord             hub.Coordinator
		redisCoord        *hub.RedisCoordinator
		coordinatorDriver = hub.CoordinatorDriverMemory
	)
	if cfg.RedisURL != "" {
		rc, rcErr := hub.NewRedisCoordinator(runCtx, hub.RedisCoordinatorConfig{
			RedisURL: cfg.RedisURL,
		})
		if rcErr != nil {
			return rcErr
		}
		redisCoord = rc
		coord = rc
		coordinatorDriver = rc.DriverName()
		defer func() { _ = redisCoord.Close() }()
	}

	h, err := hub.NewHub(runCtx, hub.Config{
		Store:       st,
		Coordinator: coord,
	})
	if err != nil {
		return err
	}
	defer func() { _ = h.Close() }()

	relayMgr := relay.NewManager(relay.ManagerConfig{
		OnActivity: h.TouchLease,
		OnViewerChange: func(sessionID string, activeViewers int) {
			h.SetViewerAttached(sessionID, activeViewers > 0)
		},
	})
	defer relayMgr.Close()

	homeDir := os.Getenv("AEROTEST_HOME")
	if homeDir == "" && filepath.Base(cfg.DataDir) == "data" {
		homeDir = filepath.Dir(cfg.DataDir)
	}
	pluginsDir := os.Getenv("AEROTEST_PLUGINS_DIR")
	if pluginsDir == "" {
		if info, statErr := os.Stat("plugins"); statErr == nil && info.IsDir() {
			pluginsDir = "plugins"
		}
	}

	var logProvider func() string
	if logBuf != nil {
		logProvider = logBuf.String
	}

	apiServer, err := httpapi.NewServer(httpapi.Config{
		Version:           version,
		StorageDriver:     storageDriver,
		CoordinatorDriver: coordinatorDriver,
		Auth:              authProv,
		Hub:               h,
		Relay:             relayMgr,
		Store:             st,
		HomeDir:           homeDir,
		PluginsDir:        pluginsDir,
		TrustedProxies:    cfg.TrustedProxies,
		LogProvider:       logProvider,
		Logger:            logger,
	})
	if err != nil {
		return err
	}
	apiServer.SetWebFS(webdist.FS())
	defer apiServer.Close()

	ln, err := net.Listen("tcp", cfg.Listen)
	if err != nil {
		return err
	}

	var (
		bgWG        sync.WaitGroup
		localBridge *relay.LocalMemoryBridge
		embeddedRT  *agentcore.Runtime
	)

	bgWG.Add(1)
	go func() {
		defer bgWG.Done()
		h.RunWatchdog(runCtx, hub.DefaultWatchdogInterval, hub.DefaultWatchdogMaxIdle)
	}()

	if cfg.EmbedAgent {
		localBridge = relay.NewLocalMemoryBridge(h, relayMgr)
		embeddedRT, err = agentcore.NewRuntime(agentcore.Config{
			Embedded: true,
			ADBAddr:  cfg.ADBAddr,
			Version:  version,
			Bridge:   localBridge,
		})
		if err != nil {
			_ = ln.Close()
			return err
		}

		bgWG.Add(1)
		go func() {
			defer bgWG.Done()
			if rtErr := embeddedRT.Run(runCtx); rtErr != nil && !errors.Is(rtErr, context.Canceled) {
				logger.Warn("embedded agent runtime stopped", "err", rtErr)
			}
		}()
	}

	// Note: omit ReadTimeout/WriteTimeout on http.Server so upgraded long-lived WebSocket connections
	// are governed by per-stream Ping keepalives rather than fixed HTTP response deadlines.
	httpSrv := &http.Server{
		Handler:           apiServer,
		ReadHeaderTimeout: 10 * time.Second,
	}

	serveErrCh := make(chan error, 1)
	go func() {
		if sErr := httpSrv.Serve(ln); sErr != nil && !errors.Is(sErr, http.ErrServerClosed) {
			serveErrCh <- sErr
			return
		}
		serveErrCh <- nil
	}()

	logFields := []any{
		"addr", ln.Addr().String(),
		"mode", string(effMode),
		"embedAgent", cfg.EmbedAgent,
		"storageDriver", storageDriver,
		"coordinatorDriver", coordinatorDriver,
		"dataDir", cfg.DataDir,
		"version", version,
	}
	if cfg.DatabaseURL != "" {
		logFields = append(logFields, "database", cfg.RedactedDatabaseURL())
	}
	if cfg.RedisURL != "" {
		logFields = append(logFields, "redis", cfg.RedactedRedisURL())
	}
	if cfg.AgentToken == "" && (!cfg.EmbedAgent || effMode == auth.ModeServer) {
		logFields = append(logFields, "agentToken", authProv.AgentToken())
	}
	logger.Info("aerotest-server listening", logFields...)
	if onListening != nil {
		onListening(ln.Addr().String())
	}

	var runErr error
	select {
	case <-runCtx.Done():
		logger.Info("shutting down aerotest-server...")
	case sErr := <-serveErrCh:
		runErr = sErr
		stop()
	}

	if embeddedRT != nil {
		_ = embeddedRT.Close()
	}
	if localBridge != nil {
		_ = localBridge.Close()
	}
	_ = relayMgr.Close()

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	_ = httpSrv.Shutdown(shutdownCtx)
	cancel()

	_ = apiServer.Close()

	bgWG.Wait()
	_ = h.Close()
	if redisCoord != nil {
		_ = redisCoord.Close()
	}
	logger.Info("aerotest-server shut down cleanly")
	return runErr
}
