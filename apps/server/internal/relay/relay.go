package relay

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/EricChan-dev/aerotest/apps/agent/pkg/agentcore"
	"github.com/EricChan-dev/aerotest/apps/server/internal/hub"
	"github.com/EricChan-dev/aerotest/packages/protocol"
	"github.com/coder/websocket"
)

const (
	// MaxGOPFrames caps the cached GOP ring starting from the latest 0x02 VIDEO_KEYFRAME.
	MaxGOPFrames = 60
	// MaxGOPBytes caps total cached GOP byte size at 2 MiB.
	MaxGOPBytes = 2 << 20
	// DefaultViewerQueueSize is the per-viewer buffered outbound frame queue depth (>= 2 + MaxGOPFrames).
	DefaultViewerQueueSize = 128
)

var (
	ErrSessionClosed   = errors.New("relay: session closed")
	ErrSessionNotFound = errors.New("relay: session not found")
	ErrPipeClosed      = errors.New("relay: memory stream pipe closed")
)

// SessionOptions customizes RelaySession behavior.
type SessionOptions struct {
	ViewerQueueSize int
	OnActivity      func(sessionID string)
	OnViewerChange  func(sessionID string, activeViewers int)
}

type viewerSlot struct {
	id       uint64
	maxDepth int
	wakeCh   chan struct{}
	closedCh chan struct{}

	mu              sync.Mutex
	queue           [][]byte
	droppingPFrames bool
	droppingAudio   bool
	staleQueue      bool
	closeOnce       sync.Once
}

func newViewerSlot(maxDepth int) *viewerSlot {
	return &viewerSlot{
		maxDepth: maxDepth,
		wakeCh:   make(chan struct{}, 1),
		closedCh: make(chan struct{}),
		queue:    make([][]byte, 0, maxDepth),
	}
}

func (v *viewerSlot) close() {
	v.closeOnce.Do(func() {
		close(v.closedCh)
	})
}

func (v *viewerSlot) signalWakeLocked() {
	select {
	case v.wakeCh <- struct{}{}:
	default:
	}
}

func (v *viewerSlot) pop() ([]byte, bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if len(v.queue) == 0 {
		v.droppingAudio = false
		return nil, false
	}
	frame := v.queue[0]
	v.queue[0] = nil
	v.queue = v.queue[1:]
	if len(v.queue) == 0 {
		v.queue = v.queue[:0]
		v.droppingAudio = false
	}
	return frame, true
}

// drainStaleVideoFramesLocked filters out queued 0x02/0x03/0x07 video frames and 0x09 audio packets
// in-place under v.mu while strictly preserving the FIFO order of pending critical metadata/control frames
// (0x04 SCREEN_META, 0x01 VIDEO_CONFIG, 0x08 AUDIO_CONFIG, 0x05 CLIPBOARD_EVENT, 0x06 PONG).
func (v *viewerSlot) drainStaleVideoFramesLocked() {
	keepIdx := 0
	removedVideo := false
	removedAudio := false
	for _, item := range v.queue {
		hdr, _, err := protocol.DecodeFrame(item)
		if err != nil {
			continue
		}
		if hdr.Type == protocol.FrameVideoPFrame || hdr.Type == protocol.FrameVideoKeyframe || hdr.Type == protocol.FrameVideoJPEG {
			removedVideo = true
			continue
		}
		if hdr.Type == protocol.FrameAudioPacket {
			removedAudio = true
			continue
		}
		v.queue[keepIdx] = item
		keepIdx++
	}
	clear(v.queue[keepIdx:])
	v.queue = v.queue[:keepIdx]
	if removedVideo {
		v.droppingPFrames = true
	}
	if removedVideo || removedAudio {
		v.droppingAudio = true
	}
}

func (v *viewerSlot) enqueue(frameType protocol.FrameType, frame []byte) {
	v.mu.Lock()
	defer v.mu.Unlock()

	switch frameType {
	case protocol.FrameVideoPFrame:
		if v.droppingPFrames {
			return
		}
		if len(v.queue) < v.maxDepth {
			v.queue = append(v.queue, frame)
			v.signalWakeLocked()
		} else {
			// Slow consumer queue full: skip P-frames and real-time audio until queue catches up or a fresh keyframe arrives.
			v.droppingPFrames = true
			v.droppingAudio = true
			v.staleQueue = true
		}

	case protocol.FrameAudioPacket:
		if v.droppingAudio {
			return
		}
		if len(v.queue) >= v.maxDepth {
			v.droppingAudio = true
			v.staleQueue = true
			return
		}
		v.queue = append(v.queue, frame)
		v.signalWakeLocked()

	case protocol.FrameVideoKeyframe, protocol.FrameVideoJPEG:
		if v.staleQueue || len(v.queue) >= v.maxDepth {
			v.drainStaleVideoFramesLocked()
			v.staleQueue = false
		}
		if len(v.queue) < v.maxDepth {
			v.queue = append(v.queue, frame)
			v.droppingPFrames = false
			v.droppingAudio = false
			v.signalWakeLocked()
		} else {
			v.droppingPFrames = true
			v.droppingAudio = true
			v.staleQueue = true
		}

	case protocol.FrameScreenMeta, protocol.FrameVideoConfig, protocol.FrameAudioConfig:
		if len(v.queue) >= v.maxDepth {
			v.drainStaleVideoFramesLocked()
			v.staleQueue = false
		}
		if len(v.queue) < v.maxDepth {
			v.queue = append(v.queue, frame)
			v.signalWakeLocked()
		}

	default:
		// ClipboardEvent (0x05) / Pong (0x06)
		if len(v.queue) >= v.maxDepth {
			v.drainStaleVideoFramesLocked()
			v.staleQueue = false
		}
		if len(v.queue) < v.maxDepth {
			v.queue = append(v.queue, frame)
			v.signalWakeLocked()
		}
	}
}

// RelaySession caches the latest 0x04 SCREEN_META, 0x01 VIDEO_CONFIG (SPS/PPS), 0x08 AUDIO_CONFIG, and current H.264 GOP
// (starting at the latest 0x02 VIDEO_KEYFRAME up to 60 frames / 2 MiB) for instant viewer first-frame replay,
// fans out live frames with slow-consumer keyframe jumping, and forwards downstream 0x10..0x17 control frames.
type RelaySession struct {
	sessionID       string
	viewerQueueSize int
	onActivity      func(sessionID string)
	onViewerChange  func(sessionID string, activeViewers int)

	ctx       context.Context
	cancel    context.CancelFunc
	closeOnce sync.Once
	wg        sync.WaitGroup

	mu              sync.Mutex
	closed          bool
	agentPipe       protocol.StreamPipe
	agentPumpCancel context.CancelFunc
	agentReadyCh    chan struct{}

	lastScreenMeta  []byte
	lastVideoConfig []byte
	lastAudioConfig []byte
	lastJPEGFrame   []byte
	gopCache        [][]byte
	gopBytes        int
	gopComplete     bool

	nextViewerID uint64
	viewers      map[uint64]*viewerSlot
}

// NewRelaySession creates a new RelaySession for sessionID.
func NewRelaySession(sessionID string, opts SessionOptions) *RelaySession {
	qSize := opts.ViewerQueueSize
	if qSize <= 0 {
		qSize = DefaultViewerQueueSize
	}
	if qSize < 4 {
		qSize = 4
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &RelaySession{
		sessionID:       strings.TrimSpace(sessionID),
		viewerQueueSize: qSize,
		onActivity:      opts.OnActivity,
		onViewerChange:  opts.OnViewerChange,
		ctx:             ctx,
		cancel:          cancel,
		agentReadyCh:    make(chan struct{}),
		viewers:         make(map[uint64]*viewerSlot),
	}
}

// SessionID returns the session identifier.
func (s *RelaySession) SessionID() string {
	return s.sessionID
}

// CachedGOPFrameCount returns the number of video frames currently held in gopCache.
func (s *RelaySession) CachedGOPFrameCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.gopCache)
}

// ViewerCount returns the number of currently attached frontend viewers.
func (s *RelaySession) ViewerCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.viewers)
}

// LatestJPEGFrame returns a defensive copy of the latest raw JPEG image bytes cached on this RelaySession
// (stripping the 12-byte 0x07 FrameVideoJPEG binary frame header if present), or nil when unavailable.
func (s *RelaySession) LatestJPEGFrame() []byte {
	s.mu.Lock()
	raw := s.lastJPEGFrame
	s.mu.Unlock()
	if len(raw) == 0 {
		return nil
	}
	if hdr, payload, err := protocol.DecodeFrame(raw); err == nil && hdr.Type == protocol.FrameVideoJPEG && len(payload) > 0 {
		return bytes.Clone(payload)
	}
	if len(raw) >= 2 && raw[0] == 0xff && raw[1] == 0xd8 {
		return bytes.Clone(raw)
	}
	return nil
}

// AttachAgentPipe binds an upstream Agent StreamPipe and starts pumping upstream binary frames asynchronously.
func (s *RelaySession) AttachAgentPipe(pipe protocol.StreamPipe) {
	if pipe == nil {
		return
	}
	pumpCtx, pumpCancel := context.WithCancel(s.ctx)

	var prevPipe protocol.StreamPipe
	var prevCancel context.CancelFunc

	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		pumpCancel()
		_ = pipe.Close()
		return
	}
	prevPipe = s.agentPipe
	prevCancel = s.agentPumpCancel
	s.agentPipe = pipe
	s.agentPumpCancel = pumpCancel
	select {
	case <-s.agentReadyCh:
	default:
		close(s.agentReadyCh)
	}
	s.mu.Unlock()

	if prevCancel != nil {
		prevCancel()
	}
	if prevPipe != nil && prevPipe != pipe {
		_ = prevPipe.Close()
	}

	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		s.runAgentReadLoop(pumpCtx, pipe)
	}()
}

// ServeAgentPipe attaches pipe and blocks until ctx is canceled, the pipe closes, or the RelaySession closes.
func (s *RelaySession) ServeAgentPipe(ctx context.Context, pipe protocol.StreamPipe) error {
	if pipe == nil {
		return errors.New("relay: agent StreamPipe must not be nil")
	}
	pumpCtx, pumpCancel := context.WithCancel(ctx)
	defer pumpCancel()

	stopOnSessionClose := context.AfterFunc(s.ctx, func() {
		pumpCancel()
		_ = pipe.Close()
	})
	defer stopOnSessionClose()

	var prevPipe protocol.StreamPipe
	var prevCancel context.CancelFunc

	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		_ = pipe.Close()
		return ErrSessionClosed
	}
	prevPipe = s.agentPipe
	prevCancel = s.agentPumpCancel
	s.agentPipe = pipe
	s.agentPumpCancel = pumpCancel
	select {
	case <-s.agentReadyCh:
	default:
		close(s.agentReadyCh)
	}
	s.mu.Unlock()

	if prevCancel != nil {
		prevCancel()
	}
	if prevPipe != nil && prevPipe != pipe {
		_ = prevPipe.Close()
	}

	s.runAgentReadLoop(pumpCtx, pipe)
	return nil
}

func (s *RelaySession) runAgentReadLoop(ctx context.Context, pipe protocol.StreamPipe) {
	defer func() {
		s.mu.Lock()
		if s.agentPipe == pipe {
			s.agentPipe = nil
			s.agentPumpCancel = nil
		}
		s.mu.Unlock()
	}()
	for {
		raw, err := pipe.RecvBinaryFrame(ctx)
		if err != nil {
			return
		}
		s.IngestUpstreamFrame(raw)
	}
}

// IngestUpstreamFrame copies raw into an immutable slice, updates ScreenMeta / SPS+PPS / AudioConfig / GOP / JPEG caches,
// and fans the frame out to all attached viewers with slow-consumer keyframe jumping.
func (s *RelaySession) IngestUpstreamFrame(raw []byte) {
	hdr, _, err := protocol.DecodeFrame(raw)
	if err != nil {
		return
	}
	if hdr.Type < protocol.FrameVideoConfig || hdr.Type > protocol.FrameAudioPacket {
		return
	}

	// Defensive copy once on ingestion so callers reusing buffers can never corrupt cached or queued frames.
	frame := bytes.Clone(raw)

	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}

	switch hdr.Type {
	case protocol.FrameScreenMeta:
		s.lastScreenMeta = frame

	case protocol.FrameVideoConfig:
		s.lastVideoConfig = frame
		s.lastJPEGFrame = nil
		// Reset prior GOP slices when codec parameters change; a fresh keyframe immediately follows.
		clear(s.gopCache)
		s.gopCache = s.gopCache[:0]
		s.gopBytes = 0
		s.gopComplete = false

	case protocol.FrameAudioConfig:
		s.lastAudioConfig = frame

	case protocol.FrameVideoKeyframe:
		s.lastJPEGFrame = nil
		clear(s.gopCache)
		s.gopCache = s.gopCache[:0]
		s.gopBytes = 0
		if len(frame) <= MaxGOPBytes {
			s.gopCache = append(s.gopCache, frame)
			s.gopBytes = len(frame)
			s.gopComplete = true
		} else {
			s.gopComplete = false
		}

	case protocol.FrameVideoPFrame:
		if s.gopComplete && len(s.gopCache) > 0 && len(s.gopCache) < MaxGOPFrames && s.gopBytes+len(frame) <= MaxGOPBytes {
			s.gopCache = append(s.gopCache, frame)
			s.gopBytes += len(frame)
		} else {
			s.gopComplete = false
		}

	case protocol.FrameVideoJPEG:
		s.lastJPEGFrame = frame
	}

	for _, viewer := range s.viewers {
		viewer.enqueue(hdr.Type, frame)
	}
	s.mu.Unlock()
}

// AttachViewer attaches a Web viewer StreamPipe, immediately replays lastScreenMeta -> lastVideoConfig -> lastAudioConfig -> gopCache
// in strict order before live frames, and forwards downstream 0x10..0x17 control frames to the Agent StreamPipe.
func (s *RelaySession) AttachViewer(ctx context.Context, viewerPipe protocol.StreamPipe) error {
	if viewerPipe == nil {
		return errors.New("relay: viewer StreamPipe must not be nil")
	}

	vSlot := newViewerSlot(s.viewerQueueSize)

	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		_ = viewerPipe.Close()
		return ErrSessionClosed
	}

	// Atomically enqueue cached ScreenMeta -> VideoConfig -> AudioConfig -> GOP frames under s.mu before registering
	// in s.viewers so zero frames are duplicated, reordered, or missed between cache replay and live stream.
	vSlot.mu.Lock()
	if s.lastScreenMeta != nil && len(vSlot.queue) < vSlot.maxDepth {
		vSlot.queue = append(vSlot.queue, s.lastScreenMeta)
	}
	if s.lastVideoConfig != nil && len(vSlot.queue) < vSlot.maxDepth {
		vSlot.queue = append(vSlot.queue, s.lastVideoConfig)
	}
	if s.lastAudioConfig != nil && len(vSlot.queue) < vSlot.maxDepth {
		vSlot.queue = append(vSlot.queue, s.lastAudioConfig)
	}
	for _, gopFrame := range s.gopCache {
		if len(vSlot.queue) < vSlot.maxDepth {
			vSlot.queue = append(vSlot.queue, gopFrame)
		} else {
			vSlot.droppingPFrames = true
			vSlot.droppingAudio = true
			vSlot.staleQueue = true
			break
		}
	}
	if s.lastJPEGFrame != nil && len(vSlot.queue) < vSlot.maxDepth {
		vSlot.queue = append(vSlot.queue, s.lastJPEGFrame)
	}
	if !s.gopComplete && s.lastJPEGFrame == nil {
		// GOP cache is either not yet populated or was truncated at MaxGOPFrames / MaxGOPBytes:
		// display the clean replayed prefix immediately and skip discontinuous mid-GOP P-frames until the next IDR keyframe.
		vSlot.droppingPFrames = true
	}
	if len(vSlot.queue) > 0 {
		vSlot.signalWakeLocked()
	}
	vSlot.mu.Unlock()

	s.nextViewerID++
	vSlot.id = s.nextViewerID
	s.viewers[vSlot.id] = vSlot
	activeAfterAttach := len(s.viewers)
	s.mu.Unlock()

	s.notifyActivity()
	s.notifyViewerChange(activeAfterAttach)

	defer func() {
		vSlot.close()
		s.mu.Lock()
		delete(s.viewers, vSlot.id)
		remaining := len(s.viewers)
		s.mu.Unlock()
		s.notifyViewerChange(remaining)
		_ = viewerPipe.Close()
	}()

	vCtx, vCancel := context.WithCancel(ctx)
	defer vCancel()

	stopOnSessionClose := context.AfterFunc(s.ctx, func() {
		vCancel()
		_ = viewerPipe.Close()
	})
	defer stopOnSessionClose()

	errCh := make(chan error, 2)

	// Upstream writer goroutine (Relay -> Web Viewer)
	var loopWG sync.WaitGroup
	loopWG.Add(1)
	go func() {
		defer loopWG.Done()
		for {
			for {
				select {
				case <-vCtx.Done():
					errCh <- vCtx.Err()
					return
				case <-vSlot.closedCh:
					errCh <- nil
					return
				default:
				}
				frame, ok := vSlot.pop()
				if !ok {
					break
				}
				if err := viewerPipe.SendBinaryFrame(vCtx, frame); err != nil {
					errCh <- err
					return
				}
			}

			select {
			case <-vCtx.Done():
				errCh <- vCtx.Err()
				return
			case <-vSlot.closedCh:
				errCh <- nil
				return
			case <-vSlot.wakeCh:
			}
		}
	}()

	// Downstream reader goroutine (Web Viewer -> Agent StreamPipe)
	loopWG.Add(1)
	go func() {
		defer loopWG.Done()
		for {
			raw, err := viewerPipe.RecvBinaryFrame(vCtx)
			if err != nil {
				errCh <- err
				return
			}
			hdr, _, decErr := protocol.DecodeFrame(raw)
			if decErr != nil {
				continue
			}
			// Enforce strict downstream control frame range (0x10..0x17)
			if hdr.Type < protocol.FrameTouchEvent || hdr.Type > protocol.FrameDeviceCommand {
				continue
			}

			s.notifyActivity()

			agentPipe, waitErr := s.waitForAgentPipe(vCtx)
			if waitErr != nil {
				errCh <- waitErr
				return
			}
			if sendErr := agentPipe.SendBinaryFrame(vCtx, bytes.Clone(raw)); sendErr != nil {
				errCh <- sendErr
				return
			}
		}
	}()

	firstErr := <-errCh
	vCancel()
	vSlot.close()
	_ = viewerPipe.Close()
	loopWG.Wait()

	if errors.Is(firstErr, context.Canceled) || errors.Is(firstErr, io.EOF) {
		return nil
	}
	return firstErr
}

func (s *RelaySession) waitForAgentPipe(ctx context.Context) (protocol.StreamPipe, error) {
	s.mu.Lock()
	pipe := s.agentPipe
	readyCh := s.agentReadyCh
	closed := s.closed
	s.mu.Unlock()

	if closed {
		return nil, ErrSessionClosed
	}
	if pipe != nil {
		return pipe, nil
	}

	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-s.ctx.Done():
		return nil, ErrSessionClosed
	case <-readyCh:
		s.mu.Lock()
		p := s.agentPipe
		s.mu.Unlock()
		if p == nil {
			return nil, ErrSessionClosed
		}
		return p, nil
	}
}

func (s *RelaySession) notifyActivity() {
	if s.onActivity != nil {
		s.onActivity(s.sessionID)
	}
}

func (s *RelaySession) notifyViewerChange(count int) {
	if s.onViewerChange != nil {
		s.onViewerChange(s.sessionID, count)
	}
}

// Close tears down the RelaySession, closes any attached Agent pipe and Viewer pipes, and clears cached buffers.
func (s *RelaySession) Close() error {
	s.closeOnce.Do(func() {
		s.mu.Lock()
		s.closed = true
		agentPipe := s.agentPipe
		s.agentPipe = nil
		pumpCancel := s.agentPumpCancel
		s.agentPumpCancel = nil
		viewers := make([]*viewerSlot, 0, len(s.viewers))
		for id, v := range s.viewers {
			viewers = append(viewers, v)
			delete(s.viewers, id)
		}
		s.lastScreenMeta = nil
		s.lastVideoConfig = nil
		s.lastAudioConfig = nil
		s.lastJPEGFrame = nil
		clear(s.gopCache)
		s.gopCache = nil
		s.gopBytes = 0
		s.gopComplete = false
		s.mu.Unlock()

		s.cancel()
		if pumpCancel != nil {
			pumpCancel()
		}
		for _, v := range viewers {
			v.close()
		}
		if agentPipe != nil {
			_ = agentPipe.Close()
		}
		s.wg.Wait()
	})
	return nil
}

// ManagerConfig configures RelayManager.
type ManagerConfig struct {
	ViewerQueueSize int
	OnActivity      func(sessionID string)
	OnViewerChange  func(sessionID string, activeViewers int)
}

// Manager manages active RelaySessions and RawStreamSessions and implements protocol.StreamTransport.
type Manager struct {
	cfg ManagerConfig

	mu         sync.RWMutex
	closed     bool
	sessions   map[string]*RelaySession
	rawStreams map[string]*RawStreamSession
}

var _ protocol.StreamTransport = (*Manager)(nil)

// NewManager creates a new RelaySession Manager.
func NewManager(cfg ManagerConfig) *Manager {
	return &Manager{
		cfg:        cfg,
		sessions:   make(map[string]*RelaySession),
		rawStreams: make(map[string]*RawStreamSession),
	}
}

// Name returns the StreamTransport identifier ("binary-ws-relay").
func (m *Manager) Name() string {
	return "binary-ws-relay"
}

// GetOrCreateSession returns the RelaySession for sessionID, creating one if not already present.
func (m *Manager) GetOrCreateSession(sessionID string) *RelaySession {
	sessionID = strings.TrimSpace(sessionID)
	m.mu.Lock()
	defer m.mu.Unlock()

	if existing, ok := m.sessions[sessionID]; ok {
		return existing
	}
	sess := NewRelaySession(sessionID, SessionOptions{
		ViewerQueueSize: m.cfg.ViewerQueueSize,
		OnActivity:      m.cfg.OnActivity,
		OnViewerChange:  m.cfg.OnViewerChange,
	})
	if m.closed {
		_ = sess.Close()
		return sess
	}
	m.sessions[sessionID] = sess
	return sess
}

// GetSession looks up an active RelaySession by sessionID.
func (m *Manager) GetSession(sessionID string) (*RelaySession, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	sess, ok := m.sessions[strings.TrimSpace(sessionID)]
	return sess, ok
}

// AttachViewer implements protocol.StreamTransport, attaching viewerPipe to an existing RelaySession.
func (m *Manager) AttachViewer(ctx context.Context, sessionID string, viewerPipe protocol.StreamPipe) error {
	sess, ok := m.GetSession(sessionID)
	if !ok {
		if viewerPipe != nil {
			_ = viewerPipe.Close()
		}
		return ErrSessionNotFound
	}
	return sess.AttachViewer(ctx, viewerPipe)
}

// ServeAgentStream attaches a distributed Agent's per-session StreamPipe to an existing RelaySession (or RawStreamSession) and blocks until closed.
func (m *Manager) ServeAgentStream(ctx context.Context, sessionID string, agentPipe protocol.StreamPipe) error {
	if IsRawStreamID(sessionID) {
		return m.ServeRawAgentStream(ctx, sessionID, agentPipe)
	}
	sess, ok := m.GetSession(sessionID)
	if !ok {
		if agentPipe != nil {
			_ = agentPipe.Close()
		}
		return ErrSessionNotFound
	}
	return sess.ServeAgentPipe(ctx, agentPipe)
}

// GetOrCreateRawStream returns the RawStreamSession for streamID, creating one if not already present.
func (m *Manager) GetOrCreateRawStream(streamID string) *RawStreamSession {
	return m.GetOrCreateRawStreamWithOptions(streamID, RawStreamOptions{})
}

// GetOrCreateRawStreamWithActivity returns or creates a RawStreamSession with an optional activity callback.
func (m *Manager) GetOrCreateRawStreamWithActivity(streamID string, onActivity func()) *RawStreamSession {
	return m.GetOrCreateRawStreamWithOptions(streamID, RawStreamOptions{OnActivity: onActivity})
}

// GetOrCreateRawStreamWithOptions returns or creates a RawStreamSession with immutable ownership and activity metadata.
func (m *Manager) GetOrCreateRawStreamWithOptions(streamID string, opts RawStreamOptions) *RawStreamSession {
	streamID = strings.TrimSpace(streamID)
	m.mu.Lock()
	defer m.mu.Unlock()

	if existing, ok := m.rawStreams[streamID]; ok {
		return existing
	}
	rawSess := NewRawStreamSessionWithOptions(streamID, opts)
	if m.closed {
		_ = rawSess.Close()
		return rawSess
	}
	m.rawStreams[streamID] = rawSess
	return rawSess
}

// EvictDeviceRawStreams removes and closes all active RawStreamSessions on serial whose ownerUserID
// differs from keepOwnerUserID. Passing keepOwnerUserID == "" closes all raw streams on serial.
func (m *Manager) EvictDeviceRawStreams(serial string, keepOwnerUserID string) int {
	serial = strings.TrimSpace(serial)
	keepOwnerUserID = strings.TrimSpace(keepOwnerUserID)
	if serial == "" {
		return 0
	}

	var evicted []*RawStreamSession
	m.mu.Lock()
	for id, rs := range m.rawStreams {
		if rs.serial != serial {
			continue
		}
		if keepOwnerUserID != "" && rs.ownerUserID == keepOwnerUserID {
			continue
		}
		evicted = append(evicted, rs)
		delete(m.rawStreams, id)
	}
	m.mu.Unlock()

	for _, rs := range evicted {
		_ = rs.Close()
	}
	return len(evicted)
}

// GetRawStream looks up an active RawStreamSession by streamID.
func (m *Manager) GetRawStream(streamID string) (*RawStreamSession, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	s, ok := m.rawStreams[strings.TrimSpace(streamID)]
	return s, ok
}

// ServeRawAgentStream binds a distributed Agent's StreamPipe to an active RawStreamSession and blocks until closed.
func (m *Manager) ServeRawAgentStream(ctx context.Context, streamID string, agentPipe protocol.StreamPipe) error {
	rawSess, ok := m.GetRawStream(streamID)
	if !ok {
		if agentPipe != nil {
			_ = agentPipe.Close()
		}
		return ErrSessionNotFound
	}
	return rawSess.ServeAgentPipe(ctx, agentPipe)
}

// CloseRawStream removes and closes the RawStreamSession for streamID.
func (m *Manager) CloseRawStream(streamID string) {
	streamID = strings.TrimSpace(streamID)
	m.mu.Lock()
	rawSess, ok := m.rawStreams[streamID]
	if ok {
		delete(m.rawStreams, streamID)
	}
	m.mu.Unlock()

	if ok && rawSess != nil {
		_ = rawSess.Close()
	}
}

// CloseSession removes and closes the RelaySession (or RawStreamSession) for sessionID.
func (m *Manager) CloseSession(sessionID string) {
	if IsRawStreamID(sessionID) {
		m.CloseRawStream(sessionID)
		return
	}
	sessionID = strings.TrimSpace(sessionID)
	m.mu.Lock()
	sess, ok := m.sessions[sessionID]
	if ok {
		delete(m.sessions, sessionID)
	}
	m.mu.Unlock()

	if ok && sess != nil {
		_ = sess.Close()
	}
}

// Close shuts down all active RelaySessions and RawStreamSessions.
func (m *Manager) Close() error {
	m.mu.Lock()
	m.closed = true
	all := make([]*RelaySession, 0, len(m.sessions))
	for id, s := range m.sessions {
		all = append(all, s)
		delete(m.sessions, id)
	}
	allRaw := make([]*RawStreamSession, 0, len(m.rawStreams))
	for id, rs := range m.rawStreams {
		allRaw = append(allRaw, rs)
		delete(m.rawStreams, id)
	}
	m.mu.Unlock()

	for _, s := range all {
		_ = s.Close()
	}
	for _, rs := range allRaw {
		_ = rs.Close()
	}
	return nil
}

// --- Zero-Copy In-Process Memory StreamPipe Pair ---

type memoryPipeShared struct {
	closedCh  chan struct{}
	closeOnce sync.Once
}

func (s *memoryPipeShared) close() {
	s.closeOnce.Do(func() {
		close(s.closedCh)
	})
}

type memoryPipeEnd struct {
	sessionID string
	tx        chan []byte
	rx        <-chan []byte
	shared    *memoryPipeShared
}

var _ protocol.StreamPipe = (*memoryPipeEnd)(nil)

// NewMemoryStreamPipePair creates two connected in-memory protocol.StreamPipe endpoints
// with zero socket/serialization overhead.
func NewMemoryStreamPipePair(sessionID string, bufferSize int) (protocol.StreamPipe, protocol.StreamPipe) {
	if bufferSize <= 0 {
		bufferSize = DefaultViewerQueueSize
	}
	aToB := make(chan []byte, bufferSize)
	bToA := make(chan []byte, bufferSize)
	shared := &memoryPipeShared{
		closedCh: make(chan struct{}),
	}
	endA := &memoryPipeEnd{
		sessionID: sessionID,
		tx:        aToB,
		rx:        bToA,
		shared:    shared,
	}
	endB := &memoryPipeEnd{
		sessionID: sessionID,
		tx:        bToA,
		rx:        aToB,
		shared:    shared,
	}
	return endA, endB
}

func (p *memoryPipeEnd) SessionID() string {
	return p.sessionID
}

func (p *memoryPipeEnd) SendBinaryFrame(ctx context.Context, frame []byte) error {
	select {
	case <-p.shared.closedCh:
		return ErrPipeClosed
	default:
	}

	cp := bytes.Clone(frame)
	select {
	case <-p.shared.closedCh:
		return ErrPipeClosed
	case <-ctx.Done():
		return ctx.Err()
	case p.tx <- cp:
		return nil
	}
}

func (p *memoryPipeEnd) RecvBinaryFrame(ctx context.Context) ([]byte, error) {
	// Drain queued frames before reporting pipe closure if data is already waiting.
	select {
	case frame := <-p.rx:
		return frame, nil
	default:
	}

	select {
	case frame := <-p.rx:
		return frame, nil
	case <-p.shared.closedCh:
		return nil, io.EOF
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (p *memoryPipeEnd) Close() error {
	p.shared.close()
	return nil
}

// --- WebSocket StreamPipe Adapter (20s Keepalive Ping) ---

const (
	DefaultWSPingInterval = 20 * time.Second
	maxWSBinaryFrameBytes = 16 << 20 // 16 MiB
)

type wsStreamPipe struct {
	sessionID string
	conn      *websocket.Conn
	ctx       context.Context
	cancel    context.CancelFunc
	writeMu   sync.Mutex
	closeOnce sync.Once
	wg        sync.WaitGroup
}

var _ protocol.StreamPipe = (*wsStreamPipe)(nil)

// NewWSStreamPipe wraps a coder/websocket Conn as a protocol.StreamPipe with 20s Ping keepalives.
func NewWSStreamPipe(sessionID string, conn *websocket.Conn, pingInterval time.Duration) protocol.StreamPipe {
	if pingInterval <= 0 {
		pingInterval = DefaultWSPingInterval
	}
	conn.SetReadLimit(maxWSBinaryFrameBytes)
	ctx, cancel := context.WithCancel(context.Background())
	p := &wsStreamPipe{
		sessionID: sessionID,
		conn:      conn,
		ctx:       ctx,
		cancel:    cancel,
	}
	p.wg.Add(1)
	go func() {
		defer p.wg.Done()
		ticker := time.NewTicker(pingInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				timeout := 10 * time.Second
				if pingInterval < timeout {
					timeout = pingInterval * 2
				}
				pCtx, pCancel := context.WithTimeout(ctx, timeout)
				err := conn.Ping(pCtx)
				pCancel()
				if err != nil {
					if ctx.Err() == nil {
						_ = conn.CloseNow()
					}
					return
				}
			}
		}
	}()
	return p
}

func (p *wsStreamPipe) SessionID() string {
	return p.sessionID
}

func (p *wsStreamPipe) SendBinaryFrame(ctx context.Context, frame []byte) error {
	if p.ctx.Err() != nil {
		return ErrPipeClosed
	}
	p.writeMu.Lock()
	defer p.writeMu.Unlock()
	return p.conn.Write(ctx, websocket.MessageBinary, frame)
}

func (p *wsStreamPipe) RecvBinaryFrame(ctx context.Context) ([]byte, error) {
	for {
		typ, data, err := p.conn.Read(ctx)
		if err != nil {
			return nil, err
		}
		if typ == websocket.MessageBinary {
			return data, nil
		}
	}
}

func (p *wsStreamPipe) Close() error {
	p.closeOnce.Do(func() {
		p.cancel()
		_ = p.conn.Close(websocket.StatusNormalClosure, "")
		p.wg.Wait()
	})
	return nil
}

// --- LocalMemoryBridge (Embedded Single-Binary Agent <-> Server Bridge) ---

// LocalMemoryBridge connects an embedded agentcore.Runtime directly to Server Hub and RelayManager
// in-process via Go channels, incurring zero local TCP/WebSocket serialization overhead.
type LocalMemoryBridge struct {
	hub   *hub.Hub
	relay *Manager

	mu          sync.RWMutex
	handler     protocol.ControlHandler
	onConnected func(ctx context.Context)
	readyCh     chan struct{}
	agentID     string
	connGen     uint64

	closed    atomic.Bool
	closeOnce sync.Once
	closeCh   chan struct{}
}

var (
	_ protocol.AgentBridge      = (*LocalMemoryBridge)(nil)
	_ agentcore.ConnectObserver = (*LocalMemoryBridge)(nil)
)

// NewLocalMemoryBridge creates a new in-process LocalMemoryBridge bound to h and relayMgr.
func NewLocalMemoryBridge(h *hub.Hub, relayMgr *Manager) *LocalMemoryBridge {
	return &LocalMemoryBridge{
		hub:     h,
		relay:   relayMgr,
		readyCh: make(chan struct{}),
		closeCh: make(chan struct{}),
	}
}

// SetOnConnected implements agentcore.ConnectObserver so Runtime registers only after handler is attached.
func (b *LocalMemoryBridge) SetOnConnected(fn func(ctx context.Context)) {
	b.mu.Lock()
	b.onConnected = fn
	b.mu.Unlock()
}

// SendControl handles Agent -> Server control envelopes directly in-process against Hub and RelayManager.
func (b *LocalMemoryBridge) SendControl(ctx context.Context, env protocol.ControlEnvelope) error {
	if b.closed.Load() {
		return errors.New("relay: LocalMemoryBridge closed")
	}
	if b.hub == nil {
		return errors.New("relay: LocalMemoryBridge Hub is nil")
	}

	switch env.Type {
	case protocol.CtrlAgentRegister:
		pl, err := protocol.DecodeControlPayload[protocol.AgentRegisterPayload](env)
		if err != nil {
			return err
		}
		connGen, err := b.hub.RegisterAgent(ctx, pl.Agent, pl.Devices, b.DispatchToAgent)
		if err != nil {
			return err
		}
		b.mu.Lock()
		b.agentID = pl.Agent.ID
		b.connGen = connGen
		b.mu.Unlock()
		return nil

	case protocol.CtrlAgentHeartbeat:
		pl, err := protocol.DecodeControlPayload[protocol.AgentHeartbeatPayload](env)
		if err != nil {
			return err
		}
		b.hub.HeartbeatAgent(ctx, pl.AgentID)
		return nil

	case protocol.CtrlDeviceUpsert:
		snap, err := protocol.DecodeControlPayload[protocol.DeviceSnapshot](env)
		if err != nil {
			return err
		}
		b.mu.RLock()
		agentID := b.agentID
		b.mu.RUnlock()
		if snap.AgentID != "" {
			agentID = snap.AgentID
		}
		_, err = b.hub.UpsertDevice(ctx, agentID, snap)
		return err

	case protocol.CtrlDeviceOffline:
		pl, err := protocol.DecodeControlPayload[protocol.DeviceOfflinePayload](env)
		if err != nil {
			return err
		}
		b.hub.MarkDeviceOffline(ctx, pl.AgentID, pl.Serial)
		return nil

	case protocol.CtrlSessionStopped:
		pl, err := protocol.DecodeControlPayload[protocol.SessionStoppedPayload](env)
		if err != nil {
			return err
		}
		b.hub.HandleAgentSessionStopped(pl.SessionID, pl.Serial, pl.ErrMsg)
		if b.relay != nil {
			b.relay.CloseSession(pl.SessionID)
		}
		return nil

	default:
		return fmt.Errorf("relay: unsupported agent control envelope %q", env.Type)
	}
}

// DispatchToAgent forwards Server -> Agent control commands directly to the embedded agentcore.Runtime.
func (b *LocalMemoryBridge) DispatchToAgent(ctx context.Context, env protocol.ControlEnvelope) (protocol.ControlAckPayload, error) {
	if b.closed.Load() {
		return protocol.ControlAckPayload{OK: false, Error: "bridge closed"}, errors.New("relay: LocalMemoryBridge closed")
	}

	b.mu.RLock()
	h := b.handler
	ready := b.readyCh
	b.mu.RUnlock()

	if h == nil {
		select {
		case <-b.closeCh:
			return protocol.ControlAckPayload{OK: false, Error: "bridge closed"}, errors.New("relay: LocalMemoryBridge closed")
		case <-ctx.Done():
			return protocol.ControlAckPayload{OK: false, Error: ctx.Err().Error()}, ctx.Err()
		case <-ready:
			b.mu.RLock()
			h = b.handler
			b.mu.RUnlock()
		}
	}
	if h == nil {
		return protocol.ControlAckPayload{OK: false, Error: "control handler unavailable"}, errors.New("relay: embedded agent handler unavailable")
	}
	return h.HandleControl(ctx, env)
}

// OpenSessionStream creates an in-memory StreamPipe pair, binds the Server end to RelayManager,
// and returns the Agent end to agentcore.Runtime.
func (b *LocalMemoryBridge) OpenSessionStream(_ context.Context, sessionID string) (protocol.StreamPipe, error) {
	if b.closed.Load() {
		return nil, errors.New("relay: LocalMemoryBridge closed")
	}
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return nil, errors.New("relay: sessionId must not be empty")
	}
	if b.relay == nil {
		return nil, errors.New("relay: RelayManager is nil")
	}

	if IsRawStreamID(sessionID) {
		agentEnd, serverEnd := NewMemoryStreamPipePair(sessionID, defaultRawPipeBufDepth)
		rawSess := b.relay.GetOrCreateRawStream(sessionID)
		rawSess.AttachAgentPipe(serverEnd)
		return agentEnd, nil
	}

	agentEnd, serverEnd := NewMemoryStreamPipePair(sessionID, DefaultViewerQueueSize)
	sess := b.relay.GetOrCreateSession(sessionID)
	sess.AttachAgentPipe(serverEnd)
	return agentEnd, nil
}

// Run binds handler, fires the ConnectObserver callback so embedded agentcore registers immediately,
// and blocks until ctx is canceled or Close() is invoked.
func (b *LocalMemoryBridge) Run(ctx context.Context, handler protocol.ControlHandler) error {
	b.mu.Lock()
	b.handler = handler
	onConn := b.onConnected
	select {
	case <-b.readyCh:
	default:
		close(b.readyCh)
	}
	b.mu.Unlock()

	if onConn != nil {
		onConn(ctx)
	}

	select {
	case <-ctx.Done():
	case <-b.closeCh:
	}

	b.unregisterFromHub()
	return nil
}

// Close shuts down LocalMemoryBridge and unregisters the embedded agent from Hub.
func (b *LocalMemoryBridge) Close() error {
	b.closeOnce.Do(func() {
		b.closed.Store(true)
		close(b.closeCh)
		b.unregisterFromHub()
	})
	return nil
}

func (b *LocalMemoryBridge) unregisterFromHub() {
	b.mu.Lock()
	agentID := b.agentID
	connGen := b.connGen
	b.agentID = ""
	b.connGen = 0
	b.mu.Unlock()

	if b.hub != nil && agentID != "" && connGen != 0 {
		b.hub.UnregisterAgent(context.Background(), agentID, connGen)
	}
}
