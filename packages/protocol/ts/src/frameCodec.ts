import {
  AudioConfig,
  DeviceCommandType,
  FRAME_HEADER_SIZE,
  FrameHeader,
  FrameType,
  KeyEventPayload,
  PROTOCOL_VERSION,
  QualityConfig,
  ScreenMeta,
  ScrollEventPayload,
  TouchEventPayload,
} from "./types";

const textEncoder = new TextEncoder();
const textDecoder = new TextDecoder();

export function encodeFrame(
  type: FrameType,
  flags: number,
  timestampUs: number,
  payload?: Uint8Array
): Uint8Array {
  const payloadLen = payload ? payload.byteLength : 0;
  const out = new Uint8Array(FRAME_HEADER_SIZE + payloadLen);
  const view = new DataView(out.buffer, out.byteOffset, out.byteLength);

  view.setUint8(0, PROTOCOL_VERSION);
  view.setUint8(1, type);
  view.setUint16(2, flags & 0xffff, false);
  view.setBigUint64(4, BigInt(Math.max(0, Math.trunc(timestampUs))), false);

  if (payload && payloadLen > 0) {
    out.set(payload, FRAME_HEADER_SIZE);
  }
  return out;
}

export function decodeFrame(raw: ArrayBuffer | Uint8Array): {
  header: FrameHeader;
  payload: Uint8Array;
} {
  const bytes = raw instanceof Uint8Array ? raw : new Uint8Array(raw);
  if (bytes.byteLength < FRAME_HEADER_SIZE) {
    throw new Error(`binary frame shorter than 12-byte header: ${bytes.byteLength}`);
  }
  const view = new DataView(bytes.buffer, bytes.byteOffset, bytes.byteLength);
  const version = view.getUint8(0);
  if (version !== PROTOCOL_VERSION) {
    throw new Error(`unsupported protocol version: ${version}`);
  }

  const header: FrameHeader = {
    version,
    type: view.getUint8(1) as FrameType,
    flags: view.getUint16(2, false),
    timestampUs: Number(view.getBigUint64(4, false)),
  };
  const payload = bytes.subarray(FRAME_HEADER_SIZE);
  return { header, payload };
}

export function decodeScreenMeta(header: FrameHeader, payload: Uint8Array): ScreenMeta {
  if (header.type !== FrameType.ScreenMeta || payload.byteLength !== 8) {
    throw new Error("invalid SCREEN_META frame");
  }
  const view = new DataView(payload.buffer, payload.byteOffset, payload.byteLength);
  return {
    rotation: header.flags,
    codedWidth: view.getUint16(0, false),
    codedHeight: view.getUint16(2, false),
    physicalWidth: view.getUint16(4, false),
    physicalHeight: view.getUint16(6, false),
  };
}

export function decodeClipboardEvent(header: FrameHeader, payload: Uint8Array): string {
  if (header.type !== FrameType.ClipboardEvent) {
    throw new Error("invalid CLIPBOARD_EVENT frame");
  }
  return textDecoder.decode(payload);
}

export function encodeTouchFrame(tsUs: number, ev: TouchEventPayload): Uint8Array {
  const pl = new Uint8Array(14);
  const view = new DataView(pl.buffer);
  view.setUint32(0, ev.pointerId >>> 0, false);
  view.setUint16(4, ev.x & 0xffff, false);
  view.setUint16(6, ev.y & 0xffff, false);
  view.setUint16(8, ev.screenWidth & 0xffff, false);
  view.setUint16(10, ev.screenHeight & 0xffff, false);
  view.setUint16(12, ev.pressure & 0xffff, false);
  return encodeFrame(FrameType.TouchEvent, ev.action, tsUs, pl);
}

export function encodeScrollFrame(tsUs: number, ev: ScrollEventPayload): Uint8Array {
  const pl = new Uint8Array(16);
  const view = new DataView(pl.buffer);
  view.setUint16(0, ev.x & 0xffff, false);
  view.setUint16(2, ev.y & 0xffff, false);
  view.setUint16(4, ev.screenWidth & 0xffff, false);
  view.setUint16(6, ev.screenHeight & 0xffff, false);
  view.setInt32(8, Math.trunc(ev.hScroll), false);
  view.setInt32(12, Math.trunc(ev.vScroll), false);
  return encodeFrame(FrameType.ScrollEvent, 0, tsUs, pl);
}

export function encodeKeyFrame(tsUs: number, ev: KeyEventPayload): Uint8Array {
  const pl = new Uint8Array(8);
  const view = new DataView(pl.buffer);
  view.setUint32(0, ev.keyCode >>> 0, false);
  view.setUint32(4, (ev.metaState ?? 0) >>> 0, false);
  return encodeFrame(FrameType.KeyEvent, ev.action, tsUs, pl);
}

export function encodeTextInjectFrame(tsUs: number, text: string): Uint8Array {
  return encodeFrame(FrameType.TextInject, 0, tsUs, textEncoder.encode(text));
}

export function encodeSetClipboardFrame(tsUs: number, paste: boolean, text: string): Uint8Array {
  return encodeFrame(FrameType.SetClipboard, paste ? 1 : 0, tsUs, textEncoder.encode(text));
}

export function encodeSetQualityFrame(tsUs: number, cfg: QualityConfig): Uint8Array {
  const pl = new Uint8Array(6);
  const view = new DataView(pl.buffer);
  view.setUint16(0, cfg.maxSize & 0xffff, false);
  view.setUint32(2, cfg.bitRate >>> 0, false);
  return encodeFrame(FrameType.SetQuality, cfg.maxFps, tsUs, pl);
}

export function encodePingFrame(tsUs: number): Uint8Array {
  return encodeFrame(FrameType.Ping, 0, tsUs);
}

export function encodeDeviceCommandFrame(tsUs: number, cmd: DeviceCommandType): Uint8Array {
  return encodeFrame(FrameType.DeviceCommand, cmd, tsUs);
}

export function encodeJpegFrame(tsUs: number, jpegBytes: Uint8Array): Uint8Array {
  return encodeFrame(FrameType.VideoJpeg, 0, tsUs, jpegBytes);
}

export function encodeAudioConfigFrame(tsUs: number, cfg: AudioConfig): Uint8Array {
  const pl = new Uint8Array(8);
  const view = new DataView(pl.buffer);
  view.setUint32(0, cfg.sampleRate >>> 0, false);
  view.setUint16(4, cfg.channels & 0xffff, false);
  view.setUint16(6, cfg.codec & 0xffff, false);
  return encodeFrame(FrameType.AudioConfig, 0, tsUs, pl);
}

export function decodeAudioConfig(header: FrameHeader, payload: Uint8Array): AudioConfig {
  if (header.type !== FrameType.AudioConfig || payload.byteLength !== 8) {
    throw new Error("invalid AUDIO_CONFIG frame");
  }
  const view = new DataView(payload.buffer, payload.byteOffset, payload.byteLength);
  return {
    sampleRate: view.getUint32(0, false),
    channels: view.getUint16(4, false),
    codec: view.getUint16(6, false),
  };
}

export function encodeAudioPacketFrame(ptsUs: number, audioBytes: Uint8Array): Uint8Array {
  return encodeFrame(FrameType.AudioPacket, 0, ptsUs, audioBytes);
}
