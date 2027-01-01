import { forwardRef, useRef, useState, type PointerEvent, type ReactNode } from 'react'
import { Link } from 'react-router'
import { useTranslation } from 'react-i18next'
import { useReceipt } from '@/api/receipts'
import type { Place, ReviewItem } from '@/api/types'
import { Chip } from '@/components/Chip'
import { Icon, type IconName } from '@/components/Icon'
import { useMoneyText } from '@/components/TransactionRow'
import { Badge, Button, Select } from '@/components/ui'
import { useCategoryNames } from '@/features/receipts/CategorySelect'
import { checkDraft } from '@/features/receipts/check'
import { draftOf } from '@/features/receipts/draft'
import { OriginalCrop } from '@/features/receipts/OriginalViewer'
import { CheckBadge } from '@/features/receipts/ReceiptEditor'
import { actionLink, useFailureText } from '@/features/receipts/ScanStatus'
import { formatDateTime, formatLongDate } from '@/lib/format'
import { CardPlaceBody, VisitBody, type SuggestedVisit } from './PlaceCards'
import type { Command } from './shortcuts'
import type { CardChoice } from './useReviewActions'

/** 카드를 이만큼 밀면 확정하거나 미룬다 */
const SWIPE_PX = 96

/** 분류와 금액이 있는 종류 */
export const isMoney = (item: ReviewItem): boolean =>
  item.kind === 'receipt' || item.kind === 'transaction'

/** 확인 화면이나 입력 화면을 열 수 있는 종류 */
export const canEdit = (item: ReviewItem): boolean =>
  isMoney(item) || (item.kind === 'receipt_failed' && !isJobFailure(item))

/** 일정 카드는 지우지 않고는 뺄 수 없어 위치를 정하거나 미루기만 한다 */
export const canExclude = (item: ReviewItem): boolean =>
  item.kind !== 'card_place' && !isJobFailure(item)

/**
 * 영수증과 관계없는 서버 작업의 실패. 서버는 같은 종류로 보내고 `title`에 작업 이름을 적는다.
 * 스캔이 아니어서 다시 읽기, 직접 입력, 제외를 할 수 없고 미루기만 한다.
 */
export const isJobFailure = (item: ReviewItem): boolean =>
  item.kind === 'receipt_failed' && item.title !== ''

export const editPath = (item: ReviewItem): string =>
  item.kind === 'transaction'
    ? `/ledger/${item.id}`
    : item.kind === 'receipt'
      ? `/receipts/${item.id}`
      : '/ledger/new'

export const kindIcon = (item: ReviewItem): IconName =>
  item.kind === 'transaction'
    ? 'credit-card'
    : item.kind === 'receipt_failed'
      ? 'triangle-alert'
      : item.kind === 'booking'
        ? 'ticket'
        : item.kind === 'visit'
          ? 'map-pin'
          : item.kind === 'card_place'
            ? 'map'
            : 'receipt'

/** 이 브라우저의 시간대로 읽는 시각 */
export const whenOf = (item: ReviewItem): string | null =>
  item.occurred_at
    ? formatDateTime(item.occurred_at, Intl.DateTimeFormat().resolvedOptions().timeZone)
    : null

/** 카드와 목록에 쓰는 이름 */
export function useItemTitle() {
  const { t, i18n } = useTranslation()
  const ja = i18n.language.startsWith('ja')
  return (item: ReviewItem) =>
    isJobFailure(item)
      ? t('review.jobFailed')
      : item.kind === 'receipt_failed'
        ? t('receipt.scan.failed')
        : item.kind === 'visit'
          ? item.title || t('review.visit.untitled')
          : item.kind === 'card_place'
            ? item.title
            : (ja ? null : item.subtitle) || item.title || t('parts.noMerchant')
}

/** 방문에 붙은 사진 */
export function VisitPhoto({ url, className = '' }: { url: string; className?: string }) {
  const { t } = useTranslation()
  return (
    <img
      src={url}
      alt={t('review.visit.photo')}
      draggable={false}
      className={`w-full rounded-input bg-bg-weak object-contain ${className}`}
      data-testid="review-visit-photo"
    />
  )
}

function useSwipe(onRight: (() => void) | null, onLeft: () => void) {
  const start = useRef<{ x: number; y: number } | null>(null)
  const [dx, setDx] = useState(0)
  const end = () => {
    start.current = null
    setDx(0)
  }
  return {
    dx,
    handlers: {
      onPointerDown: (e: PointerEvent) => {
        // 마우스로는 글자를 고를 수 있게 두고, 버튼을 누르는 손가락은 밀기로 보지 않는다
        if (e.pointerType === 'mouse') return
        if (e.target instanceof Element && e.target.closest('button,a,select,input')) return
        start.current = { x: e.clientX, y: e.clientY }
      },
      onPointerMove: (e: PointerEvent) => {
        const from = start.current
        if (!from) return
        const x = e.clientX - from.x
        if (Math.abs(x) > Math.abs(e.clientY - from.y)) setDx(onRight ? x : Math.min(0, x))
      },
      onPointerUp: () => {
        const moved = dx
        end()
        if (moved >= SWIPE_PX) onRight?.()
        else if (moved <= -SWIPE_PX) onLeft()
      },
      onPointerCancel: end,
    },
  }
}

interface ReviewCardProps {
  item: ReviewItem
  choice: CardChoice
  onChoice: (choice: CardChoice) => void
  onCommand: (command: Command) => void
  /** 방문의 시각과 후보. 다른 종류에서는 쓰지 않는다 */
  suggested: SuggestedVisit
  /** 일정 카드의 위치로 고른 장소 */
  onLocate: (place: Place) => void
}

/** 지금 확인할 한 건. 밀기로 하는 일은 모두 버튼에도 있다 */
export const ReviewCard = forwardRef<HTMLElement, ReviewCardProps>(function ReviewCard(
  { item, choice, onChoice, onCommand, suggested, onLocate },
  ref,
) {
  const { t, i18n } = useTranslation()
  const money = useMoneyText()
  const titleOf = useItemTitle()
  const failure = useFailureText()
  const { spending, nameOf } = useCategoryNames()
  const receipt = useReceipt(item.kind === 'receipt' ? item.id : undefined).data

  const job = isJobFailure(item)
  const spendable = isMoney(item)
  const canConfirm = spendable || (item.kind === 'visit' && !!suggested.visit)
  const swipe = useSwipe(canConfirm ? () => onCommand('confirm') : null, () => onCommand('later'))
  const result = receipt ? checkDraft(receipt, draftOf(receipt)) : null
  const candidates = item.category_ids.slice(0, 3)
  const picked = choice.category_id
  const match = receipt && !receipt.transaction_id ? receipt.suggested.matches[0] : undefined
  const linking = match !== undefined && choice.match_id !== null

  // 방문은 그곳의 시간대로 본문에 적는다
  const when =
    item.occurred_at && item.kind !== 'visit'
      ? receipt?.issued_on
        ? formatLongDate(receipt.issued_on, i18n.language)
        : whenOf(item)
      : null
  const image =
    receipt?.images[0] ?? (item.image_url ? { page: 1, url: item.image_url } : undefined)
  const suspects = result?.status === 'off' || (receipt?.unsure.length ?? 0) > 0

  const action = (command: Command, label: ReactNode, variant?: 'primary' | 'danger') => (
    <Button variant={variant} onClick={() => onCommand(command)} data-testid={`review-${command}`}>
      {label}
    </Button>
  )

  return (
    <article
      ref={ref}
      tabIndex={-1}
      aria-label={titleOf(item)}
      data-testid="review-card"
      data-kind={item.kind}
      {...swipe.handlers}
      style={swipe.dx ? { transform: `translateX(${swipe.dx}px)` } : undefined}
      className="elevation-card flex touch-pan-y flex-col gap-4 rounded-card border border-line bg-bg-raised p-4"
    >
      {item.kind === 'transaction' || item.kind === 'card_place' ? null : item.kind === 'visit' ? (
        item.image_url ? (
          <VisitPhoto url={item.image_url} className="h-40 sm:hidden" />
        ) : null
      ) : (
        <div className="sm:hidden">
          <OriginalCrop page={image} className="h-40" />
        </div>
      )}
      <div className="flex items-start gap-3">
        <span className="flex h-10 w-10 shrink-0 items-center justify-center rounded-input bg-bg-weak">
          <Icon name={kindIcon(item)} size={20} />
        </span>
        <div className="min-w-0 flex-1">
          <h2 className="break-words text-title">{titleOf(item)}</h2>
          <p className="text-sub text-muted">
            {[
              job
                ? [item.title, item.subtitle].filter(Boolean).join(' · ')
                : item.kind === 'receipt_failed'
                  ? failure(item.subtitle)
                  : t(`review.kind.${item.kind}`),
              when,
            ]
              .filter(Boolean)
              .join(' · ')}
          </p>
        </div>
        {item.amount ? (
          <p className="shrink-0 text-title tabular-nums">{money(item.amount)}</p>
        ) : null}
      </div>

      {receipt && result ? (
        <div className="flex flex-wrap items-center gap-2">
          <CheckBadge result={result} currency={receipt.currency ?? 'JPY'} />
          {receipt.review_state === 'total_only' ? (
            <Badge>{t('receipt.state.total_only')}</Badge>
          ) : null}
          {suspects && receipt.unsure.length > 0 ? (
            <Badge tone="warn">{t('review.unsure')}</Badge>
          ) : null}
          {receipt.duplicate_of ? <Badge tone="warn">{t('receipt.duplicate.title')}</Badge> : null}
          <span className="text-sub text-muted">
            {t('receipt.itemsCount', { count: receipt.items.length })}
          </span>
        </div>
      ) : null}

      {match ? (
        <div className="flex flex-col gap-1">
          <p className="text-sub text-muted">{t('receipt.match.title')}</p>
          <div className="flex flex-wrap gap-2">
            <Chip
              selected={linking}
              onClick={() => onChoice({ ...choice, match_id: match.transaction_id })}
              data-testid="review-link"
            >
              {t('review.link', {
                name: match.merchant_name ?? t('parts.noMerchant'),
                date: formatLongDate(match.booked_on, i18n.language),
              })}
            </Chip>
            <Chip selected={!linking} onClick={() => onChoice({ ...choice, match_id: null })}>
              {t('receipt.match.none')}
            </Chip>
          </div>
        </div>
      ) : null}

      {item.kind === 'visit' ? (
        <VisitBody suggested={suggested} choice={choice} onChoice={onChoice} />
      ) : null}
      {item.kind === 'card_place' ? <CardPlaceBody onPick={onLocate} /> : null}

      {spendable ? (
        <div className="flex flex-col gap-2">
          <p className="text-sub text-muted">
            {item.kind === 'receipt' && !picked && candidates.length > 1
              ? t('review.splitByItem')
              : t('receipt.category')}
          </p>
          <div className="flex flex-wrap items-center gap-2" data-testid="review-categories">
            {candidates.map((id) => (
              <Chip
                key={id}
                selected={picked ? picked === id : candidates.length === 1}
                onClick={() => onChoice({ ...choice, category_id: picked === id ? null : id })}
              >
                {nameOf(id) ?? '-'}
              </Chip>
            ))}
            <span className="w-40">
              <Select
                aria-label={t('review.otherCategory')}
                data-testid="review-category-other"
                value={picked && !candidates.includes(picked) ? picked : ''}
                onChange={(e) => onChoice({ ...choice, category_id: e.target.value || null })}
              >
                <option value="">{t('review.otherCategory')}</option>
                {spending
                  .filter((c) => !candidates.includes(c.id))
                  .map((c) => (
                    <option key={c.id} value={c.id}>
                      {nameOf(c.id)}
                    </option>
                  ))}
              </Select>
            </span>
          </div>
        </div>
      ) : null}

      <div className="flex flex-wrap gap-2">
        {canConfirm ? action('confirm', t('review.confirm'), 'primary') : null}
        {item.kind === 'receipt_failed' && !job
          ? action('retry', t('receipt.retry'), 'primary')
          : null}
        {!canEdit(item) ? null : (
          <Link
            to={editPath(item)}
            state={{ from: 'review' }}
            className={actionLink}
            data-testid="review-edit"
          >
            {t(item.kind === 'receipt_failed' ? 'receipt.manual' : 'review.edit')}
          </Link>
        )}
        {item.kind === 'receipt' ? action('total', t('receipt.saveTotal')) : null}
        {action('later', t('review.later'))}
        {canExclude(item)
          ? action(
              'exclude',
              t(item.kind === 'visit' ? 'review.visit.exclude' : 'receipt.exclude'),
              'danger',
            )
          : null}
      </div>
      {job ? <p className="text-sub text-muted">{t('review.jobBody')}</p> : null}
      {item.kind === 'booking' ? (
        <p className="text-sub text-muted">{t('receipt.scan.booking')}</p>
      ) : null}
    </article>
  )
})
