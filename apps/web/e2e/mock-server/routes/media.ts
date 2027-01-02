import { createHash } from 'node:crypto'
import { bad, conflict, notFound, page, route, trip } from '../http'
import { recordChange } from '../changes'
import { imageSize, pngSize } from '../image'
import {
  anyMedia,
  burstOf,
  byRecent,
  dateOf,
  detailOut,
  needsPlayback,
  restoreMedia,
  touchMedia,
  trashMedia,
} from '../media'
import {
  dateInTz,
  dayIdFor,
  putPhoto,
  refreshVariants,
  store,
  withOrigin,
  type MediaRecord,
  type Rec,
} from '../store'
import { nowIso, uuidv7 } from '../util'
import { completeAi, mediaUpdated } from '../ws'

const mediaOut = (rec: { item: Rec }, origin: string) => withOrigin(rec.item, origin)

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
  refreshVariants(rec)
  recordChange('media', b.media_id)
  setTimeout(() => completeAi(t.id, b.media_id), 1500)
  return { status: 200, body: withOrigin(item, c.origin) }
})

const strict = { strict: true }

/** `GET /media`와 `GET /media/dates`가 함께 쓰는 조건. `q`는 목록에만 있다 */
function matching(q: URLSearchParams): MediaRecord[] {
  const deleted = q.get('deleted') === 'true'
  const album = q.get('albumId')
  const from = q.get('from')
  const to = q.get('to')
  const place = q.get('place')
  const tag = q.get('aiTag')
  const same = [
    ['tripId', 'trip_id'],
    ['dayId', 'day_id'],
    ['cardId', 'card_id'],
    ['visitId', 'visit_id'],
    ['mediaType', 'media_type'],
    ['scene', 'ai_scene'],
  ].filter(([key]) => q.get(key!)) as [string, string][]
  const rows = deleted ? store.mediaTrash : store.media
  const pool = album
    ? ((store.albums.get(album)?._media_ids ?? []) as string[]).flatMap((id) => rows.get(id) ?? [])
    : [...rows.values()]
  const list = pool.filter((rec) => {
    const m = rec.item
    return (
      same.every(([key, field]) => m[field] === q.get(key)) &&
      // 휴지통에 있는 여행의 사진은 보이지 않는다
      (!deleted || !m.trip_id || store.trips.has(m.trip_id)) &&
      (!from || dateOf(m) >= from) &&
      (!to || dateOf(m) <= to) &&
      (!place || (m.place_label ?? '').includes(place)) &&
      (!tag || m.ai_tags.includes(tag)) &&
      (q.get('collapseBursts') !== 'true' || !m.burst_group_id || m.is_group_primary) &&
      (q.get('favorite') !== 'true' || m.is_favorite) &&
      (q.get('needs_playback') !== 'true' || needsPlayback(rec))
    )
  })
  return album ? list : list.sort((a, b) => byRecent(a.item, b.item))
}

/**
 * 문장 검색. 서버의 글자 검색처럼 단어가 많이 맞은 순서이고 같으면 원래 순서이다.
 * 동영상은 가장 잘 맞은 장면의 시각을 `match_ms`로 돌려준다.
 */
function search(list: MediaRecord[], text: string): Rec[] {
  const words = text.toLowerCase().split(/\s+/).filter(Boolean)
  const hits = (...parts: string[]) => {
    const all = parts.join(' ').toLowerCase()
    return words.filter((w) => all.includes(w)).length
  }
  return list
    .map(({ item: m, scenes }) => {
      const scored = (scenes ?? []).map(({ ms, text: words }) => ({ ms, score: hits(words) }))
      const best = scored.reduce<(typeof scored)[number] | null>(
        (a, b) => (a && a.score >= b.score ? a : b),
        null,
      )
      const score = Math.max(
        hits(m.ai_caption ?? '', m.place_label ?? '', ...m.ai_tags),
        best?.score ?? 0,
      )
      return { score, item: best ? { ...m, match_ms: best.ms } : m }
    })
    .filter((x) => x.score > 0)
    .sort((a, b) => b.score - a.score)
    .map((x) => x.item)
}

route(
  'GET',
  '/api/v1/media',
  'listMedia',
  (c) => {
    const text = (c.query.get('q') ?? '').trim()
    const found = matching(c.query)
    const out = page(text ? search(found, text) : found.map((m) => m.item), c.query)
    ;(out.body as Rec).items = (out.body as Rec).items.map((m: Rec) => withOrigin(m, c.origin))
    return out
  },
  strict,
)

// `/media/{mediaId}`보다 먼저 등록해야 한다
route(
  'GET',
  '/api/v1/media/dates',
  'listMediaDates',
  (c) => {
    const counts = new Map<string, number>()
    for (const { item } of matching(c.query)) {
      const date = dateOf(item)
      counts.set(date, (counts.get(date) ?? 0) + 1)
    }
    const items = [...counts]
      .map(([date, count]) => ({ date, count }))
      .sort((a, b) => b.date.localeCompare(a.date))
    return { status: 200, body: { items, nextCursor: null } }
  },
  strict,
)

/** 화면 범위의 사진을 64픽셀 칸으로 묶는다. 칸의 크기는 서버의 `ST_SnapToGrid`와 같다 */
route(
  'GET',
  '/api/v1/media/map',
  'listMediaClusters',
  (c) => {
    const q = c.query
    const box = q.get('bbox')!.split(',').map(Number)
    const [west, south, east, north] = box as [number, number, number, number]
    const inWorld = west >= -180 && east <= 180 && south >= -90 && north <= 90
    if (box.length !== 4 || !(west < east && south < north && inWorld))
      throw bad('bbox는 west,south,east,north입니다.')
    const zoom = Number(q.get('zoom'))
    if (zoom < 0 || zoom > 22) throw bad('zoom은 0~22입니다.')
    const size = 360 / 2 ** zoom / 4
    const cells = new Map<string, Rec[]>()
    for (const { item: m } of store.media.values()) {
      if (!m.geom || m.media_type === 'voucher') continue
      const { lat, lng } = m.geom
      if (lng < west || lng > east || lat < south || lat > north) continue
      if (q.get('trip') && m.trip_id !== q.get('trip')) continue
      if (q.get('from') && dateOf(m) < q.get('from')!) continue
      if (q.get('to') && dateOf(m) > q.get('to')!) continue
      const key = `${Math.round(lng / size)}:${Math.round(lat / size)}`
      cells.set(key, [...(cells.get(key) ?? []), m])
    }
    const mean = (rows: Rec[], k: 'lat' | 'lng') =>
      rows.reduce((a, m) => a + m.geom[k], 0) / rows.length
    const items = [...cells.values()].map((rows) => {
      const [top] = rows.sort(
        (a, b) =>
          Number(b.is_favorite) - Number(a.is_favorite) || (b.ai_score ?? -1) - (a.ai_score ?? -1),
      )
      const thumb = withOrigin(top!, c.origin).thumb_sm_url
      return {
        geom: { lat: mean(rows, 'lat'), lng: mean(rows, 'lng') },
        count: rows.length,
        media_id: top!.id,
        ...(thumb ? { thumb_url: thumb } : {}),
      }
    })
    return { status: 200, body: { items, nextCursor: null } }
  },
  strict,
)

const LARGE_VIDEO = 500_000_000

/** 사진마다 처음 해당하는 묶음 하나에만 넣는다. 순서는 연속, 형식만 다름, 흔들림, 큰 동영상이다 */
function cleanupGroups(tripId: string | null): { kind: string; rows: Rec[]; keep: Rec[] }[] {
  const groups = new Map<string, MediaRecord[]>()
  for (const rec of store.media.values()) {
    const m = rec.item
    if (m.media_type === 'voucher' || (tripId && m.trip_id !== tripId)) continue
    const key = m.burst_group_id
      ? `burst:${m.burst_group_id}`
      : rec.duplicateKey
        ? `duplicate:${rec.duplicateKey}`
        : rec.blurry
          ? `blurry:${m.trip_id ?? ''}`
          : m.media_type === 'video' && m.byte_size >= LARGE_VIDEO
            ? `large_video:${m.trip_id ?? ''}`
            : null
    if (key) groups.set(key, [...(groups.get(key) ?? []), rec])
  }
  const order = ['burst', 'duplicate', 'blurry', 'large_video']
  return [...groups]
    .map(([key, recs]) => {
      const kind = key.split(':')[0]!
      const rows = recs.map((r) => r.item).sort(byRecent)
      const paired = kind === 'burst' || kind === 'duplicate'
      const best =
        kind === 'burst'
          ? rows.find((m) => m.is_group_primary)
          : [...rows].sort((a, b) => b.byte_size - a.byte_size)[0]
      const keep = rows.filter(
        (m) => m.is_favorite || m.primary_locked || (paired && m === (best ?? rows[0])),
      )
      return { kind, rows, keep }
    })
    .filter((g) => g.keep.length < g.rows.length)
    .sort(
      (a, b) => order.indexOf(a.kind) - order.indexOf(b.kind) || byRecent(a.rows[0]!, b.rows[0]!),
    )
}

route(
  'GET',
  '/api/v1/media/cleanup',
  'listCleanupGroups',
  (c) =>
    page(
      cleanupGroups(c.query.get('trip')).map(({ kind, rows, keep }) => ({
        kind,
        media_ids: rows.map((m) => m.id),
        keep_ids: keep.map((m) => m.id),
        byte_size: rows.filter((m) => !keep.includes(m)).reduce((a, m) => a + m.byte_size, 0),
        items: rows.map((m) => withOrigin(m, c.origin)),
      })),
      c.query,
    ),
  strict,
)

/** 휴지통의 사진도 돌려준다 */
route(
  'GET',
  '/api/v1/media/{mediaId}',
  'getMedia',
  (c) => {
    const rec = anyMedia(c.params.mediaId!)
    if (!rec) throw notFound('사진')
    return { status: 200, body: detailOut(rec, c.user) }
  },
  strict,
)

const BATCH_MAX = 500

/** 한 장을 처리한다. 옮길 여행에 같은 파일이 있으면 `duplicate`이다 */
function applyBatch(rec: MediaRecord, b: Rec): 'duplicate' | null {
  const m = rec.item
  switch (b.action) {
    case 'trash':
      trashMedia(rec)
      return null
    case 'restore':
      restoreMedia(rec)
      return null
    case 'favorite':
    case 'unfavorite':
      m.is_favorite = b.action === 'favorite'
      break
    case 'set_trip': {
      const tripId = b.trip_id ?? null
      const twin = [...store.media.values(), ...store.mediaTrash.values()].some(
        ({ item: x }) =>
          x.id !== m.id && (x.trip_id ?? null) === tripId && x.sha256_hex === m.sha256_hex,
      )
      if (tripId && twin) return 'duplicate'
      setVisit(m, null)
      m.trip_id = tripId
      m.card_id = null
      m.day_id = tripId ? dayIdFor(tripId, dateOf(m)) : null
      break
    }
    case 'set_visit':
      setVisit(m, b.visit_id ?? null)
      break
    case 'set_primary':
      for (const other of burstOf(m))
        if (other !== rec && (other.item.is_group_primary || other.item.primary_locked)) {
          other.item.is_group_primary = false
          other.item.primary_locked = false
          touchMedia(other)
        }
      m.is_group_primary = true
      m.primary_locked = true
  }
  touchMedia(rec)
  return null
}

/** 방문의 사진 목록과 사진의 `visit_id`를 함께 바꾼다 */
function setVisit(m: Rec, visitId: string | null): void {
  for (const v of store.visits.values()) {
    const has = v._media_ids.includes(m.id)
    if (has === (v.id === visitId)) continue
    v._media_ids = has ? v._media_ids.filter((id: string) => id !== m.id) : [...v._media_ids, m.id]
  }
  m.visit_id = visitId
}

route(
  'POST',
  '/api/v1/media:batch',
  'batchMedia',
  (c) => {
    const b = c.body
    if (b.items.length < 1 || b.items.length > BATCH_MAX)
      throw bad(`사진은 한 번에 1~${BATCH_MAX}장입니다.`)
    if (b.action === 'set_trip' && b.trip_id && !store.trips.has(b.trip_id))
      throw bad('여행이 없습니다.')
    if (b.action === 'set_visit' && b.visit_id && !store.visits.has(b.visit_id))
      throw bad('방문이 없습니다.')
    const out = { succeeded: [] as string[], conflicts: [] as Rec[], missing: [] as string[] }
    const rows = b.action === 'restore' ? store.mediaTrash : store.media
    for (const { id, version } of b.items) {
      const rec = rows.get(id)
      if (!rec) {
        out.missing.push(id)
        continue
      }
      const reason = version === rec.item.version ? applyBatch(rec, b) : 'version'
      if (reason) out.conflicts.push({ id, version: rec.item.version, conflict_reason: reason })
      else out.succeeded.push(id)
    }
    return { status: 200, body: out }
  },
  strict,
)

route('PATCH', '/api/v1/media/{mediaId}', 'patchMedia', (c) => {
  const rec = store.media.get(c.params.mediaId!)
  if (!rec) throw notFound('미디어')
  const m = rec.item
  if (c.body.version !== m.version) throw conflict('미디어', m.version)
  for (const [k, v] of Object.entries(c.body)) if (k !== 'version') m[k] = v
  m.version += 1
  recordChange('media', m.id)
  if (m.trip_id) mediaUpdated(m.trip_id, m.id)
  return { status: 200, body: withOrigin(m, c.origin) }
})

route('DELETE', '/api/v1/media/{mediaId}', 'deleteMedia', (c) => {
  const rec = store.media.get(c.params.mediaId!)
  if (!rec) throw notFound('미디어')
  trashMedia(rec)
  return { status: 204 }
})

route('GET', '/api/v1/trips/{tripId}/media/highlights', 'listTripHighlights', (c) => {
  trip(c.params.tripId!)
  const items = (store.highlights.get(c.params.tripId!) ?? [])
    .map((id) => store.media.get(id))
    .filter((m): m is NonNullable<typeof m> => !!m)
    .map((m) => withOrigin(m.item, c.origin))
  return { status: 200, body: items }
})

route('POST', '/api/v1/trips/{tripId}/vouchers:parse', 'parseTravelVoucher', async (c) => {
  const t = trip(c.params.tripId!)
  if (c.raw.length === 0) throw bad('파일이 비어 있습니다.')
  const mediaId = uuidv7()
  putPhoto(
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
  recordChange('media', mediaId)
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
    },
  }
})
