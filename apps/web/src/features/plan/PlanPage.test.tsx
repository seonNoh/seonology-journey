import { QueryClientProvider, type QueryClient } from '@tanstack/react-query'
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter } from 'react-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { api } from '@/api/client'
import { qk } from '@/api/hooks'
import type { PlanCard, Trip } from '@/api/types'
import i18n from '@/app/i18n'
import { ko } from '@/app/locales/ko'
import { createQueryClient } from '@/app/queryClient'
import { ToastProvider, UNDO_MS } from '@/components/Toast'
import { TripContext } from '@/features/realtime/TripContext'
import { PlanPage } from '@/pages/PlanPage'

const trip = {
  id: 'trip-1',
  title: '시험 여행',
  start_date: '2026-12-03',
  end_date: '2026-12-04',
  status: 'planning',
  timezone: 'Asia/Tokyo',
  countries: ['JP'],
  regions: [],
  version: 1,
} as unknown as Trip

const cardOf = (id: string) =>
  ({
    id,
    trip_id: trip.id,
    day_id: null,
    category: 'schedule',
    status: 'planned',
    title: `카드 ${id}`,
    timezone: 'Asia/Tokyo',
    all_day: false,
    booking_ref: 'REF-1',
    calendar_sync_on: false,
    alarm_minutes: [],
    sort_order: 1,
    details: { category: 'schedule' },
    version: 1,
  }) as unknown as PlanCard

let qc: QueryClient
let remove: ReturnType<typeof vi.spyOn>

function renderPlan(card: PlanCard, entry = '/trips/trip-1') {
  qc.setQueryData(qk.cards(trip.id), [card])
  vi.spyOn(api, 'GET').mockImplementation((async (path: string) => ({
    data: { items: path.endsWith('/cards') ? [card] : [], nextCursor: null },
    response: new Response(null, { status: 200 }),
  })) as never)
  const room = {
    connected: true,
    partner: null,
    alerts: [],
    sendLocation: () => {},
    dismissAlert: () => {},
  }
  render(
    <QueryClientProvider client={qc}>
      <ToastProvider>
        <MemoryRouter initialEntries={[entry]}>
          <TripContext.Provider value={{ tripId: trip.id, trip, days: [], room }}>
            <PlanPage />
          </TripContext.Provider>
        </MemoryRouter>
      </ToastProvider>
    </QueryClientProvider>,
  )
}

beforeEach(async () => {
  await i18n.changeLanguage('ko')
  qc = createQueryClient()
  remove = vi.spyOn(api, 'DELETE').mockResolvedValue({
    response: new Response(null, { status: 204 }),
  } as never)
})

afterEach(() => {
  vi.useRealTimers()
  vi.restoreAllMocks()
  qc.clear()
})

describe('카드 추가 메뉴', () => {
  /** 파일 입력에서 `click()`을 부른 횟수 */
  const spyFileClick = () => {
    const clicked: string[] = []
    vi.spyOn(HTMLInputElement.prototype, 'click').mockImplementation(function (
      this: HTMLInputElement,
    ) {
      clicked.push(this.dataset.testid ?? '')
    })
    return clicked
  }

  it('「바우처로 추가」는 카드 양식과 함께 파일 선택 창을 한 번 연다', () => {
    const clicked = spyFileClick()
    renderPlan(cardOf('menu-1'))
    fireEvent.click(screen.getByTestId('add-card'))
    fireEvent.click(screen.getByTestId('add-voucher'))
    expect(screen.getByTestId('card-form')).toBeInTheDocument()
    expect(screen.getByTestId('card-more')).toHaveAttribute('aria-expanded', 'true')
    expect(clicked).toEqual(['voucher-input'])
  })

  it('일반 추가는 파일 선택 창을 열지 않고 상세를 접어 둔다', () => {
    const clicked = spyFileClick()
    renderPlan(cardOf('menu-2'))
    fireEvent.click(screen.getByTestId('add-card'))
    fireEvent.click(screen.getByTestId('add-schedule'))
    expect(screen.getByTestId('card-more')).toHaveAttribute('aria-expanded', 'false')
    expect(clicked).toEqual([])
  })
})

describe('카드 보기와 수정', () => {
  it('카드를 누르면 보기가 열리고 수정을 눌러야 양식이 열린다', () => {
    renderPlan(cardOf('view-1'))
    fireEvent.click(screen.getByRole('button', { name: /카드 view-1/ }))
    expect(screen.getByTestId('card-view')).toBeInTheDocument()
    expect(screen.getByTestId('card-ref')).toHaveTextContent('REF-1')
    expect(screen.queryByTestId('card-form')).not.toBeInTheDocument()
    fireEvent.click(screen.getByTestId('card-edit'))
    expect(screen.queryByTestId('card-view')).not.toBeInTheDocument()
    expect(screen.getByTestId('f-title')).toHaveValue('카드 view-1')
  })

  it('주소의 card로 그 카드의 보기를 연다', () => {
    renderPlan(cardOf('view-2'), '/trips/trip-1?card=view-2')
    expect(screen.getByTestId('card-view')).toBeInTheDocument()
  })
})

describe('카드 삭제와 되돌리기', () => {
  const deleteFromView = () => {
    fireEvent.click(screen.getByRole('button', { name: /^카드 열기/ }))
    fireEvent.click(screen.getByTestId('card-delete'))
    fireEvent.click(screen.getByTestId('card-delete-confirm'))
  }

  it('5초 안에 되돌리면 삭제 요청을 보내지 않고 카드가 돌아온다', async () => {
    vi.useFakeTimers()
    renderPlan(cardOf('undo-1'))
    deleteFromView()
    expect(screen.queryByTestId('card-tile')).not.toBeInTheDocument()
    await act(() => vi.advanceTimersByTimeAsync(UNDO_MS - 100))
    fireEvent.click(screen.getByRole('button', { name: ko.common.undo }))
    expect(screen.getByTestId('card-tile')).toBeInTheDocument()
    await act(() => vi.advanceTimersByTimeAsync(UNDO_MS * 2))
    expect(remove).not.toHaveBeenCalled()
  })

  it('되돌리지 않으면 5초 뒤에 한 번 삭제한다', async () => {
    vi.useFakeTimers()
    renderPlan(cardOf('undo-2'))
    deleteFromView()
    await act(() => vi.advanceTimersByTimeAsync(UNDO_MS - 100))
    expect(remove).not.toHaveBeenCalled()
    await act(() => vi.advanceTimersByTimeAsync(200))
    expect(remove).toHaveBeenCalledTimes(1)
    expect(remove.mock.calls[0]?.[1]).toMatchObject({ params: { path: { cardId: 'undo-2' } } })
  })

  it('삭제에 실패하면 카드를 다시 보이고 알린다', async () => {
    remove.mockResolvedValue({
      error: { error: { code: 'INTERNAL', message: 'raw' } },
      response: new Response(null, { status: 500 }),
    } as never)
    vi.useFakeTimers()
    renderPlan(cardOf('undo-3'))
    deleteFromView()
    await act(() => vi.advanceTimersByTimeAsync(UNDO_MS + 100))
    vi.useRealTimers()
    await waitFor(() => expect(screen.getByTestId('card-tile')).toBeInTheDocument())
    expect(screen.getByText(ko.error.INTERNAL)).toBeInTheDocument()
  })

  it('기다리는 동안 창을 닫으면 남은 삭제를 바로 보낸다', () => {
    vi.useFakeTimers()
    renderPlan(cardOf('undo-4'))
    deleteFromView()
    window.dispatchEvent(new Event('pagehide'))
    expect(remove).toHaveBeenCalledTimes(1)
    expect(remove.mock.calls[0]?.[1]).toMatchObject({ keepalive: true })
  })
})
