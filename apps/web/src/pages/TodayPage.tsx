import { useMemo } from 'react'
import { useNavigate } from 'react-router'
import { useTranslation } from 'react-i18next'
import { useTrips } from '@/api/trips'
import { HeaderPortal } from '@/components/HeaderSlots'
import { PresenceDots } from '@/components/PresenceDots'
import { Button, EmptyState, ErrorNotice, Skeleton } from '@/components/ui'
import { splitTrips } from '@/features/today/model'
import { NextCard } from '@/features/today/NextCard'
import { UpcomingTrips } from '@/features/today/UpcomingTrips'
import { useNow } from '@/features/today/useNow'
import { formatLongDate, todayIn } from '@/lib/format'

/** 오늘(문서 07 2단계): 다음 일정, 다가오는 여행, 출발까지 남은 날만 둔다 */
export function TodayPage() {
  const { t, i18n } = useTranslation()
  const nav = useNavigate()
  const now = useNow()
  const trips = useTrips()
  const { current, upcoming } = useMemo(() => splitTrips(trips.data ?? [], now), [trips.data, now])
  const near = [...current, ...upcoming.map((u) => u.trip)].slice(0, 2)

  return (
    <div
      className="mx-auto flex max-w-page flex-col gap-6 px-4 py-6 lg:px-8"
      data-testid="today-page"
    >
      <HeaderPortal slot="right">
        <PresenceDots />
      </HeaderPortal>
      <div>
        <p className="text-sub text-muted">
          {formatLongDate(todayIn(undefined, now), i18n.language)}
        </p>
        <h1 className="text-title-lg">{t('today.title')}</h1>
      </div>
      {trips.isLoading ? (
        <div className="grid gap-6 lg:grid-cols-2" aria-busy>
          <Skeleton className="h-40" />
          <Skeleton className="h-40" />
        </div>
      ) : trips.isError && !trips.data ? (
        <ErrorNotice
          text={t('common.error')}
          onRetry={() => void trips.refetch()}
          retryLabel={t('common.retry')}
        />
      ) : near.length === 0 ? (
        <EmptyState
          title={t('today.empty')}
          body={t('today.emptyBody')}
          action={
            <Button variant="primary" onClick={() => nav('/trips')} data-testid="today-go-trips">
              {t('today.goTrips')}
            </Button>
          }
        />
      ) : (
        <div className="grid items-start gap-6 lg:grid-cols-2">
          <NextCard trips={near} now={now} />
          <UpcomingTrips trips={upcoming} />
        </div>
      )}
    </div>
  )
}
