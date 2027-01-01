import { distanceM, parseLatLng, zoneAt, type Point } from './geo'

/**
 * Google 지도 타임라인(`Timeline.json`, 안드로이드 내보내기)에서 보낼 방문만 고른다.
 * Worker 안에서 실행한다. 집과 직장의 좌표와 장소 번호는 비교에만 쓰고 결과와 오류에 넣지 않는다.
 */

/** 집과 직장에서 이 거리 안의 방문은 장소 번호가 달라도 뺀다 */
const HOME_RADIUS_M = 200
const MIN_STAY_MS = 10 * 60_000
const MIN_PROBABILITY = 0.5

export interface Zone extends Point {
  radius_m: number
}

export interface TimelineVisit {
  google_place_id: string
  /** UTC ISO */
  arrived_at: string
  left_at: string
  timezone: string
  geom: Point
  confidence: number
  dedup_key: string
  /** 현지 날짜의 연도 */
  year: number
}

export const SKIP_REASONS = [
  'home_work',
  'near_home',
  'private_zone',
  'short',
  'unlikely',
  'broken',
] as const
export type SkipReason = (typeof SKIP_REASONS)[number]

export interface TimelineSummary {
  ok: true
  visits: TimelineVisit[]
  skipped: Record<SkipReason, number>
  /** 파일 안에서 같은 방문을 다시 적은 수 */
  duplicates: number
}
/** 이유는 코드로만 알린다. `JSON.parse`의 오류 문구에는 파일의 내용이 들어 있을 수 있다 */
export type TimelineResult = TimelineSummary | { ok: false; code: 'unreadable' | 'unsupported' }

type Json = Record<string, unknown>
const isObject = (v: unknown): v is Json => typeof v === 'object' && v !== null && !Array.isArray(v)
const asObject = (v: unknown): Json => (isObject(v) ? v : {})

/** 방문 한 건에서 꺼내는 값. 이 밖의 값은 읽지 않는다 */
interface RawVisit {
  start: unknown
  end: unknown
  offset: unknown
  probability: unknown
  placeId: string | null
  semanticType: string
  point: Point | null
}

function readVisit(segment: Json, visit: Json): RawVisit {
  const top = asObject(visit.topCandidate)
  return {
    start: segment.startTime,
    end: segment.endTime,
    offset: segment.startTimeTimezoneUtcOffsetMinutes,
    probability: visit.probability,
    placeId: typeof top.placeId === 'string' && top.placeId.trim() ? top.placeId.trim() : null,
    semanticType: typeof top.semanticType === 'string' ? top.semanticType.trim() : '',
    point: parseLatLng(asObject(top.placeLocation).latLng),
  }
}

/** `semanticSegments[].visit`만 꺼낸다. 함수가 끝나면 `rawSignals`와 `userLocationProfile`을 가리키는 값이 남지 않는다 */
function readVisits(text: string): RawVisit[] | 'unreadable' | 'unsupported' {
  let root: unknown
  try {
    root = JSON.parse(text)
  } catch {
    return 'unreadable'
  }
  if (!isObject(root) || !Array.isArray(root.semanticSegments)) return 'unsupported'
  const visits: RawVisit[] = []
  for (const segment of root.semanticSegments as unknown[])
    if (isObject(segment) && isObject(segment.visit)) visits.push(readVisit(segment, segment.visit))
  return visits
}

/** `INFERRED_HOME`, `WORK` 등. 공식 목록이 없어 끝 글자로 찾는다 */
const isHomeOrWork = (v: RawVisit) => /(HOME|WORK)$/i.test(v.semanticType)

/** 시차가 없는 시각은 어느 나라의 시각인지 알 수 없으므로 받지 않는다 */
const TIME = /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}(?::\d{2}(?:\.\d+)?)?(Z|[+-]\d{2}:\d{2})$/

function readTime(value: unknown): { ms: number; offsetMin: number } | null {
  const m = typeof value === 'string' ? TIME.exec(value) : null
  const ms = m ? Date.parse(value as string) : NaN
  if (!m || Number.isNaN(ms)) return null
  const [h, min] = m[1] === 'Z' ? [0, 0] : m[1].slice(1).split(':').map(Number)
  return { ms, offsetMin: (m[1].startsWith('-') ? -1 : 1) * (h * 60 + min) }
}

/** 소수점 다섯째 자리(약 1m)까지만 보낸다 */
const round = (n: number) => Math.round(n * 1e5) / 1e5

async function sha256(text: string): Promise<string> {
  const digest = await crypto.subtle.digest('SHA-256', new TextEncoder().encode(text))
  return Array.from(new Uint8Array(digest), (b) => b.toString(16).padStart(2, '0')).join('')
}

/** 같은 사람이 같은 파일을 다시 가져와도 같은 값이다 */
export const dedupKey = (sub: string, arrivedAt: string, placeId: string) =>
  sha256(`${sub}|${arrivedAt}|${placeId}`)

export async function parseTimeline(
  text: string,
  { sub, zones }: { sub: string; zones: readonly Zone[] },
): Promise<TimelineResult> {
  const raw = readVisits(text)
  if (typeof raw === 'string') return { ok: false, code: raw }

  // 한 번이라도 집이나 직장으로 적힌 장소를 먼저 모은다. 날짜가 잘못된 항목도 위치는 쓸 수 있다
  const hiddenIds = new Set(raw.flatMap((v) => (isHomeOrWork(v) && v.placeId ? [v.placeId] : [])))
  const isHidden = (v: RawVisit) =>
    isHomeOrWork(v) || (v.placeId !== null && hiddenIds.has(v.placeId))
  const hiddenPoints = [
    ...new Map(
      raw.flatMap((v) =>
        v.point && isHidden(v) ? [[`${v.point.lat},${v.point.lng}`, v.point] as const] : [],
      ),
    ).values(),
  ]

  const skipped = Object.fromEntries(SKIP_REASONS.map((r) => [r, 0])) as Record<SkipReason, number>
  const seen = new Set<string>()
  const kept: Omit<TimelineVisit, 'dedup_key'>[] = []
  let duplicates = 0

  const check = (v: RawVisit): SkipReason | Omit<TimelineVisit, 'dedup_key'> => {
    if (isHidden(v)) return 'home_work'
    const start = readTime(v.start)
    const end = readTime(v.end)
    const { point, placeId, probability } = v
    if (!start || !end || end.ms < start.ms || !point || !placeId) return 'broken'
    if (typeof probability !== 'number' || !(probability >= 0 && probability <= 1)) return 'broken'
    if (hiddenPoints.some((p) => distanceM(p, point) <= HOME_RADIUS_M)) return 'near_home'
    if (zones.some((z) => distanceM(z, point) <= z.radius_m)) return 'private_zone'
    if (end.ms - start.ms < MIN_STAY_MS) return 'short'
    if (probability < MIN_PROBABILITY) return 'unlikely'
    const offset =
      typeof v.offset === 'number' && Number.isFinite(v.offset) ? v.offset : start.offsetMin
    const zone = zoneAt(point, offset)
    return {
      google_place_id: placeId,
      arrived_at: new Date(start.ms).toISOString(),
      left_at: new Date(end.ms).toISOString(),
      timezone: zone.timezone,
      geom: { lat: round(point.lat), lng: round(point.lng) },
      confidence: probability,
      year: new Date(start.ms + zone.offsetMin * 60_000).getUTCFullYear(),
    }
  }

  for (const v of raw) {
    const result = check(v)
    if (typeof result === 'string') {
      skipped[result] += 1
      continue
    }
    const key = `${result.arrived_at}|${result.google_place_id}`
    if (seen.has(key)) duplicates += 1
    else {
      seen.add(key)
      kept.push(result)
    }
  }

  const visits = await Promise.all(
    kept.map(async (v) => ({
      ...v,
      dedup_key: await dedupKey(sub, v.arrived_at, v.google_place_id),
    })),
  )
  return { ok: true, visits, skipped, duplicates }
}
