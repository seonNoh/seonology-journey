import { useCallback, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import type { GooglePlace, NearbyResult, PlaceRecommendation } from '@/api/types'
import { Card } from '@/components/Card'
import { Chip } from '@/components/Chip'
import { Icon } from '@/components/Icon'
import { LazyMap, type MapMarker } from '@/components/LazyMap'
import { Button, EmptyState, ErrorNotice, Skeleton } from '@/components/ui'
import { GoogleAttribution, WeatherAttribution } from '@/features/places/Attribution'
import { placeMeta, placeName } from '@/features/places/placeMeta'
import { errorText } from '@/hooks/useErrorReporter'
import { useDismissedIds } from './dismiss'
import { MOODS, TRAVELS } from './model'
import { DayWeather, RecommendItem, SourceNotes } from './parts'
import { RevisitView } from './RevisitView'
import type { NearbySearch } from './useNearbySearch'
import { WeekendView } from './WeekendView'

/** 보이는 순서. Google은 이 뒤에 따로 둔다 */
const SECTIONS = ['revisit', 'wished', 'new'] as const

/** 지금 갈 만한 곳. 위치를 쓸 수 없으면 위치가 필요 없는 두 추천을 대신 보인다 */
export function NearbyView({ search }: { search: NearbySearch }) {
  const { t } = useTranslation()
  const { filter, change, locate, locating, geoError, data, error, isPending } = search

  const button = (
    <Button
      variant="primary"
      className="self-start"
      disabled={locating || isPending}
      onClick={() => void locate()}
      data-testid="nearby-locate"
    >
      <Icon name="locate-fixed" size={20} />
      {locating
        ? t('discover.nearby.locating')
        : isPending
          ? t('discover.nearby.searching')
          : t('discover.nearby.locate')}
    </Button>
  )

  if (geoError)
    return (
      <div className="flex flex-col gap-9" data-testid="nearby-no-location">
        <div className="flex flex-col gap-3">
          <p role="alert" className="text-body">
            {t(`discover.geo.${geoError}`)}
          </p>
          {geoError === 'unsupported' ? null : button}
        </div>
        <section aria-labelledby="fallback-revisit" className="flex flex-col gap-3">
          <h2 id="fallback-revisit" className="text-title">
            {t('discover.kind.revisit')}
          </h2>
          <RevisitView />
        </section>
        <section aria-labelledby="fallback-weekend" className="flex flex-col gap-3">
          <h2 id="fallback-weekend" className="text-title">
            {t('discover.kind.weekend')}
          </h2>
          <WeekendView />
        </section>
      </div>
    )

  return (
    <div className="flex flex-col gap-6">
      <div className="flex flex-col gap-2">
        <div
          role="group"
          aria-label={t('discover.nearby.travel')}
          className="flex flex-wrap gap-x-2"
        >
          {TRAVELS.map((travel) => (
            <Chip
              key={travel.key}
              icon={travel.mode === 'walk' ? 'footprints' : 'car'}
              selected={filter.travel.key === travel.key}
              onClick={() => change({ travel })}
              data-testid={`travel-${travel.key}`}
            >
              {t(`discover.minutes.${travel.mode}`, { min: travel.minutes })}
            </Chip>
          ))}
        </div>
        <div role="group" aria-label={t('discover.nearby.mood')} className="flex flex-wrap gap-x-2">
          {MOODS.map(({ key, icon }) => (
            <Chip
              key={key}
              icon={icon}
              selected={filter.mood === key}
              // 고른 기분을 다시 누르면 모든 분류를 찾는다
              onClick={() => change({ mood: filter.mood === key ? null : key })}
              data-testid={`mood-${key}`}
            >
              {t(`discover.nearby.moods.${key}`)}
            </Chip>
          ))}
        </div>
      </div>
      <div className="flex flex-col gap-2">
        {button}
        <p className="text-sub text-muted">{t('discover.nearby.intro')}</p>
      </div>
      {isPending ? (
        <div role="status" aria-busy className="flex flex-col gap-3">
          <span className="sr-only">{t('discover.nearby.searching')}</span>
          <Skeleton className="h-40" />
          <Skeleton className="h-40" />
        </div>
      ) : error ? (
        <ErrorNotice
          text={errorText(t, error)}
          onRetry={search.search}
          retryLabel={t('common.retry')}
        />
      ) : data ? (
        <Results data={data} />
      ) : null}
    </div>
  )
}

function Results({ data }: { data: NearbyResult }) {
  const { t, i18n } = useTranslation()
  const lang = i18n.language
  const dismissed = useDismissedIds()
  const [hoverId, setHoverId] = useState<string | null>(null)
  const [selectedId, setSelectedId] = useState<string | null>(null)

  const sections = useMemo(
    () =>
      SECTIONS.map((key) => ({
        key,
        items: data[key].filter((r) => !dismissed.has(r.place.id)),
      })).filter((s) => s.items.length > 0),
    [data, dismissed],
  )
  const saved = useMemo(() => sections.flatMap((s) => s.items.map((r) => r.place)), [sections])

  // 배열이 바뀌면 지도가 전체 범위로 돌아가므로 가리킨 항목은 넣지 않는다
  const markers = useMemo<MapMarker[]>(
    () => [
      ...saved.map((p) => ({
        id: p.id,
        ...p.geom,
        color: placeMeta(p.category).color,
        label: placeName(p, lang),
        ...(typeof p.average_stars === 'number' ? { text: p.average_stars.toFixed(1) } : {}),
      })),
      ...data.google.map((g) => ({
        id: g.place_id,
        ...g.geom,
        color: placeMeta('other').color,
        label: g.name,
      })),
    ],
    [saved, data.google, lang],
  )

  const select = useCallback((id: string) => {
    setSelectedId(id)
    document.getElementById(`discover-${id}`)?.scrollIntoView({ block: 'nearest' })
  }, [])

  const { weather } = data
  return (
    <div className="flex flex-col gap-6" data-testid="nearby-results">
      {weather ? (
        <div className="flex flex-col gap-1" data-testid="nearby-weather">
          <DayWeather weather={weather} label={t('discover.nearby.weather')} />
          <WeatherAttribution />
        </div>
      ) : null}
      {markers.length === 0 ? (
        <EmptyState title={t('discover.nearby.empty')} body={t('discover.nearby.emptyBody')} />
      ) : (
        <div className="flex flex-col gap-6 sm:grid sm:grid-cols-2 sm:items-start">
          <LazyMap
            markers={markers}
            selectedId={selectedId}
            hoverId={hoverId}
            onMarkerClick={select}
            className="h-60 overflow-hidden rounded-card sm:sticky sm:top-20 sm:order-2 sm:h-[calc(100dvh-120px)]"
            ariaLabel={t('discover.nearby.map')}
            fallbackText={t('map.unavailable')}
          />
          <div className="flex min-w-0 flex-col gap-6">
            {sections.map(({ key, items }) => (
              <SavedSection
                key={key}
                name={key}
                items={items}
                selectedId={selectedId}
                onHover={setHoverId}
              />
            ))}
            {saved.length > 0 ? <SourceNotes places={saved} /> : null}
            {data.google.length > 0 ? (
              <GoogleSection places={data.google} selectedId={selectedId} onHover={setHoverId} />
            ) : null}
          </div>
        </div>
      )}
    </div>
  )
}

function SavedSection({
  name,
  items,
  selectedId,
  onHover,
}: {
  name: (typeof SECTIONS)[number]
  items: PlaceRecommendation[]
  selectedId: string | null
  onHover: (id: string | null) => void
}) {
  const { t } = useTranslation()
  return (
    <section
      aria-labelledby={`nearby-${name}`}
      className="flex flex-col gap-3"
      data-testid={`section-${name}`}
    >
      <h2 id={`nearby-${name}`} className="text-title">
        {t(`discover.nearby.section.${name}`)}
      </h2>
      <Card padded={false}>
        <ul className="divide-y divide-line">
          {items.map((item) => (
            <RecommendItem
              key={item.place.id}
              item={item}
              selected={selectedId === item.place.id}
              onHover={onHover}
            />
          ))}
        </ul>
      </Card>
    </section>
  )
}

/** 받은 순서를 바꾸지 않고, 우리가 만든 점수와 이유를 붙이지 않는다. 추천에서 뺄 수도 없다 */
function GoogleSection({
  places,
  selectedId,
  onHover,
}: {
  places: GooglePlace[]
  selectedId: string | null
  onHover: (id: string | null) => void
}) {
  const { t } = useTranslation()
  return (
    <section
      aria-labelledby="nearby-google"
      className="flex flex-col gap-3"
      data-testid="section-google"
    >
      <div className="flex flex-wrap items-baseline justify-between gap-x-3">
        <h2 id="nearby-google" className="text-title">
          {t('discover.nearby.section.google')}
        </h2>
        <GoogleAttribution />
      </div>
      <Card padded={false}>
        <ul className="divide-y divide-line">
          {places.map((g) => (
            <li key={g.place_id} id={`discover-${g.place_id}`} data-testid="google-item">
              <a
                href={g.maps_url}
                target="_blank"
                rel="noopener noreferrer"
                onPointerEnter={() => onHover(g.place_id)}
                onPointerLeave={() => onHover(null)}
                onFocus={() => onHover(g.place_id)}
                onBlur={() => onHover(null)}
                className={`motion-press flex min-h-[76px] items-center gap-3 px-4 py-3 hover:bg-bg-weak active:bg-bg-soft ${
                  selectedId === g.place_id ? 'bg-bg-soft' : ''
                }`}
              >
                <span className="flex min-w-0 flex-1 flex-col">
                  <span className="truncate text-body font-semibold">{g.name}</span>
                  {g.address ? (
                    <span className="truncate text-sub text-muted">{g.address}</span>
                  ) : null}
                </span>
                {typeof g.open_now === 'boolean' ? (
                  <span className="shrink-0 text-sub text-text-sub">
                    {t(g.open_now ? 'discover.nearby.open' : 'discover.nearby.closed')}
                  </span>
                ) : null}
                <Icon name="external-link" size={16} className="shrink-0 text-icon-soft" />
              </a>
            </li>
          ))}
        </ul>
      </Card>
    </section>
  )
}
