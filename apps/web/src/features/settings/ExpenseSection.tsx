import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useExpenseMutations, useExpenses } from '@/api/hooks'
import type { Expense } from '@/api/types'
import { Button, EmptyState, Field, Input, Select, Spinner } from '@/components/ui'
import { useErrorReporter } from '@/hooks/useErrorReporter'
import { useToast } from '@/components/Toast'
import { formatDateTime, formatMoney, zonedLocalToIso } from '@/lib/format'

const CATEGORIES = ['meal', 'transport', 'lodging', 'shopping', 'etc'] as const
const METHODS = ['card', 'cash', 'ic'] as const

/** 지출 요약(JPY/KRW 합계)과 지출 추가·삭제 */
export function ExpenseSection({ tripId, tz }: { tripId: string; tz: string }) {
  const { t, i18n } = useTranslation()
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
  const [confirmId, setConfirmId] = useState<string | null>(null)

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

  const items: Expense[] = q.data?.items ?? []
  return (
    <section
      aria-labelledby="sec-expense"
      className="flex flex-col gap-4 border-t border-line pt-6"
      data-testid="expense-section"
    >
      <div className="flex items-center justify-between">
        <h2 id="sec-expense" className="text-head font-medium lg:text-h2">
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
          <div key={c} className="rounded-card bg-gray-05 p-4">
            <dt className="text-sub text-gray-80">{c}</dt>
            <dd className="font-mono text-card font-bold lg:text-h2">
              {formatMoney(q.data?.totals[c] ?? 0, c, i18n.language)}
            </dd>
          </div>
        ))}
      </dl>

      {adding ? (
        <form
          className="flex flex-col gap-3 rounded-card border border-line-soft p-4"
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
            <p role="alert" className="text-sub text-danger">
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
                <p className="text-caption text-gray-80">
                  {t(`expense.cat.${x.category}`, { defaultValue: x.category })} ·{' '}
                  {t(`expense.methods.${x.payment_method}`, { defaultValue: x.payment_method })} ·{' '}
                  <span className="font-mono">{formatDateTime(x.spent_at, tz)}</span>
                </p>
              </div>
              <div className="flex items-center gap-2">
                <span className="font-mono text-body">
                  {formatMoney(x.amount, x.currency, i18n.language)}
                </span>
                {confirmId === x.id ? (
                  <Button
                    variant="danger"
                    size="sm"
                    onClick={() =>
                      remove.mutate(x.id, {
                        onSuccess: () => setConfirmId(null),
                        onError: (e) => report(e, 'expense'),
                      })
                    }
                  >
                    {t('card.deleteConfirm')}
                  </Button>
                ) : (
                  <Button
                    size="sm"
                    onClick={() => setConfirmId(x.id)}
                    aria-label={`${t('common.delete')} ${x.merchant_name}`}
                  >
                    {t('common.delete')}
                  </Button>
                )}
              </div>
            </li>
          ))}
        </ul>
      )}
    </section>
  )
}
