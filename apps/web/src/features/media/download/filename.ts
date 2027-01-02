import type { MediaItem } from '@/api/types'

/** 내려받는 원본의 이름. 규칙은 서버의 `domain/media/filename.go`와 같다 */

/** 번호를 붙여도 파일 시스템의 한도 255바이트를 넘지 않는 길이 */
const MAX_NAME_BYTES = 200
/** 시간대를 모르면 일본 시각으로 적는다 */
const DEFAULT_ZONE = 'Asia/Tokyo'

const EXTENSIONS: Record<string, string> = {
  'image/jpeg': '.jpg',
  'image/png': '.png',
  'image/webp': '.webp',
  'image/heic': '.heic',
  'image/heif': '.heif',
  'image/avif': '.avif',
  'video/mp4': '.mp4',
  'video/quicktime': '.mov',
  'video/webm': '.webm',
}

/** 점을 포함한 확장자. 「사진 1.5배」처럼 점이 이름의 일부이면 빈 문자열이다 */
const extensionOf = (name: string) => /\.(?=[0-9]*[A-Za-z])[0-9A-Za-z]{1,5}$/.exec(name)?.[0] ?? ''

/** 경로 구분자, 윈도우에서 쓸 수 없는 글자, 제어 문자, 글자 방향을 바꾸는 문자를 없앤다 */
export const cleanName = (name: string) =>
  name.replace(/[\p{Cc}\p{Cf}\p{Cs}/\\:*?"<>|]/gu, '').replace(/^[ .]+|[ .]+$/g, '')

function cutBytes(text: string, limit: number): string {
  const encoder = new TextEncoder()
  const chars = [...text]
  let size = encoder.encode(text).length
  while (size > limit) size -= encoder.encode(chars.pop()).length
  return chars.join('')
}

/** 촬영지의 시각을 `20270101_000405` 형식으로. 시간대는 `Asia/Tokyo`이고, 예전에 올린 사진은 `+09:00`이다 */
function localStamp(iso: string, zone: string | null | undefined): string {
  const at = new Date(iso)
  const offset = /^([+-])(\d\d):(\d\d)$/.exec(zone ?? '')
  const format = (date: Date, timeZone: string) =>
    new Intl.DateTimeFormat('sv-SE', { timeZone, dateStyle: 'short', timeStyle: 'medium' })
      .format(date)
      .replace(/[-:]/g, '')
      .replace(' ', '_')
  if (offset) {
    const minutes = Number(offset[2]) * 60 + Number(offset[3])
    return format(new Date(at.getTime() + (offset[1] === '-' ? -1 : 1) * minutes * 60_000), 'UTC')
  }
  try {
    return format(at, zone || DEFAULT_ZONE)
  } catch {
    return format(at, DEFAULT_ZONE)
  }
}

type Named = Pick<MediaItem, 'taken_at' | 'taken_tz' | 'created_at' | 'mime_type' | 'original_name'>

/** 「YYYYMMDD_HHMMSS_원래이름」. 촬영 시각이 없으면 등록 시각을 쓴다 */
export function downloadName(m: Named): string {
  const name = cleanName(m.original_name ?? '')
  const found = extensionOf(name)
  const stem =
    name.slice(0, name.length - found.length) ||
    (m.mime_type.startsWith('video/') ? 'video' : 'photo')
  const extension = found || (EXTENSIONS[m.mime_type] ?? '')
  const prefix = `${localStamp(m.taken_at ?? m.created_at, m.taken_tz)}_`
  return prefix + cutBytes(stem, MAX_NAME_BYTES - prefix.length - extension.length) + extension
}

/** 같은 이름에는 확장자 앞에 `_2`부터 붙인다. 대소문자만 다른 이름도 같은 이름이다 */
export function uniqueNames(): (name: string) => string {
  const used = new Set<string>()
  return (name) => {
    const extension = extensionOf(name)
    const stem = name.slice(0, name.length - extension.length)
    let unique = name
    for (let i = 2; used.has(unique.toLowerCase()); i++) unique = `${stem}_${i}${extension}`
    used.add(unique.toLowerCase())
    return unique
  }
}

/** 저장 창에 미리 적는 zip의 이름 */
export const zipName = (title: string | undefined) =>
  `${cutBytes(cleanName(title ?? ''), MAX_NAME_BYTES) || 'journey'}.zip`

/** `812KB`, `45.2MB`, `1.2GB` */
export function formatBytes(bytes: number): string {
  const units = ['KB', 'MB', 'GB', 'TB']
  let value = bytes / 1024
  let unit = 0
  while (value >= 1023.95 && unit < units.length - 1) {
    value /= 1024
    unit++
  }
  return `${unit === 0 ? Math.ceil(value) : value.toFixed(1)}${units[unit]}`
}
