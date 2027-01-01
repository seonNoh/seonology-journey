import type { ReactNode } from 'react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, renderHook } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { ApiError } from '@/api/client'
import { qk } from '@/api/keys'

const notify = vi.hoisted(() => vi.fn())
vi.mock('@/components/Toast', () => ({ useToast: () => ({ notify }) }))
vi.mock('react-i18next', () => {
  const t = (k: string) => (k === 'error.conflict.settings' ? k : `[${k}]`)
  return { useTranslation: () => ({ t }) }
})

import { useErrorReporter } from './useErrorReporter'

const KEYS = [
  qk.trips,
  qk.trip('T'),
  qk.cards('T'),
  qk.cards('U'),
  qk.checklists('T'),
  qk.expenses('T'),
  qk.media,
  qk.settings,
  qk.me,
]
let qc: QueryClient
const report = () =>
  renderHook(() => useErrorReporter(), {
    wrapper: ({ children }: { children: ReactNode }) => (
      <QueryClientProvider client={qc}>{children}</QueryClientProvider>
    ),
  }).result.current
const stale = () => KEYS.filter((k) => qc.getQueryState(k)?.isInvalidated)
const conflict = new ApiError(409, 'VERSION_CONFLICT', 'raw', 2)

beforeEach(() => {
  notify.mockReset()
  qc = new QueryClient()
  for (const key of KEYS) qc.setQueryData(key, [])
})

describe('useErrorReporter', () => {
  it('409이면 충돌한 자료의 조회만 무효화한다', () => {
    const fn = report()
    act(() => expect(fn(conflict, 'card')).toBe('conflict'))
    expect(stale()).toEqual([qk.cards('T'), qk.cards('U')])
    expect(notify).toHaveBeenCalledWith('[error.conflict.card]', 'error')
  })

  it.each([
    ['transaction', qk.transaction('X')],
    ['receipt', qk.receipt('R')],
    ['budget', qk.budgets({ month: '2027-01-01' })],
    ['account', qk.accounts(false)],
    ['category', qk.ledgerCategories],
    ['rule', qk.categoryRules],
    ['household', qk.household],
  ] as const)('가계부 자료 %s의 충돌', (resource, key) => {
    qc.setQueryData(key, [])
    const fn = report()
    act(() => void fn(conflict, resource))
    expect(qc.getQueryState(key)?.isInvalidated).toBe(true)
    expect(stale()).toEqual([])
    expect(notify).toHaveBeenCalledWith(`[error.conflict.${resource}]`, 'error')
  })

  it('조회 키를 넘기면 그 키만 무효화한다', () => {
    const fn = report()
    act(() => void fn(conflict, 'card', [qk.cards('T')]))
    expect(stale()).toEqual([qk.cards('T')])
  })

  it('자료별 문구가 없으면 공통 충돌 문구를 쓴다', () => {
    const fn = report()
    act(() => void fn(conflict, 'settings'))
    expect(stale()).toEqual([qk.settings])
    expect(notify).toHaveBeenCalledWith('[error.VERSION_CONFLICT]', 'error')
  })

  it('409가 아니면 무효화하지 않는다', () => {
    const fn = report()
    act(() => expect(fn(new ApiError(501, 'NOT_IMPLEMENTED', 'raw'), 'card')).toBe('error'))
    expect(stale()).toEqual([])
    expect(notify).toHaveBeenCalledWith('[error.NOT_IMPLEMENTED]', 'error')
  })
})
