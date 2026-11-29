import { Link } from 'react-router'
import { useTranslation } from 'react-i18next'
import { useCardCount } from '@/api/hooks'
import type { MediaItem, Trip } from '@/api/types'
import { Badge } from '@/components/ui'
import { formatPeriod } from '@/lib/format'

export function coverFor(trip: Trip, photos: MediaItem[]): MediaItem | undefined {
  return (
    photos.find((m) => m.id === trip.cover_media_id) ?? photos.find((m) => m.trip_id === trip.id)
  )
}

const tone = { planning: 'primary', ongoing: 'ok', completed: 'neutral' } as const

/** 12px 라운드 여정 카드: 상단 대표 사진, 기간·국가·카드 수(Hopper 3열 카드) */
export function TripCard({ trip, cover }: { trip: Trip; cover?: MediaItem }) {
  const { t } = useTranslation()
  const count = useCardCount(trip.id)
  return (
    <Link
      to={`/trips/${trip.id}`}
      data-testid="trip-card"
      className="group flex flex-col overflow-hidden rounded-card border border-line-soft bg-white hover:bg-gray-05"
    >
      {cover?.thumb_lg_url || cover?.thumb_sm_url ? (
        <img
          src={cover.thumb_lg_url ?? cover.thumb_sm_url}
          alt=""
          loading="lazy"
          className="aspect-[16/10] w-full object-cover"
        />
      ) : (
        <div
          className="flex aspect-[16/10] w-full items-end bg-gray-05 p-4 group-hover:bg-gray-10"
          aria-hidden
        >
          <span className="text-sub text-gray-80">
            {trip.countries.map((c) => t(`country.${c}`, { defaultValue: c })).join(' · ')}
          </span>
        </div>
      )}
      <div className="flex flex-col gap-1 p-4">
        <div className="flex items-center gap-2">
          <Badge tone={tone[trip.status]}>{t(`trip.status.${trip.status}`)}</Badge>
          <span className="font-mono text-sub text-gray-80">
            {formatPeriod(trip.start_date, trip.end_date)}
          </span>
        </div>
        <h3 className="text-head font-medium lg:text-h2">{trip.title}</h3>
        <p className="text-sub text-gray-80">
          {[
            ...trip.countries.map((c) => t(`country.${c}`, { defaultValue: c })),
            ...trip.regions,
          ].join(' · ')}
          {count.data
            ? ` · ${t('trip.cardCount', { count: count.data.count })}${count.data.more ? '+' : ''}`
            : ''}
        </p>
      </div>
    </Link>
  )
}
