import { recordChange } from './changes'
import { bad, conflict, notFound } from './http'
import { canSee, isSpending, strip, SUBS, transactionOut } from './ledger'
import { AREA_TOTALS, AREAS, candidate, GOOGLE_ONLY, UNASSIGNED_AREAS } from './places-seed'
import { addDays, dateInTz, store, withOrigin, type Rec } from './store'
import { haversineM, nowIso, subOf } from './util'

/** 장소와 방문의 조회, 저장, 변경 기록. 지출은 `ledger.ts`의 `list`를 거치므로 상대의 개인 거래가 더해지지 않는다 */

export type PlaceKind =
  | 'place'
  | 'place_profile'
  | 'visit'
  | 'visit_dish'
  | 'wish_place'
  | 'private_zone'

const TABLES: Record<PlaceKind, { rows: () => Map<string, Rec>; label: string }> = {
  place: { rows: () => store.places, label: '장소' },
  place_profile: { rows: () => store.placeProfiles, label: '장소 메모' },
  visit: { rows: () => store.visits, label: '방문' },
  visit_dish: { rows: () => store.dishes, label: '메뉴' },
  wish_place: { rows: () => store.wishes, label: '찜' },
  private_zone: { rows: () => store.zones, label: '기록 제외 구역' },
}

/** 처음 받을 때 보내는 순서. 가리키는 자료가 먼저 온다 */
export const PLACE_KINDS = Object.keys(TABLES) as PlaceKind[]
export const placeRows = (kind: PlaceKind): Map<string, Rec> => TABLES[kind].rows()
export const isPlaceKind = (kind: string): kind is PlaceKind => kind in TABLES

type Point = { lat: number; lng: number }
const TOKYO = 'Asia/Tokyo'
export const today = (): string => dateInTz(new Date(), TOKYO)
const daysSince = (date: string) =>
  Math.round((Date.parse(today()) - Date.parse(date)) / 86_400_000)
const mean = (values: number[]): number | null =>
  values.length ? Math.round((values.reduce((a, b) => a + b, 0) / values.length) * 10) / 10 : null

// ───────── 조회 ─────────

/** 구역은 만든 사람에게만 있다. 상대에게는 없는 자료와 같은 404이다 */
function visible(kind: PlaceKind, row: Rec | undefined, user: string): row is Rec {
  return !!row && (kind !== 'private_zone' || row._owner_sub === subOf(user))
}

export function findRow(kind: PlaceKind, id: string, user: string): Rec {
  const row = TABLES[kind].rows().get(id)
  if (!visible(kind, row, user)) throw notFound(TABLES[kind].label)
  return row
}

/** 본문에 들어온 장소 번호가 없으면 400이다 */
export function referPlace(id: string): Rec {
  const p = store.places.get(id)
  if (!p) throw bad('장소를 찾을 수 없습니다.')
  return p
}

export const visitsOf = (placeId: string): Rec[] =>
  [...store.visits.values()]
    .filter((v) => v.place_id === placeId && v.state === 'confirmed')
    .sort((a, b) => b.arrived_at.localeCompare(a.arrived_at))

export const wishOf = (placeId: string): Rec | undefined =>
  [...store.wishes.values()].find((w) => w.place_id === placeId && !w.archived_at)

export const dishesOf = (visitId: string): Rec[] =>
  [...store.dishes.values()].filter((d) => d.visit_id === visitId)

/** 방문마다 호출하므로 볼 수 있는지보다 `match`를 먼저 확인한다 */
const spendingOn = (user: string, match: (t: Rec) => boolean): Rec[] =>
  [...store.transactions.values()].filter(
    (t) =>
      match(t) &&
      isSpending(t) &&
      t.status !== 'voided' &&
      !t.deleted_at &&
      canSee('transaction', t, user),
  )
const total = (rows: Rec[]): number =>
  rows.reduce((a, t) => a + (t.type === 'refund' ? -1 : 1) * t.base_minor_jpy, 0)

/** 볼 수 있는 거래가 없으면 null이다 */
function spentOn(visitId: string, user: string): number | null {
  const rows = spendingOn(user, (t) => t.visit_id === visitId)
  return rows.length ? total(rows) : null
}

/** 사람별 별점 평균과 가장 최근의 다시 갈 뜻 */
export function starsOf(placeId: string): Rec[] {
  const ratings = visitsOf(placeId).flatMap((v) => v.ratings as Rec[])
  return SUBS.map((user_sub) => {
    const mine = ratings.filter((r) => r.user_sub === user_sub)
    return {
      user_sub,
      average: mean(mine.map((r) => r.stars).filter((s) => s != null)),
      again: mine.find((r) => r.again != null)?.again ?? null,
    }
  })
}

function perPerson(placeId: string, user: string): number | null {
  const shares = visitsOf(placeId).flatMap((v) => {
    const spent = spentOn(v.id, user)
    return spent === null ? [] : [spent / Math.max(1, v.visitors.length)]
  })
  return shares.length ? Math.round(shares.reduce((a, b) => a + b, 0) / shares.length) : null
}

/** 출처 문구. 서버처럼 원어로 보낸다 */
const ATTRIBUTION: Record<string, string> = {
  overture: '© Overture Maps Foundation',
  osm: '© OpenStreetMap contributors',
  tourapi: '한국관광공사',
  road_station: '国土交通省',
}

export function mediaOut(ids: string[]): Rec[] {
  return ids.flatMap((id) => {
    const m = store.media.get(id)
    return m ? [withOrigin(m.item, store.origin)] : []
  })
}

export function placeOut(p: Rec, user: string, near?: Point): Rec {
  const memo = store.placeProfiles.get(p.id)
  const visits = visitsOf(p.id)
  const stars = starsOf(p.id)
  const cover = memo?.cover_media_id ? mediaOut([memo.cover_media_id])[0] : undefined
  return {
    ...strip(p),
    alias: memo?.alias ?? null,
    memo: memo?.memo ?? null,
    tags: memo?.tags ?? [],
    cuisine: memo?.cuisine ?? null,
    hidden: memo?.hidden ?? false,
    cover_url: cover?.thumb_lg_url ?? null,
    visit_count: visits.length,
    last_visited_on: visits[0]?.visited_on ?? null,
    average_stars: mean(stars.map((s) => s.average).filter((s) => s !== null)),
    again_by: stars.filter((s) => s.again === 1).map((s) => s.user_sub),
    wished: !!wishOf(p.id),
    spend_per_person_jpy: perPerson(p.id, user),
    distance_m: near ? Math.round(haversineM(near, p.geom)) : null,
    attribution: ATTRIBUTION[p.source] ?? null,
    profile_version: memo?.version ?? null,
  }
}

export const visitOut = (v: Rec, user: string): Rec => ({
  ...strip(v),
  dishes: dishesOf(v.id),
  media_count: v._media_ids.length,
  spent_minor_jpy: spentOn(v.id, user),
})

function dishSummaries(visits: Rec[]): Rec[] {
  const byName = new Map<string, Rec>()
  // 최근 방문부터 읽으므로 처음 만난 금액과 한마디가 가장 최근 값이다
  for (const d of visits.flatMap((v) => dishesOf(v.id))) {
    const s = byName.get(d.name) ?? {
      name: d.name,
      name_ko: d.name_ko,
      times: 0,
      last_price: null,
      liked_by: [],
      disliked_by: [],
      comment: null,
      cover_url: null,
    }
    s.times += 1
    s.last_price ??= d.price
    s.comment ??= d.comment
    s.cover_url ??= d.media_id ? (mediaOut([d.media_id])[0]?.thumb_sm_url ?? null) : null
    for (const k of ['liked_by', 'disliked_by']) s[k] = [...new Set([...s[k], ...d[k]])]
    byName.set(d.name, s)
  }
  return [...byName.values()].sort((a, b) => b.times - a.times)
}

const mapsUrl = (id: string) =>
  `https://www.google.com/maps/search/?api=1&query=mock&query_place_id=${id}`

function googleDetail(p: Rec): Rec {
  return {
    rating: 4.2,
    user_rating_count: 318,
    opening_hours: ['월요일: 11:00~21:00', '화요일: 11:00~21:00', '일요일: 휴무'],
    open_now: true,
    website_uri: 'https://minato.invalid/',
    phone: p.phone,
    google_maps_uri: mapsUrl(p.google_place_id),
    photos: [1, 2].map((n) => ({
      url: `${store.origin}/files/seed-google-${n}-800x600.png`,
      width_px: 800,
      height_px: 600,
      authors: [{ name: `Mock Author ${n}`, uri: 'https://maps.google.com/maps/contrib/0' }],
    })),
  }
}

export function placeDetail(p: Rec, user: string): Rec {
  const visits = visitsOf(p.id)
  const ids = new Set(visits.map((v) => v.id))
  const transactions = spendingOn(user, (t) => t.place_id === p.id || ids.has(t.visit_id)).sort(
    (a, b) => b.occurred_at.localeCompare(a.occurred_at),
  )
  const spent = total(transactions)
  const wish = wishOf(p.id)
  const last = visits[0]?.visited_on ?? null
  return {
    place: placeOut(p, user),
    stats: {
      visit_count: visits.length,
      last_visited_on: last,
      days_since: last ? daysSince(last) : null,
      spent_minor_jpy: spent,
      average_minor_jpy: transactions.length ? Math.round(spent / transactions.length) : null,
      per_person_minor_jpy: perPerson(p.id, user),
      last_total: transactions[0]?.total ?? null,
      stars: starsOf(p.id),
    },
    visits: visits.map((v) => visitOut(v, user)),
    dishes: dishSummaries(visits),
    media: mediaOut(visits.flatMap((v) => v._media_ids)),
    transactions: transactions.map((t) => transactionOut(t, user)),
    wish: wish ?? null,
    ...(p._hotpepper
      ? {
          hotpepper: {
            budget: '2001～3000円',
            budget_average: '2500円',
            closed_days: '日曜日',
            opening_hours: '月～土: 11:00～21:00',
            url: 'https://www.hotpepper.jp/strJ000000000/',
            attribution: 'Powered by ホットペッパーグルメ Webサービス',
          },
        }
      : {}),
    // 하루 한도를 넘으면 구역이 응답에 없다
    ...(p.google_place_id && !discoverControl.google_exhausted ? { google: googleDetail(p) } : {}),
  }
}

// ───────── 저장과 변경 기록 ─────────

const track = (kind: PlaceKind, id: string, user: string) =>
  recordChange(kind, id, kind === 'private_zone' ? user : undefined)

export function createdRow(kind: PlaceKind, row: Rec, user: string): Rec {
  if (TABLES[kind].rows().has(row.id)) throw bad('이미 있는 ID입니다.')
  TABLES[kind].rows().set(row.id, row)
  track(kind, row.id, user)
  return row
}

export function changedRow(kind: PlaceKind, row: Rec, user: string, edit: () => void): Rec {
  edit()
  row.version += 1
  track(kind, kind === 'place_profile' ? row.place_id : row.id, user)
  return row
}

export function removedRow(kind: PlaceKind, id: string, user: string): void {
  TABLES[kind].rows().delete(id)
  track(kind, id, user)
}

export function checkRow(kind: PlaceKind, row: Rec, version: number): void {
  if (row.version !== version) throw conflict(TABLES[kind].label, row.version)
}

/** 찜하거나 다녀오면 자료의 장소를 저장한 장소로 바꾼다. 방문 수가 바뀐 것만으로는 `place` 변경이 나가지 않는다 */
export function usePlace(p: Rec, user: string): Rec {
  return p._in_use ? p : changedRow('place', p, user, () => (p._in_use = true))
}

export function deleteVisit(v: Rec, user: string): void {
  for (const d of dishesOf(v.id)) removedRow('visit_dish', d.id, user)
  removedRow('visit', v.id, user)
}

/** 방문, 찜, 거래를 다른 장소로 옮기고 원래 장소를 지운다 */
export function mergePlace(from: Rec, into: Rec, user: string): void {
  if (from.id === into.id) throw bad('같은 장소로 합칠 수 없습니다.')
  for (const v of store.visits.values())
    if (v.place_id === from.id)
      changedRow('visit', v, user, () =>
        Object.assign(v, {
          place_id: into.id,
          place_name: into.name.original,
          area_code: into.area_code,
        }),
      )
  for (const w of [...store.wishes.values()].filter((x) => x.place_id === from.id)) {
    if (!w.archived_at && wishOf(into.id)) removedRow('wish_place', w.id, user)
    else changedRow('wish_place', w, user, () => (w.place_id = into.id))
  }
  for (const t of store.transactions.values()) {
    if (t.place_id !== from.id) continue
    t.place_id = into.id
    t.version += 1
    const owner = t.visibility === 'private' ? t.created_by.replace(/^mock-sub-/, '') : undefined
    recordChange('transaction', t.id, owner)
  }
  if (store.placeProfiles.has(from.id)) removedRow('place_profile', from.id, user)
  removedRow('place', from.id, user)
  usePlace(into, user)
}

/** 동기화의 본문. 저장하지 않은 장소, 지운 자료, 상대의 구역은 undefined이다 */
export function placeSyncRow(kind: PlaceKind, id: string, user: string): Rec | undefined {
  const row = TABLES[kind].rows().get(id)
  if (!visible(kind, row, user)) return undefined
  if (kind === 'place') return row._in_use ? placeOut(row, user) : undefined
  // 개인 지출이 있다는 사실이 드러나지 않도록 금액은 항상 비운다
  if (kind === 'visit') return { ...visitOut(row, user), spent_minor_jpy: null }
  return strip(row)
}

// ───────── 지역과 구역 ─────────

/** 서버는 경계로 찾는다. 목 서버는 50km 안에서 중심이 가장 가까운 지역을 쓴다 */
export function areaAt(at: Point): string | null {
  const [best] = Object.entries(AREAS)
    .map(([code, a]) => ({ code, m: haversineM(at, a) }))
    .sort((a, b) => a.m - b.m)
  return best && best.m <= 50_000 ? best.code : null
}

export const areaName = (code: string): Rec => {
  const a = AREAS[code]!
  return { original: a.name, ko: a.ko, ja: a.country === 'JP' ? a.name : null }
}

export function inPrivateZone(at: Point | null | undefined, user: string): boolean {
  return (
    !!at &&
    [...store.zones.values()].some(
      (z) => z._owner_sub === subOf(user) && haversineM(at, z.geom) <= z.radius_m,
    )
  )
}

export function visitedAreas(country: string, user: string): Rec {
  const byArea = new Map<string, Rec[]>()
  for (const v of store.visits.values()) {
    const code = v.state === 'confirmed' ? v.area_code : null
    if (!code || UNASSIGNED_AREAS.includes(code) || AREAS[code]?.country !== country) continue
    byArea.set(code, [...(byArea.get(code) ?? []), v])
  }
  const areas = [...byArea]
    .map(([code, visits]) => {
      const days = visits.map((v) => v.visited_on).sort()
      return {
        code,
        name: areaName(code),
        prefecture: AREAS[code]!.prefecture,
        visit_count: visits.length,
        first_on: days[0],
        last_on: days.at(-1),
        spent_minor_jpy: visits.reduce((a, v) => a + (spentOn(v.id, user) ?? 0), 0),
      }
    })
    .sort((a, b) => b.visit_count - a.visit_count || a.code.localeCompare(b.code))
  return {
    country_code: country,
    visited: areas.length,
    total: AREA_TOTALS[country],
    areas,
    boundaries_url: 'https://journey.invalid/areas/',
  }
}

// ───────── 방문 만들기 ─────────

const MERGE_MS = 60 * 60_000
/** 방문의 장소를 찾는 거리 */
const MATCH_M = 150

export interface Recorded {
  outcome: 'created' | 'merged' | 'duplicate' | 'private'
  visit?: Rec
}

export function localDay(at: string, timezone: string): string {
  try {
    return dateInTz(new Date(at), timezone)
  } catch {
    throw bad('timezone이 올바르지 않습니다.')
  }
}

export function checkTimes(arrived: string, left?: string | null): void {
  if (left && Date.parse(left) < Date.parse(arrived))
    throw bad('떠난 시각이 도착한 시각보다 빠릅니다.')
}

function nearCandidates(at: Point): Rec[] {
  return [...store.places.values()]
    .map((p) => ({ p, m: haversineM(at, p.geom) }))
    .filter((x) => x.m <= MATCH_M)
    .sort((a, b) => a.m - b.m)
    .slice(0, 3)
    .map((x) => candidate(x.p, Math.round(Math.exp(-x.m / 60) * 100) / 100))
}

/** 새 방문은 모두 여기서 저장한다. 구역, 중복 키, 60분 안의 같은 장소 순서로 확인한다 */
export function recordVisit(b: Rec, user: string): Recorded {
  const visited_on = localDay(b.arrived_at, b.timezone)
  checkTimes(b.arrived_at, b.left_at)
  if (b.trip_id && !store.trips.has(b.trip_id)) throw bad('여정을 찾을 수 없습니다.')
  if (b.card_id && !store.cards.has(b.card_id)) throw bad('카드를 찾을 수 없습니다.')
  const p = b.place_id
    ? referPlace(b.place_id)
    : b.google_place_id
      ? [...store.places.values()].find((x) => x.google_place_id === b.google_place_id)
      : undefined
  const geom = b.geom ?? p?.geom ?? null
  // 직접 입력한 방문은 구역 안이어도 저장한다
  if (b.source !== 'manual' && inPrivateZone(geom, user)) return { outcome: 'private' }

  const all = [...store.visits.values()]
  const same = b.dedup_key && all.find((v) => v._dedup_key === b.dedup_key)
  if (same) return { outcome: 'duplicate', visit: same }

  const visitors: string[] = b.visitors?.length ? b.visitors : [subOf(user)]
  const near =
    p &&
    all.find(
      (v) =>
        v.place_id === p.id &&
        v.state !== 'rejected' &&
        Math.abs(Date.parse(v.arrived_at) - Date.parse(b.arrived_at)) <= MERGE_MS,
    )
  if (near) {
    changedRow('visit', near, user, () => {
      near.visitors = [...new Set([...near.visitors, ...visitors])]
      near._dedup_key ??= b.dedup_key ?? null
      if (b.state === 'confirmed' || b.source === 'manual') near.state = 'confirmed'
    })
    return { outcome: 'merged', visit: near }
  }

  const confidence = b.source === 'manual' ? 1 : (b.confidence ?? 0.7)
  const card = b.card_id ? store.cards.get(b.card_id) : undefined
  const trip_id = b.trip_id ?? card?.trip_id ?? null
  const visit = createdRow(
    'visit',
    {
      id: b.id,
      place_id: p?.id ?? null,
      place_name: b.place_name ?? p?.name.original ?? '',
      trip_id,
      day_id:
        [...store.days.values()].find((d) => d.trip_id === trip_id && d.travel_date === visited_on)
          ?.id ?? null,
      card_id: b.card_id ?? null,
      state: b.state ?? (confidence >= 0.9 ? 'confirmed' : 'suggested'),
      source: b.source,
      arrived_at: new Date(b.arrived_at).toISOString(),
      left_at: b.left_at ? new Date(b.left_at).toISOString() : null,
      timezone: b.timezone,
      visited_on,
      area_code: p?.area_code ?? (geom ? areaAt(geom) : null),
      geom,
      confidence,
      visitors,
      candidates: p || !geom ? [] : nearCandidates(geom),
      note: b.note ?? null,
      ratings: [],
      version: 1,
      _created_by: subOf(user),
      _created_at: nowIso(),
      _media_ids: [],
      _dedup_key: b.dedup_key ?? null,
    },
    user,
  )
  if (p) usePlace(p, user)
  return { outcome: 'created', visit }
}

// ───────── 추천 ─────────

/** 시험 제어(`/__mock/discover`). 목 서버를 초기화하면 처음 값으로 돌아간다 */
export interface DiscoverControl {
  /** Google의 하루 한도를 넘긴 상태. 주변의 Google 구역, 상세의 `google`, Google 후보가 없어진다 */
  google_exhausted: boolean
  /** 추천 결과가 모두 빈 상태 */
  empty: boolean
  /** 지역별 이틀 강설량(cm). 적지 않은 지역은 예시의 값이다 */
  snow: Record<string, number>
}
const initialControl = (): DiscoverControl => ({ google_exhausted: false, empty: false, snow: {} })
export const discoverControl: DiscoverControl = initialControl()

export const resetDiscover = (): void => void Object.assign(discoverControl, initialControl())

/** 이름과 값의 형식이 틀리면 사유를 돌려준다 */
export function setDiscover(b: Rec): string | null {
  for (const [k, v] of Object.entries(b)) {
    if (k === 'google_exhausted' || k === 'empty') {
      if (typeof v !== 'boolean') return `${k}는 boolean입니다.`
    } else if (k === 'snow') {
      const ok = v && typeof v === 'object' && !Array.isArray(v)
      if (!ok) return 'snow는 지역 코드별 cm입니다.'
      for (const [code, cm] of Object.entries(v as Rec))
        if (!store.weekendAreas.some((a) => a.area === code) || typeof cm !== 'number' || cm < 0)
          return `snow의 ${code}가 올바르지 않습니다.`
    } else return `${k}는 없는 항목입니다.`
  }
  Object.assign(discoverControl, b)
  return null
}

const DISMISS_MS = 14 * 86_400_000

export function dismiss(placeId: string, user: string): void {
  findRow('place', placeId, user)
  store.dismissed.set(`${user}:${placeId}`, Date.now() + DISMISS_MS)
}

/** 뺀 곳, 숨긴 곳, 한 사람이라도 「그만」으로 평가한 곳은 추천하지 않는다 */
export const canRecommend = (p: Rec, user: string): boolean =>
  (store.dismissed.get(`${user}:${p.id}`) ?? 0) < Date.now() &&
  !store.placeProfiles.get(p.id)?.hidden &&
  !starsOf(p.id).some((s) => s.again === -1)

/** 한 달이 지나지 않았으면 0이다 */
export function monthsSince(date: string): number {
  let n = 0
  const [y, m, d] = today().split('-').map(Number)
  const [a, b, c] = date.split('-').map(Number)
  n = (y! - a!) * 12 + (m! - b!)
  return Math.max(0, d! < c! ? n - 1 : n)
}

const PERIOD: Record<string, number> = {
  cafe: 21,
  restaurant: 45,
  onsen: 45,
  park: 90,
  viewpoint: 90,
  waterside: 90,
  museum: 270,
  aquarium_zoo: 270,
}

/** 다시 갈 때가 된 정도. 0.6을 넘으면 다시 갈 곳이다 */
export function novelty(p: Rec): number {
  const last = visitsOf(p.id)[0]?.visited_on
  const stars = mean(
    starsOf(p.id)
      .map((s) => s.average)
      .filter((s) => s !== null),
  )
  if (!last || stars === null) return 0
  return (stars / 5) * (1 - Math.exp(-daysSince(last) / (PERIOD[p.category] ?? 60)))
}

/** 이번 토요일. 일요일에는 다음 주 토요일이다 */
export function nextSaturday(): string {
  const day = new Date(`${today()}T00:00:00Z`).getUTCDay()
  return addDays(today(), (6 - day + 7) % 7)
}

export const googleHits = (text: string): Rec[] => {
  const q = text.toLowerCase()
  return discoverControl.google_exhausted
    ? []
    : GOOGLE_ONLY.filter((g) => Object.values(g.name).some((n) => q.includes(n.toLowerCase())))
}
export { mapsUrl }
