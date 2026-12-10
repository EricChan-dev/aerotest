package agentcore

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/EricChan-dev/aerotest/packages/protocol"
)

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
