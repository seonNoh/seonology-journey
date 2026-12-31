import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useExpenseMutations, useExpenses } from '@/api/hooks'
import type { Expense } from '@/api/types'
import { Button, EmptyState, Field, Input, Select, Spinner } from '@/components/ui'
import { useErrorReporter } from '@/hooks/useErrorReporter'
import { useToast } from '@/components/Toast'
import { formatDateTime, zonedLocalToIso } from '@/lib/format'
import { useDeferredDelete, useDeletedIds } from './deferredDelete'
import { useAmountText } from '@/app/amounts'

const CATEGORIES = ['meal', 'transport', 'lodging', 'shopping', 'etc'] as const
const METHODS = ['card', 'cash', 'ic'] as const

/** 여행 지출: JPY와 KRW 합계, 지출 추가와 삭제. 삭제는 5초 안에 되돌릴 수 있다 */
export function ExpenseSection({ tripId, tz }: { tripId: string; tz: string }) {
  const { t } = useTranslation()
  const amountText = useAmountText()
  const deleteLater = useDeferredDelete()
  const deleted = useDeletedIds()
  const { notify } = useToast()
  const report = useErrorReporter()
  const q = useExpenses(tripId)
  const { create, remove } = useExpenseMutations(tripId)
  const [adding, setAdding] = useState(false)
  const [f, setF] = useState({
    category: 'meal',
    merchant: '',
    amount: '',
    currency: 'JPY',
    method: 'card',
    spent: '',
  })
  const [error, setError] = useState<string | null>(null)

  const submit = async () => {
    const amount = Number(f.amount)
    if (!f.merchant.trim() || !f.amount || Number.isNaN(amount) || amount <= 0)
      return setError(t('expense.error'))
    setError(null)
    try {
      await create.mutateAsync({
        category: f.category,
        merchant_name: f.merchant.trim(),
        amount,
        currency: f.currency as 'JPY' | 'KRW',
        payment_method: f.method,
        spent_at: f.spent ? (zonedLocalToIso(f.spent, tz) ?? undefined) : undefined,
      })
      notify(t('expense.added'), 'ok')
      setF({ ...f, merchant: '', amount: '' })
      setAdding(false)
    } catch (e) {
      report(e, 'expense')
    }
  }

  const all: Expense[] = q.data?.items ?? []
  const items = all.filter((x) => !deleted.has(x.id))
  /** 서버 합계에서 삭제를 기다리는 지출을 뺀다 */
  const total = (c: 'JPY' | 'KRW') =>
    all
      .filter((x) => deleted.has(x.id) && x.currency === c)
      .reduce((sum, x) => sum - x.amount, q.data?.totals[c] ?? 0)
  return (
    <section
      aria-labelledby="sec-expense"
      className="flex flex-col gap-4"
      data-testid="expense-section"
    >
      <div className="flex items-center justify-between">
        <h2 id="sec-expense" className="text-title font-medium">
          {t('expense.title')}
        </h2>
        <Button
          variant="outline"
          size="sm"
          onClick={() => setAdding((v) => !v)}
          data-testid="expense-toggle"
        >
          {t('expense.add')}
        </Button>
      </div>

      <dl className="grid grid-cols-2 gap-3" data-testid="expense-totals">
        {(['JPY', 'KRW'] as const).map((c) => (
          <div key={c} className="rounded-card bg-bg-weak p-4">
            <dt className="text-sub text-muted">{c}</dt>
            <dd className="font-mono text-title">{amountText(total(c), c)}</dd>
          </div>
        ))}
      </dl>

      {adding ? (
        <form
          className="flex flex-col gap-3 rounded-card border border-line p-4"
          onSubmit={(e) => {
            e.preventDefault()
            void submit()
          }}
        >
          <div className="grid grid-cols-2 gap-3">
            <Field label={t('expense.category')} htmlFor="ex-cat">
              <Select
                id="ex-cat"
                value={f.category}
                onChange={(e) => setF({ ...f, category: e.target.value })}
              >
                {CATEGORIES.map((c) => (
                  <option key={c} value={c}>
                    {t(`expense.cat.${c}`)}
                  </option>
                ))}
              </Select>
            </Field>
            <Field label={t('expense.method')} htmlFor="ex-method">
              <Select
                id="ex-method"
                value={f.method}
                onChange={(e) => setF({ ...f, method: e.target.value })}
              >
                {METHODS.map((c) => (
                  <option key={c} value={c}>
                    {t(`expense.methods.${c}`)}
                  </option>
                ))}
              </Select>
            </Field>
          </div>
          <Field label={t('expense.merchant')} htmlFor="ex-merchant">
            <Input
              id="ex-merchant"
              data-testid="ex-merchant"
              value={f.merchant}
              onChange={(e) => setF({ ...f, merchant: e.target.value })}
            />
          </Field>
          <div className="grid grid-cols-[1fr_96px] gap-3">
            <Field label={t('expense.amount')} htmlFor="ex-amount">
              <Input
                id="ex-amount"
                data-testid="ex-amount"
                type="number"
                inputMode="decimal"
                className="font-mono"
                value={f.amount}
                onChange={(e) => setF({ ...f, amount: e.target.value })}
              />
            </Field>
            <Field label={t('expense.currency')} htmlFor="ex-currency">
              <Select
                id="ex-currency"
                value={f.currency}
                onChange={(e) => setF({ ...f, currency: e.target.value })}
              >
                <option value="JPY">JPY</option>
                <option value="KRW">KRW</option>
              </Select>
            </Field>
          </div>
          <Field label={t('expense.spent')} htmlFor="ex-spent">
            <Input
              id="ex-spent"
              type="datetime-local"
              className="font-mono"
              value={f.spent}
              onChange={(e) => setF({ ...f, spent: e.target.value })}
            />
          </Field>
          {error ? (
            <p role="alert" className="text-sub text-error">
              {error}
            </p>
          ) : null}
          <Button variant="primary" type="submit" data-testid="ex-save" className="self-start">
            {t('common.save')}
          </Button>
        </form>
      ) : null}

      {q.isLoading ? (
        <Spinner label={t('common.loading')} />
      ) : items.length === 0 ? (
        <EmptyState title={t('expense.empty')} />
      ) : (
        <ul className="divide-y divide-line border-y border-line" data-testid="expense-list">
          {items.map((x) => (
            <li key={x.id} className="flex items-center justify-between gap-3 py-3">
              <div className="min-w-0">
                <p className="truncate text-body font-medium">{x.merchant_name}</p>
                <p className="text-caption text-muted">
                  {t(`expense.cat.${x.category}`, { defaultValue: x.category })} ·{' '}
                  {t(`expense.methods.${x.payment_method}`, { defaultValue: x.payment_method })} ·{' '}
                  <span className="font-mono">{formatDateTime(x.spent_at, tz)}</span>
                </p>
              </div>
              <div className="flex items-center gap-2">
                <span className="whitespace-nowrap text-body tabular-nums">
                  {amountText(x.amount, x.currency)}
                </span>
                <Button
                  size="sm"
                  onClick={() =>
                    deleteLater({
                      kind: 'expense',
                      id: x.id,
                      message: t('expense.deleted'),
                      commit: remove.mutateAsync,
                    })
                  }
                  aria-label={`${t('common.delete')} ${x.merchant_name}`}
                  data-testid="expense-delete"
                >
                  {t('common.delete')}
                </Button>
              </div>
            </li>
          ))}
        </ul>
      )}
    </section>
  )
}
