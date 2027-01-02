import { crc32 } from 'node:zlib'
import { sha256Hex } from './png'

/** 시험과 smoke가 함께 쓰는 검사: zip의 내용, 공유 응답에 있으면 안 되는 값 */

export interface ZipEntry {
  name: string
  bytes: Buffer
  sha256: string
}

const END = 0x06054b50
const ENTRY = 0x02014b50
const LOCAL = 0x04034b50

/**
 * 압축하지 않은 zip을 중앙 목록부터 읽고 CRC를 대조한다. 압축했거나 깨졌으면 오류이다.
 * 서버 zip과 `client-zip`의 결과를 모두 읽는다. 4GiB가 넘는 Zip64는 읽지 않는다.
 */
export function readZip(zip: Buffer): ZipEntry[] {
  let end = zip.length - 22
  while (end >= 0 && zip.readUInt32LE(end) !== END) end--
  if (end < 0) throw new Error('zip의 끝을 찾을 수 없습니다')
  const entries: ZipEntry[] = []
  let at = zip.readUInt32LE(end + 16)
  for (let i = zip.readUInt16LE(end + 10); i > 0; i--) {
    if (zip.readUInt32LE(at) !== ENTRY) throw new Error(`중앙 목록이 깨졌습니다: ${at}`)
    const nameLength = zip.readUInt16LE(at + 28)
    const name = zip.toString('utf8', at + 46, at + 46 + nameLength)
    if (zip.readUInt16LE(at + 10) !== 0) throw new Error(`압축한 파일입니다: ${name}`)
    const local = zip.readUInt32LE(at + 42)
    if (zip.readUInt32LE(local) !== LOCAL) throw new Error(`지역 헤더가 깨졌습니다: ${name}`)
    const start = local + 30 + zip.readUInt16LE(local + 26) + zip.readUInt16LE(local + 28)
    const bytes = zip.subarray(start, start + zip.readUInt32LE(at + 20))
    if (crc32(bytes) !== zip.readUInt32LE(at + 16)) throw new Error(`CRC가 다릅니다: ${name}`)
    entries.push({ name, bytes, sha256: sha256Hex(bytes) })
    at += 46 + nameLength + zip.readUInt16LE(at + 30) + zip.readUInt16LE(at + 32)
  }
  return entries
}

const SHARE_KEYS = {
  body: ['title', 'kind', 'items', 'days', 'nextCursor'],
  items: [
    'id',
    'kind',
    'thumb_url',
    'view_url',
    'original_url',
    'width_px',
    'height_px',
    'taken_on',
  ],
  days: ['date', 'title', 'cards'],
}

/** 공유 응답에서 허용하지 않은 필드와 `secrets`의 글자가 나온 곳. 비어 있어야 한다 */
export function publicShareProblems(text: string, secrets: string[] = []): string[] {
  const body = JSON.parse(text) as Record<string, unknown>
  const extra = (at: string, row: object, allowed: string[]) =>
    Object.keys(row)
      .filter((k) => !allowed.includes(k))
      .map((k) => `${at}.${k}: 허용하지 않은 필드`)
  return [
    ...extra('share', body, SHARE_KEYS.body),
    ...(body.items as object[]).flatMap((x, i) => extra(`items[${i}]`, x, SHARE_KEYS.items)),
    ...(body.days as object[]).flatMap((x, i) => extra(`days[${i}]`, x, SHARE_KEYS.days)),
    ...secrets.filter((s) => s && text.includes(s)).map((s) => `공유하면 안 되는 값: ${s}`),
  ]
}
