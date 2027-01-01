import { PAGE_LIMIT } from '@/api/client'
import { useTransactions } from '@/api/ledger'
import type { Receipt } from '@/api/types'

/**
 * 이 가게에 몇 번째로 간 것인지. 영수증 응답에 횟수가 없어 같은 가게의 지출을 센다.
 * 가게를 모르거나 한 쪽을 넘게 많으면 null이다.
 */
export function useVisits(r: Receipt): number | null {
  const known = !!r.merchant_id && !!r.merchant_name && !!r.issued_on && r.kind === 'sale'
  const { data, isPlaceholderData } = useTransactions(
    { q: r.merchant_name ?? '', type: 'expense', to: r.issued_on ?? undefined },
    PAGE_LIMIT,
    known,
  )
  const page = data?.pages[0]
  if (!known || !page || isPlaceholderData || page.nextCursor) return null
  const before = page.items.filter(
    (tx) => tx.merchant_id === r.merchant_id && tx.id !== r.transaction_id,
  )
  return before.length + 1
}
