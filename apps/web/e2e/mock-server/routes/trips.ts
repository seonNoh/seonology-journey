import { applyPatch, bad, notFound, page, route, trip } from '../http'
import { recordChange } from '../changes'
import { syncTripBudget, touchTripBudgets } from '../ledger'
import { makeDays, restoreTrip, store, trashTrip, type Rec, type TrashedTrip } from '../store'
import { haversineM, nowIso, uuidv7 } from '../util'

/** 휴지통 보관 기간. 지나면 되돌릴 수 없다 */
const TRASH_DAYS = 30

const detail = (t: Rec) => ({
  trip: t,
  days: [...store.days.values()]
    .filter((d) => d.trip_id === t.id)
    .sort((a, b) => a.day_number - b.day_number),
})

/** 여행을 옮기거나 되돌리면 서버는 하위 자료의 버전도 올려 다른 기기에 알린다. 거래는 바뀌지 않고 예산만 함께 움직인다 */
function recordTree(t: TrashedTrip): void {
  recordChange('trip', t.trip.id)
  for (const id of t.days.keys()) recordChange('trip_day', id)
  for (const id of t.cards.keys()) recordChange('plan_card', id)
  for (const id of t.checklists.keys()) recordChange('checklist', id)
  for (const id of t.media.keys()) recordChange('media', id)
  touchTripBudgets(t.trip.id)
}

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
  recordChange('trip', created.id)
  for (const d of days) {
    store.days.set(d.id, d)
    recordChange('trip_day', d.id)
  }
  syncTripBudget(created)
  return { status: 201, body: { trip: created, days } }
})

route('GET', '/api/v1/trips/{tripId}', 'getTrip', (c) => {
  const t = trip(c.params.tripId!)
  return { status: 200, body: detail(t) }
})

route('PATCH', '/api/v1/trips/{tripId}', 'patchTrip', (c) => {
  const t = trip(c.params.tripId!)
  applyPatch(t, c.body, c.user, '여정')
  recordChange('trip', t.id)
  syncTripBudget(t)
  return { status: 200, body: t }
})

/** 휴지통으로 옮긴다. 하위 자료도 함께 숨겨지고 `restore`로 되돌린다 */
route('DELETE', '/api/v1/trips/{tripId}', 'deleteTrip', (c) => {
  const t = trip(c.params.tripId!)
  trashTrip(t.id)
  recordTree(store.trash.get(t.id)!)
  return { status: 204 }
})

route('POST', '/api/v1/trips/{tripId}/restore', 'restoreTrip', (c) => {
  const trashed = store.trash.get(c.params.tripId!)
  if (!trashed || Date.now() - trashed.deletedAt > TRASH_DAYS * 86_400_000)
    throw notFound('휴지통의 여정')
  restoreTrip(c.params.tripId!)
  trashed.trip.updated_by = c.user
  recordTree(trashed)
  return { status: 200, body: detail(trashed.trip) }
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
  recordChange('trip_day', d.id)
  return { status: 200, body: d }
})

// ───────── 현장 컨텍스트 ─────────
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
