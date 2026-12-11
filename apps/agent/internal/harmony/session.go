package harmony

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image/jpeg"
	"math"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/EricChan-dev/aerotest/packages/protocol"
)

const (
	harmonyTapMaxDispPx    = 12.0
	harmonyLongPressMinDur = 450 * time.Millisecond
	harmonySwipeSpeedPxSec = 1200
	defaultHarmonyFPS      = 12
)

// SessionConfig configures a HarmonyOS NEXT streaming and remote control session over `hdc`.
type SessionConfig struct {
	SessionID       string
	Serial          string
	PhysicalWidth   uint16
	PhysicalHeight  uint16
	Quality         protocol.QualityConfig
	Client          *Client
	Pipe            protocol.StreamPipe
	OnExit          func(err error)
	CaptureInterval time.Duration
}

// Session implements agentcore.ActiveSession for HarmonyOS NEXT physical devices.
type Session struct {
	id              string
	serial          string
	physWidth       uint16
	physHeight      uint16
	client          *Client
	pipe            protocol.StreamPipe
	onExit          func(err error)
	captureInterval time.Duration
	capSlot         string

	ctx             context.Context
	cancel          context.CancelFunc
	stoppedByCaller atomic.Bool
	closeOnce       sync.Once
	wg              sync.WaitGroup

	pipeWriteMu   sync.Mutex
	mu            sync.RWMutex
	quality       protocol.QualityConfig
	lastMeta      protocol.ScreenMeta
	lastJPEGBytes []byte
	lastFocusX    int
	lastFocusY    int

	actionCh chan func(context.Context)
}

type harmonyTouchTracker struct {
	active bool
	downX  int
	downY  int
	downAt time.Time
}

// StartSession validates the target UDID, captures an initial screen frame to confirm readiness,
// and launches upstream JPEG capture and downstream `uitest uiInput` control loops.
func StartSession(ctx context.Context, cfg SessionConfig) (*Session, error) {
	if cfg.Client == nil {
		return nil, errors.New("harmony session: Client must not be nil")
	}
	if cfg.Pipe == nil {
		return nil, errors.New("harmony session: StreamPipe must not be nil")
	}
	if err := ValidateUDID(cfg.Serial); err != nil {
		return nil, err
	}

	physW := cfg.PhysicalWidth
	physH := cfg.PhysicalHeight
	if physW == 0 {
		physW = DefaultScreenWidth
	}
	if physH == 0 {
		physH = DefaultScreenHeight
	}

	slot := sanitizeFileToken(cfg.SessionID)
	if slot == "" {
		slot = sanitizeFileToken(cfg.Serial)
	}

	firstJPEG, err := cfg.Client.CaptureScreenJPEG(ctx, cfg.Serial, slot)
	if err != nil {
		return nil, fmt.Errorf("harmony initial screen capture failed for %s: %w", cfg.Serial, err)
	}

	sCtx, sCancel := context.WithCancel(context.Background())
	s := &Session{
		id:              strings.TrimSpace(cfg.SessionID),
		serial:          strings.TrimSpace(cfg.Serial),
		physWidth:       physW,
		physHeight:      physH,
		client:          cfg.Client,
		pipe:            cfg.Pipe,
		onExit:          cfg.OnExit,
		captureInterval: cfg.CaptureInterval,
		capSlot:         slot,
		ctx:             sCtx,
		cancel:          sCancel,
		quality:         cfg.Quality,
		lastFocusX:      100,
		lastFocusY:      100,
		actionCh:        make(chan func(context.Context), 64),
	}

	if err := s.emitJPEGFrame(firstJPEG); err != nil {
		sCancel()
		cleanCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_, _ = cfg.Client.runTimeout(cleanCtx, 2*time.Second, "-t", s.serial, "shell", fmt.Sprintf("rm -f /data/local/tmp/aerotest_cap_%s.jpeg", slot))
		cancel()
		return nil, err
	}

	s.wg.Add(3)
	go s.runActionWorker()
	go s.runCaptureLoop()
	go s.runControlLoop()

	return s, nil
}

func (s *Session) ID() string     { return s.id }
func (s *Session) Serial() string { return s.serial }

// UpdateQuality updates capture rate preferences dynamically.
func (s *Session) UpdateQuality(_ context.Context, q protocol.QualityConfig) error {
	s.mu.Lock()
	s.quality = q
	s.mu.Unlock()
	return nil
}

// RequestKeyframe immediately replays the most recent ScreenMeta + self-contained 0x07 JPEG frame.
func (s *Session) RequestKeyframe(ctx context.Context) error {
	s.mu.RLock()
	meta := s.lastMeta
	jpegBytes := s.lastJPEGBytes
	s.mu.RUnlock()

	if len(jpegBytes) == 0 {
		return nil
	}
	nowUs := uint64(time.Now().UnixMicro())
	if meta.CodedWidth > 0 && meta.CodedHeight > 0 {
		if err := s.sendFrame(ctx, protocol.EncodeScreenMetaFrame(nowUs, meta)); err != nil {
			return err
		}
	}
	return s.sendFrame(ctx, protocol.EncodeJPEGFrame(nowUs, jpegBytes))
}

// Stop terminates the capture and control workers cleanly and removes the device-side temp snapshot file.
func (s *Session) Stop() error {
	s.stoppedByCaller.Store(true)
	s.shutdown(nil)
	s.wg.Wait()

	cleanCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	_, _ = s.client.runTimeout(cleanCtx, 2*time.Second, "-t", s.serial, "shell", fmt.Sprintf("rm -f /data/local/tmp/aerotest_cap_%s.jpeg", s.capSlot))
	cancel()
	return nil
}

func (s *Session) shutdown(unexpectedErr error) {
	s.closeOnce.Do(func() {
		s.cancel()
		_ = s.pipe.Close()
		if !s.stoppedByCaller.Load() && unexpectedErr != nil && s.onExit != nil {
			go s.onExit(unexpectedErr)
		}
	})
}

func (s *Session) sendFrame(ctx context.Context, frame []byte) error {
	s.pipeWriteMu.Lock()
	defer s.pipeWriteMu.Unlock()
	return s.pipe.SendBinaryFrame(ctx, frame)
}

func (s *Session) emitJPEGFrame(jpegBytes []byte) error {
	if len(jpegBytes) < 4 {
		return nil
	}
	var decodedW, decodedH uint16
	if cfg, err := jpeg.DecodeConfig(bytes.NewReader(jpegBytes)); err == nil && cfg.Width > 0 && cfg.Height > 0 {
		decodedW = uint16(cfg.Width)
		decodedH = uint16(cfg.Height)
	}

	s.mu.Lock()
	codedW := decodedW
	codedH := decodedH
	if codedW == 0 {
		codedW = s.physWidth
	}
	if codedH == 0 {
		codedH = s.physHeight
	}
	// Update physical resolution dynamically if device snapshot started with fallback dimensions.
	physW := s.physWidth
	physH := s.physHeight
	if physW == 0 || physH == 0 {
		physW, physH = codedW, codedH
		s.physWidth, s.physHeight = physW, physH
	}
	rot := uint16(0)
	if (codedW > codedH) != (physW > physH) {
		rot = 90
	}
	meta := protocol.ScreenMeta{
		Rotation:       rot,
		CodedWidth:     codedW,
		CodedHeight:    codedH,
		PhysicalWidth:  physW,
		PhysicalHeight: physH,
	}
	metaChanged := s.lastMeta != meta
	s.lastMeta = meta
	s.lastJPEGBytes = bytes.Clone(jpegBytes)
	s.mu.Unlock()

	nowUs := uint64(time.Now().UnixMicro())
	if metaChanged {
		if err := s.sendFrame(s.ctx, protocol.EncodeScreenMetaFrame(nowUs, meta)); err != nil {
			return err
		}
	}
	return s.sendFrame(s.ctx, protocol.EncodeJPEGFrame(nowUs, jpegBytes))
}

func (s *Session) runCaptureLoop() {
	defer s.wg.Done()

	consecutiveFailures := 0
	for {
		if s.ctx.Err() != nil {
			return
		}
		interval := s.effectiveCaptureInterval()
		timer := time.NewTimer(interval)
		select {
		case <-s.ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}

		jpegBytes, err := s.client.CaptureScreenJPEG(s.ctx, s.serial, s.capSlot)
		if err != nil {
			if s.ctx.Err() != nil {
				return
			}
			consecutiveFailures++
			if consecutiveFailures >= 5 {
				s.shutdown(fmt.Errorf("harmony screen capture stream lost on %s: %w", s.serial, err))
				return
			}
			continue
		}
		consecutiveFailures = 0
		if emitErr := s.emitJPEGFrame(jpegBytes); emitErr != nil {
			if s.ctx.Err() == nil {
				s.shutdown(emitErr)
			}
			return
		}
	}
}

func (s *Session) effectiveCaptureInterval() time.Duration {
	if s.captureInterval > 0 {
		return s.captureInterval
	}
	s.mu.RLock()
	fps := int(s.quality.MaxFPS)
	s.mu.RUnlock()
	if fps <= 0 || fps > 15 {
		fps = defaultHarmonyFPS
	}
	return time.Second / time.Duration(fps)
}

func (s *Session) runActionWorker() {
	defer s.wg.Done()
	for {
		select {
		case <-s.ctx.Done():
			return
		case fn := <-s.actionCh:
			if fn != nil {
				aCtx, cancel := context.WithTimeout(s.ctx, DefaultCommandTimeout)
				fn(aCtx)
				cancel()
			}
		}
	}
}

func (s *Session) enqueueAction(fn func(context.Context)) {
	select {
	case <-s.ctx.Done():
	case s.actionCh <- fn:
	default:
	}
}

func (s *Session) scalePoint(x, y, screenW, screenH uint16) (int, int) {
	s.mu.RLock()
	targetW := int(s.lastMeta.CodedWidth)
	targetH := int(s.lastMeta.CodedHeight)
	if targetW <= 0 || targetH <= 0 {
		targetW = int(s.physWidth)
		targetH = int(s.physHeight)
	}
	s.mu.RUnlock()

	if screenW == 0 || screenH == 0 || targetW <= 0 || targetH <= 0 {
		return int(x), int(y)
	}
	px := int(math.Round(float64(x) * float64(targetW) / float64(screenW)))
	py := int(math.Round(float64(y) * float64(targetH) / float64(screenH)))
	if px < 0 {
		px = 0
	} else if px > targetW {
		px = targetW
	}
	if py < 0 {
		py = 0
	} else if py > targetH {
		py = targetH
	}
	return px, py
}

func (s *Session) runControlLoop() {
	defer s.wg.Done()

	var touch harmonyTouchTracker

	for {
		raw, err := s.pipe.RecvBinaryFrame(s.ctx)
		if err != nil {
			if s.ctx.Err() == nil && !s.stoppedByCaller.Load() {
				s.shutdown(err)
			}
			return
		}
		hdr, payload, decErr := protocol.DecodeFrame(raw)
		if decErr != nil {
			continue
		}

		switch hdr.Type {
		case protocol.FramePing:
			_ = s.sendFrame(s.ctx, protocol.EncodePongFrame(hdr.TimestampUs))

		case protocol.FrameSetQuality:
			if q, err := protocol.DecodeSetQuality(hdr, payload); err == nil {
				_ = s.UpdateQuality(s.ctx, q)
			}

		case protocol.FrameTouchEvent:
			if ev, err := protocol.DecodeTouchEvent(hdr, payload); err == nil {
				s.handleTouchEvent(&touch, ev)
			}

		case protocol.FrameScrollEvent:
			if ev, err := protocol.DecodeScrollEvent(hdr, payload); err == nil {
				s.handleScrollEvent(ev)
			}

		case protocol.FrameKeyEvent:
			if ev, err := protocol.DecodeKeyEvent(hdr, payload); err == nil {
				s.handleKeyEvent(ev)
			}

		case protocol.FrameTextInject:
			if text, err := protocol.DecodeTextInject(hdr, payload); err == nil && text != "" {
				s.handleTextInput(text)
			}

		case protocol.FrameSetClipboard:
			if paste, text, err := protocol.DecodeSetClipboard(hdr, payload); err == nil && paste && text != "" {
				s.handleTextInput(text)
			}

		case protocol.FrameDeviceCommand:
			if cmd, err := protocol.DecodeDeviceCommand(hdr, payload); err == nil {
				s.handleDeviceCommand(cmd)
			}
		}
	}
}

func (s *Session) handleTouchEvent(tr *harmonyTouchTracker, ev protocol.TouchEvent) {
	px, py := s.scalePoint(ev.X, ev.Y, ev.ScreenWidth, ev.ScreenHeight)

	switch ev.Action {
	case protocol.TouchActionDown:
		tr.active = true
		tr.downX = px
		tr.downY = py
		tr.downAt = time.Now()

	case protocol.TouchActionCancel:
		tr.active = false

	case protocol.TouchActionUp:
		startX, startY := px, py
		dur := time.Duration(0)
		if tr.active {
			startX = tr.downX
			startY = tr.downY
			dur = time.Since(tr.downAt)
			tr.active = false
		}

		dist := math.Hypot(float64(px-startX), float64(py-startY))
		if dist <= harmonyTapMaxDispPx {
			s.mu.Lock()
			s.lastFocusX = px
			s.lastFocusY = py
			s.mu.Unlock()

			if dur >= harmonyLongPressMinDur {
				cmd := fmt.Sprintf("uitest uiInput longClick %d %d", startX, startY)
				s.enqueueAction(func(aCtx context.Context) {
					_, _ = s.client.runTimeout(aCtx, DefaultCommandTimeout, "-t", s.serial, "shell", cmd)
				})
			} else {
				cmd := fmt.Sprintf("uitest uiInput click %d %d", px, py)
				s.enqueueAction(func(aCtx context.Context) {
					_, _ = s.client.runTimeout(aCtx, DefaultCommandTimeout, "-t", s.serial, "shell", cmd)
				})
			}
			return
		}

		cmd := fmt.Sprintf("uitest uiInput swipe %d %d %d %d %d", startX, startY, px, py, harmonySwipeSpeedPxSec)
		s.enqueueAction(func(aCtx context.Context) {
			_, _ = s.client.runTimeout(aCtx, DefaultCommandTimeout, "-t", s.serial, "shell", cmd)
		})
	}
}

func (s *Session) handleScrollEvent(ev protocol.ScrollEvent) {
	px, py := s.scalePoint(ev.X, ev.Y, ev.ScreenWidth, ev.ScreenHeight)
	dx := int(ev.HScroll) * 8
	dy := int(ev.VScroll) * 8
	if dx == 0 && dy == 0 {
		return
	}
	if dx > 480 {
		dx = 480
	} else if dx < -480 {
		dx = -480
	}
	if dy > 640 {
		dy = 640
	} else if dy < -640 {
		dy = -640
	}

	s.mu.RLock()
	maxW := int(s.lastMeta.CodedWidth)
	maxH := int(s.lastMeta.CodedHeight)
	if maxW <= 0 || maxH <= 0 {
		maxW = int(s.physWidth)
		maxH = int(s.physHeight)
	}
	s.mu.RUnlock()

	toX := clampInt(px+dx, 10, max(10, maxW-10))
	toY := clampInt(py+dy, 10, max(10, maxH-10))
	if toX == px && toY == py {
		return
	}

	cmd := fmt.Sprintf("uitest uiInput swipe %d %d %d %d %d", px, py, toX, toY, harmonySwipeSpeedPxSec)
	s.enqueueAction(func(aCtx context.Context) {
		_, _ = s.client.runTimeout(aCtx, DefaultCommandTimeout, "-t", s.serial, "shell", cmd)
	})
}

func (s *Session) handleKeyEvent(ev protocol.KeyEvent) {
	if ev.Action == protocol.KeyActionUp {
		return
	}
	mapped := MapAndroidKeyToHarmony(int(ev.KeyCode))
	cmd := "uitest uiInput keyEvent " + mapped
	s.enqueueAction(func(aCtx context.Context) {
		_, _ = s.client.runTimeout(aCtx, DefaultCommandTimeout, "-t", s.serial, "shell", cmd)
	})
}

func (s *Session) handleTextInput(text string) {
	s.mu.RLock()
	fx := s.lastFocusX
	fy := s.lastFocusY
	s.mu.RUnlock()

	cmd := BuildSafeInputTextCmd(fx, fy, text)
	if cmd == "" {
		return
	}
	s.enqueueAction(func(aCtx context.Context) {
		_, _ = s.client.runTimeout(aCtx, DefaultCommandTimeout, "-t", s.serial, "shell", cmd)
	})
}

func (s *Session) handleDeviceCommand(cmd protocol.DeviceCommandType) {
	var key string
	switch cmd {
	case protocol.DeviceCmdScreenPowerOff, protocol.DeviceCmdScreenPowerOn:
		key = "Power"
	case protocol.DeviceCmdVolumeUp:
		key = "16"
	case protocol.DeviceCmdVolumeDown:
		key = "17"
	case protocol.DeviceCmdVolumeMute:
		key = "22"
	default:
		return
	}
	shellCmd := "uitest uiInput keyEvent " + key
	s.enqueueAction(func(aCtx context.Context) {
		_, _ = s.client.runTimeout(aCtx, DefaultCommandTimeout, "-t", s.serial, "shell", shellCmd)
	})
}

// MapAndroidKeyToHarmony translates standard Android keycodes into HarmonyOS `uitest uiInput keyEvent` arguments.
func MapAndroidKeyToHarmony(androidKeyCode int) string {
	switch androidKeyCode {
	case 3:
		return "Home"
	case 4:
		return "Back"
	case 26, 224:
		return "Power"
	case 24:
		return "16" // KEYCODE_VOLUME_UP
	case 25:
		return "17" // KEYCODE_VOLUME_DOWN
	case 164:
		return "22" // KEYCODE_VOLUME_MUTE
	case 66:
		return "2054" // KEYCODE_ENTER
	case 67:
		return "2055" // KEYCODE_DEL
	default:
		if androidKeyCode < 0 {
			androidKeyCode = 0
		}
		return strconv.Itoa(androidKeyCode)
	}
}

// BuildSafeInputTextCmd builds a shell-injection-safe `uitest uiInput inputText <x> <y> '<escaped>'` command.
func BuildSafeInputTextCmd(x, y int, text string) string {
	clean := strings.Map(func(r rune) rune {
		if r == 0 || r == '\r' || r == '\n' {
			return -1
		}
		return r
	}, strings.ToValidUTF8(text, ""))
	if clean == "" {
		return ""
	}
	if x <= 0 {
		x = 100
	}
	if y <= 0 {
		y = 100
	}
	return fmt.Sprintf("uitest uiInput inputText %d %d %s", x, y, shellSingleQuote(clean))
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
