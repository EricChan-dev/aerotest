import { AudioCodec, type AudioConfig } from "@aerotest/protocol";

export interface AudioBufferLike {
  readonly duration: number;
  readonly length: number;
  readonly numberOfChannels: number;
  readonly sampleRate: number;
  getChannelData(channel: number): Float32Array;
}

export interface AudioBufferSourceNodeLike {
  buffer: AudioBufferLike | null;
  connect(destination: unknown): unknown;
  start(when?: number): void;
}

export interface GainNodeLike {
  readonly gain: { value: number };
  connect(destination: unknown): unknown;
}

export interface AudioContextLike {
  readonly currentTime: number;
  readonly state: AudioContextState | string;
  readonly destination: unknown;
  createBuffer(
    numOfChannels: number,
    length: number,
    sampleRate: number
  ): AudioBufferLike;
  createBufferSource(): AudioBufferSourceNodeLike;
  createGain(): GainNodeLike;
  resume(): Promise<void>;
  close(): Promise<void>;
}

export interface WebAudioStreamPlayerOptions {
  initialMuted?: boolean;
  maxDriftSec?: number;
  initialLeadSec?: number;
  createAudioContext?: (sampleRate: number) => AudioContextLike | null;
}

const DEFAULT_MAX_DRIFT_SEC = 0.18;
const DEFAULT_INITIAL_LEAD_SEC = 0.02;

function defaultCreateAudioContext(sampleRate: number): AudioContextLike | null {
  if (typeof window === "undefined") {
    return null;
  }
  const Ctor =
    window.AudioContext ??
    (
      window as unknown as {
        webkitAudioContext?: new (
          contextOptions?: AudioContextOptions
        ) => AudioContext;
      }
    ).webkitAudioContext;
  if (typeof Ctor !== "function") {
    return null;
  }
  try {
    return new Ctor({ sampleRate, latencyHint: "interactive" });
  } catch {
    try {
      return new Ctor();
    } catch {
      return null;
    }
  }
}

/**
 * Low-latency real-time WebAudio player for Scrcpy 2.7 `0x08/0x09` PCM_S16LE audio streams.
 * Converts interleaved little-endian Int16 PCM samples into planar Float32 AudioBuffers,
 * routes through a GainNode for click-free mute/unmute, and clamps drift within 180ms.
 */
export class WebAudioStreamPlayer {
  private readonly maxDriftSec: number;
  private readonly initialLeadSec: number;
  private readonly createAudioContextFn: (
    sampleRate: number
  ) => AudioContextLike | null;

  private config: AudioConfig | null = null;
  private ctx: AudioContextLike | null = null;
  private gainNode: GainNodeLike | null = null;
  private nextPlayTime = 0;
  private muted: boolean;
  private destroyed = false;

  constructor(opts: WebAudioStreamPlayerOptions = {}) {
    this.muted = opts.initialMuted ?? false;
    this.maxDriftSec = opts.maxDriftSec ?? DEFAULT_MAX_DRIFT_SEC;
    this.initialLeadSec = opts.initialLeadSec ?? DEFAULT_INITIAL_LEAD_SEC;
    this.createAudioContextFn =
      opts.createAudioContext ?? defaultCreateAudioContext;
  }

  configure(cfg: AudioConfig): void {
    if (this.destroyed) {
      return;
    }
    const sampleRate = Math.max(8000, Math.trunc(cfg.sampleRate) || 48000);
    const channels = Math.max(1, Math.min(8, Math.trunc(cfg.channels) || 2));
    const sampleRateChanged =
      this.config !== null && this.config.sampleRate !== sampleRate;

    this.config = {
      sampleRate,
      channels,
      codec: cfg.codec,
    };

    if (sampleRateChanged && this.ctx) {
      this.closeContext();
    }
    this.nextPlayTime = 0;
  }

  private ensureContext(): {
    ctx: AudioContextLike;
    gain: GainNodeLike;
  } | null {
    if (this.destroyed) {
      return null;
    }
    if (this.ctx && this.gainNode) {
      return { ctx: this.ctx, gain: this.gainNode };
    }
    const targetRate = this.config?.sampleRate ?? 48000;
    const created = this.createAudioContextFn(targetRate);
    if (!created) {
      return null;
    }
    const gain = created.createGain();
    gain.gain.value = this.muted ? 0 : 1;
    gain.connect(created.destination);

    this.ctx = created;
    this.gainNode = gain;
    this.nextPlayTime = 0;
    return { ctx: created, gain };
  }

  feedPcmPacket(bytes: Uint8Array): void {
    if (
      this.destroyed ||
      !this.config ||
      this.config.codec !== AudioCodec.PCMS16LE ||
      bytes.byteLength < 2
    ) {
      return;
    }
    if (this.muted) {
      this.nextPlayTime = 0;
      return;
    }

    const { sampleRate, channels } = this.config;
    const bytesPerFrame = channels * 2;
    const frameCount = Math.floor(bytes.byteLength / bytesPerFrame);
    if (frameCount <= 0) {
      return;
    }

    const active = this.ensureContext();
    if (!active) {
      return;
    }
    const { ctx, gain } = active;

    if (ctx.state === "suspended") {
      void ctx.resume().catch(() => undefined);
    }
    if (ctx.state !== "running") {
      this.nextPlayTime = 0;
      return;
    }

    const audioBuffer = ctx.createBuffer(channels, frameCount, sampleRate);
    const view = new DataView(
      bytes.buffer,
      bytes.byteOffset,
      frameCount * bytesPerFrame
    );

    for (let ch = 0; ch < channels; ch++) {
      const channelData = audioBuffer.getChannelData(ch);
      for (let f = 0; f < frameCount; f++) {
        const byteIdx = (f * channels + ch) * 2;
        const sampleInt16 = view.getInt16(byteIdx, true);
        channelData[f] = sampleInt16 / 32768;
      }
    }

    const now = ctx.currentTime;
    if (
      this.nextPlayTime < now ||
      this.nextPlayTime - now > this.maxDriftSec
    ) {
      this.nextPlayTime = now + this.initialLeadSec;
    }

    const source = ctx.createBufferSource();
    source.buffer = audioBuffer;
    source.connect(gain);
    try {
      source.start(this.nextPlayTime);
    } catch {
      return;
    }

    const durationSec =
      audioBuffer.duration > 0 ? audioBuffer.duration : frameCount / sampleRate;
    this.nextPlayTime += durationSec;
  }

  setMuted(muted: boolean): void {
    if (this.destroyed) {
      return;
    }
    this.muted = muted;
    if (muted) {
      this.nextPlayTime = 0;
    }
    if (this.gainNode) {
      this.gainNode.gain.value = muted ? 0 : 1;
    }
    if (!muted) {
      this.unlock();
    }
  }

  isMuted(): boolean {
    return this.muted;
  }

  unlock(): void {
    if (this.destroyed) {
      return;
    }
    const active = this.ensureContext();
    if (!active) {
      return;
    }
    if (active.ctx.state === "suspended") {
      void active.ctx.resume().catch(() => undefined);
    }
  }

  private closeContext(): void {
    const cur = this.ctx;
    this.ctx = null;
    this.gainNode = null;
    this.nextPlayTime = 0;
    if (cur) {
      try {
        void cur.close().catch(() => undefined);
      } catch {
        // Ignore close errors
      }
    }
  }

  destroy(): void {
    if (this.destroyed) {
      return;
    }
    this.destroyed = true;
    this.config = null;
    this.closeContext();
  }
}
