import { useMemo, useState } from 'react'
import { Link, useSearchParams } from 'react-router'
import { useTranslation } from 'react-i18next'
import { add as addIcon } from 'ionicons/icons'
import { useTripCovers, useTrips } from '@/api/hooks'
import type { MediaItem, Trip } from '@/api/types'
import { Button, EmptyState, ErrorNotice, Skeleton } from '@/components/ui'
import { Icon } from '@/components/Icon'
import { HeaderPortal } from '@/components/HeaderSlots'
import { PresenceDots } from '@/components/PresenceDots'
import { formatPeriod } from '@/lib/format'
import { coverFor, TripCard } from '@/features/home/TripCard'
import { TripSheet } from '@/features/home/TripSheet'

type Tab = 'current' | 'archive'

function TabSwitch({
  tab,
  onChange,
  className = '',
}: {
  tab: Tab
  onChange: (t: Tab) => void
  className?: string
}) {
  const { t } = useTranslation()
  const item = (key: Tab, label: string) => (
    <button
      type="button"
      role="tab"
      aria-selected={tab === key}
      data-testid={`tab-${key}`}
      onClick={() => onChange(key)}
      className={`text-body lg:text-base16 ${tab === key ? 'font-bold text-gray-100' : 'text-gray-80 hover:text-gray-100'}`}
    >
      {label}
    </button>
  )
  return (
    <div
      role="tablist"
      aria-label={t('home.tabs')}
      className={`flex items-center gap-3 ${className}`}
    >
      {item('current', t('home.tabCurrent'))}
      <span aria-hidden className="text-caption">
        /
      </span>
      {item('archive', t('home.tabArchive'))}
    </div>
  )
}

/** 전시 도록 형태의 아카이브: 연도별 구분선, 원본 비율 표지, 하단 캡션(Pace Gallery Archive) */
function Archive({ trips, photos }: { trips: Trip[]; photos: MediaItem[] }) {
  const { t } = useTranslation()
  const byYear = useMemo(() => {
    const m = new Map<string, Trip[]>()
    for (const tr of trips) {
      const y = tr.start_date.slice(0, 4)
      m.set(y, [...(m.get(y) ?? []), tr])
    }
    return [...m.entries()].sort((a, b) => b[0].localeCompare(a[0]))
  }, [trips])
  if (trips.length === 0)
    return <EmptyState title={t('home.emptyArchive')} body={t('home.emptyArchiveBody')} />
  return (
    <div className="flex flex-col gap-9" data-testid="archive">
      {byYear.map(([year, list]) => (
        <section key={year}>
          <h2 className="mb-6 border-t border-line pt-4 text-body lg:text-base16">{year}</h2>
          <div className="grid grid-cols-2 items-start gap-x-4 gap-y-9 lg:grid-cols-4 lg:gap-x-12">
            {list.map((tr) => {
              const c = coverFor(tr, photos)
              return (
                <Link
                  key={tr.id}
                  to={`/trips/${tr.id}/gallery`}
                  className="flex flex-col gap-2"
                  data-testid="archive-item"
                >
                  {c?.thumb_lg_url || c?.thumb_sm_url ? (
                    <img
                      src={c.thumb_lg_url ?? c.thumb_sm_url}
                      alt=""
                      loading="lazy"
                      style={
                        c.width_px && c.height_px
                          ? { aspectRatio: `${c.width_px} / ${c.height_px}` }
                          : undefined
                      }
                      className="w-full object-cover"
                    />
                  ) : (
                    <div className="aspect-[4/5] w-full bg-gray-05" aria-hidden />
                  )}
                  <p className="text-sub text-gray-80">{t('home.archiveLabel')}</p>
                  <h3 className="text-head font-bold lg:text-h2">{tr.title}</h3>
                  <p className="font-mono text-sub text-gray-80">
                    {formatPeriod(tr.start_date, tr.end_date)}
                  </p>
                  <p className="text-sub text-gray-80">
                    {tr.regions.join(' · ') || tr.countries.join(' · ')}
                  </p>
                </Link>
              )
            })}
          </div>
        </section>
      ))}
    </div>
  )
}

export function HomePage() {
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
      <HeaderPortal slot="center">
        <TabSwitch tab={tab} onChange={setTab} />
      </HeaderPortal>
      <HeaderPortal slot="right">
        <PresenceDots />
        <Button
          variant="primary"
          size="md"
          onClick={() => setCreating(true)}
          data-testid="new-trip"
          aria-label={t('home.newTrip')}
        >
          <Icon src={addIcon} className="text-[22px]" />
          <span className="hidden lg:inline">{t('home.newTrip')}</span>
        </Button>
      </HeaderPortal>

      <div className="border-b border-line py-3 lg:hidden">
        <TabSwitch tab={tab} onChange={setTab} />
      </div>

      <h1 className="sr-only">{tab === 'current' ? t('home.tabCurrent') : t('home.tabArchive')}</h1>

      <div className="py-6 lg:py-9">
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
          <Archive trips={archived} photos={covers.data ?? []} />
        )}
      </div>

      <TripSheet open={creating} onClose={() => setCreating(false)} />
    </div>
  )
}
