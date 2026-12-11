import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  AndroidKeyCode,
  AudioCodec,
  decodeFrame,
  DeviceCommandType,
  encodeAudioConfigFrame,
  encodeAudioPacketFrame,
  encodeFrame,
  FrameType,
  KeyAction,
  QUALITY_PRESETS,
  ScreenMeta,
  TouchAction,
} from "@aerotest/protocol";
import {
  type AudioBufferLike,
  type AudioContextLike,
  WebAudioStreamPlayer,
} from "./audioPlayer";
import {
  JMuxerEngine,
  type VideoDecoderEngine,
  WebCodecsEngine,
} from "./videoDecoder";
import {
  RemoteSessionController,
  type SessionHudStats,
  type WebSocketLike,
} from "./sessionController";

class MockWebSocket implements WebSocketLike {
  binaryType: BinaryType = "blob";
  readyState = 0; // CONNECTING
  onopen: ((ev: Event) => void) | null = null;
  onmessage: ((ev: MessageEvent) => void) | null = null;
  onerror: ((ev: Event) => void) | null = null;
  onclose: ((ev: CloseEvent) => void) | null = null;

  readonly sentFrames: Uint8Array[] = [];
  closeCalls = 0;

  send(data: ArrayBufferLike | ArrayBufferView): void {
    if (ArrayBuffer.isView(data)) {
      this.sentFrames.push(
        new Uint8Array(data.buffer, data.byteOffset, data.byteLength).slice()
      );
    } else {
      this.sentFrames.push(new Uint8Array(data).slice());
    }
  }

  close(): void {
    this.closeCalls++;
    this.readyState = 3; // CLOSED
  }

  triggerOpen(): void {
    this.readyState = 1; // OPEN
    this.onopen?.(new Event("open"));
  }

  pushUpstreamFrame(frame: Uint8Array): void {
    const ab = frame.buffer.slice(
      frame.byteOffset,
      frame.byteOffset + frame.byteLength
    );
    this.onmessage?.({ data: ab } as MessageEvent);
  }
}

function encodeTestScreenMeta(meta: ScreenMeta): Uint8Array {
  const pl = new Uint8Array(8);
  const view = new DataView(pl.buffer);
  view.setUint16(0, meta.codedWidth, false);
  view.setUint16(2, meta.codedHeight, false);
  view.setUint16(4, meta.physicalWidth, false);
  view.setUint16(6, meta.physicalHeight, false);
  return encodeFrame(FrameType.ScreenMeta, meta.rotation, 100, pl);
}

describe("RemoteSessionController", () => {
  beforeEach(() => {
    vi.useFakeTimers();
  });

  afterEach(() => {
    vi.useRealTimers();
    vi.restoreAllMocks();
  });

  it("routes upstream binary frames, measures PING->PONG RTT & FPS/kbps, encodes downstream controls, and cleans up 100% on dispose()", async () => {
    let mockNowMs = 1_000;
    let mockWs: MockWebSocket | null = null;

    const configs: Uint8Array[] = [];
    const chunks: Array<{ isKeyframe: boolean; ptsUs: number; data: Uint8Array }> = [];
    let decoderDestroyCount = 0;

    const mockDecoder: VideoDecoderEngine = {
      engineName: "WebCodecs GPU",
      onConfig: (spsPps) => configs.push(spsPps.slice()),
      onVideoChunk: (isKeyframe, ptsUs, data) =>
        chunks.push({ isKeyframe, ptsUs, data: data.slice() }),
      capturePngBlob: vi.fn(
        async () => new Blob(["png-bytes"], { type: "image/png" })
      ),
      destroy: () => {
        decoderDestroyCount++;
      },
    };

    const touchEl = document.createElement("div");
    touchEl.getBoundingClientRect = () =>
      ({
        left: 0,
        top: 0,
        width: 288,
        height: 720,
        right: 288,
        bottom: 720,
        x: 0,
        y: 0,
        toJSON: () => ({}),
      }) as DOMRect;

    const screenMetas: ScreenMeta[] = [];
    const clipboards: string[] = [];
    const statsHistory: SessionHudStats[] = [];
    const states: string[] = [];
    const releaseSessionFn = vi.fn(async () => ({ ok: true, released: true }));
    const releaseBeaconFn = vi.fn(() => true);

    const historyPushSpy = vi.spyOn(window.history, "pushState");
    const historyReplaceSpy = vi.spyOn(window.history, "replaceState");

    const controller = new RemoteSessionController({
      sessionId: "ses_test_01",
      serial: "Qin2Pro1911000823",
      deviceModel: "Qin 2 Pro",
      initialQualityPreset: "hd",
      decoder: mockDecoder,
      touchElement: touchEl,
      onStateChange: (s) => states.push(s),
      onScreenMeta: (m) => screenMetas.push(m),
      onClipboard: (txt) => clipboards.push(txt),
      onStats: (st) => statsHistory.push({ ...st }),
      buildWsUrl: async (path) => `ws://127.0.0.1:8080${path}`,
      createWebSocket: () => {
        mockWs = new MockWebSocket();
        return mockWs;
      },
      releaseSessionFn,
      releaseBeaconFn,
      nowMs: () => mockNowMs,
      statsIntervalMs: 1000,
    });

    await controller.connect();
    expect(mockWs).not.toBeNull();
    const ws = mockWs!;
    expect(ws.binaryType).toBe("arraybuffer");

    // Open WS -> sends initial 0x16 PING immediately
    ws.triggerOpen();
    expect(states).toContain("connected");
    expect(ws.sentFrames.length).toBe(1);
    const initPing = decodeFrame(ws.sentFrames[0]!);
    expect(initPing.header.type).toBe(FrameType.Ping);
    expect(initPing.header.timestampUs).toBe(1_000_000);

    // Advance 18ms and reply with 0x06 PONG echoing timestampUs -> exact RTT = 18ms
    mockNowMs = 1_018;
    ws.pushUpstreamFrame(
      encodeFrame(FrameType.Pong, 0, initPing.header.timestampUs)
    );
    expect(statsHistory.at(-1)?.rttMs).toBe(18);

    // Route 0x04 SCREEN_META -> updates coded dimensions for TouchSurfaceBinder
    const wantMeta: ScreenMeta = {
      rotation: 0,
      codedWidth: 576,
      codedHeight: 1440,
      physicalWidth: 576,
      physicalHeight: 1440,
    };
    ws.pushUpstreamFrame(encodeTestScreenMeta(wantMeta));
    expect(screenMetas).toEqual([wantMeta]);

    // Route 0x01 VIDEO_CONFIG, 0x02 VIDEO_KEYFRAME, 0x03 VIDEO_PFRAME
    const spsPps = new Uint8Array([0x00, 0x00, 0x00, 0x01, 0x67, 0x42, 0xc0, 0x1f]);
    const idrSlice = new Uint8Array([0x00, 0x00, 0x00, 0x01, 0x65, 0x88, 0x84]);
    const pSlice = new Uint8Array([0x00, 0x00, 0x00, 0x01, 0x41, 0x9a]);

    ws.pushUpstreamFrame(encodeFrame(FrameType.VideoConfig, 0, 200, spsPps));
    ws.pushUpstreamFrame(encodeFrame(FrameType.VideoKeyframe, 1, 1000, idrSlice));
    ws.pushUpstreamFrame(encodeFrame(FrameType.VideoPFrame, 0, 2000, pSlice));

    expect(configs).toHaveLength(1);
    expect(configs[0]).toEqual(spsPps);
    expect(chunks).toEqual([
      { isKeyframe: true, ptsUs: 1000, data: idrSlice },
      { isKeyframe: false, ptsUs: 2000, data: pSlice },
    ]);

    // Route 0x05 CLIPBOARD_EVENT
    ws.pushUpstreamFrame(
      encodeFrame(
        FrameType.ClipboardEvent,
        0,
        3000,
        new TextEncoder().encode("真机剪贴板同步测试")
      )
    );
    expect(clipboards).toEqual(["真机剪贴板同步测试"]);

    // Advance 1000ms timer -> computes FPS (=2 video frames/s), kbps (>0), and emits next 0x16 PING
    mockNowMs = 2_000;
    vi.advanceTimersByTime(1000);
    const latestStats = statsHistory.at(-1)!;
    expect(latestStats.fps).toBe(2);
    expect(latestStats.kbps).toBeGreaterThan(0);
    expect(latestStats.engineName).toBe("WebCodecs GPU");

    const secondPing = decodeFrame(ws.sentFrames.at(-1)!);
    expect(secondPing.header.type).toBe(FrameType.Ping);
    expect(secondPing.header.timestampUs).toBe(2_000_000);

    // Verify downstream control actions & touch surface integration
    const beforeActionsCount = ws.sentFrames.length;
    const downEv = new Event("pointerdown", {
      bubbles: true,
      cancelable: true,
    }) as Event & {
      pointerId: number;
      clientX: number;
      clientY: number;
      button: number;
      pointerType: string;
      pressure: number;
    };
    Object.assign(downEv, {
      pointerId: 1,
      clientX: 144,
      clientY: 360,
      button: 0,
      pointerType: "mouse",
      pressure: 1,
    });
    touchEl.dispatchEvent(downEv);

    controller.sendKey(AndroidKeyCode.Home, KeyAction.Click);
    controller.sendText("hello");
    controller.setClipboard("copied-from-pc", true);
    controller.setQuality("original");
    controller.sendDeviceCommand(DeviceCommandType.Rotate);

    const actionTypes = ws.sentFrames
      .slice(beforeActionsCount)
      .map((raw) => decodeFrame(raw).header.type);
    expect(actionTypes).toEqual([
      FrameType.TouchEvent,
      FrameType.KeyEvent,
      FrameType.TextInject,
      FrameType.SetClipboard,
      FrameType.SetQuality,
      FrameType.DeviceCommand,
    ]);
    expect(QUALITY_PRESETS.original.maxSize).toBe(1088);

    // Verify lossless PNG screenshot download helper
    const createObjUrlSpy = vi.fn(() => "blob:aerotest-shot");
    const revokeObjUrlSpy = vi.fn();
    Object.defineProperty(URL, "createObjectURL", {
      value: createObjUrlSpy,
      configurable: true,
      writable: true,
    });
    Object.defineProperty(URL, "revokeObjectURL", {
      value: revokeObjUrlSpy,
      configurable: true,
      writable: true,
    });
    const clickSpy = vi
      .spyOn(HTMLAnchorElement.prototype, "click")
      .mockImplementation(() => {});

    const shotBlob = await controller.downloadScreenshot();
    expect(shotBlob).not.toBeNull();
    expect(createObjUrlSpy).toHaveBeenCalledTimes(1);
    expect(clickSpy).toHaveBeenCalledTimes(1);
    expect(revokeObjUrlSpy).toHaveBeenCalledWith("blob:aerotest-shot");

    // Verify idempotent dispose() cleans up interval, WS, decoder, touch binder, and releases lease once
    const sentBeforeDispose = ws.sentFrames.length;
    const statsBeforeDispose = statsHistory.length;

    controller.dispose();
    controller.dispose(); // Second call MUST be a strict no-op

    expect(ws.closeCalls).toBe(1);
    expect(decoderDestroyCount).toBe(1);
    expect(releaseSessionFn).toHaveBeenCalledTimes(1);
    expect(releaseSessionFn).toHaveBeenCalledWith("ses_test_01");
    expect(historyPushSpy).not.toHaveBeenCalled();
    expect(historyReplaceSpy).not.toHaveBeenCalled();

    // Advancing timers or clicking touch surface after dispose() must emit ZERO frames or stats!
    mockNowMs = 5_000;
    vi.advanceTimersByTime(3000);
    touchEl.dispatchEvent(downEv);
    expect(ws.sentFrames.length).toBe(sentBeforeDispose);
    expect(statsHistory.length).toBe(statsBeforeDispose);
  });

  it("keeps WS SPS/PPS fresh during WebRTC mode, gates switchback P-frames until keyframe, and handles disconnected/closed/DataChannel fallback", async () => {
    let mockWs: MockWebSocket | null = null;
    const configs: Uint8Array[] = [];
    const chunks: Array<{ isKeyframe: boolean; ptsUs: number; data: Uint8Array }> = [];

    const mockDecoder: VideoDecoderEngine = {
      engineName: "WebCodecs GPU",
      onConfig: (spsPps) => configs.push(spsPps.slice()),
      onVideoChunk: (isKeyframe, ptsUs, data) =>
        chunks.push({ isKeyframe, ptsUs, data: data.slice() }),
      capturePngBlob: vi.fn(async () => null),
      destroy: vi.fn(),
    };

    class MockDataChannel {
      readonly label: string;
      binaryType: BinaryType = "arraybuffer";
      readyState: RTCDataChannelState = "connecting";
      onopen: ((ev: Event) => void) | null = null;
      onmessage: ((ev: MessageEvent) => void) | null = null;
      onerror: ((ev: Event) => void) | null = null;
      onclose: ((ev: Event) => void) | null = null;

      constructor(label: string) {
        this.label = label;
      }
      send(): void {}
      close(): void {
        this.readyState = "closed";
      }
    }

    class MockPeerConnection {
      iceGatheringState: RTCIceGatheringState = "complete";
      iceConnectionState: RTCIceConnectionState = "new";
      connectionState: RTCPeerConnectionState = "new";
      localDescription: RTCSessionDescription | null = null;
      remoteDescription: RTCSessionDescriptionInit | null = null;
      ontrack: ((ev: RTCTrackEvent) => void) | null = null;
      oniceconnectionstatechange: (() => void) | null = null;
      onconnectionstatechange: (() => void) | null = null;
      dc: MockDataChannel | null = null;

      createDataChannel(label: string): RTCDataChannel {
        this.dc = new MockDataChannel(label);
        return this.dc as unknown as RTCDataChannel;
      }
      addTransceiver(): RTCRtpTransceiver {
        return {} as RTCRtpTransceiver;
      }
      async createOffer(): Promise<RTCSessionDescriptionInit> {
        return { type: "offer", sdp: "v=0\r\na=offer\r\n" };
      }
      async setLocalDescription(desc: RTCSessionDescriptionInit): Promise<void> {
        this.localDescription = {
          type: desc.type || "offer",
          sdp: desc.sdp || "",
          toJSON: () => desc,
        };
      }
      async setRemoteDescription(desc: RTCSessionDescriptionInit): Promise<void> {
        this.remoteDescription = desc;
      }
      close(): void {
        this.connectionState = "closed";
      }
    }

    const pcs: MockPeerConnection[] = [];
    const controller = new RemoteSessionController({
      sessionId: "ses_switchback",
      serial: "Qin2Pro1911000823",
      decoder: mockDecoder,
      buildWsUrl: async (path) => `ws://127.0.0.1:8080${path}`,
      createWebSocket: () => {
        mockWs = new MockWebSocket();
        return mockWs;
      },
      createPeerConnection: () => {
        const pc = new MockPeerConnection();
        pcs.push(pc);
        return pc as unknown as RTCPeerConnection;
      },
      negotiateWebRTCFn: async () => ({
        type: "answer",
        sdp: "v=0\r\na=answer\r\n",
        iceServers: [],
      }),
      releaseSessionFn: async () => ({ ok: true }),
    });

    await controller.connect();
    const ws = mockWs!;
    ws.triggerOpen();

    const spsPortrait = new Uint8Array([0x00, 0x00, 0x00, 0x01, 0x67, 0x42, 0x01]);
    const spsLandscape = new Uint8Array([0x00, 0x00, 0x00, 0x01, 0x67, 0x42, 0x02]);
    const idr1 = new Uint8Array([0x00, 0x00, 0x00, 0x01, 0x65, 0x11]);
    const p1 = new Uint8Array([0x00, 0x00, 0x00, 0x01, 0x41, 0x22]);
    const pStale = new Uint8Array([0x00, 0x00, 0x00, 0x01, 0x41, 0x33]);
    const idr2 = new Uint8Array([0x00, 0x00, 0x00, 0x01, 0x65, 0x44]);
    const pAfterIdr2 = new Uint8Array([0x00, 0x00, 0x00, 0x01, 0x41, 0x55]);

    ws.pushUpstreamFrame(encodeFrame(FrameType.VideoConfig, 0, 100, spsPortrait));
    ws.pushUpstreamFrame(encodeFrame(FrameType.VideoKeyframe, 1, 200, idr1));
    ws.pushUpstreamFrame(encodeFrame(FrameType.VideoPFrame, 0, 300, p1));
    expect(configs).toEqual([spsPortrait]);
    expect(chunks).toHaveLength(2);

    // 1. Switch to WebRTC mode (initial "new" state must stay intact)
    expect(await controller.switchTransportMode("webrtc")).toBe(true);
    expect(controller.transportMode).toBe("webrtc");
    const pc1 = pcs[0]!;
    pc1.dc!.readyState = "open";
    pc1.dc!.onopen?.(new Event("open"));

    // While in WebRTC mode with open DataChannel, WS VideoConfig (e.g. screen rotation) MUST still refresh fallback decoder SPS/PPS!
    ws.pushUpstreamFrame(encodeFrame(FrameType.VideoConfig, 0, 400, spsLandscape));
    ws.pushUpstreamFrame(encodeFrame(FrameType.VideoPFrame, 0, 500, pStale));
    expect(configs).toEqual([spsPortrait, spsLandscape]);
    expect(chunks).toHaveLength(2); // WS P-frame ignored during WebRTC

    // 2. Transient "disconnected" that recovers within 2500ms must NOT fall back
    pc1.iceConnectionState = "disconnected";
    pc1.oniceconnectionstatechange?.();
    vi.advanceTimersByTime(1500);
    expect(controller.transportMode).toBe("webrtc");

    pc1.iceConnectionState = "connected";
    pc1.oniceconnectionstatechange?.();
    vi.advanceTimersByTime(2000);
    expect(controller.transportMode).toBe("webrtc");

    // 3. Persistent "disconnected" >= 2500ms falls back to WS and gates P-frames until a keyframe arrives
    pc1.iceConnectionState = "disconnected";
    pc1.oniceconnectionstatechange?.();
    vi.advanceTimersByTime(2500);
    expect(controller.transportMode).toBe("ws");

    // Mid-GOP WS P-frames immediately after fallback MUST be dropped until VideoKeyframe arrives!
    ws.pushUpstreamFrame(encodeFrame(FrameType.VideoPFrame, 0, 600, pStale));
    ws.pushUpstreamFrame(encodeFrame(FrameType.VideoPFrame, 0, 700, pStale));
    expect(chunks).toHaveLength(2);

    ws.pushUpstreamFrame(encodeFrame(FrameType.VideoKeyframe, 1, 800, idr2));
    ws.pushUpstreamFrame(encodeFrame(FrameType.VideoPFrame, 0, 900, pAfterIdr2));
    expect(chunks).toHaveLength(4);
    expect(chunks[2]).toEqual({ isKeyframe: true, ptsUs: 800, data: idr2 });
    expect(chunks[3]).toEqual({ isKeyframe: false, ptsUs: 900, data: pAfterIdr2 });

    // 4. Server-initiated DataChannel onclose immediately falls back to WS with keyframe gate armed
    expect(await controller.switchTransportMode("webrtc")).toBe(true);
    const pc2 = pcs[1]!;
    pc2.dc!.readyState = "closed";
    pc2.dc!.onclose?.(new Event("close"));
    expect(controller.transportMode).toBe("ws");

    ws.pushUpstreamFrame(encodeFrame(FrameType.VideoPFrame, 0, 1000, pStale));
    expect(chunks).toHaveLength(4); // Dropped until next keyframe

    // 5. Server-initiated PeerConnection "closed" state also immediately falls back to WS
    expect(await controller.switchTransportMode("webrtc")).toBe(true);
    const pc3 = pcs[2]!;
    pc3.connectionState = "closed";
    pc3.onconnectionstatechange?.();
    expect(controller.transportMode).toBe("ws");

    controller.dispose(false);
  });

  it("decodes 0x08/0x09 PCM_S16LE WebAudio frames with 180ms drift clamping, drops packets cleanly when suspended or muted, supports volume/rotate helpers, and auto-reconnects on Wi-Fi drop", async () => {
    // 1. Verify WebAudioStreamPlayer PCM conversion, GainNode mute, suspended/muted zero-node drop, and >0.18s drift clamping
    let fakeCurrentTime = 1.0;
    let fakeState = "running";
    let allowAutoResume = true;
    let resumeCalls = 0;
    let closeCalls = 0;
    let createBufferCalls = 0;
    let createBufferSourceCalls = 0;
    let latestGain = -1;
    const scheduledStarts: Array<{ when: number; left0: number; right0: number }> =
      [];

    const fakeAudioCtx: AudioContextLike = {
      get currentTime() {
        return fakeCurrentTime;
      },
      get state() {
        return fakeState;
      },
      destination: {},
      createGain: () => {
        const gainObj = {
          gain: {
            get value() {
              return latestGain;
            },
            set value(v: number) {
              latestGain = v;
            },
          },
          connect: vi.fn(),
        };
        return gainObj;
      },
      createBuffer: (numCh: number, len: number, sr: number): AudioBufferLike => {
        createBufferCalls++;
        const channels = Array.from({ length: numCh }, () => new Float32Array(len));
        return {
          duration: len / sr,
          length: len,
          numberOfChannels: numCh,
          sampleRate: sr,
          getChannelData: (ch: number) => channels[ch]!,
        };
      },
      createBufferSource: () => {
        createBufferSourceCalls++;
        const node = {
          buffer: null as AudioBufferLike | null,
          connect: vi.fn(),
          start: (when = 0) => {
            scheduledStarts.push({
              when,
              left0: node.buffer?.getChannelData(0)[0] ?? 0,
              right0: node.buffer?.getChannelData(1)[0] ?? 0,
            });
          },
        };
        return node;
      },
      resume: async () => {
        resumeCalls++;
        if (allowAutoResume) {
          fakeState = "running";
        }
      },
      close: async () => {
        closeCalls++;
        fakeState = "closed";
      },
    };

    const audioPlayer = new WebAudioStreamPlayer({
      createAudioContext: () => fakeAudioCtx,
    });

    const sockets: MockWebSocket[] = [];
    const states: Array<{ state: string; reason?: string }> = [];
    const statsList: SessionHudStats[] = [];
    const releaseSessionFn = vi.fn(async () => ({ ok: true }));

    const mockDecoder: VideoDecoderEngine = {
      engineName: "WebCodecs GPU",
      onConfig: vi.fn(),
      onVideoChunk: vi.fn(),
      capturePngBlob: vi.fn(async () => null),
      destroy: vi.fn(),
    };

    const controller = new RemoteSessionController({
      sessionId: "ses_v020_audio_reconnect",
      serial: "HUAWEI_MATE70_01",
      decoder: mockDecoder,
      audioPlayer,
      maxReconnectAttempts: 3,
      reconnectBaseDelayMs: 400,
      onStateChange: (state, reason) => states.push({ state, reason }),
      onStats: (st) => statsList.push({ ...st }),
      buildWsUrl: async (p) => `ws://127.0.0.1:8080${p}`,
      createWebSocket: () => {
        const ws = new MockWebSocket();
        sockets.push(ws);
        return ws;
      },
      releaseSessionFn,
    });

    await controller.connect();
    expect(sockets).toHaveLength(1);
    const ws1 = sockets[0]!;
    ws1.triggerOpen();
    expect(controller.getState()).toBe("connected");

    // Push 0x08 AudioConfig (48000Hz, 2ch, PCM_S16LE) + 0x09 AudioPacket (2 stereo frames)
    ws1.pushUpstreamFrame(
      encodeAudioConfigFrame(100, {
        sampleRate: 48000,
        channels: 2,
        codec: AudioCodec.PCMS16LE,
      })
    );
    expect(statsList.at(-1)?.audioActive).toBe(true);
    expect(statsList.at(-1)?.audioMuted).toBe(false);

    const pcmBytes = new Uint8Array(8);
    const pcmView = new DataView(pcmBytes.buffer);
    pcmView.setInt16(0, 16384, true); // L0 = +0.5
    pcmView.setInt16(2, -32768, true); // R0 = -1.0
    pcmView.setInt16(4, 8192, true); // L1 = +0.25
    pcmView.setInt16(6, -16384, true); // R1 = -0.5

    ws1.pushUpstreamFrame(encodeAudioPacketFrame(200, pcmBytes));
    expect(latestGain).toBe(1);
    expect(scheduledStarts).toHaveLength(1);
    expect(scheduledStarts[0]?.when).toBeCloseTo(1.02, 4);
    expect(scheduledStarts[0]?.left0).toBeCloseTo(0.5, 4);
    expect(scheduledStarts[0]?.right0).toBeCloseTo(-1.0, 4);

    // Simulate clock backward jump / drift > 0.18s (currentTime drops to 0.5 while nextPlayTime was ~1.02)
    fakeCurrentTime = 0.5;
    ws1.pushUpstreamFrame(encodeAudioPacketFrame(300, pcmBytes));
    expect(scheduledStarts).toHaveLength(2);
    expect(scheduledStarts[1]?.when).toBeCloseTo(0.52, 4); // Clamped to now + 0.02!

    // Mute drops incoming PCM packets immediately with ZERO AudioBuffer / AudioBufferSourceNode allocations
    const sourcesBeforeMute = createBufferSourceCalls;
    const buffersBeforeMute = createBufferCalls;
    controller.setAudioMuted(true);
    expect(controller.isAudioMuted()).toBe(true);
    expect(latestGain).toBe(0);
    expect(statsList.at(-1)?.audioMuted).toBe(true);

    ws1.pushUpstreamFrame(encodeAudioPacketFrame(350, pcmBytes));
    ws1.pushUpstreamFrame(encodeAudioPacketFrame(360, pcmBytes));
    expect(createBufferSourceCalls).toBe(sourcesBeforeMute);
    expect(createBufferCalls).toBe(buffersBeforeMute);

    // Suspended AudioContext (before user gesture unlocks autoplay) also drops packets cleanly without piling up nodes
    fakeState = "suspended";
    allowAutoResume = false;
    controller.setAudioMuted(false);
    expect(controller.isAudioMuted()).toBe(false);
    expect(latestGain).toBe(1);
    expect(resumeCalls).toBeGreaterThanOrEqual(1);

    ws1.pushUpstreamFrame(encodeAudioPacketFrame(400, pcmBytes));
    ws1.pushUpstreamFrame(encodeAudioPacketFrame(420, pcmBytes));
    expect(createBufferSourceCalls).toBe(sourcesBeforeMute);
    expect(createBufferCalls).toBe(buffersBeforeMute);

    // Once user gesture unlocks AudioContext to "running", fresh packets schedule cleanly at currentTime + 0.02
    allowAutoResume = true;
    fakeCurrentTime = 4.0;
    controller.unlockAudio();
    expect(fakeState).toBe("running");
    ws1.pushUpstreamFrame(encodeAudioPacketFrame(450, pcmBytes));
    expect(createBufferSourceCalls).toBe(sourcesBeforeMute + 1);
    expect(scheduledStarts.at(-1)?.when).toBeCloseTo(4.02, 4);

    // Verify rotateScreen / volumeUp / volumeDown / volumeMute helpers
    const countBeforeCmds = ws1.sentFrames.length;
    controller.rotateScreen();
    controller.volumeUp();
    controller.volumeDown();
    controller.volumeMute();
    const cmdFrames = ws1.sentFrames
      .slice(countBeforeCmds)
      .map((f) => decodeFrame(f).header);
    expect(cmdFrames.map((h) => [h.type, h.flags])).toEqual([
      [FrameType.DeviceCommand, DeviceCommandType.Rotate],
      [FrameType.DeviceCommand, DeviceCommandType.VolumeUp],
      [FrameType.DeviceCommand, DeviceCommandType.VolumeDown],
      [FrameType.DeviceCommand, DeviceCommandType.VolumeMute],
    ]);

    // 2. Simulate unexpected Wi-Fi glitch WS drop (code 1006) -> schedules attempt 1 in 400ms
    ws1.readyState = 3;
    ws1.onclose?.({ code: 1006, reason: "wifi_glitch" } as CloseEvent);
    expect(controller.getState()).toBe("connecting");
    expect(releaseSessionFn).not.toHaveBeenCalled();

    await vi.advanceTimersByTimeAsync(400);
    expect(sockets).toHaveLength(2);
    const ws2 = sockets[1]!;

    // Simulate attempt 1 also failing before open -> schedules attempt 2 in 800ms
    ws2.readyState = 3;
    ws2.onclose?.({ code: 1006, reason: "wifi_still_down" } as CloseEvent);
    expect(controller.getState()).toBe("connecting");

    await vi.advanceTimersByTimeAsync(800);
    expect(sockets).toHaveLength(3);
    const ws3 = sockets[2]!;
    ws3.triggerOpen();
    expect(controller.getState()).toBe("connected");
    // Reconnect open must send SetQuality (requesting fresh keyframe) + Ping
    const reconnectTypes = ws3.sentFrames.map((f) => decodeFrame(f).header.type);
    expect(reconnectTypes).toContain(FrameType.SetQuality);
    expect(reconnectTypes).toContain(FrameType.Ping);

    // 3. Eviction close code (4409 / 1008) must close IMMEDIATELY without auto-reconnect!
    ws3.readyState = 3;
    ws3.onclose?.({ code: 4409, reason: "lease_takeover" } as CloseEvent);
    expect(controller.getState()).toBe("closed");
    await vi.advanceTimersByTimeAsync(5000);
    expect(sockets).toHaveLength(3);

    controller.dispose();
    expect(closeCalls).toBe(1);
    expect(releaseSessionFn).toHaveBeenCalledTimes(1);
  });
});

describe("WebCodecsEngine & JMuxerEngine safety invariants", () => {
  afterEach(() => {
    vi.restoreAllMocks();
  });

  it("WebCodecsEngine falls back to no-preference on hardware config failure and ALWAYS calls frame.close() in finally", () => {
    const configuredCalls: VideoDecoderConfig[] = [];
    let latestInit: VideoDecoderInit | null = null;

    class FakeVideoDecoder {
      state: CodecState = "unconfigured";
      constructor(init: VideoDecoderInit) {
        latestInit = init;
      }
      configure(cfg: VideoDecoderConfig): void {
        configuredCalls.push(cfg);
        if (cfg.hardwareAcceleration === "prefer-hardware") {
          throw new DOMException("Hardware codec unavailable", "NotSupportedError");
        }
        this.state = "configured";
      }
      decode(_chunk: EncodedVideoChunk): void {}
      close(): void {
        this.state = "closed";
      }
    }

    class FakeEncodedVideoChunk {
      type: EncodedVideoChunkType;
      timestamp: number;
      byteLength: number;
      constructor(init: EncodedVideoChunkInit) {
        this.type = init.type;
        this.timestamp = init.timestamp;
        this.byteLength =
          init.data instanceof ArrayBuffer
            ? init.data.byteLength
            : init.data.byteLength;
      }
      copyTo(): void {}
    }

    vi.stubGlobal("VideoDecoder", FakeVideoDecoder);
    vi.stubGlobal("EncodedVideoChunk", FakeEncodedVideoChunk);

    const canvas = document.createElement("canvas");
    const fakeCtx = {
      drawImage: vi.fn(() => {
        throw new Error("Simulated GPU drawImage error");
      }),
    } as unknown as CanvasRenderingContext2D;
    vi.spyOn(canvas, "getContext").mockReturnValue(fakeCtx);

    const engine = new WebCodecsEngine({ canvas });
    engine.onConfig(
      new Uint8Array([0x00, 0x00, 0x00, 0x01, 0x67, 0x42, 0xc0, 0x1f])
    );

    expect(configuredCalls.map((c) => c.hardwareAcceleration)).toEqual([
      "prefer-hardware",
      "no-preference",
    ]);

    const closeFrameSpy = vi.fn();
    const fakeFrame = {
      displayWidth: 576,
      displayHeight: 1440,
      codedWidth: 576,
      codedHeight: 1440,
      close: closeFrameSpy,
    } as unknown as VideoFrame;

    // Even when ctx.drawImage throws, frame.close() MUST execute in finally!
    expect(() => latestInit!.output(fakeFrame)).toThrow(
      "Simulated GPU drawImage error"
    );
    expect(closeFrameSpy).toHaveBeenCalledTimes(1);

    engine.destroy();
    vi.unstubAllGlobals();
  });

  it("JMuxerEngine seeks to buffered.end - 0.05 on visibilitychange when lag > 0.3s and removes listener on destroy()", () => {
    const video = document.createElement("video");
    video.play = vi.fn(() => Promise.resolve());
    video.pause = vi.fn();
    video.load = vi.fn();
    let currentTimeVal = 1.0;
    Object.defineProperty(video, "currentTime", {
      get: () => currentTimeVal,
      set: (v: number) => {
        currentTimeVal = v;
      },
      configurable: true,
    });
    Object.defineProperty(video, "buffered", {
      get: () =>
        ({
          length: 1,
          start: () => 0,
          end: () => 2.5,
        }) as TimeRanges,
      configurable: true,
    });

    const muxerDestroy = vi.fn();
    const engine = new JMuxerEngine({
      video,
      createMuxer: () => ({
        feed: vi.fn(),
        reset: vi.fn(),
        destroy: muxerDestroy,
      }),
    });

    Object.defineProperty(document, "visibilityState", {
      value: "visible",
      configurable: true,
    });
    document.dispatchEvent(new Event("visibilitychange"));
    expect(currentTimeVal).toBeCloseTo(2.45, 5);

    // After destroy(), visibilitychange listener must be removed
    currentTimeVal = 0.5;
    engine.destroy();
    expect(muxerDestroy).toHaveBeenCalledTimes(1);

    document.dispatchEvent(new Event("visibilitychange"));
    expect(currentTimeVal).toBeCloseTo(0.5, 5);
  });
});
