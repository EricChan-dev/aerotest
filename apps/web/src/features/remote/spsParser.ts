export const FALLBACK_AVC_CODEC = "avc1.42e01f";

function hex2(byte: number): string {
  return (byte & 0xff).toString(16).padStart(2, "0");
}

function findNextStartCode(
  buf: Uint8Array,
  offset: number
): { startOffset: number; nalHeaderOffset: number } | null {
  const len = buf.length;
  for (let i = offset; i <= len - 3; i++) {
    if (buf[i] !== 0x00 || buf[i + 1] !== 0x00) {
      continue;
    }
    if (buf[i + 2] === 0x01) {
      return { startOffset: i, nalHeaderOffset: i + 3 };
    }
    if (i + 3 < len && buf[i + 2] === 0x00 && buf[i + 3] === 0x01) {
      return { startOffset: i, nalHeaderOffset: i + 4 };
    }
  }
  return null;
}

/**
 * Scans an H.264 Annex-B byte buffer for an SPS NAL unit (type 7) and builds
 * the RFC 6381 codec string (`avc1.PPCCLL`) required by WebCodecs VideoDecoder.
 */
export function extractAvcCodecString(annexB: Uint8Array): string {
  if (!annexB || annexB.length < 7) {
    return FALLBACK_AVC_CODEC;
  }

  let cursor = 0;
  while (cursor < annexB.length) {
    const sc = findNextStartCode(annexB, cursor);
    if (!sc || sc.nalHeaderOffset >= annexB.length) {
      break;
    }

    const nextSc = findNextStartCode(annexB, sc.nalHeaderOffset + 1);
    const nalEnd = nextSc ? nextSc.startOffset : annexB.length;
    const nalHeader = annexB[sc.nalHeaderOffset] ?? 0x80;
    const forbiddenZeroBit = nalHeader & 0x80;
    const nalUnitType = nalHeader & 0x1f;

    if (forbiddenZeroBit === 0 && nalUnitType === 7) {
      // Extract profile_idc, constraint_set_flags, level_idc (first 3 RBSP bytes after SPS NAL header)
      const rbsp: number[] = [];
      let zeroRun = 0;
      for (let idx = sc.nalHeaderOffset + 1; idx < nalEnd && rbsp.length < 3; idx++) {
        const b = annexB[idx]!;
        if (zeroRun === 2 && b === 0x03) {
          zeroRun = 0;
          continue;
        }
        rbsp.push(b);
        zeroRun = b === 0x00 ? zeroRun + 1 : 0;
      }

      if (rbsp.length === 3) {
        return `avc1.${hex2(rbsp[0]!)}${hex2(rbsp[1]!)}${hex2(rbsp[2]!)}`;
      }
      return FALLBACK_AVC_CODEC;
    }

    cursor = nalEnd;
  }

  return FALLBACK_AVC_CODEC;
}
