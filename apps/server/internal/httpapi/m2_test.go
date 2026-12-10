package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/EricChan-dev/aerotest/apps/agent/pkg/agentcore"
	"github.com/EricChan-dev/aerotest/apps/server/internal/auth"
	"github.com/EricChan-dev/aerotest/apps/server/internal/httpapi"
	"github.com/EricChan-dev/aerotest/apps/server/internal/hub"
	"github.com/EricChan-dev/aerotest/apps/server/internal/relay"
	"github.com/EricChan-dev/aerotest/apps/server/internal/store"
	"github.com/EricChan-dev/aerotest/packages/protocol"
	"github.com/coder/websocket"
)

type m2MockAgentADB struct {
	*mockAgentADB
	apps            []protocol.AppPackageInfo
	installedBytes  []byte
	launchedPkg     string
	stoppedPkg      string
	uninstalledPkg  string
	clearedLogcat   atomic.Bool
	uiTree          protocol.UIHierarchyResult
	shellStreamFunc func(cmd string) (net.Conn, error)
}

func (m *m2MockAgentADB) ListPackages(_ context.Context, _ string, includeSystem bool) ([]protocol.AppPackageInfo, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]protocol.AppPackageInfo, 0, len(m.apps))
	for _, app := range m.apps {
		if !includeSystem && app.IsSystem {
			continue
		}
		out = append(out, app)
	}
	return out, nil
}

func (m *m2MockAgentADB) InstallAPK(_ context.Context, _ string, localAPKPath string) error {
	raw, err := os.ReadFile(localAPKPath)
	if err != nil {
		return err
	}
	m.mu.Lock()
	m.installedBytes = raw
	m.mu.Unlock()
	return nil
}

func (m *m2MockAgentADB) UninstallPackage(_ context.Context, _, pkg string) error {
	m.mu.Lock()
	m.uninstalledPkg = pkg
	m.mu.Unlock()
	return nil
}

func (m *m2MockAgentADB) LaunchPackage(_ context.Context, _, pkg string) error {
	m.mu.Lock()
	m.launchedPkg = pkg
	m.mu.Unlock()
	return nil
}

func (m *m2MockAgentADB) ForceStopPackage(_ context.Context, _, pkg string) error {
	m.mu.Lock()
	m.stoppedPkg = pkg
	m.mu.Unlock()
	return nil
}

func (m *m2MockAgentADB) DumpUIHierarchy(_ context.Context, serial string, w, h int) (protocol.UIHierarchyResult, error) {
	m.mu.Lock()
	res := m.uiTree
	m.mu.Unlock()
	res.Serial = serial
	res.Width = w
	res.Height = h
	return res, nil
}

func (m *m2MockAgentADB) OpenShellStream(_ context.Context, _, cmd string) (net.Conn, error) {
	if m.shellStreamFunc != nil {
		return m.shellStreamFunc(cmd)
	}
	c1, c2 := net.Pipe()
	_ = c2.Close()
	return c1, nil
}

type m2TestWSAgentBridge struct {
	*testWSAgentBridge
	httpServerURL  string
	httpClient     *http.Client
	lastTransferID atomic.Value
}

func (b *m2TestWSAgentBridge) DownloadTransfer(ctx context.Context, transferID string, dst io.Writer) error {
	b.lastTransferID.Store(transferID)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, b.httpServerURL+"/api/v1/agent/transfers/"+url.PathEscape(transferID), nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+b.token)
	resp, err := b.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("transfer HTTP %d: %s", resp.StatusCode, string(raw))
	}
	_, err = io.Copy(dst, resp.Body)
	return err
}

type noopActiveSession struct {
	id     string
	serial string
}

func (s *noopActiveSession) ID() string                                              { return s.id }
func (s *noopActiveSession) Serial() string                                          { return s.serial }
func (s *noopActiveSession) UpdateQuality(context.Context, protocol.QualityConfig) error { return nil }
func (s *noopActiveSession) RequestKeyframe(context.Context) error                   { return nil }
func (s *noopActiveSession) Stop() error                                             { return nil }

func TestM2_DistributedAgent_AppsUIHierarchyLogcatShellAndLeaseConflict(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	const (
		serial     = "MockPhoneM2_01"
		agentToken = "m2-secret-agent-token"
	)

	st, err := store.OpenSQLite(filepath.Join(t.TempDir(), "aerotest-m2.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	authProv, err := auth.NewDefaultProvider(ctx, auth.Config{
		Store:      st,
		Mode:       auth.ModeServer,
		AgentToken: agentToken,
	})
	if err != nil {
		t.Fatal(err)
	}

	h, err := hub.NewHub(ctx, hub.Config{Store: st})
	if err != nil {
		t.Fatal(err)
	}
	rMgr := relay.NewManager(relay.ManagerConfig{OnActivity: h.TouchLease})
	defer rMgr.Close()

	apiSrv, err := httpapi.NewServer(httpapi.Config{
		Version: "0.2.0",
		Auth:    authProv,
		Hub:     h,
		Relay:   rMgr,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer apiSrv.Close()

	ts := httptest.NewServer(apiSrv)
	defer ts.Close()
	httpClient := ts.Client()

	// Issue tokens for two regular members (Alice & Bob) and one Admin
	aliceTok, err := authProv.IssueToken(auth.Principal{
		UserID:      "usr_alice",
		Username:    "alice",
		Role:        "member",
		WorkspaceID: protocol.DefaultWorkspaceID,
	})
	if err != nil {
		t.Fatal(err)
	}
	bobTok, err := authProv.IssueToken(auth.Principal{
		UserID:      "usr_bob",
		Username:    "bob",
		Role:        "member",
		WorkspaceID: protocol.DefaultWorkspaceID,
	})
	if err != nil {
		t.Fatal(err)
	}
	adminTok, err := authProv.IssueToken(auth.Principal{
		UserID:      "usr_admin",
		Username:    "admin",
		Role:        "admin",
		WorkspaceID: protocol.DefaultWorkspaceID,
	})
	if err != nil {
		t.Fatal(err)
	}

	baseADB := newMockAgentADB()
	baseADB.devices[serial] = "device"
	baseADB.snapshots[serial] = protocol.DeviceSnapshot{
		Serial:         serial,
		Brand:          "Google",
		Model:          "Pixel 8",
		AndroidVersion: "14",
		SDKInt:         34,
		ABI:            "arm64-v8a",
		Width:          1080,
		Height:         2400,
		Battery:        92,
	}

	adbMock := &m2MockAgentADB{
		mockAgentADB: baseADB,
		apps: []protocol.AppPackageInfo{
			{PackageName: "com.aerotest.sample", IsSystem: false, IsRunning: true},
			{PackageName: "com.android.settings", IsSystem: true, IsRunning: false},
		},
		uiTree: protocol.UIHierarchyResult{
			WindowTitle: "com.aerotest.sample/.MainActivity",
			DumpSource:  protocol.UIDumpSourceUIAutomator,
			CapturedAt:  1765363200000,
			Root: protocol.UINode{
				ID:          "0",
				ClassName:   "android.widget.FrameLayout",
				PackageName: "com.aerotest.sample",
				Enabled:     true,
				Bounds:      protocol.UIBounds{Left: 0, Top: 0, Right: 1080, Bottom: 2400},
				Locators: protocol.UILocators{
					XPath:               "/hierarchy/android.widget.FrameLayout[1]",
					SemanticFingerprint: "com.aerotest.sample||android.widget.FrameLayout|",
				},
			},
		},
		shellStreamFunc: func(cmd string) (net.Conn, error) {
			c1, c2 := net.Pipe()
			switch {
			case cmd == "logcat -c":
				_ = c2.Close()
			case strings.HasPrefix(cmd, "logcat -v threadtime -T 200"):
				go func() {
					_, _ = c2.Write([]byte("12-10 22:50:00.123  2001  2001 I AeroTest: distributed_logcat_line_1\n"))
					buf := make([]byte, 64)
					_, _ = c2.Read(buf)
					_ = c2.Close()
				}()
			case cmd == "sh":
				go func() {
					defer c2.Close()
					buf := make([]byte, 512)
					for {
						n, rErr := c2.Read(buf)
						if n > 0 {
							line := strings.TrimSpace(string(buf[:n]))
							if strings.HasPrefix(line, "echo ") {
								_, _ = c2.Write([]byte(strings.TrimPrefix(line, "echo ") + "\n"))
							} else {
								_, _ = c2.Write([]byte("ACK:" + line + "\n"))
							}
						}
						if rErr != nil {
							return
						}
					}
				}()
			default:
				_ = c2.Close()
			}
			return c1, nil
		},
	}

	// Connect distributed WS Agent Bridge + agentcore.Runtime (Embedded: false) to exercise HTTP transfer streaming & raw WS streams!
	wsBridge := &m2TestWSAgentBridge{
		testWSAgentBridge: newTestWSAgentBridge(ts.URL, agentToken),
		httpServerURL:     ts.URL,
		httpClient:        httpClient,
	}
	defer wsBridge.Close()

	rt, err := agentcore.NewRuntime(agentcore.Config{
		AgentID:  "agent-m2-remote",
		Embedded: false,
		Bridge:   wsBridge,
		ADB:      adbMock,
		SessionStarter: func(_ context.Context, params agentcore.SessionStartParams) (agentcore.ActiveSession, error) {
			return &noopActiveSession{id: params.SessionID, serial: params.Serial}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()

	rtCtx, rtCancel := context.WithCancel(ctx)
	defer rtCancel()
	go func() { _ = rt.Run(rtCtx) }()

	// Wait until device appears IDLE in Hub
	waitDeadline := time.Now().Add(4 * time.Second)
	for {
		if dev, ok := h.GetDevice(protocol.DefaultWorkspaceID, serial); ok && dev.State == protocol.DeviceStateIdle {
			break
		}
		if time.Now().After(waitDeadline) {
			t.Fatalf("timed out waiting for %s to register", serial)
		}
		time.Sleep(25 * time.Millisecond)
	}

	// 1. IDLE device: Alice lists third-party apps & all apps
	resp, raw := doJSON(t, httpClient, http.MethodGet, ts.URL+"/api/v1/devices/"+serial+"/apps", aliceTok, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /apps failed: status=%d body=%s", resp.StatusCode, raw)
	}
	var appsResp struct {
		Apps []protocol.AppPackageInfo `json:"apps"`
	}
	if err := json.Unmarshal(raw, &appsResp); err != nil || len(appsResp.Apps) != 1 || appsResp.Apps[0].PackageName != "com.aerotest.sample" {
		t.Fatalf("unexpected third-party apps response: %+v (%s)", appsResp, raw)
	}

	resp, raw = doJSON(t, httpClient, http.MethodGet, ts.URL+"/api/v1/devices/"+serial+"/apps?includeSystem=true", aliceTok, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /apps?includeSystem=true failed: %d %s", resp.StatusCode, raw)
	}
	_ = json.Unmarshal(raw, &appsResp)
	if len(appsResp.Apps) != 2 {
		t.Fatalf("expected 2 apps with includeSystem=true, got %d", len(appsResp.Apps))
	}

	// 2. Upload -> Single-Use HTTP Transfer -> Agent Download -> InstallAPK
	wantAPK := bytes.Repeat([]byte("PK\x03\x04MOCK_DISTRIBUTED_APK_"), 2048)
	var mpBuf bytes.Buffer
	mw := multipart.NewWriter(&mpBuf)
	part, err := mw.CreateFormFile("file", "sample-release.apk")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(wantAPK); err != nil {
		t.Fatal(err)
	}
	_ = mw.Close()

	instReq, err := http.NewRequestWithContext(ctx, http.MethodPost, ts.URL+"/api/v1/devices/"+serial+"/apps/install", &mpBuf)
	if err != nil {
		t.Fatal(err)
	}
	instReq.Header.Set("Content-Type", mw.FormDataContentType())
	instReq.Header.Set("Authorization", "Bearer "+aliceTok)
	instResp, err := httpClient.Do(instReq)
	if err != nil {
		t.Fatalf("POST /apps/install error: %v", err)
	}
	instBody, _ := io.ReadAll(instResp.Body)
	_ = instResp.Body.Close()
	if instResp.StatusCode != http.StatusOK {
		t.Fatalf("POST /apps/install failed: status=%d body=%s", instResp.StatusCode, instBody)
	}

	adbMock.mu.Lock()
	gotAPK := append([]byte(nil), adbMock.installedBytes...)
	adbMock.mu.Unlock()
	if !bytes.Equal(gotAPK, wantAPK) {
		t.Fatalf("distributed Agent received %d APK bytes, want %d", len(gotAPK), len(wantAPK))
	}

	// Verify /api/v1/agent/transfers/{id} rejects unauthorized requests AND rejects single-use replay!
	unauthTrReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/api/v1/agent/transfers/tr_nonexistent", nil)
	unauthTrResp, err := httpClient.Do(unauthTrReq)
	if err != nil {
		t.Fatal(err)
	}
	_ = unauthTrResp.Body.Close()
	if unauthTrResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 on unauthenticated transfer download, got %d", unauthTrResp.StatusCode)
	}

	consumedID, _ := wsBridge.lastTransferID.Load().(string)
	if consumedID == "" {
		t.Fatal("expected distributed Agent to have consumed a transferId")
	}
	replayReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/api/v1/agent/transfers/"+consumedID, nil)
	replayReq.Header.Set("Authorization", "Bearer "+agentToken)
	replayResp, err := httpClient.Do(replayReq)
	if err != nil {
		t.Fatal(err)
	}
	_ = replayResp.Body.Close()
	if replayResp.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 on single-use transfer replay, got %d", replayResp.StatusCode)
	}

	// 3. Package Launch / Stop / Uninstall + Invalid package name rejection
	resp, raw = doJSON(t, httpClient, http.MethodPost, ts.URL+"/api/v1/devices/"+serial+"/apps/com.aerotest.sample/launch", aliceTok, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /launch failed: %d %s", resp.StatusCode, raw)
	}
	resp, raw = doJSON(t, httpClient, http.MethodPost, ts.URL+"/api/v1/devices/"+serial+"/apps/com.aerotest.sample/stop", aliceTok, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /stop failed: %d %s", resp.StatusCode, raw)
	}
	resp, raw = doJSON(t, httpClient, http.MethodDelete, ts.URL+"/api/v1/devices/"+serial+"/apps/com.aerotest.sample", aliceTok, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("DELETE /apps/{pkg} failed: %d %s", resp.StatusCode, raw)
	}
	adbMock.mu.Lock()
	if adbMock.launchedPkg != "com.aerotest.sample" || adbMock.stoppedPkg != "com.aerotest.sample" || adbMock.uninstalledPkg != "com.aerotest.sample" {
		t.Fatalf("unexpected pkg lifecycle tracking: launch=%q stop=%q uninst=%q", adbMock.launchedPkg, adbMock.stoppedPkg, adbMock.uninstalledPkg)
	}
	adbMock.mu.Unlock()

	resp, _ = doJSON(t, httpClient, http.MethodPost, ts.URL+"/api/v1/devices/"+serial+"/apps/bad_pkg_no_dot/launch", aliceTok, nil)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 Bad Request for invalid package name, got %d", resp.StatusCode)
	}

	wsBase := "ws" + strings.TrimPrefix(ts.URL, "http")

	// Pre-validate logcat filterSpec: reject newline separators, leading '-' option flags, and shell metacharacters with 400 Bad Request
	for _, badFilter := range []string{"---:V\nid", "-c:V", ";id", "$(id)"} {
		_, badHTTPResp, badErr := websocket.Dial(
			ctx,
			wsBase+"/api/v1/devices/"+serial+"/logcat?filterSpec="+url.QueryEscape(badFilter),
			&websocket.DialOptions{
				HTTPHeader: http.Header{"Authorization": []string{"Bearer " + aliceTok}},
			},
		)
		if badErr == nil || badHTTPResp == nil || badHTTPResp.StatusCode != http.StatusBadRequest {
			t.Fatalf("expected 400 Bad Request for logcat filterSpec %q, got resp=%v err=%v", badFilter, badHTTPResp, badErr)
		}
	}

	// Open raw /shell WebSockets for both Bob and Alice while device is IDLE
	bobIdleShellWS, _, err := websocket.Dial(ctx, wsBase+"/api/v1/devices/"+serial+"/shell", &websocket.DialOptions{
		HTTPHeader: http.Header{"Authorization": []string{"Bearer " + bobTok}},
	})
	if err != nil {
		t.Fatalf("dial Bob IDLE /shell WS error: %v", err)
	}
	defer bobIdleShellWS.CloseNow()
	if err := bobIdleShellWS.Write(ctx, websocket.MessageText, []byte("echo bob_idle_ok\n")); err != nil {
		t.Fatalf("write Bob IDLE /shell error: %v", err)
	}
	if _, out, rErr := bobIdleShellWS.Read(ctx); rErr != nil || !strings.Contains(string(out), "bob_idle_ok") {
		t.Fatalf("unexpected Bob IDLE /shell output: %q err=%v", string(out), rErr)
	}

	aliceIdleShellWS, _, err := websocket.Dial(ctx, wsBase+"/api/v1/devices/"+serial+"/shell", &websocket.DialOptions{
		HTTPHeader: http.Header{"Authorization": []string{"Bearer " + aliceTok}},
	})
	if err != nil {
		t.Fatalf("dial Alice IDLE /shell WS error: %v", err)
	}
	defer aliceIdleShellWS.CloseNow()

	// 4. Acquire exclusive session lease as Alice -> verify Bob's IDLE raw stream is evicted, Alice's stays alive, and Bob gets 409 Conflict!
	sessResp, sessRaw := doJSON(t, httpClient, http.MethodPost, ts.URL+"/api/v1/sessions", aliceTok, map[string]any{
		"serial":        serial,
		"qualityPreset": "hd",
	})
	if sessResp.StatusCode != http.StatusCreated {
		t.Fatalf("Alice POST /sessions failed: %d %s", sessResp.StatusCode, sessRaw)
	}

	evictCtx, evictCancel := context.WithTimeout(ctx, 2*time.Second)
	_, _, bobEvictErr := bobIdleShellWS.Read(evictCtx)
	evictCancel()
	if bobEvictErr == nil {
		t.Fatal("expected Bob's IDLE /shell raw stream to be closed immediately when Alice acquired the device lease")
	}

	// Alice's own raw stream (same ownerUserID) must stay alive across her lease acquisition
	if err := aliceIdleShellWS.Write(ctx, websocket.MessageText, []byte("echo alice_kept_ok\n")); err != nil {
		t.Fatalf("write Alice kept /shell error: %v", err)
	}
	if _, out, rErr := aliceIdleShellWS.Read(ctx); rErr != nil || !strings.Contains(string(out), "alice_kept_ok") {
		t.Fatalf("expected Alice's own /shell stream to remain active, got %q err=%v", string(out), rErr)
	}

	// Bob (non-owner member) must receive 409 Conflict across M2 endpoints!
	for _, check := range []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/v1/devices/" + serial + "/apps"},
		{http.MethodPost, "/api/v1/devices/" + serial + "/apps/com.aerotest.sample/stop"},
		{http.MethodDelete, "/api/v1/devices/" + serial + "/apps/com.aerotest.sample"},
		{http.MethodGet, "/api/v1/devices/" + serial + "/ui-hierarchy"},
		{http.MethodPost, "/api/v1/devices/" + serial + "/logcat/clear"},
	} {
		r, b := doJSON(t, httpClient, check.method, ts.URL+check.path, bobTok, nil)
		if r.StatusCode != http.StatusConflict {
			t.Fatalf("expected 409 Conflict for Bob on %s %s, got %d (%s)", check.method, check.path, r.StatusCode, b)
		}
	}

	// Bob WS upgrade to /shell must also fail with 409 Conflict
	_, bobWSHTTPResp, bobWSErr := websocket.Dial(ctx, "ws"+strings.TrimPrefix(ts.URL, "http")+"/api/v1/devices/"+serial+"/shell", &websocket.DialOptions{
		HTTPHeader: http.Header{"Authorization": []string{"Bearer " + bobTok}},
	})
	if bobWSErr == nil || bobWSHTTPResp == nil || bobWSHTTPResp.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409 Conflict on Bob WS /shell, got resp=%v err=%v", bobWSHTTPResp, bobWSErr)
	}

	// Meanwhile Alice (lease owner) and Admin both succeed on /ui-hierarchy and /logcat/clear!
	uiResp, uiRaw := doJSON(t, httpClient, http.MethodGet, ts.URL+"/api/v1/devices/"+serial+"/ui-hierarchy", aliceTok, nil)
	if uiResp.StatusCode != http.StatusOK {
		t.Fatalf("Alice GET /ui-hierarchy while owner failed: %d %s", uiResp.StatusCode, uiRaw)
	}
	var gotUI protocol.UIHierarchyResult
	if err := json.Unmarshal(uiRaw, &gotUI); err != nil || gotUI.Width != 1080 || gotUI.Height != 2400 {
		t.Fatalf("unexpected UIHierarchyResult: %+v err=%v", gotUI, err)
	}

	adminClearResp, adminClearRaw := doJSON(t, httpClient, http.MethodPost, ts.URL+"/api/v1/devices/"+serial+"/logcat/clear", adminTok, nil)
	if adminClearResp.StatusCode != http.StatusOK {
		t.Fatalf("Admin POST /logcat/clear failed: %d %s", adminClearResp.StatusCode, adminClearRaw)
	}

	// 5. Alice connects to live Logcat WS over distributed wsbridge
	logcatWS, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(ts.URL, "http")+"/api/v1/devices/"+serial+"/logcat", &websocket.DialOptions{
		HTTPHeader: http.Header{"Authorization": []string{"Bearer " + aliceTok}},
	})
	if err != nil {
		t.Fatalf("dial /logcat WS error: %v", err)
	}
	_, logBytes, err := logcatWS.Read(ctx)
	if err != nil || !strings.Contains(string(logBytes), "distributed_logcat_line_1") {
		t.Fatalf("unexpected /logcat WS payload: %q err=%v", string(logBytes), err)
	}
	_ = logcatWS.Close(websocket.StatusNormalClosure, "done")

	// 6. Alice connects to interactive Shell WS over distributed wsbridge
	shellWS, _, err := websocket.Dial(ctx, wsBase+"/api/v1/devices/"+serial+"/shell", &websocket.DialOptions{
		HTTPHeader: http.Header{"Authorization": []string{"Bearer " + aliceTok}},
	})
	if err != nil {
		t.Fatalf("dial /shell WS error: %v", err)
	}
	defer shellWS.CloseNow()
	if err := shellWS.Write(ctx, websocket.MessageText, []byte("echo aerotest_distributed_shell_ok\n")); err != nil {
		t.Fatalf("write /shell WS error: %v", err)
	}
	_, shBytes, err := shellWS.Read(ctx)
	if err != nil || !strings.Contains(string(shBytes), "aerotest_distributed_shell_ok") {
		t.Fatalf("unexpected /shell WS output: %q err=%v", string(shBytes), err)
	}

	// 7. Admin takes over the lease -> verify all of Alice's active raw streams are evicted immediately!
	takeoverResp, takeoverRaw := doJSON(t, httpClient, http.MethodPost, ts.URL+"/api/v1/sessions", adminTok, map[string]any{
		"serial":        serial,
		"qualityPreset": "hd",
		"takeover":      true,
	})
	if takeoverResp.StatusCode != http.StatusCreated {
		t.Fatalf("Admin takeover POST /sessions failed: %d %s", takeoverResp.StatusCode, takeoverRaw)
	}

	takeoverEvictCtx, takeoverEvictCancel := context.WithTimeout(ctx, 2*time.Second)
	_, _, aliceEvictErr1 := shellWS.Read(takeoverEvictCtx)
	_, _, aliceEvictErr2 := aliceIdleShellWS.Read(takeoverEvictCtx)
	takeoverEvictCancel()
	if aliceEvictErr1 == nil || aliceEvictErr2 == nil {
		t.Fatalf("expected Alice's raw /shell streams to be evicted on Admin takeover (err1=%v err2=%v)", aliceEvictErr1, aliceEvictErr2)
	}
}

func TestM2_RealHardware_Qin2Pro_AppsUIHierarchyLogcatAndShell(t *testing.T) {
	const qinSerial = "Qin2Pro1911000823"

	adbBin, ok := resolveLocalADBBinary()
	if !ok {
		t.Skip("adb binary not found locally; skipping real hardware Qin 2 Pro M2 test")
	}
	if !isDeviceConnectedViaADB(adbBin, qinSerial) {
		t.Skipf("%s not attached in 'device' state; skipping real hardware Qin 2 Pro M2 test", qinSerial)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()

	st, err := store.OpenSQLite(filepath.Join(t.TempDir(), "qin2pro-m2.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	authProv, err := auth.NewDefaultProvider(ctx, auth.Config{
		Store: st,
		Mode:  auth.ModeLocal,
	})
	if err != nil {
		t.Fatal(err)
	}
	h, err := hub.NewHub(ctx, hub.Config{Store: st})
	if err != nil {
		t.Fatal(err)
	}
	rMgr := relay.NewManager(relay.ManagerConfig{OnActivity: h.TouchLease})
	defer rMgr.Close()

	localBridge := relay.NewLocalMemoryBridge(h, rMgr)
	defer localBridge.Close()

	embeddedRT, err := agentcore.NewRuntime(agentcore.Config{
		Embedded: true,
		Bridge:   localBridge,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer embeddedRT.Close()

	rtCtx, rtCancel := context.WithCancel(ctx)
	defer rtCancel()
	go func() { _ = embeddedRT.Run(rtCtx) }()

	apiSrv, err := httpapi.NewServer(httpapi.Config{
		Version: "0.2.0",
		Auth:    authProv,
		Hub:     h,
		Relay:   rMgr,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer apiSrv.Close()

	ts := httptest.NewServer(apiSrv)
	defer ts.Close()
	httpClient := ts.Client()

	// Wait for Qin2Pro1911000823 discovery
	waitDeadline := time.Now().Add(5 * time.Second)
	for {
		if d, ok := h.GetDevice(protocol.DefaultWorkspaceID, qinSerial); ok && d.State == protocol.DeviceStateIdle {
			break
		}
		if time.Now().After(waitDeadline) {
			t.Fatalf("timed out waiting for %s in Hub", qinSerial)
		}
		time.Sleep(30 * time.Millisecond)
	}

	// 1. Real Qin 2 Pro: GET /api/v1/devices/Qin2Pro1911000823/apps?includeSystem=true
	appsResp, appsRaw := doJSON(t, httpClient, http.MethodGet, ts.URL+"/api/v1/devices/"+qinSerial+"/apps?includeSystem=true", "", nil)
	if appsResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /apps on Qin 2 Pro failed: %d %s", appsResp.StatusCode, appsRaw)
	}
	var parsedApps struct {
		Apps []protocol.AppPackageInfo `json:"apps"`
	}
	if err := json.Unmarshal(appsRaw, &parsedApps); err != nil || len(parsedApps.Apps) == 0 {
		t.Fatalf("expected non-empty apps on Qin 2 Pro, err=%v raw=%s", err, appsRaw)
	}
	t.Logf("Qin 2 Pro HTTP GET /apps returned %d packages (top=%+v)", len(parsedApps.Apps), parsedApps.Apps[0])

	// 2. Real Qin 2 Pro: GET /api/v1/devices/Qin2Pro1911000823/ui-hierarchy
	uiResp, uiRaw := doJSON(t, httpClient, http.MethodGet, ts.URL+"/api/v1/devices/"+qinSerial+"/ui-hierarchy", "", nil)
	if uiResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /ui-hierarchy on Qin 2 Pro failed: %d %s", uiResp.StatusCode, uiRaw)
	}
	var uiTree protocol.UIHierarchyResult
	if err := json.Unmarshal(uiRaw, &uiTree); err != nil {
		t.Fatalf("decode Qin 2 Pro UIHierarchyResult: %v", err)
	}
	if uiTree.Serial != qinSerial || uiTree.Width <= 0 || uiTree.Height <= 0 || uiTree.Root.Locators.XPath == "" {
		t.Fatalf("invalid Qin 2 Pro UIHierarchyResult: %+v", uiTree)
	}
	t.Logf("Qin 2 Pro HTTP GET /ui-hierarchy OK: source=%s size=%dx%d root=%s xpath=%s",
		uiTree.DumpSource, uiTree.Width, uiTree.Height, uiTree.Root.ClassName, uiTree.Root.Locators.XPath)

	// 3. Real Qin 2 Pro: Interactive Shell WS (`echo aerotest_shell_ok`) & Live Logcat WS
	wsBase := "ws" + strings.TrimPrefix(ts.URL, "http")

	logcatWS, _, err := websocket.Dial(ctx, wsBase+"/api/v1/devices/"+qinSerial+"/logcat", nil)
	if err != nil {
		t.Fatalf("dial Qin 2 Pro /logcat WS failed: %v", err)
	}
	defer logcatWS.CloseNow()

	shellWS, _, err := websocket.Dial(ctx, wsBase+"/api/v1/devices/"+qinSerial+"/shell", nil)
	if err != nil {
		t.Fatalf("dial Qin 2 Pro /shell WS failed: %v", err)
	}
	defer shellWS.CloseNow()

	// Emit both a shell stdout marker (including arithmetic evaluation so PTY input echo cannot false-match!) and a logcat line!
	shellCmd := "log -t AeroTestM2 aerotest_live_log_ok; echo aerotest_shell_ok; echo eval_$((20+22))_ok\n"
	if err := shellWS.Write(ctx, websocket.MessageBinary, []byte(shellCmd)); err != nil {
		t.Fatalf("write command to Qin 2 Pro /shell WS failed: %v", err)
	}

	var shellAcc strings.Builder
	shDeadline := time.Now().Add(5 * time.Second)
	for !strings.Contains(shellAcc.String(), "aerotest_shell_ok") || !strings.Contains(shellAcc.String(), "eval_42_ok") {
		rem := time.Until(shDeadline)
		if rem <= 0 {
			t.Fatalf("timed out waiting for 'aerotest_shell_ok' on Qin 2 Pro /shell WS (got %q)", shellAcc.String())
		}
		rCtx, rCancel := context.WithTimeout(ctx, rem)
		_, chunk, rErr := shellWS.Read(rCtx)
		rCancel()
		if rErr != nil {
			t.Fatalf("read Qin 2 Pro /shell WS error: %v", rErr)
		}
		shellAcc.Write(chunk)
	}
	t.Logf("Qin 2 Pro Interactive /shell WS verified: %q", strings.TrimSpace(shellAcc.String()))

	var logAcc strings.Builder
	lcDeadline := time.Now().Add(5 * time.Second)
	for !strings.Contains(logAcc.String(), "aerotest_live_log_ok") {
		rem := time.Until(lcDeadline)
		if rem <= 0 {
			t.Fatalf("timed out waiting for live logcat marker on Qin 2 Pro /logcat WS (got %d bytes)", logAcc.Len())
		}
		rCtx, rCancel := context.WithTimeout(ctx, rem)
		_, chunk, rErr := logcatWS.Read(rCtx)
		rCancel()
		if rErr != nil {
			t.Fatalf("read Qin 2 Pro /logcat WS error: %v", rErr)
		}
		logAcc.Write(chunk)
	}
	t.Logf("Qin 2 Pro Live /logcat WS verified (%d bytes streamed, marker 'aerotest_live_log_ok' received)", logAcc.Len())

	_ = shellWS.Close(websocket.StatusNormalClosure, "done")
	_ = logcatWS.Close(websocket.StatusNormalClosure, "done")
}
