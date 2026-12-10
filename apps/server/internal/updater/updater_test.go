package updater

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"testing"

	"github.com/EricChan-dev/aerotest/packages/protocol"
)

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func TestUpdater_CheckProgressVerifyAtomicInstallAndHashMismatchRejection(t *testing.T) {
	ctx := context.Background()
	homeDir := t.TempDir()

	scrcpyPayload := bytes.Repeat([]byte("scrcpy-v2.8-jar-chunk-"), 4096) // ~90 KiB
	webBundlePayload := bytes.Repeat([]byte("aerotest-web-v0.3.0-"), 2048)

	scrcpySHA := sha256Hex(scrcpyPayload)
	webSHA := sha256Hex(webBundlePayload)
	wrongSHA := sha256Hex([]byte("tampered-expected-digest"))

	var feedURL string
	feedSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/manifest.json":
			items := []protocol.UpdateManifestItem{
				{
					Component:    protocol.UpdateComponentScrcpyServer,
					Version:      "v2.8",
					DownloadURL:  feedURL + "/artifacts/scrcpy-server-v2.8.jar",
					SHA256:       scrcpySHA,
					ReleaseNotes: "Android 15 display virtualizer fix",
				},
				{
					Component:   protocol.UpdateComponentWeb,
					Version:     "0.3.0",
					DownloadURL: feedURL + "/artifacts/web-0.3.0.zip",
					SHA256:      webSHA,
				},
				{
					Component:   protocol.UpdateComponentAgent,
					Version:     "0.3.0-corrupt",
					DownloadURL: feedURL + "/artifacts/agent-corrupt.tar.gz",
					SHA256:      wrongSHA,
				},
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"items": items})

		case "/artifacts/scrcpy-server-v2.8.jar":
			w.Header().Set("Content-Length", strconv.Itoa(len(scrcpyPayload)))
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(scrcpyPayload)

		case "/artifacts/web-0.3.0.zip":
			w.Header().Set("Content-Length", strconv.Itoa(len(webBundlePayload)))
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(webBundlePayload)

		case "/artifacts/agent-corrupt.tar.gz":
			bad := []byte("MITM tampered binary payload")
			w.Header().Set("Content-Length", strconv.Itoa(len(bad)))
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(bad)

		default:
			http.NotFound(w, r)
		}
	}))
	defer feedSrv.Close()
	feedURL = feedSrv.URL

	t.Setenv("AEROTEST_UPDATE_FEED_URL", feedURL+"/manifest.json")

	var progMu sync.Mutex
	var observedStates []protocol.UpdateStatus

	mgr := NewManager(Config{
		HomeDir:    homeDir,
		HTTPClient: feedSrv.Client(),
		OnStatusChange: func(st protocol.UpdateStatus) {
			progMu.Lock()
			observedStates = append(observedStates, st)
			progMu.Unlock()
		},
	})

	// 1. Check manifest
	items, st, err := mgr.Check(ctx)
	if err != nil {
		t.Fatalf("Check() error: %v", err)
	}
	if len(items) != 3 || st.State == protocol.UpdateStateFailed {
		t.Fatalf("unexpected Check() items=%d status=%+v", len(items), st)
	}

	// 2. Apply scrcpy-server -> atomically installed to <homeDir>/plugins/scrcpy-server.jar
	applySt, err := mgr.Apply(ctx, ApplyRequest{Component: protocol.UpdateComponentScrcpyServer})
	if err != nil {
		t.Fatalf("Apply(scrcpy-server) error: %v", err)
	}
	if applySt.State != protocol.UpdateStateReady || applySt.ProgressPct != 100 {
		t.Fatalf("unexpected Apply(scrcpy-server) status: %+v", applySt)
	}

	installedJar := filepath.Join(homeDir, "plugins", "scrcpy-server.jar")
	gotJarBytes, err := os.ReadFile(installedJar)
	if err != nil || !bytes.Equal(gotJarBytes, scrcpyPayload) {
		t.Fatalf("installed scrcpy-server.jar mismatch: err=%v len=%d", err, len(gotJarBytes))
	}

	// Verify live progress transitions (downloading -> verifying -> ready)
	progMu.Lock()
	sawDownloading := false
	sawVerifying := false
	for _, s := range observedStates {
		if s.State == protocol.UpdateStateDownloading && s.ProgressPct > 0 {
			sawDownloading = true
		}
		if s.State == protocol.UpdateStateVerifying {
			sawVerifying = true
		}
	}
	progMu.Unlock()
	if !sawDownloading || !sawVerifying {
		t.Fatalf("expected downloading (progressPct>0) and verifying state transitions, got %+v", observedStates)
	}

	// 3. Apply web bundle -> staged into <homeDir>/updates/
	webSt, err := mgr.Apply(ctx, ApplyRequest{Component: protocol.UpdateComponentWeb})
	if err != nil || webSt.State != protocol.UpdateStateReady {
		t.Fatalf("Apply(web) = %+v, err=%v", webSt, err)
	}
	updatesEntries, err := os.ReadDir(filepath.Join(homeDir, "updates"))
	if err != nil || len(updatesEntries) != 1 {
		t.Fatalf("expected 1 staged web update in <homeDir>/updates, got entries=%v err=%v", updatesEntries, err)
	}

	// 4. Apply tampered agent artifact -> SHA-256 mismatch MUST fail immediately and delete temp file!
	_, corruptErr := mgr.Apply(ctx, ApplyRequest{Component: protocol.UpdateComponentAgent})
	if corruptErr == nil {
		t.Fatal("expected SHA-256 mismatch error for corrupt artifact, got nil")
	}
	failedSt := mgr.Status()
	if failedSt.State != protocol.UpdateStateFailed {
		t.Fatalf("expected status 'failed' after hash mismatch, got %+v", failedSt)
	}

	// Confirm zero leftover .tmp files in updates/ or plugins/
	for _, dir := range []string{filepath.Join(homeDir, "plugins"), filepath.Join(homeDir, "updates")} {
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			if filepath.Ext(e.Name()) == ".tmp" || e.Name() == "agent-0.3.0-corrupt.tar.gz" {
				t.Fatalf("unexpected leftover file %s in %s after SHA-256 mismatch!", e.Name(), dir)
			}
		}
	}
}
