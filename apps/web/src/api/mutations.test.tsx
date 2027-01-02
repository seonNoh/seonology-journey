import type { ReactNode } from 'react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, renderHook, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { api } from './client'
import {
  applyCardChanged,
  applyMediaUpdated,
  qk,
  useCardMutations,
  useMediaInfinite,
  useSettingsPatch,
  useTripMutations,
} from './hooks'
import type { CardChangedData, MediaUpdatedData, PlanCard } from './types'

const reply = (data: unknown, status = 200) =>
  ({ data, response: new Response(null, { status }) }) as never
const card = (version: number, updated_by = 'seon') =>
  ({ id: 'C', trip_id: 'T', title: `v${version}`, version, updated_by }) as PlanCard

let qc: QueryClient
const wrapper = ({ children }: { children: ReactNode }) => (
  <QueryClientProvider client={qc}>{children}</QueryClientProvider>
)
beforeEach(() => {
  qc = new QueryClient()
})
afterEach(() => {
  qc.clear()
  vi.restoreAllMocks()
})

describe('카드', () => {
  it('늦게 도착한 저장 응답이 더 새 실시간 버전을 덮지 않는다', async () => {
    qc.setQueryData(qk.cards('T'), [card(1)])
    const { result } = renderHook(() => useCardMutations('T'), { wrapper })
    vi.spyOn(api, 'PATCH').mockImplementation((async () => {
      applyCardChanged(qc, 'T', {
        action: 'updated',
        card: card(3, 'kkogu'),
        version: 3,
        actor: 'kkogu',
      } as CardChangedData)
      return reply(card(2))
    }) as never)
    await act(() => result.current.patch.mutateAsync({ id: 'C', body: { version: 1 } }))
    expect(qc.getQueryData(qk.cards('T'))).toEqual([card(3, 'kkogu')])
  })
})

describe('여행 되살리기', () => {
  it('응답을 여행 조회에 넣고 숨겨졌던 자료를 다시 읽게 한다', async () => {
    const detail = { trip: { id: 'T' }, days: [] }
    const post = vi.spyOn(api, 'POST').mockResolvedValue(reply(detail))
    for (const key of [qk.trips, qk.cards('T'), qk.cards('U'), qk.vouchers('T', 'C')])
      qc.setQueryData(key, [])
    const { result } = renderHook(() => useTripMutations(), { wrapper })
    await act(() => result.current.restore.mutateAsync('T'))
    expect(post).toHaveBeenCalledWith('/api/v1/trips/{tripId}/restore', {
      params: { path: { tripId: 'T' } },
    })
    expect(qc.getQueryData(qk.trip('T'))).toEqual(detail)
    expect(qc.getQueryState(qk.trips)?.isInvalidated).toBe(true)
    expect(qc.getQueryState(qk.cards('T'))?.isInvalidated).toBe(true)
    expect(qc.getQueryState(qk.vouchers('T', 'C'))?.isInvalidated).toBe(true)
    expect(qc.getQueryState(qk.cards('U'))?.isInvalidated).toBe(false)
  })
})

describe('설정', () => {
  it('저장하면 응답으로 바꾸고, 409이면 설정만 다시 읽게 한다', async () => {
    qc.setQueryData(qk.settings, { version: 1 })
    qc.setQueryData(qk.trips, [])
    const patch = vi.spyOn(api, 'PATCH').mockResolvedValueOnce(reply({ version: 2, theme: 'dark' }))
    const { result } = renderHook(() => useSettingsPatch(), { wrapper })
    await act(() => result.current.mutateAsync({ version: 1, theme: 'dark' }))
    expect(qc.getQueryData(qk.settings)).toEqual({ version: 2, theme: 'dark' })

    patch.mockResolvedValueOnce({
      error: { error: { code: 'VERSION_CONFLICT', message: 'x', currentVersion: 5 } },
      response: new Response(null, { status: 409 }),
    } as never)
    await act(() => result.current.mutateAsync({ version: 2 }).catch(() => undefined))
    expect(qc.getQueryState(qk.settings)?.isInvalidated).toBe(true)
    expect(qc.getQueryState(qk.trips)?.isInvalidated).toBe(false)
  })
})

describe('사진', () => {
  it('목록은 한 번에 100장까지만 요청한다', async () => {
    const get = vi.spyOn(api, 'GET').mockResolvedValue(reply({ items: [], nextCursor: null }))
    const { result } = renderHook(() => useMediaInfinite({ tripId: 'T' }, 200), { wrapper })
    await waitFor(() => expect(result.current.isSuccess).toBe(true))
    expect(get.mock.calls[0][1]).toMatchObject({ params: { query: { tripId: 'T', limit: 100 } } })
  })

  it('실시간 갱신은 쪽으로 나눈 목록과 쪽이 없는 대표 사진을 함께 고친다', () => {
    const covers = [{ id: 'M', ai_status: 'pending' }]
    qc.setQueryData(qk.tripCovers, covers)
    qc.setQueryData(qk.mediaList({}, 48), {
      pages: [{ items: covers, nextCursor: null }],
      pageParams: [undefined],
    })
    applyMediaUpdated(qc, {
      media_id: 'M',
      card_id: null,
      thumb_sm_url: null,
      ai_status: 'done',
      ai_tags: ['바다'],
      burst_group_id: null,
    } as MediaUpdatedData)
    expect(qc.getQueryData(qk.tripCovers)).toMatchObject([
      { id: 'M', ai_status: 'done', ai_tags: ['바다'] },
    ])
    expect(qc.getQueryData(qk.mediaList({}, 48))).toMatchObject({
      pages: [{ items: [{ id: 'M', ai_status: 'done', ai_tags: ['바다'] }] }],
    })
  })
})
