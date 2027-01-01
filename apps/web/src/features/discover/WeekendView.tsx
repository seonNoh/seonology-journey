import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useNavigate } from 'react-router'
import { useWeekend } from '@/api/discover'
import type { AreaRecommendation, ExcludedArea } from '@/api/types'
import { useAmountText } from '@/app/amounts'
import { Card } from '@/components/Card'
import { Icon } from '@/components/Icon'
import { ListRow } from '@/components/ListRow'
import { useToast } from '@/components/Toast'
import { Button, EmptyState, ErrorNotice, Pill, Skeleton } from '@/components/ui'
import { WeatherAttribution } from '@/features/places/Attribution'
import { localName, placeName } from '@/features/places/placeMeta'
import { PlaceRow } from '@/features/places/PlaceRow'
import { errorText } from '@/hooks/useErrorReporter'
import { formatLongDate, weekdayShort } from '@/lib/format'
import { useDeferredDismiss, useDismissedIds } from './dismiss'
import { DayWeather, Reasons, SourceNotes } from './parts'
import { unfinished, useWeekendTrip } from './weekendTrip'

/** 이번 주말에 갈 지역 */
export function WeekendView() {
  const { t, i18n } = useTranslation()
  const [nights, setNights] = useState<0 | 1>(0)
  const plan = useWeekend(nights)
  const data = plan.data
  return (
    <div className="flex flex-col gap-6" data-testid="weekend-view">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div role="group" aria-label={t('discover.weekend.nights')} className="flex gap-2">
          {([0, 1] as const).map((n) => (
            <Pill
              key={n}
              active={nights === n}
              onClick={() => setNights(n)}
              data-testid={`nights-${n}`}
            >
              {t(n ? 'discover.weekend.night' : 'discover.weekend.day')}
            </Pill>
          ))}
        </div>
        {data ? (
          <p className="text-body font-semibold" data-testid="weekend-date">
            {formatLongDate(data.saturday, i18n.language)}
          </p>
        ) : null}
      </div>
      {plan.error && !data ? (
        <ErrorNotice
          text={errorText(t, plan.error)}
          onRetry={() => void plan.refetch()}
          retryLabel={t('common.retry')}
        />
      ) : !data ? (
        <div role="status" aria-busy className="flex flex-col gap-3">
          <span className="sr-only">{t('common.loading')}</span>
          <Skeleton className="h-60" />
          <Skeleton className="h-60" />
        </div>
      ) : (
        <>
          {data.areas.length === 0 ? (
            <EmptyState
              title={t('discover.weekend.empty')}
              // 눈 때문에 모두 빠졌으면 아래에 이유가 나온다
              body={data.excluded?.length ? undefined : t('discover.weekend.emptyBody')}
            />
          ) : (
            <ul className="grid gap-4 lg:grid-cols-2 lg:items-start">
              {data.areas.map((area) => (
                <AreaCard
                  key={`${nights}:${area.area_code}`}
                  area={area}
                  saturday={data.saturday}
                  nights={nights}
                />
              ))}
            </ul>
          )}
          {data.excluded?.length ? <Excluded areas={data.excluded} /> : null}
        </>
      )}
    </div>
  )
}

function AreaCard({
  area,
  saturday,
  nights,
}: {
  area: AreaRecommendation
  saturday: string
  nights: 0 | 1
}) {
  const { t, i18n } = useTranslation()
  const lang = i18n.language
  const amountText = useAmountText()
  const dismissed = useDismissedIds()
  const dismiss = useDeferredDismiss()
  const { notify } = useToast()
  const nav = useNavigate()
  const create = useWeekendTrip()
  const name = localName(area.area_name, lang)
  const places = area.places.filter((p) => !dismissed.has(p.id))
  const choice = { area: { ...area, places }, saturday, nights }
  const draft = create.isPending ? undefined : unfinished(choice)
  const headingId = `area-${nights}-${area.area_code}`

  const make = () =>
    create.mutate(choice, {
      onSuccess: ({ trip }) => {
        notify(t('discover.weekend.created'), 'ok')
        void nav(`/trips/${trip.id}`)
      },
    })

  return (
    <Card as="li" padded={false} data-testid="area-card" data-area={area.area_code}>
      <article aria-labelledby={headingId} className="flex flex-col">
        <div className="flex flex-col gap-3 p-4">
          <div className="flex items-baseline justify-between gap-3">
            <h2 id={headingId} className="min-w-0 text-title">
              {name}
            </h2>
            <span className="shrink-0 text-sub text-text-sub tabular-nums">
              {t('discover.minutes.car', { min: area.minutes })}
            </span>
          </div>
          <Reasons reasons={area.reasons} />
          {area.weather.length > 0 ? (
            <div className="flex flex-col gap-1">
              {area.weather.map((w) => (
                <DayWeather key={w.date} weather={w} label={weekdayShort(w.date, lang)} />
              ))}
              <WeatherAttribution />
            </div>
          ) : null}
          {typeof area.estimated_minor_jpy === 'number' ? (
            <p className="text-sub text-text-sub tabular-nums" data-testid="area-cost">
              {t('discover.weekend.cost', { amount: amountText(area.estimated_minor_jpy, 'JPY') })}
            </p>
          ) : null}
        </div>
        {places.length > 0 ? (
          <div className="border-t border-line pt-3">
            <h3 className="px-4 text-sub font-semibold">{t('discover.weekend.course')}</h3>
            <ol>
              {places.map((place, i) => (
                <li
                  key={place.id}
                  className="flex items-center"
                  data-testid="course-place"
                  data-place={place.id}
                >
                  <span className="w-8 shrink-0 pl-4 text-sub font-semibold tabular-nums text-muted">
                    {i + 1}
                  </span>
                  <div className="min-w-0 flex-1">
                    <PlaceRow place={place} to={`/places/${place.id}`} />
                  </div>
                  <button
                    type="button"
                    aria-label={t('discover.dismissPlace', { name: placeName(place, lang) })}
                    title={t('discover.dismiss')}
                    onClick={() => dismiss(place.id, placeName(place, lang))}
                    className="motion-press mr-1 flex h-12 w-12 shrink-0 items-center justify-center rounded-pill text-muted hover:bg-bg-weak active:bg-bg-soft"
                    data-testid="dismiss"
                  >
                    <Icon name="eye-off" size={20} />
                  </button>
                </li>
              ))}
            </ol>
            <div className="px-4">
              <SourceNotes places={places} />
            </div>
          </div>
        ) : null}
        <div className="flex flex-col gap-3 p-4">
          {create.error ? <ErrorNotice text={errorText(t, create.error)} /> : null}
          {draft?.detail ? (
            <div className="flex flex-wrap items-center justify-between gap-x-3 text-sub">
              <p data-testid="trip-partial">
                {t('discover.weekend.failed', { total: draft.cards.length, done: draft.done })}
              </p>
              <Link
                to={`/trips/${draft.detail.trip.id}`}
                className="flex min-h-12 items-center font-semibold text-brand-text"
              >
                {t('discover.weekend.openTrip')}
              </Link>
            </div>
          ) : null}
          <Button
            variant="outline"
            block
            disabled={create.isPending}
            onClick={make}
            data-testid="make-trip"
          >
            {create.isPending
              ? t('discover.weekend.creating')
              : t(draft ? 'discover.weekend.resume' : 'discover.weekend.create')}
          </Button>
        </div>
      </article>
    </Card>
  )
}

/** 눈이 30cm 이상 예보되어 뺀 지역 */
function Excluded({ areas }: { areas: ExcludedArea[] }) {
  const { t, i18n } = useTranslation()
  const ja = i18n.language.startsWith('ja')
  return (
    <section
      aria-labelledby="weekend-excluded"
      className="flex flex-col gap-3"
      data-testid="excluded-areas"
    >
      <h2 id="weekend-excluded" className="text-title">
        {t('discover.weekend.excluded')}
      </h2>
      <Card padded={false}>
        <ul className="divide-y divide-line">
          {areas.map((a) => (
            <li key={a.area_code} data-testid="excluded-area" data-area={a.area_code}>
              <ListRow
                icon="snowflake"
                title={ja ? a.name : a.name_ko || a.name}
                subtitle={
                  typeof a.snow_cm === 'number'
                    ? // 29.6cm를 30cm로 올려 적지 않도록 서버와 같이 내린다
                      t('discover.reason.snow_excluded', { cm: Math.floor(a.snow_cm) })
                    : t('discover.weekend.excludedNoCm')
                }
              />
            </li>
          ))}
        </ul>
      </Card>
      <WeatherAttribution />
    </section>
  )
}
