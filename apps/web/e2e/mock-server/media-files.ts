import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { PALETTES, pngText, scenePng } from './png'

/** 예시 사진과 동영상의 파일. 그림은 색과 크기가 같으면 함께 쓰므로 사진이 5,000장이어도 몇십 장만 만든다 */
const pngCache = new Map<string, Buffer>()

export const imageCacheSize = (): number => pngCache.size

export function cachedPng(key: string, make: () => Buffer): Buffer {
  const hit = pngCache.get(key)
  if (hit) return hit
  const made = make()
  pngCache.set(key, made)
  return made
}

export interface SeedImage {
  id: string
  palette: number
  w: number
  h: number
}

export const seedName = (s: SeedImage): string => `seed-${s.id}-${s.palette}-${s.w}x${s.h}.png`

export function parseSeedName(name: string): SeedImage | null {
  const m = /^seed-(.+)-(\d+)-(\d+)x(\d+)\.png$/.exec(name)
  return m && { id: m[1]!, palette: Number(m[2]), w: Number(m[3]), h: Number(m[4]) }
}

/** `sm`과 `lg`는 색과 크기가 같은 사진끼리 같은 그림이다. 사진 번호가 들어 있지 않다 */
export function seedImage({ palette, w, h }: SeedImage, size: string | null): Buffer {
  const color = palette % PALETTES.length
  const width = size === 'sm' ? 320 : size === 'lg' ? 800 : 1000
  const height = Math.max(1, Math.round((width * h) / w))
  return cachedPng(`scene:${color}:${width}x${height}`, () =>
    scenePng(width, height, PALETTES[color]!),
  )
}

/** 원본은 사진마다 SHA-256이 다르도록 사진 번호를 글자 청크로 넣는다 */
export const seedOriginal = (s: SeedImage): Buffer => pngText(seedImage(s, null), `id\0${s.id}`)

/** 실제로 재생되는 2초 길이의 동영상 */
export const SEED_CLIP = readFileSync(resolve(import.meta.dirname, '../fixtures/clip.webm'))
export const SEED_CLIP_MS = 2000

/** 동영상 원본. 재생에 영향이 없는 EBML Void 요소에 사진 번호를 넣어 SHA-256을 다르게 한다 */
export function seedClip(id: string): Buffer {
  const text = Buffer.from(id, 'ascii')
  return Buffer.concat([SEED_CLIP, Buffer.from([0xec, 0x80 | text.length]), text])
}
