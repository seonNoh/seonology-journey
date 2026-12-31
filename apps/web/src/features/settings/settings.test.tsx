import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, renderHook, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('@/app/AuthContext', () => ({
  useAuth: () => ({ status: 'authed', username: 'tester', login: vi.fn(), logout: vi.fn() }),
}))

import { api, ApiError } from '@/api/client'
import { DELETED_TRIPS_KEY, readDeletedTrips, rememberDeletedTrip } from '@/app/deletedTrips'
import { HIDE_AMOUNTS_KEY, setLocalHideAmounts, useAmountText } from '@/app/amounts'
import i18n from '@/app/i18n'
import { ToastProvider } from '@/components/Toast'
import { SettingsPage } from '@/pages/SettingsPage'

const trip = {
  id: 't1',
  title: '삿포로',
  start_date: '2027-01-05',
  end_date: '2027-01-07',
  timezone: 'Asia/Tokyo',
  status: 'planning',
  countries: ['JP'],
  regions: [],
}
let settings: Record<string, unknown> | null
let trips: unknown[]
const ok = (data: unknown) => ({ data, response: new Response(null, { status: 200 }) })

const wrapper = ({ children }: { children: React.ReactNode }) => (
  <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
    <ToastProvider>
      <MemoryRouter initialEntries={['/settings']}>{children}</MemoryRouter>
    </ToastProvider>
  </QueryClientProvider>
)

beforeEach(async () => {
  localStorage.clear()
  setLocalHideAmounts(false)
  await i18n.changeLanguage('ko')
  trips = [trip]
  settings = {
    hide_amounts: false,
    notify: { other: false },
    quiet_from: null,
    quiet_to: null,
    version: 3,
  }
  vi.spyOn(api, 'GET').mockImplementation((async (path: string) => {
    if (path.endsWith('/me/settings')) {
      if (!settings) throw new ApiError(0, 'NETWORK', 'raw')
      return ok(settings)
    }
    if (path.endsWith('/me')) return ok({ username: 'tester', calendar_connection: null })
    if (path.endsWith('/{tripId}')) return ok({ trip, days: [] })
    return ok({ items: path.endsWith('/trips') ? trips : [], nextCursor: null })
  }) as never)
  vi.spyOn(api, 'PATCH').mockImplementation((async (
    _p: string,
    { body }: { body: Record<string, unknown> },
  ) => {
    settings = { ...settings, ...body, version: Number(body.version) + 1 }
    return ok(settings)
  }) as never)
})
afterEach(() => vi.restoreAllMocks())

const toggle = (name: string) => screen.findByRole('switch', { name })

describe('설정', () => {
  it('금액 숨김을 서버에 저장하고 금액 문자열을 가린다', async () => {
    render(<SettingsPage />, { wrapper })
    const sw = await toggle('금액 숨김')
    await waitFor(() => expect(sw).toBeEnabled())
    await userEvent.click(sw)
    await waitFor(() => expect(sw).toHaveAttribute('aria-checked', 'true'))
    expect(api.PATCH).toHaveBeenCalledWith('/api/v1/me/settings', {
      body: { version: 3, hide_amounts: true },
    })
    const { result } = renderHook(() => useAmountText(), { wrapper })
    await waitFor(() => expect(result.current(3482, 'JPY')).toBe('•••••'))
  })

  it('서버 설정을 받지 못하면 이 브라우저에만 적용하고 그렇게 알린다', async () => {
    settings = null
    render(<SettingsPage />, { wrapper })
    expect(await screen.findByTestId('hide-amounts-local')).toBeInTheDocument()
    await userEvent.click(await toggle('금액 숨김'))
    expect(await toggle('금액 숨김')).toHaveAttribute('aria-checked', 'true')
    expect(localStorage.getItem(HIDE_AMOUNTS_KEY)).toBe('1')
    expect(api.PATCH).not.toHaveBeenCalled()
  })

  it('금액 숨김을 켜지 않으면 금액을 그대로 쓴다', async () => {
    const { result } = renderHook(() => useAmountText(), { wrapper })
    expect(result.current(3482, 'JPY')).toBe('3,482엔')
  })

  it('알림 종류는 다른 종류의 값을 지우지 않고, 조용한 시간을 저장한다', async () => {
    render(<SettingsPage />, { wrapper })
    const sw = await toggle('출발 시각')
    expect(sw).toHaveAttribute('aria-checked', 'true')
    await userEvent.click(sw)
    await waitFor(() => expect(sw).toHaveAttribute('aria-checked', 'false'))
    expect(vi.mocked(api.PATCH).mock.calls[0][1]).toEqual({
      body: { version: 3, notify: { other: false, departure: false } },
    })
    await userEvent.click(await toggle('조용한 시간'))
    expect(await screen.findByTestId('quiet-from')).toHaveValue('22:00')
    expect(vi.mocked(api.PATCH).mock.calls[1][1]).toEqual({
      body: { version: 4, quiet_from: '22:00', quiet_to: '07:00' },
    })
    expect(vi.mocked(api.GET).mock.calls.some((c) => String(c[0]).includes('notifications'))).toBe(
      false,
    )
  })

  it('여행 지출과 준비물로 가는 길과 실패한 작업 절을 둔다', async () => {
    render(<SettingsPage />, { wrapper })
    expect(await screen.findByTestId('settings-ledger')).toHaveAttribute('href', '/trips/t1/ledger')
    expect(screen.getByTestId('settings-checklist')).toHaveAttribute('href', '/trips/t1/checklist')
    await waitFor(() => expect(document.getElementById('sec-jobs')).not.toBeNull())
  })
})

describe('휴지통', () => {
  const gone = { ...trip, id: 'x', title: '지운 여행' }
  const restore = () => screen.findByTestId('trash-restore')

  it('삭제한 여행을 복원하고 목록에서 뺀다', async () => {
    rememberDeletedTrip(gone)
    const post = vi.spyOn(api, 'POST').mockResolvedValue(ok({ trip: gone, days: [] }) as never)
    render(<SettingsPage />, { wrapper })
    expect(await screen.findByTestId('trash-item')).toHaveTextContent('지운 여행')
    await userEvent.click(await restore())
    expect(await screen.findByTestId('trash-empty')).toBeInTheDocument()
    expect(post).toHaveBeenCalledWith('/api/v1/trips/{tripId}/restore', {
      params: { path: { tripId: 'x' } },
    })
    expect(readDeletedTrips()).toEqual([])
  })

  it('이미 지워졌으면(404) 알리고 목록에서 뺀다. 다른 오류이면 남긴다', async () => {
    rememberDeletedTrip(gone)
    const post = vi.spyOn(api, 'POST').mockRejectedValueOnce(new ApiError(500, 'INTERNAL', 'raw'))
    render(<SettingsPage />, { wrapper })
    await userEvent.click(await restore())
    expect(await screen.findByText('서버에 문제가 생겼습니다.')).toBeInTheDocument()
    expect(readDeletedTrips()).toHaveLength(1)
    post.mockRejectedValueOnce(new ApiError(404, 'NOT_FOUND', 'raw'))
    await userEvent.click(await restore())
    expect(await screen.findByTestId('trash-empty')).toBeInTheDocument()
  })

  it('날짜가 없는 기록도 읽고, 30일이 지난 기록과 깨진 기록은 뺀다', async () => {
    const at = (days: number) => new Date(Date.now() - days * 86_400_000).toISOString()
    localStorage.setItem(
      DELETED_TRIPS_KEY,
      JSON.stringify([
        { id: 'a', title: '최근', deletedAt: at(1) },
        { id: 'b', title: '오래됨', deletedAt: at(31) },
        { id: 'c' },
      ]),
    )
    render(<SettingsPage />, { wrapper })
    expect(await screen.findAllByTestId('trash-item')).toHaveLength(1)
    localStorage.setItem(DELETED_TRIPS_KEY, '{깨짐')
    expect(readDeletedTrips()).toEqual([])
  })

  it('이미 살아난 여행은 목록에서 뺀다', async () => {
    rememberDeletedTrip(trip)
    render(<SettingsPage />, { wrapper })
    expect(await screen.findByTestId('trash-empty')).toBeInTheDocument()
  })
})
