package agentcore

import (
	"context"
	"io"
	"net"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/EricChan-dev/aerotest/packages/protocol"
)

type fakeBridge struct {
	mu       sync.Mutex
	controls []protocol.ControlEnvelope
	ctrlCh   chan protocol.ControlEnvelope
	pipes    map[string]*fakePipe
	closed   atomic.Bool
}

func newFakeBridge() *fakeBridge {
	return &fakeBridge{
		ctrlCh: make(chan protocol.ControlEnvelope, 64),
		pipes:  make(map[string]*fakePipe),
	}
}

func (b *fakeBridge) SendControl(ctx context.Context, env protocol.ControlEnvelope) error {
	b.mu.Lock()
	b.controls = append(b.controls, env)
	b.mu.Unlock()
	select {
	case b.ctrlCh <- env:
	default:
	}
	return nil
}

func (b *fakeBridge) OpenSessionStream(ctx context.Context, sessionID string) (protocol.StreamPipe, error) {
	p := &fakePipe{sessionID: sessionID, closedCh: make(chan struct{})}
	b.mu.Lock()
	b.pipes[sessionID] = p
	b.mu.Unlock()
	return p, nil
}

func (b *fakeBridge) Run(ctx context.Context, handler protocol.ControlHandler) error {
	<-ctx.Done()
	return nil
}

func (b *fakeBridge) Close() error {
	b.closed.Store(true)
	return nil
}

func (b *fakeBridge) waitForControl(t *testing.T, want protocol.ControlType, timeout time.Duration) protocol.ControlEnvelope {
	t.Helper()
	deadline := time.After(timeout)
	for {
		select {
		case env := <-b.ctrlCh:
			if env.Type == want {
				return env
			}
		case <-deadline:
			t.Fatalf("timed out waiting for control envelope %q", want)
			return protocol.ControlEnvelope{}
		}
	}
}

type fakePipe struct {
	sessionID string
	closeOnce sync.Once
	closedCh  chan struct{}
}

func (p *fakePipe) SessionID() string { return p.sessionID }
func (p *fakePipe) SendBinaryFrame(ctx context.Context, frame []byte) error {
	return nil
}
func (p *fakePipe) RecvBinaryFrame(ctx context.Context) ([]byte, error) {
	select {
	case <-p.closedCh:
		return nil, io.EOF
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}
func (p *fakePipe) Close() error {
	p.closeOnce.Do(func() { close(p.closedCh) })
	return nil
}

type fakeADB struct {
	mu          sync.Mutex
	initial     map[string]string
	snapshots   map[string]protocol.DeviceSnapshot
	batteries   map[string]int
	inspectErrs map[string]error
	trackCh     chan map[string]string
}

func newFakeADB() *fakeADB {
	return &fakeADB{
		initial:     make(map[string]string),
		snapshots:   make(map[string]protocol.DeviceSnapshot),
		batteries:   make(map[string]int),
		inspectErrs: make(map[string]error),
		trackCh:     make(chan map[string]string, 16),
	}
}

func (a *fakeADB) ListDevices(ctx context.Context) (map[string]string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	cp := make(map[string]string, len(a.initial))
	for k, v := range a.initial {
		cp[k] = v
	}
	return cp, nil
}

func (a *fakeADB) TrackDevices(ctx context.Context, onChange func(devices map[string]string)) error {
	for {
		select {
		case <-ctx.Done():
			return nil
		case snap := <-a.trackCh:
			if onChange != nil {
				onChange(snap)
			}
		}
	}
}

func (a *fakeADB) InspectDevice(ctx context.Context, serial string) (protocol.DeviceSnapshot, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.inspectErrs[serial]; err != nil {
		return protocol.DeviceSnapshot{}, err
	}
	s := a.snapshots[serial]
	if bat, ok := a.batteries[serial]; ok {
		s.Battery = bat
	}
	return s, nil
}

func (a *fakeADB) ReadBattery(ctx context.Context, serial string) (int, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.batteries[serial], nil
}

func (a *fakeADB) PushFile(ctx context.Context, serial, localPath, remotePath string, perm uint32) error {
	return nil
}
func (a *fakeADB) ForwardLocalAbstract(ctx context.Context, serial string, localPort int, abstractName string) error {
	return nil
}
func (a *fakeADB) RemoveForward(ctx context.Context, serial string, localPort int) error {
	return nil
}
func (a *fakeADB) OpenShellStream(ctx context.Context, serial string, cmd string) (net.Conn, error) {
	c1, c2 := net.Pipe()
	_ = c2.Close()
	return c1, nil
}

type fakeActiveSession struct {
	id            string
	serial        string
	mu            sync.Mutex
	quality       protocol.QualityConfig
	keyframes     int
	stopped       atomic.Bool
	pipe          protocol.StreamPipe
	onExit        func(err error)
}

func (s *fakeActiveSession) ID() string     { return s.id }
func (s *fakeActiveSession) Serial() string { return s.serial }

func (s *fakeActiveSession) UpdateQuality(ctx context.Context, q protocol.QualityConfig) error {
	s.mu.Lock()
	s.quality = q
	s.mu.Unlock()
	return nil
}

func (s *fakeActiveSession) RequestKeyframe(ctx context.Context) error {
	s.mu.Lock()
	s.keyframes++
	s.mu.Unlock()
	return nil
}

func (s *fakeActiveSession) Stop() error {
	s.stopped.Store(true)
	if s.pipe != nil {
		_ = s.pipe.Close()
	}
	return nil
}

func TestRuntime_RegisterHotplugBatterySessionLifecycleAndUnplugTeardown(t *testing.T) {
	bridge := newFakeBridge()
	adbMock := newFakeADB()

	qinSnap := protocol.DeviceSnapshot{
		Serial:         "Qin2Pro1911000823",
		Brand:          "Qin",
		Model:          "Qin 2 Pro",
		AndroidVersion: "9",
		SDKInt:         28,
		ABI:            "arm64-v8a",
		Width:          576,
		Height:         1440,
		Battery:        85,
		State:          protocol.DeviceStateIdle,
	}
	pixelSnap := protocol.DeviceSnapshot{
		Serial:         "Pixel7Pro",
		Brand:          "google",
		Model:          "Pixel 7 Pro",
		AndroidVersion: "14",
		SDKInt:         34,
		ABI:            "arm64-v8a",
		Width:          1440,
		Height:         3120,
		Battery:        92,
		State:          protocol.DeviceStateIdle,
	}

	adbMock.initial["Qin2Pro1911000823"] = "device"
	adbMock.snapshots["Qin2Pro1911000823"] = qinSnap
	adbMock.batteries["Qin2Pro1911000823"] = 85
	adbMock.snapshots["Pixel7Pro"] = pixelSnap
	adbMock.batteries["Pixel7Pro"] = 92

	var sessionsMu sync.Mutex
	createdSessions := make(map[string]*fakeActiveSession)

	rt, err := NewRuntime(Config{
		AgentID:                "agent-mac-01",
		AgentName:              "Mac Studio Lab",
		Embedded:               false,
		Bridge:                 bridge,
		ADB:                    adbMock,
		BatteryRefreshInterval: 40 * time.Millisecond,
		HeartbeatInterval:      60 * time.Millisecond,
		SessionStarter: func(ctx context.Context, params SessionStartParams) (ActiveSession, error) {
			fs := &fakeActiveSession{
				id:      params.SessionID,
				serial:  params.Serial,
				quality: params.Quality,
				pipe:    params.Pipe,
				onExit:  params.OnExit,
			}
			sessionsMu.Lock()
			createdSessions[params.SessionID] = fs
			sessionsMu.Unlock()
			return fs, nil
		},
	})
	if err != nil {
		t.Fatalf("NewRuntime() error: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	runDone := make(chan error, 1)
	go func() {
		runDone <- rt.Run(ctx)
	}()

	// 1. Expect initial agent.register with Qin 2 Pro snapshot
	regEnv := bridge.waitForControl(t, protocol.CtrlAgentRegister, 2*time.Second)
	regPl, err := protocol.DecodeControlPayload[protocol.AgentRegisterPayload](regEnv)
	if err != nil {
		t.Fatalf("decode agent.register: %v", err)
	}
	if regPl.Agent.ID != "agent-mac-01" || len(regPl.Devices) != 1 || regPl.Devices[0].Serial != "Qin2Pro1911000823" {
		t.Fatalf("unexpected agent.register payload: %+v", regPl)
	}

	// 2. Hotplug Pixel7Pro via TrackDevices -> expect device.upsert
	adbMock.trackCh <- map[string]string{
		"Qin2Pro1911000823": "device",
		"Pixel7Pro":         "device",
	}
	upsertEnv := bridge.waitForControl(t, protocol.CtrlDeviceUpsert, 2*time.Second)
	upSnap, err := protocol.DecodeControlPayload[protocol.DeviceSnapshot](upsertEnv)
	if err != nil {
		t.Fatalf("decode device.upsert: %v", err)
	}
	if upSnap.Serial != "Pixel7Pro" || upSnap.AgentID != "agent-mac-01" {
		t.Fatalf("unexpected hotplug upsert snapshot: %+v", upSnap)
	}

	// 3. Battery drop on Qin2Pro -> expect device.upsert with updated battery=79
	adbMock.mu.Lock()
	adbMock.batteries["Qin2Pro1911000823"] = 79
	adbMock.mu.Unlock()
	batEnv := bridge.waitForControl(t, protocol.CtrlDeviceUpsert, 2*time.Second)
	batSnap, err := protocol.DecodeControlPayload[protocol.DeviceSnapshot](batEnv)
	if err != nil || batSnap.Serial != "Qin2Pro1911000823" || batSnap.Battery != 79 {
		t.Fatalf("unexpected battery upsert: %+v err=%v", batSnap, err)
	}

	// 4. HandleControl: session.start, session.quality, session.keyframe
	startEnv, _ := protocol.NewControlEnvelope(protocol.CtrlSessionStart, "req_1", time.Now().UnixMilli(), protocol.SessionStartPayload{
		SessionID: "ses_qin_1",
		Serial:    "Qin2Pro1911000823",
		MaxSize:   720,
		BitRate:   3_000_000,
		MaxFPS:    60,
	})
	ack, err := rt.HandleControl(ctx, startEnv)
	if err != nil || !ack.OK {
		t.Fatalf("HandleControl(session.start) ack=%+v err=%v", ack, err)
	}

	qualEnv, _ := protocol.NewControlEnvelope(protocol.CtrlSessionQuality, "req_2", time.Now().UnixMilli(), protocol.SessionQualityPayload{
		SessionID: "ses_qin_1",
		MaxSize:   1088,
		BitRate:   6_000_000,
		MaxFPS:    60,
	})
	if ack, err := rt.HandleControl(ctx, qualEnv); err != nil || !ack.OK {
		t.Fatalf("HandleControl(session.quality) ack=%+v err=%v", ack, err)
	}

	kfEnv, _ := protocol.NewControlEnvelope(protocol.CtrlSessionKeyframe, "req_3", time.Now().UnixMilli(), protocol.SessionKeyframePayload{
		SessionID: "ses_qin_1",
	})
	if ack, err := rt.HandleControl(ctx, kfEnv); err != nil || !ack.OK {
		t.Fatalf("HandleControl(session.keyframe) ack=%+v err=%v", ack, err)
	}

	sessionsMu.Lock()
	qinSess := createdSessions["ses_qin_1"]
	sessionsMu.Unlock()
	qinSess.mu.Lock()
	gotMaxSize := qinSess.quality.MaxSize
	gotKeyframes := qinSess.keyframes
	qinSess.mu.Unlock()
	if gotMaxSize != 1088 || gotKeyframes != 1 {
		t.Fatalf("session state after quality+keyframe: maxSize=%d keyframes=%d", gotMaxSize, gotKeyframes)
	}

	// 5. Simulate physical USB unplug of Qin2Pro while session is active!
	// Runtime MUST auto-stop the active Scrcpy session and emit BOTH session.stopped and device.offline.
	adbMock.trackCh <- map[string]string{
		"Pixel7Pro": "device",
	}
	stoppedEnv := bridge.waitForControl(t, protocol.CtrlSessionStopped, 2*time.Second)
	stoppedPl, err := protocol.DecodeControlPayload[protocol.SessionStoppedPayload](stoppedEnv)
	if err != nil || stoppedPl.SessionID != "ses_qin_1" || stoppedPl.Serial != "Qin2Pro1911000823" {
		t.Fatalf("unexpected session.stopped payload: %+v err=%v", stoppedPl, err)
	}
	if !qinSess.stopped.Load() {
		t.Fatal("expected active session to be stopped on device unplug")
	}

	offlineEnv := bridge.waitForControl(t, protocol.CtrlDeviceOffline, 2*time.Second)
	offlinePl, err := protocol.DecodeControlPayload[protocol.DeviceOfflinePayload](offlineEnv)
	if err != nil || offlinePl.Serial != "Qin2Pro1911000823" || offlinePl.AgentID != "agent-mac-01" {
		t.Fatalf("unexpected device.offline payload: %+v err=%v", offlinePl, err)
	}

	// 6. Start a session on Pixel7Pro and stop it explicitly via session.stop
	startPixelEnv, _ := protocol.NewControlEnvelope(protocol.CtrlSessionStart, "req_4", time.Now().UnixMilli(), protocol.SessionStartPayload{
		SessionID: "ses_pixel_1",
		Serial:    "Pixel7Pro",
		MaxSize:   720,
		BitRate:   3_000_000,
		MaxFPS:    60,
	})
	if ack, err := rt.HandleControl(ctx, startPixelEnv); err != nil || !ack.OK {
		t.Fatalf("HandleControl(session.start Pixel7Pro) ack=%+v err=%v", ack, err)
	}

	stopPixelEnv, _ := protocol.NewControlEnvelope(protocol.CtrlSessionStop, "req_5", time.Now().UnixMilli(), protocol.SessionStopPayload{
		SessionID: "ses_pixel_1",
		Reason:    "user released lease",
	})
	if ack, err := rt.HandleControl(ctx, stopPixelEnv); err != nil || !ack.OK {
		t.Fatalf("HandleControl(session.stop Pixel7Pro) ack=%+v err=%v", ack, err)
	}

	sessionsMu.Lock()
	pixelSess := createdSessions["ses_pixel_1"]
	sessionsMu.Unlock()
	if !pixelSess.stopped.Load() {
		t.Fatal("expected Pixel7Pro session to be stopped after session.stop")
	}

	cancel()
	select {
	case err := <-runDone:
		if err != nil {
			t.Fatalf("Runtime.Run returned unexpected error on cancel: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Runtime.Run did not exit cleanly on cancel")
	}
}

type reconnectFakeBridge struct {
	*fakeBridge
	mu          sync.Mutex
	onConnected func(ctx context.Context)
}

func (b *reconnectFakeBridge) SetOnConnected(fn func(ctx context.Context)) {
	b.mu.Lock()
	b.onConnected = fn
	b.mu.Unlock()
}

func (b *reconnectFakeBridge) fireConnected(ctx context.Context) {
	b.mu.Lock()
	fn := b.onConnected
	b.mu.Unlock()
	if fn != nil {
		fn(ctx)
	}
}

func TestRuntime_ReconnectObserverUnexpectedSessionCrashAndErrorAcks(t *testing.T) {
	baseBridge := newFakeBridge()
	bridge := &reconnectFakeBridge{fakeBridge: baseBridge}
	adbMock := newFakeADB()
	adbMock.initial["DevA"] = "device"
	adbMock.snapshots["DevA"] = protocol.DeviceSnapshot{
		Serial: "DevA",
		Brand:  "Test",
		Model:  "ModelA",
		SDKInt: 30,
		Width:  1080,
		Height: 1920,
	}

	var latestSess *fakeActiveSession
	var sessMu sync.Mutex

	rt, err := NewRuntime(Config{
		AgentID: "agent-reconnect",
		Bridge:  bridge,
		ADB:     adbMock,
		SessionStarter: func(ctx context.Context, params SessionStartParams) (ActiveSession, error) {
			fs := &fakeActiveSession{
				id:     params.SessionID,
				serial: params.Serial,
				pipe:   params.Pipe,
				onExit: params.OnExit,
			}
			sessMu.Lock()
			latestSess = fs
			sessMu.Unlock()
			return fs, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = rt.Run(ctx) }()

	// Wait briefly for Run() to register SetOnConnected, then simulate two WS connects (initial + reconnect).
	deadline := time.Now().Add(time.Second)
	for {
		bridge.mu.Lock()
		ready := bridge.onConnected != nil
		bridge.mu.Unlock()
		if ready {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("SetOnConnected was not registered")
		}
		time.Sleep(5 * time.Millisecond)
	}

	bridge.fireConnected(ctx)
	_ = baseBridge.waitForControl(t, protocol.CtrlAgentRegister, time.Second)
	bridge.fireConnected(ctx)
	_ = baseBridge.waitForControl(t, protocol.CtrlAgentRegister, time.Second)

	// Unknown session quality request -> ack.OK == false and err != nil
	badQual, _ := protocol.NewControlEnvelope(protocol.CtrlSessionQuality, "req_bad", time.Now().UnixMilli(), protocol.SessionQualityPayload{
		SessionID: "missing_session",
		MaxSize:   720,
		BitRate:   3_000_000,
		MaxFPS:    60,
	})
	if ack, err := rt.HandleControl(ctx, badQual); err == nil || ack.OK {
		t.Fatalf("expected error ack for unknown session, got ack=%+v err=%v", ack, err)
	}

	// Start session on DevA and trigger unexpected Scrcpy exit -> expect CtrlSessionStopped
	startEnv, _ := protocol.NewControlEnvelope(protocol.CtrlSessionStart, "req_s1", time.Now().UnixMilli(), protocol.SessionStartPayload{
		SessionID: "ses_crash_1",
		Serial:    "DevA",
		MaxSize:   720,
		BitRate:   3_000_000,
		MaxFPS:    60,
	})
	if ack, err := rt.HandleControl(ctx, startEnv); err != nil || !ack.OK {
		t.Fatalf("session.start failed: ack=%+v err=%v", ack, err)
	}

	sessMu.Lock()
	s := latestSess
	sessMu.Unlock()
	s.onExit(io.ErrUnexpectedEOF)

	stoppedEnv := baseBridge.waitForControl(t, protocol.CtrlSessionStopped, time.Second)
	stoppedPl, err := protocol.DecodeControlPayload[protocol.SessionStoppedPayload](stoppedEnv)
	if err != nil || stoppedPl.SessionID != "ses_crash_1" || stoppedPl.ErrMsg == "" {
		t.Fatalf("unexpected session.stopped payload on crash: %+v err=%v", stoppedPl, err)
	}
}

func TestRuntime_TransientInspectSelfHealAndShutdownStoppingGuard(t *testing.T) {
	bridge := newFakeBridge()
	adbMock := newFakeADB()
	adbMock.initial["BootingPhone"] = "device"
	adbMock.inspectErrs["BootingPhone"] = io.ErrUnexpectedEOF
	adbMock.snapshots["BootingPhone"] = protocol.DeviceSnapshot{
		Serial: "BootingPhone",
		Brand:  "Qin",
		Model:  "Qin 2 Pro",
		SDKInt: 28,
		Width:  576,
		Height: 1440,
	}

	startEntered := make(chan struct{})
	releaseStart := make(chan struct{})
	var createdSess *fakeActiveSession
	var sessMu sync.Mutex

	rt, err := NewRuntime(Config{
		AgentID:                "agent-selfheal",
		Bridge:                 bridge,
		ADB:                    adbMock,
		BatteryRefreshInterval: 30 * time.Millisecond,
		HeartbeatInterval:      time.Second,
		SessionStarter: func(ctx context.Context, params SessionStartParams) (ActiveSession, error) {
			close(startEntered)
			<-releaseStart
			fs := &fakeActiveSession{
				id:     params.SessionID,
				serial: params.Serial,
				pipe:   params.Pipe,
				onExit: params.OnExit,
			}
			sessMu.Lock()
			createdSess = fs
			sessMu.Unlock()
			return fs, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	runDone := make(chan error, 1)
	go func() { runDone <- rt.Run(ctx) }()

	// Initial register has 0 devices because BootingPhone failed transient inspection.
	regEnv := bridge.waitForControl(t, protocol.CtrlAgentRegister, time.Second)
	regPl, _ := protocol.DecodeControlPayload[protocol.AgentRegisterPayload](regEnv)
	if len(regPl.Devices) != 0 {
		t.Fatalf("expected 0 initial devices during transient failure, got %d", len(regPl.Devices))
	}

	// Clear transient inspect error without unplugging USB -> batteryRefreshLoop must retry and emit device.upsert!
	adbMock.mu.Lock()
	delete(adbMock.inspectErrs, "BootingPhone")
	adbMock.mu.Unlock()

	upsertEnv := bridge.waitForControl(t, protocol.CtrlDeviceUpsert, 2*time.Second)
	upSnap, err := protocol.DecodeControlPayload[protocol.DeviceSnapshot](upsertEnv)
	if err != nil || upSnap.Serial != "BootingPhone" {
		t.Fatalf("expected self-healed device.upsert for BootingPhone, got %+v err=%v", upSnap, err)
	}

	// Now start a session concurrently with Runtime shutdown and verify stopping guard stops it cleanly.
	startAckCh := make(chan protocol.ControlAckPayload, 1)
	go func() {
		startEnv, _ := protocol.NewControlEnvelope(protocol.CtrlSessionStart, "req_stop_race", time.Now().UnixMilli(), protocol.SessionStartPayload{
			SessionID: "ses_stop_race",
			Serial:    "BootingPhone",
			MaxSize:   720,
			BitRate:   3_000_000,
			MaxFPS:    60,
		})
		ack, _ := rt.HandleControl(context.Background(), startEnv)
		startAckCh <- ack
	}()

	<-startEntered
	_ = rt.Close()
	close(releaseStart)

	ack := <-startAckCh
	if ack.OK {
		t.Fatalf("expected session.start during shutdown to fail ack, got %+v", ack)
	}
	sessMu.Lock()
	s := createdSess
	sessMu.Unlock()
	if s == nil || !s.stopped.Load() {
		t.Fatal("expected late-created session during shutdown to be immediately stopped")
	}

	select {
	case <-runDone:
	case <-time.After(2 * time.Second):
		t.Fatal("Run() did not finish after Close()")
	}
}

type m2FakeBridge struct {
	*fakeBridge
	transfers map[string][]byte
	realPipes map[string]protocol.StreamPipe
}

func newM2FakeBridge() *m2FakeBridge {
	return &m2FakeBridge{
		fakeBridge: newFakeBridge(),
		transfers:  make(map[string][]byte),
		realPipes:  make(map[string]protocol.StreamPipe),
	}
}

func (b *m2FakeBridge) DownloadTransfer(_ context.Context, transferID string, dst io.Writer) error {
	b.mu.Lock()
	data, ok := b.transfers[transferID]
	b.mu.Unlock()
	if !ok {
		return io.ErrUnexpectedEOF
	}
	_, err := dst.Write(data)
	return err
}

func (b *m2FakeBridge) OpenSessionStream(_ context.Context, sessionID string) (protocol.StreamPipe, error) {
	a, s := newTestDuplexPipes(sessionID)
	b.mu.Lock()
	b.realPipes[sessionID] = s
	b.mu.Unlock()
	return a, nil
}

type testDuplexPipe struct {
	id     string
	tx     chan []byte
	rx     <-chan []byte
	closed chan struct{}
	once   sync.Once
}

func newTestDuplexPipes(id string) (*testDuplexPipe, *testDuplexPipe) {
	ab := make(chan []byte, 32)
	ba := make(chan []byte, 32)
	cl := make(chan struct{})
	p1 := &testDuplexPipe{id: id, tx: ab, rx: ba, closed: cl}
	p2 := &testDuplexPipe{id: id, tx: ba, rx: ab, closed: cl}
	return p1, p2
}

func (p *testDuplexPipe) SessionID() string { return p.id }
func (p *testDuplexPipe) SendBinaryFrame(ctx context.Context, frame []byte) error {
	cp := append([]byte(nil), frame...)
	select {
	case <-p.closed:
		return io.ErrClosedPipe
	case <-ctx.Done():
		return ctx.Err()
	case p.tx <- cp:
		return nil
	}
}
func (p *testDuplexPipe) RecvBinaryFrame(ctx context.Context) ([]byte, error) {
	select {
	case f := <-p.rx:
		return f, nil
	default:
	}
	select {
	case f := <-p.rx:
		return f, nil
	case <-p.closed:
		return nil, io.EOF
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}
func (p *testDuplexPipe) Close() error {
	p.once.Do(func() { close(p.closed) })
	return nil
}

type m2FakeADB struct {
	*fakeADB
	apps            []protocol.AppPackageInfo
	installedBytes  []byte
	launchedPkg     string
	stoppedPkg      string
	uninstalledPkg  string
	uiResult        protocol.UIHierarchyResult
	shellStreamHook func(cmd string) (net.Conn, error)
}

func (a *m2FakeADB) ListPackages(_ context.Context, _ string, includeSystem bool) ([]protocol.AppPackageInfo, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	var out []protocol.AppPackageInfo
	for _, app := range a.apps {
		if !includeSystem && app.IsSystem {
			continue
		}
		out = append(out, app)
	}
	return out, nil
}

func (a *m2FakeADB) InstallAPK(_ context.Context, _ string, localAPKPath string) error {
	b, err := os.ReadFile(localAPKPath)
	if err != nil {
		return err
	}
	a.mu.Lock()
	a.installedBytes = b
	a.mu.Unlock()
	return nil
}

func (a *m2FakeADB) UninstallPackage(_ context.Context, _, pkg string) error {
	a.mu.Lock()
	a.uninstalledPkg = pkg
	a.mu.Unlock()
	return nil
}

func (a *m2FakeADB) LaunchPackage(_ context.Context, _, pkg string) error {
	a.mu.Lock()
	a.launchedPkg = pkg
	a.mu.Unlock()
	return nil
}

func (a *m2FakeADB) ForceStopPackage(_ context.Context, _, pkg string) error {
	a.mu.Lock()
	a.stoppedPkg = pkg
	a.mu.Unlock()
	return nil
}

func (a *m2FakeADB) DumpUIHierarchy(_ context.Context, serial string, w, h int) (protocol.UIHierarchyResult, error) {
	a.mu.Lock()
	res := a.uiResult
	a.mu.Unlock()
	res.Serial = serial
	res.Width = w
	res.Height = h
	return res, nil
}

func (a *m2FakeADB) OpenShellStream(_ context.Context, _, cmd string) (net.Conn, error) {
	if a.shellStreamHook != nil {
		return a.shellStreamHook(cmd)
	}
	c1, c2 := net.Pipe()
	_ = c2.Close()
	return c1, nil
}

func TestRuntime_M2ControlsAndLiveStreams(t *testing.T) {
	bridge := newM2FakeBridge()
	bridge.transfers["tr_apk_99"] = []byte("FAKE_APK_BINARY_DATA")

	baseADB := newFakeADB()
	baseADB.initial["Qin2Pro1911000823"] = "device"
	baseADB.snapshots["Qin2Pro1911000823"] = protocol.DeviceSnapshot{
		Serial: "Qin2Pro1911000823",
		Width:  576,
		Height: 1440,
		SDKInt: 28,
	}

	var clearedLogcat atomic.Bool
	adbMock := &m2FakeADB{
		fakeADB: baseADB,
		apps: []protocol.AppPackageInfo{
			{PackageName: "com.demo.app", IsRunning: true},
			{PackageName: "com.android.settings", IsSystem: true},
		},
		uiResult: protocol.UIHierarchyResult{
			DumpSource: protocol.UIDumpSourceUIAutomator,
			Root:       protocol.UINode{ID: "0", ClassName: "android.widget.FrameLayout"},
		},
		shellStreamHook: func(cmd string) (net.Conn, error) {
			c1, c2 := net.Pipe()
			switch cmd {
			case "logcat -c":
				clearedLogcat.Store(true)
				_ = c2.Close()
			case "logcat -v threadtime -T 200":
				go func() {
					_, _ = c2.Write([]byte("12-10 22:45:00.000  1000  1000 I AeroTest: log_ready\n"))
					buf := make([]byte, 64)
					_, _ = c2.Read(buf)
				}()
			case "logcat -v threadtime -T 200 'AeroTest:D' '*:S'":
				go func() {
					_, _ = c2.Write([]byte("12-10 22:45:01.000  1000  1000 D AeroTest: quoted_filter_ok\n"))
					buf := make([]byte, 64)
					_, _ = c2.Read(buf)
				}()
			case "sh":
				go func() {
					defer c2.Close()
					buf := make([]byte, 256)
					n, err := c2.Read(buf)
					if err == nil && n > 0 {
						_, _ = c2.Write([]byte("OUT:" + string(buf[:n])))
					}
				}()
			default:
				_ = c2.Close()
			}
			return c1, nil
		},
	}

	rt, err := NewRuntime(Config{
		AgentID: "agent-m2-test",
		Bridge:  bridge,
		ADB:     adbMock,
	})
	if err != nil {
		t.Fatal(err)
	}
	runCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = rt.Run(runCtx) }()
	_ = bridge.waitForControl(t, protocol.CtrlAgentRegister, time.Second)

	// 1. CtrlAppsList
	listEnv, _ := protocol.NewControlEnvelope(protocol.CtrlAppsList, "r1", 1, protocol.AppsListPayload{
		Serial:        "Qin2Pro1911000823",
		IncludeSystem: false,
	})
	listAck, err := rt.HandleControl(context.Background(), listEnv)
	if err != nil || !listAck.OK {
		t.Fatalf("CtrlAppsList failed: ack=%+v err=%v", listAck, err)
	}
	gotApps, err := protocol.DecodeControlAckData[[]protocol.AppPackageInfo](listAck)
	if err != nil || len(gotApps) != 1 || gotApps[0].PackageName != "com.demo.app" {
		t.Fatalf("unexpected apps list: %+v err=%v", gotApps, err)
	}

	// 2. CtrlAppInstall via TransferID download
	instEnv, _ := protocol.NewControlEnvelope(protocol.CtrlAppInstall, "r2", 1, protocol.AppInstallPayload{
		Serial:     "Qin2Pro1911000823",
		FileName:   "test.apk",
		TransferID: "tr_apk_99",
	})
	if ack, err := rt.HandleControl(context.Background(), instEnv); err != nil || !ack.OK {
		t.Fatalf("CtrlAppInstall failed: ack=%+v err=%v", ack, err)
	}
	if string(adbMock.installedBytes) != "FAKE_APK_BINARY_DATA" {
		t.Fatalf("installed bytes = %q, want FAKE_APK_BINARY_DATA", string(adbMock.installedBytes))
	}

	// 3. Launch / Stop / Uninstall
	for _, ct := range []protocol.ControlType{protocol.CtrlAppLaunch, protocol.CtrlAppStop, protocol.CtrlAppUninstall} {
		env, _ := protocol.NewControlEnvelope(ct, "r_act", 1, protocol.AppPackagePayload{
			Serial:      "Qin2Pro1911000823",
			PackageName: "com.demo.app",
		})
		if ack, err := rt.HandleControl(context.Background(), env); err != nil || !ack.OK {
			t.Fatalf("%s failed: ack=%+v err=%v", ct, ack, err)
		}
	}
	if adbMock.launchedPkg != "com.demo.app" || adbMock.stoppedPkg != "com.demo.app" || adbMock.uninstalledPkg != "com.demo.app" {
		t.Fatalf("lifecycle calls mismatch: launch=%q stop=%q uninstall=%q", adbMock.launchedPkg, adbMock.stoppedPkg, adbMock.uninstalledPkg)
	}

	// 4. CtrlUIDump
	dumpEnv, _ := protocol.NewControlEnvelope(protocol.CtrlUIDump, "r_ui", 1, protocol.UIDumpPayload{Serial: "Qin2Pro1911000823"})
	dumpAck, err := rt.HandleControl(context.Background(), dumpEnv)
	if err != nil || !dumpAck.OK {
		t.Fatalf("CtrlUIDump failed: ack=%+v err=%v", dumpAck, err)
	}
	uiTree, err := protocol.DecodeControlAckData[protocol.UIHierarchyResult](dumpAck)
	if err != nil || uiTree.Width != 576 || uiTree.Height != 1440 {
		t.Fatalf("unexpected UIHierarchyResult: %+v err=%v", uiTree, err)
	}

	// 5. CtrlLogcatClear + CtrlLogcatStart + CtrlStreamStop
	clrEnv, _ := protocol.NewControlEnvelope(protocol.CtrlLogcatClear, "r_lc", 1, protocol.LogcatClearPayload{Serial: "Qin2Pro1911000823"})
	if ack, err := rt.HandleControl(context.Background(), clrEnv); err != nil || !ack.OK || !clearedLogcat.Load() {
		t.Fatalf("CtrlLogcatClear failed: ack=%+v err=%v cleared=%v", ack, err, clearedLogcat.Load())
	}

	lcStart, _ := protocol.NewControlEnvelope(protocol.CtrlLogcatStart, "r_ls", 1, protocol.LogcatStartPayload{
		StreamID: "raw_logcat_1",
		Serial:   "Qin2Pro1911000823",
	})
	if ack, err := rt.HandleControl(context.Background(), lcStart); err != nil || !ack.OK {
		t.Fatalf("CtrlLogcatStart failed: ack=%+v err=%v", ack, err)
	}
	bridge.mu.Lock()
	lcPipe := bridge.realPipes["raw_logcat_1"]
	bridge.mu.Unlock()
	ioCtx, ioCancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer ioCancel()
	logChunk, err := lcPipe.RecvBinaryFrame(ioCtx)
	if err != nil || len(logChunk) == 0 {
		t.Fatalf("logcat stream recv failed: chunk=%q err=%v", string(logChunk), err)
	}

	stopStreamEnv, _ := protocol.NewControlEnvelope(protocol.CtrlStreamStop, "r_stop", 1, protocol.StreamStopPayload{StreamID: "raw_logcat_1"})
	if ack, err := rt.HandleControl(context.Background(), stopStreamEnv); err != nil || !ack.OK {
		t.Fatalf("CtrlStreamStop failed: ack=%+v err=%v", ack, err)
	}

	// Verify single-quoted logcat filterSpec tokens and strict rejection of flag/newline/shell injections
	lcFiltered, _ := protocol.NewControlEnvelope(protocol.CtrlLogcatStart, "r_ls_flt", 1, protocol.LogcatStartPayload{
		StreamID:   "raw_logcat_filtered",
		Serial:     "Qin2Pro1911000823",
		FilterSpec: "AeroTest:D *:S",
	})
	if ack, err := rt.HandleControl(context.Background(), lcFiltered); err != nil || !ack.OK {
		t.Fatalf("CtrlLogcatStart(filtered) failed: ack=%+v err=%v", ack, err)
	}
	bridge.mu.Lock()
	lcFilteredPipe := bridge.realPipes["raw_logcat_filtered"]
	bridge.mu.Unlock()
	fltChunk, err := lcFilteredPipe.RecvBinaryFrame(ioCtx)
	if err != nil || !strings.Contains(string(fltChunk), "quoted_filter_ok") {
		t.Fatalf("filtered logcat stream recv failed: chunk=%q err=%v", string(fltChunk), err)
	}
	stopFltEnv, _ := protocol.NewControlEnvelope(protocol.CtrlStreamStop, "r_stop_flt", 1, protocol.StreamStopPayload{StreamID: "raw_logcat_filtered"})
	_, _ = rt.HandleControl(context.Background(), stopFltEnv)

	for _, badSpec := range []string{"---:V\nid", "-c:V", ";id", "$(id)"} {
		badEnv, _ := protocol.NewControlEnvelope(protocol.CtrlLogcatStart, "r_ls_bad", 1, protocol.LogcatStartPayload{
			StreamID:   "raw_logcat_bad",
			Serial:     "Qin2Pro1911000823",
			FilterSpec: badSpec,
		})
		ack, err := rt.HandleControl(context.Background(), badEnv)
		if err == nil || ack.OK {
			t.Fatalf("expected CtrlLogcatStart to reject bad filterSpec %q, got ack=%+v err=%v", badSpec, ack, err)
		}
	}

	// 6. CtrlShellStart interactive round-trip
	shStart, _ := protocol.NewControlEnvelope(protocol.CtrlShellStart, "r_sh", 1, protocol.ShellStartPayload{
		StreamID: "raw_shell_1",
		Serial:   "Qin2Pro1911000823",
	})
	if ack, err := rt.HandleControl(context.Background(), shStart); err != nil || !ack.OK {
		t.Fatalf("CtrlShellStart failed: ack=%+v err=%v", ack, err)
	}
	bridge.mu.Lock()
	shPipe := bridge.realPipes["raw_shell_1"]
	bridge.mu.Unlock()
	if err := shPipe.SendBinaryFrame(ioCtx, []byte("id\n")); err != nil {
		t.Fatalf("shell SendBinaryFrame error: %v", err)
	}
	shOut, err := shPipe.RecvBinaryFrame(ioCtx)
	if err != nil || string(shOut) != "OUT:id\n" {
		t.Fatalf("shell RecvBinaryFrame = %q, err=%v", string(shOut), err)
	}
}

type thermalAndFlagSecureMockADB struct {
	*fakeADB
	mu         sync.Mutex
	level      int
	tempC      float64
	flagSecure bool
}

func (m *thermalAndFlagSecureMockADB) ReadBatteryInfo(_ context.Context, _ string) (int, float64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.level, m.tempC, nil
}

func (m *thermalAndFlagSecureMockADB) DetectFlagSecure(_ context.Context, _ string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.flagSecure, nil
}

func TestRuntime_FlagSecureAndBatteryTempLiveUpserts(t *testing.T) {
	bridge := newFakeBridge()
	baseADB := newFakeADB()
	baseADB.initial["R5CW999"] = "device"
	baseADB.batteries["R5CW999"] = 95
	baseADB.snapshots["R5CW999"] = protocol.DeviceSnapshot{
		Serial:         "R5CW999",
		Brand:          "samsung",
		Model:          "SM-S9180",
		AndroidVersion: "14",
		SDKInt:         34,
		ABI:            "arm64-v8a",
		Width:          1080,
		Height:         2340,
		Battery:        95,
		BatteryTempC:   35.0,
	}
	mockADB := &thermalAndFlagSecureMockADB{
		fakeADB:    baseADB,
		level:      95,
		tempC:      35.0,
		flagSecure: false,
	}

	rt, err := NewRuntime(Config{
		AgentID:                "agent-flagsecure",
		Bridge:                 bridge,
		ADB:                    mockADB,
		BatteryRefreshInterval: 40 * time.Millisecond,
		FlagSecurePollInterval: 30 * time.Millisecond,
		SessionStarter: func(_ context.Context, params SessionStartParams) (ActiveSession, error) {
			return &fakeActiveSession{id: params.SessionID, serial: params.Serial}, nil
		},
	})
	if err != nil {
		t.Fatalf("NewRuntime: %v", err)
	}

	runCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	doneCh := make(chan error, 1)
	go func() { doneCh <- rt.Run(runCtx) }()

	_ = bridge.waitForControl(t, protocol.CtrlAgentRegister, time.Second)

	// Start an active Android remote control session so 30ms active-session FlagSecure watch polls R5CW999
	startEnv, _ := protocol.NewControlEnvelope(protocol.CtrlSessionStart, "req_fs_1", 1, protocol.SessionStartPayload{
		SessionID: "ses_fs_1",
		Serial:    "R5CW999",
		MaxSize:   720,
		BitRate:   3_000_000,
		MaxFPS:    60,
	})
	if ack, sErr := rt.HandleControl(context.Background(), startEnv); sErr != nil || !ack.OK {
		t.Fatalf("CtrlSessionStart failed: ack=%+v err=%v", ack, sErr)
	}

	// Simulate financial app entering FLAG_SECURE login screen & battery heating to 43.5°C
	mockADB.mu.Lock()
	mockADB.flagSecure = true
	mockADB.level = 100
	mockADB.tempC = 43.5
	mockADB.mu.Unlock()

	deadline := time.Now().Add(2 * time.Second)
	var sawFlagSecure, sawTemp bool
	for time.Now().Before(deadline) && (!sawFlagSecure || !sawTemp) {
		upEnv := bridge.waitForControl(t, protocol.CtrlDeviceUpsert, 500*time.Millisecond)
		snap, dErr := protocol.DecodeControlPayload[protocol.DeviceSnapshot](upEnv)
		if dErr != nil || snap.Serial != "R5CW999" {
			continue
		}
		if snap.FlagSecure {
			sawFlagSecure = true
		}
		if snap.BatteryTempC == 43.5 && snap.Battery == 100 {
			sawTemp = true
		}
	}
	if !sawFlagSecure || !sawTemp {
		t.Fatalf("expected live upserts with FlagSecure=true (%v) and BatteryTempC=43.5 (%v)", sawFlagSecure, sawTemp)
	}

	cancel()
	<-doneCh
}


