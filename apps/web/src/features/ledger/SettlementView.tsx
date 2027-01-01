import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  useSettlementCreate,
  useSettlementPreview,
  useSettlements,
  useTransactions,
} from '@/api/ledger'
import type { Settlement, SettlementPreview, Transaction } from '@/api/types'
import { uuid7 } from '@/api/uuid7'
import { Card } from '@/components/Card'
import { DateField } from '@/components/DateField'
import { Icon } from '@/components/Icon'
import { ListRow } from '@/components/ListRow'
import { Sheet } from '@/components/Sheet'
import { useToast } from '@/components/Toast'
import { TransactionRow, useMoneyText } from '@/components/TransactionRow'
import { Badge, Button, EmptyState, ErrorNotice, Skeleton } from '@/components/ui'
import { errorText, useErrorReporter } from '@/hooks/useErrorReporter'
import { formatPeriod, monthDay } from '@/lib/format'
import { jpy } from '@/lib/money'
import { AccountSelect, openAccounts } from './fields'
import { Fact, Section } from './LedgerFrame'
import { addDays, isSpending, monthOf, monthPeriod, type Period } from './model'
import type { LedgerNames } from './names'

/** 지난 정산의 다음 날부터 오늘까지. 오늘까지 정산했으면 그 기간을, 정산한 적이 없으면 이번 달을 보인다 */
export function defaultRange(
  settlements: readonly Pick<Settlement, 'from' | 'to'>[],
  today: string,
  startDay: number,
): Period {
  const last = [...settlements].sort((a, b) => b.to.localeCompare(a.to))[0]
  if (!last) return { from: monthPeriod(monthOf(today, startDay), startDay).from, to: today }
  if (last.to >= today) return { from: last.from, to: last.to }
  return { from: addDays(last.to, 1), to: today }
}

/** 정산에 들어가는 거래. 공동 계정에서 낸 돈과 각자의 개인 지출은 뺀다 */
export function isSettled(tx: Transaction, names: Pick<LedgerNames, 'accountById'>): boolean {
  if (!isSpending(tx) || tx.status === 'voided' || tx.visibility === 'private') return false
  return tx.entries.some((e) => {
    const account = names.accountById.get(e.account_id)
    // 목록에 없는 계정은 상대의 개인 계정이다
    const payer = account ? account.owner_sub : 'partner'
    if (!payer) return false
    return tx.scope === 'shared' || (!!tx.beneficiary_sub && tx.beneficiary_sub !== payer)
  })
}

export function SettlementView({ names }: { names: LedgerNames }) {
  const { t } = useTranslation()
  const history = useSettlements()
  const [chosen, setChosen] = useState<Period | null>(null)
  if (history.isLoading || names.loading)
    return (
      <div className="flex flex-col gap-4" aria-busy>
        <Skeleton className="h-24" />
        <Skeleton className="h-64" />
      </div>
    )
  if (history.error && !history.data)
    return (
      <ErrorNotice
        text={errorText(t, history.error)}
        onRetry={() => void history.refetch()}
        retryLabel={t('common.retry')}
      />
    )
  const period = chosen ?? defaultRange(history.data ?? [], names.today, names.startDay)
  return (
    <>
      <div className="grid grid-cols-2 gap-3">
        <DateField
          label={t('bookSettings.settlement.from')}
          value={period.from}
          max={period.to}
          onChange={(from) => from && setChosen({ ...period, from })}
          testId="settlement-from"
        />
        <DateField
          label={t('bookSettings.settlement.to')}
          value={period.to}
          min={period.from}
          onChange={(to) => to && setChosen({ ...period, to })}
          testId="settlement-to"
        />
      </div>
      <Preview key={`${period.from}/${period.to}`} period={period} names={names} />
      <History rows={history.data ?? []} names={names} />
    </>
  )
}

function Preview({ period, names }: { period: Period; names: LedgerNames }) {
  const { t } = useTranslation()
  const money = useMoneyText()
  const preview = useSettlementPreview(period.from, period.to)
  const [items, setItems] = useState(false)
  const [finishing, setFinishing] = useState(false)
  if (preview.isLoading) return <Skeleton className="h-64" />
  if (!preview.data)
    return (
      <ErrorNotice
        text={errorText(t, preview.error)}
        onRetry={() => void preview.refetch()}
        retryLabel={t('common.retry')}
      />
    )
  const p = preview.data
  const due = !!p.from_sub && !!p.to_sub && p.amount_minor_jpy > 0
  return (
    <>
      <Card className="flex flex-col gap-4" data-testid="settlement-preview">
        <div className="flex flex-col gap-1">
          <p className="flex flex-wrap items-center gap-2 text-body text-muted">
            {due
              ? t('bookSettings.settlement.sends', {
                  from: names.personName(p.from_sub),
                  to: names.personName(p.to_sub),
                })
              : t('bookSettings.settlement.even')}
            {p.estimated_count > 0 ? (
              <Badge tone="warn">{t('bookSettings.settlement.estimated')}</Badge>
            ) : null}
          </p>
          <p className="text-title-lg tabular-nums sm:text-display" data-testid="settlement-amount">
            {money(jpy(p.amount_minor_jpy))}
          </p>
          {p.estimated_count > 0 ? (
            <p className="text-sub text-muted">
              {t('bookSettings.settlement.estimatedHint', { n: p.estimated_count })}
            </p>
          ) : null}
        </div>
        <div className="grid gap-4 sm:grid-cols-2">
          {p.people.map((x) => (
            <div key={x.user_sub} data-testid="settlement-person">
              <h3 className="text-body font-semibold">{names.personName(x.user_sub)}</h3>
              <dl className="m-0 divide-y divide-line">
                <Fact
                  label={t('bookSettings.settlement.paid')}
                  value={money(jpy(x.paid_minor_jpy))}
                />
                <Fact
                  label={t('bookSettings.settlement.owed')}
                  value={money(jpy(x.owed_minor_jpy))}
                />
                {x.adjusted_minor_jpy !== 0 ? (
                  <Fact
                    label={t(
                      x.adjusted_minor_jpy > 0
                        ? 'bookSettings.settlement.sent'
                        : 'bookSettings.settlement.received',
                    )}
                    value={money(
                      jpy(x.adjusted_minor_jpy < 0 ? -x.adjusted_minor_jpy : x.adjusted_minor_jpy),
                    )}
                  />
                ) : null}
              </dl>
            </div>
          ))}
        </div>
        <div className="flex flex-wrap gap-2">
          <Button
            aria-expanded={items}
            onClick={() => setItems((v) => !v)}
            data-testid="settlement-items-toggle"
          >
            {t(items ? 'bookSettings.settlement.hideItems' : 'bookSettings.settlement.showItems')}
          </Button>
          {due ? (
            <Button
              variant="primary"
              onClick={() => setFinishing(true)}
              data-testid="settlement-finish"
            >
              {t('bookSettings.settlement.finish')}
            </Button>
          ) : null}
        </div>
      </Card>
      {items ? <Items period={period} names={names} /> : null}
      {finishing ? (
        <FinishSheet preview={p} names={names} onClose={() => setFinishing(false)} />
      ) : null}
    </>
  )
}

function Items({ period, names }: { period: Period; names: LedgerNames }) {
  const { t } = useTranslation()
  const query = useTransactions(period, 100)
  const rows = useMemo(
    () => (query.data?.pages.flatMap((p) => p.items) ?? []).filter((tx) => isSettled(tx, names)),
    [query.data, names],
  )
  if (query.isLoading) return <Skeleton className="h-40" />
  if (query.error)
    return (
      <ErrorNotice
        text={errorText(t, query.error)}
        onRetry={() => void query.refetch()}
        retryLabel={t('common.retry')}
      />
    )
  return (
    <Section id="settlement-items" title={t('bookSettings.settlement.items')}>
      <div className="-mx-4 divide-y divide-line" data-testid="settlement-items">
        {rows.map((tx) => (
          <TransactionRow
            key={tx.id}
            transaction={tx}
            category={names.categoryName(tx.splits[0]?.category_id)}
            icon={names.iconOf(tx.splits[0]?.category_id)}
            description={[
              monthDay(tx.booked_on),
              names.accountName(tx.entries[0]?.account_id ?? ''),
              tx.scope === 'personal' && tx.beneficiary_sub
                ? t('bookSettings.settlement.for', { name: names.personName(tx.beneficiary_sub) })
                : null,
            ]
              .filter(Boolean)
              .join(' · ')}
          />
        ))}
      </div>
      {rows.length === 0 && !query.hasNextPage ? (
        <p className="text-sub text-muted">{t('bookSettings.settlement.noItems')}</p>
      ) : null}
      {query.hasNextPage ? (
        <Button
          block
          disabled={query.isFetchingNextPage}
          onClick={() => void query.fetchNextPage()}
        >
          {t('book.more')}
        </Button>
      ) : null}
    </Section>
  )
}

/** 정산 완료. 계정 두 개를 고르면 이체 거래도 함께 남긴다 */
function FinishSheet({
  preview: p,
  names,
  onClose,
}: {
  preview: SettlementPreview
  names: LedgerNames
  onClose: () => void
}) {
  const { t } = useTranslation()
  const money = useMoneyText()
  const { notify } = useToast()
  const report = useErrorReporter()
  const create = useSettlementCreate()
  const [id] = useState(() => uuid7())
  const [from, setFrom] = useState('')
  const [to, setTo] = useState('')
  const owned = (sub: string | null | undefined) =>
    openAccounts(names.accounts).filter((a) => a.owner_sub === sub && a.currency === 'JPY')
  const half = !from !== !to
  const submit = async () => {
    try {
      await create.mutateAsync({
        id,
        from: p.from,
        to: p.to,
        ...(from && to ? { from_account_id: from, to_account_id: to } : {}),
      })
      notify(t('bookSettings.settlement.done'), 'ok')
      onClose()
    } catch (e) {
      report(e, 'transaction')
    }
  }
  return (
    <Sheet
      open
      title={t('bookSettings.settlement.finish')}
      onClose={onClose}
      footer={
        <Button
          variant="primary"
          block
          disabled={half || create.isPending}
          onClick={() => void submit()}
          data-testid="settlement-save"
        >
          {t('bookSettings.settlement.finish')}
        </Button>
      }
    >
      <div className="flex flex-col gap-4">
        <div className="flex flex-col gap-1">
          <p className="text-body">
            {t('bookSettings.settlement.sends', {
              from: names.personName(p.from_sub),
              to: names.personName(p.to_sub),
            })}
          </p>
          <p className="text-title-lg tabular-nums">{money(jpy(p.amount_minor_jpy))}</p>
          <p className="text-sub text-muted">{formatPeriod(p.from, p.to)}</p>
        </div>
        <p className="text-sub text-muted">{t('bookSettings.settlement.accountsHint')}</p>
        <AccountSelect
          id="settlement-from-account"
          data-testid="settlement-from-account"
          label={t('bookSettings.settlement.fromAccount', { name: names.personName(p.from_sub) })}
          accounts={owned(p.from_sub)}
          empty={t('bookSettings.settlement.noRecord')}
          value={from}
          onChange={setFrom}
        />
        <AccountSelect
          id="settlement-to-account"
          data-testid="settlement-to-account"
          label={t('bookSettings.settlement.toAccount', { name: names.personName(p.to_sub) })}
          accounts={owned(p.to_sub)}
          empty={t('bookSettings.settlement.noRecord')}
          value={to}
          onChange={setTo}
        />
        {half ? (
          <p role="alert" className="text-sub text-error">
            {t('bookSettings.settlement.bothAccounts')}
          </p>
        ) : null}
      </div>
    </Sheet>
  )
}

function History({ rows, names }: { rows: readonly Settlement[]; names: LedgerNames }) {
  const { t } = useTranslation()
  const money = useMoneyText()
  return (
    <Section id="settlement-history" title={t('bookSettings.settlement.history')}>
      {rows.length === 0 ? (
        <EmptyState title={t('bookSettings.settlement.noHistory')} />
      ) : (
        <Card padded={false} className="divide-y divide-line" data-testid="settlement-history">
          {rows.map((s) => (
            <ListRow
              key={s.id}
              to={s.transaction_id ? `/ledger/${s.transaction_id}` : undefined}
              title={formatPeriod(s.from, s.to)}
              subtitle={t('bookSettings.settlement.sends', {
                from: names.personName(s.from_sub),
                to: names.personName(s.to_sub),
              })}
              trailing={
                <span className="inline-flex items-center gap-1 align-middle">
                  {money(jpy(s.amount_minor_jpy))}
                  {s.transaction_id ? (
                    <Icon name="chevron-right" size={20} className="text-icon-soft" />
                  ) : null}
                </span>
              }
              testId="settlement-past"
            />
          ))}
        </Card>
      )}
    </Section>
  )
}
