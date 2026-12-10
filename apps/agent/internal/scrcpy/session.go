package scrcpy

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/EricChan-dev/aerotest/apps/agent/internal/deps"
	"github.com/EricChan-dev/aerotest/packages/protocol"
)

const (
	RemoteServerJarPath       = "/data/local/tmp/aerotest-scrcpy-server.jar"
	scrcpyCodecIDH264         = 0x68323634 // 'h264'
	maxScrcpyVideoPacketBytes = 16 * 1024 * 1024
	maxShellLogBytes          = 8 * 1024

	defaultHandshakeTimeout    = 3 * time.Second
	defaultDialRetryInterval   = 40 * time.Millisecond
	defaultControlWriteTimeout = 2 * time.Second
	defaultFirstFrameWait      = 400 * time.Millisecond
)

// ADBTransport abstracts the pure-Go ADB Smart Socket operations required by a Scrcpy session.
// *adb.Client implements this interface directly.
type ADBTransport interface {
	PushFile(ctx context.Context, serial string, localPath string, remotePath string, perm uint32) error
	ForwardLocalAbstract(ctx context.Context, serial string, localPort int, abstractName string) error
	RemoveForward(ctx context.Context, serial string, localPort int) error
	OpenShellStream(ctx context.Context, serial string, cmd string) (net.Conn, error)
}

// DeviceServiceDialer is an optional extension of ADBTransport implemented by *adb.Client.
// When available, Scrcpy dials `localabstract:scrcpy_<scid>` directly over the ADB 5037
// Smart Socket (`host:transport:<serial>` -> `localabstract:scrcpy_<scid>`), requiring zero
// ephemeral host `adb forward` ports and working seamlessly across container boundaries
// (e.g. `AEROTEST_ADB_SERVER_ADDR=host.docker.internal:5037`).
type DeviceServiceDialer interface {
	DialDeviceService(ctx context.Context, serial string, service string) (net.Conn, error)
}

// SessionConfig configures a single device's Scrcpy v2.7 streaming and control session.
type SessionConfig struct {
	SessionID      string
	Serial         string
	SDKInt         int
	PhysicalWidth  uint16
	PhysicalHeight uint16
	Quality        protocol.QualityConfig
	ADB            ADBTransport
	Deps           *deps.Manager
	Pipe           protocol.StreamPipe
	ServerJarPath  string

	// OnExit is invoked asynchronously at most once if the session terminates unexpectedly
	// (e.g. USB unplug, Scrcpy crash, or StreamPipe EOF while not explicitly stopped via Stop()).
	OnExit func(err error)

	HandshakeTimeout    time.Duration
	DialRetryInterval   time.Duration
	ControlWriteTimeout time.Duration
	FirstFrameWait      time.Duration
}

type encoderAttemptSpec struct {
	Name              string
	MaxSize           uint16
	BitRate           uint32
	MaxFPS            uint16
	VideoEncoder      string
	VideoCodecOptions string
}

type rawVideoPacket struct {
	ptsAndFlags uint64
	payload     []byte
}

type cappedLogBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *cappedLogBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	rem := maxShellLogBytes - b.buf.Len()
	if rem > 0 {
		if len(p) <= rem {
			_, _ = b.buf.Write(p)
		} else {
			_, _ = b.buf.Write(p[:rem])
		}
	}
	return len(p), nil
}

func (b *cappedLogBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return strings.TrimSpace(b.buf.String())
}

type encoderProc struct {
	ctx         context.Context
	cancel      context.CancelFunc
	stopping    atomic.Bool
	stopOnce    sync.Once
	wg          sync.WaitGroup
	desc        string
	localPort   int
	codedWidth  uint16
	codedHeight uint16
	videoConn   net.Conn
	controlConn net.Conn
	shellConn   net.Conn
	shellDone   chan struct{}
	shellLog    *cappedLogBuffer
	firstPacket *rawVideoPacket
}

func (p *encoderProc) stop(adbClient ADBTransport, serial string) {
	p.stopOnce.Do(func() {
		p.stopping.Store(true)
		p.cancel()
		if p.videoConn != nil {
			_ = p.videoConn.Close()
		}
		if p.controlConn != nil {
			_ = p.controlConn.Close()
		}
		if p.shellConn != nil {
			_ = p.shellConn.Close()
		}
		p.wg.Wait()
		if p.localPort > 0 && adbClient != nil {
			rmCtx, rmCancel := context.WithTimeout(context.Background(), 3*time.Second)
			_ = adbClient.RemoveForward(rmCtx, serial, p.localPort)
			rmCancel()
		}
	})
}

// Session manages the lifecycle, live quality switching, H.264 framing, and binary control
// injection of an active Scrcpy v2.7 session bound to a protocol.StreamPipe.
type Session struct {
	id                  string
	serial              string
	sdkInt              int
	physWidth           uint16
	physHeight          uint16
	adb                 ADBTransport
	pipe                protocol.StreamPipe
	serverJarPath       string
	onExit              func(err error)
	handshakeTimeout    time.Duration
	dialRetryInterval   time.Duration
	controlWriteTimeout time.Duration
	firstFrameWait      time.Duration

	ctx    context.Context
	cancel context.CancelFunc

	pipeWriteMu sync.Mutex
	procMu      sync.Mutex
	ctrlMu      sync.Mutex

	stateMu          sync.RWMutex
	activeProc       *encoderProc
	currentQuality   protocol.QualityConfig
	preferredEncoder string
	codedWidth       uint16
	codedHeight      uint16

	qualityCh chan protocol.QualityConfig
	clipSeq   atomic.Uint64

	stoppedByCaller atomic.Bool
	closeOnce       sync.Once
	sessionWG       sync.WaitGroup
}

// StartSession pushes scrcpy-server v2.7, runs the non-deadlocking dual-socket handshake
// with 3-level encoder self-healing fallback, and starts bidirectional media/control loops.
func StartSession(ctx context.Context, cfg SessionConfig) (*Session, error) {
	if strings.TrimSpace(cfg.Serial) == "" {
		return nil, errors.New("scrcpy: device serial must not be empty")
	}
	if cfg.ADB == nil {
		return nil, errors.New("scrcpy: ADB transport must not be nil")
	}
	if cfg.Pipe == nil {
		return nil, errors.New("scrcpy: StreamPipe must not be nil")
	}

	jarPath := strings.TrimSpace(cfg.ServerJarPath)
	if jarPath == "" {
		mgr := cfg.Deps
		if mgr == nil {
			mgr = deps.NewManager()
		}
		resolved, err := mgr.ResolveScrcpyServer()
		if err != nil {
			return nil, fmt.Errorf("scrcpy: resolve server jar: %w", err)
		}
		jarPath = resolved
	}

	hsTimeout := cfg.HandshakeTimeout
	if hsTimeout <= 0 {
		hsTimeout = defaultHandshakeTimeout
	}
	retryInterval := cfg.DialRetryInterval
	if retryInterval <= 0 {
		retryInterval = defaultDialRetryInterval
	}
	ctrlWriteTimeout := cfg.ControlWriteTimeout
	if ctrlWriteTimeout <= 0 {
		ctrlWriteTimeout = defaultControlWriteTimeout
	}
	firstWait := cfg.FirstFrameWait
	if firstWait <= 0 {
		firstWait = defaultFirstFrameWait
	}

	quality := normalizeQualityConfig(cfg.Quality)
	sessCtx, sessCancel := context.WithCancel(context.Background())

	s := &Session{
		id:                  cfg.SessionID,
		serial:              cfg.Serial,
		sdkInt:              cfg.SDKInt,
		physWidth:           cfg.PhysicalWidth,
		physHeight:          cfg.PhysicalHeight,
		adb:                 cfg.ADB,
		pipe:                cfg.Pipe,
		serverJarPath:       jarPath,
		onExit:              cfg.OnExit,
		handshakeTimeout:    hsTimeout,
		dialRetryInterval:   retryInterval,
		controlWriteTimeout: ctrlWriteTimeout,
		firstFrameWait:      firstWait,
		ctx:                 sessCtx,
		cancel:              sessCancel,
		currentQuality:      quality,
		qualityCh:           make(chan protocol.QualityConfig, 1),
	}

	proc, err := s.startEncoderWithFallback(ctx, quality)
	if err != nil {
		sessCancel()
		return nil, err
	}

	s.setActiveProc(proc, quality)
	s.launchProcLoops(proc)

	s.sessionWG.Add(2)
	go s.downstreamReadLoop()
	go s.qualityWorkerLoop()

	return s, nil
}

// ID returns the session identifier.
func (s *Session) ID() string { return s.id }

// Serial returns the bound Android device serial.
func (s *Session) Serial() string { return s.serial }

// EncoderDesc returns the active encoder fallback level description (e.g. "level1-hw-baseline").
func (s *Session) EncoderDesc() string {
	s.stateMu.RLock()
	defer s.stateMu.RUnlock()
	if s.activeProc == nil {
		return ""
	}
	return s.activeProc.desc
}

// CurrentQuality returns the active quality configuration.
func (s *Session) CurrentQuality() protocol.QualityConfig {
	s.stateMu.RLock()
	defer s.stateMu.RUnlock()
	return s.currentQuality
}

// UpdateQuality restarts the underlying Scrcpy encoder process with new parameters while keeping
// the outer StreamPipe open so the client seamlessly transitions to the new resolution/bitrate.
func (s *Session) UpdateQuality(ctx context.Context, quality protocol.QualityConfig) error {
	if s.ctx.Err() != nil {
		return errors.New("scrcpy: session already closed")
	}
	norm := normalizeQualityConfig(quality)

	s.procMu.Lock()
	defer s.procMu.Unlock()

	if s.ctx.Err() != nil {
		return errors.New("scrcpy: session already closed")
	}

	s.stateMu.RLock()
	oldProc := s.activeProc
	s.stateMu.RUnlock()

	if oldProc != nil {
		oldProc.stop(s.adb, s.serial)
	}

	startCtx, cancelStart := mergeCancelContext(ctx, s.ctx)
	defer cancelStart()

	newProc, err := s.startEncoderWithFallback(startCtx, norm)
	if err != nil {
		go s.failUnexpected(fmt.Errorf("scrcpy live quality switch failed: %w", err))
		return err
	}

	s.setActiveProc(newProc, norm)
	s.launchProcLoops(newProc)
	return nil
}

func mergeCancelContext(primary, secondary context.Context) (context.Context, context.CancelFunc) {
	if primary == nil || primary == secondary {
		return secondary, func() {}
	}
	merged, cancel := context.WithCancel(primary)
	stop := context.AfterFunc(secondary, cancel)
	return merged, func() {
		stop()
		cancel()
	}
}

// RequestKeyframe refreshes the Scrcpy encoder at the current quality so a clean SPS/PPS + IDR
// keyframe sequence is emitted onto the StreamPipe immediately.
func (s *Session) RequestKeyframe(ctx context.Context) error {
	return s.UpdateQuality(ctx, s.CurrentQuality())
}

// Stop terminates the Scrcpy process, closes both sockets and the StreamPipe, removes the ADB TCP
// forward, and waits for all background goroutines to exit cleanly.
func (s *Session) Stop() error {
	s.stoppedByCaller.Store(true)
	s.shutdown(nil)
	s.sessionWG.Wait()
	return nil
}

func (s *Session) failUnexpected(err error) {
	if s.stoppedByCaller.Load() {
		return
	}
	s.shutdown(err)
}

func (s *Session) shutdown(unexpectedErr error) {
	s.closeOnce.Do(func() {
		s.cancel()

		s.procMu.Lock()
		s.stateMu.Lock()
		proc := s.activeProc
		s.activeProc = nil
		s.stateMu.Unlock()
		if proc != nil {
			proc.stop(s.adb, s.serial)
		}
		s.procMu.Unlock()

		_ = s.pipe.Close()

		if unexpectedErr != nil && !s.stoppedByCaller.Load() && s.onExit != nil {
			go s.onExit(unexpectedErr)
		}
	})
}

func (s *Session) setActiveProc(proc *encoderProc, quality protocol.QualityConfig) {
	s.stateMu.Lock()
	s.activeProc = proc
	s.currentQuality = quality
	s.codedWidth = proc.codedWidth
	s.codedHeight = proc.codedHeight
	s.stateMu.Unlock()
}

func (s *Session) setCodedDimensions(w, h uint16) {
	s.stateMu.Lock()
	s.codedWidth = w
	s.codedHeight = h
	s.stateMu.Unlock()
}

func (s *Session) getCodedDimensions() (uint16, uint16) {
	s.stateMu.RLock()
	defer s.stateMu.RUnlock()
	return s.codedWidth, s.codedHeight
}

func (s *Session) getActiveProc() *encoderProc {
	s.stateMu.RLock()
	defer s.stateMu.RUnlock()
	return s.activeProc
}

func normalizeQualityConfig(q protocol.QualityConfig) protocol.QualityConfig {
	def := protocol.ResolveQualityPreset(protocol.QualityHD)
	if q.MaxSize == 0 {
		q.MaxSize = def.MaxSize
	}
	q.MaxSize = protocol.AlignMacroblock16(q.MaxSize)
	if q.BitRate == 0 {
		q.BitRate = def.BitRate
	}
	if q.MaxFPS == 0 {
		q.MaxFPS = def.MaxFPS
	}
	return q
}

func buildEncoderFallbackSpecs(q protocol.QualityConfig, sdkInt int) []encoderAttemptSpec {
	aligned := protocol.AlignMacroblock16(q.MaxSize)
	swMaxSize := min(aligned, uint16(720))
	specs := []encoderAttemptSpec{
		{
			Name:              "level1-hw-baseline",
			MaxSize:           aligned,
			BitRate:           q.BitRate,
			MaxFPS:            q.MaxFPS,
			VideoCodecOptions: "i-frame-interval=2,profile=1",
		},
		{
			Name:    "level2-hw-default",
			MaxSize: aligned,
			BitRate: q.BitRate,
			MaxFPS:  q.MaxFPS,
		},
		{
			Name:         "level3-sw-omx",
			MaxSize:      swMaxSize,
			BitRate:      q.BitRate,
			MaxFPS:       q.MaxFPS,
			VideoEncoder: "OMX.google.h264.encoder",
		},
	}
	if sdkInt >= 29 {
		specs = append(specs, encoderAttemptSpec{
			Name:         "level3b-sw-c2",
			MaxSize:      swMaxSize,
			BitRate:      q.BitRate,
			MaxFPS:       q.MaxFPS,
			VideoEncoder: "c2.android.avc.encoder",
		})
	}
	return specs
}

func (s *Session) startEncoderWithFallback(ctx context.Context, q protocol.QualityConfig) (*encoderProc, error) {
	specs := buildEncoderFallbackSpecs(q, s.sdkInt)
	s.stateMu.RLock()
	prefName := s.preferredEncoder
	s.stateMu.RUnlock()
	if prefName != "" {
		specs = prioritizeEncoderSpec(specs, prefName)
	}
	var errs []string

	for _, spec := range specs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if err := s.ctx.Err(); err != nil {
			return nil, err
		}

		proc, err := s.tryStartSingleEncoder(ctx, spec)
		if err == nil {
			s.stateMu.Lock()
			s.preferredEncoder = spec.Name
			s.stateMu.Unlock()
			return proc, nil
		}
		errs = append(errs, fmt.Sprintf("%s: %v", spec.Name, err))
	}
	return nil, fmt.Errorf("scrcpy all encoder levels failed on %s (%s)", s.serial, strings.Join(errs, "; "))
}

func prioritizeEncoderSpec(specs []encoderAttemptSpec, preferredName string) []encoderAttemptSpec {
	idx := -1
	for i, sp := range specs {
		if sp.Name == preferredName {
			idx = i
			break
		}
	}
	if idx <= 0 {
		return specs
	}
	reordered := make([]encoderAttemptSpec, 0, len(specs))
	reordered = append(reordered, specs[idx])
	reordered = append(reordered, specs[:idx]...)
	reordered = append(reordered, specs[idx+1:]...)
	return reordered
}

func (s *Session) tryStartSingleEncoder(parentCtx context.Context, spec encoderAttemptSpec) (*encoderProc, error) {
	scid, err := randomSCID31()
	if err != nil {
		return nil, err
	}
	scidHex := fmt.Sprintf("%08x", scid)
	abstractName := "scrcpy_" + scidHex
	// Use a per-attempt scid-scoped JAR path so Scrcpy's async CleanUp.unlinkSelf() from a
	// failed fallback level or previous quality switch never unlinks the newly pushed JAR.
	remoteJarPath := fmt.Sprintf("/data/local/tmp/aerotest-scrcpy-server-%s.jar", scidHex)

	if err := s.adb.PushFile(parentCtx, s.serial, s.serverJarPath, remoteJarPath, 0o644); err != nil {
		return nil, fmt.Errorf("push server jar to %s: %w", s.serial, err)
	}

	directDialer, useDirectService := s.adb.(DeviceServiceDialer)
	var localPort int
	if !useDirectService {
		localPort, err = s.allocateAndForwardPort(parentCtx, abstractName)
		if err != nil {
			return nil, err
		}
	}

	procCtx, procCancel := context.WithCancel(s.ctx)
	stopParentWatch := context.AfterFunc(parentCtx, procCancel)
	defer stopParentWatch()

	shellLog := &cappedLogBuffer{}
	shellDone := make(chan struct{})

	proc := &encoderProc{
		ctx:       procCtx,
		cancel:    procCancel,
		desc:      spec.Name,
		localPort: localPort,
		shellDone: shellDone,
		shellLog:  shellLog,
	}

	cleanupFailed := func() {
		proc.stop(s.adb, s.serial)
	}

	hsDeadline := time.Now().Add(s.handshakeTimeout)
	if dl, ok := parentCtx.Deadline(); ok && dl.Before(hsDeadline) {
		hsDeadline = dl
	}
	hsRem := time.Until(hsDeadline)
	if hsRem <= 0 {
		cleanupFailed()
		return nil, fmt.Errorf("scrcpy handshake deadline exceeded before launch on %s", s.serial)
	}
	hsTimer := time.AfterFunc(hsRem+50*time.Millisecond, procCancel)
	defer hsTimer.Stop()

	launchCmd := buildScrcpyLaunchCommand(remoteJarPath, scidHex, spec)
	shellConn, err := s.adb.OpenShellStream(procCtx, s.serial, launchCmd)
	if err != nil {
		cleanupFailed()
		return nil, fmt.Errorf("open app_process stream: %w", err)
	}
	proc.shellConn = shellConn

	proc.wg.Add(1)
	go func() {
		defer proc.wg.Done()
		defer close(shellDone)
		_, _ = io.Copy(shellLog, shellConn)
	}()

	targetAddr := fmt.Sprintf("127.0.0.1:%d", localPort)
	targetService := "localabstract:" + abstractName

	dialScrcpyStream := func(timeout time.Duration) (net.Conn, error) {
		if useDirectService {
			// Pass procCtx (which carries no deadline) so trackedConn stays open for the lifetime
			// of encoderProc without leaving a short dial deadline on the upgraded stream.
			return directDialer.DialDeviceService(procCtx, s.serial, targetService)
		}
		d := net.Dialer{Timeout: timeout}
		return d.DialContext(parentCtx, "tcp", targetAddr)
	}

	// Step 1: Retry dialing videoConn until scrcpy-server writes the 0x00 dummy byte.
	var videoConn net.Conn
	var controlConn net.Conn
	for {
		if err := parentCtx.Err(); err != nil {
			cleanupFailed()
			return nil, err
		}
		if err := s.ctx.Err(); err != nil {
			cleanupFailed()
			return nil, err
		}
		now := time.Now()
		if !now.Before(hsDeadline) {
			logTail := shellLog.String()
			cleanupFailed()
			return nil, fmt.Errorf("timed out waiting for video dummy byte (log: %s)", logTail)
		}

		dialTimeout := 300 * time.Millisecond
		if rem := time.Until(hsDeadline); rem < dialTimeout {
			dialTimeout = rem
		}
		vc, dialErr := dialScrcpyStream(dialTimeout)
		if dialErr != nil {
			if isChanClosed(shellDone) {
				logTail := shellLog.String()
				cleanupFailed()
				return nil, fmt.Errorf("app_process exited before socket bind: %v (log: %s)", dialErr, logTail)
			}
			if err := sleepWithContext(parentCtx, s.dialRetryInterval); err != nil {
				cleanupFailed()
				return nil, err
			}
			continue
		}

		readWait := 250 * time.Millisecond
		if rem := time.Until(hsDeadline); rem < readWait {
			readWait = rem
		}
		_ = vc.SetReadDeadline(time.Now().Add(readWait))
		var dummy [1]byte
		_, readErr := io.ReadFull(vc, dummy[:])
		_ = vc.SetReadDeadline(time.Time{})
		if readErr != nil {
			_ = vc.Close()
			if isChanClosed(shellDone) {
				logTail := shellLog.String()
				cleanupFailed()
				return nil, fmt.Errorf("app_process exited during dummy read: %v (log: %s)", readErr, logTail)
			}
			if err := sleepWithContext(parentCtx, s.dialRetryInterval); err != nil {
				cleanupFailed()
				return nil, err
			}
			continue
		}
		if dummy[0] != 0x00 {
			_ = vc.Close()
			cleanupFailed()
			return nil, fmt.Errorf("unexpected video dummy byte 0x%02x", dummy[0])
		}

		// Step 2 (CRITICAL): Immediately dial controlConn BEFORE reading 64-byte device meta!
		// Scrcpy v2.7 DesktopConnection.open() blocks in localServerSocket.accept() for controlSocket
		// right after sending the single dummy byte on videoSocket. There is NO dummy byte on controlConn.
		ctrlDialTimeout := 300 * time.Millisecond
		if rem := time.Until(hsDeadline); rem > ctrlDialTimeout {
			ctrlDialTimeout = rem
		}
		cc, ctrlDialErr := dialScrcpyStream(ctrlDialTimeout)
		if ctrlDialErr != nil {
			_ = vc.Close()
			cleanupFailed()
			return nil, fmt.Errorf("dial control socket: %w", ctrlDialErr)
		}

		videoConn = vc
		controlConn = cc
		break
	}

	if !hsTimer.Stop() {
		_ = videoConn.Close()
		_ = controlConn.Close()
		cleanupFailed()
		return nil, fmt.Errorf("timed out waiting for scrcpy dual-socket handshake (log: %s)", shellLog.String())
	}

	proc.videoConn = videoConn
	proc.controlConn = controlConn

	// Step 3: Read 64-byte device name and 12-byte video codec meta on videoConn.
	_ = videoConn.SetReadDeadline(hsDeadline)
	var devMeta [64]byte
	if _, err := io.ReadFull(videoConn, devMeta[:]); err != nil {
		logTail := shellLog.String()
		cleanupFailed()
		return nil, fmt.Errorf("read 64-byte device meta: %w (log: %s)", err, logTail)
	}

	var codecMeta [12]byte
	if _, err := io.ReadFull(videoConn, codecMeta[:]); err != nil {
		logTail := shellLog.String()
		cleanupFailed()
		return nil, fmt.Errorf("read 12-byte codec meta: %w (log: %s)", err, logTail)
	}
	_ = videoConn.SetReadDeadline(time.Time{})

	codecID := binary.BigEndian.Uint32(codecMeta[0:4])
	codedW := binary.BigEndian.Uint32(codecMeta[4:8])
	codedH := binary.BigEndian.Uint32(codecMeta[8:12])
	if codecID != scrcpyCodecIDH264 || codedW == 0 || codedW > 0xFFFF || codedH == 0 || codedH > 0xFFFF {
		logTail := shellLog.String()
		cleanupFailed()
		return nil, fmt.Errorf("invalid codec meta id=0x%08x size=%dx%d (log: %s)", codecID, codedW, codedH, logTail)
	}
	proc.codedWidth = uint16(codedW)
	proc.codedHeight = uint16(codedH)

	// Step 4: Probe first video packet (within firstFrameWait) so MediaCodec.configure() crashes
	// that happen right AFTER Streamer.writeVideoHeader() are caught and trigger fallback cleanly!
	_ = videoConn.SetReadDeadline(time.Now().Add(s.firstFrameWait))
	var firstHdr [12]byte
	nHdr, firstErr := io.ReadFull(videoConn, firstHdr[:])
	_ = videoConn.SetReadDeadline(time.Time{})

	if firstErr == nil {
		pkt, pktErr := readVideoPayloadFromHeader(videoConn, firstHdr, hsDeadline)
		if pktErr != nil {
			logTail := shellLog.String()
			cleanupFailed()
			return nil, fmt.Errorf("read initial video packet payload: %w (log: %s)", pktErr, logTail)
		}
		proc.firstPacket = pkt
	} else if isNetTimeout(firstErr) && !isChanClosed(shellDone) {
		if nHdr > 0 {
			// Finish reading the partially arrived 12-byte frame header so stream framing stays aligned.
			_ = videoConn.SetReadDeadline(hsDeadline)
			_, restErr := io.ReadFull(videoConn, firstHdr[nHdr:])
			_ = videoConn.SetReadDeadline(time.Time{})
			if restErr != nil {
				logTail := shellLog.String()
				cleanupFailed()
				return nil, fmt.Errorf("complete partial initial frame header: %w (log: %s)", restErr, logTail)
			}
			pkt, pktErr := readVideoPayloadFromHeader(videoConn, firstHdr, hsDeadline)
			if pktErr != nil {
				logTail := shellLog.String()
				cleanupFailed()
				return nil, fmt.Errorf("read initial video payload after partial header: %w (log: %s)", pktErr, logTail)
			}
			proc.firstPacket = pkt
		}
		// If nHdr == 0 and shell is still alive, encoder initialized cleanly (e.g. phone screen is asleep).
	} else {
		logTail := shellLog.String()
		cleanupFailed()
		return nil, fmt.Errorf("encoder stream closed before first frame: %v (log: %s)", firstErr, logTail)
	}

	if !stopParentWatch() {
		cleanupFailed()
		if err := parentCtx.Err(); err != nil {
			return nil, err
		}
		return nil, procCtx.Err()
	}

	return proc, nil
}

func readVideoPayloadFromHeader(r net.Conn, hdr [12]byte, deadline time.Time) (*rawVideoPacket, error) {
	ptsAndFlags := binary.BigEndian.Uint64(hdr[0:8])
	packetSize := binary.BigEndian.Uint32(hdr[8:12])
	if packetSize > maxScrcpyVideoPacketBytes {
		return nil, fmt.Errorf("scrcpy packet size %d exceeds maximum %d", packetSize, maxScrcpyVideoPacketBytes)
	}
	payload := make([]byte, packetSize)
	if packetSize > 0 {
		_ = r.SetReadDeadline(deadline)
		_, err := io.ReadFull(r, payload)
		_ = r.SetReadDeadline(time.Time{})
		if err != nil {
			return nil, err
		}
	}
	return &rawVideoPacket{
		ptsAndFlags: ptsAndFlags,
		payload:     payload,
	}, nil
}

func (s *Session) launchProcLoops(proc *encoderProc) {
	proc.wg.Add(2)
	go s.videoReadLoop(proc)
	go s.controlReadLoop(proc)
}

func (s *Session) videoReadLoop(proc *encoderProc) {
	defer proc.wg.Done()

	curCodedW := proc.codedWidth
	curCodedH := proc.codedHeight
	physW, physH := s.effectivePhysicalSize(curCodedW, curCodedH)
	rotation := inferRotation(curCodedW, curCodedH, physW, physH)

	// Always emit 0x04 SCREEN_META first for this encoder stream.
	initMeta := protocol.EncodeScreenMetaFrame(nowMicros(), protocol.ScreenMeta{
		Rotation:       rotation,
		CodedWidth:     curCodedW,
		CodedHeight:    curCodedH,
		PhysicalWidth:  physW,
		PhysicalHeight: physH,
	})
	if err := s.sendPipeFrame(proc.ctx, initMeta); err != nil {
		if !proc.stopping.Load() && s.ctx.Err() == nil {
			go s.failUnexpected(fmt.Errorf("send initial SCREEN_META: %w", err))
		}
		return
	}

	emitPacket := func(ptsAndFlags uint64, payload []byte) error {
		if len(payload) == 0 {
			return nil
		}
		isConfig := (ptsAndFlags & (uint64(1) << 63)) != 0
		isKeyFrame := (ptsAndFlags & (uint64(1) << 62)) != 0
		pts := ptsAndFlags &^ ((uint64(1) << 63) | (uint64(1) << 62))

		if isConfig {
			if spsW, spsH, ok := ParseH264SPSDimensions(payload); ok && spsW > 0 && spsH > 0 {
				if spsW != curCodedW || spsH != curCodedH {
					curCodedW = spsW
					curCodedH = spsH
					s.setCodedDimensions(curCodedW, curCodedH)
					rotation = inferRotation(curCodedW, curCodedH, physW, physH)
					rotMeta := protocol.EncodeScreenMetaFrame(nowMicros(), protocol.ScreenMeta{
						Rotation:       rotation,
						CodedWidth:     curCodedW,
						CodedHeight:    curCodedH,
						PhysicalWidth:  physW,
						PhysicalHeight: physH,
					})
					if err := s.sendPipeFrame(proc.ctx, rotMeta); err != nil {
						return err
					}
				}
			}
			return s.sendPipeFrame(proc.ctx, protocol.EncodeVideoFrame(protocol.FrameVideoConfig, rotation, nowMicros(), payload))
		}
		if isKeyFrame {
			return s.sendPipeFrame(proc.ctx, protocol.EncodeVideoFrame(protocol.FrameVideoKeyframe, 1, pts, payload))
		}
		return s.sendPipeFrame(proc.ctx, protocol.EncodeVideoFrame(protocol.FrameVideoPFrame, 0, pts, payload))
	}

	if proc.firstPacket != nil {
		pkt := proc.firstPacket
		proc.firstPacket = nil
		if err := emitPacket(pkt.ptsAndFlags, pkt.payload); err != nil {
			if !proc.stopping.Load() && s.ctx.Err() == nil {
				go s.failUnexpected(fmt.Errorf("send first video frame: %w", err))
			}
			return
		}
	}

	var hdr [12]byte
	for {
		if _, err := io.ReadFull(proc.videoConn, hdr[:]); err != nil {
			if proc.stopping.Load() || s.ctx.Err() != nil {
				return
			}
			go s.failUnexpected(fmt.Errorf("scrcpy video stream ended: %w", err))
			return
		}

		ptsAndFlags := binary.BigEndian.Uint64(hdr[0:8])
		packetSize := binary.BigEndian.Uint32(hdr[8:12])
		if packetSize > maxScrcpyVideoPacketBytes {
			if !proc.stopping.Load() && s.ctx.Err() == nil {
				go s.failUnexpected(fmt.Errorf("scrcpy video packet size %d exceeds 16MiB limit", packetSize))
			}
			return
		}
		if packetSize == 0 {
			continue
		}

		payload := make([]byte, packetSize)
		if _, err := io.ReadFull(proc.videoConn, payload); err != nil {
			if proc.stopping.Load() || s.ctx.Err() != nil {
				return
			}
			go s.failUnexpected(fmt.Errorf("scrcpy video payload read failed: %w", err))
			return
		}

		if err := emitPacket(ptsAndFlags, payload); err != nil {
			if proc.stopping.Load() || s.ctx.Err() != nil {
				return
			}
			go s.failUnexpected(fmt.Errorf("stream pipe send video frame failed: %w", err))
			return
		}
	}
}

func (s *Session) controlReadLoop(proc *encoderProc) {
	defer proc.wg.Done()

	for {
		msg, err := ReadScrcpyDeviceMessage(proc.controlConn)
		if err != nil {
			return
		}
		if msg.Type == DeviceMsgClipboard {
			frame := protocol.EncodeClipboardEventFrame(nowMicros(), msg.ClipboardText)
			if sendErr := s.sendPipeFrame(proc.ctx, frame); sendErr != nil {
				return
			}
		}
	}
}

func (s *Session) qualityWorkerLoop() {
	defer s.sessionWG.Done()
	for {
		select {
		case <-s.ctx.Done():
			return
		case q := <-s.qualityCh:
			_ = s.UpdateQuality(s.ctx, q)
		}
	}
}

func (s *Session) enqueueQualityUpdate(q protocol.QualityConfig) {
	// Replace any pending unstarted quality request with the latest one.
	select {
	case <-s.qualityCh:
	default:
	}
	select {
	case s.qualityCh <- q:
	case <-s.ctx.Done():
	}
}

func (s *Session) downstreamReadLoop() {
	defer s.sessionWG.Done()

	for {
		raw, err := s.pipe.RecvBinaryFrame(s.ctx)
		if err != nil {
			if s.ctx.Err() != nil || s.stoppedByCaller.Load() {
				return
			}
			s.failUnexpected(fmt.Errorf("stream pipe closed: %w", err))
			return
		}

		hdr, payload, decErr := protocol.DecodeFrame(raw)
		if decErr != nil {
			continue
		}

		switch hdr.Type {
		case protocol.FramePing:
			_ = s.sendPipeFrame(s.ctx, protocol.EncodePongFrame(hdr.TimestampUs))

		case protocol.FrameSetQuality:
			q, err := protocol.DecodeSetQuality(hdr, payload)
			if err == nil {
				s.enqueueQualityUpdate(q)
			}

		case protocol.FrameTouchEvent:
			ev, err := protocol.DecodeTouchEvent(hdr, payload)
			if err == nil {
				if ev.ScreenWidth == 0 || ev.ScreenHeight == 0 {
					cw, ch := s.getCodedDimensions()
					ev.ScreenWidth, ev.ScreenHeight = cw, ch
				}
				pkt := EncodeScrcpyTouch(ev)
				_ = s.writeControlBytes(pkt[:])
			}

		case protocol.FrameScrollEvent:
			ev, err := protocol.DecodeScrollEvent(hdr, payload)
			if err == nil {
				if ev.ScreenWidth == 0 || ev.ScreenHeight == 0 {
					cw, ch := s.getCodedDimensions()
					ev.ScreenWidth, ev.ScreenHeight = cw, ch
				}
				pkt := EncodeScrcpyScroll(ev)
				_ = s.writeControlBytes(pkt)
			}

		case protocol.FrameKeyEvent:
			ev, err := protocol.DecodeKeyEvent(hdr, payload)
			if err == nil {
				pkt, encErr := EncodeScrcpyKey(ev)
				if encErr == nil {
					_ = s.writeControlBytes(pkt)
				}
			}

		case protocol.FrameTextInject:
			text, err := protocol.DecodeTextInject(hdr, payload)
			if err == nil {
				pkt := EncodeScrcpyTextInject(text)
				if len(pkt) > 0 {
					_ = s.writeControlBytes(pkt)
				}
			}

		case protocol.FrameSetClipboard:
			paste, text, err := protocol.DecodeSetClipboard(hdr, payload)
			if err == nil {
				seq := s.clipSeq.Add(1)
				pkt := EncodeScrcpySetClipboard(seq, paste, text)
				_ = s.writeControlBytes(pkt)
			}

		case protocol.FrameDeviceCommand:
			cmd, err := protocol.DecodeDeviceCommand(hdr, payload)
			if err == nil {
				pkt, encErr := EncodeScrcpyDeviceCommand(cmd)
				if encErr == nil {
					_ = s.writeControlBytes(pkt)
				}
			}
		}
	}
}

func (s *Session) sendPipeFrame(ctx context.Context, frame []byte) error {
	s.pipeWriteMu.Lock()
	defer s.pipeWriteMu.Unlock()
	return s.pipe.SendBinaryFrame(ctx, frame)
}

func (s *Session) writeControlBytes(data []byte) error {
	if len(data) == 0 {
		return nil
	}
	s.ctrlMu.Lock()
	defer s.ctrlMu.Unlock()

	proc := s.getActiveProc()
	if proc == nil || proc.stopping.Load() || proc.controlConn == nil {
		return nil
	}

	_ = proc.controlConn.SetWriteDeadline(time.Now().Add(s.controlWriteTimeout))
	defer func() {
		_ = proc.controlConn.SetWriteDeadline(time.Time{})
	}()

	for len(data) > 0 {
		n, err := proc.controlConn.Write(data)
		if err != nil {
			return err
		}
		if n == 0 {
			return io.ErrShortWrite
		}
		data = data[n:]
	}
	return nil
}

func (s *Session) allocateAndForwardPort(ctx context.Context, abstractName string) (int, error) {
	var lastErr error
	for i := 0; i < 3; i++ {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return 0, fmt.Errorf("allocate local tcp port: %w", err)
		}
		port := ln.Addr().(*net.TCPAddr).Port
		_ = ln.Close()

		if err := s.adb.ForwardLocalAbstract(ctx, s.serial, port, abstractName); err != nil {
			lastErr = err
			continue
		}
		return port, nil
	}
	return 0, fmt.Errorf("forward localabstract:%s failed: %w", abstractName, lastErr)
}

func (s *Session) effectivePhysicalSize(codedW, codedH uint16) (uint16, uint16) {
	if s.physWidth > 0 && s.physHeight > 0 {
		return s.physWidth, s.physHeight
	}
	return codedW, codedH
}

func inferRotation(codedW, codedH, physW, physH uint16) uint16 {
	if physW == 0 || physH == 0 || codedW == 0 || codedH == 0 {
		return 0
	}
	physLandscape := physW > physH
	codedLandscape := codedW > codedH
	if physLandscape != codedLandscape {
		return 90
	}
	return 0
}

func buildScrcpyLaunchCommand(remoteJarPath, scidHex string, spec encoderAttemptSpec) string {
	if remoteJarPath == "" {
		remoteJarPath = RemoteServerJarPath
	}
	var b strings.Builder
	fmt.Fprintf(&b,
		"CLASSPATH=%s app_process / com.genymobile.scrcpy.Server 2.7 scid=%s log_level=info tunnel_forward=true video=true audio=false control=true cleanup=true send_device_meta=true send_frame_meta=true send_dummy_byte=true send_codec_meta=true video_codec=h264 max_size=%d video_bit_rate=%d max_fps=%d",
		remoteJarPath, scidHex, spec.MaxSize, spec.BitRate, spec.MaxFPS,
	)
	if spec.VideoEncoder != "" {
		b.WriteString(" video_encoder=")
		b.WriteString(spec.VideoEncoder)
	}
	if spec.VideoCodecOptions != "" {
		b.WriteString(" video_codec_options=")
		b.WriteString(spec.VideoCodecOptions)
	}
	return b.String()
}

func randomSCID31() (uint32, error) {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return 0, fmt.Errorf("generate scrcpy scid: %w", err)
	}
	v := binary.BigEndian.Uint32(b[:]) & 0x7fffffff
	if v == 0 {
		v = 1
	}
	return v, nil
}

func nowMicros() uint64 {
	return uint64(time.Now().UnixMicro())
}

func isChanClosed(ch <-chan struct{}) bool {
	select {
	case <-ch:
		return true
	default:
		return false
	}
}

func sleepWithContext(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func isNetTimeout(err error) bool {
	if errors.Is(err, os.ErrDeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}

// ParseH264SPSDimensions extracts the cropped display width and height from an H.264 Annex-B
// configuration packet containing an SPS NAL unit (nal_unit_type == 7).
func ParseH264SPSDimensions(annexB []byte) (uint16, uint16, bool) {
	spsNAL := findH264NALUnit(annexB, 7)
	if len(spsNAL) < 4 {
		return 0, 0, false
	}
	rbsp := unescapeH264RBSP(spsNAL[1:]) // skip 1-byte NAL header
	br := &bitReader{data: rbsp}

	profileIDC, ok := br.readBits(8)
	if !ok {
		return 0, 0, false
	}
	if _, ok := br.readBits(16); !ok { // constraint flags (8) + level_idc (8)
		return 0, 0, false
	}
	if _, ok := br.readUE(); !ok { // seq_parameter_set_id
		return 0, 0, false
	}

	chromaFormatIDC := uint32(1)
	switch profileIDC {
	case 100, 110, 122, 244, 44, 83, 86, 118, 128, 138, 139, 134, 135:
		chromaFormatIDC, ok = br.readUE()
		if !ok {
			return 0, 0, false
		}
		if chromaFormatIDC == 3 {
			if _, ok := br.readBit(); !ok {
				return 0, 0, false
			}
		}
		if _, ok := br.readUE(); !ok { // bit_depth_luma_minus8
			return 0, 0, false
		}
		if _, ok := br.readUE(); !ok { // bit_depth_chroma_minus8
			return 0, 0, false
		}
		if _, ok := br.readBit(); !ok { // qpprime_y_zero_transform_bypass_flag
			return 0, 0, false
		}
		scalingPresent, ok := br.readBit()
		if !ok {
			return 0, 0, false
		}
		if scalingPresent == 1 {
			limit := 8
			if chromaFormatIDC == 3 {
				limit = 12
			}
			for i := 0; i < limit; i++ {
				listPresent, ok := br.readBit()
				if !ok {
					return 0, 0, false
				}
				if listPresent == 1 {
					size := 16
					if i >= 6 {
						size = 64
					}
					if !br.skipScalingList(size) {
						return 0, 0, false
					}
				}
			}
		}
	}

	if _, ok := br.readUE(); !ok { // log2_max_frame_num_minus4
		return 0, 0, false
	}
	pocType, ok := br.readUE()
	if !ok {
		return 0, 0, false
	}
	switch pocType {
	case 0:
		if _, ok := br.readUE(); !ok {
			return 0, 0, false
		}
	case 1:
		if _, ok := br.readBit(); !ok {
			return 0, 0, false
		}
		if _, ok := br.readSE(); !ok {
			return 0, 0, false
		}
		if _, ok := br.readSE(); !ok {
			return 0, 0, false
		}
		numRef, ok := br.readUE()
		if !ok || numRef > 256 {
			return 0, 0, false
		}
		for i := uint32(0); i < numRef; i++ {
			if _, ok := br.readSE(); !ok {
				return 0, 0, false
			}
		}
	}

	if _, ok := br.readUE(); !ok { // max_num_ref_frames
		return 0, 0, false
	}
	if _, ok := br.readBit(); !ok { // gaps_in_frame_num_value_allowed_flag
		return 0, 0, false
	}
	picWidthInMbsMinus1, ok := br.readUE()
	if !ok {
		return 0, 0, false
	}
	picHeightInMapUnitsMinus1, ok := br.readUE()
	if !ok {
		return 0, 0, false
	}
	frameMbsOnlyFlag, ok := br.readBit()
	if !ok {
		return 0, 0, false
	}
	if frameMbsOnlyFlag == 0 {
		if _, ok := br.readBit(); !ok {
			return 0, 0, false
		}
	}
	if _, ok := br.readBit(); !ok { // direct_8x8_inference_flag
		return 0, 0, false
	}
	frameCroppingFlag, ok := br.readBit()
	if !ok {
		return 0, 0, false
	}

	var cropLeft, cropRight, cropTop, cropBottom uint32
	if frameCroppingFlag == 1 {
		if cropLeft, ok = br.readUE(); !ok {
			return 0, 0, false
		}
		if cropRight, ok = br.readUE(); !ok {
			return 0, 0, false
		}
		if cropTop, ok = br.readUE(); !ok {
			return 0, 0, false
		}
		if cropBottom, ok = br.readUE(); !ok {
			return 0, 0, false
		}
	}

	width := (uint64(picWidthInMbsMinus1) + 1) * 16
	height := (2 - uint64(frameMbsOnlyFlag)) * (uint64(picHeightInMapUnitsMinus1) + 1) * 16

	var cropUnitX, cropUnitY uint64 = 1, 2 - uint64(frameMbsOnlyFlag)
	switch chromaFormatIDC {
	case 1:
		cropUnitX = 2
		cropUnitY = 2 * (2 - uint64(frameMbsOnlyFlag))
	case 2:
		cropUnitX = 2
		cropUnitY = 2 - uint64(frameMbsOnlyFlag)
	}

	subW := uint64(cropLeft+cropRight) * cropUnitX
	subH := uint64(cropTop+cropBottom) * cropUnitY
	if subW >= width || subH >= height {
		return 0, 0, false
	}
	width -= subW
	height -= subH
	if width == 0 || width > 0xFFFF || height == 0 || height > 0xFFFF {
		return 0, 0, false
	}
	return uint16(width), uint16(height), true
}

func findH264NALUnit(data []byte, targetType uint8) []byte {
	i := 0
	n := len(data)
	for i < n {
		start, hdrIdx := nextAnnexBStartCode(data, i)
		if start < 0 || hdrIdx >= n {
			return nil
		}
		nextStart, _ := nextAnnexBStartCode(data, hdrIdx)
		var nal []byte
		if nextStart < 0 {
			nal = data[hdrIdx:]
			i = n
		} else {
			nal = data[hdrIdx:nextStart]
			i = nextStart
		}
		if len(nal) > 0 && (nal[0]&0x1F) == targetType {
			return nal
		}
	}
	return nil
}

func nextAnnexBStartCode(data []byte, from int) (startIdx int, afterIdx int) {
	n := len(data)
	for i := from; i+2 < n; i++ {
		if data[i] == 0 && data[i+1] == 0 {
			if data[i+2] == 1 {
				return i, i + 3
			}
			if i+3 < n && data[i+2] == 0 && data[i+3] == 1 {
				return i, i + 4
			}
		}
	}
	return -1, -1
}

func unescapeH264RBSP(nalBody []byte) []byte {
	out := make([]byte, 0, len(nalBody))
	zeros := 0
	for _, b := range nalBody {
		if zeros == 2 && b == 0x03 {
			zeros = 0
			continue
		}
		out = append(out, b)
		if b == 0 {
			zeros++
		} else {
			zeros = 0
		}
	}
	return out
}

type bitReader struct {
	data   []byte
	bitPos int
}

func (r *bitReader) readBit() (uint32, bool) {
	byteIdx := r.bitPos >> 3
	if byteIdx >= len(r.data) {
		return 0, false
	}
	shift := 7 - (r.bitPos & 7)
	val := (r.data[byteIdx] >> shift) & 1
	r.bitPos++
	return uint32(val), true
}

func (r *bitReader) readBits(n int) (uint32, bool) {
	if n < 0 || n > 32 {
		return 0, false
	}
	var v uint32
	for i := 0; i < n; i++ {
		b, ok := r.readBit()
		if !ok {
			return 0, false
		}
		v = (v << 1) | b
	}
	return v, true
}

func (r *bitReader) readUE() (uint32, bool) {
	zeros := 0
	for {
		b, ok := r.readBit()
		if !ok {
			return 0, false
		}
		if b == 1 {
			break
		}
		zeros++
		if zeros > 31 {
			return 0, false
		}
	}
	if zeros == 0 {
		return 0, true
	}
	rest, ok := r.readBits(zeros)
	if !ok {
		return 0, false
	}
	return ((uint32(1) << zeros) - 1) + rest, true
}

func (r *bitReader) readSE() (int32, bool) {
	ue, ok := r.readUE()
	if !ok {
		return 0, false
	}
	val := int32((ue + 1) >> 1)
	if (ue & 1) == 0 {
		val = -val
	}
	return val, true
}

func (r *bitReader) skipScalingList(size int) bool {
	lastScale := int32(8)
	nextScale := int32(8)
	for j := 0; j < size; j++ {
		if nextScale != 0 {
			delta, ok := r.readSE()
			if !ok {
				return false
			}
			nextScale = (lastScale + delta + 256) % 256
		}
		if nextScale != 0 {
			lastScale = nextScale
		}
	}
	return true
}
