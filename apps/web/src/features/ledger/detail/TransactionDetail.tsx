import { useState, type ComponentType, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useNavigate } from 'react-router'
import { useTransaction, useTransactionMutations } from '@/api/ledger'
import { useTrips } from '@/api/trips'
import { Icon } from '@/components/Icon'
import { useMoneyText } from '@/components/TransactionRow'
import { useToast } from '@/components/Toast'
import { Badge, Button, ErrorNotice, Skeleton } from '@/components/ui'
import { LinkedPhotos } from '@/features/media/link/LinkedPhotos'
import { errorText, useErrorReporter } from '@/hooks/useErrorReporter'
import { formatLongDate, formatTime } from '@/lib/format'
import { jpy } from '@/lib/money'
import { bpsToText, isSpending, shortRate } from '../model'
import type { LedgerNames } from '../names'
import { useTrash } from '../useTrash'
import {
  AccountEditor,
  AmountEditor,
  CategoryEditor,
  MerchantEditor,
  NoteEditor,
  RefundEditor,
  ShareEditor,
  TimeEditor,
  TripEditor,
  VisibilityEditor,
  type EditorProps,
} from './editors'
import { EditRow } from './EditRow'
import { useFieldSave, type Read } from './save'

interface FieldRow {
  field: string
  label: string
  value: ReactNode
  /** 없으면 고칠 수 없다 */
  Editor?: ComponentType<EditorProps>
  read: Read
}

const abs = (n: number) => (n < 0 ? -n : n)
const LINK = 'inline-flex min-h-12 items-center gap-1 font-semibold text-brand-text'

/** 거래 상세(문서 03). 칸마다 눌러 고치고, 상대가 같은 칸을 먼저 고쳤으면 두 값을 보고 고른다 */
export function TransactionDetail({ id, names }: { id: string; names: LedgerNames }) {
  const { t, i18n } = useTranslation()
  const nav = useNavigate()
  const money = useMoneyText()
  const { notify } = useToast()
  const report = useErrorReporter()
  const { query, start, save, conflict, busy } = useFieldSave(id)
  const { batch } = useTransactionMutations()
  const trash = useTrash()
  const trips = useTrips()
  const [open, setOpen] = useState<string | null>(null)
  const tx = query.data
  const original = useTransaction(tx?.refund_of ?? undefined).data

  if (query.isLoading || names.loading)
    return (
      <div className="flex flex-col gap-4" aria-busy>
        <Skeleton className="h-14 w-60" />
        <Skeleton className="h-64" />
      </div>
    )
  if (!tx)
    return (
      <ErrorNotice
        text={errorText(t, query.error)}
        onRetry={() => void query.refetch()}
        retryLabel={t('common.retry')}
      />
    )

  const merchant = (names.ja ? null : tx.merchant_name_ko) || tx.merchant_name
  const estimated = tx.entries.some((e) => e.amount_state === 'estimated')
  const foreign = tx.total.currency !== 'JPY'
  const quoted = tx.entries.find((e) => e.fx_rate && e.fx_date)
  const incoming = tx.type === 'income' || tx.type === 'refund'
  const deleted = !!tx.deleted_at
  const simple = isSpending(tx) || tx.type === 'income'
  // 상대가 비공개로 둔 계정에서 낸 거래는 그 계정을 다시 보낼 수 없다
  const known = tx.entries.every((e) => names.accountById.has(e.account_id))
  const oneEntry = tx.entries.length === 1 && known
  const trip = trips.data?.find((x) => x.id === tx.trip_id)

  const rows: (FieldRow | false)[] = [
    {
      field: 'amount',
      label: t('parts.amount'),
      value: (
        <div className="flex flex-col tabular-nums">
          <span className="font-semibold">{money(tx.total)}</span>
          {tx.splits.length > 1 ? (
            <span className="text-sub text-muted">{t('book.detail.splitAmount')}</span>
          ) : null}
        </div>
      ),
      Editor: simple && oneEntry && tx.splits.length === 1 ? AmountEditor : undefined,
      read: (x) => [x.total, x.entries.map((e) => [e.account_id, e.amount_minor])],
    },
    tx.type !== 'transfer' && {
      field: 'merchant',
      label: t('book.field.merchant'),
      value: merchant || t('common.unset'),
      Editor: MerchantEditor,
      read: (x) => x.merchant_name,
    },
    tx.splits.length > 0 && {
      field: 'category',
      label: t('book.field.category'),
      value:
        tx.splits.length === 1 ? (
          names.categoryName(tx.splits[0].category_id)
        ) : (
          <ul className="m-0 flex list-none flex-col gap-1 p-0" data-testid="splits">
            {tx.splits.map((s) => (
              <li key={s.id} className="flex items-baseline justify-between gap-3">
                <span className="min-w-0">
                  {names.categoryName(s.category_id)}
                  {s.memo ? <span className="text-sub text-muted"> · {s.memo}</span> : null}
                </span>
                <span className="shrink-0 tabular-nums">
                  {money({ minor: abs(s.amount_minor), currency: s.currency })}
                </span>
              </li>
            ))}
          </ul>
        ),
      Editor: simple ? CategoryEditor : undefined,
      read: (x) => [x.total, x.splits.map((s) => [s.category_id, s.amount_minor])],
    },
    {
      field: 'account',
      label: t('book.field.account'),
      value: (
        <ul className="m-0 flex list-none flex-col gap-1 p-0">
          {tx.entries.map((e) => (
            <li key={e.id} className="flex items-baseline justify-between gap-3">
              <span className="min-w-0">{names.accountName(e.account_id)}</span>
              {tx.entries.length > 1 ? (
                <span className="shrink-0 tabular-nums">
                  {names.accountById.has(e.account_id)
                    ? money({
                        minor: e.amount_minor,
                        currency: names.accountById.get(e.account_id)!.currency,
                      })
                    : money(jpy(e.base_minor_jpy))}
                </span>
              ) : null}
            </li>
          ))}
        </ul>
      ),
      Editor:
        (simple && tx.entries.length === 1) || (tx.type === 'transfer' && known)
          ? AccountEditor
          : undefined,
      read: (x) => [x.total, x.entries.map((e) => [e.account_id, e.amount_minor])],
    },
    isSpending(tx) && {
      field: 'shares',
      label: t('book.field.shares'),
      value:
        tx.scope === 'shared' ? (
          <ul className="m-0 flex list-none flex-col gap-1 p-0" data-testid="shares">
            {tx.shares.map((s) => (
              <li key={s.user_sub} className="flex items-baseline justify-between gap-3">
                <span>{`${names.personName(s.user_sub)} ${bpsToText(s.share_bps)}%`}</span>
                <span className="tabular-nums">{money(jpy(abs(s.owed_minor_jpy)))}</span>
              </li>
            ))}
          </ul>
        ) : (
          t('book.detail.personal', {
            name: names.personName(
              tx.beneficiary_sub ??
                names.accountById.get(tx.entries[0]?.account_id)?.owner_sub ??
                tx.created_by,
            ),
          })
        ),
      // 비공개 거래는 먼저 공개 범위를 바꾼다
      Editor: tx.visibility === 'shared' ? ShareEditor : undefined,
      read: (x) => [x.scope, x.beneficiary_sub, x.shares.map((s) => [s.user_sub, s.share_bps])],
    },
    {
      field: 'at',
      label: t('book.field.occurred_at'),
      value: `${formatLongDate(tx.booked_on, i18n.language)} ${formatTime(tx.occurred_at, tx.occurred_tz)}`,
      Editor: TimeEditor,
      read: (x) => [x.occurred_at, x.occurred_tz],
    },
    simple && {
      field: 'trip',
      label: t('book.field.trip'),
      value: tx.trip_id ? (
        <div className="flex flex-wrap gap-x-4">
          <Link to={`/trips/${tx.trip_id}`} className={LINK}>
            {trip?.title ?? t('book.detail.openTrip')}
          </Link>
          {tx.card_id ? (
            <Link to={`/trips/${tx.trip_id}?card=${tx.card_id}`} className={LINK}>
              {t('book.detail.openCard')}
            </Link>
          ) : null}
        </div>
      ) : (
        t('book.noTrip')
      ),
      Editor: TripEditor,
      read: (x) => x.trip_id,
    },
    tx.type === 'refund' && {
      field: 'refund',
      label: t('book.field.refund_of'),
      value: tx.refund_of ? (
        <Link to={`/ledger/${tx.refund_of}`} className={LINK}>
          {original
            ? [
                (names.ja ? null : original.merchant_name_ko) || original.merchant_name,
                money(original.total),
              ]
                .filter(Boolean)
                .join(' · ')
            : t('book.detail.openOriginal')}
        </Link>
      ) : (
        t('common.unset')
      ),
      Editor: RefundEditor,
      read: (x) => x.refund_of,
    },
    {
      field: 'note',
      label: t('book.field.note'),
      value: tx.note || t('common.unset'),
      Editor: NoteEditor,
      read: (x) => x.note,
    },
    {
      field: 'visibility',
      label: t('book.field.visibility'),
      value: tx.visibility === 'private' ? t('book.private') : t('book.visibleToBoth'),
      // 만든 사람만 개인 자료로 바꿀 수 있다
      Editor: tx.created_by === names.mySub ? VisibilityEditor : undefined,
      read: (x) => x.visibility,
    },
  ]

  const confirm = async () => {
    try {
      const result = await batch.mutateAsync({
        action: 'confirm',
        items: [{ id: tx.id, version: tx.version }],
      })
      if (result.succeeded.length > 0) notify(t('book.detail.confirmed'), 'ok')
      else notify(t('book.batch.conflicts', { n: 1 }), 'error')
    } catch (e) {
      report(e, 'transaction')
    }
  }
  const remove = async () => {
    const gone = await trash.remove([tx])
    if (gone.length > 0) void nav('/ledger', { replace: true })
  }

  return (
    <div className="flex flex-col gap-6">
      <div className="flex flex-col gap-1">
        <p className="flex flex-wrap items-center gap-2 text-sub text-muted">
          {merchant || t(`book.type.${tx.type}`)}
          {tx.type !== 'expense' ? <Badge>{t(`book.type.${tx.type}`)}</Badge> : null}
          {tx.review_state === 'needs_review' ? (
            <Badge tone="warn">{t('book.needsReview')}</Badge>
          ) : null}
          {tx.status !== 'posted' ? <Badge>{t(`book.status.${tx.status}`)}</Badge> : null}
          {tx.one_off ? <Badge>{t('book.oneOff')}</Badge> : null}
        </p>
        <p
          data-testid="detail-total"
          className={`text-title-lg tabular-nums sm:text-display ${tx.type === 'income' ? 'text-success-text' : 'text-text'} ${
            tx.status === 'voided' ? 'line-through' : ''
          }`}
        >
          {`${incoming ? '+' : ''}${money(tx.total)}`}
        </p>
        {foreign ? (
          <p className="text-body tabular-nums text-muted" data-testid="detail-yen">
            {estimated
              ? t('parts.about', { amount: money(jpy(abs(tx.base_minor_jpy))) })
              : money(jpy(abs(tx.base_minor_jpy)))}
          </p>
        ) : null}
        {foreign && quoted ? (
          <p className="text-sub tabular-nums text-muted" data-testid="detail-rate">
            {t('book.rate', {
              currency: tx.total.currency,
              rate: shortRate(quoted.fx_rate!),
              date: formatLongDate(quoted.fx_date!, i18n.language),
            })}
          </p>
        ) : null}
      </div>

      {deleted ? (
        <div className="flex items-center justify-between gap-3 rounded-button bg-bg-weak px-4 py-2">
          <p className="text-sub">{t('book.detail.inTrash')}</p>
          <Button
            size="sm"
            disabled={trash.busy}
            onClick={() => void trash.restore([tx])}
            data-testid="detail-restore"
          >
            {t('common.undo')}
          </Button>
        </div>
      ) : null}
      {!deleted && tx.review_state === 'needs_review' ? (
        <Button
          variant="primary"
          block
          disabled={batch.isPending}
          onClick={() => void confirm()}
          data-testid="detail-confirm"
        >
          {t('book.confirm')}
        </Button>
      ) : null}

      <div className="divide-y divide-line border-y border-line">
        {rows
          .filter((r): r is FieldRow => !!r)
          .map(({ field, label, value, Editor, read }) => (
            <EditRow
              key={field}
              field={field}
              label={label}
              value={value}
              open={open === field}
              onOpen={
                Editor && !deleted
                  ? () => {
                      start(tx)
                      setOpen(field)
                    }
                  : undefined
              }
              editor={
                Editor ? (
                  <Editor
                    tx={tx}
                    names={names}
                    busy={busy}
                    conflict={conflict}
                    onCancel={() => setOpen(null)}
                    onSave={(body) =>
                      void save(body, read).then((ok) => {
                        if (ok) setOpen(null)
                      })
                    }
                  />
                ) : null
              }
            />
          ))}
        {tx.receipt_ids.length > 0 ? (
          <div className="flex flex-wrap items-center gap-x-4 py-2" data-testid="detail-receipts">
            <span className="w-20 shrink-0 text-sub text-muted">{t('book.receipt')}</span>
            {tx.receipt_ids.map((r, i) => (
              <Link key={r} to={`/receipts/${r}`} className={LINK} data-testid="detail-receipt">
                <Icon name="receipt" size={20} />
                {tx.receipt_ids.length > 1
                  ? t('book.detail.receiptNo', { n: i + 1 })
                  : t('book.detail.openReceipt')}
              </Link>
            ))}
          </div>
        ) : null}
        <LinkedPhotos mediaIds={tx.media_ids} />
      </div>

      {deleted ? null : (
        <div className="flex flex-wrap gap-2">
          {tx.type === 'expense' ? (
            <Link
              to={`/ledger/new?type=refund&refund_of=${tx.id}`}
              data-testid="detail-refund"
              className="motion-press inline-flex min-h-12 items-center rounded-button bg-bg-weak px-4 text-body font-semibold hover:bg-bg-soft"
            >
              {t('book.detail.addRefund')}
            </Link>
          ) : null}
          <Button
            variant="danger"
            disabled={trash.busy}
            onClick={() => void remove()}
            data-testid="detail-delete"
          >
            {t('common.delete')}
          </Button>
        </div>
      )}
    </div>
  )
}
