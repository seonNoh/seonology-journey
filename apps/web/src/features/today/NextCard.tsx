import { Link } from 'react-router'
import { useTranslation } from 'react-i18next'
import { useCards } from '@/api/cards'
import type { CardCategory, Trip } from '@/api/types'
import { Card } from '@/components/Card'
import { Icon, type IconName } from '@/components/Icon'
import { ErrorNotice, Skeleton } from '@/components/ui'
import { useDeletedIds } from '@/features/trips/deletedIds'
import { formatLongDate, formatTime, todayIn } from '@/lib/format'
import { cardDate, nextCard } from './model'

const ICON: Record<CardCategory, IconName> = {
  schedule: 'calendar',
  transit: 'train-front',
  lodging: 'bed',
  dining: 'utensils',
  visit_candidate: 'bookmark',
  etc: 'ellipsis-vertical',
}

/** 가장 먼저 다가오는 일정 하나. `trips`는 여행 중인 여행과 다음 여행 가운데 앞의 둘까지 */
export function NextCard({ trips, now }: { trips: Trip[]; now: Date }) {
  const { t, i18n } = useTranslation()
  const [first, second] = trips
  const a = useCards(first?.id)
  const b = useCards(second?.id)
  const deleted = useDeletedIds()
  const queries = [a, b]
  const card = nextCard(
    [...(a.data ?? []), ...(b.data ?? [])].filter((c) => !deleted.has(c.id)),
    now,
  )
  const trip = trips.find((x) => x.id === card?.trip_id) ?? first

  const body = () => {
    // 한쪽을 아직 받지 못했으면 더 이른 일정이 있을 수 있다
    if (queries.some((q) => q.isLoading)) return <Skeleton className="h-28" />
    if (queries.some((q) => q.isError && !q.data))
      return (
        <ErrorNotice
          text={t('common.error')}
          onRetry={() => queries.forEach((q) => q.isError && void q.refetch())}
          retryLabel={t('common.retry')}
        />
      )
    if (!card)
      return (
        <Card className="flex flex-col items-start gap-1" data-testid="next-empty">
          <p className="text-body text-muted">{t('today.nextEmpty')}</p>
          <Link
            to={`/trips/${trip.id}`}
            className="flex min-h-12 items-center text-body font-semibold text-brand-text"
          >
            {t('today.openTrip')}
          </Link>
        </Card>
      )
    const date = cardDate(card)
    const day =
      date === todayIn(card.timezone, now)
        ? t('today.title')
        : formatLongDate(date, i18n.language, todayIn(card.timezone, now))
    const query = new URLSearchParams({
      ...(card.day_id ? { day: card.day_id } : {}),
      card: card.id,
    })
    return (
      <Link
        to={`/trips/${card.trip_id}?${query}`}
        data-testid="next-card"
        className="block rounded-card"
      >
        <Card className="motion-press flex items-start gap-3 hover:bg-bg-weak">
          <span className="flex h-10 w-10 shrink-0 items-center justify-center rounded-input bg-bg-weak text-text-sub">
            <Icon
              name={ICON[card.category]}
              size={20}
              label={t(`category.full.${card.category}`)}
            />
          </span>
          <span className="flex min-w-0 flex-1 flex-col gap-1">
            <span className="text-sub text-muted">{day}</span>
            {card.all_day ? null : (
              <span className="text-title-lg tabular-nums">
                {formatTime(card.start_at, card.timezone)}
              </span>
            )}
            <span className="break-words text-title">{card.title}</span>
            {card.place_name ? (
              <span className="break-words text-body text-muted">{card.place_name}</span>
            ) : null}
            <span className="truncate text-sub text-muted">{trip.title}</span>
          </span>
        </Card>
      </Link>
    )
  }

  return (
    <section aria-labelledby="today-next" className="flex min-w-0 flex-col gap-3">
      <h2 id="today-next" className="flex min-h-12 items-center text-title">
        {t('today.next')}
      </h2>
      {body()}
    </section>
  )
}
