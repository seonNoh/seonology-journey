import { useCallback, useMemo, useState } from 'react'
import { Link, useParams, useSearchParams } from 'react-router'
import { useTranslation } from 'react-i18next'
import { useCards, useHighlights, useTrip, useTrips, type MediaDateFilters } from '@/api/hooks'
import type { MediaItem, Scene } from '@/api/types'
import { Button, EmptyState, Input, Pill } from '@/components/ui'
import { Icon, type IconName } from '@/components/Icon'
import { HeaderPortal } from '@/components/HeaderSlots'
import { PresenceDots } from '@/components/PresenceDots'
import { Chip } from '@/components/Chip'
import { useUpload } from '@/features/media/UploadProvider'
import { DownloadSheet } from '@/features/media/download/DownloadSheet'
import { DayGrid } from '@/features/media/grid/DayGrid'
import { MapSection } from '@/features/media/grid/MapSection'
import { SearchResults } from '@/features/media/grid/SearchResults'
import { useMediaSelection } from '@/features/media/grid/selection'
import { SelectionBar } from '@/features/media/grid/SelectionBar'
import { Lightbox } from '@/features/media/Lightbox'
import { PhotoGrid } from '@/features/media/PhotoGrid'
import { ShareSheet } from '@/features/share'
import { useDeletedIds } from '@/features/trips/deletedIds'
import { TripNav } from '@/features/trips/TripNav'
import { formatLongDate, monthDay, weekdayShort } from '@/lib/format'

/** `place`는 지도이다. 이전 주소가 그대로 열리도록 이름을 바꾸지 않는다 */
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

const actionClass =
  'hit-48 motion-press inline-flex min-h-9 shrink-0 items-center gap-2 whitespace-nowrap rounded-button bg-bg-weak px-3 text-sub font-semibold text-text hover:bg-bg-soft'

function ActionLink({ to, icon, label }: { to: string; icon: IconName; label: string }) {
  return (
    <Link to={to} className={actionClass} data-testid={`gallery-${icon}`}>
      <Icon name={icon} size={20} />
      {label}
    </Link>
  )
}

/** 사진. `/gallery`는 모든 여행, `/trips/:tripId/gallery`는 그 여행의 사진과 동영상이다 */
export function GalleryPage() {
  const { t, i18n } = useTranslation()
  const { tripId } = useParams()
  const [sp, setSp] = useSearchParams()
  const axis = AXES.find((a) => a === sp.get('axis')) ?? 'day'
  const theme = axis === 'theme' ? THEMES.find((x) => x.key === sp.get('theme')) : undefined
  const type = TYPES.find((x) => x === sp.get('type'))
  const favoriteOnly = sp.get('fav') === '1'
  const committedQ = sp.get('q') ?? ''
  const [q, setQ] = useState(committedQ)
  const [highlight, setHighlight] = useState<number | null>(null)
  const [sheet, setSheet] = useState<'share' | 'download' | null>(null)
  const { openPicker } = useUpload()
  const selection = useMediaSelection(`${tripId ?? ''}?${sp.toString()}`)

  const trip = useTrip(tripId)
  const cards = useCards(tripId).data
  const trips = useTrips().data
  const days = trip.data?.days
  const tz = trip.data?.trip.timezone ?? 'Asia/Tokyo'
  const title = trip.data?.trip.title ?? t('nav.photos')

  const filters = useMemo<MediaDateFilters>(
    () => ({
      tripId,
      mediaType: type,
      scene: theme?.scene,
      collapseBursts: axis === 'best' || undefined,
      favorite: favoriteOnly || undefined,
    }),
    [tripId, type, theme, axis, favoriteOnly],
  )

  const deleted = useDeletedIds()
  const highlightsQ = useHighlights(axis === 'best' && !committedQ ? tripId : undefined)
  const highlights = useMemo(
    () => (highlightsQ.data ?? []).filter((m) => m.media_type !== 'voucher' && !deleted.has(m.id)),
    [highlightsQ.data, deleted],
  )
  const showHighlights = axis === 'best' && !committedQ && highlights.length > 0

  const setParams = (next: Record<string, string | null>) =>
    setSp(
      (cur) => {
        const n = new URLSearchParams(cur)
        for (const [k, v] of Object.entries(next))
          if (v) n.set(k, v)
          else n.delete(k)
        return n
      },
      { replace: true },
    )
  const search = (text: string) => {
    setQ(text)
    // 검색 결과는 지도에 보일 수 없으므로 격자로 옮긴다
    setParams({ q: text, ...(text && axis === 'place' ? { axis: null } : {}) })
  }
  const chooseAxis = (a: Axis) => {
    if (a === 'place') setQ('')
    setParams({ axis: a === 'day' ? null : a, ...(a === 'place' ? { q: null } : {}) })
  }

  const cardTitle = useCallback(
    (m: MediaItem) => cards?.find((c) => c.id === m.card_id)?.title,
    [cards],
  )
  const dayTitle = useCallback(
    (date: string, items: MediaItem[] | undefined) => {
      if (tripId) {
        const day = days?.find((d) => d.travel_date === date)
        return day
          ? `Day ${day.day_number} · ${monthDay(date)} ${weekdayShort(date, i18n.language)}`
          : formatLongDate(date, i18n.language)
      }
      const names = new Set(
        items?.map((m) => trips?.find((x) => x.id === m.trip_id)?.title).filter(Boolean),
      )
      return [formatLongDate(date, i18n.language), ...names].join(' · ')
    },
    [tripId, days, trips, i18n.language],
  )

  const map = axis === 'place' && !committedQ
  const cleanup = tripId ? `/trips/${tripId}/gallery/cleanup` : '/gallery/cleanup'

  return (
    <div className="mx-auto max-w-page px-4 lg:px-8">
      <HeaderPortal slot="title">{title}</HeaderPortal>
      <HeaderPortal slot="right">
        <PresenceDots />
      </HeaderPortal>

      <h1 className="hidden truncate pb-4 pt-8 text-title-lg lg:block" data-testid="gallery-title">
        {title}
      </h1>
      {tripId ? <TripNav tripId={tripId} className="-mx-4 lg:mx-0" /> : null}
      <div className="pt-4">
        <div className="flex flex-col gap-3 border-b border-line pb-3 lg:flex-row lg:items-center lg:justify-between">
          <div className="scroll-x flex gap-1" role="tablist" aria-label={t('gallery.axes')}>
            {AXES.map((a) => (
              <Pill
                key={a}
                active={axis === a}
                onClick={() => chooseAxis(a)}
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
              search(q.trim())
            }}
            role="search"
          >
            <div className="relative min-w-0 flex-1">
              <Input
                value={q}
                onChange={(e) => setQ(e.target.value)}
                placeholder={t('gallery.searchPlaceholder')}
                aria-label={t('gallery.search')}
                data-testid="gallery-search"
                className={committedQ ? 'pr-12' : ''}
              />
              {committedQ ? (
                <button
                  type="button"
                  onClick={() => search('')}
                  aria-label={t('gallery.searchClear')}
                  data-testid="gallery-search-clear"
                  className="absolute right-0 top-0 flex h-12 w-12 items-center justify-center rounded-input text-muted"
                >
                  <Icon name="x" size={20} />
                </button>
              ) : null}
            </div>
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

        <div className="flex flex-col lg:flex-row lg:items-center lg:justify-between lg:gap-4">
          {map ? (
            <span />
          ) : (
            <div
              className="scroll-x flex gap-2 pt-2"
              role="group"
              aria-label={t('gallery.type.label')}
            >
              <Chip
                selected={!type}
                onClick={() => setParams({ type: null })}
                data-testid="type-all"
              >
                {t('gallery.type.all')}
              </Chip>
              {TYPES.map((x) => (
                <Chip
                  key={x}
                  selected={type === x}
                  onClick={() => setParams({ type: x })}
                  data-testid={`type-${x}`}
                >
                  {t(`gallery.type.${x}`)}
                </Chip>
              ))}
              <Chip
                selected={favoriteOnly}
                icon="heart"
                onClick={() => setParams({ fav: favoriteOnly ? null : '1' })}
                data-testid="fav-only"
              >
                {t('gallery.favoriteOnly')}
              </Chip>
            </div>
          )}
          <div className="scroll-x -mx-4 flex gap-2 px-4 py-2 lg:mx-0 lg:px-0">
            {map ? null : (
              <button
                type="button"
                onClick={selection.start}
                className={actionClass}
                data-testid="gallery-select"
              >
                <Icon name="list-checks" size={20} />
                {t('gallery.select')}
              </button>
            )}
            <ActionLink to="/albums" icon="images" label={t('albums.title')} />
            <ActionLink to={cleanup} icon="sparkles" label={t('cleanup.title')} />
            {tripId && trip.data ? (
              <>
                <button
                  type="button"
                  onClick={() => setSheet('share')}
                  className={actionClass}
                  data-testid="gallery-share"
                >
                  <Icon name="share-2" size={20} />
                  {t('gallery.share')}
                </button>
                <button
                  type="button"
                  onClick={() => setSheet('download')}
                  className={actionClass}
                  data-testid="gallery-download"
                >
                  <Icon name="download" size={20} />
                  {t('download.title')}
                </button>
              </>
            ) : null}
          </div>
        </div>

        {axis === 'theme' ? (
          <div className="scroll-x flex gap-1 py-3">
            <Pill active={!theme} onClick={() => setParams({ theme: null })}>
              {t('plan.all')}
            </Pill>
            {THEMES.map((x) => (
              <Pill
                key={x.key}
                active={theme === x}
                onClick={() => setParams({ theme: x.key })}
                data-testid={`theme-${x.key}`}
              >
                {t(`gallery.theme.${x.key}`)}
              </Pill>
            ))}
          </div>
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
              selection={selection.grid}
              onOpen={(m) => setHighlight(highlights.indexOf(m))}
            />
            <h2 className="mt-6 text-title">{t('gallery.bestCuts')}</h2>
          </section>
        ) : null}
        {committedQ ? (
          <SearchResults
            key={committedQ}
            filters={{ ...filters, q: committedQ }}
            tz={tz}
            cardTitle={cardTitle}
            selection={selection.grid}
          />
        ) : map ? (
          <MapSection tripId={tripId} tz={tz} cardTitle={cardTitle} />
        ) : (
          <DayGrid
            // 조건이 바뀌면 위치와 읽은 날짜를 처음부터 다시 잡는다
            key={JSON.stringify(filters)}
            filters={filters}
            oldestFirst={!!tripId}
            dayTitle={dayTitle}
            cardTitle={cardTitle}
            tz={tz}
            selection={selection.grid}
            empty={
              <EmptyState
                title={t('gallery.empty')}
                body={t('gallery.emptyBody')}
                action={
                  <Button variant="primary" onClick={openPicker}>
                    {t('upload.button')}
                  </Button>
                }
              />
            }
          />
        )}
      </div>

      {highlight !== null ? (
        <Lightbox
          items={highlights}
          index={highlight}
          onIndex={setHighlight}
          onClose={() => setHighlight(null)}
          cardTitle={cardTitle}
          tz={tz}
        />
      ) : null}
      {selection.items ? (
        <SelectionBar items={selection.items} tripId={tripId} onClear={selection.clear} />
      ) : null}
      {tripId && trip.data ? (
        <>
          <ShareSheet
            open={sheet === 'share'}
            onClose={() => setSheet(null)}
            target={{ kind: 'trip', tripId, title: trip.data.trip.title }}
          />
          <DownloadSheet
            open={sheet === 'download'}
            onClose={() => setSheet(null)}
            source={{ kind: 'trip', tripId, title: trip.data.trip.title }}
          />
        </>
      ) : null}
    </div>
  )
}
