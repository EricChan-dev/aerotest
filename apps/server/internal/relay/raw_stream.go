package relay

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"sync"
	"time"

	"github.com/EricChan-dev/aerotest/packages/protocol"
	"github.com/coder/websocket"
)

const (
	// RawStreamPrefix identifies 1:1 bidirectional byte streams (e.g. raw_logcat_*, raw_shell_*)
	// routed over /api/v1/agent/stream/{streamId} without 12-byte Scrcpy media header filtering.
	RawStreamPrefix        = "raw_"
	defaultRawAgentWaitMax = 10 * time.Second
	defaultRawPipeBufDepth = 256
)

// IsRawStreamID reports whether streamID designates a raw byte passthrough stream (Logcat / Interactive Shell).
func IsRawStreamID(streamID string) bool {
	return strings.HasPrefix(strings.TrimSpace(streamID), RawStreamPrefix)
}

// RawStreamOptions carries immutable ownership and activity metadata set at RawStreamSession creation time.
type RawStreamOptions struct {
	Serial      string
	OwnerUserID string
	OnActivity  func()
}

// RawStreamSession pairs one Agent StreamPipe and one Browser Viewer StreamPipe 1:1
// with automatic mutual teardown when either endpoint disconnects.
type RawStreamSession struct {
	streamID    string
	serial      string
	ownerUserID string
	onActivity  func()

	ctx       context.Context
	cancel    context.CancelFunc
	closeOnce sync.Once

	mu           sync.Mutex
	closed       bool
	agentPipe    protocol.StreamPipe
	viewerPipe   protocol.StreamPipe
	agentReadyCh chan struct{}
}

// NewRawStreamSession creates a new 1:1 bidirectional RawStreamSession.
func NewRawStreamSession(streamID string, onActivity func()) *RawStreamSession {
	return NewRawStreamSessionWithOptions(streamID, RawStreamOptions{OnActivity: onActivity})
}

// NewRawStreamSessionWithOptions creates a new 1:1 bidirectional RawStreamSession with immutable device/owner metadata.
func NewRawStreamSessionWithOptions(streamID string, opts RawStreamOptions) *RawStreamSession {
	ctx, cancel := context.WithCancel(context.Background())
	return &RawStreamSession{
		streamID:     strings.TrimSpace(streamID),
		serial:       strings.TrimSpace(opts.Serial),
		ownerUserID:  strings.TrimSpace(opts.OwnerUserID),
		onActivity:   opts.OnActivity,
		ctx:          ctx,
		cancel:       cancel,
		agentReadyCh: make(chan struct{}),
	}
}

// StreamID returns the raw stream identifier.
func (s *RawStreamSession) StreamID() string {
	return s.streamID
}

// Serial returns the device serial bound to this raw stream.
func (s *RawStreamSession) Serial() string {
	return s.serial
}

// OwnerUserID returns the authenticated principal user ID that opened this raw stream.
func (s *RawStreamSession) OwnerUserID() string {
	return s.ownerUserID
}

// AttachAgentPipe binds the upstream Agent StreamPipe (used by embedded LocalMemoryBridge).
func (s *RawStreamSession) AttachAgentPipe(pipe protocol.StreamPipe) {
	if pipe == nil {
		return
	}
	var prev protocol.StreamPipe
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		_ = pipe.Close()
		return
	}
	prev = s.agentPipe
	s.agentPipe = pipe
	select {
	case <-s.agentReadyCh:
	default:
		close(s.agentReadyCh)
	}
	s.mu.Unlock()

	if prev != nil && prev != pipe {
		_ = prev.Close()
	}
}

// ServeAgentPipe binds a distributed Agent's WebSocket StreamPipe and blocks until the stream closes.
func (s *RawStreamSession) ServeAgentPipe(ctx context.Context, pipe protocol.StreamPipe) error {
	if pipe == nil {
		return errors.New("relay: raw agent StreamPipe must not be nil")
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		_ = pipe.Close()
		return ErrSessionClosed
	}
	prev := s.agentPipe
	s.agentPipe = pipe
	select {
	case <-s.agentReadyCh:
	default:
		close(s.agentReadyCh)
	}
	s.mu.Unlock()

	if prev != nil && prev != pipe {
		_ = prev.Close()
	}

	select {
	case <-ctx.Done():
	case <-s.ctx.Done():
	}
	_ = s.Close()
	return nil
}

// ServeViewer binds a Browser Viewer StreamPipe, waits for the Agent StreamPipe, and pumps raw bytes
// bidirectionally 1:1 until either endpoint closes.
func (s *RawStreamSession) ServeViewer(ctx context.Context, viewerPipe protocol.StreamPipe) error {
	if viewerPipe == nil {
		return errors.New("relay: raw viewer StreamPipe must not be nil")
	}

	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		_ = viewerPipe.Close()
		return ErrSessionClosed
	}
	if s.viewerPipe != nil {
		s.mu.Unlock()
		_ = viewerPipe.Close()
		return errors.New("relay: raw stream already has an attached viewer")
	}
	s.viewerPipe = viewerPipe
	s.mu.Unlock()

	defer func() {
		_ = s.Close()
	}()

	waitCtx, waitCancel := context.WithTimeout(ctx, defaultRawAgentWaitMax)
	agentPipe, err := s.waitForAgentPipe(waitCtx)
	waitCancel()
	if err != nil {
		return err
	}

	pumpCtx, pumpCancel := context.WithCancel(ctx)
	defer pumpCancel()
	stopOnClose := context.AfterFunc(s.ctx, func() {
		pumpCancel()
		_ = viewerPipe.Close()
		_ = agentPipe.Close()
	})
	defer stopOnClose()

	errCh := make(chan error, 2)
	var wg sync.WaitGroup
	wg.Add(2)

	// Upstream: Agent (Logcat / Shell stdout+stderr) -> Browser Viewer
	go func() {
		defer wg.Done()
		for {
			chunk, rErr := agentPipe.RecvBinaryFrame(pumpCtx)
			if rErr != nil {
				errCh <- rErr
				return
			}
			if len(chunk) == 0 {
				continue
			}
			if wErr := viewerPipe.SendBinaryFrame(pumpCtx, bytes.Clone(chunk)); wErr != nil {
				errCh <- wErr
				return
			}
			if s.onActivity != nil {
				s.onActivity()
			}
		}
	}()

	// Downstream: Browser Viewer (Shell stdin / disconnect watcher) -> Agent
	go func() {
		defer wg.Done()
		for {
			chunk, rErr := viewerPipe.RecvBinaryFrame(pumpCtx)
			if rErr != nil {
				errCh <- rErr
				return
			}
			if len(chunk) == 0 {
				continue
			}
			if s.onActivity != nil {
				s.onActivity()
			}
			if wErr := agentPipe.SendBinaryFrame(pumpCtx, bytes.Clone(chunk)); wErr != nil {
				errCh <- wErr
				return
			}
		}
	}()

	firstErr := <-errCh
	pumpCancel()
	_ = s.Close()
	wg.Wait()

	if errors.Is(firstErr, context.Canceled) || errors.Is(firstErr, io.EOF) {
		return nil
	}
	return firstErr
}

func (s *RawStreamSession) waitForAgentPipe(ctx context.Context) (protocol.StreamPipe, error) {
	s.mu.Lock()
	pipe := s.agentPipe
	ready := s.agentReadyCh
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
	case <-ready:
		s.mu.Lock()
		p := s.agentPipe
		s.mu.Unlock()
		if p == nil {
			return nil, ErrSessionClosed
		}
		return p, nil
	}
}

// Close tears down both Agent and Viewer StreamPipes idempotently.
func (s *RawStreamSession) Close() error {
	s.closeOnce.Do(func() {
		s.mu.Lock()
		s.closed = true
		ap := s.agentPipe
		vp := s.viewerPipe
		s.agentPipe = nil
		s.viewerPipe = nil
		s.mu.Unlock()

		s.cancel()
		if vp != nil {
			_ = vp.Close()
		}
		if ap != nil {
			_ = ap.Close()
		}
	})
	return nil
}

// rawWSStreamPipe wraps a coder/websocket Conn for raw byte streams (Logcat / Interactive Shell),
// accepting both MessageBinary and MessageText frames on read and maintaining 20s Ping keepalives.
type rawWSStreamPipe struct {
	*wsStreamPipe
}

// NewRawWSStreamPipe creates a WebSocket StreamPipe with 20s Ping keepalives that accepts both
// binary and UTF-8 text frames from WebSocket clients.
func NewRawWSStreamPipe(streamID string, conn *websocket.Conn, pingInterval time.Duration) protocol.StreamPipe {
	base := NewWSStreamPipe(streamID, conn, pingInterval).(*wsStreamPipe)
	return &rawWSStreamPipe{wsStreamPipe: base}
}

func (p *rawWSStreamPipe) RecvBinaryFrame(ctx context.Context) ([]byte, error) {
	for {
		typ, data, err := p.conn.Read(ctx)
		if err != nil {
			return nil, err
		}
		if typ == websocket.MessageBinary || typ == websocket.MessageText {
			return data, nil
		}
	}
}

// textWSStreamPipe wraps rawWSStreamPipe so outbound frames are emitted as WebSocket MessageText
// (required by standard Chrome DevTools / CDP JSON-RPC WebSocket clients).
type textWSStreamPipe struct {
	*rawWSStreamPipe
}

// NewTextWSStreamPipe creates a WebSocket StreamPipe with 20s Ping keepalives that emits outbound
// frames as UTF-8 MessageText and accepts both MessageText and MessageBinary inbound frames.
func NewTextWSStreamPipe(streamID string, conn *websocket.Conn, pingInterval time.Duration) protocol.StreamPipe {
	base := NewRawWSStreamPipe(streamID, conn, pingInterval).(*rawWSStreamPipe)
	return &textWSStreamPipe{rawWSStreamPipe: base}
}

func (p *textWSStreamPipe) SendBinaryFrame(ctx context.Context, frame []byte) error {
	if p.ctx.Err() != nil {
		return ErrPipeClosed
	}
	p.writeMu.Lock()
	defer p.writeMu.Unlock()
	return p.conn.Write(ctx, websocket.MessageText, frame)
}
