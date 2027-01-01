import { useCallback, useMemo } from 'react'
import { useTranslation } from 'react-i18next'
import { useHouseholdSettings } from '@/api/ledger'
import { useMe } from '@/api/settings'

/** 나와 상대의 식별자와 이름. 상대의 식별자는 가구 설정의 분담 비율에만 있다 */
export function usePeople() {
  const { t } = useTranslation()
  const meQuery = useMe()
  const household = useHouseholdSettings()
  const me = meQuery.data
  const shares = household.data?.share_bps
  const mySub = me?.sub
  const partnerName = me?.partner.username ?? t('book.partner')
  const subs = useMemo(
    () => (mySub ? [mySub, ...Object.keys(shares ?? {}).filter((s) => s !== mySub)] : []),
    [mySub, shares],
  )
  const nameOf = useCallback(
    (sub: string) => (sub === mySub ? t('book.me') : partnerName),
    [mySub, partnerName, t],
  )
  return {
    mySub,
    subs,
    nameOf,
    /** 아직 누가 나인지 모른다. 받기 전에 그리면 내 평가가 「상대」로 보인다 */
    loading: meQuery.isLoading || household.isLoading,
  }
}

export type People = ReturnType<typeof usePeople>
