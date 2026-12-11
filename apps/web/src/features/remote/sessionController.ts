import {
  AndroidKeyCode,
  type AudioConfig,
  decodeAudioConfig,
  decodeClipboardEvent,
  decodeFrame,
  decodeScreenMeta,
  DeviceCommandType,
  encodeDeviceCommandFrame,
  encodeKeyFrame,
  encodePingFrame,
  encodeScrollFrame,
  encodeSetClipboardFrame,
  encodeSetQualityFrame,
  encodeTextInjectFrame,
  encodeTouchFrame,
  FrameType,
  KeyAction,
  QUALITY_PRESETS,
  type QualityPresetName,
  type ScreenMeta,
  type ScrollEventPayload,
  type TouchEventPayload,
  type WebRTCAnswerResponse,
  type WebRTCOfferRequest,
} from "@aerotest/protocol";
import {
  buildAuthenticatedWsUrl,
  negotiateWebRTCOffer,
  releaseSession,
  releaseSessionBeacon,
} from "../../lib/api";
import { WebAudioStreamPlayer } from "./audioPlayer";
import { type SurfaceRectLike, TouchSurfaceBinder } from "./touchMapper";
import type { DecoderEngineName, VideoDecoderEngine } from "./videoDecoder";

const WS_OPEN = 1;
const MAX_PENDING_PINGS = 16;

export type SessionConnectionState =
  | "idle"
  | "connecting"
  | "connected"
  | "closed"
  | "error";

export type SessionTransportMode = "ws" | "webrtc";

export interface SessionHudStats {
  fps: number;
  kbps: number;
  rttMs: number | null;
  engineName: DecoderEngineName;
  transportMode?: SessionTransportMode;
  qualityPreset: QualityPresetName;
  codedWidth: number;
  codedHeight: number;
  physicalWidth: number;
  physicalHeight: number;
  rotation: number;
  audioActive?: boolean;
  audioMuted?: boolean;
}

export interface AudioPlayerLike {
  configure(cfg: AudioConfig): void;
  feedPcmPacket(bytes: Uint8Array): void;
  setMuted(muted: boolean): void;
  isMuted(): boolean;
  unlock(): void;
  destroy(): void;
}

export interface WebSocketLike {
  binaryType: BinaryType;
  readonly readyState: number;
  onopen: ((ev: Event) => void) | null;
  onmessage: ((ev: MessageEvent) => void) | null;
  onerror: ((ev: Event) => void) | null;
  onclose: ((ev: CloseEvent) => void) | null;
  send(data: ArrayBufferLike | ArrayBufferView): void;
  close(code?: number, reason?: string): void;
}

export interface SessionInputObserver {
  onTouch?: (ev: TouchEventPayload) => void;
  onKey?: (keyCode: number, action: KeyAction) => void;
  onText?: (text: string) => void;
}

export interface RemoteSessionControllerOptions {
  sessionId: string;
  serial: string;
  deviceModel?: string;
  initialQualityPreset?: QualityPresetName;
  decoder: VideoDecoderEngine;
  touchElement?: HTMLElement | null;
  getTouchSurfaceRect?: () => SurfaceRectLike;
  webrtcVideoElement?: HTMLVideoElement | null;

  onStateChange?: (state: SessionConnectionState, reason?: string) => void;
  onScreenMeta?: (meta: ScreenMeta) => void;
  onStats?: (stats: SessionHudStats) => void;
  onClipboard?: (text: string) => void;

  buildWsUrl?: (path: string) => Promise<string>;
  createWebSocket?: (url: string) => WebSocketLike;
  createPeerConnection?: (config?: RTCConfiguration) => RTCPeerConnection;
  negotiateWebRTCFn?: (
    sessionId: string,
    offer: WebRTCOfferRequest
  ) => Promise<WebRTCAnswerResponse>;
  releaseSessionFn?: (sessionId: string) => Promise<unknown>;
  releaseBeaconFn?: (sessionId: string) => boolean;
  nowMs?: () => number;
  statsIntervalMs?: number;

  audioPlayer?: AudioPlayerLike;
  initialAudioMuted?: boolean;
  autoReconnect?: boolean;
  maxReconnectAttempts?: number;
  reconnectBaseDelayMs?: number;
}

/**
 * Framework-agnostic remote control session lifecycle controller.
 * Unifies Binary WebSocket media/control muxing, RTT/FPS/bitrate telemetry,
 * TouchSurfaceBinder, VideoDecoderEngine, lossless PNG capture, and single-point idempotent `dispose()`.
 */
export class RemoteSessionController {
  readonly sessionId: string;
  readonly serial: string;
  private readonly deviceModel: string;
  private readonly decoder: VideoDecoderEngine;

  private readonly onStateChange?: (
    state: SessionConnectionState,
    reason?: string
  ) => void;
  private readonly onScreenMeta?: (meta: ScreenMeta) => void;
  private readonly onStats?: (stats: SessionHudStats) => void;
  private readonly onClipboard?: (text: string) => void;

  private readonly buildWsUrl: (path: string) => Promise<string>;
  private readonly createWebSocket: (url: string) => WebSocketLike;
  private readonly createPeerConnection?: (
    config?: RTCConfiguration
  ) => RTCPeerConnection;
  private readonly negotiateWebRTCFn: (
    sessionId: string,
    offer: WebRTCOfferRequest
  ) => Promise<WebRTCAnswerResponse>;
  private readonly releaseSessionFn: (sessionId: string) => Promise<unknown>;
  private readonly releaseBeaconFn: (sessionId: string) => boolean;
  private readonly nowMs: () => number;
  private readonly statsIntervalMs: number;
  private readonly audioPlayer: AudioPlayerLike;
  private readonly maxReconnectAttempts: number;
  private readonly reconnectBaseDelayMs: number;

  private ws: WebSocketLike | null = null;
  private reconnectTimer: ReturnType<typeof setTimeout> | null = null;
  private reconnectAttempts = 0;
  private hadConnectedOnce = false;
  private audioActive = false;
  private pc: RTCPeerConnection | null = null;
  private controlChannel: RTCDataChannel | null = null;
  private webrtcVideoElement: HTMLVideoElement | null = null;
  private activeTransportMode: SessionTransportMode = "ws";
  private webrtcSwitchGen = 0;
  private webrtcDisconnectTimer: ReturnType<typeof setTimeout> | null = null;
  private wsNeedsKeyframe = false;
  private lastRtcFramesDecoded = 0;
  private lastRtcBytesReceived = 0;

  private touchBinder: TouchSurfaceBinder | null = null;
  private statsTimer: ReturnType<typeof setInterval> | null = null;

  private state: SessionConnectionState = "idle";
  private qualityPreset: QualityPresetName;
  private screenMeta: ScreenMeta | null = null;

  private fps = 0;
  private kbps = 0;
  private rttMs: number | null = null;
  private framesInWindow = 0;
  private bytesInWindow = 0;
  private windowStartedAtMs = 0;
  private readonly pendingPings = new Map<number, number>();
  private readonly inputObservers = new Set<SessionInputObserver>();

  private disposed = false;
  private releasedOnServer = false;

  constructor(opts: RemoteSessionControllerOptions) {
    this.sessionId = opts.sessionId;
    this.serial = opts.serial;
    this.deviceModel = opts.deviceModel ?? opts.serial;
    this.qualityPreset = opts.initialQualityPreset ?? "hd";
    this.decoder = opts.decoder;

    this.onStateChange = opts.onStateChange;
    this.onScreenMeta = opts.onScreenMeta;
    this.onStats = opts.onStats;
    this.onClipboard = opts.onClipboard;

    this.buildWsUrl =
      opts.buildWsUrl ?? ((p: string) => buildAuthenticatedWsUrl(p));
    this.createWebSocket =
      opts.createWebSocket ?? ((url: string) => new WebSocket(url));
    this.createPeerConnection = opts.createPeerConnection;
    this.negotiateWebRTCFn =
      opts.negotiateWebRTCFn ??
      ((id: string, offer: WebRTCOfferRequest) =>
        negotiateWebRTCOffer(id, offer));
    this.releaseSessionFn =
      opts.releaseSessionFn ?? ((id: string) => releaseSession(id));
    this.releaseBeaconFn =
      opts.releaseBeaconFn ?? ((id: string) => releaseSessionBeacon(id));
    this.nowMs =
      opts.nowMs ??
      (() =>
        typeof performance !== "undefined" &&
        typeof performance.now === "function"
          ? performance.now()
          : Date.now());
    this.statsIntervalMs = opts.statsIntervalMs ?? 1000;
    this.webrtcVideoElement = opts.webrtcVideoElement ?? null;
    this.audioPlayer =
      opts.audioPlayer ??
      new WebAudioStreamPlayer({
        initialMuted: opts.initialAudioMuted ?? false,
      });
    this.maxReconnectAttempts =
      opts.maxReconnectAttempts ?? (opts.autoReconnect ? 3 : 0);
    this.reconnectBaseDelayMs = opts.reconnectBaseDelayMs ?? 400;

    if (opts.touchElement) {
      this.attachTouchSurface(opts.touchElement, opts.getTouchSurfaceRect);
    }
  }

  get transportMode(): SessionTransportMode {
    return this.activeTransportMode;
  }

  attachWebRTCVideoSurface(video: HTMLVideoElement | null): void {
    this.webrtcVideoElement = video;
  }

  attachTouchSurface(
    element: HTMLElement,
    getSurfaceRect?: () => SurfaceRectLike
  ): void {
    if (this.disposed) {
      return;
    }
    this.touchBinder?.destroy();
    this.touchBinder = new TouchSurfaceBinder({
      element,
      getSurfaceRect,
      getCodedSize: () => this.getCodedSize(),
      onTouch: (ev) => this.sendTouch(ev),
      onScroll: (ev) => this.sendScroll(ev),
    });
  }

  addInputObserver(observer: SessionInputObserver): () => void {
    if (this.disposed) {
      return () => {};
    }
    this.inputObservers.add(observer);
    return () => {
      this.inputObservers.delete(observer);
    };
  }

  getCodedSize(): { width: number; height: number } | null {
    if (
      !this.screenMeta ||
      this.screenMeta.codedWidth <= 0 ||
      this.screenMeta.codedHeight <= 0
    ) {
      return null;
    }
    return {
      width: this.screenMeta.codedWidth,
      height: this.screenMeta.codedHeight,
    };
  }

  getState(): SessionConnectionState {
    return this.state;
  }

  getQualityPreset(): QualityPresetName {
    return this.qualityPreset;
  }

  async connect(): Promise<void> {
    if (this.disposed || this.ws !== null) {
      return;
    }
    this.clearReconnectTimer();

    this.setState("connecting");
    const streamPath = `/api/v1/sessions/${encodeURIComponent(this.sessionId)}/stream`;

    let wsUrl: string;
    try {
      wsUrl = await this.buildWsUrl(streamPath);
    } catch (err) {
      if (!this.disposed) {
        const msg = err instanceof Error ? err.message : "Failed to build WS URL";
        if (
          this.hadConnectedOnce &&
          this.reconnectAttempts < this.maxReconnectAttempts
        ) {
          this.scheduleWsReconnect(msg);
          return;
        }
        this.setState("error", msg);
      }
      throw err;
    }

    if (this.disposed) {
      return;
    }

    if (typeof window !== "undefined") {
      window.removeEventListener("pagehide", this.handlePageHide);
      window.addEventListener("pagehide", this.handlePageHide);
    }

    const socket = this.createWebSocket(wsUrl);
    socket.binaryType = "arraybuffer";
    this.ws = socket;

    socket.onopen = () => {
      if (this.disposed || this.ws !== socket) {
        return;
      }
      const isReconnect = this.hadConnectedOnce;
      this.hadConnectedOnce = true;
      this.reconnectAttempts = 0;
      this.windowStartedAtMs = this.nowMs();
      this.framesInWindow = 0;
      this.bytesInWindow = 0;
      this.setState("connected");
      if (isReconnect) {
        // Request fresh SPS/PPS & keyframe immediately after Wi-Fi glitch recovery
        const cfg = QUALITY_PRESETS[this.qualityPreset];
        if (cfg) {
          this.sendBinary(encodeSetQualityFrame(this.nowUs(), cfg));
        }
      }
      this.sendPing();
      this.startStatsInterval();
      this.emitStats();
    };

    socket.onmessage = (ev: MessageEvent) => {
      if (this.disposed || this.ws !== socket) {
        return;
      }
      if (ev.data instanceof ArrayBuffer) {
        this.handleIncomingBinary(new Uint8Array(ev.data), "ws");
      } else if (ArrayBuffer.isView(ev.data)) {
        this.handleIncomingBinary(
          new Uint8Array(ev.data.buffer, ev.data.byteOffset, ev.data.byteLength),
          "ws"
        );
      }
    };

    socket.onerror = () => {
      if (this.disposed || this.ws !== socket) {
        return;
      }
      if (this.maxReconnectAttempts <= 0) {
        this.setState("error", "WebSocket transport error");
      }
    };

    socket.onclose = (ev: CloseEvent) => {
      if (this.disposed || this.ws !== socket) {
        return;
      }
      this.ws = null;
      this.stopStatsInterval();
      const code = typeof ev?.code === "number" ? ev.code : 1006;
      const reason =
        typeof ev?.reason === "string" && ev.reason.length > 0
          ? ev.reason
          : "stream_closed";
      const isEvictedOrRejected =
        code === 1008 ||
        code === 4401 ||
        code === 4403 ||
        code === 4409 ||
        /evict|takeover|lease|unauthorized|forbidden/i.test(reason);

      if (
        !isEvictedOrRejected &&
        this.reconnectAttempts < this.maxReconnectAttempts
      ) {
        this.scheduleWsReconnect(reason);
        return;
      }
      this.setState("closed", reason);
    };
  }

  private clearReconnectTimer(): void {
    if (this.reconnectTimer !== null) {
      clearTimeout(this.reconnectTimer);
      this.reconnectTimer = null;
    }
  }

  private scheduleWsReconnect(lastReason: string): void {
    if (this.disposed) {
      return;
    }
    this.clearReconnectTimer();
    const attempt = ++this.reconnectAttempts;
    const delayMs = this.reconnectBaseDelayMs * Math.pow(2, attempt - 1);
    this.wsNeedsKeyframe = true;
    this.setState(
      "connecting",
      `网络波动 (${lastReason})，正在第 ${attempt}/${this.maxReconnectAttempts} 次自动重连...`
    );
    this.reconnectTimer = setTimeout(() => {
      this.reconnectTimer = null;
      if (!this.disposed) {
        void this.connect().catch(() => undefined);
      }
    }, delayMs);
  }

  private readonly handlePageHide = (): void => {
    if (!this.releasedOnServer) {
      this.releasedOnServer = true;
      this.releaseBeaconFn(this.sessionId);
    }
    this.dispose(false);
  };

  private setState(next: SessionConnectionState, reason?: string): void {
    this.state = next;
    this.onStateChange?.(next, reason);
  }

  private nowUs(): number {
    return Math.max(1, Math.round(this.nowMs() * 1000));
  }

  async switchTransportMode(mode: SessionTransportMode): Promise<boolean> {
    if (this.disposed) {
      return false;
    }
    const gen = ++this.webrtcSwitchGen;

    if (mode === "ws") {
      const wasWebRTC =
        this.activeTransportMode === "webrtc" || this.pc !== null;
      this.teardownWebRTC();
      if (wasWebRTC) {
        this.wsNeedsKeyframe = true;
      }
      this.activeTransportMode = "ws";
      this.emitStats();
      return true;
    }

    const pcFactory =
      this.createPeerConnection ??
      (typeof RTCPeerConnection === "function"
        ? (cfg?: RTCConfiguration) => new RTCPeerConnection(cfg)
        : null);
    if (!pcFactory) {
      this.activeTransportMode = "ws";
      this.emitStats();
      return false;
    }

    this.teardownWebRTC();

    try {
      const pc = pcFactory();
      this.pc = pc;
      this.lastRtcFramesDecoded = 0;
      this.lastRtcBytesReceived = 0;

      const controlChannel = pc.createDataChannel("control");
      controlChannel.binaryType = "arraybuffer";
      this.controlChannel = controlChannel;

      controlChannel.onopen = () => {
        if (this.disposed || this.pc !== pc) {
          return;
        }
        this.sendPing();
        this.emitStats();
      };

      controlChannel.onmessage = (ev: MessageEvent) => {
        if (this.disposed || this.pc !== pc) {
          return;
        }
        if (ev.data instanceof ArrayBuffer) {
          this.handleIncomingBinary(new Uint8Array(ev.data), "webrtc");
        } else if (ArrayBuffer.isView(ev.data)) {
          this.handleIncomingBinary(
            new Uint8Array(
              ev.data.buffer,
              ev.data.byteOffset,
              ev.data.byteLength
            ),
            "webrtc"
          );
        }
      };

      controlChannel.onclose = () => {
        if (
          this.disposed ||
          this.pc !== pc ||
          this.controlChannel !== controlChannel
        ) {
          return;
        }
        this.fallbackWebRTCToWs();
      };

      pc.addTransceiver("video", { direction: "recvonly" });

      pc.ontrack = (ev: RTCTrackEvent) => {
        if (this.disposed || this.pc !== pc) {
          return;
        }
        const stream =
          ev.streams?.[0] ??
          (typeof MediaStream === "function" && ev.track
            ? new MediaStream([ev.track])
            : null);
        if (this.webrtcVideoElement && stream) {
          this.webrtcVideoElement.srcObject = stream;
          try {
            const playPromise = this.webrtcVideoElement.play?.();
            if (playPromise && typeof playPromise.catch === "function") {
              void playPromise.catch(() => {});
            }
          } catch {
            // Ignore autoplay restriction in headless environments
          }
        }
        this.framesInWindow++;
        this.emitStats();
      };

      const fallbackToWsOnFailure = () => {
        if (this.disposed || this.pc !== pc) {
          return;
        }
        const iceState = pc.iceConnectionState;
        const connState = pc.connectionState;
        if (
          iceState === "failed" ||
          iceState === "closed" ||
          connState === "failed" ||
          connState === "closed"
        ) {
          this.fallbackWebRTCToWs();
          return;
        }

        const isDisconnected =
          iceState === "disconnected" || connState === "disconnected";
        if (isDisconnected) {
          if (this.webrtcDisconnectTimer === null) {
            this.webrtcDisconnectTimer = setTimeout(() => {
              this.webrtcDisconnectTimer = null;
              if (this.disposed || this.pc !== pc) {
                return;
              }
              if (
                pc.iceConnectionState === "disconnected" ||
                pc.iceConnectionState === "failed" ||
                pc.iceConnectionState === "closed" ||
                pc.connectionState === "disconnected" ||
                pc.connectionState === "failed" ||
                pc.connectionState === "closed"
              ) {
                this.fallbackWebRTCToWs();
              }
            }, 2500);
          }
          return;
        }

        if (
          iceState === "connected" ||
          iceState === "completed" ||
          connState === "connected"
        ) {
          this.clearWebRTCDisconnectTimer();
        }
      };
      pc.oniceconnectionstatechange = fallbackToWsOnFailure;
      pc.onconnectionstatechange = fallbackToWsOnFailure;

      const offer = await pc.createOffer();
      if (this.disposed || gen !== this.webrtcSwitchGen || this.pc !== pc) {
        this.teardownWebRTC();
        return false;
      }
      await pc.setLocalDescription(offer);
      await this.waitForIceGathering(pc, 450);
      if (this.disposed || gen !== this.webrtcSwitchGen || this.pc !== pc) {
        this.teardownWebRTC();
        return false;
      }

      const localDesc = pc.localDescription ?? offer;
      const answer = await this.negotiateWebRTCFn(this.sessionId, {
        sdp: localDesc.sdp ?? "",
        type: localDesc.type || "offer",
      });
      if (this.disposed || gen !== this.webrtcSwitchGen || this.pc !== pc) {
        this.teardownWebRTC();
        return false;
      }

      if (
        Array.isArray(answer.iceServers) &&
        answer.iceServers.length > 0 &&
        typeof pc.setConfiguration === "function"
      ) {
        try {
          pc.setConfiguration({ iceServers: answer.iceServers });
        } catch {
          // Optional post-offer ICE configuration hint
        }
      }

      await pc.setRemoteDescription({
        type: (answer.type as RTCSdpType) || "answer",
        sdp: answer.sdp,
      });
      if (this.disposed || gen !== this.webrtcSwitchGen || this.pc !== pc) {
        this.teardownWebRTC();
        return false;
      }

      this.activeTransportMode = "webrtc";
      this.wsNeedsKeyframe = true;
      this.sendPing();
      this.emitStats();
      return true;
    } catch {
      this.teardownWebRTC();
      this.activeTransportMode = "ws";
      this.emitStats();
      return false;
    }
  }

  private waitForIceGathering(
    pc: RTCPeerConnection,
    maxWaitMs: number
  ): Promise<void> {
    if (
      !pc.iceGatheringState ||
      pc.iceGatheringState === "complete" ||
      (typeof navigator !== "undefined" &&
        /jsdom/i.test(navigator.userAgent || ""))
    ) {
      return Promise.resolve();
    }
    return new Promise<void>((resolve) => {
      let settled = false;
      const finish = () => {
        if (settled) {
          return;
        }
        settled = true;
        clearTimeout(timer);
        if (typeof pc.removeEventListener === "function") {
          pc.removeEventListener("icegatheringstatechange", onStateChange);
          pc.removeEventListener("icecandidate", onCandidate);
        }
        resolve();
      };
      const onStateChange = () => {
        if (pc.iceGatheringState === "complete") {
          finish();
        }
      };
      const onCandidate = (ev: RTCPeerConnectionIceEvent) => {
        if (ev.candidate === null) {
          finish();
        }
      };
      const timer = setTimeout(finish, maxWaitMs);
      if (typeof pc.addEventListener === "function") {
        pc.addEventListener("icegatheringstatechange", onStateChange);
        pc.addEventListener("icecandidate", onCandidate);
      } else {
        finish();
      }
    });
  }

  private clearWebRTCDisconnectTimer(): void {
    if (this.webrtcDisconnectTimer !== null) {
      clearTimeout(this.webrtcDisconnectTimer);
      this.webrtcDisconnectTimer = null;
    }
  }

  private fallbackWebRTCToWs(): void {
    if (this.disposed) {
      return;
    }
    const wasWebRTC =
      this.activeTransportMode === "webrtc" || this.pc !== null;
    this.webrtcSwitchGen++;
    this.teardownWebRTC();
    if (wasWebRTC) {
      this.wsNeedsKeyframe = true;
    }
    this.activeTransportMode = "ws";
    this.emitStats();
  }

  private teardownWebRTC(): void {
    this.clearWebRTCDisconnectTimer();
    if (this.controlChannel) {
      const dc = this.controlChannel;
      this.controlChannel = null;
      dc.onopen = null;
      dc.onmessage = null;
      dc.onerror = null;
      dc.onclose = null;
      try {
        dc.close();
      } catch {
        // Ignore already-closed DataChannel
      }
    }

    if (this.pc) {
      const peer = this.pc;
      this.pc = null;
      peer.ontrack = null;
      peer.oniceconnectionstatechange = null;
      peer.onconnectionstatechange = null;
      try {
        peer.close();
      } catch {
        // Ignore already-closed PeerConnection
      }
    }

    if (this.webrtcVideoElement) {
      try {
        if (this.webrtcVideoElement.srcObject) {
          this.webrtcVideoElement.srcObject = null;
        }
      } catch {
        // Ignore media element cleanup errors
      }
    }
  }

  private sendBinary(frame: Uint8Array): boolean {
    if (this.disposed) {
      return false;
    }
    if (
      this.activeTransportMode === "webrtc" &&
      this.controlChannel &&
      this.controlChannel.readyState === "open"
    ) {
      try {
        const copy = new Uint8Array(frame.byteLength);
        copy.set(frame);
        this.controlChannel.send(copy);
        return true;
      } catch {
        // Fall through to Binary WebSocket standby channel
      }
    }
    if (!this.ws || this.ws.readyState !== WS_OPEN) {
      return false;
    }
    try {
      this.ws.send(frame);
      return true;
    } catch {
      return false;
    }
  }

  private sendPing(): void {
    const sentAtMs = this.nowMs();
    let tsUs = Math.max(1, Math.round(sentAtMs * 1000));
    while (this.pendingPings.has(tsUs)) {
      tsUs++;
    }
    if (this.pendingPings.size >= MAX_PENDING_PINGS) {
      const oldestKey = this.pendingPings.keys().next().value;
      if (oldestKey !== undefined) {
        this.pendingPings.delete(oldestKey);
      }
    }
    this.pendingPings.set(tsUs, sentAtMs);
    if (!this.sendBinary(encodePingFrame(tsUs))) {
      this.pendingPings.delete(tsUs);
    }
  }

  private startStatsInterval(): void {
    this.stopStatsInterval();
    this.statsTimer = setInterval(() => {
      if (this.disposed) {
        return;
      }
      if (
        this.activeTransportMode === "webrtc" &&
        this.pc &&
        typeof this.pc.getStats === "function"
      ) {
        void this.pc
          .getStats()
          .then((report) => {
            if (this.disposed || this.activeTransportMode !== "webrtc") {
              return;
            }
            report.forEach((stat: Record<string, unknown>) => {
              if (stat.type === "inbound-rtp" && stat.kind === "video") {
                const decoded =
                  typeof stat.framesDecoded === "number"
                    ? stat.framesDecoded
                    : 0;
                const bytes =
                  typeof stat.bytesReceived === "number"
                    ? stat.bytesReceived
                    : 0;
                if (decoded >= this.lastRtcFramesDecoded) {
                  this.framesInWindow += decoded - this.lastRtcFramesDecoded;
                }
                if (bytes >= this.lastRtcBytesReceived) {
                  this.bytesInWindow += bytes - this.lastRtcBytesReceived;
                }
                this.lastRtcFramesDecoded = decoded;
                this.lastRtcBytesReceived = bytes;
              }
            });
          })
          .catch(() => undefined);
      }

      const now = this.nowMs();
      const elapsedSec = Math.max(
        0.001,
        (now - this.windowStartedAtMs) / 1000
      );
      this.fps = Math.round(this.framesInWindow / elapsedSec);
      this.kbps = Math.round((this.bytesInWindow * 8) / 1000 / elapsedSec);
      this.framesInWindow = 0;
      this.bytesInWindow = 0;
      this.windowStartedAtMs = now;

      this.sendPing();
      this.emitStats();
    }, this.statsIntervalMs);
  }

  private stopStatsInterval(): void {
    if (this.statsTimer !== null) {
      clearInterval(this.statsTimer);
      this.statsTimer = null;
    }
  }

  private emitStats(): void {
    if (this.disposed || !this.onStats) {
      return;
    }
    const activeEngine: DecoderEngineName =
      this.activeTransportMode === "webrtc"
        ? "WebRTC H.264"
        : this.decoder.engineName;
    this.onStats({
      fps: this.fps,
      kbps: this.kbps,
      rttMs: this.rttMs,
      engineName: activeEngine,
      transportMode: this.activeTransportMode,
      qualityPreset: this.qualityPreset,
      codedWidth: this.screenMeta?.codedWidth ?? 0,
      codedHeight: this.screenMeta?.codedHeight ?? 0,
      physicalWidth: this.screenMeta?.physicalWidth ?? 0,
      physicalHeight: this.screenMeta?.physicalHeight ?? 0,
      rotation: this.screenMeta?.rotation ?? 0,
      audioActive: this.audioActive,
      audioMuted: this.audioPlayer.isMuted(),
    });
  }

  private handleIncomingBinary(
    bytes: Uint8Array,
    source: SessionTransportMode = "ws"
  ): void {
    if (this.activeTransportMode === "webrtc" && source === "ws") {
      const frameTypeByte = bytes.byteLength >= 2 ? bytes[1] : 0;
      if (frameTypeByte === FrameType.VideoConfig) {
        try {
          const decodedCfg = decodeFrame(bytes);
          if (decodedCfg.header.type === FrameType.VideoConfig) {
            this.decoder.onConfig(decodedCfg.payload);
            this.wsNeedsKeyframe = true;
          }
        } catch {
          // Ignore malformed WS VideoConfig frame
        }
        return;
      }
      if (
        frameTypeByte !== FrameType.AudioConfig &&
        frameTypeByte !== FrameType.AudioPacket
      ) {
        if (this.controlChannel?.readyState === "open") {
          return;
        }
        // Before DataChannel reaches open state, ignore duplicate WS video chunks while still allowing initial SCREEN_META
        if (
          frameTypeByte === FrameType.VideoKeyframe ||
          frameTypeByte === FrameType.VideoPFrame ||
          frameTypeByte === FrameType.VideoJpeg
        ) {
          return;
        }
      }
    }
    this.bytesInWindow += bytes.byteLength;

    let decoded: ReturnType<typeof decodeFrame>;
    try {
      decoded = decodeFrame(bytes);
    } catch {
      return;
    }

    const { header, payload } = decoded;
    switch (header.type) {
      case FrameType.ScreenMeta: {
        try {
          const meta = decodeScreenMeta(header, payload);
          this.screenMeta = meta;
          this.onScreenMeta?.(meta);
          this.emitStats();
        } catch {
          // Ignore malformed SCREEN_META frame
        }
        break;
      }

      case FrameType.VideoConfig: {
        this.decoder.onConfig(payload);
        break;
      }

      case FrameType.VideoKeyframe: {
        if (source === "ws") {
          this.wsNeedsKeyframe = false;
        }
        this.framesInWindow++;
        this.decoder.onVideoChunk(true, header.timestampUs, payload);
        break;
      }

      case FrameType.VideoPFrame: {
        if (source === "ws" && this.wsNeedsKeyframe) {
          break;
        }
        this.framesInWindow++;
        this.decoder.onVideoChunk(false, header.timestampUs, payload);
        break;
      }

      case FrameType.VideoJpeg: {
        this.framesInWindow++;
        const prevEngine = this.decoder.engineName;
        this.decoder.onJpegFrame?.(payload);
        if (this.decoder.engineName !== prevEngine) {
          this.emitStats();
        }
        break;
      }

      case FrameType.AudioConfig: {
        try {
          const cfg = decodeAudioConfig(header, payload);
          this.audioPlayer.configure(cfg);
          if (!this.audioActive) {
            this.audioActive = true;
          }
          this.emitStats();
        } catch {
          // Ignore malformed AUDIO_CONFIG frame
        }
        break;
      }

      case FrameType.AudioPacket: {
        if (!this.audioActive) {
          this.audioActive = true;
          this.emitStats();
        }
        this.audioPlayer.feedPcmPacket(payload);
        break;
      }

      case FrameType.ClipboardEvent: {
        try {
          const text = decodeClipboardEvent(header, payload);
          this.onClipboard?.(text);
        } catch {
          // Ignore invalid UTF-8 payload
        }
        break;
      }

      case FrameType.Pong: {
        const sentAtMs = this.pendingPings.get(header.timestampUs);
        if (sentAtMs !== undefined) {
          this.pendingPings.delete(header.timestampUs);
          this.rttMs = Math.max(
            0,
            Math.round((this.nowMs() - sentAtMs) * 10) / 10
          );
        } else {
          const fallbackRtt = (this.nowMs() * 1000 - header.timestampUs) / 1000;
          if (Number.isFinite(fallbackRtt) && fallbackRtt >= 0) {
            this.rttMs = Math.round(fallbackRtt * 10) / 10;
          }
        }
        this.emitStats();
        break;
      }

      default:
        break;
    }
  }

  sendTouch(ev: TouchEventPayload): void {
    this.sendBinary(encodeTouchFrame(this.nowUs(), ev));
    for (const obs of this.inputObservers) {
      try {
        obs.onTouch?.(ev);
      } catch {
        // Observer errors must never delay or disrupt live control transmission
      }
    }
  }

  sendScroll(ev: ScrollEventPayload): void {
    this.sendBinary(encodeScrollFrame(this.nowUs(), ev));
  }

  sendKey(
    keyCode: AndroidKeyCode | number,
    action: KeyAction = KeyAction.Click,
    metaState = 0
  ): void {
    this.sendBinary(
      encodeKeyFrame(this.nowUs(), {
        action,
        keyCode,
        metaState,
      })
    );
    for (const obs of this.inputObservers) {
      try {
        obs.onKey?.(Number(keyCode), action);
      } catch {
        // Ignore observer errors
      }
    }
  }

  sendText(text: string): void {
    if (!text) {
      return;
    }
    this.sendBinary(encodeTextInjectFrame(this.nowUs(), text));
    for (const obs of this.inputObservers) {
      try {
        obs.onText?.(text);
      } catch {
        // Ignore observer errors
      }
    }
  }

  setClipboard(text: string, paste = true): void {
    this.sendBinary(encodeSetClipboardFrame(this.nowUs(), paste, text));
  }

  setQuality(preset: QualityPresetName): void {
    const cfg = QUALITY_PRESETS[preset];
    if (!cfg) {
      return;
    }
    this.qualityPreset = preset;
    this.sendBinary(encodeSetQualityFrame(this.nowUs(), cfg));
    this.emitStats();
  }

  sendDeviceCommand(cmd: DeviceCommandType): void {
    this.sendBinary(encodeDeviceCommandFrame(this.nowUs(), cmd));
  }

  rotateScreen(): void {
    this.sendDeviceCommand(DeviceCommandType.Rotate);
  }

  volumeUp(): void {
    this.sendDeviceCommand(DeviceCommandType.VolumeUp);
  }

  volumeDown(): void {
    this.sendDeviceCommand(DeviceCommandType.VolumeDown);
  }

  volumeMute(): void {
    this.sendDeviceCommand(DeviceCommandType.VolumeMute);
  }

  setAudioMuted(muted: boolean): void {
    if (this.disposed) {
      return;
    }
    this.audioPlayer.setMuted(muted);
    this.emitStats();
  }

  isAudioMuted(): boolean {
    return this.audioPlayer.isMuted();
  }

  unlockAudio(): void {
    if (this.disposed) {
      return;
    }
    this.audioPlayer.unlock();
  }

  private captureWebRTCVideoPng(): Promise<Blob | null> {
    const vid = this.webrtcVideoElement;
    if (!vid || typeof document === "undefined") {
      return Promise.resolve(null);
    }
    const w = vid.videoWidth || vid.clientWidth;
    const h = vid.videoHeight || vid.clientHeight;
    if (w <= 0 || h <= 0) {
      return Promise.resolve(null);
    }
    const offscreen = document.createElement("canvas");
    offscreen.width = w;
    offscreen.height = h;
    const ctx = offscreen.getContext("2d");
    if (!ctx || typeof offscreen.toBlob !== "function") {
      return Promise.resolve(null);
    }
    try {
      ctx.drawImage(vid, 0, 0, w, h);
    } catch {
      return Promise.resolve(null);
    }
    return new Promise<Blob | null>((resolve) => {
      try {
        offscreen.toBlob((b) => resolve(b), "image/png");
      } catch {
        resolve(null);
      }
    });
  }

  async downloadScreenshot(
    filenamePrefix?: string,
    exactFilename?: string
  ): Promise<Blob | null> {
    if (this.disposed) {
      return null;
    }
    let blob: Blob | null = null;
    if (this.activeTransportMode === "webrtc") {
      blob = await this.captureWebRTCVideoPng();
    }
    if (!blob) {
      blob = await this.decoder.capturePngBlob();
    }
    if (!blob) {
      return null;
    }

    let filename = exactFilename?.trim() || "";
    if (!filename) {
      const rawModel =
        (filenamePrefix ?? this.deviceModel).trim() || this.serial;
      const safeModel = rawModel.replace(/[^a-zA-Z0-9._-]+/g, "_");
      const ts = new Date()
        .toISOString()
        .replace(/[:.]/g, "-")
        .replace("T", "_")
        .slice(0, 19);
      filename = `AeroTest_${safeModel}_${ts}.png`;
    }

    if (
      typeof document !== "undefined" &&
      typeof URL !== "undefined" &&
      typeof URL.createObjectURL === "function"
    ) {
      const objUrl = URL.createObjectURL(blob);
      try {
        const anchor = document.createElement("a");
        anchor.href = objUrl;
        anchor.download = filename;
        anchor.style.display = "none";
        document.body.appendChild(anchor);
        anchor.click();
        anchor.remove();
      } finally {
        if (typeof URL.revokeObjectURL === "function") {
          URL.revokeObjectURL(objUrl);
        }
      }
    }

    return blob;
  }

  /**
   * Single-point idempotent resource release.
   * Stops telemetry timers, detaches pointer/pagehide listeners, closes WebSocket,
   * destroys VideoDecoderEngine, and releases the exclusive session lease without touching browser routing.
   */
  dispose(releaseOnServer = true): void {
    if (this.disposed) {
      return;
    }
    this.disposed = true;

    this.clearReconnectTimer();
    this.stopStatsInterval();
    this.pendingPings.clear();
    this.inputObservers.clear();

    if (typeof window !== "undefined") {
      window.removeEventListener("pagehide", this.handlePageHide);
    }

    if (this.touchBinder) {
      this.touchBinder.destroy();
      this.touchBinder = null;
    }

    this.teardownWebRTC();

    if (this.ws) {
      const sock = this.ws;
      this.ws = null;
      sock.onopen = null;
      sock.onmessage = null;
      sock.onerror = null;
      sock.onclose = null;
      try {
        sock.close(1000, "client_dispose");
      } catch {
        // Ignore close errors on already-closed socket
      }
    }

    this.audioPlayer.destroy();
    this.decoder.destroy();

    if (releaseOnServer && !this.releasedOnServer) {
      this.releasedOnServer = true;
      void this.releaseSessionFn(this.sessionId).catch(() => {
        this.releaseBeaconFn(this.sessionId);
      });
    }

    this.setState("closed", "disposed");
  }
}
