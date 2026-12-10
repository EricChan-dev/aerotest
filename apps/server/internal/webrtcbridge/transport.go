package webrtcbridge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/EricChan-dev/aerotest/apps/server/internal/relay"
	"github.com/EricChan-dev/aerotest/packages/protocol"
	"github.com/pion/interceptor"
	"github.com/pion/webrtc/v4"
	"github.com/pion/webrtc/v4/pkg/media"
)

const (
	// ControlChannelLabel is the negotiated RTCDataChannel label carrying binary control & metadata frames.
	ControlChannelLabel = "control"

	DefaultGatherTimeout     = 5 * time.Second
	DefaultConnectTimeout    = 15 * time.Second
	defaultFrameDuration     = 16 * time.Millisecond
	maxPendingControlFrames  = 32
	h264ClockRate            = 90000
	videoTrackID             = "video"
	videoStreamID            = "aerotest-screen"
)

var (
	ErrInvalidOffer  = errors.New("webrtcbridge: invalid SDP offer")
	ErrBridgeClosed  = errors.New("webrtcbridge: WebRTC bridge is closed")
	ErrNilRelay      = errors.New("webrtcbridge: relay session must not be nil")
	annexBLongStart  = []byte{0x00, 0x00, 0x00, 0x01}
	annexBShortStart = []byte{0x00, 0x00, 0x01}
)

// Config configures WebRTCBridge.
type Config struct {
	ICEServers     []protocol.WebRTCICEServer
	DisableEnvICE  bool
	GatherTimeout  time.Duration
	ConnectTimeout time.Duration
	OnActivity     func(sessionID string)
}

// ParseICEServersFromOS parses ICE/TURN servers from process environment variables.
func ParseICEServersFromOS() ([]protocol.WebRTCICEServer, error) {
	return ParseICEServersFromEnv(os.Getenv)
}

// ParseICEServersFromEnv parses AEROTEST_ICE_SERVERS JSON or AEROTEST_TURN_URLS / AEROTEST_TURN_USER / AEROTEST_TURN_PASS.
func ParseICEServersFromEnv(getenv func(string) string) ([]protocol.WebRTCICEServer, error) {
	if getenv == nil {
		return []protocol.WebRTCICEServer{}, nil
	}

	if rawJSON := strings.TrimSpace(getenv("AEROTEST_ICE_SERVERS")); rawJSON != "" {
		var flexible []struct {
			URLs       json.RawMessage `json:"urls"`
			Username   string          `json:"username,omitempty"`
			Credential string          `json:"credential,omitempty"`
		}
		if err := json.Unmarshal([]byte(rawJSON), &flexible); err != nil {
			return nil, fmt.Errorf("webrtcbridge: parse AEROTEST_ICE_SERVERS JSON: %w", err)
		}
		out := make([]protocol.WebRTCICEServer, 0, len(flexible))
		for _, item := range flexible {
			var urls []string
			if err := json.Unmarshal(item.URLs, &urls); err != nil {
				var single string
				if sErr := json.Unmarshal(item.URLs, &single); sErr != nil {
					return nil, fmt.Errorf("webrtcbridge: invalid urls field in AEROTEST_ICE_SERVERS: %w", err)
				}
				if strings.TrimSpace(single) != "" {
					urls = []string{strings.TrimSpace(single)}
				}
			}
			cleaned := cleanURLList(urls)
			if len(cleaned) == 0 {
				continue
			}
			out = append(out, protocol.WebRTCICEServer{
				URLs:       cleaned,
				Username:   strings.TrimSpace(item.Username),
				Credential: item.Credential,
			})
		}
		return out, nil
	}

	if rawTURN := strings.TrimSpace(getenv("AEROTEST_TURN_URLS")); rawTURN != "" {
		urls := cleanURLList(strings.Split(rawTURN, ","))
		if len(urls) > 0 {
			return []protocol.WebRTCICEServer{
				{
					URLs:       urls,
					Username:   strings.TrimSpace(getenv("AEROTEST_TURN_USER")),
					Credential: getenv("AEROTEST_TURN_PASS"),
				},
			}, nil
		}
	}

	return []protocol.WebRTCICEServer{}, nil
}

func cleanURLList(raw []string) []string {
	out := make([]string, 0, len(raw))
	for _, u := range raw {
		if t := strings.TrimSpace(u); t != "" {
			out = append(out, t)
		}
	}
	return out
}

func toPionICEServers(list []protocol.WebRTCICEServer) []webrtc.ICEServer {
	if len(list) == 0 {
		return nil
	}
	out := make([]webrtc.ICEServer, 0, len(list))
	for _, s := range list {
		if len(s.URLs) == 0 {
			continue
		}
		entry := webrtc.ICEServer{
			URLs:     append([]string(nil), s.URLs...),
			Username: s.Username,
		}
		if s.Credential != "" {
			entry.Credential = s.Credential
			entry.CredentialType = webrtc.ICECredentialTypePassword
		}
		out = append(out, entry)
	}
	return out
}

func registerH264Codecs(m *webrtc.MediaEngine) error {
	h264Profiles := []struct {
		pt   webrtc.PayloadType
		fmtp string
	}{
		{96, "level-asymmetry-allowed=1;packetization-mode=1;profile-level-id=42001f"},
		{98, "level-asymmetry-allowed=1;packetization-mode=0;profile-level-id=42001f"},
		{100, "level-asymmetry-allowed=1;packetization-mode=1;profile-level-id=42e01f"},
		{102, "level-asymmetry-allowed=1;packetization-mode=0;profile-level-id=42e01f"},
		{104, "level-asymmetry-allowed=1;packetization-mode=1;profile-level-id=4d001f"},
		{106, "level-asymmetry-allowed=1;packetization-mode=1;profile-level-id=64001f"},
		{108, "level-asymmetry-allowed=1;packetization-mode=1;profile-level-id=640032"},
	}
	for _, prof := range h264Profiles {
		if err := m.RegisterCodec(webrtc.RTPCodecParameters{
			RTPCodecCapability: webrtc.RTPCodecCapability{
				MimeType:     webrtc.MimeTypeH264,
				ClockRate:    h264ClockRate,
				Channels:     0,
				SDPFmtpLine:  prof.fmtp,
				RTCPFeedback: nil,
			},
			PayloadType: prof.pt,
		}, webrtc.RTPCodecTypeVideo); err != nil {
			return err
		}
	}
	return nil
}

// WebRTCBridge bridges RelaySession zero-copy H.264 Annex-B video + 12-byte control frames
// onto pure-Go pion/webrtc/v4 PeerConnections (RTP H.264 video track + "control" RTCDataChannel).
type WebRTCBridge struct {
	iceServers     []protocol.WebRTCICEServer
	gatherTimeout  time.Duration
	connectTimeout time.Duration
	onActivity     func(sessionID string)

	mu         sync.Mutex
	closed     bool
	nextPeerID uint64
	peers      map[uint64]*peerSession
	wg         sync.WaitGroup
}

type peerSession struct {
	id         uint64
	sessionID  string
	bridge     *WebRTCBridge
	pc         *webrtc.PeerConnection
	videoTrack *webrtc.TrackLocalStaticSample
	bridgePipe protocol.StreamPipe
	relayPipe  protocol.StreamPipe

	ctx       context.Context
	cancel    context.CancelFunc
	connected chan struct{}
	connOnce  sync.Once
	closeOnce sync.Once

	dcMu          sync.Mutex
	dc            *webrtc.DataChannel
	dcOpen        bool
	pendingFrames [][]byte
}

// NewBridge constructs a new pure-Go WebRTCBridge.
func NewBridge(cfg Config) *WebRTCBridge {
	gather := cfg.GatherTimeout
	if gather <= 0 {
		gather = DefaultGatherTimeout
	}
	connTimeout := cfg.ConnectTimeout
	if connTimeout <= 0 {
		connTimeout = DefaultConnectTimeout
	}

	ice := make([]protocol.WebRTCICEServer, 0)
	if len(cfg.ICEServers) > 0 {
		for _, s := range cfg.ICEServers {
			ice = append(ice, protocol.WebRTCICEServer{
				URLs:       append([]string(nil), s.URLs...),
				Username:   s.Username,
				Credential: s.Credential,
			})
		}
	} else if !cfg.DisableEnvICE {
		if parsed, err := ParseICEServersFromOS(); err == nil && len(parsed) > 0 {
			ice = parsed
		}
	}

	return &WebRTCBridge{
		iceServers:     ice,
		gatherTimeout:  gather,
		connectTimeout: connTimeout,
		onActivity:     cfg.OnActivity,
		peers:          make(map[uint64]*peerSession),
	}
}

// ICEServers returns a defensive copy of configured STUN/TURN ICE servers.
func (b *WebRTCBridge) ICEServers() []protocol.WebRTCICEServer {
	out := make([]protocol.WebRTCICEServer, len(b.iceServers))
	for i, s := range b.iceServers {
		out[i] = protocol.WebRTCICEServer{
			URLs:       append([]string(nil), s.URLs...),
			Username:   s.Username,
			Credential: s.Credential,
		}
	}
	return out
}

// ActivePeerCount returns the number of currently active WebRTC PeerConnections.
func (b *WebRTCBridge) ActivePeerCount() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.peers)
}

// HandleOffer negotiates a single-HTTP-roundtrip WebRTC H.264 + "control" DataChannel PeerConnection
// attached directly to relaySess without any video transcoding.
func (b *WebRTCBridge) HandleOffer(
	ctx context.Context,
	sessionID string,
	relaySess *relay.RelaySession,
	offer protocol.WebRTCOfferRequest,
) (protocol.WebRTCAnswerResponse, error) {
	if relaySess == nil {
		return protocol.WebRTCAnswerResponse{}, ErrNilRelay
	}
	if strings.TrimSpace(offer.SDP) == "" {
		return protocol.WebRTCAnswerResponse{}, fmt.Errorf("%w: empty SDP", ErrInvalidOffer)
	}
	sdp := offer.SDP
	if !strings.HasSuffix(sdp, "\n") {
		sdp += "\r\n"
	}
	offerType := strings.ToLower(strings.TrimSpace(offer.Type))
	if offerType != "" && offerType != "offer" {
		return protocol.WebRTCAnswerResponse{}, fmt.Errorf("%w: expected type 'offer', got %q", ErrInvalidOffer, offer.Type)
	}

	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return protocol.WebRTCAnswerResponse{}, ErrBridgeClosed
	}
	b.mu.Unlock()

	me := &webrtc.MediaEngine{}
	if err := registerH264Codecs(me); err != nil {
		return protocol.WebRTCAnswerResponse{}, fmt.Errorf("webrtcbridge: register H.264 codecs: %w", err)
	}
	ir := &interceptor.Registry{}
	if err := webrtc.RegisterDefaultInterceptors(me, ir); err != nil {
		return protocol.WebRTCAnswerResponse{}, fmt.Errorf("webrtcbridge: register interceptors: %w", err)
	}

	api := webrtc.NewAPI(
		webrtc.WithMediaEngine(me),
		webrtc.WithInterceptorRegistry(ir),
	)

	pc, err := api.NewPeerConnection(webrtc.Configuration{
		ICEServers: toPionICEServers(b.iceServers),
	})
	if err != nil {
		return protocol.WebRTCAnswerResponse{}, fmt.Errorf("webrtcbridge: create PeerConnection: %w", err)
	}

	videoTrack, err := webrtc.NewTrackLocalStaticSample(
		webrtc.RTPCodecCapability{
			MimeType:  webrtc.MimeTypeH264,
			ClockRate: h264ClockRate,
		},
		videoTrackID,
		videoStreamID,
	)
	if err != nil {
		_ = pc.Close()
		return protocol.WebRTCAnswerResponse{}, fmt.Errorf("webrtcbridge: create H.264 track: %w", err)
	}

	rtpSender, err := pc.AddTrack(videoTrack)
	if err != nil {
		_ = pc.Close()
		return protocol.WebRTCAnswerResponse{}, fmt.Errorf("webrtcbridge: add H.264 track: %w", err)
	}

	bridgeEnd, relayEnd := relay.NewMemoryStreamPipePair(sessionID, relay.DefaultViewerQueueSize)
	pCtx, pCancel := context.WithCancel(context.Background())

	ps := &peerSession{
		sessionID:  strings.TrimSpace(sessionID),
		bridge:     b,
		pc:         pc,
		videoTrack: videoTrack,
		bridgePipe: bridgeEnd,
		relayPipe:  relayEnd,
		ctx:        pCtx,
		cancel:     pCancel,
		connected:  make(chan struct{}),
	}

	pc.OnDataChannel(func(dc *webrtc.DataChannel) {
		if dc == nil || dc.Label() != ControlChannelLabel {
			return
		}
		ps.bindControlDataChannel(dc)
	})

	pc.OnICEConnectionStateChange(func(state webrtc.ICEConnectionState) {
		switch state {
		case webrtc.ICEConnectionStateDisconnected, webrtc.ICEConnectionStateFailed, webrtc.ICEConnectionStateClosed:
			ps.close()
		}
	})

	pc.OnConnectionStateChange(func(state webrtc.PeerConnectionState) {
		switch state {
		case webrtc.PeerConnectionStateConnected:
			ps.markConnected()
		case webrtc.PeerConnectionStateDisconnected, webrtc.PeerConnectionStateFailed, webrtc.PeerConnectionStateClosed:
			ps.close()
		}
	})

	if err := pc.SetRemoteDescription(webrtc.SessionDescription{
		Type: webrtc.SDPTypeOffer,
		SDP:  sdp,
	}); err != nil {
		ps.abortBeforeRegister()
		return protocol.WebRTCAnswerResponse{}, fmt.Errorf("%w: %v", ErrInvalidOffer, err)
	}

	gatherDone := webrtc.GatheringCompletePromise(pc)

	answer, err := pc.CreateAnswer(nil)
	if err != nil {
		ps.abortBeforeRegister()
		return protocol.WebRTCAnswerResponse{}, fmt.Errorf("webrtcbridge: create SDP answer: %w", err)
	}
	if err := pc.SetLocalDescription(answer); err != nil {
		ps.abortBeforeRegister()
		return protocol.WebRTCAnswerResponse{}, fmt.Errorf("webrtcbridge: set local SDP answer: %w", err)
	}

	gatherTimer := time.NewTimer(b.gatherTimeout)
	defer gatherTimer.Stop()
	select {
	case <-gatherDone:
	case <-gatherTimer.C:
	case <-ctx.Done():
		ps.abortBeforeRegister()
		return protocol.WebRTCAnswerResponse{}, ctx.Err()
	}

	localDesc := pc.LocalDescription()
	if localDesc == nil || strings.TrimSpace(localDesc.SDP) == "" {
		ps.abortBeforeRegister()
		return protocol.WebRTCAnswerResponse{}, errors.New("webrtcbridge: empty local SDP description after gathering")
	}

	b.mu.Lock()
	if ps.ctx.Err() != nil || b.closed {
		bridgeClosed := b.closed
		b.mu.Unlock()
		ps.abortBeforeRegister()
		if bridgeClosed {
			return protocol.WebRTCAnswerResponse{}, ErrBridgeClosed
		}
		return protocol.WebRTCAnswerResponse{}, errors.New("webrtcbridge: peer connection closed during ICE gathering")
	}
	b.nextPeerID++
	ps.id = b.nextPeerID
	b.peers[ps.id] = ps
	b.wg.Add(3)
	b.mu.Unlock()

	// Drain incoming RTCP feedback packets on the video RTP sender.
	go func() {
		defer b.wg.Done()
		rtcpBuf := make([]byte, 1500)
		for {
			if _, _, rtcpErr := rtpSender.Read(rtcpBuf); rtcpErr != nil {
				return
			}
		}
	}()

	// Wait for ICE/DTLS connection (bounded by connectTimeout) before attaching viewer to RelaySession
	// so RelaySession's instant cached GOP keyframe replay transmits over active SRTP without drop.
	go func() {
		defer b.wg.Done()
		defer ps.close()

		connTimer := time.NewTimer(b.connectTimeout)
		select {
		case <-ps.connected:
			connTimer.Stop()
		case <-connTimer.C:
			return
		case <-ps.ctx.Done():
			connTimer.Stop()
			return
		}

		_ = relaySess.AttachViewer(ps.ctx, ps.relayPipe)
	}()

	// Pump upstream frames from RelaySession -> H.264 RTP Track (0x01..0x03) or "control" DataChannel (0x04..0x07).
	go func() {
		defer b.wg.Done()
		defer ps.close()
		ps.runUpstreamMediaAndControlPump()
	}()

	b.touchActivity(ps.sessionID)

	return protocol.WebRTCAnswerResponse{
		SDP:        localDesc.SDP,
		Type:       localDesc.Type.String(),
		ICEServers: b.ICEServers(),
	}, nil
}

// CloseSession closes all active WebRTC PeerConnections belonging to sessionID.
func (b *WebRTCBridge) CloseSession(sessionID string) {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return
	}
	var matches []*peerSession
	b.mu.Lock()
	for _, ps := range b.peers {
		if ps.sessionID == sessionID {
			matches = append(matches, ps)
		}
	}
	b.mu.Unlock()

	for _, ps := range matches {
		ps.close()
	}
}

// Close shuts down WebRTCBridge and waits for all active PeerConnection goroutines to exit cleanly.
func (b *WebRTCBridge) Close() error {
	b.mu.Lock()
	b.closed = true
	all := make([]*peerSession, 0, len(b.peers))
	for _, ps := range b.peers {
		all = append(all, ps)
	}
	clear(b.peers)
	b.mu.Unlock()

	for _, ps := range all {
		ps.close()
	}
	b.wg.Wait()
	return nil
}

func (b *WebRTCBridge) touchActivity(sessionID string) {
	if b.onActivity != nil && sessionID != "" {
		b.onActivity(sessionID)
	}
}

func (ps *peerSession) markConnected() {
	ps.connOnce.Do(func() {
		close(ps.connected)
	})
}

func (ps *peerSession) abortBeforeRegister() {
	ps.cancel()
	_ = ps.bridgePipe.Close()
	_ = ps.relayPipe.Close()
	_ = ps.pc.Close()
}

func (ps *peerSession) close() {
	ps.closeOnce.Do(func() {
		ps.cancel()
		_ = ps.bridgePipe.Close()
		_ = ps.relayPipe.Close()
		_ = ps.pc.Close()

		ps.bridge.mu.Lock()
		delete(ps.bridge.peers, ps.id)
		ps.bridge.mu.Unlock()
	})
}

func (ps *peerSession) bindControlDataChannel(dc *webrtc.DataChannel) {
	ps.dcMu.Lock()
	ps.dc = dc
	ps.dcOpen = dc.ReadyState() == webrtc.DataChannelStateOpen
	ps.dcMu.Unlock()

	dc.OnOpen(func() {
		ps.dcMu.Lock()
		ps.dcOpen = true
		queued := ps.pendingFrames
		ps.pendingFrames = nil
		ps.dcMu.Unlock()

		for _, frame := range queued {
			_ = dc.Send(frame)
		}
	})

	dc.OnClose(func() {
		ps.dcMu.Lock()
		if ps.dc == dc {
			ps.dcOpen = false
		}
		ps.dcMu.Unlock()
	})

	var lastTouchMs atomic.Int64
	dc.OnMessage(func(msg webrtc.DataChannelMessage) {
		if msg.IsString || len(msg.Data) < protocol.FrameHeaderSize {
			return
		}
		hdr, _, err := protocol.DecodeFrame(msg.Data)
		if err != nil {
			return
		}
		if hdr.Type < protocol.FrameTouchEvent || hdr.Type > protocol.FrameDeviceCommand {
			return
		}
		nowMs := time.Now().UnixMilli()
		prev := lastTouchMs.Load()
		if nowMs-prev >= 1000 && lastTouchMs.CompareAndSwap(prev, nowMs) {
			ps.bridge.touchActivity(ps.sessionID)
		}
		_ = ps.bridgePipe.SendBinaryFrame(ps.ctx, msg.Data)
	})
}

func (ps *peerSession) sendOverControlDataChannel(raw []byte) {
	frameCopy := bytes.Clone(raw)
	ps.dcMu.Lock()
	dc := ps.dc
	open := ps.dcOpen
	if !open || dc == nil {
		if len(ps.pendingFrames) >= maxPendingControlFrames {
			ps.pendingFrames = append(ps.pendingFrames[1:], frameCopy)
		} else {
			ps.pendingFrames = append(ps.pendingFrames, frameCopy)
		}
		ps.dcMu.Unlock()
		return
	}
	ps.dcMu.Unlock()

	_ = dc.Send(frameCopy)
}

func (ps *peerSession) runUpstreamMediaAndControlPump() {
	var (
		cachedSPSPPS []byte
		prevVideoPts uint64
		lastTouchMs  int64
	)

	for {
		raw, err := ps.bridgePipe.RecvBinaryFrame(ps.ctx)
		if err != nil {
			return
		}
		hdr, payload, decErr := protocol.DecodeFrame(raw)
		if decErr != nil {
			continue
		}

		nowMs := time.Now().UnixMilli()
		if nowMs-lastTouchMs >= 1000 {
			lastTouchMs = nowMs
			ps.bridge.touchActivity(ps.sessionID)
		}

		switch hdr.Type {
		case protocol.FrameVideoConfig:
			if len(payload) > 0 {
				cachedSPSPPS = ensureAnnexB(payload)
			}

		case protocol.FrameVideoKeyframe:
			if len(payload) == 0 {
				continue
			}
			idrAnnexB := ensureAnnexB(payload)
			var sampleData []byte
			if len(cachedSPSPPS) > 0 {
				sampleData = make([]byte, 0, len(cachedSPSPPS)+len(idrAnnexB))
				sampleData = append(sampleData, cachedSPSPPS...)
				sampleData = append(sampleData, idrAnnexB...)
			} else {
				sampleData = idrAnnexB
			}
			dur := computeSampleDuration(prevVideoPts, hdr.TimestampUs)
			prevVideoPts = hdr.TimestampUs
			_ = ps.videoTrack.WriteSample(media.Sample{
				Data:     sampleData,
				Duration: dur,
			})

		case protocol.FrameVideoPFrame:
			if len(payload) == 0 {
				continue
			}
			dur := computeSampleDuration(prevVideoPts, hdr.TimestampUs)
			prevVideoPts = hdr.TimestampUs
			_ = ps.videoTrack.WriteSample(media.Sample{
				Data:     ensureAnnexB(payload),
				Duration: dur,
			})

		case protocol.FrameScreenMeta,
			protocol.FrameClipboardEvent,
			protocol.FramePong,
			protocol.FrameVideoJPEG:
			ps.sendOverControlDataChannel(raw)
		}
	}
}

func ensureAnnexB(nalu []byte) []byte {
	if bytes.HasPrefix(nalu, annexBLongStart) || bytes.HasPrefix(nalu, annexBShortStart) {
		return bytes.Clone(nalu)
	}
	out := make([]byte, len(annexBLongStart)+len(nalu))
	copy(out, annexBLongStart)
	copy(out[len(annexBLongStart):], nalu)
	return out
}

func computeSampleDuration(prevPtsUs, curPtsUs uint64) time.Duration {
	if prevPtsUs == 0 || curPtsUs <= prevPtsUs {
		return defaultFrameDuration
	}
	delta := time.Duration(curPtsUs-prevPtsUs) * time.Microsecond
	if delta < 4*time.Millisecond || delta > 100*time.Millisecond {
		return defaultFrameDuration
	}
	return delta
}
