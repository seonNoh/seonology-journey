import { randomBytes } from 'node:crypto'
import { apiStats, bad, notFound, page, route, trip, type Ctx } from '../http'
import { LODGING, matchFixtures, PLACES } from '../fixtures'
import { nearestStation, routePolyline, seedStations, stationRec, store } from '../store'
import { nowIso, uuidv7 } from '../util'

// ───────── 외부 연동 검색 ─────────
const SEARCH_Q = (c: Ctx) => {
  const q = (c.query.get('q') ?? '').trim()
  if (!q) throw bad('q는 필수입니다.')
  return q
}

route('GET', '/api/v1/integrations/transit/stations', 'searchStations', (c) => {
  const q = SEARCH_Q(c).toLowerCase()
  const country = c.query.get('country')
  const items = seedStations()
    .map(stationRec)
    .filter(
      (s) =>
        (!country || s.country_code === country) &&
        (s.name.includes(q) || s.name_local.toLowerCase().includes(q) || s.id.includes(q)),
    )
  return page(items, c.query)
})

route('POST', '/api/v1/integrations/transit:search', 'searchTransitRoutes', (c) => {
  const b = c.body
  const from = stationRec(nearestStation(b.origin.lat, b.origin.lng, b.country_code))
  const to = stationRec(nearestStation(b.destination.lat, b.destination.lng, b.country_code))
  if (!from.id || !to.id || from.id === to.id)
    return { status: 200, body: { items: [], nextCursor: null } }
  const start = b.departure_at ? new Date(b.departure_at) : new Date(Date.now() + 3600_000)
  const jp = b.country_code === 'JP'
  const a: [number, number] = [from.geom.lng, from.geom.lat]
  const z: [number, number] = [to.geom.lng, to.geom.lat]
  const mk = (
    min: number,
    transfers: number,
    fare: number,
    mode: string,
    line: string,
    op: string,
    no: string,
  ) => ({
    provider: jp ? 'ekispert' : 'odsay',
    start_at: start.toISOString(),
    end_at: new Date(start.getTime() + min * 60_000).toISOString(),
    duration_min: min,
    transfer_count: transfers,
    ic_card_fare: fare,
    currency: jp ? 'JPY' : 'KRW',
    polyline: routePolyline(a, z),
    segments: [
      {
        mode,
        operator: op,
        line_name: line,
        train_or_flight_no: no,
        dep_station: from,
        arr_station: to,
        dep_platform: '4',
        arr_platform: '2',
        start_at: start.toISOString(),
        end_at: new Date(start.getTime() + min * 60_000).toISOString(),
        duration_min: min,
        polyline: routePolyline(a, z),
      },
    ],
  })
  const items = jp
    ? [
        mk(85, 0, 2470, 'rail', '로망스카', '小田急電鉄', 'ロマンスカー'),
        mk(118, 1, 1260, 'rail', '급행', '小田急電鉄', ''),
      ]
    : [
        mk(160, 0, 59800, 'rail', 'KTX', '코레일', 'KTX 101'),
        mk(205, 1, 41600, 'bus', '고속버스', '', ''),
      ]
  return { status: 200, body: { items, nextCursor: null } }
})

route('GET', '/api/v1/integrations/lodging:search', 'searchLodging', (c) =>
  page(matchFixtures(LODGING, SEARCH_Q(c), c.query.get('country')), c.query),
)
route('GET', '/api/v1/integrations/places:search', 'searchPlaces', (c) =>
  page(matchFixtures(PLACES, SEARCH_Q(c), c.query.get('country')), c.query),
)

// ───────── Google 캘린더(서버가 state를 서명해 인증 주소를 만든다) ─────────
route('POST', '/api/v1/integrations/google-calendar:authorize', 'authorizeGoogleCalendar', (c) => {
  const state = `${uuidv7()}.${randomBytes(12).toString('hex')}`
  store.calendarStates.set(state, { user: c.user, used: false })
  const redirect = `${c.appOrigin || 'http://localhost:4173'}/settings/calendar/callback`
  const q = new URLSearchParams({
    client_id: 'mock-google-client.apps.googleusercontent.com',
    redirect_uri: redirect,
    response_type: 'code',
    scope:
      'https://www.googleapis.com/auth/calendar.events https://www.googleapis.com/auth/calendar.calendarlist.readonly',
    access_type: 'offline',
    prompt: 'consent',
    state,
  })
  return {
    status: 200,
    body: { authorizationUrl: `https://accounts.google.com/o/oauth2/v2/auth?${q.toString()}` },
  }
})

route('POST', '/api/v1/integrations/google-calendar:connect', 'connectGoogleCalendar', (c) => {
  apiStats.calendarConnectBodies.push(c.body)
  const st = store.calendarStates.get(c.body.state)
  // 서버가 발급한 state만 한 번 받는다(위조·타 사용자·재사용은 400)
  if (!st || st.used || st.user !== c.user) throw bad('state가 올바르지 않습니다.')
  st.used = true
  if (c.body.code === 'deny') throw bad('코드를 교환하지 못했습니다.')
  store.calendar = {
    google_email: 'seon.demo@example.com',
    target_calendar_id: 'primary',
    sync_enabled: true,
    updated_at: nowIso(),
  }
  return { status: 200, body: store.calendar }
})

route('PATCH', '/api/v1/integrations/google-calendar', 'patchGoogleCalendar', (c) => {
  if (!store.calendar) throw notFound('캘린더 연동')
  const b = c.body
  if (b.targetCalendarId !== undefined) store.calendar.target_calendar_id = b.targetCalendarId
  if (b.syncEnabled !== undefined) store.calendar.sync_enabled = b.syncEnabled
  store.calendar.updated_at = nowIso()
  return { status: 200, body: store.calendar }
})

route('GET', '/api/v1/integrations/google-calendar/calendars', 'listGoogleCalendars', (c) => {
  if (!store.calendar) throw notFound('캘린더 연동')
  return page(
    [
      {
        id: 'primary',
        summary: 'seon.demo@example.com',
        primary: true,
        timezone: 'Asia/Seoul',
        access_role: 'owner',
      },
      {
        id: 'travel',
        summary: '여행',
        primary: false,
        timezone: 'Asia/Seoul',
        access_role: 'owner',
      },
      { id: 'shared', summary: '공유 일정', primary: false, access_role: 'writer' },
    ],
    c.query,
  )
})

route('DELETE', '/api/v1/integrations/google-calendar', 'disconnectGoogleCalendar', () => {
  if (!store.calendar) throw notFound('캘린더 연동')
  store.calendar = null
  return { status: 204 }
})

route('POST', '/api/v1/trips/{tripId}/calendar:sync', 'syncTripCalendar', (c) => {
  trip(c.params.tripId!)
  if (!store.calendar) throw notFound('캘린더 연동')
  return { status: 202 }
})
