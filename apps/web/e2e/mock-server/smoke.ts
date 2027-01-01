import assert from 'node:assert/strict'
import { buildTimeline, HOME, timelineLeaks, visitBatchProblems } from '../fixtures/timeline'
import type { Rec } from './store'
import { jwt, subOf, uuidv7 } from './util'

/**
 * 장소, 방문, 추천 경로의 계약 검사. `pnpm exec tsx e2e/mock-server/smoke.ts`
 * 정의에 있는 경로를 모두 호출했는지와 정의 위반이 0건인지 확인한다. 정의 파일은 `OPENAPI_PATH`로 바꾼다.
 */
process.env.MOCK_PORT ??= '4971'
const BASE = `http://localhost:${process.env.MOCK_PORT}`
const { spec } = await import('./main')

/** 앱만 쓰는 경로 */
const APP_ONLY = ['planGeofences', 'uploadLocations']
const called = new Set<string>()
let checks = 0

const token = (user: string) =>
  jwt({ preferred_username: user, exp: Math.floor(Date.now() / 1000) + 600 })

interface Reply {
  status: number
  body: any
}
const ops = Object.entries<Rec>(spec.doc.paths).flatMap(([path, item]) =>
  Object.entries<Rec>(item)
    .filter(([, op]) => op?.operationId)
    .map(([method, op]) => ({
      method: method.toUpperCase(),
      re: new RegExp(`^${path.replace(/\{[^}]+\}/g, '[^/]+')}$`),
      id: op.operationId as string,
      tags: (op.tags ?? []) as string[],
    })),
)

async function api(
  method: string,
  path: string,
  body?: unknown,
  { user = 'seon', expect = 200 as number } = {},
): Promise<any> {
  const r = await fetch(`${BASE}/api/v1${path}`, {
    method,
    headers: {
      Authorization: `Bearer ${token(user)}`,
      ...(body === undefined ? {} : { 'Content-Type': 'application/json' }),
      ...(method === 'GET' ? {} : { 'Idempotency-Key': uuidv7() }),
    },
    body: body === undefined ? undefined : JSON.stringify(body),
  })
  const text = await r.text()
  const reply: Reply = { status: r.status, body: text ? JSON.parse(text) : undefined }
  assert.equal(reply.status, expect, `${method} ${path}: ${text.slice(0, 300)}`)
  const pathname = `/api/v1${path.split('?')[0]}`
  const op = ops.find((o) => o.method === method && o.re.test(pathname))
  if (op && r.ok) called.add(op.id)
  checks++
  return reply.body
}
async function mock(path: string, body?: unknown): Promise<any> {
  const r = await fetch(`${BASE}/__mock/${path}`, {
    method: body === undefined ? 'GET' : 'POST',
    body: body === undefined ? undefined : JSON.stringify(body),
  })
  assert.ok(r.ok, `${path}: ${r.status}`)
  return r.json()
}

/** 모든 쪽을 이어서 받는다 */
async function all(path: string, user = 'seon'): Promise<Rec[]> {
  const rows: Rec[] = []
  let cursor: string | null = null
  do {
    const sep = path.includes('?') ? '&' : '?'
    const p: Rec = await api('GET', `${path}${cursor ? `${sep}cursor=${cursor}` : ''}`, undefined, {
      user,
    })
    rows.push(...p.items)
    cursor = p.nextCursor
  } while (cursor)
  return rows
}

async function sync(user: string, cursor?: string): Promise<{ changes: Rec[]; cursor: string }> {
  const changes: Rec[] = []
  let next = cursor
  for (;;) {
    const p = await api(
      'GET',
      `/sync/changes?${next ? `cursor=${next}` : 'from=start'}`,
      undefined,
      {
        user,
      },
    )
    changes.push(...p.changes)
    next = p.nextCursor
    if (!p.hasMore) return { changes, cursor: next! }
  }
}

const SHINJUKU = { lat: 35.691, lng: 139.702 }
const KINDS = ['place', 'place_profile', 'visit', 'visit_dish', 'wish_place', 'private_zone']
const sorted = (values: Iterable<string>) => [...new Set(values)].sort()

// ───────── 장소 ─────────
async function places(): Promise<void> {
  const rows = await all('/places?status=all')
  assert.deepEqual(sorted(rows.map((p) => p.source)), [
    'osm',
    'overture',
    'road_station',
    'tourapi',
    'user',
  ])
  const first = await api('GET', '/places?status=visited')
  assert.equal(first.items.length, 50)
  assert.ok(first.nextCursor, '다녀온 곳이 두 쪽이 넘는다')
  assert.ok(rows.every((p) => p.name.ja && p.name.ko))
  assert.ok(
    rows.every((p) => !/[가-힣]/.test(p.name.ja)),
    '일본어 이름에 한글이 없다',
  )
  for (const sort of ['recent', 'stars', 'visits', 'name'])
    await api('GET', `/places?sort=${sort}&limit=5`)
  const near = await api('GET', '/places?sort=distance&lat=35.691&lng=139.702&limit=5')
  assert.ok(near.items[0].distance_m <= near.items[4].distance_m)
  await api('GET', '/places?sort=distance', undefined, { expect: 400 })
  const minato = (await api('GET', `/places?q=${encodeURIComponent('전갱이')}`)).items[0]
  assert.equal(minato.name.original, '食堂みなと')
  assert.ok((await api('GET', '/places?category=onsen&area=14382')).items.length === 1)

  const detail = await api('GET', `/places/${minato.id}`)
  assert.ok(detail.hotpepper && detail.google && detail.transactions.length > 0)
  const [a, b] = detail.stats.stars
  assert.notEqual(a.again, b.again, '두 사람의 평가가 다르다')
  await mock('discover', { google_exhausted: true })
  assert.ok(!('google' in (await api('GET', `/places/${minato.id}`))), '한도를 넘으면 구역이 없다')
  await mock('discover', { google_exhausted: false })

  // 상대의 개인 지출은 상세, 방문, 지역 합계에 나오지 않는다
  const shop = rows.find((p) => p.name.original === '月見雑貨店')!
  const mine = await api('GET', `/places/${shop.id}`, undefined, { user: 'kkogu' })
  const theirs = await api('GET', `/places/${shop.id}`)
  assert.equal(mine.stats.spent_minor_jpy, 3300)
  assert.deepEqual([theirs.stats.spent_minor_jpy, theirs.transactions.length], [0, 0])
  assert.equal(theirs.visits[0].spent_minor_jpy, null)

  const id = uuidv7()
  const body = { id, name: '새 가게', category: 'cafe', country_code: 'JP', geom: SHINJUKU }
  const saved = await api('POST', '/places', { ...body, memo: '창가 자리' }, { expect: 201 })
  assert.equal(saved.profile_version, 1)
  const patched = await api('PATCH', `/places/${id}`, { profile_version: 1, alias: '단골' })
  assert.deepEqual([patched.alias, patched.memo, patched.profile_version], ['단골', '창가 자리', 2])
  const clash = await api(
    'PATCH',
    `/places/${id}`,
    { profile_version: 1, memo: 'x' },
    { expect: 409 },
  )
  assert.equal(clash.error.currentVersion, 2)
  await api('PATCH', `/places/${id}`, { profile_version: 2, name: 'x' }, { expect: 400 })

  const twin = rows.find((p) => p.name.original.startsWith('食堂ミナト'))!
  const merged = await api('PATCH', `/places/${twin.id}`, { merge_into: minato.id })
  assert.equal(merged.visit_count, minato.visit_count + 1)
  await api('GET', `/places/${twin.id}`, undefined, { expect: 404 })
}

async function resolve(): Promise<void> {
  const find = async (b: Rec, expect = 200) =>
    (await api('POST', '/places:resolve', b, { expect })).items
  assert.equal((await find({ text: '今日は食堂みなとでランチ' }))[0].name.original, '食堂みなと')
  assert.equal((await find({ text: '03-0000-0101' }))[0].confidence, 0.95)
  assert.equal((await find({ url: 'https://naver.me/mock-many' })).length, 3)
  const [catalog] = await find({ url: 'https://maps.app.goo.gl/mock-catalog' })
  const made = await api(
    'POST',
    '/places',
    {
      id: uuidv7(),
      name: catalog.name.original,
      category: catalog.category,
      country_code: 'JP',
      geom: catalog.geom,
      catalog_id: catalog.catalog_id,
    },
    { expect: 201 },
  )
  assert.equal(made.id, catalog.catalog_id)
  const [google] = await find({ url: 'https://maps.app.goo.gl/mock-google' })
  assert.ok(google.google_place_id && !google.catalog_id && google.geom === null)
  assert.deepEqual(await find({ text: '없는 가게 이름' }), [])
  await api('POST', '/places:resolve', { image_upload_id: uuidv7() }, { expect: 400 })
  await api('POST', '/places:resolve', {}, { expect: 400 })
  await api('POST', '/places:resolve', { url: 'https://example.com/x' }, { expect: 400 })
}

// ───────── 방문, 메뉴, 찜, 구역 ─────────
async function visits(): Promise<void> {
  const rows = await all('/visits')
  assert.deepEqual(sorted(rows.map((v) => v.state)), ['confirmed', 'rejected', 'suggested'])
  assert.equal(sorted(rows.map((v) => v.source)).length, 6, '방문의 출처 6종')
  const open = await all('/visits?state=suggested')
  assert.deepEqual(open.map((v) => v.candidates.length).sort(), [0, 1, 3])

  const place = (await api('GET', '/places?limit=1&sort=name')).items[0]
  const arrived_at = '2024-05-03T03:00:00Z'
  const make = (over: Rec = {}) => ({
    id: uuidv7(),
    place_id: place.id,
    source: 'manual',
    arrived_at,
    timezone: 'Asia/Tokyo',
    ...over,
  })
  const v = await api('POST', '/visits', make(), { expect: 201 })
  assert.deepEqual([v.state, v.visited_on, v.visitors.length], ['confirmed', '2024-05-03', 1])
  const joined = await api('POST', '/visits', make({ arrived_at: '2024-05-03T03:40:00Z' }), {
    user: 'kkogu',
    expect: 201,
  })
  assert.deepEqual([joined.id, joined.visitors.length], [v.id, 2], '60분 안의 같은 장소는 합친다')
  await api('GET', `/visits?place=${place.id}&from=2024-05-01&to=2024-05-31`)

  const rated = await api('PUT', `/visits/${v.id}/rating`, { stars: 5, again: 1 })
  assert.equal(rated.version, joined.version + 1)
  const both = await api(
    'PUT',
    `/visits/${v.id}/rating`,
    { stars: 2, again: -1 },
    { user: 'kkogu' },
  )
  assert.equal(both.ratings.length, 2)
  await api('PUT', `/visits/${v.id}/rating`, { stars: 6 }, { expect: 400 })

  const dish = await api(
    'POST',
    `/visits/${v.id}/dishes`,
    { id: uuidv7(), name: '焼き魚', price: { minor: 900, currency: 'JPY' } },
    { expect: 201 },
  )
  const liked = await api('PATCH', `/dishes/${dish.id}`, { version: 1, verdict: 1 })
  const split = await api(
    'PATCH',
    `/dishes/${dish.id}`,
    { version: 2, verdict: -1 },
    { user: 'kkogu' },
  )
  assert.deepEqual([liked.liked_by, split.disliked_by], [[subOf('seon')], [subOf('kkogu')]])
  await api('PATCH', `/dishes/${dish.id}`, { version: 1, verdict: 1 }, { expect: 409 })
  await api('DELETE', `/dishes/${dish.id}`, undefined, { expect: 204 })

  await api('PATCH', `/visits/${v.id}`, { version: 1, note: 'x' }, { expect: 409 })
  await api('PATCH', `/visits/${v.id}`, { version: both.version, note: '메모' })
  await api('DELETE', `/visits/${v.id}`, undefined, { expect: 204 })
  await api('DELETE', `/visits/${v.id}`, undefined, { expect: 404 })
}

async function wishes(): Promise<void> {
  const rows = await all('/wishes')
  assert.equal((await all('/wishes?archived=true')).length, 1)
  const place = (await all('/places?status=visited')).find((p) => !p.wished)!
  const body = { id: uuidv7(), place_id: place.id, reason: '또 가기' }
  const w = await api('POST', '/wishes', body, { expect: 201 })
  await api('POST', '/wishes', { ...body, id: uuidv7() }, { expect: 400 })
  const two = await api('PATCH', `/wishes/${w.id}`, { version: 1, liked: true }, { user: 'kkogu' })
  assert.equal(two.liked_by.length, 2)
  await api('PATCH', `/wishes/${w.id}`, { version: 1, archived: true }, { expect: 409 })
  await api('PATCH', `/wishes/${w.id}`, { version: 2, archived: true })
  await api('DELETE', `/wishes/${w.id}`, undefined, { expect: 204 })
  assert.equal((await all('/wishes')).length, rows.length)
}

async function zones(): Promise<void> {
  const mine = (await api('GET', '/private-zones')).items
  const theirs = (await api('GET', '/private-zones', undefined, { user: 'kkogu' })).items
  assert.deepEqual([mine.length, theirs.length], [1, 1])
  assert.notEqual(mine[0].id, theirs[0].id)
  await api('DELETE', `/private-zones/${theirs[0].id}`, undefined, { expect: 404 })
  const id = uuidv7()
  const body = { id, label: '시험', geom: { lat: 33.7, lng: 140.3 } }
  assert.equal((await api('POST', '/private-zones', body, { expect: 201 })).radius_m, 200)
  await api('POST', '/private-zones', { ...body, id: uuidv7(), radius_m: 20 }, { expect: 400 })
  const inside = {
    id: uuidv7(),
    source: 'geofence',
    arrived_at: '2024-06-01T03:00:00Z',
    timezone: 'Asia/Tokyo',
    geom: body.geom,
  }
  await api('POST', '/visits', inside, { expect: 400 })
  await api('POST', '/visits', { ...inside, source: 'manual' }, { expect: 201 })
  await api('DELETE', `/private-zones/${id}`, undefined, { expect: 204 })
}

// ───────── 추천과 지역 ─────────
async function discover(): Promise<void> {
  const nearby = (b: Rec = {}) =>
    api('POST', '/discover/nearby', { location: SHINJUKU, mode: 'walk', ...b })
  const groups = ['revisit', 'wished', 'new'] as const
  const recs = (r: Rec): Rec[] => groups.flatMap((k) => r[k])
  const walk = await nearby({ max_minutes: 15, limit: 50 })
  const car = await nearby({ mode: 'car', limit: 50 })
  for (const k of [...groups, 'google']) assert.ok(walk[k].length > 0, `${k} 구역이 비었다`)
  const day = await api('GET', '/discover/weekend?nights=0')
  const night = await api('GET', '/discover/weekend?nights=1')
  await api('GET', '/discover/weekend')

  const reasons: Rec[] = [
    ...[walk, car].flatMap(recs).flatMap((r) => r.reasons),
    ...[day, night].flatMap((p) => p.areas).flatMap((a: Rec) => a.reasons),
  ]
  assert.deepEqual(sorted(reasons.map((r) => r.code)), [
    'both_again',
    'long_ago',
    'near',
    'new_area',
    'open_now',
    'rain_indoor',
    'road_station',
    'season',
    'snow_warning',
    'wish',
    'within_budget',
  ])
  const KEYS: Record<string, string> = {
    near: 'min,mode',
    open_now: 'time',
    wish: 'name',
    long_ago: 'months',
    season: 'kind',
    snow_warning: 'cm',
  }
  for (const r of reasons)
    assert.equal(Object.keys(r.params).sort().join(), KEYS[r.code] ?? '', `${r.code}의 params`)
  const values = (code: string, key: string) =>
    sorted(reasons.filter((r) => r.code === code).map((r) => r.params[key]))
  assert.deepEqual(values('near', 'mode'), ['car', 'walk'])
  assert.deepEqual(values('season', 'kind'), ['maple', 'sakura'])
  assert.ok(reasons.every((r) => r.code !== 'open_now' || /^\d\d:\d\d$/.test(r.params.time)))

  // 강설 15cm는 주의, 30cm는 제외
  const snowOf = (a: Rec) => a.weather.reduce((n: number, w: Rec) => n + w.snow_cm, 0)
  for (const plan of [day, night]) {
    assert.ok(plan.areas.length <= 5)
    const warned = plan.areas.filter((a: Rec) =>
      a.reasons.some((r: Rec) => r.code === 'snow_warning'),
    )
    assert.deepEqual(warned.map(snowOf), [15])
    assert.deepEqual(
      plan.excluded.map((e: Rec) => [e.area_code, e.reason, e.snow_cm]),
      [['15461', 'snow_excluded', 30]],
    )
  }
  await mock('discover', { snow: { '14382': 42, '20321': 0 } })
  const snowy = await api('GET', '/discover/weekend')
  assert.deepEqual(snowy.excluded.map((e: Rec) => e.area_code).sort(), ['14382', '15461'])
  assert.ok(!snowy.areas.some((a: Rec) => a.reasons.some((r: Rec) => r.code === 'snow_warning')))

  // 「그만」으로 평가한 곳과 뺀 곳은 나오지 않는다. 뺀 곳은 요청한 사람에게만 적용된다
  const names = (r: Rec) => recs(r).map((x) => x.place.name.original)
  assert.ok(!names(walk).includes('黒猫ベーカリー'))
  const target = walk.new[0].place
  await api('POST', `/discover/recommendations/${target.id}/dismiss`, undefined, { expect: 204 })
  await api('POST', `/discover/recommendations/${uuidv7()}/dismiss`, undefined, { expect: 404 })
  assert.ok(!names(await nearby()).includes(target.name.original))
  const partner = await api(
    'POST',
    '/discover/nearby',
    { location: SHINJUKU, mode: 'walk' },
    { user: 'kkogu' },
  )
  assert.ok(names(partner).includes(target.name.original))
  const rain = await nearby({ mood: 'rain' })
  assert.ok(recs(rain).every((r) => r.place.indoor))

  const revisit = await api('GET', '/discover/revisit?limit=20')
  assert.ok(revisit.nextCursor && revisit.items.every((r: Rec) => r.score >= 0.6))

  await mock('discover', { google_exhausted: true })
  const limited = await nearby()
  assert.ok(limited.google.length === 0 && recs(limited).length > 0)
  await mock('discover', { empty: true })
  assert.equal(recs(await nearby()).length, 0)
  assert.equal((await api('GET', '/discover/weekend')).areas.length, 0)
  assert.equal((await api('GET', '/discover/revisit')).items.length, 0)
  await mock('discover', { empty: false, google_exhausted: false, snow: {} })
}

async function areas(): Promise<void> {
  const jp = await api('GET', '/areas/visited?country=JP')
  const kr = await api('GET', '/areas/visited?country=KR')
  assert.deepEqual([jp.total, kr.total], [1892, 256])
  assert.equal(jp.visited, jp.areas.length)
  const landfill = (await all('/places?area=13000')).length
  assert.ok(landfill === 1 && !jp.areas.some((a: Rec) => a.code === '13000'), '미정 지역은 뺀다')
  await api('GET', '/areas/visited?country=OTHER', undefined, { expect: 400 })
}

// ───────── 확인함과 동기화 ─────────
async function review(): Promise<void> {
  const page = await api('GET', '/review')
  assert.deepEqual([page.counts.visit, page.counts.card_place], [3, 1])
  const visits = await all('/review?kind=visit')
  assert.ok(visits.some((v) => v.image_url))
  const [card] = await all('/review?kind=card_place')
  assert.equal((await api('GET', '/review?mine=true')).counts.visit, 2)
  await api('PATCH', `/cards/${card!.id}`, { version: card!.version, geom: SHINJUKU })
  const open = visits.find((v) => v.title === '食堂みなと')!
  const place = (await api('GET', `/places?q=${encodeURIComponent('食堂みなと')}`)).items[0]
  await api('PATCH', `/visits/${open.id}`, {
    version: open.version,
    place_id: place.id,
    state: 'confirmed',
  })
  const left = (await api('GET', '/review')).counts
  assert.deepEqual([left.visit, left.card_place], [2, 0])
}

async function syncing(): Promise<void> {
  const start = await sync('seon')
  const partner = await sync('kkogu')
  const of = (rows: Rec[], kind: string) => rows.filter((x) => x.entity === kind)
  for (const kind of KINDS) assert.ok(of(start.changes, kind).length > 0, `${kind} 변경이 없다`)
  const zone = (rows: Rec[]) => of(rows, 'private_zone').map((x) => x.id)
  assert.equal(zone(start.changes).length, 1)
  assert.notDeepEqual(zone(start.changes), zone(partner.changes))
  for (const rows of [start.changes, partner.changes])
    assert.ok(
      of(rows, 'visit').every((v) => v.data.spent_minor_jpy === null),
      '방문의 지출은 항상 null이다',
    )
  const schemas: Record<string, string> = {
    place: 'SavedPlace',
    place_profile: 'PlaceProfile',
    visit: 'Visit',
    visit_dish: 'VisitDish',
    wish_place: 'WishPlace',
    private_zone: 'PrivateZone',
  }
  for (const [kind, name] of Object.entries(schemas))
    for (const x of of(start.changes, kind)) {
      const problems = spec.problemsIn(name, x.data)
      assert.deepEqual(problems, [], `${kind} 본문`)
    }

  // 구역을 만들고 지운 사실은 상대에게 가지 않는다
  const id = uuidv7()
  await api('POST', '/private-zones', { id, label: 'x', geom: HOME_POINT }, { expect: 201 })
  assert.deepEqual((await sync('kkogu', partner.cursor)).changes, [])
  const mine = await sync('seon', start.cursor)
  assert.deepEqual(
    mine.changes.map((x) => [x.entity, x.op]),
    [['private_zone', 'upsert']],
  )
  await api('DELETE', `/private-zones/${id}`, undefined, { expect: 204 })
  assert.equal((await sync('seon', mine.cursor)).changes[0]!.op, 'delete')
  assert.deepEqual((await sync('kkogu', partner.cursor)).changes, [])
}
const HOME_POINT = { lat: HOME.lat, lng: HOME.lng }

// ───────── 타임라인 ─────────
async function timeline(): Promise<void> {
  const file = buildTimeline({ normal: 497 })
  assert.equal(file.expected.length, 501)
  const keys = new Set(file.expected.map((v) => `${v.arrived_at}|${v.google_place_id}`))
  assert.equal(keys.size, 501)
  assert.ok(timelineLeaks(file.text).length >= 15, '원본 파일은 모든 검사에 걸린다')
  const segments: Rec[] = JSON.parse(file.text).semanticSegments
  const skipped = Object.values(file.skipped).reduce((a, b) => a + b, 0)
  assert.equal(segments.filter((s) => s.visit).length, 501 + file.duplicates + skipped)

  const rows = file.expected.map(({ year: _year, ...v }) => ({
    id: uuidv7(),
    source: 'timeline',
    state: 'confirmed',
    geom: { lat: 35.62, lng: 139.7 },
    dedup_key: `smoke|${v.arrived_at}|${v.google_place_id}`,
    ...v,
  }))
  const sends = [rows.slice(0, 500), rows.slice(500)]
  const counts = { created: 0, duplicates: 0, skipped_private: 0 }
  for (const visits of sends) {
    const r = await api('POST', '/visits:batch', { visits })
    for (const k of Object.keys(counts) as (keyof typeof counts)[]) counts[k] += r[k]
  }
  assert.deepEqual(counts, { created: 501, duplicates: 0, skipped_private: 0 })
  const again = await api('POST', '/visits:batch', { visits: sends[0] })
  assert.deepEqual(again, { created: 0, duplicates: 500, skipped_private: 0 })
  const zone = (await api('GET', '/private-zones')).items[0]
  const hidden = { ...rows[0], id: uuidv7(), geom: zone.geom, dedup_key: 'smoke|zone' }
  assert.equal((await api('POST', '/visits:batch', { visits: [hidden] })).skipped_private, 1)
  await api('POST', '/visits:batch', { visits: rows }, { expect: 400 })

  const { visitBatches } = await mock('stats')
  assert.equal(visitBatches.length, 5)
  assert.equal(visitBatches[0], JSON.stringify({ visits: sends[0] }), '받은 본문 그대로 남긴다')
  assert.deepEqual(visitBatches.slice(0, 3).flatMap(visitBatchProblems), [])
  assert.deepEqual(visitBatches.slice(0, 3).flatMap(timelineLeaks), [])

  // 검사 함수가 실제로 걸러 내는지 확인한다
  const leak = JSON.stringify({ visits: [{ ...rows[0], geom: HOME_POINT, memo: 'x' }], raw: 1 })
  assert.deepEqual(timelineLeaks(leak), ['34.123', '140.987'])
  assert.deepEqual(visitBatchProblems(leak), [
    'raw: 허용하지 않은 필드',
    'visits[0].memo: 허용하지 않은 필드',
  ])
  assert.deepEqual(timelineLeaks(`https://x.invalid/?at=34.1234%2C140.9872`), ['34.123', '140.987'])
}

/** 정의에 없는 필드와 쿼리가 위반으로 남는지 확인한다. 위반 0건을 확인한 뒤에 실행한다 */
async function violations(): Promise<void> {
  const visit = {
    id: uuidv7(),
    source: 'timeline',
    arrived_at: '2024-01-01T00:00:00Z',
    timezone: 'Asia/Tokyo',
  }
  const extra = { visits: [{ ...visit, wifi: 'x', geom: { ...SHINJUKU, label: 'HOME' } }] }
  await api('POST', '/visits:batch', extra, { expect: 400 })
  await api('GET', '/discover/weekend?nights=2', undefined, { expect: 400 })
  await api('GET', '/places?near=1', undefined, { expect: 400 })
  await api('GET', '/areas/visited', undefined, { expect: 400 })
  const failures: string[] = (await mock('stats')).api.validationFailures
  assert.equal(failures.length, 4)
  assert.match(failures[0]!, /visits\[0\]\.wifi.*visits\[0\]\.geom\.label/)
}

const steps = { places, resolve, visits, wishes, zones, discover, areas, review, syncing, timeline }
for (const [name, step] of Object.entries(steps)) {
  await mock('reset', {})
  await step()
  const stats = await mock('stats')
  assert.deepEqual(stats.api.validationFailures, [], `${name}: 정의 위반`)
  assert.deepEqual([stats.ws.invalidOutgoing, stats.ws.invalidIncoming], [[], []])
  console.log(`[smoke] ${name}: 통과, 정의 위반 0건`)
}
await mock('reset', {})
await violations()
console.log('[smoke] violations: 통과, 일부러 만든 위반 4건을 모두 잡음')

const stage4 = ops.filter((o) => o.tags.some((t) => t === 'Places' || t === 'Discover'))
const missing = stage4.filter((o) => !called.has(o.id) && !APP_ONLY.includes(o.id)).map((o) => o.id)
assert.deepEqual(missing, [], '호출하지 않은 경로')
console.log(`[smoke] 경로 ${stage4.length - APP_ONLY.length}종, 요청 ${checks}건`)
process.exit(0)
