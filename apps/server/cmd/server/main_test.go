package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/EricChan-dev/aerotest/apps/server/internal/config"
	"github.com/alicebob/miniredis/v2"
)

func TestRunWithContext_LifecycleAndGracefulShutdown(t *testing.T) {
	cfg, err := config.Parse([]string{
		"--listen=127.0.0.1:0",
		"--mode=auto",
		"--embed-agent=false",
		"--data-dir=" + t.TempDir(),
	}, func(string) string { return "" })
	if err != nil {
		t.Fatalf("config.Parse() error: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	addrCh := make(chan string, 1)
	doneCh := make(chan error, 1)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	go func() {
		doneCh <- runWithContext(ctx, cfg, logger, func(addr string) {
			addrCh <- addr
		})
	}()

	var addr string
	select {
	case addr = <-addrCh:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for server to listen")
	}

	resp, err := http.Get("http://" + addr + "/api/v1/health")
	if err != nil {
		t.Fatalf("GET /api/v1/health error: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("health status = %d, want 200", resp.StatusCode)
	}
	var health struct {
		OK                bool   `json:"ok"`
		Mode              string `json:"mode"`
		StorageDriver     string `json:"storageDriver"`
		CoordinatorDriver string `json:"coordinatorDriver"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&health); err != nil || !health.OK || health.Mode != "local" || health.StorageDriver != "sqlite" || health.CoordinatorDriver != "memory" {
		t.Fatalf("unexpected health payload: %+v err=%v", health, err)
	}

	rootResp, err := http.Get("http://" + addr + "/")
	if err != nil {
		t.Fatalf("GET / error: %v", err)
	}
	defer rootResp.Body.Close()
	if rootResp.StatusCode != http.StatusOK {
		t.Fatalf("GET / status = %d, want 200", rootResp.StatusCode)
	}
	rootHTML, _ := io.ReadAll(rootResp.Body)
	if len(rootHTML) == 0 {
		t.Fatal("expected non-empty embedded HTML from GET /")
	}

	cancel()
	select {
	case err := <-doneCh:
		if err != nil {
			t.Fatalf("runWithContext() returned error on graceful shutdown: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("server did not shut down within 3s")
	}
}

func TestRunWithContext_RedisCoordinatorHealthAndCredentialRedaction(t *testing.T) {
	mr := miniredis.RunT(t)
	const redisPass = "RedisClusterPass_2026"
	mr.RequireAuth(redisPass)

	cfg, err := config.Parse([]string{
		"--listen=127.0.0.1:0",
		"--mode=server",
		"--embed-agent=false",
		"--data-dir=" + t.TempDir(),
		"--redis-url=redis://:" + redisPass + "@" + mr.Addr() + "/0",
		"--jwt-secret=ha_shared_jwt_secret",
		"--agent-token=agt_ha_shared_token",
	}, func(string) string { return "" })
	if err != nil {
		t.Fatalf("config.Parse() error: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var logOutput bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logOutput, nil))
	addrCh := make(chan string, 1)
	doneCh := make(chan error, 1)

	go func() {
		doneCh <- runWithContext(ctx, cfg, logger, func(addr string) {
			addrCh <- addr
		})
	}()

	var addr string
	select {
	case addr = <-addrCh:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for HA server to listen")
	}

	resp, err := http.Get("http://" + addr + "/api/v1/health")
	if err != nil {
		t.Fatalf("GET /api/v1/health error: %v", err)
	}
	defer resp.Body.Close()

	var health struct {
		OK                bool   `json:"ok"`
		Mode              string `json:"mode"`
		StorageDriver     string `json:"storageDriver"`
		CoordinatorDriver string `json:"coordinatorDriver"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&health); err != nil {
		t.Fatalf("decode health: %v", err)
	}
	if !health.OK || health.Mode != "server" || health.StorageDriver != "sqlite" || health.CoordinatorDriver != "redis" {
		t.Fatalf("unexpected HA health payload: %+v", health)
	}

	cancel()
	select {
	case err := <-doneCh:
		if err != nil {
			t.Fatalf("runWithContext() returned error on HA graceful shutdown: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("HA server did not shut down within 3s")
	}

	if strings.Contains(logOutput.String(), redisPass) {
		t.Fatalf("SECURITY LEAK: Redis password leaked in startup logs:\n%s", logOutput.String())
	}
}
