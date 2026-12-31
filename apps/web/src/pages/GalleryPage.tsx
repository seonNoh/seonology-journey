import { useMemo, useState } from 'react'
import { useParams, useSearchParams } from 'react-router'
import { useTranslation } from 'react-i18next'
import {
  useCards,
  useHighlights,
  useMediaInfinite,
  useTrip,
  useTrips,
  type MediaFilters,
} from '@/api/hooks'
import type { MediaItem, PlanCard, Scene, TripDay } from '@/api/types'
import { Button, EmptyState, ErrorNotice, Input, Pill, Skeleton } from '@/components/ui'
import { Icon } from '@/components/Icon'
import { HeaderPortal } from '@/components/HeaderSlots'
import { LazyMap, type MapMarker } from '@/components/LazyMap'
import { PresenceDots } from '@/components/PresenceDots'
import { Chip } from '@/components/Chip'
import { useUpload } from '@/features/media/UploadProvider'
import { Lightbox } from '@/features/media/Lightbox'
import { PhotoGrid } from '@/features/media/PhotoGrid'
import { useDeletedIds } from '@/features/trips/deferredDelete'
import { TripNav } from '@/features/trips/TripNav'
import { monthDay, weekdayShort } from '@/lib/format'
import { COLOR_PRIMARY } from '@/lib/cardMeta'

type Axis = 'day' | 'place' | 'theme' | 'best'
const AXES: Axis[] = ['day', 'place', 'theme', 'best']
type MediaType = 'photo' | 'video'
const TYPES: MediaType[] = ['photo', 'video']
/** 설계서 6.6 AI 테마: 음식·풍경·인물·숙소 */
const THEMES: { key: string; scene: Scene }[] = [
  { key: 'food', scene: 'food' },
  { key: 'scenery', scene: 'scenery' },
  { key: 'portrait', scene: 'portrait' },
  { key: 'lodging', scene: 'lodging' },
]

interface Group {
  key: string
  title: string
  items: MediaItem[]
}

function groupBy(
  items: MediaItem[],
  keyOf: (m: MediaItem) => string,
  titleOf: (key: string) => string,
  order?: (a: string, b: string) => number,
): Group[] {
  const map = new Map<string, MediaItem[]>()
  for (const m of items) {
    const k = keyOf(m)
    map.set(k, [...(map.get(k) ?? []), m])
  }
  return [...map.keys()].sort(order).map((k) => ({ key: k, title: titleOf(k), items: map.get(k)! }))
}

/** 사진. `/gallery`는 모든 여행, `/trips/:tripId/gallery`는 그 여행의 사진과 동영상이다 */
export function GalleryPage() {
  const { t, i18n } = useTranslation()
  const { tripId } = useParams()
  const [sp, setSp] = useSearchParams()
  const axis = (AXES.includes(sp.get('axis') as Axis) ? sp.get('axis') : 'day') as Axis
  const theme = sp.get('theme') ?? 'all'
  const type = TYPES.find((x) => x === sp.get('type'))
  const favoriteOnly = sp.get('fav') === '1'
  const committedQ = sp.get('q') ?? ''
  const [q, setQ] = useState(committedQ)
  const [viewer, setViewer] = useState<{ from: 'items' | 'highlights'; index: number } | null>(null)
  const { openPicker } = useUpload()

  const trip = useTrip(tripId)
  const cardsQ = useCards(tripId)
  const trips = useTrips()
  const days: TripDay[] = trip.data?.days ?? []
  const cards: PlanCard[] = cardsQ.data ?? []
  const tz = trip.data?.trip.timezone ?? 'Asia/Tokyo'

  const filters = useMemo<MediaFilters>(() => {
    // 종류를 고르지 않으면 사진과 동영상을 함께 보인다. 예약 바우처는 아래에서 걸러낸다
    const f: MediaFilters = { tripId, mediaType: type }
    if (committedQ) f.q = committedQ
    if (axis === 'theme' && theme !== 'all') f.scene = THEMES.find((x) => x.key === theme)?.scene
    if (axis === 'best') f.collapseBursts = true
    if (favoriteOnly) f.favorite = true
    return f
  }, [tripId, type, committedQ, axis, theme, favoriteOnly])

  const deleted = useDeletedIds()
  const media = useMediaInfinite(filters)
  const items = useMemo(
    () =>
      media.data?.pages
        .flatMap((p) => p.items)
        .filter((m) => m.media_type !== 'voucher' && !deleted.has(m.id)) ?? [],
    [media.data, deleted],
  )
  const highlightsQ = useHighlights(axis === 'best' ? tripId : undefined)
  const highlights = useMemo(
    () => (highlightsQ.data ?? []).filter((m) => m.media_type !== 'voucher' && !deleted.has(m.id)),
    [highlightsQ.data, deleted],
  )
  const showHighlights = axis === 'best' && !committedQ && highlights.length > 0

  const setParam = (k: string, v: string | null) =>
    setSp(
      (cur) => {
        const n = new URLSearchParams(cur)
        if (v === null || v === '') n.delete(k)
        else n.set(k, v)
        return n
      },
      { replace: true },
    )

  const cardTitle = (m: MediaItem) => cards.find((c) => c.id === m.card_id)?.title
  const tripTitle = (id: string) => trips.data?.find((x) => x.id === id)?.title ?? ''

  const groups = useMemo<Group[]>(() => {
    if (axis === 'day') {
      if (tripId) {
        const byId = new Map(days.map((d) => [d.id, d]))
        const label = (k: string) => {
          const d = byId.get(k)
          return d
            ? `Day ${d.day_number} · ${monthDay(d.travel_date)} ${weekdayShort(d.travel_date, i18n.language)}`
            : t('gallery.noDay')
        }
        const order = (a: string, b: string) =>
          (byId.get(a)?.day_number ?? 999) - (byId.get(b)?.day_number ?? 999)
        return groupBy(items, (m) => m.day_id ?? 'none', label, order)
      }
      return groupBy(
        items,
        (m) => `${m.trip_id ?? ''}|${(m.taken_at ?? m.created_at).slice(0, 10)}`,
        (k) => {
          const [id, date] = k.split('|')
          return `${tripTitle(id)} · ${date.replaceAll('-', '.')}`
        },
        (a, b) => b.localeCompare(a),
      )
    }
    if (axis === 'place')
      return groupBy(
        items,
        (m) => m.place_label ?? '',
        (k) => k || t('gallery.noPlace'),
      )
    if (axis === 'best' && showHighlights)
      return [{ key: 'best', title: t('gallery.bestCuts'), items }]
    return [{ key: 'all', title: '', items }]
  }, [axis, showHighlights, items, tripId, days, i18n.language, t, trips.data]) // eslint-disable-line react-hooks/exhaustive-deps

  const placeMarkers = useMemo<MapMarker[]>(() => {
    if (axis !== 'place') return []
    const out: MapMarker[] = []
    for (const g of groups) {
      const withGeom = g.items.filter((m) => m.geom)
      if (withGeom.length === 0) continue
      const lat = withGeom.reduce((s, m) => s + m.geom!.lat, 0) / withGeom.length
      const lng = withGeom.reduce((s, m) => s + m.geom!.lng, 0) / withGeom.length
      out.push({ id: g.key, lat, lng, color: COLOR_PRIMARY, count: g.items.length, label: g.title })
    }
    return out
  }, [axis, groups])

  const submit = () => setParam('q', q.trim())

  return (
    <div className="mx-auto max-w-page px-4 lg:px-8">
      <HeaderPortal slot="title">{trip.data?.trip.title ?? t('nav.photos')}</HeaderPortal>
      <HeaderPortal slot="right">
        <PresenceDots />
      </HeaderPortal>

      <h1 className="hidden truncate pb-4 pt-8 text-title-lg lg:block" data-testid="gallery-title">
        {trip.data?.trip.title ?? t('nav.photos')}
      </h1>
      {tripId ? <TripNav tripId={tripId} className="-mx-4 lg:mx-0" /> : null}
      <div className="pt-4">
        <div className="flex flex-col gap-3 border-b border-line pb-3 lg:flex-row lg:items-center lg:justify-between">
          <div className="scroll-x flex gap-1" role="tablist" aria-label={t('gallery.axes')}>
            {AXES.map((a) => (
              <Pill
                key={a}
                active={axis === a}
                onClick={() => setParam('axis', a === 'day' ? null : a)}
                data-testid={`axis-${a}`}
                role="tab"
                aria-selected={axis === a}
              >
                {t(`gallery.axis.${a}`)}
              </Pill>
            ))}
          </div>
          <form
            className="flex gap-2 lg:w-[360px]"
            onSubmit={(e) => {
              e.preventDefault()
              submit()
            }}
            role="search"
          >
            <Input
              value={q}
              onChange={(e) => setQ(e.target.value)}
              placeholder={t('gallery.searchPlaceholder')}
              aria-label={t('gallery.search')}
              data-testid="gallery-search"
            />
            <Button
              variant="outline"
              type="submit"
              aria-label={t('common.search')}
              data-testid="gallery-search-run"
            >
              <Icon name="search" size={20} />
            </Button>
          </form>
        </div>

        <div className="scroll-x flex gap-2 pt-2" role="group" aria-label={t('gallery.type.label')}>
          <Chip selected={!type} onClick={() => setParam('type', null)} data-testid="type-all">
            {t('gallery.type.all')}
          </Chip>
          {TYPES.map((x) => (
            <Chip
              key={x}
              selected={type === x}
              onClick={() => setParam('type', x)}
              data-testid={`type-${x}`}
            >
              {t(`gallery.type.${x}`)}
            </Chip>
          ))}
          <Chip
            selected={favoriteOnly}
            icon="heart"
            onClick={() => setParam('fav', favoriteOnly ? null : '1')}
            data-testid="fav-only"
          >
            {t('gallery.favoriteOnly')}
          </Chip>
        </div>

        {axis === 'theme' ? (
          <div className="scroll-x flex gap-1 py-3">
            <Pill active={theme === 'all'} onClick={() => setParam('theme', null)}>
              {t('plan.all')}
            </Pill>
            {THEMES.map((x) => (
              <Pill
                key={x.key}
                active={theme === x.key}
                onClick={() => setParam('theme', x.key)}
                data-testid={`theme-${x.key}`}
              >
                {t(`gallery.theme.${x.key}`)}
              </Pill>
            ))}
          </div>
        ) : null}

        {axis === 'place' && placeMarkers.length > 0 ? (
          <LazyMap
            markers={placeMarkers}
            className="my-4 h-[240px] w-full overflow-hidden rounded-card border border-line"
            ariaLabel={t('map.label')}
            fallbackText={t('map.unavailable')}
          />
        ) : null}
      </div>

      <div className="py-4">
        {showHighlights ? (
          <section className="mb-6" data-testid="highlights">
            <h2 className="text-title">{t('gallery.highlights')}</h2>
            <p className="mb-3 text-sub text-muted">{t('gallery.highlightsHint')}</p>
            <PhotoGrid
              items={highlights}
              tz={tz}
              cardTitle={cardTitle}
              onOpen={(m) =>
                setViewer({
                  from: 'highlights',
                  index: highlights.findIndex((x) => x.id === m.id),
                })
              }
            />
          </section>
        ) : null}
        {media.isLoading ? (
          <div className="grid grid-cols-3 gap-0.5 sm:grid-cols-4 lg:grid-cols-6" aria-busy>
            <Skeleton className="aspect-square" />
            <Skeleton className="aspect-square" />
            <Skeleton className="aspect-square" />
            <Skeleton className="aspect-square" />
          </div>
        ) : media.error ? (
          <ErrorNotice
            text={t('common.error')}
            onRetry={() => media.refetch()}
            retryLabel={t('common.retry')}
          />
        ) : items.length === 0 ? (
          <EmptyState
            title={committedQ ? t('gallery.noResults') : t('gallery.empty')}
            body={committedQ ? undefined : t('gallery.emptyBody')}
            action={
              !committedQ ? (
                <Button variant="primary" onClick={openPicker}>
                  {t('upload.button')}
                </Button>
              ) : undefined
            }
          />
        ) : (
          <div className="flex flex-col gap-6">
            {groups.map((g) => (
              <section key={g.key} data-testid="photo-group">
                {g.title ? <h2 className="mb-2 text-body font-semibold">{g.title}</h2> : null}
                <PhotoGrid
                  items={g.items}
                  tz={tz}
                  cardTitle={cardTitle}
                  onOpen={(m) =>
                    setViewer({ from: 'items', index: items.findIndex((x) => x.id === m.id) })
                  }
                />
              </section>
            ))}
            {media.hasNextPage ? (
              <Button
                variant="outline"
                onClick={() => media.fetchNextPage()}
                disabled={media.isFetchingNextPage}
                className="self-center"
                data-testid="gallery-more"
              >
                {t('gallery.more')}
              </Button>
            ) : null}
          </div>
        )}
      </div>

      {viewer ? (
        <Lightbox
          items={viewer.from === 'highlights' ? highlights : items}
          index={viewer.index}
          onIndex={(i) => setViewer({ ...viewer, index: i })}
          onClose={() => setViewer(null)}
          cardTitle={cardTitle}
          tz={tz}
        />
      ) : null}
    </div>
  )
}
