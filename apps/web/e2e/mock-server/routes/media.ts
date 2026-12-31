import { createHash } from 'node:crypto'
import { bad, conflict, notFound, page, route, trip } from '../http'
import { recordChange } from '../changes'
import { imageSize, pngSize } from '../image'
import { dateInTz, dayIdFor, putPhoto, store, withOrigin, type Rec } from '../store'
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
  recordChange('media', b.media_id)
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
  recordChange('media', m.id)
  if (m.trip_id) mediaUpdated(m.trip_id, m.id)
  return { status: 200, body: withOrigin(m, c.origin) }
})

route('DELETE', '/api/v1/media/{mediaId}', 'deleteMedia', (c) => {
  if (!store.media.delete(c.params.mediaId!)) throw notFound('미디어')
  recordChange('media', c.params.mediaId!)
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
