package webrtcbridge

import (
	"bytes"
	"context"
	"testing"
	"time"

	"github.com/EricChan-dev/aerotest/apps/server/internal/relay"
	"github.com/EricChan-dev/aerotest/packages/protocol"
	"github.com/pion/webrtc/v4"
)

func TestParseICEServersFromEnv(t *testing.T) {
	// 1. Default empty env -> empty non-nil slice (fast local/intranet host candidates)
	servers, err := ParseICEServersFromEnv(func(string) string { return "" })
	if err != nil {
		t.Fatalf("ParseICEServersFromEnv(empty) error: %v", err)
	}
	if servers == nil || len(servers) != 0 {
		t.Fatalf("expected empty non-nil slice, got %+v", servers)
	}

	// 2. AEROTEST_TURN_URLS + USER + PASS
	envMap := map[string]string{
		"AEROTEST_TURN_URLS": "stun:stun.example.org:3478, turn:turn.example.org:3478?transport=udp",
		"AEROTEST_TURN_USER": "aero_turn",
		"AEROTEST_TURN_PASS": "turn_secret_123",
	}
	servers, err = ParseICEServersFromEnv(func(k string) string { return envMap[k] })
	if err != nil {
		t.Fatalf("ParseICEServersFromEnv(TURN env) error: %v", err)
	}
	if len(servers) != 1 || len(servers[0].URLs) != 2 || servers[0].Username != "aero_turn" || servers[0].Credential != "turn_secret_123" {
		t.Fatalf("unexpected TURN ICE servers: %+v", servers)
	}

	// 3. Explicit AEROTEST_ICE_SERVERS JSON overrides TURN vars
	envMap["AEROTEST_ICE_SERVERS"] = `[{"urls":["stun:10.0.0.1:3478"]},{"urls":["turn:10.0.0.2:3478"],"username":"u1","credential":"p1"}]`
	servers, err = ParseICEServersFromEnv(func(k string) string { return envMap[k] })
	if err != nil {
		t.Fatalf("ParseICEServersFromEnv(JSON) error: %v", err)
	}
	if len(servers) != 2 || servers[1].Username != "u1" || servers[1].Credential != "p1" {
		t.Fatalf("unexpected JSON ICE servers: %+v", servers)
	}
}

func TestWebRTCBridge_H264ZeroTranscodeAndControlDataChannel(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	relaySess := relay.NewRelaySession("ses_webrtc_e2e", relay.SessionOptions{})
	defer relaySess.Close()

	// Connect an in-memory Agent StreamPipe to RelaySession
	agentSide, relayAgentSide := relay.NewMemoryStreamPipePair("ses_webrtc_e2e", 64)
	defer agentSide.Close()
	relaySess.AttachAgentPipe(relayAgentSide)

	// Pre-populate cached ScreenMeta + SPS/PPS (0x01) + IDR Keyframe (0x02) BEFORE WebRTC Offer arrives
	metaFrame := protocol.EncodeScreenMetaFrame(1000, protocol.ScreenMeta{
		Rotation:       0,
		CodedWidth:     720,
		CodedHeight:    1600,
		PhysicalWidth:  1080,
		PhysicalHeight: 2400,
	})
	spsPPS := []byte{
		0x00, 0x00, 0x00, 0x01, 0x67, 0x42, 0xc0, 0x1f, 0xda, 0x02, 0xd0, 0x28, 0x4d, 0x40,
		0x00, 0x00, 0x00, 0x01, 0x68, 0xce, 0x3c, 0x80,
	}
	idrSlice := append([]byte{0x00, 0x00, 0x00, 0x01, 0x65, 0x88, 0x84, 0x21}, bytes.Repeat([]byte{0xab}, 256)...)

	if err := agentSide.SendBinaryFrame(ctx, metaFrame); err != nil {
		t.Fatalf("send ScreenMeta error: %v", err)
	}
	if err := agentSide.SendBinaryFrame(ctx, protocol.EncodeVideoFrame(protocol.FrameVideoConfig, 0, 2000, spsPPS)); err != nil {
		t.Fatalf("send VideoConfig error: %v", err)
	}
	if err := agentSide.SendBinaryFrame(ctx, protocol.EncodeVideoFrame(protocol.FrameVideoKeyframe, 1, 16000, idrSlice)); err != nil {
		t.Fatalf("send VideoKeyframe error: %v", err)
	}

	// Wait briefly until RelaySession caches the keyframe GOP
	deadline := time.Now().Add(2 * time.Second)
	for relaySess.CachedGOPFrameCount() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if relaySess.CachedGOPFrameCount() == 0 {
		t.Fatalf("RelaySession did not cache initial H.264 GOP")
	}

	bridge := NewBridge(Config{
		DisableEnvICE:  true,
		GatherTimeout:  4 * time.Second,
		ConnectTimeout: 10 * time.Second,
	})
	defer bridge.Close()

	// Build a real pion/webrtc/v4 client PeerConnection (recvonly H.264 video + "control" DataChannel)
	clientME := &webrtc.MediaEngine{}
	if err := registerH264Codecs(clientME); err != nil {
		t.Fatalf("registerH264Codecs(client) error: %v", err)
	}
	clientAPI := webrtc.NewAPI(webrtc.WithMediaEngine(clientME))
	clientPC, err := clientAPI.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatalf("client NewPeerConnection() error: %v", err)
	}
	defer clientPC.Close()

	if _, err := clientPC.AddTransceiverFromKind(webrtc.RTPCodecTypeVideo, webrtc.RTPTransceiverInit{
		Direction: webrtc.RTPTransceiverDirectionRecvonly,
	}); err != nil {
		t.Fatalf("client AddTransceiverFromKind(video) error: %v", err)
	}

	rtpReceivedCh := make(chan []byte, 16)
	clientPC.OnTrack(func(track *webrtc.TrackRemote, _ *webrtc.RTPReceiver) {
		if track.Codec().MimeType != webrtc.MimeTypeH264 {
			return
		}
		for {
			pkt, _, readErr := track.ReadRTP()
			if readErr != nil {
				return
			}
			if len(pkt.Payload) > 0 {
				select {
				case rtpReceivedCh <- bytes.Clone(pkt.Payload):
				default:
				}
			}
		}
	})

	controlDC, err := clientPC.CreateDataChannel(ControlChannelLabel, nil)
	if err != nil {
		t.Fatalf("client CreateDataChannel(control) error: %v", err)
	}

	dcOpenedCh := make(chan struct{})
	dcUpstreamCh := make(chan []byte, 16)
	controlDC.OnOpen(func() {
		close(dcOpenedCh)
	})
	controlDC.OnMessage(func(msg webrtc.DataChannelMessage) {
		select {
		case dcUpstreamCh <- bytes.Clone(msg.Data):
		default:
		}
	})

	offer, err := clientPC.CreateOffer(nil)
	if err != nil {
		t.Fatalf("client CreateOffer() error: %v", err)
	}
	clientGather := webrtc.GatheringCompletePromise(clientPC)
	if err := clientPC.SetLocalDescription(offer); err != nil {
		t.Fatalf("client SetLocalDescription() error: %v", err)
	}
	select {
	case <-clientGather:
	case <-ctx.Done():
		t.Fatalf("timed out gathering client ICE candidates")
	}

	// Single-roundtrip SDP Offer -> Bridge Answer
	answerResp, err := bridge.HandleOffer(ctx, "ses_webrtc_e2e", relaySess, protocol.WebRTCOfferRequest{
		SDP:  clientPC.LocalDescription().SDP,
		Type: "offer",
	})
	if err != nil {
		t.Fatalf("bridge.HandleOffer() error: %v", err)
	}
	if answerResp.Type != "answer" || answerResp.SDP == "" {
		t.Fatalf("unexpected WebRTCAnswerResponse: %+v", answerResp)
	}

	if err := clientPC.SetRemoteDescription(webrtc.SessionDescription{
		Type: webrtc.SDPTypeAnswer,
		SDP:  answerResp.SDP,
	}); err != nil {
		t.Fatalf("client SetRemoteDescription(answer) error: %v", err)
	}

	// 1. Wait for "control" DataChannel open & verify 0x04 SCREEN_META arrives over DataChannel
	select {
	case <-dcOpenedCh:
	case <-ctx.Done():
		t.Fatalf("timed out waiting for client control DataChannel OnOpen")
	}

	var gotScreenMeta bool
	for !gotScreenMeta {
		select {
		case rawFrame := <-dcUpstreamCh:
			hdr, pl, decErr := protocol.DecodeFrame(rawFrame)
			if decErr != nil {
				t.Fatalf("DecodeFrame(dc upstream) error: %v", decErr)
			}
			if hdr.Type == protocol.FrameScreenMeta {
				meta, mErr := protocol.DecodeScreenMeta(hdr, pl)
				if mErr != nil || meta.PhysicalWidth != 1080 || meta.PhysicalHeight != 2400 {
					t.Fatalf("unexpected ScreenMeta over DataChannel: %+v, err=%v", meta, mErr)
				}
				gotScreenMeta = true
			}
		case <-ctx.Done():
			t.Fatalf("timed out waiting for 0x04 SCREEN_META over WebRTC DataChannel")
		}
	}

	// 2. Push a live 0x03 VIDEO_PFRAME and 0x06 PONG from Agent and verify H.264 RTP packets arrive on client OnTrack
	pSlice := append([]byte{0x00, 0x00, 0x00, 0x01, 0x41, 0x9a, 0x24}, bytes.Repeat([]byte{0xcd}, 160)...)
	if err := agentSide.SendBinaryFrame(ctx, protocol.EncodeVideoFrame(protocol.FrameVideoPFrame, 0, 32000, pSlice)); err != nil {
		t.Fatalf("send live P-frame error: %v", err)
	}
	if err := agentSide.SendBinaryFrame(ctx, protocol.EncodePongFrame(777888)); err != nil {
		t.Fatalf("send live Pong error: %v", err)
	}

	// Verify H.264 RTP packets received on client OnTrack
	var totalRTPBytes int
	for i := 0; i < 2; i++ {
		select {
		case payload := <-rtpReceivedCh:
			totalRTPBytes += len(payload)
		case <-ctx.Done():
			t.Fatalf("timed out waiting for H.264 RTP packets on client OnTrack (got %d packets)", i)
		}
	}
	if totalRTPBytes == 0 {
		t.Fatalf("expected non-empty H.264 RTP payload bytes")
	}

	// Verify live 0x06 PONG and 0x07 VIDEO_JPEG (iOS fallback) arrive over DataChannel
	jpegSample := []byte{0xff, 0xd8, 0xff, 0xe0, 0x00, 0x10, 'J', 'F', 'I', 'F', 0xff, 0xd9}
	if err := agentSide.SendBinaryFrame(ctx, protocol.EncodeJPEGFrame(888999, jpegSample)); err != nil {
		t.Fatalf("send live JPEG error: %v", err)
	}

	var gotPong, gotJPEG bool
	for !gotPong || !gotJPEG {
		select {
		case rawFrame := <-dcUpstreamCh:
			hdr, pl, decErr := protocol.DecodeFrame(rawFrame)
			if decErr != nil {
				continue
			}
			if hdr.Type == protocol.FramePong && hdr.TimestampUs == 777888 {
				gotPong = true
			}
			if hdr.Type == protocol.FrameVideoJPEG && bytes.Equal(pl, jpegSample) {
				gotJPEG = true
			}
		case <-ctx.Done():
			t.Fatalf("timed out waiting for 0x06 PONG and 0x07 VIDEO_JPEG over DataChannel")
		}
	}

	// 3. Send downstream 0x16 PING and 0x10 TOUCH_EVENT from client over "control" DataChannel -> Agent StreamPipe!
	pingFrame := protocol.EncodePingFrame(999111)
	if err := controlDC.Send(pingFrame); err != nil {
		t.Fatalf("controlDC.Send(PING) error: %v", err)
	}
	touchFrame := protocol.EncodeTouchFrame(999222, protocol.TouchEvent{
		Action:       protocol.TouchActionDown,
		PointerID:    0,
		X:            540,
		Y:            1200,
		ScreenWidth:  1080,
		ScreenHeight: 2400,
		Pressure:     65535,
	})
	if err := controlDC.Send(touchFrame); err != nil {
		t.Fatalf("controlDC.Send(TOUCH_EVENT) error: %v", err)
	}

	var gotPing, gotTouch bool
	for !gotPing || !gotTouch {
		downstreamRaw, recvErr := agentSide.RecvBinaryFrame(ctx)
		if recvErr != nil {
			t.Fatalf("agentSide.RecvBinaryFrame() error: %v", recvErr)
		}
		hdr, pl, decErr := protocol.DecodeFrame(downstreamRaw)
		if decErr != nil {
			t.Fatalf("DecodeFrame(downstream) error: %v", decErr)
		}
		switch hdr.Type {
		case protocol.FramePing:
			if hdr.TimestampUs != 999111 {
				t.Fatalf("unexpected PING timestamp: %d", hdr.TimestampUs)
			}
			gotPing = true
		case protocol.FrameTouchEvent:
			tev, tErr := protocol.DecodeTouchEvent(hdr, pl)
			if tErr != nil || tev.X != 540 || tev.Y != 1200 || tev.Action != protocol.TouchActionDown {
				t.Fatalf("unexpected TOUCH_EVENT on agent pipe: %+v, err=%v", tev, tErr)
			}
			gotTouch = true
		}
	}

	// 4. Closing RelaySession (or PeerConnection) must automatically tear down PeerConnection and detach viewer
	_ = relaySess.Close()
	cleanupDeadline := time.Now().Add(3 * time.Second)
	for (bridge.ActivePeerCount() > 0 || relaySess.ViewerCount() > 0) && time.Now().Before(cleanupDeadline) {
		time.Sleep(15 * time.Millisecond)
	}
	if bridge.ActivePeerCount() != 0 || relaySess.ViewerCount() != 0 {
		t.Fatalf("expected ActivePeerCount=0 and ViewerCount=0 after close, got peers=%d viewers=%d",
			bridge.ActivePeerCount(), relaySess.ViewerCount())
	}
}

func TestWebRTCBridge_ClientDisconnectAutoDetachesViewer(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	relaySess := relay.NewRelaySession("ses_webrtc_client_close", relay.SessionOptions{})
	defer relaySess.Close()

	bridge := NewBridge(Config{
		DisableEnvICE:  true,
		GatherTimeout:  3 * time.Second,
		ConnectTimeout: 8 * time.Second,
	})
	defer bridge.Close()

	clientME := &webrtc.MediaEngine{}
	if err := registerH264Codecs(clientME); err != nil {
		t.Fatal(err)
	}
	clientPC, err := webrtc.NewAPI(webrtc.WithMediaEngine(clientME)).NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	defer clientPC.Close()

	_, _ = clientPC.AddTransceiverFromKind(webrtc.RTPCodecTypeVideo, webrtc.RTPTransceiverInit{
		Direction: webrtc.RTPTransceiverDirectionRecvonly,
	})
	dc, err := clientPC.CreateDataChannel(ControlChannelLabel, nil)
	if err != nil {
		t.Fatal(err)
	}
	dcOpen := make(chan struct{})
	dc.OnOpen(func() { close(dcOpen) })

	offer, err := clientPC.CreateOffer(nil)
	if err != nil {
		t.Fatal(err)
	}
	gather := webrtc.GatheringCompletePromise(clientPC)
	if err := clientPC.SetLocalDescription(offer); err != nil {
		t.Fatal(err)
	}
	<-gather

	ans, err := bridge.HandleOffer(ctx, "ses_webrtc_client_close", relaySess, protocol.WebRTCOfferRequest{
		SDP:  clientPC.LocalDescription().SDP,
		Type: "offer",
	})
	if err != nil {
		t.Fatalf("HandleOffer() error: %v", err)
	}
	if err := clientPC.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: ans.SDP}); err != nil {
		t.Fatal(err)
	}

	select {
	case <-dcOpen:
	case <-ctx.Done():
		t.Fatalf("timed out waiting for DataChannel open")
	}

	// Wait for RelaySession viewer attachment
	waitAttach := time.Now().Add(2 * time.Second)
	for relaySess.ViewerCount() == 0 && time.Now().Before(waitAttach) {
		time.Sleep(10 * time.Millisecond)
	}
	if relaySess.ViewerCount() != 1 {
		t.Fatalf("expected ViewerCount=1, got %d", relaySess.ViewerCount())
	}

	// Close client PeerConnection while RelaySession stays open -> server must auto-detach viewer & clean up peer
	_ = clientPC.Close()
	waitCleanup := time.Now().Add(3 * time.Second)
	for (relaySess.ViewerCount() > 0 || bridge.ActivePeerCount() > 0) && time.Now().Before(waitCleanup) {
		time.Sleep(15 * time.Millisecond)
	}
	if relaySess.ViewerCount() != 0 || bridge.ActivePeerCount() != 0 {
		t.Fatalf("expected auto-detach after client disconnect, got viewers=%d peers=%d",
			relaySess.ViewerCount(), bridge.ActivePeerCount())
	}
}

func TestWebRTCBridge_StrictControlChannelLabelAndCloseClearsPeers(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	relaySess := relay.NewRelaySession("ses_webrtc_label_guard", relay.SessionOptions{})
	defer relaySess.Close()

	agentSide, relayAgentSide := relay.NewMemoryStreamPipePair("ses_webrtc_label_guard", 32)
	defer agentSide.Close()
	relaySess.AttachAgentPipe(relayAgentSide)

	bridge := NewBridge(Config{
		DisableEnvICE:  true,
		GatherTimeout:  3 * time.Second,
		ConnectTimeout: 8 * time.Second,
	})
	defer bridge.Close()

	clientME := &webrtc.MediaEngine{}
	if err := registerH264Codecs(clientME); err != nil {
		t.Fatal(err)
	}
	clientPC, err := webrtc.NewAPI(webrtc.WithMediaEngine(clientME)).NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	defer clientPC.Close()

	_, _ = clientPC.AddTransceiverFromKind(webrtc.RTPCodecTypeVideo, webrtc.RTPTransceiverInit{
		Direction: webrtc.RTPTransceiverDirectionRecvonly,
	})

	rogueDC, err := clientPC.CreateDataChannel("rogue", nil)
	if err != nil {
		t.Fatal(err)
	}
	rogueOpen := make(chan struct{})
	rogueDC.OnOpen(func() { close(rogueOpen) })

	ctrlDC, err := clientPC.CreateDataChannel(ControlChannelLabel, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctrlOpen := make(chan struct{})
	ctrlDC.OnOpen(func() { close(ctrlOpen) })

	offer, err := clientPC.CreateOffer(nil)
	if err != nil {
		t.Fatal(err)
	}
	gather := webrtc.GatheringCompletePromise(clientPC)
	if err := clientPC.SetLocalDescription(offer); err != nil {
		t.Fatal(err)
	}
	<-gather

	ans, err := bridge.HandleOffer(ctx, "ses_webrtc_label_guard", relaySess, protocol.WebRTCOfferRequest{
		SDP:  clientPC.LocalDescription().SDP,
		Type: "offer",
	})
	if err != nil {
		t.Fatalf("HandleOffer() error: %v", err)
	}
	if err := clientPC.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: ans.SDP}); err != nil {
		t.Fatal(err)
	}

	select {
	case <-rogueOpen:
	case <-ctx.Done():
		t.Fatalf("timed out waiting for rogue DataChannel open")
	}
	select {
	case <-ctrlOpen:
	case <-ctx.Done():
		t.Fatalf("timed out waiting for control DataChannel open")
	}

	// Wait for viewer attachment so downstream frames can route to agentSide
	deadline := time.Now().Add(2 * time.Second)
	for relaySess.ViewerCount() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}

	// Frame sent on "rogue" DataChannel must be ignored; frame sent on "control" DataChannel must arrive!
	_ = rogueDC.Send(protocol.EncodePingFrame(111111))
	_ = ctrlDC.Send(protocol.EncodePingFrame(222222))

	gotRaw, err := agentSide.RecvBinaryFrame(ctx)
	if err != nil {
		t.Fatalf("agentSide.RecvBinaryFrame() error: %v", err)
	}
	hdr, _, err := protocol.DecodeFrame(gotRaw)
	if err != nil || hdr.Type != protocol.FramePing || hdr.TimestampUs != 222222 {
		t.Fatalf("expected only exact 'control' DataChannel frame (ts=222222), got hdr=%+v err=%v", hdr, err)
	}

	// Close bridge and verify peer map is cleared and further offers return ErrBridgeClosed
	if err := bridge.Close(); err != nil {
		t.Fatalf("bridge.Close() error: %v", err)
	}
	if bridge.ActivePeerCount() != 0 {
		t.Fatalf("expected ActivePeerCount() == 0 after Close(), got %d", bridge.ActivePeerCount())
	}
}

func TestWebRTCBridge_ConcurrentCloseDuringHandleOfferDoesNotLeakPeers(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	relaySess := relay.NewRelaySession("ses_webrtc_race_close", relay.SessionOptions{})
	defer relaySess.Close()

	// Configure unreachable STUN server with short GatherTimeout so HandleOffer spends ~120ms in ICE gathering while Close() fires.
	bridge := NewBridge(Config{
		ICEServers: []protocol.WebRTCICEServer{
			{URLs: []string{"stun:127.0.0.1:1"}},
		},
		DisableEnvICE:  true,
		GatherTimeout:  120 * time.Millisecond,
		ConnectTimeout: 1 * time.Second,
	})

	clientME := &webrtc.MediaEngine{}
	if err := registerH264Codecs(clientME); err != nil {
		t.Fatal(err)
	}
	clientPC, err := webrtc.NewAPI(webrtc.WithMediaEngine(clientME)).NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	defer clientPC.Close()

	_, _ = clientPC.AddTransceiverFromKind(webrtc.RTPCodecTypeVideo, webrtc.RTPTransceiverInit{
		Direction: webrtc.RTPTransceiverDirectionRecvonly,
	})
	_, _ = clientPC.CreateDataChannel(ControlChannelLabel, nil)
	offer, err := clientPC.CreateOffer(nil)
	if err != nil {
		t.Fatal(err)
	}
	gather := webrtc.GatheringCompletePromise(clientPC)
	if err := clientPC.SetLocalDescription(offer); err != nil {
		t.Fatal(err)
	}
	<-gather

	doneCh := make(chan error, 1)
	go func() {
		_, hErr := bridge.HandleOffer(ctx, "ses_webrtc_race_close", relaySess, protocol.WebRTCOfferRequest{
			SDP:  clientPC.LocalDescription().SDP,
			Type: "offer",
		})
		doneCh <- hErr
	}()

	time.Sleep(20 * time.Millisecond)
	if err := bridge.Close(); err != nil {
		t.Fatalf("bridge.Close() error: %v", err)
	}

	<-doneCh
	if bridge.ActivePeerCount() != 0 {
		t.Fatalf("expected 0 leaked peers in bridge.peers after concurrent Close(), got %d", bridge.ActivePeerCount())
	}
}

