import { useTranslation } from 'react-i18next'
import { useLedgerCategories, useTripLedger } from '@/api/ledger'
import type { TripLedgerSummary } from '@/api/types'
import { Card } from '@/components/Card'
import { RatioBar } from '@/components/Chart'
import { Icon } from '@/components/Icon'
import { Progress } from '@/components/Progress'
import { useMoneyText } from '@/components/TransactionRow'
import { ErrorNotice, Skeleton } from '@/components/ui'
import { jpy } from '@/lib/money'
import { useDeletedIds } from './deferredDelete'
import { pendingIn, pendingJpy } from './pendingExpenses'

/** 여행의 쓴 돈과 남은 돈, 하루 지출의 비교, 분류별 금액 */
export function TripBudgetOverview({ tripId }: { tripId: string }) {
  const { t } = useTranslation()
  const deleted = useDeletedIds()
  const q = useTripLedger(tripId)
  if (q.isError && !q.data)
    return (
      <ErrorNotice
        text={t('common.error')}
        retryLabel={t('common.retry')}
        onRetry={() => void q.refetch()}
      />
    )
  if (!q.data) return <Skeleton className="h-40 w-full rounded-card" />
  const spent = q.data.spent_minor_jpy - pendingJpy(pendingIn(tripId, deleted, q.dataUpdatedAt))
  return (
    <>
      <SpendCard summary={q.data} spent={spent} />
      <DayCompare summary={q.data} />
      {q.data.categories.length > 0 ? <CategoryAmounts summary={q.data} /> : null}
    </>
  )
}

function SpendCard({ summary, spent }: { summary: TripLedgerSummary; spent: number }) {
  const { t } = useTranslation()
  const money = useMoneyText()
  const yen = (minor: number) => money(jpy(minor))
  const budget = summary.budget_minor_jpy ?? null
  // 결제 전 예약금은 이미 쓰기로 한 돈이다
  const left = budget === null ? null : budget - spent - summary.reserved_minor_jpy
  const today = summary.allowance_today_minor_jpy ?? null
  const leftText =
    left === null
      ? ''
      : left < 0
        ? t('expense.budget.over', { amount: yen(-left) })
        : t('expense.budget.left', { amount: yen(left) })
  return (
    <Card as="section" aria-labelledby="sec-trip-spent" data-testid="trip-spend">
      <div className="flex flex-col gap-4">
        <div className="flex flex-col gap-1">
          <h2 id="sec-trip-spent" className="text-sub text-text-sub">
            {t('expense.budget.spent')}
          </h2>
          <p className="text-title-lg tabular-nums" data-testid="trip-spent">
            {yen(spent)}
          </p>
        </div>
        {budget === null || left === null ? (
          <p className="text-sub text-muted">{t('expense.budget.none')}</p>
        ) : (
          <div className="flex flex-col gap-2" data-testid="trip-left">
            <Progress
              value={spent + summary.reserved_minor_jpy}
              max={budget}
              label={t('expense.budget.of', {
                amount: summary.budgets.map(money).join(' + '),
              })}
              valueText={leftText}
              tone={left < 0 ? 'error' : 'brand'}
            />
            {left < 0 ? (
              <p className="flex items-center gap-1.5 text-sub text-error">
                <Icon name="triangle-alert" size={16} />
                {leftText}
              </p>
            ) : null}
          </div>
        )}
        {summary.reserved_minor_jpy > 0 ? (
          <p className="text-sub text-text-sub">
            {t('expense.budget.reserved', { amount: yen(summary.reserved_minor_jpy) })}
          </p>
        ) : null}
        {today !== null ? (
          <div
            className="flex items-baseline justify-between gap-3 border-t border-line pt-4"
            data-testid="trip-today"
          >
            <span className="min-w-0 text-sub text-text-sub">
              {t('expense.budget.today', { n: summary.days_left })}
            </span>
            <span
              className={`shrink-0 text-title tabular-nums ${today < 0 ? 'text-error' : 'text-text'}`}
            >
              {today < 0 ? t('expense.budget.overShort', { amount: yen(-today) }) : yen(today)}
            </span>
          </div>
        ) : null}
      </div>
    </Card>
  )
}

/** 지난 여행이 하나뿐이면 「지난번」이라고 쓰고 평균이라고 하지 않는다(문서 03 「상태와 문구」) */
function DayCompare({ summary }: { summary: TripLedgerSummary }) {
  const { t } = useTranslation()
  const money = useMoneyText()
  const yen = (minor: number) => money(jpy(minor))
  const past = summary.past_trip_count > 0 ? (summary.past_per_day_minor_jpy ?? null) : null
  const once = summary.past_trip_count === 1
  const now = summary.per_day_minor_jpy
  const gap = past === null ? 0 : now - past
  const kind = gap === 0 ? 'same' : gap < 0 ? 'less' : 'more'
  return (
    <section
      aria-labelledby="sec-trip-day"
      className="flex flex-col gap-2"
      data-testid="trip-per-day"
    >
      <h2 id="sec-trip-day" className="text-title font-medium">
        {t(past !== null && once ? 'expense.day.titleOnce' : 'expense.day.title')}
      </h2>
      <dl className="grid grid-cols-2 gap-3">
        <div className="min-w-0">
          <dt className="text-sub text-muted">{t('expense.day.now')}</dt>
          <dd className="text-title tabular-nums">{yen(now)}</dd>
        </div>
        {past !== null ? (
          <div className="min-w-0">
            <dt className="text-sub text-muted">
              {once ? t('expense.day.once') : t('expense.day.many', { n: summary.past_trip_count })}
            </dt>
            <dd className="text-title tabular-nums">{yen(past)}</dd>
          </div>
        ) : null}
      </dl>
      {past === null ? (
        <p className="text-sub text-muted">{t('expense.day.noPast')}</p>
      ) : now > 0 ? (
        <p className="text-sub text-text-sub">
          {t(`expense.day.${kind}${once ? 'Once' : ''}`, { amount: yen(gap < 0 ? -gap : gap) })}
        </p>
      ) : null}
    </section>
  )
}

function CategoryAmounts({ summary }: { summary: TripLedgerSummary }) {
  const { t, i18n } = useTranslation()
  const money = useMoneyText()
  const yen = (minor: number) => money(jpy(minor))
  const categories = useLedgerCategories()
  const ja = i18n.language.startsWith('ja')
  if (!categories.data) return null
  const label = (id: string) => {
    const c = categories.data.find((x) => x.id === id)
    return c ? (ja ? c.name_ja : c.name_ko) : t('parts.other')
  }
  const rows = [...summary.categories].sort((a, b) => b.spent_minor_jpy - a.spent_minor_jpy)
  return (
    <section className="flex flex-col gap-4" data-testid="trip-categories">
      <RatioBar
        title={t('expense.byCategory')}
        items={rows.map((c) => ({
          key: c.category_id,
          label: label(c.category_id),
          value: c.spent_minor_jpy,
        }))}
        format={yen}
      />
      <ul className="flex flex-col gap-3">
        {rows.map((c) => {
          const budget = c.budget_minor_jpy ?? null
          if (budget === null)
            return (
              <li key={c.category_id} className="flex justify-between gap-3 text-sub">
                <span className="min-w-0">{label(c.category_id)}</span>
                <span className="shrink-0 tabular-nums">{yen(c.spent_minor_jpy)}</span>
              </li>
            )
          const left = budget - c.spent_minor_jpy
          return (
            <li key={c.category_id}>
              <Progress
                value={c.spent_minor_jpy}
                max={budget}
                label={label(c.category_id)}
                valueText={`${yen(c.spent_minor_jpy)} · ${t(
                  left < 0 ? 'expense.budget.over' : 'expense.budget.left',
                  { amount: yen(left < 0 ? -left : left) },
                )}`}
                tone={left < 0 ? 'error' : 'brand'}
              />
            </li>
          )
        })}
      </ul>
    </section>
  )
}
