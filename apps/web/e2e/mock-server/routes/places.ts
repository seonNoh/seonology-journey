import { bad, conflict, page, route } from '../http'
import {
  areaAt,
  changedRow,
  checkRow,
  createdRow,
  findRow,
  googleHits,
  mergePlace,
  placeDetail,
  placeOut,
  referPlace,
  removedRow,
  dishesOf,
  usePlace,
  visitsOf,
  wishOf,
} from '../places'
import { AREAS, candidate } from '../places-seed'
import { store, subOf, type Rec } from '../store'
import { haversineM, nowIso } from '../util'

const strict = { strict: true }

// ───────── 장소 ─────────
const byText = (a: string | null, b: string | null) => (b ?? '').localeCompare(a ?? '')
const SORTS: Record<string, (a: Rec, b: Rec) => number> = {
  recent: (a, b) => byText(a.last_visited_on, b.last_visited_on),
  stars: (a, b) => (b.average_stars ?? 0) - (a.average_stars ?? 0),
  visits: (a, b) => b.visit_count - a.visit_count,
  distance: (a, b) => a.distance_m - b.distance_m,
  name: (a, b) => a.name.original.localeCompare(b.name.original),
}

/** 이름, 별칭, 먹은 메뉴에서 찾는다 */
function matches(p: Rec, q: string): boolean {
  const words = [
    ...Object.values(p.name as Record<string, string | null>),
    store.placeProfiles.get(p.id)?.alias,
    ...visitsOf(p.id).flatMap((v) => dishesOf(v.id).flatMap((d) => [d.name, d.name_ko])),
  ]
  return words.some((w) => w?.toLowerCase().includes(q))
}

const onTrip = (p: Rec, trip: string): boolean =>
  [...store.visits.values(), ...store.wishes.values()].some(
    (x) => x.place_id === p.id && x.trip_id === trip,
  )

route(
  'GET',
  '/api/v1/places',
  'listPlaces',
  (c) => {
    const get = (k: string) => c.query.get(k)
    const sort = get('sort') ?? 'recent'
    const near =
      get('lat') !== null && get('lng') !== null
        ? { lat: Number(get('lat')), lng: Number(get('lng')) }
        : undefined
    if (sort === 'distance' && !near) throw bad('거리순에는 lat과 lng가 필요합니다.')
    const q = (get('q') ?? '').trim().toLowerCase()
    const status = get('status') ?? 'all'
    const rows = [...store.places.values()]
      .filter(
        (p) =>
          p._in_use &&
          (!get('category') || p.category === get('category')) &&
          (!get('area') || p.area_code === get('area')) &&
          (!get('trip') || onTrip(p, get('trip')!)) &&
          (!q || matches(p, q)),
      )
      .map((p) => placeOut(p, c.user, near))
      .filter((p) => (status === 'visited' ? p.visit_count > 0 : status !== 'wished' || p.wished))
      .sort((a, b) => SORTS[sort]!(a, b) || a.id.localeCompare(b.id))
    return page(rows, c.query)
  },
  strict,
)

const newProfile = (placeId: string): Rec => ({
  place_id: placeId,
  alias: null,
  memo: null,
  tags: [],
  cuisine: null,
  cover_media_id: null,
  hidden: false,
  version: 0,
})

function saveProfile(placeId: string, patch: Rec, user: string): void {
  const row = store.placeProfiles.get(placeId) ?? newProfile(placeId)
  store.placeProfiles.set(placeId, row)
  changedRow('place_profile', row, user, () => Object.assign(row, patch))
}

route(
  'POST',
  '/api/v1/places',
  'createPlace',
  (c) => {
    const b = c.body
    if (!b.name.trim()) throw bad('이름을 입력하십시오.')
    let p: Rec
    if (b.catalog_id) p = usePlace(referPlace(b.catalog_id), c.user)
    else {
      const area = areaAt(b.geom)
      p = createdRow(
        'place',
        {
          id: b.id,
          source: 'user',
          name: { original: b.name.trim(), ko: null, ja: null },
          category: b.category,
          country_code: b.country_code,
          area_code: area,
          area_name: area ? AREAS[area]!.name : null,
          address: b.address ?? null,
          phone: b.phone ?? null,
          website: b.website ?? null,
          opening_hours: null,
          indoor: null,
          geom: b.geom,
          google_place_id: b.google_place_id ?? null,
          version: 1,
          _in_use: true,
        },
        c.user,
      )
    }
    if (b.memo || b.tags?.length)
      saveProfile(
        p.id,
        { ...(b.memo ? { memo: b.memo } : {}), ...(b.tags ? { tags: b.tags } : {}) },
        c.user,
      )
    return { status: 201, body: placeOut(p, c.user) }
  },
  strict,
)

/** 서버가 접속하는 지도 주소. 다른 주소는 열지 않는다 */
const MAP_HOSTS = [
  'maps.app.goo.gl',
  'goo.gl',
  'www.google.com',
  'naver.me',
  'map.naver.com',
  'kko.to',
  'place.map.kakao.com',
]
/** 짧은 주소의 마지막 칸이 가리키는 이름. 시험이 후보의 수를 고른다 */
const LINKS: Record<string, string> = {
  'mock-saved': '星くず科学館',
  'mock-catalog': '路地裏バー・ランプ',
  'mock-google': '夜明けの灯台カフェ',
  'mock-many': '食堂',
}

const digits = (s: string) => s.replace(/\D/g, '').replace(/^(81|82)/, '0')

/** 전화번호, 글에 적힌 장소 이름, 이름의 일부 순서로 찾는다 */
function searchPlaces(text: string, country?: string, near?: Rec | null): Rec[] {
  const q = text.trim().toLowerCase()
  const phone = digits(text)
  const score = (p: Rec): number => {
    if (phone.length >= 9 && p.phone && phone.includes(digits(p.phone))) return 0.95
    const names = Object.values(p.name as Record<string, string | null>).filter((n) => n !== null)
    if (names.some((n) => q.includes(n!.toLowerCase()))) return 0.9
    return q.length >= 2 && names.some((n) => n!.toLowerCase().includes(q)) ? 0.6 : 0
  }
  return [...store.places.values()]
    .filter((p) => !country || p.country_code === country)
    .map((p) => ({ p, s: score(p), m: near ? haversineM(near as never, p.geom) : 0 }))
    .filter((x) => x.s > 0)
    .sort((a, b) => b.s - a.s || a.m - b.m)
    .slice(0, 3)
    .map((x) => ({ ...candidate(x.p, x.s), source_text: text.slice(0, 200) }))
}

route(
  'POST',
  '/api/v1/places:resolve',
  'resolvePlaces',
  (c) => {
    const b = c.body
    if (b.image_upload_id) throw bad('화면 캡처의 글자를 text로 보내십시오.')
    let text: string = (b.text ?? '').trim()
    if (b.url) {
      let url: URL
      try {
        url = new URL(b.url)
      } catch {
        throw bad('주소를 읽을 수 없습니다.')
      }
      if (!MAP_HOSTS.includes(url.hostname)) throw bad('지원하지 않는 주소입니다.')
      text = LINKS[url.pathname.split('/').at(-1)!] ?? text
    } else if (!text) throw bad('text와 url 가운데 하나는 필요합니다.')
    const saved = text ? searchPlaces(text, b.country, b.near) : []
    // Google에만 있는 장소는 이름과 장소 번호만 보낸다. 핀은 사용자가 놓는다
    const items = saved.length
      ? saved
      : googleHits(text).map((g) => ({
          name: g.name,
          category: null,
          address: null,
          geom: null,
          catalog_id: null,
          google_place_id: g.id,
          confidence: 0.7,
          source_text: text.slice(0, 200),
        }))
    return { status: 200, body: { items, nextCursor: null } }
  },
  strict,
)

route(
  'GET',
  '/api/v1/places/{id}',
  'getPlace',
  (c) => ({ status: 200, body: placeDetail(findRow('place', c.params.id!, c.user), c.user) }),
  strict,
)

route(
  'PATCH',
  '/api/v1/places/{id}',
  'patchPlace',
  (c) => {
    const p = findRow('place', c.params.id!, c.user)
    const { profile_version, merge_into, name, category, geom, ...patch } = c.body
    // 장소에는 버전이 없어 충돌을 확인할 수 없으므로 서버가 거절한다
    if (name !== undefined || category !== undefined || geom !== undefined)
      throw bad('이름, 분류, 위치는 수정할 수 없습니다.')
    if (merge_into) {
      const into = referPlace(merge_into)
      mergePlace(p, into, c.user)
      return { status: 200, body: placeOut(into, c.user) }
    }
    const current = store.placeProfiles.get(p.id)
    if (current && current.version !== profile_version) throw conflict('장소 메모', current.version)
    if (!current && profile_version !== undefined) throw bad('저장한 메모가 없습니다.')
    if (patch.cover_media_id && !store.media.has(patch.cover_media_id))
      throw bad('사진을 찾을 수 없습니다.')
    usePlace(p, c.user)
    saveProfile(p.id, patch, c.user)
    return { status: 200, body: placeOut(p, c.user) }
  },
  strict,
)

// ───────── 가고 싶은 곳 ─────────
route(
  'GET',
  '/api/v1/wishes',
  'listWishes',
  (c) => {
    const archived = c.query.get('archived') === 'true'
    const trip = c.query.get('trip')
    const rows = [...store.wishes.values()]
      .filter((w) => !!w.archived_at === archived && (!trip || w.trip_id === trip))
      .sort((a, b) => b.created_at.localeCompare(a.created_at) || b.id.localeCompare(a.id))
    return page(rows, c.query)
  },
  strict,
)

const checkTrip = (id: string | null | undefined) => {
  if (id && !store.trips.has(id)) throw bad('여정을 찾을 수 없습니다.')
}

route(
  'POST',
  '/api/v1/wishes',
  'createWish',
  (c) => {
    const b = c.body
    const p = referPlace(b.place_id)
    checkTrip(b.trip_id)
    // 서버의 `wish_places_active_uq`: 장소마다 보관하지 않은 찜은 하나이다
    if (wishOf(p.id)) throw bad('이미 찜한 곳입니다.')
    const me = subOf(c.user)
    const w = createdRow(
      'wish_place',
      {
        id: b.id,
        place_id: p.id,
        trip_id: b.trip_id ?? null,
        added_by: me,
        liked_by: [me],
        reason: b.reason ?? null,
        source_url: b.source_url ?? null,
        tags: b.tags ?? [],
        notify_nearby: true,
        archived_at: null,
        version: 1,
        created_at: nowIso(),
      },
      c.user,
    )
    usePlace(p, c.user)
    return { status: 201, body: w }
  },
  strict,
)

route(
  'PATCH',
  '/api/v1/wishes/{id}',
  'patchWish',
  (c) => {
    const w = findRow('wish_place', c.params.id!, c.user)
    const { version, liked, archived, ...patch } = c.body
    checkRow('wish_place', w, version)
    checkTrip(patch.trip_id)
    const other = wishOf(w.place_id)
    if (archived === false && other && other !== w) throw bad('이미 찜한 곳입니다.')
    changedRow('wish_place', w, c.user, () => {
      Object.assign(w, patch)
      const me = subOf(c.user)
      if (liked !== undefined)
        w.liked_by = [...w.liked_by.filter((s: string) => s !== me), ...(liked ? [me] : [])]
      if (archived !== undefined) w.archived_at = archived ? (w.archived_at ?? nowIso()) : null
    })
    return { status: 200, body: w }
  },
  strict,
)

route(
  'DELETE',
  '/api/v1/wishes/{id}',
  'deleteWish',
  (c) => {
    removedRow('wish_place', findRow('wish_place', c.params.id!, c.user).id, c.user)
    return { status: 204 }
  },
  strict,
)

// ───────── 기록 제외 구역 ─────────
const zoneOut = ({ _owner_sub, ...z }: Rec) => z

route(
  'GET',
  '/api/v1/private-zones',
  'listPrivateZones',
  (c) => ({
    status: 200,
    body: {
      items: [...store.zones.values()].filter((z) => z._owner_sub === subOf(c.user)).map(zoneOut),
      nextCursor: null,
    },
  }),
  strict,
)

route(
  'POST',
  '/api/v1/private-zones',
  'createPrivateZone',
  (c) => {
    const { id, label, geom, radius_m = 200 } = c.body
    if (!label.trim()) throw bad('이름을 입력하십시오.')
    if (radius_m < 50 || radius_m > 2000) throw bad('반경은 50~2000m입니다.')
    const row = { id, label: label.trim(), geom, radius_m, version: 1, _owner_sub: subOf(c.user) }
    return { status: 201, body: zoneOut(createdRow('private_zone', row, c.user)) }
  },
  strict,
)

route(
  'DELETE',
  '/api/v1/private-zones/{id}',
  'deletePrivateZone',
  (c) => {
    removedRow('private_zone', findRow('private_zone', c.params.id!, c.user).id, c.user)
    return { status: 204 }
  },
  strict,
)
