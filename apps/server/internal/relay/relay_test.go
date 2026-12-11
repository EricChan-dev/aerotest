package relay

import (
	"bytes"
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/EricChan-dev/aerotest/apps/agent/pkg/agentcore"
	"github.com/EricChan-dev/aerotest/apps/server/internal/hub"
	"github.com/EricChan-dev/aerotest/apps/server/internal/store"
	"github.com/EricChan-dev/aerotest/packages/protocol"
	"github.com/coder/websocket"
)

func TestRelaySession_GOPCacheReplayOrderResetCapAndBufferCopySafety(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	sess := NewRelaySession("ses_gop_1", SessionOptions{})
	defer sess.Close()

	agentPipe, serverAgentSide := NewMemoryStreamPipePair("ses_gop_1", 128)
	sess.AttachAgentPipe(serverAgentSide)

	// Send frames from a single reused buffer and immediately overwrite it after SendBinaryFrame
	sendAndCorruptCallerBuf := func(raw []byte) {
		t.Helper()
		reused := make([]byte, len(raw))
		copy(reused, raw)
		if err := agentPipe.SendBinaryFrame(ctx, reused); err != nil {
			t.Fatalf("agentPipe.SendBinaryFrame: %v", err)
		}
		for i := range reused {
			reused[i] ^= 0xFF
		}
	}

	wantMeta := protocol.EncodeScreenMetaFrame(100, protocol.ScreenMeta{
		Rotation:       0,
		CodedWidth:     288,
		CodedHeight:    720,
		PhysicalWidth:  576,
		PhysicalHeight: 1440,
	})
	wantConfig := protocol.EncodeVideoFrame(protocol.FrameVideoConfig, 0, 101, []byte{0x00, 0x00, 0x00, 0x01, 0x67, 0x42, 0x00, 0x1f})
	wantKF1 := protocol.EncodeVideoFrame(protocol.FrameVideoKeyframe, 1, 1000, []byte("IDR_KEYFRAME_1"))
	wantP1 := protocol.EncodeVideoFrame(protocol.FrameVideoPFrame, 0, 2000, []byte("PFRAME_1"))
	wantP2 := protocol.EncodeVideoFrame(protocol.FrameVideoPFrame, 0, 3000, []byte("PFRAME_2"))

	sendAndCorruptCallerBuf(wantMeta)
	sendAndCorruptCallerBuf(wantConfig)
	sendAndCorruptCallerBuf(wantKF1)
	sendAndCorruptCallerBuf(wantP1)
	sendAndCorruptCallerBuf(wantP2)

	waitForCondition(t, time.Second, func() bool {
		return sess.CachedGOPFrameCount() == 3
	})

	// Attach Viewer #1 AFTER frames were already emitted -> must replay Meta -> Config -> KF1 -> P1 -> P2
	v1Client, v1Server := NewMemoryStreamPipePair("ses_gop_1", 128)
	defer v1Client.Close()
	go func() {
		_ = sess.AttachViewer(ctx, v1Server)
	}()

	expectedReplay := [][]byte{wantMeta, wantConfig, wantKF1, wantP1, wantP2}
	for idx, want := range expectedReplay {
		rCtx, rCancel := context.WithTimeout(ctx, time.Second)
		got, err := v1Client.RecvBinaryFrame(rCtx)
		rCancel()
		if err != nil {
			t.Fatalf("viewer1 recv replay[%d] error: %v", idx, err)
		}
		if !bytes.Equal(got, want) {
			t.Fatalf("viewer1 replay[%d] mismatch (corrupted or out of order): got %x, want %x", idx, got, want)
		}
	}

	// Emit KF2 + 65 P-frames -> GOP cache must reset on KF2 and cap at MaxGOPFrames (60: KF2 + 59 P-frames)
	wantKF2 := protocol.EncodeVideoFrame(protocol.FrameVideoKeyframe, 1, 10_000, []byte("IDR_KEYFRAME_2"))
	sendAndCorruptCallerBuf(wantKF2)
	for i := 0; i < 65; i++ {
		pf := protocol.EncodeVideoFrame(protocol.FrameVideoPFrame, 0, uint64(11_000+i), []byte{byte(i)})
		sendAndCorruptCallerBuf(pf)
	}

	// Drain live frames on Viewer #1 to verify live delivery of all 66 frames
	for i := 0; i < 66; i++ {
		rCtx, rCancel := context.WithTimeout(ctx, time.Second)
		if _, err := v1Client.RecvBinaryFrame(rCtx); err != nil {
			rCancel()
			t.Fatalf("viewer1 live frame %d error: %v", i, err)
		}
		rCancel()
	}

	if gotCount := sess.CachedGOPFrameCount(); gotCount != MaxGOPFrames {
		t.Fatalf("CachedGOPFrameCount() = %d, want %d (60 frame cap)", gotCount, MaxGOPFrames)
	}

	v2Client, v2Server := NewMemoryStreamPipePair("ses_gop_1", 128)
	defer v2Client.Close()
	go func() {
		_ = sess.AttachViewer(ctx, v2Server)
	}()

	// Viewer #2 receives Meta, Config, KF2, followed by 59 P-frames (total 62 frames)
	for i := 0; i < 2+MaxGOPFrames; i++ {
		rCtx, rCancel := context.WithTimeout(ctx, time.Second)
		got, err := v2Client.RecvBinaryFrame(rCtx)
		rCancel()
		if err != nil {
			t.Fatalf("viewer2 replay[%d] error: %v", i, err)
		}
		if i == 2 && !bytes.Equal(got, wantKF2) {
			t.Fatalf("viewer2 replay[2] should be KF2, got %x", got)
		}
	}

	// Verify 2 MiB byte cap on GOP cache: KF3 (1.2 MiB) + BigP1 (0.7 MiB) = 1.9 MiB fits; BigP2 (0.5 MiB) exceeds 2 MiB
	bigKF3 := protocol.EncodeVideoFrame(protocol.FrameVideoKeyframe, 1, 50_000, bytes.Repeat([]byte{0xAA}, 1200*1024))
	bigP1 := protocol.EncodeVideoFrame(protocol.FrameVideoPFrame, 0, 51_000, bytes.Repeat([]byte{0xBB}, 700*1024))
	bigP2 := protocol.EncodeVideoFrame(protocol.FrameVideoPFrame, 0, 52_000, bytes.Repeat([]byte{0xCC}, 500*1024))
	if err := agentPipe.SendBinaryFrame(ctx, bigKF3); err != nil {
		t.Fatalf("send bigKF3: %v", err)
	}
	if err := agentPipe.SendBinaryFrame(ctx, bigP1); err != nil {
		t.Fatalf("send bigP1: %v", err)
	}
	if err := agentPipe.SendBinaryFrame(ctx, bigP2); err != nil {
		t.Fatalf("send bigP2: %v", err)
	}

	// Wait until Viewer #1 receives bigP2 so we know RelaySession processed all 3 frames
	for {
		rCtx, rCancel := context.WithTimeout(ctx, time.Second)
		f, err := v1Client.RecvBinaryFrame(rCtx)
		rCancel()
		if err != nil {
			t.Fatalf("drain big frames on viewer1: %v", err)
		}
		hdr, _, _ := protocol.DecodeFrame(f)
		if hdr.TimestampUs == 52_000 {
			break
		}
	}

	if gotCount := sess.CachedGOPFrameCount(); gotCount != 2 {
		t.Fatalf("CachedGOPFrameCount() after >2MiB GOP = %d, want 2 (KF3 + BigP1 only)", gotCount)
	}
}

func TestRelaySession_SlowConsumerDrainsStalePFramesOnNewKeyframe(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Use ViewerQueueSize=6 and unbuffered viewer pipe so slow consumer immediately fills viewer.sendCh
	sess := NewRelaySession("ses_slow", SessionOptions{
		ViewerQueueSize: 6,
	})
	defer sess.Close()

	// Block viewer pipe's SendBinaryFrame until releaseViewerGate is closed
	releaseViewerGate := make(chan struct{})
	deliveredCh := make(chan []byte, 32)
	blockingViewerPipe := &gatedViewerPipe{
		sessionID: "ses_slow",
		gate:      releaseViewerGate,
		outCh:     deliveredCh,
		blockInCh: make(chan struct{}),
	}

	go func() {
		_ = sess.AttachViewer(ctx, blockingViewerPipe)
	}()

	waitForCondition(t, time.Second, func() bool {
		return sess.ViewerCount() == 1
	})

	// Push KF1 (pts=1000) + 12 stale P-frames (pts=1001..1012), overflowing queue=6, then push fresh KF2 (pts=9000)
	sess.IngestUpstreamFrame(protocol.EncodeScreenMetaFrame(10, protocol.ScreenMeta{
		CodedWidth: 576, CodedHeight: 1440, PhysicalWidth: 576, PhysicalHeight: 1440,
	}))
	sess.IngestUpstreamFrame(protocol.EncodeVideoFrame(protocol.FrameVideoConfig, 0, 11, []byte{0x00, 0x00, 0x00, 0x01, 0x67}))
	sess.IngestUpstreamFrame(protocol.EncodeVideoFrame(protocol.FrameVideoKeyframe, 1, 1000, []byte("OLD_KF1")))
	for i := 1; i <= 12; i++ {
		sess.IngestUpstreamFrame(protocol.EncodeVideoFrame(protocol.FrameVideoPFrame, 0, uint64(1000+i), []byte("STALE_P")))
	}
	sess.IngestUpstreamFrame(protocol.EncodeVideoFrame(protocol.FrameVideoKeyframe, 1, 9000, []byte("FRESH_KF2")))
	sess.IngestUpstreamFrame(protocol.EncodeVideoFrame(protocol.FrameVideoPFrame, 0, 9001, []byte("FRESH_P1")))

	// Unblock slow viewer and inspect received frames
	close(releaseViewerGate)

	var gotTypes []protocol.FrameType
	var sawFreshKF2 bool
	var stalePAfterMeta int

	deadline := time.After(2 * time.Second)
	for !sawFreshKF2 {
		select {
		case raw := <-deliveredCh:
			hdr, _, err := protocol.DecodeFrame(raw)
			if err != nil {
				t.Fatalf("DecodeFrame: %v", err)
			}
			gotTypes = append(gotTypes, hdr.Type)
			if hdr.Type == protocol.FrameVideoPFrame && hdr.TimestampUs < 9000 {
				stalePAfterMeta++
			}
			if hdr.Type == protocol.FrameVideoKeyframe && hdr.TimestampUs == 9000 {
				sawFreshKF2 = true
			}
		case <-deadline:
			t.Fatalf("timed out waiting for FRESH_KF2 (pts=9000); received frame types so far: %v", gotTypes)
		}
	}

	if stalePAfterMeta > 1 {
		t.Fatalf("expected queued stale P-frames to be drained on FRESH_KF2, but viewer received %d stale P-frames", stalePAfterMeta)
	}
}

func TestRelaySession_TruncatedGOPSkipsDiscontinuousPostAttachPFramesUntilNextKeyframe(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	sess := NewRelaySession("ses_trunc_gop", SessionOptions{})
	defer sess.Close()

	wantMeta := protocol.EncodeScreenMetaFrame(10, protocol.ScreenMeta{
		CodedWidth: 576, CodedHeight: 1440, PhysicalWidth: 576, PhysicalHeight: 1440,
	})
	wantConfig := protocol.EncodeVideoFrame(protocol.FrameVideoConfig, 0, 11, []byte{0x00, 0x00, 0x00, 0x01, 0x67, 0x42, 0xc0, 0x1f})
	wantKF1 := protocol.EncodeVideoFrame(protocol.FrameVideoKeyframe, 1, 1000, []byte("KF1"))

	sess.IngestUpstreamFrame(wantMeta)
	sess.IngestUpstreamFrame(wantConfig)
	sess.IngestUpstreamFrame(wantKF1)

	// Emit 64 P-frames (total 65 frames in GOP > MaxGOPFrames=60 -> gopComplete becomes false)
	for i := 1; i <= 64; i++ {
		sess.IngestUpstreamFrame(protocol.EncodeVideoFrame(protocol.FrameVideoPFrame, 0, uint64(1000+i), []byte{byte(i)}))
	}

	if got := sess.CachedGOPFrameCount(); got != MaxGOPFrames {
		t.Fatalf("CachedGOPFrameCount() = %d, want %d", got, MaxGOPFrames)
	}

	vClient, vServer := NewMemoryStreamPipePair("ses_trunc_gop", 128)
	defer vClient.Close()
	go func() {
		_ = sess.AttachViewer(ctx, vServer)
	}()

	waitForCondition(t, time.Second, func() bool {
		return sess.ViewerCount() == 1
	})

	// Drain the 2 + 60 replayed frames (Meta, Config, KF1, P1..P59)
	for i := 0; i < 2+MaxGOPFrames; i++ {
		rCtx, rCancel := context.WithTimeout(ctx, time.Second)
		got, err := vClient.RecvBinaryFrame(rCtx)
		rCancel()
		if err != nil {
			t.Fatalf("recv replay[%d]: %v", i, err)
		}
		if i == 2 && !bytes.Equal(got, wantKF1) {
			t.Fatalf("replay[2] should be KF1")
		}
	}

	// Emit discontinuous mid-GOP P-frames P65 & P66 (PTS 1065, 1066) -> MUST be skipped!
	sess.IngestUpstreamFrame(protocol.EncodeVideoFrame(protocol.FrameVideoPFrame, 0, 1065, []byte("DISCONTINUOUS_P65")))
	sess.IngestUpstreamFrame(protocol.EncodeVideoFrame(protocol.FrameVideoPFrame, 0, 1066, []byte("DISCONTINUOUS_P66")))

	// Non-video frames (e.g. PONG) must still pass through immediately while dropping discontinuous P-frames
	wantPong := protocol.EncodePongFrame(7777)
	sess.IngestUpstreamFrame(wantPong)

	// Next IDR keyframe KF2 + its continuous P-frame KF2_P1 -> MUST resume normal delivery!
	wantKF2 := protocol.EncodeVideoFrame(protocol.FrameVideoKeyframe, 1, 2000, []byte("KF2"))
	wantKF2P1 := protocol.EncodeVideoFrame(protocol.FrameVideoPFrame, 0, 2001, []byte("KF2_P1"))
	sess.IngestUpstreamFrame(wantKF2)
	sess.IngestUpstreamFrame(wantKF2P1)

	expectedPostAttach := [][]byte{wantPong, wantKF2, wantKF2P1}
	for idx, want := range expectedPostAttach {
		rCtx, rCancel := context.WithTimeout(ctx, time.Second)
		got, err := vClient.RecvBinaryFrame(rCtx)
		rCancel()
		if err != nil {
			t.Fatalf("recv post-attach[%d]: %v", idx, err)
		}
		if !bytes.Equal(got, want) {
			hdr, _, _ := protocol.DecodeFrame(got)
			t.Fatalf("post-attach[%d] unexpected frame (type=0x%02x pts=%d), discontinuous P-frame leaked!", idx, hdr.Type, hdr.TimestampUs)
		}
	}
}

func TestRelaySession_SlowConsumerPreservesStrictFIFOMetadataAndControlOrder(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	sess := NewRelaySession("ses_fifo", SessionOptions{
		ViewerQueueSize: 8,
	})
	defer sess.Close()

	releaseGate := make(chan struct{})
	writerBlocked := make(chan struct{})
	deliveredCh := make(chan []byte, 64)
	viewerPipe := &gatedViewerPipe{
		sessionID: "ses_fifo",
		gate:      releaseGate,
		blockedCh: writerBlocked,
		outCh:     deliveredCh,
		blockInCh: make(chan struct{}),
	}

	go func() {
		_ = sess.AttachViewer(ctx, viewerPipe)
	}()
	waitForCondition(t, time.Second, func() bool {
		return sess.ViewerCount() == 1
	})

	meta1 := protocol.EncodeScreenMetaFrame(100, protocol.ScreenMeta{CodedWidth: 576, CodedHeight: 1440, PhysicalWidth: 576, PhysicalHeight: 1440})
	cfg1 := protocol.EncodeVideoFrame(protocol.FrameVideoConfig, 0, 101, []byte{0, 0, 0, 1, 0x67, 0x42, 0x00, 0x1e})
	clip1 := protocol.EncodeClipboardEventFrame(102, "first-clip")
	pong1 := protocol.EncodePongFrame(103)
	meta2 := protocol.EncodeScreenMetaFrame(200, protocol.ScreenMeta{Rotation: 90, CodedWidth: 1440, CodedHeight: 576, PhysicalWidth: 576, PhysicalHeight: 1440})
	cfg2 := protocol.EncodeVideoFrame(protocol.FrameVideoConfig, 90, 201, []byte{0, 0, 0, 1, 0x67, 0x42, 0x00, 0x1f})
	pong2 := protocol.EncodePongFrame(202)
	kfFinal := protocol.EncodeVideoFrame(protocol.FrameVideoKeyframe, 1, 300, []byte("FINAL_IDR"))
	pFinal := protocol.EncodeVideoFrame(protocol.FrameVideoPFrame, 0, 301, []byte("FINAL_P1"))

	// Ingest meta1 and deterministically wait until viewer writer pops it and blocks on releaseGate
	sess.IngestUpstreamFrame(meta1)
	select {
	case <-writerBlocked:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for viewer writer to block on meta1")
	}
	sess.IngestUpstreamFrame(cfg1)
	sess.IngestUpstreamFrame(protocol.EncodeVideoFrame(protocol.FrameVideoKeyframe, 1, 110, []byte("OLD_KF1")))
	for i := 0; i < 10; i++ {
		sess.IngestUpstreamFrame(protocol.EncodeVideoFrame(protocol.FrameVideoPFrame, 0, uint64(111+i), []byte("OLD_P")))
	}
	sess.IngestUpstreamFrame(clip1)
	sess.IngestUpstreamFrame(pong1)
	sess.IngestUpstreamFrame(protocol.EncodeVideoFrame(protocol.FrameVideoKeyframe, 1, 150, []byte("MID_KF")))
	for i := 0; i < 10; i++ {
		sess.IngestUpstreamFrame(protocol.EncodeVideoFrame(protocol.FrameVideoPFrame, 0, uint64(151+i), []byte("MID_P")))
	}
	sess.IngestUpstreamFrame(meta2)
	sess.IngestUpstreamFrame(cfg2)
	sess.IngestUpstreamFrame(pong2)
	sess.IngestUpstreamFrame(kfFinal)
	sess.IngestUpstreamFrame(pFinal)

	close(releaseGate)

	wantStrictSequence := [][]byte{meta1, cfg1, clip1, pong1, meta2, cfg2, pong2, kfFinal, pFinal}
	for idx, want := range wantStrictSequence {
		select {
		case got := <-deliveredCh:
			if !bytes.Equal(got, want) {
				gotHdr, _, _ := protocol.DecodeFrame(got)
				wantHdr, _, _ := protocol.DecodeFrame(want)
				t.Fatalf("FIFO frame[%d] mismatch: got (type=0x%02x ts=%d), want (type=0x%02x ts=%d)",
					idx, gotHdr.Type, gotHdr.TimestampUs, wantHdr.Type, wantHdr.TimestampUs)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("timed out waiting for FIFO frame[%d]", idx)
		}
	}
}

func TestRelayManager_ServeAgentStreamDoesNotRecreateZombieSessionAndNilsAgentPipe(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	mgr := NewManager(ManagerConfig{})
	defer mgr.Close()

	// ServeAgentStream on non-existent / already-closed session must return ErrSessionNotFound without creating zombie
	sess := mgr.GetOrCreateSession("ses_zombie_check")
	mgr.CloseSession("ses_zombie_check")

	agentClient, agentServer := NewMemoryStreamPipePair("ses_zombie_check", 8)
	defer agentClient.Close()

	err := mgr.ServeAgentStream(ctx, "ses_zombie_check", agentServer)
	if !errors.Is(err, ErrSessionNotFound) {
		t.Fatalf("ServeAgentStream after CloseSession = %v, want ErrSessionNotFound", err)
	}
	if _, exists := mgr.GetSession("ses_zombie_check"); exists {
		t.Fatal("ServeAgentStream recreated a zombie RelaySession after CloseSession!")
	}
	_ = sess

	// Verify s.agentPipe is nilled out when runAgentReadLoop exits
	liveSess := mgr.GetOrCreateSession("ses_pipe_cleanup")
	aClient, aServer := NewMemoryStreamPipePair("ses_pipe_cleanup", 8)
	doneCh := make(chan error, 1)
	go func() {
		doneCh <- mgr.ServeAgentStream(ctx, "ses_pipe_cleanup", aServer)
	}()

	waitForCondition(t, time.Second, func() bool {
		liveSess.mu.Lock()
		defer liveSess.mu.Unlock()
		return liveSess.agentPipe != nil
	})

	_ = aClient.Close()
	select {
	case <-doneCh:
	case <-time.After(time.Second):
		t.Fatal("ServeAgentStream did not return after agent pipe closed")
	}

	liveSess.mu.Lock()
	remPipe := liveSess.agentPipe
	liveSess.mu.Unlock()
	if remPipe != nil {
		t.Fatal("expected RelaySession.agentPipe to be nil after agent read loop exited")
	}
}

func TestRelaySession_DownstreamControlForwardingAndLeaseTouch(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var touches atomic.Int32
	sess := NewRelaySession("ses_ctrl", SessionOptions{
		OnActivity: func(sessionID string) {
			if sessionID == "ses_ctrl" {
				touches.Add(1)
			}
		},
	})
	defer sess.Close()

	agentClient, agentServer := NewMemoryStreamPipePair("ses_ctrl", 32)
	defer agentClient.Close()
	sess.AttachAgentPipe(agentServer)

	viewerClient, viewerServer := NewMemoryStreamPipePair("ses_ctrl", 32)
	defer viewerClient.Close()
	go func() {
		_ = sess.AttachViewer(ctx, viewerServer)
	}()

	waitForCondition(t, time.Second, func() bool {
		return sess.ViewerCount() == 1
	})

	// Bogus upstream frame sent by viewer (0x02) must NOT be forwarded downstream to Agent
	bogusUpstream := protocol.EncodeVideoFrame(protocol.FrameVideoKeyframe, 1, 99, []byte("fake"))
	if err := viewerClient.SendBinaryFrame(ctx, bogusUpstream); err != nil {
		t.Fatalf("send bogus frame: %v", err)
	}

	touchFrame := protocol.EncodeTouchFrame(555, protocol.TouchEvent{
		Action:       protocol.TouchActionDown,
		PointerID:    1,
		X:            100,
		Y:            200,
		ScreenWidth:  576,
		ScreenHeight: 1440,
		Pressure:     65535,
	})
	pingFrame := protocol.EncodePingFrame(777)

	if err := viewerClient.SendBinaryFrame(ctx, touchFrame); err != nil {
		t.Fatalf("send touchFrame: %v", err)
	}
	if err := viewerClient.SendBinaryFrame(ctx, pingFrame); err != nil {
		t.Fatalf("send pingFrame: %v", err)
	}

	rCtx, rCancel := context.WithTimeout(ctx, time.Second)
	got1, err := agentClient.RecvBinaryFrame(rCtx)
	rCancel()
	if err != nil || !bytes.Equal(got1, touchFrame) {
		t.Fatalf("agent recv #1 = %x, err=%v; want touchFrame", got1, err)
	}

	rCtx2, rCancel2 := context.WithTimeout(ctx, time.Second)
	got2, err := agentClient.RecvBinaryFrame(rCtx2)
	rCancel2()
	if err != nil || !bytes.Equal(got2, pingFrame) {
		t.Fatalf("agent recv #2 = %x, err=%v; want pingFrame", got2, err)
	}

	// attach touch + 2 valid downstream frames >= 3 touches
	if touches.Load() < 2 {
		t.Fatalf("expected OnActivity lease touches >= 2, got %d", touches.Load())
	}
}

func TestLocalMemoryBridge_EndToEndWithAgentCoreRuntimeAndHub(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	st, err := store.OpenSQLite(filepath.Join(t.TempDir(), "e2e-membridge.db"))
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	defer st.Close()

	h, err := hub.NewHub(ctx, hub.Config{Store: st})
	if err != nil {
		t.Fatalf("NewHub: %v", err)
	}

	mgr := NewManager(ManagerConfig{
		OnActivity: func(sessionID string) {
			h.TouchLease(sessionID)
		},
		OnViewerChange: func(sessionID string, viewers int) {
			h.SetViewerAttached(sessionID, viewers > 0)
		},
	})
	defer mgr.Close()

	h.SetOnLeaseEvicted(func(ev hub.EvictedLease) {
		mgr.CloseSession(ev.Session.SessionID)
	})

	bridge := NewLocalMemoryBridge(h, mgr)

	fakeADB := newFakeMemoryADB()
	rt, err := agentcore.NewRuntime(agentcore.Config{
		AgentID:            "local-agent",
		AgentName:          "Embedded Test Agent",
		Embedded:           true,
		Bridge:             bridge,
		ADB:                fakeADB,
		SessionStarter:     startFakeInMemorySession,
		TrackRetryInterval: 50 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("agentcore.NewRuntime: %v", err)
	}

	rtDone := make(chan error, 1)
	go func() {
		rtDone <- rt.Run(ctx)
	}()

	// 1. Wait for embedded agentcore to register Qin2Pro1911000823 in Hub as IDLE
	waitForCondition(t, 2*time.Second, func() bool {
		d, ok := h.GetDevice(protocol.DefaultWorkspaceID, "Qin2Pro1911000823")
		return ok && d.State == protocol.DeviceStateIdle && d.Width == 576 && d.Height == 1440
	})

	// 2. Acquire CAS lease & dispatch session.start through LocalMemoryBridge ControlSender
	sessRec, sendCtrl, err := h.AcquireLease(ctx, hub.AcquireLeaseReq{
		Serial:        "Qin2Pro1911000823",
		OwnerUserID:   "local",
		OwnerName:     "Local Developer",
		QualityPreset: protocol.QualityHD,
	})
	if err != nil {
		t.Fatalf("AcquireLease: %v", err)
	}

	_ = mgr.GetOrCreateSession(sessRec.SessionID)

	startEnv, err := protocol.NewControlEnvelope(protocol.CtrlSessionStart, "req_start_1", time.Now().UnixMilli(), protocol.SessionStartPayload{
		SessionID: sessRec.SessionID,
		Serial:    sessRec.Serial,
		MaxSize:   sessRec.Quality.MaxSize,
		BitRate:   sessRec.Quality.BitRate,
		MaxFPS:    sessRec.Quality.MaxFPS,
	})
	if err != nil {
		t.Fatalf("NewControlEnvelope: %v", err)
	}

	ack, err := sendCtrl(ctx, startEnv)
	if err != nil || !ack.OK {
		t.Fatalf("sendCtrl(session.start) ack=%+v, err=%v", ack, err)
	}

	// 3. Attach Web viewer via protocol.StreamTransport interface -> instant GOP replay + PING/PONG round-trip!
	var transport protocol.StreamTransport = mgr
	if transport.Name() == "" {
		t.Fatal("StreamTransport.Name() must not be empty")
	}

	viewerClient, viewerServer := NewMemoryStreamPipePair(sessRec.SessionID, 64)
	defer viewerClient.Close()
	go func() {
		_ = transport.AttachViewer(ctx, sessRec.SessionID, viewerServer)
	}()

	wantOrder := []protocol.FrameType{
		protocol.FrameScreenMeta,
		protocol.FrameVideoConfig,
		protocol.FrameVideoKeyframe,
	}
	for idx, wantType := range wantOrder {
		rCtx, rCancel := context.WithTimeout(ctx, 2*time.Second)
		raw, err := viewerClient.RecvBinaryFrame(rCtx)
		rCancel()
		if err != nil {
			t.Fatalf("viewer recv[%d] error: %v", idx, err)
		}
		hdr, _, err := protocol.DecodeFrame(raw)
		if err != nil || hdr.Type != wantType {
			t.Fatalf("viewer frame[%d] type = 0x%02x (err=%v), want 0x%02x", idx, hdr.Type, err, wantType)
		}
	}

	// Send downstream PING -> fake session echoes PONG back through LocalMemoryBridge -> RelaySession -> viewer!
	if err := viewerClient.SendBinaryFrame(ctx, protocol.EncodePingFrame(123456)); err != nil {
		t.Fatalf("viewer send PING: %v", err)
	}

	rCtx, rCancel := context.WithTimeout(ctx, 2*time.Second)
	pongRaw, err := viewerClient.RecvBinaryFrame(rCtx)
	rCancel()
	if err != nil {
		t.Fatalf("viewer recv PONG: %v", err)
	}
	pongHdr, _, err := protocol.DecodeFrame(pongRaw)
	if err != nil || pongHdr.Type != protocol.FramePong || pongHdr.TimestampUs != 123456 {
		t.Fatalf("unexpected PONG frame: hdr=%+v err=%v", pongHdr, err)
	}

	// 4. Stop session & shutdown runtime cleanly
	stopEnv, _ := protocol.NewControlEnvelope(protocol.CtrlSessionStop, "req_stop_1", time.Now().UnixMilli(), protocol.SessionStopPayload{
		SessionID: sessRec.SessionID,
	})
	if ack, err := sendCtrl(ctx, stopEnv); err != nil || !ack.OK {
		t.Fatalf("sendCtrl(session.stop) ack=%+v, err=%v", ack, err)
	}
	h.ReleaseLease(sessRec.Serial, sessRec.LeaseID)
	mgr.CloseSession(sessRec.SessionID)

	cancel()
	_ = rt.Close()
	select {
	case <-rtDone:
	case <-time.After(2 * time.Second):
		t.Fatal("agentcore.Runtime did not shut down cleanly")
	}
}

func TestWSStreamPipe_BinaryRelayOverWebSocket(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	mgr := NewManager(ManagerConfig{})
	defer mgr.Close()

	sess := mgr.GetOrCreateSession("ses_ws_1")
	wantMeta := protocol.EncodeScreenMetaFrame(42, protocol.ScreenMeta{
		CodedWidth: 576, CodedHeight: 1440, PhysicalWidth: 576, PhysicalHeight: 1440,
	})
	sess.IngestUpstreamFrame(wantMeta)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		pipe := NewWSStreamPipe("ses_ws_1", conn, 50*time.Millisecond)
		_ = mgr.AttachViewer(r.Context(), "ses_ws_1", pipe)
	}))
	defer srv.Close()

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http")
	clientConn, _, err := websocket.Dial(ctx, wsURL, nil)
	if err != nil {
		t.Fatalf("websocket.Dial: %v", err)
	}
	defer clientConn.Close(websocket.StatusNormalClosure, "")

	typ, got, err := clientConn.Read(ctx)
	if err != nil {
		t.Fatalf("clientConn.Read: %v", err)
	}
	if typ != websocket.MessageBinary || !bytes.Equal(got, wantMeta) {
		t.Fatalf("unexpected WS binary replay: typ=%v got=%x want=%x", typ, got, wantMeta)
	}
}

// --- Test Helpers ---

func waitForCondition(t *testing.T, timeout time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("timed out waiting for condition")
}

type gatedViewerPipe struct {
	sessionID   string
	gate        <-chan struct{}
	blockedCh   chan struct{}
	blockedOnce sync.Once
	outCh       chan<- []byte
	blockInCh   chan struct{}
	closeOnce   sync.Once
}

func (p *gatedViewerPipe) SessionID() string { return p.sessionID }

func (p *gatedViewerPipe) SendBinaryFrame(ctx context.Context, frame []byte) error {
	if p.blockedCh != nil {
		p.blockedOnce.Do(func() {
			close(p.blockedCh)
		})
	}
	select {
	case <-p.gate:
	case <-ctx.Done():
		return ctx.Err()
	case <-p.blockInCh:
		return net.ErrClosed
	}
	cp := append([]byte(nil), frame...)
	select {
	case p.outCh <- cp:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (p *gatedViewerPipe) RecvBinaryFrame(ctx context.Context) ([]byte, error) {
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-p.blockInCh:
		return nil, net.ErrClosed
	}
}

func (p *gatedViewerPipe) Close() error {
	p.closeOnce.Do(func() {
		close(p.blockInCh)
	})
	return nil
}

type fakeMemoryADB struct{}

func newFakeMemoryADB() *fakeMemoryADB { return &fakeMemoryADB{} }

func (f *fakeMemoryADB) ListDevices(_ context.Context) (map[string]string, error) {
	return map[string]string{"Qin2Pro1911000823": "device"}, nil
}

func (f *fakeMemoryADB) TrackDevices(ctx context.Context, onChange func(map[string]string)) error {
	if onChange != nil {
		onChange(map[string]string{"Qin2Pro1911000823": "device"})
	}
	<-ctx.Done()
	return nil
}

func (f *fakeMemoryADB) InspectDevice(_ context.Context, serial string) (protocol.DeviceSnapshot, error) {
	return protocol.DeviceSnapshot{
		Serial:         serial,
		WorkspaceID:    protocol.DefaultWorkspaceID,
		Brand:          "Qin",
		Model:          "Qin 2 Pro",
		AndroidVersion: "9",
		SDKInt:         28,
		ABI:            "arm64-v8a",
		Width:          576,
		Height:         1440,
		Battery:        88,
		State:          protocol.DeviceStateIdle,
	}, nil
}

func (f *fakeMemoryADB) ReadBattery(_ context.Context, _ string) (int, error) {
	return 88, nil
}

func (f *fakeMemoryADB) PushFile(_ context.Context, _, _, _ string, _ uint32) error { return nil }
func (f *fakeMemoryADB) ForwardLocalAbstract(_ context.Context, _ string, _ int, _ string) error {
	return nil
}
func (f *fakeMemoryADB) RemoveForward(_ context.Context, _ string, _ int) error { return nil }
func (f *fakeMemoryADB) OpenShellStream(_ context.Context, _, _ string) (net.Conn, error) {
	c1, c2 := net.Pipe()
	_ = c2.Close()
	return c1, nil
}

type fakeInMemorySession struct {
	id     string
	serial string
	pipe   protocol.StreamPipe
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

func startFakeInMemorySession(_ context.Context, params agentcore.SessionStartParams) (agentcore.ActiveSession, error) {
	sCtx, cancel := context.WithCancel(context.Background())
	s := &fakeInMemorySession{
		id:     params.SessionID,
		serial: params.Serial,
		pipe:   params.Pipe,
		cancel: cancel,
	}

	// Push initial ScreenMeta + SPS/PPS Config + IDR Keyframe synchronously so cache is warm
	_ = params.Pipe.SendBinaryFrame(sCtx, protocol.EncodeScreenMetaFrame(1, protocol.ScreenMeta{
		CodedWidth:     288,
		CodedHeight:    720,
		PhysicalWidth:  params.PhysicalWidth,
		PhysicalHeight: params.PhysicalHeight,
	}))
	_ = params.Pipe.SendBinaryFrame(sCtx, protocol.EncodeVideoFrame(protocol.FrameVideoConfig, 0, 2, []byte{0, 0, 0, 1, 0x67}))
	_ = params.Pipe.SendBinaryFrame(sCtx, protocol.EncodeVideoFrame(protocol.FrameVideoKeyframe, 1, 3, []byte{0, 0, 0, 1, 0x65}))

	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		for {
			raw, err := params.Pipe.RecvBinaryFrame(sCtx)
			if err != nil {
				return
			}
			hdr, _, decErr := protocol.DecodeFrame(raw)
			if decErr == nil && hdr.Type == protocol.FramePing {
				_ = params.Pipe.SendBinaryFrame(sCtx, protocol.EncodePongFrame(hdr.TimestampUs))
			}
		}
	}()
	return s, nil
}

func (s *fakeInMemorySession) ID() string     { return s.id }
func (s *fakeInMemorySession) Serial() string { return s.serial }
func (s *fakeInMemorySession) UpdateQuality(_ context.Context, _ protocol.QualityConfig) error {
	return nil
}
func (s *fakeInMemorySession) RequestKeyframe(_ context.Context) error { return nil }
func (s *fakeInMemorySession) Stop() error {
	s.cancel()
	_ = s.pipe.Close()
	s.wg.Wait()
	return nil
}

func TestRawStreamRelay_BidirectionalAndEmbeddedBridge(t *testing.T) {
	mgr := NewManager(ManagerConfig{})
	defer mgr.Close()

	if !IsRawStreamID("raw_shell_123") || IsRawStreamID("ses_video_123") {
		t.Fatal("unexpected IsRawStreamID classification")
	}

	h, err := hub.NewHub(context.Background(), hub.Config{})
	if err != nil {
		t.Fatal(err)
	}
	bridge := NewLocalMemoryBridge(h, mgr)
	defer bridge.Close()

	const streamID = "raw_shell_test_01"
	rawSess := mgr.GetOrCreateRawStream(streamID)

	agentPipe, err := bridge.OpenSessionStream(context.Background(), streamID)
	if err != nil {
		t.Fatalf("OpenSessionStream(%s) error: %v", streamID, err)
	}
	defer agentPipe.Close()

	// Send initial shell prompt from Agent BEFORE viewer attaches to ensure zero startup data loss!
	if err := agentPipe.SendBinaryFrame(context.Background(), []byte("s9863a:/ $ ")); err != nil {
		t.Fatalf("agent SendBinaryFrame error: %v", err)
	}

	viewerClient, viewerServer := NewMemoryStreamPipePair(streamID, 16)
	serveDone := make(chan error, 1)
	go func() {
		serveDone <- rawSess.ServeViewer(context.Background(), viewerServer)
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	prompt, err := viewerClient.RecvBinaryFrame(ctx)
	if err != nil || string(prompt) != "s9863a:/ $ " {
		t.Fatalf("viewer RecvBinaryFrame = %q, err=%v", string(prompt), err)
	}

	// Viewer writes command downstream -> Agent receives 1:1 raw bytes (not filtered by 0x10..0x17 video rules!)
	if err := viewerClient.SendBinaryFrame(ctx, []byte("echo aerotest_ok\n")); err != nil {
		t.Fatalf("viewer SendBinaryFrame error: %v", err)
	}
	cmdIn, err := agentPipe.RecvBinaryFrame(ctx)
	if err != nil || string(cmdIn) != "echo aerotest_ok\n" {
		t.Fatalf("agent RecvBinaryFrame = %q, err=%v", string(cmdIn), err)
	}

	// Closing viewer tears down ServeViewer promptly
	_ = viewerClient.Close()
	select {
	case <-serveDone:
	case <-time.After(2 * time.Second):
		t.Fatal("ServeViewer did not terminate after viewer closed")
	}
}

func TestManager_EvictDeviceRawStreams(t *testing.T) {
	mgr := NewManager(ManagerConfig{})
	defer mgr.Close()

	sAlice1 := mgr.GetOrCreateRawStreamWithOptions("raw_shell_a1", RawStreamOptions{
		Serial:      "DEV_A",
		OwnerUserID: "usr_alice",
	})
	_ = mgr.GetOrCreateRawStreamWithOptions("raw_logcat_b1", RawStreamOptions{
		Serial:      "DEV_A",
		OwnerUserID: "usr_bob",
	})
	sOtherDev := mgr.GetOrCreateRawStreamWithOptions("raw_shell_other", RawStreamOptions{
		Serial:      "DEV_B",
		OwnerUserID: "usr_bob",
	})

	if sAlice1.Serial() != "DEV_A" || sAlice1.OwnerUserID() != "usr_alice" {
		t.Fatalf("unexpected RawStreamSession metadata: serial=%q owner=%q", sAlice1.Serial(), sAlice1.OwnerUserID())
	}

	// Evict non-Alice raw streams on DEV_A -> only sBob1 should be evicted
	if n := mgr.EvictDeviceRawStreams("DEV_A", "usr_alice"); n != 1 {
		t.Fatalf("EvictDeviceRawStreams(DEV_A, usr_alice) = %d, want 1", n)
	}
	if _, ok := mgr.GetRawStream("raw_logcat_b1"); ok {
		t.Fatal("expected raw_logcat_b1 to be removed")
	}
	if _, ok := mgr.GetRawStream("raw_shell_a1"); !ok {
		t.Fatal("expected raw_shell_a1 (owner usr_alice) to remain active")
	}
	if _, ok := mgr.GetRawStream("raw_shell_other"); !ok {
		t.Fatal("expected raw_shell_other (DEV_B) to remain active")
	}

	// Evict all remaining raw streams on DEV_A (keepOwnerUserID == "")
	if n := mgr.EvictDeviceRawStreams("DEV_A", ""); n != 1 {
		t.Fatalf("EvictDeviceRawStreams(DEV_A, \"\") = %d, want 1", n)
	}
	if _, ok := mgr.GetRawStream("raw_shell_a1"); ok {
		t.Fatal("expected raw_shell_a1 to be evicted when keepOwnerUserID is empty")
	}
	if _, ok := mgr.GetRawStream("raw_shell_other"); !ok || sOtherDev.Serial() != "DEV_B" {
		t.Fatal("expected DEV_B stream to remain untouched")
	}
}

func TestRelaySession_JPEGFirstFrameReplayAndSlowConsumerDrop(t *testing.T) {
	sess := NewRelaySession("ses_ios_jpeg_1", SessionOptions{
		ViewerQueueSize: 4,
	})
	defer sess.Close()

	meta := protocol.EncodeScreenMetaFrame(100, protocol.ScreenMeta{
		CodedWidth:     750,
		CodedHeight:    1334,
		PhysicalWidth:  750,
		PhysicalHeight: 1334,
	})
	jpeg1 := protocol.EncodeJPEGFrame(200, []byte{0xff, 0xd8, 0x01, 0xff, 0xd9})
	jpeg2 := protocol.EncodeJPEGFrame(300, []byte{0xff, 0xd8, 0x02, 0xff, 0xd9})

	sess.IngestUpstreamFrame(meta)
	sess.IngestUpstreamFrame(jpeg1)
	sess.IngestUpstreamFrame(jpeg2)

	// 1. Late-joining viewer immediately receives lastScreenMeta + latest 0x07 JPEG frame (jpeg2, NOT stale jpeg1!)
	gate := make(chan struct{})
	close(gate)
	outCh := make(chan []byte, 32)
	vp := &gatedViewerPipe{
		sessionID: "ses_ios_jpeg_1",
		gate:      gate,
		outCh:     outCh,
		blockInCh: make(chan struct{}),
	}

	vCtx, vCancel := context.WithCancel(context.Background())
	defer vCancel()
	go func() {
		_ = sess.AttachViewer(vCtx, vp)
	}()

	waitForCondition(t, time.Second, func() bool { return sess.ViewerCount() == 1 })

	first := <-outCh
	second := <-outCh
	if !bytes.Equal(first, meta) {
		t.Fatalf("first replayed frame mismatch: got %x, want ScreenMeta", first)
	}
	if !bytes.Equal(second, jpeg2) {
		t.Fatalf("second replayed frame mismatch: got %x, want latest jpeg2 %x", second, jpeg2)
	}

	// 2. Slow consumer backpressure: pause viewer reads, flood 10 JPEG frames + 1 Pong, then ungate
	slowGate := make(chan struct{})
	slowOut := make(chan []byte, 32)
	slowVP := &gatedViewerPipe{
		sessionID: "ses_ios_jpeg_1",
		gate:      slowGate,
		outCh:     slowOut,
		blockInCh: make(chan struct{}),
	}
	slowCtx, slowCancel := context.WithCancel(context.Background())
	defer slowCancel()
	go func() {
		_ = sess.AttachViewer(slowCtx, slowVP)
	}()
	waitForCondition(t, time.Second, func() bool { return sess.ViewerCount() == 2 })

	pong := protocol.EncodePongFrame(9999)
	sess.IngestUpstreamFrame(pong)
	var lastJPEG []byte
	for i := 3; i <= 12; i++ {
		lastJPEG = protocol.EncodeJPEGFrame(uint64(i*100), []byte{0xff, 0xd8, byte(i), 0xff, 0xd9})
		sess.IngestUpstreamFrame(lastJPEG)
	}

	close(slowGate)
	waitForCondition(t, time.Second, func() bool { return len(slowOut) >= 3 })

	var sawPong, sawLatestJPEG bool
	for len(slowOut) > 0 {
		f := <-slowOut
		if bytes.Equal(f, pong) {
			sawPong = true
		}
		if bytes.Equal(f, lastJPEG) {
			sawLatestJPEG = true
		}
	}
	if !sawPong {
		t.Fatal("expected Pong control frame to survive slow-consumer JPEG dropping")
	}
	if !sawLatestJPEG {
		t.Fatal("expected newest self-contained 0x07 JPEG keyframe to be delivered after slow-consumer drop")
	}
}

func TestRelaySession_AudioConfigReplayAndSlowConsumerAudioDropPreservingFIFO(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// 1. Late-joining viewer replay: ScreenMeta -> VideoConfig -> AudioConfig -> GOP (and ScreenMeta -> AudioConfig when VideoConfig is nil)
	sessNoVideoCfg := NewRelaySession("ses_audio_only_meta", SessionOptions{})
	defer sessNoVideoCfg.Close()

	meta := protocol.EncodeScreenMetaFrame(10, protocol.ScreenMeta{
		CodedWidth: 540, CodedHeight: 1200, PhysicalWidth: 1080, PhysicalHeight: 2400,
	})
	audioCfg := protocol.EncodeAudioConfigFrame(11, protocol.AudioConfig{
		SampleRate: 48000,
		Channels:   2,
		Codec:      protocol.AudioCodecPCMS16LE,
	})
	jpegFrame := protocol.EncodeJPEGFrame(12, []byte{0xff, 0xd8, 0x01, 0xff, 0xd9})

	reusedBuf := bytes.Clone(audioCfg)
	sessNoVideoCfg.IngestUpstreamFrame(meta)
	sessNoVideoCfg.IngestUpstreamFrame(reusedBuf)
	for i := range reusedBuf {
		reusedBuf[i] ^= 0xff
	}
	sessNoVideoCfg.IngestUpstreamFrame(jpegFrame)

	v0Client, v0Server := NewMemoryStreamPipePair("ses_audio_only_meta", 32)
	defer v0Client.Close()
	go func() { _ = sessNoVideoCfg.AttachViewer(ctx, v0Server) }()

	for idx, want := range [][]byte{meta, audioCfg, jpegFrame} {
		rCtx, rCancel := context.WithTimeout(ctx, time.Second)
		got, err := v0Client.RecvBinaryFrame(rCtx)
		rCancel()
		if err != nil || !bytes.Equal(got, want) {
			t.Fatalf("no-videoConfig replay[%d] mismatch: err=%v got=%x want=%x", idx, err, got, want)
		}
	}

	// H.264 + Audio late-viewer replay: ScreenMeta -> VideoConfig -> AudioConfig -> KF -> P1, plus live 0x09 AudioPacket
	sess := NewRelaySession("ses_audio_h264", SessionOptions{})
	defer sess.Close()

	videoCfg := protocol.EncodeVideoFrame(protocol.FrameVideoConfig, 0, 20, []byte{0, 0, 0, 1, 0x67, 0x42, 0x00, 0x1e})
	kf1 := protocol.EncodeVideoFrame(protocol.FrameVideoKeyframe, 1, 1000, []byte("KF1"))
	p1 := protocol.EncodeVideoFrame(protocol.FrameVideoPFrame, 0, 2000, []byte("P1"))
	stalePreAttachAudio := protocol.EncodeAudioPacketFrame(1500, []byte("PRE_ATTACH_AUDIO_NOT_REPLAYED"))

	sess.IngestUpstreamFrame(meta)
	sess.IngestUpstreamFrame(videoCfg)
	sess.IngestUpstreamFrame(audioCfg)
	sess.IngestUpstreamFrame(kf1)
	sess.IngestUpstreamFrame(stalePreAttachAudio)
	sess.IngestUpstreamFrame(p1)

	v1Client, v1Server := NewMemoryStreamPipePair("ses_audio_h264", 64)
	defer v1Client.Close()
	go func() { _ = sess.AttachViewer(ctx, v1Server) }()
	waitForCondition(t, time.Second, func() bool { return sess.ViewerCount() == 1 })

	for idx, want := range [][]byte{meta, videoCfg, audioCfg, kf1, p1} {
		rCtx, rCancel := context.WithTimeout(ctx, time.Second)
		got, err := v1Client.RecvBinaryFrame(rCtx)
		rCancel()
		if err != nil || !bytes.Equal(got, want) {
			t.Fatalf("H.264+audio replay[%d] mismatch: err=%v got=%x want=%x", idx, err, got, want)
		}
	}

	liveAudio := protocol.EncodeAudioPacketFrame(3000, []byte("LIVE_PCM_STEREO"))
	sess.IngestUpstreamFrame(liveAudio)
	rCtx, rCancel := context.WithTimeout(ctx, time.Second)
	gotLiveAudio, err := v1Client.RecvBinaryFrame(rCtx)
	rCancel()
	if err != nil || !bytes.Equal(gotLiveAudio, liveAudio) {
		t.Fatalf("expected live 0x09 AudioPacket delivery, err=%v got=%x", err, gotLiveAudio)
	}

	// 2. Slow-consumer backpressure: 0x09 AudioPackets must be dropped/evicted under backpressure
	// while strictly preserving FIFO order of 0x04, 0x01, 0x08, 0x05, 0x06!
	slowSess := NewRelaySession("ses_audio_slow_fifo", SessionOptions{
		ViewerQueueSize: 10,
	})
	defer slowSess.Close()

	releaseGate := make(chan struct{})
	writerBlocked := make(chan struct{})
	deliveredCh := make(chan []byte, 64)
	slowPipe := &gatedViewerPipe{
		sessionID: "ses_audio_slow_fifo",
		gate:      releaseGate,
		blockedCh: writerBlocked,
		outCh:     deliveredCh,
		blockInCh: make(chan struct{}),
	}

	go func() { _ = slowSess.AttachViewer(ctx, slowPipe) }()
	waitForCondition(t, time.Second, func() bool { return slowSess.ViewerCount() == 1 })

	meta1 := protocol.EncodeScreenMetaFrame(100, protocol.ScreenMeta{CodedWidth: 540, CodedHeight: 1200, PhysicalWidth: 1080, PhysicalHeight: 2400})
	vCfg1 := protocol.EncodeVideoFrame(protocol.FrameVideoConfig, 0, 101, []byte{0, 0, 0, 1, 0x67, 0x42, 0x00, 0x1e})
	aCfg1 := protocol.EncodeAudioConfigFrame(102, protocol.AudioConfig{SampleRate: 48000, Channels: 2, Codec: protocol.AudioCodecPCMS16LE})
	clip1 := protocol.EncodeClipboardEventFrame(103, "clip-before-overflow")
	pong1 := protocol.EncodePongFrame(104)
	aCfg2 := protocol.EncodeAudioConfigFrame(200, protocol.AudioConfig{SampleRate: 48000, Channels: 1, Codec: protocol.AudioCodecPCMS16LE})
	meta2 := protocol.EncodeScreenMetaFrame(201, protocol.ScreenMeta{Rotation: 90, CodedWidth: 1200, CodedHeight: 540, PhysicalWidth: 1080, PhysicalHeight: 2400})
	vCfg2 := protocol.EncodeVideoFrame(protocol.FrameVideoConfig, 90, 202, []byte{0, 0, 0, 1, 0x67, 0x42, 0x00, 0x1f})
	pong2 := protocol.EncodePongFrame(203)
	kfFinal := protocol.EncodeVideoFrame(protocol.FrameVideoKeyframe, 1, 300, []byte("FINAL_IDR"))
	audioFinal := protocol.EncodeAudioPacketFrame(301, []byte("FRESH_POST_CATCHUP_PCM"))

	// Block writer on meta1
	slowSess.IngestUpstreamFrame(meta1)
	select {
	case <-writerBlocked:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for slow viewer to block on meta1")
	}

	slowSess.IngestUpstreamFrame(vCfg1)
	slowSess.IngestUpstreamFrame(aCfg1)
	slowSess.IngestUpstreamFrame(protocol.EncodeVideoFrame(protocol.FrameVideoKeyframe, 1, 110, []byte("OLD_KF")))
	// Flood queued 0x09 audio packets and 0x03 P-frames overflowing maxDepth=8
	for i := 0; i < 20; i++ {
		slowSess.IngestUpstreamFrame(protocol.EncodeAudioPacketFrame(uint64(111+i), []byte("STALE_PCM")))
		slowSess.IngestUpstreamFrame(protocol.EncodeVideoFrame(protocol.FrameVideoPFrame, 0, uint64(131+i), []byte("STALE_P")))
	}
	slowSess.IngestUpstreamFrame(clip1)
	slowSess.IngestUpstreamFrame(pong1)
	for i := 0; i < 15; i++ {
		slowSess.IngestUpstreamFrame(protocol.EncodeAudioPacketFrame(uint64(160+i), []byte("DROPPED_PCM")))
	}
	slowSess.IngestUpstreamFrame(aCfg2)
	slowSess.IngestUpstreamFrame(meta2)
	slowSess.IngestUpstreamFrame(vCfg2)
	slowSess.IngestUpstreamFrame(pong2)
	slowSess.IngestUpstreamFrame(kfFinal)
	slowSess.IngestUpstreamFrame(audioFinal)

	close(releaseGate)

	wantStrictSequence := [][]byte{
		meta1, vCfg1, aCfg1, clip1, pong1, aCfg2, meta2, vCfg2, pong2, kfFinal, audioFinal,
	}
	for idx, want := range wantStrictSequence {
		select {
		case got := <-deliveredCh:
			if !bytes.Equal(got, want) {
				gotHdr, _, _ := protocol.DecodeFrame(got)
				wantHdr, _, _ := protocol.DecodeFrame(want)
				t.Fatalf("FIFO frame[%d] mismatch: got (type=0x%02x ts=%d), want (type=0x%02x ts=%d)",
					idx, gotHdr.Type, gotHdr.TimestampUs, wantHdr.Type, wantHdr.TimestampUs)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("timed out waiting for FIFO frame[%d]", idx)
		}
	}

	// 3. Healthy late-joining viewer on an incomplete GOP (>MaxGOPFrames static screen playing music)
	// MUST still receive live 0x09 AudioPackets immediately while skipping discontinuous 0x03 P-frames!
	truncSess := NewRelaySession("ses_trunc_gop_live_audio", SessionOptions{})
	defer truncSess.Close()

	truncSess.IngestUpstreamFrame(meta)
	truncSess.IngestUpstreamFrame(videoCfg)
	truncSess.IngestUpstreamFrame(audioCfg)
	truncSess.IngestUpstreamFrame(kf1)
	for i := 1; i <= MaxGOPFrames+5; i++ {
		truncSess.IngestUpstreamFrame(protocol.EncodeVideoFrame(protocol.FrameVideoPFrame, 0, uint64(1000+i), []byte{byte(i)}))
	}

	lateClient, lateServer := NewMemoryStreamPipePair("ses_trunc_gop_live_audio", 128)
	defer lateClient.Close()
	go func() { _ = truncSess.AttachViewer(ctx, lateServer) }()
	waitForCondition(t, time.Second, func() bool { return truncSess.ViewerCount() == 1 })

	// Drain initial replay: ScreenMeta + VideoConfig + AudioConfig + MaxGOPFrames (60)
	for i := 0; i < 3+MaxGOPFrames; i++ {
		rCtx, rCancel := context.WithTimeout(ctx, time.Second)
		if _, err := lateClient.RecvBinaryFrame(rCtx); err != nil {
			rCancel()
			t.Fatalf("drain truncated GOP replay[%d]: %v", i, err)
		}
		rCancel()
	}

	// Discontinuous mid-GOP P-frame must be skipped, while live 0x09 PCM audio packet MUST arrive immediately!
	truncSess.IngestUpstreamFrame(protocol.EncodeVideoFrame(protocol.FrameVideoPFrame, 0, 5000, []byte("SKIPPED_DISCONTINUOUS_P")))
	wantImmediateAudio := protocol.EncodeAudioPacketFrame(5005, []byte("IMMEDIATE_MUSIC_PCM_ON_STATIC_SCREEN"))
	truncSess.IngestUpstreamFrame(wantImmediateAudio)

	rCtx2, rCancel2 := context.WithTimeout(ctx, time.Second)
	gotAfterAttach, err := lateClient.RecvBinaryFrame(rCtx2)
	rCancel2()
	if err != nil || !bytes.Equal(gotAfterAttach, wantImmediateAudio) {
		gotHdr, _, _ := protocol.DecodeFrame(gotAfterAttach)
		t.Fatalf("healthy late viewer on truncated GOP failed to receive immediate 0x09 audio: err=%v gotType=0x%02x", err, gotHdr.Type)
	}
}
