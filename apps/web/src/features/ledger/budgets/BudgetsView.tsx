import { useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { api, fetchAllPages, PAGE_LIMIT, unwrap } from '@/api/client'
import { qk } from '@/api/keys'
import { useBudgetReplace, useBudgets, useLedgerSummary } from '@/api/ledger'
import type { Budget, BudgetInput } from '@/api/types'
import { ConfirmDialog } from '@/components/ConfirmDialog'
import { Icon } from '@/components/Icon'
import { Progress } from '@/components/Progress'
import { useToast } from '@/components/Toast'
import { useMoneyText } from '@/components/TransactionRow'
import { Button, EmptyState, ErrorNotice, Skeleton } from '@/components/ui'
import { errorText, useErrorReporter } from '@/hooks/useErrorReporter'
import { formatLongDate } from '@/lib/format'
import { jpy } from '@/lib/money'
import { Fact, Section } from '../LedgerFrame'
import { shiftMonth } from '../model'
import type { LedgerNames } from '../names'
import { BudgetSheet } from './BudgetSheet'
import { keyOf, medianBudgets, toInput, withBudget, withoutBudget } from './model'

type Fill = 'copy' | 'median'

/** 한 달의 예산. 금액은 서버의 요약을 쓰고, 저장할 때는 그달의 예산 전체를 보낸다 */
export function BudgetsView({ month, names }: { month: string; names: LedgerNames }) {
  const { t, i18n } = useTranslation()
  const money = useMoneyText()
  const qc = useQueryClient()
  const { notify } = useToast()
  const report = useErrorReporter()
  const summary = useLedgerSummary(month)
  const budgets = useBudgets({ month: `${month}-01` })
  const replace = useBudgetReplace()
  const [editing, setEditing] = useState<Budget | 'new' | null>(null)
  const [asking, setAsking] = useState<Fill | null>(null)
  const [filling, setFilling] = useState(false)

  const error = summary.error ?? budgets.error
  if (error && !(summary.data && budgets.data))
    return (
      <ErrorNotice
        text={errorText(t, error)}
        onRetry={() => {
          void summary.refetch()
          void budgets.refetch()
        }}
        retryLabel={t('common.retry')}
      />
    )
  // 달을 바꾸는 동안 이전 달의 금액에 새 달의 예산을 겹치지 않는다
  if (!summary.data || summary.isPlaceholderData || !budgets.data || names.loading)
    return (
      <div className="flex flex-col gap-4" aria-busy>
        <Skeleton className="h-40" />
        <Skeleton className="h-64" />
      </div>
    )

  const s = summary.data
  const rows = budgets.data
  const current = rows.map(toInput)
  const whole = rows.find((b) => !b.category_id && !b.owner_sub)
  const parts = rows.filter((b) => b !== whole)

  const save = async (next: BudgetInput[], message: string, following = false) => {
    try {
      await replace.mutateAsync({
        month: `${month}-01`,
        budgets: next,
        ...(following ? { copy_to_following: true } : {}),
      })
      // 뒤의 달까지 바꾼 저장은 이전 값을 모두 알지 못해 되돌리기를 두지 않는다
      notify(
        message,
        'ok',
        following
          ? undefined
          : {
              action: {
                label: t('common.undo'),
                onAction: () =>
                  void replace
                    .mutateAsync({ month: `${month}-01`, budgets: current })
                    .catch((e: unknown) => report(e, 'budget')),
              },
            },
      )
      setEditing(null)
    } catch (e) {
      report(e, 'budget')
    }
  }

  const fill = async (kind: Fill) => {
    setAsking(null)
    setFilling(true)
    try {
      let next: BudgetInput[]
      if (kind === 'copy') {
        const before = `${shiftMonth(month, -1)}-01`
        const rows = await qc.fetchQuery({
          queryKey: qk.budgets({ month: before }),
          queryFn: () =>
            fetchAllPages<Budget>((cursor) =>
              unwrap(
                api.GET('/api/v1/ledger/budgets', {
                  params: { query: { month: before, cursor, limit: PAGE_LIMIT } },
                }),
              ),
            ),
        })
        next = rows.map(toInput)
      } else {
        const past = await Promise.all(
          [1, 2, 3].map((n) => {
            const m = shiftMonth(month, -n)
            return qc.fetchQuery({
              queryKey: qk.ledgerSummary(m),
              queryFn: () =>
                unwrap(api.GET('/api/v1/ledger/summary', { params: { query: { month: m } } })),
            })
          }),
        )
        const used = past.some((p) => p.categories.some((c) => c.count > 0))
        next = used ? medianBudgets(current, past, names.categories) : []
      }
      if (next.length === 0) notify(t(`bookSettings.budget.nothing.${kind}`))
      else await save(next, t(`bookSettings.budget.filled.${kind}`))
    } catch (e) {
      report(e, 'budget')
    } finally {
      setFilling(false)
    }
  }
  const askFill = (kind: Fill) => (rows.length > 0 ? setAsking(kind) : void fill(kind))
  const busy = replace.isPending || filling

  const left = s.remaining_minor_jpy
  return (
    <>
      <div className="flex flex-wrap gap-2">
        <Button disabled={busy} onClick={() => askFill('copy')} data-testid="budget-copy">
          <Icon name="copy" size={20} />
          {t('bookSettings.budget.copy')}
        </Button>
        <Button disabled={busy} onClick={() => askFill('median')} data-testid="budget-median">
          {t('bookSettings.budget.median')}
        </Button>
      </div>

      <Section
        id="budget-whole"
        title={t('bookSettings.budget.whole')}
        action={
          whole ? (
            <Button size="sm" onClick={() => setEditing(whole)} data-testid="budget-edit-whole">
              {t('common.edit')}
            </Button>
          ) : null
        }
      >
        {s.budget_minor_jpy != null && left != null ? (
          <Progress
            value={s.expense_minor_jpy}
            max={s.budget_minor_jpy}
            tone={left < 0 ? 'error' : 'brand'}
            label={t('bookSettings.budget.of', {
              spent: money(jpy(s.expense_minor_jpy)),
              budget: money(jpy(s.budget_minor_jpy)),
            })}
            valueText={
              left < 0
                ? t('book.over', { amount: money(jpy(-left)) })
                : t('book.left', { amount: money(jpy(left)) })
            }
          />
        ) : null}
        <dl className="m-0 divide-y divide-line border-y border-line" data-testid="budget-facts">
          <Fact
            label={t('bookSettings.budget.forecast')}
            value={money(jpy(s.forecast_minor_jpy))}
            testId="budget-forecast"
            tone={
              s.budget_minor_jpy != null && s.forecast_minor_jpy > s.budget_minor_jpy
                ? 'error'
                : undefined
            }
          />
          <Fact
            label={t('bookSettings.budget.overOn')}
            value={
              s.over_on
                ? formatLongDate(s.over_on, i18n.language)
                : t('bookSettings.budget.notOver')
            }
            testId="budget-over-on"
          />
          {s.daily_allowance_minor_jpy != null ? (
            <Fact
              label={t('bookSettings.budget.allowance')}
              value={money(jpy(s.daily_allowance_minor_jpy))}
              testId="budget-allowance"
            />
          ) : null}
          <Fact
            label={t('bookSettings.budget.today')}
            value={money(jpy(s.spent_today_minor_jpy))}
          />
          {whole && whole.carried_minor !== 0 ? (
            <Fact
              label={t('bookSettings.budget.carried')}
              value={money({ minor: whole.carried_minor, currency: whole.amount.currency })}
            />
          ) : null}
        </dl>
      </Section>

      <Section
        id="budget-parts"
        title={t('bookSettings.budget.byCategory')}
        action={
          <Button size="sm" onClick={() => setEditing('new')} data-testid="budget-add">
            {t('bookSettings.budget.add')}
          </Button>
        }
      >
        {parts.length === 0 ? (
          <EmptyState
            title={t('bookSettings.budget.empty')}
            body={t('bookSettings.budget.emptyBody')}
          />
        ) : (
          <ul className="m-0 flex list-none flex-col gap-2 p-0">
            {parts.map((b) => (
              <BudgetRow
                key={b.id}
                budget={b}
                spent={
                  b.owner_sub
                    ? null
                    : (s.categories.find((c) => c.category_id === b.category_id) ?? null)
                }
                names={names}
                onEdit={() => setEditing(b)}
              />
            ))}
          </ul>
        )}
      </Section>

      {editing ? (
        <BudgetSheet
          key={editing === 'new' ? 'new' : editing.id}
          budget={editing === 'new' ? null : toInput(editing)}
          taken={new Set(current.map(keyOf))}
          names={names}
          busy={busy}
          onClose={() => setEditing(null)}
          onSave={(next, following) =>
            void save(withBudget(current, next), t('bookSettings.budget.saved'), following)
          }
          onDelete={
            editing === 'new'
              ? undefined
              : () =>
                  void save(
                    withoutBudget(current, keyOf(toInput(editing))),
                    t('bookSettings.budget.deleted'),
                  )
          }
        />
      ) : null}
      <ConfirmDialog
        open={asking !== null}
        title={t(`bookSettings.budget.ask.${asking ?? 'copy'}`)}
        message={t(`bookSettings.budget.askBody.${asking ?? 'copy'}`)}
        confirmLabel={t('bookSettings.budget.overwrite')}
        cancelLabel={t('common.cancel')}
        onConfirm={() => asking && void fill(asking)}
        onCancel={() => setAsking(null)}
      />
    </>
  )
}

function BudgetRow({
  budget: b,
  spent,
  names,
  onEdit,
}: {
  budget: Budget
  /** 요약의 한 줄. 내 개인 예산은 요약에 없다 */
  spent: { spent_minor_jpy: number; budget_minor_jpy?: number | null } | null
  names: LedgerNames
  onEdit: () => void
}) {
  const { t } = useTranslation()
  const money = useMoneyText()
  const base = b.category_id ? names.categoryName(b.category_id) : t('bookSettings.budget.whole')
  const name = b.owner_sub ? t('bookSettings.budget.mine', { name: base }) : base
  const budget = spent?.budget_minor_jpy ?? null
  const left = spent && budget !== null ? budget - spent.spent_minor_jpy : null
  const over = left !== null && left < 0
  const notes = [
    b.rollover === 'none' ? null : t(`bookSettings.budget.rollovers.${b.rollover}`),
    b.carried_minor !== 0
      ? t('bookSettings.budget.carriedOf', {
          amount: money({ minor: b.carried_minor, currency: b.amount.currency }),
        })
      : null,
  ].filter(Boolean)
  return (
    <li className="flex items-center gap-3 py-2" data-testid="budget-row" data-over={over}>
      <span
        className={`flex h-10 w-10 shrink-0 items-center justify-center rounded-input bg-bg-weak ${over ? 'text-error' : 'text-text-sub'}`}
      >
        <Icon name={over ? 'triangle-alert' : names.iconOf(b.category_id)} size={20} />
      </span>
      <div className="flex min-w-0 flex-1 flex-col gap-1">
        {spent && budget !== null && left !== null ? (
          <>
            <Progress
              value={spent.spent_minor_jpy}
              max={budget}
              tone={over ? 'error' : 'brand'}
              label={name}
              valueText={
                over
                  ? t('book.over', { amount: money(jpy(-left)) })
                  : t('book.left', { amount: money(jpy(left)) })
              }
            />
            <p className="text-sub tabular-nums text-muted">
              {[
                t('bookSettings.budget.of', {
                  spent: money(jpy(spent.spent_minor_jpy)),
                  budget: money(jpy(budget)),
                }),
                ...notes,
              ].join(' · ')}
            </p>
          </>
        ) : (
          <>
            <p className="flex items-baseline justify-between gap-3 text-sub">
              <span>{name}</span>
              <span className="tabular-nums text-muted">{money(b.amount)}</span>
            </p>
            {notes.length > 0 ? <p className="text-sub text-muted">{notes.join(' · ')}</p> : null}
          </>
        )}
      </div>
      <button
        type="button"
        onClick={onEdit}
        aria-label={t('bookSettings.editOf', { name })}
        data-testid="budget-edit"
        className="motion-press flex h-12 w-12 shrink-0 items-center justify-center rounded-pill text-text-sub hover:bg-bg-weak active:bg-bg-soft"
      >
        <Icon name="pencil" size={20} />
      </button>
    </li>
  )
}
