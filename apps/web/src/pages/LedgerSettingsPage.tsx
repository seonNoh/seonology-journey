import { useTranslation } from 'react-i18next'
import { useSearchParams } from 'react-router'
import { Tabs } from '@/components/Tabs'
import { ErrorNotice, Skeleton } from '@/components/ui'
import { LedgerFrame } from '@/features/ledger/LedgerFrame'
import { useLedgerNames } from '@/features/ledger/names'
import { AccountsTab } from '@/features/ledger/settings/AccountsTab'
import { CategoriesTab } from '@/features/ledger/settings/CategoriesTab'
import { HouseholdTab } from '@/features/ledger/settings/HouseholdTab'
import { RulesTab } from '@/features/ledger/settings/RulesTab'

const TABS = ['accounts', 'categories', 'rules', 'household'] as const
type Tab = (typeof TABS)[number]
const VIEWS = {
  accounts: AccountsTab,
  categories: CategoriesTab,
  rules: RulesTab,
  household: HouseholdTab,
}

/** 계정, 분류, 규칙, 가구 설정(`?tab=`) */
export function LedgerSettingsPage() {
  const { t } = useTranslation()
  const names = useLedgerNames()
  const [sp, setSp] = useSearchParams()
  const tab: Tab = TABS.find((x) => x === sp.get('tab')) ?? 'accounts'
  const View = VIEWS[tab]
  return (
    <LedgerFrame title={t('bookSettings.title')} testId="ledger-settings-page">
      <Tabs
        label={t('bookSettings.title')}
        value={tab}
        onChange={(next) => setSp({ tab: next }, { replace: true })}
        items={TABS.map((key) => ({
          key,
          label: t(`bookSettings.tabs.${key}`),
          testId: `settings-tab-${key}`,
          panelId: 'ledger-settings-panel',
        }))}
      />
      <div id="ledger-settings-panel" role="tabpanel">
        {names.loading ? (
          <Skeleton className="h-64" />
        ) : names.failed ? (
          <ErrorNotice
            text={t('common.error')}
            onRetry={names.retry}
            retryLabel={t('common.retry')}
          />
        ) : (
          <View names={names} />
        )}
      </div>
    </LedgerFrame>
  )
}
