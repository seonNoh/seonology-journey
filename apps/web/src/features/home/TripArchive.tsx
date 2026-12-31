import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'
import type { MediaItem, Trip } from '@/api/types'
import { Card } from '@/components/Card'
import { Icon } from '@/components/Icon'
import { ListRow } from '@/components/ListRow'
import { EmptyState } from '@/components/ui'
import { formatPeriod } from '@/lib/format'
import { coverFor } from './TripCard'

/** 지난 여행: 연도별로 묶은 행. 누르면 그 여행의 사진으로 간다 */
export function TripArchive({ trips, photos }: { trips: Trip[]; photos: MediaItem[] }) {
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
    <div className="flex flex-col gap-6" data-testid="archive">
      {byYear.map(([year, list]) => (
        <section key={year}>
          <h2 className="mb-3 text-title tabular-nums">{year}</h2>
          <Card padded={false} className="divide-y divide-line">
            {list.map((tr) => {
              const cover = coverFor(tr, photos)
              const src = cover?.thumb_sm_url ?? cover?.thumb_lg_url
              return (
                <ListRow
                  key={tr.id}
                  to={`/trips/${tr.id}/gallery`}
                  testId="archive-item"
                  title={tr.title}
                  subtitle={[
                    formatPeriod(tr.start_date, tr.end_date),
                    tr.regions.join(' · ') ||
                      tr.countries.map((c) => t(`country.${c}`, { defaultValue: c })).join(' · '),
                  ]
                    .filter(Boolean)
                    .join(' · ')}
                  icon="luggage"
                  leading={
                    src ? (
                      <img
                        src={src}
                        alt=""
                        loading="lazy"
                        className="h-10 w-10 shrink-0 rounded-input object-cover"
                      />
                    ) : undefined
                  }
                  trailing={<Icon name="chevron-right" size={20} className="text-icon-soft" />}
                />
              )
            })}
          </Card>
        </section>
      ))}
    </div>
  )
}
