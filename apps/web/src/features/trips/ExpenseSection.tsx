import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  useAccounts,
  useLedgerCategories,
  useTransactionMutations,
  useTransactions,
  useTripLedger,
} from '@/api/ledger'
import { PAGE_LIMIT } from '@/api/client'
import type { Transaction } from '@/api/types'
import { Icon } from '@/components/Icon'
import { categoryIcon } from '@/components/moreIcons'
import { TransactionRow, useMoneyText } from '@/components/TransactionRow'
import { Button, EmptyState, ErrorNotice, Spinner } from '@/components/ui'
import { formatDateTime } from '@/lib/format'
import { useDeferredDelete, useDeletedIds } from './deferredDelete'
import { ExpenseForm } from './ExpenseForm'
import { holdExpense, isHeldOut, pendingIn, spentIn } from './pendingExpenses'

/** 지출이 없어도 항상 보이는 통화 */
const ALWAYS = ['JPY', 'KRW']

/** 여행 지출: 통화별 합계, 지출 추가와 삭제. 삭제는 5초 안에 되돌릴 수 있다 */
export function ExpenseSection({ tripId, tz }: { tripId: string; tz: string }) {
  const { t, i18n } = useTranslation()
  const money = useMoneyText()
  const deleteLater = useDeferredDelete()
  const deleted = useDeletedIds()
  const summary = useTripLedger(tripId)
  const list = useTransactions({ trip: tripId }, PAGE_LIMIT)
  const accounts = useAccounts(true)
  const categories = useLedgerCategories()
  const { remove } = useTransactionMutations()
  const [adding, setAdding] = useState(false)

  const ja = i18n.language.startsWith('ja')
  const items = (list.data?.pages ?? [])
    .flatMap((p) => p.items)
    // 이체와 잔액 조정은 쓴 돈이 아니다
    .filter((x) => (x.type === 'expense' || x.type === 'refund') && x.status !== 'voided')
    .filter((x) => !isHeldOut(x, deleted))
  const hiddenCount = list.data?.pages[0]?.totals.hidden_count ?? 0

  const pending = pendingIn(tripId, deleted, summary.dataUpdatedAt)
  const spent = summary.data?.spent ?? []
  const currencies = [...new Set([...ALWAYS, ...spent.map((m) => m.currency)])]

  const categoryOf = (tx: Transaction) =>
    categories.data?.find((c) => c.id === tx.splits[0]?.category_id)
  const categoryName = (tx: Transaction) => {
    const c = categoryOf(tx)
    if (!c) return undefined
    const name = ja ? c.name_ja : c.name_ko
    const rest = new Set(tx.splits.map((s) => s.category_id)).size - 1
    return rest > 0 ? t('expense.catMore', { name, n: rest }) : name
  }
  /** 상대의 비공개 계정은 계정 목록에 없다. 목록을 받기 전에는 이름을 비워 둔다 */
  const accountName = (tx: Transaction) => {
    const id = tx.entries[0]?.account_id
    if (!accounts.data || !id) return undefined
    return accounts.data.find((a) => a.id === id)?.name ?? t('expense.privateAccount')
  }

  const drop = (tx: Transaction) => {
    holdExpense(tx)
    deleteLater({
      kind: 'transaction',
      id: tx.id,
      message: t('expense.deleted'),
      commit: remove.mutateAsync,
    })
  }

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
          aria-expanded={adding}
          onClick={() => setAdding((v) => !v)}
          data-testid="expense-toggle"
        >
          {t('expense.add')}
        </Button>
      </div>

      <dl className="grid grid-cols-2 gap-3" data-testid="expense-totals">
        {currencies.map((c) => (
          <div key={c} className="min-w-0 rounded-card bg-bg-weak p-4">
            <dt className="text-sub text-muted">{c}</dt>
            <dd className="text-title tabular-nums">
              {summary.data ? money({ minor: spentIn(spent, c, pending), currency: c }) : '-'}
            </dd>
          </div>
        ))}
      </dl>
      {hiddenCount > 0 ? (
        <p className="text-sub text-muted" data-testid="expense-hidden">
          {t('expense.hidden', { n: hiddenCount })}
        </p>
      ) : null}

      {adding ? (
        <ExpenseForm
          tripId={tripId}
          tz={tz}
          accounts={accounts.data}
          onSaved={() => setAdding(false)}
        />
      ) : null}

      {list.isLoading ? (
        <Spinner label={t('common.loading')} />
      ) : list.isError ? (
        <ErrorNotice
          text={t('common.error')}
          retryLabel={t('common.retry')}
          onRetry={() => void list.refetch()}
        />
      ) : items.length === 0 && !list.hasNextPage ? (
        <EmptyState title={t('expense.empty')} />
      ) : (
        <ul className="divide-y divide-line border-y border-line" data-testid="expense-list">
          {items.map((tx) => {
            const name =
              (ja ? null : tx.merchant_name_ko) || tx.merchant_name || t('parts.noMerchant')
            return (
              <li key={tx.id} className="flex items-center">
                <div className="min-w-0 flex-1">
                  <TransactionRow
                    transaction={tx}
                    category={categoryName(tx)}
                    icon={categoryIcon(categoryOf(tx)?.icon ?? '')}
                    description={[
                      // 좁은 화면에서 잘리지 않도록 시각을 앞에 두고 연도를 뺀다
                      formatDateTime(tx.occurred_at, tx.occurred_tz).slice('yyyy.'.length),
                      tx.type === 'refund' ? t('parts.refund') : null,
                      categoryName(tx),
                      accountName(tx),
                    ]
                      .filter(Boolean)
                      .join(' · ')}
                  />
                </div>
                <button
                  type="button"
                  onClick={() => drop(tx)}
                  aria-label={`${t('common.delete')} ${name}`}
                  data-testid="expense-delete"
                  className="motion-press flex h-12 w-12 shrink-0 items-center justify-center rounded-pill text-text-sub hover:bg-bg-weak active:bg-bg-soft"
                >
                  <Icon name="trash-2" size={20} />
                </button>
              </li>
            )
          })}
        </ul>
      )}
      {list.hasNextPage ? (
        <Button
          block
          disabled={list.isFetchingNextPage}
          onClick={() => void list.fetchNextPage()}
          data-testid="expense-more"
        >
          {t('expense.more')}
        </Button>
      ) : null}
    </section>
  )
}
