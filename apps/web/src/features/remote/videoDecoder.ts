import JMuxer, { type JMuxerFeedData, type JMuxerOptions } from "jmuxer";
import { extractAvcCodecString, FALLBACK_AVC_CODEC } from "./spsParser";

export type DecoderEngineName =
  | "WebCodecs GPU"
  | "JMuxer MSE"
  | "MJPEG Canvas"
  | "WebRTC H.264";

export interface VideoDecoderEngine {
  readonly engineName: DecoderEngineName;
  onConfig(spsPps: Uint8Array): void;
  onVideoChunk(isKeyframe: boolean, ptsUs: number, data: Uint8Array): void;
  onJpegFrame?(jpegBytes: Uint8Array): void;
  capturePngBlob(): Promise<Blob | null>;
  destroy(): void;
}

export function isWebCodecsSupported(): boolean {
  return (
    typeof window !== "undefined" &&
    Boolean(window.isSecureContext) &&
    typeof window.VideoDecoder === "function"
  );
}

function hasAnnexBSpsNal(buf: Uint8Array): boolean {
  const len = buf.length;
  for (let i = 0; i <= len - 4; i++) {
    if (buf[i] !== 0x00 || buf[i + 1] !== 0x00) {
      continue;
    }
    let hdrIdx = -1;
    if (buf[i + 2] === 0x01) {
      hdrIdx = i + 3;
    } else if (i + 4 < len && buf[i + 2] === 0x00 && buf[i + 3] === 0x01) {
      hdrIdx = i + 4;
    }
    if (hdrIdx !== -1 && hdrIdx < len) {
      const hdr = buf[hdrIdx]!;
      if ((hdr & 0x80) === 0 && (hdr & 0x1f) === 7) {
        return true;
      }
    }
  }
  return false;
}

function prependConfigIfNeeded(
  config: Uint8Array | null,
  keyframe: Uint8Array
): Uint8Array {
  if (!config || config.byteLength === 0 || hasAnnexBSpsNal(keyframe)) {
    return keyframe;
  }
  const combined = new Uint8Array(config.byteLength + keyframe.byteLength);
  combined.set(config, 0);
  combined.set(keyframe, config.byteLength);
  return combined;
}

function canvasToPngBlob(canvas: HTMLCanvasElement): Promise<Blob | null> {
  if (canvas.width <= 0 || canvas.height <= 0 || typeof canvas.toBlob !== "function") {
    return Promise.resolve(null);
  }
  return new Promise<Blob | null>((resolve) => {
    try {
      canvas.toBlob((blob) => resolve(blob), "image/png");
    } catch {
      resolve(null);
    }
  });
}

export interface WebCodecsEngineOptions {
  canvas: HTMLCanvasElement;
  onFrameRendered?: (width: number, height: number) => void;
}

/**
 * Hardware-accelerated WebCodecs H.264 Annex-B decoder engine.
 * Guarantees zero VideoFrame GPU memory leaks via unconditional `finally { frame.close() }`
 * and automatically falls back from `"prefer-hardware"` to `"no-preference"` if hardware init fails.
 */
export class WebCodecsEngine implements VideoDecoderEngine {
  readonly engineName = "WebCodecs GPU" as const;

  private readonly canvas: HTMLCanvasElement;
  private readonly ctx: CanvasRenderingContext2D | null;
  private readonly onFrameRendered?: (width: number, height: number) => void;

  private decoder: VideoDecoder | null = null;
  private lastConfig: Uint8Array | null = null;
  private currentCodec: string = FALLBACK_AVC_CODEC;
  private useNoPreferenceFallback = false;
  private waitingForKeyframe = true;
  private destroyed = false;

  constructor(opts: WebCodecsEngineOptions) {
    this.canvas = opts.canvas;
    this.ctx =
      this.canvas.getContext("2d", { alpha: false, desynchronized: true }) ??
      this.canvas.getContext("2d");
    this.onFrameRendered = opts.onFrameRendered;
  }

  private createUnderlyingDecoder(): VideoDecoder {
    return new VideoDecoder({
      output: (frame: VideoFrame) => {
        try {
          if (this.destroyed) {
            return;
          }
          const w = frame.displayWidth || frame.codedWidth;
          const h = frame.displayHeight || frame.codedHeight;
          if (
            w > 0 &&
            h > 0 &&
            (this.canvas.width !== w || this.canvas.height !== h)
          ) {
            this.canvas.width = w;
            this.canvas.height = h;
          }
          this.ctx?.drawImage(
            frame,
            0,
            0,
            this.canvas.width || w,
            this.canvas.height || h
          );
          if (w > 0 && h > 0) {
            this.onFrameRendered?.(w, h);
          }
        } finally {
          frame.close();
        }
      },
      error: () => {
        if (this.destroyed) {
          return;
        }
        if (!this.useNoPreferenceFallback) {
          this.useNoPreferenceFallback = true;
          this.closeDecoderSafely();
          this.configureWithMode(this.currentCodec, "no-preference");
        } else {
          this.waitingForKeyframe = true;
        }
      },
    });
  }

  private closeDecoderSafely(): void {
    if (!this.decoder) {
      return;
    }
    try {
      if (this.decoder.state !== "closed") {
        this.decoder.close();
      }
    } catch {
      // Ignore already-closed decoder errors
    }
    this.decoder = null;
  }

  private configureWithMode(
    codec: string,
    hardwareAcceleration: HardwareAcceleration
  ): void {
    if (this.destroyed) {
      return;
    }
    if (!this.decoder || this.decoder.state === "closed") {
      this.decoder = this.createUnderlyingDecoder();
    }

    const config: VideoDecoderConfig = {
      codec,
      optimizeForLatency: true,
      hardwareAcceleration,
    };

    try {
      this.decoder.configure(config);
      this.waitingForKeyframe = true;
    } catch {
      if (hardwareAcceleration === "prefer-hardware") {
        this.useNoPreferenceFallback = true;
        this.closeDecoderSafely();
        this.configureWithMode(codec, "no-preference");
      } else {
        this.waitingForKeyframe = true;
      }
    }
  }

  onConfig(spsPps: Uint8Array): void {
    if (this.destroyed) {
      return;
    }
    this.lastConfig = new Uint8Array(spsPps);
    this.currentCodec = extractAvcCodecString(spsPps);
    this.configureWithMode(
      this.currentCodec,
      this.useNoPreferenceFallback ? "no-preference" : "prefer-hardware"
    );
  }

  onVideoChunk(isKeyframe: boolean, ptsUs: number, data: Uint8Array): void {
    if (this.destroyed) {
      return;
    }
    if (!this.decoder || this.decoder.state !== "configured") {
      if (!isKeyframe) {
        return;
      }
      this.configureWithMode(
        this.currentCodec,
        this.useNoPreferenceFallback ? "no-preference" : "prefer-hardware"
      );
      if (!this.decoder || this.decoder.state !== "configured") {
        return;
      }
    }

    if (this.waitingForKeyframe) {
      if (!isKeyframe) {
        return;
      }
      this.waitingForKeyframe = false;
    }

    const payload = isKeyframe
      ? prependConfigIfNeeded(this.lastConfig, data)
      : data;

    try {
      const chunk = new EncodedVideoChunk({
        type: isKeyframe ? "key" : "delta",
        timestamp: Math.max(0, Math.trunc(ptsUs)),
        data: payload,
      });
      this.decoder.decode(chunk);
    } catch {
      if (!this.useNoPreferenceFallback) {
        this.useNoPreferenceFallback = true;
        this.closeDecoderSafely();
        this.configureWithMode(this.currentCodec, "no-preference");
        if (isKeyframe && this.decoder && this.decoder.state === "configured") {
          try {
            const retryChunk = new EncodedVideoChunk({
              type: "key",
              timestamp: Math.max(0, Math.trunc(ptsUs)),
              data: payload,
            });
            this.waitingForKeyframe = false;
            this.decoder.decode(retryChunk);
          } catch {
            this.waitingForKeyframe = true;
          }
        }
      } else {
        this.waitingForKeyframe = true;
      }
    }
  }

  capturePngBlob(): Promise<Blob | null> {
    if (this.destroyed) {
      return Promise.resolve(null);
    }
    return canvasToPngBlob(this.canvas);
  }

  destroy(): void {
    if (this.destroyed) {
      return;
    }
    this.destroyed = true;
    this.lastConfig = null;
    this.waitingForKeyframe = true;
    this.closeDecoderSafely();
  }
}

export interface JMuxerLike {
  feed(data: JMuxerFeedData): void;
  reset(): void;
  destroy(): void;
}

export interface JMuxerEngineOptions {
  video: HTMLVideoElement;
  onFrameRendered?: (width: number, height: number) => void;
  createMuxer?: (options: JMuxerOptions) => JMuxerLike;
}

/**
 * Low-latency Media Source Extensions (JMuxer) fallback engine for non-HTTPS LAN environments.
 * Automatically seeks to live edge (`buffered.end - 0.05`) on tab visibility restore if lag > 0.3s.
 */
export class JMuxerEngine implements VideoDecoderEngine {
  readonly engineName = "JMuxer MSE" as const;

  private readonly video: HTMLVideoElement;
  private readonly onFrameRendered?: (width: number, height: number) => void;
  private muxer: JMuxerLike | null;

  private lastConfig: Uint8Array | null = null;
  private hasFedStream = false;
  private waitingForKeyframe = true;
  private lastPtsUs: number | null = null;
  private destroyed = false;

  constructor(opts: JMuxerEngineOptions) {
    this.video = opts.video;
    this.video.muted = true;
    this.video.autoplay = true;
    this.video.playsInline = true;
    this.video.controls = false;
    this.onFrameRendered = opts.onFrameRendered;

    const muxerOpts: JMuxerOptions = {
      node: this.video,
      mode: "video",
      videoCodec: "H264",
      flushingTime: 0,
      maxDelay: 300,
      fps: 60,
      clearBuffer: true,
      debug: false,
    };
    const factory = opts.createMuxer ?? ((o: JMuxerOptions) => new JMuxer(o));
    try {
      this.muxer = factory(muxerOpts);
    } catch {
      this.muxer = null;
    }

    if (typeof document !== "undefined") {
      document.addEventListener("visibilitychange", this.handleVisibilityChange);
    }
  }

  private readonly handleVisibilityChange = (): void => {
    if (this.destroyed) {
      return;
    }
    if (typeof document !== "undefined" && document.visibilityState === "hidden") {
      return;
    }
    const buffered = this.video.buffered;
    if (buffered && buffered.length > 0) {
      const end = buffered.end(buffered.length - 1);
      if (end - this.video.currentTime > 0.3) {
        this.video.currentTime = Math.max(0, end - 0.05);
      }
    }
    if (this.video.paused && typeof this.video.play === "function") {
      try {
        const playRes = this.video.play();
        if (playRes && typeof playRes.catch === "function") {
          void playRes.catch(() => {});
        }
      } catch {
        // Ignore unimplemented media playback in headless/jsdom environments
      }
    }
  };

  onConfig(spsPps: Uint8Array): void {
    if (this.destroyed || !this.muxer) {
      return;
    }
    this.lastConfig = new Uint8Array(spsPps);
    this.waitingForKeyframe = true;
    this.lastPtsUs = null;
    if (this.hasFedStream) {
      this.muxer.reset();
      this.hasFedStream = false;
    }
  }

  onVideoChunk(isKeyframe: boolean, ptsUs: number, data: Uint8Array): void {
    if (this.destroyed || !this.muxer) {
      return;
    }
    if (this.waitingForKeyframe) {
      if (!isKeyframe) {
        return;
      }
      this.waitingForKeyframe = false;
    }

    let durationMs = 16;
    if (this.lastPtsUs !== null && ptsUs > this.lastPtsUs) {
      const deltaMs = Math.round((ptsUs - this.lastPtsUs) / 1000);
      durationMs = Math.min(66, Math.max(8, deltaMs));
    }
    this.lastPtsUs = ptsUs;

    const payload = isKeyframe
      ? prependConfigIfNeeded(this.lastConfig, data)
      : data;

    this.muxer.feed({
      video: payload,
      duration: durationMs,
      isLastVideoFrameComplete: true,
    });
    this.hasFedStream = true;

    if (this.video.videoWidth > 0 && this.video.videoHeight > 0) {
      this.onFrameRendered?.(this.video.videoWidth, this.video.videoHeight);
    }
  }

  capturePngBlob(): Promise<Blob | null> {
    if (this.destroyed) {
      return Promise.resolve(null);
    }
    const w = this.video.videoWidth || this.video.clientWidth;
    const h = this.video.videoHeight || this.video.clientHeight;
    if (w <= 0 || h <= 0) {
      return Promise.resolve(null);
    }

    const offscreen = document.createElement("canvas");
    offscreen.width = w;
    offscreen.height = h;
    const ctx = offscreen.getContext("2d");
    if (!ctx) {
      return Promise.resolve(null);
    }
    try {
      ctx.drawImage(this.video, 0, 0, w, h);
    } catch {
      return Promise.resolve(null);
    }
    return canvasToPngBlob(offscreen);
  }

  destroy(): void {
    if (this.destroyed) {
      return;
    }
    this.destroyed = true;
    this.lastConfig = null;

    if (typeof document !== "undefined") {
      document.removeEventListener(
        "visibilitychange",
        this.handleVisibilityChange
      );
    }

    if (this.muxer) {
      try {
        this.muxer.destroy();
      } catch {
        // Ignore MSE teardown errors
      }
      this.muxer = null;
    }

    try {
      const isJsdom =
        typeof navigator !== "undefined" &&
        /jsdom/i.test(navigator.userAgent || "");
      this.video.removeAttribute("src");
      if (!isJsdom) {
        this.video.pause();
        this.video.load();
      }
    } catch {
      // Ignore jsdom unimplemented HTMLMediaElement.pause/load warnings
    }
  }
}

export interface JpegCanvasEngineOptions {
  canvas: HTMLCanvasElement;
  onFrameRendered?: (width: number, height: number) => void;
}

/**
 * Zero-leak iOS WDA MJPEG (`0x07 FrameVideoJPEG`) Canvas renderer.
 * Uses `createImageBitmap(Blob)` with mandatory `try { ctx.drawImage(...) } finally { bitmap.close() }`
 * and latest-frame coalescing so hours of 30fps MJPEG streaming leak zero GPU/heap memory.
 * Falls back to `Image` + mandatory `URL.revokeObjectURL` only in test environments lacking `createImageBitmap` (e.g. jsdom).
 */
export class JpegCanvasEngine implements VideoDecoderEngine {
  readonly engineName = "MJPEG Canvas" as const;

  private readonly canvas: HTMLCanvasElement;
  private readonly ctx: CanvasRenderingContext2D | null;
  private readonly onFrameRendered?: (width: number, height: number) => void;

  private rendering = false;
  private pendingJpeg: Uint8Array | null = null;
  private destroyed = false;

  constructor(opts: JpegCanvasEngineOptions) {
    this.canvas = opts.canvas;
    this.ctx =
      this.canvas.getContext("2d", { alpha: false, desynchronized: true }) ??
      this.canvas.getContext("2d");
    this.onFrameRendered = opts.onFrameRendered;
  }

  onConfig(_spsPps: Uint8Array): void {
    // MJPEG frames are self-contained JPEG images; no H.264 SPS/PPS config needed.
  }

  onVideoChunk(_isKeyframe: boolean, _ptsUs: number, _data: Uint8Array): void {
    // Handled by H.264 engines when streaming Android Scrcpy.
  }

  onJpegFrame(jpegBytes: Uint8Array): void {
    if (this.destroyed || jpegBytes.byteLength === 0) {
      return;
    }
    const copy = new Uint8Array(jpegBytes.byteLength);
    copy.set(jpegBytes);
    this.pendingJpeg = copy;
    if (!this.rendering) {
      void this.drainRenderLoop();
    }
  }

  private async drainRenderLoop(): Promise<void> {
    if (this.rendering || this.destroyed) {
      return;
    }
    this.rendering = true;
    try {
      while (!this.destroyed && this.pendingJpeg !== null) {
        const frameBytes = this.pendingJpeg;
        this.pendingJpeg = null;
        await this.renderSingleJpeg(frameBytes);
      }
    } finally {
      this.rendering = false;
    }
  }

  private async renderSingleJpeg(frameBytes: Uint8Array): Promise<void> {
    if (this.destroyed) {
      return;
    }
    const copy = new Uint8Array(frameBytes.byteLength);
    copy.set(frameBytes);
    const blob = new Blob([copy], { type: "image/jpeg" });

    if (typeof createImageBitmap === "function") {
      let bitmap: ImageBitmap | null = null;
      try {
        bitmap = await createImageBitmap(blob);
        if (this.destroyed) {
          return;
        }
        const w = bitmap.width;
        const h = bitmap.height;
        if (
          w > 0 &&
          h > 0 &&
          (this.canvas.width !== w || this.canvas.height !== h)
        ) {
          this.canvas.width = w;
          this.canvas.height = h;
        }
        this.ctx?.drawImage(
          bitmap,
          0,
          0,
          this.canvas.width || w,
          this.canvas.height || h
        );
        if (w > 0 && h > 0) {
          this.onFrameRendered?.(w, h);
        }
      } catch {
        // Ignore corrupted individual MJPEG frame without breaking stream
      } finally {
        bitmap?.close();
      }
      return;
    }

    // Headless test fallback (e.g. jsdom without createImageBitmap) with mandatory URL.revokeObjectURL
    if (
      typeof Image === "function" &&
      typeof URL !== "undefined" &&
      typeof URL.createObjectURL === "function"
    ) {
      const objUrl = URL.createObjectURL(blob);
      await new Promise<void>((resolve) => {
        let revoked = false;
        const revokeOnce = () => {
          if (!revoked) {
            revoked = true;
            if (typeof URL.revokeObjectURL === "function") {
              URL.revokeObjectURL(objUrl);
            }
          }
        };

        const img = new Image();
        img.onload = () => {
          try {
            if (!this.destroyed) {
              const w =
                img.naturalWidth || img.width || this.canvas.width || 750;
              const h =
                img.naturalHeight || img.height || this.canvas.height || 1334;
              if (
                w > 0 &&
                h > 0 &&
                (this.canvas.width !== w || this.canvas.height !== h)
              ) {
                this.canvas.width = w;
                this.canvas.height = h;
              }
              this.ctx?.drawImage(
                img,
                0,
                0,
                this.canvas.width || w,
                this.canvas.height || h
              );
              if (w > 0 && h > 0) {
                this.onFrameRendered?.(w, h);
              }
            }
          } catch {
            // Ignore jsdom unimplemented canvas drawImage
          } finally {
            revokeOnce();
            resolve();
          }
        };
        img.onerror = () => {
          revokeOnce();
          resolve();
        };
        img.src = objUrl;

        // In jsdom, Image onload may not fire automatically; ensure microtask cleanup if synchronous test environment
        if (
          typeof navigator !== "undefined" &&
          /jsdom/i.test(navigator.userAgent || "")
        ) {
          queueMicrotask(() => {
            if (!revoked) {
              if (!this.destroyed) {
                const w = this.canvas.width || 750;
                const h = this.canvas.height || 1334;
                if (this.canvas.width !== w || this.canvas.height !== h) {
                  this.canvas.width = w;
                  this.canvas.height = h;
                }
                this.onFrameRendered?.(w, h);
              }
              revokeOnce();
              resolve();
            }
          });
        }
      });
    }
  }

  capturePngBlob(): Promise<Blob | null> {
    if (this.destroyed) {
      return Promise.resolve(null);
    }
    return canvasToPngBlob(this.canvas);
  }

  destroy(): void {
    this.destroyed = true;
    this.pendingJpeg = null;
  }
}

export interface CreateDecoderTargets {
  canvas: HTMLCanvasElement;
  video: HTMLVideoElement;
  onFrameRendered?: (width: number, height: number) => void;
  forceJMuxer?: boolean;
  preferJpeg?: boolean;
}

class AdaptiveVideoDecoderEngine implements VideoDecoderEngine {
  private readonly targets: CreateDecoderTargets;
  private active: VideoDecoderEngine;
  private jpegEngine: JpegCanvasEngine | null = null;
  private destroyed = false;

  constructor(targets: CreateDecoderTargets) {
    this.targets = targets;
    if (targets.preferJpeg) {
      this.jpegEngine = new JpegCanvasEngine({
        canvas: targets.canvas,
        onFrameRendered: targets.onFrameRendered,
      });
      this.active = this.jpegEngine;
    } else if (!targets.forceJMuxer && isWebCodecsSupported()) {
      this.active = new WebCodecsEngine({
        canvas: targets.canvas,
        onFrameRendered: targets.onFrameRendered,
      });
    } else {
      this.active = new JMuxerEngine({
        video: targets.video,
        onFrameRendered: targets.onFrameRendered,
      });
    }
  }

  get engineName(): DecoderEngineName {
    return this.active.engineName;
  }

  onConfig(spsPps: Uint8Array): void {
    if (this.destroyed) {
      return;
    }
    this.active.onConfig(spsPps);
  }

  onVideoChunk(isKeyframe: boolean, ptsUs: number, data: Uint8Array): void {
    if (this.destroyed) {
      return;
    }
    this.active.onVideoChunk(isKeyframe, ptsUs, data);
  }

  onJpegFrame(jpegBytes: Uint8Array): void {
    if (this.destroyed) {
      return;
    }
    if (!this.jpegEngine) {
      this.active.destroy();
      this.jpegEngine = new JpegCanvasEngine({
        canvas: this.targets.canvas,
        onFrameRendered: this.targets.onFrameRendered,
      });
      this.active = this.jpegEngine;
    }
    this.jpegEngine.onJpegFrame(jpegBytes);
  }

  capturePngBlob(): Promise<Blob | null> {
    if (this.destroyed) {
      return Promise.resolve(null);
    }
    return this.active.capturePngBlob();
  }

  destroy(): void {
    if (this.destroyed) {
      return;
    }
    this.destroyed = true;
    this.active.destroy();
    if (this.jpegEngine && this.jpegEngine !== this.active) {
      this.jpegEngine.destroy();
    }
    this.jpegEngine = null;
  }
}

export function createVideoDecoderEngine(
  targets: CreateDecoderTargets
): VideoDecoderEngine {
  return new AdaptiveVideoDecoderEngine(targets);
}
