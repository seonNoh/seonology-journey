import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useTransactionMutations, useTransactions, type TransactionFilters } from '@/api/ledger'
import { useTrips } from '@/api/trips'
import type { Transaction, TransactionBatchRequest } from '@/api/types'
import { Icon } from '@/components/Icon'
import { Sheet } from '@/components/Sheet'
import { useToast } from '@/components/Toast'
import { TransactionRow, useMoneyText } from '@/components/TransactionRow'
import { Button, EmptyState, ErrorNotice, Skeleton } from '@/components/ui'
import { errorText, useErrorReporter } from '@/hooks/useErrorReporter'
import { formatLongDate } from '@/lib/format'
import { jpy } from '@/lib/money'
import { CategorySelect, TripSelect } from './fields'
import { familyOf, groupByDay, isSpending } from './model'
import type { LedgerNames } from './names'
import { useTrash } from './useTrash'

type Ask = { kind: 'category' | 'trip'; items: Transaction[] }

/** 날짜별로 묶은 거래. 여러 건을 골라 분류와 여행을 바꾸고, 확정하고, 지운다 */
export function TransactionList({
  filters,
  names,
}: {
  filters: TransactionFilters
  names: LedgerNames
}) {
  const { t, i18n } = useTranslation()
  const money = useMoneyText()
  const { notify } = useToast()
  const report = useErrorReporter()
  const query = useTransactions(filters)
  const { batch } = useTransactionMutations()
  const trash = useTrash()
  const [selecting, setSelecting] = useState(false)
  const [picked, setPicked] = useState<ReadonlySet<string>>(new Set())
  const [ask, setAsk] = useState<Ask | null>(null)

  const items = useMemo(() => query.data?.pages.flatMap((p) => p.items) ?? [], [query.data])
  const totals = query.data?.pages[0]?.totals
  const family = useMemo(
    () => (filters.category ? familyOf(filters.category, names.categories) : undefined),
    [filters.category, names.categories],
  )
  const groups = useMemo(() => groupByDay(items, family), [items, family])
  // 조건을 바꿔 목록에서 빠진 거래에는 적용하지 않는다
  const chosen = items.filter((tx) => picked.has(tx.id))
  const busy = batch.isPending || trash.busy

  const pick = (id: string, on: boolean) =>
    setPicked((old) => {
      const next = new Set(old)
      if (on) next.add(id)
      else next.delete(id)
      return next
    })
  const finish = () => {
    setSelecting(false)
    setPicked(new Set())
  }

  const run = async (rows: Transaction[], body: Omit<TransactionBatchRequest, 'items'>) => {
    try {
      const result = await batch.mutateAsync({
        ...body,
        items: rows.map(({ id, version }) => ({ id, version })),
      })
      const missed = result.conflicts.length + result.missing.length
      if (result.succeeded.length > 0)
        notify(t('book.batch.done', { n: result.succeeded.length }), 'ok')
      if (missed > 0) {
        // 다시 읽은 값을 보고 고를 수 있게 바꾸지 못한 거래만 남긴다
        notify(t('book.batch.conflicts', { n: missed }), 'error')
        setPicked(new Set(result.conflicts.map((c) => c.id)))
      } else finish()
      setAsk(null)
    } catch (e) {
      report(e, 'transaction')
    }
  }
  const removePicked = async () => {
    const gone = await trash.remove(chosen)
    if (gone.length === chosen.length) finish()
    else setPicked(new Set(chosen.map((tx) => tx.id).filter((id) => !gone.includes(id))))
  }

  if (query.isLoading || names.loading)
    return (
      <div className="flex flex-col gap-3" aria-busy>
        <Skeleton className="h-[76px]" />
        <Skeleton className="h-[76px]" />
        <Skeleton className="h-[76px]" />
      </div>
    )
  if (query.error && items.length === 0)
    return (
      <ErrorNotice
        text={errorText(t, query.error)}
        onRetry={() => void query.refetch()}
        retryLabel={t('common.retry')}
      />
    )

  const canCategorize = canShareCategory(chosen)
  return (
    <div className="flex flex-col gap-3" data-testid="transaction-list">
      <div className="flex min-h-12 items-center justify-between gap-3">
        <p className="min-w-0 text-sub tabular-nums text-muted" data-testid="list-totals">
          {totals
            ? [
                t('book.count', { n: totals.count }),
                t('book.spentOf', { amount: money(jpy(totals.expense_minor_jpy)) }),
                totals.income_minor_jpy > 0
                  ? t('book.incomeOf', { amount: money(jpy(totals.income_minor_jpy)) })
                  : null,
              ]
                .filter(Boolean)
                .join(' · ')
            : null}
        </p>
        {items.length > 0 ? (
          <Button
            size="sm"
            onClick={() => (selecting ? finish() : setSelecting(true))}
            data-testid="select-toggle"
          >
            {selecting ? t('book.batch.finish') : t('book.batch.select')}
          </Button>
        ) : null}
      </div>
      {totals && totals.hidden_count > 0 ? (
        <p className="flex items-center gap-1.5 text-sub text-muted" data-testid="hidden-count">
          <Icon name="info" size={16} className="text-icon-soft" />
          {t('book.hiddenCount', { n: totals.hidden_count })}
        </p>
      ) : null}

      {selecting ? (
        <div
          role="toolbar"
          aria-label={t('book.batch.toolbar')}
          data-testid="batch-bar"
          className="elevation-float sticky top-[calc(var(--bar-h)+var(--safe-top)+8px)] z-10 flex flex-col gap-2 rounded-button bg-bg-raised p-3"
        >
          <div className="flex items-center justify-between gap-3">
            <span aria-live="polite" className="text-sub font-semibold tabular-nums">
              {t('book.batch.selected', { n: chosen.length })}
            </span>
            <Button
              size="sm"
              variant="ghost"
              onClick={() =>
                setPicked(
                  chosen.length === items.length ? new Set() : new Set(items.map((tx) => tx.id)),
                )
              }
            >
              {chosen.length === items.length ? t('book.batch.none') : t('book.batch.all')}
            </Button>
          </div>
          <div className="flex flex-wrap gap-2">
            <Button
              size="sm"
              disabled={busy || !canCategorize}
              onClick={() => setAsk({ kind: 'category', items: chosen })}
              data-testid="batch-category"
            >
              {t('parts.categorize')}
            </Button>
            <Button
              size="sm"
              disabled={busy || chosen.length === 0}
              onClick={() => setAsk({ kind: 'trip', items: chosen })}
              data-testid="batch-trip"
            >
              {t('book.batch.trip')}
            </Button>
            <Button
              size="sm"
              disabled={busy || chosen.length === 0}
              onClick={() => void run(chosen, { action: 'confirm' })}
              data-testid="batch-confirm"
            >
              {t('book.confirm')}
            </Button>
            <Button
              size="sm"
              variant="danger"
              disabled={busy || chosen.length === 0}
              onClick={() => void removePicked()}
              data-testid="batch-delete"
            >
              {t('common.delete')}
            </Button>
          </div>
          {chosen.length > 0 && !canCategorize ? (
            <p className="text-caption text-muted">{t('book.batch.mixed')}</p>
          ) : null}
        </div>
      ) : null}

      {groups.length === 0 ? (
        <EmptyState title={t('book.empty')} body={t('book.emptyBody')} />
      ) : (
        groups.map((g, i) => (
          <section key={g.date} aria-labelledby={`day-${g.date}`} data-testid="day-group">
            <div className="flex min-h-10 items-center justify-between gap-3 border-b border-line text-sub text-muted">
              <h3 id={`day-${g.date}`} className="font-medium">
                {formatLongDate(g.date, i18n.language)}
              </h3>
              {/* 다음 쪽에 같은 날짜가 이어질 수 있으면 아직 합계가 아니다 */}
              {i === groups.length - 1 && query.hasNextPage ? null : (
                <span className="tabular-nums" data-testid="day-total">
                  {money(jpy(g.spent))}
                </span>
              )}
            </div>
            <div className="-mx-4 divide-y divide-line">
              {g.items.map((tx) => (
                <TransactionRow
                  key={tx.id}
                  transaction={tx}
                  category={rowCategory(tx, names)}
                  icon={rowIcon(tx, names)}
                  description={describe(tx, names, t)}
                  selected={selecting && picked.has(tx.id)}
                  onSelectChange={selecting ? (on) => pick(tx.id, on) : undefined}
                  onCategorize={
                    selecting || !canShareCategory([tx])
                      ? undefined
                      : () => setAsk({ kind: 'category', items: [tx] })
                  }
                  onDelete={selecting ? undefined : () => void trash.remove([tx])}
                />
              ))}
            </div>
          </section>
        ))
      )}
      {query.hasNextPage ? (
        <Button
          block
          disabled={query.isFetchingNextPage}
          onClick={() => void query.fetchNextPage()}
          data-testid="list-more"
        >
          {query.isFetchingNextPage ? t('common.loading') : t('book.more')}
        </Button>
      ) : null}

      <BatchSheet
        key={ask ? `${ask.kind}-${ask.items.map((x) => x.id).join()}` : 'closed'}
        ask={ask}
        names={names}
        busy={busy}
        onClose={() => setAsk(null)}
        onSave={(body) => ask && void run(ask.items, body)}
      />
    </div>
  )
}

/** 한 분류로 바꿀 수 있는 거래. 이체에는 분류가 없고, 수입과 지출은 분류가 다르다 */
function canShareCategory(items: readonly Transaction[]): boolean {
  return items.length > 0 && (items.every(isSpending) || items.every((tx) => tx.type === 'income'))
}

function rowCategory(tx: Transaction, names: LedgerNames): string | undefined {
  if (tx.splits.length === 0) return undefined
  return [...new Set(tx.splits.map((s) => names.categoryName(s.category_id)))].join(', ')
}

const rowIcon = (tx: Transaction, names: LedgerNames) =>
  tx.type === 'transfer'
    ? 'arrow-left-right'
    : tx.splits.length > 0
      ? names.iconOf(tx.splits[0].category_id)
      : 'wallet'

function describe(tx: Transaction, names: LedgerNames, t: (key: string) => string): string {
  const kind = tx.type === 'expense' || tx.type === 'income' ? null : t(`book.type.${tx.type}`)
  return [
    tx.review_state === 'needs_review' ? t('book.needsReview') : null,
    tx.status === 'voided' ? t('book.status.voided') : null,
    kind,
    rowCategory(tx, names),
    tx.type === 'transfer'
      ? tx.entries.map((e) => names.accountName(e.account_id)).join(' → ')
      : null,
    tx.visibility === 'private' ? t('book.private') : null,
    tx.note,
  ]
    .filter(Boolean)
    .join(' · ')
}

function BatchSheet({
  ask,
  names,
  busy,
  onClose,
  onSave,
}: {
  ask: Ask | null
  names: LedgerNames
  busy: boolean
  onClose: () => void
  onSave: (body: Omit<TransactionBatchRequest, 'items'>) => void
}) {
  const { t } = useTranslation()
  const trips = useTrips()
  const one = ask?.items.length === 1 ? ask.items[0] : undefined
  const [category, setCategory] = useState(
    one && one.splits.length === 1 ? one.splits[0].category_id : '',
  )
  const [trip, setTrip] = useState(one?.trip_id ?? '')
  const income = ask?.items.every((tx) => tx.type === 'income')
  const split = ask?.items.some((tx) => tx.splits.length > 1)
  const isCategory = ask?.kind === 'category'
  return (
    <Sheet
      open={!!ask}
      title={isCategory ? t('parts.categorize') : t('book.batch.trip')}
      onClose={onClose}
      footer={
        <Button
          variant="primary"
          block
          disabled={busy || (isCategory && !category)}
          onClick={() =>
            onSave(
              isCategory
                ? { action: 'set_category', category_id: category }
                : { action: 'set_trip', trip_id: trip || null },
            )
          }
          data-testid="batch-save"
        >
          {t('book.batch.apply', { n: ask?.items.length ?? 0 })}
        </Button>
      }
    >
      {isCategory ? (
        <CategorySelect
          id="batch-category-select"
          data-testid="batch-category-select"
          label={t('book.field.category')}
          names={names}
          flows={income ? ['income'] : ['expense', 'non_consumption']}
          empty={t('book.choose')}
          value={category}
          onChange={setCategory}
          hint={split ? t('book.batch.splitHint') : undefined}
        />
      ) : (
        <TripSelect
          id="batch-trip-select"
          data-testid="batch-trip-select"
          label={t('book.field.trip')}
          trips={trips.data ?? []}
          empty={t('book.noTrip')}
          value={trip}
          onChange={setTrip}
        />
      )}
    </Sheet>
  )
}
