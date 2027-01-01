import { useCallback } from 'react'
import { useQueryClient, type QueryKey } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { ApiError } from '@/api/client'
import { qk, qkAll } from '@/api/keys'
import { useToast } from '@/components/Toast'

export type Resource =
  | 'card'
  | 'trip'
  | 'day'
  | 'media'
  | 'expense'
  | 'checklist'
  | 'settings'
  | 'transaction'
  | 'receipt'
  | 'budget'
  | 'account'
  | 'category'
  | 'rule'
  | 'household'

/** 버전 충돌이 났을 때 다시 읽을 조회 */
const CONFLICT_KEYS: Record<Resource, readonly QueryKey[]> = {
  card: [qkAll.cards],
  trip: [qk.trips, qkAll.trip],
  day: [qkAll.trip],
  media: [qk.media, qkAll.vouchers],
  expense: [qkAll.expenses],
  checklist: [qkAll.checklists],
  settings: [qk.settings],
  transaction: [qk.ledger, qkAll.review],
  receipt: [qk.receipts, qkAll.review],
  budget: [qkAll.budgets],
  account: [qkAll.accounts],
  category: [qk.ledgerCategories],
  rule: [qk.categoryRules],
  household: [qk.household],
}

/** 번역이 있으면 문구를, 없으면 undefined를 돌려준다(i18next는 없는 키를 그대로 돌려준다) */
function translated(t: (k: string) => string, key: string): string | undefined {
  const text = t(key)
  return text === key ? undefined : text
}

/** 오류 응답을 사용자 문구로 바꾼다. 서버 메시지 원문은 쓰지 않으며, 번역이 없는 코드는 공통 문구로 알린다 */
export function errorText(t: (k: string) => string, err: unknown): string {
  if (err instanceof ApiError) return translated(t, `error.${err.code}`) ?? t('common.error')
  return err instanceof Error ? err.message : t('common.error')
}

/**
 * 쓰기 실패를 알린다. 버전 충돌(409)이면 설계서 7.3 문구로 알리고 충돌한 자료의 조회만 다시 읽는다.
 * 여행이나 카드가 정해져 있으면 `queryKeys`로 범위를 더 좁힌다.
 * 돌려주는 값이 `conflict`이면 호출자는 열려 있는 편집 내용을 최신 값으로 바꿔야 한다.
 */
export function useErrorReporter() {
  const { t } = useTranslation()
  const { notify } = useToast()
  const qc = useQueryClient()
  return useCallback(
    (
      err: unknown,
      resource: Resource = 'card',
      queryKeys: readonly QueryKey[] = CONFLICT_KEYS[resource],
    ): 'conflict' | 'error' => {
      if (err instanceof ApiError && err.code === 'VERSION_CONFLICT') {
        notify(translated(t, `error.conflict.${resource}`) ?? errorText(t, err), 'error')
        for (const queryKey of queryKeys) void qc.invalidateQueries({ queryKey })
        return 'conflict'
      }
      notify(errorText(t, err), 'error')
      return 'error'
    },
    [t, notify, qc],
  )
}
