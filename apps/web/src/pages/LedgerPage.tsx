import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { useLedgerSummary } from '@/api/ledger'
import { HeaderPortal } from '@/components/HeaderSlots'
import { Icon, type IconName } from '@/components/Icon'
import { Tabs } from '@/components/Tabs'
import { TwoPane } from '@/components/TwoPane'
import { ErrorNotice, Skeleton } from '@/components/ui'
import { Section } from '@/features/ledger/LedgerFrame'
import { ListFilters } from '@/features/ledger/ListFilters'
import { useLedgerNames, type LedgerNames } from '@/features/ledger/names'
import {
  BudgetBars,
  BudgetSummary,
  ReviewLink,
  Shortcuts,
  SpentHero,
  Trend,
} from '@/features/ledger/Overview'
import { TransactionList } from '@/features/ledger/TransactionList'
import { useLedgerParams } from '@/features/ledger/useLedgerParams'
import { errorText } from '@/hooks/useErrorReporter'
import { useMediaQuery } from '@/hooks/useMediaQuery'

function HeaderLink({ to, icon, label }: { to: string; icon: IconName; label: string }) {
  return (
    <Link
      to={to}
      aria-label={label}
      title={label}
      className="motion-press flex h-12 w-12 items-center justify-center rounded-pill text-text-sub hover:bg-bg-weak active:bg-bg-soft"
    >
      <Icon name={icon} size={20} />
    </Link>
  )
}

/** 가계부 첫 화면과 거래 목록(문서 03 「가계부」) */
export function LedgerPage() {
  const { t } = useTranslation()
  const names = useLedgerNames()
  return (
    <div className="mx-auto max-w-page" data-testid="ledger-page">
      <HeaderPortal slot="title">{t('nav.ledger')}</HeaderPortal>
      <HeaderPortal slot="right">
        <div className="flex items-center">
          <HeaderLink to="/ledger/prices" icon="tag" label={t('bookSettings.prices.title')} />
          <HeaderLink to="/ledger/settings" icon="settings" label={t('bookSettings.title')} />
        </div>
      </HeaderPortal>
      <h1 className="sr-only">{t('nav.ledger')}</h1>
      {/* 월 시작일을 알기 전에 그리면 다른 달의 금액이 잠깐 보인다 */}
      {names.loading ? (
        <div className="flex flex-col gap-6 p-4 lg:px-8" role="status" aria-busy>
          <span className="sr-only">{t('common.loading')}</span>
          <Skeleton className="h-14 w-60" />
          <Skeleton className="h-40" />
          <Skeleton className="h-40" />
        </div>
      ) : (
        <Content names={names} />
      )}
    </div>
  )
}

type NarrowTab = 'list' | 'trend' | 'budget'

function Content({ names }: { names: LedgerNames }) {
  const { t } = useTranslation()
  const wide = useMediaQuery('(min-width: 640px)')
  const params = useLedgerParams(names.today, names.startDay)
  const summary = useLedgerSummary(params.month)
  const [tab, setTab] = useState<NarrowTab>('list')
  const { month } = params
  const data = summary.data

  const failed = names.failed ? (
    <ErrorNotice text={t('common.error')} onRetry={names.retry} retryLabel={t('common.retry')} />
  ) : null
  const pending = summary.error ? (
    <ErrorNotice
      text={errorText(t, summary.error)}
      onRetry={() => void summary.refetch()}
      retryLabel={t('common.retry')}
    />
  ) : (
    <Skeleton className="h-40" />
  )

  const hero = data ? <SpentHero summary={data} month={month} /> : pending
  const budget = data ? <BudgetSummary summary={data} month={month} /> : null
  const trend = data ? <Trend summary={data} names={names} /> : null
  const review = <ReviewLink count={data?.review_count ?? 0} />
  const list = (
    <div className="flex flex-col gap-4">
      <ListFilters params={params} names={names} />
      <TransactionList filters={params.filters} names={names} />
    </div>
  )
  const bars = (
    <Section
      id="ledger-budgets"
      title={t('book.monthBudget', { month: Number(month.slice(5)) })}
      action={
        <Link
          to={`/ledger/budgets?month=${month}`}
          className="flex min-h-12 shrink-0 items-center text-sub font-semibold text-brand-text"
        >
          {t('common.edit')}
        </Link>
      }
    >
      {data ? <BudgetBars summary={data} names={names} /> : <Skeleton className="h-40" />}
    </Section>
  )

  if (wide)
    return (
      <TwoPane
        // 1024px부터는 추이와 거래가 넓은 쪽이다(문서 03의 웹 가계부 그림)
        className="lg:grid-cols-[minmax(0,1fr)_380px]"
        left={
          <div className="flex flex-col gap-8 px-4 py-6 lg:px-8">
            {failed}
            {hero}
            {trend}
            <Section id="ledger-transactions" title={t('book.transactions')}>
              {list}
            </Section>
          </div>
        }
        right={
          // 거래를 내려 보는 동안에도 예산이 보인다
          <div className="flex flex-col gap-8 px-4 py-6 lg:sticky lg:top-[calc(var(--bar-h)+var(--safe-top))] lg:max-h-[calc(100dvh-var(--bar-h)-var(--safe-top))] lg:overflow-auto">
            {budget}
            <Shortcuts month={month} />
            {review}
            {bars}
          </div>
        }
      />
    )

  return (
    <div className="flex flex-col gap-6 px-4 py-6">
      {failed}
      {hero}
      {budget}
      <Shortcuts month={month} />
      {review}
      <Tabs
        label={t('nav.ledger')}
        value={tab}
        onChange={setTab}
        items={[
          { key: 'list', label: t('book.transactions'), testId: 'tab-list', panelId: 'ledger-tab' },
          { key: 'trend', label: t('book.trend'), testId: 'tab-trend', panelId: 'ledger-tab' },
          {
            key: 'budget',
            label: t('bookSettings.budget.title'),
            testId: 'tab-budget',
            panelId: 'ledger-tab',
          },
        ]}
      />
      <div id="ledger-tab" role="tabpanel">
        {tab === 'list' ? list : tab === 'trend' ? trend : bars}
      </div>
    </div>
  )
}
