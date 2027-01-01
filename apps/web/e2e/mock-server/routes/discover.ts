import { bad, page, route } from '../http'
import { displayNameOf } from '../oidc'
import {
  areaAt,
  areaName,
  canRecommend,
  discoverControl,
  dismiss,
  mapsUrl,
  monthsSince,
  nextSaturday,
  novelty,
  placeOut,
  starsOf,
  today,
  visitsOf,
  wishOf,
} from '../places'
import { GOOGLE_ONLY, type WeekendSeed } from '../places-seed'
import { addDays, store, type Rec } from '../store'
import { haversineM, nowIso, uuidv7 } from '../util'

/** 추천. `/discover/geofences`와 `/locations:batch`는 앱만 쓰므로 만들지 않는다 */

const strict = { strict: true }
const round = (n: number) => Math.round(n * 100) / 100

// ───────── 추천 이유 ─────────
type Params = Record<string, string>

/** 이 장소에 맞는 이유와 값. 값은 모두 문자열이다 */
function reasonsOf(p: Rec, move?: { minutes: number; mode: string }): Record<string, Params> {
  const out: Record<string, Params> = {}
  const wish = wishOf(p.id)
  const last = visitsOf(p.id)[0]?.visited_on
  const areaVisited = [...store.visits.values()].some(
    (v) => v.state === 'confirmed' && v.area_code === p.area_code,
  )
  if (move && move.mode !== 'transit')
    out.near = { min: String(Math.max(1, move.minutes)), mode: move.mode }
  if (p._open_until) out.open_now = { time: p._open_until }
  if (p.indoor && RAIN_PROB >= 50) out.rain_indoor = {}
  if (p._budget) out.within_budget = {}
  if (wish) out.wish = { name: displayNameOf(wish.added_by.replace(/^mock-sub-/, '')) }
  if (starsOf(p.id).every((s) => s.again === 1)) out.both_again = {}
  if (last && monthsSince(last) >= 1) out.long_ago = { months: String(monthsSince(last)) }
  if (p._season) out.season = { kind: p._season }
  if (p.category === 'road_station' && !last) out.road_station = {}
  if (!areaVisited) out.new_area = {}
  return out
}

const DEFAULT_ORDER = ['wish', 'both_again', 'long_ago', 'near']

/** 점수를 다시 계산하지 않고 예시에 적은 순서로 2개를 고른다 */
function topReasons(p: Rec, move?: { minutes: number; mode: string }): Rec[] {
  const all = reasonsOf(p, move)
  return [...new Set([...(p._why ?? []), ...DEFAULT_ORDER])]
    .filter((code) => all[code])
    .slice(0, 2)
    .map((code) => ({ code, params: all[code] }))
}

const recommend = (p: Rec, user: string, score: number, over: Rec = {}): Rec => ({
  id: uuidv7(),
  place: placeOut(p, user),
  score: round(score),
  reasons: topReasons(p),
  minutes: null,
  open_until: p._open_until ?? null,
  ...over,
})

// ───────── 지금 갈 만한 곳 ─────────
/** 비가 올 확률. 실내 이유가 나오는 50% 이상으로 둔다 */
const RAIN_PROB = 60
const MEAL = ['restaurant', 'bakery', 'bar']
const REST = ['cafe', 'onsen', 'park']
const PLAY = ['attraction', 'museum', 'aquarium_zoo', 'activity', 'shopping', 'viewpoint']
const MOODS: Record<string, string[]> = {
  meal: MEAL,
  rest: REST,
  play: PLAY,
  rain: [...MEAL, ...REST, ...PLAY],
}
const SKIP = ['clinic', 'station', 'lodging', 'other']

/** 직선거리로 어림한 시간(분). 걷기는 분당 80m, 차는 시내 시속 25km와 10km부터 50km이다 */
function minutesFor(meters: number, mode: string): number {
  const speed = mode === 'walk' ? 80 : (meters < 10_000 ? 25_000 : 50_000) / 60
  return Math.round((meters * 1.35) / speed)
}

route(
  'POST',
  '/api/v1/discover/nearby',
  'discoverNearby',
  (c) => {
    const b = c.body
    const limit = b.limit ?? 10
    if (limit < 1 || limit > 50) throw bad('limit는 1~50입니다.')
    if (b.max_minutes !== undefined && b.max_minutes < 1) throw bad('max_minutes는 1 이상입니다.')
    const range = b.mode === 'walk' ? 1500 : 30_000
    const area = areaAt(b.location)
    const weather = area
      ? {
          area_code: area,
          date: today(),
          code: 61,
          temp_max: 17.4,
          temp_min: 9.8,
          rain_mm: 4.5,
          rain_prob: RAIN_PROB,
          snow_cm: 0,
        }
      : null
    const out = { revisit: [] as Rec[], wished: [] as Rec[], new: [] as Rec[], google: [] as Rec[] }
    if (discoverControl.empty) return { status: 200, body: { ...out, weather } }

    for (const p of store.places.values()) {
      const meters = haversineM(b.location, p.geom)
      const minutes = minutesFor(meters, b.mode)
      if (meters > range || (b.max_minutes && minutes > b.max_minutes)) continue
      if (b.categories?.length ? !b.categories.includes(p.category) : SKIP.includes(p.category))
        continue
      if (b.mood && !MOODS[b.mood]!.includes(p.category)) continue
      if (b.mood === 'rain' && !p.indoor) continue
      if (!canRecommend(p, c.user)) continue
      const section = wishOf(p.id) ? 'wished' : visitsOf(p.id).length ? 'revisit' : 'new'
      const value = section === 'wished' ? 1 : section === 'new' ? 0.6 : novelty(p)
      const travel = Math.exp(-minutes / (b.mode === 'walk' ? 12 : 25))
      out[section].push(
        recommend(p, c.user, 0.5 + 0.25 * travel + 0.15 * value, {
          place: placeOut(p, c.user, b.location),
          reasons: topReasons(p, { minutes, mode: b.mode }),
          minutes,
        }),
      )
    }
    for (const k of ['revisit', 'wished', 'new'] as const)
      out[k] = out[k].sort((a, b) => b.score - a.score).slice(0, limit)
    // 받은 순서 그대로 보낸다. 평점순이나 거리순이 아니다
    if (!discoverControl.google_exhausted)
      out.google = GOOGLE_ONLY.map((g, i) => ({
        place_id: g.id,
        name: g.name.original,
        address: g.address,
        geom: { lat: b.location.lat + 0.001 * (3 - i), lng: b.location.lng + 0.0007 * (i + 1) },
        rating: g.rating,
        user_ratings: 120 + i * 35,
        open_now: i !== 1,
        maps_url: mapsUrl(g.id),
      }))
    return { status: 200, body: { ...out, weather } }
  },
  strict,
)

// ───────── 이번 주말 ─────────
const SNOW_WARNING = 15
const SNOW_EXCLUDED = 30
const LIMITS = [180, 360]

const snowOf = (a: WeekendSeed) => discoverControl.snow[a.area] ?? a.snow

/** 이틀의 강설량을 6대 4로 나눈다. 두 날의 합은 정한 값과 같다 */
function forecast(a: WeekendSeed, saturday: string): Rec[] {
  const snow = snowOf(a)
  const first = Math.round(snow * 6) / 10
  return [first, Math.round((snow - first) * 10) / 10].map((cm, i) => ({
    area_code: a.area,
    date: addDays(saturday, i),
    code: cm > 0 ? 73 : i,
    temp_max: cm > 0 ? 1.5 : 18.2 - i,
    temp_min: cm > 0 ? -4 : 9.1 - i,
    rain_mm: 0,
    rain_prob: cm > 0 ? 80 : 10 * (i + 1),
    snow_cm: cm,
  }))
}

function areaReasons(a: WeekendSeed, last: string | undefined): Rec[] {
  const out = a.why.flatMap((entry): Rec[] => {
    const [code, kind] = entry.split(':')
    if (code === 'near') return [{ code, params: { min: String(a.minutes), mode: 'car' } }]
    if (code === 'season') return [{ code, params: { kind } }]
    if (code === 'long_ago')
      return last && monthsSince(last) >= 1
        ? [{ code, params: { months: String(monthsSince(last)) } }]
        : []
    return code === 'new_area' && last ? [] : [{ code, params: {} }]
  })
  const snow = snowOf(a)
  // 강설 주의는 추천 이유 2개와 별도로 붙는다
  return snow >= SNOW_WARNING
    ? [...out, { code: 'snow_warning', params: { cm: String(Math.floor(snow)) } }]
    : out
}

route(
  'GET',
  '/api/v1/discover/weekend',
  'getWeekendPlan',
  (c) => {
    const nights = Number(c.query.get('nights') ?? 0)
    const saturday = nextSaturday()
    const base = {
      saturday,
      origin_minutes_limit: LIMITS[nights],
      computed_at: nowIso(),
    }
    if (discoverControl.empty) return { status: 200, body: { ...base, areas: [], excluded: [] } }
    const scoreOf = (a: WeekendSeed) => (nights ? a.night : a.day)
    const all = store.weekendAreas.filter((a) => scoreOf(a) !== undefined)
    const areas = all
      .filter((a) => snowOf(a) < SNOW_EXCLUDED)
      .map((a) => {
        const last = [...store.visits.values()]
          .filter((v) => v.state === 'confirmed' && v.area_code === a.area)
          .map((v) => v.visited_on)
          .sort()
          .at(-1)
        return {
          id: uuidv7(),
          area_code: a.area,
          area_name: areaName(a.area),
          minutes: a.minutes,
          visited: !!last,
          last_visited_on: last ?? null,
          weather: forecast(a, saturday),
          reasons: areaReasons(a, last),
          places: a.places
            .map((id) => store.places.get(id))
            .filter((p): p is Rec => !!p && canRecommend(p, c.user))
            .map((p) => placeOut(p, c.user)),
          estimated_minor_jpy: 6000 + a.minutes * 40 + nights * 18_000,
          score: round(scoreOf(a)! * (snowOf(a) >= SNOW_WARNING ? 0.6 : 1)),
        }
      })
      .sort((a, b) => b.score - a.score)
      .slice(0, 5)
    const excluded = all
      .filter((a) => snowOf(a) >= SNOW_EXCLUDED)
      .map((a) => {
        const name = areaName(a.area)
        return {
          area_code: a.area,
          name: name.original,
          name_ko: name.ko,
          reason: 'snow_excluded',
          snow_cm: snowOf(a),
        }
      })
    return { status: 200, body: { ...base, areas, excluded } }
  },
  strict,
)

// ───────── 다시 갈 곳 ─────────
route(
  'GET',
  '/api/v1/discover/revisit',
  'listRevisits',
  (c) => {
    const rows = discoverControl.empty
      ? []
      : [...store.places.values()]
          .filter((p) => novelty(p) > 0.6 && canRecommend(p, c.user))
          .map((p) => recommend(p, c.user, novelty(p)))
          .sort((a, b) => b.score - a.score || a.place.id.localeCompare(b.place.id))
    return page(rows, c.query)
  },
  strict,
)

/** `id`는 장소 번호이다. 14일 동안 요청한 사람의 추천에서만 빠진다 */
route(
  'POST',
  '/api/v1/discover/recommendations/{id}/dismiss',
  'dismissRecommendation',
  (c) => {
    dismiss(c.params.id!, c.user)
    return { status: 204 }
  },
  strict,
)
