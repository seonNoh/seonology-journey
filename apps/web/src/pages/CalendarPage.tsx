import { useMemo } from 'react'
import { Link, useSearchParams } from 'react-router'
import { useTranslation } from 'react-i18next'
import { useTrips } from '@/api/trips'
import type { Trip } from '@/api/types'
import { Card } from '@/components/Card'
import { HeaderPortal } from '@/components/HeaderSlots'
import { Icon } from '@/components/Icon'
import { ListRow } from '@/components/ListRow'
import { Button, ErrorNotice, Skeleton } from '@/components/ui'
import { monthWeeks, parseMonth, shiftMonth, tripsInMonth, weekBars } from '@/features/today/month'
import { formatPeriod, todayIn, weekdayShort } from '@/lib/format'

function MonthGrid({ month, today, trips }: { month: string; today: string; trips: Trip[] }) {
  const { i18n } = useTranslation()
  const weeks = useMemo(() => monthWeeks(month), [month])
  return (
    <Card padded={false} data-testid="calendar-grid">
      <div className="grid grid-cols-7 border-b border-line">
        {weeks[0].map((d) => (
          <div key={d} className="py-2 text-center text-caption text-muted">
            {weekdayShort(d, i18n.language)}
          </div>
        ))}
      </div>
      {weeks.map((week, w) => {
        const bars = weekBars(week, trips, w === 0)
        return (
          <div
            key={week[0]}
            className="grid min-h-20 auto-rows-min grid-cols-7 gap-y-1 border-b border-line pb-2 last:border-b-0 lg:min-h-28"
          >
            {week.map((d, i) => {
              const inMonth = d.startsWith(month)
              return (
                <time
                  key={d}
                  dateTime={d}
                  aria-current={d === today ? 'date' : undefined}
                  style={{ gridColumn: i + 1, gridRow: 1 }}
                  className={`mx-auto mt-1 flex h-8 w-8 items-center justify-center rounded-pill text-sub tabular-nums ${
                    d === today
                      ? 'bg-text font-semibold text-bg'
                      : inMonth
                        ? 'text-text'
                        : 'text-muted'
                  }`}
                >
                  {Number(d.slice(8))}
                </time>
              )
            })}
            {bars.map((b) => (
              <Link
                key={b.trip.id}
                to={`/trips/${b.trip.id}`}
                title={b.trip.title}
                aria-label={`${b.trip.title} ${formatPeriod(b.trip.start_date, b.trip.end_date)}`}
                // 여러 주에 걸친 여행은 처음 나오는 막대만 읽는다. 나머지는 같은 곳으로 가는 그림이다
                aria-hidden={b.repeated || undefined}
                tabIndex={b.repeated ? -1 : undefined}
                data-testid="calendar-trip"
                style={{ gridColumn: `${b.from + 1} / ${b.to + 2}`, gridRow: b.lane + 2 }}
                className={`motion-press flex min-h-7 min-w-0 items-center bg-brand-weak px-2 text-caption text-brand-text hover:bg-bg-soft ${
                  b.starts ? 'ml-1 rounded-l-cell' : ''
                } ${b.ends ? 'mr-1 rounded-r-cell' : ''}`}
              >
                <span className="truncate">{b.trip.title}</span>
              </Link>
            ))}
          </div>
        )
      })}
    </Card>
  )
}

/** `/calendar?month=YYYY-MM`. 여행 기간을 막대로 보이고, 누르면 여행으로 간다 */
export function CalendarPage() {
  const { t, i18n } = useTranslation()
  const [sp, setSp] = useSearchParams()
  const q = useTrips()
  const today = todayIn()
  const thisMonth = today.slice(0, 7)
  const month = parseMonth(sp.get('month')) ?? thisMonth
  const trips = useMemo(() => tripsInMonth(q.data ?? [], month), [q.data, month])
  // 달을 넘길 때마다 방문 기록을 쌓으면 뒤로 가기로 화면을 나가기 어렵다
  const go = (m: string) => setSp(m === thisMonth ? {} : { month: m }, { replace: true })

  const [y, m] = month.split('-').map(Number)
  const title = new Intl.DateTimeFormat(i18n.language === 'ja' ? 'ja-JP' : 'ko-KR', {
    year: 'numeric',
    month: 'long',
    timeZone: 'UTC',
  }).format(new Date(Date.UTC(y, m - 1, 1)))

  return (
    <div
      className="mx-auto flex max-w-page flex-col gap-6 px-4 py-6 lg:px-8"
      data-testid="calendar-page"
    >
      <HeaderPortal slot="title">{t('calendar.month.title')}</HeaderPortal>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h1 className="text-title-lg tabular-nums" aria-live="polite" data-testid="calendar-title">
          {title}
        </h1>
        <div className="flex items-center gap-2">
          {month === thisMonth ? null : (
            <Button onClick={() => go(thisMonth)} data-testid="calendar-today">
              {t('calendar.month.today')}
            </Button>
          )}
          <Button
            className="w-12 px-0"
            onClick={() => go(shiftMonth(month, -1))}
            aria-label={t('calendar.month.prev')}
            data-testid="calendar-prev"
          >
            <Icon name="chevron-left" size={24} />
          </Button>
          <Button
            className="w-12 px-0"
            onClick={() => go(shiftMonth(month, 1))}
            aria-label={t('calendar.month.next')}
            data-testid="calendar-next"
          >
            <Icon name="chevron-right" size={24} />
          </Button>
        </div>
      </div>
      {q.isLoading ? (
        <Skeleton className="h-96" />
      ) : q.isError && !q.data ? (
        <ErrorNotice
          text={t('common.error')}
          onRetry={() => void q.refetch()}
          retryLabel={t('common.retry')}
        />
      ) : (
        <>
          <MonthGrid month={month} today={today} trips={trips} />
          <section aria-labelledby="month-trips" className="flex flex-col gap-3">
            <h2 id="month-trips" className="text-title">
              {t('calendar.month.trips')}
            </h2>
            {trips.length === 0 ? (
              <p className="text-body text-muted" data-testid="calendar-empty">
                {t('calendar.month.empty')}
              </p>
            ) : (
              <Card padded={false}>
                <ul className="divide-y divide-line">
                  {trips.map((x) => (
                    <li key={x.id}>
                      <ListRow
                        to={`/trips/${x.id}`}
                        icon="luggage"
                        title={x.title}
                        subtitle={formatPeriod(x.start_date, x.end_date)}
                        testId="calendar-row"
                      />
                    </li>
                  ))}
                </ul>
              </Card>
            )}
          </section>
        </>
      )}
    </div>
  )
}
