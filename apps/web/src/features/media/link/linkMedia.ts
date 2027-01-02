import { api, ApiError, unwrap } from '@/api/client'
import type { Transaction, TransactionPatchRequest } from '@/api/types'

type Patch = (v: { id: string; body: TransactionPatchRequest }) => Promise<Transaction>

/**
 * 거래의 사진 목록에 이 사진을 넣거나 뺀다. 서버는 목록 전체를 바꾸므로 다른 사진의 연결을 함께 보낸다.
 * 상대가 거래를 먼저 고쳤으면 최신 목록에 다시 적용해 한 번 더 보낸다.
 */
export async function linkMedia(
  patch: Patch,
  tx: Transaction,
  mediaId: string,
  on: boolean,
): Promise<Transaction> {
  const send = (x: Transaction) => {
    const others = x.media_ids.filter((id) => id !== mediaId)
    return patch({
      id: x.id,
      body: { version: x.version, media_ids: on ? [...others, mediaId] : others },
    })
  }
  try {
    return await send(tx)
  } catch (e) {
    if (!(e instanceof ApiError && e.code === 'VERSION_CONFLICT')) throw e
    const latest = await unwrap(
      api.GET('/api/v1/ledger/transactions/{id}', { params: { path: { id: tx.id } } }),
    )
    return send(latest)
  }
}

/** `YYYY-MM-DD`의 `n`일 뒤 */
export function shiftDate(date: string, n: number): string {
  const [y, m, d] = date.split('-').map(Number)
  return new Date(Date.UTC(y, m - 1, d + n)).toISOString().slice(0, 10)
}
