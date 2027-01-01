import { SEED_GOOGLE_PLACE_ID, SEED_ZONE } from '../mock-server/places-seed'

/**
 * Google 지도 타임라인(`Timeline.json`, 안드로이드 내보내기)의 시험 파일과 유출 검사.
 * 집, 직장, 구역의 좌표는 바다 위의 지어낸 값이고 장소 번호와 공유기 번호도 지어냈다.
 */

interface Point {
  lat: number
  lng: number
}
export const HOME = { lat: 34.1234, lng: 140.9872, placeId: 'ChIJmock-timeline-home' } as const
export const WORK = { lat: 34.2341, lng: 140.8764, placeId: 'ChIJmock-timeline-work' } as const
/** 집에서 약 100m 떨어진, 집으로 표시되지 않은 장소 */
const NEAR_HOME = { lat: 34.1243, lng: 140.9872, placeId: 'ChIJmock-near-home' } as const
/** 파일에서 꺼내면 안 되는 무선 공유기 번호 */
export const ROUTER_MACS = ['02:00:5e:10:00:01', '02:00:5e:10:00:02'] as const
const ROUTER_NUMBERS = ['2199024304129', '2199024304130'] as const

export type Skip = 'home' | 'work' | 'near_home' | 'private_zone' | 'short' | 'unlikely' | 'broken'

/** 서버로 보내야 하는 방문. 시각은 UTC이다 */
export interface ExpectedVisit {
  google_place_id: string
  arrived_at: string
  left_at: string
  confidence: number
  timezone: string
  year: number
}

export interface TimelineFixture {
  /** 파일의 내용 */
  text: string
  /** 중복을 뺀 정상 방문 */
  expected: ExpectedVisit[]
  /** `expected`에 이미 있는 방문을 한 번 더 적은 수 */
  duplicates: number
  /** 이유별로 빠져야 하는 방문의 수 */
  skipped: Record<Skip, number>
}

const OFFSET_JP = 540
const latLng = (p: Point) => `${p.lat.toFixed(7)}°, ${p.lng.toFixed(7)}°`

/** 파일의 시각은 현지 시각에 시차를 붙인 형식이다 */
function local(utcMs: number, offset: number): string {
  const sign = offset < 0 ? '-' : '+'
  const abs = Math.abs(offset)
  const hhmm = [Math.floor(abs / 60), abs % 60].map((n) => String(n).padStart(2, '0')).join(':')
  return `${new Date(utcMs + offset * 60_000).toISOString().slice(0, -1)}${sign}${hhmm}`
}

interface VisitSpec extends Point {
  placeId: string
  /** UTC */
  start: string
  minutes: number
  probability?: number
  semanticType?: string
  offset?: number
}

function segment(v: VisitSpec) {
  const start = Date.parse(v.start)
  const offset = v.offset ?? OFFSET_JP
  return {
    startTime: local(start, offset),
    endTime: local(start + v.minutes * 60_000, offset),
    startTimeTimezoneUtcOffsetMinutes: offset,
    endTimeTimezoneUtcOffsetMinutes: offset,
    visit: {
      hierarchyLevel: 0,
      probability: v.probability ?? 0.85,
      topCandidate: {
        placeId: v.placeId,
        semanticType: v.semanticType ?? 'UNKNOWN',
        // 장소 후보의 값이며 방문의 확률이 아니다. 이 값을 쓰면 정상 방문도 빠진다
        probability: 0.31,
        placeLocation: { latLng: latLng(v) },
      },
    },
  }
}

/** 도쿄 안의 지어낸 지점. 집, 직장, 구역의 소수점 셋째 자리와 겹치지 않는다 */
const spot = (i: number): Point & { placeId: string } => ({
  lat: 35.6201 + (i % 40) * 0.0021,
  lng: 139.7013 + (i % 37) * 0.0019,
  placeId: `ChIJmock-spot-${String(i).padStart(4, '0')}`,
})

/**
 * 시험 파일을 만든다. `normal`은 2025년과 2026년에 번갈아 넣는 일반 방문의 수이고,
 * 경계값과 외국 방문 4건이 더해진다. 501건을 넘기면 두 묶음으로 나눠 보내는지 시험할 수 있다.
 */
export function buildTimeline({ normal = 6 }: { normal?: number } = {}): TimelineFixture {
  const good: VisitSpec[] = Array.from({ length: normal }, (_, i) => ({
    ...spot(i),
    start: new Date(
      Date.UTC(i % 2 ? 2026 : 2025, 2, 1, 3) + Math.floor(i / 2) * 12 * 3_600_000,
    ).toISOString(),
    minutes: 45 + (i % 5) * 10,
  }))
  good.push(
    // 저장된 「食堂みなと」와 장소 번호가 같다
    {
      lat: 35.6921,
      lng: 139.704,
      placeId: SEED_GOOGLE_PLACE_ID,
      start: '2025-01-18T03:10:00.000Z',
      minutes: 50,
    },
    // 10분과 0.5는 포함한다
    { ...spot(901), start: '2025-01-19T03:00:00.000Z', minutes: 10 },
    { ...spot(902), start: '2025-01-20T03:00:00.000Z', minutes: 30, probability: 0.5 },
    // 일본과 한국이 아니면 파일의 시차로 시간대를 정한다
    {
      lat: 48.2011,
      lng: 2.3017,
      placeId: 'ChIJmock-abroad-0001',
      start: '2025-06-10T09:30:00.000Z',
      minutes: 80,
      offset: 120,
    },
  )
  const expected = good.map((v) => ({
    google_place_id: v.placeId,
    arrived_at: v.start,
    left_at: new Date(Date.parse(v.start) + v.minutes * 60_000).toISOString(),
    confidence: v.probability ?? 0.85,
    timezone: v.offset === 120 ? 'Etc/GMT-2' : 'Asia/Tokyo',
    year: Number(v.start.slice(0, 4)),
  }))

  const at = (day: number, hour = 12) => new Date(Date.UTC(2025, 7, day, hour)).toISOString()
  const long = { minutes: 480 }
  const bad: Record<Exclude<Skip, 'broken'>, VisitSpec[]> = {
    // 한 번이라도 집으로 표시된 장소는 UNKNOWN으로 적힌 방문도 뺀다
    home: [
      { ...HOME, ...long, start: at(1), semanticType: 'INFERRED_HOME' },
      { ...HOME, ...long, start: at(2), semanticType: 'HOME' },
      { ...HOME, ...long, start: at(3), semanticType: 'UNKNOWN' },
    ],
    work: [
      { ...WORK, ...long, start: at(1, 1), semanticType: 'INFERRED_WORK' },
      { ...WORK, ...long, start: at(2, 1), semanticType: 'WORK' },
    ],
    near_home: [{ ...NEAR_HOME, start: at(4), minutes: 40 }],
    private_zone: [{ ...SEED_ZONE, placeId: 'ChIJmock-in-zone', start: at(5), minutes: 40 }],
    short: [{ ...spot(911), start: at(6), minutes: 9 + 59 / 60 }],
    unlikely: [{ ...spot(912), start: at(7), minutes: 40, probability: 0.49 }],
  }
  const sample = (day: number) =>
    segment({ ...spot(920 + day), start: at(10 + day), minutes: 40 }) as Record<string, any>
  const [noDate, noPoint, noCandidate] = [sample(1), sample(2), sample(3)] as const
  noDate!.startTime = '날짜 아님'
  noPoint!.visit.topCandidate.placeLocation.latLng = '999°, 999°'
  delete noCandidate!.visit.topCandidate
  const broken = [noDate, noPoint, noCandidate]

  const repeated = good[0]!
  const semanticSegments = [
    ...[...good, ...Object.values(bad).flat()].map(segment),
    ...broken,
    segment(repeated),
    // 방문이 아닌 구간. 집을 지나는 경로가 들어 있다
    {
      startTime: local(Date.parse(at(1, 22)), OFFSET_JP),
      endTime: local(Date.parse(at(1, 23)), OFFSET_JP),
      timelinePath: [
        { point: latLng(HOME), time: local(Date.parse(at(1, 22)), OFFSET_JP) },
        { point: latLng(WORK), time: local(Date.parse(at(1, 23)), OFFSET_JP) },
      ],
    },
    {
      startTime: local(Date.parse(at(1, 22)), OFFSET_JP),
      endTime: local(Date.parse(at(1, 23)), OFFSET_JP),
      activity: {
        start: { latLng: latLng(HOME) },
        end: { latLng: latLng(WORK) },
        distanceMeters: 15_900,
        topCandidate: { type: 'IN_TRAIN', probability: 0.9 },
      },
    },
  ]
  const text = JSON.stringify({
    semanticSegments,
    rawSignals: [
      {
        position: {
          LatLng: latLng(HOME),
          accuracyMeters: 12,
          source: 'WIFI',
          timestamp: local(Date.parse(at(1)), OFFSET_JP),
        },
      },
      {
        wifiScan: {
          deliveryTime: local(Date.parse(at(1)), OFFSET_JP),
          devicesRecords: ROUTER_MACS.map((bssid, i) => ({
            mac: ROUTER_NUMBERS[i],
            bssid,
            rawRssi: -40 - i,
          })),
        },
      },
    ],
    userLocationProfile: {
      frequentPlaces: [
        { placeId: HOME.placeId, placeLocation: latLng(HOME), label: 'HOME' },
        { placeId: WORK.placeId, placeLocation: latLng(WORK), label: 'WORK' },
      ],
    },
  })
  return {
    text,
    expected,
    duplicates: 1,
    skipped: {
      home: bad.home.length,
      work: bad.work.length,
      near_home: 1,
      private_zone: 1,
      short: 1,
      unlikely: 1,
      broken: broken.length,
    },
  }
}

/** `setInputFiles`에 그대로 넘긴다 */
export const timelineFile = (fixture: TimelineFixture) => ({
  name: 'Timeline.json',
  mimeType: 'application/json',
  buffer: Buffer.from(fixture.text, 'utf8'),
})

// ───────── 유출 검사 ─────────

/** 소수점 셋째 자리까지의 글자. 잘라 낸 값과 반올림한 값이 다르면 둘 다 찾는다 */
const digits = (n: number) => [(Math.trunc(n * 1000) / 1000).toFixed(3), n.toFixed(3)]

const SECRETS: readonly string[] = [
  ...new Set([
    ...[HOME, WORK, NEAR_HOME, SEED_ZONE].flatMap((p) => [...digits(p.lat), ...digits(p.lng)]),
    HOME.placeId,
    WORK.placeId,
    NEAR_HOME.placeId,
    'ChIJmock-in-zone',
    ...ROUTER_MACS,
    ...ROUTER_NUMBERS,
    'rawSignals',
    'userLocationProfile',
    'semanticSegments',
  ]),
]

/** 요청의 주소, 헤더, 본문에서 보내면 안 되는 값을 찾는다. 빈 배열이면 깨끗하다 */
export function timelineLeaks(text: string): string[] {
  let decoded = text
  try {
    decoded = decodeURIComponent(text)
  } catch {
    // 주소 형식이 아닌 본문에는 `%`가 그대로 들어 있을 수 있다
  }
  const all = `${text}\n${decoded}`.toLowerCase()
  return SECRETS.filter((s) => all.includes(s.toLowerCase()))
}

/** 타임라인 가져오기가 보낼 수 있는 필드. 정의에 있더라도 여기에 없으면 보내지 않는다 */
export const TIMELINE_VISIT_FIELDS = [
  'id',
  'source',
  'state',
  'arrived_at',
  'left_at',
  'timezone',
  'geom',
  'google_place_id',
  'confidence',
  'dedup_key',
] as const

/** `/visits:batch` 본문의 원문을 허용 목록과 비교한다. 빈 배열이면 통과이다 */
export function visitBatchProblems(raw: string): string[] {
  let body: unknown
  try {
    body = JSON.parse(raw)
  } catch {
    return ['JSON이 아님']
  }
  const extra = (value: unknown, allowed: readonly string[], at: string): string[] =>
    value && typeof value === 'object' && !Array.isArray(value)
      ? Object.keys(value)
          .filter((k) => !allowed.includes(k))
          .map((k) => `${at}${k}: 허용하지 않은 필드`)
      : [`${at || '본문'}: 객체가 아님`]
  const problems = extra(body, ['visits'], '')
  const visits = (body as { visits?: unknown } | null)?.visits
  if (!Array.isArray(visits)) return [...problems, 'visits: 배열이 아님']
  if (visits.length > 500) problems.push(`visits: 500건을 넘음(${visits.length}건)`)
  visits.forEach((v, i) => {
    const at = `visits[${i}].`
    problems.push(...extra(v, TIMELINE_VISIT_FIELDS, at))
    if (v?.geom != null) problems.push(...extra(v.geom, ['lat', 'lng'], `${at}geom.`))
    if (v?.source !== 'timeline') problems.push(`${at}source: timeline이 아님`)
  })
  return problems
}
