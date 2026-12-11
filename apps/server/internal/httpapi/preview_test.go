package httpapi_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/EricChan-dev/aerotest/apps/server/internal/auth"
	"github.com/EricChan-dev/aerotest/apps/server/internal/httpapi"
	"github.com/EricChan-dev/aerotest/apps/server/internal/hub"
	"github.com/EricChan-dev/aerotest/apps/server/internal/relay"
	"github.com/EricChan-dev/aerotest/apps/server/internal/store"
	"github.com/EricChan-dev/aerotest/packages/protocol"
)

func buildTestPNG(t *testing.T, w, h int, fill color.RGBA) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, fill)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png.Encode: %v", err)
	}
	return buf.Bytes()
}

func buildTestJPEG(t *testing.T, w, h int, fill color.RGBA) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, fill)
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 78}); err != nil {
		t.Fatalf("jpeg.Encode: %v", err)
	}
	return buf.Bytes()
}

// buildPNGBombHeader synthesizes a tiny (~60-byte) valid PNG header declaring huge dimensions (e.g. 30000x30000)
// to verify image.DecodeConfig rejects decompression bombs BEFORE image.Decode allocates gigabytes of RGBA RAM.
func buildPNGBombHeader(w, h uint32) []byte {
	var buf bytes.Buffer
	buf.Write([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'})

	writeChunk := func(chunkType string, data []byte) {
		var lenBuf [4]byte
		binary.BigEndian.PutUint32(lenBuf[:], uint32(len(data)))
		buf.Write(lenBuf[:])
		buf.WriteString(chunkType)
		buf.Write(data)
		crc := crc32.NewIEEE()
		_, _ = crc.Write([]byte(chunkType))
		_, _ = crc.Write(data)
		var crcBuf [4]byte
		binary.BigEndian.PutUint32(crcBuf[:], crc.Sum32())
		buf.Write(crcBuf[:])
	}

	var ihdr [13]byte
	binary.BigEndian.PutUint32(ihdr[0:4], w)
	binary.BigEndian.PutUint32(ihdr[4:8], h)
	ihdr[8] = 8 // bit depth
	ihdr[9] = 6 // RGBA
	writeChunk("IHDR", ihdr[:])
	writeChunk("IEND", nil)
	return buf.Bytes()
}

func TestDevicePreviewCache_SingleflightRefreshRelayReuseCanvasUploadAndOfflineStale(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	tmpDir := t.TempDir()
	st, err := store.OpenSQLite(filepath.Join(tmpDir, "preview-test.db"))
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	defer st.Close()

	authProv, err := auth.NewDefaultProvider(ctx, auth.Config{
		Store:         st,
		Mode:          auth.ModeServer,
		AdminUser:     "admin",
		AdminPassword: "AdminPassword!123",
	})
	if err != nil {
		t.Fatalf("NewDefaultProvider: %v", err)
	}

	devTok, err := authProv.IssueToken(auth.Principal{
		UserID:      "usr_dev",
		Username:    "dev_alice",
		Role:        string(protocol.RoleDeveloper),
		WorkspaceID: protocol.DefaultWorkspaceID,
	})
	if err != nil {
		t.Fatal(err)
	}
	viewerTok, err := authProv.IssueToken(auth.Principal{
		UserID:      "usr_viewer",
		Username:    "viewer_bob",
		Role:        string(protocol.RoleViewer),
		WorkspaceID: protocol.DefaultWorkspaceID,
	})
	if err != nil {
		t.Fatal(err)
	}

	h, err := hub.NewHub(ctx, hub.Config{Store: st})
	if err != nil {
		t.Fatalf("NewHub: %v", err)
	}
	defer h.Close()

	relayMgr := relay.NewManager(relay.ManagerConfig{})
	defer relayMgr.Close()

	apiSrv, err := httpapi.NewServer(httpapi.Config{
		Version: "0.2.0",
		Auth:    authProv,
		Hub:     h,
		Relay:   relayMgr,
		Store:   st,
		HomeDir: tmpDir,
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	defer apiSrv.Close()

	ts := httptest.NewServer(apiSrv)
	defer ts.Close()

	largePNG := buildTestPNG(t, 1080, 2400, color.RGBA{R: 25, G: 110, B: 220, A: 255})
	largePNGB64 := base64.StdEncoding.EncodeToString(largePNG)

	var captureCalls atomic.Int32
	agentSender := func(cCtx context.Context, env protocol.ControlEnvelope) (protocol.ControlAckPayload, error) {
		if env.Type == protocol.CtrlAutomationAction {
			pl, dErr := protocol.DecodeControlPayload[protocol.AutomationActionPayload](env)
			if dErr == nil && pl.Action == protocol.AutomationActionScreenshot {
				captureCalls.Add(1)
				// Slight delay so 10 concurrent GET /preview requests coalesce in singleflight!
				time.Sleep(45 * time.Millisecond)
				return protocol.NewControlAckData(protocol.AutomationActionResult{
					ScreenshotBase64: largePNGB64,
				})
			}
		}
		return protocol.ControlAckPayload{OK: true}, nil
	}

	const serial = "PIXEL8-PREVIEW-01"
	connGen, err := h.RegisterAgent(ctx, protocol.AgentInfo{
		ID:          "agent-preview",
		WorkspaceID: protocol.DefaultWorkspaceID,
		Name:        "Preview Agent",
		Embedded:    true,
	}, []protocol.DeviceSnapshot{
		{
			Serial:      serial,
			WorkspaceID: protocol.DefaultWorkspaceID,
			Platform:    protocol.PlatformAndroid,
			Brand:       "google",
			Model:       "Pixel 8",
			Width:       1080,
			Height:      2400,
			Battery:     92,
		},
	}, agentSender)
	if err != nil {
		t.Fatalf("RegisterAgent: %v", err)
	}

	doGetPreview := func(token, query string) (*http.Response, []byte) {
		t.Helper()
		req, rErr := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/devices/"+serial+"/preview"+query, nil)
		if rErr != nil {
			t.Fatal(rErr)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		resp, dErr := http.DefaultClient.Do(req)
		if dErr != nil {
			t.Fatal(dErr)
		}
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		return resp, body
	}

	// 1. Fire 10 concurrent GET /preview requests (including read-only viewer!) -> must coalesce into 1 capture
	//    and downscale 1080x2400 PNG to compact <= 480px-height JPEG!
	const concurrency = 10
	var wg sync.WaitGroup
	wg.Add(concurrency)
	errCh := make(chan string, concurrency)

	for i := 0; i < concurrency; i++ {
		tok := devTok
		if i%2 == 1 {
			tok = viewerTok
		}
		go func(token string) {
			defer wg.Done()
			resp, body := doGetPreview(token, "")
			if resp.StatusCode != http.StatusOK {
				errCh <- "expected 200 OK, got " + resp.Status
				return
			}
			if ct := resp.Header.Get("Content-Type"); ct != "image/jpeg" {
				errCh <- "expected Content-Type image/jpeg, got " + ct
				return
			}
			if resp.Header.Get("X-Preview-Captured-At") == "" {
				errCh <- "missing X-Preview-Captured-At header"
				return
			}
			cfg, jErr := jpeg.DecodeConfig(bytes.NewReader(body))
			if jErr != nil {
				errCh <- "invalid JPEG body: " + jErr.Error()
				return
			}
			if cfg.Height != 480 || cfg.Width != 216 {
				errCh <- "expected downscaled 216x480 thumbnail"
				return
			}
		}(tok)
	}
	wg.Wait()
	close(errCh)
	for msg := range errCh {
		t.Fatal(msg)
	}
	if gotCalls := captureCalls.Load(); gotCalls != 1 {
		t.Fatalf("expected singleflight to execute exactly 1 screenshot capture across 10 callers, got %d", gotCalls)
	}

	// 2. Subsequent GET /preview without refresh must hit 12s cache (zero new Agent calls)
	respCached, _ := doGetPreview(viewerTok, "")
	if respCached.StatusCode != http.StatusOK || captureCalls.Load() != 1 {
		t.Fatalf("expected cached preview hit with captureCalls=1, got status=%d calls=%d", respCached.StatusCode, captureCalls.Load())
	}

	// 3. GET /preview?refresh=1 must force a fresh capture (captureCalls -> 2)
	respRefreshed, _ := doGetPreview(devTok, "?refresh=1")
	if respRefreshed.StatusCode != http.StatusOK || captureCalls.Load() != 2 {
		t.Fatalf("expected ?refresh=1 to trigger fresh capture (calls=2), got status=%d calls=%d", respRefreshed.StatusCode, captureCalls.Load())
	}

	// 4. Active RelaySession with LatestJPEGFrame() must serve immediately on ?refresh=1 with ZERO Agent screenshot call!
	sessRec, _, err := h.AcquireLease(ctx, hub.AcquireLeaseReq{
		WorkspaceID: protocol.DefaultWorkspaceID,
		Serial:      serial,
		OwnerUserID: "usr_dev",
		OwnerName:   "dev_alice",
	})
	if err != nil {
		t.Fatalf("AcquireLease: %v", err)
	}
	relaySess := relayMgr.GetOrCreateSession(sessRec.SessionID)
	relayJPEG := buildTestJPEG(t, 240, 480, color.RGBA{R: 10, G: 210, B: 90, A: 255})
	relaySess.IngestUpstreamFrame(protocol.EncodeJPEGFrame(123_456, relayJPEG))

	if gotLatest := relaySess.LatestJPEGFrame(); !bytes.Equal(gotLatest, relayJPEG) {
		t.Fatalf("RelaySession.LatestJPEGFrame() payload mismatch: got %d bytes, want %d", len(gotLatest), len(relayJPEG))
	}

	respRelay, bodyRelay := doGetPreview(devTok, "?refresh=1")
	if respRelay.StatusCode != http.StatusOK || captureCalls.Load() != 2 {
		t.Fatalf("expected RelaySession LatestJPEGFrame zero-load hit (calls still 2), got status=%d calls=%d", respRelay.StatusCode, captureCalls.Load())
	}
	if !bytes.Equal(bodyRelay, relayJPEG) {
		t.Fatalf("expected compact relay JPEG bytes returned directly")
	}

	// 5. POST /api/v1/devices/{serial}/preview: viewer RBAC forbidden (403); lease owner developer succeeds (200)!
	canvasPNG := buildTestPNG(t, 360, 720, color.RGBA{R: 220, G: 60, B: 40, A: 255})
	postPreview := func(token string, payload []byte) *http.Response {
		req, rErr := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/devices/"+serial+"/preview", bytes.NewReader(payload))
		if rErr != nil {
			t.Fatal(rErr)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "image/png")
		resp, dErr := http.DefaultClient.Do(req)
		if dErr != nil {
			t.Fatal(dErr)
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
		return resp
	}

	if respForbidden := postPreview(viewerTok, canvasPNG); respForbidden.StatusCode != http.StatusForbidden {
		t.Fatalf("expected viewer POST /preview to fail with 403 Forbidden, got %d", respForbidden.StatusCode)
	}
	// 30000x30000 PNG decompression bomb (~57 bytes) MUST be rejected before image.Decode!
	bombPNG := buildPNGBombHeader(30000, 30000)
	reqBomb, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/devices/"+serial+"/preview", bytes.NewReader(bombPNG))
	reqBomb.Header.Set("Authorization", "Bearer "+devTok)
	reqBomb.Header.Set("Content-Type", "image/png")
	respBomb, err := http.DefaultClient.Do(reqBomb)
	if err != nil {
		t.Fatal(err)
	}
	bombBody, _ := io.ReadAll(respBomb.Body)
	_ = respBomb.Body.Close()
	if respBomb.StatusCode != http.StatusBadRequest || !strings.Contains(string(bombBody), "exceed safety limits") {
		t.Fatalf("expected 30000x30000 PNG bomb rejected with 400 Bad Request, got status=%d body=%s", respBomb.StatusCode, string(bombBody))
	}

	if respUploaded := postPreview(devTok, canvasPNG); respUploaded.StatusCode != http.StatusOK {
		t.Fatalf("expected developer POST /preview to succeed with 200 OK, got %d", respUploaded.StatusCode)
	}

	// 6. Disconnect Agent -> device becomes OFFLINE:
	//    - POST /preview returns 409 Conflict (DEVICE_OFFLINE)
	//    - GET /preview (!refresh) serves stale cached preview with X-Preview-Stale: true
	//    - GET /preview?refresh=1 returns 404
	h.UnregisterAgent(ctx, "agent-preview", connGen)

	if respPostOffline := postPreview(devTok, canvasPNG); respPostOffline.StatusCode != http.StatusConflict {
		t.Fatalf("expected POST /preview on OFFLINE device to fail with 409 Conflict, got %d", respPostOffline.StatusCode)
	}

	respStale, bodyStale := doGetPreview(viewerTok, "")
	if respStale.StatusCode != http.StatusOK || respStale.Header.Get("X-Preview-Stale") != "true" || len(bodyStale) == 0 {
		t.Fatalf("expected offline device with cached frame to return 200 + X-Preview-Stale=true, got status=%d stale=%q",
			respStale.StatusCode, respStale.Header.Get("X-Preview-Stale"))
	}

	respOfflineRefresh, _ := doGetPreview(viewerTok, "?refresh=1")
	if respOfflineRefresh.StatusCode != http.StatusNotFound {
		t.Fatalf("expected offline device with ?refresh=1 to return 404, got %d", respOfflineRefresh.StatusCode)
	}
}
