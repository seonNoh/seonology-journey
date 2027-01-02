import { afterEach, expect, it, vi } from 'vitest'
import { api } from './client'
import { BATCH_LIMIT, batchMedia } from './media'
import type { MediaBatchRequest } from './types'

afterEach(() => vi.restoreAllMocks())

it('여러 사진의 처리는 500장씩 나눠 차례로 보내고 결과를 합친다', async () => {
  const sizes: number[] = []
  vi.spyOn(api, 'POST').mockImplementation((async (
    _path: string,
    { body }: { body: MediaBatchRequest },
  ) => {
    sizes.push(body.items.length)
    expect(body).toMatchObject({ action: 'set_trip', trip_id: 'T' })
    const [first, ...rest] = body.items
    return {
      data: {
        succeeded: rest.map((i) => i.id),
        conflicts: [{ ...first, conflict_reason: 'duplicate' }],
        missing: [],
      },
      response: new Response(null, { status: 200 }),
    }
  }) as never)
  const items = Array.from({ length: BATCH_LIMIT + 2 }, (_, i) => ({ id: `m${i}`, version: 1 }))
  const result = await batchMedia({ action: 'set_trip', trip_id: 'T', items })
  expect(sizes).toEqual([BATCH_LIMIT, 2])
  expect(result.succeeded).toHaveLength(BATCH_LIMIT)
  expect(result.conflicts.map((c) => c.id)).toEqual(['m0', `m${BATCH_LIMIT}`])
})
