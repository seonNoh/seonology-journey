import { QueryClientProvider, type QueryClient } from '@tanstack/react-query'
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Route, Routes } from 'react-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { api } from '@/api/client'
import type { Receipt } from '@/api/types'
import i18n from '@/app/i18n'
import { createQueryClient } from '@/app/queryClient'
import { ToastProvider } from '@/components/Toast'
import { COMMON_REPLIES, item, receiptOf } from '@/features/receipts/fixtures'
import { ReceiptPage } from './ReceiptPage'

let qc: QueryClient
let receipts: Record<string, Receipt>
let post: ReturnType<typeof vi.spyOn>
let patch: ReturnType<typeof vi.spyOn>
const reply = (data: unknown) => ({ data, response: new Response(null, { status: 200 }) })
const bodyOf = (spy: ReturnType<typeof vi.spyOn>, at = 0) =>
  (spy.mock.calls[at] as unknown as [string, { body: Record<string, unknown> }])[1].body

beforeEach(async () => {
  await i18n.changeLanguage('ko')
  qc = createQueryClient()
  receipts = {}
  vi.spyOn(api, 'GET').mockImplementation((async (
    path: string,
    o: { params?: { path?: { id: string } } },
  ) =>
    reply(
      path === '/api/v1/receipts/{id}'
        ? receipts[o.params!.path!.id]
        : (COMMON_REPLIES[path] ?? { items: [], nextCursor: null }),
    )) as never)
  patch = vi.spyOn(api, 'PATCH').mockImplementation((async (
    path: string,
    o: { params: { path: { id: string } }; body: Partial<Receipt> },
  ) => {
    if (path !== '/api/v1/receipts/{id}') return reply({ id: o.params.path.id, version: 9 })
    const old = receipts[o.params.path.id]
    const next = { ...old, ...o.body, version: old.version + 1 }
    next.items = next.items.map((i, n) => ({ ...i, id: i.id ?? `made-${n}`, line: n + 1 }))
    receipts[old.id] = next
    return reply(next)
  }) as never) as never
  post = vi.spyOn(api, 'POST').mockImplementation((async (
    path: string,
    o: { params: { path: { id: string } }; body: { transaction_id?: string } },
  ) => {
    const old = receipts[o.params.path.id]
    const transaction_id = o.body.transaction_id ?? 'tx-new'
    const next = path.endsWith('/reject')
      ? { ...old, review_state: 'rejected' as const, version: old.version + 1 }
      : { ...old, transaction_id, review_state: 'confirmed' as const, version: old.version + 1 }
    receipts[old.id] = next
    return reply(
      path.endsWith('/reject')
        ? next
        : {
            receipt: next,
            transaction: { id: transaction_id, version: 1, total: { minor: next.total_minor } },
          },
    )
  }) as never) as never
})
afterEach(() => {
  qc.clear()
  vi.restoreAllMocks()
})

async function open(r: Receipt, ...others: Receipt[]) {
  for (const x of [r, ...others]) receipts[x.id] = x
  render(
    <QueryClientProvider client={qc}>
      <ToastProvider>
        <MemoryRouter initialEntries={[`/receipts/${r.id}`]}>
          <Routes>
            <Route path="/receipts/:receiptId" element={<ReceiptPage />} />
            <Route path="/ledger/:id" element={<div data-testid="transaction" />} />
          </Routes>
        </MemoryRouter>
      </ToastProvider>
    </QueryClientProvider>,
  )
  await screen.findByTestId('receipt-editor')
  await screen.findAllByRole('option', { name: '외식' })
}

const mismatch = () =>
  receiptOf({
    items: [item(1, 600), item(2, 300)],
    checks: [{ code: 'included', passed: false, expected_minor: 1000, actual_minor: 900 }],
  })

describe('계산이 맞지 않는 영수증', () => {
  it('차이 금액과 의심되는 칸을 표시하고, 합계만 저장할 수 있다', async () => {
    const user = userEvent.setup()
    await open(mismatch())
    expect(screen.getByText('차이 100엔')).toBeInTheDocument()
    expect(screen.getByTestId('check-notice')).toHaveTextContent('100엔 적습니다')
    for (const id of ['receipt-items', 'receipt-total']) {
      expect(screen.getByTestId(id)).toHaveAttribute('data-suspect', 'true')
      expect(screen.getByTestId(id)).toHaveClass('border-warning')
    }
    await user.click(screen.getByTestId('receipt-save-total'))
    await waitFor(() => expect(post).toHaveBeenCalledTimes(1))
    expect(patch).not.toHaveBeenCalled()
    expect(bodyOf(post)).toMatchObject({
      version: 3,
      split_by_item: false,
      category_id: 'cat-grocery',
    })
  })

  it('금액을 고치면 바로 다시 계산하고, 고친 품목을 저장한 버전으로 확정한다', async () => {
    const user = userEvent.setup()
    await open(mismatch())
    await user.click(screen.getAllByTestId('receipt-item-button')[1])
    const amount = screen.getByTestId('item-amount')
    await user.clear(amount)
    await user.type(amount, '400')
    expect(screen.getByText('검산 일치')).toBeInTheDocument()
    expect(screen.getByTestId('receipt-items')).toHaveAttribute('data-suspect', 'false')
    await user.click(screen.getByTestId('receipt-save'))
    await waitFor(() => expect(post).toHaveBeenCalledTimes(1))
    const sent = bodyOf(patch)
    expect(sent).toMatchObject({ version: 3 })
    expect((sent.items as { amount_minor: number }[]).map((i) => i.amount_minor)).toEqual([
      600, 400,
    ])
    expect(bodyOf(post)).toMatchObject({ version: 4, split_by_item: true })
  })

  it('빠진 금액을 새 품목으로 더하면 맞는다', async () => {
    const user = userEvent.setup()
    await open(mismatch())
    await user.click(screen.getByRole('button', { name: '빠진 100엔 추가' }))
    expect(screen.getAllByTestId('receipt-item')).toHaveLength(3)
    expect(screen.getByText('검산 일치')).toBeInTheDocument()
  })
})

describe('원본', () => {
  const sized = () => {
    const el = screen.getByTestId('original-scroll')
    Object.defineProperty(el, 'scrollHeight', { value: 2000, configurable: true })
    Object.defineProperty(el, 'clientHeight', { value: 600, configurable: true })
    return el
  }

  it('품목을 누르거나 초점을 옮기면 확대하고 줄의 비율로 스크롤한다', async () => {
    const user = userEvent.setup()
    await open(receiptOf({ total_minor: 1000, items: [1, 2, 3, 4].map((n) => item(n, 250)) }))
    const el = sized()
    expect(screen.getByText('100%')).toBeInTheDocument()
    const rows = screen.getAllByTestId('receipt-item-button')
    await user.click(rows[1])
    // 2 / 4 = 0.5 → 0.5 × 2000 − 600 / 2
    expect(el.scrollTop).toBe(700)
    expect(screen.getByText('150%')).toBeInTheDocument()
    expect(screen.getByTestId('original-band')).toHaveStyle({ top: '50%' })
    act(() => rows[3].focus())
    expect(el.scrollTop).toBe(1400)
  })

  it('사진은 그림으로, PDF는 PDF 보기와 링크로 연다', async () => {
    await open(receiptOf())
    expect(screen.getByRole('img', { name: '영수증 원본 1쪽' })).toBeInTheDocument()
    expect(screen.queryByTestId('original-pdf')).toBeNull()
  })

  it('PDF 원본', async () => {
    const url = 'https://files.example/r1-1.pdf?sig=1'
    await open(receiptOf({ images: [{ page: 1, url }] }))
    const pdf = screen.getByTestId('original-pdf')
    expect(pdf.querySelector('object')).toHaveAttribute('type', 'application/pdf')
    expect(pdf.querySelector('object')).toHaveAttribute('data', url)
    const [tab, download] = within(pdf).getAllByRole('link')
    expect(tab).toHaveAttribute('target', '_blank')
    expect(tab).toHaveAttribute('rel', expect.stringContaining('noopener'))
    expect(download).toHaveAttribute('download')
    expect(screen.queryByTestId('original-scroll')).toBeNull()
  })

  it('형식을 모르는 주소는 새 주소를 한 번 받고, 그래도 그림이 아니면 PDF로 연다', async () => {
    await open(receiptOf())
    const get = vi.mocked(api.GET)
    const before = get.mock.calls.length
    fireEvent.error(screen.getByRole('img', { name: '영수증 원본 1쪽' }))
    await waitFor(() => expect(get.mock.calls.length).toBe(before + 1))
    expect(screen.queryByTestId('original-pdf')).toBeNull()
    await waitFor(() => {
      fireEvent.error(screen.getByRole('img', { name: '영수증 원본 1쪽' }))
      expect(screen.getByTestId('original-pdf')).toBeInTheDocument()
    })
  })
})

describe('저장할 내용', () => {
  it('품목을 우리 부담에서 빼면 나머지만 거래 금액으로 보낸다', async () => {
    const user = userEvent.setup()
    await open(receiptOf())
    await user.click(screen.getAllByTestId('receipt-item-button')[1])
    await user.click(screen.getByRole('switch', { name: '우리 부담에 포함' }))
    expect(screen.getByTestId('receipt-amount')).toHaveTextContent('600엔')
    await user.click(screen.getByTestId('receipt-save'))
    await waitFor(() => expect(bodyOf(post)).toMatchObject({ our_share_minor: 600 }))
    // 우리 부담은 화면의 값이라 영수증을 고치지 않는다
    expect(patch).not.toHaveBeenCalled()
  })

  it('품목을 나눠 분류를 따로 정한다', async () => {
    const user = userEvent.setup()
    await open(receiptOf())
    await user.click(screen.getAllByTestId('receipt-item-button')[0])
    await user.click(screen.getByTestId('item-split'))
    await user.click(screen.getAllByTestId('receipt-item-button')[1])
    await user.selectOptions(screen.getByTestId('item-category'), '외식')
    await user.click(screen.getByTestId('receipt-save'))
    await waitFor(() => expect(patch).toHaveBeenCalled())
    expect(
      (bodyOf(patch).items as { amount_minor: number; category_id: string }[]).map((i) => [
        i.amount_minor,
        i.category_id,
      ]),
    ).toEqual([
      [300, 'cat-grocery'],
      [300, 'cat-eatout'],
      [400, 'cat-living'],
    ])
  })

  it('연결된 영수증은 거래를 적어 저장하고, 거래 분리는 적지 않고 확정한다', async () => {
    const user = userEvent.setup()
    await open(receiptOf({ transaction_id: 'tx-old', review_state: 'total_only' }))
    await user.click(screen.getByTestId('receipt-save'))
    await waitFor(() => expect(bodyOf(post)).toMatchObject({ transaction_id: 'tx-old' }))
    await user.click(await screen.findByTestId('receipt-detach'))
    await user.click(screen.getByTestId('confirm-ok'))
    await waitFor(() => expect(post).toHaveBeenCalledTimes(2))
    expect(bodyOf(post, 1)).not.toHaveProperty('transaction_id')
    expect(bodyOf(post, 1)).toMatchObject({ version: 4, account_id: 'acc-1' })
  })

  it('같은 결제로 보이는 거래에 붙이거나 새 거래로 저장한다', async () => {
    const user = userEvent.setup()
    const r = receiptOf()
    r.suggested.matches = [
      {
        transaction_id: 'tx-card',
        score: 70,
        merchant_name: 'CHUO',
        booked_on: '2026-12-29',
        total: { minor: 1000, currency: 'JPY' },
      },
    ]
    await open(r)
    expect(screen.queryByTestId('receipt-account')).toBeNull()
    await user.click(screen.getByTestId('match-new'))
    expect(screen.getByTestId('receipt-account')).toBeInTheDocument()
    await user.click(screen.getByRole('radio', { name: /CHUO/ }))
    await user.click(screen.getByTestId('receipt-save'))
    await waitFor(() => expect(bodyOf(post)).toMatchObject({ transaction_id: 'tx-card' }))
  })

  it('1만 엔 이상 생활용품은 보증 기간을 거래에 적는다', async () => {
    const user = userEvent.setup()
    await open(
      receiptOf({ total_minor: 12_000, items: [item(1, 12_000, { category_id: 'cat-living' })] }),
    )
    expect(screen.getByTestId('receipt-warranty-date')).toHaveValue('2027-12-29')
    await user.click(screen.getByTestId('receipt-save'))
    await waitFor(() => expect(patch).toHaveBeenCalledTimes(1))
    expect(patch.mock.calls[0][0]).toBe('/api/v1/ledger/transactions/{id}')
    expect(bodyOf(patch)).toEqual({ version: 1, warranty_until: '2027-12-29' })
  })

  it('중복 후보를 나란히 보이고, 같은 영수증이면 제외한다', async () => {
    const user = userEvent.setup()
    await open(
      receiptOf({ duplicate_of: 'r0', review_state: 'duplicate' }),
      receiptOf({ id: 'r0', merchant_ko: '중앙 슈퍼 본점' }),
    )
    const box = await screen.findByTestId('duplicate-compare')
    expect(await within(box).findByText('중앙 슈퍼 본점')).toBeInTheDocument()
    await user.click(screen.getByTestId('duplicate-same'))
    await waitFor(() => expect(post.mock.calls[0][0]).toBe('/api/v1/receipts/{id}/reject'))
  })

  it('일본어 화면에는 한글이 없다', async () => {
    receipts.r1 = mismatch()
    await i18n.changeLanguage('ja')
    render(
      <QueryClientProvider client={qc}>
        <MemoryRouter initialEntries={['/receipts/r1']}>
          <Routes>
            <Route path="/receipts/:receiptId" element={<ReceiptPage />} />
          </Routes>
        </MemoryRouter>
      </QueryClientProvider>,
    )
    await screen.findByTestId('receipt-editor')
    await screen.findAllByRole('option', { name: '外食' })
    fireEvent.click(screen.getAllByTestId('receipt-item-button')[0])
    expect(document.body.innerHTML).not.toMatch(/[\u3131-\u318e\uac00-\ud7a3]/)
  })
})
