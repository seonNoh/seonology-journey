import { QueryClientProvider, type QueryClient } from '@tanstack/react-query'
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { MemoryRouter, useLocation } from 'react-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { api } from '@/api/client'
import type { RecommendReason } from '@/api/types'
import { setLocalHideAmounts } from '@/app/amounts'
import i18n from '@/app/i18n'
import { createQueryClient } from '@/app/queryClient'
import { ToastProvider, UNDO_MS } from '@/components/Toast'
import { DiscoverPage } from '@/pages/DiscoverPage'
import { cardBody, reasonText, reasonTexts, skyOf } from './model'

const ME = 'sub-me'
const PARTNER = 'sub-partner'
const reason = (code: string, params: Record<string, string> = {}) =>
  ({ code, params }) as RecommendReason

/** 시험마다 다른 번호를 써서 앞 시험에서 숨긴 장소가 남지 않게 한다 */
let seq = 0
const place = (name: string, over: object = {}) => ({
  id: `place-${++seq}`,
  source: 'osm',
  name: { original: name, ko: `${name} 한국어`, ja: name },
  category: 'cafe',
  country_code: 'JP',
  area_name: '新宿区',
  address: '架空町1',
  geom: { lat: 35.1, lng: 139.1 },
  tags: [],
  hidden: false,
  visit_count: 0,
  again_by: [],
  wished: false,
  average_stars: null,
  version: 1,
  ...over,
})
const recommend = (p: ReturnType<typeof place>, reasons: RecommendReason[] = []) => ({
  id: `rec-${p.id}`,
  place: p,
  score: 0.7,
  reasons,
})

let qc: QueryClient
let gets: Record<string, unknown>
let post: ReturnType<typeof vi.spyOn>
/** 경로마다 돌려줄 값. 함수이면 본문을 받아 부른다 */
let posts: Record<string, (o: Sent) => { status: number; data?: unknown }>
interface Sent {
  body?: Record<string, unknown>
  params?: { path: Record<string, string> }
  headers?: Record<string, string>
}
const sent = (path: string): Sent[] =>
  post.mock.calls.filter((c: unknown[]) => c[0] === path).map((c: unknown[]) => c[1] as Sent)

const NEARBY = '/api/v1/discover/nearby'
const DISMISS = '/api/v1/discover/recommendations/{id}/dismiss'
const CARDS = '/api/v1/trips/{tripId}/cards'

let url = ''
function Where() {
  const l = useLocation()
  url = l.pathname + l.search
  return null
}
const open = (kind: string) =>
  render(
    <QueryClientProvider client={qc}>
      <ToastProvider>
        <MemoryRouter initialEntries={[`/discover?kind=${kind}`]}>
          <DiscoverPage />
          <Where />
        </MemoryRouter>
      </ToastProvider>
    </QueryClientProvider>,
  )

const getCurrentPosition = vi.fn()
const allow = () =>
  getCurrentPosition.mockImplementation((ok: PositionCallback) =>
    ok({ coords: { latitude: 35.690512, longitude: 139.701987 } } as GeolocationPosition),
  )

beforeEach(async () => {
  await i18n.changeLanguage('ko')
  localStorage.clear()
  setLocalHideAmounts(false)
  qc = createQueryClient()
  gets = {
    '/api/v1/me': { sub: ME, username: 'seon', partner: { username: 'kkogu' } },
    '/api/v1/discover/revisit': { items: [], nextCursor: null },
    '/api/v1/discover/weekend': { saturday: '2027-01-02', areas: [], excluded: [] },
    '/api/v1/visits': { items: [], nextCursor: null },
  }
  posts = {}
  vi.spyOn(api, 'GET').mockImplementation((async (path: string) => ({
    data: gets[path],
    response: new Response(null, { status: gets[path] ? 200 : 404 }),
  })) as never)
  post = vi.spyOn(api, 'POST').mockImplementation((async (path: string, o: Sent) => {
    const { status, data } = posts[path]?.(o) ?? { status: 204 }
    return { data, response: new Response(null, { status }) }
  }) as never)
  getCurrentPosition.mockReset()
  Object.defineProperty(navigator, 'geolocation', {
    configurable: true,
    value: { getCurrentPosition },
  })
  allow()
})

afterEach(() => {
  vi.useRealTimers()
  vi.restoreAllMocks()
  Reflect.deleteProperty(navigator, 'geolocation')
  qc.clear()
})

describe('추천 이유', () => {
  const ALL: [RecommendReason, string, string][] = [
    [reason('near', { min: '8', mode: 'walk' }), '걸어서 8분', '徒歩8分'],
    [reason('near', { min: '25', mode: 'car' }), '차로 25분', '車で25分'],
    [reason('open_now', { time: '21:00' }), '21:00까지 영업', '21:00まで営業'],
    [reason('rain_indoor'), '비가 와도 괜찮은 실내', '雨でも楽しめる屋内'],
    [reason('within_budget'), '오늘 남은 예산 안', '今日の残り予算内'],
    [reason('wish', { name: 'kkogu' }), 'kkogu님이 찜한 곳', 'kkoguさんのお気に入り'],
    [reason('both_again'), '둘 다 또 가고 싶다고 한 곳', '二人とも「また行きたい」'],
    [reason('long_ago', { months: '7' }), '7개월 전에 다녀온 곳', '7か月前に訪問'],
    [reason('season', { kind: 'sakura' }), '벚꽃이 피는 때', '桜の見頃'],
    [reason('season', { kind: 'maple' }), '단풍이 드는 때', '紅葉の見頃'],
    [reason('new_area'), '처음 가는 지역', '初めての地域'],
    [reason('road_station'), '아직 스탬프가 없는 도로 휴게소', 'スタンプがまだない道の駅'],
    [reason('snow_warning', { cm: '15' }), '눈 15cm 예보', '雪15cmの予報'],
    [reason('snow_excluded', { cm: '30' }), '눈 30cm 예보로 제외', '雪30cmの予報のため除外'],
  ]
  it.each(ALL)('%o', async (r, ko, ja) => {
    expect(reasonText(i18n.t, r)).toBe(ko)
    await i18n.changeLanguage('ja')
    expect(reasonText(i18n.t, r)).toBe(ja)
  })

  it.each([
    reason('new_code', { min: '1' }),
    reason('near', { min: '8' }),
    reason('near', { min: '8', mode: 'transit' }),
    reason('near', { mode: 'walk' }),
    reason('open_now'),
    reason('wish'),
    reason('long_ago'),
    reason('season', { kind: 'snow' }),
    reason('snow_warning'),
    { code: 'wish' } as RecommendReason,
  ])('모르는 코드와 빠진 값은 숨긴다 %o', (r) => {
    expect(reasonText(i18n.t, r)).toBeNull()
  })

  it('앞의 2개만 쓰고, 숨긴 이유의 자리를 세 번째로 채우지 않으며, 강설은 따로 둔다', () => {
    const list = [
      reason('unknown'),
      reason('both_again'),
      reason('new_area'),
      reason('snow_warning', { cm: '18' }),
    ]
    expect(reasonTexts(i18n.t, list)).toEqual({
      top: ['둘 다 또 가고 싶다고 한 곳'],
      snow: ['눈 18cm 예보'],
    })
  })
})

it('WMO 날씨 코드를 다섯 가지로 묶는다', () => {
  expect([0, 1, 2, 3, 45, 48].map(skyOf)).toEqual([
    'clear',
    'clear',
    'cloudy',
    'cloudy',
    'cloudy',
    'cloudy',
  ])
  expect([51, 67, 80, 82].map(skyOf)).toEqual(Array(4).fill('rain'))
  expect([71, 77, 85, 86].map(skyOf)).toEqual(Array(4).fill('snow'))
  expect([95, 97, 99].map(skyOf)).toEqual(Array(3).fill('storm'))
  expect([null, undefined, 50, 70, 90].map(skyOf)).toEqual(Array(5).fill(null))
})

it('카드에는 화면 언어의 이름, 주소, 좌표와 출처를 옮긴다', () => {
  const p = place('喫茶', { address: null }) as never
  expect(cardBody(p, 2, 'ko')).toMatchObject({
    category: 'dining',
    status: 'planned',
    title: '喫茶 한국어',
    place_name_local: '喫茶',
    address: null,
    geom: { lat: 35.1, lng: 139.1 },
    sort_order: 2,
    external_provider: 'osm',
  })
  const mine = cardBody(place('広場', { source: 'user', category: 'park' }) as never, 1, 'ja')
  expect(mine).toMatchObject({ category: 'schedule', details: { category: 'schedule' } })
  expect(mine).not.toHaveProperty('external_provider')
})

describe('지금 주변', () => {
  const result = () => ({
    revisit: [recommend(place('再訪'), [reason('both_again')])],
    wished: [recommend(place('願い'), [reason('wish', { name: 'kkogu' })])],
    new: [recommend(place('新規'), [reason('new_area')])],
    google: [
      {
        place_id: 'g-b',
        name: 'Bravo',
        geom: { lat: 1, lng: 1 },
        rating: 3.1,
        maps_url: 'https://maps.example/b',
      },
      {
        place_id: 'g-a',
        name: 'Alpha',
        geom: { lat: 1, lng: 2 },
        rating: 4.9,
        maps_url: 'https://maps.example/a',
      },
    ],
    weather: {
      area_code: '13104',
      date: '2027-01-01',
      code: 61,
      temp_max: 9.6,
      temp_min: 1.2,
      rain_prob: 60,
    },
  })
  const find = async () => {
    fireEvent.click(screen.getByTestId('nearby-locate'))
    return screen.findByTestId('nearby-results')
  }

  it('버튼을 누를 때만 위치를 읽고, 반올림한 좌표는 본문에만 있다', async () => {
    const data = result()
    posts[NEARBY] = () => ({ status: 200, data })
    open('nearby')
    expect(getCurrentPosition).not.toHaveBeenCalled()
    expect(post).not.toHaveBeenCalled()
    await find()
    expect(sent(NEARBY)[0].body).toEqual({
      location: { lat: 35.691, lng: 139.702 },
      mode: 'walk',
      max_minutes: 15,
    })

    // 조건을 바꾸면 위치를 다시 읽지 않고 찾는다
    fireEvent.click(screen.getByTestId('travel-car-60'))
    fireEvent.click(screen.getByTestId('mood-rain'))
    await waitFor(() => expect(sent(NEARBY)).toHaveLength(3))
    expect(sent(NEARBY)[2].body).toMatchObject({ mode: 'car', max_minutes: 60, mood: 'rain' })
    expect(getCurrentPosition).toHaveBeenCalledTimes(1)
    // 고른 기분을 다시 누르면 풀린다
    fireEvent.click(screen.getByTestId('mood-rain'))
    await waitFor(() => expect(sent(NEARBY)).toHaveLength(4))
    expect(sent(NEARBY)[3].body).not.toHaveProperty('mood')

    const keys = JSON.stringify(
      qc
        .getQueryCache()
        .getAll()
        .map((q) => q.queryKey),
    )
    for (const text of [url, keys, JSON.stringify({ ...localStorage })])
      expect(text).not.toMatch(/35\.69|139\.70/)
  })

  it('구역의 순서를 지키고, Google은 받은 순서대로 이유와 제외 버튼 없이 그린다', async () => {
    const data = result()
    posts[NEARBY] = () => ({ status: 200, data })
    open('nearby')
    const root = await find()
    expect(
      within(root)
        .getAllByRole('heading', { level: 2 })
        .map((h) => h.textContent),
    ).toEqual(['다시 갈 곳', '찜한 곳', '새로운 곳', 'Google에서 찾은 곳'])
    const google = screen.getByTestId('section-google')
    expect(
      within(google)
        .getAllByRole('link')
        .map((a) => a.getAttribute('href')),
    ).toEqual(['https://maps.example/b', 'https://maps.example/a'])
    expect(within(google).getByText('Google Maps')).toHaveAttribute('translate', 'no')
    expect(within(google).queryByRole('button')).toBeNull()
    expect(within(google).queryByTestId('reasons')).toBeNull()
    expect(google).not.toHaveTextContent(/3\.1|4\.9/)
    const weather = screen.getByTestId('nearby-weather')
    expect(weather).toHaveTextContent('10° / 1° · 강수 60%')
    expect(within(weather).getByRole('link')).toHaveAttribute('href', 'https://open-meteo.com/')
  })

  it('Google 결과가 없으면 그 구역을 숨기고, 모두 없으면 안내를 보인다', async () => {
    const some = { ...result(), google: [] }
    posts[NEARBY] = () => ({ status: 200, data: some })
    open('nearby')
    await find()
    expect(screen.queryByTestId('section-google')).toBeNull()
    expect(screen.queryByText('Google Maps')).toBeNull()
    posts[NEARBY] = () => ({
      status: 200,
      data: { revisit: [], wished: [], new: [], google: [], weather: null },
    })
    fireEvent.click(screen.getByTestId('travel-car-30'))
    expect(await screen.findByText('조건에 맞는 곳이 없습니다')).toBeInTheDocument()
  })

  it('위치를 거부하면 다시 갈 곳과 이번 주말을 보인다', async () => {
    getCurrentPosition.mockImplementation((_ok: unknown, no: PositionErrorCallback) =>
      no({ code: 1, PERMISSION_DENIED: 1 } as GeolocationPositionError),
    )
    open('nearby')
    fireEvent.click(screen.getByTestId('nearby-locate'))
    expect(await screen.findByRole('alert')).toHaveTextContent('위치 권한이 꺼져 있어')
    expect(screen.getByRole('heading', { name: '다시 갈 곳' })).toBeInTheDocument()
    expect(screen.getByRole('heading', { name: '이번 주말' })).toBeInTheDocument()
    expect(screen.queryByTestId('travel-walk-15')).toBeNull()
    expect(post).not.toHaveBeenCalled()
  })
})

describe('추천에서 빼기', () => {
  const show = async () => {
    const p = place('除外')
    gets['/api/v1/discover/revisit'] = { items: [recommend(p)], nextCursor: null }
    open('revisit')
    const button = await screen.findByTestId('dismiss')
    vi.useFakeTimers()
    fireEvent.click(button)
    expect(screen.queryByTestId('recommend-item')).toBeNull()
    return p
  }

  it('5초 안에 되돌리면 요청을 보내지 않는다', async () => {
    await show()
    act(() => vi.advanceTimersByTime(UNDO_MS - 1))
    expect(post).not.toHaveBeenCalled()
    fireEvent.click(screen.getByTestId('toast-action'))
    expect(screen.getByTestId('recommend-item')).toBeInTheDocument()
    act(() => vi.advanceTimersByTime(UNDO_MS * 2))
    expect(post).not.toHaveBeenCalled()
  })

  it('5초가 지나면 추천 번호가 아닌 장소 번호를 보낸다', async () => {
    const p = await show()
    await act(() => vi.advanceTimersByTimeAsync(UNDO_MS))
    expect(sent(DISMISS)).toHaveLength(1)
    expect(sent(DISMISS)[0].params).toEqual({ path: { id: p.id } })
  })

  it('실패하면 다시 보이고 알린다', async () => {
    posts[DISMISS] = () => ({ status: 500 })
    await show()
    await act(() => vi.advanceTimersByTimeAsync(UNDO_MS))
    expect(screen.getByTestId('recommend-item')).toBeInTheDocument()
    expect(screen.getByRole('alert')).toBeInTheDocument()
  })

  it('기다리는 동안 창을 닫으면 바로 한 번만 보낸다', async () => {
    const p = await show()
    window.dispatchEvent(new Event('pagehide'))
    await act(() => vi.advanceTimersByTimeAsync(UNDO_MS))
    expect(sent(DISMISS)).toHaveLength(1)
    expect(sent(DISMISS)[0]).toMatchObject({ params: { path: { id: p.id } }, keepalive: true })
  })
})

describe('다시 갈 곳', () => {
  const visit = {
    id: 'v1',
    visited_on: '2026-11-02',
    dishes: [
      { id: 'd1', name: '固めプリン', name_ko: '단단한 푸딩' },
      { id: 'd2', name: '珈琲', name_ko: null },
    ],
    ratings: [
      { user_sub: PARTNER, stars: 4, again: 0 },
      { user_sub: ME, stars: 5, again: 1 },
    ],
    spent_minor_jpy: 1240,
  }

  it('지난 메뉴와 금액, 두 사람의 평가를 보이고 장소 상세는 읽지 않는다', async () => {
    gets['/api/v1/discover/revisit'] = {
      items: [recommend(place('再訪'), [reason('long_ago', { months: '2' })])],
      nextCursor: null,
    }
    gets['/api/v1/visits'] = { items: [visit], nextCursor: null }
    open('revisit')
    expect(await screen.findByTestId('last-menu')).toHaveTextContent('단단한 푸딩, 珈琲')
    expect(screen.getByTestId('last-amount')).toHaveTextContent('1,240엔')
    expect(screen.getByText('2개월 전에 다녀온 곳')).toBeInTheDocument()
    await waitFor(() => expect(screen.getAllByTestId('last-rating')).toHaveLength(2))
    const [mine, theirs] = screen.getAllByTestId('last-rating')
    expect(mine).toHaveTextContent('5.0또 가고 싶음')
    expect(theirs).toHaveTextContent('4.0보통')
    expect(vi.mocked(api.GET).mock.calls.map((c) => c[0] as string)).not.toContain(
      '/api/v1/places/{id}',
    )
  })

  it('금액 숨김을 켜면 숫자를 보이지 않는다', async () => {
    setLocalHideAmounts(true)
    gets['/api/v1/discover/revisit'] = { items: [recommend(place('再訪'))], nextCursor: null }
    gets['/api/v1/visits'] = { items: [visit], nextCursor: null }
    open('revisit')
    expect(await screen.findByTestId('last-amount')).toHaveTextContent('•••••')
    expect(document.body).not.toHaveTextContent('1,240')
  })
})

describe('이번 주말', () => {
  let code = 0
  const area = (over: object = {}) => ({
    id: 'a1',
    // 끝나지 않은 여행이 시험 사이에 남지 않도록 지역을 바꾼다
    area_code: `1438${++code}`,
    area_name: { original: '箱根町', ko: '하코네마치', ja: '箱根町' },
    minutes: 85,
    visited: false,
    weather: [
      { area_code: '14382', date: '2027-01-02', code: 73, temp_max: 1.5, temp_min: -4, snow_cm: 9 },
      { area_code: '14382', date: '2027-01-03', code: 73, temp_max: 2, temp_min: -3, snow_cm: 6 },
    ],
    reasons: [
      reason('new_area'),
      reason('near', { min: '85', mode: 'car' }),
      reason('snow_warning', { cm: '15' }),
    ],
    places: [place('一番'), place('二番', { category: 'viewpoint' }), place('三番')],
    estimated_minor_jpy: 9400,
    score: 0.8,
    ...over,
  })
  const plan = (areas: object[], excluded: object[] = []) => {
    gets['/api/v1/discover/weekend'] = { saturday: '2027-01-02', areas, excluded }
  }

  it('강설 주의와 제외한 이유, 날씨 출처, 받은 순서의 코스를 보인다', async () => {
    plan(
      [area()],
      [
        {
          area_code: '15461',
          name: '湯沢町',
          name_ko: '유자와마치',
          reason: 'snow_excluded',
          snow_cm: 30.9,
        },
      ],
    )
    open('weekend')
    const card = await screen.findByTestId('area-card')
    expect(within(card).getByTestId('reason-snow')).toHaveTextContent('눈 15cm 예보')
    expect(within(card).getAllByTestId('reason')).toHaveLength(2)
    expect(within(card).getByTestId('attribution-weather')).toBeInTheDocument()
    expect(within(card).getAllByTestId('day-weather')[0]).toHaveTextContent('토2° / -4° · 눈 9cm')
    expect(
      within(card)
        .getAllByTestId('course-place')
        .map((li) => li.textContent?.match(/[一二三]番/)?.[0]),
    ).toEqual(['一番', '二番', '三番'])
    const out = screen.getByTestId('excluded-area')
    expect(out).toHaveTextContent('유자와마치')
    expect(out).toHaveTextContent('눈 30cm 예보로 제외')
  })

  it('1박을 고르면 nights=1로 조회한다', async () => {
    open('weekend')
    fireEvent.click(screen.getByTestId('nights-1'))
    await waitFor(() =>
      expect(api.GET).toHaveBeenLastCalledWith('/api/v1/discover/weekend', {
        params: { query: { nights: 1 } },
      }),
    )
  })

  it('중간에 실패하면 같은 키로 이어서 만들어 여행과 카드가 겹치지 않는다', async () => {
    plan([area()])
    const days = [
      { id: 'day-2', day_number: 2, travel_date: '2027-01-03' },
      { id: 'day-1', day_number: 1, travel_date: '2027-01-02' },
    ]
    posts['/api/v1/trips'] = () => ({ status: 201, data: { trip: { id: 'trip-1' }, days } })
    let calls = 0
    posts[CARDS] = () => (++calls === 2 ? { status: 500 } : { status: 201, data: {} })
    open('weekend')
    fireEvent.click(await screen.findByTestId('make-trip'))
    expect(await screen.findByTestId('trip-partial')).toHaveTextContent(
      '3곳 가운데 1곳만 넣었습니다.',
    )
    expect(screen.getByTestId('make-trip')).toHaveTextContent('이어서 만들기')
    // 그사이 언어를 바꿔도 본문이 같아야 서버가 같은 요청으로 본다
    await act(() => i18n.changeLanguage('ja'))
    fireEvent.click(screen.getByTestId('make-trip'))
    await waitFor(() => expect(url).toBe('/trips/trip-1'))

    expect(sent('/api/v1/trips')).toHaveLength(1)
    expect(sent('/api/v1/trips')[0].body).toMatchObject({
      title: '하코네마치 당일 여행',
      countries: ['JP'],
      start_date: '2027-01-02',
      end_date: '2027-01-02',
      timezone: 'Asia/Tokyo',
    })
    const cards = sent(CARDS)
    expect(cards.map((c) => c.body!.place_name_local)).toEqual(['一番', '二番', '二番', '三番'])
    expect(cards.every((c) => c.body!.day_id === 'day-1')).toBe(true)
    expect(cards[2]).toEqual(cards[1])
    const key = (c: Sent) => c.headers!['Idempotency-Key']
    expect(key(cards[1])).toBe(key(cards[2]))
    expect(new Set(cards.map(key)).size).toBe(3)
  })

  it('여행을 만든 응답을 받지 못하면 같은 키와 본문으로 다시 보낸다', async () => {
    plan([area({ places: [] })])
    let first = true
    posts['/api/v1/trips'] = () => {
      if (first) {
        first = false
        throw new TypeError('Failed to fetch')
      }
      return {
        status: 201,
        data: { trip: { id: 'trip-2' }, days: [{ id: 'd', day_number: 1 }] },
      }
    }
    open('weekend')
    fireEvent.click(await screen.findByTestId('make-trip'))
    expect(await screen.findByRole('alert')).toBeInTheDocument()
    fireEvent.click(screen.getByTestId('make-trip'))
    await waitFor(() => expect(url).toBe('/trips/trip-2'))
    const [a, b] = sent('/api/v1/trips')
    expect(b).toEqual(a)
  })

  it('만들던 여행이 지워졌으면 다음에는 새로 만든다', async () => {
    plan([area()])
    posts['/api/v1/trips'] = () => ({
      status: 201,
      data: { trip: { id: 'trip-3' }, days: [{ id: 'd', day_number: 1 }] },
    })
    posts[CARDS] = () => ({ status: 404 })
    open('weekend')
    fireEvent.click(await screen.findByTestId('make-trip'))
    expect(await screen.findByRole('alert')).toBeInTheDocument()
    expect(screen.queryByTestId('trip-partial')).toBeNull()
    posts[CARDS] = () => ({ status: 201, data: {} })
    fireEvent.click(screen.getByTestId('make-trip'))
    await waitFor(() => expect(url).toBe('/trips/trip-3'))
    const keys = sent('/api/v1/trips').map((c) => c.headers!['Idempotency-Key'])
    expect(new Set(keys).size).toBe(2)
  })
})
