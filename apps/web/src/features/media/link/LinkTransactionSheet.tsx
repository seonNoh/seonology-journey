import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useTransaction, useTransactionMutations, useTransactions } from '@/api/ledger'
import type { MediaItem, Transaction } from '@/api/types'
import { Icon } from '@/components/Icon'
import { Sheet } from '@/components/Sheet'
import { useMoneyText } from '@/components/TransactionRow'
import { useToast } from '@/components/Toast'
import { Button, ErrorNotice, Input, Skeleton } from '@/components/ui'
import { errorText, useErrorReporter } from '@/hooks/useErrorReporter'
import { formatLongDate, formatTime } from '@/lib/format'
import { linkMedia, shiftDate } from './linkMedia'

export interface LinkTransactionSheetProps {
  open: boolean
  onClose: () => void
  /** 여행과 촬영 시각으로 연결할 거래의 후보를 고른다 */
  media: MediaItem
  /** 이미 연결한 거래(`MediaDetail.transaction_ids`) */
  transactionIds: string[]
}

/** 사진을 붙일 만한 거래. 이체와 잔액 조정은 뺀다 */
const LINKABLE = ['expense', 'refund', 'income']

/** 사진에 거래를 연결하거나 끊는 시트 */
export function LinkTransactionSheet({ open, ...rest }: LinkTransactionSheetProps) {
  return open ? <Body {...rest} /> : null
}

function Body({ onClose, media, transactionIds }: Omit<LinkTransactionSheetProps, 'open'>) {
  const { t } = useTranslation()
  const { notify } = useToast()
  const report = useErrorReporter()
  const { patch } = useTransactionMutations()
  const [text, setText] = useState('')
  const [q, setQ] = useState('')
  const day = media.taken_on ?? (media.taken_at ?? media.created_at).slice(0, 10)
  const query = useTransactions(q ? { q } : { from: shiftDate(day, -1), to: shiftDate(day, 1) })

  const rows = useMemo(() => {
    const found =
      query.data?.pages
        .flatMap((p) => p.items)
        .filter((tx) => LINKABLE.includes(tx.type) && !transactionIds.includes(tx.id)) ?? []
    if (q || !media.taken_at) return found
    // 찍은 시각에 가까운 거래부터
    const at = Date.parse(media.taken_at)
    const gap = (tx: Transaction) => Math.abs(Date.parse(tx.occurred_at) - at)
    return [...found].sort((a, b) => gap(a) - gap(b))
  }, [query.data, transactionIds, q, media.taken_at])

  const toggle = async (tx: Transaction) => {
    const on = !tx.media_ids.includes(media.id)
    try {
      await linkMedia(patch.mutateAsync, tx, media.id, on)
      notify(t(on ? 'albums.link.added' : 'albums.link.removed'), 'ok')
    } catch (e) {
      report(e, 'transaction')
    }
  }
  const row = { mediaId: media.id, busy: patch.isPending, onToggle: toggle }

  return (
    <Sheet open onClose={onClose} title={t('albums.linkTransaction')}>
      <div className="flex flex-col gap-6" data-testid="link-sheet">
        {transactionIds.length > 0 ? (
          <section className="flex flex-col gap-1" data-testid="link-linked">
            <h3 className="text-body font-semibold">{t('albums.link.linked')}</h3>
            <ul className="divide-y divide-line">
              {transactionIds.map((id) => (
                <LinkedRow key={id} id={id} {...row} />
              ))}
            </ul>
          </section>
        ) : null}
        <section className="flex flex-col gap-2">
          <form
            role="search"
            className="flex gap-2"
            onSubmit={(e) => {
              e.preventDefault()
              setQ(text.trim())
            }}
          >
            <Input
              value={text}
              onChange={(e) => setText(e.target.value)}
              placeholder={t('albums.link.search')}
              aria-label={t('albums.link.search')}
              data-testid="link-search"
            />
            <Button variant="outline" type="submit" aria-label={t('common.search')}>
              <Icon name="search" size={20} />
            </Button>
          </form>
          <h3 className="pt-2 text-body font-semibold">
            {t(q ? 'albums.link.results' : 'albums.link.near')}
          </h3>
          {query.isError && !query.data ? (
            <ErrorNotice
              text={errorText(t, query.error)}
              onRetry={() => void query.refetch()}
              retryLabel={t('common.retry')}
            />
          ) : query.isLoading ? (
            <Skeleton className="h-[76px]" />
          ) : rows.length === 0 && !query.hasNextPage ? (
            <p className="text-body text-muted">
              {t(
                query.data?.pages.some((p) => p.items.some((tx) => transactionIds.includes(tx.id)))
                  ? 'albums.link.allLinked'
                  : 'albums.link.none',
              )}
            </p>
          ) : (
            <ul className="divide-y divide-line" data-testid="link-candidates">
              {rows.map((tx) => (
                <Row key={tx.id} tx={tx} {...row} />
              ))}
            </ul>
          )}
          {query.hasNextPage ? (
            <Button
              className="self-center"
              disabled={query.isFetchingNextPage}
              onClick={() => void query.fetchNextPage()}
            >
              {t('albums.more')}
            </Button>
          ) : null}
        </section>
      </div>
    </Sheet>
  )
}

interface RowProps {
  mediaId: string
  busy: boolean
  onToggle: (tx: Transaction) => Promise<void>
}

/** 날짜가 떨어진 거래도 연결할 수 있으므로 연결한 거래는 한 건씩 읽는다 */
function LinkedRow({ id, ...rest }: RowProps & { id: string }) {
  const { data, isLoading } = useTransaction(id)
  if (data) return <Row tx={data} {...rest} />
  return isLoading ? (
    <li>
      <Skeleton className="h-[76px]" />
    </li>
  ) : null
}

function Row({ tx, mediaId, busy, onToggle }: RowProps & { tx: Transaction }) {
  const { t, i18n } = useTranslation()
  const money = useMoneyText()
  const name =
    (i18n.language.startsWith('ja') ? null : tx.merchant_name_ko) ||
    tx.merchant_name ||
    t('parts.noMerchant')
  return (
    <li>
      <label
        className="flex min-h-[76px] cursor-pointer items-center gap-3 py-3"
        data-testid="link-row"
        data-transaction-id={tx.id}
      >
        <input
          type="checkbox"
          checked={tx.media_ids.includes(mediaId)}
          disabled={busy}
          onChange={() => void onToggle(tx)}
          className="h-5 w-5 shrink-0 accent-brand"
        />
        <span className="flex min-w-0 flex-1 flex-col">
          <span className="truncate text-body font-semibold">{name}</span>
          <span className="truncate text-sub text-muted">
            {`${formatLongDate(tx.booked_on, i18n.language)} ${formatTime(tx.occurred_at, tx.occurred_tz)}`}
          </span>
        </span>
        <span className="shrink-0 text-body tabular-nums">{money(tx.total)}</span>
      </label>
    </li>
  )
}
