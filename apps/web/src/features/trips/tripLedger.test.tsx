import { QueryClientProvider, type QueryClient } from '@tanstack/react-query'
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { MemoryRouter } from 'react-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { api } from '@/api/client'
import { qk } from '@/api/hooks'
import type { Budget, LedgerAccount, Transaction, TripLedgerSummary } from '@/api/types'
import { HIDDEN_AMOUNT } from '@/app/amounts'
import i18n from '@/app/i18n'
import { ja } from '@/app/locales/ja'
import { ko } from '@/app/locales/ko'
import { createQueryClient } from '@/app/queryClient'
import { ToastProvider, UNDO_MS } from '@/components/Toast'
import { BudgetDraftCard, draftRequest } from './BudgetDraftCard'
import { defaultAccount } from './ExpenseForm'
import { ExpenseSection } from './ExpenseSection'
import { setHidden } from './deletedIds'
import { holdExpense, isHeldOut, markSent, pendingIn } from './pendingExpenses'
import { TripBudgetOverview } from './TripBudgetOverview'

const TRIP = 'trip-9'
const TX = '/api/v1/ledger/transactions'
const SUMMARY = '/api/v1/trips/{tripId}/ledger'
const DRAFT = '/api/v1/trips/{tripId}/budget-draft'
const BUDGETS = '/api/v1/ledger/budgets'

const page = (items: unknown[], more: object = {}) => ({ items, nextCursor: null, ...more })

const category = (id: string, code: string, name_ko: string, name_ja: string) => ({
  id,
  code,
  name_ko,
  name_ja,
  icon: 'utensils',
})
const categories = [
  category('c-eat', 'food.eatout', '외식·카페', '外食・カフェ'),
  category('c-move', 'travel.transport', '여행 교통·항공', '旅行の交通'),
  category('c-stay', 'travel.lodging', '숙박', '宿泊'),
  category('c-gift', 'souvenir', '여행 선물', 'お土産'),
  category('c-etc', 'misc', '기타', 'その他'),
]

const account = (over: Partial<LedgerAccount>) =>
  ({
    kind: 'credit_card',
    currency: 'JPY',
    owner_sub: null,
    visibility: 'shared',
    issuer: null,
    sort_order: 10,
    closed_at: null,
    ...over,
  }) as LedgerAccount
const accounts = [
  account({ id: 'a-old', name: '옛 카드 (JPY)', issuer: 'journey-v3', sort_order: 1 }),
  account({ id: 'a-partner', name: '상대 카드', owner_sub: 'partner', sort_order: 2 }),
  account({ id: 'a-cash', name: '공동 지갑', kind: 'cash', sort_order: 3 }),
  account({ id: 'a-card', name: '생활비 카드', sort_order: 4 }),
  account({ id: 'a-won', name: '원화 통장', kind: 'bank', currency: 'KRW', owner_sub: 'me' }),
  account({ id: 'a-secret', name: '저금통', owner_sub: 'me', visibility: 'private' }),
]

let serial = 0
const tx = (over: Partial<Transaction> = {}, accountId = 'a-cash') =>
  ({
    id: `tx-${++serial}`,
    type: 'expense',
    status: 'posted',
    trip_id: TRIP,
    occurred_at: '2026-12-03T03:00:00Z',
    occurred_tz: 'Asia/Tokyo',
    booked_on: '2026-12-03',
    total: { minor: 1200, currency: 'JPY' },
    base_minor_jpy: 1200,
    merchant_name: '라멘',
    merchant_name_ko: null,
    note: null,
    entries: [{ account_id: accountId, amount_state: 'final' }],
    splits: [{ category_id: 'c-eat' }],
    version: 1,
    ...over,
  }) as unknown as Transaction

const summary = (over: Partial<TripLedgerSummary> = {}): TripLedgerSummary => ({
  trip_id: TRIP,
  budgets: [{ minor: 300_000, currency: 'JPY' }],
  spent: [
    { minor: 4490, currency: 'JPY' },
    { minor: 54_000, currency: 'KRW' },
  ],
  spent_minor_jpy: 10_300,
  budget_minor_jpy: 300_000,
  reserved_minor_jpy: 20_000,
  allowance_today_minor_jpy: 31_000,
  days_left: 3,
  categories: [
    {
      category_id: 'c-eat',
      spent_minor_jpy: 6000,
      budget_minor_jpy: 5000,
      previous_minor_jpy: 0,
      count: 2,
    },
    { category_id: 'c-move', spent_minor_jpy: 4300, previous_minor_jpy: 0, count: 1 },
  ],
  days: [],
  people: [],
  per_day_minor_jpy: 5150,
  past_per_day_minor_jpy: 7000,
  past_trip_count: 1,
  ...over,
})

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
const section = () => show(<ExpenseSection tripId={TRIP} tz="Asia/Tokyo" />)
const list = (items: Transaction[], hidden_count = 0) =>
  (replies[TX] = page(items, { totals: { hidden_count } }))

beforeEach(async () => {
  await i18n.changeLanguage('ko')
  localStorage.clear()
  qc = createQueryClient()
  replies = {
    [SUMMARY]: summary(),
    '/api/v1/ledger/accounts': page(accounts),
    '/api/v1/ledger/categories': page(categories),
    '/api/v1/me': { sub: 'me' },
    '/api/v1/me/settings': { hide_amounts: false, version: 1 },
  }
  list([])
  vi.spyOn(api, 'GET').mockImplementation((async (path: string) => ({
    data: replies[path] ?? page([]),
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
  // 삭제 대기 목록은 화면 밖에 있어 시험이 끝나도 남는다
  for (let n = 1; n <= serial; n++) setHidden(`tx-${n}`, false)
})

describe('지출 목록', () => {
  it('통화별 합계를 나누고, 삭제하면 바로 빼고, 되돌리면 요청을 보내지 않는다', async () => {
    list([tx()])
    section()
    const del = await screen.findByTestId('expense-delete')
    const totals = screen.getByTestId('expense-totals')
    await waitFor(() => expect(totals).toHaveTextContent('4,490엔'))
    expect(totals).toHaveTextContent('54,000원')
    vi.useFakeTimers()
    fireEvent.click(del)
    expect(totals).toHaveTextContent('3,290엔')
    expect(totals).toHaveTextContent('54,000원')
    expect(screen.queryByTestId('expense-list')).not.toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: ko.common.undo }))
    expect(totals).toHaveTextContent('4,490엔')
    expect(screen.getByTestId('expense-list')).toHaveTextContent('라멘')
    await act(() => vi.advanceTimersByTimeAsync(UNDO_MS * 2))
    expect(remove).not.toHaveBeenCalled()
  })

  it('5초 뒤에 거래를 삭제하고, 새 요약에서 두 번 빼지 않는다', async () => {
    const row = tx()
    list([row])
    section()
    const del = await screen.findByTestId('expense-delete')
    const totals = screen.getByTestId('expense-totals')
    await waitFor(() => expect(totals).toHaveTextContent('4,490엔'))
    vi.useFakeTimers({ now: Date.now() })
    fireEvent.click(del)
    // 요약이 목록보다 먼저 새 값이 되어도 합계가 흔들리지 않는다
    replies[SUMMARY] = summary({ spent: [{ minor: 3290, currency: 'JPY' }] })
    await act(() => vi.advanceTimersByTimeAsync(UNDO_MS + 100))
    expect(remove.mock.calls[0]).toMatchObject([
      '/api/v1/ledger/transactions/{id}',
      { params: { path: { id: row.id } } },
    ])
    expect(totals).toHaveTextContent('3,290엔')
  })

  it('기다리는 동안 창을 닫으면 삭제를 바로 보낸다', async () => {
    const row = tx()
    list([row])
    section()
    fireEvent.click(await screen.findByTestId('expense-delete'))
    expect(remove).not.toHaveBeenCalled()
    fireEvent(window, new Event('pagehide'))
    expect(remove.mock.calls[0]).toMatchObject([
      '/api/v1/ledger/transactions/{id}',
      { params: { path: { id: row.id } }, keepalive: true },
    ])
  })

  it('금액 숨김을 켜면 목록과 요약의 금액을 모두 가린다', async () => {
    list([tx()])
    replies['/api/v1/me/settings'] = { hide_amounts: true, version: 1 }
    qc.setQueryData(qk.settings, { hide_amounts: true, version: 1 })
    const { container } = show(
      <>
        <TripBudgetOverview tripId={TRIP} />
        <ExpenseSection tripId={TRIP} tz="Asia/Tokyo" />
      </>,
    )
    expect(await screen.findByText('라멘')).toBeInTheDocument()
    await screen.findByTestId('trip-categories')
    expect(screen.getByTestId('expense-totals')).toHaveTextContent(HIDDEN_AMOUNT)
    // 1,200처럼 쉼표가 있는 금액이 남지 않는다
    expect(container.innerHTML).not.toMatch(/\d,\d{3}/)
  })

  it('거래 상세로 가는 링크, 분류와 계정을 보인다. 목록에 없는 계정은 개인 계정이다', async () => {
    const mine = tx()
    list([mine, tx({ merchant_name: '선물 가게' }, 'a-unknown')], 2)
    section()
    const rows = await screen.findAllByTestId('transaction-row')
    await waitFor(() => expect(rows[0]).toHaveTextContent('외식·카페 · 공동 지갑'))
    expect(within(rows[0]).getByRole('link')).toHaveAttribute('href', `/ledger/${mine.id}`)
    expect(rows[1]).toHaveTextContent(ko.expense.privateAccount)
    expect(screen.getByTestId('expense-hidden')).toHaveTextContent('2건')
  })

  it('이체와 취소된 거래는 목록에 넣지 않는다', async () => {
    list([tx({ type: 'transfer' }), tx({ status: 'voided' })])
    section()
    expect(await screen.findByText(ko.expense.empty)).toBeInTheDocument()
  })
})

describe('삭제 대기 금액', () => {
  it('휴지통에서 되살려 버전이 오른 거래는 다시 보인다', () => {
    const row = tx()
    const deleted = new Set([row.id])
    holdExpense(row)
    expect(isHeldOut(row, deleted)).toBe(true)
    expect(isHeldOut({ ...row, version: 3 }, deleted)).toBe(true)
    expect(pendingIn(TRIP, deleted, 100)).toEqual([row])
    markSent(row.id, 100)
    expect(pendingIn(TRIP, deleted, 99)).toEqual([row])
    expect(pendingIn(TRIP, deleted, 100)).toEqual([])
    expect(isHeldOut(row, deleted)).toBe(true)
    expect(isHeldOut({ ...row, version: 3 }, deleted)).toBe(false)
  })
})

describe('지출 추가', () => {
  const open = async () => {
    section()
    fireEvent.click(screen.getByTestId('expense-toggle'))
    await waitFor(() => expect(screen.getByTestId('ex-save')).toBeEnabled())
  }
  const type = (id: string, value: string) =>
    fireEvent.change(screen.getByTestId(id), { target: { value } })
  const spyPost = () =>
    vi.spyOn(api, 'POST').mockResolvedValue({
      data: tx(),
      response: new Response(null, { status: 201 }),
    } as never)
  const body = (post: ReturnType<typeof spyPost>) =>
    (post.mock.calls[0]?.[1] as { body: Record<string, unknown> }).body

  it('엔 금액을 정수로 보내고 기본 계정과 분류를 넣는다', async () => {
    const post = spyPost()
    await open()
    expect(screen.getByTestId('ex-account')).toHaveValue('a-card')
    type('ex-merchant', ' 라멘 이치란 ')
    type('ex-amount', '1200')
    fireEvent.click(screen.getByTestId('ex-save'))
    await waitFor(() => expect(post).toHaveBeenCalledTimes(1))
    expect(post.mock.calls[0]?.[0]).toBe(TX)
    expect(body(post)).toMatchObject({
      type: 'expense',
      total: { minor: 1200, currency: 'JPY' },
      merchant_name: '라멘 이치란',
      trip_id: TRIP,
      account_id: 'a-card',
      category_id: 'c-eat',
      occurred_tz: 'Asia/Tokyo',
    })
    await waitFor(() => expect(screen.queryByTestId('ex-save')).not.toBeInTheDocument())
  })

  it('달러 12.50은 1250센트로, 시각은 여행 시간대로 보낸다', async () => {
    const post = spyPost()
    await open()
    fireEvent.change(screen.getByTestId('ex-amount-currency'), { target: { value: 'USD' } })
    fireEvent.change(screen.getByLabelText(ko.expense.category), { target: { value: 'shopping' } })
    fireEvent.change(screen.getByLabelText(ko.expense.spent), {
      target: { value: '2026-12-03T21:30' },
    })
    fireEvent.change(screen.getByTestId('ex-account'), { target: { value: 'a-cash' } })
    type('ex-merchant', 'Harbor')
    type('ex-amount', '12.50')
    fireEvent.click(screen.getByTestId('ex-save'))
    await waitFor(() => expect(post).toHaveBeenCalledTimes(1))
    expect(body(post)).toMatchObject({
      total: { minor: 1250, currency: 'USD' },
      category_id: 'c-gift',
      account_id: 'a-cash',
    })
    expect(Date.parse(String(body(post).occurred_at))).toBe(Date.parse('2026-12-03T12:30:00Z'))
  })

  it.each([
    ['', '1200'],
    ['라멘', ''],
    ['라멘', '0'],
  ])('가게 「%s」, 금액 「%s」은 저장하지 않는다', async (merchant, amount) => {
    const post = spyPost()
    await open()
    type('ex-merchant', merchant)
    type('ex-amount', amount)
    fireEvent.click(screen.getByTestId('ex-save'))
    expect(await screen.findByText(ko.expense.error)).toBeInTheDocument()
    expect(post).not.toHaveBeenCalled()
  })

  it('비공개 계정을 고르면 나에게만 보인다고 알린다', async () => {
    await open()
    fireEvent.change(screen.getByTestId('ex-account'), { target: { value: 'a-secret' } })
    expect(screen.getByText(ko.expense.privateHint)).toBeInTheDocument()
  })

  it('기본 계정은 통화가 같은 공개 계정이고, 없으면 옮긴 계정이다', () => {
    expect(defaultAccount(accounts, 'JPY', 'me')?.id).toBe('a-card')
    expect(defaultAccount(accounts, 'KRW', 'me')?.id).toBe('a-won')
    expect(defaultAccount(accounts, 'JPY', 'partner')?.id).toBe('a-partner')
    expect(defaultAccount([accounts[0]], 'JPY', 'me')?.id).toBe('a-old')
    expect(defaultAccount([], 'JPY', 'me')).toBeUndefined()
  })
})

describe('여행 요약', () => {
  const overview = async (over: Partial<TripLedgerSummary> = {}) => {
    replies[SUMMARY] = summary(over)
    show(<TripBudgetOverview tripId={TRIP} />)
    return screen.findByTestId('trip-per-day')
  }

  it('쓴 돈, 예약금을 뺀 남은 돈, 오늘 남은 돈을 보인다', async () => {
    await overview()
    expect(screen.getByTestId('trip-spent')).toHaveTextContent('10,300엔')
    expect(screen.getByTestId('trip-left')).toHaveTextContent('269,700엔 남음')
    expect(screen.getByTestId('trip-today')).toHaveTextContent('31,000엔')
  })

  it('예산을 넘으면 넘은 금액을 글자로 알린다', async () => {
    await overview({ budget_minor_jpy: 20_000, allowance_today_minor_jpy: -500 })
    expect(screen.getByTestId('trip-left')).toHaveTextContent('예산 10,300엔 초과')
    expect(screen.getByTestId('trip-today')).toHaveTextContent('500엔 초과')
  })

  it('지난 여행이 하나면 「지난번」이라고 쓰고 평균이라고 쓰지 않는다', async () => {
    const box = await overview()
    expect(box).toHaveTextContent('지난번')
    expect(box).toHaveTextContent('지난번보다 1,850엔 적습니다.')
    expect(box).not.toHaveTextContent('평균')
  })

  it('일본어에서도 지난 여행이 하나면 평균이라고 쓰지 않는다', async () => {
    await i18n.changeLanguage('ja')
    const box = await overview()
    expect(box).toHaveTextContent(ja.expense.day.once)
    expect(box).not.toHaveTextContent('平均')
    expect(document.body.textContent).not.toMatch(/[가-힣]/)
  })

  it('지난 여행이 여럿이면 평균과 비교하고, 없으면 비교하지 않는다', async () => {
    const box = await overview({ past_trip_count: 3, past_per_day_minor_jpy: 5000 })
    expect(box).toHaveTextContent('지난 여행 3번')
    expect(box).toHaveTextContent('지난 여행 평균보다 150엔 많습니다.')
  })

  it('비교할 지난 여행이 없으면 알린다', async () => {
    const box = await overview({ past_trip_count: 0, past_per_day_minor_jpy: null })
    expect(box).toHaveTextContent(ko.expense.day.noPast)
    expect(box).not.toHaveTextContent('지난번')
  })

  it('분류별 금액을 막대와 표로 보이고 초과를 알린다', async () => {
    await overview()
    const box = await screen.findByTestId('trip-categories')
    const table = within(box).getByRole('table')
    expect(within(table).getByRole('row', { name: /외식·카페 6,000엔/ })).toBeInTheDocument()
    expect(within(table).getByRole('row', { name: /여행 교통·항공 4,300엔/ })).toBeInTheDocument()
    expect(box).toHaveTextContent('예산 1,000엔 초과')
  })
})

describe('예산 초안', () => {
  const daily = [
    { category_id: 'c-eat', spent_minor_jpy: 4800, previous_minor_jpy: 0, count: 4 },
    { category_id: 'c-stay', spent_minor_jpy: 16_000, previous_minor_jpy: 0, count: 3 },
  ]
  const draft = (over: object = {}) => ({
    trip_id: TRIP,
    reserved_minor_jpy: 20_000,
    daily,
    total_minor_jpy: 103_200,
    based_on: ['past-1'],
    ...over,
  })
  const budget = (over: Partial<Budget>) =>
    ({
      id: 'b',
      kind: 'trip',
      trip_id: TRIP,
      category_id: null,
      owner_sub: null,
      amount: { minor: 300_000, currency: 'JPY' },
      rollover: 'none',
      carried_minor: 0,
      version: 1,
      ...over,
    }) as Budget
  const card = () => show(<BudgetDraftCard tripId={TRIP} days={4} />)
  const spyPut = () =>
    vi.spyOn(api, 'PUT').mockResolvedValue({
      data: page([]),
      response: new Response(null, { status: 200 }),
    } as never)

  it('예산이 없으면 펼쳐 보이고, 적용하면 합계를 여행 예산으로 저장한다', async () => {
    replies[SUMMARY] = summary({ budgets: [], budget_minor_jpy: null })
    replies[DRAFT] = draft()
    const put = spyPut()
    card()
    const box = await screen.findByTestId('budget-draft')
    expect(box).toHaveTextContent(ko.expense.draft.once)
    expect(box).toHaveTextContent('20,000엔')
    await waitFor(() => expect(box).toHaveTextContent('외식·카페하루 약 4,800엔 × 4일'))
    expect(screen.getByTestId('budget-draft-total')).toHaveTextContent('약 103,200엔')
    fireEvent.click(screen.getByTestId('budget-draft-apply'))
    await waitFor(() => expect(put).toHaveBeenCalledTimes(1))
    expect(put.mock.calls[0]).toMatchObject([
      BUDGETS,
      {
        body: {
          trip_id: TRIP,
          budgets: [{ amount: { minor: 103_200, currency: 'JPY' }, rollover: 'none' }],
        },
      },
    ])
    expect(await screen.findByText(ko.expense.draft.applied)).toBeInTheDocument()
  })

  it('예산이 있으면 접어 두고, 바꾸기 전에 묻는다', async () => {
    replies[DRAFT] = draft({ based_on: ['p1', 'p2'] })
    replies[BUDGETS] = page([budget({})])
    const put = spyPut()
    card()
    const toggle = await screen.findByTestId('budget-draft-toggle')
    expect(screen.queryByTestId('budget-draft')).not.toBeInTheDocument()
    fireEvent.click(toggle)
    expect(await screen.findByTestId('budget-draft')).toHaveTextContent('지난 여행 2번 기준')
    fireEvent.click(screen.getByTestId('budget-draft-apply'))
    expect(screen.getByRole('alertdialog')).toHaveTextContent('300,000엔')
    expect(put).not.toHaveBeenCalled()
    fireEvent.click(screen.getByTestId('confirm-ok'))
    await waitFor(() => expect(put).toHaveBeenCalledTimes(1))
  })

  it('지난 여행과 예약이 없으면 적용 버튼이 없다', async () => {
    replies[SUMMARY] = summary({ budgets: [], budget_minor_jpy: null })
    replies[DRAFT] = draft({ reserved_minor_jpy: 0, daily: [], total_minor_jpy: 0, based_on: [] })
    card()
    expect(await screen.findByTestId('budget-draft')).toHaveTextContent(ko.expense.draft.noPast)
    expect(screen.queryByTestId('budget-draft-apply')).not.toBeInTheDocument()
  })

  it('분류별 예산과 개인 예산은 남기고 전체 예산만 바꾼다', () => {
    const request = draftRequest(TRIP, 90_000, [
      budget({}),
      budget({ amount: { minor: 500_000, currency: 'KRW' } }),
      budget({ category_id: 'c-eat', amount: { minor: 60_000, currency: 'JPY' } }),
      budget({ owner_sub: 'me', amount: { minor: 10_000, currency: 'JPY' }, rollover: 'both' }),
    ])
    expect(request.budgets.map((b) => [b.category_id, b.owner_sub, b.amount.minor])).toEqual([
      [undefined, undefined, 90_000],
      ['c-eat', null, 60_000],
      [null, 'me', 10_000],
    ])
  })
})
