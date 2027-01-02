import { QueryClientProvider, type QueryClient } from '@tanstack/react-query'
import { act, render, renderHook, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { api } from '@/api/client'
import type { MediaBatchRequest, MediaItem } from '@/api/types'
import i18n from '@/app/i18n'
import { createQueryClient } from '@/app/queryClient'
import { ToastProvider } from '@/components/Toast'
import { setHidden, useDeletedIds } from '@/features/trips/deletedIds'
import { daysLeft, MediaBin } from './MediaBin'
import { restoreItems } from './useMediaTrash'

const ok = (data: unknown) => ({ data, response: new Response(null, { status: 200 }) })
let qc: QueryClient
beforeEach(async () => {
  await i18n.changeLanguage('ko')
  qc = createQueryClient()
})
afterEach(() => {
  vi.restoreAllMocks()
  qc.clear()
})

it('버전이 다른 사진은 서버가 알려 준 버전으로 한 번만 더 되살린다', async () => {
  const sent: MediaBatchRequest[] = []
  const done = await restoreItems(
    async (body) => {
      sent.push(body)
      return sent.length === 1
        ? {
            succeeded: ['a'],
            conflicts: [
              { id: 'b', version: 8 },
              { id: 'c', version: 3, conflict_reason: 'duplicate' },
            ],
            missing: ['d'],
          }
        : { succeeded: ['b'], conflicts: [], missing: [] }
    },
    ['a', 'b', 'c', 'd'].map((id) => ({ id, version: 2 })),
  )
  expect(done).toEqual(['a', 'b'])
  expect(sent[1]).toEqual({ action: 'restore', items: [{ id: 'b', version: 8 }] })
})

it('30일에서 지난 날을 뺀다', () => {
  const now = Date.parse('2027-01-02T00:00:00Z')
  expect(daysLeft('2027-01-01T12:00:00Z', now)).toBe(30)
  expect(daysLeft('2026-12-23T00:00:00Z', now)).toBe(20)
  expect(daysLeft('2026-11-01T00:00:00Z', now)).toBe(0)
})

it('휴지통에서 복원하면 이 화면에서 숨긴 표시도 푼다', async () => {
  let trash = [
    {
      id: 'm1',
      media_type: 'photo',
      version: 5,
      created_at: '2026-12-03T03:00:00Z',
      deleted_at: new Date().toISOString(),
    } as MediaItem,
  ]
  vi.spyOn(api, 'GET').mockImplementation((async () =>
    ok({ items: trash, nextCursor: null })) as never)
  const post = vi.spyOn(api, 'POST').mockImplementation((async () => {
    trash = []
    return ok({ succeeded: ['m1'], conflicts: [], missing: [] })
  }) as never)
  act(() => setHidden('m1', true))
  const hidden = renderHook(() => useDeletedIds())
  render(
    <QueryClientProvider client={qc}>
      <ToastProvider>
        <MediaBin />
      </ToastProvider>
    </QueryClientProvider>,
  )
  await userEvent.click(await screen.findByTestId('media-bin-item'))
  await userEvent.click(screen.getByTestId('media-bin-restore'))
  await waitFor(() => expect(hidden.result.current.has('m1')).toBe(false))
  expect(post).toHaveBeenCalledExactlyOnceWith('/api/v1/media:batch', {
    body: { action: 'restore', items: [{ id: 'm1', version: 5 }] },
  })
  expect(await screen.findByTestId('media-bin-empty')).toBeInTheDocument()
})
