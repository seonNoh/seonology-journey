import { useMemo, useRef, type ChangeEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useNavigate } from 'react-router'
import { useSendReceipt } from '@/api/receipts'
import type { LedgerSummary } from '@/api/types'
import { BarChart, RatioBar } from '@/components/Chart'
import { Icon, type IconName } from '@/components/Icon'
import { Progress } from '@/components/Progress'
import { useToast } from '@/components/Toast'
import { useMoneyText } from '@/components/TransactionRow'
import { errorText } from '@/hooks/useErrorReporter'
import { formatLongDate, monthDay } from '@/lib/format'
import { jpy } from '@/lib/money'
import { datesIn, distinctCategories, percentOf } from './model'
import type { LedgerNames } from './names'
import { useHideToggle } from './useHideToggle'

/** 이번 달에 쓴 돈. 금액을 누르면 숨기거나 보인다 */
export function SpentHero({ summary, month }: { summary: LedgerSummary; month: string }) {
  const { t } = useTranslation()
  const money = useMoneyText()
  const { hidden, disabled, toggle } = useHideToggle()
  const text = money(jpy(summary.expense_minor_jpy))
  return (
    <div className="flex flex-col gap-1">
      <h2 className="text-sub text-muted" id="ledger-spent">
        {t('book.spentIn', { month: Number(month.slice(5)) })}
      </h2>
      <button
        type="button"
        onClick={toggle}
        disabled={disabled}
        aria-pressed={hidden}
        aria-label={`${text}, ${t(hidden ? 'book.showAmounts' : 'book.hideAmounts')}`}
        data-testid="ledger-spent"
        className={`motion-press self-start rounded-cell text-left tabular-nums text-text disabled:opacity-100 ${
          text.length > 11 ? 'text-title-lg' : 'text-display'
        }`}
      >
        {text}
      </button>
      {summary.income_minor_jpy > 0 ? (
        <p className="text-sub text-muted">
          {t('book.incomeOf', { amount: money(jpy(summary.income_minor_jpy)) })}
        </p>
      ) : null}
      {summary.hidden_count > 0 ? (
        <p className="text-sub text-muted" data-testid="summary-hidden">
          {t('book.hiddenCount', { n: summary.hidden_count })}
        </p>
      ) : null}
    </div>
  )
}

/** 예산의 몇 %를 썼는지와 남은 돈 */
export function BudgetSummary({ summary, month }: { summary: LedgerSummary; month: string }) {
  const { t, i18n } = useTranslation()
  const money = useMoneyText()
  const budget = summary.budget_minor_jpy
  if (budget == null)
    return (
      <p className="text-sub text-muted" data-testid="ledger-no-budget">
        {t('book.noBudget')}{' '}
        <Link
          to={`/ledger/budgets?month=${month}`}
          className="inline-flex min-h-12 items-center font-semibold text-brand-text"
        >
          {t('book.setBudget')}
        </Link>
      </p>
    )
  const left = summary.remaining_minor_jpy ?? budget - summary.expense_minor_jpy
  const over = left < 0
  const facts = [
    summary.daily_allowance_minor_jpy != null
      ? t('book.allowance', { amount: money(jpy(summary.daily_allowance_minor_jpy)) })
      : null,
    summary.over_on
      ? t('book.overOn', { date: formatLongDate(summary.over_on, i18n.language) })
      : null,
  ].filter(Boolean)
  return (
    <div className="flex flex-col gap-2" data-testid="ledger-budget">
      <Progress
        value={summary.expense_minor_jpy}
        max={budget}
        tone={over ? 'error' : 'brand'}
        label={t('book.budgetUsed', { percent: percentOf(summary.expense_minor_jpy, budget) })}
        valueText={
          over
            ? t('book.over', { amount: money(jpy(-left)) })
            : t('book.left', { amount: money(jpy(left)) })
        }
      />
      {facts.length > 0 ? (
        <p className="flex items-start gap-1.5 text-sub text-muted">
          {summary.over_on ? (
            <Icon name="triangle-alert" size={16} className="mt-0.5 text-warning" />
          ) : null}
          {facts.join(' · ')}
        </p>
      ) : null}
    </div>
  )
}

const TILE =
  'motion-press flex min-h-20 min-w-0 flex-col items-center gap-2 rounded-button px-1 py-2 text-center text-sub text-text hover:bg-bg-weak active:bg-bg-soft'

function TileIcon({ name }: { name: IconName }) {
  return (
    <span className="flex h-12 w-12 items-center justify-center rounded-pill bg-brand-weak text-brand-text">
      <Icon name={name} size={24} />
    </span>
  )
}

/** 자주 쓰는 네 가지. 영수증은 파일을 고르면 등록하고 확인함으로 옮긴다 */
export function Shortcuts({ month }: { month: string }) {
  const { t } = useTranslation()
  const nav = useNavigate()
  const { notify } = useToast()
  const input = useRef<HTMLInputElement>(null)
  const send = useSendReceipt()

  const onFiles = (e: ChangeEvent<HTMLInputElement>) => {
    const files = [...(e.target.files ?? [])]
    e.target.value = ''
    if (files.length === 0) return
    send.mutate(
      {
        files,
        source: 'web',
        onCreated: ({ scan }) => void nav(`/review?scan=${scan.id}`),
      },
      { onError: (err) => notify(errorText(t, err), 'error') },
    )
  }

  return (
    <nav aria-label={t('book.shortcuts')} className="grid grid-cols-4 gap-1">
      <button
        type="button"
        className={TILE}
        disabled={send.isPending}
        onClick={() => input.current?.click()}
        data-testid="shortcut-receipt"
      >
        <TileIcon name="receipt" />
        {t('book.receipt')}
      </button>
      <input
        ref={input}
        type="file"
        multiple
        accept="image/jpeg,image/png,image/webp,application/pdf"
        className="hidden"
        aria-label={t('book.receipt')}
        onChange={onFiles}
        data-testid="shortcut-receipt-input"
      />
      <Link to="/ledger/new" className={TILE} data-testid="shortcut-new">
        <TileIcon name="pencil" />
        {t('book.new.title')}
      </Link>
      <Link to={`/ledger/budgets?month=${month}`} className={TILE} data-testid="shortcut-budgets">
        <TileIcon name="chart-pie" />
        {t('bookSettings.budget.title')}
      </Link>
      <Link to="/ledger/settlement" className={TILE} data-testid="shortcut-settlement">
        <TileIcon name="arrow-left-right" />
        {t('bookSettings.settlement.title')}
      </Link>
    </nav>
  )
}

/** 확인함으로 가는 줄. 남은 것이 없어도 확인함을 열 수 있다 */
export function ReviewLink({ count }: { count: number }) {
  const { t } = useTranslation()
  return (
    <Link
      to="/review"
      data-testid="ledger-review"
      className="motion-press flex min-h-14 items-center gap-3 rounded-button bg-bg-weak px-4 py-2 text-body hover:bg-bg-soft"
    >
      <Icon name="list-checks" size={20} className="text-text-sub" />
      <span className="min-w-0 flex-1 font-semibold">{t('book.review')}</span>
      <span className="shrink-0 text-sub tabular-nums text-muted">
        {count > 0 ? t('book.count', { n: count }) : t('book.reviewDone')}
      </span>
      <Icon name="chevron-right" size={20} className="text-icon-soft" />
    </Link>
  )
}

/** 일별 지출과 분류별 비율. 같은 값의 표는 차트가 함께 그린다 */
export function Trend({ summary, names }: { summary: LedgerSummary; names: LedgerNames }) {
  const { t } = useTranslation()
  const money = useMoneyText()
  const format = (minor: number) => money(jpy(minor))
  const points = useMemo(() => {
    const spent = new Map(summary.days.map((d) => [d.date, d.spent_minor_jpy]))
    return datesIn(summary).map((date) => ({ label: monthDay(date), value: spent.get(date) ?? 0 }))
  }, [summary])
  const items = distinctCategories(summary, names.categories)
    .filter((c) => c.spent_minor_jpy !== 0)
    .map((c) => ({
      key: c.category_id,
      label: names.categoryName(c.category_id),
      value: c.spent_minor_jpy,
    }))
  return (
    <div className="flex flex-col gap-8" data-testid="ledger-trend">
      <BarChart
        title={t('book.daily')}
        itemLabel={t('parts.date')}
        points={points}
        format={format}
      />
      <RatioBar title={t('book.byCategory')} items={items} format={format} />
    </div>
  )
}

/** 예산을 정한 분류의 쓴 돈과 남은 돈. 넘으면 색과 함께 아이콘과 글자로 알린다 */
export function BudgetBars({ summary, names }: { summary: LedgerSummary; names: LedgerNames }) {
  const { t } = useTranslation()
  const money = useMoneyText()
  const rows = summary.categories.filter((c) => c.budget_minor_jpy != null)
  if (rows.length === 0) return <p className="text-sub text-muted">{t('book.noCategoryBudget')}</p>
  return (
    <ul className="m-0 flex list-none flex-col gap-4 p-0" data-testid="budget-bars">
      {rows.map((c) => {
        const budget = c.budget_minor_jpy ?? 0
        const left = budget - c.spent_minor_jpy
        const over = left < 0
        return (
          <li key={c.category_id} className="flex items-center gap-3" data-over={over}>
            <span
              className={`flex h-10 w-10 shrink-0 items-center justify-center rounded-input bg-bg-weak ${over ? 'text-error' : 'text-text-sub'}`}
            >
              <Icon name={over ? 'triangle-alert' : names.iconOf(c.category_id)} size={20} />
            </span>
            <Progress
              className="min-w-0 flex-1"
              value={c.spent_minor_jpy}
              max={budget}
              tone={over ? 'error' : 'brand'}
              label={names.categoryName(c.category_id)}
              valueText={
                over
                  ? t('book.over', { amount: money(jpy(-left)) })
                  : t('book.left', { amount: money(jpy(left)) })
              }
            />
          </li>
        )
      })}
    </ul>
  )
}
