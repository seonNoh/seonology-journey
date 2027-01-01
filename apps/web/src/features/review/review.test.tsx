import { QueryClientProvider, type QueryClient } from '@tanstack/react-query'
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter, Route, Routes, useLocation } from 'react-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { api } from '@/api/client'
import type { ReviewItem } from '@/api/types'
import i18n from '@/app/i18n'
import { createQueryClient } from '@/app/queryClient'
import { ToastProvider, UNDO_MS } from '@/components/Toast'
import { COMMON_REPLIES, receiptOf } from '@/features/receipts/fixtures'
import { resetUploads } from '@/features/receipts/uploads'
import { ReviewPage } from '@/pages/ReviewPage'
import { commandOf } from './shortcuts'

const entry = (
  kind: ReviewItem['kind'],
  id: string,
  over: Partial<ReviewItem> = {},
): ReviewItem => ({
  kind,
  id,
  title: id,
  subtitle: null,
  amount: { minor: 1000, currency: 'JPY' },
  occurred_at: '2026-12-29T09:20:00Z',
  image_url: null,
  category_ids: ['cat-grocery', 'cat-living'],
  reviewer_sub: null,
  version: 3,
  created_at: '2026-12-29T09:21:00Z',
  ...over,
})

let qc: QueryClient
let items: ReviewItem[]
let failNext: boolean
let matchId: string | null
/** 있으면 영수증의 상세 응답을 이 약속이 끝날 때까지 늦춘다 */
let slow: Promise<void> | null
let calls: { method: string; path: string; id?: string; body?: Record<string, unknown> }[]
const reply = (data: unknown, status = 200) => ({ data, response: new Response(null, { status }) })

function Where() {
  return <div data-testid="where">{useLocation().pathname}</div>
}

const show = () =>
  render(
    <QueryClientProvider client={qc}>
      <ToastProvider>
        <MemoryRouter initialEntries={['/review']}>
          <Routes>
            <Route path="/review" element={<ReviewPage />} />
            <Route path="*" element={<Where />} />
          </Routes>
        </MemoryRouter>
      </ToastProvider>
    </QueryClientProvider>,
  )

beforeEach(async () => {
  await i18n.changeLanguage('ko')
  sessionStorage.clear()
  resetUploads()
  vi.useFakeTimers({ shouldAdvanceTime: true })
  qc = createQueryClient()
  calls = []
  failNext = false
  matchId = null
  slow = null
  items = []
  const record =
    (method: string) =>
    async (
      path: string,
      o: {
        params?: { path?: { id: string }; query?: { kind?: string } }
        body?: Record<string, unknown>
      } = {},
    ) => {
      const id = o.params?.path?.id
      if (method !== 'GET') calls.push({ method, path, id, body: o.body })
      if (path === '/api/v1/review') {
        const count = (k: string) => items.filter((i) => i.kind === k).length
        const kind = o.params?.query?.kind
        return reply({
          items: items.filter((i) => !kind || i.kind === kind),
          nextCursor: null,
          counts: Object.fromEntries(
            ['receipt', 'receipt_failed', 'transaction', 'booking'].map((k) => [k, count(k)]),
          ),
        })
      }
      if (path === '/api/v1/receipts/{id}') {
        await slow
        const r = receiptOf({ id })
        if (matchId)
          r.suggested.matches = [
            {
              transaction_id: matchId,
              score: 70,
              merchant_name: 'CARD',
              booked_on: '2026-12-29',
              total: { minor: 1000, currency: 'JPY' },
            },
          ]
        return reply(r)
      }
      if (path === '/api/v1/receipt-scans/{id}')
        return reply({ id, state: 'reading', receipt_ids: [], version: 1 })
      if (method === 'GET') return reply(COMMON_REPLIES[path] ?? { items: [], nextCursor: null })
      if (failNext) {
        failNext = false
        return {
          error: { error: { code: 'VERSION_CONFLICT', message: '' } },
          response: new Response(null, { status: 409 }),
        }
      }
      const done = id ?? (o.body?.items as { id: string }[])[0].id
      items = items.filter((i) => i.id !== done)
      if (path.endsWith(':batch')) return reply({ succeeded: [done], conflicts: [], missing: [] })
      if (path.endsWith('/retry'))
        return reply({ id, state: 'queued', receipt_ids: [], version: 2 })
      const receipt = receiptOf({ id, version: 4 })
      return reply(
        path.endsWith('/confirm') ? { receipt, transaction: { id: 'tx', version: 1 } } : receipt,
      )
    }
  for (const m of ['GET', 'POST', 'PATCH', 'DELETE'] as const)
    vi.spyOn(api, m).mockImplementation(record(m) as never)
})
afterEach(() => {
  qc.clear()
  vi.useRealTimers()
  vi.restoreAllMocks()
})

/** 지금 초점이 있는 곳에서 자판을 누른다 */
const press = (code: string, init: KeyboardEventInit = {}) =>
  act(() => void fireEvent.keyDown(document.activeElement ?? document.body, { code, ...init }))
const wait = (ms: number) => act(() => vi.advanceTimersByTimeAsync(ms))
const card = () => screen.getByTestId('review-card')
const title = () => card().getAttribute('aria-label')

describe('확인함: 자판', () => {
  it('자판만으로 모든 항목을 처리한다', async () => {
    items = [
      entry('receipt', 'A'),
      entry('receipt', 'B'),
      entry('transaction', 'C'),
      entry('receipt', 'D'),
      entry('receipt_failed', 'E', { title: '', amount: null, category_ids: [] }),
    ]
    show()
    await screen.findByTestId('review-card')
    expect(screen.getByTestId('review-count')).toHaveTextContent('남은 5건')
    expect(screen.getByTestId('review-shortcuts')).toBeInTheDocument()

    press('KeyJ')
    expect(title()).toBe('B')
    press('ArrowUp')
    expect(title()).toBe('A')
    press('Enter')
    expect(title()).toBe('B')
    // 다음 카드로 초점이 옮겨져 계속 누를 수 있다
    expect(document.activeElement).toBe(card())
    press('KeyS')
    expect(title()).toBe('C')
    press('Digit2')
    press('KeyC')
    expect(title()).toBe('D')
    press('Delete')
    expect(title()).toBe('읽지 못한 영수증')
    press('KeyL')
    expect(screen.getByTestId('review-show-later')).toBeInTheDocument()
    expect(calls).toEqual([])

    await wait(UNDO_MS)
    await waitFor(() => expect(calls).toHaveLength(5))
    // 요청은 서로 기다리지 않으므로 순서는 보지 않는다
    expect(calls.find((c) => c.id === 'A')?.body).toMatchObject({ version: 3, split_by_item: true })
    expect(calls.find((c) => c.id === 'B')?.body).toMatchObject({ split_by_item: false })
    expect(calls).toContainEqual(
      expect.objectContaining({ path: '/api/v1/receipts/{id}/reject', id: 'D' }),
    )
    expect(calls).toContainEqual(
      expect.objectContaining({
        method: 'PATCH',
        id: 'C',
        body: { version: 3, category_id: 'cat-living' },
      }),
    )
    expect(calls).toContainEqual(
      expect.objectContaining({
        path: '/api/v1/ledger/transactions:batch',
        body: { action: 'confirm', items: [{ id: 'C', version: 4 }] },
      }),
    )
  })

  it('되돌리면 요청을 보내지 않고 카드가 돌아온다. 여러 번 되돌릴 수 있다', async () => {
    items = [entry('receipt', 'A'), entry('receipt', 'B')]
    show()
    await screen.findByTestId('review-card')
    press('KeyC')
    press('KeyL')
    expect(screen.getByTestId('review-empty')).toBeInTheDocument()
    press('KeyZ')
    expect(title()).toBe('B')
    press('KeyZ')
    expect(title()).toBe('A')
    await wait(UNDO_MS * 2)
    expect(calls).toEqual([])
    expect(screen.getByTestId('review-undo')).toBeDisabled()
  })

  it('수정은 확인 화면을 열고, 떠날 때 기다리던 요청을 보낸다', async () => {
    items = [entry('receipt', 'A'), entry('receipt', 'B')]
    show()
    await screen.findByTestId('review-card')
    press('KeyX')
    press('KeyE')
    expect(screen.getByTestId('where')).toHaveTextContent('/receipts/B')
    await waitFor(() => expect(calls.map((c) => c.path)).toEqual(['/api/v1/receipts/{id}/reject']))
  })

  it('실패한 영수증은 다시 읽고, 금액이 없는 영수증은 확정하지 않고 연다', async () => {
    items = [
      entry('receipt_failed', 'F', {
        title: '',
        amount: null,
        subtitle: 'IMAGE_UNREADABLE',
      }),
      entry('receipt', 'N', { amount: null }),
    ]
    show()
    await screen.findByText(/사진이 흐리거나 어둡습니다/)
    press('Enter')
    expect(calls).toEqual([])
    press('KeyR')
    await waitFor(() => expect(calls[0]?.path).toBe('/api/v1/receipt-scans/{id}/retry'))
    await screen.findByText('읽는 중')
    await waitFor(() => expect(title()).toBe('N'))
    press('KeyC')
    expect(screen.getByTestId('where')).toHaveTextContent('/receipts/N')
  })

  it('영수증을 거래에 붙이면 그 거래의 카드도 치우고, 되돌리면 함께 돌아온다', async () => {
    items = [entry('receipt', 'A'), entry('transaction', 'T'), entry('receipt', 'B')]
    matchId = 'T'
    show()
    expect(await screen.findByTestId('review-link')).toHaveAttribute('aria-pressed', 'true')
    press('KeyC')
    expect(title()).toBe('B')
    expect(screen.getByTestId('review-count')).toHaveTextContent('남은 1건')
    press('KeyZ')
    expect(screen.getByTestId('review-count')).toHaveTextContent('남은 3건')
    // 새 거래로 저장하면 그 거래는 따로 확인한다
    fireEvent.click(screen.getByRole('button', { name: '새 거래로 저장' }))
    press('KeyC')
    expect(title()).toBe('T')
    await wait(UNDO_MS)
    await waitFor(() => expect(calls).toHaveLength(1))
    expect(calls[0].body).not.toHaveProperty('transaction_id')
  })

  it('영수증 상세보다 먼저 확정해도 붙인 거래를 따로 확정하지 않는다', async () => {
    items = [entry('receipt', 'A'), entry('transaction', 'T'), entry('receipt', 'B')]
    matchId = 'T'
    let arrive = () => {}
    slow = new Promise((r) => (arrive = r))
    show()
    await screen.findByTestId('review-card')
    press('Enter')
    expect(title()).toBe('T')
    press('KeyC')
    expect(title()).toBe('B')
    await act(async () => arrive())
    await wait(UNDO_MS)
    await waitFor(() => expect(calls).toHaveLength(1))
    expect(calls[0]).toMatchObject({ id: 'A', body: { transaction_id: 'T' } })
    expect(screen.queryByRole('alert')).toBeNull()
  })

  it('영수증 상세가 늦게 오면 그때 붙일 거래의 카드를 치우고, 되돌리면 함께 돌아온다', async () => {
    items = [entry('receipt', 'A'), entry('transaction', 'T'), entry('receipt', 'B')]
    matchId = 'T'
    let arrive = () => {}
    slow = new Promise((r) => (arrive = r))
    show()
    await screen.findByTestId('review-card')
    press('Enter')
    expect(title()).toBe('T')
    await act(async () => arrive())
    await waitFor(() => expect(title()).toBe('B'))
    expect(document.activeElement).toBe(card())
    press('KeyZ')
    expect(screen.getByTestId('review-count')).toHaveTextContent('남은 3건')
    await wait(UNDO_MS * 2)
    expect(calls).toEqual([])
  })

  it('영수증과 관계없는 서버 작업의 실패는 미루기만 한다', async () => {
    items = [
      entry('receipt_failed', 'job', {
        title: 'push.notify',
        amount: null,
        subtitle: 'PROVIDER_UNAVAILABLE',
      }),
    ]
    show()
    expect(await screen.findByText('서버 작업 실패')).toBeInTheDocument()
    for (const id of ['review-retry', 'review-edit', 'review-exclude'])
      expect(screen.queryByTestId(id)).toBeNull()
    for (const code of ['KeyR', 'KeyE', 'KeyX', 'Enter']) press(code)
    await wait(UNDO_MS)
    expect(calls).toEqual([])
    press('KeyL')
    expect(screen.getByTestId('review-show-later')).toBeInTheDocument()
  })

  it('저장에 실패하면 카드가 돌아오고 이유를 알린다', async () => {
    items = [entry('receipt', 'A')]
    show()
    await screen.findByTestId('review-card')
    failNext = true
    press('KeyC')
    expect(screen.queryByTestId('review-card')).toBeNull()
    await wait(UNDO_MS)
    expect(await screen.findByTestId('review-card')).toHaveAttribute('aria-label', 'A')
    expect(screen.getByRole('alert')).toBeInTheDocument()
  })

  it('입력 중이거나 누르고 있거나 조합 키를 함께 누르면 동작하지 않는다', () => {
    const at = (el: Element, init: KeyboardEventInit) => {
      let out: ReturnType<typeof commandOf> = null
      const on = (e: Event) => (out = commandOf(e as KeyboardEvent))
      document.body.append(el)
      window.addEventListener('keydown', on)
      el.dispatchEvent(new KeyboardEvent('keydown', { bubbles: true, ...init }))
      window.removeEventListener('keydown', on)
      el.remove()
      return out
    }
    const div = document.createElement('div')
    const button = document.createElement('button')
    // 한글 입력 상태에서는 key가 달라도 자리는 같다
    expect(at(div, { code: 'KeyC', key: 'ㅊ' })).toBe('confirm')
    expect(at(div, { code: 'KeyC', ctrlKey: true })).toBeNull()
    expect(at(div, { code: 'Enter', repeat: true })).toBeNull()
    expect(at(div, { code: 'KeyJ', repeat: true })).toBe('next')
    expect(at(document.createElement('input'), { code: 'KeyX' })).toBeNull()
    expect(at(document.createElement('select'), { code: 'ArrowDown' })).toBeNull()
    expect(at(button, { code: 'Enter' })).toBeNull()
    expect(at(button, { code: 'KeyC' })).toBe('confirm')
  })
})

describe('확인함: 손과 버튼', () => {
  it('오른쪽으로 밀면 확정, 왼쪽으로 밀면 나중에. 버튼도 같은 일을 한다', async () => {
    items = ['A', 'B', 'C', 'D'].map((id) => entry('receipt', id))
    show()
    await screen.findByTestId('review-card')
    const swipe = (dx: number) => {
      const o = { pointerType: 'touch', pointerId: 1, clientY: 10 }
      fireEvent.pointerDown(card(), { ...o, clientX: 200 })
      fireEvent.pointerMove(card(), { ...o, clientX: 200 + dx })
      fireEvent.pointerUp(card(), { ...o, clientX: 200 + dx })
    }
    swipe(40)
    expect(title()).toBe('A')
    swipe(120)
    expect(title()).toBe('B')
    swipe(-120)
    expect(title()).toBe('C')
    fireEvent.click(screen.getByTestId('review-confirm'))
    expect(title()).toBe('D')
    fireEvent.click(screen.getByTestId('review-later'))
    await wait(UNDO_MS)
    await waitFor(() => expect(calls.map((c) => c.id)).toEqual(['A', 'C']))
    fireEvent.click(screen.getByTestId('review-show-later'))
    expect(title()).toBe('B')
  })

  it('종류로 거르고 건수를 보인다', async () => {
    items = [entry('receipt', 'A'), entry('transaction', 'T'), entry('transaction', 'U')]
    show()
    await screen.findByTestId('review-card')
    expect(screen.getByTestId('review-filter-transaction')).toHaveTextContent('거래 2')
    fireEvent.click(screen.getByTestId('review-filter-transaction'))
    await waitFor(() => expect(title()).toBe('T'))
    expect(screen.queryByTestId('review-total')).toBeNull()
  })

  it('비어 있으면 첫 영수증 안내와 올리는 칸을 보인다', async () => {
    show()
    expect(await screen.findByText('첫 영수증을 등록해 보세요')).toBeInTheDocument()
    expect(screen.getByTestId('receipt-pick')).toBeInTheDocument()
  })

  it('일본어 화면에는 한글이 없다', async () => {
    await i18n.changeLanguage('ja')
    items = [
      entry('receipt', 'A', { title: '中央スーパー', subtitle: '중앙 슈퍼' }),
      entry('receipt_failed', 'E', { title: '', amount: null }),
    ]
    show()
    await screen.findByTestId('review-card')
    await screen.findByText('計算一致')
    expect(document.body.innerHTML).not.toMatch(/[\u3131-\u318e\uac00-\ud7a3]/)
  })
})
