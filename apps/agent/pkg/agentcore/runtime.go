package agentcore

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/EricChan-dev/aerotest/apps/agent/internal/adb"
	"github.com/EricChan-dev/aerotest/apps/agent/internal/deps"
	"github.com/EricChan-dev/aerotest/apps/agent/internal/harmony"
	"github.com/EricChan-dev/aerotest/apps/agent/internal/ios"
	"github.com/EricChan-dev/aerotest/apps/agent/internal/scrcpy"
	"github.com/EricChan-dev/aerotest/packages/protocol"
)

const (
	DefaultVersion                = "0.3.0"
	DefaultBatteryRefreshInterval = 15 * time.Second
	DefaultFlagSecurePollInterval = 5 * time.Second
	DefaultHeartbeatInterval      = 15 * time.Second
	DefaultTrackRetryInterval     = 2 * time.Second
	DefaultIOSPollInterval        = 5 * time.Second
	DefaultIOSXctraceInterval     = 20 * time.Second
	DefaultHarmonyPollInterval    = 5 * time.Second
	controlSendTimeout            = 5 * time.Second
	deviceInspectTimeout          = 20 * time.Second
)

// ADBProvider abstracts the pure-Go ADB Smart Socket client operations required by Runtime.
// *adb.Client satisfies this interface directly.
type ADBProvider interface {
	scrcpy.ADBTransport
	ListDevices(ctx context.Context) (map[string]string, error)
	TrackDevices(ctx context.Context, onChange func(devices map[string]string)) error
	InspectDevice(ctx context.Context, serial string) (protocol.DeviceSnapshot, error)
	ReadBattery(ctx context.Context, serial string) (int, error)
}

// BatteryInfoReader may be optionally implemented by ADBProvider (*adb.Client implements it)
// to report both battery percentage and battery temperature (°C) from a single dumpsys query.
type BatteryInfoReader interface {
	ReadBatteryInfo(ctx context.Context, serial string) (level int, tempC float64, err error)
}

// FlagSecureDetector may be optionally implemented by ADBProvider (*adb.Client implements it)
// to detect whether the currently focused foreground window carries FLAG_SECURE.
type FlagSecureDetector interface {
	DetectFlagSecure(ctx context.Context, serial string) (bool, error)
}

// ActiveSession abstracts an active per-device streaming/control session (*scrcpy.Session).
type ActiveSession interface {
	ID() string
	Serial() string
	UpdateQuality(ctx context.Context, quality protocol.QualityConfig) error
	RequestKeyframe(ctx context.Context) error
	Stop() error
}

// IOSDiscoveryProvider abstracts dual-stack iOS physical device discovery (usbmuxd + macOS xctrace).
type IOSDiscoveryProvider interface {
	DiscoverDevices(ctx context.Context) ([]protocol.DeviceSnapshot, error)
}

// IOSAppInstaller may be optionally implemented by IOSDiscoveryProvider or injected via Config.IOSAppInstaller
// to install `.ipa` bundles onto physical iOS devices.
type IOSAppInstaller interface {
	InstallIPA(ctx context.Context, udid, localIPAPath string) error
}

// IOSAppInstallerFunc installs a local `.ipa` file onto an iOS device UDID.
type IOSAppInstallerFunc func(ctx context.Context, udid, localIPAPath string) error

// HarmonyProvider abstracts pure-Go HarmonyOS NEXT (hdc) discovery, .hap management, file push, hilog, shell, and uitest UI dumps.
// *harmony.Client satisfies this interface directly.
type HarmonyProvider interface {
	DiscoverDevices(ctx context.Context) ([]protocol.DeviceSnapshot, error)
	ListApps(ctx context.Context, udid string, includeSystem bool) ([]protocol.AppPackageInfo, error)
	InstallHAP(ctx context.Context, udid, localPath string) error
	LaunchApp(ctx context.Context, udid, bundleName string) error
	StopApp(ctx context.Context, udid, bundleName string) error
	UninstallApp(ctx context.Context, udid, bundleName string) error
	PushFile(ctx context.Context, udid, localPath, remoteDir, fileName string) (protocol.FilePushResult, error)
	DumpUIHierarchy(ctx context.Context, udid string, fallbackWidth, fallbackHeight int) (protocol.UIHierarchyResult, error)
	ClearHilog(ctx context.Context, udid string) error
	OpenHilogStream(ctx context.Context, udid string, filterSpec string) (io.ReadWriteCloser, error)
	OpenShellStream(ctx context.Context, udid string) (io.ReadWriteCloser, error)
	ExecShellAction(ctx context.Context, udid string, shellCmd string) error
	CaptureScreenJPEG(ctx context.Context, udid string, slotID string) ([]byte, error)
}

var _ HarmonyProvider = (*harmony.Client)(nil)

// HarmonySessionStarter may be implemented by custom test HarmonyProviders to intercept HarmonyOS session startup.
type HarmonySessionStarter interface {
	StartHarmonySession(ctx context.Context, params SessionStartParams) (ActiveSession, error)
}

// SessionStartParams describes parameters passed to SessionStarterFunc when starting a session.
type SessionStartParams struct {
	SessionID       string
	Serial          string
	Platform        string
	WDAURL          string
	SDKInt          int
	PhysicalWidth   uint16
	PhysicalHeight  uint16
	Quality         protocol.QualityConfig
	Pipe            protocol.StreamPipe
	OnExit          func(err error)
	OnTouchFallback func()
}

// SessionStarterFunc creates and starts a device streaming session.
type SessionStarterFunc func(ctx context.Context, params SessionStartParams) (ActiveSession, error)

// ConnectObserver may be implemented by reconnecting bridges (such as WSAgentBridge)
// so Runtime automatically sends a fresh agent.register envelope upon every (re)connection.
type ConnectObserver interface {
	SetOnConnected(fn func(ctx context.Context))
}

// Config configures an embeddable or standalone agentcore.Runtime instance.
type Config struct {
	AgentID     string
	AgentName   string
	WorkspaceID string
	Version     string
	Embedded    bool
	ADBAddr     string
	HomeDir     string

	Bridge            protocol.AgentBridge
	Deps              *deps.Manager
	ADB               ADBProvider
	IOS               IOSDiscoveryProvider
	IOSAppInstaller   IOSAppInstallerFunc
	IOSUSBMux         *ios.USBMuxClient
	IOSDDIManager     *ios.DDIManager
	IOSWebKitProxyURL string
	Harmony           HarmonyProvider
	SessionStarter    SessionStarterFunc

	BatteryRefreshInterval time.Duration
	FlagSecurePollInterval time.Duration
	HeartbeatInterval      time.Duration
	TrackRetryInterval     time.Duration
	IOSPollInterval        time.Duration
	IOSXctraceInterval     time.Duration
	HarmonyPollInterval    time.Duration
}

// Runtime orchestrates Android ADB + iOS + HarmonyOS hotplug discovery, 15s low-frequency battery polling,
// Scrcpy v2.7 / WDA MJPEG / HarmonyOS hdc streaming sessions, WebView CDP bridges, and Server <-> Agent control signaling.
type Runtime struct {
	info                   protocol.AgentInfo
	bridge                 protocol.AgentBridge
	deps                   *deps.Manager
	adb                    ADBProvider
	ios                    IOSDiscoveryProvider
	iosAppInstaller        IOSAppInstallerFunc
	harmony                HarmonyProvider
	pollHarmony            bool
	usbmux                 *ios.USBMuxClient
	ddi                    *ios.DDIManager
	wdaEndpoints           *ios.EndpointRegistry
	iosWebKitProxyURL      string
	startSession           SessionStarterFunc
	batteryRefreshInterval time.Duration
	flagSecurePollInterval time.Duration
	heartbeatInterval      time.Duration
	trackRetryInterval     time.Duration
	iosPollInterval        time.Duration
	harmonyPollInterval    time.Duration

	mu         sync.Mutex
	syncMu     sync.Mutex
	stopping   bool
	runCtx     context.Context
	rawStates  map[string]string
	inspecting map[string]bool
	devices    map[string]protocol.DeviceSnapshot
	sessions   map[string]ActiveSession
	streams    map[string]*activeRawStream

	closeOnce sync.Once
	cancelFn  context.CancelFunc
	wg        sync.WaitGroup
}

// NewRuntime constructs a new agentcore.Runtime.
func NewRuntime(cfg Config) (*Runtime, error) {
	if cfg.Bridge == nil {
		return nil, errors.New("agentcore: Config.Bridge must not be nil")
	}

	host, err := os.Hostname()
	if err != nil || strings.TrimSpace(host) == "" {
		host = "localhost"
	}

	agentName := strings.TrimSpace(cfg.AgentName)
	if agentName == "" {
		if cfg.Embedded {
			agentName = host + " (Embedded)"
		} else {
			agentName = host
		}
	}

	agentID := strings.TrimSpace(cfg.AgentID)
	if agentID == "" {
		if cfg.Embedded {
			agentID = "local-agent"
		} else {
			agentID = "agent-" + sanitizeIdentifier(host)
		}
	}

	workspaceID := strings.TrimSpace(cfg.WorkspaceID)
	if workspaceID == "" {
		workspaceID = protocol.DefaultWorkspaceID
	}

	version := strings.TrimSpace(cfg.Version)
	if version == "" {
		version = DefaultVersion
	}

	depsMgr := cfg.Deps
	if depsMgr == nil {
		depsMgr = deps.NewManagerWithConfig(deps.Config{HomeDir: cfg.HomeDir})
	}

	adbProvider := cfg.ADB
	usingDefaultRealProviders := adbProvider == nil
	if adbProvider == nil {
		adbProvider = adb.NewClientWithConfig(adb.Config{
			Addr: cfg.ADBAddr,
			Deps: depsMgr,
		})
	}

	usbmuxClient := cfg.IOSUSBMux
	if usbmuxClient == nil && (usingDefaultRealProviders || cfg.IOS != nil) {
		usbmuxClient = ios.NewUSBMuxClient("")
	}

	iosXctraceInterval := cfg.IOSXctraceInterval
	if iosXctraceInterval == 0 {
		iosXctraceInterval = DefaultIOSXctraceInterval
	}

	iosProvider := cfg.IOS
	if iosProvider == nil && usingDefaultRealProviders {
		iosProvider = ios.NewDiscoverer(ios.DiscoverConfig{
			USBMux:             usbmuxClient,
			XctraceMinInterval: iosXctraceInterval,
		})
	}

	harmonyProvider := cfg.Harmony
	pollHarmony := cfg.Harmony != nil || usingDefaultRealProviders
	if harmonyProvider == nil {
		harmonyProvider = harmony.NewClient("")
	}

	ddiMgr := cfg.IOSDDIManager
	if ddiMgr == nil {
		ddiMgr = ios.NewDDIManager(ios.DDIConfig{HomeDir: cfg.HomeDir})
	}

	batInterval := cfg.BatteryRefreshInterval
	if batInterval <= 0 {
		batInterval = DefaultBatteryRefreshInterval
	}
	fsInterval := cfg.FlagSecurePollInterval
	if fsInterval <= 0 {
		fsInterval = DefaultFlagSecurePollInterval
	}
	hbInterval := cfg.HeartbeatInterval
	if hbInterval <= 0 {
		hbInterval = DefaultHeartbeatInterval
	}
	retryInterval := cfg.TrackRetryInterval
	if retryInterval <= 0 {
		retryInterval = DefaultTrackRetryInterval
	}
	iosInterval := cfg.IOSPollInterval
	if iosInterval <= 0 {
		iosInterval = DefaultIOSPollInterval
	}
	harmonyInterval := cfg.HarmonyPollInterval
	if harmonyInterval <= 0 {
		harmonyInterval = DefaultHarmonyPollInterval
	}

	rt := &Runtime{
		info: protocol.AgentInfo{
			ID:          agentID,
			WorkspaceID: workspaceID,
			Name:        agentName,
			Host:        host,
			OS:          runtime.GOOS,
			Arch:        runtime.GOARCH,
			Version:     version,
			Embedded:    cfg.Embedded,
			LastSeenAt:  time.Now().UnixMilli(),
		},
		bridge:                 cfg.Bridge,
		deps:                   depsMgr,
		adb:                    adbProvider,
		ios:                    iosProvider,
		iosAppInstaller:        cfg.IOSAppInstaller,
		harmony:                harmonyProvider,
		pollHarmony:            pollHarmony,
		usbmux:                 usbmuxClient,
		ddi:                    ddiMgr,
		wdaEndpoints:           ios.NewEndpointRegistry(),
		iosWebKitProxyURL:      strings.TrimSpace(cfg.IOSWebKitProxyURL),
		batteryRefreshInterval: batInterval,
		flagSecurePollInterval: fsInterval,
		heartbeatInterval:      hbInterval,
		trackRetryInterval:     retryInterval,
		iosPollInterval:        iosInterval,
		harmonyPollInterval:    harmonyInterval,
		rawStates:              make(map[string]string),
		inspecting:             make(map[string]bool),
		devices:                make(map[string]protocol.DeviceSnapshot),
		sessions:               make(map[string]ActiveSession),
		streams:                make(map[string]*activeRawStream),
	}

	if cfg.SessionStarter != nil {
		rt.startSession = cfg.SessionStarter
	} else {
		rt.startSession = rt.defaultStartDeviceSession
	}

	return rt, nil
}

// AgentInfo returns the static and runtime metadata of this Agent node.
func (r *Runtime) AgentInfo() protocol.AgentInfo {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.info
}

// Devices returns a deterministic snapshot of all currently online devices managed by this Runtime.
func (r *Runtime) Devices() []protocol.DeviceSnapshot {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.snapshotDevicesLocked()
}

// Run starts device discovery, battery refresh, heartbeat, and control signaling until ctx is canceled
// or Close() is invoked. By design, shutdown never runs `adb kill-server`.
func (r *Runtime) Run(ctx context.Context) error {
	runCtx, cancel := context.WithCancel(ctx)
	r.mu.Lock()
	if r.stopping {
		r.mu.Unlock()
		cancel()
		return nil
	}
	r.runCtx = runCtx
	r.cancelFn = cancel
	r.mu.Unlock()
	defer cancel()

	// Perform non-fatal initial device scan before registering with the Server.
	r.discoverInitialDevices(runCtx)

	registeredCh := make(chan struct{})
	var regOnce sync.Once
	markRegistered := func() {
		regOnce.Do(func() { close(registeredCh) })
	}

	obs, hasConnectObserver := r.bridge.(ConnectObserver)
	if hasConnectObserver {
		obs.SetOnConnected(func(connCtx context.Context) {
			_ = r.sendRegister(connCtx)
			markRegistered()
		})
	}

	bridgeErrCh := make(chan error, 1)
	r.wg.Add(1)
	go func() {
		defer r.wg.Done()
		bridgeErrCh <- r.bridge.Run(runCtx, r)
	}()

	if !hasConnectObserver {
		_ = r.sendRegister(runCtx)
		markRegistered()
	} else {
		// Wait briefly for in-process/fast bridge registration so initial hotplug upserts follow agent.register.
		regTimer := time.NewTimer(250 * time.Millisecond)
		select {
		case <-runCtx.Done():
			regTimer.Stop()
		case <-registeredCh:
			regTimer.Stop()
		case <-regTimer.C:
		}
	}

	r.wg.Add(4)
	go r.trackDevicesLoop(runCtx)
	go r.batteryRefreshLoop(runCtx)
	go r.flagSecureWatchLoop(runCtx)
	go r.heartbeatLoop(runCtx)
	if r.ios != nil {
		r.wg.Add(1)
		go r.trackIOSDevicesLoop(runCtx)
	}
	if r.harmony != nil && r.pollHarmony {
		r.wg.Add(1)
		go r.trackHarmonyDevicesLoop(runCtx)
	}

	var runErr error
	select {
	case <-runCtx.Done():
	case err := <-bridgeErrCh:
		if err != nil && !errors.Is(err, context.Canceled) && runCtx.Err() == nil {
			runErr = err
		}
	}

	r.mu.Lock()
	r.stopping = true
	r.mu.Unlock()
	cancel()

	r.stopAllSessions()
	_ = r.bridge.Close()
	r.wg.Wait()
	r.stopAllSessions()
	return runErr
}

// Close gracefully terminates all active Scrcpy sessions and closes the transport bridge.
func (r *Runtime) Close() error {
	r.closeOnce.Do(func() {
		r.mu.Lock()
		r.stopping = true
		cancel := r.cancelFn
		r.mu.Unlock()
		if cancel != nil {
			cancel()
		}
		r.stopAllSessions()
		_ = r.bridge.Close()
	})
	return nil
}

// HandleControl implements protocol.ControlHandler for Server -> Agent commands.
func (r *Runtime) HandleControl(ctx context.Context, env protocol.ControlEnvelope) (protocol.ControlAckPayload, error) {
	switch env.Type {
	case protocol.CtrlSessionStart:
		pl, err := protocol.DecodeControlPayload[protocol.SessionStartPayload](env)
		if err != nil {
			return failAck(err)
		}
		if err := r.handleSessionStart(ctx, pl); err != nil {
			return failAck(err)
		}
		return protocol.ControlAckPayload{OK: true}, nil

	case protocol.CtrlSessionStop:
		pl, err := protocol.DecodeControlPayload[protocol.SessionStopPayload](env)
		if err != nil {
			return failAck(err)
		}
		r.handleSessionStop(pl.SessionID)
		return protocol.ControlAckPayload{OK: true}, nil

	case protocol.CtrlSessionQuality:
		pl, err := protocol.DecodeControlPayload[protocol.SessionQualityPayload](env)
		if err != nil {
			return failAck(err)
		}
		sess, ok := r.getSession(pl.SessionID)
		if !ok {
			return failAck(fmt.Errorf("session %q not found", pl.SessionID))
		}
		err = sess.UpdateQuality(ctx, protocol.QualityConfig{
			MaxSize: pl.MaxSize,
			BitRate: pl.BitRate,
			MaxFPS:  pl.MaxFPS,
		})
		if err != nil {
			return failAck(err)
		}
		return protocol.ControlAckPayload{OK: true}, nil

	case protocol.CtrlSessionKeyframe:
		pl, err := protocol.DecodeControlPayload[protocol.SessionKeyframePayload](env)
		if err != nil {
			return failAck(err)
		}
		sess, ok := r.getSession(pl.SessionID)
		if !ok {
			return failAck(fmt.Errorf("session %q not found", pl.SessionID))
		}
		if err := sess.RequestKeyframe(ctx); err != nil {
			return failAck(err)
		}
		return protocol.ControlAckPayload{OK: true}, nil

	default:
		if ack, handled, err := r.handleM2Control(ctx, env); handled {
			return ack, err
		}
		if ack, handled, err := r.handlePhase2Control(ctx, env); handled {
			return ack, err
		}
		if ack, handled, err := r.handleAutomationControl(ctx, env); handled {
			return ack, err
		}
		return failAck(fmt.Errorf("unsupported control type %q", env.Type))
	}
}

func (r *Runtime) handleSessionStart(ctx context.Context, pl protocol.SessionStartPayload) error {
	sessionID := strings.TrimSpace(pl.SessionID)
	serial := strings.TrimSpace(pl.Serial)
	if sessionID == "" || serial == "" {
		return errors.New("session.start requires non-empty sessionId and serial")
	}

	r.mu.Lock()
	isStopping := r.stopping
	r.mu.Unlock()
	if isStopping || ctx.Err() != nil {
		if err := ctx.Err(); err != nil {
			return err
		}
		return errors.New("agentcore: runtime is stopping")
	}

	devSnap, err := r.resolveOnlineDevice(ctx, serial)
	if err != nil {
		return err
	}
	serial = devSnap.Serial

	// Tear down any stale session sharing the same sessionID or device serial before opening the new one.
	for _, stale := range r.removeConflictingSessions(sessionID, serial) {
		_ = stale.Stop()
	}

	pipe, err := r.bridge.OpenSessionStream(ctx, sessionID)
	if err != nil {
		return fmt.Errorf("open session stream %q: %w", sessionID, err)
	}

	quality := protocol.QualityConfig{
		MaxSize: pl.MaxSize,
		BitRate: pl.BitRate,
		MaxFPS:  pl.MaxFPS,
	}

	var created ActiveSession
	var exitMu sync.Mutex
	var fallbackPending atomic.Bool

	onTouchFallback := func() {
		fallbackPending.Store(true)
		exitMu.Lock()
		target := created
		exitMu.Unlock()
		if target != nil {
			r.setDeviceTouchFallbackIfActive(serial, sessionID, target)
		}
	}

	onUnexpectedExit := func(exitErr error) {
		exitMu.Lock()
		target := created
		exitMu.Unlock()

		removed := false
		r.mu.Lock()
		cur, exists := r.sessions[sessionID]
		if exists && (target == nil || cur == target) {
			delete(r.sessions, sessionID)
			removed = true
		}
		r.mu.Unlock()

		if removed {
			r.clearDeviceTouchFallbackIfNoSession(serial)
			errMsg := ""
			if exitErr != nil {
				errMsg = exitErr.Error()
			}
			_ = r.emitControl(context.Background(), protocol.CtrlSessionStopped, protocol.SessionStoppedPayload{
				SessionID: sessionID,
				Serial:    serial,
				ErrMsg:    errMsg,
			})
		}
	}

	exitMu.Lock()
	sess, startErr := r.startSession(ctx, SessionStartParams{
		SessionID:       sessionID,
		Serial:          serial,
		Platform:        devSnap.EffectivePlatform(),
		WDAURL:          devSnap.WDAURL,
		SDKInt:          devSnap.SDKInt,
		PhysicalWidth:   uint16(devSnap.Width),
		PhysicalHeight:  uint16(devSnap.Height),
		Quality:         quality,
		Pipe:            pipe,
		OnExit:          onUnexpectedExit,
		OnTouchFallback: onTouchFallback,
	})
	if startErr == nil {
		created = sess
	}
	exitMu.Unlock()

	if startErr != nil {
		_ = pipe.Close()
		r.clearDeviceTouchFallbackIfNoSession(serial)
		return startErr
	}

	// Verify runtime isn't stopping, device wasn't unplugged, and no concurrent session raced in.
	var staleAfterStart []ActiveSession
	r.mu.Lock()
	if r.stopping || ctx.Err() != nil {
		r.mu.Unlock()
		_ = sess.Stop()
		if err := ctx.Err(); err != nil {
			return err
		}
		return errors.New("agentcore: runtime is stopping")
	}
	_, stillOnline := r.devices[serial]
	if !stillOnline {
		r.mu.Unlock()
		_ = sess.Stop()
		return fmt.Errorf("device %q disconnected during session startup", serial)
	}
	for id, existing := range r.sessions {
		if id == sessionID || existing.Serial() == serial {
			staleAfterStart = append(staleAfterStart, existing)
			delete(r.sessions, id)
		}
	}
	r.sessions[sessionID] = sess
	r.mu.Unlock()

	for _, stale := range staleAfterStart {
		_ = stale.Stop()
	}

	isFallback := fallbackPending.Load()
	if !isFallback {
		if tf, ok := sess.(interface{ IsTouchFallback() bool }); ok && tf.IsTouchFallback() {
			isFallback = true
		}
	}
	if isFallback {
		r.setDeviceTouchFallbackIfActive(serial, sessionID, sess)
	} else {
		r.clearDeviceTouchFallbackIfNoSession(serial)
	}

	return nil
}

func (r *Runtime) handleSessionStop(sessionID string) {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return
	}
	r.mu.Lock()
	sess, ok := r.sessions[sessionID]
	if ok {
		delete(r.sessions, sessionID)
	}
	r.mu.Unlock()

	if ok && sess != nil {
		_ = sess.Stop()
		r.clearDeviceTouchFallbackIfNoSession(sess.Serial())
	}
}

func (r *Runtime) setDeviceTouchFallbackIfActive(serial, sessionID string, expected ActiveSession) {
	r.syncMu.Lock()
	defer r.syncMu.Unlock()

	var updated *protocol.DeviceSnapshot
	r.mu.Lock()
	if !r.stopping {
		curSess, active := r.sessions[sessionID]
		if active && (expected == nil || curSess == expected) {
			if snap, ok := r.devices[serial]; ok && !snap.TouchFallback {
				snap.TouchFallback = true
				snap.LastOnlineAt = time.Now().UnixMilli()
				r.devices[serial] = snap
				cp := snap
				updated = &cp
			}
		}
	}
	r.mu.Unlock()

	if updated != nil {
		_ = r.emitControl(context.Background(), protocol.CtrlDeviceUpsert, *updated)
	}
}

func (r *Runtime) clearDeviceTouchFallbackIfNoSession(serial string) {
	r.syncMu.Lock()
	defer r.syncMu.Unlock()

	var updated *protocol.DeviceSnapshot
	r.mu.Lock()
	if !r.stopping && !r.hasActiveTouchFallbackSessionLocked(serial) {
		if snap, ok := r.devices[serial]; ok && snap.TouchFallback {
			snap.TouchFallback = false
			snap.LastOnlineAt = time.Now().UnixMilli()
			r.devices[serial] = snap
			cp := snap
			updated = &cp
		}
	}
	r.mu.Unlock()

	if updated != nil {
		_ = r.emitControl(context.Background(), protocol.CtrlDeviceUpsert, *updated)
	}
}

func (r *Runtime) hasActiveTouchFallbackSessionLocked(serial string) bool {
	for _, sess := range r.sessions {
		if sess.Serial() != serial {
			continue
		}
		if tf, ok := sess.(interface{ IsTouchFallback() bool }); ok {
			if tf.IsTouchFallback() {
				return true
			}
		}
	}
	return false
}

func (r *Runtime) removeConflictingSessions(sessionID, serial string) []ActiveSession {
	r.mu.Lock()
	defer r.mu.Unlock()

	var stale []ActiveSession
	for id, sess := range r.sessions {
		if id == sessionID || sess.Serial() == serial {
			stale = append(stale, sess)
			delete(r.sessions, id)
		}
	}
	return stale
}

func (r *Runtime) getSession(sessionID string) (ActiveSession, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	s, ok := r.sessions[strings.TrimSpace(sessionID)]
	return s, ok
}

func (r *Runtime) stopAllSessions() {
	r.mu.Lock()
	active := make([]ActiveSession, 0, len(r.sessions))
	for id, sess := range r.sessions {
		active = append(active, sess)
		delete(r.sessions, id)
	}
	rawActive := make([]*activeRawStream, 0, len(r.streams))
	for id, st := range r.streams {
		rawActive = append(rawActive, st)
		delete(r.streams, id)
	}
	r.mu.Unlock()

	for _, sess := range active {
		_ = sess.Stop()
	}
	for _, st := range rawActive {
		st.stop()
	}
}

func (r *Runtime) resolveOnlineDevice(ctx context.Context, serial string) (protocol.DeviceSnapshot, error) {
	r.mu.Lock()
	snap, ok := r.devices[serial]
	if !ok {
		for k, cand := range r.devices {
			plat := cand.EffectivePlatform()
			if strings.EqualFold(k, serial) && (plat == protocol.PlatformIOS || plat == protocol.PlatformHarmonyOS) {
				snap = cand
				ok = true
				break
			}
		}
	}
	r.mu.Unlock()
	if ok {
		return snap, nil
	}

	// Fallback direct inspection in case session.start raced slightly ahead of async hotplug inspection.
	iCtx, cancel := context.WithTimeout(ctx, deviceInspectTimeout)
	inspected, err := r.adb.InspectDevice(iCtx, serial)
	if err == nil {
		inspected = r.probeInitialFlagSecureIfNeeded(iCtx, serial, inspected)
	}
	cancel()
	if err == nil {
		inspected = r.enrichDeviceSnapshot(inspected)
		r.syncMu.Lock()
		var shouldUpsert bool
		r.mu.Lock()
		if !r.stopping {
			prev, existed := r.devices[serial]
			if (existed && prev.TouchFallback) || r.hasActiveTouchFallbackSessionLocked(serial) {
				inspected.TouchFallback = true
			}
			r.rawStates[serial] = "device"
			r.devices[serial] = inspected
			shouldUpsert = !existed || prev.Model != inspected.Model || prev.Width != inspected.Width || prev.Height != inspected.Height || prev.TouchFallback != inspected.TouchFallback || prev.FlagSecure != inspected.FlagSecure
		}
		r.mu.Unlock()
		if shouldUpsert {
			_ = r.emitControl(ctx, protocol.CtrlDeviceUpsert, inspected)
		}
		r.syncMu.Unlock()
		return inspected, nil
	}

	if r.ios != nil {
		iosCtx, iosCancel := context.WithTimeout(ctx, 6*time.Second)
		iosList, iosErr := r.ios.DiscoverDevices(iosCtx)
		iosCancel()
		if iosErr == nil {
			for _, cand := range iosList {
				if strings.EqualFold(cand.Serial, serial) {
					cand.Platform = protocol.PlatformIOS
					cand = r.enrichDeviceSnapshot(cand)
					r.syncMu.Lock()
					var shouldUpsert bool
					r.mu.Lock()
					if !r.stopping {
						prev, existed := r.devices[cand.Serial]
						r.devices[cand.Serial] = cand
						shouldUpsert = !existed ||
							prev.Model != cand.Model ||
							prev.AndroidVersion != cand.AndroidVersion ||
							prev.ConnectionType != cand.ConnectionType ||
							prev.Width != cand.Width ||
							prev.Height != cand.Height ||
							prev.Battery != cand.Battery ||
							prev.WDAURL != cand.WDAURL
					}
					r.mu.Unlock()
					if shouldUpsert {
						_ = r.emitControl(ctx, protocol.CtrlDeviceUpsert, cand)
					}
					r.syncMu.Unlock()
					return cand, nil
				}
			}
		}
	}

	if r.harmony != nil && r.pollHarmony {
		hmCtx, hmCancel := context.WithTimeout(ctx, 6*time.Second)
		hmList, hmErr := r.harmony.DiscoverDevices(hmCtx)
		hmCancel()
		if hmErr == nil {
			for _, cand := range hmList {
				if strings.EqualFold(cand.Serial, serial) {
					cand.Platform = protocol.PlatformHarmonyOS
					cand = r.enrichDeviceSnapshot(cand)
					r.syncMu.Lock()
					var shouldUpsert bool
					r.mu.Lock()
					if !r.stopping {
						prev, existed := r.devices[cand.Serial]
						r.devices[cand.Serial] = cand
						shouldUpsert = !existed ||
							prev.Model != cand.Model ||
							prev.OSVersion != cand.OSVersion ||
							prev.ConnectionType != cand.ConnectionType ||
							prev.Width != cand.Width ||
							prev.Height != cand.Height ||
							prev.Battery != cand.Battery
					}
					r.mu.Unlock()
					if shouldUpsert {
						_ = r.emitControl(ctx, protocol.CtrlDeviceUpsert, cand)
					}
					r.syncMu.Unlock()
					return cand, nil
				}
			}
		}
	}

	return protocol.DeviceSnapshot{}, fmt.Errorf("device %q is offline or unavailable: %w", serial, err)
}

func (r *Runtime) defaultStartDeviceSession(ctx context.Context, params SessionStartParams) (ActiveSession, error) {
	if strings.EqualFold(params.Platform, protocol.PlatformIOS) {
		wdaClient := r.newWDAClient(params.Serial, params.WDAURL)
		return ios.StartSession(ctx, ios.SessionConfig{
			SessionID:      params.SessionID,
			Serial:         params.Serial,
			PhysicalWidth:  params.PhysicalWidth,
			PhysicalHeight: params.PhysicalHeight,
			Quality:        params.Quality,
			Client:         wdaClient,
			Pipe:           params.Pipe,
			OnExit:         params.OnExit,
		})
	}
	if strings.EqualFold(params.Platform, protocol.PlatformHarmonyOS) {
		if starter, ok := r.harmony.(HarmonySessionStarter); ok && starter != nil {
			return starter.StartHarmonySession(ctx, params)
		}
		hc, ok := r.harmony.(*harmony.Client)
		if !ok || hc == nil {
			hc = harmony.NewClient("")
		}
		return harmony.StartSession(ctx, harmony.SessionConfig{
			SessionID:      params.SessionID,
			Serial:         params.Serial,
			PhysicalWidth:  params.PhysicalWidth,
			PhysicalHeight: params.PhysicalHeight,
			Quality:        params.Quality,
			Client:         hc,
			Pipe:           params.Pipe,
			OnExit:         params.OnExit,
		})
	}
	return scrcpy.StartSession(ctx, scrcpy.SessionConfig{
		SessionID:       params.SessionID,
		Serial:          params.Serial,
		SDKInt:          params.SDKInt,
		PhysicalWidth:   params.PhysicalWidth,
		PhysicalHeight:  params.PhysicalHeight,
		Quality:         params.Quality,
		ADB:             r.adb,
		Deps:            r.deps,
		Pipe:            params.Pipe,
		OnExit:          params.OnExit,
		OnTouchFallback: params.OnTouchFallback,
	})
}

func (r *Runtime) discoverInitialDevices(ctx context.Context) {
	listCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	raw, err := r.adb.ListDevices(listCtx)
	cancel()
	if err != nil || len(raw) == 0 {
		return
	}

	var wg sync.WaitGroup
	var resMu sync.Mutex
	discovered := make(map[string]protocol.DeviceSnapshot)

	for serial, state := range raw {
		if state != "device" {
			continue
		}
		wg.Add(1)
		go func(ser string) {
			defer wg.Done()
			iCtx, iCancel := context.WithTimeout(ctx, deviceInspectTimeout)
			defer iCancel()
			snap, inspErr := r.adb.InspectDevice(iCtx, ser)
			if inspErr != nil {
				return
			}
			snap = r.probeInitialFlagSecureIfNeeded(iCtx, ser, snap)
			resMu.Lock()
			discovered[ser] = r.enrichDeviceSnapshot(snap)
			resMu.Unlock()
		}(serial)
	}
	wg.Wait()

	r.mu.Lock()
	for k, v := range raw {
		r.rawStates[k] = v
	}
	for ser, snap := range discovered {
		r.devices[ser] = snap
	}
	r.mu.Unlock()
}

func (r *Runtime) trackDevicesLoop(ctx context.Context) {
	defer r.wg.Done()

	for {
		if ctx.Err() != nil {
			return
		}
		err := r.adb.TrackDevices(ctx, func(raw map[string]string) {
			r.handleDeviceMapUpdate(ctx, raw)
		})
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			timer := time.NewTimer(r.trackRetryInterval)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
		}
	}
}

func (r *Runtime) handleDeviceMapUpdate(ctx context.Context, raw map[string]string) {
	var (
		offlineSerials   []string
		sessionsToStop   []ActiveSession
		streamsToStop    []*activeRawStream
		serialsToInspect []string
	)

	r.mu.Lock()
	r.rawStates = make(map[string]string, len(raw))
	for k, v := range raw {
		r.rawStates[k] = v
	}

	for serial, existing := range r.devices {
		plat := existing.EffectivePlatform()
		if plat == protocol.PlatformIOS || plat == protocol.PlatformHarmonyOS {
			continue
		}
		if raw[serial] != "device" {
			delete(r.devices, serial)
			offlineSerials = append(offlineSerials, serial)
			for id, sess := range r.sessions {
				if sess.Serial() == serial {
					sessionsToStop = append(sessionsToStop, sess)
					delete(r.sessions, id)
				}
			}
			for id, st := range r.streams {
				if st.serial == serial {
					streamsToStop = append(streamsToStop, st)
					delete(r.streams, id)
				}
			}
		}
	}

	for serial, state := range raw {
		if state != "device" {
			continue
		}
		if _, alreadyOnline := r.devices[serial]; alreadyOnline {
			continue
		}
		if r.inspecting[serial] {
			continue
		}
		r.inspecting[serial] = true
		serialsToInspect = append(serialsToInspect, serial)
	}
	r.mu.Unlock()

	for _, sess := range sessionsToStop {
		_ = sess.Stop()
		_ = r.emitControl(ctx, protocol.CtrlSessionStopped, protocol.SessionStoppedPayload{
			SessionID: sess.ID(),
			Serial:    sess.Serial(),
			ErrMsg:    "device disconnected",
		})
	}
	for _, st := range streamsToStop {
		st.stop()
	}

	for _, serial := range offlineSerials {
		r.syncMu.Lock()
		_ = r.emitControl(ctx, protocol.CtrlDeviceOffline, protocol.DeviceOfflinePayload{
			AgentID: r.info.ID,
			Serial:  serial,
		})
		r.syncMu.Unlock()
	}

	for _, serial := range serialsToInspect {
		r.wg.Add(1)
		go r.inspectAndUpsertDevice(ctx, serial)
	}
}

func (r *Runtime) inspectAndUpsertDevice(ctx context.Context, serial string) {
	defer r.wg.Done()
	defer func() {
		r.mu.Lock()
		delete(r.inspecting, serial)
		r.mu.Unlock()
	}()

	iCtx, cancel := context.WithTimeout(ctx, deviceInspectTimeout)
	snap, err := r.adb.InspectDevice(iCtx, serial)
	if err == nil {
		snap = r.probeInitialFlagSecureIfNeeded(iCtx, serial, snap)
	}
	cancel()
	if err != nil || ctx.Err() != nil {
		return
	}
	snap = r.enrichDeviceSnapshot(snap)

	r.syncMu.Lock()
	r.mu.Lock()
	if r.rawStates[serial] != "device" {
		r.mu.Unlock()
		r.syncMu.Unlock()
		return
	}
	if prev, existed := r.devices[serial]; (existed && prev.TouchFallback) || r.hasActiveTouchFallbackSessionLocked(serial) {
		snap.TouchFallback = true
	}
	r.devices[serial] = snap
	r.mu.Unlock()

	_ = r.emitControl(ctx, protocol.CtrlDeviceUpsert, snap)
	r.syncMu.Unlock()
}

func (r *Runtime) batteryRefreshLoop(ctx context.Context) {
	defer r.wg.Done()
	ticker := time.NewTicker(r.batteryRefreshInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			r.refreshOnlineBatteries(ctx)
		}
	}
}

func (r *Runtime) refreshOnlineBatteries(ctx context.Context) {
	var retryInspect []string
	r.mu.Lock()
	serials := make([]string, 0, len(r.devices))
	for serial, snap := range r.devices {
		plat := snap.EffectivePlatform()
		if plat == protocol.PlatformIOS || plat == protocol.PlatformHarmonyOS {
			continue
		}
		serials = append(serials, serial)
	}
	if !r.stopping && ctx.Err() == nil {
		for serial, state := range r.rawStates {
			if state != "device" {
				continue
			}
			if _, online := r.devices[serial]; online {
				continue
			}
			if r.inspecting[serial] {
				continue
			}
			r.inspecting[serial] = true
			retryInspect = append(retryInspect, serial)
		}
	}
	r.mu.Unlock()

	for _, serial := range retryInspect {
		r.wg.Add(1)
		go r.inspectAndUpsertDevice(ctx, serial)
	}

	for _, serial := range serials {
		if ctx.Err() != nil {
			return
		}
		var (
			level int
			tempC float64
			err   error
		)
		if bi, ok := r.adb.(BatteryInfoReader); ok {
			level, tempC, err = bi.ReadBatteryInfo(ctx, serial)
		} else {
			level, err = r.adb.ReadBattery(ctx, serial)
		}
		if err != nil {
			continue
		}

		var (
			hasFS      bool
			flagSecure bool
		)
		if det, ok := r.adb.(FlagSecureDetector); ok {
			if fs, fsErr := det.DetectFlagSecure(ctx, serial); fsErr == nil {
				hasFS = true
				flagSecure = fs
			}
		}

		r.syncMu.Lock()
		var updated *protocol.DeviceSnapshot
		r.mu.Lock()
		if snap, ok := r.devices[serial]; ok {
			snap.LastOnlineAt = time.Now().UnixMilli()
			changed := snap.Battery != level
			snap.Battery = level
			if tempC > 0 && snap.BatteryTempC != tempC {
				snap.BatteryTempC = tempC
				changed = true
			}
			if hasFS && snap.FlagSecure != flagSecure {
				snap.FlagSecure = flagSecure
				changed = true
			}
			r.devices[serial] = snap
			if changed {
				cp := snap
				updated = &cp
			}
		}
		r.mu.Unlock()

		if updated != nil {
			_ = r.emitControl(ctx, protocol.CtrlDeviceUpsert, *updated)
		}
		r.syncMu.Unlock()
	}
}

func (r *Runtime) flagSecureWatchLoop(ctx context.Context) {
	defer r.wg.Done()
	det, ok := r.adb.(FlagSecureDetector)
	if !ok || det == nil {
		return
	}
	ticker := time.NewTicker(r.flagSecurePollInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			r.pollActiveAndroidFlagSecure(ctx, det)
		}
	}
}

func (r *Runtime) pollActiveAndroidFlagSecure(ctx context.Context, det FlagSecureDetector) {
	r.mu.Lock()
	if r.stopping || len(r.sessions) == 0 {
		r.mu.Unlock()
		return
	}
	seen := make(map[string]struct{}, len(r.sessions))
	var activeSerials []string
	for _, sess := range r.sessions {
		ser := sess.Serial()
		if _, dup := seen[ser]; dup {
			continue
		}
		snap, ok := r.devices[ser]
		if !ok || snap.EffectivePlatform() != protocol.PlatformAndroid {
			continue
		}
		seen[ser] = struct{}{}
		activeSerials = append(activeSerials, ser)
	}
	r.mu.Unlock()

	for _, serial := range activeSerials {
		if ctx.Err() != nil {
			return
		}
		flagSecure, err := det.DetectFlagSecure(ctx, serial)
		if err != nil {
			continue
		}

		r.syncMu.Lock()
		var updated *protocol.DeviceSnapshot
		r.mu.Lock()
		if snap, ok := r.devices[serial]; ok && snap.FlagSecure != flagSecure {
			snap.FlagSecure = flagSecure
			snap.LastOnlineAt = time.Now().UnixMilli()
			r.devices[serial] = snap
			cp := snap
			updated = &cp
		}
		r.mu.Unlock()
		if updated != nil {
			_ = r.emitControl(ctx, protocol.CtrlDeviceUpsert, *updated)
		}
		r.syncMu.Unlock()
	}
}

func (r *Runtime) heartbeatLoop(ctx context.Context) {
	defer r.wg.Done()
	ticker := time.NewTicker(r.heartbeatInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			r.mu.Lock()
			r.info.LastSeenAt = time.Now().UnixMilli()
			agentID := r.info.ID
			r.mu.Unlock()

			_ = r.emitControl(ctx, protocol.CtrlAgentHeartbeat, protocol.AgentHeartbeatPayload{
				AgentID: agentID,
			})
		}
	}
}

func (r *Runtime) sendRegister(ctx context.Context) error {
	r.syncMu.Lock()
	defer r.syncMu.Unlock()

	r.mu.Lock()
	r.info.LastSeenAt = time.Now().UnixMilli()
	info := r.info
	devices := r.snapshotDevicesLocked()
	r.mu.Unlock()

	return r.emitControl(ctx, protocol.CtrlAgentRegister, protocol.AgentRegisterPayload{
		Agent:   info,
		Devices: devices,
	})
}

func (r *Runtime) snapshotDevicesLocked() []protocol.DeviceSnapshot {
	list := make([]protocol.DeviceSnapshot, 0, len(r.devices))
	for _, snap := range r.devices {
		list = append(list, snap)
	}
	sort.Slice(list, func(i, j int) bool {
		return list[i].Serial < list[j].Serial
	})
	return list
}

func (r *Runtime) trackHarmonyDevicesLoop(ctx context.Context) {
	defer r.wg.Done()
	if r.harmony == nil {
		return
	}

	r.pollHarmonyDevicesOnce(ctx)

	ticker := time.NewTicker(r.harmonyPollInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			r.pollHarmonyDevicesOnce(ctx)
		}
	}
}

func (r *Runtime) pollHarmonyDevicesOnce(ctx context.Context) {
	if ctx.Err() != nil || r.harmony == nil {
		return
	}
	dCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	discovered, err := r.harmony.DiscoverDevices(dCtx)
	cancel()
	if err != nil || ctx.Err() != nil {
		return
	}

	incoming := make(map[string]protocol.DeviceSnapshot, len(discovered))
	for _, snap := range discovered {
		snap.Platform = protocol.PlatformHarmonyOS
		snap = r.enrichDeviceSnapshot(snap)
		incoming[snap.Serial] = snap
	}

	var (
		offlineSerials []string
		sessionsToStop []ActiveSession
		streamsToStop  []*activeRawStream
		toUpsert       []protocol.DeviceSnapshot
	)

	r.syncMu.Lock()
	r.mu.Lock()
	if r.stopping {
		r.mu.Unlock()
		r.syncMu.Unlock()
		return
	}

	for serial, prev := range r.devices {
		if prev.EffectivePlatform() != protocol.PlatformHarmonyOS {
			continue
		}
		if _, stillPresent := incoming[serial]; !stillPresent {
			delete(r.devices, serial)
			offlineSerials = append(offlineSerials, serial)
			for id, sess := range r.sessions {
				if sess.Serial() == serial {
					sessionsToStop = append(sessionsToStop, sess)
					delete(r.sessions, id)
				}
			}
			for id, st := range r.streams {
				if st.serial == serial {
					streamsToStop = append(streamsToStop, st)
					delete(r.streams, id)
				}
			}
		}
	}

	for serial, snap := range incoming {
		prev, existed := r.devices[serial]
		changed := !existed ||
			prev.Model != snap.Model ||
			prev.OSVersion != snap.OSVersion ||
			prev.AndroidVersion != snap.AndroidVersion ||
			prev.ConnectionType != snap.ConnectionType ||
			prev.Width != snap.Width ||
			prev.Height != snap.Height ||
			prev.Battery != snap.Battery
		r.devices[serial] = snap
		if changed {
			toUpsert = append(toUpsert, snap)
		}
	}
	r.mu.Unlock()

	for _, serial := range offlineSerials {
		_ = r.emitControl(ctx, protocol.CtrlDeviceOffline, protocol.DeviceOfflinePayload{
			AgentID: r.info.ID,
			Serial:  serial,
		})
	}
	for _, snap := range toUpsert {
		_ = r.emitControl(ctx, protocol.CtrlDeviceUpsert, snap)
	}
	r.syncMu.Unlock()

	for _, sess := range sessionsToStop {
		_ = sess.Stop()
		_ = r.emitControl(ctx, protocol.CtrlSessionStopped, protocol.SessionStoppedPayload{
			SessionID: sess.ID(),
			Serial:    sess.Serial(),
			ErrMsg:    "HarmonyOS device disconnected",
		})
	}
	for _, st := range streamsToStop {
		st.stop()
	}
}

func (r *Runtime) enrichDeviceSnapshot(snap protocol.DeviceSnapshot) protocol.DeviceSnapshot {
	snap.AgentID = r.info.ID
	if strings.TrimSpace(snap.WorkspaceID) == "" {
		snap.WorkspaceID = r.info.WorkspaceID
	}
	snap.Platform = snap.EffectivePlatform()
	snap.ConnectionType = snap.EffectiveConnectionType()
	if snap.Platform == protocol.PlatformIOS && snap.WDAURL == "" {
		if ep, ok := r.wdaEndpoints.Get(snap.Serial); ok && ep.WDAURL != "" {
			snap.WDAURL = ep.WDAURL
		}
	}
	if snap.State == "" {
		snap.State = protocol.DeviceStateIdle
	}
	snap.LastOnlineAt = time.Now().UnixMilli()
	return snap
}

// probeInitialFlagSecureIfNeeded avoids running a duplicate `dumpsys window` right after `*adb.Client.InspectDevice`
// (which already probes DetectFlagSecure internally), while still supporting custom FlagSecureDetector mocks.
func (r *Runtime) probeInitialFlagSecureIfNeeded(ctx context.Context, serial string, snap protocol.DeviceSnapshot) protocol.DeviceSnapshot {
	if snap.FlagSecure {
		return snap
	}
	if _, isRealADB := r.adb.(*adb.Client); isRealADB {
		return snap
	}
	if det, ok := r.adb.(FlagSecureDetector); ok && det != nil {
		if fs, err := det.DetectFlagSecure(ctx, serial); err == nil {
			snap.FlagSecure = fs
		}
	}
	return snap
}

func (r *Runtime) emitControl(ctx context.Context, ctrlType protocol.ControlType, payload any) error {
	env, err := protocol.NewControlEnvelope(ctrlType, "", time.Now().UnixMilli(), payload)
	if err != nil {
		return err
	}
	sendCtx, cancel := context.WithTimeout(ctx, controlSendTimeout)
	defer cancel()
	return r.bridge.SendControl(sendCtx, env)
}

func failAck(err error) (protocol.ControlAckPayload, error) {
	if err == nil {
		return protocol.ControlAckPayload{OK: true}, nil
	}
	return protocol.ControlAckPayload{
		OK:    false,
		Error: err.Error(),
	}, err
}

func sanitizeIdentifier(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_':
			b.WriteRune(r)
		case r == '.' || r == ' ':
			b.WriteByte('-')
		}
	}
	out := strings.Trim(b.String(), "-_")
	if out == "" {
		return "node"
	}
	return out
}
