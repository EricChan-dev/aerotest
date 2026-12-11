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
	"path"
	"path/filepath"
	"strings"
	"sync"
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
	apps             []protocol.AppPackageInfo
	installedBytes   []byte
	pushedRemotePath string
	pushedBytes      []byte
	launchedPkg      string
	stoppedPkg       string
	uninstalledPkg   string
	clearedLogcat    atomic.Bool
	uiTree           protocol.UIHierarchyResult
	shellStreamFunc  func(cmd string) (net.Conn, error)
}

func (m *m2MockAgentADB) PushFile(_ context.Context, _ string, localPath string, remotePath string, _ uint32) error {
	raw, err := os.ReadFile(localPath)
	if err != nil {
		return err
	}
	m.mu.Lock()
	m.pushedRemotePath = remotePath
	m.pushedBytes = raw
	m.mu.Unlock()
	return nil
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

func (s *noopActiveSession) ID() string                                                  { return s.id }
func (s *noopActiveSession) Serial() string                                              { return s.serial }
func (s *noopActiveSession) UpdateQuality(context.Context, protocol.QualityConfig) error { return nil }
func (s *noopActiveSession) RequestKeyframe(context.Context) error                       { return nil }
func (s *noopActiveSession) Stop() error                                                 { return nil }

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

type m2MockHarmonyProvider struct {
	mu               sync.Mutex
	devices          []protocol.DeviceSnapshot
	installedHAPExt  string
	installedHAPData []byte
	pushedRemotePath string
	pushedBytes      []byte
}

func (h *m2MockHarmonyProvider) DiscoverDevices(context.Context) ([]protocol.DeviceSnapshot, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]protocol.DeviceSnapshot, len(h.devices))
	copy(out, h.devices)
	return out, nil
}

func (h *m2MockHarmonyProvider) ListApps(context.Context, string, bool) ([]protocol.AppPackageInfo, error) {
	return []protocol.AppPackageInfo{{PackageName: "com.example.harmonyapp", IsSystem: false}}, nil
}

func (h *m2MockHarmonyProvider) InstallHAP(_ context.Context, _ string, localPath string) error {
	raw, err := os.ReadFile(localPath)
	if err != nil {
		return err
	}
	h.mu.Lock()
	h.installedHAPExt = strings.ToLower(filepath.Ext(localPath))
	h.installedHAPData = raw
	h.mu.Unlock()
	return nil
}

func (h *m2MockHarmonyProvider) LaunchApp(context.Context, string, string) error    { return nil }
func (h *m2MockHarmonyProvider) StopApp(context.Context, string, string) error      { return nil }
func (h *m2MockHarmonyProvider) UninstallApp(context.Context, string, string) error { return nil }

func (h *m2MockHarmonyProvider) PushFile(_ context.Context, _ string, localPath, remoteDir, fileName string) (protocol.FilePushResult, error) {
	raw, err := os.ReadFile(localPath)
	if err != nil {
		return protocol.FilePushResult{}, err
	}
	dir := strings.TrimSpace(remoteDir)
	if dir == "" {
		dir = "/data/local/tmp/Download"
	}
	remotePath := path.Join(dir, fileName)
	h.mu.Lock()
	h.pushedRemotePath = remotePath
	h.pushedBytes = raw
	h.mu.Unlock()
	return protocol.FilePushResult{
		RemotePath: remotePath,
		SizeBytes:  int64(len(raw)),
	}, nil
}

func (h *m2MockHarmonyProvider) DumpUIHierarchy(_ context.Context, udid string, w, ht int) (protocol.UIHierarchyResult, error) {
	return protocol.UIHierarchyResult{Serial: udid, Width: w, Height: ht, DumpSource: protocol.UIDumpSourceHarmonyUITest}, nil
}

func (h *m2MockHarmonyProvider) ClearHilog(context.Context, string) error { return nil }
func (h *m2MockHarmonyProvider) OpenHilogStream(context.Context, string, string) (io.ReadWriteCloser, error) {
	c1, c2 := net.Pipe()
	_ = c2.Close()
	return c1, nil
}
func (h *m2MockHarmonyProvider) OpenShellStream(context.Context, string) (io.ReadWriteCloser, error) {
	c1, c2 := net.Pipe()
	_ = c2.Close()
	return c1, nil
}
func (h *m2MockHarmonyProvider) ExecShellAction(context.Context, string, string) error { return nil }
func (h *m2MockHarmonyProvider) CaptureScreenJPEG(context.Context, string, string) ([]byte, error) {
	return nil, nil
}

type m2MockIOSProvider struct {
	mu               sync.Mutex
	devices          []protocol.DeviceSnapshot
	installedIPAExt  string
	installedIPAData []byte
}

func (p *m2MockIOSProvider) DiscoverDevices(context.Context) ([]protocol.DeviceSnapshot, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]protocol.DeviceSnapshot, len(p.devices))
	copy(out, p.devices)
	return out, nil
}

func (p *m2MockIOSProvider) InstallIPA(_ context.Context, _ string, localIPAPath string) error {
	raw, err := os.ReadFile(localIPAPath)
	if err != nil {
		return err
	}
	p.mu.Lock()
	p.installedIPAExt = strings.ToLower(filepath.Ext(localIPAPath))
	p.installedIPAData = raw
	p.mu.Unlock()
	return nil
}

func TestM2_StreamingFilePushAndHarmonyHAPInstall_EmbeddedAndDistributed(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	const (
		embeddedAndroid = "EmbeddedAndroid_01"
		embeddedHarmony = "HM_EMBEDDED_NEXT_01"
		remoteAndroid   = "RemoteAndroid_02"
		remoteHarmony   = "HM_REMOTE_NEXT_02"
		remoteIOS       = "00008120-00AA11BB22CC33DD"
		agentToken      = "m2-filepush-hap-token"
	)

	st, err := store.OpenSQLite(filepath.Join(t.TempDir(), "aerotest-filepush-hap.db"))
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
	viewerTok, err := authProv.IssueToken(auth.Principal{
		UserID:      "usr_viewer",
		Username:    "viewer_user",
		Role:        string(protocol.RoleViewer),
		WorkspaceID: protocol.DefaultWorkspaceID,
	})
	if err != nil {
		t.Fatal(err)
	}

	// 1. Start Embedded Local Agent (Android + HarmonyOS)
	embBaseADB := newMockAgentADB()
	embBaseADB.devices[embeddedAndroid] = "device"
	embBaseADB.snapshots[embeddedAndroid] = protocol.DeviceSnapshot{
		Serial:   embeddedAndroid,
		Platform: protocol.PlatformAndroid,
		Brand:    "Pixel",
		Model:    "Pixel 7",
		SDKInt:   33,
		Width:    1080,
		Height:   2400,
	}
	embADB := &m2MockAgentADB{mockAgentADB: embBaseADB}
	embHarmony := &m2MockHarmonyProvider{
		devices: []protocol.DeviceSnapshot{
			{
				Serial:    embeddedHarmony,
				Platform:  protocol.PlatformHarmonyOS,
				Brand:     "HUAWEI",
				Model:     "Mate 60 Pro",
				OSVersion: "HarmonyOS NEXT 5.0.0",
				Width:     1260,
				Height:    2720,
			},
		},
	}

	localBridge := relay.NewLocalMemoryBridge(h, rMgr)
	defer localBridge.Close()

	embRT, err := agentcore.NewRuntime(agentcore.Config{
		AgentID:             "local-agent",
		Embedded:            true,
		Bridge:              localBridge,
		ADB:                 embADB,
		Harmony:             embHarmony,
		HarmonyPollInterval: 50 * time.Millisecond,
		SessionStarter: func(_ context.Context, params agentcore.SessionStartParams) (agentcore.ActiveSession, error) {
			return &noopActiveSession{id: params.SessionID, serial: params.Serial}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer embRT.Close()
	go func() { _ = embRT.Run(ctx) }()

	// 2. Start Distributed Remote WS Agent (Android + HarmonyOS)
	remBaseADB := newMockAgentADB()
	remBaseADB.devices[remoteAndroid] = "device"
	remBaseADB.snapshots[remoteAndroid] = protocol.DeviceSnapshot{
		Serial:   remoteAndroid,
		Platform: protocol.PlatformAndroid,
		Brand:    "Xiaomi",
		Model:    "Xiaomi 14",
		SDKInt:   34,
		Width:    1080,
		Height:   2400,
	}
	remADB := &m2MockAgentADB{mockAgentADB: remBaseADB}
	remHarmony := &m2MockHarmonyProvider{
		devices: []protocol.DeviceSnapshot{
			{
				Serial:    remoteHarmony,
				Platform:  protocol.PlatformHarmonyOS,
				Brand:     "HUAWEI",
				Model:     "Pura 70 Ultra",
				OSVersion: "HarmonyOS NEXT 5.0.0",
				Width:     1260,
				Height:    2720,
			},
		},
	}
	remIOS := &m2MockIOSProvider{
		devices: []protocol.DeviceSnapshot{
			{
				Serial:    remoteIOS,
				Platform:  protocol.PlatformIOS,
				Brand:     "Apple",
				Model:     "iPhone 15 Pro",
				OSVersion: "iOS 17.4",
				Width:     1179,
				Height:    2556,
			},
		},
	}

	wsBridge := &m2TestWSAgentBridge{
		testWSAgentBridge: newTestWSAgentBridge(ts.URL, agentToken),
		httpServerURL:     ts.URL,
		httpClient:        httpClient,
	}
	defer wsBridge.Close()

	remRT, err := agentcore.NewRuntime(agentcore.Config{
		AgentID:             "remote-ws-agent-02",
		Embedded:            false,
		Bridge:              wsBridge,
		ADB:                 remADB,
		IOS:                 remIOS,
		IOSPollInterval:     50 * time.Millisecond,
		Harmony:             remHarmony,
		HarmonyPollInterval: 50 * time.Millisecond,
		SessionStarter: func(_ context.Context, params agentcore.SessionStartParams) (agentcore.ActiveSession, error) {
			return &noopActiveSession{id: params.SessionID, serial: params.Serial}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer remRT.Close()
	go func() { _ = remRT.Run(ctx) }()

	// Wait for all 5 devices to register IDLE in Hub
	for _, wantSerial := range []string{embeddedAndroid, embeddedHarmony, remoteAndroid, remoteHarmony, remoteIOS} {
		dl := time.Now().Add(4 * time.Second)
		for {
			if d, ok := h.GetDevice(protocol.DefaultWorkspaceID, wantSerial); ok && d.State == protocol.DeviceStateIdle {
				break
			}
			if time.Now().After(dl) {
				t.Fatalf("timed out waiting for device %s to register", wantSerial)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}

	doMultipartPost := func(endpoint, token, fileName string, content []byte, extraFields map[string]string) (int, []byte) {
		t.Helper()
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		for k, v := range extraFields {
			if err := mw.WriteField(k, v); err != nil {
				t.Fatal(err)
			}
		}
		fw, err := mw.CreateFormFile("file", fileName)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fw.Write(content); err != nil {
			t.Fatal(err)
		}
		if err := mw.Close(); err != nil {
			t.Fatal(err)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, ts.URL+endpoint, &buf)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", mw.FormDataContentType())
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := httpClient.Do(req)
		if err != nil {
			t.Fatalf("POST %s error: %v", endpoint, err)
		}
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		return resp.StatusCode, body
	}

	// A. Embedded Local Agent: POST /api/v1/devices/{serial}/files with path traversal "../../evil.txt" -> sanitized "evil.txt"
	embContent := []byte("EMBEDDED_DIRECT_PUSH_PAYLOAD_12345")
	code, raw := doMultipartPost("/api/v1/devices/"+embeddedAndroid+"/files", aliceTok, "../../evil.txt", embContent, nil)
	if code != http.StatusOK {
		t.Fatalf("embedded POST /files status=%d body=%s", code, raw)
	}
	var pushResp struct {
		OK         bool   `json:"ok"`
		FileName   string `json:"fileName"`
		RemotePath string `json:"remotePath"`
		SizeBytes  int64  `json:"sizeBytes"`
	}
	if err := json.Unmarshal(raw, &pushResp); err != nil {
		t.Fatalf("decode embedded file push response: %v (%s)", err, raw)
	}
	if !pushResp.OK || pushResp.FileName != "evil.txt" || pushResp.RemotePath != "/sdcard/Download/evil.txt" || pushResp.SizeBytes != int64(len(embContent)) {
		t.Fatalf("unexpected embedded file push response: %+v", pushResp)
	}
	embADB.mu.Lock()
	if embADB.pushedRemotePath != "/sdcard/Download/evil.txt" || !bytes.Equal(embADB.pushedBytes, embContent) {
		t.Fatalf("embedded ADB received path=%q len=%d", embADB.pushedRemotePath, len(embADB.pushedBytes))
	}
	embADB.mu.Unlock()

	// B. Distributed WS Agent: POST /api/v1/devices/{serial}/files via TransferID streaming download + custom targetDir!
	distContent := bytes.Repeat([]byte("DISTRIBUTED_STREAM_CHUNK_"), 4096)
	wsBridge.lastTransferID.Store("")
	code, raw = doMultipartPost(
		"/api/v1/devices/"+remoteAndroid+"/files",
		aliceTok,
		`..\..\nested\qa_bundle.zip`,
		distContent,
		map[string]string{"targetDir": "/sdcard/Download/qa"},
	)
	if code != http.StatusOK {
		t.Fatalf("distributed POST /files status=%d body=%s", code, raw)
	}
	if err := json.Unmarshal(raw, &pushResp); err != nil {
		t.Fatal(err)
	}
	if !pushResp.OK || pushResp.FileName != "qa_bundle.zip" || pushResp.RemotePath != "/sdcard/Download/qa/qa_bundle.zip" || pushResp.SizeBytes != int64(len(distContent)) {
		t.Fatalf("unexpected distributed file push response: %+v", pushResp)
	}
	if trID, _ := wsBridge.lastTransferID.Load().(string); !strings.HasPrefix(trID, "tr_") {
		t.Fatalf("expected distributed WS Agent to stream file via tr_* TransferID, got %q", trID)
	}
	remADB.mu.Lock()
	if remADB.pushedRemotePath != "/sdcard/Download/qa/qa_bundle.zip" || !bytes.Equal(remADB.pushedBytes, distContent) {
		t.Fatalf("distributed ADB received path=%q len=%d, want %d", remADB.pushedRemotePath, len(remADB.pushedBytes), len(distContent))
	}
	remADB.mu.Unlock()

	// HarmonyOS distributed file push defaults to /data/local/tmp/Download/<safeName>
	hmFileBytes := []byte("HARMONY_NEXT_TEST_DATA")
	code, raw = doMultipartPost("/api/v1/devices/"+remoteHarmony+"/files", aliceTok, "../hm_asset.bin", hmFileBytes, nil)
	if code != http.StatusOK {
		t.Fatalf("Harmony POST /files status=%d body=%s", code, raw)
	}
	_ = json.Unmarshal(raw, &pushResp)
	if pushResp.RemotePath != "/data/local/tmp/Download/hm_asset.bin" {
		t.Fatalf("unexpected Harmony remotePath: %+v", pushResp)
	}

	// Reject unsafe targetDir outside /sdcard or /data/local/tmp with 400 Bad Request, and reject viewer role with 403 Forbidden
	badDirCode, _ := doMultipartPost("/api/v1/devices/"+remoteAndroid+"/files", aliceTok, "note.txt", []byte("x"), map[string]string{"targetDir": "/etc"})
	if badDirCode != http.StatusBadRequest {
		t.Fatalf("expected 400 Bad Request for targetDir=/etc, got %d", badDirCode)
	}
	viewerCode, _ := doMultipartPost("/api/v1/devices/"+remoteAndroid+"/files", viewerTok, "note.txt", []byte("x"), nil)
	if viewerCode != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden for viewer role on POST /files, got %d", viewerCode)
	}

	// C. HarmonyOS .hap bundle upload via POST /api/v1/devices/{serial}/apps (both Embedded .hap temp suffix & Distributed TransferID)
	hapPayload := bytes.Repeat([]byte("PK\x03\x04HARMONY_HAP_BUNDLE_"), 1024)
	code, raw = doMultipartPost("/api/v1/devices/"+embeddedHarmony+"/apps", aliceTok, "demo.hap", hapPayload, nil)
	if code != http.StatusOK {
		t.Fatalf("embedded Harmony POST /apps (.hap) status=%d body=%s", code, raw)
	}
	embHarmony.mu.Lock()
	if embHarmony.installedHAPExt != ".hap" || !bytes.Equal(embHarmony.installedHAPData, hapPayload) {
		t.Fatalf("embedded Harmony InstallHAP got ext=%q len=%d, want .hap and %d bytes",
			embHarmony.installedHAPExt, len(embHarmony.installedHAPData), len(hapPayload))
	}
	embHarmony.mu.Unlock()

	wsBridge.lastTransferID.Store("")
	code, raw = doMultipartPost("/api/v1/devices/"+remoteHarmony+"/apps", aliceTok, "entry-signed.hap", hapPayload, nil)
	if code != http.StatusOK {
		t.Fatalf("distributed Harmony POST /apps (.hap) status=%d body=%s", code, raw)
	}
	if trID, _ := wsBridge.lastTransferID.Load().(string); !strings.HasPrefix(trID, "tr_") {
		t.Fatalf("expected distributed Harmony .hap install to stream via TransferID, got %q", trID)
	}
	remHarmony.mu.Lock()
	if remHarmony.installedHAPExt != ".hap" || !bytes.Equal(remHarmony.installedHAPData, hapPayload) {
		t.Fatalf("distributed Harmony InstallHAP got ext=%q len=%d", remHarmony.installedHAPExt, len(remHarmony.installedHAPData))
	}
	remHarmony.mu.Unlock()

	// HarmonyOS .hsp shared library package suffix preservation on distributed Agent
	hspPayload := bytes.Repeat([]byte("PK\x03\x04HARMONY_HSP_SHARED_"), 512)
	code, raw = doMultipartPost("/api/v1/devices/"+remoteHarmony+"/apps", aliceTok, "shared-feature.hsp", hspPayload, nil)
	if code != http.StatusOK {
		t.Fatalf("distributed Harmony POST /apps (.hsp) status=%d body=%s", code, raw)
	}
	remHarmony.mu.Lock()
	if remHarmony.installedHAPExt != ".hsp" || !bytes.Equal(remHarmony.installedHAPData, hspPayload) {
		t.Fatalf("expected .hsp suffix preserved on distributed Harmony install, got ext=%q len=%d", remHarmony.installedHAPExt, len(remHarmony.installedHAPData))
	}
	remHarmony.mu.Unlock()

	// iOS .ipa bundle upload via POST /api/v1/devices/{serial}/apps (must route to iOS installer, never Android ADB InstallAPK!)
	remADB.mu.Lock()
	remADB.installedBytes = nil
	remADB.mu.Unlock()
	ipaPayload := bytes.Repeat([]byte("PK\x03\x04IOS_IPA_BUNDLE_"), 512)
	code, raw = doMultipartPost("/api/v1/devices/"+remoteIOS+"/apps", aliceTok, "Runner.ipa", ipaPayload, nil)
	if code != http.StatusOK {
		t.Fatalf("distributed iOS POST /apps (.ipa) status=%d body=%s", code, raw)
	}
	remIOS.mu.Lock()
	if remIOS.installedIPAExt != ".ipa" || !bytes.Equal(remIOS.installedIPAData, ipaPayload) {
		t.Fatalf("distributed iOS InstallIPA got ext=%q len=%d", remIOS.installedIPAExt, len(remIOS.installedIPAData))
	}
	remIOS.mu.Unlock()
	remADB.mu.Lock()
	if len(remADB.installedBytes) != 0 {
		t.Fatal("iOS .ipa install must NEVER fall through to Android ADB InstallAPK")
	}
	remADB.mu.Unlock()

	// Platform-mismatched package extensions & unsupported iOS file push / invalid query targetDir / dot filename must fail upfront with 400!
	for _, badCase := range []struct {
		name     string
		endpoint string
		fileName string
	}{
		{"hap_on_android", "/api/v1/devices/" + remoteAndroid + "/apps", "wrong.hap"},
		{"apk_on_harmony", "/api/v1/devices/" + remoteHarmony + "/apps", "wrong.apk"},
		{"apk_on_ios", "/api/v1/devices/" + remoteIOS + "/apps", "wrong.apk"},
		{"file_push_on_ios", "/api/v1/devices/" + remoteIOS + "/files", "doc.pdf"},
		{"file_push_bad_query_dir", "/api/v1/devices/" + remoteAndroid + "/files?targetDir=/etc", "doc.pdf"},
		{"file_push_dot_filename", "/api/v1/devices/" + remoteAndroid + "/files", ".."},
	} {
		badCode, badBody := doMultipartPost(badCase.endpoint, aliceTok, badCase.fileName, []byte("PK\x03\x04test"), nil)
		if badCode != http.StatusBadRequest {
			t.Fatalf("case %s expected 400 Bad Request, got %d (%s)", badCase.name, badCode, badBody)
		}
	}

	// D. Lease conflict: Alice acquires exclusive session on remoteAndroid -> Bob MUST receive 409 Conflict on POST /files and POST /apps!
	sessResp, sessRaw := doJSON(t, httpClient, http.MethodPost, ts.URL+"/api/v1/sessions", aliceTok, map[string]any{
		"serial":        remoteAndroid,
		"qualityPreset": "hd",
	})
	if sessResp.StatusCode != http.StatusCreated {
		t.Fatalf("Alice acquire lease failed: %d %s", sessResp.StatusCode, sessRaw)
	}

	bobPushCode, bobPushBody := doMultipartPost("/api/v1/devices/"+remoteAndroid+"/files", bobTok, "conflict.txt", []byte("blocked"), nil)
	if bobPushCode != http.StatusConflict {
		t.Fatalf("expected 409 Conflict when Bob pushes file to Alice's leased device, got %d (%s)", bobPushCode, bobPushBody)
	}
	bobAppCode, bobAppBody := doMultipartPost("/api/v1/devices/"+remoteAndroid+"/apps", bobTok, "conflict.apk", []byte("PK\x03\x04"), nil)
	if bobAppCode != http.StatusConflict {
		t.Fatalf("expected 409 Conflict when Bob installs app on Alice's leased device, got %d (%s)", bobAppCode, bobAppBody)
	}

	// Lease owner Alice still succeeds pushing a file while holding the lease
	aliceOwnerCode, _ := doMultipartPost("/api/v1/devices/"+remoteAndroid+"/files", aliceTok, "owner_ok.txt", []byte("allowed"), nil)
	if aliceOwnerCode != http.StatusOK {
		t.Fatalf("expected 200 OK for lease owner Alice on POST /files, got %d", aliceOwnerCode)
	}
}
