import type {
  Coordinates,
  CountryCode,
  LodgingCandidate,
  PlanCardCreateRequest,
  Station,
  TransitRoute,
  TransitDetails,
} from '@/api/types'

/** 설계서 6.2: 선택한 경로의 구간·환승·요금·폴리라인을 `details`에 영구 스냅샷으로 저장한다 */
export function transitCardFromRoute(
  route: TransitRoute,
  o: {
    origin: Station
    destination: Station
    dayId: string
    tz: string
    country: CountryCode
    alarmMinutes: number[]
    calendarSync: boolean
  },
): PlanCardCreateRequest {
  const first = route.segments[0]
  const last = route.segments[route.segments.length - 1]
  const dep = first?.dep_station?.name ?? o.origin.name
  const arr = last?.arr_station?.name ?? o.destination.name
  const details: TransitDetails = {
    category: 'transit',
    mode: first?.mode,
    operator: first?.operator,
    line_name:
      route.segments
        .map((s) => s.line_name)
        .filter(Boolean)
        .join(' → ') || undefined,
    train_or_flight_no: first?.train_or_flight_no,
    dep_station: dep,
    arr_station: arr,
    dep_platform: first?.dep_platform,
    arr_platform: last?.arr_platform,
    ic_card_fare: route.ic_card_fare,
    transfer_count: route.transfer_count,
    polyline: route.polyline,
    segments: route.segments,
  }
  return {
    day_id: o.dayId,
    category: 'transit',
    status: 'planned',
    title: `${dep} → ${arr}`,
    start_at: route.start_at ?? first?.start_at ?? null,
    end_at: route.end_at ?? last?.end_at ?? null,
    timezone: o.tz,
    country_code: o.country,
    place_name: dep,
    geom: (first?.dep_station?.geom ?? o.origin.geom ?? null) as Coordinates | null,
    external_provider: route.provider,
    cost_amount: route.ic_card_fare ?? null,
    cost_currency: route.ic_card_fare != null ? (route.currency ?? null) : null,
    calendar_sync_on: o.calendarSync,
    alarm_minutes: o.alarmMinutes,
    details,
  }
}

export function lodgingCardFromCandidate(
  c: LodgingCandidate,
  o: { dayId: string; tz: string; nights: number; alarmMinutes: number[] },
): PlanCardCreateRequest {
  return {
    day_id: o.dayId,
    category: 'lodging',
    status: 'planned',
    title: c.name,
    timezone: o.tz,
    country_code: c.country_code === 'OTHER' ? null : c.country_code,
    place_name: c.name,
    place_name_local: c.name_local ?? null,
    address: c.address ?? null,
    geom: c.geom ?? null,
    external_provider: c.provider,
    external_place_id: c.id,
    alarm_minutes: o.alarmMinutes,
    details: {
      ...(c.details ?? {}),
      category: 'lodging',
      nights: o.nights,
      phone: c.details?.phone ?? c.phone,
    },
  }
}
