package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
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

type dualPlatformFakeADB struct {
	cdpAddr string
}

func (f *dualPlatformFakeADB) ListDevices(_ context.Context) (map[string]string, error) {
	return map[string]string{"Qin2Pro1911000823": "device"}, nil
}

func (f *dualPlatformFakeADB) TrackDevices(ctx context.Context, onChange func(map[string]string)) error {
	if onChange != nil {
		onChange(map[string]string{"Qin2Pro1911000823": "device"})
	}
	<-ctx.Done()
	return nil
}

func (f *dualPlatformFakeADB) InspectDevice(_ context.Context, serial string) (protocol.DeviceSnapshot, error) {
	if serial != "Qin2Pro1911000823" {
		return protocol.DeviceSnapshot{}, fmt.Errorf("unknown android serial %s", serial)
	}
	return protocol.DeviceSnapshot{
		Serial:         serial,
		Platform:       protocol.PlatformAndroid,
		ConnectionType: protocol.ConnectionUSB,
		Brand:          "Qin",
		Model:          "Qin 2 Pro",
		AndroidVersion: "9",
		SDKInt:         28,
		ABI:            "arm64-v8a",
		Width:          576,
		Height:         1440,
		Battery:        86,
		State:          protocol.DeviceStateIdle,
	}, nil
}

func (f *dualPlatformFakeADB) ReadBattery(_ context.Context, _ string) (int, error) { return 86, nil }
func (f *dualPlatformFakeADB) PushFile(_ context.Context, _, _, _ string, _ uint32) error {
	return nil
}
func (f *dualPlatformFakeADB) ForwardLocalAbstract(_ context.Context, _ string, _ int, _ string) error {
	return nil
}
func (f *dualPlatformFakeADB) RemoveForward(_ context.Context, _ string, _ int) error { return nil }
func (f *dualPlatformFakeADB) OpenShellStream(_ context.Context, _, _ string) (net.Conn, error) {
	c1, c2 := net.Pipe()
	_ = c2.Close()
	return c1, nil
}

func (f *dualPlatformFakeADB) ShellCommand(_ context.Context, _ string, cmd string) (string, error) {
	switch {
	case cmd == "cat /proc/net/unix":
		return "0000000000000000: 00000002 00000000 00010000 0001 01 99123 @webview_devtools_remote_8812\n", nil
	case strings.Contains(cmd, "/proc/8812/cmdline"):
		return "8812\tcom.aerotest.shop\n", nil
	default:
		return "", nil
	}
}

func (f *dualPlatformFakeADB) DialDeviceService(ctx context.Context, _ string, service string) (net.Conn, error) {
	if service != "localabstract:webview_devtools_remote_8812" {
		return nil, fmt.Errorf("unexpected service %q", service)
	}
	var d net.Dialer
	return d.DialContext(ctx, "tcp", f.cdpAddr)
}

type fakeIOSDiscovery struct {
	devices []protocol.DeviceSnapshot
}

func (f *fakeIOSDiscovery) DiscoverDevices(_ context.Context) ([]protocol.DeviceSnapshot, error) {
	out := make([]protocol.DeviceSnapshot, len(f.devices))
	copy(out, f.devices)
	return out, nil
}

func buildTinyJPEG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	img.SetRGBA(0, 0, color.RGBA{R: 120, G: 60, B: 240, A: 255})
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 75}); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestE2E_Phase2IOSWDAStreamingUITreeDDIAndAndroidCDPWebView(t *testing.T) {
	const iosUDID = "0c1de807f3dfbb41d84756357b0fd96129326790"

	// 1. Mock Android WebView CDP HTTP + WebSocket Server
	cdpMock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/json":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`[{
				"id": "TARGET_SHOP_1",
				"type": "page",
				"title": "AeroShop Cart",
				"url": "https://shop.aerotest.local/cart",
				"webSocketDebuggerUrl": "ws://localhost/devtools/page/TARGET_SHOP_1"
			}]`))
		case "/devtools/page/TARGET_SHOP_1":
			ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
			if err != nil {
				return
			}
			defer ws.CloseNow()
			for {
				_, raw, rErr := ws.Read(r.Context())
				if rErr != nil {
					return
				}
				var rpc struct {
					ID     int            `json:"id"`
					Method string         `json:"method"`
					Params map[string]any `json:"params"`
				}
				if json.Unmarshal(raw, &rpc) != nil {
					continue
				}
				resp := fmt.Sprintf(`{"id":%d,"result":{"result":{"type":"string","value":"cart_items=5 (%s)"}}}`, rpc.ID, rpc.Method)
				_ = ws.Write(r.Context(), websocket.MessageText, []byte(resp))
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer cdpMock.Close()

	// 2. Mock iOS WDA HTTP + Multipart MJPEG Server
	sampleJPEG := buildTinyJPEG(t, 750, 1334)
	var wdaTapsMu sync.Mutex
	var wdaTaps int

	mjpegMock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "multipart/x-mixed-replace; boundary=--BoundaryString")
		w.WriteHeader(http.StatusOK)
		fl, _ := w.(http.Flusher)
		_, _ = fmt.Fprintf(w, "--BoundaryString\r\nContent-Type: image/jpeg\r\nContent-Length: %d\r\n\r\n", len(sampleJPEG))
		_, _ = w.Write(sampleJPEG)
		_, _ = w.Write([]byte("\r\n"))
		if fl != nil {
			fl.Flush()
		}
		<-r.Context().Done()
	}))
	defer mjpegMock.Close()

	_, mjpegPortStr, _ := net.SplitHostPort(mjpegMock.Listener.Addr().String())
	var mjpegPort int
	_, _ = fmt.Sscanf(mjpegPortStr, "%d", &mjpegPort)

	wdaMock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/status":
			_, _ = w.Write([]byte(`{"sessionId":"wda_e2e_1","value":{"ready":true,"os":{"version":"15.8.7"}}}`))
		case r.URL.Path == "/session/wda_e2e_1/window/size":
			_, _ = w.Write([]byte(`{"value":{"width":375,"height":667}}`))
		case r.URL.Path == "/session/wda_e2e_1/wda/tap/0":
			wdaTapsMu.Lock()
			wdaTaps++
			wdaTapsMu.Unlock()
			_, _ = w.Write([]byte(`{"value":null}`))
		case r.URL.Path == "/source":
			_, _ = w.Write([]byte(`{"value":{"type":"Application","name":"com.apple.Preferences","label":"设置","rect":{"x":0,"y":0,"width":375,"height":667},"children":[{"type":"Cell","name":"cell_wifi","label":"无线局域网","isEnabled":true,"rect":{"x":0,"y":120,"width":375,"height":44}}]}}`))
		default:
			_, _ = w.Write([]byte(`{"value":null}`))
		}
	}))
	defer wdaMock.Close()

	// 3. Spin up full in-process Server + Embedded Dual-Platform Agent Runtime
	tmpHome := t.TempDir()
	ddiDir := filepath.Join(tmpHome, ".aerotest", "ddi", "15.8.7")
	if err := os.MkdirAll(ddiDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ddiDir, "DeveloperDiskImage.dmg"), []byte("ddi-15.8.7"), 0o644); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	st, err := store.OpenSQLite(filepath.Join(tmpHome, "aerotest.db"))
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
	relayMgr := relay.NewManager(relay.ManagerConfig{})
	defer relayMgr.Close()

	srvHandler, err := httpapi.NewServer(httpapi.Config{
		Auth:  authProv,
		Hub:   h,
		Relay: relayMgr,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer srvHandler.Close()

	httpSrv := httptest.NewServer(srvHandler)
	defer httpSrv.Close()

	localBridge := relay.NewLocalMemoryBridge(h, relayMgr)
	defer localBridge.Close()

	rt, err := agentcore.NewRuntime(agentcore.Config{
		Embedded: true,
		HomeDir:  tmpHome,
		Bridge:   localBridge,
		ADB:      &dualPlatformFakeADB{cdpAddr: cdpMock.Listener.Addr().String()},
		IOS: &fakeIOSDiscovery{
			devices: []protocol.DeviceSnapshot{
				{
					Serial:         iosUDID,
					Platform:       protocol.PlatformIOS,
					ConnectionType: protocol.ConnectionUSB,
					Brand:          "Apple",
					Model:          "iPhone 6s",
					AndroidVersion: "15.8.7",
					SDKInt:         15,
					ABI:            "arm64",
					Width:          750,
					Height:         1334,
					Battery:        95,
				},
			},
		},
		IOSPollInterval: 50 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()

	rtCtx, rtCancel := context.WithCancel(ctx)
	defer rtCancel()
	go func() { _ = rt.Run(rtCtx) }()

	// Wait until both Qin2Pro1911000823 (android) and 0c1de807... (ios) appear in GET /api/v1/devices
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		devs := h.ListDevices(protocol.DefaultWorkspaceID)
		if len(devs) == 2 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}

	// 4. Verify GET /api/v1/devices reports platform="android" and platform="ios"
	devResp, err := http.Get(httpSrv.URL + "/api/v1/devices")
	if err != nil || devResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/v1/devices err=%v status=%v", err, devResp)
	}
	var devBody struct {
		Devices []protocol.DeviceSnapshot `json:"devices"`
	}
	_ = json.NewDecoder(devResp.Body).Decode(&devBody)
	_ = devResp.Body.Close()
	if len(devBody.Devices) != 2 {
		t.Fatalf("expected 2 dual-platform devices, got %+v", devBody.Devices)
	}

	// 5. Verify Android WebView endpoints: /webviews, /webviews/eval, and /webview/cdp WebSocket proxy
	wvResp, err := http.Get(httpSrv.URL + "/api/v1/devices/Qin2Pro1911000823/webviews")
	if err != nil || wvResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /webviews err=%v status=%v", err, wvResp)
	}
	var wvList struct {
		Targets []protocol.WebViewTarget `json:"targets"`
	}
	_ = json.NewDecoder(wvResp.Body).Decode(&wvList)
	_ = wvResp.Body.Close()
	if len(wvList.Targets) != 1 || wvList.Targets[0].PackageName != "com.aerotest.shop" || wvList.Targets[0].ID != "TARGET_SHOP_1" {
		t.Fatalf("unexpected WebView targets: %+v", wvList.Targets)
	}

	evalBody := bytes.NewBufferString(`{"socketName":"webview_devtools_remote_8812","targetId":"TARGET_SHOP_1","expression":"document.cookie"}`)
	evalResp, err := http.Post(httpSrv.URL+"/api/v1/devices/Qin2Pro1911000823/webviews/eval", "application/json", evalBody)
	if err != nil || evalResp.StatusCode != http.StatusOK {
		t.Fatalf("POST /webviews/eval err=%v status=%v", err, evalResp)
	}
	var evalRes protocol.WebViewEvalResult
	_ = json.NewDecoder(evalResp.Body).Decode(&evalRes)
	_ = evalResp.Body.Close()
	if evalRes.IsError || !strings.Contains(evalRes.Result, "cart_items=5") {
		t.Fatalf("unexpected WebView eval result: %+v", evalRes)
	}

	cdpWSURL := "ws" + strings.TrimPrefix(httpSrv.URL, "http") +
		"/api/v1/devices/Qin2Pro1911000823/webview/cdp?socket=webview_devtools_remote_8812&targetId=TARGET_SHOP_1"
	cdpWS, _, err := websocket.Dial(ctx, cdpWSURL, nil)
	if err != nil {
		t.Fatalf("websocket.Dial CDP proxy: %v", err)
	}
	if err := cdpWS.Write(ctx, websocket.MessageText, []byte(`{"id":7,"method":"Page.enable"}`)); err != nil {
		t.Fatalf("cdpWS.Write: %v", err)
	}
	msgType, msgBytes, err := cdpWS.Read(ctx)
	if err != nil {
		t.Fatalf("cdpWS.Read: %v", err)
	}
	if msgType != websocket.MessageText || !strings.Contains(string(msgBytes), `"id":7`) {
		t.Fatalf("expected MessageText CDP JSON response, got type=%v body=%q", msgType, string(msgBytes))
	}
	_ = cdpWS.Close(websocket.StatusNormalClosure, "")

	// 6. Verify iOS DDI Status + WDA Configure + iOS UI Hierarchy + iOS WDA 0x07 JPEG Streaming & Touch Control!
	ddiResp, err := http.Get(httpSrv.URL + "/api/v1/devices/" + iosUDID + "/ios/ddi")
	if err != nil || ddiResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /ios/ddi err=%v status=%v", err, ddiResp)
	}
	var ddiSt protocol.IOSDDIStatus
	_ = json.NewDecoder(ddiResp.Body).Decode(&ddiSt)
	_ = ddiResp.Body.Close()
	if !ddiSt.Ready || ddiSt.Source != "aerotest_cache" || ddiSt.ProductVersion != "15.8.7" {
		t.Fatalf("unexpected DDI status: %+v", ddiSt)
	}

	wdaCfgBody := fmt.Sprintf(`{"wdaUrl":%q,"mjpegPort":%d}`, wdaMock.URL, mjpegPort)
	wdaCfgResp, err := http.Post(httpSrv.URL+"/api/v1/devices/"+iosUDID+"/ios/wda", "application/json", strings.NewReader(wdaCfgBody))
	if err != nil || wdaCfgResp.StatusCode != http.StatusOK {
		t.Fatalf("POST /ios/wda err=%v status=%v", err, wdaCfgResp)
	}
	var wdaSt protocol.IOSWDAStatus
	_ = json.NewDecoder(wdaCfgResp.Body).Decode(&wdaSt)
	_ = wdaCfgResp.Body.Close()
	if !wdaSt.Reachable || wdaSt.SessionID != "wda_e2e_1" {
		t.Fatalf("unexpected WDA status: %+v", wdaSt)
	}

	// Dump iOS UI Hierarchy over existing unified GET /api/v1/devices/{serial}/ui-hierarchy endpoint!
	uiResp, err := http.Get(httpSrv.URL + "/api/v1/devices/" + iosUDID + "/ui-hierarchy")
	if err != nil || uiResp.StatusCode != http.StatusOK {
		rawErr, _ := io.ReadAll(uiResp.Body)
		t.Fatalf("GET iOS /ui-hierarchy status=%d body=%s err=%v", uiResp.StatusCode, string(rawErr), err)
	}
	var uiTree protocol.UIHierarchyResult
	_ = json.NewDecoder(uiResp.Body).Decode(&uiTree)
	_ = uiResp.Body.Close()
	if uiTree.DumpSource != protocol.UIDumpSourceWDA || uiTree.Root.ClassName != "XCUIElementTypeApplication" {
		t.Fatalf("unexpected iOS UIHierarchyResult: %+v", uiTree)
	}

	// Acquire iOS Remote Session -> connect Viewer Stream WS -> verify instant 0x04 ScreenMeta + 0x07 FrameVideoJPEG replay + Touch Tap!
	sessReq := fmt.Sprintf(`{"serial":%q,"qualityPreset":"hd"}`, iosUDID)
	sessResp, err := http.Post(httpSrv.URL+"/api/v1/sessions", "application/json", strings.NewReader(sessReq))
	if err != nil || sessResp.StatusCode != http.StatusCreated {
		rawErr, _ := io.ReadAll(sessResp.Body)
		t.Fatalf("POST /api/v1/sessions (iOS) status=%d body=%s err=%v", sessResp.StatusCode, string(rawErr), err)
	}
	var createdSess struct {
		SessionID string `json:"sessionId"`
	}
	_ = json.NewDecoder(sessResp.Body).Decode(&createdSess)
	_ = sessResp.Body.Close()

	streamWSURL := "ws" + strings.TrimPrefix(httpSrv.URL, "http") + "/api/v1/sessions/" + createdSess.SessionID + "/stream"
	viewerWS, _, err := websocket.Dial(ctx, streamWSURL, nil)
	if err != nil {
		t.Fatalf("websocket.Dial iOS viewer stream: %v", err)
	}
	defer viewerWS.CloseNow()

	var sawScreenMeta, sawJPEG bool
	for !(sawScreenMeta && sawJPEG) {
		_, frameBytes, rErr := viewerWS.Read(ctx)
		if rErr != nil {
			t.Fatalf("viewerWS.Read: %v", rErr)
		}
		hdr, pl, dErr := protocol.DecodeFrame(frameBytes)
		if dErr != nil {
			t.Fatalf("DecodeFrame: %v", dErr)
		}
		if hdr.Type == protocol.FrameScreenMeta {
			sawScreenMeta = true
		}
		if hdr.Type == protocol.FrameVideoJPEG && bytes.Equal(pl, sampleJPEG) {
			sawJPEG = true
		}
	}

	// Send Touch DOWN + UP over binary stream -> verify WDA /wda/tap/0 fired!
	_ = viewerWS.Write(ctx, websocket.MessageBinary, protocol.EncodeTouchFrame(1000, protocol.TouchEvent{
		Action: protocol.TouchActionDown, X: 200, Y: 300, ScreenWidth: 750, ScreenHeight: 1334, Pressure: 65535,
	}))
	_ = viewerWS.Write(ctx, websocket.MessageBinary, protocol.EncodeTouchFrame(1020, protocol.TouchEvent{
		Action: protocol.TouchActionUp, X: 200, Y: 300, ScreenWidth: 750, ScreenHeight: 1334, Pressure: 0,
	}))

	tapDeadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(tapDeadline) {
		wdaTapsMu.Lock()
		n := wdaTaps
		wdaTapsMu.Unlock()
		if n >= 1 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	wdaTapsMu.Lock()
	finalTaps := wdaTaps
	wdaTapsMu.Unlock()
	if finalTaps < 1 {
		t.Fatal("expected binary TouchEvent over iOS RelaySession to trigger WDA tap")
	}

	// 7. Verify HTTP 400 guards: path traversal targetId, Android ios_webkit socket spoofing, SSRF wdaUrl, and {"wdaUrl":""} clear!
	badEvalTarget, err := http.Post(
		httpSrv.URL+"/api/v1/devices/Qin2Pro1911000823/webviews/eval",
		"application/json",
		strings.NewReader(`{"socketName":"webview_devtools_remote_8812","targetId":"..","expression":"1+1"}`),
	)
	if err != nil || badEvalTarget.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for targetId='..', got status=%v err=%v", badEvalTarget, err)
	}
	_ = badEvalTarget.Body.Close()

	spoofSocketEval, err := http.Post(
		httpSrv.URL+"/api/v1/devices/Qin2Pro1911000823/webviews/eval",
		"application/json",
		strings.NewReader(`{"socketName":"ios_webkit_proxy","targetId":"TARGET_SHOP_1","expression":"1+1"}`),
	)
	if err != nil || spoofSocketEval.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 when spoofing ios_webkit_proxy on Android device, got status=%v err=%v", spoofSocketEval, err)
	}
	_ = spoofSocketEval.Body.Close()

	ssrfWDA, err := http.Post(
		httpSrv.URL+"/api/v1/devices/"+iosUDID+"/ios/wda",
		"application/json",
		strings.NewReader(`{"wdaUrl":"http://169.254.169.254:8100"}`),
	)
	if err != nil || ssrfWDA.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for SSRF link-local wdaUrl, got status=%v err=%v", ssrfWDA, err)
	}
	_ = ssrfWDA.Body.Close()

	// Clear custom WDA URL back to automatic usbmuxd mode via {"wdaUrl": ""}
	clearWDA, err := http.Post(
		httpSrv.URL+"/api/v1/devices/"+iosUDID+"/ios/wda",
		"application/json",
		strings.NewReader(`{"wdaUrl":""}`),
	)
	if err != nil || clearWDA.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 clearing wdaUrl to '', got status=%v err=%v", clearWDA, err)
	}
	_ = clearWDA.Body.Close()

	iosAfterClear, ok := h.GetDevice(protocol.DefaultWorkspaceID, iosUDID)
	if !ok || iosAfterClear.WDAURL != "" {
		t.Fatalf("expected device WDAURL cleared to '', got ok=%v wdaUrl=%q", ok, iosAfterClear.WDAURL)
	}
}

func TestServerMode_NonAdminBlockedFromNonLoopbackWDAAndCustomDDI(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	st, err := store.OpenSQLite(filepath.Join(t.TempDir(), "server-mode.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	authProv, err := auth.NewDefaultProvider(ctx, auth.Config{
		Store: st,
		Mode:  auth.ModeServer,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := authProv.SetupAdmin(ctx, "admin", "StrongPass#123"); err != nil {
		t.Fatal(err)
	}
	memberTok, err := authProv.IssueToken(auth.Principal{
		UserID:      "usr_member_1",
		Username:    "member",
		Role:        "member",
		WorkspaceID: protocol.DefaultWorkspaceID,
	})
	if err != nil {
		t.Fatal(err)
	}

	h, err := hub.NewHub(ctx, hub.Config{Store: st})
	if err != nil {
		t.Fatal(err)
	}
	relayMgr := relay.NewManager(relay.ManagerConfig{})
	defer relayMgr.Close()

	srvHandler, err := httpapi.NewServer(httpapi.Config{
		Auth:  authProv,
		Hub:   h,
		Relay: relayMgr,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer srvHandler.Close()

	httpSrv := httptest.NewServer(srvHandler)
	defer httpSrv.Close()

	doMemberPost := func(path, body string) int {
		req, rErr := http.NewRequest(http.MethodPost, httpSrv.URL+path, strings.NewReader(body))
		if rErr != nil {
			t.Fatal(rErr)
		}
		req.Header.Set("Authorization", "Bearer "+memberTok)
		req.Header.Set("Content-Type", "application/json")
		resp, dErr := http.DefaultClient.Do(req)
		if dErr != nil {
			t.Fatal(dErr)
		}
		defer resp.Body.Close()
		return resp.StatusCode
	}

	if code := doMemberPost("/api/v1/devices/ios_1/ios/wda", `{"wdaUrl":"http://192.168.1.88:8100"}`); code != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden for non-admin setting non-loopback wdaUrl in ModeServer, got %d", code)
	}
	if code := doMemberPost("/api/v1/devices/ios_1/ios/ddi", `{"downloadUrl":"https://cdn.example.com/ddi.zip","sha256":"0000000000000000000000000000000000000000000000000000000000000000"}`); code != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden for non-admin setting custom downloadUrl in ModeServer, got %d", code)
	}
}
