import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, useLocation } from 'react-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { api } from '@/api/client'
import type { PlanCard, Trip } from '@/api/types'
import i18n from '@/app/i18n'
import { CalendarPage } from '@/pages/CalendarPage'
import { TodayPage } from '@/pages/TodayPage'
import { setHidden } from '@/features/trips/deletedIds'
import { nextCard, splitTrips } from './model'
import { monthWeeks, parseMonth, shiftMonth, tripsInMonth, weekBars } from './month'

const trip = (id: string, start: string, end: string, over: Partial<Trip> = {}) =>
  ({
    id,
    title: `여행 ${id}`,
    start_date: start,
    end_date: end,
    timezone: 'Asia/Tokyo',
    status: 'planning',
    countries: ['JP'],
    regions: [],
    ...over,
  }) as unknown as Trip
const card = (id: string, start_at: string | null, over: Partial<PlanCard> = {}) =>
  ({
    id,
    trip_id: 'a',
    day_id: 'd1',
    category: 'dining',
    status: 'planned',
    title: `카드 ${id}`,
    start_at,
    timezone: 'Asia/Tokyo',
    all_day: false,
    ...over,
  }) as unknown as PlanCard

// 도쿄 2026-12-31 19:00
const NOW = new Date('2026-12-31T10:00:00Z')

describe('오늘의 여행과 일정', () => {
  it('여행지 날짜로 여행 중과 예정을 나누고 남은 날을 센다', () => {
    const r = splitTrips(
      [
        trip('far', '2027-02-01', '2027-02-03'),
        trip('near', '2027-01-05', '2027-01-07'),
        trip('now', '2026-12-30', '2027-01-02', { status: 'ongoing' }),
        trip('over', '2026-12-01', '2026-12-05'),
        trip('done', '2027-03-01', '2027-03-02', { status: 'completed' }),
      ],
      NOW,
    )
    expect(r.current.map((t) => t.id)).toEqual(['now'])
    expect(r.upcoming.map((u) => [u.trip.id, u.daysLeft])).toEqual([
      ['near', 5],
      ['far', 32],
    ])
    // 도쿄는 이미 1월 1일, 로스앤젤레스는 아직 12월 31일
    const late = new Date('2026-12-31T16:00:00Z')
    const la = splitTrips(
      [
        trip('jp', '2027-01-01', '2027-01-02'),
        trip('us', '2027-01-01', '2027-01-02', { timezone: 'America/Los_Angeles' }),
      ],
      late,
    )
    expect(la.current.map((t) => t.id)).toEqual(['jp'])
    expect(la.upcoming[0]).toMatchObject({ daysLeft: 1 })
  })

  it('시작하지 않은 가장 이른 일정을 고르고 후보와 끝난 카드는 뺀다', () => {
    const cards = [
      card('later', '2026-12-31T13:00:00Z'),
      card('past', '2026-12-31T09:00:00Z'),
      card('candidate', '2026-12-31T10:10:00Z', { status: 'candidate' }),
      card('skipped', '2026-12-31T10:20:00Z', { status: 'skipped' }),
      card('untimed', null),
      card('next', '2026-12-31T11:00:00Z', { status: 'confirmed' }),
    ]
    expect(nextCard(cards, NOW)?.id).toBe('next')
    // 종일 일정은 그날 안에는 남는다
    expect(
      nextCard([card('all', '2026-12-30T15:00:00Z', { all_day: true }), ...cards], NOW)?.id,
    ).toBe('all')
    expect(nextCard([card('past', '2026-12-31T09:00:00Z')], NOW)).toBeUndefined()
  })
})

describe('달력 계산', () => {
  it('주소의 달을 검사하고 앞뒤 달로 옮긴다', () => {
    expect(parseMonth('2026-12')).toBe('2026-12')
    for (const v of [null, '', '2026-13', '2026-1', 'x']) expect(parseMonth(v)).toBeNull()
    expect(shiftMonth('2026-12', 1)).toBe('2027-01')
    expect(shiftMonth('2026-01', -1)).toBe('2025-12')
  })

  it('일요일부터 시작하는 주로 나눈다', () => {
    const w = monthWeeks('2026-12')
    expect(w[0][0]).toBe('2026-11-29')
    expect(w.at(-1)!.at(-1)).toBe('2027-01-02')
    expect(w).toHaveLength(5)
    expect(monthWeeks('2026-02')).toHaveLength(4)
  })

  it('겹치는 여행은 줄을 나누고 주를 넘는 여행은 이어 그린다', () => {
    const trips = tripsInMonth(
      [
        trip('b', '2026-12-11', '2026-12-14'),
        trip('a', '2026-12-06', '2026-12-10'),
        trip('c', '2026-12-09', '2026-12-09'),
        trip('x', '2027-01-01', '2027-01-03'),
      ],
      '2026-12',
    )
    expect(trips.map((t) => t.id)).toEqual(['a', 'c', 'b'])
    const [, second, third] = monthWeeks('2026-12')
    expect(weekBars(second, trips).map((b) => [b.trip.id, b.from, b.to, b.lane, b.ends])).toEqual([
      ['a', 0, 4, 0, true],
      ['c', 3, 3, 1, true],
      ['b', 5, 6, 0, false],
    ])
    expect(weekBars(third, trips)[0]).toMatchObject({
      from: 0,
      to: 1,
      starts: false,
      repeated: true,
    })
  })
})

describe('화면', () => {
  let trips: Trip[]
  let cards: PlanCard[]
  const paths: string[] = []

  beforeEach(async () => {
    vi.useFakeTimers({ toFake: ['Date'], now: NOW })
    await i18n.changeLanguage('ko')
    paths.length = 0
    cards = []
    vi.spyOn(api, 'GET').mockImplementation((async (
      path: string,
      init?: { params?: { path?: { tripId?: string } } },
    ) => {
      paths.push(path)
      const items = path.endsWith('/cards')
        ? cards.filter((c) => c.trip_id === init?.params?.path?.tripId)
        : path.endsWith('/trips')
          ? trips
          : []
      return { data: { items, nextCursor: null }, response: new Response(null, { status: 200 }) }
    }) as never)
  })
  afterEach(() => {
    vi.useRealTimers()
    vi.restoreAllMocks()
  })

  function Where() {
    const { pathname, search } = useLocation()
    return <p data-testid="where">{pathname + search}</p>
  }
  const show = (ui: React.ReactNode, at = '/') =>
    render(
      <QueryClientProvider
        client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}
      >
        <MemoryRouter initialEntries={[at]}>
          {ui}
          <Where />
        </MemoryRouter>
      </QueryClientProvider>,
    )

  it('오늘: 다음 일정과 다가오는 여행, 남은 날을 보이고 /today는 부르지 않는다', async () => {
    trips = [
      trip('a', '2026-12-30', '2027-01-02', { status: 'ongoing' }),
      trip('b', '2027-01-05', '2027-01-07'),
    ]
    cards = [
      card('n', '2026-12-31T11:30:00Z', { place_name: '시부야' }),
      card('b1', '2027-01-05T01:00:00Z', { trip_id: 'b' }),
    ]
    show(<TodayPage />)
    const next = await screen.findByTestId('next-card')
    expect(next).toHaveTextContent('20:30')
    expect(next).toHaveTextContent('카드 n')
    expect(next).toHaveTextContent('시부야')
    expect(next).toHaveAttribute('href', '/trips/a?day=d1&card=n')
    const up = screen.getByTestId('upcoming-trip')
    expect(up).toHaveTextContent('출발까지 5일')
    expect(up).toHaveAttribute('href', '/trips/b')
    expect(paths.some((p) => p.includes('today') || p.includes('expenses'))).toBe(false)
  })

  it('오늘: 삭제를 기다리는 카드는 바로 숨기고 되돌리면 다시 보인다', async () => {
    trips = [trip('a', '2026-12-30', '2027-01-02', { status: 'ongoing' })]
    cards = [card('n', '2026-12-31T11:30:00Z'), card('later', '2026-12-31T13:00:00Z')]
    show(<TodayPage />)
    expect(await screen.findByTestId('next-card')).toHaveTextContent('카드 n')
    act(() => setHidden('n', true))
    expect(screen.getByTestId('next-card')).toHaveTextContent('카드 later')
    act(() => setHidden('n', false))
    expect(screen.getByTestId('next-card')).toHaveTextContent('카드 n')
  })

  it('오늘: 여행이 없으면 여행 목록으로 안내한다', async () => {
    trips = []
    show(<TodayPage />)
    await userEvent.click(await screen.findByTestId('today-go-trips'))
    expect(screen.getByTestId('where')).toHaveTextContent('/trips')
  })

  it('오늘: 일정을 받지 못하면 그 구역에만 알린다', async () => {
    trips = [trip('b', '2027-01-05', '2027-01-07')]
    const impl = vi.mocked(api.GET).getMockImplementation() as unknown as (
      path: string,
      init: unknown,
    ) => Promise<unknown>
    vi.mocked(api.GET).mockImplementation((async (path: string, init: unknown) => {
      if (path.endsWith('/cards')) throw new TypeError('Failed to fetch')
      return impl(path, init)
    }) as never)
    show(<TodayPage />)
    expect(await screen.findByRole('alert')).toBeInTheDocument()
    expect(screen.getByTestId('upcoming-trip')).toBeInTheDocument()
  })

  it('달력: 달을 옮기면 주소가 바뀌고 여행을 누르면 여행으로 간다', async () => {
    trips = [trip('b', '2027-01-05', '2027-01-07')]
    show(<CalendarPage />, '/calendar?month=2026-12')
    expect(await screen.findByTestId('calendar-empty')).toBeInTheDocument()
    expect(screen.getByTestId('calendar-title')).toHaveTextContent('2026년 12월')
    await userEvent.click(screen.getByTestId('calendar-next'))
    expect(screen.getByTestId('where')).toHaveTextContent('/calendar?month=2027-01')
    const bar = within(screen.getByTestId('calendar-grid')).getByTestId('calendar-trip')
    expect(bar).toHaveAccessibleName('여행 b 2027.01.05 – 01.07')
    await userEvent.click(bar)
    expect(screen.getByTestId('where')).toHaveTextContent('/trips/b')
  })
})
