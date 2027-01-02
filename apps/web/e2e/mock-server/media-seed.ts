import { createHash } from 'node:crypto'
import { recordChange } from './changes'
import { SEED_CLIP_MS, seedClip } from './media-files'
import { PALETTES, sha256Hex } from './png'
import { addDays, addSeedPlayback, jstIso, putPhoto, store, type Rec } from './store'

/**
 * 사진 여러 장을 한 번에 만든다. 같은 옵션이면 번호, 날짜, 내용이 항상 같다.
 * 날짜마다 장수가 다르고 연속 사진, 형식만 다른 사진, 흔들린 사진, 동영상, 큰 동영상 3개(900MB)가 섞여 있다.
 */
const SHAPES = [
  [1600, 1200],
  [1200, 1600],
  [1600, 900],
  [1200, 1200],
] as const

const SPOTS = [
  { label: '신주쿠', lat: 35.6938, lng: 139.7034, scene: 'night', tags: ['야경', '네온'] },
  { label: '아사쿠사', lat: 35.7148, lng: 139.7967, scene: 'architecture', tags: ['사찰'] },
  { label: '하코네', lat: 35.2431, lng: 139.02, scene: 'scenery', tags: ['온천', '산'] },
  { label: '교토', lat: 35.0116, lng: 135.7681, scene: 'scenery', tags: ['단풍', '정원'] },
  { label: '오사카', lat: 34.6687, lng: 135.5013, scene: 'food', tags: ['간식', '거리'] },
  { label: '삿포로', lat: 43.0621, lng: 141.3544, scene: 'scenery', tags: ['눈', '공원'] },
] as const

const LARGE_VIDEO = 900_000_000
const MAX_COUNT = 20_000

const hash = (text: string): Buffer => createHash('sha256').update(text).digest()

/** 시각과 이름이 같으면 항상 같은 UUIDv7 */
function fixedId(ms: number, name: string): string {
  const b = hash(name).subarray(0, 16)
  b.writeUIntBE(ms, 0, 6)
  b[6] = (b[6]! & 0x0f) | 0x70
  b[8] = (b[8]! & 0x3f) | 0x80
  return b.toString('hex').replace(/^(.{8})(.{4})(.{4})(.{4})(.{12})$/, '$1-$2-$3-$4-$5')
}

/** 날짜별 장수. 1~9의 비율로 나누고 합은 정확히 `count`이다 */
function countsPerDay(count: number, days: number): number[] {
  const weights = Array.from({ length: days }, (_, d) => 1 + (hash(`day:${d}`)[0]! % 9))
  const total = weights.reduce((a, w) => a + w, 0)
  let seen = 0
  let placed = 0
  return weights.map((w) => {
    seen += w
    const until = Math.round((count * seen) / total)
    const n = until - placed
    placed = until
    return n
  })
}

const clock = (seconds: number): string =>
  [3600, 60].map((u) => String(Math.floor(seconds / u) % 60).padStart(2, '0')).join(':')

export function seedMedia(b: Rec): Rec | string {
  const { count = 5000, days = 250, start = '2024-01-01', tripId = null, ...unknown } = b
  if (Object.keys(unknown).length) return `알 수 없는 값: ${Object.keys(unknown).join(', ')}`
  if (!Number.isInteger(count) || count < 1 || count > MAX_COUNT)
    return `count는 1~${MAX_COUNT}입니다.`
  if (!Number.isInteger(days) || days < 1 || days > 3650) return 'days는 1~3650입니다.'
  if (!/^\d{4}-\d\d-\d\d$/.test(start) || Number.isNaN(Date.parse(start)))
    return 'start는 날짜입니다.'
  if (tripId !== null && !store.trips.has(tripId)) return '여행이 없습니다.'

  const tripDays = new Map(
    [...store.days.values()].filter((d) => d.trip_id === tripId).map((d) => [d.travel_date, d.id]),
  )
  const dates: { date: string; count: number }[] = []
  let first = ''
  let last = ''
  let videos = 0
  let n = 0
  countsPerDay(count, days).forEach((size, d) => {
    if (!size) return
    const date = addDays(start, d)
    dates.push({ date, count: size })
    const spot = SPOTS[Math.floor(d / 4) % SPOTS.length]!
    // 하루의 사진을 08시부터 21시까지 고르게 두고, 연속 사진 3장은 2초 간격으로 붙인다
    const second = (j: number) => 8 * 3600 + Math.floor((j * 13 * 3600) / size)
    const burstAt = size >= 8 ? 4 : -1
    for (let j = 0; j < size; j++, n++) {
      const inBurst = burstAt >= 0 && j >= burstAt && j < burstAt + 3
      const s = inBurst ? second(burstAt) + (j - burstAt) * 2 : second(j)
      const takenMs = Date.parse(jstIso(date, clock(s))) + (s % 60) * 1000
      const id = fixedId(takenMs, `photo:${n}`)
      const r = hash(`look:${n}`)
      const isVideo = n % 100 === 50 && !inBurst
      const [w, h] = isVideo ? [640, 360] : SHAPES[r[0]! % SHAPES.length]!
      const takenAt = new Date(takenMs).toISOString()
      const clip = isVideo ? seedClip(id) : null
      const number = String(n + 1).padStart(5, '0')
      putPhoto(
        tripId,
        id,
        {
          day_id: tripDays.get(date) ?? null,
          taken_at: takenAt,
          taken_on: date,
          taken_tz: 'Asia/Tokyo',
          created_at: new Date(takenMs + 3600_000).toISOString(),
          geom: {
            lat: spot.lat + (r[1]! - 128) / 12_800,
            lng: spot.lng + (r[2]! - 128) / 12_800,
          },
          place_label: spot.label,
          width_px: w,
          height_px: h,
          is_favorite: n % 37 === 0,
          ai_status: 'done',
          ai_scene: spot.scene,
          ai_tags: [...spot.tags],
          ai_caption: `${spot.label} ${isVideo ? '영상' : '사진'} ${n + 1}`,
          ai_score: Math.round((r[3]! / 255) * 100) / 100,
          original_name: isVideo ? `VID_${number}.webm` : `IMG_${number}.png`,
          ...(inBurst
            ? {
                burst_group_id: fixedId(takenMs - (j - burstAt) * 2000, `burst:${d}`),
                is_group_primary: j === burstAt,
              }
            : {}),
          ...(clip
            ? {
                media_type: 'video',
                mime_type: 'video/webm',
                original_url: `/files/seed-clip.webm?id=${id}`,
                sha256_hex: sha256Hex(clip),
                byte_size: videos < 3 ? LARGE_VIDEO : clip.length,
                duration_ms: SEED_CLIP_MS,
              }
            : {}),
        },
        r[4]! % PALETTES.length,
      )
      const rec = store.media.get(id)!
      if (isVideo) {
        videos++
        addSeedPlayback(rec, [`${spot.label} 입구`, `${spot.label} 골목`])
      } else if (!inBurst) {
        rec.blurry = n % 211 === 7
        if (d % 5 === 0 && size >= 4 && j < 2) rec.duplicateKey = `dup:${start}:${d}`
      }
      rec.backedUpAt = new Date(takenMs + 86_400_000).toISOString()
      recordChange('media', id)
      first ||= id
      last = id
    }
  })
  return { count, dates, first, last, videos }
}
