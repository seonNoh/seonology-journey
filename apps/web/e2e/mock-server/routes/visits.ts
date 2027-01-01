import { bad, page, route } from '../http'
import {
  changedRow,
  checkRow,
  checkTimes,
  createdRow,
  deleteVisit,
  findRow,
  localDay,
  recordVisit,
  referPlace,
  removedRow,
  usePlace,
  visitOut,
} from '../places'
import { dayIdFor, store, subOf, type Rec } from '../store'

const strict = { strict: true }
/** 설계서가 정한 한 번에 보내는 방문 수 */
const BATCH_MAX = 500

route(
  'GET',
  '/api/v1/visits',
  'listVisits',
  (c) => {
    const get = (k: string) => c.query.get(k)
    const rows = [...store.visits.values()]
      .filter(
        (v) =>
          (!get('state') || v.state === get('state')) &&
          (!get('place') || v.place_id === get('place')) &&
          (!get('trip') || v.trip_id === get('trip')) &&
          (!get('from') || v.visited_on >= get('from')!) &&
          (!get('to') || v.visited_on <= get('to')!),
      )
      .sort((a, b) => b.arrived_at.localeCompare(a.arrived_at) || b.id.localeCompare(a.id))
      .map((v) => visitOut(v, c.user))
    return page(rows, c.query)
  },
  strict,
)

route(
  'POST',
  '/api/v1/visits',
  'createVisit',
  (c) => {
    const r = recordVisit(c.body, c.user)
    if (!r.visit) throw bad('기록 제외 구역 안의 방문입니다.')
    return { status: 201, body: visitOut(r.visit, c.user) }
  },
  strict,
)

route(
  'POST',
  '/api/v1/visits:batch',
  'importVisits',
  (c) => {
    const visits: Rec[] = c.body.visits
    if (visits.length > BATCH_MAX) throw bad(`한 번에 ${BATCH_MAX}건까지 보낼 수 있습니다.`)
    const n = { created: 0, merged: 0, duplicate: 0, private: 0 }
    for (const v of visits) n[recordVisit(v, c.user).outcome] += 1
    return {
      status: 200,
      body: {
        created: n.created,
        duplicates: n.duplicate + n.merged,
        skipped_private: n.private,
      },
    }
  },
  strict,
)

route(
  'PATCH',
  '/api/v1/visits/{id}',
  'patchVisit',
  (c) => {
    const v = findRow('visit', c.params.id!, c.user)
    const { version, ...patch } = c.body
    checkRow('visit', v, version)
    const next = { ...v, ...patch }
    checkTimes(next.arrived_at, next.left_at)
    if (patch.trip_id && !store.trips.has(patch.trip_id)) throw bad('여정을 찾을 수 없습니다.')
    const p = patch.place_id ? referPlace(patch.place_id) : null
    changedRow('visit', v, c.user, () => {
      Object.assign(v, patch)
      if (p) Object.assign(v, { place_name: p.name.original, area_code: p.area_code })
      v.visited_on = localDay(v.arrived_at, v.timezone)
      if ('trip_id' in patch || 'arrived_at' in patch)
        v.day_id = v.trip_id ? dayIdFor(v.trip_id, v.visited_on) : null
    })
    if (p) usePlace(p, c.user)
    return { status: 200, body: visitOut(v, c.user) }
  },
  strict,
)

route(
  'DELETE',
  '/api/v1/visits/{id}',
  'deleteVisit',
  (c) => {
    deleteVisit(findRow('visit', c.params.id!, c.user), c.user)
    return { status: 204 }
  },
  strict,
)

const inRange = (n: number | null | undefined, min: number, max: number, what: string) => {
  if (n != null && (!Number.isInteger(n) || n < min || n > max))
    throw bad(`${what}은(는) ${min}~${max}입니다.`)
}

/** 내 평가를 통째로 바꾼다. 평가에는 버전이 없고 방문의 버전이 올라간다 */
route(
  'PUT',
  '/api/v1/visits/{id}/rating',
  'rateVisit',
  (c) => {
    const v = findRow('visit', c.params.id!, c.user)
    const { stars = null, again = null, comment = null } = c.body
    inRange(stars, 1, 5, '별점')
    inRange(again, -1, 1, '다시 갈 뜻')
    const user_sub = subOf(c.user)
    changedRow('visit', v, c.user, () => {
      v.ratings = [
        ...v.ratings.filter((r: Rec) => r.user_sub !== user_sub),
        { user_sub, stars, again, comment },
      ]
    })
    return { status: 200, body: visitOut(v, c.user) }
  },
  strict,
)

const checkMedia = (id: string | null | undefined) => {
  if (id && !store.media.has(id)) throw bad('사진을 찾을 수 없습니다.')
}

route(
  'POST',
  '/api/v1/visits/{id}/dishes',
  'addVisitDish',
  (c) => {
    const v = findRow('visit', c.params.id!, c.user)
    const b = c.body
    if (!b.name.trim()) throw bad('메뉴 이름을 입력하십시오.')
    checkMedia(b.media_id)
    const row = {
      id: b.id,
      visit_id: v.id,
      name: b.name.trim(),
      name_ko: b.name_ko ?? null,
      price: b.price ?? null,
      liked_by: [],
      disliked_by: [],
      comment: null,
      media_id: b.media_id ?? null,
      receipt_item_id: b.receipt_item_id ?? null,
      version: 1,
    }
    return { status: 201, body: createdRow('visit_dish', row, c.user) }
  },
  strict,
)

route(
  'PATCH',
  '/api/v1/dishes/{id}',
  'patchVisitDish',
  (c) => {
    const d = findRow('visit_dish', c.params.id!, c.user)
    const { version, verdict, ...patch } = c.body
    checkRow('visit_dish', d, version)
    inRange(verdict, -1, 1, '메뉴 평가')
    checkMedia(patch.media_id)
    const me = subOf(c.user)
    changedRow('visit_dish', d, c.user, () => {
      Object.assign(d, patch)
      if (verdict === undefined) return
      const others = (subs: string[]) => subs.filter((s) => s !== me)
      d.liked_by = [...others(d.liked_by), ...(verdict === 1 ? [me] : [])]
      d.disliked_by = [...others(d.disliked_by), ...(verdict === -1 ? [me] : [])]
    })
    return { status: 200, body: d }
  },
  strict,
)

route(
  'DELETE',
  '/api/v1/dishes/{id}',
  'deleteVisitDish',
  (c) => {
    removedRow('visit_dish', findRow('visit_dish', c.params.id!, c.user).id, c.user)
    return { status: 204 }
  },
  strict,
)
