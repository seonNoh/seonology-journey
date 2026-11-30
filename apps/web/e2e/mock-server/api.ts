import { createHash, generateKeyPairSync, randomBytes } from 'node:crypto'
import type { IncomingMessage, ServerResponse } from 'node:http'
import { displayNameOf } from './oidc'
import { LODGING, matchFixtures, PLACES } from './fixtures'
import {
  putPhoto,
  buildCard,
  dateInTz,
  dayIdFor,
  makeDays,
  nearestStation,
  routePolyline,
  seedStations,
  stationRec,
  store,
  withOrigin,
  type Rec,
} from './store'
import type { Spec } from './spec'
import { cardChanged, completeAi, mediaUpdated } from './ws'
import { decodeJwt, haversineM, nowIso, readBody, send, uuidv7 } from './util'

export class HttpError extends Error {
  constructor(
    readonly status: number,
    readonly code: string,
    message: string,
    readonly currentVersion?: number,
  ) {
    super(message)
  }
}

interface Ctx {
  /** 요청을 보낸 웹 앱의 주소(Origin 헤더) */
  appOrigin: string
  params: Record<string, string>
  query: URLSearchParams
  body: any
  raw: Buffer
  user: string
  origin: string
}
interface Result {
  status: number
  body?: unknown
}
type Handler = (c: Ctx) => Result | Promise<Result>

interface Route {
  method: string
  re: RegExp
  names: string[]
  opId: string
  handler: Handler
  /** 정의 파일에 아직 없는 요청·응답 형식은 직접 지정한다 */
  reqSchema?: object
  resSchema?: string
  noAuth?: boolean
}

export const apiStats = {
  requests: 0,
  validationFailures: [] as string[],
  calendarConnectBodies: [] as Rec[],
  unauthorized: 0,
}

export function resetApi(): void {
  apiStats.requests = 0
  apiStats.validationFailures = []
  apiStats.calendarConnectBodies = []
  apiStats.unauthorized = 0
}

const routes: Route[] = []

function route(
  method: string,
  path: string,
  opId: string,
  handler: Handler,
  extra: Partial<Route> = {},
): void {
  const names: string[] = []
  const re = new RegExp(
    '^' +
      path.replace(/[.*+?^$()|[\]\\]/g, '\\$&').replace(/\{([^}]+)\}/g, (_m, n: string) => {
        names.push(n)
        return '([^/]+)'
      }) +
      '$',
  )
  routes.push({ method, re, names, opId, handler, ...extra })
}

const bad = (message: string) => new HttpError(400, 'VALIDATION_FAILED', message)
const notFound = (what: string) =>
  new HttpError(404, 'NOT_FOUND', `${what}을(를) 찾을 수 없습니다.`)
const conflict = (what: string, v: number) =>
  new HttpError(409, 'VERSION_CONFLICT', `다른 기기에서 먼저 수정된 ${what}입니다.`, v)

function page(items: Rec[], q: URLSearchParams, extra: Rec = {}): Result {
  const limit = Math.max(1, Number(q.get('limit') ?? 50))
  const offset = Number(q.get('cursor') ?? 0) || 0
  const slice = items.slice(offset, offset + limit)
  const next = offset + limit < items.length ? String(offset + limit) : null
  return { status: 200, body: { items: slice, nextCursor: next, ...extra } }
}

function trip(id: string): Rec {
  const t = store.trips.get(id)
  if (!t) throw notFound('여정')
  return t
}

function card(id: string): Rec {
  const c = store.cards.get(id)
  if (!c) throw notFound('카드')
  return c
}

const requiresDay = (category: string, status: string) =>
  category === 'transit' ||
  category === 'lodging' ||
  (category === 'schedule' && status === 'confirmed')

function applyPatch(target: Rec, body: Rec, who: string, label: string): void {
  if (body.version !== target.version) throw conflict(label, target.version)
  for (const [k, v] of Object.entries(body)) if (k !== 'version') target[k] = v
  target.version += 1
  target.updated_by = who
  if ('updated_at' in target || label === '카드' || label === '여정') target.updated_at = nowIso()
}

function pngSize(b: Buffer): { w: number; h: number } | null {
  if (b.length > 24 && b.readUInt32BE(0) === 0x89504e47)
    return { w: b.readUInt32BE(16), h: b.readUInt32BE(20) }
  return null
}

/** PNG·WebP(VP8·VP8L·VP8X)·JPEG의 가로세로를 헤더에서 읽는다 */
export function imageSize(b: Buffer): { w: number; h: number } | null {
  const png = pngSize(b)
  if (png) return png
  if (
    b.length > 30 &&
    b.toString('ascii', 0, 4) === 'RIFF' &&
    b.toString('ascii', 8, 12) === 'WEBP'
  ) {
    const kind = b.toString('ascii', 12, 16)
    if (kind === 'VP8X') return { w: 1 + b.readUIntLE(24, 3), h: 1 + b.readUIntLE(27, 3) }
    if (kind === 'VP8 ') return { w: b.readUInt16LE(26) & 0x3fff, h: b.readUInt16LE(28) & 0x3fff }
    if (kind === 'VP8L') {
      const bits = b.readUInt32LE(21)
      return { w: (bits & 0x3fff) + 1, h: ((bits >> 14) & 0x3fff) + 1 }
    }
  }
  if (b.length > 4 && b[0] === 0xff && b[1] === 0xd8) {
    let i = 2
    while (i + 9 < b.length) {
      if (b[i] !== 0xff) return null
      const marker = b[i + 1]!
      const len = b.readUInt16BE(i + 2)
      if (marker >= 0xc0 && marker <= 0xcf && marker !== 0xc4 && marker !== 0xc8 && marker !== 0xcc)
        return { h: b.readUInt16BE(i + 5), w: b.readUInt16BE(i + 7) }
      i += 2 + len
    }
  }
  return null
}

const mediaOut = (rec: { item: Rec }, origin: string) => withOrigin(rec.item, origin)

// ───────── 사용자·여정 ─────────
route('GET', '/api/v1/me', 'getMe', (c) => ({
  status: 200,
  body: {
    sub: `mock-sub-${c.user}`,
    username: c.user,
    display_name: displayNameOf(c.user),
    role: 'journey-admin',
    home_tz: 'Asia/Seoul',
    calendar_connection: store.calendar,
    partner: { username: c.user === 'seon' ? 'kkogu' : 'seon', online: true, updated_at: nowIso() },
  },
}))

route('GET', '/api/v1/trips', 'listTrips', (c) => {
  let list = [...store.trips.values()]
  const s = c.query.get('status')
  const y = c.query.get('year')
  const tag = c.query.get('tag')
  if (s) list = list.filter((t) => t.status === s)
  if (y) list = list.filter((t) => t.start_date.startsWith(y))
  if (tag) list = list.filter((t) => t.tags.includes(tag))
  list.sort((a, b) => (a.start_date < b.start_date ? 1 : -1))
  return page(list, c.query)
})

route('POST', '/api/v1/trips', 'createTrip', (c) => {
  const b = c.body
  if (b.end_date < b.start_date) throw bad('end_date는 start_date보다 빠를 수 없습니다.')
  const t = nowIso()
  const created: Rec = {
    id: uuidv7(),
    title: b.title,
    summary: b.summary ?? null,
    countries: b.countries ?? [],
    regions: b.regions ?? [],
    start_date: b.start_date,
    end_date: b.end_date,
    timezone: b.timezone ?? 'Asia/Tokyo',
    status: b.status ?? 'planning',
    cover_media_id: b.cover_media_id ?? null,
    budget_krw: b.budget_krw ?? null,
    budget_jpy: b.budget_jpy ?? null,
    live_share_on: b.live_share_on ?? false,
    tags: b.tags ?? [],
    created_by: c.user,
    updated_by: c.user,
    version: 1,
    created_at: t,
    updated_at: t,
  }
  store.trips.set(created.id, created)
  const days = makeDays(created.id, created.start_date, created.end_date)
  for (const d of days) store.days.set(d.id, d)
  return { status: 201, body: { trip: created, days } }
})

route('GET', '/api/v1/trips/{tripId}', 'getTrip', (c) => {
  const t = trip(c.params.tripId!)
  const days = [...store.days.values()]
    .filter((d) => d.trip_id === t.id)
    .sort((a, b) => a.day_number - b.day_number)
  return { status: 200, body: { trip: t, days } }
})

route('PATCH', '/api/v1/trips/{tripId}', 'patchTrip', (c) => {
  const t = trip(c.params.tripId!)
  applyPatch(t, c.body, c.user, '여정')
  return { status: 200, body: t }
})

route('DELETE', '/api/v1/trips/{tripId}', 'deleteTrip', (c) => {
  const t = trip(c.params.tripId!)
  for (const m of [store.days, store.cards, store.media, store.expenses, store.checklists] as Map<
    string,
    any
  >[])
    for (const [k, v] of [...m]) if ((v.item ?? v).trip_id === t.id) m.delete(k)
  store.trips.delete(t.id)
  return { status: 204 }
})

route('GET', '/api/v1/trips/{tripId}/days/{dayId}', 'getTripDay', (c) => {
  const d = store.days.get(c.params.dayId!)
  if (!d || d.trip_id !== c.params.tripId) throw notFound('일차')
  return { status: 200, body: d }
})

route('PATCH', '/api/v1/trips/{tripId}/days/{dayId}', 'patchTripDay', (c) => {
  const d = store.days.get(c.params.dayId!)
  if (!d || d.trip_id !== c.params.tripId) throw notFound('일차')
  applyPatch(d, c.body, c.user, '일차')
  return { status: 200, body: d }
})

// ───────── 카드 ─────────
route('GET', '/api/v1/trips/{tripId}/cards', 'listPlanCards', (c) => {
  trip(c.params.tripId!)
  let list = [...store.cards.values()].filter((x) => x.trip_id === c.params.tripId)
  const cat = c.query.get('category')
  const day = c.query.get('dayId')
  if (cat) list = list.filter((x) => x.category === cat)
  if (day) list = list.filter((x) => x.day_id === day)
  if (c.query.get('unassigned') === 'true') list = list.filter((x) => !x.day_id)
  list.sort((a, b) => a.sort_order - b.sort_order)
  return page(list, c.query)
})

route('POST', '/api/v1/trips/{tripId}/cards', 'createPlanCard', (c) => {
  const t = trip(c.params.tripId!)
  const b = c.body
  const status = b.status ?? (b.category === 'visit_candidate' ? 'candidate' : 'planned')
  if (requiresDay(b.category, status) && !b.day_id) throw bad('이 카드는 day_id가 필요합니다.')
  if (b.day_id) {
    const d = store.days.get(b.day_id)
    if (!d || d.trip_id !== t.id) throw bad('day_id가 이 여정의 일차가 아닙니다.')
  }
  if (b.details?.category !== b.category) throw bad('details.category가 category와 다릅니다.')
  const max = Math.max(
    0,
    ...[...store.cards.values()].filter((x) => x.trip_id === t.id).map((x) => x.sort_order),
  )
  const created = buildCard(t.id, {
    ...b,
    status,
    timezone: b.timezone ?? t.timezone,
    sort_order: b.sort_order ?? max + 1,
    created_by: c.user,
    updated_by: c.user,
  })
  store.cards.set(created.id, created)
  cardChanged(t.id, 'created', created, c.user)
  return { status: 201, body: created }
})

route('PATCH', '/api/v1/cards/{cardId}', 'patchPlanCard', (c) => {
  const x = card(c.params.cardId!)
  const next = { ...x, ...c.body }
  if (requiresDay(next.category, next.status) && !next.day_id)
    throw bad('이 카드는 day_id가 필요합니다.')
  applyPatch(x, c.body, c.user, '카드')
  cardChanged(x.trip_id, 'updated', x, c.user)
  return { status: 200, body: x }
})

route('DELETE', '/api/v1/cards/{cardId}', 'deletePlanCard', (c) => {
  const x = card(c.params.cardId!)
  store.cards.delete(x.id)
  cardChanged(x.trip_id, 'deleted', x, c.user)
  return { status: 204 }
})

route('POST', '/api/v1/trips/{tripId}/cards:reorder', 'reorderPlanCards', (c) => {
  const t = trip(c.params.tripId!)
  const items: Rec[] = c.body.items
  for (const it of items) {
    const x = card(it.card_id)
    if (x.trip_id !== t.id) throw notFound('카드')
    if (x.version !== it.version) throw conflict('카드', x.version)
  }
  for (const it of items) {
    const x = card(it.card_id)
    if ('day_id' in it) x.day_id = it.day_id
    if ('sort_order' in it) x.sort_order = it.sort_order
    if ('start_at' in it) x.start_at = it.start_at
    x.version += 1
    x.updated_by = c.user
    x.updated_at = nowIso()
    cardChanged(t.id, 'reordered', x, c.user)
  }
  return { status: 204 }
})

route('POST', '/api/v1/trips/{tripId}/vouchers:parse', 'parseTravelVoucher', async (c) => {
  const t = trip(c.params.tripId!)
  if (c.raw.length === 0) throw bad('파일이 비어 있습니다.')
  const mediaId = uuidv7()
  const item = putPhoto(
    t.id,
    mediaId,
    {
      media_type: 'voucher',
      width_px: 1200,
      height_px: 1600,
      ai_status: 'done',
      taken_at: nowIso(),
      taken_tz: t.timezone,
      sha256_hex: createHash('sha256').update(c.raw).digest('hex'),
      byte_size: c.raw.length,
    },
    3,
  )
  const day = dayIdFor(t.id, dateInTz(new Date(), t.timezone))
  void item
  return {
    status: 200,
    body: {
      category: 'transit',
      title: '노조미 15호 도쿄 → 신오사카',
      booking_ref: 'EX-4471-20',
      start_at: new Date(Date.now() + 26 * 3600_000).toISOString(),
      end_at: new Date(Date.now() + 28.5 * 3600_000).toISOString(),
      place_name: '도쿄역',
      place_name_local: '東京駅',
      cost_amount: 14720,
      cost_currency: 'JPY',
      details: {
        category: 'transit',
        mode: 'shinkansen',
        operator: 'JR東海',
        line_name: '도카이도 신칸센',
        train_or_flight_no: 'のぞみ15号',
        dep_station: '도쿄',
        arr_station: '신오사카',
        seat_info: '12호차 5A',
      },
      media_id: mediaId,
      ...(day ? {} : {}),
    },
  }
})

// ───────── 외부 연동 검색 ─────────
const SEARCH_Q = (c: Ctx) => {
  const q = (c.query.get('q') ?? '').trim()
  if (!q) throw bad('q는 필수입니다.')
  return q
}

route('GET', '/api/v1/integrations/transit/stations', 'searchStations', (c) => {
  const q = SEARCH_Q(c).toLowerCase()
  const country = c.query.get('country')
  const items = seedStations()
    .map(stationRec)
    .filter(
      (s) =>
        (!country || s.country_code === country) &&
        (s.name.includes(q) || s.name_local.toLowerCase().includes(q) || s.id.includes(q)),
    )
  return page(items, c.query)
})

route('POST', '/api/v1/integrations/transit:search', 'searchTransitRoutes', (c) => {
  const b = c.body
  const from = stationRec(nearestStation(b.origin.lat, b.origin.lng, b.country_code))
  const to = stationRec(nearestStation(b.destination.lat, b.destination.lng, b.country_code))
  if (!from.id || !to.id || from.id === to.id)
    return { status: 200, body: { items: [], nextCursor: null } }
  const start = b.departure_at ? new Date(b.departure_at) : new Date(Date.now() + 3600_000)
  const jp = b.country_code === 'JP'
  const a: [number, number] = [from.geom.lng, from.geom.lat]
  const z: [number, number] = [to.geom.lng, to.geom.lat]
  const mk = (
    min: number,
    transfers: number,
    fare: number,
    mode: string,
    line: string,
    op: string,
    no: string,
  ) => ({
    provider: jp ? 'ekispert' : 'odsay',
    start_at: start.toISOString(),
    end_at: new Date(start.getTime() + min * 60_000).toISOString(),
    duration_min: min,
    transfer_count: transfers,
    ic_card_fare: fare,
    currency: jp ? 'JPY' : 'KRW',
    polyline: routePolyline(a, z),
    segments: [
      {
        mode,
        operator: op,
        line_name: line,
        train_or_flight_no: no,
        dep_station: from,
        arr_station: to,
        dep_platform: '4',
        arr_platform: '2',
        start_at: start.toISOString(),
        end_at: new Date(start.getTime() + min * 60_000).toISOString(),
        duration_min: min,
        polyline: routePolyline(a, z),
      },
    ],
  })
  const items = jp
    ? [
        mk(85, 0, 2470, 'rail', '로망스카', '小田急電鉄', 'ロマンスカー'),
        mk(118, 1, 1260, 'rail', '급행', '小田急電鉄', ''),
      ]
    : [
        mk(160, 0, 59800, 'rail', 'KTX', '코레일', 'KTX 101'),
        mk(205, 1, 41600, 'bus', '고속버스', '', ''),
      ]
  return { status: 200, body: { items, nextCursor: null } }
})

route('GET', '/api/v1/integrations/lodging:search', 'searchLodging', (c) =>
  page(matchFixtures(LODGING, SEARCH_Q(c), c.query.get('country')), c.query),
)
route('GET', '/api/v1/integrations/places:search', 'searchPlaces', (c) =>
  page(matchFixtures(PLACES, SEARCH_Q(c), c.query.get('country')), c.query),
)

route('GET', '/api/v1/trips/{tripId}/context/here', 'getHereContext', (c) => {
  const t = trip(c.params.tripId!)
  const here = { lat: Number(c.query.get('lat')), lng: Number(c.query.get('lng')) }
  if (Number.isNaN(here.lat) || Number.isNaN(here.lng)) throw bad('lat·lng가 올바르지 않습니다.')
  const cards = [...store.cards.values()].filter((x) => x.trip_id === t.id)
  const now = Date.now()
  const nextTransit = cards
    .filter((x) => x.category === 'transit' && x.start_at && Date.parse(x.start_at) > now)
    .sort((a, b) => Date.parse(a.start_at) - Date.parse(b.start_at))[0]
  const nearby = cards
    .filter((x) => x.geom && (x.category === 'visit_candidate' || x.day_id))
    .map((x) => ({ card: x, distance_m: haversineM(here, x.geom) }))
    .filter((x) => x.distance_m <= 3000)
    .sort((a, b) => a.distance_m - b.distance_m)
    .slice(0, 5)
  const lodging = cards.find((x) => x.category === 'lodging')
  const body: Rec = { nearby_cards: nearby }
  if (nextTransit)
    body.next_departure = {
      card: nextTransit,
      leave_at: new Date(Date.parse(nextTransit.start_at) - 25 * 60_000).toISOString(),
    }
  if (lodging) {
    body.reservation_briefing = {
      card: lodging,
      voucher_media_ids: [...store.media.values()]
        .filter((m) => m.item.card_id === lodging.id && m.item.media_type === 'voucher')
        .map((m) => m.item.id),
    }
  }
  return { status: 200, body }
})

// ───────── 미디어 ─────────
route('POST', '/api/v1/trips/{tripId}/media:presign', 'presignMediaUpload', (c) => {
  const t = trip(c.params.tripId!)
  const b = c.body
  const isVideo = b.media_type === 'video'
  if (!isVideo && b.poster) throw bad('poster는 동영상에서만 보냅니다.')
  if (b.poster && b.poster.byte_size > 2 * 1024 * 1024) throw bad('poster는 2MiB 이하여야 합니다.')
  const dup = [...store.media.values()].find(
    (m) => m.item.trip_id === t.id && m.item.sha256_hex === b.sha256_hex,
  )
  if (dup) return { status: 200, body: { media: mediaOut(dup, c.origin) } }
  const mediaId = uuidv7()
  const objectKey = `uploads/${t.id}/${mediaId}`
  const posterKey = `${objectKey}/poster`
  store.pending.set(mediaId, {
    tripId: t.id,
    mediaId,
    objectKey,
    sha256: b.sha256_hex,
    mime: b.mime_type,
    size: b.byte_size,
    mediaType: b.media_type,
    ...(b.poster
      ? { poster: { mime: b.poster.mime_type, size: b.poster.byte_size, objectKey: posterKey } }
      : {}),
  })
  const expires = new Date(Date.now() + 15 * 60_000).toISOString()
  return {
    status: 200,
    body: {
      upload: {
        media_id: mediaId,
        object_key: objectKey,
        upload_url: `${c.origin}/__upload/${mediaId}`,
        headers: { 'Content-Type': b.mime_type },
        expires_at: expires,
        ...(b.poster
          ? {
              poster_upload: {
                object_key: posterKey,
                upload_url: `${c.origin}/__upload/${mediaId}/poster`,
                headers: { 'Content-Type': b.poster.mime_type },
                expires_at: expires,
              },
            }
          : {}),
      },
    },
  }
})

route('POST', '/api/v1/trips/{tripId}/media:confirm', 'confirmMediaUpload', (c) => {
  const t = trip(c.params.tripId!)
  const b = c.body
  const p = store.pending.get(b.media_id)
  if (!p || p.tripId !== t.id || p.objectKey !== b.object_key)
    throw bad('presign하지 않은 업로드입니다.')
  if (!p.bytes) throw bad('저장소에 객체가 없습니다. PUT이 끝나지 않았습니다.')
  if (p.sha256 !== b.sha256_hex) throw bad('sha256_hex가 presign 때와 다릅니다.')
  if (p.poster) {
    if (b.poster_object_key !== p.poster.objectKey) throw bad('poster_object_key가 다릅니다.')
    if (!p.poster.bytes) throw bad('포스터 객체가 없습니다. PUT이 끝나지 않았습니다.')
  } else if (b.poster_object_key) {
    throw bad('poster_object_key는 동영상에서만 보냅니다.')
  }
  store.pending.delete(b.media_id)
  const noThumb = p.mediaType === 'video' && !p.poster
  const size = p.mediaType === 'video' ? null : pngSize(p.bytes)
  const posterSize = p.poster?.bytes ? imageSize(p.poster.bytes) : null
  const today = dateInTz(new Date(), t.timezone)
  const item = putPhoto(
    t.id,
    b.media_id,
    {
      media_type: b.media_type,
      day_id: dayIdFor(t.id, today) ?? undefined,
      sha256_hex: b.sha256_hex,
      mime_type: b.mime_type,
      byte_size: b.byte_size,
      width_px: posterSize?.w ?? size?.w ?? (noThumb ? undefined : 1600),
      height_px: posterSize?.h ?? size?.h ?? (noThumb ? undefined : 1200),
      taken_at: nowIso(),
      taken_tz: t.timezone,
      ai_status: 'pending',
      original_url: `/files/up-${b.media_id}`,
      // 포스터가 없는 동영상은 썸네일이 없다
      thumb_sm_url: noThumb ? undefined : `/files/up-${b.media_id}?s=sm`,
      thumb_lg_url: noThumb ? undefined : `/files/up-${b.media_id}?s=lg`,
    },
    0,
  )
  const rec = store.media.get(b.media_id)!
  rec.bytes = p.bytes
  if (p.poster) {
    rec.posterBytes = p.poster.bytes
    rec.posterMime = p.poster.mime
  }
  setTimeout(() => completeAi(t.id, b.media_id), 1500)
  return { status: 200, body: withOrigin(item, c.origin) }
})

route('GET', '/api/v1/media', 'listMedia', (c) => {
  let list = [...store.media.values()].map((m) => m.item)
  const q = c.query
  const eq = (key: string, field: string) => {
    const v = q.get(key)
    if (v) list = list.filter((m) => m[field] === v)
  }
  eq('tripId', 'trip_id')
  eq('dayId', 'day_id')
  eq('cardId', 'card_id')
  eq('mediaType', 'media_type')
  eq('scene', 'ai_scene')
  const place = q.get('place')
  if (place) list = list.filter((m) => (m.place_label ?? '').includes(place))
  const tag = q.get('aiTag')
  if (tag) list = list.filter((m) => m.ai_tags.includes(tag))
  const term = (q.get('q') ?? '').trim().toLowerCase()
  if (term)
    list = list.filter((m) =>
      [m.ai_caption ?? '', m.place_label ?? '', ...m.ai_tags]
        .join(' ')
        .toLowerCase()
        .includes(term),
    )
  if (q.get('collapseBursts') === 'true')
    list = list.filter((m) => !m.burst_group_id || m.is_group_primary)
  if (q.get('favorite') === 'true') list = list.filter((m) => m.is_favorite)
  list.sort((a, b) =>
    String(b.taken_at ?? b.created_at).localeCompare(String(a.taken_at ?? a.created_at)),
  )
  const out = page(list, q)
  ;(out.body as Rec).items = (out.body as Rec).items.map((m: Rec) => withOrigin(m, c.origin))
  return out
})

route('PATCH', '/api/v1/media/{mediaId}', 'patchMedia', (c) => {
  const rec = store.media.get(c.params.mediaId!)
  if (!rec) throw notFound('미디어')
  const m = rec.item
  if (c.body.version !== m.version) throw conflict('미디어', m.version)
  for (const [k, v] of Object.entries(c.body)) if (k !== 'version') m[k] = v
  m.version += 1
  if (m.trip_id) mediaUpdated(m.trip_id, m.id)
  return { status: 200, body: withOrigin(m, c.origin) }
})

route('DELETE', '/api/v1/media/{mediaId}', 'deleteMedia', (c) => {
  if (!store.media.delete(c.params.mediaId!)) throw notFound('미디어')
  return { status: 204 }
})

// ───────── 지출·체크리스트 ─────────
route('GET', '/api/v1/trips/{tripId}/expenses', 'listExpenses', (c) => {
  trip(c.params.tripId!)
  const list = [...store.expenses.values()]
    .filter((e) => e.trip_id === c.params.tripId)
    .sort((a, b) => b.spent_at.localeCompare(a.spent_at))
  const totals = { JPY: 0, KRW: 0 }
  for (const e of list) totals[e.currency as 'JPY' | 'KRW'] += e.amount
  return page(list, c.query, { totals })
})

route('POST', '/api/v1/trips/{tripId}/expenses', 'createExpense', (c) => {
  trip(c.params.tripId!)
  const b = c.body
  const e = {
    id: uuidv7(),
    trip_id: c.params.tripId,
    ...b,
    currency: b.currency ?? 'JPY',
    payment_method: b.payment_method ?? 'card',
    spent_at: b.spent_at ?? nowIso(),
    created_by: c.user,
    version: 1,
  }
  store.expenses.set(e.id, e)
  return { status: 201, body: e }
})

route('PATCH', '/api/v1/expenses/{id}', 'patchExpense', (c) => {
  const e = store.expenses.get(c.params.id!)
  if (!e) throw notFound('지출')
  applyPatch(e, c.body, c.user, '지출')
  delete e.updated_by
  return { status: 200, body: e }
})

route('DELETE', '/api/v1/expenses/{id}', 'deleteExpense', (c) => {
  if (!store.expenses.delete(c.params.id!)) throw notFound('지출')
  return { status: 204 }
})

route('GET', '/api/v1/trips/{tripId}/checklists', 'listChecklists', (c) => {
  trip(c.params.tripId!)
  let list = [...store.checklists.values()].filter((x) => x.trip_id === c.params.tripId)
  const g = c.query.get('group')
  if (g) list = list.filter((x) => x.group_name === g)
  list.sort((a, b) => a.sort_order - b.sort_order)
  return page(list, c.query)
})

route('POST', '/api/v1/trips/{tripId}/checklists', 'createChecklist', (c) => {
  trip(c.params.tripId!)
  const max = Math.max(
    0,
    ...[...store.checklists.values()]
      .filter((x) => x.trip_id === c.params.tripId)
      .map((x) => x.sort_order),
  )
  const x = {
    id: uuidv7(),
    trip_id: c.params.tripId,
    is_checked: false,
    sort_order: max + 1,
    ...c.body,
    updated_by: c.user,
    updated_at: nowIso(),
    version: 1,
  }
  store.checklists.set(x.id, x)
  return { status: 201, body: x }
})

route('PATCH', '/api/v1/checklists/{id}', 'patchChecklist', (c) => {
  const x = store.checklists.get(c.params.id!)
  if (!x) throw notFound('체크리스트')
  applyPatch(x, c.body, c.user, '체크리스트')
  return { status: 200, body: x }
})

route('DELETE', '/api/v1/checklists/{id}', 'deleteChecklist', (c) => {
  if (!store.checklists.delete(c.params.id!)) throw notFound('체크리스트')
  return { status: 204 }
})

// ───────── Google 캘린더(서버가 state를 서명해 인증 주소를 만든다) ─────────
route('POST', '/api/v1/integrations/google-calendar:authorize', 'authorizeGoogleCalendar', (c) => {
  const state = `${uuidv7()}.${randomBytes(12).toString('hex')}`
  store.calendarStates.set(state, { user: c.user, used: false })
  const redirect = `${c.appOrigin || 'http://localhost:4173'}/settings/calendar/callback`
  const q = new URLSearchParams({
    client_id: 'mock-google-client.apps.googleusercontent.com',
    redirect_uri: redirect,
    response_type: 'code',
    scope:
      'https://www.googleapis.com/auth/calendar.events https://www.googleapis.com/auth/calendar.calendarlist.readonly',
    access_type: 'offline',
    prompt: 'consent',
    state,
  })
  return {
    status: 200,
    body: { authorizationUrl: `https://accounts.google.com/o/oauth2/v2/auth?${q.toString()}` },
  }
})

route('POST', '/api/v1/integrations/google-calendar:connect', 'connectGoogleCalendar', (c) => {
  apiStats.calendarConnectBodies.push(c.body)
  const st = store.calendarStates.get(c.body.state)
  // 서버가 발급한 state만 한 번 받는다(위조·타 사용자·재사용은 400)
  if (!st || st.used || st.user !== c.user) throw bad('state가 올바르지 않습니다.')
  st.used = true
  if (c.body.code === 'deny') throw bad('코드를 교환하지 못했습니다.')
  store.calendar = {
    google_email: 'seon.demo@example.com',
    target_calendar_id: 'primary',
    sync_enabled: true,
    updated_at: nowIso(),
  }
  return { status: 200, body: store.calendar }
})

route('PATCH', '/api/v1/integrations/google-calendar', 'patchGoogleCalendar', (c) => {
  if (!store.calendar) throw notFound('캘린더 연동')
  const b = c.body
  if (b.targetCalendarId !== undefined) store.calendar.target_calendar_id = b.targetCalendarId
  if (b.syncEnabled !== undefined) store.calendar.sync_enabled = b.syncEnabled
  store.calendar.updated_at = nowIso()
  return { status: 200, body: store.calendar }
})

route('GET', '/api/v1/integrations/google-calendar/calendars', 'listGoogleCalendars', (c) => {
  if (!store.calendar) throw notFound('캘린더 연동')
  return page(
    [
      {
        id: 'primary',
        summary: 'seon.demo@example.com',
        primary: true,
        timezone: 'Asia/Seoul',
        access_role: 'owner',
      },
      {
        id: 'travel',
        summary: '여행',
        primary: false,
        timezone: 'Asia/Seoul',
        access_role: 'owner',
      },
      { id: 'shared', summary: '공유 일정', primary: false, access_role: 'writer' },
    ],
    c.query,
  )
})

route('DELETE', '/api/v1/integrations/google-calendar', 'disconnectGoogleCalendar', () => {
  if (!store.calendar) throw notFound('캘린더 연동')
  store.calendar = null
  return { status: 204 }
})

route('POST', '/api/v1/trips/{tripId}/calendar:sync', 'syncTripCalendar', (c) => {
  trip(c.params.tripId!)
  if (!store.calendar) throw notFound('캘린더 연동')
  return { status: 202 }
})

// ───────── 실패 작업·하이라이트 ─────────
route('GET', '/api/v1/trips/{tripId}/jobs/failed', 'listFailedJobs', (c) => {
  trip(c.params.tripId!)
  return page(store.failedJobs.get(c.params.tripId!) ?? [], c.query)
})

route('POST', '/api/v1/trips/{tripId}/jobs/{jobId}/retry', 'retryFailedJob', (c) => {
  trip(c.params.tripId!)
  const list = store.failedJobs.get(c.params.tripId!) ?? []
  const i = list.findIndex((j) => j.id === c.params.jobId)
  if (i < 0) throw notFound('작업')
  list.splice(i, 1)
  store.retriedJobs.push(c.params.jobId!)
  return { status: 202 }
})

route('GET', '/api/v1/trips/{tripId}/media/highlights', 'listTripHighlights', (c) => {
  trip(c.params.tripId!)
  const items = (store.highlights.get(c.params.tripId!) ?? [])
    .map((id) => store.media.get(id))
    .filter((m): m is NonNullable<typeof m> => !!m)
    .map((m) => withOrigin(m.item, c.origin))
  return { status: 200, body: items }
})

// ───────── Web Push ─────────
/** 실제 P-256 공개키(비압축 65바이트)를 VAPID 공개키로 내보낸다. 개인키는 쓰지 않는다 */
const VAPID_PUBLIC = (() => {
  const jwk = generateKeyPairSync('ec', { namedCurve: 'prime256v1' }).publicKey.export({
    format: 'jwk',
  }) as { x: string; y: string }
  return Buffer.concat([
    Buffer.from([4]),
    Buffer.from(jwk.x, 'base64url'),
    Buffer.from(jwk.y, 'base64url'),
  ]).toString('base64url')
})()

export const VAPID_PUBLIC_KEY = VAPID_PUBLIC

route('GET', '/api/v1/push/vapid-public-key', 'getVAPIDPublicKey', () => ({
  status: 200,
  body: { publicKey: VAPID_PUBLIC },
}))

route('POST', '/api/v1/push/devices', 'registerPushDevice', (c) => {
  const b = c.body
  if (b.provider === 'web_push' && (!b.endpoint || !b.p256dh || !b.auth))
    throw bad('web_push는 endpoint·p256dh·auth가 필요합니다.')
  if (b.provider === 'fcm' && !b.token) throw bad('fcm은 token이 필요합니다.')
  const id = uuidv7()
  store.pushDevices.set(id, { id, user: c.user, ...b })
  return { status: 201, body: { deviceId: id } }
})

route('DELETE', '/api/v1/push/devices/{deviceId}', 'deletePushDevice', (c) => {
  const d = store.pushDevices.get(c.params.deviceId!)
  if (!d || d.user !== c.user) throw notFound('기기')
  store.pushDevices.delete(d.id)
  return { status: 204 }
})

// ───────── 디스패치 ─────────
export async function handleApi(
  spec: Spec,
  req: IncomingMessage,
  res: ServerResponse,
  url: URL,
  origin: string,
): Promise<boolean> {
  if (!url.pathname.startsWith('/api/')) return false
  const traceId = uuidv7()
  const fail = (e: HttpError) =>
    send(res, e.status, {
      error: {
        code: e.code,
        message: e.message,
        ...(e.currentVersion !== undefined ? { currentVersion: e.currentVersion } : {}),
        traceId,
      },
    })

  let matched: Route | undefined
  let params: Record<string, string> = {}
  for (const r of routes) {
    if (r.method !== req.method) continue
    const m = r.re.exec(url.pathname)
    if (!m) continue
    matched = r
    params = Object.fromEntries(r.names.map((n, i) => [n, decodeURIComponent(m[i + 1]!)]))
    break
  }
  if (!matched) {
    fail(new HttpError(404, 'NOT_FOUND', `${req.method} ${url.pathname}는 정의에 없는 경로입니다.`))
    return true
  }
  apiStats.requests++

  const authz = String(req.headers.authorization ?? '')
  const payload = authz.startsWith('Bearer ') ? decodeJwt(authz.slice(7)) : null
  if (!payload || typeof payload.exp !== 'number' || payload.exp * 1000 < Date.now()) {
    apiStats.unauthorized++
    fail(new HttpError(401, 'UNAUTHORIZED', '인증이 필요합니다.'))
    return true
  }
  const user = String(payload.preferred_username ?? '')
  if (user !== 'seon' && user !== 'kkogu') {
    fail(new HttpError(403, 'FORBIDDEN', '허용되지 않은 계정입니다.'))
    return true
  }

  const raw = await readBody(req)
  const ctype = String(req.headers['content-type'] ?? '')
  let body: any
  if (ctype.includes('application/json') && raw.length > 0) {
    try {
      body = JSON.parse(raw.toString('utf8'))
    } catch {
      fail(bad('JSON 본문을 읽을 수 없습니다.'))
      return true
    }
  }

  const reqValidator = matched.reqSchema
    ? spec.custom(`req:${matched.opId}`, matched.reqSchema)
    : spec.request(matched.opId)
  if (reqValidator && !reqValidator(body)) {
    const msg = `요청이 정의와 다릅니다: ${spec.describeErrors(reqValidator)}`
    apiStats.validationFailures.push(`REQ ${matched.opId} ${msg}`)
    fail(bad(msg))
    return true
  }

  let result: Result
  try {
    result = await matched.handler({
      appOrigin: String(req.headers.origin ?? ''),
      params,
      query: url.searchParams,
      body,
      raw,
      user,
      origin,
    })
  } catch (e) {
    if (e instanceof HttpError) {
      fail(e)
      return true
    }
    throw e
  }

  const validator = matched.resSchema
    ? spec.schema(matched.resSchema)
    : spec.response(matched.opId, result.status)
  if (result.body !== undefined && validator && !validator(result.body)) {
    const msg = `응답이 정의와 다릅니다(${matched.opId} ${result.status}): ${spec.describeErrors(validator)}`
    apiStats.validationFailures.push(`RES ${msg}`)
    send(res, 500, { error: { code: 'INTERNAL', message: msg, traceId } })
    return true
  }
  send(res, result.status, result.body)
  return true
}
