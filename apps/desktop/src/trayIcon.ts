import * as zlib from "node:zlib";

const CRC_TABLE = (() => {
  const table = new Uint32Array(256);
  for (let n = 0; n < 256; n++) {
    let c = n;
    for (let k = 0; k < 8; k++) {
      c = (c & 1) !== 0 ? 0xedb88320 ^ (c >>> 1) : c >>> 1;
    }
    table[n] = c >>> 0;
  }
  return table;
})();

function crc32(buf: Buffer): number {
  let c = 0xffffffff;
  for (let i = 0; i < buf.length; i++) {
    c = CRC_TABLE[(c ^ buf[i]!) & 0xff]! ^ (c >>> 8);
  }
  return (c ^ 0xffffffff) >>> 0;
}

function pngChunk(type: string, data: Buffer): Buffer {
  const typeBuf = Buffer.from(type, "ascii");
  const lenBuf = Buffer.alloc(4);
  lenBuf.writeUInt32BE(data.length, 0);

  const crcInput = Buffer.concat([typeBuf, data]);
  const crcBuf = Buffer.alloc(4);
  crcBuf.writeUInt32BE(crc32(crcInput), 0);

  return Buffer.concat([lenBuf, typeBuf, data, crcBuf]);
}

/**
 * Generates a crisp monochrome 16x16 RGBA PNG data URL depicting a smartphone outline
 * with a live pulse dot inside (black pixels with alpha on transparent background,
 * suitable for macOS `setTemplateImage(true)` and Windows/Linux system trays).
 */
export function createTrayIconDataUrl(): string {
  const width = 16;
  const height = 16;
  // Each scanline has 1 filter byte (0 = None) + width * 4 RGBA bytes
  const stride = 1 + width * 4;
  const raw = Buffer.alloc(height * stride, 0);

  const setPixel = (x: number, y: number, alpha: number) => {
    if (x < 0 || x >= width || y < 0 || y >= height) return;
    const offset = y * stride + 1 + x * 4;
    raw[offset] = 0; // R (black template pixel)
    raw[offset + 1] = 0; // G
    raw[offset + 2] = 0; // B
    raw[offset + 3] = alpha; // A
  };

  // Smartphone rounded chassis (x: 4..11, y: 1..14)
  for (let x = 5; x <= 10; x++) {
    setPixel(x, 1, 240);
    setPixel(x, 14, 240);
  }
  for (let y = 2; y <= 13; y++) {
    setPixel(4, y, 240);
    setPixel(11, y, 240);
  }
  // Corner anti-aliasing pixels
  setPixel(4, 1, 110);
  setPixel(11, 1, 110);
  setPixel(4, 14, 110);
  setPixel(11, 14, 110);

  // Top speaker notch
  setPixel(7, 3, 200);
  setPixel(8, 3, 200);

  // Center AeroTest signal glyph (stylized 'A' / telemetry pulse)
  setPixel(7, 6, 235);
  setPixel(8, 6, 235);
  setPixel(6, 7, 235);
  setPixel(9, 7, 235);
  setPixel(6, 8, 235);
  setPixel(7, 8, 235);
  setPixel(8, 8, 235);
  setPixel(9, 8, 235);
  setPixel(6, 9, 235);
  setPixel(9, 9, 235);

  // Bottom home bar indicator
  setPixel(7, 12, 220);
  setPixel(8, 12, 220);

  const ihdr = Buffer.alloc(13);
  ihdr.writeUInt32BE(width, 0);
  ihdr.writeUInt32BE(height, 4);
  ihdr[8] = 8; // bit depth: 8
  ihdr[9] = 6; // color type: 6 (RGBA)
  ihdr[10] = 0; // compression: deflate
  ihdr[11] = 0; // filter: adaptive
  ihdr[12] = 0; // interlace: none

  const signature = Buffer.from([137, 80, 78, 71, 13, 10, 26, 10]);
  const compressed = zlib.deflateSync(raw, { level: 9 });
  const pngBuffer = Buffer.concat([
    signature,
    pngChunk("IHDR", ihdr),
    pngChunk("IDAT", compressed),
    pngChunk("IEND", Buffer.alloc(0)),
  ]);

  return `data:image/png;base64,${pngBuffer.toString("base64")}`;
}
