import assert from 'node:assert/strict'
import { randomBytes } from 'node:crypto'
import { publicShareProblems, readZip } from './check'
import { scenePng, sha256Hex } from './png'
import type { Rec } from './store'
import { jwt, uuidv7 } from './util'

/**
 * 사진, 업로드, 앨범, 공유, 서버 zip 경로의 계약 검사. `pnpm exec tsx e2e/mock-server/media-smoke.ts`
 * 정의에 있는 경로를 모두 호출했는지와 정의 위반이 0건인지 확인한다. 포트는 `MOCK_PORT`로 바꾼다.
 */
process.env.MOCK_PORT ??= '4972'
const BASE = `http://localhost:${process.env.MOCK_PORT}`
const APP = 'http://localhost:4173'
const { spec } = await import('./main')

const MIB = 1024 ** 2
const called = new Set<string>()
let checks = 0

const ops = Object.entries<Rec>(spec.doc.paths).flatMap(([path, item]) =>
  Object.entries<Rec>(item)
    .filter(([, op]) => op?.operationId)
    .map(([method, op]) => ({
      method: method.toUpperCase(),
      // 정확한 경로가 `{id}`보다 먼저 맞도록 변수의 수로 정렬한다
      vars: path.split('{').length,
      re: new RegExp(`^${path.replace(/\{[^}]+\}/g, '[^/]+')}$`),
      id: op.operationId as string,
      path,
    })),
)
ops.sort((a, b) => a.vars - b.vars)

async function raw(
  method: string,
  path: string,
  body?: unknown,
  { user = 'seon', expect = 0 } = {},
): Promise<Response> {
  const token = jwt({ preferred_username: user, exp: Math.floor(Date.now() / 1000) + 600 })
  const r = await fetch(`${BASE}/api/v1${path}`, {
    method,
    headers: {
      Origin: APP,
      ...(user ? { Authorization: `Bearer ${token}` } : {}),
      ...(body === undefined ? {} : { 'Content-Type': 'application/json' }),
      ...(method === 'GET' || !user ? {} : { 'Idempotency-Key': uuidv7() }),
    },
    body: body === undefined ? undefined : JSON.stringify(body),
  })
  const ok = expect ? r.status === expect : r.ok
  if (!ok) assert.fail(`${method} ${path}: ${r.status} ${(await r.text()).slice(0, 300)}`)
  const pathname = `/api/v1${path.split('?')[0]}`
  const op = ops.find((o) => o.method === method && o.re.test(pathname))
  if (op && r.ok) called.add(op.id)
  checks++
  return r
}
async function api(
  method: string,
  path: string,
  body?: unknown,
  options: { user?: string; expect?: number } = {},
): Promise<any> {
  const text = await (await raw(method, path, body, options)).text()
  return text ? JSON.parse(text) : undefined
}
async function mock(path: string, body?: unknown, expect = 200): Promise<any> {
  const r = await fetch(`${BASE}/__mock/${path}`, {
    method: body === undefined ? 'GET' : 'POST',
    body: body === undefined ? undefined : JSON.stringify(body),
  })
  assert.equal(r.status, expect, path)
  return r.json()
}
async function all(path: string): Promise<Rec[]> {
  const rows: Rec[] = []
  let cursor: string | null = null
  do {
    const sep = path.includes('?') ? '&' : '?'
    const p: Rec = await api('GET', `${path}${sep}limit=100${cursor ? `&cursor=${cursor}` : ''}`)
    rows.push(...p.items)
    cursor = p.nextCursor
  } while (cursor)
  return rows
}
async function until<T>(read: () => Promise<T>, done: (v: T) => boolean): Promise<T> {
  for (let i = 0; i < 100; i++) {
    const v = await read()
    if (done(v)) return v
    await new Promise((r) => setTimeout(r, 50))
  }
  return assert.fail('기다리던 상태가 되지 않았다')
}
const ids = (rows: Rec[]): string[] => rows.map((m) => m.id)
const versioned = (rows: Rec[]) => rows.map(({ id, version }) => ({ id, version }))
const put = (t: Rec, body: Buffer) =>
  fetch(t.url, { method: 'PUT', headers: t.headers, body: new Uint8Array(body) })
const trips = async () => (await mock('ids')).trips as Rec[]
const ongoing = async () => (await trips()).find((t) => t.status === 'ongoing')!.id as string

interface Draft {
  body: Rec
  bytes: Buffer
}
const draft = (bytes: Buffer, mime_type: string, over: Rec = {}): Draft => ({
  bytes,
  body: {
    id: uuidv7(),
    media_id: uuidv7(),
    role: 'original',
    mime_type,
    byte_size: bytes.length,
    sha256_hex: sha256Hex(bytes),
    ...over,
  },
})
const slice = (bytes: Buffer, n: number) => bytes.subarray((n - 1) * 8 * MIB, n * 8 * MIB)
async function sign(id: string, numbers: number[]): Promise<Rec[]> {
  return (await api('POST', `/uploads/${id}/parts:sign`, { numbers })).parts
}
/** 8MiB 이하인 파일을 올린다 */
async function uploadSmall({ body, bytes }: Draft): Promise<Rec> {
  const up = await api('POST', '/uploads', body)
  assert.equal(up.part_size, null)
  assert.equal((await put(up.target, bytes)).status, 200)
  return api('POST', `/uploads/${up.id}/complete`, {})
}

/** 20MiB 동영상: 조각 실패, 403, 다시 서명, 이어 올리기, SHA-256 */
async function resumable(): Promise<void> {
  const tripId = await ongoing()
  const d = draft(randomBytes(20 * MIB), 'video/mp4', {
    trip_id: tripId,
    original_name: '바다.mp4',
  })
  const { id } = d.body
  const up = await api('POST', '/uploads', d.body)
  assert.deepEqual([up.status, up.part_size, up.part_count, up.target], ['open', 8 * MIB, 3, null])
  await api('POST', `/uploads/${id}/parts:sign`, { numbers: [4] }, { expect: 400 })
  await api('POST', `/uploads/${id}/parts:sign`, { numbers: [] }, { expect: 400 })
  const many = Array.from({ length: 101 }, (_, i) => i + 1)
  await api('POST', `/uploads/${id}/parts:sign`, { numbers: many }, { expect: 400 })

  await mock('uploads', { failPart: { number: 1, status: 503 }, expireAtPart: 3, delayMs: 20 })
  const [one, two, three] = await sign(id, [1, 2, 3])
  const origin = { Origin: APP }
  const preflight = await fetch(one!.target.url, { method: 'OPTIONS', headers: origin })
  assert.doesNotMatch(preflight.headers.get('access-control-allow-headers')!, /authorization/i)
  assert.equal((await put(one!.target, slice(d.bytes, 1))).status, 503)
  const sent = await put(one!.target, slice(d.bytes, 1))
  assert.equal(sent.status, 200)
  assert.match(sent.headers.get('etag')!, /^"[0-9a-f]{32}"$/)
  assert.match(sent.headers.get('access-control-expose-headers')!, /ETag/)
  assert.equal((await put(two!.target, slice(d.bytes, 2))).status, 200)
  assert.equal((await put(three!.target, slice(d.bytes, 3))).status, 403)
  await api('POST', `/uploads/${id}/complete`, {}, { expect: 400 })

  // 새로고침한 뒤: 같은 번호로 다시 열면 받은 조각이 보인다
  const again = await api('POST', '/uploads', d.body)
  assert.deepEqual(
    again.uploaded_parts.map((p: Rec) => [p.number, p.byte_size]),
    [1, 2].map((n) => [n, 8 * MIB]),
  )
  assert.deepEqual(await api('GET', `/uploads/${id}`), again)
  await api('GET', `/uploads/${id}`, undefined, { user: 'kkogu', expect: 404 })
  await api('POST', '/uploads', { ...d.body, byte_size: 1 }, { expect: 409 })
  const [rest] = await sign(id, [3])
  assert.equal((await put(rest!.target, Buffer.alloc(5))).status, 400)
  const etag = (await put(rest!.target, slice(d.bytes, 3))).headers.get('etag')
  const parts = [...again.uploaded_parts, { number: 3, etag }].map(({ number, etag }) => ({
    number,
    etag,
  }))
  const wrong = [{ number: 1, etag: '"x"' }]
  await api('POST', `/uploads/${id}/complete`, { parts: wrong }, { expect: 400 })
  const detail = await api('POST', `/uploads/${id}/complete`, { parts })
  assert.deepEqual(
    [detail.original_state, detail.processing_status, detail.media.id, detail.backed_up_at],
    ['stored', 'pending', d.body.media_id, null],
  )
  const stored = await fetch(detail.original_url)
  assert.equal(sha256Hex(Buffer.from(await stored.arrayBuffer())), d.body.sha256_hex)
  assert.match(stored.headers.get('content-disposition')!, /^attachment; filename\*=utf-8''\d{8}_/)
  assert.equal((await api('POST', `/uploads/${id}/complete`, {})).media.id, d.body.media_id)
  await api('DELETE', `/uploads/${id}`, undefined, { expect: 404 })

  const stats = await mock('stats')
  assert.deepEqual(
    stats.parts.map((p: Rec) => [p.number, p.received, p.rejected]),
    [
      [1, 1, 1],
      [2, 1, 0],
      [3, 1, 2],
    ],
  )
  assert.deepEqual(
    stats.uploads.map((u: Rec) => [u.kind, u.sha256Matches, u.size]),
    [['media', true, 20 * MIB]],
  )
}

/** 작은 사진, 중복, 휴지통에서 되살리기, SHA-256 불일치, 취소, 거절, 연결 끊김 */
async function uploadCases(): Promise<void> {
  const tripId = await ongoing()
  const scene = { sky: [1, 2, 3], ground: [4, 5, 6], accent: [7, 8, 9] } as const
  const png = scenePng(64, 48, structuredClone(scene) as never)
  const taken = { taken_at: new Date().toISOString(), taken_tz: 'Asia/Tokyo' }
  const d = draft(png, 'image/png', { trip_id: tripId, face_score: 0.8, ...taken })
  const made = await uploadSmall(d)
  assert.equal(made.media.thumb_sm_url, undefined, '처리 전에는 썸네일이 없다')
  const read = () => api('GET', `/media/${d.body.media_id}`)
  const ready = await until(read, (m) => m.media.ai_status === 'done')
  assert.deepEqual([ready.processing_status, ready.media.width_px], ['ready', 64])
  assert.ok(ready.media.thumb_sm_url && ready.media.day_id)

  const copy = { ...d.body, id: uuidv7(), media_id: uuidv7() }
  const dup = await api('POST', '/uploads', copy)
  assert.deepEqual(
    [dup.existing_media_id, dup.status, dup.part_count],
    [d.body.media_id, 'done', 0],
  )
  await api('GET', `/uploads/${copy.id}`, undefined, { expect: 404 })
  await api('DELETE', `/media/${d.body.media_id}`)
  await api('POST', '/uploads', copy)
  assert.equal((await read()).deleted_at, null, '휴지통의 사진을 되살린다')

  const broken = draft(randomBytes(500), 'image/jpeg', { sha256_hex: 'a'.repeat(64) })
  await uploadSmall(broken)
  const failed = () => api('GET', `/media/${broken.body.media_id}`)
  await until(failed, (m) => m.processing_status === 'failed')

  const big = draft(Buffer.alloc(9 * MIB, 1), 'video/mp4')
  const open = await api('POST', '/uploads', big.body)
  const [first] = await sign(open.id, [1])
  await mock('uploads', { failPart: { number: 1, status: 0 } })
  await assert.rejects(put(first!.target, slice(big.bytes, 1)), '연결이 끊긴다')
  await api('DELETE', `/uploads/${open.id}`)
  assert.equal((await put(first!.target, slice(big.bytes, 1))).status, 404)
  await sign(open.id, [1]).then(
    () => assert.fail('취소한 업로드에 서명했다'),
    () => {},
  )
  assert.deepEqual((await mock('stats')).aborted, [open.id])

  for (const status of [409, 429, 503]) {
    await mock('uploads', { reject: { op: 'create', status } })
    const r = await api('POST', '/uploads', draft(png, 'image/png').body, { expect: status })
    assert.ok(['CONFLICT', 'RATE_LIMITED', 'PROVIDER_UNAVAILABLE'].includes(r.error.code))
  }
  await mock('uploads', { nope: 1 }, 400)
  const limits = [
    { mime_type: 'video/mp4', byte_size: 4096 * MIB + 1 },
    { mime_type: 'image/png', byte_size: 200 * MIB + 1 },
    { mime_type: 'application/pdf' },
    { mime_type: 'image/png', original_skipped: true },
  ]
  for (const over of limits)
    await api('POST', '/uploads', { ...draft(png, '').body, ...over }, { expect: 400 })
  const max = { ...draft(png, 'video/mp4').body, byte_size: 4096 * MIB }
  assert.equal((await api('POST', '/uploads', max)).part_count, 512)
}

/** 동영상: 원본을 보관하지 않음 → 재생본과 포스터 → 나중에 원본 */
async function videoRoles(): Promise<void> {
  const clip = Buffer.from(await (await fetch(`${BASE}/files/seed-clip.webm`)).arrayBuffer())
  const same = draft(clip, 'video/webm', { trip_id: await ongoing() })
  const fresh = await api('POST', '/uploads', same.body)
  assert.equal(fresh.existing_media_id, null, '예시 동영상은 시험 파일과 내용이 다르다')
  await api('DELETE', `/uploads/${fresh.id}`)
  const original = draft(randomBytes(3000), 'video/quicktime', {
    original_skipped: true,
    duration_ms: 25_000,
  })
  const { media_id } = original.body
  const playback = draft(clip, 'video/webm', { media_id, role: 'playback' })
  await api('POST', '/uploads', playback.body, { expect: 400 })
  const skipped = await api('POST', '/uploads', original.body)
  assert.deepEqual([skipped.status, skipped.target], ['done', null])
  const made = await uploadSmall(playback)
  assert.deepEqual([made.original_state, made.original_url], ['skipped', null])
  assert.deepEqual(made.scenes, [{ ms: 0 }, { ms: 10_000 }, { ms: 20_000 }])
  const jpeg = Buffer.from('ffd8ffc0000b0802d0050001011100ffd9', 'hex')
  const withPoster = await uploadSmall(draft(jpeg, 'image/jpeg', { media_id, role: 'poster' }))
  assert.equal(withPoster.media.id, media_id)
  const read = () => api('GET', `/media/${media_id}`)
  const ready = await until(read, (m) => !!m.media.thumb_sm_url)
  assert.deepEqual(
    ready.variants.map((v: Rec) => v.kind),
    ['sm', 'lg', 'poster', 'playback'],
  )
  const late = { ...original.body, original_skipped: false }
  const stored = await uploadSmall({ body: late, bytes: original.bytes })
  assert.equal(stored.original_state, 'stored')

  // 웹에서 올린 동영상은 재생본이 없어 휴대폰의 변환을 기다린다
  const web = await uploadSmall(draft(randomBytes(900), 'video/quicktime'))
  const waiting = await api('GET', '/media?needs_playback=true')
  assert.deepEqual(ids(waiting.items), [web.media.id])
}

/** 5,000장: 결정론, 날짜별 개수, 쪽, 그림 수, 지도, 정리 */
async function library(): Promise<void> {
  const seeded = await mock('media-seed', {})
  assert.equal(seeded.count, 5000)
  const before = await all('/media?from=2024-02-01&to=2024-02-10')
  await mock('reset', {})
  assert.deepEqual(await mock('media-seed', {}), seeded, '같은 옵션이면 결과가 같다')
  const rows = await all('/media?from=2024-02-01&to=2024-02-10')
  assert.deepEqual(rows, before)

  const dates = (await api('GET', '/media/dates?to=2024-12-31')).items
  assert.deepEqual(dates, seeded.dates.toReversed())
  assert.equal(
    dates.reduce((a: number, d: Rec) => a + d.count, 0),
    5000,
  )
  const expected = seeded.dates.filter(
    (d: Rec) => d.date.startsWith('2024-02-0') || d.date === '2024-02-10',
  )
  assert.equal(
    rows.length,
    expected.reduce((a: number, d: Rec) => a + d.count, 0),
  )
  await api('GET', '/media?limit=100')

  // 썸네일 300장을 받아도 그림은 몇십 장이고, 원본은 기록한 SHA-256과 같다
  const sample = (await all('/media?mediaType=photo&to=2024-02-20')).slice(0, 300)
  await Promise.all(sample.map(async (m) => (await fetch(m.thumb_sm_url)).arrayBuffer()))
  const { imageCache } = await mock('stats')
  assert.ok(imageCache < 100, `그림 ${imageCache}장`)
  const clips = (await api('GET', '/media?mediaType=video&limit=100')).items.filter(
    (m: Rec) => m.byte_size < 500_000_000,
  )
  for (const m of [...sample.slice(0, 20), ...clips.slice(0, 5)]) {
    const bytes = Buffer.from(await (await fetch(m.original_url)).arrayBuffer())
    assert.deepEqual([sha256Hex(bytes), bytes.length], [m.sha256_hex, m.byte_size])
  }

  const found = await api('GET', `/media?q=${encodeURIComponent('아사쿠사 골목')}&limit=10`)
  const scene = found.items.find((m: Rec) => m.media_type === 'video')
  assert.equal(scene.match_ms, 1000)
  assert.equal(found.items[0].match_ms, 1000, '두 단어가 모두 맞은 장면이 먼저이다')

  const world = '-180,-85,180,85'
  const wide = (await api('GET', `/media/map?bbox=${world}&zoom=3&to=2024-12-31`)).items
  const near = (await api('GET', `/media/map?bbox=139,35,140,36&zoom=12&to=2024-12-31`)).items
  const count = (items: Rec[]) => items.reduce((a, c) => a + c.count, 0)
  assert.equal(count(wide), 5000)
  assert.ok(wide.length < near.length && count(near) < 5000)
  for (const q of ['bbox=1,2,3&zoom=3', 'bbox=10,0,5,5&zoom=3', `bbox=${world}&zoom=99`])
    await api('GET', `/media/map?${q}`, undefined, { expect: 400 })

  const groups = await all('/media/cleanup')
  const kinds = new Set(groups.map((g) => g.kind))
  assert.deepEqual([...kinds], ['burst', 'duplicate', 'blurry', 'large_video'])
  const listed = groups.flatMap((g) => g.media_ids as string[])
  assert.equal(new Set(listed).size, listed.length, '사진은 묶음 하나에만 있다')
  for (const g of groups) assert.deepEqual(ids(g.items), g.media_ids)

  const burst = groups.find((g) => g.kind === 'burst' && g.items.length === 3)!
  const other = burst.items.find((m: Rec) => !m.is_group_primary)
  await api('POST', '/media:batch', { action: 'set_primary', items: versioned([other]) })
  const detail = await api('GET', `/media/${other.id}`)
  assert.deepEqual([detail.media.is_group_primary, detail.media.primary_locked], [true, true])
  assert.equal(detail.burst.length, 3)

  // 큰 동영상 3개(900MB씩)는 2GB에서 나뉜다
  const large = groups.find((g) => g.kind === 'large_video')!.media_ids
  const zips = (await api('POST', '/downloads', { media_ids: large })).items
  assert.deepEqual(
    zips.map((z: Rec) => z.item_count),
    [2, 1],
  )
}

/** 휴지통, 일괄 처리, 앨범 순서, 동기화 */
async function trashAndAlbums(): Promise<void> {
  const tripId = await ongoing()
  const photos = (await all(`/media?tripId=${tripId}&mediaType=photo`)).slice(0, 4)
  const [a, b, c, d] = photos as [Rec, Rec, Rec, Rec]
  const albumId = uuidv7()
  const from = (await api('GET', '/sync/changes?from=now')).nextCursor
  const body = { id: albumId, title: ' 가을 ', trip_id: tripId, media_ids: ids([c, a, b]) }
  const album = await api('POST', '/albums', body)
  assert.deepEqual([album.title, album.media_ids, album.item_count], ['가을', ids([c, a, b]), 3])
  assert.equal(album.cover_url, c.thumb_sm_url)
  const edit = (change: Rec, expect = 200) =>
    api('PUT', `/albums/${albumId}/items`, change, { expect })
  await edit({ version: 9, add: [d.id] }, 409)
  await edit({ version: 1, order: ids([a, b]) }, 400)
  const sorted = await edit({ version: 1, add: [d.id], remove: [b.id], order: ids([d, a, c]) })
  assert.deepEqual(sorted.media_ids, ids([d, a, c]))
  assert.deepEqual(ids((await api('GET', `/media?albumId=${albumId}`)).items), ids([d, a, c]))
  const covered = await api('PATCH', `/albums/${albumId}`, { version: 2, cover_media_id: a.id })
  assert.equal(covered.cover_url, a.thumb_sm_url)

  await api('DELETE', `/media/${a.id}`)
  await api('DELETE', `/media/${a.id}`, undefined, { expect: 404 })
  const [thin] = (await api('GET', `/albums?trip=${tripId}`)).items
  assert.deepEqual([thin.media_ids, thin.cover_media_id], [ids([d, c]), null])
  assert.ok(!ids(await all('/media')).includes(a.id))
  const [trashed] = (await api('GET', '/media?deleted=true')).items
  assert.ok(trashed.id === a.id && trashed.deleted_at)
  assert.equal((await api('GET', '/media/dates?deleted=true')).items[0].count, 1)
  const changes = (await api('GET', `/sync/changes?cursor=${from}`)).changes as Rec[]
  assert.ok(changes.some((x) => x.entity === 'media' && x.id === a.id && x.op === 'delete'))
  assert.ok(changes.some((x) => x.entity === 'album' && x.data.item_count === 2))

  const stale = { id: a.id, version: 1 }
  const ghost = { id: uuidv7(), version: 1 }
  const conflict = await api('POST', '/media:batch', { action: 'restore', items: [stale, ghost] })
  assert.deepEqual(conflict, {
    succeeded: [],
    conflicts: [{ ...stale, version: trashed.version, conflict_reason: 'version' }],
    missing: [ghost.id],
  })
  await api('POST', '/media:batch', { action: 'restore', items: versioned([trashed]) })
  const [back] = (await api('GET', '/albums')).items
  assert.deepEqual(back.media_ids, ids([d, a, c]), '되살리면 원래 자리에 나온다')

  const target = (await trips()).find((t) => t.status === 'planning')!.id
  const now = (await api('GET', `/media/${d.id}`)).media
  const moved = { action: 'set_trip', trip_id: target, items: versioned([now]) }
  assert.deepEqual((await api('POST', '/media:batch', moved)).succeeded, [d.id])
  const bytes = Buffer.from(await (await fetch(d.original_url)).arrayBuffer())
  const twin = await uploadSmall(draft(bytes, 'image/png', { trip_id: tripId }))
  const items = versioned([(await api('GET', `/media/${twin.media.id}`)).media])
  await until(
    () => api('GET', `/media/${twin.media.id}`),
    (m) => m.media.ai_status === 'done',
  )
  items[0]!.version = (await api('GET', `/media/${twin.media.id}`)).media.version
  const twice = await api('POST', '/media:batch', { action: 'set_trip', trip_id: target, items })
  assert.equal(twice.conflicts[0].conflict_reason, 'duplicate')
  const many = Array.from({ length: 501 }, () => ghost)
  await api('POST', '/media:batch', { action: 'trash', items: many }, { expect: 400 })
  await api('DELETE', `/albums/${albumId}`)
  assert.equal((await api('GET', '/albums')).items.length, 0)
}

/** 공유: 주소는 한 번만, 404와 헤더, 비밀 값, 429 */
async function shares(): Promise<void> {
  const tripId = await ongoing()
  const media = await all(`/media?tripId=${tripId}`)
  const receipt = media.find((m) => m.media_type === 'photo')!
  const paid = (await api('GET', `/ledger/transactions?trip=${tripId}&limit=1`)).items[0]
  const link = { version: paid.version, media_ids: [receipt.id] }
  await api('PATCH', `/ledger/transactions/${paid.id}`, link)
  assert.deepEqual((await api('GET', `/media/${receipt.id}`)).transaction_ids, [paid.id])

  const body = { id: uuidv7(), kind: 'trip', trip_id: tripId, title: '가을 여행' }
  await api('POST', '/shares', { ...body, expires_in_days: 91 }, { expect: 400 })
  await api('POST', '/shares', { ...body, album_id: uuidv7() }, { expect: 400 })
  const made = await api('POST', '/shares', { ...body, include_plan: true, allow_original: true })
  assert.match(made.url, /^http:\/\/localhost:4173\/s\/[\w-]{43}$/)
  const days = (Date.parse(made.expires_at) - Date.parse(made.created_at)) / 86_400_000
  assert.equal(Math.round(days), 14)
  assert.equal((await api('POST', '/shares', body)).url, undefined, '다시 요청해도 주소는 없다')
  const token = made.url.split('/').at(-1)
  const listText = await (await raw('GET', '/shares')).text()
  assert.ok(!listText.includes(token) && !listText.includes('"url"'))

  const open = (t: string, expect = 200) => {
    return raw('GET', `/public/shares/${t}`, undefined, { user: '', expect })
  }
  const secured = (r: Response) => {
    assert.equal(r.headers.get('x-robots-tag'), 'noindex, nofollow')
    assert.equal(r.headers.get('referrer-policy'), 'no-referrer')
    assert.equal(r.headers.get('cache-control'), 'private, no-store')
  }
  const shown = await open(token)
  secured(shown)
  const text = await shown.text()
  const cards = await all(`/trips/${tripId}/cards`)
  const secrets = [
    ...media.flatMap((m) => [m.sha256_hex, m.original_name, m.ai_caption, m.uploader_sub]),
    ...media.flatMap((m) => (m.geom ? [String(m.geom.lat), String(m.geom.lng)] : [])),
    ...cards.flatMap((c) => [c.booking_ref, c.address, c.category === 'lodging' ? c.title : '']),
    ...['KE2111', 'GB-88213', 'WF-20931', '신주쿠 그랑벨 호텔', '하코네 유모토 료칸', '128000'],
    ...[tripId, receipt.id, paid.id],
  ]
    // 카드 제목은 「일정 포함」으로 공개하므로 같은 글자가 든 사진 설명은 비교하지 않는다
    .filter((x) => x && !cards.some((c) => c.category !== 'lodging' && c.title.includes(x)))
  assert.deepEqual(publicShareProblems(text, secrets), [])
  assert.equal(publicShareProblems(text, ['가을 여행']).length, 1, '검사 함수가 값을 찾는다')
  const share = JSON.parse(text)
  const vouchers = media.filter((m) => m.media_type === 'voucher').length
  assert.equal(share.items.length, media.length - vouchers - 1)
  assert.ok(share.days.flatMap((d: Rec) => d.cards).includes('시부야 스카이 전망'))
  const video = share.items.find((m: Rec) => m.kind === 'video')
  assert.equal(video.original_url, null)
  assert.ok(share.items.some((m: Rec) => m.kind === 'photo' && m.original_url))
  const urls = share.items.flatMap((m: Rec) => [m.thumb_url, m.view_url, m.original_url ?? []])
  for (const url of urls.flat()) assert.equal((await fetch(url)).status, 200, url)
  await mock('share-expire', { urls: true })
  assert.equal((await fetch(video.view_url)).status, 403)
  assert.equal((await open(`${token}?limit=3`).then((r) => r.json())).nextCursor, '3')

  await mock('share-limit', { remaining: 1 })
  await open(token)
  secured(await open(token, 429))
  await mock('share-limit', { remaining: null })
  const views = (await api('GET', '/shares')).items[0].view_count
  assert.equal(views, 3, '429는 조회 수에 들어가지 않는다')

  const gone = [await open('x'.repeat(43), 404)]
  await api('DELETE', `/shares/${made.id}`)
  gone.push(await open(token, 404))
  const second = await api('POST', '/shares', { ...body, id: uuidv7() })
  const secondToken = second.url.split('/').at(-1)
  assert.equal((await (await open(secondToken)).json()).days.length, 0, '일정은 켰을 때만')
  await mock('share-expire', { id: second.id })
  gone.push(await open(secondToken, 404))
  for (const r of gone) secured(r)
  const messages = await Promise.all(gone.map(async (r) => (await r.json()).error.message))
  assert.equal(new Set(messages).size, 1, '이유를 구별할 수 없다')
  assert.equal((await mock('stats')).api.publicWithAuth, 0)
}

/** 서버 zip: 이름, 내용, 같은 이름, 나누기, 만료 */
async function zips(): Promise<void> {
  const tripId = await ongoing()
  const taken = { taken_at: '2026-12-31T15:04:05Z', taken_tz: 'Asia/Tokyo' }
  const base = { trip_id: tripId, original_name: '바다/사진.PNG', ...taken }
  const files = [1, 2].map((n) =>
    draft(
      scenePng(40, 40, { sky: [n, 0, 0], ground: [0, 0, 0], accent: [0, 0, 0] }),
      'image/png',
      base,
    ),
  )
  for (const f of files) await uploadSmall(f)
  const get = (url: string, expect = 200) =>
    raw('GET', url.slice(`${BASE}/api/v1`.length), undefined, { user: '', expect })

  const made = await api('POST', '/downloads', { trip_id: tripId })
  assert.deepEqual([made.items.length, made.skipped_count], [1, 0])
  const r = await get(made.items[0].url)
  assert.equal(r.headers.get('content-type'), 'application/zip')
  assert.equal(r.headers.get('x-robots-tag'), 'noindex, nofollow')
  assert.equal(r.headers.get('cache-control'), 'private, no-store')
  assert.equal(r.headers.get('referrer-policy'), 'no-referrer')
  assert.match(r.headers.get('content-disposition')!, /\.zip$/)
  const entries = readZip(Buffer.from(await r.arrayBuffer()))
  assert.equal(entries.length, made.items[0].item_count)
  for (const e of entries) assert.match(e.name, /^\d{8}_\d{6}_./)
  const names = entries.map((e) => e.name)
  assert.ok(names.includes('20270101_000405_바다사진.PNG'), names.join())
  assert.ok(names.includes('20270101_000405_바다사진_2.PNG'), names.join())
  // 여행의 zip에는 예약 바우처를 넣지 않는다
  const inTrip = await all(`/media?tripId=${tripId}`)
  assert.ok(inTrip.some((m) => m.media_type === 'voucher'))
  const hashes = inTrip.filter((m) => m.media_type !== 'voucher').map((m) => m.sha256_hex)
  assert.deepEqual(entries.map((e) => e.sha256).sort(), hashes.sort())

  await mock('downloads', { maxBytes: 20_000 })
  const split = (await api('POST', '/downloads', { trip_id: tripId })).items
  assert.ok(split.length > 1)
  const seen: string[] = []
  for (const f of split) {
    const part = readZip(Buffer.from(await (await get(f.url)).arrayBuffer()))
    assert.equal(part.length, f.item_count)
    seen.push(...part.map((e) => e.sha256))
  }
  assert.deepEqual(seen.sort(), hashes)
  await mock('downloads', { expire: true })
  const gone = await get(split[0].url, 404)
  assert.equal(gone.headers.get('x-robots-tag'), 'noindex, nofollow')
  const { downloads } = await mock('stats')
  assert.ok(downloads.length === split.length + 1 && downloads.every((d: Rec) => d.completed))
  await api('POST', '/downloads', {}, { expect: 400 })
  const both = { trip_id: tripId, media_ids: [] }
  await api('POST', '/downloads', both, { expect: 400 })

  // 독립된 도구로 확인할 수 있게 파일로 남긴다
  if (process.env.SMOKE_ZIP) {
    const { writeFileSync } = await import('node:fs')
    await mock('downloads', { maxBytes: 2 * 1024 ** 3 })
    const [f] = (await api('POST', '/downloads', { trip_id: tripId })).items
    writeFileSync(process.env.SMOKE_ZIP, Buffer.from(await (await get(f.url)).arrayBuffer()))
  }
}

const steps = { resumable, uploadCases, videoRoles, library, trashAndAlbums, shares, zips }
for (const [name, step] of Object.entries(steps)) {
  await mock('reset', {})
  const started = Date.now()
  await step()
  const stats = await mock('stats')
  assert.deepEqual(stats.api.validationFailures, [], `${name}: 정의 위반`)
  assert.deepEqual([stats.ws.invalidOutgoing, stats.ws.invalidIncoming], [[], []])
  console.log(`[media-smoke] ${name}: 통과, 정의 위반 0건 (${Date.now() - started}ms)`)
}

// 정의에 없는 쿼리와 100을 넘는 limit은 400이고 위반으로 남는다
await mock('reset', {})
await api('GET', '/media?limit=101', undefined, { expect: 400 })
await api('GET', '/albums?limit=101', undefined, { expect: 400 })
await api('GET', '/media?album=1', undefined, { expect: 400 })
assert.equal((await mock('stats')).api.validationFailures.length, 3)
console.log('[media-smoke] limit=101과 정의에 없는 쿼리: 400')

const PATHS = /^\/api\/v1\/(uploads|albums|shares|downloads|public|media)([/:]|$)/
const stage5 = ops.filter((o) => PATHS.test(o.path))
const missing = stage5.filter((o) => !called.has(o.id)).map((o) => o.id)
assert.deepEqual(missing, ['patchMedia'], '호출하지 않은 경로')
const rss = Math.round(process.memoryUsage().rss / MIB)
console.log(`[media-smoke] 경로 ${stage5.length - 1}종, 요청 ${checks}건, 메모리 ${rss}MiB`)
process.exit(0)
