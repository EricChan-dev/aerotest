package deps

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestResolveScrcpyServer_PriorityAndChecksum(t *testing.T) {
	homeDir := t.TempDir()
	t.Setenv("AEROTEST_HOME", homeDir)
	t.Setenv("AEROTEST_SCRCPY_SERVER_PATH", "")

	mgr := NewManager()

	// 1. Default: extract embedded scrcpy-server v2.7 to <homeDir>/cache/scrcpy-server-v2.7.jar
	extractedPath, err := mgr.ResolveScrcpyServer()
	if err != nil {
		t.Fatalf("ResolveScrcpyServer() unexpected error: %v", err)
	}
	wantCachePath := filepath.Join(homeDir, "cache", "scrcpy-server-v2.7.jar")
	if extractedPath != wantCachePath {
		t.Fatalf("extracted path = %q, want %q", extractedPath, wantCachePath)
	}
	data, err := os.ReadFile(extractedPath)
	if err != nil {
		t.Fatalf("read extracted jar: %v", err)
	}
	sum := sha256.Sum256(data)
	if got := hex.EncodeToString(sum[:]); got != EmbeddedScrcpyServerSHA256 {
		t.Fatalf("extracted jar sha256 = %s, want %s", got, EmbeddedScrcpyServerSHA256)
	}

	// 2. Corrupted cache file must be detected via SHA-256 and atomically re-extracted
	if err := os.WriteFile(extractedPath, []byte("corrupted-jar-bytes"), 0o644); err != nil {
		t.Fatalf("corrupt cache jar: %v", err)
	}
	healedPath, err := mgr.ResolveScrcpyServer()
	if err != nil {
		t.Fatalf("ResolveScrcpyServer() self-heal error: %v", err)
	}
	if healedPath != wantCachePath {
		t.Fatalf("healed path = %q, want %q", healedPath, wantCachePath)
	}
	healedData, err := os.ReadFile(healedPath)
	if err != nil {
		t.Fatalf("read healed jar: %v", err)
	}
	healedSum := sha256.Sum256(healedData)
	if got := hex.EncodeToString(healedSum[:]); got != EmbeddedScrcpyServerSHA256 {
		t.Fatalf("healed jar sha256 = %s, want %s", got, EmbeddedScrcpyServerSHA256)
	}

	// 3. <homeDir>/plugins/scrcpy-server.jar overrides embedded cache
	pluginDir := filepath.Join(homeDir, "plugins")
	if err := os.MkdirAll(pluginDir, 0o755); err != nil {
		t.Fatalf("mkdir plugins: %v", err)
	}
	pluginJar := filepath.Join(pluginDir, "scrcpy-server.jar")
	if err := os.WriteFile(pluginJar, []byte("hot-updated-plugin-jar"), 0o644); err != nil {
		t.Fatalf("write plugin jar: %v", err)
	}
	gotPlugin, err := mgr.ResolveScrcpyServer()
	if err != nil {
		t.Fatalf("ResolveScrcpyServer() plugin override error: %v", err)
	}
	if gotPlugin != pluginJar {
		t.Fatalf("plugin override path = %q, want %q", gotPlugin, pluginJar)
	}

	// 4. AEROTEST_SCRCPY_SERVER_PATH env var takes highest priority when file exists
	envJar := filepath.Join(t.TempDir(), "custom-scrcpy.jar")
	if err := os.WriteFile(envJar, []byte("env-custom-jar"), 0o644); err != nil {
		t.Fatalf("write env jar: %v", err)
	}
	t.Setenv("AEROTEST_SCRCPY_SERVER_PATH", envJar)
	gotEnv, err := mgr.ResolveScrcpyServer()
	if err != nil {
		t.Fatalf("ResolveScrcpyServer() env override error: %v", err)
	}
	if gotEnv != envJar {
		t.Fatalf("env override path = %q, want %q", gotEnv, envJar)
	}

	// Non-existent AEROTEST_SCRCPY_SERVER_PATH falls back gracefully to plugin/cache
	t.Setenv("AEROTEST_SCRCPY_SERVER_PATH", filepath.Join(homeDir, "missing.jar"))
	gotFallback, err := mgr.ResolveScrcpyServer()
	if err != nil {
		t.Fatalf("ResolveScrcpyServer() missing env fallback error: %v", err)
	}
	if gotFallback != pluginJar {
		t.Fatalf("fallback path = %q, want %q", gotFallback, pluginJar)
	}
}

func TestResolveScrcpyServer_ConcurrentExtract(t *testing.T) {
	homeDir := t.TempDir()
	mgr := NewManagerWithConfig(Config{HomeDir: homeDir})
	t.Setenv("AEROTEST_SCRCPY_SERVER_PATH", "")

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			p, err := mgr.ResolveScrcpyServer()
			if err != nil {
				t.Errorf("concurrent ResolveScrcpyServer() error: %v", err)
				return
			}
			if p == "" {
				t.Errorf("empty path returned")
			}
		}()
	}
	wg.Wait()
}

func TestResolveADB_PriorityOrder(t *testing.T) {
	homeDir := t.TempDir()
	emptyPathDir := t.TempDir()
	systemPathDir := t.TempDir()

	t.Setenv("AEROTEST_HOME", homeDir)
	t.Setenv("AEROTEST_ADB_PATH", "")
	t.Setenv("PATH", systemPathDir)

	// Create fake system adb in PATH
	sysADB := filepath.Join(systemPathDir, "adb")
	if err := os.WriteFile(sysADB, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatalf("write sys adb: %v", err)
	}

	mgr := NewManagerWithConfig(Config{HomeDir: homeDir, GOOS: "darwin"})

	// Step 3: resolves via exec.LookPath("adb")
	gotSys, err := mgr.ResolveADB(context.Background())
	if err != nil {
		t.Fatalf("ResolveADB() LookPath error: %v", err)
	}
	if gotSys != sysADB {
		t.Fatalf("LookPath adb = %q, want %q", gotSys, sysADB)
	}

	// Step 2: <homeDir>/bin/adb overrides system PATH
	t.Setenv("PATH", emptyPathDir)
	homeBinDir := filepath.Join(homeDir, "bin")
	if err := os.MkdirAll(homeBinDir, 0o755); err != nil {
		t.Fatalf("mkdir home bin: %v", err)
	}
	homeADB := filepath.Join(homeBinDir, "adb")
	if err := os.WriteFile(homeADB, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatalf("write home adb: %v", err)
	}
	gotHome, err := mgr.ResolveADB(context.Background())
	if err != nil {
		t.Fatalf("ResolveADB() home bin error: %v", err)
	}
	if gotHome != homeADB {
		t.Fatalf("home bin adb = %q, want %q", gotHome, homeADB)
	}

	// Step 1: AEROTEST_ADB_PATH overrides <homeDir>/bin/adb
	envADB := filepath.Join(t.TempDir(), "custom-adb")
	if err := os.WriteFile(envADB, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatalf("write env adb: %v", err)
	}
	t.Setenv("AEROTEST_ADB_PATH", envADB)
	gotEnv, err := mgr.ResolveADB(context.Background())
	if err != nil {
		t.Fatalf("ResolveADB() env error: %v", err)
	}
	if gotEnv != envADB {
		t.Fatalf("env adb = %q, want %q", gotEnv, envADB)
	}
}

func buildInMemoryPlatformToolsZip(t *testing.T, entries map[string]string) ([]byte, string) {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range entries {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("zip create %s: %v", name, err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatalf("zip write %s: %v", name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("zip close: %v", err)
	}
	raw := buf.Bytes()
	sum := sha256.Sum256(raw)
	return raw, hex.EncodeToString(sum[:])
}

func TestResolveADB_DownloadZipUnixAndWindows(t *testing.T) {
	darwinZip, darwinSHA := buildInMemoryPlatformToolsZip(t, map[string]string{
		"platform-tools/adb":         "#!/bin/sh\necho fake-darwin-adb\n",
		"platform-tools/fastboot":    "unused-binary",
		"platform-tools/../evil.txt": "zip-slip-attempt",
	})
	winZip, winSHA := buildInMemoryPlatformToolsZip(t, map[string]string{
		"platform-tools/adb.exe":          "MZ-fake-adb-exe",
		"platform-tools/AdbWinApi.dll":    "MZ-fake-win-api-dll",
		"platform-tools/AdbWinUsbApi.dll": "MZ-fake-win-usb-dll",
	})

	var reqCount atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reqCount.Add(1)
		switch r.URL.Path {
		case "/platform-tools-latest-darwin.zip":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(darwinZip)
		case "/platform-tools-latest-windows.zip":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(winZip)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	emptyPath := t.TempDir()
	t.Setenv("PATH", emptyPath)
	t.Setenv("AEROTEST_ADB_PATH", "")
	t.Setenv("AEROTEST_MIRROR_BASE_URL", srv.URL)

	// 1. Test SHA-256 mismatch rejection
	t.Run("sha256_mismatch_rejected", func(t *testing.T) {
		homeDir := t.TempDir()
		t.Setenv("AEROTEST_ADB_SHA256", strings.Repeat("0", 64))
		mgr := NewManagerWithConfig(Config{HomeDir: homeDir, GOOS: "darwin", HTTPClient: srv.Client()})
		if _, err := mgr.ResolveADB(context.Background()); err == nil {
			t.Fatal("expected SHA-256 mismatch error, got nil")
		}
	})

	// 2. Test Darwin download + SHA-256 verification + 0755 permissions + Zip Slip ignored
	t.Run("darwin_download_and_extract", func(t *testing.T) {
		homeDir := t.TempDir()
		t.Setenv("AEROTEST_ADB_SHA256", darwinSHA)
		mgr := NewManagerWithConfig(Config{HomeDir: homeDir, GOOS: "darwin", HTTPClient: srv.Client()})

		adbPath, err := mgr.ResolveADB(context.Background())
		if err != nil {
			t.Fatalf("ResolveADB() download error: %v", err)
		}
		wantPath := filepath.Join(homeDir, "bin", "adb")
		if adbPath != wantPath {
			t.Fatalf("adbPath = %q, want %q", adbPath, wantPath)
		}
		info, err := os.Stat(adbPath)
		if err != nil {
			t.Fatalf("stat extracted adb: %v", err)
		}
		if info.Mode().Perm()&0o111 == 0 {
			t.Fatalf("expected executable permissions 0755, got %v", info.Mode().Perm())
		}
		if _, err := os.Stat(filepath.Join(homeDir, "evil.txt")); !os.IsNotExist(err) {
			t.Fatalf("zip-slip file should not have been extracted")
		}
	})

	// 3. Test Windows download extracts adb.exe + AdbWinApi.dll + AdbWinUsbApi.dll
	t.Run("windows_download_with_dlls", func(t *testing.T) {
		homeDir := t.TempDir()
		t.Setenv("AEROTEST_ADB_SHA256", winSHA)
		mgr := NewManagerWithConfig(Config{HomeDir: homeDir, GOOS: "windows", HTTPClient: srv.Client()})

		adbPath, err := mgr.ResolveADB(context.Background())
		if err != nil {
			t.Fatalf("ResolveADB() windows download error: %v", err)
		}
		wantExe := filepath.Join(homeDir, "bin", "adb.exe")
		if adbPath != wantExe {
			t.Fatalf("windows adbPath = %q, want %q", adbPath, wantExe)
		}
		for _, name := range []string{"adb.exe", "AdbWinApi.dll", "AdbWinUsbApi.dll"} {
			if _, err := os.Stat(filepath.Join(homeDir, "bin", name)); err != nil {
				t.Fatalf("expected %s to be extracted: %v", name, err)
			}
		}
	})

	// 4. Test context timeout aborts hung download
	t.Run("download_timeout", func(t *testing.T) {
		slowSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			<-r.Context().Done()
		}))
		defer slowSrv.Close()

		t.Setenv("AEROTEST_MIRROR_BASE_URL", slowSrv.URL)
		t.Setenv("AEROTEST_ADB_SHA256", "")
		homeDir := t.TempDir()
		mgr := NewManagerWithConfig(Config{
			HomeDir:         homeDir,
			GOOS:            "linux",
			HTTPClient:      slowSrv.Client(),
			DownloadTimeout: 60 * time.Millisecond,
		})

		start := time.Now()
		_, err := mgr.ResolveADB(context.Background())
		if err == nil {
			t.Fatal("expected timeout error from slow mirror, got nil")
		}
		if time.Since(start) > 2*time.Second {
			t.Fatalf("download timeout took too long: %v", time.Since(start))
		}
	})
}
