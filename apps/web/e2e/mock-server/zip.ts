import { createHash, randomBytes } from 'node:crypto'
import { crc32 } from 'node:zlib'
import { anyMedia, originalBytes } from './media'
import type { Rec } from './store'

/** 서버 zip: 파일 이름, 나누기, 압축하지 않은 zip. 이름 규칙은 서버의 `domain/media/filename.go`와 같다 */

const EXTENSIONS: Record<string, string> = {
  'image/jpeg': 'jpg',
  'image/png': 'png',
  'image/webp': 'webp',
  'image/heic': 'heic',
  'image/heif': 'heif',
  'image/avif': 'avif',
  'video/mp4': 'mp4',
  'video/quicktime': 'mov',
  'video/webm': 'webm',
}

export const isPhotoType = (mime: string): boolean =>
  mime.startsWith('image/') && !!EXTENSIONS[mime]
export const isVideoType = (mime: string): boolean =>
  mime.startsWith('video/') && !!EXTENSIONS[mime]

const extensionOf = (name: string): string =>
  /\.(?=[0-9]*[A-Za-z])[0-9A-Za-z]{1,5}$/.exec(name)?.[0] ?? ''

export const cleanName = (name: string): string =>
  name.replace(/[\p{Cc}\p{Cf}/\\:*?"<>|]/gu, '').replace(/^[ .]+|[ .]+$/g, '')

/** 촬영지의 시각을 `20270101_000405` 형식으로 */
function localStamp(m: Rec): string {
  const format = (timeZone: string) =>
    new Intl.DateTimeFormat('sv-SE', {
      timeZone,
      dateStyle: 'short',
      timeStyle: 'medium',
    }).format(new Date(m.taken_at ?? m.created_at))
  let text: string
  try {
    text = format(m.taken_tz ?? 'Asia/Seoul')
  } catch {
    text = format('Asia/Seoul')
  }
  return text.replace(/[-:]/g, '').replace(' ', '_')
}

/** 「YYYYMMDD_HHMMSS_원래이름」 */
export function downloadName(m: Rec): string {
  const name = cleanName(m.original_name ?? '')
  const found = extensionOf(name)
  const stem = name.slice(0, name.length - found.length)
  const known = EXTENSIONS[m.mime_type]
  const fallback = m.media_type === 'video' ? 'video' : 'photo'
  return `${localStamp(m)}_${stem || fallback}${found || (known ? `.${known}` : '')}`
}

/** zip 안에서 같은 이름에는 확장자 앞에 `_2`부터 붙인다. 대소문자만 다른 이름도 같은 이름이다 */
function uniqueNames(): (name: string) => string {
  const used = new Set<string>()
  return (name) => {
    const ext = extensionOf(name)
    const stem = name.slice(0, name.length - ext.length)
    let out = name
    for (let i = 2; used.has(out.toLowerCase()); i++) out = `${stem}_${i}${ext}`
    used.add(out.toLowerCase())
    return out
  }
}

/** Go의 `mime.FormatMediaType`처럼 ASCII가 아닌 이름은 `filename*`로 적는다 */
export const attachment = (name: string): string =>
  /^[\w.-]+$/.test(name)
    ? `attachment; filename=${name}`
    : `attachment; filename*=utf-8''${encodeURIComponent(name)}`

interface Archive {
  hash: string
  file_name: string
  entries: { id: string; name: string }[]
  expiresAt: number
}

const HOUR = 3600_000
const DEFAULT_MAX = 2 * 1024 ** 3
const archives = new Map<string, Archive>()

/** 시험이 정하는 값. `maxBytes`는 zip 하나에 넣는 원본 크기의 합이다 */
export const zipControl = { maxBytes: DEFAULT_MAX }

export function resetZip(): void {
  archives.clear()
  zipControl.maxBytes = DEFAULT_MAX
}

export function expireArchives(): number {
  for (const a of archives.values()) a.expiresAt = 0
  return archives.size
}

const hashOf = (token: string) => createHash('sha256').update(token).digest('hex')

/** 촬영 시각 순서의 사진을 나눠 담고 `DownloadFile` 목록을 만든다. 상한보다 큰 파일은 혼자 담는다 */
export function createArchives(items: Rec[], title: string, origin: string): Rec[] {
  const groups: Rec[][] = []
  let size = Infinity
  for (const m of items) {
    if (size + m.byte_size > zipControl.maxBytes) {
      groups.push([])
      size = 0
    }
    groups.at(-1)!.push(m)
    size += m.byte_size
  }
  const base = cleanName(title) || 'journey'
  return groups.map((group, i) => {
    const token = randomBytes(32).toString('base64url')
    const unique = uniqueNames()
    const archive: Archive = {
      hash: hashOf(token),
      file_name: groups.length > 1 ? `${base}_${i + 1}.zip` : `${base}.zip`,
      entries: group.map((m) => ({ id: m.id, name: unique(downloadName(m)) })),
      expiresAt: Date.now() + HOUR,
    }
    archives.set(archive.hash, archive)
    return {
      url: `${origin}/api/v1/public/downloads/${token}`,
      file_name: archive.file_name,
      item_count: group.length,
      byte_size: group.reduce((a, m) => a + m.byte_size, 0),
      expires_at: new Date(archive.expiresAt).toISOString(),
    }
  })
}

export function findArchive(token: string): Archive | null {
  const a = archives.get(hashOf(token))
  return a && a.expiresAt > Date.now() ? a : null
}

/** 압축하지 않은 zip을 파일마다 만들어 보낸다. 파일 이름은 UTF-8이다 */
export function* zipStream(archive: Archive, done: () => void): Generator<Buffer> {
  const central: Buffer[] = []
  let offset = 0
  for (const { id, name } of archive.entries) {
    const rec = anyMedia(id)
    const data = rec && originalBytes(rec)
    // 만든 뒤에 원본이 사라지면 서버도 전송을 끊는다
    if (!data) throw new Error(`원본이 없습니다: ${id}`)
    const [header, entry] = zipHeaders(name, data, name.slice(0, 15), offset)
    central.push(entry)
    offset += header.length + data.length
    yield header
    yield data
  }
  const directory = Buffer.concat(central)
  const end = Buffer.alloc(22)
  end.writeUInt32LE(0x06054b50, 0)
  end.writeUInt16LE(central.length, 8)
  end.writeUInt16LE(central.length, 10)
  end.writeUInt32LE(directory.length, 12)
  end.writeUInt32LE(offset, 16)
  yield directory
  yield end
  done()
}

/** 파일 하나의 지역 헤더와 중앙 목록의 항목 */
function zipHeaders(name: string, data: Buffer, stamp: string, offset: number): [Buffer, Buffer] {
  const [y, mo, d, h, mi, s] = /^(\d{4})(\d\d)(\d\d)_(\d\d)(\d\d)(\d\d)$/
    .exec(stamp)!
    .slice(1)
    .map(Number) as [number, number, number, number, number, number]
  const text = Buffer.from(name, 'utf8')
  // 두 헤더에 같은 순서로 들어가는 26바이트: 버전, 플래그(UTF-8), 방식(0), 시각, 날짜, CRC, 크기 2개, 이름 길이, 추가 길이
  const common = Buffer.alloc(26)
  common.writeUInt16LE(20, 0)
  common.writeUInt16LE(0x0800, 2)
  common.writeUInt16LE((h << 11) | (mi << 5) | (s >> 1), 6)
  common.writeUInt16LE(((y - 1980) << 9) | (mo << 5) | d, 8)
  common.writeUInt32LE(crc32(data), 10)
  common.writeUInt32LE(data.length, 14)
  common.writeUInt32LE(data.length, 18)
  common.writeUInt16LE(text.length, 22)
  const local = Buffer.concat([Buffer.from('PK\x03\x04', 'latin1'), common, text])
  const tail = Buffer.alloc(14)
  tail.writeUInt32LE(offset, 10)
  const entry = [Buffer.from('PK\x01\x02\x14\x00', 'latin1'), common, tail, text]
  return [local, Buffer.concat(entry)]
}
