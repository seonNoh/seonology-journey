import { useMemo, useState } from 'react'
import { Link, useSearchParams } from 'react-router'
import { useTranslation } from 'react-i18next'
import { useTripCovers, useTrips } from '@/api/hooks'
import { HeaderPortal } from '@/components/HeaderSlots'
import { Icon } from '@/components/Icon'
import { PresenceDots } from '@/components/PresenceDots'
import { Tabs } from '@/components/Tabs'
import { Button, EmptyState, ErrorNotice, Skeleton } from '@/components/ui'
import { coverFor, TripCard } from '@/features/home/TripCard'
import { TripArchive } from '@/features/home/TripArchive'
import { TripSheet } from '@/features/home/TripSheet'

type Tab = 'current' | 'archive'

/** 여행 목록: 진행·예정 여행의 사진 카드와 연도별 지난 여행 */
export function TripsPage() {
  const { t } = useTranslation()
  const [sp, setSp] = useSearchParams()
  const tab: Tab = sp.get('tab') === 'archive' ? 'archive' : 'current'
  const trips = useTrips()
  const covers = useTripCovers()
  const [creating, setCreating] = useState(false)
  const setTab = (v: Tab) => setSp(v === 'current' ? {} : { tab: v }, { replace: true })

  const { current, archived } = useMemo(() => {
    const all = trips.data ?? []
    const order = { ongoing: 0, planning: 1, completed: 2 } as const
    return {
      current: all
        .filter((x) => x.status !== 'completed')
        .sort(
          (a, b) => order[a.status] - order[b.status] || a.start_date.localeCompare(b.start_date),
        ),
      archived: all
        .filter((x) => x.status === 'completed')
        .sort((a, b) => b.start_date.localeCompare(a.start_date)),
    }
  }, [trips.data])

  return (
    <div className="mx-auto max-w-page px-4 lg:px-8">
      <HeaderPortal slot="title">{t('nav.trips')}</HeaderPortal>
      <HeaderPortal slot="right">
        <PresenceDots />
        <Button
          variant="primary"
          size="md"
          onClick={() => setCreating(true)}
          data-testid="new-trip"
          aria-label={t('home.newTrip')}
        >
          <Icon name="plus" size={24} />
          <span className="hidden lg:inline">{t('home.newTrip')}</span>
        </Button>
      </HeaderPortal>

      <div className="flex items-center justify-end lg:justify-between lg:pb-2 lg:pt-8">
        <h1 className="text-title-lg max-lg:sr-only">{t('nav.trips')}</h1>
        <Link
          to="/calendar"
          data-testid="trips-calendar"
          className="flex min-h-12 items-center gap-2 text-sub font-semibold text-brand-text"
        >
          <Icon name="calendar" size={20} />
          {t('today.calendar')}
        </Link>
      </div>
      <Tabs
        items={[
          { key: 'current', label: t('home.tabCurrent'), testId: 'tab-current' },
          { key: 'archive', label: t('home.tabArchive'), testId: 'tab-archive' },
        ]}
        value={tab}
        onChange={setTab}
        label={t('home.tabs')}
      />

      <div className="py-6">
        {trips.isLoading ? (
          <div className="grid gap-6 sm:grid-cols-2 lg:grid-cols-3" aria-busy>
            <Skeleton className="h-64" />
            <Skeleton className="h-64" />
            <Skeleton className="h-64" />
          </div>
        ) : trips.error ? (
          <ErrorNotice
            text={t('common.error')}
            onRetry={() => trips.refetch()}
            retryLabel={t('common.retry')}
          />
        ) : tab === 'current' ? (
          current.length === 0 ? (
            <EmptyState
              title={t('home.emptyCurrent')}
              body={t('home.emptyCurrentBody')}
              action={
                <Button
                  variant="primary"
                  onClick={() => setCreating(true)}
                  data-testid="empty-new-trip"
                >
                  {t('home.newTrip')}
                </Button>
              }
            />
          ) : (
            <div className="grid gap-6 sm:grid-cols-2 lg:grid-cols-3" data-testid="trip-grid">
              {current.map((tr) => (
                <TripCard key={tr.id} trip={tr} cover={coverFor(tr, covers.data ?? [])} />
              ))}
            </div>
          )
        ) : (
          <TripArchive trips={archived} photos={covers.data ?? []} />
        )}
      </div>

      <TripSheet open={creating} onClose={() => setCreating(false)} />
    </div>
  )
}
