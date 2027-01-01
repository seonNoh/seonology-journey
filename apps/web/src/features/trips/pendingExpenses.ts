import type { Money, Transaction } from '@/api/types'

/**
 * 삭제를 기다리는 지출. 서버의 요약에는 아직 들어 있으므로 화면에서 그 금액을 뺀다.
 * 목록과 요약은 따로 도착한다. 삭제 요청을 보낸 뒤에 받은 요약에서는 다시 빼지 않는다.
 */
interface Held {
  tx: Transaction
  /** 삭제 요청을 보낸 시각. 보내기 전에는 없다 */
  sentAt?: number
}

const held = new Map<string, Held>()

export function holdExpense(tx: Transaction): void {
  held.set(tx.id, { tx })
}

export function markSent(id: string, now: number = Date.now()): void {
  const h = held.get(id)
  if (h) h.sentAt = now
}

/** 휴지통에서 되살린 거래는 버전이 올라간다. 삭제한 뒤에 버전이 오른 거래는 다시 보인다 */
export function isHeldOut(tx: Transaction, deleted: ReadonlySet<string>): boolean {
  if (!deleted.has(tx.id)) return false
  const h = held.get(tx.id)
  return !(h?.sentAt !== undefined && tx.version > h.tx.version)
}

/** `updatedAt`에 받은 요약에 아직 들어 있는 삭제할 지출 */
export function pendingIn(
  tripId: string,
  deleted: ReadonlySet<string>,
  updatedAt: number,
): Transaction[] {
  return [...held.values()]
    .filter(
      ({ tx, sentAt }) =>
        tx.trip_id === tripId && deleted.has(tx.id) && (sentAt === undefined || updatedAt < sentAt),
    )
    .map(({ tx }) => tx)
}

/** 환불은 쓴 돈을 줄인다 */
const sign = (tx: Transaction) => (tx.type === 'refund' ? -1 : 1)

export function spentIn(spent: readonly Money[], currency: string, pending: Transaction[]): number {
  return pending
    .filter((tx) => tx.total.currency === currency)
    .reduce(
      (sum, tx) => sum - sign(tx) * tx.total.minor,
      spent.find((m) => m.currency === currency)?.minor ?? 0,
    )
}

export const pendingJpy = (pending: Transaction[]): number =>
  pending.reduce((sum, tx) => sum + sign(tx) * tx.base_minor_jpy, 0)
