import { describe, expect, it, vi } from 'vitest'
import {
  buildTimeline,
  HOME,
  ROUTER_MACS,
  timelineLeaks,
  TIMELINE_VISIT_FIELDS,
  visitBatchProblems,
  WORK,
} from '../../../../e2e/fixtures/timeline'
import { SEED_ZONE } from '../../../../e2e/mock-server/places-seed'
import { countByYear, NO_PROGRESS, planBatches, sendBatches } from './batches'
import { distanceM, parseLatLng, zoneAt } from './geo'
import { dedupKey, parseTimeline, type TimelineSummary, type Zone } from './parse'
import { requestLeaks, type SentRequest } from './requestLeaks'

const SUB = 'mock-sub-seon'
const parse = (text: string, zones: Zone[] = [{ ...SEED_ZONE }]) =>
  parseTimeline(text, { sub: SUB, zones })
const summaryOf = async (segments: unknown[], zones?: Zone[]) => {
  const r = await parse(JSON.stringify({ semanticSegments: segments }), zones)
  expect(r.ok).toBe(true)
  return r as TimelineSummary
}

interface VisitSpec {
  start?: string
  end?: string
  lat?: number
  lng?: number
  placeId?: string
  semanticType?: string
  probability?: unknown
}

/** 적지 않은 값은 아무 조건에도 걸리지 않는 방문의 값이다 */
const visit = ({
  start = '2026-05-01T12:00:00.000+09:00',
  end = '2026-05-01T13:00:00.000+09:00',
  lat = 35.6301,
  lng = 139.7203,
  placeId = 'ChIJ-ok',
  semanticType = 'UNKNOWN',
  probability = 0.8,
}: VisitSpec = {}) => ({
  startTime: start,
  endTime: end,
  startTimeTimezoneUtcOffsetMinutes: 540,
  visit: {
    probability,
    topCandidate: {
      placeId,
      semanticType,
      probability: 0.1,
      placeLocation: { latLng: `${lat}°, ${lng}°` },
    },
  },
})
/** 남북으로 이만큼 떨어진 위도 차이 */
const north = (m: number) => m / 111_195

describe('타임라인 해석', () => {
  it('정상 방문만 남기고 이유별로 센다', async () => {
    const f = buildTimeline()
    const r = (await parse(f.text)) as TimelineSummary
    expect(
      r.visits.map((v) => ({
        google_place_id: v.google_place_id,
        arrived_at: v.arrived_at,
        left_at: v.left_at,
        confidence: v.confidence,
        timezone: v.timezone,
        year: v.year,
      })),
    ).toEqual(f.expected)
    expect(r.duplicates).toBe(f.duplicates)
    expect(r.skipped).toEqual({
      home_work: f.skipped.home + f.skipped.work,
      near_home: f.skipped.near_home,
      private_zone: f.skipped.private_zone,
      short: f.skipped.short,
      unlikely: f.skipped.unlikely,
      broken: f.skipped.broken,
    })
  })

  it('결과에 집, 직장, 공유기, 프로필의 값이 없다', async () => {
    const f = buildTimeline()
    expect(timelineLeaks(f.text).length).toBeGreaterThan(5)
    expect(timelineLeaks(JSON.stringify(await parse(f.text)))).toEqual([])
  })

  it.each<[string, VisitSpec, keyof TimelineSummary['skipped']]>([
    ['끝이 HOME', { semanticType: 'TYPE_HOME' }, 'home_work'],
    ['소문자', { semanticType: 'Inferred Home' }, 'home_work'],
    ['끝이 WORK', { semanticType: 'INFERRED_WORK' }, 'home_work'],
    ['10분 미만', { end: '2026-05-01T12:09:59.999+09:00' }, 'short'],
    ['확률 0.5 미만', { probability: 0.499 }, 'unlikely'],
    ['확률이 글자', { probability: '0.9' }, 'broken'],
    ['확률이 1 초과', { probability: 1.2 }, 'broken'],
    ['없는 날짜', { start: '2026-13-01T12:00:00+09:00' }, 'broken'],
    ['시차가 없는 시각', { start: '2026-05-01T12:00:00' }, 'broken'],
    ['끝이 시작보다 빠름', { end: '2026-05-01T11:00:00+09:00' }, 'broken'],
    ['범위 밖 좌표', { lat: 91 }, 'broken'],
    ['장소 번호 없음', { placeId: ' ' }, 'broken'],
  ])('제외: %s', async (_name, over, reason) => {
    const r = await summaryOf([visit(over)])
    expect(r.visits).toEqual([])
    expect(r.skipped[reason]).toBe(1)
  })

  it('10분과 확률 0.5는 포함한다', async () => {
    const r = await summaryOf([visit({ end: '2026-05-01T12:10:00+09:00', probability: 0.5 })])
    expect(r.visits).toHaveLength(1)
  })

  it('뒤에서 한 번만 집으로 적혀도 앞의 같은 장소와 200m 안의 장소를 뺀다', async () => {
    const r = await summaryOf([
      visit({ placeId: 'A', lat: 35.7, lng: 139.7 }),
      visit({ placeId: 'B', lat: 35.7 + north(190), lng: 139.7 }),
      visit({ placeId: 'C', lat: 35.7 + north(220), lng: 139.7 }),
      // 날짜가 잘못되어도 집의 위치로는 쓴다
      visit({ placeId: 'A', lat: 35.7, lng: 139.7, semanticType: 'HOME', start: 'x' }),
    ])
    expect(r.visits.map((v) => v.google_place_id)).toEqual(['C'])
    expect(r.skipped).toMatchObject({ home_work: 2, near_home: 1 })
  })

  it('기록 제외 구역의 반경을 따른다', async () => {
    const zone = { lat: 35.6301, lng: 139.7203, radius_m: 100 }
    const both = [visit({ lat: zone.lat + north(90) }), visit({ lat: zone.lat + north(110) })]
    expect((await summaryOf(both, [zone])).skipped.private_zone).toBe(1)
    expect((await summaryOf(both, [])).skipped.private_zone).toBe(0)
  })

  it('지원하지 않는 구조와 깨진 파일은 내용 없이 코드로만 알린다', async () => {
    for (const text of ['[]', '{}', 'null', '{"timelineObjects":[]}', '{"semanticSegments":{}}'])
      expect(await parse(text)).toEqual({ ok: false, code: 'unsupported' })
    const broken = `{"semanticSegments": [${HOME.lat}, "${HOME.placeId}"`
    expect(await parse(broken)).toEqual({ ok: false, code: 'unreadable' })
  })

  it('중복 키는 sha256(sub|UTC 시작 시각|장소 번호)이다', async () => {
    const [v] = (await summaryOf([visit()])).visits
    const { createHash } = await import('node:crypto')
    const expected = createHash('sha256')
      .update('mock-sub-seon|2026-05-01T03:00:00.000Z|ChIJ-ok')
      .digest('hex')
    expect(v.dedup_key).toBe(expected)
    expect(await dedupKey('other', v.arrived_at, v.google_place_id)).not.toBe(expected)
  })

  it('연도는 UTC가 아니라 현지 날짜로 정한다', async () => {
    const r = await summaryOf([
      visit({ start: '2026-01-01T00:30:00+09:00', end: '2026-01-01T02:00:00+09:00' }),
    ])
    expect(r.visits[0]).toMatchObject({ year: 2026, arrived_at: '2025-12-31T15:30:00.000Z' })
  })
})

describe('좌표와 시간대', () => {
  it.each([
    ['서울', 37.5665, 126.978, 'Asia/Seoul'],
    ['부산', 35.1796, 129.0756, 'Asia/Seoul'],
    ['제주', 33.4996, 126.5312, 'Asia/Seoul'],
    ['울릉도', 37.4845, 130.9057, 'Asia/Seoul'],
    ['쓰시마', 34.2028, 129.2875, 'Asia/Tokyo'],
    ['후쿠오카', 33.5902, 130.4017, 'Asia/Tokyo'],
    ['마쓰에', 35.4681, 133.0484, 'Asia/Tokyo'],
    ['삿포로', 43.0618, 141.3545, 'Asia/Tokyo'],
    ['왓카나이', 45.4157, 141.673, 'Asia/Tokyo'],
    ['네무로', 43.33, 145.5828, 'Asia/Tokyo'],
    ['이시가키', 24.3448, 124.1572, 'Asia/Tokyo'],
    ['오가사와라', 27.0944, 142.1919, 'Asia/Tokyo'],
    ['타이베이', 25.033, 121.5654, 'Etc/GMT-8'],
    ['블라디보스토크', 43.1155, 131.8855, 'Etc/GMT-8'],
  ])('%s', (_name, lat, lng, timezone) => {
    expect(zoneAt({ lat, lng }, 480).timezone).toBe(timezone)
  })

  it('그 밖의 시차는 부호를 뒤집은 Etc/GMT이고, 모두 쓸 수 있는 이름이다', () => {
    const at = (min: number) => zoneAt({ lat: 0, lng: 0 }, min).timezone
    expect([at(0), at(120), at(-300)]).toEqual(['Etc/GMT', 'Etc/GMT-2', 'Etc/GMT+5'])
    for (let m = -720; m <= 840; m += 15)
      expect(() => new Intl.DateTimeFormat('en', { timeZone: at(m) })).not.toThrow()
  })

  it('좌표의 글자를 읽는다', () => {
    expect(parseLatLng('50.0506312°, 14.3439906°')).toEqual({ lat: 50.0506312, lng: 14.3439906 })
    expect(parseLatLng('-33.9, 151.2')).toEqual({ lat: -33.9, lng: 151.2 })
    for (const bad of ['', '1', '1,2,3', '999°, 999°', 'a, b', null, 3])
      expect(parseLatLng(bad)).toBeNull()
    expect(distanceM({ lat: 35, lng: 139 }, { lat: 36, lng: 139 })).toBeCloseTo(111_195, -2)
  })
})

describe('보내기', () => {
  /** 시험 파일에는 경계값과 외국 방문 4건이 더해진다 */
  const load = async (total: number) =>
    (await parse(buildTimeline({ normal: total - 4 }).text)) as TimelineSummary
  const yearsOf = (r: TimelineSummary) => new Set(countByYear(r.visits).map((c) => c.year))

  it('501건은 500건과 1건으로 나누고 빠지거나 겹치는 방문이 없다', async () => {
    const r = await load(501)
    expect(r.visits).toHaveLength(501)
    const batches = planBatches(r.visits, yearsOf(r))
    expect(batches.map((b) => b.visits.length)).toEqual([500, 1])
    expect(new Set(batches.map((b) => b.key)).size).toBe(2)
    const all = batches.flatMap((b) => b.visits)
    expect(new Set(all.map((v) => v.id)).size).toBe(501)
    expect(all.map((v) => v.dedup_key)).toEqual(r.visits.map((v) => v.dedup_key))
    expect(planBatches(r.visits.slice(0, 500), yearsOf(r))).toHaveLength(1)
  })

  it('고른 연도의 방문만 허용한 필드로 보낸다', async () => {
    const r = await load(10)
    const batches = planBatches(r.visits, new Set([2026]))
    const sent = batches.flatMap((b) => b.visits)
    expect(sent).toHaveLength(r.visits.filter((v) => v.year === 2026).length)
    expect(sent.every((v) => v.state === 'confirmed' && v.arrived_at.startsWith('2026'))).toBe(true)
    expect(Object.keys(sent[0]).sort()).toEqual([...TIMELINE_VISIT_FIELDS].sort())
    const body = JSON.stringify({ visits: batches[0].visits })
    expect(visitBatchProblems(body)).toEqual([])
    expect(timelineLeaks(body)).toEqual([])
    expect(planBatches(r.visits, new Set())).toEqual([])
  })

  it('실패한 묶음부터 같은 키와 본문으로 이어서 보낸다', async () => {
    const r = await load(501)
    const batches = planBatches(r.visits, yearsOf(r))
    const calls: [string, string][] = []
    let fail = true
    const send = async (visits: unknown[], key: string) => {
      calls.push([key, JSON.stringify(visits)])
      if (calls.length === 2 && fail) throw new Error('network')
      return { created: visits.length - 1, duplicates: 1, skipped_private: 0 }
    }
    const first = await sendBatches(batches, NO_PROGRESS, send, () => {})
    expect(first).toMatchObject({ progress: { done: 1, created: 499 }, error: expect.any(Error) })
    fail = false
    const second = await sendBatches(batches, first.progress, send, () => {})
    expect(second).toEqual({
      progress: { done: 2, created: 499, duplicates: 2, skipped_private: 0 },
    })
    expect(calls).toHaveLength(3)
    expect(calls[2]).toEqual(calls[1])
  })

  it('화면을 떠나면 다음 묶음을 보내지 않는다', async () => {
    const r = await load(501)
    const send = vi.fn(async () => ({ created: 0, duplicates: 0, skipped_private: 0 }))
    const stopped = () => send.mock.calls.length > 0
    await sendBatches(planBatches(r.visits, yearsOf(r)), NO_PROGRESS, send, () => {}, stopped)
    expect(send).toHaveBeenCalledTimes(1)
  })
})

describe('유출 검사 함수', () => {
  const bytes = (s: string) => new TextEncoder().encode(s)
  const clean: SentRequest = {
    method: 'POST',
    url: 'http://localhost/api/v1/visits:batch',
    headers: { 'content-type': 'application/json' },
    body: bytes('{"visits":[{"geom":{"lat":35.6201,"lng":139.7013}}]}'),
  }
  const check = (over: Partial<SentRequest>) => requestLeaks({ ...clean, ...over }, timelineLeaks)

  it('깨끗한 요청은 통과한다', () => expect(check({})).toEqual([]))

  it.each<[string, Partial<SentRequest>]>([
    ['본문의 집 좌표', { body: bytes(JSON.stringify({ lat: HOME.lat, lng: HOME.lng })) }],
    ['반올림한 직장 좌표', { body: bytes(WORK.lat.toFixed(3)) }],
    ['본문의 집 장소 번호', { body: bytes(`{"google_place_id":"${HOME.placeId}"}`) }],
    ['본문의 공유기 번호', { body: bytes(ROUTER_MACS[0].toUpperCase()) }],
    ['파일 원본', { body: bytes(buildTimeline().text) }],
    ['프로필 이름', { body: bytes('{"userLocationProfile":{}}') }],
    ['주소의 집 좌표', { url: `http://localhost/map?ll=${HOME.lat}%2C${HOME.lng}` }],
    [
      '주소를 풀어야 보이는 공유기 번호',
      { url: `http://localhost/?m=${encodeURIComponent(ROUTER_MACS[1])}` },
    ],
    ['헤더의 장소 번호', { headers: { 'x-place': WORK.placeId } }],
    [
      'UTF-16 본문의 집 좌표',
      { body: Uint8Array.from([...String(HOME.lat)].flatMap((c) => [c.charCodeAt(0), 0])) },
    ],
  ])('집 정보가 든 요청은 잡는다: %s', (_name, over) => {
    const found = check(over)
    expect(found.length).toBeGreaterThan(0)
    // E2E의 단언과 같은 문장이 실제로 실패한다
    expect(() => expect(found).toEqual([])).toThrow()
  })
})
