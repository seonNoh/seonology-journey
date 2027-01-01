import type { ReactNode } from 'react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Route, Routes, useLocation } from 'react-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { api } from '@/api/client'
import type { Transaction } from '@/api/types'
import i18n from '@/app/i18n'
import { ToastProvider } from '@/components/Toast'
import { LedgerBudgetsPage } from '@/pages/LedgerBudgetsPage'
import { LedgerNewPage } from '@/pages/LedgerNewPage'
import { LedgerPage } from '@/pages/LedgerPage'
import { LedgerPricesPage } from '@/pages/LedgerPricesPage'
import { LedgerSettingsPage } from '@/pages/LedgerSettingsPage'
import { LedgerSettlementPage } from '@/pages/LedgerSettlementPage'
import { TransactionDetailPage } from '@/pages/TransactionDetailPage'
import { perUnitText } from './PricesView'
import { defaultRange, isSettled } from './SettlementView'

/** 화면이 부르는 조회의 응답. 시험마다 필요한 것만 바꾼다 */
type Routes_ = Record<string, unknown>
let replies: Routes_

const list = (items: unknown[], extra = {}) => ({ items, nextCursor: null, ...extra })
const category = (id: string, over = {}) => ({
  id,
  parent_id: null,
  code: id,
  name_ko: id,
  name_ja: `${id}J`,
  flow: 'expense',
  cost_type: 'variable',
  icon: 'tag',
  sort_order: 1,
  archived_at: null,
  version: 1,
  ...over,
})
const account = (id: string, over = {}) => ({
  id,
  name: id,
  kind: 'bank',
  currency: 'JPY',
  owner_sub: null,
  visibility: 'shared',
  in_net_worth: true,
  payment_month_offset: 1,
  fx_fee_bps: 0,
  sort_order: 1,
  balance_minor: 5000,
  balance_on: '2027-01-15',
  version: 1,
  ...over,
})
const tx = (id: string, over: Partial<Transaction> = {}): Transaction =>
  ({
    id,
    type: 'expense',
    status: 'posted',
    review_state: 'confirmed',
    occurred_at: '2027-01-14T03:00:00Z',
    occurred_tz: 'Asia/Tokyo',
    booked_on: '2027-01-14',
    total: { minor: 3000, currency: 'JPY' },
    base_minor_jpy: 3000,
    merchant_id: 'm1',
    merchant_name: '中央スーパー',
    merchant_name_ko: '중앙 슈퍼',
    trip_id: null,
    scope: 'shared',
    beneficiary_sub: null,
    visibility: 'shared',
    one_off: false,
    refund_of: null,
    tags: [],
    note: null,
    entries: [
      {
        id: 'e',
        account_id: '카드',
        amount_minor: -3000,
        base_minor_jpy: -3000,
        amount_state: 'final',
      },
    ],
    splits: [
      { id: 's', category_id: '장보기', amount_minor: 3000, currency: 'JPY', base_minor_jpy: 3000 },
    ],
    shares: [
      { user_sub: 'S', share_bps: 5000, owed_minor_jpy: 1500 },
      { user_sub: 'K', share_bps: 5000, owed_minor_jpy: 1500 },
    ],
    receipt_ids: [],
    media_ids: [],
    capture_ids: [],
    created_by: 'S',
    version: 3,
    created_at: '',
    updated_at: '',
    deleted_at: null,
    ...over,
  }) as Transaction
const summary = (over = {}) => ({
  month: '2027-01',
  from: '2027-01-01',
  to: '2027-01-31',
  income_minor_jpy: 0,
  expense_minor_jpy: 80_000,
  fixed_minor_jpy: 0,
  variable_minor_jpy: 80_000,
  budget_minor_jpy: 100_000,
  remaining_minor_jpy: 20_000,
  daily_allowance_minor_jpy: 1100,
  spent_today_minor_jpy: 0,
  forecast_minor_jpy: 120_000,
  over_on: '2027-01-23',
  categories: [
    {
      category_id: '장보기',
      spent_minor_jpy: 52_000,
      budget_minor_jpy: 45_000,
      previous_minor_jpy: 0,
      count: 3,
    },
    {
      category_id: '외식',
      spent_minor_jpy: 28_000,
      budget_minor_jpy: 30_000,
      previous_minor_jpy: 0,
      count: 2,
    },
  ],
  days: [{ date: '2027-01-14', spent_minor_jpy: 3000 }],
  people: [],
  upcoming: [],
  review_count: 4,
  hidden_count: 2,
  ...over,
})
const totals = { expense_minor_jpy: 3000, income_minor_jpy: 0, count: 1, hidden_count: 2 }

function Where() {
  const { pathname, search } = useLocation()
  return <output data-testid="where">{pathname + search}</output>
}

function open(path: string, page: ReactNode, route = '*') {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={qc}>
      <ToastProvider>
        <MemoryRouter initialEntries={[path]}>
          <Where />
          <Routes>
            <Route path={route} element={page} />
            <Route path="*" element={null} />
          </Routes>
        </MemoryRouter>
      </ToastProvider>
    </QueryClientProvider>,
  )
}

const reply = (data: unknown) => ({ data, response: new Response(null, { status: 200 }) }) as never
const failed = (status: number, code: string) =>
  ({
    error: { error: { code, message: 'raw', currentVersion: 9 } },
    response: new Response(null, { status }),
  }) as never

beforeEach(async () => {
  await i18n.changeLanguage('ko')
  vi.useFakeTimers({ toFake: ['Date'], now: new Date('2027-01-15T03:00:00Z') })
  replies = {
    '/api/v1/me': {
      sub: 'S',
      username: 'seon',
      home_tz: 'Asia/Tokyo',
      partner: { username: 'kkogu', online: false },
    },
    '/api/v1/me/settings': { hide_amounts: false, version: 1 },
    '/api/v1/household/settings': {
      base_currency: 'JPY',
      month_start_day: 1,
      share_mode: 'equal',
      share_bps: { S: 5000, K: 5000 },
      income_gross: false,
      version: 1,
    },
    '/api/v1/ledger/categories': list([
      category('장보기'),
      category('외식'),
      category('월급', { flow: 'income' }),
    ]),
    '/api/v1/ledger/accounts': list([
      account('카드', { owner_sub: 'S' }),
      account('통장'),
      account('상대 카드', { owner_sub: 'K' }),
      account('원화', { currency: 'KRW' }),
    ]),
    '/api/v1/ledger/rules': list([]),
    '/api/v1/ledger/merchants': list([]),
    '/api/v1/trips': list([]),
    '/api/v1/ledger/summary': summary(),
    '/api/v1/ledger/budgets': list([]),
    '/api/v1/ledger/transactions': list([tx('t1')], { totals }),
    '/api/v1/ledger/fx': {
      date: '2027-01-14',
      base: 'USD',
      rates: { JPY: '156.2500' },
      source: 'ecb',
    },
  }
  vi.spyOn(api, 'GET').mockImplementation(((path: string) =>
    path in replies
      ? Promise.resolve(reply(replies[path]))
      : Promise.resolve(failed(404, 'NOT_FOUND'))) as never)
})
afterEach(() => {
  vi.useRealTimers()
  vi.restoreAllMocks()
})

const bodyOf = (spy: { mock: { calls: unknown[][] } }, at = 0) =>
  (spy.mock.calls[at][1] as { body: Record<string, unknown> }).body

describe('첫 화면', () => {
  it('쓴 돈, 예산, 제외한 건수, 확인함을 보이고 넘은 예산은 글자와 아이콘으로 알린다', async () => {
    open('/ledger', <LedgerPage />)
    expect(await screen.findByTestId('ledger-spent')).toHaveTextContent('80,000엔')
    expect(screen.getByTestId('ledger-spent')).toHaveClass('text-display', 'tabular-nums')
    expect(screen.getByTestId('ledger-budget')).toHaveTextContent('예산의 80% 사용')
    expect(screen.getByTestId('ledger-budget')).toHaveTextContent('20,000엔 남음')
    expect(screen.getByTestId('summary-hidden')).toHaveTextContent('상대의 개인 거래 2건 제외')
    expect(screen.getByTestId('ledger-review')).toHaveAttribute('href', '/review')
    expect(screen.getByTestId('ledger-review')).toHaveTextContent('4건')
    // 6단계의 구역은 없다
    expect(screen.queryByText(/정기 지출|명세서/)).toBeNull()
    await userEvent.click(screen.getByTestId('tab-budget'))
    const [over, under] = within(screen.getByTestId('budget-bars')).getAllByRole('listitem')
    expect(over).toHaveTextContent('7,000엔 초과')
    expect(over.querySelector('[data-icon=triangle-alert]')).not.toBeNull()
    expect(under).toHaveTextContent('2,000엔 남음')
    await userEvent.click(screen.getByTestId('tab-trend'))
    // 지출이 없는 날도 넣어 한 달을 모두 그린다
    const table = screen.getByRole('table', { name: '일별 지출' })
    expect(within(table).getAllByRole('row')).toHaveLength(32)
  })

  it('월 시작일을 알기 전에는 요약을 요청하지 않는다', async () => {
    replies['/api/v1/household/settings'] = {
      ...(replies['/api/v1/household/settings'] as object),
      month_start_day: 25,
    }
    open('/ledger', <LedgerPage />)
    await screen.findByTestId('ledger-spent')
    const calls = vi.mocked(api.GET).mock.calls as unknown as [
      string,
      { params: { query: { month: string } } },
    ][]
    const months = calls
      .filter(([path]) => path === '/api/v1/ledger/summary')
      .map(([, init]) => init.params.query.month)
    expect(new Set(months)).toEqual(new Set(['2026-12']))
  })

  it('금액을 누르면 숨김 설정을 저장한다', async () => {
    const patch = vi
      .spyOn(api, 'PATCH')
      .mockResolvedValue(reply({ hide_amounts: true, version: 2 }))
    open('/ledger', <LedgerPage />)
    await userEvent.click(await screen.findByTestId('ledger-spent'))
    expect(bodyOf(patch)).toEqual({ version: 1, hide_amounts: true })
    await waitFor(() => expect(screen.getByTestId('ledger-spent')).toHaveTextContent('•••••'))
    expect(screen.getByTestId('ledger-page').innerHTML).not.toMatch(/\d엔/)
  })

  it('여러 건을 바꿀 때 버전을 보내고, 바뀌지 않은 거래는 선택된 채로 알린다', async () => {
    replies['/api/v1/ledger/transactions'] = list([tx('t1'), tx('t2', { version: 7 })], { totals })
    const post = vi
      .spyOn(api, 'POST')
      .mockResolvedValue(
        reply({ succeeded: ['t1'], conflicts: [{ id: 't2', version: 8 }], missing: [] }),
      )
    open('/ledger', <LedgerPage />)
    await userEvent.click(await screen.findByTestId('select-toggle'))
    for (const box of screen.getAllByRole('checkbox')) await userEvent.click(box)
    await userEvent.click(screen.getByTestId('batch-category'))
    await userEvent.selectOptions(screen.getByTestId('batch-category-select'), '외식')
    await userEvent.click(screen.getByTestId('batch-save'))
    expect(bodyOf(post)).toEqual({
      action: 'set_category',
      category_id: '외식',
      items: [
        { id: 't1', version: 3 },
        { id: 't2', version: 7 },
      ],
    })
    expect(await screen.findByText(/먼저 바뀐 1건은 그대로/)).toBeInTheDocument()
    expect(screen.getByTestId('batch-bar')).toHaveTextContent('1건 선택')
  })

  it('이체가 섞이면 분류를 바꿀 수 없다', async () => {
    replies['/api/v1/ledger/transactions'] = list([tx('t1', { type: 'transfer', splits: [] })], {
      totals,
    })
    open('/ledger', <LedgerPage />)
    await userEvent.click(await screen.findByTestId('select-toggle'))
    await userEvent.click(screen.getByRole('checkbox'))
    expect(screen.getByTestId('batch-category')).toBeDisabled()
    expect(screen.getByTestId('batch-trip')).toBeEnabled()
  })
})

describe('지출 입력', () => {
  const save = () => userEvent.click(screen.getByTestId('new-save'))
  const post = () => vi.spyOn(api, 'POST').mockResolvedValue(reply(tx('new')))

  it('금액만 넣고 저장하면 나머지는 최근 거래의 값으로 채운다', async () => {
    const spy = post()
    open('/ledger/new', <LedgerNewPage />, '/ledger/new')
    await waitFor(() => expect(screen.getByTestId('new-category')).toHaveValue('장보기'))
    expect(screen.getByTestId('new-amount')).toHaveFocus()
    await save()
    expect(screen.getByTestId('new-problem')).toHaveTextContent('0보다 큰 금액')
    expect(spy).not.toHaveBeenCalled()
    await userEvent.type(screen.getByTestId('new-amount'), '1200+34')
    await save()
    expect(bodyOf(spy)).toMatchObject({
      type: 'expense',
      total: { minor: 1234, currency: 'JPY' },
      account_id: '카드',
      category_id: '장보기',
      scope: 'shared',
      visibility: 'shared',
      occurred_at: '2027-01-15T03:00:00.000Z',
      occurred_tz: 'Asia/Tokyo',
      trip_id: null,
    })
    expect(bodyOf(spy)).not.toHaveProperty('entries')
    await waitFor(() => expect(screen.getByTestId('where')).toHaveTextContent(/^\/ledger$/))
  })

  it('여행 중이면 여행지의 통화와 여행을 채운다', async () => {
    replies['/api/v1/trips'] = list([
      {
        id: 'trip',
        title: '서울',
        start_date: '2027-01-14',
        end_date: '2027-01-16',
        timezone: 'Asia/Seoul',
        countries: ['KR'],
      },
    ])
    open('/ledger/new', <LedgerNewPage />)
    await waitFor(() => expect(screen.getByTestId('new-trip')).toHaveValue('trip'))
    expect(screen.getByTestId('new-amount-currency')).toHaveValue('KRW')
    expect(screen.getByTestId('new-account')).toHaveValue('원화')
  })

  it('환율이 없는 통화는 엔 금액을 받아 원래 금액과 함께 보낸다', async () => {
    const spy = post()
    open('/ledger/new', <LedgerNewPage />)
    await waitFor(() => expect(screen.getByTestId('new-account')).toHaveValue('카드'))
    await userEvent.selectOptions(screen.getByTestId('new-amount-currency'), 'TWD')
    await userEvent.type(screen.getByTestId('new-amount'), '120.50')
    await save()
    expect(screen.getByTestId('new-problem')).toHaveTextContent('엔 환산액')
    await userEvent.type(screen.getByTestId('new-yen'), '580')
    await save()
    expect(bodyOf(spy)).toMatchObject({
      total: { minor: 12_050, currency: 'TWD' },
      entries: [
        { account_id: '카드', amount_minor: -580, original: { minor: -12_050, currency: 'TWD' } },
      ],
    })
    expect(bodyOf(spy)).not.toHaveProperty('account_id')
  })

  it('나만 보기를 켜면 개인 지출로 보낸다', async () => {
    const spy = post()
    open('/ledger/new', <LedgerNewPage />)
    await waitFor(() => expect(screen.getByTestId('new-account')).toHaveValue('카드'))
    await userEvent.type(screen.getByTestId('new-amount'), '500')
    await userEvent.click(screen.getByRole('switch', { name: '나만 보기' }))
    expect(screen.getByTestId('new-scope-shared')).toBeDisabled()
    await save()
    expect(bodyOf(spy)).toMatchObject({ visibility: 'private', scope: 'personal' })
  })

  it('통화가 다른 이체는 받은 금액을 따로 보낸다', async () => {
    const spy = post()
    open('/ledger/new?type=transfer', <LedgerNewPage />)
    await waitFor(() => expect(screen.getByTestId('new-from')).toHaveValue('카드'))
    await userEvent.selectOptions(screen.getByTestId('new-from'), '통장')
    await userEvent.selectOptions(screen.getByTestId('new-to'), '원화')
    await userEvent.type(screen.getByTestId('new-amount'), '1000')
    await userEvent.type(screen.getByTestId('new-received'), '9200')
    await save()
    expect(bodyOf(spy)).toMatchObject({
      type: 'transfer',
      total: { minor: 1000, currency: 'JPY' },
      entries: [
        { account_id: '통장', amount_minor: -1000 },
        { account_id: '원화', amount_minor: 9200 },
      ],
    })
  })
})

describe('거래 상세', () => {
  const ONE = '/api/v1/ledger/transactions/{id}'
  const show = (value: Transaction) => {
    replies[ONE] = value
    return open('/ledger/t1', <TransactionDetailPage />, '/ledger/:id')
  }

  it('추정 금액에는 「약」과 환율의 기준일을 붙이고, 모르는 계정은 「개인 계정」이다', async () => {
    show(
      tx('t1', {
        total: { minor: 1250, currency: 'USD' },
        base_minor_jpy: 2024,
        receipt_ids: ['r1'],
        entries: [
          {
            id: 'e',
            account_id: 'unknown',
            amount_minor: -2024,
            base_minor_jpy: -2024,
            fx_rate: '156.250000',
            fx_date: '2027-01-14',
            amount_state: 'estimated',
          },
        ],
      }),
    )
    expect(await screen.findByTestId('detail-total')).toHaveTextContent('12.50 USD')
    expect(screen.getByTestId('detail-yen')).toHaveTextContent('약 2,024엔')
    expect(screen.getByTestId('detail-rate')).toHaveTextContent(
      '1 USD = 156.25엔 · 1월 14일 목요일',
    )
    expect(screen.getByTestId('value-account')).toHaveTextContent('개인 계정')
    expect(screen.getByTestId('detail-receipt')).toHaveAttribute('href', '/receipts/r1')
    // 상대의 개인 계정은 다시 보낼 수 없어 금액을 고치지 못한다
    expect(screen.queryByTestId('edit-amount')).toBeNull()
  })

  it('버전을 보내고, 상대가 다른 칸을 고쳤으면 새 버전으로 다시 보낸다', async () => {
    show(tx('t1'))
    const patch = vi
      .spyOn(api, 'PATCH')
      .mockResolvedValueOnce(failed(409, 'VERSION_CONFLICT'))
      .mockResolvedValueOnce(reply(tx('t1', { version: 10, note: '메모' })))
    await userEvent.click(await screen.findByTestId('edit-note'))
    await userEvent.type(screen.getByTestId('edit-note-input'), '메모')
    replies[ONE] = tx('t1', { version: 9, merchant_name: '다른 가게', merchant_name_ko: null })
    await userEvent.click(screen.getByTestId('field-save'))
    await waitFor(() => expect(patch).toHaveBeenCalledTimes(2))
    expect(bodyOf(patch, 0)).toEqual({ version: 3, note: '메모' })
    expect(bodyOf(patch, 1)).toEqual({ version: 9, note: '메모' })
    await waitFor(() => expect(screen.queryByTestId('field-editor')).toBeNull())
  })

  it('상대가 같은 칸을 고쳤으면 저장하지 않고 두 값 가운데 고르게 한다', async () => {
    show(tx('t1'))
    const patch = vi.spyOn(api, 'PATCH').mockResolvedValue(failed(409, 'VERSION_CONFLICT'))
    await userEvent.click(await screen.findByTestId('edit-note'))
    await userEvent.type(screen.getByTestId('edit-note-input'), '내 메모')
    replies[ONE] = tx('t1', { version: 9, note: '상대 메모' })
    await userEvent.click(screen.getByTestId('field-save'))
    expect(await screen.findByText(/상대가 이 칸을 먼저 바꿨습니다/)).toBeInTheDocument()
    expect(patch).toHaveBeenCalledTimes(1)
    expect(screen.getByTestId('value-note')).toHaveTextContent('상대 메모')
    expect(screen.getByTestId('edit-note-input')).toHaveValue('내 메모')
    patch.mockResolvedValue(reply(tx('t1', { version: 10, note: '내 메모' })))
    await userEvent.click(screen.getByRole('button', { name: '내 값으로 저장' }))
    expect(bodyOf(patch, 1)).toEqual({ version: 9, note: '내 메모' })
  })

  it('분류를 나누면 합이 맞을 때만 저장하고 품목 연결을 남긴다', async () => {
    show(
      tx('t1', {
        splits: [
          {
            id: 's1',
            category_id: '장보기',
            amount_minor: 2000,
            currency: 'JPY',
            base_minor_jpy: 2000,
            receipt_item_id: 'item',
          },
          {
            id: 's2',
            category_id: '외식',
            amount_minor: 1000,
            currency: 'JPY',
            base_minor_jpy: 1000,
          },
        ],
      }),
    )
    const patch = vi.spyOn(api, 'PATCH').mockResolvedValue(reply(tx('t1')))
    await userEvent.click(await screen.findByTestId('edit-category'))
    const [first, second] = screen.getAllByTestId('split-amount')
    await userEvent.clear(first)
    await userEvent.type(first, '2500')
    expect(screen.getByTestId('split-rest')).toHaveTextContent('-500')
    expect(screen.getByTestId('field-save')).toBeDisabled()
    await userEvent.clear(second)
    await userEvent.type(second, '500')
    await userEvent.click(screen.getByTestId('field-save'))
    expect(bodyOf(patch).splits).toEqual([
      { category_id: '장보기', amount_minor: 2500, receipt_item_id: 'item', memo: undefined },
      { category_id: '외식', amount_minor: 500, receipt_item_id: undefined, memo: undefined },
    ])
  })

  it('분담 비율은 합이 100%가 되도록 두 사람의 값을 함께 보낸다', async () => {
    show(tx('t1'))
    const patch = vi.spyOn(api, 'PATCH').mockResolvedValue(reply(tx('t1')))
    await userEvent.click(await screen.findByTestId('edit-shares'))
    const input = screen.getByTestId('edit-share-input')
    await userEvent.clear(input)
    await userEvent.type(input, '33.33')
    expect(screen.getByText('kkogu 부담 66.67%')).toBeInTheDocument()
    await userEvent.click(screen.getByTestId('field-save'))
    expect(bodyOf(patch).shares).toEqual([
      { user_sub: 'S', share_bps: 3333 },
      { user_sub: 'K', share_bps: 6667 },
    ])
  })

  it('상대가 만든 거래의 공개 범위는 바꿀 수 없다', async () => {
    show(tx('t1', { created_by: 'K' }))
    await screen.findByTestId('detail-total')
    expect(screen.queryByTestId('edit-visibility')).toBeNull()
  })
})

describe('예산', () => {
  const row = (id: string, category_id: string | null, minor: number, over = {}) => ({
    id,
    kind: 'monthly',
    month: '2027-01-01',
    category_id,
    owner_sub: null,
    amount: { minor, currency: 'JPY' },
    rollover: 'none',
    carried_minor: 0,
    version: 1,
    ...over,
  })

  it('한 줄을 고쳐도 그달의 예산을 모두 보낸다', async () => {
    replies['/api/v1/ledger/budgets'] = list([
      row('b0', null, 100_000),
      row('b1', '장보기', 45_000, { rollover: 'surplus' }),
    ])
    const put = vi.spyOn(api, 'PUT').mockResolvedValue(reply(list([])))
    open('/ledger/budgets', <LedgerBudgetsPage />)
    expect(await screen.findByTestId('budget-forecast')).toHaveTextContent('120,000엔')
    expect(screen.getByTestId('budget-forecast')).toHaveClass('text-error')
    expect(screen.getByTestId('budget-over-on')).toHaveTextContent('1월 23일')
    expect(screen.getByTestId('budget-allowance')).toHaveTextContent('1,100엔')
    await userEvent.click(screen.getByTestId('budget-edit'))
    await userEvent.clear(screen.getByTestId('budget-amount'))
    await userEvent.type(screen.getByTestId('budget-amount'), '50000')
    await userEvent.click(screen.getByTestId('budget-save'))
    expect(bodyOf(put)).toEqual({
      month: '2027-01-01',
      budgets: [
        {
          category_id: null,
          owner_sub: null,
          amount: { minor: 100_000, currency: 'JPY' },
          rollover: 'none',
        },
        {
          category_id: '장보기',
          owner_sub: null,
          amount: { minor: 50_000, currency: 'JPY' },
          rollover: 'surplus',
        },
      ],
    })
  })

  it('이미 예산이 있는 달에 복사하면 먼저 묻는다', async () => {
    replies['/api/v1/ledger/budgets'] = list([row('b0', null, 100_000)])
    const put = vi.spyOn(api, 'PUT').mockResolvedValue(reply(list([])))
    open('/ledger/budgets', <LedgerBudgetsPage />)
    await userEvent.click(await screen.findByTestId('budget-copy'))
    expect(put).not.toHaveBeenCalled()
    await userEvent.click(screen.getByTestId('confirm-ok'))
    await waitFor(() => expect(put).toHaveBeenCalledTimes(1))
  })
})

describe('정산', () => {
  it('기간의 기본값은 지난 정산의 다음 날부터이다', () => {
    expect(defaultRange([], '2027-01-15', 1)).toEqual({ from: '2027-01-01', to: '2027-01-15' })
    const old = { from: '2026-10-01', to: '2026-10-31' }
    const last = { from: '2026-11-01', to: '2026-11-30' }
    expect(defaultRange([old, last], '2027-01-15', 1)).toEqual({
      from: '2026-12-01',
      to: '2027-01-15',
    })
    const now = { from: '2026-12-01', to: '2027-01-15' }
    expect(defaultRange([now, last], '2027-01-15', 1)).toEqual(now)
  })

  it('공동 계정에서 낸 돈과 각자의 개인 지출은 정산 내역에 없다', () => {
    const accountById = new Map([
      ['카드', account('카드', { owner_sub: 'S' })],
      ['통장', account('통장')],
    ]) as never
    const paid = (id: string, over: Partial<Transaction> = {}) =>
      isSettled(tx('x', { entries: [{ account_id: id }] as never, ...over }), { accountById })
    expect(paid('카드')).toBe(true)
    expect(paid('통장')).toBe(false)
    expect(paid('카드', { scope: 'personal' })).toBe(false)
    expect(paid('카드', { scope: 'personal', beneficiary_sub: 'K' })).toBe(true)
    expect(paid('모르는 계정')).toBe(true)
    expect(paid('카드', { type: 'transfer' })).toBe(false)
  })

  it('추정 금액이 있으면 「예상」을 붙이고, 계정은 둘 다 고르거나 둘 다 비운다', async () => {
    replies['/api/v1/ledger/settlements'] = list([])
    replies['/api/v1/ledger/settlement'] = {
      from: '2027-01-01',
      to: '2027-01-15',
      from_sub: 'K',
      to_sub: 'S',
      amount_minor_jpy: 23_000,
      people: [
        { user_sub: 'S', paid_minor_jpy: 123_000, owed_minor_jpy: 100_000, adjusted_minor_jpy: 0 },
        { user_sub: 'K', paid_minor_jpy: 80_000, owed_minor_jpy: 103_000, adjusted_minor_jpy: 0 },
      ],
      estimated_count: 1,
    }
    const post = vi.spyOn(api, 'POST').mockResolvedValue(reply({}))
    open('/ledger/settlement', <LedgerSettlementPage />)
    const card = await screen.findByTestId('settlement-preview')
    expect(card).toHaveTextContent('kkogu → 나')
    expect(card).toHaveTextContent('예상')
    expect(screen.getByTestId('settlement-amount')).toHaveTextContent('23,000엔')
    await userEvent.click(screen.getByTestId('settlement-finish'))
    await userEvent.selectOptions(screen.getByTestId('settlement-from-account'), '상대 카드')
    expect(screen.getByTestId('settlement-save')).toBeDisabled()
    await userEvent.selectOptions(screen.getByTestId('settlement-to-account'), '카드')
    await userEvent.click(screen.getByTestId('settlement-save'))
    expect(bodyOf(post)).toMatchObject({
      from: '2027-01-01',
      to: '2027-01-15',
      from_account_id: '상대 카드',
      to_account_id: '카드',
    })
  })
})

describe('설정과 가격 이력', () => {
  it('공동 계정에서는 공개 범위를 고를 수 없고, 수수료는 정수로 보낸다', async () => {
    const post = vi.spyOn(api, 'POST').mockResolvedValue(reply(account('new')))
    open('/ledger/settings', <LedgerSettingsPage />)
    await userEvent.click(await screen.findByTestId('account-add'))
    expect(screen.queryByTestId('account-visibility')).toBeNull()
    await userEvent.type(screen.getByTestId('account-name'), '새 카드')
    await userEvent.selectOptions(screen.getByTestId('account-owner'), 'S')
    await userEvent.selectOptions(screen.getByTestId('account-visibility'), 'balance_only')
    await userEvent.clear(screen.getByTestId('account-fee'))
    await userEvent.type(screen.getByTestId('account-fee'), '3.63')
    await userEvent.click(screen.getByTestId('account-save'))
    expect(bodyOf(post)).toMatchObject({
      name: '새 카드',
      owner_sub: 'S',
      visibility: 'balance_only',
      fx_fee_bps: 363,
    })
  })

  it('상대가 잔액만 공개한 계정은 고칠 수 없다', async () => {
    replies['/api/v1/ledger/accounts'] = list([
      account('월급', { owner_sub: 'K', visibility: 'balance_only' }),
    ])
    open('/ledger/settings', <LedgerSettingsPage />)
    const row = await screen.findByTestId('account-row')
    expect(row).toHaveTextContent('5,000엔')
    expect(within(row).queryByRole('button')).toBeNull()
  })

  it('가구 설정의 직접 지정 비율은 합이 10000이다', async () => {
    const patch = vi.spyOn(api, 'PATCH').mockResolvedValue(failed(409, 'VERSION_CONFLICT'))
    open('/ledger/settings?tab=household', <LedgerSettingsPage />)
    await userEvent.selectOptions(await screen.findByTestId('household-mode'), 'custom')
    const share = screen.getByTestId('household-share')
    await userEvent.clear(share)
    await userEvent.type(share, '62.5')
    await userEvent.selectOptions(screen.getByTestId('household-day'), '25')
    await userEvent.click(screen.getByTestId('household-save'))
    expect(bodyOf(patch)).toMatchObject({
      version: 1,
      month_start_day: 25,
      share_mode: 'custom',
      share_bps: { S: 6250, K: 3750 },
    })
    expect(
      await screen.findByText('다른 기기에서 먼저 수정된 가구 설정입니다.'),
    ).toBeInTheDocument()
  })

  it('가격 이력은 최저가와 단위 가격을 보인다', async () => {
    const point = (receipt_id: string, minor: number) => ({
      bought_on: '2027-01-10',
      merchant_name: '슈퍼',
      unit_price: { minor, currency: 'JPY' },
      per_unit: `${minor / 10} JPY/100ml`,
      receipt_id,
    })
    replies['/api/v1/receipt-items'] = list([
      { name: '우유', points: [point('r1', 240), point('r2', 220)], lowest: point('r2', 220) },
    ])
    open('/ledger/prices?q=우유', <LedgerPricesPage />)
    expect(await screen.findByTestId('price-lowest')).toHaveTextContent('최저가 220엔')
    const rows = screen.getAllByRole('row').slice(1)
    expect(rows[0]).not.toHaveTextContent('최저가')
    expect(rows[1]).toHaveTextContent('최저가')
    expect(rows[1]).toHaveTextContent('100ml당 22엔')
  })

  it('단위 가격의 형식을 모르면 받은 글자를 그대로 쓴다', () => {
    const t = (key: string, v: Record<string, string>) => `${key.split('.').at(-1)} ${v.amount}`
    expect(perUnitText('198 JPY/ea', 'ko', t)).toBe('each 198엔')
    expect(perUnitText('1.20 USD/100g', 'ja', t)).toBe('per 1.20 USD')
    expect(perUnitText('12.345', 'ko', t)).toBe('12.345')
  })
})
