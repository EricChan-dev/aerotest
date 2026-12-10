import {
  AndroidKeyCode,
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
} from "@aerotest/protocol";
import {
  buildAuthenticatedWsUrl,
  releaseSession,
  releaseSessionBeacon,
} from "../../lib/api";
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

export interface SessionHudStats {
  fps: number;
  kbps: number;
  rttMs: number | null;
  engineName: DecoderEngineName;
  qualityPreset: QualityPresetName;
  codedWidth: number;
  codedHeight: number;
  physicalWidth: number;
  physicalHeight: number;
  rotation: number;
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

  onStateChange?: (state: SessionConnectionState, reason?: string) => void;
  onScreenMeta?: (meta: ScreenMeta) => void;
  onStats?: (stats: SessionHudStats) => void;
  onClipboard?: (text: string) => void;

  buildWsUrl?: (path: string) => Promise<string>;
  createWebSocket?: (url: string) => WebSocketLike;
  releaseSessionFn?: (sessionId: string) => Promise<unknown>;
  releaseBeaconFn?: (sessionId: string) => boolean;
  nowMs?: () => number;
  statsIntervalMs?: number;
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
  private readonly releaseSessionFn: (sessionId: string) => Promise<unknown>;
  private readonly releaseBeaconFn: (sessionId: string) => boolean;
  private readonly nowMs: () => number;
  private readonly statsIntervalMs: number;

  private ws: WebSocketLike | null = null;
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

    if (opts.touchElement) {
      this.attachTouchSurface(opts.touchElement, opts.getTouchSurfaceRect);
    }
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

    this.setState("connecting");
    const streamPath = `/api/v1/sessions/${encodeURIComponent(this.sessionId)}/stream`;

    let wsUrl: string;
    try {
      wsUrl = await this.buildWsUrl(streamPath);
    } catch (err) {
      if (!this.disposed) {
        const msg = err instanceof Error ? err.message : "Failed to build WS URL";
        this.setState("error", msg);
      }
      throw err;
    }

    if (this.disposed) {
      return;
    }

    if (typeof window !== "undefined") {
      window.addEventListener("pagehide", this.handlePageHide);
    }

    const socket = this.createWebSocket(wsUrl);
    socket.binaryType = "arraybuffer";
    this.ws = socket;

    socket.onopen = () => {
      if (this.disposed) {
        return;
      }
      this.windowStartedAtMs = this.nowMs();
      this.framesInWindow = 0;
      this.bytesInWindow = 0;
      this.setState("connected");
      this.sendPing();
      this.startStatsInterval();
      this.emitStats();
    };

    socket.onmessage = (ev: MessageEvent) => {
      if (this.disposed) {
        return;
      }
      if (ev.data instanceof ArrayBuffer) {
        this.handleIncomingBinary(new Uint8Array(ev.data));
      } else if (ArrayBuffer.isView(ev.data)) {
        this.handleIncomingBinary(
          new Uint8Array(ev.data.buffer, ev.data.byteOffset, ev.data.byteLength)
        );
      }
    };

    socket.onerror = () => {
      if (this.disposed) {
        return;
      }
      this.setState("error", "WebSocket transport error");
    };

    socket.onclose = (ev: CloseEvent) => {
      if (this.disposed) {
        return;
      }
      this.stopStatsInterval();
      const reason =
        typeof ev?.reason === "string" && ev.reason.length > 0
          ? ev.reason
          : "stream_closed";
      this.setState("closed", reason);
    };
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

  private sendBinary(frame: Uint8Array): boolean {
    if (this.disposed || !this.ws || this.ws.readyState !== WS_OPEN) {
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
    this.onStats({
      fps: this.fps,
      kbps: this.kbps,
      rttMs: this.rttMs,
      engineName: this.decoder.engineName,
      qualityPreset: this.qualityPreset,
      codedWidth: this.screenMeta?.codedWidth ?? 0,
      codedHeight: this.screenMeta?.codedHeight ?? 0,
      physicalWidth: this.screenMeta?.physicalWidth ?? 0,
      physicalHeight: this.screenMeta?.physicalHeight ?? 0,
      rotation: this.screenMeta?.rotation ?? 0,
    });
  }

  private handleIncomingBinary(bytes: Uint8Array): void {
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
        this.framesInWindow++;
        this.decoder.onVideoChunk(true, header.timestampUs, payload);
        break;
      }

      case FrameType.VideoPFrame: {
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

  async downloadScreenshot(filenamePrefix?: string): Promise<Blob | null> {
    if (this.disposed) {
      return null;
    }
    const blob = await this.decoder.capturePngBlob();
    if (!blob) {
      return null;
    }

    const rawModel = (filenamePrefix ?? this.deviceModel).trim() || this.serial;
    const safeModel = rawModel.replace(/[^a-zA-Z0-9._-]+/g, "_");
    const ts = new Date()
      .toISOString()
      .replace(/[:.]/g, "-")
      .replace("T", "_")
      .slice(0, 19);
    const filename = `AeroTest_${safeModel}_${ts}.png`;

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
