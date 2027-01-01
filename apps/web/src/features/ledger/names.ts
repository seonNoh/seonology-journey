import { useCallback, useMemo } from 'react'
import { useTranslation } from 'react-i18next'
import { useAccounts, useHouseholdSettings, useLedgerCategories } from '@/api/ledger'
import { useMe } from '@/api/settings'
import type { LedgerAccount, LedgerCategory } from '@/api/types'
import type { IconName } from '@/components/Icon'
import { categoryIcon } from '@/components/moreIcons'
import { todayIn } from '@/lib/format'

const NO_CATEGORIES: LedgerCategory[] = []
const NO_ACCOUNTS: LedgerAccount[] = []

/**
 * 거래의 ID를 화면의 이름으로 바꾼다.
 * 상대가 비공개로 둔 계정은 목록에 없으므로 「개인 계정」으로 쓴다.
 */
export function useLedgerNames() {
  const { t, i18n } = useTranslation()
  const ja = i18n.language.startsWith('ja')
  const me = useMe()
  const household = useHouseholdSettings()
  const categoryQuery = useLedgerCategories()
  const accountQuery = useAccounts(true)
  const categories = categoryQuery.data ?? NO_CATEGORIES
  const accounts = accountQuery.data ?? NO_ACCOUNTS

  const mySub = me.data?.sub
  // 상대의 식별자는 가구 설정의 분담 비율에만 있다
  const partnerSub = Object.keys(household.data?.share_bps ?? {}).find((s) => mySub && s !== mySub)
  const partnerName = me.data?.partner.username ?? t('book.partner')

  const categoryById = useMemo(() => new Map(categories.map((c) => [c.id, c])), [categories])
  const accountById = useMemo(() => new Map(accounts.map((a) => [a.id, a])), [accounts])

  const categoryName = useCallback(
    (id: string | null | undefined) => {
      const c = id ? categoryById.get(id) : undefined
      return c ? (ja ? c.name_ja : c.name_ko) : t('book.noCategory')
    },
    [categoryById, ja, t],
  )
  const iconOf = useCallback(
    (id: string | null | undefined): IconName =>
      categoryIcon((id && categoryById.get(id)?.icon) || 'tag'),
    [categoryById],
  )
  const accountName = useCallback(
    (id: string) => accountById.get(id)?.name ?? t('book.privateAccount'),
    [accountById, t],
  )
  /** 식별자가 없으면 공동이다 */
  const personName = useCallback(
    (sub: string | null | undefined) =>
      !sub ? t('book.shared') : sub === mySub ? t('book.me') : partnerName,
    [mySub, partnerName, t],
  )

  return {
    ja,
    mySub,
    partnerSub,
    partnerName,
    household: household.data,
    startDay: household.data?.month_start_day ?? 1,
    today: todayIn(me.data?.home_tz),
    homeTz: me.data?.home_tz,
    categories,
    accounts,
    accountById,
    categoryById,
    categoryName,
    iconOf,
    accountName,
    personName,
    /** 이름을 아직 받지 못했다. 받기 전에 「개인 계정」으로 그리지 않는다 */
    loading:
      me.isLoading || household.isLoading || categoryQuery.isLoading || accountQuery.isLoading,
    failed: categoryQuery.isError || accountQuery.isError || household.isError,
    retry: () => {
      for (const q of [me, household, categoryQuery, accountQuery]) if (q.isError) void q.refetch()
    },
  }
}

export type LedgerNames = ReturnType<typeof useLedgerNames>
