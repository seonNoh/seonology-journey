import { useEffect, useRef, useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { useNavigate, useSearchParams } from 'react-router'
import { useTranslation } from 'react-i18next'
import { useReceipt, useReceiptScanMutations, useReview } from '@/api/receipts'
import { ApiError } from '@/api/client'
import { qk, qkAll } from '@/api/keys'
import type { Place, ReviewItem, ReviewKind } from '@/api/types'
import { Chip } from '@/components/Chip'
import { Icon } from '@/components/Icon'
import { ListRow } from '@/components/ListRow'
import { useToast } from '@/components/Toast'
import { useMoneyText } from '@/components/TransactionRow'
import { TwoPane } from '@/components/TwoPane'
import { Button, ErrorNotice, Skeleton } from '@/components/ui'
import { OriginalViewer } from '@/features/receipts/OriginalViewer'
import { ReceiptDropZone } from '@/features/receipts/ReceiptDrop'
import { watchScan } from '@/features/receipts/uploads'
import { errorText, useErrorReporter } from '@/hooks/useErrorReporter'
import { useSuggestedVisit, visitCandidates, visitTarget } from './PlaceCards'
import {
  canEdit,
  canExclude,
  editPath,
  isJobFailure,
  isMoney,
  kindIcon,
  ReviewCard,
  useItemTitle,
  VisitPhoto,
  whenOf,
} from './ReviewCard'
import { SHORTCUTS, useShortcuts, type Command } from './shortcuts'
import { itemKey, useQueue } from './useQueue'
import { NO_CHOICE, useReviewActions, type CardChoice } from './useReviewActions'

const FILTERS = ['receipt', 'receipt_failed', 'transaction', 'visit', 'card_place'] as const
/** 이 단계에서 다루는 종류. 결제 알림은 뒤 단계에서 넣는다 */
const KNOWN: readonly ReviewKind[] = [...FILTERS, 'booking']
/** 남은 카드가 이보다 적으면 다음 쪽을 받는다 */
const PREFETCH = 5

function Original({ item }: { item: ReviewItem | undefined }) {
  const receipt = useReceipt(item?.kind === 'receipt' ? item.id : undefined)
  const pages =
    item?.kind === 'receipt' && receipt.data
      ? receipt.data.images
      : item?.image_url
        ? [{ page: 1, url: item.image_url }]
        : []
  if (item?.kind === 'card_place' || (item?.kind === 'visit' && !item.image_url)) return null
  if (item?.kind === 'visit')
    return (
      <div className="sticky top-[calc(var(--bar-h)+var(--safe-top))] p-4">
        <VisitPhoto
          url={item.image_url!}
          className="max-h-[calc(100dvh-var(--bar-h)-var(--safe-top)-32px)]"
        />
      </div>
    )
  return (
    <OriginalViewer
      // 다른 영수증의 배율과 스크롤을 이어받지 않는다
      key={item?.id}
      pages={pages}
      onExpired={receipt.refetch}
      className="sticky top-[calc(var(--bar-h)+var(--safe-top))] h-[calc(100dvh-var(--bar-h)-var(--safe-top))]"
    />
  )
}

function Shortcuts() {
  const { t } = useTranslation()
  return (
    <section
      aria-label={t('review.keys.title')}
      data-testid="review-shortcuts"
      className="hidden border-t border-line pt-4 sm:block"
    >
      <h2 className="mb-2 text-sub font-semibold">{t('review.keys.title')}</h2>
      <dl className="grid grid-cols-2 gap-x-4 gap-y-2">
        {SHORTCUTS.map(({ keys, name }) => (
          <div key={name} className="flex flex-wrap items-center gap-2">
            <dt className="flex gap-1">
              {keys.map((k) => (
                <kbd
                  key={k}
                  className="inline-flex min-h-6 min-w-6 items-center justify-center rounded-cell border border-line-strong px-1.5 text-caption"
                >
                  {k}
                </kbd>
              ))}
            </dt>
            <dd className="text-sub text-muted">{t(`review.keys.${name}`)}</dd>
          </div>
        ))}
      </dl>
    </section>
  )
}

/** 확인함: 한 건씩 확정하거나 미룬다. 자판만으로도 끝까지 처리할 수 있다 */
export function ReviewInbox({ onPick }: { onPick: () => void }) {
  const { t } = useTranslation()
  const nav = useNavigate()
  const money = useMoneyText()
  const titleOf = useItemTitle()
  const { notify } = useToast()
  const report = useErrorReporter()
  const [sp, setSp] = useSearchParams()
  const kind = FILTERS.find((k) => k === sp.get('kind'))
  const review = useReview({ kind })
  const { retry } = useReceiptScanMutations()
  const actions = useReviewActions()
  const qc = useQueryClient()
  const queue = useQueue((e, item) => {
    if (item.kind === 'card_place') return void report(e, 'card', [qkAll.cards, qkAll.review])
    if (item.kind !== 'visit')
      return void report(e, item.kind === 'transaction' ? 'transaction' : 'receipt')
    notify(e instanceof ApiError ? errorText(t, e) : t('common.error'), 'error')
    for (const queryKey of [qk.visits, qkAll.review]) void qc.invalidateQueries({ queryKey })
  })
  const [selected, setSelected] = useState<string | null>(null)
  const [choices, setChoices] = useState<Readonly<Record<string, CardChoice>>>({})
  const card = useRef<HTMLElement>(null)
  /** 카드를 치우면 초점이 있던 버튼이 사라지므로 다음 카드로 옮긴다 */
  const moveFocus = useRef(false)

  const all = (review.data?.pages ?? [])
    .flatMap((p) => p.items)
    .filter((i) => KNOWN.includes(i.kind) && !queue.isGone(i))
  const items = all.filter((i) => !queue.isLater(i))
  const laterCount = all.length - items.length
  const at = Math.max(
    0,
    items.findIndex((i) => itemKey(i) === selected),
  )
  const current: ReviewItem | undefined = items[at]
  const currentKey = current ? itemKey(current) : null
  const choice = (currentKey && choices[currentKey]) || NO_CHOICE
  const suggested = useSuggestedVisit(current)

  const { hasNextPage, isFetchingNextPage, fetchNextPage } = review
  useEffect(() => {
    if (items.length < PREFETCH && hasNextPage && !isFetchingNextPage) void fetchNextPage()
  }, [items.length, hasNextPage, isFetchingNextPage, fetchNextPage])

  useEffect(() => {
    if (!moveFocus.current) return
    moveFocus.current = false
    card.current?.focus({ preventScroll: true })
    card.current?.scrollIntoView?.({ block: 'nearest' })
  }, [currentKey])

  const counts = review.data?.pages[0].counts ?? {}
  // 아직 보내지 않았거나 목록을 다시 받기 전인 카드는 남은 건수에서 뺀다
  const goneOf = (k: ReviewKind) =>
    (review.data?.pages ?? [])
      .flatMap((p) => p.items)
      .filter((i) => i.kind === k && queue.isGone(i)).length
  const left = (k: ReviewKind) => Math.max(0, (counts[k] ?? 0) - goneOf(k))
  const total = KNOWN.reduce((sum, k) => sum + left(k), 0)

  const select = (index: number) => {
    const next = items[Math.min(items.length - 1, Math.max(0, index))]
    if (!next) return
    moveFocus.current = true
    setSelected(itemKey(next))
  }
  /** 지금 카드를 치운 뒤에는 다음 카드, 마지막이면 앞 카드를 고른다 */
  const advance = (joined?: ReviewItem) => {
    const rest = items.filter((i) => i !== joined)
    const from = rest.indexOf(current!)
    const next = rest[from + 1] ?? rest[from - 1]
    moveFocus.current = true
    setSelected(next ? itemKey(next) : null)
  }
  const undo = (item?: ReviewItem) => {
    const back = queue.undo(item)
    if (!back) return
    moveFocus.current = true
    setSelected(itemKey(back))
    notify(t('review.undone', { name: titleOf(back) }))
  }
  const filter = (next?: ReviewKind) =>
    setSp(
      (cur) => {
        if (next) cur.set('kind', next)
        else cur.delete('kind')
        return cur
      },
      { replace: true },
    )
  const undoToast = (key: string, item: ReviewItem) =>
    notify(t(key, { name: titleOf(item) }), 'ok', {
      action: { label: t('common.undo'), onAction: () => undo(item) },
    })

  const run = (command: Command) => {
    if (command === 'undo') return undo()
    if (!current) return
    const item = current
    switch (command) {
      case 'next':
        return select(at + 1)
      case 'previous':
        return select(at - 1)
      case 'later':
        queue.postpone(item)
        undoToast('review.did.later', item)
        return advance()
      case 'exclude':
        if (!canExclude(item)) return
        queue.act(item, () => actions.exclude(item))
        undoToast('review.did.exclude', item)
        return advance()
      case 'edit':
        if (canEdit(item)) void nav(editPath(item), { state: { from: 'review' } })
        return
      case 'retry':
        if (item.kind !== 'receipt_failed' || isJobFailure(item)) return
        retry.mutate(item.id, {
          onSuccess: () => watchScan(item.id),
          onError: (e) => report(e, 'receipt'),
        })
        return
      case 'pick1':
      case 'pick2':
      case 'pick3': {
        const nth = Number(command.slice(4)) - 1
        if (item.kind === 'visit') {
          const place_id = visitCandidates(suggested.visit)[nth]?.catalog_id
          if (!place_id) return
          return setChoices((cur) => ({ ...cur, [itemKey(item)]: { ...choice, place_id } }))
        }
        const id = item.category_ids[nth]
        if (!id || !isMoney(item)) return
        return setChoices((cur) => ({
          ...cur,
          [itemKey(item)]: { ...choice, category_id: choice.category_id === id ? null : id },
        }))
      }
      case 'confirm':
      case 'total': {
        if (item.kind === 'visit') {
          const { visit } = suggested
          // 후보를 보기 전에는 어느 장소로 확정하는지 알 수 없다
          if (command === 'total' || !visit) return
          const target = visitTarget(visit, choice)
          queue.act(item, () =>
            actions.confirmVisit(item, target === (visit.place_id ?? null) ? undefined : target),
          )
          undoToast('review.did.confirm', item)
          return advance()
        }
        if (item.kind !== 'receipt' && (item.kind !== 'transaction' || command === 'total')) return
        if (item.kind === 'receipt' && !item.amount) {
          notify(t('review.needAmount'), 'error')
          return void nav(editPath(item), { state: { from: 'review' } })
        }
        // 붙인 거래는 버전이 바뀌므로 그 거래의 카드를 따로 확정하면 충돌한다
        const target = item.kind === 'receipt' ? actions.targetOf(item, choice) : null
        const cardOf = (id?: string | null) =>
          all.find((i) => i.kind === 'transaction' && i.id === id)
        const joined = cardOf(target)
        queue.act(item, () => actions.confirm(item, choice, command === 'confirm'), {
          joined,
          confirms: item.kind === 'transaction',
        })
        if (target === undefined)
          // 영수증을 받기 전에 확정했다. 받지 못하면 저장할 때 알린다
          actions.load(item).then(
            () => {
              const late = cardOf(actions.targetOf(item, choice))
              const inCard = card.current?.contains(document.activeElement) ?? false
              if (late && queue.join(item, late)) moveFocus.current = inCard
            },
            () => {},
          )
        undoToast(command === 'total' ? 'review.did.total' : 'review.did.confirm', item)
        return advance(joined)
      }
    }
  }
  useShortcuts(run)
  const locate = (place: Place) => {
    if (!current || current.kind !== 'card_place') return
    if (!place.geom) return notify(t('review.cardPlace.noPoint'), 'error')
    const item = current
    queue.act(item, () => actions.locateCard(item, place))
    undoToast('review.did.locate', item)
    advance()
  }

  if (review.error && !review.data)
    return (
      <ErrorNotice
        text={t('common.error')}
        onRetry={() => review.refetch()}
        retryLabel={t('common.retry')}
      />
    )

  const header = (
    <div className="flex flex-col gap-3">
      <div className="flex flex-wrap items-end justify-between gap-3">
        <div>
          <h1 className="text-title-lg max-lg:sr-only">{t('review.title')}</h1>
          <p className="text-body text-muted" role="status" data-testid="review-count">
            {review.data
              ? [
                  t('review.left', { count: total }),
                  laterCount > 0 ? t('review.laterCount', { count: laterCount }) : null,
                ]
                  .filter(Boolean)
                  .join(' · ')
              : t('common.loading')}
          </p>
        </div>
        <div className="flex flex-wrap gap-2">
          <Button onClick={() => undo()} disabled={!queue.canUndo} data-testid="review-undo">
            <Icon name="undo-2" size={20} />
            {t('common.undo')}
          </Button>
          <Button onClick={onPick} data-testid="review-add">
            <Icon name="cloud-upload" size={20} />
            {t('review.add')}
          </Button>
        </div>
      </div>
      <div className="scroll-x flex gap-2" role="group" aria-label={t('review.filter')}>
        <Chip selected={!kind} onClick={() => filter()} data-testid="review-filter-all">
          {t('review.all', { count: total })}
        </Chip>
        {FILTERS.map((k) => (
          <Chip
            key={k}
            selected={kind === k}
            onClick={() => filter(k)}
            data-testid={`review-filter-${k}`}
          >
            {`${t(`review.kind.${k}`)} ${left(k)}`}
          </Chip>
        ))}
      </div>
    </div>
  )

  if (!review.data)
    return (
      <div className="flex flex-col gap-6" aria-busy>
        {header}
        <Skeleton className="h-64" />
      </div>
    )

  if (!current)
    return (
      <div className="flex flex-col gap-6" data-testid="review-empty">
        {header}
        {laterCount > 0 ? (
          <div className="flex flex-col items-start gap-3 rounded-card border border-line p-4">
            <p className="text-title">{t('review.onlyLater', { count: laterCount })}</p>
            <Button variant="primary" onClick={queue.showLater} data-testid="review-show-later">
              {t('review.showLater')}
            </Button>
          </div>
        ) : null}
        {hasNextPage ? (
          <Skeleton className="h-40" />
        ) : (
          <ReceiptDropZone
            onPick={onPick}
            title={t(total === 0 && !kind ? 'review.first' : 'review.emptyKind')}
          />
        )}
      </div>
    )

  return (
    <TwoPane
      left={
        <div className="flex flex-col gap-6 pb-6 sm:pr-6">
          {header}
          <ReviewCard
            key={currentKey}
            ref={card}
            item={current}
            choice={choice}
            onChoice={(c) => setChoices((cur) => ({ ...cur, [itemKey(current)]: c }))}
            onCommand={run}
            suggested={suggested}
            onLocate={locate}
          />
          {items.length > 1 ? (
            <section aria-label={t('review.waiting')}>
              <ul className="flex flex-col divide-y divide-line" data-testid="review-list">
                {items.map((i, index) => (
                  <li key={itemKey(i)}>
                    <ListRow
                      title={titleOf(i)}
                      subtitle={[t(`review.kind.${i.kind}`), whenOf(i)].filter(Boolean).join(' · ')}
                      icon={kindIcon(i)}
                      trailing={i.amount ? money(i.amount) : undefined}
                      selected={index === at}
                      onClick={() => select(index)}
                      testId="review-row"
                    />
                  </li>
                ))}
              </ul>
            </section>
          ) : null}
          <Shortcuts />
        </div>
      }
      right={<Original item={current} />}
    />
  )
}
