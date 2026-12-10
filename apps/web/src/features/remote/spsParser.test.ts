import { describe, expect, it } from "vitest";
import { extractAvcCodecString, FALLBACK_AVC_CODEC } from "./spsParser";

describe("extractAvcCodecString", () => {
  it("extracts Constrained Baseline profile from real Qin 2 Pro 4-byte start code SPS+PPS", () => {
    // 00 00 00 01 67 (SPS, nal_ref_idc=3, type=7) 42 c0 1f ... + 00 00 00 01 68 (PPS)
    const annexB = new Uint8Array([
      0x00, 0x00, 0x00, 0x01, 0x67, 0x42, 0xc0, 0x1f, 0xda, 0x04, 0x81, 0x68,
      0x40, 0x00, 0x00, 0x00, 0x01, 0x68, 0xce, 0x3c, 0x80,
    ]);
    expect(extractAvcCodecString(annexB)).toBe("avc1.42c01f");
  });

  it("extracts Baseline profile from 3-byte start code SPS", () => {
    const annexB = new Uint8Array([
      0x00, 0x00, 0x01, 0x27, 0x42, 0x80, 0x1e, 0x95, 0xa8,
    ]);
    expect(extractAvcCodecString(annexB)).toBe("avc1.42801e");
  });

  it("skips leading AUD / SEI NAL units and extracts High Profile Level 4.0 SPS", () => {
    // Leading AUD (type 9) + SEI (type 6) + SPS (type 7: High Profile 64 00 28) + PPS (type 8)
    const annexB = new Uint8Array([
      0x00, 0x00, 0x00, 0x01, 0x09, 0xf0,
      0x00, 0x00, 0x01, 0x06, 0x05, 0x01, 0xaa,
      0x00, 0x00, 0x00, 0x01, 0x67, 0x64, 0x00, 0x28, 0xac, 0xd9, 0x40,
      0x00, 0x00, 0x00, 0x01, 0x68, 0xeb, 0xe3, 0xcb, 0x22, 0xc0,
    ]);
    expect(extractAvcCodecString(annexB)).toBe("avc1.640028");
  });

  it("pads single-digit hex values with leading zeros (e.g. constraints 0x00, level 0x0d)", () => {
    const annexB = new Uint8Array([
      0x00, 0x00, 0x00, 0x01, 0x67, 0x4d, 0x00, 0x0d, 0x96,
    ]);
    expect(extractAvcCodecString(annexB)).toBe("avc1.4d000d");
  });

  it("returns safe fallback avc1.42e01f when SPS is missing, empty, or truncated", () => {
    expect(extractAvcCodecString(new Uint8Array([]))).toBe(FALLBACK_AVC_CODEC);
    expect(FALLBACK_AVC_CODEC).toBe("avc1.42e01f");

    // Only PPS (type 8), no SPS
    const ppsOnly = new Uint8Array([0x00, 0x00, 0x00, 0x01, 0x68, 0xce, 0x3c, 0x80]);
    expect(extractAvcCodecString(ppsOnly)).toBe("avc1.42e01f");

    // Truncated SPS (only 2 bytes after NAL header instead of 3)
    const truncatedSps = new Uint8Array([0x00, 0x00, 0x00, 0x01, 0x67, 0x42, 0xc0]);
    expect(extractAvcCodecString(truncatedSps)).toBe("avc1.42e01f");
  });
});
