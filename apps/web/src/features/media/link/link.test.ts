import { afterEach, expect, it, vi } from 'vitest'
import { api, ApiError } from '@/api/client'
import type { Transaction, TransactionPatchRequest } from '@/api/types'
import { linkMedia, shiftDate } from './linkMedia'

afterEach(() => vi.restoreAllMocks())
const tx = (version: number, media_ids: string[]) =>
  ({ id: 't', version, media_ids }) as Transaction

it('다른 사진의 연결을 유지하며 넣고 뺀다', async () => {
  const sent: TransactionPatchRequest[] = []
  const patch = async ({ body }: { body: TransactionPatchRequest }) => {
    sent.push(body)
    return tx(2, [])
  }
  await linkMedia(patch, tx(1, ['a', 'b']), 'm', true)
  await linkMedia(patch, tx(1, ['a', 'm', 'b']), 'm', false)
  expect(sent).toEqual([
    { version: 1, media_ids: ['a', 'b', 'm'] },
    { version: 1, media_ids: ['a', 'b'] },
  ])
})

it('버전이 다르면 최신 목록에 다시 적용하고, 다른 오류는 다시 보내지 않는다', async () => {
  vi.spyOn(api, 'GET').mockResolvedValue({
    data: tx(6, ['a', 'new']),
    response: new Response(null, { status: 200 }),
  } as never)
  const patch = vi
    .fn()
    .mockRejectedValueOnce(new ApiError(409, 'VERSION_CONFLICT', 'raw'))
    .mockResolvedValueOnce(tx(7, []))
  await linkMedia(patch, tx(1, ['a']), 'm', true)
  expect(patch).toHaveBeenLastCalledWith({
    id: 't',
    body: { version: 6, media_ids: ['a', 'new', 'm'] },
  })
  const broken = vi.fn().mockRejectedValue(new ApiError(400, 'VALIDATION_FAILED', 'raw'))
  await expect(linkMedia(broken, tx(1, []), 'm', true)).rejects.toThrow()
  expect(broken).toHaveBeenCalledOnce()
})

it('날짜를 옮길 때 달과 해를 넘긴다', () => {
  expect(shiftDate('2026-12-31', 1)).toBe('2027-01-01')
  expect(shiftDate('2026-03-01', -1)).toBe('2026-02-28')
})
