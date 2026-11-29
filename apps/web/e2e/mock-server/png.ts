import { deflateSync } from 'node:zlib'
import { createHash } from 'node:crypto'

/** 목 서버와 e2e가 쓰는 시험용 PNG 생성기. 외부 파일 없이 평면 색 블록만 그린다. */
const CRC_TABLE = (() => {
  const t = new Uint32Array(256)
  for (let n = 0; n < 256; n++) {
    let c = n
    for (let k = 0; k < 8; k++) c = c & 1 ? 0xedb88320 ^ (c >>> 1) : c >>> 1
    t[n] = c >>> 0
  }
  return t
})()

function crc32(buf: Buffer): number {
  let c = 0xffffffff
  for (const b of buf) c = CRC_TABLE[(c ^ b) & 0xff]! ^ (c >>> 8)
  return (c ^ 0xffffffff) >>> 0
}

function chunk(type: string, data: Buffer): Buffer {
  const len = Buffer.alloc(4)
  len.writeUInt32BE(data.length)
  const td = Buffer.concat([Buffer.from(type, 'ascii'), data])
  const crc = Buffer.alloc(4)
  crc.writeUInt32BE(crc32(td))
  return Buffer.concat([len, td, crc])
}

export type Rgb = [number, number, number]

export interface Scene {
  sky: Rgb
  ground: Rgb
  accent: Rgb
  /** 지평선 위치(0~1) */
  horizon?: number
}

/** 하늘, 지면, 원 하나로 이루어진 단순한 구도의 PNG */
export function scenePng(width: number, height: number, s: Scene): Buffer {
  const horizon = Math.round(height * (s.horizon ?? 0.62))
  const cx = Math.round(width * 0.68)
  const cy = Math.round(horizon * 0.5)
  const r = Math.round(Math.min(width, height) * 0.12)
  const row = 1 + width * 3
  const raw = Buffer.alloc(row * height)
  for (let y = 0; y < height; y++) {
    const o = y * row
    raw[o] = 0
    for (let x = 0; x < width; x++) {
      const inCircle = (x - cx) ** 2 + (y - cy) ** 2 <= r * r
      const c = inCircle ? s.accent : y < horizon ? s.sky : s.ground
      const p = o + 1 + x * 3
      raw[p] = c[0]
      raw[p + 1] = c[1]
      raw[p + 2] = c[2]
    }
  }
  const ihdr = Buffer.alloc(13)
  ihdr.writeUInt32BE(width, 0)
  ihdr.writeUInt32BE(height, 4)
  ihdr[8] = 8
  ihdr[9] = 2
  return Buffer.concat([
    Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]),
    chunk('IHDR', ihdr),
    chunk('IDAT', deflateSync(raw)),
    chunk('IEND', Buffer.alloc(0)),
  ])
}

export const sha256Hex = (b: Buffer | Uint8Array): string =>
  createHash('sha256').update(b).digest('hex')

export const PALETTES: Scene[] = [
  { sky: [196, 214, 228], ground: [86, 112, 98], accent: [244, 236, 214] },
  { sky: [231, 205, 180], ground: [92, 84, 96], accent: [250, 240, 220] },
  { sky: [172, 190, 206], ground: [64, 78, 92], accent: [236, 232, 224] },
  { sky: [220, 220, 214], ground: [150, 122, 96], accent: [255, 250, 240] },
  { sky: [38, 48, 72], ground: [18, 22, 34], accent: [240, 214, 140] },
  { sky: [208, 226, 214], ground: [118, 150, 120], accent: [255, 255, 245] },
]
