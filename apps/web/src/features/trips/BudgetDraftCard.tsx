import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  useBudgetDraft,
  useBudgetReplace,
  useBudgets,
  useLedgerCategories,
  useTripLedger,
} from '@/api/ledger'
import type { Budget, BudgetReplaceRequest } from '@/api/types'
import { Card } from '@/components/Card'
import { ConfirmDialog } from '@/components/ConfirmDialog'
import { useToast } from '@/components/Toast'
import { useMoneyText } from '@/components/TransactionRow'
import { Button, ErrorNotice, Skeleton } from '@/components/ui'
import { useErrorReporter } from '@/hooks/useErrorReporter'
import { jpy } from '@/lib/money'

/**
 * 초안의 금액을 여행 전체의 예산으로 넣은 저장 요청. 저장은 여행의 예산을 모두 바꾸므로
 * 분류별 예산과 개인 예산은 그대로 함께 보낸다. 다른 통화의 전체 예산이 남으면 두 번 더해진다.
 */
export function draftRequest(
  tripId: string,
  totalMinorJpy: number,
  current: readonly Budget[],
): BudgetReplaceRequest {
  return {
    trip_id: tripId,
    budgets: [
      { amount: jpy(totalMinorJpy), rollover: 'none' },
      ...current
        .filter((b) => b.category_id || b.owner_sub)
        .map((b) => ({
          category_id: b.category_id,
          owner_sub: b.owner_sub,
          amount: b.amount,
          rollover: b.rollover,
        })),
    ],
  }
}

/** 여행 예산 초안: 예약 금액 + 분류별 하루 금액 × 여행 날 수. 예산이 없으면 펼쳐 둔다 */
export function BudgetDraftCard({ tripId, days }: { tripId: string; days: number }) {
  const { t } = useTranslation()
  const summary = useTripLedger(tripId)
  const [picked, setPicked] = useState<boolean | null>(null)
  if (!summary.data) return null
  const noBudget = (summary.data.budget_minor_jpy ?? null) === null
  const open = picked ?? (noBudget && summary.data.days_left > 0)
  return (
    <section className="flex flex-col gap-3">
      <Button
        variant="outline"
        className="self-start"
        aria-expanded={open}
        onClick={() => setPicked(!open)}
        data-testid="budget-draft-toggle"
      >
        {t(open ? 'expense.draft.close' : 'expense.draft.open')}
      </Button>
      {open ? <Draft tripId={tripId} days={days} onApplied={() => setPicked(false)} /> : null}
    </section>
  )
}

function Draft({
  tripId,
  days,
  onApplied,
}: {
  tripId: string
  days: number
  onApplied: () => void
}) {
  const { t, i18n } = useTranslation()
  const money = useMoneyText()
  const { notify } = useToast()
  const report = useErrorReporter()
  const draft = useBudgetDraft(tripId)
  const budgets = useBudgets({ trip_id: tripId })
  const categories = useLedgerCategories()
  const replace = useBudgetReplace()
  const [asking, setAsking] = useState(false)

  if ((draft.isError && !draft.data) || (budgets.isError && !budgets.data))
    return (
      <ErrorNotice
        text={t('common.error')}
        retryLabel={t('common.retry')}
        onRetry={() => {
          void draft.refetch()
          void budgets.refetch()
        }}
      />
    )
  if (!draft.data || !budgets.data) return <Skeleton className="h-40 w-full rounded-card" />

  const d = draft.data
  const ja = i18n.language.startsWith('ja')
  const about = (minor: number) => t('parts.about', { amount: money(jpy(minor)) })
  const nameOf = (id: string) => {
    const c = categories.data?.find((x) => x.id === id)
    return c ? (ja ? c.name_ja : c.name_ko) : ''
  }
  const whole = budgets.data.filter((b) => !b.category_id && !b.owner_sub)
  const basis =
    d.based_on.length === 0
      ? t('expense.draft.noPast')
      : d.based_on.length === 1
        ? t('expense.draft.once')
        : t('expense.draft.many', { n: d.based_on.length })

  const apply = async () => {
    setAsking(false)
    try {
      await replace.mutateAsync(draftRequest(tripId, d.total_minor_jpy, budgets.data))
      notify(t('expense.draft.applied'), 'ok')
      onApplied()
    } catch (e) {
      report(e, 'budget')
    }
  }

  return (
    <Card data-testid="budget-draft">
      <div className="flex flex-col gap-4">
        <div className="flex flex-col gap-1">
          <h2 className="text-title">{t('expense.draft.title')}</h2>
          <p className="text-sub text-muted">{basis}</p>
        </div>
        <dl className="flex flex-col gap-2 text-sub">
          <Line label={t('expense.draft.reserved')} value={money(jpy(d.reserved_minor_jpy))} />
          {d.daily.map((c) => (
            <Line
              key={c.category_id}
              label={nameOf(c.category_id)}
              value={t('expense.draft.perDay', { amount: about(c.spent_minor_jpy), n: days })}
            />
          ))}
        </dl>
        <div className="flex items-baseline justify-between gap-3 border-t border-line pt-4">
          <span className="text-body">{t('expense.draft.total')}</span>
          <span className="text-title tabular-nums" data-testid="budget-draft-total">
            {d.based_on.length > 0 ? about(d.total_minor_jpy) : money(jpy(d.total_minor_jpy))}
          </span>
        </div>
        {d.total_minor_jpy > 0 ? (
          <Button
            variant="primary"
            block
            disabled={replace.isPending || budgets.isFetching}
            onClick={() => (whole.length > 0 ? setAsking(true) : void apply())}
            data-testid="budget-draft-apply"
          >
            {t('expense.draft.apply')}
          </Button>
        ) : null}
      </div>
      <ConfirmDialog
        open={asking}
        title={t('expense.draft.confirmTitle')}
        message={t('expense.draft.confirm', {
          before: whole.map((b) => money(b.amount)).join(' + '),
          after: money(jpy(d.total_minor_jpy)),
        })}
        confirmLabel={t('expense.draft.apply')}
        cancelLabel={t('common.cancel')}
        onCancel={() => setAsking(false)}
        onConfirm={() => void apply()}
      />
    </Card>
  )
}

function Line({ label, value }: { label: string; value: string }) {
  return (
    <div className="flex justify-between gap-3">
      <dt className="min-w-0 text-text-sub">{label}</dt>
      <dd className="shrink-0 text-right tabular-nums text-text">{value}</dd>
    </div>
  )
}
