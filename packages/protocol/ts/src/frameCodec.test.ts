import { describe, expect, it } from "vitest";
import {
  decodeAudioConfig,
  decodeClipboardEvent,
  decodeFrame,
  decodeScreenMeta,
  encodeAudioConfigFrame,
  encodeAudioPacketFrame,
  encodeDeviceCommandFrame,
  encodeFrame,
  encodeJpegFrame,
  encodeKeyFrame,
  encodePingFrame,
  encodeScrollFrame,
  encodeSetClipboardFrame,
  encodeSetQualityFrame,
  encodeTextInjectFrame,
  encodeTouchFrame,
} from "./frameCodec";
import {
  AUDIO_CODEC_OPUS,
  AUDIO_CODEC_PCM_S16LE,
  AndroidKeyCode,
  DeviceCommandType,
  DevicePlatform,
  FrameType,
  KeyAction,
  PROTOCOL_VERSION,
  ProjectBundle,
  QUALITY_PRESETS,
  TouchAction,
} from "./types";

function toHex(bytes: Uint8Array): string {
  return Array.from(bytes)
    .map((b) => b.toString(16).padStart(2, "0"))
    .join("");
}

function fromHex(hex: string): Uint8Array {
  const out = new Uint8Array(hex.length / 2);
  for (let i = 0; i < out.length; i++) {
    out[i] = parseInt(hex.slice(i * 2, i * 2 + 2), 16);
  }
  return out;
}

describe("12-byte binary protocol cross-language compatibility", () => {
  it("decodes exact Go Golden Vector 1 (SCREEN_META Qin 2 Pro 576x1440 rot 90)", () => {
    const raw = fromHex("0104005a00000000000f4240024005a0024005a0");
    const { header, payload } = decodeFrame(raw);
    expect(header.version).toBe(PROTOCOL_VERSION);
    expect(header.type).toBe(FrameType.ScreenMeta);
    expect(header.flags).toBe(90);
    expect(header.timestampUs).toBe(1_000_000);

    const meta = decodeScreenMeta(header, payload);
    expect(meta).toEqual({
      rotation: 90,
      codedWidth: 576,
      codedHeight: 1440,
      physicalWidth: 576,
      physicalHeight: 1440,
    });
  });

  it("encodes exact Go Golden Vector 2 (TOUCH_EVENT DOWN 288,720 on 576x1440)", () => {
    const encoded = encodeTouchFrame(2_000_000, {
      action: TouchAction.Down,
      pointerId: 1,
      x: 288,
      y: 720,
      screenWidth: 576,
      screenHeight: 1440,
      pressure: 65535,
    });
    expect(toHex(encoded)).toBe("0110000000000000001e848000000001012002d0024005a0ffff");
  });

  it("encodes downstream control frames and decodes upstream clipboard UTF-8", () => {
    const scroll = encodeScrollFrame(1000, {
      x: 100,
      y: 200,
      screenWidth: 576,
      screenHeight: 1440,
      hScroll: -15,
      vScroll: -120,
    });
    const scrollDecoded = decodeFrame(scroll);
    expect(scrollDecoded.header.type).toBe(FrameType.ScrollEvent);
    const dv = new DataView(
      scrollDecoded.payload.buffer,
      scrollDecoded.payload.byteOffset,
      scrollDecoded.payload.byteLength
    );
    expect(dv.getUint16(0, false)).toBe(100);
    expect(dv.getUint16(2, false)).toBe(200);
    expect(dv.getUint16(4, false)).toBe(576);
    expect(dv.getUint16(6, false)).toBe(1440);
    expect(dv.getInt32(8, false)).toBe(-15);
    expect(dv.getInt32(12, false)).toBe(-120);

    const key = encodeKeyFrame(2000, {
      action: KeyAction.Click,
      keyCode: AndroidKeyCode.Home,
      metaState: 0x00000001,
    });
    const keyDecoded = decodeFrame(key);
    expect(keyDecoded.header.type).toBe(FrameType.KeyEvent);
    expect(keyDecoded.header.flags).toBe(KeyAction.Click);
    const keyView = new DataView(
      keyDecoded.payload.buffer,
      keyDecoded.payload.byteOffset,
      keyDecoded.payload.byteLength
    );
    expect(keyView.getUint32(0, false)).toBe(AndroidKeyCode.Home);
    expect(keyView.getUint32(4, false)).toBe(0x00000001);

    const keyDefaultMeta = encodeKeyFrame(2100, {
      action: KeyAction.Down,
      keyCode: AndroidKeyCode.Back,
    });
    const keyDefaultView = new DataView(
      keyDefaultMeta.buffer,
      keyDefaultMeta.byteOffset + 12,
      8
    );
    expect(keyDefaultView.getUint32(4, false)).toBe(0);

    const txt = encodeTextInjectFrame(3000, "hello AeroTest 输入");
    const txtDecoded = decodeFrame(txt);
    expect(txtDecoded.header.type).toBe(FrameType.TextInject);
    expect(new TextDecoder().decode(txtDecoded.payload)).toBe("hello AeroTest 输入");

    const clip = encodeSetClipboardFrame(4000, true, "轻测 AeroTest 🚀");
    const clipDecoded = decodeFrame(clip);
    expect(clipDecoded.header.type).toBe(FrameType.SetClipboard);
    expect(clipDecoded.header.flags).toBe(1);
    expect(
      decodeClipboardEvent(
        { ...clipDecoded.header, type: FrameType.ClipboardEvent },
        clipDecoded.payload
      )
    ).toBe("轻测 AeroTest 🚀");

    const clipNoPaste = encodeSetClipboardFrame(4001, false, "copy only");
    expect(decodeFrame(clipNoPaste).header.flags).toBe(0);

    const quality = encodeSetQualityFrame(5000, QUALITY_PRESETS.original);
    const qualityDecoded = decodeFrame(quality);
    expect(qualityDecoded.header.type).toBe(FrameType.SetQuality);
    expect(qualityDecoded.header.flags).toBe(60);
    const qView = new DataView(
      qualityDecoded.payload.buffer,
      qualityDecoded.payload.byteOffset,
      qualityDecoded.payload.byteLength
    );
    expect(qView.getUint16(0, false)).toBe(1088);
    expect(qView.getUint32(2, false)).toBe(6_000_000);

    const ping = encodePingFrame(999_888);
    const pingDecoded = decodeFrame(ping);
    expect(pingDecoded.header.type).toBe(FrameType.Ping);
    expect(pingDecoded.header.timestampUs).toBe(999_888);
    expect(pingDecoded.payload.byteLength).toBe(0);

    const cmd = encodeDeviceCommandFrame(777, DeviceCommandType.Rotate);
    const cmdDecoded = decodeFrame(cmd);
    expect(cmdDecoded.header.type).toBe(FrameType.DeviceCommand);
    expect(cmdDecoded.header.flags).toBe(DeviceCommandType.Rotate);
    expect(cmdDecoded.payload.byteLength).toBe(0);

    const jpegBytes = new Uint8Array([0xff, 0xd8, 0x01, 0x02, 0xff, 0xd9]);
    const jpegFrame = encodeJpegFrame(12_345, jpegBytes);
    const jpegDecoded = decodeFrame(jpegFrame);
    expect(jpegDecoded.header.type).toBe(FrameType.VideoJpeg);
    expect(jpegDecoded.header.timestampUs).toBe(12_345);
    expect(Array.from(jpegDecoded.payload)).toEqual([0xff, 0xd8, 0x01, 0x02, 0xff, 0xd9]);
  });

  it("handles ArrayBuffer inputs and non-zero byteOffset Uint8Array subarrays", () => {
    const nalu = new Uint8Array([0x00, 0x00, 0x00, 0x01, 0x67, 0x42]);
    const videoConfig = encodeFrame(FrameType.VideoConfig, 90, 123_456, nalu);

    // Raw ArrayBuffer (such as browser WebSocket binaryType = "arraybuffer")
    const ab = new ArrayBuffer(videoConfig.byteLength);
    new Uint8Array(ab).set(videoConfig);
    const fromBuffer = decodeFrame(ab);
    expect(fromBuffer.header.type).toBe(FrameType.VideoConfig);
    expect(fromBuffer.header.flags).toBe(90);
    expect(fromBuffer.header.timestampUs).toBe(123_456);
    expect(Array.from(fromBuffer.payload)).toEqual(Array.from(nalu));

    // Padded buffer with non-zero byteOffset
    const rawMeta = fromHex("0104005a00000000000f4240024005a0024005a0");
    const padded = new Uint8Array(rawMeta.byteLength + 10);
    padded.set(rawMeta, 5);
    const subView = padded.subarray(5, 5 + rawMeta.byteLength);
    const decodedSub = decodeFrame(subView);
    expect(decodeScreenMeta(decodedSub.header, decodedSub.payload)).toEqual({
      rotation: 90,
      codedWidth: 576,
      codedHeight: 1440,
      physicalWidth: 576,
      physicalHeight: 1440,
    });
  });

  it("rejects short frames, unsupported protocol versions, and invalid frame payloads", () => {
    expect(() => decodeFrame(new Uint8Array([1, 2, 3]))).toThrow(/shorter than 12-byte/);
    const badVer = new Uint8Array(12);
    badVer[0] = 9;
    expect(() => decodeFrame(badVer)).toThrow(/unsupported protocol version/);

    expect(() =>
      decodeScreenMeta(
        { version: 1, type: FrameType.Ping, flags: 0, timestampUs: 0 },
        new Uint8Array(8)
      )
    ).toThrow(/invalid SCREEN_META frame/);
    expect(() =>
      decodeScreenMeta(
        { version: 1, type: FrameType.ScreenMeta, flags: 0, timestampUs: 0 },
        new Uint8Array(7)
      )
    ).toThrow(/invalid SCREEN_META frame/);

    expect(() =>
      decodeClipboardEvent(
        { version: 1, type: FrameType.Ping, flags: 0, timestampUs: 0 },
        new Uint8Array(0)
      )
    ).toThrow(/invalid CLIPBOARD_EVENT frame/);

    expect(() =>
      decodeAudioConfig(
        { version: 1, type: FrameType.Ping, flags: 0, timestampUs: 0 },
        new Uint8Array(8)
      )
    ).toThrow(/invalid AUDIO_CONFIG frame/);
    expect(() =>
      decodeAudioConfig(
        { version: 1, type: FrameType.AudioConfig, flags: 0, timestampUs: 0 },
        new Uint8Array(7)
      )
    ).toThrow(/invalid AUDIO_CONFIG frame/);
  });

  it("encodes and decodes v0.2.0 audio frames (0x08/0x09), volume commands, and HarmonyOS/Suite types", () => {
    const audioCfgRaw = encodeAudioConfigFrame(48_000, {
      sampleRate: 48000,
      channels: 2,
      codec: AUDIO_CODEC_PCM_S16LE,
    });
    expect(toHex(audioCfgRaw)).toBe("01080000000000000000bb800000bb8000020001");
    const decodedCfgFrame = decodeFrame(audioCfgRaw);
    expect(decodedCfgFrame.header.type).toBe(FrameType.AudioConfig);
    expect(decodeAudioConfig(decodedCfgFrame.header, decodedCfgFrame.payload)).toEqual({
      sampleRate: 48000,
      channels: 2,
      codec: AUDIO_CODEC_PCM_S16LE,
    });

    const opusCfg = decodeFrame(
      encodeAudioConfigFrame(100, { sampleRate: 48000, channels: 1, codec: AUDIO_CODEC_OPUS })
    );
    expect(decodeAudioConfig(opusCfg.header, opusCfg.payload).codec).toBe(2);

    const pcm = new Uint8Array([0x10, 0x20, 0x30, 0x40]);
    const audioPktRaw = encodeAudioPacketFrame(96_000, pcm);
    const decodedPkt = decodeFrame(audioPktRaw);
    expect(decodedPkt.header.type).toBe(FrameType.AudioPacket);
    expect(decodedPkt.header.timestampUs).toBe(96_000);
    expect(Array.from(decodedPkt.payload)).toEqual([0x10, 0x20, 0x30, 0x40]);

    for (const volCmd of [
      DeviceCommandType.VolumeUp,
      DeviceCommandType.VolumeDown,
      DeviceCommandType.VolumeMute,
    ]) {
      const f = decodeFrame(encodeDeviceCommandFrame(500, volCmd));
      expect(f.header.type).toBe(FrameType.DeviceCommand);
      expect(f.header.flags).toBe(volCmd);
    }

    const platform: DevicePlatform = "harmonyos";
    const bundle: ProjectBundle = {
      version: "0.2.0",
      exportedAt: 1700000000000,
      project: {
        id: "p1",
        workspaceId: "default",
        name: "Harmony Suite",
        description: "",
        createdAt: 1,
        variables: { ENV: "prod" },
        popupWatchers: [{ id: "w1", name: "Allow", matchText: "允许", enabled: true }],
      },
      elements: [],
      cases: [
        {
          id: "c1",
          workspaceId: "default",
          projectId: "p1",
          name: "Case 1",
          description: "",
          platform,
          folder: "Smoke",
          priority: "P0",
          tags: ["harmony"],
          steps: [
            { id: "s1", order: 1, name: "Extract", type: "extractText", saveAs: "v1" },
          ],
          createdAt: 1,
          updatedAt: 1,
        },
      ],
      suites: [
        {
          id: "su1",
          workspaceId: "default",
          projectId: "p1",
          name: "Daily",
          description: "",
          caseIds: ["c1"],
          createdAt: 1,
          updatedAt: 1,
        },
      ],
    };
    expect(bundle.cases[0]?.platform).toBe("harmonyos");
  });
});
