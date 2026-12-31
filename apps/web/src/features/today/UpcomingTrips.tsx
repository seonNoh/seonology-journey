import { Link } from 'react-router'
import { useTranslation } from 'react-i18next'
import { Card } from '@/components/Card'
import { ListRow } from '@/components/ListRow'
import { formatPeriod } from '@/lib/format'
import type { UpcomingTrip } from './model'

/** 가까운 여행부터 출발까지 남은 날과 함께 */
export function UpcomingTrips({ trips }: { trips: UpcomingTrip[] }) {
  const { t } = useTranslation()
  return (
    <section aria-labelledby="today-upcoming" className="flex min-w-0 flex-col gap-3">
      <div className="flex items-center justify-between gap-3">
        <h2 id="today-upcoming" className="text-title">
          {t('today.upcoming')}
        </h2>
        <Link
          to="/calendar"
          data-testid="today-calendar"
          className="flex min-h-12 items-center text-sub font-semibold text-brand-text"
        >
          {t('today.calendar')}
        </Link>
      </div>
      {trips.length === 0 ? (
        <Card>
          <p className="text-body text-muted">{t('today.upcomingEmpty')}</p>
        </Card>
      ) : (
        <Card as="div" padded={false}>
          <ul className="divide-y divide-line" data-testid="upcoming-trips">
            {trips.map(({ trip, daysLeft }) => (
              <li key={trip.id}>
                <ListRow
                  to={`/trips/${trip.id}`}
                  icon="luggage"
                  title={trip.title}
                  subtitle={formatPeriod(trip.start_date, trip.end_date)}
                  trailing={
                    <span className="text-sub font-semibold">
                      {t('today.daysLeft', { count: daysLeft })}
                    </span>
                  }
                  testId="upcoming-trip"
                />
              </li>
            ))}
          </ul>
        </Card>
      )}
    </section>
  )
}
