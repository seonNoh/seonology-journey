import { QueryClientProvider, type QueryClient } from '@tanstack/react-query'
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter } from 'react-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { api } from '@/api/client'
import { qk } from '@/api/hooks'
import type { Trip } from '@/api/types'
import i18n from '@/app/i18n'
import { ko } from '@/app/locales/ko'
import { createQueryClient } from '@/app/queryClient'
import { ToastProvider, UNDO_MS } from '@/components/Toast'
import { TripSheet } from '@/features/home/TripSheet'
import { ChecklistSection } from './ChecklistSection'
import { readDeletedTrips } from '@/app/deletedTrips'
import { ExpenseSection } from './ExpenseSection'
import { isEdited, mergeForm } from './mergeForm'
import { HIDDEN_AMOUNT } from '@/app/amounts'

const trip = {
  id: 'trip-9',
  title: '시험 여행',
  start_date: '2026-12-03',
  end_date: '2026-12-04',
  status: 'planning',
  timezone: 'Asia/Tokyo',
  countries: ['JP'],
  regions: [],
  version: 1,
} as unknown as Trip

let qc: QueryClient
let remove: ReturnType<typeof vi.spyOn>
let replies: Record<string, unknown>

const show = (ui: React.ReactNode) =>
  render(
    <QueryClientProvider client={qc}>
      <ToastProvider>
        <MemoryRouter>{ui}</MemoryRouter>
      </ToastProvider>
    </QueryClientProvider>,
  )

beforeEach(async () => {
  await i18n.changeLanguage('ko')
  localStorage.clear()
  qc = createQueryClient()
  replies = {}
  vi.spyOn(api, 'GET').mockImplementation((async (path: string) => ({
    data: replies[path] ?? { items: [], nextCursor: null },
    response: new Response(null, { status: 200 }),
  })) as never)
  remove = vi.spyOn(api, 'DELETE').mockResolvedValue({
    response: new Response(null, { status: 204 }),
  } as never)
})

afterEach(() => {
  vi.useRealTimers()
  vi.restoreAllMocks()
  qc.clear()
})

describe('mergeForm', () => {
  const base = { title: 'a', time: '1', details: { x: '1', y: '1' } as Record<string, string> }
  it('서로 다른 칸은 합치고 같은 칸만 충돌로 돌려준다', () => {
    const mine = { ...base, title: 'mine', details: { x: 'mine', y: '1' } }
    const theirs = { title: 'theirs', time: '2', details: { x: '1', y: '2' } }
    expect(mergeForm(base, mine, theirs, ['details'])).toEqual({
      form: { title: 'mine', time: '2', details: { x: 'mine', y: '2' } },
      conflicts: ['title'],
    })
  })
  it('빈 칸과 없는 칸은 같은 값이다', () => {
    expect(isEdited(base, { ...base, details: { ...base.details, z: '' } }, ['details'])).toBe(
      false,
    )
  })
})

describe('여행 삭제', () => {
  it('삭제한 여행을 기록하고, 되돌리면 복원을 요청하고 기록을 지운다', async () => {
    const post = vi.spyOn(api, 'POST').mockResolvedValue({
      data: { trip, days: [] },
      response: new Response(null, { status: 200 }),
    } as never)
    show(<TripSheet open onClose={() => {}} trip={trip} />)
    fireEvent.click(screen.getByTestId('trip-delete'))
    expect(remove).not.toHaveBeenCalled()
    fireEvent.click(screen.getByTestId('confirm-ok'))
    const undo = await screen.findByRole('button', { name: ko.common.undo })
    expect(readDeletedTrips()).toMatchObject([{ id: 'trip-9', title: '시험 여행' }])
    fireEvent.click(undo)
    await waitFor(() => expect(readDeletedTrips()).toEqual([]))
    expect(post.mock.calls[0]?.[0]).toBe('/api/v1/trips/{tripId}/restore')
  })
})

describe('여행 양식', () => {
  it('입력 중에 여행이 바뀌어도 입력한 칸은 남고 나머지는 따라간다', () => {
    const ui = (x: Trip) => (
      <QueryClientProvider client={qc}>
        <ToastProvider>
          <MemoryRouter>
            <TripSheet open onClose={() => {}} trip={x} />
          </MemoryRouter>
        </ToastProvider>
      </QueryClientProvider>
    )
    const { rerender } = render(ui(trip))
    fireEvent.change(screen.getByTestId('t-title'), { target: { value: '내 제목' } })
    rerender(ui({ ...trip, end_date: '2026-12-09', version: 2 } as Trip))
    expect(screen.getByTestId('t-title')).toHaveValue('내 제목')
    expect(screen.getByTestId('t-end')).toHaveValue('2026-12-09')
  })
})

describe('준비물과 지출', () => {
  it('준비물 삭제는 5초 뒤에 보내고 그 안에 되돌릴 수 있다', async () => {
    replies['/api/v1/trips/{tripId}/checklists'] = {
      items: [
        {
          id: 'c1',
          group_name: 'packing',
          title: '여권',
          is_checked: false,
          sort_order: 1,
          version: 1,
        },
      ],
      nextCursor: null,
    }
    show(<ChecklistSection tripId="trip-9" />)
    const del = await screen.findByTestId('check-delete')
    vi.useFakeTimers()
    fireEvent.click(del)
    expect(screen.queryByText('여권')).not.toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: ko.common.undo }))
    expect(screen.getByText('여권')).toBeInTheDocument()
    await act(() => vi.advanceTimersByTimeAsync(UNDO_MS * 2))
    expect(remove).not.toHaveBeenCalled()

    fireEvent.click(screen.getByTestId('check-delete'))
    await act(() => vi.advanceTimersByTimeAsync(UNDO_MS + 100))
    expect(remove).toHaveBeenCalledTimes(1)
  })

  const expenses = {
    items: [
      {
        id: 'e1',
        category: 'meal',
        merchant_name: '라멘',
        amount: 1200,
        currency: 'JPY',
        payment_method: 'cash',
        spent_at: '2026-12-03T03:00:00Z',
      },
    ],
    totals: { JPY: 4490, KRW: 54000 },
    nextCursor: null,
  }

  it('지출을 삭제하면 기다리는 동안에도 합계에서 뺀다', async () => {
    replies['/api/v1/trips/{tripId}/expenses'] = expenses
    show(<ExpenseSection tripId="trip-9" tz="Asia/Tokyo" />)
    expect(await screen.findByText('1,200엔')).toBeInTheDocument()
    expect(screen.getByTestId('expense-totals')).toHaveTextContent('4,490엔')
    fireEvent.click(screen.getByTestId('expense-delete'))
    expect(screen.getByTestId('expense-totals')).toHaveTextContent('3,290엔')
    fireEvent.click(screen.getByRole('button', { name: ko.common.undo }))
    expect(screen.getByTestId('expense-totals')).toHaveTextContent('4,490엔')
  })

  it('금액 숨김이 켜져 있으면 금액을 가린다', async () => {
    replies['/api/v1/trips/{tripId}/expenses'] = expenses
    qc.setQueryData(qk.settings, { hide_amounts: true, version: 1 })
    replies['/api/v1/me/settings'] = { hide_amounts: true, version: 1 }
    show(<ExpenseSection tripId="trip-9" tz="Asia/Tokyo" />)
    expect(await screen.findByText('라멘')).toBeInTheDocument()
    expect(screen.getByTestId('expense-totals')).toHaveTextContent(HIDDEN_AMOUNT)
    expect(screen.getByTestId('expense-section')).not.toHaveTextContent(/1,200|4,490|54,000/)
  })
})
