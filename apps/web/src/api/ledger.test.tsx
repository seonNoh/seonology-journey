import type { ReactNode } from 'react'
import { QueryClient, QueryClientProvider, type QueryKey } from '@tanstack/react-query'
import { act, renderHook, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { api } from './client'
import { qk } from './keys'
import { useBudgetReplace, useFxRates, useTransactionMutations, useTransactions } from './ledger'
import {
  putReceiptFile,
  sendReceipt,
  useReceiptMutations,
  useReceiptScan,
  useReceiptScanMutations,
} from './receipts'
import { useExpenseMutations } from './trips'
import type { Receipt, Transaction } from './types'

const reply = (data: unknown, status = 200) =>
  ({ data, response: new Response(null, { status }) }) as never
const tx = (version: number) => ({ id: 'X', version }) as Transaction

let qc: QueryClient
const wrapper = ({ children }: { children: ReactNode }) => (
  <QueryClientProvider client={qc}>{children}</QueryClientProvider>
)
const seed = (...keys: QueryKey[]) => keys.forEach((k) => qc.setQueryData(k, []))
const stale = (key: QueryKey) => qc.getQueryState(key)?.isInvalidated

beforeEach(() => {
  qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
})
afterEach(() => {
  qc.clear()
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

describe('거래', () => {
  it('다음 쪽을 커서로 이어서 받는다', async () => {
    const get = vi
      .spyOn(api, 'GET')
      .mockResolvedValueOnce(reply({ items: [tx(1)], nextCursor: 'c1', totals: { count: 2 } }))
      .mockResolvedValueOnce(reply({ items: [tx(2)], nextCursor: null, totals: { count: 2 } }))
    const { result } = renderHook(() => useTransactions({ payer: 'seon' }), { wrapper })
    await waitFor(() => expect(result.current.hasNextPage).toBe(true))
    await act(() => result.current.fetchNextPage())
    await waitFor(() => expect(result.current.hasNextPage).toBe(false))
    expect(get.mock.calls.map((c) => (c[1] as { params: object }).params)).toEqual([
      { query: { payer: 'seon', cursor: undefined, limit: 50 } },
      { query: { payer: 'seon', cursor: 'c1', limit: 50 } },
    ])
  })

  it('저장하면 상세를 채우고 요약, 정산, 계정, 확인함, 여행 지출을 다시 읽는다', async () => {
    const keys = [
      qk.transactionList({}, 50),
      qk.ledgerSummary('2027-01'),
      qk.settlement('a', 'b'),
      qk.accounts(false),
      qk.tripLedger('T'),
      qk.review({}),
      qk.expenses('T'),
      qk.merchants(''),
    ]
    seed(...keys, qk.household)
    qc.setQueryData(qk.transaction('X'), tx(5))
    vi.spyOn(api, 'PATCH').mockResolvedValue(reply(tx(4)))
    const { result } = renderHook(() => useTransactionMutations(), { wrapper })
    await act(() => result.current.patch.mutateAsync({ id: 'X', body: { version: 3 } }))
    // 늦게 온 응답이 더 새 버전을 덮지 않는다
    expect(qc.getQueryData(qk.transaction('X'))).toEqual(tx(5))
    for (const k of keys) expect(stale(k), JSON.stringify(k)).toBe(true)
    expect(stale(qk.household)).toBe(false)
  })

  it('열어 둔 거래를 지워도 404가 될 상세를 바로 다시 읽지 않는다', async () => {
    const get = vi.spyOn(api, 'GET')
    qc.setQueryData(qk.transaction('X'), tx(1))
    const observer = qc.getQueryCache().find({ queryKey: qk.transaction('X') })!
    vi.spyOn(observer, 'isActive').mockReturnValue(true)
    vi.spyOn(api, 'DELETE').mockResolvedValue(reply(undefined, 204))
    const { result } = renderHook(() => useTransactionMutations(), { wrapper })
    await act(() => result.current.remove.mutateAsync('X'))
    expect(stale(qk.transaction('X'))).toBe(true)
    expect(get).not.toHaveBeenCalled()
  })

  it('기존 여행 지출을 저장하거나 지워도 가계부를 다시 읽는다', async () => {
    seed(qk.expenses('T'), qk.ledgerSummary('2027-01'), qk.tripLedger('T'), qk.review({}))
    vi.spyOn(api, 'DELETE').mockResolvedValue(reply(undefined, 204))
    const { result } = renderHook(() => useExpenseMutations('T'), { wrapper })
    await act(() => result.current.remove.mutateAsync('E'))
    for (const k of [qk.expenses('T'), qk.ledgerSummary('2027-01'), qk.tripLedger('T')])
      expect(stale(k), JSON.stringify(k)).toBe(true)
  })

  it('예산 저장은 예산과 요약만, 환율은 순서와 관계없이 한 번만 읽는다', async () => {
    seed(qk.budgets({ month: '2027-01-01' }), qk.ledgerSummary('2027-01'), qk.settlements)
    vi.spyOn(api, 'PUT').mockResolvedValue(reply({ items: [], nextCursor: null }))
    const { result } = renderHook(() => useBudgetReplace(), { wrapper })
    await act(() => result.current.mutateAsync({ month: '2027-01-01', budgets: [] }))
    expect(stale(qk.budgets({ month: '2027-01-01' }))).toBe(true)
    expect(stale(qk.settlements)).toBe(false)

    const get = vi.spyOn(api, 'GET').mockResolvedValue(reply({ rates: {} }))
    const fx = renderHook(({ q }) => useFxRates('2027-01-01', 'JPY', q), {
      wrapper,
      initialProps: { q: ['USD', 'KRW'] },
    })
    await waitFor(() => expect(fx.result.current.isSuccess).toBe(true))
    fx.rerender({ q: ['KRW', 'USD'] })
    expect(get).toHaveBeenCalledTimes(1)
  })
})

describe('영수증', () => {
  const file = (name: string, type = 'image/jpeg') => new File([name], name, { type })
  const target = (n: number) => ({
    url: `https://storage.example/${n}`,
    method: 'PUT' as const,
    headers: { 'Content-Type': 'image/jpeg' },
    expires_at: '',
  })

  it('쪽 순서대로 등록하고 올린 뒤 인식을 시작한다. 저장소에는 토큰을 보내지 않는다', async () => {
    const log: string[] = []
    const put = vi.fn(async (url: string, init: RequestInit) => {
      log.push(`PUT ${url} ${await (init.body as File).text()}`)
      return new Response(null, { status: 200 })
    })
    vi.stubGlobal('fetch', put)
    const post = vi.spyOn(api, 'POST').mockImplementation((async (path: string) => {
      log.push(path)
      return path.endsWith('/submit')
        ? reply({ id: 'S', state: 'queued' }, 202)
        : reply({
            scan: { id: 'S', state: 'uploading' },
            // 서버가 쪽을 다른 순서로 주어도 번호로 맞춘다
            uploads: [
              { page: 2, target: target(2) },
              { page: 1, target: target(1) },
            ],
            duplicate_receipt_ids: [],
          })
    }) as never)
    const onCreated = vi.fn(() => log.push('created'))
    await sendReceipt(qc, [file('a'), file('b')], { source: 'web', onCreated })
    expect(log).toEqual([
      '/api/v1/receipt-scans',
      'created',
      'PUT https://storage.example/2 b',
      'PUT https://storage.example/1 a',
      '/api/v1/receipt-scans/{id}/submit',
    ])
    const { body } = post.mock.calls[0][1] as unknown as {
      body: { id: string; files: { page: number; sha256_hex: string }[] }
    }
    expect(body.id).toMatch(/^[0-9a-f-]{36}$/)
    expect(body.files.map((f) => f.page)).toEqual([1, 2])
    expect(body.files[0].sha256_hex).toMatch(/^[0-9a-f]{64}$/)
    expect(put.mock.calls[0][1].headers).toEqual({ 'Content-Type': 'image/jpeg' })
    expect(qc.getQueryData(qk.receiptScan('S'))).toMatchObject({ state: 'queued' })
  })

  it('받지 않는 형식은 등록하지 않고, 저장소 오류이면 인식을 시작하지 않는다', async () => {
    const post = vi.spyOn(api, 'POST').mockResolvedValue(
      reply({
        scan: { id: 'S', state: 'uploading' },
        uploads: [{ page: 1, target: target(1) }],
        duplicate_receipt_ids: [],
      }),
    )
    await expect(sendReceipt(qc, [file('a', 'image/heic')], { source: 'web' })).rejects.toThrow()
    expect(post).not.toHaveBeenCalled()
    vi.stubGlobal('fetch', async () => new Response(null, { status: 403 }))
    await expect(sendReceipt(qc, [file('a')], { source: 'web' })).rejects.toMatchObject({
      code: 'PROVIDER_UNAVAILABLE',
    })
    expect(post).toHaveBeenCalledTimes(1)
    vi.stubGlobal('fetch', async () => {
      throw new TypeError('Failed to fetch')
    })
    await expect(putReceiptFile(target(1), file('a'))).rejects.toMatchObject({ code: 'NETWORK' })
  })

  it('확인하면 영수증과 거래를 채우고 목록을 다시 읽는다', async () => {
    seed(qk.receiptList({}, 50), qk.review({}), qk.ledgerSummary('2027-01'), qk.priceHistory('a'))
    const receipt = { id: 'R', version: 2 } as Receipt
    vi.spyOn(api, 'POST').mockResolvedValue(reply({ receipt, transaction: tx(1) }))
    const { result } = renderHook(() => useReceiptMutations(), { wrapper })
    await act(() => result.current.confirm.mutateAsync({ id: 'R', body: { version: 1 } }))
    expect(qc.getQueryData(qk.receipt('R'))).toEqual(receipt)
    expect(qc.getQueryData(qk.transaction('X'))).toEqual(tx(1))
    for (const k of [qk.receiptList({}, 50), qk.review({}), qk.priceHistory('a')])
      expect(stale(k), JSON.stringify(k)).toBe(true)
  })

  it('인식이 끝나면 상태를 그만 읽고, 지우면 캐시에서 뺀다', async () => {
    vi.spyOn(api, 'GET').mockResolvedValue(reply({ id: 'S', state: 'done' }))
    const scan = renderHook(() => useReceiptScan('S'), { wrapper })
    await waitFor(() => expect(scan.result.current.data?.state).toBe('done'))
    const query = qc.getQueryCache().find({ queryKey: qk.receiptScan('S') })!
    const interval = (query.observers[0].options as { refetchInterval: (q: unknown) => unknown })
      .refetchInterval
    expect(interval(query)).toBe(false)
    expect(interval({ state: { status: 'success', data: { state: 'reading' } } })).toBe(3000)
    scan.unmount()
    vi.spyOn(api, 'DELETE').mockResolvedValue(reply(undefined, 204))
    const { result } = renderHook(() => useReceiptScanMutations(), { wrapper })
    await act(() => result.current.remove.mutateAsync('S'))
    expect(qc.getQueryData(qk.receiptScan('S'))).toBeUndefined()
  })
})
