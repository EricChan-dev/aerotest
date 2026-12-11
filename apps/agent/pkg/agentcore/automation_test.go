package agentcore

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/png"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/EricChan-dev/aerotest/packages/protocol"
)

type ioReadWriteCloser = io.ReadWriteCloser

func readFileBytes(p string) ([]byte, error) {
	return os.ReadFile(p)
}

type recordingAutomationADB struct {
	*fakeADB
	cmdMu    sync.Mutex
	commands []string
	pngBytes []byte
}

func (a *recordingAutomationADB) OpenShellStream(_ context.Context, _ string, cmd string) (net.Conn, error) {
	a.cmdMu.Lock()
	a.commands = append(a.commands, cmd)
	pngPayload := a.pngBytes
	a.cmdMu.Unlock()

	c1, c2 := net.Pipe()
	go func() {
		defer c2.Close()
		if cmd == "screencap -p" && len(pngPayload) > 0 {
			_, _ = c2.Write(pngPayload)
		}
	}()
	return c1, nil
}

type staticIOSDiscovery struct {
	devices []protocol.DeviceSnapshot
}

func (s *staticIOSDiscovery) DiscoverDevices(_ context.Context) ([]protocol.DeviceSnapshot, error) {
	out := make([]protocol.DeviceSnapshot, len(s.devices))
	copy(out, s.devices)
	return out, nil
}

func makeSamplePNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	img.SetRGBA(2, 2, color.RGBA{R: 255, G: 80, B: 40, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestRuntime_HandleAutomationAction_AndroidAndIOS(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	samplePNG := makeSamplePNG(t)

	// Mock iOS WDA server recording automation calls
	var wdaMu sync.Mutex
	var wdaPaths []string
	wdaSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		wdaMu.Lock()
		wdaPaths = append(wdaPaths, r.Method+" "+r.URL.Path)
		wdaMu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/status":
			_, _ = w.Write([]byte(`{"sessionId":"wda_auto_1","value":{"ready":true,"os":{"version":"16.4"}}}`))
		case "/session/wda_auto_1/window/size":
			_, _ = w.Write([]byte(`{"value":{"width":375,"height":667}}`))
		case "/screenshot":
			b64 := base64.StdEncoding.EncodeToString(samplePNG)
			_ = json.NewEncoder(w).Encode(map[string]any{"value": b64})
		default:
			_, _ = w.Write([]byte(`{"value":null}`))
		}
	}))
	defer wdaSrv.Close()

	baseADB := newFakeADB()
	baseADB.initial["Qin2Pro1911000823"] = "device"
	baseADB.snapshots["Qin2Pro1911000823"] = protocol.DeviceSnapshot{
		Serial:   "Qin2Pro1911000823",
		Platform: protocol.PlatformAndroid,
		Brand:    "Qin",
		Model:    "Qin 2 Pro",
		Width:    576,
		Height:   1440,
	}
	recADB := &recordingAutomationADB{
		fakeADB:  baseADB,
		pngBytes: samplePNG,
	}

	const iosSerial = "00008110-00112233445566"
	baseADB.inspectErrs[iosSerial] = http.ErrMissingFile
	rt, err := NewRuntime(Config{
		Embedded: true,
		Bridge:   newFakeBridge(),
		ADB:      recADB,
		IOS: &staticIOSDiscovery{
			devices: []protocol.DeviceSnapshot{
				{
					Serial:         iosSerial,
					Platform:       protocol.PlatformIOS,
					Brand:          "Apple",
					Model:          "iPhone 14",
					AndroidVersion: "16.4",
					WDAURL:         wdaSrv.URL,
					Width:          750,
					Height:         1334,
				},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	callAction := func(pl protocol.AutomationActionPayload) protocol.AutomationActionResult {
		t.Helper()
		env, err := protocol.NewControlEnvelope(protocol.CtrlAutomationAction, "req_1", time.Now().UnixMilli(), pl)
		if err != nil {
			t.Fatal(err)
		}
		ack, err := rt.HandleControl(ctx, env)
		if err != nil || !ack.OK {
			t.Fatalf("HandleControl(%+v) failed: ack=%+v err=%v", pl, ack, err)
		}
		var out protocol.AutomationActionResult
		if len(ack.Data) > 0 {
			if err := json.Unmarshal(ack.Data, &out); err != nil {
				t.Fatalf("decode AutomationActionResult: %v", err)
			}
		}
		return out
	}

	// 1. Android actions
	callAction(protocol.AutomationActionPayload{Serial: "Qin2Pro1911000823", Action: protocol.AutomationActionTap, X: 120, Y: 340})
	callAction(protocol.AutomationActionPayload{Serial: "Qin2Pro1911000823", Action: protocol.AutomationActionDoubleTap, X: 120, Y: 340})
	callAction(protocol.AutomationActionPayload{Serial: "Qin2Pro1911000823", Action: protocol.AutomationActionLongPress, X: 200, Y: 500, DurationMs: 900})
	callAction(protocol.AutomationActionPayload{Serial: "Qin2Pro1911000823", Action: protocol.AutomationActionSwipe, X: 288, Y: 1100, EndX: 288, EndY: 300, DurationMs: 350})
	callAction(protocol.AutomationActionPayload{Serial: "Qin2Pro1911000823", Action: protocol.AutomationActionKeyEvent, KeyCode: 224})
	callAction(protocol.AutomationActionPayload{Serial: "Qin2Pro1911000823", Action: protocol.AutomationActionClearText})
	callAction(protocol.AutomationActionPayload{Serial: "Qin2Pro1911000823", Action: protocol.AutomationActionInputText, Text: "Hello Bob's $(id)"})
	shotRes := callAction(protocol.AutomationActionPayload{Serial: "Qin2Pro1911000823", Action: protocol.AutomationActionScreenshot})

	if shotRes.ScreenshotBase64 == "" {
		t.Fatal("expected non-empty Android screenshot base64")
	}
	decodedShot, err := base64.StdEncoding.DecodeString(shotRes.ScreenshotBase64)
	if err != nil || !bytes.Equal(decodedShot, samplePNG) {
		t.Fatalf("Android screenshot mismatch: len=%d err=%v", len(decodedShot), err)
	}

	recADB.cmdMu.Lock()
	cmds := append([]string(nil), recADB.commands...)
	recADB.cmdMu.Unlock()

	if len(cmds) != 8 {
		t.Fatalf("expected 8 Android shell commands, got %d: %v", len(cmds), cmds)
	}
	if cmds[0] != "input tap 120 340" {
		t.Fatalf("tap cmd = %q", cmds[0])
	}
	if !strings.Contains(cmds[1], "input tap 120 340") || !strings.Contains(cmds[1], "sleep 0.08") {
		t.Fatalf("doubleTap cmd = %q", cmds[1])
	}
	if cmds[2] != "input swipe 200 500 200 500 900" {
		t.Fatalf("longPress cmd = %q", cmds[2])
	}
	if cmds[3] != "input swipe 288 1100 288 300 350" {
		t.Fatalf("swipe cmd = %q", cmds[3])
	}
	if cmds[4] != "input keyevent 224" {
		t.Fatalf("keyEvent cmd = %q", cmds[4])
	}
	if !strings.HasPrefix(cmds[5], "input keyevent 123") || !strings.Contains(cmds[5], " 67") {
		t.Fatalf("clearText cmd = %q", cmds[5])
	}
	// Verify single-quote shell escaping & space->%s conversion so $(id) is inside literal single quotes
	if cmds[6] != `input text 'Hello%sBob'\''s%s$(id)'` {
		t.Fatalf("inputText cmd = %q, want %q", cmds[6], `input text 'Hello%sBob'\''s%s$(id)'`)
	}
	if cmds[7] != "screencap -p" {
		t.Fatalf("screenshot cmd = %q", cmds[7])
	}

	// 2. iOS WDA actions
	callAction(protocol.AutomationActionPayload{Serial: iosSerial, Action: protocol.AutomationActionTap, X: 375, Y: 667})
	callAction(protocol.AutomationActionPayload{Serial: iosSerial, Action: protocol.AutomationActionDoubleTap, X: 375, Y: 667})
	callAction(protocol.AutomationActionPayload{Serial: iosSerial, Action: protocol.AutomationActionLongPress, X: 375, Y: 667, DurationMs: 800})
	callAction(protocol.AutomationActionPayload{Serial: iosSerial, Action: protocol.AutomationActionSwipe, X: 375, Y: 1000, EndX: 375, EndY: 300, DurationMs: 400})
	callAction(protocol.AutomationActionPayload{Serial: iosSerial, Action: protocol.AutomationActionInputText, Text: "aerotest"})
	callAction(protocol.AutomationActionPayload{Serial: iosSerial, Action: protocol.AutomationActionClearText})
	callAction(protocol.AutomationActionPayload{Serial: iosSerial, Action: protocol.AutomationActionKeyEvent, KeyCode: 3})
	iosShot := callAction(protocol.AutomationActionPayload{Serial: iosSerial, Action: protocol.AutomationActionScreenshot})
	if iosShot.ScreenshotBase64 == "" {
		t.Fatal("expected non-empty iOS WDA screenshot base64")
	}

	wdaMu.Lock()
	pathsJoined := strings.Join(wdaPaths, "\n")
	wdaMu.Unlock()

	for _, expected := range []string{
		"POST /session/wda_auto_1/wda/tap/0",
		"POST /session/wda_auto_1/wda/doubleTap",
		"POST /session/wda_auto_1/wda/touchAndHold",
		"POST /session/wda_auto_1/wda/dragfromtoforduration",
		"POST /session/wda_auto_1/wda/keys",
		"POST /wda/homescreen",
		"GET /screenshot",
	} {
		if !strings.Contains(pathsJoined, expected) {
			t.Fatalf("expected WDA endpoint %q in:\n%s", expected, pathsJoined)
		}
	}
}

type fakeHarmonyProvider struct {
	mu             sync.Mutex
	devices        []protocol.DeviceSnapshot
	apps           []protocol.AppPackageInfo
	installedHAP   []byte
	launchedApp    string
	stoppedApp     string
	uninstalledApp string
	pushedPath     string
	pushedBytes    []byte
	uiResult       protocol.UIHierarchyResult
	clearedHilog   bool
	shellCmds      []string
	screenshotJPEG []byte
	hilogStreamFn  func(filter string) (net.Conn, error)
	shellStreamFn  func() (net.Conn, error)
}

func (f *fakeHarmonyProvider) DiscoverDevices(_ context.Context) ([]protocol.DeviceSnapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	cp := make([]protocol.DeviceSnapshot, len(f.devices))
	copy(cp, f.devices)
	return cp, nil
}

func (f *fakeHarmonyProvider) ListApps(_ context.Context, _ string, includeSystem bool) ([]protocol.AppPackageInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []protocol.AppPackageInfo
	for _, a := range f.apps {
		if !includeSystem && a.IsSystem {
			continue
		}
		out = append(out, a)
	}
	return out, nil
}

func (f *fakeHarmonyProvider) InstallHAP(_ context.Context, _, localPath string) error {
	b, err := readFileBytes(localPath)
	if err != nil {
		return err
	}
	f.mu.Lock()
	f.installedHAP = b
	f.mu.Unlock()
	return nil
}

func (f *fakeHarmonyProvider) LaunchApp(_ context.Context, _, bundle string) error {
	f.mu.Lock()
	f.launchedApp = bundle
	f.mu.Unlock()
	return nil
}

func (f *fakeHarmonyProvider) StopApp(_ context.Context, _, bundle string) error {
	f.mu.Lock()
	f.stoppedApp = bundle
	f.mu.Unlock()
	return nil
}

func (f *fakeHarmonyProvider) UninstallApp(_ context.Context, _, bundle string) error {
	f.mu.Lock()
	f.uninstalledApp = bundle
	f.mu.Unlock()
	return nil
}

func (f *fakeHarmonyProvider) PushFile(_ context.Context, _, localPath, remoteDir, fileName string) (protocol.FilePushResult, error) {
	b, err := readFileBytes(localPath)
	if err != nil {
		return protocol.FilePushResult{}, err
	}
	dir := strings.TrimSpace(remoteDir)
	if dir == "" {
		dir = "/data/local/tmp/Download"
	}
	remote := dir + "/" + fileName
	f.mu.Lock()
	f.pushedPath = remote
	f.pushedBytes = b
	f.mu.Unlock()
	return protocol.FilePushResult{RemotePath: remote, SizeBytes: int64(len(b))}, nil
}

func (f *fakeHarmonyProvider) DumpUIHierarchy(_ context.Context, udid string, w, h int) (protocol.UIHierarchyResult, error) {
	f.mu.Lock()
	res := f.uiResult
	f.mu.Unlock()
	res.Serial = udid
	res.Width = w
	res.Height = h
	return res, nil
}

func (f *fakeHarmonyProvider) ClearHilog(_ context.Context, _ string) error {
	f.mu.Lock()
	f.clearedHilog = true
	f.mu.Unlock()
	return nil
}

func (f *fakeHarmonyProvider) OpenHilogStream(_ context.Context, _, filter string) (ioReadWriteCloser, error) {
	if f.hilogStreamFn != nil {
		return f.hilogStreamFn(filter)
	}
	c1, c2 := net.Pipe()
	_ = c2.Close()
	return c1, nil
}

func (f *fakeHarmonyProvider) OpenShellStream(_ context.Context, _ string) (ioReadWriteCloser, error) {
	if f.shellStreamFn != nil {
		return f.shellStreamFn()
	}
	c1, c2 := net.Pipe()
	_ = c2.Close()
	return c1, nil
}

func (f *fakeHarmonyProvider) ExecShellAction(_ context.Context, _, cmd string) error {
	f.mu.Lock()
	f.shellCmds = append(f.shellCmds, cmd)
	f.mu.Unlock()
	return nil
}

func (f *fakeHarmonyProvider) CaptureScreenJPEG(_ context.Context, _, _ string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return bytes.Clone(f.screenshotJPEG), nil
}

func TestRuntime_HarmonyOSHotplugAppsFilePushHilogShellAndAutomation(t *testing.T) {
	bridge := newM2FakeBridge()
	bridge.transfers["tr_hap_01"] = []byte("FAKE_HARMONY_HAP_BINARY")

	baseADB := newFakeADB()
	baseADB.initial["Qin2Pro1911000823"] = "device"
	baseADB.snapshots["Qin2Pro1911000823"] = protocol.DeviceSnapshot{
		Serial:   "Qin2Pro1911000823",
		Platform: protocol.PlatformAndroid,
		Model:    "Qin 2 Pro",
		Width:    576,
		Height:   1440,
		SDKInt:   28,
	}
	var androidPushedPath string
	var androidPushedData []byte
	adbWithPush := &filePushFakeADB{
		m2FakeADB: &m2FakeADB{fakeADB: baseADB},
		onPush: func(localPath, remotePath string) error {
			b, err := os.ReadFile(localPath)
			if err != nil {
				return err
			}
			androidPushedPath = remotePath
			androidPushedData = b
			return nil
		},
	}

	const hmUDID = "FMR0224912000888"
	baseADB.inspectErrs[hmUDID] = io.ErrUnexpectedEOF

	fakeJPEG := []byte{0xff, 0xd8, 0xff, 0xe0, 0x00, 0x10, 0xff, 0xd9}
	hmMock := &fakeHarmonyProvider{
		devices: []protocol.DeviceSnapshot{
			{
				Serial:         hmUDID,
				Platform:       protocol.PlatformHarmonyOS,
				ConnectionType: protocol.ConnectionUSB,
				Brand:          "HUAWEI",
				Model:          "ALN-AL00",
				OSVersion:      "HarmonyOS NEXT 5.0.0",
				AndroidVersion: "HarmonyOS NEXT 5.0.0",
				SDKInt:         13,
				Width:          1260,
				Height:         2720,
				Battery:        88,
			},
		},
		apps: []protocol.AppPackageInfo{
			{PackageName: "com.example.hmapp", IsSystem: false},
			{PackageName: "com.ohos.systemui", IsSystem: true},
		},
		uiResult: protocol.UIHierarchyResult{
			DumpSource: protocol.UIDumpSourceHarmonyUITest,
			Root:       protocol.UINode{ID: "0", ClassName: "root"},
		},
		screenshotJPEG: fakeJPEG,
		hilogStreamFn: func(_ string) (net.Conn, error) {
			c1, c2 := net.Pipe()
			go func() {
				_, _ = c2.Write([]byte("12-11 08:00:00.000 1024 1024 I A00001/HMApp: hilog_ready\n"))
				buf := make([]byte, 32)
				_, _ = c2.Read(buf)
			}()
			return c1, nil
		},
		shellStreamFn: func() (net.Conn, error) {
			c1, c2 := net.Pipe()
			go func() {
				defer c2.Close()
				buf := make([]byte, 128)
				n, err := c2.Read(buf)
				if err == nil && n > 0 {
					_, _ = c2.Write([]byte("HDC_SH:" + string(buf[:n])))
				}
			}()
			return c1, nil
		},
	}

	rt, err := NewRuntime(Config{
		AgentID:             "agent-tristack",
		Bridge:              bridge,
		ADB:                 adbWithPush,
		Harmony:             hmMock,
		HarmonyPollInterval: 40 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}

	runCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = rt.Run(runCtx) }()

	_ = bridge.waitForControl(t, protocol.CtrlAgentRegister, 2*time.Second)
	hmUpsert := bridge.waitForControl(t, protocol.CtrlDeviceUpsert, 2*time.Second)
	hmSnap, err := protocol.DecodeControlPayload[protocol.DeviceSnapshot](hmUpsert)
	if err != nil || hmSnap.Serial != hmUDID || hmSnap.Platform != protocol.PlatformHarmonyOS {
		t.Fatalf("expected HarmonyOS device.upsert, got %+v err=%v", hmSnap, err)
	}

	// Verify ADB hotplug updates do NOT clobber online HarmonyOS device!
	baseADB.trackCh <- map[string]string{"Qin2Pro1911000823": "device"}
	time.Sleep(50 * time.Millisecond)
	devs := rt.Devices()
	if len(devs) != 2 {
		t.Fatalf("expected both Android and HarmonyOS devices online (2), got %d: %+v", len(devs), devs)
	}

	ctx := context.Background()

	// 1. CtrlAppsList on HarmonyOS
	listEnv, _ := protocol.NewControlEnvelope(protocol.CtrlAppsList, "hm_1", 1, protocol.AppsListPayload{Serial: hmUDID})
	listAck, err := rt.HandleControl(ctx, listEnv)
	if err != nil || !listAck.OK {
		t.Fatalf("Harmony CtrlAppsList failed: ack=%+v err=%v", listAck, err)
	}
	hmApps, err := protocol.DecodeControlAckData[[]protocol.AppPackageInfo](listAck)
	if err != nil || len(hmApps) != 1 || hmApps[0].PackageName != "com.example.hmapp" {
		t.Fatalf("unexpected Harmony apps: %+v err=%v", hmApps, err)
	}

	// 2. CtrlAppInstall (.hap), Launch, Stop, Uninstall on HarmonyOS
	instEnv, _ := protocol.NewControlEnvelope(protocol.CtrlAppInstall, "hm_2", 1, protocol.AppInstallPayload{
		Serial:     hmUDID,
		FileName:   "entry-default.hap",
		TransferID: "tr_hap_01",
	})
	if ack, err := rt.HandleControl(ctx, instEnv); err != nil || !ack.OK {
		t.Fatalf("Harmony CtrlAppInstall failed: ack=%+v err=%v", ack, err)
	}
	if string(hmMock.installedHAP) != "FAKE_HARMONY_HAP_BINARY" {
		t.Fatalf("installedHAP = %q", string(hmMock.installedHAP))
	}
	for _, ct := range []protocol.ControlType{protocol.CtrlAppLaunch, protocol.CtrlAppStop, protocol.CtrlAppUninstall} {
		env, _ := protocol.NewControlEnvelope(ct, "hm_act", 1, protocol.AppPackagePayload{
			Serial:      hmUDID,
			PackageName: "com.example.hmapp",
		})
		if ack, err := rt.HandleControl(ctx, env); err != nil || !ack.OK {
			t.Fatalf("Harmony %s failed: ack=%+v err=%v", ct, ack, err)
		}
	}
	if hmMock.launchedApp != "com.example.hmapp" || hmMock.stoppedApp != "com.example.hmapp" || hmMock.uninstalledApp != "com.example.hmapp" {
		t.Fatalf("Harmony lifecycle mismatch: launch=%q stop=%q uninst=%q", hmMock.launchedApp, hmMock.stoppedApp, hmMock.uninstalledApp)
	}

	// 3. CtrlFilePush on BOTH HarmonyOS and Android (with path traversal sanitization)
	pushPayloadB64 := base64.StdEncoding.EncodeToString([]byte("HELLO_DIRECT_PUSH"))
	hmPushEnv, _ := protocol.NewControlEnvelope(protocol.CtrlFilePush, "hm_push", 1, protocol.FilePushPayload{
		Serial:     hmUDID,
		FileName:   "../secret/config.json",
		DataBase64: pushPayloadB64,
	})
	hmPushAck, err := rt.HandleControl(ctx, hmPushEnv)
	if err != nil || !hmPushAck.OK {
		t.Fatalf("Harmony CtrlFilePush failed: ack=%+v err=%v", hmPushAck, err)
	}
	hmPushRes, _ := protocol.DecodeControlAckData[protocol.FilePushResult](hmPushAck)
	if hmPushRes.RemotePath != "/data/local/tmp/Download/config.json" || string(hmMock.pushedBytes) != "HELLO_DIRECT_PUSH" {
		t.Fatalf("unexpected Harmony FilePushResult: %+v data=%q", hmPushRes, string(hmMock.pushedBytes))
	}

	andPushEnv, _ := protocol.NewControlEnvelope(protocol.CtrlFilePush, "and_push", 1, protocol.FilePushPayload{
		Serial:     "Qin2Pro1911000823",
		FileName:   "../../demo_video.mp4",
		DataBase64: pushPayloadB64,
	})
	andPushAck, err := rt.HandleControl(ctx, andPushEnv)
	if err != nil || !andPushAck.OK {
		t.Fatalf("Android CtrlFilePush failed: ack=%+v err=%v", andPushAck, err)
	}
	andPushRes, _ := protocol.DecodeControlAckData[protocol.FilePushResult](andPushAck)
	if andPushRes.RemotePath != "/sdcard/Download/demo_video.mp4" || androidPushedPath != "/sdcard/Download/demo_video.mp4" || string(androidPushedData) != "HELLO_DIRECT_PUSH" {
		t.Fatalf("unexpected Android FilePushResult: %+v path=%q data=%q", andPushRes, androidPushedPath, string(androidPushedData))
	}

	// 4. CtrlUIDump on HarmonyOS
	uiEnv, _ := protocol.NewControlEnvelope(protocol.CtrlUIDump, "hm_ui", 1, protocol.UIDumpPayload{Serial: hmUDID})
	uiAck, err := rt.HandleControl(ctx, uiEnv)
	if err != nil || !uiAck.OK {
		t.Fatalf("Harmony CtrlUIDump failed: ack=%+v err=%v", uiAck, err)
	}
	uiTree, _ := protocol.DecodeControlAckData[protocol.UIHierarchyResult](uiAck)
	if uiTree.DumpSource != protocol.UIDumpSourceHarmonyUITest || uiTree.Width != 1260 || uiTree.Height != 2720 {
		t.Fatalf("unexpected Harmony UI dump: %+v", uiTree)
	}

	// 5. Hilog clear, Hilog stream, and interactive HDC Shell stream
	clrEnv, _ := protocol.NewControlEnvelope(protocol.CtrlLogcatClear, "hm_clr", 1, protocol.LogcatClearPayload{Serial: hmUDID})
	if ack, err := rt.HandleControl(ctx, clrEnv); err != nil || !ack.OK || !hmMock.clearedHilog {
		t.Fatalf("Harmony CtrlLogcatClear failed: ack=%+v err=%v", ack, err)
	}

	hilogEnv, _ := protocol.NewControlEnvelope(protocol.CtrlLogcatStart, "hm_hl", 1, protocol.LogcatStartPayload{
		StreamID: "hm_hilog_1",
		Serial:   hmUDID,
	})
	if ack, err := rt.HandleControl(ctx, hilogEnv); err != nil || !ack.OK {
		t.Fatalf("Harmony CtrlLogcatStart failed: ack=%+v err=%v", ack, err)
	}
	bridge.mu.Lock()
	hlPipe := bridge.realPipes["hm_hilog_1"]
	bridge.mu.Unlock()
	ioCtx, ioCancel := context.WithTimeout(ctx, 2*time.Second)
	defer ioCancel()
	hlChunk, err := hlPipe.RecvBinaryFrame(ioCtx)
	if err != nil || !strings.Contains(string(hlChunk), "hilog_ready") {
		t.Fatalf("Harmony hilog recv = %q err=%v", string(hlChunk), err)
	}

	shEnv, _ := protocol.NewControlEnvelope(protocol.CtrlShellStart, "hm_sh", 1, protocol.ShellStartPayload{
		StreamID: "hm_shell_1",
		Serial:   hmUDID,
	})
	if ack, err := rt.HandleControl(ctx, shEnv); err != nil || !ack.OK {
		t.Fatalf("Harmony CtrlShellStart failed: ack=%+v err=%v", ack, err)
	}
	bridge.mu.Lock()
	shPipe := bridge.realPipes["hm_shell_1"]
	bridge.mu.Unlock()
	_ = shPipe.SendBinaryFrame(ioCtx, []byte("param get const.ohos.fullname\n"))
	shReply, err := shPipe.RecvBinaryFrame(ioCtx)
	if err != nil || string(shReply) != "HDC_SH:param get const.ohos.fullname\n" {
		t.Fatalf("Harmony shell reply = %q err=%v", string(shReply), err)
	}

	// 6. CtrlAutomationAction on HarmonyOS
	for _, pl := range []protocol.AutomationActionPayload{
		{Serial: hmUDID, Action: protocol.AutomationActionTap, X: 300, Y: 500},
		{Serial: hmUDID, Action: protocol.AutomationActionDoubleTap, X: 300, Y: 500},
		{Serial: hmUDID, Action: protocol.AutomationActionLongPress, X: 400, Y: 600, DurationMs: 800},
		{Serial: hmUDID, Action: protocol.AutomationActionSwipe, X: 500, Y: 1800, EndX: 500, EndY: 600, DurationMs: 400},
		{Serial: hmUDID, Action: protocol.AutomationActionInputText, X: 300, Y: 500, Text: "鸿蒙NEXT'$(uname)"},
		{Serial: hmUDID, Action: protocol.AutomationActionKeyEvent, KeyCode: 3},
		{Serial: hmUDID, Action: protocol.AutomationActionScreenshot},
	} {
		env, _ := protocol.NewControlEnvelope(protocol.CtrlAutomationAction, "hm_auto", 1, pl)
		ack, aErr := rt.HandleControl(ctx, env)
		if aErr != nil || !ack.OK {
			t.Fatalf("Harmony automation %s failed: ack=%+v err=%v", pl.Action, ack, aErr)
		}
		if pl.Action == protocol.AutomationActionScreenshot {
			res, _ := protocol.DecodeControlAckData[protocol.AutomationActionResult](ack)
			if res.ScreenshotBase64 != base64.StdEncoding.EncodeToString(fakeJPEG) {
				t.Fatalf("Harmony screenshot mismatch: %q", res.ScreenshotBase64)
			}
		}
	}

	hmMock.mu.Lock()
	gotCmds := strings.Join(hmMock.shellCmds, "\n")
	hmMock.mu.Unlock()
	for _, want := range []string{
		"uitest uiInput click 300 500",
		"uitest uiInput doubleClick 300 500",
		"uitest uiInput longClick 400 600",
		"uitest uiInput swipe 500 1800 500 600 3000",
		`uitest uiInput inputText 300 500 '鸿蒙NEXT'\''$(uname)'`,
		"uitest uiInput keyEvent Home",
	} {
		if !strings.Contains(gotCmds, want) {
			t.Fatalf("missing Harmony automation shell cmd %q in:\n%s", want, gotCmds)
		}
	}

	// 7. Unplug HarmonyOS device -> expect CtrlDeviceOffline while Android stays online!
	hmMock.mu.Lock()
	hmMock.devices = nil
	hmMock.mu.Unlock()

	offEnv := bridge.waitForControl(t, protocol.CtrlDeviceOffline, 2*time.Second)
	offPl, _ := protocol.DecodeControlPayload[protocol.DeviceOfflinePayload](offEnv)
	if offPl.Serial != hmUDID {
		t.Fatalf("expected HarmonyOS device.offline for %s, got %+v", hmUDID, offPl)
	}
	remaining := rt.Devices()
	if len(remaining) != 1 || remaining[0].Serial != "Qin2Pro1911000823" {
		t.Fatalf("expected Android device to remain untouched after HarmonyOS unplug, got %+v", remaining)
	}
}

type filePushFakeADB struct {
	*m2FakeADB
	onPush func(localPath, remotePath string) error
}

func (a *filePushFakeADB) PushFile(_ context.Context, _, localPath, remotePath string, _ uint32) error {
	if a.onPush != nil {
		return a.onPush(localPath, remotePath)
	}
	return nil
}

type clipboardFallbackFakeSession struct {
	*fakeActiveSession
	touchFallback atomic.Bool
	clipMu        sync.Mutex
	clipboardText string
}

func (s *clipboardFallbackFakeSession) IsTouchFallback() bool {
	return s.touchFallback.Load()
}

func (s *clipboardFallbackFakeSession) SetClipboard(_ context.Context, text string) error {
	s.clipMu.Lock()
	s.clipboardText = text
	s.clipMu.Unlock()
	return nil
}

func TestRuntime_TouchFallbackPropagationAndNonASCIIInputStrategies(t *testing.T) {
	bridge := newFakeBridge()
	baseADB := newFakeADB()
	const serial = "Xiaomi14HyperOS"
	baseADB.initial[serial] = "device"
	baseADB.snapshots[serial] = protocol.DeviceSnapshot{
		Serial:   serial,
		Platform: protocol.PlatformAndroid,
		Brand:    "Xiaomi",
		Model:    "23127PN0CC",
		Width:    1080,
		Height:   2400,
		Battery:  90,
	}
	baseADB.batteries[serial] = 90

	var imeMu sync.Mutex
	currentIME := "com.sohu.inputmethod.sogou/.SogouIME"
	var shellCalls []string

	customADB := &m2FakeADB{
		fakeADB: baseADB,
		shellStreamHook: func(cmd string) (net.Conn, error) {
			imeMu.Lock()
			shellCalls = append(shellCalls, cmd)
			ime := currentIME
			imeMu.Unlock()

			c1, c2 := net.Pipe()
			go func() {
				defer c2.Close()
				if cmd == "settings get secure default_input_method" {
					_, _ = c2.Write([]byte(ime + "\n"))
				}
			}()
			return c1, nil
		},
	}

	var activeSess *clipboardFallbackFakeSession
	var fireTouchFallback func()

	rt, err := NewRuntime(Config{
		AgentID:                "agent-touch-fb",
		Bridge:                 bridge,
		ADB:                    customADB,
		BatteryRefreshInterval: 50 * time.Millisecond,
		SessionStarter: func(_ context.Context, params SessionStartParams) (ActiveSession, error) {
			s := &clipboardFallbackFakeSession{
				fakeActiveSession: &fakeActiveSession{
					id:     params.SessionID,
					serial: params.Serial,
					pipe:   params.Pipe,
					onExit: params.OnExit,
				},
			}
			activeSess = s
			fireTouchFallback = func() {
				s.touchFallback.Store(true)
				if params.OnTouchFallback != nil {
					params.OnTouchFallback()
				}
			}
			return s, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	runCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = rt.Run(runCtx) }()
	_ = bridge.waitForControl(t, protocol.CtrlAgentRegister, time.Second)

	ctx := context.Background()

	// 1. Headless non-ASCII InputText (no active Scrcpy session, standard IME) -> sequential `cmd clipboard set-text ...; input keyevent 279`
	inEnv1, _ := protocol.NewControlEnvelope(protocol.CtrlAutomationAction, "in_1", 1, protocol.AutomationActionPayload{
		Serial: serial,
		Action: protocol.AutomationActionInputText,
		Text:   "搜狗输入法\n测试",
	})
	if ack, err := rt.HandleControl(ctx, inEnv1); err != nil || !ack.OK {
		t.Fatalf("headless standard IME InputText failed: ack=%+v err=%v", ack, err)
	}

	// 2. Headless non-ASCII InputText with ADBKeyboard active -> `am broadcast -a ADB_INPUT_B64 --es msg <b64>`
	imeMu.Lock()
	currentIME = "com.android.adbkeyboard/.AdbIME"
	imeMu.Unlock()
	inEnv2, _ := protocol.NewControlEnvelope(protocol.CtrlAutomationAction, "in_2", 1, protocol.AutomationActionPayload{
		Serial: serial,
		Action: protocol.AutomationActionInputText,
		Text:   "广播Base64",
	})
	if ack, err := rt.HandleControl(ctx, inEnv2); err != nil || !ack.OK {
		t.Fatalf("headless ADBKeyboard InputText failed: ack=%+v err=%v", ack, err)
	}

	// 3. Start session -> trigger OnTouchFallback -> verify DeviceSnapshot.TouchFallback == true emitted via CtrlDeviceUpsert!
	startEnv, _ := protocol.NewControlEnvelope(protocol.CtrlSessionStart, "s_start", 1, protocol.SessionStartPayload{
		SessionID: "ses_miui_1",
		Serial:    serial,
		MaxSize:   720,
	})
	if ack, err := rt.HandleControl(ctx, startEnv); err != nil || !ack.OK {
		t.Fatalf("CtrlSessionStart failed: ack=%+v err=%v", ack, err)
	}

	fireTouchFallback()
	upEnv := bridge.waitForControl(t, protocol.CtrlDeviceUpsert, time.Second)
	upSnap, err := protocol.DecodeControlPayload[protocol.DeviceSnapshot](upEnv)
	if err != nil || !upSnap.TouchFallback {
		t.Fatalf("expected CtrlDeviceUpsert with TouchFallback=true, got %+v err=%v", upSnap, err)
	}

	// Battery refresh must preserve TouchFallback=true!
	baseADB.mu.Lock()
	baseADB.batteries[serial] = 84
	baseADB.mu.Unlock()
	batEnv := bridge.waitForControl(t, protocol.CtrlDeviceUpsert, time.Second)
	batSnap, _ := protocol.DecodeControlPayload[protocol.DeviceSnapshot](batEnv)
	if batSnap.Battery != 84 || !batSnap.TouchFallback {
		t.Fatalf("expected battery update to preserve TouchFallback=true, got %+v", batSnap)
	}

	// 4. Non-ASCII InputText while Scrcpy session is active -> uses ClipboardSetter.SetClipboard + `input keyevent 279`!
	inEnv3, _ := protocol.NewControlEnvelope(protocol.CtrlAutomationAction, "in_3", 1, protocol.AutomationActionPayload{
		Serial: serial,
		Action: protocol.AutomationActionInputText,
		Text:   "Scrcpy剪贴板直传",
	})
	if ack, err := rt.HandleControl(ctx, inEnv3); err != nil || !ack.OK {
		t.Fatalf("active-session ClipboardSetter InputText failed: ack=%+v err=%v", ack, err)
	}
	activeSess.clipMu.Lock()
	gotClip := activeSess.clipboardText
	activeSess.clipMu.Unlock()
	if gotClip != "Scrcpy剪贴板直传" {
		t.Fatalf("ClipboardSetter got %q, want Scrcpy剪贴板直传", gotClip)
	}

	// 5. Stop session -> verify TouchFallback resets to false and emits CtrlDeviceUpsert!
	stopEnv, _ := protocol.NewControlEnvelope(protocol.CtrlSessionStop, "s_stop", 1, protocol.SessionStopPayload{
		SessionID: "ses_miui_1",
	})
	if ack, err := rt.HandleControl(ctx, stopEnv); err != nil || !ack.OK {
		t.Fatalf("CtrlSessionStop failed: ack=%+v err=%v", ack, err)
	}
	resetEnv := bridge.waitForControl(t, protocol.CtrlDeviceUpsert, time.Second)
	resetSnap, _ := protocol.DecodeControlPayload[protocol.DeviceSnapshot](resetEnv)
	if resetSnap.TouchFallback {
		t.Fatalf("expected TouchFallback=false after session stop, got %+v", resetSnap)
	}

	imeMu.Lock()
	joinedCalls := strings.Join(shellCalls, "\n")
	imeMu.Unlock()
	wantB64 := base64.StdEncoding.EncodeToString([]byte("广播Base64"))
	for _, want := range []string{
		"cmd clipboard set-text '搜狗输入法测试' >/dev/null 2>&1; input keyevent 279",
		"am broadcast -a ADB_INPUT_B64 --es msg '" + wantB64 + "'",
		"input keyevent 279",
	} {
		if !strings.Contains(joinedCalls, want) {
			t.Fatalf("missing expected shell command %q in:\n%s", want, joinedCalls)
		}
	}
	if strings.Contains(joinedCalls, "ADB_INPUT_TEXT") {
		t.Fatalf("broken ADB_INPUT_TEXT || short-circuit must not appear in:\n%s", joinedCalls)
	}
}

func TestM2_IOSIPAInstallHelperAndLstatSymlinkRejection(t *testing.T) {
	ctx := context.Background()
	tmpDir := t.TempDir()
	realIPA := filepath.Join(tmpDir, "demo.ipa")
	if err := os.WriteFile(realIPA, []byte("PK\x03\x04MOCK_IPA"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 1. ideviceinstaller primary path
	var recordedCalls []string
	err := InstallIOSIPAWithRunner(
		ctx,
		"00008110-001A2B3C4D5E6F",
		realIPA,
		func(bin string) (string, error) {
			if bin == "ideviceinstaller" {
				return "/usr/local/bin/ideviceinstaller", nil
			}
			return "", errors.New("not found")
		},
		func(_ context.Context, name string, args ...string) ([]byte, error) {
			recordedCalls = append(recordedCalls, name+" "+strings.Join(args, " "))
			return []byte("Install: Complete\n"), nil
		},
	)
	if err != nil || len(recordedCalls) != 1 || !strings.Contains(recordedCalls[0], "-u 00008110-001A2B3C4D5E6F -i ") {
		t.Fatalf("ideviceinstaller path unexpected: err=%v calls=%v", err, recordedCalls)
	}

	// 2. Fallback to macOS xcrun devicectl when ideviceinstaller is absent
	recordedCalls = nil
	err = InstallIOSIPAWithRunner(
		ctx,
		"00008110-001A2B3C4D5E6F",
		realIPA,
		func(bin string) (string, error) {
			if bin == "xcrun" {
				return "/usr/bin/xcrun", nil
			}
			return "", errors.New("not found")
		},
		func(_ context.Context, name string, args ...string) ([]byte, error) {
			recordedCalls = append(recordedCalls, name+" "+strings.Join(args, " "))
			return []byte("App installed\n"), nil
		},
	)
	if err != nil || len(recordedCalls) != 1 || !strings.Contains(recordedCalls[0], "devicectl device install app --device 00008110-001A2B3C4D5E6F ") {
		t.Fatalf("xcrun devicectl fallback unexpected: err=%v calls=%v", err, recordedCalls)
	}

	// 3. Clear descriptive error when neither host tool is installed
	err = InstallIOSIPAWithRunner(
		ctx,
		"00008110-001A2B3C4D5E6F",
		realIPA,
		func(string) (string, error) { return "", errors.New("not found") },
		func(context.Context, string, ...string) ([]byte, error) { return nil, nil },
	)
	if err == nil || !strings.Contains(err.Error(), "ideviceinstaller") || !strings.Contains(err.Error(), "xcrun devicectl") {
		t.Fatalf("expected descriptive missing-tool error, got %v", err)
	}

	// 4. Symlink rejection via os.Lstat across InstallIOSIPAWithRunner, Runtime CtrlAppInstall, and Runtime CtrlFilePush
	symPath := filepath.Join(tmpDir, "sym.ipa")
	if sErr := os.Symlink(realIPA, symPath); sErr == nil {
		if err := InstallIOSIPAWithRunner(ctx, "00008110-001A2B3C4D5E6F", symPath, nil, nil); err == nil {
			t.Fatal("expected InstallIOSIPAWithRunner to reject symlink via os.Lstat")
		}

		bridge := newFakeBridge()
		baseADB := newFakeADB()
		baseADB.initial["Qin2Pro1911000823"] = "device"
		baseADB.snapshots["Qin2Pro1911000823"] = protocol.DeviceSnapshot{
			Serial:   "Qin2Pro1911000823",
			Platform: protocol.PlatformAndroid,
			SDKInt:   28,
			Width:    576,
			Height:   1440,
		}
		rt, err := NewRuntime(Config{
			Embedded: true,
			Bridge:   bridge,
			ADB:      &m2FakeADB{fakeADB: baseADB},
		})
		if err != nil {
			t.Fatal(err)
		}
		defer rt.Close()

		instEnv, _ := protocol.NewControlEnvelope(protocol.CtrlAppInstall, "sym_inst", 1, protocol.AppInstallPayload{
			Serial:    "Qin2Pro1911000823",
			LocalPath: symPath,
		})
		if ack, _ := rt.HandleControl(ctx, instEnv); ack.OK {
			t.Fatal("expected CtrlAppInstall to reject symlink LocalPath via os.Lstat")
		}

		pushEnv, _ := protocol.NewControlEnvelope(protocol.CtrlFilePush, "sym_push", 1, protocol.FilePushPayload{
			Serial:    "Qin2Pro1911000823",
			FileName:  "leak.txt",
			LocalPath: symPath,
		})
		if ack, _ := rt.HandleControl(ctx, pushEnv); ack.OK {
			t.Fatal("expected CtrlFilePush to reject symlink LocalPath via os.Lstat")
		}
	}
}
